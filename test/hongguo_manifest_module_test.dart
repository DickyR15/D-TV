import 'dart:convert';
import 'dart:io';
import 'package:flutter/services.dart';
import 'package:path/path.dart' as p;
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

class MissingHongguoAssets extends CachingAssetBundle {
  @override
  Future<ByteData> load(String key) async => throw StateError('missing asset');
}

void main() {
  test('installer rejects arbitrary bytes before creating module directory', () async {
    final root = await Directory.systemTemp.createTemp('dtv-install-test-');
    try {
      final target = Directory(hongguoManifestLocalDirectory(root));
      expect(() => installHongguoManifestLocalPair(target,
        Uint8List.fromList(utf8.encode(jsonEncode(fixture()))),
        Uint8List.fromList(utf8.encode('module.exports = {};'))), throwsFormatException);
      expect(await target.exists(), isFalse);
    } finally {
      await root.delete(recursive: true);
    }
  });
  test('failed verification preserves existing local file', () async {
    final root = await Directory.systemTemp.createTemp('dtv-install-test-');
    try {
      final target = await Directory(hongguoManifestLocalDirectory(root)).create(recursive: true);
      final original = await File(p.join(target.path, 'manifest.json')).writeAsString('existing');
      expect(() => installHongguoManifestLocalPair(target, Uint8List(1), Uint8List(1)), throwsFormatException);
      expect(await original.readAsString(), 'existing');
      expect(await File(p.join(target.path, 'main.js')).exists(), isFalse);
    } finally {
      await root.delete(recursive: true);
    }
  });
  group('module availability diagnostics', () {
    late Directory root;
    late Directory local;
    final checks = <String>[];
    final statuses = <String>[];
    setUp(() async {
      root = await Directory.systemTemp.createTemp('dtv-module-test-');
      local = await Directory(hongguoManifestLocalDirectory(root)).create(recursive: true);
      checks.clear();
      statuses.clear();
    });
    tearDown(() async => root.delete(recursive: true));
    Future<HongguoManifestModule?> read() => readHongguoManifestModule(
      bundle: MissingHongguoAssets(), localRoot: root,
      onStatus: statuses.add,
      onDiagnostic: (origin, status) => checks.add('$origin:$status'),
    );
    test('absent private files are distinguished from invalid files', () async {
      expect(await read(), isNull);
      expect(statuses, ['missing']);
      expect(checks, ['bundled:unavailable', 'local:missing']);
    });
    test('one local file is an incomplete pair', () async {
      await File(p.join(local.path, 'manifest.json')).writeAsString(jsonEncode(fixture()));
      expect(await read(), isNull);
      expect(statuses, ['invalid']);
      expect(checks, ['bundled:unavailable', 'local:incomplete_pair']);
    });
    test('unverified local pair remains rejected', () async {
      await File(p.join(local.path, 'manifest.json')).writeAsString(jsonEncode(fixture()));
      await File(p.join(local.path, 'main.js')).writeAsString('module.exports = {};');
      expect(await read(), isNull);
      expect(statuses, ['invalid']);
      expect(checks, ['bundled:unavailable', 'local:invalid']);
    });
  });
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
