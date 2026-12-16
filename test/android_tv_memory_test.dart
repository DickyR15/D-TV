import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/android_tv_memory.dart';

void main() {
  test('2 GB Android TV trims Embed cache but preserves Copy settings', () {
    final memory = AndroidTvMemory.fromPlatform({
      'totalBytes': 2 * 1024 * AndroidTvMemory.mib,
      'availableBytes': 500 * AndroidTvMemory.mib,
      'pssBytes': 240 * AndroidTvMemory.mib,
    });
    expect(memory.constrained, isTrue);
    expect(memory.demuxerBytes(embed: true), 12 * AndroidTvMemory.mib);
    expect(memory.backBytes(embed: true), 2 * AndroidTvMemory.mib);
    expect(memory.demuxerBytes(embed: false), 4 * AndroidTvMemory.mib);
    expect(memory.suppressSpeculativePreload, isFalse);
  });

  test('actual memory pressure suppresses speculative preload', () {
    const memory = AndroidTvMemory(lowMemory: true);
    expect(memory.suppressSpeculativePreload, isTrue);
    expect(memory.demuxerBytes(embed: true), 8 * AndroidTvMemory.mib);
  });

  test('unknown or ample memory retains established default', () {
    for (final memory in [
      const AndroidTvMemory(),
      const AndroidTvMemory(totalBytes: 4 * 1024 * AndroidTvMemory.mib),
    ]) {
      expect(memory.constrained, isFalse);
      expect(memory.demuxerBytes(embed: true), 16 * AndroidTvMemory.mib);
      expect(memory.backBytes(embed: true), 4 * AndroidTvMemory.mib);
    }
  });
}
