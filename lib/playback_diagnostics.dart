import 'dart:async';
import 'dart:convert';

import 'package:crypto/crypto.dart';

String playbackDiagnosticId(String value) =>
    sha256.convert(utf8.encode(value)).toString().substring(0, 12);

String playbackDiagnosticUrl(String value) {
  final uri = Uri.tryParse(value);
  if (uri == null || !uri.hasScheme) return '[invalid-url]';
  if (uri.scheme == 'file') return '[local-file]';
  final local = uri.host == '127.0.0.1' || uri.host == 'localhost';
  final segments = uri.pathSegments;
  final safePath = segments.indexed
      .map((entry) {
        final (index, segment) = entry;
        if ((local && index == 0) || segment.length > 48) {
          return '[id=${playbackDiagnosticId(segment)}]';
        }
        return Uri.encodeComponent(segment);
      })
      .join('/');
  return '${uri.scheme}://${uri.host}${uri.hasPort ? ':${uri.port}' : ''}/$safePath';
}

String playbackDiagnosticError(Object error) {
  var text = error.toString().replaceAllMapped(
    RegExp(r'https?://[^\s"<>]+'),
    (match) => playbackDiagnosticUrl(match.group(0)!),
  );
  text = text.replaceAll(
    RegExp(
      r'(authorization|cookie|token|secret)\s*[:=].*',
      caseSensitive: false,
    ),
    '[redacted]',
  );
  text = text.replaceAll(RegExp(r'[a-fA-F0-9]{32,}'), '[redacted-id]');
  return text.length > 512 ? text.substring(0, 512) : text;
}

String playbackDiagnosticLogText(String text) {
  final trimmed = text.trim();
  if (trimmed.isEmpty) return '';
  return playbackDiagnosticError(trimmed);
}

/// libmpv's render VO probes every hwdec interop backend when the render
/// context is created (`gpu-hwdec-interop=auto` behaves as `all` for the
/// libmpv VO). On some ANGLE/driver combinations the dxva2-egl probe logs
/// this error even though Windows playback uses d3d11va-copy (copy-back,
/// no interop) or software decoding and renders normally. It is a probe
/// result, not a playback failure; the dedicated Windows handler records
/// it once, so keep it out of the general diagnostic log.
bool windowsEglProbeFailureLog({
  required String prefix,
  required String text,
}) =>
    prefix.toLowerCase().contains('dxva2-egl') &&
    text.toLowerCase().contains('failed to create egl surface');

bool playbackDiagnosticLogRelevant({
  required String level,
  required String prefix,
  required String text,
}) {
  if (windowsEglProbeFailureLog(prefix: prefix, text: text)) return false;
  final value = '$level $prefix $text'.toLowerCase();
  if (RegExp(r'\b(error|fatal|warn)\b').hasMatch(value)) return true;
  return RegExp(
    r'http|https|tcp|tls|ssl|dns|hls|m3u8|demux|ffmpeg|ffmpeg/demuxer|lavf|stream|cache|protocol|whitelist|connection|connect|timeout|eof|127\.0\.0\.1|localhost',
  ).hasMatch(value);
}

/// Identifies MPV demuxer failures that mean the current URL cannot provide a
/// usable media stream. These arrive as log messages on some Android builds,
/// without an accompanying player.stream.error event, so the startup watchdog
/// would otherwise wait 20 seconds before trying the next route.
bool playbackDiagnosticLogRequiresRecovery({
  required String level,
  required String prefix,
  required String text,
}) {
  if (!RegExp(r'\b(error|fatal)\b').hasMatch(level.toLowerCase())) {
    return false;
  }
  final source = prefix.toLowerCase();
  if (!(source.contains('demuxer') ||
      source == 'lavf' ||
      source == 'stream')) {
    return false;
  }
  final message = text.toLowerCase();
  // libavformat's open-input failure is a definitive failure to initialize
  // the current media input. Switch routes immediately rather than waiting for
  // the startup watchdog. Keep generic MP4 header errors on the bounded grace
  // period because some MPV builds emit them transiently during stream probing.
  if (source == 'lavf' && message.contains('avformat_open_input() failed')) {
    return true;
  }
  return RegExp(
    r'failed to read the initialization vector|'
    r'hit eof while reading senc|partial file|failed to open|'
    r'moov atom not found|invalid data found when processing input',
  ).hasMatch(message);
}


/// Formats the change in a cumulative MPV frame counter between two samples.
/// A missing first sample is a baseline; a decreasing value means MPV reset it.
String playbackDiagnosticCounterDelta(String currentValue, int? previousValue) {
  final current = int.tryParse(currentValue.trim());
  if (current == null) return 'n/a';
  if (previousValue == null) return 'baseline';
  if (current < previousValue) return 'reset';
  return '+${current - previousValue}';
}

