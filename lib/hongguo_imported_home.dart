import 'dart:convert';

import 'models.dart';
import 'ui_localization.dart';

/// Only the public, offline home() category result can be adopted.
/// Preserve the existing native category IDs and all playback permissions.
class HongguoImportedHome {
  const HongguoImportedHome(this.digest, this.version, this.categories);
  final String digest;
  final String version;
  final List<CatalogCategory> categories;

  static const _aliases = {
    'real-drama': 'short_play',
    'comic-drama': 'comic_series',
    'ai-drama': 'ai_series',
  };

  factory HongguoImportedHome.fromHome(String digest, String version, String raw) {
    if (!RegExp(r'^[a-f0-9]{64}$').hasMatch(digest) ||
        !RegExp(r'^[A-Za-z0-9_.-]{1,80}$').hasMatch(version)) {
      throw const FormatException('紅果模組識別無效');
    }
    final root = jsonDecode(raw);
    if (root is! Map || root['class'] is! List) {
      throw const FormatException('紅果 home() 未回傳分類');
    }
    final rows = root['class'] as List;
    if (rows.length != _aliases.length) {
      throw const FormatException('紅果首頁分類數量不相容');
    }
    final categories = <CatalogCategory>[];
    final seen = <String>{};
    for (final row in rows) {
      if (row is! Map || row['type_id'] is! String || row['type_name'] is! String) {
        throw const FormatException('紅果首頁分類格式不相容');
      }
      final id = _aliases[row['type_id']];
      final name = (row['type_name'] as String).trim();
      if (id == null || !seen.add(id) || name.isEmpty || name.length > 32 ||
          RegExp(r'[\x00-\x1f]').hasMatch(name)) {
        throw const FormatException('紅果首頁分類識別不相容');
      }
      categories.add(CatalogCategory(id, uiTraditional(name)));
    }
    return HongguoImportedHome(digest, version, List.unmodifiable(categories));
  }

  String encode() => jsonEncode({
    'digest': digest, 'version': version,
    'home': {'class': [
      for (final row in categories) {
        'type_id': _aliases.entries.firstWhere((e) => e.value == row.id).key,
        'type_name': row.name,
      }
    ]},
  });

  factory HongguoImportedHome.decode(String raw) {
    final json = jsonDecode(raw);
    if (json is! Map || json['digest'] is! String || json['version'] is! String) {
      throw const FormatException('紅果首頁設定無效');
    }
    return HongguoImportedHome.fromHome(json['digest'] as String,
      json['version'] as String, jsonEncode(json['home']));
  }

  List<CatalogCategory> apply(List<CatalogCategory> native) {
    final ids = native.map((row) => row.id).toSet();
    if (!ids.contains('') || ids.length != native.length ||
        !categories.every((row) => ids.contains(row.id))) return native;
    // Only reorder/rename the three known native IDs. Preserve any extra
    // native categories in their original positions; never add unknown IDs.
    final replacements = categories.iterator;
    final known = categories.map((row) => row.id).toSet();
    return [
      for (final row in native)
        if (known.contains(row.id)) (replacements..moveNext()).current else row,
    ];
  }
}
