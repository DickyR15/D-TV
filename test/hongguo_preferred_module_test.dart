import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/source_module_import.dart';

void main() {
  ImportedSourceModule item(String id, String digest) => ImportedSourceModule(
    digest: digest, sourceId: id, version: '1.1.0-dev.23',
    interface: 'CommonJS', size: 451839,
  );
  test('startup defaults to verified installed JS and preserves explicit native', () {
    expect(hongguoStartupSelection(null, installed: true), preferredHongguoModuleDigest);
    expect(hongguoStartupSelection('old', installed: true), preferredHongguoModuleDigest);
    expect(hongguoStartupSelection(nativeHongguoPlaybackSelection, installed: true), nativeHongguoPlaybackSelection);
    expect(hongguoStartupSelection(preferredHongguoModuleDigest, installed: false), isNull);
    expect(hongguoStartupSelection(null, installed: false), isNull);
  });
  test('only the exact local supplied source qualifies for automatic selection', () {
    expect(isPreferredHongguoModule(item('hongguo', preferredHongguoModuleDigest)), isTrue);
    expect(isPreferredHongguoModule(item('other', preferredHongguoModuleDigest)), isFalse);
    expect(isPreferredHongguoModule(item('hongguo', 'other')), isFalse);
    expect(nativeHongguoPlaybackSelection, 'native');
  });
}