/// Baseline sync stays audio-clock on Android (1.0.1 policy). Only the
/// device-limited AFR path (television + panel refresh > 60 Hz, e.g.
/// 144 Hz TCL) switches to display-resample at runtime; normal devices
/// (ONN 60 Hz, Beelink non-TV) never leave the baseline. Desktop keeps
/// MPV defaults.
String? playbackVideoSyncModeFor({required bool android}) =>
    android ? 'audio' : null;

/// AFR/display-resample gate: television only, high-refresh panel only.
bool playbackAfrApplies({
  required bool android,
  required bool television,
  required double currentHz,
  List<double> supportedHz = const [],
}) =>
    android &&
    television &&
    (currentHz > 60.5 || supportedHz.any((hz) => hz.isFinite && hz > 60.5));

/// AFR target: smallest supported refresh rate that is an integer
/// multiple of [fps] (30 -> 60/120, 25 -> 50/100, 24 -> 48/120).
/// Returns null when fps is unknown, no multiple is supported, or the
/// current rate already is a multiple (no switch needed).
double? playbackAfrTargetHz({
  required double fps,
  required List<double> supportedHz,
  required double currentHz,
}) {
  if (!fps.isFinite || fps < 10 || fps > 120 || supportedHz.isEmpty) return null;
  bool isMultiple(double hz) {
    if (!hz.isFinite || hz <= 0) return false;
    final ratio = hz / fps;
    return ratio >= 0.99 && (ratio - ratio.round()).abs() < 0.02;
  }
  if (currentHz > 0 && isMultiple(currentHz)) return null;
  final candidates = supportedHz.where(isMultiple).toList()..sort();
  return candidates.isEmpty ? null : candidates.first;
}

/// Preserve 1.0.1's Android late-frame policy. Android TV uses decoder dropping
/// to reduce late frames before the embedded video output; phones use VO drop.
String? playbackFrameDropModeFor({
  required bool android,
  required bool television,
}) => android ? (television ? 'decoder' : 'vo') : null;

/// Low-overhead MPV properties sampled during native playback. Query only
/// signals that distinguish decoder drops, output drops, display cadence and
/// network cache starvation; avoid polling at near-render frequency.
const playbackFramePacingSampleInterval = Duration(seconds: 5);

const playbackFramePacingProperties = <String>[
  'hwdec-current',
  'current-vo',
  'estimated-vf-fps',
  'display-fps',
  'display-sync-active',
  'vo-delayed-frame-count',
  'decoder-frame-drop-count',
  'demuxer-cache-duration',
  'paused-for-cache',
];

const playbackFramePacingCounterProperties = <String>{
  'vo-delayed-frame-count',
  'frame-drop-count',
  'decoder-frame-drop-count',
};


/// Debounces persisted volume changes while keeping the latest requested value
/// available immediately for episode replacement. Zero is an intentional mute.
class PlaybackVolumeMemory {
  PlaybackVolumeMemory({
    required this.save,
    double initial = 100,
    this.debounce = const Duration(milliseconds: 500),
  }) : _value = initial.isFinite
           ? initial.clamp(0.0, 100.0).toDouble()
           : 100.0;

  final Future<void> Function(double value) save;
  final Duration debounce;

  Timer? _timer;
  double _value;
  double? _pending;
  bool _disposed = false;

  double get value => _value;

  void remember(double value) {
    if (_disposed || !value.isFinite) return;
    _value = value.clamp(0.0, 100.0).toDouble();
    _pending = _value;
    _timer?.cancel();
    _timer = Timer(debounce, flush);
  }

  void flush() {
    _timer?.cancel();
    _timer = null;
    final pending = _pending;
    _pending = null;
    if (pending == null) return;
    try {
      unawaited(save(pending).catchError((Object _) {}));
    } catch (_) {}
  }

  void dispose() {
    if (_disposed) return;
    flush();
    _disposed = true;
  }
}

/// Buffered media time ahead of the current position, used by ExoPlayer
/// diagnostics to separate network starvation from decode/frame pacing.
int? playbackBufferedAheadMilliseconds({
  required Duration position,
  required Duration? bufferedEnd,
}) {
  if (bufferedEnd == null) return null;
  return (bufferedEnd - position).inMilliseconds;
}

/// Estimates how much media time should advance during a wall-clock sample.
/// Returns null when the player rate is unavailable or invalid.
int? playbackExpectedPositionDeltaMilliseconds({
  required Duration elapsed,
  required double rate,
}) {
  if (!rate.isFinite || rate <= 0) return null;
  return (elapsed.inMilliseconds * rate).round();
}

/// A confirmed surface failure before media may suggest software for the
/// next player in this process, but an explicit preference always wins.
bool windowsSoftwareRenderingForStartup({
  required bool? savedPreference,
  required bool previousStartupEglFailure,
}) => savedPreference ?? previousStartupEglFailure;
