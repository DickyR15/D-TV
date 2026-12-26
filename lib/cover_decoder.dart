import 'dart:async';
import 'dart:io';
import 'dart:isolate';

import 'package:path/path.dart' as path;

import 'core_bridge.dart';
import 'media_pipeline.dart';

/// Fallback poster addresses when AVIF/HEIC transcoding fails on
/// this platform (the bundled FFmpeg min-gpl build has no dav1d,
/// so AVIF posters blank on Windows even though the download
/// succeeded — GetAV 無碼 static.worldstatic.com thumbs, Chen
/// 2026-12-26). Same-stem .jpg/.webp siblings of an .avif cover
/// come first, then the card's own non-AVIF candidates (and their
/// siblings). Bounded and deduplicated; the original cover is
/// never repeated.
List<String> coverFormatFallbackAddresses(
  String cover,
  List<String> candidates,
) {
  final result = <String>[];
  final seen = <String>{cover.trim()};
  void add(String address) {
    final value = address.trim();
    if (value.isEmpty || !seen.add(value) || result.length >= 6) return;
    result.add(value);
  }

  String? sibling(String address, String extension) {
    final uri = Uri.tryParse(address.trim());
    if (uri == null ||
        (uri.scheme != 'http' && uri.scheme != 'https') ||
        !uri.path.toLowerCase().endsWith('.avif')) {
      return null;
    }
    return uri
        .replace(
          path: '${uri.path.substring(0, uri.path.length - 5)}$extension',
        )
        .toString();
  }

  for (final address in [cover, ...candidates]) {
    final jpg = sibling(address, '.jpg');
    if (jpg != null) {
      add(jpg);
      add(sibling(address, '.webp')!);
    } else if (address.trim() != cover.trim()) {
      add(address);
    }
  }
  return result;
}

class CoverDecoder {
  CoverDecoder({MediaExecutor Function()? createExecutor})
    : _createExecutor = createExecutor ?? FFmpegExecutor.new;
  static const _workers = 3;
  final MediaExecutor Function() _createExecutor;
  final _pending = <String, Future<String>>{};
  final _queue = <Future<void> Function()>[];
  var _running = 0;
  var _pruning = false;
  DateTime? _prunedAt;

  Future<void> prepareForCacheClear() async {
    if (_pending.isNotEmpty || _queue.isNotEmpty || _running > 0 || _pruning) {
      throw AppFailure('海報仍在載入或轉換，請稍後再清除快取');
    }
  }

  Future<String> convert(
    String original,
    Future<Map<String, dynamic>> Function() prepare, {
    bool force = false,
  }) async {
    final stat = await File(original).stat();
    if (stat.type != FileSystemEntityType.file || stat.size <= 0) {
      throw AppFailure('海報快取已失效，請重試');
    }
    final directory = Directory(
      path.join(path.dirname(original), 'compatible-v1'),
    );
    final key =
        '${path.basenameWithoutExtension(original)}-${stat.modified.microsecondsSinceEpoch}-${stat.size}';
    final target = File(path.join(directory.path, '$key.jpg'));
    if (!force && await _isJPEG(target)) {
      await target.setLastModified(DateTime.now());
      return target.path;
    }
    if (_pending.containsKey(key)) return _pending[key]!;
    if (_pending.length >= 96) throw AppFailure('海報正在處理，請稍後重試');
    final result = _schedule(() => _convert(original, target, prepare));
    _pending[key] = result;
    try {
      return await result;
    } finally {
      if (identical(_pending[key], result)) _pending.remove(key);
    }
  }

  Future<String> _schedule(Future<String> Function() job) {
    final completer = Completer<String>();
    _queue.add(
      () => job()
          .then(completer.complete, onError: completer.completeError)
          .whenComplete(() {
            _running--;
            _drain();
          }),
    );
    _drain();
    return completer.future;
  }

  void _drain() {
    while (_running < _workers && _queue.isNotEmpty) {
      _running++;
      unawaited(_queue.removeLast()());
    }
  }

