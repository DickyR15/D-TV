import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/source_module_import.dart';

void main() {
  test('offline metadata preview projects only IDs and names', () {
    final home = externalModulePreviewItems({
      'network': false, 'json': '{"class":[{"type_id":"c","type_name":"分類"}]}',
    }, 'home');
    expect(home.single.id, 'c');
    expect(home.single.name, '分類');
    for (final method in ['homeVod', 'category', 'search', 'detail']) {
      final items = externalModulePreviewItems({
        'network': false,
        'json': '{"list":[{"vod_id":"v","vod_name":"片名","vod_play_url":"not exposed"}]}',
      }, method);
      expect(items.single.id, 'v');
      expect(items.single.name, '片名');
    }
    for (final raw in ['{}', '{"list":[{}]}', '{"list":[{"vod_id":1,"vod_name":"片名"}]}',
      '{"list":[{"vod_id":"v","vod_name":"甲"},{"vod_id":"v","vod_name":"乙"}]}']) {
      expect(() => externalModulePreviewItems({'network': false, 'json': raw}, 'search'),
          throwsFormatException);
    }
    expect(() => externalModulePreviewItems({'network': true, 'json': '{"list":[]}'}, 'search'),
        throwsFormatException);
    expect(() => externalModulePreviewItems({'network': false, 'json': '{"list":[]}'}, 'play'),
        throwsFormatException);
  });

  test('CatPaw home and detail shapes share display-only validation', () {
    const category = '{"type_id":"c","type_name":"分類"}';
    for (final key in ['class', 'classes']) {
      final reply = {'network': false, 'json': '{"$key":[$category]}'};
      expect(externalModuleHomeCategoryCount(reply), 1);
      expect(externalModulePreviewItems(reply, 'home').single.id, 'c');
    }
    const row = '{"vod_id":"1234567890123456789","vod_name":"測試","vod_play_url":"ignored"}';
    for (final raw in [row, '{"vod":$row}', '{"list":[$row]}']) {
      final items = externalModulePreviewItems(
          {'network': false, 'json': raw}, 'detail');
      expect(items.single.id, '1234567890123456789');
      expect(items.single.name, '測試');
    }
    for (final raw in [
      '{"vod":$row,"list":[$row]}',
      '{"list":[$row,$row]}',
      '{"list":[]}', '{"vod":null}', '{}',
      '{"vod_id":"v","vod_name":"測試","vod":$row}',
    ]) {
      expect(() => externalModulePreviewItems(
          {'network': false, 'json': raw}, 'detail'), throwsFormatException);
    }
    expect(() => externalModuleHomeCategoryCount({
      'network': false, 'json': '{"class":[],"classes":[]}',
    }), throwsFormatException);
    expect(() => externalModulePreviewItems({
      'network': true, 'json': row,
    }, 'detail'), throwsFormatException);
  });

  test('offline preview uses bounded CatVod metadata arguments', () {
    expect(externalModulePreviewArgs('home', ''), []);
    expect(externalModulePreviewArgs('homeVod', ''), []);
    expect(externalModulePreviewArgs('category', 'c'), ['c', '1', false, {}]);
    expect(externalModulePreviewArgs('search', '測試'), ['測試', false, '1']);
    expect(externalModulePreviewArgs('detail', 'v'), ['v']);
    expect(() => externalModulePreviewArgs('detail', ''), throwsFormatException);
    expect(() => externalModulePreviewArgs('play', 'v'), throwsFormatException);
  });

  test('remote import accepts only explicit GitHub Raw HTTPS JS URLs', () {
    const url = 'https://raw.githubusercontent.com/example/project/main/module.js';
    expect(externalModuleImportUri('  $url  ').toString(), url);
    for (final invalid in [
      'http://raw.githubusercontent.com/example/project/main/module.js',
      'https://github.com/example/project/blob/main/module.js',
      'https://raw.githubusercontent.com.evil.invalid/example/project/main/module.js',
      'https://user@raw.githubusercontent.com/example/project/main/module.js',
      'https://raw.githubusercontent.com:8443/example/project/main/module.js',
      '$url?token=example', '$url#fragment',
      'https://raw.githubusercontent.com/example/project/main/module.txt',
      'https://127.0.0.1/example/project/main/module.js',
    ]) {
      expect(() => externalModuleImportUri(invalid), throwsFormatException);
    }
  });

  test('remote module bytes are bounded even without content length', () async {
    expect(await readExternalModuleBytes(Stream.fromIterable([[1, 2], [3]])), [1, 2, 3]);
    expect((await readExternalModuleBytes(Stream.value(Uint8List(sourceModuleImportLimit)))).length,
        sourceModuleImportLimit);
    await expectLater(readExternalModuleBytes(Stream.fromIterable([
      Uint8List(sourceModuleImportLimit), [1],
    ])), throwsFormatException);
    await expectLater(readExternalModuleBytes(const Stream<List<int>>.empty()), throwsFormatException);
  });

  test('local module update requires a changed digest and matching known id', () {
    ImportedSourceModule module(String script) => ImportedSourceModule.inspect(
      Uint8List.fromList(utf8.encode(script)),
    );
    final original = module('const meta = {id: "sample", version: "1"};');
    final update = module('const meta = {id: "sample", version: "2"};');
    expect(() => validateExternalModuleUpdate(original, update), returnsNormally);
    for (final candidate in [
      original,
      module('const meta = {id: "different", version: "2"};'),
      module('const meta = {id: "hongguo", version: "2"};'),
      module('module.exports = {};'),
    ]) {
      expect(() => validateExternalModuleUpdate(original, candidate), throwsFormatException);
    }
    expect(() => validateExternalModuleUpdate(
      module('module.exports = {};'), module('module.exports = {home: 1};'),
    ), throwsFormatException);
  });

  test('offline home result validates category identity and network state', () {
    expect(externalModuleHomeCategoryCount({
      'network': false,
      'json': '{"class":[{"type_id":"a","type_name":"分類"}]}',
    }), 1);
    expect(externalModuleHomeCategoryCount({
      'network': false, 'json': '{"class":[]}',
    }), 0);
    for (final raw in [
      'null', '[]', '{}',
      '{"class":[{"type_id":1,"type_name":"分類"}]}',
      '{"class":[{"type_id":"a","type_name":"甲"},{"type_id":"a","type_name":"乙"}]}',
    ]) {
      expect(() => externalModuleHomeCategoryCount({
        'network': false, 'json': raw,
      }), throwsFormatException);
    }
    expect(() => externalModuleHomeCategoryCount({
      'network': true, 'json': '{"class":[]}',
    }), throwsFormatException);
  });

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
