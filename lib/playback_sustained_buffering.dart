import 'models.dart';

/// Only use lower resolutions explicitly advertised by the current source.
/// This never writes the user's quality preference or invents a 720p URL.
int? lowerBufferRecoveryQuality(PlaybackPlan plan, {required int requestedQuality}) {
  if (requestedQuality != 0 || plan.quality <= 0) return null;
  final lower = plan.qualities.where((q) => q > 0 && q < plan.quality).toSet()
      .toList()..sort((a, b) => b.compareTo(a));
  if (lower.isEmpty) return null;
  return lower.where((q) => q <= 720).firstOrNull ?? lower.first;
}

class _BufferInterval {
  const _BufferInterval(this.elapsedMs, this.bufferingMs, this.progressMs);
  final int elapsedMs;
  final int bufferingMs;
  final int progressMs;
}

/// Detect a network-starved stream that advances a few frames between long
/// buffer pauses. This is separate from decoder/renderer health and the
/// existing complete-stall watchdog; it never uses dropped video frames.
class PlaybackSustainedBuffering {
  static const window = Duration(seconds: 30);
  static const maxSampleGap = Duration(seconds: 3);
  static const lowBuffer = Duration(seconds: 2);
  final _samples = <_BufferInterval>[];
  DateTime? _lastAt;
  Duration? _lastPosition;
  double? _lastRate;
  int _elapsedMs = 0;
  int _bufferingMs = 0;
  int _progressMs = 0;

  void reset() {
    _samples.clear();
    _lastAt = null;
    _lastPosition = null;
    _lastRate = null;
    _elapsedMs = 0;
    _bufferingMs = 0;
    _progressMs = 0;
  }

  bool observe({
    required bool eligible,
    required DateTime now,
    required Duration position,
    required Duration duration,
    required Duration buffer,
    required bool buffering,
    required double rate,
  }) {
    // Skip startup, near completion, pauses/background, and invalid playback rate. Rate changes
    // also reset the observation window.
    if (!eligible || position <= Duration.zero ||
        !rate.isFinite || rate <= 0 ||
        (duration > Duration.zero &&
            duration - position <= const Duration(seconds: 3))) {
      reset();
      return false;
    }
    final prevAt = _lastAt;
    final prevPosition = _lastPosition;
    final prevRate = _lastRate;
    final elapsed = prevAt == null ? 0 : now.difference(prevAt).inMilliseconds;
    final progress = prevPosition == null
        ? 0 : (position - prevPosition).inMilliseconds;
    if (prevAt == null || prevPosition == null ||
        elapsed <= 0 || elapsed > maxSampleGap.inMilliseconds ||
        prevRate != rate || progress < 0 ||
        progress > elapsed * rate + 1500) {
      // A seek, clock change, speed change or missed timer is not starvation.
      reset();
      _lastAt = now;
      _lastPosition = position;
      _lastRate = rate;
      return false;
    }
    _lastAt = now;
    _lastPosition = position;
    _lastRate = rate;
    final ahead = buffer - position;
    final starved = buffering && buffer > Duration.zero &&
        ahead >= Duration.zero && ahead <= lowBuffer;
    final sample = _BufferInterval(elapsed, starved ? elapsed : 0, progress);
    _samples.add(sample);
    _elapsedMs += sample.elapsedMs;
    _bufferingMs += sample.bufferingMs;
    _progressMs += sample.progressMs;
    while (_samples.length > 1 &&
        _elapsedMs - _samples.first.elapsedMs >= window.inMilliseconds) {
      final oldest = _samples.removeAt(0);
      _elapsedMs -= oldest.elapsedMs;
      _bufferingMs -= oldest.bufferingMs;
      _progressMs -= oldest.progressMs;
    }
    if (_elapsedMs < window.inMilliseconds) return false;
    final sustained = _bufferingMs >= _elapsedMs * 0.65 &&
        _progressMs <= _elapsedMs * rate * 0.5;
    if (sustained) reset();
    return sustained;
  }
}

/// CDN hosts that recently starved a Hongguo episode (sustained buffering
/// at ~0.25x throughput in the 2026-12-17 device log). The JS module picks
/// one URL from main/backup candidates per resolve, so a refresh can land
/// back on the same slow host; remembering it lets the next resolve prefer
/// a different backup route. Entries expire so a recovered host is not
/// avoided forever, and only the hostname is kept (never a full URL).
class HongguoStarvedHosts {
  HongguoStarvedHosts({DateTime Function()? now}) : _now = now ?? DateTime.now;
  static final shared = HongguoStarvedHosts();
  static const ttl = Duration(minutes: 10);
  static const maxEntries = 16;
  final DateTime Function() _now;
  final _until = <String, DateTime>{};

  static String hostOf(String url) => Uri.tryParse(url)?.host.toLowerCase() ?? '';

  void record(String url) {
    final host = hostOf(url);
    if (host.isEmpty) return;
    _prune();
    if (_until.length >= maxEntries && !_until.containsKey(host)) {
      _until.remove(_until.keys.first);
    }
    _until[host] = _now().add(ttl);
  }

  bool isStarved(String url) {
    final host = hostOf(url);
    if (host.isEmpty) return false;
    _prune();
    return _until.containsKey(host);
  }

  void _prune() {
    final now = _now();
    _until.removeWhere((_, until) => !now.isBefore(until));
  }
}
