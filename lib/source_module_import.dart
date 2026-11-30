import 'dart:convert';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';

const sourceModuleImportLimit = 512 * 1024;

/// Exact locally supplied no-login Hongguo 1.1.0-dev.23 file. Never fetch a different
/// upstream version or publish the locally supplied configuration.
const preferredHongguoModuleDigest =
    'b6d0f5fa3fc20a6dd0df66fb3ff86b870a0bfff0ff64378533701db7193dc2cd';
const nativeHongguoPlaybackSelection = 'native';

/// Missing bytes cannot activate a resolver. A deliberately selected native
/// mode remains sticky; a missing/obsolete JS selection may recover when
/// the exact pinned module is installed again.
String? hongguoStartupSelection(String? saved, {required bool installed}) {
  if (saved == nativeHongguoPlaybackSelection) return saved;
  return installed ? preferredHongguoModuleDigest : null;
}

bool isPreferredHongguoModule(ImportedSourceModule item) =>
    item.targetsBuiltInHongguo && item.digest == preferredHongguoModuleDigest;

/// Static metadata only; never execute or compile an imported script.
class ImportedSourceModule {
  const ImportedSourceModule({
    required this.digest,
    required this.sourceId,
    required this.version,
    required this.interface,
    required this.size,
    this.hostHints = const [],
  });

  final String digest;
  final String sourceId;
  final String version;
  final String interface;
  final int size;
  final List<String> hostHints;

  /// Display-only replacement intent; never grants execution permission.
  bool get targetsBuiltInHongguo => sourceId.toLowerCase() == 'hongguo';

  static ImportedSourceModule inspect(Uint8List bytes) {
    if (bytes.isEmpty || bytes.length > sourceModuleImportLimit) {
      throw const FormatException('片源檔必須介於 1 byte 與 512 KiB');
    }
    final script = utf8.decode(bytes);
    if (script.contains('\u0000')) {
      throw const FormatException('片源檔不是有效的文字檔');
    }
    // Display hints only. These fields are untrusted and never authorize code.
    final prefix = script.length > 8192 ? script.substring(0, 8192) : script;
    String field(String name) {
      final match = RegExp(
        '\\b$name\\s*:\\s*["\\\']([A-Za-z0-9_.-]{1,80})["\\\']',
      ).firstMatch(prefix);
      return match?.group(1) ?? '未知';
    }
    final cat = script.contains('CatPawOpen') ||
        script.contains('CatVodOpen') ||
        script.contains('module.exports');
    return ImportedSourceModule(
      digest: sha256.convert(bytes).toString(),
      sourceId: field('id'),
      version: field('version'),
      interface: cat ? 'CatPawOpen / CatVodOpen 或 CommonJS' :
          script.contains('resolveMedia') ? 'D-TV 介面候選' : '未知 JavaScript 介面',
      size: bytes.length,
      hostHints: List.unmodifiable([
        if (RegExp(r"\bfetch\s*\(").hasMatch(script)) "Fetch 網路請求",
        if (RegExp(r"\bhtml\s*\.\s*parse\b").hasMatch(script)) "HTML DOM 解析",
        if (RegExp(r"\b(require|Buffer|crypto)\b").hasMatch(script)) "外部函式庫或密碼學介面",
      ]),
    );
  }
}
