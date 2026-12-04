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

/// Validate a worker reply without treating a successful invocation as a
/// successful source catalog. Only counts are displayed, never raw script data.
int externalModuleHomeCategoryCount(Map<String, dynamic> reply) {
  if (reply['network'] != false || reply['json'] is! String) {
    throw const FormatException('離線模組測試回應無效');
  }
  final raw = reply['json'] as String;
  if (utf8.encode(raw).length > 256 * 1024) {
    throw const FormatException('模組回應超過上限');
  }
  final value = jsonDecode(raw);
  if (value is! Map<String, dynamic> || value['class'] is! List) {
    throw const FormatException('模組未回傳有效的首頁分類');
  }
  final categories = value['class'] as List;
  final ids = <String>{};
  for (final category in categories) {
    if (category is! Map ||
        category['type_id'] is! String ||
        category['type_name'] is! String ||
        (category['type_id'] as String).trim().isEmpty ||
        (category['type_id'] as String).length > 256 ||
        (category['type_name'] as String).trim().isEmpty ||
        (category['type_name'] as String).length > 256 ||
        !ids.add(category['type_id'] as String)) {
      throw const FormatException('首頁分類格式不相容或識別重複');
    }
  }
  if (categories.length > 500) {
    throw const FormatException('首頁分類數量超過上限');
  }
  return categories.length;
}

/// A local update must keep a known source identity and change the digest.
/// Metadata alone does not authorize execution or transfer trust to new bytes.
void validateExternalModuleUpdate(
  ImportedSourceModule previous,
  ImportedSourceModule next,
) {
  if (previous.targetsBuiltInHongguo || next.targetsBuiltInHongguo ||
      previous.sourceId == '未知' || next.sourceId == '未知' ||
      previous.sourceId != next.sourceId) {
    throw const FormatException('更新檔的片源識別不符或未知');
  }
  if (previous.digest == next.digest) {
    throw const FormatException('模組內容未變更');
  }
}

/// Only explicit, public GitHub Raw HTTPS JS URLs are supported by this
/// first remote-import transport. Never treat a URL as execution permission.
Uri externalModuleImportUri(String input) {
  final uri = Uri.tryParse(input.trim());
  if (uri == null || uri.scheme != 'https' ||
      uri.host != 'raw.githubusercontent.com' || uri.userInfo.isNotEmpty ||
      (uri.hasPort && uri.port != 443) || uri.hasQuery || uri.hasFragment ||
      uri.pathSegments.length < 4 ||
      uri.pathSegments.any((part) => part.isEmpty || part == '.' || part == '..') ||
      !uri.path.toLowerCase().endsWith('.js')) {
    throw const FormatException('請輸入公開 GitHub Raw 的 HTTPS JS 檔案網址');
  }
  return uri;
}

/// Enforce the byte limit while reading, including chunked responses.
Future<Uint8List> readExternalModuleBytes(Stream<List<int>> chunks) async {
  final bytes = BytesBuilder(copy: true);
  await for (final chunk in chunks) {
    if (chunk.length > sourceModuleImportLimit - bytes.length) {
      throw const FormatException('片源檔案超過 512 KiB');
    }
    bytes.add(chunk);
  }
  if (bytes.isEmpty) throw const FormatException('片源檔案是空的');
  return bytes.takeBytes();
}

/// A bounded, display-only catalog projection. Never expose player URLs,
/// headers, HTML or episode tokens returned by an untrusted script.
class ExternalModulePreviewItem {
  const ExternalModulePreviewItem(this.id, this.name);
  final String id;
  final String name;
}

List<ExternalModulePreviewItem> externalModulePreviewItems(
  Map<String, dynamic> reply, String method,
) {
  if (!const {'home', 'homeVod', 'category', 'search', 'detail'}.contains(method) ||
      reply['network'] != false || reply['json'] is! String) {
    throw const FormatException('離線模組預覽回應無效');
  }
  final raw = reply['json'] as String;
  if (utf8.encode(raw).length > 256 * 1024) {
    throw const FormatException('模組回應超過上限');
  }
  final value = jsonDecode(raw);
  final home = method == 'home';
  if (value is! Map<String, dynamic>) {
    throw const FormatException('模組未回傳有效資料');
  }
  final rows = value[home ? 'class' : 'list'];
  if (rows is! List || rows.length > 500) {
    throw const FormatException('模組清單格式不相容或超過上限');
  }
  final ids = <String>{};
  final items = <ExternalModulePreviewItem>[];
  for (final row in rows) {
    if (row is! Map) throw const FormatException('模組清單項目無效');
    final id = row[home ? 'type_id' : 'vod_id'];
    final name = row[home ? 'type_name' : 'vod_name'];
    if (id is! String || name is! String || id.trim().isEmpty ||
        name.trim().isEmpty || id.length > 256 || name.length > 256 ||
        !ids.add(id)) {
      throw const FormatException('模組識別或名稱無效');
    }
    items.add(ExternalModulePreviewItem(id, name));
  }
  return List.unmodifiable(items);
}

List<dynamic> externalModulePreviewArgs(String method, String input) {
  final value = input.trim();
  if (value.length > 256) throw const FormatException('測試參數過長');
  switch (method) {
    case 'home':
    case 'homeVod':
      return const [];
    case 'category':
      if (value.isNotEmpty) return [value, '1', false, <String, dynamic>{}];
      break;
    case 'search':
      if (value.isNotEmpty) return [value, false, '1'];
      break;
    case 'detail':
      if (value.isNotEmpty) return [value];
  }
  throw const FormatException('請輸入有效分類、關鍵字或影片識別');
}
