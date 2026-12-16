/// Android reports usable physical RAM, not the advertised storage capacity.
/// Missing diagnostics leave the established playback profile unchanged.
class AndroidTvMemory {
  const AndroidTvMemory({
    this.totalBytes = 0,
    this.availableBytes = 0,
    this.pssBytes = 0,
    this.lowMemory = false,
    this.lowRamDevice = false,
  });

  factory AndroidTvMemory.fromPlatform(Map<String, dynamic> data) =>
      AndroidTvMemory(
        totalBytes: (data['totalBytes'] as num?)?.toInt() ?? 0,
        availableBytes: (data['availableBytes'] as num?)?.toInt() ?? 0,
        pssBytes: (data['pssBytes'] as num?)?.toInt() ?? 0,
        lowMemory: data['lowMemory'] == true,
        lowRamDevice: data['lowRamDevice'] == true,
      );

  static const mib = 1024 * 1024;
  final int totalBytes;
  final int availableBytes;
  final int pssBytes;
  final bool lowMemory;
  final bool lowRamDevice;

  bool get constrained =>
      lowRamDevice || (totalBytes > 0 && totalBytes <= 2 * 1024 * mib);

  // Do not reduce quality or force a different hardware decoder. Keep the
  // existing Copy limits, which are already small; only trim Embed's larger
  // cache on constrained devices, and further under actual memory pressure.
  int demuxerBytes({required bool embed}) =>
      (embed ? (lowMemory ? 8 : (constrained ? 12 : 16)) : 4) * mib;

  int backBytes({required bool embed}) =>
      (embed ? (constrained || lowMemory ? 2 : 4) : 1) * mib;

  bool get suppressSpeculativePreload => lowMemory;
  String get mode => lowMemory
      ? '記憶體壓力保護'
      : constrained
      ? '低記憶體最佳化'
      : totalBytes > 0
      ? '標準模式'
      : '未偵測';
  String get summary {
    String mb(int value) => value > 0 ? '${value ~/ mib} MiB' : '未知';
    return '效能模式：$mode\n'
        '總記憶體：${mb(totalBytes)} · 可用：${mb(availableBytes)}\n'
        'D-TV PSS：${mb(pssBytes)}';
  }
}
