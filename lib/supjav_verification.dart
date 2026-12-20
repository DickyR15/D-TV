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

  /// Detail page for [id]; an already-absolute address on the source
  /// host passes through. Saved ids arrive in several shapes (bare
  /// slug, catalog path such as /zh/video/… or /videos/…/, the Go
  /// provider's video/… id) and must all land on the one canonical
  /// detail address on the source host — never on a mirror/blog host
  /// whose page is mostly external blogroll links (Chen 2026-12-20
  /// log: the blog alternate produced 43 junk candidates).
  String detailUrl(String id) {
    final value = id.trim();
    if (value.startsWith('http://') || value.startsWith('https://')) {
      final uri = Uri.tryParse(value);
      if (uri != null && hostAllowed(uri.host)) return value;
      // A saved absolute address on a foreign/ad host is not a detail
      // page; fall through and rebuild from its path if it has one.
      if (uri == null || uri.pathSegments.isEmpty) return url;
      return detailUrl(uri.path);
    }
    var slug = value.replaceFirst(RegExp(r'^/+'), '');
    if (sourceId == 'jable') {
      slug = slug.replaceFirst(RegExp(r'^videos/'), '');
      slug = slug.replaceFirst(RegExp(r'/+$'), '');
    } else if (sourceId == 'supjav') {
      slug = slug.replaceFirst(RegExp(r'^zh/'), '');
      // Catalog cards link to /zh/<id>.html (Chen log dramaId
      // supjav:479962.html); prefixing video/ built a wrong
      // address that landed on a generic page, so every poster
      // resolved the same featured film. Only bare slugs take
      // the video/ segment.
      if (!slug.startsWith('video/') &&
          !slug.startsWith('video.php') &&
          !slug.endsWith('.html')) {
        slug = 'video/$slug';
      }
    }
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
    // reported. The former supjav.blog mirror is deliberately NOT
    // allowlisted any more: its detail page is mostly external
    // blogroll links, which flooded resolution with junk candidates
    // (Chen 2026-12-20 log), and the catalog/detail live on
    // supjav.com itself.
    hosts: ['supjav.com', 'supremejav.com', 'playrandom.click'],
    // Chen 2026-12-20 (superseding the earlier 全部/最新-only
    // chips): supjav chips mirror the website's own menu, in the
    // site's names and order — 熱門/有碼/無碼/素人/中文字幕/
    // 英文字幕/破壞版 under /zh/category/<slug> (menu order and
    // slugs from site evidence), preceded by 最新更新 (the /zh/
    // landing listing). The extracted site list replaces this seed
    // once the catalog loads; language-switch and external
    // blogroll links are never categories, and a stored 全部/最新
    // selection downgrades to 最新更新 instead of erroring.
    categories: [
      HumanVerificationCategory('最新更新', supjavVerificationUrl),
      HumanVerificationCategory('熱門', 'https://supjav.com/zh/popular'),
      HumanVerificationCategory(
        '有碼',
        'https://supjav.com/zh/category/censored-jav',
      ),
      HumanVerificationCategory(
        '無碼',
        'https://supjav.com/zh/category/uncensored-jav',
      ),
      HumanVerificationCategory('素人', 'https://supjav.com/zh/category/amateur'),
      HumanVerificationCategory(
        '中文字幕',
        'https://supjav.com/zh/category/chinese-subtitles',
      ),
      HumanVerificationCategory(
        '英文字幕',
        'https://supjav.com/zh/category/english-subtitles',
      ),
      HumanVerificationCategory(
        '破壞版',
        'https://supjav.com/zh/category/reducing-mosaic',
      ),
    ],
    // Search path shape from the Go provider (extraAdultSearchPath:
    // /search?keyword=…&page=N), under the catalog's /zh/ prefix.
    searchUrlTemplate: 'https://supjav.com/zh/search?keyword={q}',
    detailUrlTemplate: 'https://supjav.com/zh/{id}',
  ),
  'jable': HumanVerificationConfig(
    sourceId: 'jable',
    name: 'Jable',
    url: 'https://jable.tv/latest-updates/',
    hosts: ['jable.tv'],
    // Chen 2026-12-20: Jable's real categories live at
    // https://jable.tv/categories/ as /categories/<slug>/ links.
    // The chip row is 最新影片/熱門影片 (the site's two listings)
    // followed by those categories in the categories page's own
    // names/order, extracted inside the verified WebView
    // (verificationSiteCategories strictly accepts only
    // /categories/<slug>/ — the sort menu's 新片優先/熱度優先
    // links reuse the listing paths with a sort query, and the
    // Telegram/external links are not categories; both previously
    // leaked into the chip row). This seed only covers the first
    // paint and an extraction miss, so it lists only categories
    // evidenced in public indexes, never invented slugs:
    // chinese-subtitle (Go provider + public tooling),
    // uncensored (urlscan.io index of jable.tv/categories/
    // uncensored/), roleplay (yt-dlp's Jable extractor test URL
    // jable.tv/categories/roleplay/); the 無碼/角色劇情 labels are
    // the ones public Jable reviews list for those categories.
    // A stored 全部/最新 or stale sort/Telegram chip selection
    // downgrades to 最新影片 instead of erroring.
    categories: [
      HumanVerificationCategory('最新影片', 'https://jable.tv/latest-updates/'),
      HumanVerificationCategory('熱門影片', 'https://jable.tv/hot/'),
      HumanVerificationCategory(
        '中文字幕',
        'https://jable.tv/categories/chinese-subtitle/',
      ),
      HumanVerificationCategory(
        '無碼',
        'https://jable.tv/categories/uncensored/',
      ),
      HumanVerificationCategory(
        '角色劇情',
        'https://jable.tv/categories/roleplay/',
      ),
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
