import 'dart:convert';
import 'dart:typed_data';

import 'source_module_import.dart';

/// A declarative CommonJS-shaped data file, not executable JavaScript.
/// Only user-provided, direct HTTPS media URLs are accepted.
class DirectSourceEntry {
  const DirectSourceEntry(this.title, this.url);
  final String title;
  final Uri url;
}

class DirectSourceManifest {
  const DirectSourceManifest(this.id, this.version, this.entries);
  final String id;
  final String version;
  final List<DirectSourceEntry> entries;

  static DirectSourceManifest parse(Uint8List bytes) {
    if (bytes.isEmpty || bytes.length > sourceModuleImportLimit) {
      throw const FormatException('片源清單大小不符');
    }
    final source = utf8.decode(bytes).trim();
    final match = RegExp(r'^module\.exports\s*=\s*([\s\S]+);$').firstMatch(source);
    if (match == null) throw const FormatException('不支援執行式 JS；僅接受 D-TV 直接串流清單');
    final root = jsonDecode(match.group(1)!);
    if (root is! Map<String, dynamic> ||
        root.keys.toSet().difference({'format', 'id', 'version', 'items'}).isNotEmpty ||
        root['format'] != 'dtv-direct-v1') {
      throw const FormatException('不支援的直接串流清單格式');
    }
    final id = root['id'];
    final version = root['version'];
    final items = root['items'];
    final token = RegExp(r'^[A-Za-z0-9_.-]{1,80}$');
    if (id is! String || !token.hasMatch(id) ||
        version is! String || !token.hasMatch(version) ||
        items is! List || items.isEmpty || items.length > 100) {
      throw const FormatException('片源識別、版本或項目數無效');
    }
    final entries = <DirectSourceEntry>[];
    for (final item in items) {
      if (item is! Map<String, dynamic> ||
          item.keys.toSet().difference({'title', 'url'}).isNotEmpty) {
        throw const FormatException('只接受標題與直接網址');
      }
      final title = item['title'];
      final raw = item['url'];
      if (title is! String || title.trim().isEmpty || title.length > 200 ||
          raw is! String || raw.length > 2048) {
        throw const FormatException('影片標題或網址無效');
      }
      final url = Uri.tryParse(raw);
      if (url == null || url.scheme != 'https' || url.userInfo.isNotEmpty ||
          url.hasQuery || url.hasFragment || url.hasPort ||
          !RegExp(r'^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$').hasMatch(url.host) ||
          url.host.endsWith('.local') || url.host.endsWith('.localhost') ||
          !RegExp(r'\.(mp4|m3u8)$', caseSensitive: false).hasMatch(url.path)) {
        throw const FormatException('只接受不含權杖或帳密的 HTTPS MP4／M3U8 直接網址');
      }
      entries.add(DirectSourceEntry(title.trim(), url));
    }
    return DirectSourceManifest(id, version, List.unmodifiable(entries));
  }
}
