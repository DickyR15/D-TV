import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:flutter/services.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'ranking_models.dart';
import 'ui_localization.dart';

const hongguoManifestVersion = '1.0.9';
const hongguoManifestDigest =
    'b77146a314157ad9a2f7238b42151eec165ca34c439df27078d908bccd01c5da';
const hongguoMainDigest =
    '0feea9eddcda0d1b662daa3d38e29d70db88f78d7d1b2771dbd07b8afae0e4df';
const hongguoManifestAsset = 'assets/hongguo/manifest.json';
const hongguoMainAsset = 'assets/hongguo/main.js';

const hongguoManifestExports = {
  'categories', 'validCategory', 'catalogPage', 'search', 'detail',
  'resolveMedia', 'suggestions', 'validRecommendation', 'recommendations',
  'danmakuIds', 'danmaku', 'devices', 'rankingPage', 'seasons',
  'coverAddress', 'needsExtraMetadata', 'extraMetadata',
  'catalogState', 'restoreCatalogState',
};

/// Data-only description of the synchronous manifest module. No script,
/// signing material, executable host or API destinations are exposed.
class HongguoManifestModule {
  const HongguoManifestModule({
    required this.version,
    required this.capabilities,
    required this.boards,
    required this.bundled,
    this.offlineScript,
  });
  final String version;
  final Set<String> capabilities;
  final List<RankingBoard> boards;
  final bool bundled;
  final String? offlineScript;

  static const _capabilities = {
    'search', 'suggestions', 'recommendations', 'danmaku', 'devices',
    'rankings', 'seasons', 'cover', 'metadata', 'catalogState',
  };

  /// Parse an already authenticated manifest. Metadata is not authority
  /// to contact hosts, execute scripts or resolve playback.
  static HongguoManifestModule parseManifest(String raw, {required bool bundled}) {
    if (utf8.encode(raw).length > 16 * 1024) {
      throw const FormatException('紅果 manifest 過大');
    }
    final value = jsonDecode(raw);
    if (value is! Map || value['id'] != 'hongguo' ||
        value['version'] != hongguoManifestVersion ||
        value['runtime'] != 'js' || value['api'] != 1 ||
        value['adult'] != false || value['continuousFeed'] != true) {
      throw const FormatException('紅果 manifest 版本或規格不符');
    }
    final capabilities = value['capabilities'];
    if (capabilities is! List ||
        capabilities.any((v) => v is! String) ||
        capabilities.length != _capabilities.length ||
        !capabilities.toSet().containsAll(_capabilities)) {
      throw const FormatException('紅果 manifest 功能清單不符');
    }
    final rankings = value['rankings'];
    if (rankings is! List || rankings.length != 4) {
      throw const FormatException('紅果 manifest 排行榜格式不符');
    }
    final seen = <String>{};
    final boards = <RankingBoard>[];
    String text(Object? value, int max) {
      if (value is! String || value.trim().isEmpty || value.length > max ||
          RegExp(r'[\x00-\x1f\x7f]').hasMatch(value)) {
        throw const FormatException('紅果 manifest 文字無效');
      }
      return uiTraditional(value);
    }
    for (final row in rankings) {
      if (row is! Map || row['id'] is! String ||
          RankingBoard.sourceForID(row['id'] as String) != 'hongguo' ||
          !seen.add(row['id'] as String)) {
        throw const FormatException('紅果 manifest 排行榜識別不符');
      }
      boards.add(RankingBoard(id: row['id'] as String, source: 'hongguo',
          name: text(row['name'], 80), description: text(row['description'], 200)));
    }
    return HongguoManifestModule(
      version: hongguoManifestVersion,
      capabilities: Set.unmodifiable(capabilities.cast<String>()),
      boards: List.unmodifiable(boards),
      bundled: bundled,
    );
  }

  /// Both exact original files are required. Never trust a manifest's
  /// self-declared hosts or a script digest supplied by the manifest itself.
  static HongguoManifestModule verify(Uint8List manifest, Uint8List script,
      {required bool bundled}) {
    if (manifest.isEmpty || manifest.length > 16 * 1024 ||
        script.isEmpty || script.length > 512 * 1024 ||
        sha256.convert(manifest).toString() != hongguoManifestDigest ||
        sha256.convert(script).toString() != hongguoMainDigest) {
      throw const FormatException('紅果 1.0.9 雙檔 SHA-256 不符');
    }
    final info = parseManifest(utf8.decode(manifest), bundled: bundled);
    return HongguoManifestModule(version: info.version,
      capabilities: info.capabilities, boards: info.boards, bundled: bundled,
      offlineScript: utf8.decode(script));
  }
}

String hongguoManifestLocalDirectory(Directory root) =>
    p.join(root.path, 'modules', 'hongguo');

