import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

/// Records local administrator review requests, not runtime grants.
/// A future native capability broker must independently verify authorization.
/// No worker, network or playback entry point reads these records as authority.
class ExternalModuleCapabilityReviews {
  ExternalModuleCapabilityReviews(this.preferences);

  final SharedPreferences preferences;
  static const capabilities = ['network', 'media', 'playback'];
  static final _digestPattern = RegExp(r'^[0-9a-f]{64}$');

  String _key(String digest) {
    if (digest.length != 64 || !_digestPattern.hasMatch(digest)) {
      throw const FormatException('模組識別無效');
    }
    return 'externalModuleCapabilityReview.v1.$digest';
  }

  Set<String> read(String digest) {
    final key = _key(digest);
    try {
      final raw = preferences.getString(key);
      if (raw == null || raw.length > 512) return const {};
      final value = jsonDecode(raw);
      if (value is! Map<String, dynamic> ||
          value.length != 3 ||
          value['version'] != 1 ||
          value['digest'] != digest ||
          value['requested'] is! List) return const {};
      final entries = value['requested'] as List;
      if (entries.length > capabilities.length ||
          entries.any((entry) => entry is! String || !capabilities.contains(entry)) ||
          entries.toSet().length != entries.length) return const {};
      return Set.unmodifiable(entries.cast<String>());
    } catch (_) {
      return const {};
    }
  }

  Future<void> save(String digest, Set<String> requested) async {
    final key = _key(digest);
    if (!capabilities.toSet().containsAll(requested)) {
      throw const FormatException('未知權限項目');
    }
    if (requested.isEmpty) {
      await clear(digest);
      return;
    }
    final stored = await preferences.setString(key, jsonEncode({
      'version': 1,
      'digest': digest,
      'requested': capabilities.where(requested.contains).toList(),
    }));
    if (!stored) throw const FormatException('權限申請儲存失敗');
  }

  Future<void> clear(String digest) async {
    if (!await preferences.remove(_key(digest))) {
      throw const FormatException('權限申請撤銷失敗');
    }
  }
}
