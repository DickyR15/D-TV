import 'dart:convert';
import 'dart:typed_data';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/hongguo_manifest_module.dart';

Map<String, dynamic> fixture() => {
  'id': 'hongguo', 'version': '1.0.9', 'runtime': 'js', 'api': 1,
  'adult': false, 'continuousFeed': true,
  'capabilities': ['search', 'suggestions', 'recommendations', 'danmaku',
    'devices', 'rankings', 'seasons', 'cover', 'metadata', 'catalogState'],
  'rankings': [
    for (final id in ['hongguo-hot', 'hongguo-real', 'hongguo-comic', 'hongguo-ai'])
      {'id': id, 'name': '測試榜單', 'description': '測試資料'},
  ],
};

void main() {
  test('manifest API 1 metadata is mapped to D-TV ranking boards', () {
    final info = HongguoManifestModule.parseManifest(jsonEncode(fixture()), bundled: false);
    expect(info.version, '1.0.9');
    expect(info.capabilities.length, 10);
    expect(info.boards.length, 4);
    expect(info.boards.every((b) => b.source == 'hongguo'), isTrue);
    expect(info.bundled, isFalse);
  });
  test('unknown version, capability or board cannot change the pinned contract', () {
    for (final bad in [
      {...fixture(), 'version': '1.0.10'},
      {...fixture(), 'api': 2},
      {...fixture(), 'capabilities': ['search']},
      {...fixture(), 'rankings': List.filled(4, {'id': 'hongguo-hot', 'name': '測試', 'description': '測試'})},
    ]) {
      expect(() => HongguoManifestModule.parseManifest(jsonEncode(bad), bundled: false),
        throwsFormatException);
    }
  });
  test('valid metadata is insufficient to authenticate arbitrary script bytes', () {
    expect(() => HongguoManifestModule.verify(
      Uint8List.fromList(utf8.encode(jsonEncode(fixture()))),
      Uint8List.fromList(utf8.encode('module.exports = {};')), bundled: false),
      throwsFormatException);
  });
}