  void _schedulePrune(String directory, String keep) {
    final now = DateTime.now();
    if (_pruning ||
        _prunedAt != null &&
            now.difference(_prunedAt!) < const Duration(seconds: 30)) {
      return;
    }
    _pruning = true;
    _prunedAt = now;
    unawaited(
      _pruneInBackground(
        directory,
        keep,
      ).then<void>((_) {}, onError: (Object _) {}).whenComplete(() {
        _pruning = false;
      }),
    );
  }

  Future<bool> _isJPEG(File file) async {
    try {
      final length = await file.length();
      if (length < 4 || length > 4 * 1024 * 1024) return false;
      final handle = await file.open();
      try {
        final header = await handle.read(3);
        return header.length == 3 &&
            header[0] == 255 &&
            header[1] == 216 &&
            header[2] == 255;
      } finally {
        await handle.close();
      }
    } on FileSystemException {
      return false;
    }
  }

  Future<String> _convert(
    String original,
    File target,
    Future<Map<String, dynamic>> Function() prepare,
  ) async {
    final prepared = await prepare();
    final heic = prepared['heic'] == true;
    final avif = prepared['avif'] == true;
    if (!heic && !avif) {
      return prepared['path'] as String? ?? original;
    }
    // HEIC is extracted to a raw HEVC bitstream by Go. AVIF remains an
    // ISO-BMFF container and is decoded directly by the bundled FFmpeg build.
    final input = heic ? prepared['input'] as String? ?? '' : original;
    if (input.isEmpty) throw AppFailure('海報格式轉換失敗，請重試');
    final intermediate = File('${target.path}.part');
    final executor = _createExecutor();
    Future<void>? work;
    try {
      await target.parent.create(recursive: true);
      final orientation = prepared['filters'] as String? ?? '';
      final filters = [
        if (orientation.isNotEmpty) orientation,
        "scale=w='min(800,iw)':h='min(800,ih)':force_original_aspect_ratio=decrease",
      ].join(',');
      work = executor.run([
        '-max_alloc',
        '67108864',
        '-threads',
        '1',
        if (heic) ...['-f', 'hevc'] else if (avif) ...['-f', 'mov'],
        '-i',
        input,
        '-frames:v',
        '1',
        '-an',
        '-sn',
        '-vf',
        filters,
        '-filter_threads',
        '1',
        '-threads',
        '1',
        '-c:v',
        'mjpeg',
        '-pix_fmt',
        'yuvj420p',
        '-q:v',
        '3',
        '-f',
        'image2',
        intermediate.path,
      ]);
      await work.timeout(const Duration(seconds: 12));
      if (!await _isJPEG(intermediate)) throw AppFailure('海報轉換未生成有效圖片');
      if (await target.exists()) await target.delete();
      await intermediate.rename(target.path);
      _schedulePrune(target.parent.path, target.path);
      return target.path;
    } on TimeoutException {
      await executor.cancel();
      try {
        await work?.timeout(const Duration(seconds: 5));
      } catch (_) {}
      throw AppFailure('海報轉換超時，請重試');
    } finally {
      for (final file in [if (input != original) File(input), intermediate]) {
        try {
          if (await file.exists()) await file.delete();
        } on FileSystemException {
          continue;
        }
      }
    }
  }

  static Future<void> _pruneInBackground(String directory, String keep) =>
      Isolate.run(() => _prune(Directory(directory), keep));

  static void _prune(Directory directory, String keep) {
    final entries = <(File, FileStat)>[];
    var size = 0;
    for (final entry in directory.listSync(followLinks: false)) {
      if (entry is! File) continue;
      final stat = entry.statSync();
      if (entry.path.endsWith('.part')) {
        if (DateTime.now().difference(stat.modified) >
            const Duration(minutes: 1)) {
          entry.deleteSync();
        }
      } else if (entry.path.endsWith('.jpg')) {
        entries.add((entry, stat));
        size += stat.size;
      }
    }
    entries.sort((a, b) => a.$2.modified.compareTo(b.$2.modified));
    var count = entries.length;
    for (final entry in entries) {
      if (count <= 1000 && size <= 96 * 1024 * 1024) break;
      if (entry.$1.path == keep) continue;
      entry.$1.deleteSync();
      count--;
      size -= entry.$2.size;
    }
  }
}
