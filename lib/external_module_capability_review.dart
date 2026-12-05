import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

/// Local administrator confirmation of a review request. It is not a
/// native network or media grant, and is never used as one.
class ExternalModuleReviewState {
  const ExternalModuleReviewState(this.requested, {this.confirmed = false});
  final Set<String> requested;
  final bool confirmed;
}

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

  ExternalModuleReviewState state(String digest) {
    final key = _key(digest);
    const empty = ExternalModuleReviewState({});
    try {
      final raw = preferences.getString(key);
      if (raw == null || raw.length > 512) return empty;
      final value = jsonDecode(raw);
      if (value is! Map<String, dynamic> ||
          value['digest'] != digest ||
          value['requested'] is! List) return empty;
      final version = value['version'];
      if (version == 1) {
        if (value.length != 3) return empty;
      } else if (version == 2) {
        if (value.length != 4 || value['confirmed'] is! bool) return empty;
      } else {
        return empty;
      }
      final entries = value['requested'] as List;
      if (entries.isEmpty || entries.length > capabilities.length ||
          entries.any((entry) => entry is! String || !capabilities.contains(entry)) ||
          entries.toSet().length != entries.length) return empty;
      return ExternalModuleReviewState(
        Set.unmodifiable(entries.cast<String>()),
        confirmed: version == 2 && value['confirmed'] == true,
      );
    } catch (_) {
      return empty;
    }
  }

  Set<String> read(String digest) => state(digest).requested;

  /// Editing the request invalidates the previous local confirmation.
  Future<void> save(String digest, Set<String> requested) async {
    _key(digest);
    if (!capabilities.toSet().containsAll(requested)) {
      throw const FormatException('未知權限項目');
    }
    if (requested.isEmpty) {
      await clear(digest);
      return;
    }
    await _write(digest, requested, false);
  }

  /// Called only after the explicit UI confirmation and fresh file check.
  /// A stale dialog cannot confirm a changed or revoked request.
  Future<void> confirmReview(String digest, Set<String> expected) async {
    final current = state(digest).requested;
    if (expected.isEmpty || current.length != expected.length ||
        !current.containsAll(expected)) {
      throw const FormatException('權限申請已變更，請重新確認');
    }
    await _write(digest, current, true);
  }

  Future<void> _write(String digest, Set<String> requested, bool confirmed) async {
    final stored = await preferences.setString(_key(digest), jsonEncode({
      'version': 2,
      'digest': digest,
      'requested': capabilities.where(requested.contains).toList(),
      'confirmed': confirmed,
    }));
    if (!stored) throw const FormatException('權限申請儲存失敗');
  }

  Future<void> clear(String digest) async {
    if (!await preferences.remove(_key(digest))) {
      throw const FormatException('權限申請撤銷失敗');
    }
  }
}
