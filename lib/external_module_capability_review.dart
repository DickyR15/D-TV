import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

/// Local administrator confirmation of a review request. It is not a
/// native network or media grant, and is never used as one.
class ExternalModuleReviewState {
  const ExternalModuleReviewState(this.requested, {
    this.confirmed = false,
    this.requestedDomains = const [],
    this.mediaAuthConfirmed = false,
  });
  final Set<String> requested;
  final bool confirmed;
  final List<String> requestedDomains;
  // A self-attestation, not a media service entitlement.
  final bool mediaAuthConfirmed;
}

class ExternalModuleCapabilityReviews {
  ExternalModuleCapabilityReviews(this.preferences);

  final SharedPreferences preferences;
  static const capabilities = ['network', 'media', 'playback'];
  static final _digestPattern = RegExp(r'^[0-9a-f]{64}$');

  static List<String> parseDomains(String input) {
    if (input.length > 4096) throw const FormatException('網域清單過長');
    final domains = input.split(',').map((v) => v.trim().toLowerCase()).toList();
    final pattern = RegExp(r'^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$');
    const forbidden = ['.localhost', '.local', '.internal', '.home.arpa', '.onion'];
    if (domains.length > 16 || domains.any((v) =>
        v.length > 253 || !pattern.hasMatch(v) ||
        forbidden.any((suffix) => v.endsWith(suffix))) ||
        domains.toSet().length != domains.length) {
      throw const FormatException('請輸入不重複的公開網域名稱，不含網址、連接埠或萬用字元');
    }
    domains.sort();
    return List.unmodifiable(domains);
  }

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
      if (raw == null || raw.length > 8192) return empty;
      final value = jsonDecode(raw);
      if (value is! Map<String, dynamic> ||
          value['digest'] != digest ||
          value['requested'] is! List) return empty;
      final version = value['version'];
      if (version == 1) {
        if (value.length != 3) return empty;
      } else if (version == 2) {
        if (value.length != 4 || value['confirmed'] is! bool) return empty;
      } else if (version == 3) {
        if (value.length != 6 || value['confirmed'] is! bool ||
            value['requestedDomains'] is! List ||
            value['mediaAuthConfirmed'] is! bool) return empty;
      } else {
        return empty;
      }
      final entries = value['requested'] as List;
      if (entries.isEmpty || entries.length > capabilities.length ||
          entries.any((entry) => entry is! String || !capabilities.contains(entry)) ||
          entries.toSet().length != entries.length) return empty;
      // Older confirmations do not carry domain scope and must be reconfirmed.
      if (version != 3) {
        return ExternalModuleReviewState(Set.unmodifiable(entries.cast<String>()));
      }
      final rawDomains = value['requestedDomains'] as List;
      if (rawDomains.any((v) => v is! String)) return empty;
      final confirmed = value['confirmed'] == true;
      final attested = value['mediaAuthConfirmed'] == true;
      final domains = rawDomains.isEmpty ? <String>[] :
          parseDomains(rawDomains.cast<String>().join(','));
      if (domains.length != rawDomains.length ||
          (confirmed && (domains.isEmpty || !attested)) ||
          (!confirmed && (domains.isNotEmpty || attested))) return empty;
      return ExternalModuleReviewState(
        Set.unmodifiable(entries.cast<String>()),
        confirmed: confirmed,
        requestedDomains: List.unmodifiable(domains),
        mediaAuthConfirmed: attested,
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
  Future<void> confirmReview(String digest, Set<String> expected, {
    required String domains,
    required bool mediaAuthConfirmed,
  }) async {
    final current = state(digest).requested;
    if (expected.isEmpty || current.length != expected.length ||
        !current.containsAll(expected)) {
      throw const FormatException('權限申請已變更，請重新確認');
    }
    if (!mediaAuthConfirmed) {
      throw const FormatException('請確認合法存取聲明');
    }
    await _write(digest, current, true, domains: parseDomains(domains));
  }

  Future<void> _write(String digest, Set<String> requested, bool confirmed, {
    List<String> domains = const [],
  }) async {
    final stored = await preferences.setString(_key(digest), jsonEncode({
      'version': 3,
      'digest': digest,
      'requested': capabilities.where(requested.contains).toList(),
      'confirmed': confirmed,
      'requestedDomains': domains,
      'mediaAuthConfirmed': confirmed,
    }));
    if (!stored) throw const FormatException('權限申請儲存失敗');
  }

  Future<void> clear(String digest) async {
    if (!await preferences.remove(_key(digest))) {
      throw const FormatException('權限申請撤銷失敗');
    }
  }
}
