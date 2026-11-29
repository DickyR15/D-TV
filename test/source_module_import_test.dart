import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/source_module_import.dart';

void main() {
  test('imports metadata without executing JavaScript', () {
    final bytes = Uint8List.fromList(utf8.encode(
      'const meta = {id: "hongguo", version: "1.1.0-dev.23"}; '
      'throw Error("must not execute"); module.exports = {};',
    ));
    final result = ImportedSourceModule.inspect(bytes);
    expect(result.sourceId, 'hongguo');
    expect(result.targetsBuiltInHongguo, isTrue);
    expect(result.version, '1.1.0-dev.23');
    expect(result.interface, contains('CatPawOpen'));
    expect(result.digest.length, 64);
    expect(result.size, bytes.length);
  });
  test('reports host dependency hints without running imported JavaScript', () {
    final bytes = Uint8List.fromList(utf8.encode(
      'const meta = {id: "sample", version: "1"}; '
      'async function home(){await fetch("https://example.invalid"); html.parse("");}',
    ));
    expect(ImportedSourceModule.inspect(bytes).hostHints,
        ['Fetch 網路請求', 'HTML DOM 解析']);
  });
  test('rejects empty, oversized and invalid UTF-8 files', () {
    for (final bytes in [
      Uint8List(0), Uint8List(sourceModuleImportLimit + 1),
      Uint8List.fromList([255]), Uint8List.fromList([0]),
    ]) {
      expect(() => ImportedSourceModule.inspect(bytes), throwsFormatException);
    }
  });
}
