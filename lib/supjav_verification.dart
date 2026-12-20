import 'dart:convert';

import 'package:flutter_secure_storage/flutter_secure_storage.dart';

/// Human-verification source registry shared by supjav and Jable.
///
/// Chen device evidence (2026-12-20, supjav and Jable alike): the user
/// passes Cloudflare inside the WebView, but the Go client reusing the
/// cf_clearance cookie across a different TLS fingerprint is still
/// blocked, so catalog/search/detail/stream extraction must run inside
/// the WebView itself (human_verification_browse.dart). Nothing here
/// bypasses the challenge — the user completes it personally, and the
/// catalog loads automatically right after (Chen's design: selecting
/// the source starts verification directly, selecting 全部站源 prompts
/// for unverified sources, no settings entry, no extra button).
const supjavVerificationUrl = 'https://supjav.com/zh/';

class HumanVerificationCategory {
  const HumanVerificationCategory(this.name, this.url);
  final String name;
  final String url;
}

/// A source whose site sits behind a browser verification wall the user
/// must pass personally in the in-app WebView. New verification-walled
/// sources join by adding one registry entry here plus the matching
/// native session support (verification_session.go).
class HumanVerificationConfig {
  const HumanVerificationConfig({
    required this.sourceId,
    required this.name,
    required this.url,
    required this.hosts,
    this.categories = const [],
    this.searchUrlTemplate = '',
    this.detailUrlTemplate = '',
  });

  final String sourceId;
  final String name;

  /// Verification + catalog landing page opened in the WebView.
  final String url;
  final List<String> hosts;
  final List<HumanVerificationCategory> categories;

  /// Search address with a `{q}` placeholder for the encoded keyword.
  final String searchUrlTemplate;

  /// Detail-page address with an `{id}` placeholder for the drama's
  /// source id (used when a saved/favorite record opens playback).
  final String detailUrlTemplate;

  bool hostAllowed(String host) {
    final value = host.trim().toLowerCase();
    return hosts.any((h) => value == h || value.endsWith('.$h')) ||
        value == 'challenges.cloudflare.com';
  }

  String searchUrl(String query) {
    final encoded = Uri.encodeQueryComponent(query.trim());
    if (searchUrlTemplate.isNotEmpty) {
      return searchUrlTemplate.replaceAll('{q}', encoded);
    }
    return Uri.parse(
      url,
    ).replace(queryParameters: {'s': query.trim()}).toString();
  }

  /// Detail page for [id]; an already-absolute address passes through.
  String detailUrl(String id) {
    final value = id.trim();
    if (value.startsWith('http://') || value.startsWith('https://')) {
      return value;
    }
    final slug = value.replaceFirst(RegExp(r'^/'), '');
    if (detailUrlTemplate.isNotEmpty) {
      return detailUrlTemplate.replaceAll('{id}', slug);
    }
    return Uri.parse(url).resolve(slug).toString();
  }
}

const humanVerificationConfigs = <String, HumanVerificationConfig>{
  'supjav': HumanVerificationConfig(
    sourceId: 'supjav',
    name: 'supjav',
    url: supjavVerificationUrl,
    // Known embed-zone hosts (Chen 2026-12-20: playrandom.click embed
    // returned HTTP 403). Navigation outside this list is treated as
    // an ad hijack and blocked; add rotating embed hosts here as
    // reported.
    hosts: ['supjav.com', 'supjav.blog', 'supremejav.com', 'playrandom.click'],
    // Chen 2026-12-20: only 全部/最新 chips; the former source-name
    // chip showed the same catalog and was removed. Both chips load
    // the verified catalog page (the site's own latest listing).
    categories: [
      HumanVerificationCategory('全部', supjavVerificationUrl),
      HumanVerificationCategory('最新', supjavVerificationUrl),
    ],
    // Search path shape from the Go provider (extraAdultSearchPath:
    // /search?keyword=…&page=N), under the catalog's /zh/ prefix.
    searchUrlTemplate: 'https://supjav.com/zh/search?keyword={q}',
    detailUrlTemplate: 'https://supjav.blog/{id}',
  ),
  'jable': HumanVerificationConfig(
    sourceId: 'jable',
    name: 'Jable',
    url: 'https://jable.tv/latest-updates/',
    hosts: ['jable.tv'],
    // Chen 2026-12-20: only 全部/最新 chips; the former source-name
    // chip showed the same catalog and was removed.
    categories: [
      HumanVerificationCategory('全部', 'https://jable.tv/'),
      HumanVerificationCategory('最新', 'https://jable.tv/latest-updates/'),
    ],
    searchUrlTemplate: 'https://jable.tv/search/?q={q}',
    detailUrlTemplate: 'https://jable.tv/videos/{id}/',
  ),
};

