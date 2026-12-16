import 'dart:async';
import 'dart:convert';
import 'dart:io';

/// Small private diagnostic journal. Ordinary messages are batched; dangerous
/// native operations can synchronously checkpoint before touching the decoder.
class PlaybackDiaryJournal {
  PlaybackDiaryJournal(this.file, {this.maxBytes = 256 * 1024});
  final File file;
  final int maxBytes;
  final List<String> _pending = [];
  Timer? _timer;
  File get previous => File('${file.path}.1');

  static String sanitize(String entry) {
    // Playback URLs and provider credentials must never survive as raw
    // credentials in the on-device crash journal.
    return entry
        .replaceAll(RegExp(r'https?://[^\s"<>]+', caseSensitive: false), '[URL]')
        .replaceAll(RegExp(r'\bBearer\s+[^\s,;]+', caseSensitive: false), 'Bearer [redacted]')
        .replaceAllMapped(
          RegExp(r'\b(authorization|cookie|set-cookie|token|access_token|refresh_token|password|secret|decryption[_-]?key)\s*[:=]\s*[^\s,;]+',
            caseSensitive: false),
          (m) => '${m[1]}=[redacted]',
        )
        .replaceAll(RegExp(r'[\r\n]'), ' ');
  }

  List<String> readRecent({int limit = 1000}) {
    final lines = <String>[];
    for (final candidate in [previous, file]) {
      try {
        if (!candidate.existsSync()) continue;
        final raf = candidate.openSync();
        try {
          final length = raf.lengthSync();
          final start = length > maxBytes ? length - maxBytes : 0;
          raf.setPositionSync(start);
          final bytes = raf.readSync(length - start);
          final text = utf8.decode(bytes, allowMalformed: true);
          // A process can die during append; ignore incomplete final lines.
          final records = text.split('\n');
          final first = start > 0 ? 1 : 0;
          final end = records.length - 1;
          if (end > first) {
            lines.addAll(records.sublist(first, end)
                .where((line) => line.trim().isNotEmpty));
          }
        } finally {
          raf.closeSync();
        }
      } on FileSystemException {
        // The app must still start on full, unavailable, or locked storage.
      }
    }
    return lines.skip(lines.length > limit ? lines.length - limit : 0).toList();
  }

  // Remove an incomplete tail left by a killed process before appending
  // another session. The bounded file is never read at unbounded size.
  void repairIncompleteTail() {
    try {
      if (!file.existsSync() || file.lengthSync() == 0) return;
      final raf = file.openSync();
      int? truncateAt;
      try {
        final length = raf.lengthSync();
        final start = length > maxBytes ? length - maxBytes : 0;
        raf.setPositionSync(start);
        final bytes = raf.readSync(length - start);
        if (bytes.isNotEmpty && bytes.last != 10) {
          final last = bytes.lastIndexOf(10);
          truncateAt = last < 0 ? 0 : start + last + 1;
        }
      } finally {
        raf.closeSync();
      }
      if (truncateAt != null) {
        final writer = file.openSync(mode: FileMode.append);
        try {
          writer.truncateSync(truncateAt);
        } finally {
          writer.closeSync();
        }
      }
    } on FileSystemException {}
  }

  void append(String entry, {bool checkpoint = false}) {
    final safe = sanitize(entry);
    _pending.add(safe.length > 8192 ? safe.substring(0, 8192) : safe);
    if (checkpoint || _pending.length >= 32) {
      flush(durable: checkpoint);
    } else {
      _timer ??= Timer(const Duration(seconds: 1), flush);
    }
  }

  void flush({bool durable = false}) {
    _timer?.cancel();
    _timer = null;
    if (_pending.isEmpty) return;
    final payload = utf8.encode('${_pending.join('\n')}\n');
    _pending.clear();
    try {
      file.parent.createSync(recursive: true);
      if (file.existsSync() && file.lengthSync() + payload.length > maxBytes) {
        if (previous.existsSync()) previous.deleteSync();
        file.renameSync(previous.path);
      }
      final bytes = payload.length > maxBytes
          ? payload.sublist(payload.length - maxBytes)
          : payload;
      file.writeAsBytesSync(bytes, mode: FileMode.append, flush: durable);
    } on FileSystemException {
      // Diagnostics must not block video playback or grow unbounded in RAM.
    }
  }

  void clear() {
    _timer?.cancel();
    _timer = null;
    _pending.clear();
    for (final candidate in [previous, file]) {
      try {
        if (candidate.existsSync()) candidate.deleteSync();
      } on FileSystemException {}
    }
  }

  void close() => flush(durable: true);
}