Future<String> hongguoManifestDirectory() async =>
    hongguoManifestLocalDirectory(await getApplicationSupportDirectory());

Future<HongguoManifestModule?> readHongguoManifestModule({
  AssetBundle? bundle,
  Directory? localRoot,
  void Function(String status)? onStatus,
  void Function(String origin, String status)? onDiagnostic,
}) async {
  var status = 'missing';
  try {
    final assets = bundle ?? rootBundle;
    final manifest = await assets.load(hongguoManifestAsset);
    final script = await assets.load(hongguoMainAsset);
    final verified = HongguoManifestModule.verify(
        manifest.buffer.asUint8List(manifest.offsetInBytes, manifest.lengthInBytes),
        script.buffer.asUint8List(script.offsetInBytes, script.lengthInBytes),
        bundled: true);
    onDiagnostic?.call('bundled', 'verified');
    onStatus?.call('verified');
    return verified;
  } on FormatException {
    status = 'invalid';
    onDiagnostic?.call('bundled', 'invalid');
  } catch (_) {
    onDiagnostic?.call('bundled', 'unavailable');
  }
  try {
    final root = localRoot ?? await getApplicationSupportDirectory();
    var directory = hongguoManifestLocalDirectory(root);
    // Read legacy manual installations when the canonical pair is absent.
    if (FileSystemEntity.typeSync(p.join(directory, 'manifest.json'), followLinks: false) == FileSystemEntityType.notFound &&
        FileSystemEntity.typeSync(p.join(directory, 'main.js'), followLinks: false) == FileSystemEntityType.notFound) {
      final legacy = p.join(root.path, 'D TV', 'modules', 'hongguo');
      if (FileSystemEntity.typeSync(p.join(legacy, 'manifest.json'), followLinks: false) != FileSystemEntityType.notFound ||
          FileSystemEntity.typeSync(p.join(legacy, 'main.js'), followLinks: false) != FileSystemEntityType.notFound) {
        directory = legacy;
      }
    }
    final manifest = File(p.join(directory, 'manifest.json'));
    final script = File(p.join(directory, 'main.js'));
    final m = await FileSystemEntity.type(manifest.path, followLinks: false);
    final s = await FileSystemEntity.type(script.path, followLinks: false);
    if (m == FileSystemEntityType.notFound && s == FileSystemEntityType.notFound) {
      onDiagnostic?.call('local', 'missing');
    } else {
      if (m == FileSystemEntityType.notFound || s == FileSystemEntityType.notFound) {
        onDiagnostic?.call('local', 'incomplete_pair');
        onStatus?.call('invalid');
        return null;
      }
      if (m != FileSystemEntityType.file || s != FileSystemEntityType.file ||
          await manifest.length() > 16 * 1024 || await script.length() > 512 * 1024) {
        throw const FormatException('紅果 1.0.9 雙檔缺失或格式無效');
      }
      final verified = HongguoManifestModule.verify(await manifest.readAsBytes(),
          await script.readAsBytes(), bundled: false);
      onDiagnostic?.call('local', 'verified');
      onStatus?.call('verified');
      return verified;
    }
  } on FormatException {
    status = 'invalid';
    onDiagnostic?.call('local', 'invalid');
  } catch (_) {
    status = 'read_failed';
    onDiagnostic?.call('local', 'read_failed');
  }
  onStatus?.call(status);
  return null;
}

// Install only the exact, already approved pair. Do not overwrite existing
// files (including partial or invalid pairs), links, or unrelated data.
// Small bounded writes are synchronous to keep the in-process commit together.
void installHongguoManifestLocalPair(
    Directory directory, Uint8List manifest, Uint8List script) {
  HongguoManifestModule.verify(manifest, script, bundled: false);
  final kind = FileSystemEntity.typeSync(directory.path, followLinks: false);
  if (kind != FileSystemEntityType.notFound && kind != FileSystemEntityType.directory) {
    throw const FormatException('模組資料夾不是一般目錄');
  }
  final targets = [
    File(p.join(directory.path, 'manifest.json')),
    File(p.join(directory.path, 'main.js')),
  ];
  if (targets.any((file) => FileSystemEntity.typeSync(file.path, followLinks: false)
      != FileSystemEntityType.notFound)) {
    throw const FormatException('本機已有模組檔案，請先備份並移除舊雙檔；未覆寫任何資料');
  }
  directory.createSync(recursive: true);
  final created = <File>[];
  try {
    for (var i = 0; i < targets.length; i++) {
      final file = targets[i];
      file.createSync(exclusive: true);
      created.add(file);
      file.writeAsBytesSync(i == 0 ? manifest : script, flush: true);
    }
  } catch (_) {
    for (final file in created.reversed) {
      try { file.deleteSync(); } catch (_) {}
    }
    rethrow;
  }
}