bool sourceNeedsHumanVerification(String sourceId) =>
    humanVerificationConfigs.containsKey(sourceId);

/// True when the source is verification-walled and the user has not
/// passed verification inside the WebView within the last ~30 minutes
/// (Cloudflare Challenge Passage lifetime).
Future<bool> humanVerificationPending(String sourceId) async {
  if (!sourceNeedsHumanVerification(sourceId)) return false;
  final verifiedAt = await SupjavVerificationStore.readVerifiedAt(sourceId);
  if (verifiedAt != null &&
      DateTime.now().difference(verifiedAt) <= const Duration(minutes: 30)) {
    return false;
  }
  final session = await SupjavVerificationStore.read(sourceId);
  return session == null || session.stale;
}

const supjavVerificationUserAgent =
    'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 '
    '(KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';

bool supjavVerificationHostAllowed(String host) =>
    humanVerificationConfigs['supjav']!.hostAllowed(host);

bool supjavCookieHeaderHasClearance(String cookieHeader) =>
    cookieHeader.split(';').any((part) {
      final pair = part.trim();
      return pair.startsWith('cf_clearance=') && pair.length > 14;
    });

class SupjavVerificationSession {
  const SupjavVerificationSession({
    required this.cookieHeader,
    required this.userAgent,
    required this.verifiedAt,
  });

  final String cookieHeader;
  final String userAgent;
  final DateTime verifiedAt;

  // Cloudflare Challenge Passage defaults to roughly 30 minutes; treat
  // the session as stale after that so the UI asks for re-verification
  // instead of silently failing catalog loads.
  bool get stale =>
      DateTime.now().difference(verifiedAt) > const Duration(minutes: 30);

  Map<String, dynamic> toJson() => {
    'cookieHeader': cookieHeader,
    'userAgent': userAgent,
    'verifiedAt': verifiedAt.toIso8601String(),
  };

  static SupjavVerificationSession? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final cookie = raw['cookieHeader'];
    final agent = raw['userAgent'];
    final at = DateTime.tryParse('${raw['verifiedAt']}');
    if (cookie is! String || agent is! String || at == null) return null;
    if (!supjavCookieHeaderHasClearance(cookie)) return null;
    return SupjavVerificationSession(
      cookieHeader: cookie,
      userAgent: agent,
      verifiedAt: at,
    );
  }
}

class SupjavVerificationStore {
  static const _storage = FlutterSecureStorage();
  static String _key(String sourceId) =>
      'dtv.$sourceId.verification.session.v1';
  static String _verifiedKey(String sourceId) =>
      'dtv.$sourceId.verification.verifiedAt.v1';

  static Future<SupjavVerificationSession?> read([
    String sourceId = 'supjav',
  ]) async {
    final raw = await _storage.read(key: _key(sourceId));
    if (raw == null || raw.isEmpty) return null;
    try {
      return SupjavVerificationSession.fromJson(jsonDecode(raw));
    } catch (_) {
      return null;
    }
  }

  static Future<void> save(
    SupjavVerificationSession session, [
    String sourceId = 'supjav',
  ]) =>
      _storage.write(key: _key(sourceId), value: jsonEncode(session.toJson()));

  static Future<void> clear([String sourceId = 'supjav']) =>
      _storage.delete(key: _key(sourceId));

  /// Records that the catalog loaded inside the WebView after the user
  /// passed verification. Timestamp only — no cookie leaves the WebView
  /// on this path, so there is nothing sensitive to store.
  static Future<void> saveVerifiedAt(String sourceId) => _storage.write(
    key: _verifiedKey(sourceId),
    value: DateTime.now().toIso8601String(),
  );

  static Future<DateTime?> readVerifiedAt(String sourceId) async {
    final raw = await _storage.read(key: _verifiedKey(sourceId));
    return raw == null ? null : DateTime.tryParse(raw);
  }
}
