import 'dart:async';
import 'dart:convert';
import 'dart:io' show Platform;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:webview_flutter/webview_flutter.dart';
import 'package:webview_flutter_windows/webview_flutter_windows.dart'
    as win_webview;

import 'app_layout.dart';
import 'app_navigation.dart';
import 'catalog_filters.dart';
import 'catalog_updates.dart';
import 'core_bridge.dart';
import 'detail_screen.dart';
import 'diary_service.dart';
import 'local_store.dart';
import 'models.dart';
import 'player_screen.dart';
import 'supjav_verification.dart';
import 'widgets.dart';

/// Data path for verification-walled sources (Chen 2026-12-20 evidence):
/// the WebView passes Cloudflare, but the Go client reusing the cookie
/// across a different TLS fingerprint still gets HTTP 403 "Just a moment".
/// So catalog/search/detail/stream extraction all run INSIDE the WebView
/// (same fingerprint, same session) and only parsed results cross back to
/// Flutter; the resolved stream URL is handed to mpv as a prepared plan.
///
/// Flow (Chen 2026-12-20): the catalog lives on the 瀏覽 page itself.
/// Selecting the source shows this view in place; the WebView stays
/// hidden but alive under the catalog grid, and is uncovered only for a
/// real verification challenge. Verification success therefore lands
/// back on the 瀏覽 catalog automatically, and returning from playback
/// shows the same catalog — never the verification page or the site
/// homepage.
class HumanVerificationCatalogController {
  void Function(String query)? _search;
  void Function()? _refresh;

  void search(String query) => _search?.call(query);
  void refresh() => _refresh?.call();
}

class VerificationCard {
  const VerificationCard(
    this.title,
    this.url,
    this.cover, {
    this.duration = '',
    this.coverCandidates = const [],
  });
  final String title;
  final String url;
  final String cover;

  /// Runtime label shown as the poster badge (never as the title).
  final String duration;

  /// Alternate poster addresses (lazy-load attributes / srcset) tried
  /// by the shared cover loader when [cover] is hotlink-rejected.
  final List<String> coverCandidates;
}

class HumanVerificationCatalogView extends StatefulWidget {
  const HumanVerificationCatalogView({
    super.key,
    required this.repository,
    required this.store,
    required this.sourceId,
    this.controller,
    this.initialPlayUrl,
    this.initialPlayTitle = '',
    this.initialPlayCover = '',
    this.popAfterPlay = false,
    this.debugInitialCards,
  });

  final AppRepository repository;
  final LocalStore store;
  final String sourceId;
  final HumanVerificationCatalogController? controller;

  /// Play mode: open this detail page in the WebView and resolve the
  /// stream there, letting the user pass any embed-zone verification
  /// personally (Chen 2026-12-20: embed host returned HTTP 403).
  final String? initialPlayUrl;
  final String initialPlayTitle;
  final String initialPlayCover;

  /// Play mode from a detail page: once playback returns, pop this
  /// route too so the user lands back on the detail page instead of
  /// the site homepage (Chen 2026-12-20).
  final bool popAfterPlay;

  /// Test hook: render a verified catalog without a platform WebView.
  final List<VerificationCard>? debugInitialCards;

  HumanVerificationConfig get config =>
      humanVerificationConfigs[sourceId] ?? humanVerificationConfigs['supjav']!;

  @override
  State<HumanVerificationCatalogView> createState() =>
      _HumanVerificationCatalogViewState();
}

/// Standalone route wrapper (detail-page play mode). Browsing itself
/// is embedded on the 瀏覽 page via [HumanVerificationCatalogView].
class HumanVerificationBrowseScreen extends StatelessWidget {
  const HumanVerificationBrowseScreen({
    super.key,
    required this.repository,
    required this.store,
    required this.sourceId,
    this.initialPlayUrl,
    this.initialPlayTitle = '',
    this.initialPlayCover = '',
  });

  final AppRepository repository;
  final LocalStore store;
  final String sourceId;
  final String? initialPlayUrl;
  final String initialPlayTitle;
  final String initialPlayCover;

  @override
  Widget build(BuildContext context) {
    final config =
        humanVerificationConfigs[sourceId] ??
        humanVerificationConfigs['supjav']!;
    return Scaffold(
      appBar: AppBar(title: Text(config.name)),
      body: HumanVerificationCatalogView(
        repository: repository,
        store: store,
        sourceId: sourceId,
        initialPlayUrl: initialPlayUrl,
        initialPlayTitle: initialPlayTitle,
        initialPlayCover: initialPlayCover,
        popAfterPlay: initialPlayUrl != null,
      ),
    );
  }
}

/// Language/navigation links (English/中文/日本語…) share the catalog
/// page and carry flag images; they are not works (Chen 2026-12-20).
bool isVerificationCatalogCard(String title, String url) {
  const navTitles = {'english', '中文', '日本語', '简体中文', '繁體中文', 'home', '首頁'};
  if (navTitles.contains(title.trim().toLowerCase())) return false;
  final uri = Uri.tryParse(url);
  if (uri == null || !uri.hasScheme) return false;
  final segments = uri.pathSegments.where((e) => e.isNotEmpty).toList();
  if (segments.length < 2) return false;
  const navSegments = {
    'category',
    'categories',
    'tag',
    'tags',
    'page',
    'search',
    'author',
    'models',
    'channels',
    'latest-updates',
    'hot',
  };
  if (segments.any(navSegments.contains)) return false;
  return title.trim().length >= 4;
}

/// Strict navigation allowlist (Chen 2026-12-20: stream resolution was
/// hijacked by an ad login page). Only the source host, known embed-zone
/// hosts, and the Cloudflare challenge host may ever load; anything else
/// is an ad/redirect hijack and must be blocked before it renders.
bool verificationNavigationAllowed(HumanVerificationConfig config, String url) {
  if (url == 'about:blank') return true;
  final uri = Uri.tryParse(url);
  if (uri == null || (uri.scheme != 'https' && uri.scheme != 'http')) {
    return false;
  }
  return config.hostAllowed(uri.host);
}

/// The source site's own host (supjav.com / jable.tv), as opposed to
/// known embed-zone hosts in the allowlist.
String verificationSourceHost(HumanVerificationConfig config) =>
    Uri.parse(config.url).host.toLowerCase();

bool _hostIsOrUnder(String host, String domain) =>
    host == domain || host.endsWith('.$domain');

/// True only for the source site's own pages. Catalog cards and
/// detail pages must live here: Chen's 2026-12-20 log shows a card
/// whose address was an ad host, so resolution started on the ad
/// page and was hijacked six times with zero embeds.
bool verificationIsSourceUrl(HumanVerificationConfig config, String url) {
  final uri = Uri.tryParse(url);
  if (uri == null || (uri.scheme != 'https' && uri.scheme != 'http')) {
    return false;
  }
  return _hostIsOrUnder(uri.host.toLowerCase(), verificationSourceHost(config));
}

/// A known embed-zone host from the registry (supremejav.com,
/// playrandom.click for supjav) — not the source host itself.
bool verificationIsKnownEmbedHost(HumanVerificationConfig config, String host) {
  final value = host.trim().toLowerCase();
  final source = verificationSourceHost(config);
  if (_hostIsOrUnder(value, source)) return false;
  return config.hosts.any((h) => _hostIsOrUnder(value, h.toLowerCase()));
}

/// Top-level navigation allowed while collecting detail lines: the
/// source host (or the Cloudflare challenge host) only. An embed
/// host or anything else at top level during detail collection is a
/// hijack, however allowlisted it is as an iframe line.
bool verificationDetailNavigationAllowed(
  HumanVerificationConfig config,
  String url,
) {
  if (url == 'about:blank') return true;
  final uri = Uri.tryParse(url);
  if (uri == null) return false;
  if (uri.host.toLowerCase() == 'challenges.cloudflare.com') return true;
  return verificationIsSourceUrl(config, url);
}

/// The WebView is uncovered ONLY for a real verification challenge on an
/// allowlisted host, so the user can complete it personally. Ad, login,
/// or unrelated pages are never revealed.
bool verificationRevealAllowed(
  HumanVerificationConfig config, {
  required bool challenge,
  required String url,
}) {
  return challenge && verificationNavigationAllowed(config, url);
}

/// A player-shaped path: an embed/player/stream segment. A bare
/// /video/ or /watch/ segment is NOT player-shaped — external
/// blogroll/detail links use exactly those paths (Chen 2026-12-20:
/// dozens of *.blog/video/… candidates), so they must not qualify
/// an unknown host as a playback line.
bool verificationIsPlayerPath(String url) {
  final uri = Uri.tryParse(url);
  if (uri == null || !uri.hasScheme) return false;
  return RegExp(
    r'(^|/)(embed|player|stream)(/|$|[-_])',
    caseSensitive: false,
  ).hasMatch(uri.path);
}

/// One strict playback-line test shared by frames and candidates:
/// a known embed-zone host (any path — the registry vouches for it),
/// or a player-shaped path on the source host / an unknown https
/// host (rotated embed zone). Everything else — footer/blogroll/
/// external-site links, source navigation, ad hosts — is excluded,
/// however it was harvested.
bool verificationIsEmbedLine(HumanVerificationConfig config, String url) {
  final uri = Uri.tryParse(url);
  if (uri == null || uri.scheme != 'https') return false;
  if (RegExp(r'\.(m3u8|mp4)(\?|$)').hasMatch(uri.path)) return false;
  if (verificationIsKnownEmbedHost(config, uri.host)) return true;
  return verificationIsPlayerPath(url);
}

/// Embed lines worth loading from live iframes: strict playback
/// lines only (see [verificationIsEmbedLine]). Ad-slot iframes and
/// same-site navigation iframes are never playback lines.
List<String> verificationAllowedFrames(
  HumanVerificationConfig config,
  List<String> frames,
) {
  return frames
      .where((frame) => verificationIsEmbedLine(config, frame.trim()))
      .toList();
}

/// Stream URLs embedded in page HTML / player config text. Handles the
/// escaped-slash form player configs commonly use.
List<String> verificationStreamUrlsIn(String text) {
  final pattern = RegExp(r'''https?:[^"'\s]+\.(?:m3u8|mp4)(?:\?[^"'\s]*)?''');
  final seen = <String>{};
  final out = <String>[];
  for (final match in pattern.allMatches(text.replaceAll(r'\/', '/'))) {
    final url = match.group(0)!.replaceAll('&amp;', '&');
    if (seen.add(url)) out.add(url);
  }
  return out;
}

/// Iframe sources in fetched embed HTML, resolved against the embed URL.
/// Fetch-parse never executes the page, so ad scripts cannot hijack
/// anything; nested lines are then filtered to the allowlist by caller.
List<String> verificationFramesInHtml(String html, String baseUrl) {
  final pattern = RegExp(
    r'''<iframe[^>]+src\s*=\s*["']([^"']+)["']''',
    caseSensitive: false,
  );
  final base = Uri.tryParse(baseUrl);
  final seen = <String>{};
  final out = <String>[];
  for (final match in pattern.allMatches(html)) {
    var src = match.group(1)!.replaceAll('&amp;', '&').trim();
    if (src.startsWith('//')) src = 'https:$src';
    final resolved = base?.resolve(src).toString() ?? src;
    if (resolved.startsWith('http') && seen.add(resolved)) out.add(resolved);
  }
  return out;
}

/// Embed-line candidates harvested from detail-page attributes
/// (data-embed/data-player/server-line controls…), not only live
/// iframes: some detail pages lazy-load each server line, so the
/// first iframe poll sees one line while the rest exist only as
/// attributes. Strictly playback-shaped only
/// ([verificationIsEmbedLine]): footer/blogroll/external-site
/// links, source navigation and ad hosts are excluded even when
/// they sit on an allowlisted mirror host — the blog alternate's
/// 43 external candidates (Chen 2026-12-20 log) must never be
/// tried as lines again.
List<String> verificationEmbedCandidates(
  HumanVerificationConfig config,
  List<String> urls, {
  required String detailUrl,
}) {
  final seen = <String>{};
  final out = <String>[];
  for (final raw in urls) {
    final url = raw.replaceAll('&amp;', '&').trim();
    if (url == detailUrl) continue;
    if (!verificationIsEmbedLine(config, url)) continue;
    if (seen.add(url)) out.add(url);
  }
  return out;
}

final _verificationDurationPattern = RegExp(r'\b\d{1,2}:\d{2}(?::\d{2})?\b');

/// Runtime label inside card text, e.g. Jable's duration chip. The
/// chip shares the poster anchor, so its text must become the badge,
/// never the title (Chen 2026-12-20: Jable titles showed durations).
String verificationDurationIn(String text) =>
    _verificationDurationPattern.firstMatch(text)?.group(0) ?? '';

/// Card title with any duration chip and excess whitespace removed.
String verificationCleanCardTitle(String raw) => raw
    .replaceAll(_verificationDurationPattern, ' ')
    .replaceAll(RegExp(r'\s+'), ' ')
    .trim();

bool _verificationPlaceholderCover(String value) {
  final lower = value.toLowerCase();
  return lower.startsWith('data:') ||
      lower.startsWith('blob:') ||
      lower.contains('placeholder') ||
      lower.contains('blank') ||
      lower.contains('loading') ||
      lower.contains('logo') ||
      lower.contains('flag') ||
      lower.contains('spacer') ||
      lower.contains('transparent') ||
      lower.contains('1x1') ||
      lower.endsWith('.svg');
}

/// Poster candidates from raw img attribute values in priority order
/// (data-src / data-lazy-src / data-original / srcset entries before
/// src / currentSrc). Lazy-load placeholders are dropped: on Chen's
/// 2026-12-20 device the hidden WebView never scrolled, so
/// `img.currentSrc` was still the placeholder for every supjav card
/// and for Jable rows below the first, while the real poster sat in
/// `data-src`. Resolved against [baseUrl], deduplicated.
List<String> verificationCoverCandidates(
  List<String> rawValues,
  String baseUrl,
) {
  final base = Uri.tryParse(baseUrl);
  final seen = <String>{};
  final out = <String>[];
  for (final raw in rawValues) {
    var value = raw.replaceAll('&amp;', '&').trim();
    if (value.isEmpty || _verificationPlaceholderCover(value)) continue;
    // srcset entries arrive as "url 480w, url2 800w".
    final entries = value.contains(' ') || value.contains(',')
        ? value
              .split(',')
              .map((entry) => entry.trim().split(RegExp(r'\s+')).first)
        : [value];
    for (final entry in entries) {
      value = entry.trim();
      if (value.isEmpty || _verificationPlaceholderCover(value)) continue;
      if (value.startsWith('//')) value = 'https:$value';
      final resolved = base?.resolve(value).toString() ?? value;
      if (!resolved.startsWith('http')) continue;
      if (_verificationPlaceholderCover(resolved)) continue;
      if (seen.add(resolved)) out.add(resolved);
    }
  }
  return out;
}

/// Merge catalog pages / duplicate anchors for the same work: first
/// occurrence keeps its position, later rows only fill missing
/// title/cover/duration and union poster candidates. Jable splits a
/// work across a poster anchor (duration chip) and a title anchor;
/// pagination repeats works across pages — both collapse here.
List<VerificationCard> verificationMergeCards(
  Iterable<VerificationCard> cards,
) {
  final order = <String>[];
  final byUrl = <String, VerificationCard>{};
  for (final card in cards) {
    final key = card.url.split('#').first;
    final existing = byUrl[key];
    if (existing == null) {
      order.add(key);
      byUrl[key] = card;
      continue;
    }
    final candidates = <String>[
      ...existing.coverCandidates,
      if (existing.cover.isNotEmpty) existing.cover,
      ...card.coverCandidates,
      if (card.cover.isNotEmpty) card.cover,
    ];
    final seen = <String>{};
    candidates.retainWhere(seen.add);
    final cover = existing.cover.isNotEmpty ? existing.cover : card.cover;
    byUrl[key] = VerificationCard(
      existing.title.isNotEmpty &&
              verificationCleanCardTitle(existing.title).isNotEmpty
          ? existing.title
          : card.title,
      existing.url,
      cover,
      duration: existing.duration.isNotEmpty
          ? existing.duration
          : card.duration,
      coverCandidates: candidates.where((c) => c != cover).toList(),
    );
  }
  return [for (final key in order) byUrl[key]!];
}

/// The shared DTV catalog tile for a verification card: same 2:3
/// poster, two-line title, duration badge and source subtitle as
/// every other source (widgets.dart DramaTile), with posters loaded
/// through the shared cover cache / referer fallback instead of a
/// bare Image.network.
/// Canonical saved id for a catalog card, matching the Go
/// provider's identity (supjav: video/SLUG, jable: SLUG) so
/// favorites/history and DetailScreen's detailUrl rebuild agree.
/// The raw catalog path (/zh/video/…/, /videos/…/) previously
/// produced broken detail addresses (/videos/videos/…/).
String verificationCardSourceId(
  HumanVerificationConfig config,
  String cardUrl,
) {
  var path = Uri.tryParse(cardUrl)?.path ?? cardUrl;
  path = path.replaceFirst(RegExp(r'^/+'), '');
  if (config.sourceId == 'jable') {
    path = path.replaceFirst(RegExp(r'^videos/'), '');
    path = path.replaceFirst(RegExp(r'/+$'), '');
  } else if (config.sourceId == 'supjav') {
    path = path.replaceFirst(RegExp(r'^zh/'), '');
  }
  return path;
}

Drama verificationCardDrama(
  HumanVerificationConfig config,
  VerificationCard card,
) {
  final sourceId = verificationCardSourceId(config, card.url);
  return Drama(
    id: '${config.sourceId}:$sourceId',
    source: config.sourceId,
    sourceId: sourceId,
    title: card.title,
    cover: card.cover,
    coverCandidates: card.coverCandidates,
    episodes: 1,
    category: config.name,
    badge: card.duration,
  );
}

/// Next catalog page address derived from the current listing URL.
/// The page's own next-page link (extracted from the DOM) is always
/// preferred by the caller; this is the fallback, shaped per source
/// registry evidence: Jable pages by path segment
/// (/latest-updates/2/, /search/2/?q=…), supjav by ?page=N.
String verificationNextPageUrl(
  HumanVerificationConfig config,
  String currentUrl,
  int nextPage,
) {
  final uri = Uri.parse(currentUrl);
  if (uri.queryParameters.containsKey('page')) {
    return uri
        .replace(queryParameters: {...uri.queryParameters, 'page': '$nextPage'})
        .toString();
  }
  final segments = uri.pathSegments.where((e) => e.isNotEmpty).toList();
  if (segments.isNotEmpty && int.tryParse(segments.last) != null) {
    segments[segments.length - 1] = '$nextPage';
    return uri.replace(pathSegments: [...segments, '']).toString();
  }
  if (config.sourceId == 'jable') {
    return uri.replace(pathSegments: [...segments, '$nextPage', '']).toString();
  }
  if (config.sourceId == 'supjav' &&
      segments.isNotEmpty &&
      (segments.contains('category') || segments.last == 'popular')) {
    // WordPress-shaped archives page by /page/N, unlike the /zh/
    // landing and search listings which take ?page=N.
    final base = segments.last == 'page' && segments.length >= 2
        ? segments.sublist(0, segments.length - 2)
        : segments;
    return uri.replace(pathSegments: [...base, 'page', '$nextPage']).toString();
  }
  return uri
      .replace(queryParameters: {...uri.queryParameters, 'page': '$nextPage'})
      .toString();
}

/// Page number a listing address names, in whichever shape the site
/// uses (?page=N, ?from=N, or a trailing /N/ path segment). Null
/// when the address is a first page with no marker.
int? verificationListingPageNumber(String url) {
  final uri = Uri.tryParse(url);
  if (uri == null) return null;
  for (final key in const ['page', 'from', 'p']) {
    final value = int.tryParse(uri.queryParameters[key] ?? '');
    if (value != null) return value;
  }
  final segments = uri.pathSegments.where((e) => e.isNotEmpty).toList();
  if (segments.length >= 2) return int.tryParse(segments.last);
  return null;
}

/// The listing's own next-page link, accepted only when it stays on
/// the source host and actually advances past [currentPage]. A
/// stale/self next link (page 1 linking to itself, a numbered link
/// misread as next) previously ended pagination early — supjav
/// stopped at 80 titles and claimed the catalog was finished
/// (Chen 2026-12-20). Rejected links fall back to the derived
/// ?page=N / path-segment address in the caller.
String verificationSanitizedNextUrl(
  HumanVerificationConfig config,
  String next,
  int currentPage,
) {
  final value = next.trim();
  if (value.isEmpty || !verificationIsSourceUrl(config, value)) return '';
  final page = verificationListingPageNumber(value);
  if (page != null && page <= currentPage) return '';
  return value;
}

/// Site categories extracted from the verified page's own category
/// links (Jable: header/nav /latest-updates/, /hot/,
/// /categories/SLUG/ in DOM order), deduplicated by address and
/// by name so a repeated nav/footer entry or a same-catalog alias
/// never becomes two chips. Labels arrive with trailing counts
/// stripped by the extraction script. Fewer than three usable
/// entries means extraction missed the nav; the caller keeps the
/// registry seed instead of shrinking the chip row.
List<HumanVerificationCategory> verificationSiteCategories(
  HumanVerificationConfig config,
  List<dynamic> rows,
) {
  final seenUrls = <String>{};
  final seenNames = <String>{};
  final out = <HumanVerificationCategory>[];
  for (final row in rows) {
    if (row is! Map) continue;
    final name = '${row['name'] ?? ''}'.trim().replaceAll(RegExp(r'\s+'), ' ');
    final url = '${row['url'] ?? ''}'.trim();
    if (name.isEmpty || name.length > 24) continue;
    if (name.toLowerCase() == config.name.toLowerCase()) continue;
    // Language-switch entries are not categories (Chen 2026-12-20).
    if (const {
      'english',
      '中文',
      '日本語',
      '简体中文',
      '繁體中文',
      'home',
      '首頁',
    }.contains(name.toLowerCase())) {
      continue;
    }
    if (!verificationIsSourceUrl(config, url)) continue;
    final uri = Uri.parse(url);
    final path = uri.path.endsWith('/') ? uri.path : '${uri.path}/';
    final normalized = uri.replace(path: path, query: '').toString();
    // The homepage repeats the latest listing; it is not a
    // category. Language roots (/en/ /zh/ /ja/) likewise.
    if (path == '/' || RegExp(r'^/(en|zh|ja)/$').hasMatch(path)) continue;
    if (!seenUrls.add(normalized) || !seenNames.add(name)) continue;
    out.add(HumanVerificationCategory(name, normalized));
  }
  return out.length >= 3 ? out : const [];
}

/// Which category a stored/selected name resolves to after the
/// chip list changes (site extraction replacing the seed, or an old
/// 全部/最新 selection from a previous build): exact name first,
/// then the legacy aliases by their catalog address, then the
/// first category. Never an error, never a missing chip.
HumanVerificationCategory verificationResolveCategory(
  List<HumanVerificationCategory> categories,
  String selectedName,
) {
  for (final category in categories) {
    if (category.name == selectedName) return category;
  }
  if (selectedName == '全部' || selectedName == '最新') {
    // Legacy 全部/最新 downgrades to the site's latest listing
    // （最新影片 on Jable, 最新更新 on supjav), never an error.
    for (final category in categories) {
      final path = Uri.tryParse(category.url)?.path ?? '';
      if (path == '/latest-updates/' ||
          path == '/zh/' ||
          category.name.contains('最新')) {
        return category;
      }
    }
  }
  return categories.first;
}

/// An iframe address that looks like a playback embed rather than an
/// ad slot: embed/player/stream path (see [verificationIsPlayerPath]
/// for why /video/ and /watch/ do not count). Ad iframes on Chen's
/// detail pages were go.* / popunder hosts with banner paths.
bool verificationIsEmbedLikeUrl(String url) => verificationIsPlayerPath(url);

/// Hard cap on lines tried per title: real server lines are a
/// handful; anything beyond single digits is harvested junk and
/// must not be walked one by one (Chen 2026-12-20: 79 candidates).
const maxVerificationEmbedLines = 9;

/// Ordered detail lines to try, strictly playback-shaped
/// ([verificationIsEmbedLine]): known embed-zone frames/candidates
/// first, then player-shaped lines on other hosts. Unknown-host
/// lines are only ever fetch-parsed as text (never navigated to or
/// revealed), so a rotated embed host still yields its stream
/// without exposing ads. Footer/blogroll/external links and ad
/// slots are dropped entirely, and the result is capped at
/// [maxVerificationEmbedLines].
List<String> verificationEmbedLines(
  HumanVerificationConfig config,
  List<String> frames,
  List<String> candidates, {
  required String detailUrl,
}) {
  final seen = <String>{};
  final lines = <String>[];
  void add(String raw) {
    final url = raw.replaceAll('&amp;', '&').trim();
    if (url == detailUrl || !seen.add(url)) return;
    if (!verificationIsEmbedLine(config, url)) return;
    lines.add(url);
  }

  // Known embed-zone hosts first (registry-vouched), then the rest.
  for (final raw in [...frames, ...candidates]) {
    final host = Uri.tryParse(raw.trim())?.host ?? '';
    if (verificationIsKnownEmbedHost(config, host)) add(raw);
  }
  for (final raw in [...frames, ...candidates]) {
    add(raw);
  }
  return lines.take(maxVerificationEmbedLines).toList();
}

/// Dean Edwards packer unpack (`eval(function(p,a,c,k,e,d){…})`), the
/// obfuscation embed players commonly wrap their stream config in.
/// Fetch-parse can read the packed text without executing the page,
/// but the stream URL only exists after unpacking. Returns null when
/// the text is not a recognizable packed block.
String? verificationUnpackPacked(String text) {
  final match = RegExp(
    r"""function\(p,a,c,k,e,d\)[\s\S]*?\}\('((?:[^'\\]|\\.)*)',(\d+),(\d+),'((?:[^'\\]|\\.)*)'\.split\('\|'\)""",
  ).firstMatch(text);
  if (match == null) return null;
  String unescape(String value) => value
      .replaceAll(r"\'", "'")
      .replaceAll(r'\"', '"')
      .replaceAll(r'\/', '/')
      .replaceAll(r'\n', '\n')
      .replaceAll(r'\\', r'\');
  final payload = unescape(match.group(1)!);
  final radix = int.tryParse(match.group(2)!) ?? 0;
  final words = unescape(match.group(4)!).split('|');
  if (radix < 2 || radix > 62 || words.isEmpty) return null;
  int digitValue(int code) {
    if (code >= 48 && code <= 57) return code - 48; // 0-9
    if (code >= 97 && code <= 122) return code - 87; // a-z -> 10-35
    if (code >= 65 && code <= 90) return code - 29; // A-Z -> 36-61
    return -1;
  }

  return payload.replaceAllMapped(RegExp(r'\b\w+\b'), (token) {
    final word = token.group(0)!;
    var index = 0;
    for (final code in word.codeUnits) {
      final digit = digitValue(code);
      if (digit < 0 || digit >= radix) return word;
      index = index * radix + digit;
    }
    if (index < words.length && words[index].isNotEmpty) {
      return words[index];
    }
    return word;
  });
}

/// Stream URLs from fetched embed HTML, including any packed-script
/// blocks in it.
List<String> verificationStreamsInHtml(String html) {
  final streams = verificationStreamUrlsIn(html);
  final seen = streams.toSet();
  for (final match in RegExp(
    r'eval\(function\(p,a,c,k,e,d\)[\s\S]*?\.split\(\x27\|\x27\)[^)]*\)\)',
  ).allMatches(html)) {
    final unpacked = verificationUnpackPacked(match.group(0)!);
    if (unpacked == null) continue;
    for (final url in verificationStreamUrlsIn(unpacked)) {
      if (seen.add(url)) streams.add(url);
    }
  }
  return streams;
}

/// Starts an in-WebView fetch of an embed page (same session/fingerprint,
/// credentials included) and stashes the parsed result on
/// `window.__dtvFetchResult` for Dart to poll. The embed HTML is parsed
/// as text only — its scripts never run, so the ad redirect that killed
/// all three lines on Chen's 2026-12-20 retest cannot fire. A redirect
/// to a non-allowlisted host is reported via finalUrl, not followed into
/// a rendered page. Cross-origin embeds without CORS headers fail with
/// a TypeError, which the caller treats as "fall back to navigation".
String verificationFetchParseScript(String embedUrl) {
  final encoded = jsonEncode(embedUrl);
  return '''
(() => {
  window.__dtvFetchResult = null;
  (async () => {
    try {
      const r = await fetch($encoded, {
        credentials: 'include',
        redirect: 'follow',
        referrer: location.href,
      });
      const text = (await r.text()).slice(0, 2000000);
      const streams = [...new Set(
        [...text.replace(/\\\\\\//g, '/').matchAll(
          /https?:[^"'\\s]+\\.(?:m3u8|mp4)(?:\\?[^"'\\s]*)?/g)]
          .map(m => m[0].replace(/&amp;/g, '&')))];
      const frames = [...text.matchAll(
        /<iframe[^>]+src\\s*=\\s*["']([^"']+)["']/gi)]
        .map(m => m[1].replace(/&amp;/g, '&'));
      const packed = [...text.matchAll(
        /eval\\(function\\(p,a,c,k,e,d\\)[\\s\\S]*?\\.split\\('\\|'\\)[^)]*\\)\\)/g)]
        .slice(0, 3).map(m => m[0].slice(0, 300000));
      window.__dtvFetchResult = JSON.stringify({
        ok: true, status: r.status, finalUrl: r.url,
        challenge: text.includes('Just a moment') ||
          text.includes('challenge-form') || text.includes('cf-turnstile'),
        streams, frames, packed,
      });
    } catch (e) {
      window.__dtvFetchResult = JSON.stringify({
        ok: false, error: String((e && e.name) || e),
      });
    }
  })();
  return 'started';
})()
''';
}

/// Injected before page scripts where the platform supports it
/// (Windows: addScriptToExecuteOnDocumentCreated; elsewhere on page
/// start/finish, with the navigation delegate as the hard backstop —
/// webview_flutter_windows exposes no NavigationStarting /
/// WebResourceRequested interception, so early capture + instant
/// host reporting is the strongest available layer there).
///
/// v2 (Chen 2026-12-20: all 3 embed lines were hijacked before the
/// 700ms poll could extract a stream):
/// - Captures stream URLs the moment they appear (DOM scan every 50ms,
///   fetch/XHR hooks, performance entries) and posts them to Dart
///   immediately via chrome.webview.postMessage / DtvGuard channel,
///   so a later ad redirect cannot take the stream with it.
/// - Reports blocked script/iframe hosts (host only) for diagnostics.
/// - On embed-zone hosts, removes non-allowlisted script/iframe nodes
///   injected after initial parse (ad slots/popunders) while keeping
///   parser-inserted player scripts; source/catalog pages are untouched
///   so site and challenge functionality cannot break.
/// - Neutralizes popups, off-allowlist clicks/form submits/meta
///   refresh, and attempts Location guards (Chromium makes location
///   largely unforgeable, so this is best-effort only).
String verificationGuardScript(HumanVerificationConfig config) {
  final hosts = [
    ...config.hosts,
    'challenges.cloudflare.com',
  ].map((h) => "'$h'").join(',');
  final sourceHost = Uri.parse(config.url).host;
  return '''
(() => {
  if (window.__dtvGuard) return;
  window.__dtvGuard = true;
  const allowed = [$hosts];
  const sourceHost = '$sourceHost';
  const ok = (u) => {
    try {
      const h = new URL(u, location.href).hostname.toLowerCase();
      return allowed.some(a => h === a || h.endsWith('.' + a));
    } catch (e) { return false; }
  };
  const hostOf = (u) => {
    try { return new URL(u, location.href).hostname.toLowerCase(); }
    catch (e) { return ''; }
  };
  const post = (kind, data) => {
    try {
      const m = Object.assign({dtv: 1, kind: kind}, data || {});
      if (window.chrome && window.chrome.webview) {
        window.chrome.webview.postMessage(m);
      }
      if (window.DtvGuard) window.DtvGuard.postMessage(JSON.stringify(m));
    } catch (e) {}
  };
  const seenStream = new Set();
  const scanText = (t) => {
    if (!t) return;
    const ms = String(t).match(
      /https?:[^"'\\s]+\\.(?:m3u8|mp4)(?:\\?[^"'\\s]*)?/g) || [];
    ms.forEach((u) => {
      u = u.replace(/\\\\\\//g, '/').replace(/&amp;/g, '&');
      if (!seenStream.has(u)) {
        seenStream.add(u);
        post('stream', {url: u, host: location.hostname});
      }
    });
  };
  const scanDom = () => {
    try {
      if (document.documentElement) {
        scanText(document.documentElement.outerHTML.slice(0, 2000000));
      }
      performance.getEntriesByType('resource').forEach(
        (e) => scanText(e.name));
    } catch (e) {}
  };
  let scans = 0;
  const scanTimer = setInterval(() => {
    scanDom();
    if (++scans > 400) clearInterval(scanTimer);
  }, 50);
  try {
    const origFetch = window.fetch;
    if (origFetch) {
      window.fetch = function(input) {
        try {
          scanText(typeof input === 'string' ? input : input && input.url);
        } catch (e) {}
        return origFetch.apply(this, arguments);
      };
    }
    const origOpen = XMLHttpRequest.prototype.open;
    XMLHttpRequest.prototype.open = function(method, url) {
      try { scanText(url); } catch (e) {}
      return origOpen.apply(this, arguments);
    };
  } catch (e) {}
  window.open = () => null;
  document.addEventListener('click', (e) => {
    const a = e.target && e.target.closest && e.target.closest('a[href]');
    if (a && !ok(a.href)) {
      e.preventDefault();
      e.stopPropagation();
      post('blocked', {what: 'click', host: hostOf(a.href)});
    }
  }, true);
  document.addEventListener('submit', (e) => {
    const f = e.target;
    if (f && f.action && !ok(f.action)) {
      e.preventDefault();
      post('blocked', {what: 'form', host: hostOf(f.action)});
    }
  }, true);
  try {
    const loc = window.location;
    const assign = loc.assign.bind(loc);
    const replace = loc.replace.bind(loc);
    loc.assign = (u) => {
      if (ok(u)) { assign(u); }
      else { post('blocked', {what: 'assign', host: hostOf(u)}); }
    };
    loc.replace = (u) => {
      if (ok(u)) { replace(u); }
      else { post('blocked', {what: 'replace', host: hostOf(u)}); }
    };
  } catch (e) {}
  const onEmbedHost = location.hostname.toLowerCase() !== sourceHost;
  const reported = new Set();
  const reportBlocked = (what, url) => {
    const host = hostOf(url);
    const key = what + ':' + host;
    if (host && !reported.has(key)) {
      reported.add(key);
      post('blocked', {what: what, host: host});
    }
  };
  const scrub = () => {
    document.querySelectorAll('meta[http-equiv="refresh" i]').forEach(m => {
      const match = /url\\s*=\\s*(.+)\$/i.exec(m.content || '');
      if (!match || !ok(match[1].trim().replace(/^['"]|['"]\$/g, ''))) {
        if (match) reportBlocked('meta-refresh', match[1]);
        m.remove();
      }
    });
    document.querySelectorAll('iframe[src]').forEach(f => {
      if (!f.src || f.src === 'about:blank' || ok(f.src)) return;
      // Never blank a playback embed: blanking destroyed the only
      // copy of a rotated embed host's address before Dart could
      // collect it (Chen 2026-12-20: detail embeds=0 while ad
      // iframes were reported). Embed-like frames (embed/player
      // path, player class/id, or a player-sized box) stay loaded
      // under the cover; Dart fetch-parses unknown ones as text and
      // never navigates to or reveals them. The original address is
      // preserved either way for collection.
      let path = '';
      try { path = new URL(f.src, location.href).pathname; } catch (e) {}
      const embedLike =
        /(^|\\/)(embed|player|stream)(\\/|\$|[-_])/i.test(path) ||
        /player|embed|video/i.test((f.className || '') + ' ' + (f.id || '')) ||
        (f.offsetWidth >= 400 && f.offsetHeight >= 225);
      if (!f.dataset.dtvSrc) f.dataset.dtvSrc = f.src;
      if (embedLike) {
        reportBlocked('embed-kept', f.src);
        return;
      }
      reportBlocked('iframe', f.src);
      f.src = 'about:blank';
    });
    if (onEmbedHost && document.readyState !== 'loading') {
      document.querySelectorAll('script[src]').forEach(sc => {
        if (sc.src && !ok(sc.src) && !sc.__dtvKept) {
          reportBlocked('script', sc.src);
          sc.remove();
        }
      });
    }
  };
  const markKept = () => {
    document.querySelectorAll('script[src]').forEach(sc => {
      sc.__dtvKept = true;
    });
  };
  const start = () => {
    markKept();
    scrub();
    scanDom();
    const root = document.documentElement || document;
    new MutationObserver(scrub).observe(root,
      {childList: true, subtree: true});
  };
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', start);
    try {
      new MutationObserver(scrub).observe(document,
        {childList: true, subtree: true});
    } catch (e) {}
  } else {
    start();
  }
})()
''';
}

/// Catalog extraction. A work may be split across a poster anchor
/// (img + duration chip) and a title anchor (Jable), or carry its
/// title in a sibling .detail block (supjav .box-item); rows are
/// grouped by href in Dart (verificationMergeCards). Poster raw
/// attribute values are returned in lazy-load priority order —
/// data-src before src/currentSrc, which still hold the placeholder
/// in the covered, unscrolled WebView — and filtered in Dart
/// (verificationCoverCandidates). The listing's own next-page link
/// is returned for pagination.
const _extractCardsJs = r"""
(() => {
  const out = [];
  const nav = new Set(['english','中文','日本語','简体中文','繁體中文']);
  const navSeg = ['category','categories','tag','tags','page','search',
    'author','models','channels','latest-updates','hot'];
  const clean = (t) => (t || '').trim().replace(/\s+/g, ' ');
  const durationOf = (t) => {
    const m = (t || '').match(/\b\d{1,2}:\d{2}(?::\d{2})?\b/);
    return m ? m[0] : '';
  };
  const workPath = (href) => {
    let path = '';
    try { path = new URL(href).pathname; } catch (e) { return false; }
    const segments = path.split('/').filter(Boolean);
    if (segments.length < 2) return false;
    return !segments.some(x => navSeg.includes(x));
  };
  // Card container: climb while no other work link enters scope, so
  // a sibling title/duration/poster is found without stealing the
  // neighbouring card's (mirrors the Go Jable card container rule).
  const containerOf = (a) => {
    let node = a;
    for (let depth = 0; depth < 4 && node.parentElement; depth++) {
      const parent = node.parentElement;
      const foreign = [...parent.querySelectorAll('a[href]')].some(
        x => x.href !== a.href && workPath(x.href));
      if (foreign) break;
      node = parent;
    }
    return node;
  };
  const coverRaws = (root) => {
    const raws = [];
    root.querySelectorAll('img').forEach(img => {
      for (const attr of ['data-src','data-lazy-src','data-original',
          'data-echo','data-srcset','srcset','src']) {
        const v = img.getAttribute(attr);
        if (v) raws.push(v);
      }
      if (img.currentSrc) raws.push(img.currentSrc);
    });
    return raws.slice(0, 12);
  };
  document.querySelectorAll('a[href]').forEach(a => {
    const href = a.href;
    if (!href || href.includes('#') || !workPath(href)) return;
    const box = containerOf(a);
    const heading = box.querySelector(
      'h6 a, h5 a, h4 a, h6, h5, h4, [class*=title] a, [class*=title]');
    const detail = box.querySelector('.detail a, .detail, .sbox');
    const img = box.querySelector('img');
    let title = clean(heading && heading.textContent) ||
      clean(detail && detail.textContent) ||
      clean(a.title) || clean(img && img.alt) || clean(a.textContent);
    const duration = durationOf(box.textContent);
    title = clean(title.replace(/\b\d{1,2}:\d{2}(?::\d{2})?\b/g, ' '));
    if (nav.has(title.toLowerCase())) title = '';
    const covers = coverRaws(box);
    if (!title && covers.length === 0) return;
    out.push({title, url: href, covers, duration});
  });
  let next = '';
  const relNext = document.querySelector('a[rel="next"][href]');
  if (relNext) next = relNext.href;
  if (!next) {
    for (const a of document.querySelectorAll(
        '.pagination a[href], [class*=pagination] a[href], .pager a[href]')) {
      const label = clean(a.textContent);
      if (/^(›|»|>|下一頁|下一页|next)$/i.test(label) ||
          /next/i.test(a.className || '')) { next = a.href; break; }
    }
  }
  // Site navigation categories in DOM order (Jable chips mirror the
  // website: 最新影片/熱門影片//categories/SLUG/…; Chen
  // 2026-12-20). Header/nav links come first in the document, so
  // first occurrence wins in Dart's dedupe; labels lose trailing
  // counts. Dart validates host/shape and keeps its seed when this
  // finds too little (supjav keeps its fixed 全部/最新 chips).
  const categories = [];
  document.querySelectorAll('a[href]').forEach(a => {
    let path = '';
    try {
      const u = new URL(a.href);
      if (u.hostname !== location.hostname) return;
      path = u.pathname;
    } catch (e) { return; }
    if (!/^\/(latest-updates|hot|categories\/[^\/]+)\/?$/.test(path) &&
        !/^\/(zh\/)?(popular|category\/[^\/]+)\/?$/.test(path)) return;
    const name = clean(a.textContent)
      .replace(/[\s(（]*[\d,]+[)）]?\s*$/, '').trim();
    if (name) categories.push({name, url: a.href});
  });
  return JSON.stringify({
    challenge: document.title.includes('Just a moment') ||
      !!document.querySelector('#challenge-form, .cf-turnstile'),
    url: location.href,
    title: document.title,
    items: out.slice(0, 240),
    next,
    categories: categories.slice(0, 120),
  });
})()
""";

/// Detail extraction: every iframe's lazy attributes (data-src /
/// data-embed / guard-preserved data-dtv-src), attribute candidates
/// resolved against the page (relative embed paths included), and
/// embed/player URLs embedded in page text. Counts and hosts only
/// are logged in Dart for diagnosis.
const _extractStreamJs = r"""
(() => {
  const html = document.documentElement.outerHTML;
  const resolve = (v) => {
    try { return new URL(v, location.href).href; } catch (e) { return ''; }
  };
  const iframeEls = [...document.querySelectorAll('iframe')];
  const frames = [];
  iframeEls.forEach(f => {
    for (const attr of ['src','data-src','data-lazy-src','data-embed',
        'data-url','data-dtv-src']) {
      const v = f.getAttribute(attr);
      if (!v || v === 'about:blank') continue;
      const u = resolve(v.replace(/\\\//g, '/'));
      if (u.startsWith('http')) frames.push(u);
    }
  });
  const streams = [...html.matchAll(/https?:[^"'\\\s]+\.(?:m3u8|mp4)(?:\?[^"'\\\s]*)?/g)]
    .map(m => m[0].replace(/\\\//g, '/'));
  // Playback-line candidates ONLY: server-line controls and
  // data-embed/data-player/data-video attributes, plus
  // embed/player/stream URLs in script text. Ordinary anchors are
  // never harvested — footer/blogroll/external links flooded the
  // candidate list with junk lines (Chen 2026-12-20: 43 external
  // candidates tried one by one). Dart re-filters strictly.
  const candidates = [];
  document.querySelectorAll(
    '[data-embed], [data-player], [data-video], [data-server], ' +
    '[class*=server] a[href], [class*=server] button, .server-item, ' +
    '[class*=line] a[href]'
  ).forEach(el => {
    for (const attr of ['data-embed','data-player','data-video',
        'data-server','data-src','data-url','href','onclick']) {
      const value = el.getAttribute && el.getAttribute(attr);
      if (!value) continue;
      const found = value.match(/https?:\/\/[^"'\s)]+/g) || [];
      found.forEach(u => candidates.push(u.replace(/\\\//g, '/')));
      if (attr !== 'onclick' && attr !== 'href' &&
          (/^\//.test(value) || /embed|player|stream/i.test(value))) {
        const u = resolve(value.trim().replace(/\\\//g, '/'));
        if (u.startsWith('http')) candidates.push(u);
      }
    }
  });
  // Embed addresses that exist only in script/JSON text.
  const textEmbeds = html.replace(/\\\//g, '/')
    .match(/https?:\/\/[^"'\s<>]+\/(?:embed|player|stream)[^"'\s<>]*/g) || [];
  textEmbeds.forEach(u => candidates.push(u));
  return JSON.stringify({
    challenge: document.title.includes('Just a moment') ||
      !!document.querySelector('#challenge-form, .cf-turnstile'),
    url: location.href,
    title: document.title,
    iframeCount: iframeEls.length,
    frames: [...new Set(frames)],
    streams: [...new Set(streams)],
    candidates: [...new Set(candidates)].slice(0, 40),
  });
})()
""";

/// Wake lazy detail lines: scroll the player area into view (lazy
/// iframes only load near the viewport, and the WebView sits covered
/// under the catalog grid) and activate the [index]-th server-line
/// control, whose click swaps in that line's iframe for collection.
/// Only in-page line-switch controls (no link / fragment / data-*)
/// are clicked, so ad anchors are never activated.
String _activateDetailLinesJs(int index) =>
    '''
(() => {
  try {
    document.querySelectorAll('iframe').forEach(
      f => f.scrollIntoView({block: 'center'}));
    window.scrollTo(0, Math.floor(document.body.scrollHeight / 3));
  } catch (e) {}
  const controls = [...document.querySelectorAll(
    '[data-server], [data-embed], [class*=server] a, [class*=server] button, ' +
    '.server-item, [class*=episode] a, [class*=source] a, [class*=line] a')]
    .filter(el => {
      // Only in-page line switches: no link, a fragment link, or a
      // data-server/data-embed control. Same-site navigation links
      // (categories, other works) are never clicked.
      const href = el.getAttribute && el.getAttribute('href');
      return !href || href.startsWith('#') ||
        href.startsWith('javascript:') ||
        el.hasAttribute('data-server') || el.hasAttribute('data-embed');
    });
  const el = controls[$index % Math.max(controls.length, 1)];
  if (el) { el.click(); return 'clicked ' + controls.length; }
  return 'none';
})()
''';

/// Whether an extraction payload is the page we asked for, not
/// the previous page's DOM still showing while navigation
/// commits. Accepting the stale page was the pagination killer:
/// its cards all deduplicated away, added=0 read as "catalog
/// finished", and supjav stopped at 80 titles (Chen 2026-12-20).
bool verificationExtractionMatchesTarget(
  HumanVerificationConfig config,
  Map<String, dynamic>? data,
  String targetUrl,
  int page,
) {
  final pageUrl = '${data?['url'] ?? ''}';
  if (pageUrl.isEmpty || pageUrl == 'about:blank') return false;
  if (!verificationIsSourceUrl(config, pageUrl)) return false;
  final actualPage = verificationListingPageNumber(pageUrl) ?? 1;
  if (actualPage != page) return false;
  final target = Uri.tryParse(targetUrl);
  final actual = Uri.tryParse(pageUrl);
  if (target == null || actual == null) return false;
  String normPath(String path) {
    var value = path.length > 1 && path.endsWith('/')
        ? path.substring(0, path.length - 1)
        : path;
    // Sites may canonicalize page 1 to a /1/ suffix (or the
    // reverse); a trailing segment naming this page is not a
    // different listing.
    final segments = value.split('/');
    if (segments.length > 3 &&
        segments[segments.length - 2] == 'page' &&
        int.tryParse(segments.last) == page) {
      value = segments.sublist(0, segments.length - 2).join('/');
    } else if (segments.length > 2 && int.tryParse(segments.last) == page) {
      value = segments.sublist(0, segments.length - 1).join('/');
    }
    return value;
  }

  return normPath(actual.path) == normPath(target.path);
}

/// Repository for the DTV detail page of a verification-walled
/// title (Chen 2026-12-20: tapping a card opens the detail page
/// first — poster/title/共1集/播放 — then playback resolves in the
/// hidden WebView session). Detail is answered locally with the
/// card's own metadata and exactly one episode: asking the native
/// core would re-fetch the detail page outside the verified
/// WebView fingerprint and fail against the verification wall,
/// leaving an error page with no play button. Everything else
/// delegates to the real repository, and DetailScreen's existing
/// verification branch routes Play into the WebView resolve.
class VerificationDetailRepository extends AppRepository {
  VerificationDetailRepository(this.inner);
  final AppRepository inner;

  @override
  CatalogUpdates get catalogUpdates => inner.catalogUpdates;

  @override
  Future<DramaDetail> detail(Drama drama) async => DramaDetail(drama, [
    Episode({'id': drama.id, 'title': drama.title, 'currentEpisode': 1}, 1),
  ]);

  @override
  Future<void> initialize() => inner.initialize();
  @override
  Future<CatalogPage> catalog(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
  }) => inner.catalog(
    source,
    page: page,
    query: query,
    category: category,
    force: force,
  );
  @override
  Future<CatalogPage> cached(String source, {String category = ''}) =>
      inner.cached(source, category: category);
  @override
  Future<String> cover(Drama drama, {bool force = false}) =>
      inner.cover(drama, force: force);
  @override
  bool coverCached(Drama drama) => inner.coverCached(drama);
  @override
  Future<PlaybackPlan> resolve(
    Drama drama,
    Episode episode, {
    int quality = 0,
  }) => inner.resolve(drama, episode, quality: quality);
  @override
  Future<PlaybackPlan> fallback(PlaybackPlan current) =>
      inner.fallback(current);
  @override
  Future<void> cancelPlayback() => inner.cancelPlayback();
  @override
  Future<void> release(String session) => inner.release(session);
  @override
  Future<void> cancelPreload() => inner.cancelPreload();
  @override
  Future<PlaybackPlan?> preload(
    Drama drama,
    Episode episode, {
    int quality = 0,
    bool online = false,
  }) => inner.preload(drama, episode, quality: quality, online: online);
  @override
  Future<Map<String, dynamic>> cast(
    String command, {
    String device = '',
    Drama? drama,
    Episode? episode,
    int quality = 0,
    int startMs = 0,
  }) => inner.cast(
    command,
    device: device,
    drama: drama,
    episode: episode,
    quality: quality,
    startMs: startMs,
  );
  @override
  Future<Map<String, dynamic>> lan(
    String command,
    Map<String, dynamic> payload,
  ) => inner.lan(command, payload);
}

class _HumanVerificationCatalogViewState
    extends State<HumanVerificationCatalogView> {
  WebViewController? _controller;
  win_webview.WebviewController? _winController;
  bool _winReady = false;
  String? _error;
  bool _verified = false;
  bool _busy = false;
  bool _pageLoaded = false;
  bool _loadTimedOut = false;
  bool _showWebView = false;
  bool _resolving = false;
  int _hijackCount = 0;
  int _blockedFrameCount = 0;
  bool _challengeSeen = false;
  bool _initialPlayStarted = false;
  // Resolution diagnostics (Chen 2026-12-20): which stage each embed
  // line died in, host only — never cookies/session/full URLs.
  String _resolveStage = 'idle';
  int _embedIndex = -1;
  String? _capturedStream;
  final Set<String> _loggedBlocked = {};
  // stream-captured log dedup: one line per stream host per resolve
  // (Jable's detail HTML carries dozens of same-host stream URLs).
  final Set<String> _loggedStreamHosts = {};
  StreamSubscription<String>? _winUrlSub;
  StreamSubscription<dynamic>? _winMessageSub;
  Timer? _loadTimer;
  Timer? _verifyPoll;
  Offset _pointer = const Offset(0.5, 0.45);
  final _pointerFocus = FocusNode(debugLabel: 'verification-browse-pointer');
  String _status = '正在載入驗證頁…';
  List<VerificationCard> _cards = const [];
  // Chip row: registry seed first; for Jable the site's own
  // navigation categories replace the seed once extraction sees
  // them (Chen 2026-12-20). supjav keeps its fixed 全部/最新.
  late List<HumanVerificationCategory> _categories = widget.config.categories;
  late String _selectedCategory = _categories.first.name;
  // Latest catalog navigation requested while busy (header search /
  // chip tap during a load): queued, never silently dropped.
  ({String url, String label})? _pendingCatalogNav;
  // Catalog pagination: current listing (category/search) page 1
  // address, pages loaded so far, and the listing's own next link
  // when extraction found one.
  String _catalogBaseUrl = '';
  String _catalogNextUrl = '';
  int _catalogPage = 1;
  bool _hasMore = false;
  bool _loadingMore = false;
  final _gridScroll = ScrollController();

  /// First page to load: the play-mode detail address only when it
  /// is on the source host; a foreign/ad address never loads.
  String get _initialLoadUrl {
    final play = widget.initialPlayUrl;
    if (play != null && verificationIsSourceUrl(widget.config, play)) {
      return play;
    }
    return widget.config.url;
  }

  @override
  void initState() {
    super.initState();
    _gridScroll.addListener(() {
      if (!_gridScroll.hasClients || _loadingMore || !_hasMore) return;
      if (_gridScroll.position.extentAfter < 600) {
        unawaited(_loadMore());
      }
    });
    // Search comes from the 瀏覽 page's own header search (Chen
    // 2026-12-20: no second search field inside the catalog).
    // Clearing it returns to the selected category listing.
    widget.controller?._search = (query) {
      if (query.trim().isEmpty) {
        final category = verificationResolveCategory(
          _categories,
          _selectedCategory,
        );
        unawaited(_navigateAndExtract(category.url, '載入${category.name}…'));
        return;
      }
      unawaited(_navigateAndExtract(widget.config.searchUrl(query), '搜尋中…'));
    };
    widget.controller?._refresh = () {
      final category = verificationResolveCategory(
        _categories,
        _selectedCategory,
      );
      unawaited(_navigateAndExtract(category.url, '重新載入目錄…'));
    };
    if (widget.debugInitialCards != null) {
      _verified = true;
      _pageLoaded = true;
      _cards = widget.debugInitialCards!;
      _status = '';
      _hasMore = false;
      return;
    }
    // Windows WebView2 shows a plain grey surface while the first page
    // loads; never leave that unexplained — overlay a loading indicator
    // and, after 25s without a finished navigation, a timeout message
    // with retry.
    _loadTimer = Timer(const Duration(seconds: 25), () {
      if (mounted && !_pageLoaded && !_verified) {
        setState(() {
          _loadTimedOut = true;
          _status = '驗證頁載入逾時，請檢查網路後重試';
        });
      }
    });
    _verifyPoll = Timer.periodic(const Duration(seconds: 2), (_) {
      // Play mode too: if the page-finished callback is missed (load
      // completed before the listener attached, hijack, slow embed),
      // resolution must still start instead of leaving the site
      // homepage on screen with no resolve attempt (Chen 2026-12-20
      // log: preload failed, then no VerifyResolve at all).
      if (!_verified && !_busy) {
        unawaited(_maybeEnterCatalog());
      }
    });
    if (Platform.isWindows) {
      unawaited(_initWindows());
    } else {
      _controller = WebViewController()
        ..setJavaScriptMode(JavaScriptMode.unrestricted)
        ..setUserAgent(supjavVerificationUserAgent)
        ..setNavigationDelegate(
          NavigationDelegate(
            onNavigationRequest: (request) {
              // Strict allowlist at all times, including during stream
              // resolution: ad redirects must never load or render.
              if (verificationNavigationAllowed(widget.config, request.url)) {
                return NavigationDecision.navigate;
              }
              // Prevented before loading: the embed page stays alive
              // and resolution continues; count + log the attempt.
              _hijackCount++;
              _logResolve(
                'hijack-blocked stage=$_resolveStage embed=$_embedIndex '
                'host=${Uri.tryParse(request.url)?.host ?? ''}',
              );
              return NavigationDecision.prevent;
            },
            onPageStarted: (_) => unawaited(_injectGuard()),
            onPageFinished: (_) {
              unawaited(_injectGuard());
              if (mounted) setState(() => _pageLoaded = true);
              unawaited(_maybeEnterCatalog());
            },
          ),
        )
        ..addJavaScriptChannel(
          'DtvGuard',
          onMessageReceived: (message) => _handleGuardMessage(message.message),
        )
        ..loadRequest(Uri.parse(_initialLoadUrl));
    }
  }

  Future<void> _initWindows() async {
    final controller = win_webview.WebviewController();
    _winController = controller;
    try {
      final version = await win_webview.WebviewController.getWebViewVersion();
      if (version == null) {
        throw StateError('找不到 Microsoft Edge WebView2 Runtime');
      }
      await controller.initialize();
      await controller.setUserAgent(supjavVerificationUserAgent);
      await controller.setPopupWindowPolicy(
        win_webview.WebviewPopupWindowPolicy.deny,
      );
      // Guard runs before any page script on every navigation: popups
      // and ad redirects are neutralized at the source. Windows has no
      // navigation-request delegate, so Dart-side URL polling during
      // resolution is the backstop that aborts a hijacked embed.
      await controller.addScriptToExecuteOnDocumentCreated(
        verificationGuardScript(widget.config),
      );
      // No NavigationStarting in this plugin: the URL stream is the
      // earliest hijack signal available — stop the load the moment a
      // non-allowlisted host appears during resolution instead of
      // discovering it on the next 700ms poll. The guard script's
      // stream capture (webMessage) usually beats the redirect anyway.
      _winUrlSub = controller.url.listen((url) {
        if (!_resolving || url.isEmpty || url == 'about:blank') return;
        if (verificationNavigationAllowed(widget.config, url)) return;
        _hijackCount++;
        _logResolve(
          'hijack-url stage=$_resolveStage embed=$_embedIndex '
          'host=${Uri.tryParse(url)?.host ?? ''}',
        );
        unawaited(_stopLoading());
      });
      _winMessageSub = controller.webMessage.listen(_handleGuardMessage);
      controller.loadingState.listen((state) {
        if (state == win_webview.LoadingState.navigationCompleted) {
          unawaited(_injectGuard());
          if (mounted) setState(() => _pageLoaded = true);
          unawaited(_maybeEnterCatalog());
        }
      });
      await controller.loadUrl(_initialLoadUrl);
      if (mounted) setState(() => _winReady = true);
    } catch (error) {
      if (mounted) {
        setState(() => _error = 'Windows 內置瀏覽器啟動失敗：$error');
      }
    }
  }

  @override
  void dispose() {
    _loadTimer?.cancel();
    _verifyPoll?.cancel();
    _pointerFocus.dispose();
    unawaited(_winUrlSub?.cancel() ?? Future<void>.value());
    unawaited(_winMessageSub?.cancel() ?? Future<void>.value());
    _gridScroll.dispose();
    unawaited(_winController?.dispose() ?? Future<void>.value());
    super.dispose();
  }

  Future<Object?> _runJs(String script) async {
    if (Platform.isWindows) {
      return _winController?.executeScript(script);
    }
    return _controller?.runJavaScriptReturningResult(script);
  }

  /// TV remote pointer for the revealed verification page: D-pad moves
  /// the overlay pointer, OK clicks the element under it, so the user
  /// can tick the Cloudflare checkbox with the remote alone. Active
  /// only while the WebView itself is what the user must operate;
  /// once the catalog grid shows, D-pad belongs to the grid again.
  bool get _pointerActive =>
      _showWebView || (!_verified && _pageLoaded && !_resolving);

  Future<void> _clickAtPointer(Size size) async {
    final x = (_pointer.dx * size.width).round();
    final y = (_pointer.dy * size.height).round();
    try {
      await _runJs('''
(() => {
  const sx = window.innerWidth / ${size.width};
  const sy = window.innerHeight / ${size.height};
  const cx = $x * sx, cy = $y * sy;
  const el = document.elementFromPoint(cx, cy);
  if (!el) return 'none';
  for (const type of ['pointerdown','mousedown','pointerup','mouseup','click']) {
    el.dispatchEvent(new MouseEvent(type, {bubbles:true, cancelable:true, clientX:cx, clientY:cy, view:window}));
  }
  if (typeof el.click === 'function') el.click();
  return el.tagName;
})()
''');
    } catch (_) {
      // Page mid-navigation; the verify poll keeps checking and the
      // user can press OK again once the challenge settles.
    }
  }

  KeyEventResult _onPointerKey(KeyEvent event, Size size) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    const step = 0.04;
    final key = event.logicalKey;
    Offset? next;
    if (key == LogicalKeyboardKey.arrowLeft) {
      next = _pointer.translate(-step, 0);
    } else if (key == LogicalKeyboardKey.arrowRight) {
      next = _pointer.translate(step, 0);
    } else if (key == LogicalKeyboardKey.arrowUp) {
      next = _pointer.translate(0, -step);
    } else if (key == LogicalKeyboardKey.arrowDown) {
      next = _pointer.translate(0, step);
    } else if (key == LogicalKeyboardKey.select ||
        key == LogicalKeyboardKey.enter ||
        key == LogicalKeyboardKey.numpadEnter ||
        key == LogicalKeyboardKey.space) {
      unawaited(_clickAtPointer(size));
      return KeyEventResult.handled;
    }
    if (next == null) return KeyEventResult.ignored;
    setState(() {
      _pointer = Offset(next!.dx.clamp(0.01, 0.99), next.dy.clamp(0.01, 0.99));
    });
    return KeyEventResult.handled;
  }

  Future<void> _loadUrl(String url) async {
    if (Platform.isWindows) {
      await _winController?.loadUrl(url);
    } else {
      await _controller?.loadRequest(Uri.parse(url));
    }
  }

  Future<void> _injectGuard() async {
    try {
      await _runJs(verificationGuardScript(widget.config));
    } catch (_) {}
  }

  Future<void> _stopLoading() async {
    try {
      if (Platform.isWindows) {
        await _winController?.stop();
      } else {
        await _controller?.runJavaScript('window.stop()');
      }
    } catch (_) {}
  }

  Map<String, dynamic>? _decode(Object? raw) {
    var value = raw;
    if (value is String) {
      // webview_flutter may JSON-quote the returned string once more.
      try {
        value = jsonDecode(value);
      } catch (_) {}
    }
    if (value is String) {
      try {
        value = jsonDecode(value);
      } catch (_) {
        return null;
      }
    }
    return value is Map ? Map<String, dynamic>.from(value) : null;
  }

  Future<Map<String, dynamic>?> _extract(String script) async {
    try {
      return _decode(await _runJs(script));
    } catch (_) {
      return null;
    }
  }

  void _logResolve(String message) =>
      DiaryService.add('[VerifyResolve] $message');

  /// Guard-script reports: a stream captured the instant it appeared
  /// (before any ad redirect could destroy the page), or a blocked
  /// ad script/iframe/redirect host for the debug log.
  void _handleGuardMessage(Object? raw) {
    var value = raw;
    if (value is String) {
      try {
        value = jsonDecode(value);
      } catch (_) {
        return;
      }
    }
    if (value is! Map || value['dtv'] != 1) return;
    final kind = '${value['kind'] ?? ''}';
    if (kind == 'stream') {
      final url = '${value['url'] ?? ''}';
      if (_resolving &&
          url.startsWith('http') &&
          verificationStreamUrlsIn(url).isNotEmpty) {
        _capturedStream ??= url;
        // One log line per stream host per resolve: Jable detail
        // pages carry dozens of same-host stream URLs and flooded
        // the log (49 lines, 45 from one host, Chen 2026-12-20).
        final host = Uri.tryParse(url)?.host ?? '';
        if (_loggedStreamHosts.add(host)) {
          _logResolve(
            'stream-captured stage=$_resolveStage embed=$_embedIndex '
            'host=$host',
          );
        }
      }
    } else if (kind == 'blocked') {
      final key = '${value['what']}:${value['host']}';
      if (_loggedBlocked.add(key)) {
        _logResolve(
          'blocked stage=$_resolveStage embed=$_embedIndex '
          'what=${value['what']} host=${value['host']}',
        );
      }
    }
  }

  /// Fetch-parse one embed line without navigating to it: the HTML is
  /// fetched inside the WebView (session/fingerprint intact) and parsed
  /// as text, so ad scripts never execute. Returns the parsed result,
  /// or null on timeout. CORS-blocked embeds report ok=false.
  Future<Map<String, dynamic>?> _fetchParseEmbed(String embed) async {
    _resolveStage = 'fetch';
    try {
      await _runJs(verificationFetchParseScript(embed));
    } catch (_) {
      return null;
    }
    for (var attempt = 0; attempt < 30; attempt++) {
      await Future<void>.delayed(const Duration(milliseconds: 200));
      if (_capturedStream != null) return null;
      final data = await _extract(
        'window.__dtvFetchResult ? window.__dtvFetchResult : null',
      );
      if (data != null) return data;
    }
    _logResolve(
      'fetch-timeout embed=$_embedIndex '
      'host=${Uri.tryParse(embed)?.host ?? ''}',
    );
    return null;
  }

  /// Cards from one extraction payload: lazy poster candidates
  /// filtered/resolved, duration separated from the title, poster
  /// and title anchors for the same work merged. Only source-host
  /// cards survive — an ad anchor harvested from the catalog page
  /// previously became a card whose tap started resolution on the
  /// ad host (Chen 2026-12-20 log).
  List<VerificationCard> _cardsFromExtraction(Map<String, dynamic>? data) {
    final base = '${data?['url'] ?? ''}'.isNotEmpty
        ? '${data!['url']}'
        : widget.config.url;
    final rows = (data?['items'] as List? ?? const []).whereType<Map>().map((
      row,
    ) {
      final covers = verificationCoverCandidates([
        ...(row['covers'] as List? ?? const []).map((e) => '$e'),
        '${row['cover'] ?? ''}',
      ], base);
      final rawTitle = '${row['title'] ?? ''}';
      final duration = '${row['duration'] ?? ''}'.isNotEmpty
          ? '${row['duration']}'
          : verificationDurationIn(rawTitle);
      return VerificationCard(
        verificationCleanCardTitle(rawTitle),
        '${row['url'] ?? ''}',
        covers.isEmpty ? '' : covers.first,
        duration: duration,
        coverCandidates: covers.skip(1).toList(),
      );
    });
    return verificationMergeCards(rows)
        .where(
          (card) =>
              isVerificationCatalogCard(card.title, card.url) &&
              verificationIsSourceUrl(widget.config, card.url),
        )
        .toList();
  }

  String _nextFromExtraction(Map<String, dynamic>? data, int page) =>
      verificationSanitizedNextUrl(
        widget.config,
        '${data?['next'] ?? ''}',
        page,
      );

  /// Chips mirror the website's navigation (Chen 2026-12-20, both
  /// Jable and supjav): replace the registry seed with the
  /// extracted site categories, keeping the current selection (or
  /// its legacy downgrade).
  void _applySiteCategories(Map<String, dynamic>? data) {
    final rows = data?['categories'];
    if (rows is! List) return;
    final site = verificationSiteCategories(widget.config, rows);
    if (site.isEmpty) return;
    // supjav's extracted menu has no 最新更新 entry (it is the /zh/
    // landing listing, excluded as a language root); keep it first
    // so the landing catalog matches its selected chip.
    _categories =
        widget.sourceId == 'supjav' &&
            !site.any((c) => Uri.tryParse(c.url)?.path == '/zh/')
        ? [
            const HumanVerificationCategory('最新更新', supjavVerificationUrl),
            ...site,
          ]
        : site;
    _selectedCategory = verificationResolveCategory(
      site,
      _selectedCategory,
    ).name;
  }

  /// Catalog pagination diagnostic: page/added/next host+path only
  /// (never query/session), so a stuck-at-N report is diagnosable
  /// from the log Chen sends.
  void _logCatalog(int page, int added, String next) {
    final uri = Uri.tryParse(next);
    final nextLabel = uri == null || next.isEmpty
        ? '-'
        : '${uri.host}${uri.path}';
    DiaryService.add(
      '[VerifyCatalog] source=${widget.sourceId} page=$page '
      'added=$added total=${_cards.length} next=$nextLabel '
      'hasMore=$_hasMore',
    );
  }

  Future<void> _maybeEnterCatalog() async {
    if (widget.initialPlayUrl != null) {
      if (_initialPlayStarted || _busy) return;
      _initialPlayStarted = true;
      unawaited(
        _play(
          VerificationCard(
            widget.initialPlayTitle.isEmpty
                ? widget.config.name
                : widget.initialPlayTitle,
            widget.initialPlayUrl!,
            widget.initialPlayCover,
          ),
          alreadyLoaded: true,
        ),
      );
      return;
    }
    if (_verified || _busy) return;
    // Give the challenge page a moment to settle / auto-pass.
    await Future<void>.delayed(const Duration(milliseconds: 800));
    final data = await _extract(_extractCardsJs);
    if (!mounted || data == null) return;
    final pageUrl = '${data['url'] ?? ''}';
    if (pageUrl.isNotEmpty &&
        !verificationIsSourceUrl(widget.config, pageUrl) &&
        pageUrl != 'about:blank') {
      // Ad hijack during verification/catalog load: abort and return to
      // the source page instead of leaving the ad on screen.
      _hijackCount++;
      await _stopLoading();
      setState(() => _status = '已攔截廣告跳轉，正在重新載入驗證頁…');
      await _loadUrl(widget.config.url);
      return;
    }
    final items = _cardsFromExtraction(data);
    if (data['challenge'] == true) {
      setState(
        () => _status = '站方仍顯示驗證頁：請在下方頁面親自完成 Cloudflare 驗證（勾選框），完成後會自動載入目錄',
      );
      return;
    }
    if (items.isEmpty) {
      setState(() => _status = '驗證頁已載入但讀不到作品，正在等待頁面完成…');
      return;
    }
    unawaited(SupjavVerificationStore.saveVerifiedAt(widget.sourceId));
    setState(() {
      _verified = true;
      _applySiteCategories(data);
      _cards = items;
      _catalogBaseUrl = widget.config.url;
      _catalogNextUrl = _nextFromExtraction(data, 1);
      _catalogPage = 1;
      _hasMore = _catalogNextUrl.isNotEmpty || items.length >= 20;
      _status = '';
    });
    _logCatalog(1, items.length, _catalogNextUrl);
  }

  Future<void> _navigateAndExtract(
    String url,
    String label, {
    bool append = false,
    int page = 1,
  }) async {
    if (_busy || _loadingMore) {
      // Header search / chip tap during a load: queue the latest
      // request instead of dropping it on the floor.
      if (!append) _pendingCatalogNav = (url: url, label: label);
      return;
    }
    setState(() {
      if (append) {
        _loadingMore = true;
      } else {
        _busy = true;
        _status = label;
      }
    });
    try {
      await _loadUrl(url);
      for (var attempt = 0; attempt < 24; attempt++) {
        await Future<void>.delayed(const Duration(milliseconds: 700));
        final data = await _extract(_extractCardsJs);
        if (data?['challenge'] == true) {
          if (mounted) {
            setState(() {
              _verified = false;
              _hasMore = false;
              _status = '驗證已過期或站方仍阻擋：請在下方頁面重新完成人工驗證，完成後會自動載入';
            });
          }
          return;
        }
        // Wait for the target page itself; the previous listing's
        // DOM must never satisfy this load (see above).
        if (!verificationExtractionMatchesTarget(
          widget.config,
          data,
          url,
          page,
        )) {
          continue;
        }
        final items = _cardsFromExtraction(data);
        if (items.isEmpty) {
          // Target page reached but still empty after settling:
          // a genuine no-result search/category, not a timeout.
          if (!append && attempt >= 8 && mounted) {
            setState(() {
              _verified = true;
              _applySiteCategories(data);
              _cards = const [];
              _catalogBaseUrl = url;
              _catalogNextUrl = '';
              _catalogPage = page;
              _hasMore = false;
              _status = '找不到作品，請換個關鍵字或分類';
            });
            _logCatalog(page, 0, '');
            return;
          }
          continue;
        }
        unawaited(SupjavVerificationStore.saveVerifiedAt(widget.sourceId));
        if (mounted) {
          var added = items.length;
          setState(() {
            _verified = true;
            _applySiteCategories(data);
            final next = _nextFromExtraction(data, page);
            if (append) {
              final merged = verificationMergeCards([..._cards, ...items]);
              added = merged.length - _cards.length;
              // Only a target page that genuinely adds nothing is
              // the end; a full page or a valid next link keeps
              // pagination alive past any fixed count.
              _hasMore = added > 0 && (next.isNotEmpty || items.length >= 20);
              _cards = merged;
            } else {
              _cards = items;
              _catalogBaseUrl = url;
              _hasMore = next.isNotEmpty || items.length >= 20;
            }
            _catalogNextUrl = next;
            _catalogPage = page;
            _status = '';
          });
          _logCatalog(page, added, _catalogNextUrl);
        }
        return;
      }
      if (mounted) {
        setState(() {
          // A timed-out append is not the end of the catalog: keep
          // 載入更多 available for retry instead of claiming the
          // listing is finished.
          _status = append
              ? '載入更多失敗：站方沒有回應，已顯示目前目錄，可再按載入更多重試'
              : '載入逾時：站方沒有回應作品列表，請檢查網路後重試';
        });
      }
    } finally {
      if (mounted) {
        setState(() {
          _busy = false;
          _loadingMore = false;
        });
      }
      final pending = _pendingCatalogNav;
      _pendingCatalogNav = null;
      if (pending != null && mounted) {
        unawaited(_navigateAndExtract(pending.url, pending.label));
      }
    }
  }

  /// Scroll/button pagination for 全部/最新 and search alike: the
  /// listing's own next link first, registry-shaped derivation as
  /// fallback; appended pages are deduplicated by work URL.
  Future<void> _loadMore() async {
    if (!_hasMore || _busy || _loadingMore || _catalogBaseUrl.isEmpty) {
      return;
    }
    final nextPage = _catalogPage + 1;
    if (nextPage > 200) {
      setState(() => _hasMore = false);
      return;
    }
    final url = _catalogNextUrl.isNotEmpty
        ? _catalogNextUrl
        : verificationNextPageUrl(widget.config, _catalogBaseUrl, nextPage);
    await _navigateAndExtract(url, '載入更多…', append: true, page: nextPage);
  }

  /// Streams from a fetch-parse result, including packed-script blocks.
  List<String> _streamsFromFetched(Map<String, dynamic> fetched) {
    final streams = _stringList(fetched['streams']);
    final seen = streams.toSet();
    for (final snippet in (fetched['packed'] as List? ?? const []).map(
      (e) => '$e',
    )) {
      final unpacked = verificationUnpackPacked(snippet);
      if (unpacked == null) continue;
      for (final url in verificationStreamUrlsIn(unpacked)) {
        if (seen.add(url)) streams.add(url);
      }
    }
    if (streams.length > _stringList(fetched['streams']).length) {
      _logResolve('packed-stream embed=$_embedIndex streams=${streams.length}');
    }
    return streams;
  }

  /// CORS fallback: fetch-parse from the detail page fails with a
  /// TypeError for cross-origin embeds without CORS headers (Chen
  /// 2026-12-20 log). Navigate the hidden WebView to the embed
  /// origin first, then the same fetch is same-origin and readable —
  /// still without executing the embed page's ad scripts. A real
  /// challenge on the embed origin is revealed for the user to pass
  /// personally; an ad hijack aborts to the navigation stage.
  Future<Map<String, dynamic>?> _sameOriginFetchParse(
    String embed,
    int index,
  ) async {
    final uri = Uri.parse(embed);
    _resolveStage = 'same-origin';
    _logResolve('same-origin embed=$index host=${uri.host}');
    await _loadUrl('${uri.scheme}://${uri.host}/');
    var challengeRevealed = false;
    for (var attempt = 0; attempt < 440; attempt++) {
      if (!challengeRevealed && attempt >= 40) break;
      await Future<void>.delayed(const Duration(milliseconds: 150));
      if (_capturedStream != null) return null;
      if (attempt % 4 != 3) continue;
      final data = await _extract(_extractStreamJs);
      final pageUrl = '${data?['url'] ?? ''}';
      if (pageUrl.isEmpty || pageUrl == 'about:blank') continue;
      if (!verificationNavigationAllowed(widget.config, pageUrl)) {
        _hijackCount++;
        _logResolve(
          'hijack-same-origin embed=$index '
          'host=${Uri.tryParse(pageUrl)?.host ?? ''}',
        );
        await _stopLoading();
        if (mounted && _showWebView) {
          setState(() => _showWebView = false);
        }
        return null;
      }
      if (data?['challenge'] == true) {
        if (verificationRevealAllowed(
          widget.config,
          challenge: true,
          url: pageUrl,
        )) {
          _challengeSeen = true;
          challengeRevealed = true;
          _revealWebView('播放站需要人工驗證，請在下方頁面親自完成，完成後會自動播放');
        }
        continue;
      }
      if (Uri.tryParse(pageUrl)?.host.toLowerCase() == uri.host.toLowerCase()) {
        if (mounted && _showWebView) {
          setState(() => _showWebView = false);
        }
        return _fetchParseEmbed(embed);
      }
    }
    _logResolve('same-origin-timeout embed=$index host=${uri.host}');
    return null;
  }

  /// Navigate one embed line under the guard/overlay. Returns the
  /// line result for diagnostics: played / nested / hijack /
  /// challenge / timeout. Nested allowlisted lines append to
  /// [frames] so the caller tries them next.
  Future<String> _navigateEmbed(
    VerificationCard card,
    String embed,
    int index,
    List<String> frames,
  ) async {
    _resolveStage = 'navigate';
    await _loadUrl(embed);
    var challengeRevealed = false;
    var result = 'timeout';
    // Poll fast (150ms) and check instant capture first; full DOM
    // extraction every ~600ms. ~15s per line normally; once a real
    // challenge is revealed the user gets ~84s to complete it.
    for (var inner = 0; inner < 560; inner++) {
      if (!challengeRevealed && inner >= 100) break;
      await Future<void>.delayed(const Duration(milliseconds: 150));
      if (_capturedStream != null) {
        await _openPlayer(card, _capturedStream!, embed);
        return 'played';
      }
      // Many embed players only build the stream after a play click.
      // Click the play affordance (guard still blocks popups and
      // off-allowlist navigation; the overlay keeps ads unseen).
      if (!challengeRevealed && (inner == 13 || inner == 40)) {
        _logResolve('auto-click embed=$index');
        try {
          await _runJs(r'''
(() => {
  const el = document.querySelector(
    '.vjs-big-play-button, .jw-icon-display, [class*=play-button], ' +
    '[class*=play_btn], button[aria-label*=Play], video');
  if (el) { el.click(); return 'clicked'; }
  const center = document.elementFromPoint(
    window.innerWidth / 2, window.innerHeight / 2);
  if (center) { center.click(); return 'center'; }
  return 'none';
})()
''');
        } catch (_) {}
        continue;
      }
      if (inner % 4 != 3) continue;
      final data = await _extract(_extractStreamJs);
      final pageUrl = '${data?['url'] ?? ''}';
      if (pageUrl.isNotEmpty &&
          pageUrl != 'about:blank' &&
          !verificationNavigationAllowed(widget.config, pageUrl)) {
        // Hijacked despite the guard (Windows has no navigation
        // interception): abort at once, next line, still covered.
        await _stopLoading();
        if (mounted && _showWebView) {
          setState(() => _showWebView = false);
        }
        _logResolve(
          'hijack-navigate embed=$index '
          'host=${Uri.tryParse(pageUrl)?.host ?? ''}',
        );
        result = 'hijack';
        break;
      }
      final streams = _stringList(data?['streams']);
      if (streams.isNotEmpty) {
        await _openPlayer(card, streams.first, embed);
        return 'played';
      }
      final found = _stringList(data?['frames']);
      final nested = verificationEmbedLines(
        widget.config,
        found,
        _stringList(data?['candidates']),
        detailUrl: embed,
      ).where((f) => f != embed && !frames.contains(f)).toList();
      _blockedFrameCount = found.where((f) => !nested.contains(f)).length;
      if (nested.isNotEmpty && data?['challenge'] != true) {
        for (final line in nested) {
          if (frames.length >= maxVerificationEmbedLines) break;
          frames.add(line);
        }
        result = 'nested';
        break;
      }
      if (verificationRevealAllowed(
        widget.config,
        challenge: data?['challenge'] == true,
        url: pageUrl,
      )) {
        _challengeSeen = true;
        challengeRevealed = true;
        result = 'challenge';
        _revealWebView('播放站需要人工驗證，請在下方頁面親自完成，完成後會自動播放');
      }
    }
    if (challengeRevealed && result == 'challenge') {
      // Challenge was revealed but never cleared within the window.
      return 'challenge';
    }
    return result;
  }

  Future<String> _currentWebViewUrl() async {
    try {
      final raw = await _runJs('location.href');
      return '${raw ?? ''}'.replaceAll('"', '');
    } catch (_) {
      return '';
    }
  }

  /// Before entering a detail page, the hidden WebView must be on
  /// the source site: a previous resolve may have left it on an
  /// embed/ad host (or about:blank after playback), and navigating
  /// straight to detail from there loses the verified catalog
  /// session context and lets ad scripts ride along. Return to the
  /// catalog listing first, then enter detail (Chen 2026-12-20).
  Future<void> _returnToSourcePageIfNeeded() async {
    final current = await _currentWebViewUrl();
    if (verificationIsSourceUrl(widget.config, current)) return;
    _logResolve(
      'detail-return-catalog host=${Uri.tryParse(current)?.host ?? ''}',
    );
    await _loadUrl(
      _catalogBaseUrl.isNotEmpty ? _catalogBaseUrl : widget.config.url,
    );
    for (var attempt = 0; attempt < 16; attempt++) {
      await Future<void>.delayed(const Duration(milliseconds: 500));
      final url = await _currentWebViewUrl();
      if (verificationIsSourceUrl(widget.config, url)) return;
    }
  }

  Future<void> _play(
    VerificationCard card, {
    bool alreadyLoaded = false,
  }) async {
    if (_busy) return;
    if (!verificationIsSourceUrl(widget.config, card.url)) {
      // A card/detail address off the source host is an ad or stale
      // foreign link, never a detail page (Chen 2026-12-20 log:
      // resolution started on an ad host). Fail formally and park
      // the WebView back on the catalog.
      _logResolve('detail-rejected host=${Uri.tryParse(card.url)?.host ?? ''}');
      if (mounted) {
        setState(() => _status = '播放解析失敗：作品連結不在站方網域，請重新整理目錄');
      }
      await _loadUrl(
        _catalogBaseUrl.isNotEmpty ? _catalogBaseUrl : widget.config.url,
      );
      return;
    }
    setState(() {
      _busy = true;
      _resolving = true;
      _showWebView = false;
      _hijackCount = 0;
      _blockedFrameCount = 0;
      _challengeSeen = false;
      _resolveStage = 'detail';
      _embedIndex = -1;
      _capturedStream = null;
      _loggedBlocked.clear();
      _loggedStreamHosts.clear();
      _status = '正在解析播放串流…';
    });
    _logResolve('detail-start host=${Uri.tryParse(card.url)?.host ?? ''}');
    try {
      if (!alreadyLoaded) {
        await _returnToSourcePageIfNeeded();
        await _loadUrl(card.url);
      }
      // Detail page: collect ALL allowlisted embed lines, then try
      // each in turn. Collection waits until the line count is
      // stable (lazy-loaded server tabs) instead of breaking on the
      // first iframe — Chen's 2026-12-20 log shows only embed=0 was
      // ever tried. An embed zone may demand its own human
      // verification — uncover the WebView only for that real
      // challenge so the user can pass it personally; ad redirects
      // are blocked and never revealed.
      final frames = <String>[];
      var detailReloads = 0;
      var stablePolls = 0;
      var lastFrameCount = 0;
      var detailUrl = card.url;
      var lastDiagSignature = '';
      for (var attempt = 0; attempt < 300; attempt++) {
        if (!_challengeSeen && attempt >= 60) break;
        await Future<void>.delayed(const Duration(milliseconds: 350));
        if (_capturedStream != null) {
          await _openPlayer(card, _capturedStream!, detailUrl);
          return;
        }
        // Wake lazy lines only while nothing has been collected:
        // scroll the player into view and cycle server-line
        // controls. Jable exposes its stream immediately, so this
        // never runs on its working path.
        if (frames.isEmpty && attempt >= 4 && attempt % 4 == 0) {
          try {
            await _runJs(_activateDetailLinesJs(attempt ~/ 4));
          } catch (_) {}
        }
        final data = await _extract(_extractStreamJs);
        final pageUrl = '${data?['url'] ?? ''}';
        if (pageUrl.isNotEmpty &&
            pageUrl != 'about:blank' &&
            !verificationDetailNavigationAllowed(widget.config, pageUrl)) {
          // Top-level navigation off the source host during detail
          // collection (ad hijack or mirror redirect): stop it,
          // reload the detail page, keep resolving under the overlay.
          _hijackCount++;
          _logResolve(
            'hijack-detail host=${Uri.tryParse(pageUrl)?.host ?? ''}',
          );
          await _stopLoading();
          if (detailReloads >= 2) break;
          detailReloads++;
          await _loadUrl(detailUrl);
          continue;
        }
        final streams = _stringList(data?['streams']);
        if (streams.isNotEmpty) {
          await _openPlayer(card, streams.first, detailUrl);
          return;
        }
        final found = _stringList(data?['frames']);
        final candidateUrls = _stringList(data?['candidates']);
        final lines = verificationEmbedLines(
          widget.config,
          found,
          candidateUrls,
          detailUrl: detailUrl,
        );
        // Excluded frames this poll (ad slots), not a running sum
        // inflated by every poll.
        _blockedFrameCount = found.where((f) => !lines.contains(f)).length;
        for (final line in lines) {
          if (frames.length >= maxVerificationEmbedLines) break;
          if (!frames.contains(line)) frames.add(line);
        }
        // Diagnosis (host/count only): how many iframes exist, how
        // many candidates, and on which hosts — logged only when
        // the picture changes.
        final hosts = <String>{
          for (final f in [...found, ...candidateUrls])
            Uri.tryParse(f)?.host ?? '',
        }..remove('');
        final signature =
            '${data?['iframeCount']}/${found.length}/'
            '${candidateUrls.length}/${frames.length}/${hosts.join(',')}';
        if (signature != lastDiagSignature) {
          lastDiagSignature = signature;
          _logResolve(
            'detail-poll iframes=${data?['iframeCount'] ?? -1} '
            'frames=${found.length} candidates=${candidateUrls.length} '
            'lines=${frames.length} hosts=${hosts.join(',')}',
          );
        }
        if (frames.length == lastFrameCount) {
          stablePolls++;
        } else {
          stablePolls = 0;
          lastFrameCount = frames.length;
        }
        // ~1s of stability after the first line, or ~6s total with
        // at least one line: enough for lazy server tabs to appear.
        if (frames.isNotEmpty && (stablePolls >= 3 || attempt >= 17)) {
          break;
        }
        if (verificationRevealAllowed(
          widget.config,
          challenge: data?['challenge'] == true,
          url: pageUrl,
        )) {
          _challengeSeen = true;
          _revealWebView('請在下方頁面親自完成驗證，完成後會自動繼續');
        } else if (_showWebView && data?['challenge'] != true) {
          if (mounted) setState(() => _showWebView = false);
        }
      }
      _logResolve(
        'detail-done embeds=${frames.length} blocked=$_blockedFrameCount '
        'hijacks=$_hijackCount challenge=$_challengeSeen',
      );
      // Index loop: nested allowlisted lines append while iterating,
      // and EVERY line is tried. Per line: fetch-parse first (no
      // navigation, ad scripts never run); on CORS failure retry
      // fetch-parse same-origin from the embed origin; only then
      // navigate the embed under the guard, where stream capture
      // posts back instantly.
      for (var index = 0; index < frames.length; index++) {
        final embed = frames[index];
        _embedIndex = index;
        _capturedStream = null;
        _loggedBlocked.clear();
        var result = 'timeout';
        // Unknown-host embed-like lines (rotated embed zone) are
        // fetch-parsed as text only: never navigated to, never
        // revealed, no same-origin visit to their origin.
        final allowedLine = verificationNavigationAllowed(widget.config, embed);
        var fetched = await _fetchParseEmbed(embed);
        if (_capturedStream != null) {
          await _openPlayer(card, _capturedStream!, embed);
          return;
        }
        if (fetched != null && fetched['ok'] != true) {
          _logResolve(
            'fetch-failed embed=$index '
            'host=${Uri.tryParse(embed)?.host ?? ''} '
            'error=${fetched['error']}',
          );
          fetched = allowedLine
              ? await _sameOriginFetchParse(embed, index)
              : null;
          if (_capturedStream != null) {
            await _openPlayer(card, _capturedStream!, embed);
            return;
          }
        }
        var navigate = allowedLine;
        if (fetched != null && fetched['ok'] == true) {
          final finalUrl = '${fetched['finalUrl'] ?? ''}';
          final streams = _streamsFromFetched(fetched);
          _logResolve(
            'fetch embed=$index host=${Uri.tryParse(embed)?.host ?? ''} '
            'status=${fetched['status']} streams=${streams.length} '
            'challenge=${fetched['challenge'] == true}',
          );
          if (finalUrl.isNotEmpty &&
              !verificationNavigationAllowed(widget.config, finalUrl) &&
              Uri.tryParse(finalUrl)?.host != Uri.tryParse(embed)?.host) {
            // Embed server itself redirects to an ad host: navigating
            // would be hijacked too — skip straight to the next line.
            _hijackCount++;
            _logResolve(
              'hijack-fetch-redirect embed=$index '
              'host=${Uri.tryParse(finalUrl)?.host ?? ''}',
            );
            result = 'redirect';
            navigate = false;
          } else if (streams.isNotEmpty) {
            await _openPlayer(card, streams.first, embed);
            return;
          } else {
            final nested = verificationEmbedLines(
              widget.config,
              _stringList(
                fetched['frames'],
              ).map((f) => Uri.parse(embed).resolve(f).toString()).toList(),
              const [],
              detailUrl: embed,
            ).where((f) => f != embed && !frames.contains(f)).toList();
            if (nested.isNotEmpty && fetched['challenge'] != true) {
              for (final line in nested) {
                if (frames.length >= maxVerificationEmbedLines) break;
                frames.add(line);
              }
              result = 'nested';
              navigate = false;
            }
            // Challenge HTML or a stream built only by page scripts:
            // navigate so the user can verify / the player can run.
          }
        }
        if (navigate) {
          result = await _navigateEmbed(card, embed, index, frames);
          if (result == 'played') return;
        }
        _logResolve(
          'embed-done embed=$index of=${frames.length} '
          'host=${Uri.tryParse(embed)?.host ?? ''} '
          'result=$result hijacks=$_hijackCount',
        );
      }
      _resolveStage = 'done';
      _logResolve(
        'resolve-failed embeds=${frames.length} hijacks=$_hijackCount '
        'blocked=$_blockedFrameCount challenge=$_challengeSeen',
      );
      // Park the hidden WebView; the catalog grid stays in front.
      await _loadUrl('about:blank');
      if (mounted) {
        // Failure category stays screenshot-distinguishable without
        // exposing ad domains or English errors.
        setState(() {
          _status = _hijackCount > 0
              ? '播放解析失敗：線路被廣告跳轉攔截（$_hijackCount 次），請換一部或稍後重試（詳情見播放除錯紀錄）'
              : _challengeSeen
              ? '播放解析失敗：驗證未完成或已逾時，請再試一次'
              : frames.isEmpty && _blockedFrameCount > 0
              ? '播放解析失敗：播放線路不在允許清單（攔截 $_blockedFrameCount 條），請回報此畫面'
              : '播放解析失敗：找不到可播放串流（線路逾時），請換一部或稍後重試';
        });
      }
    } finally {
      if (mounted) {
        setState(() {
          _busy = false;
          _resolving = false;
          _showWebView = false;
        });
      }
    }
  }

  List<String> _stringList(Object? raw) => (raw as List? ?? const [])
      .map((e) => '$e')
      .where((e) => e.startsWith('http'))
      .toList();

  void _revealWebView(String status) {
    if (!mounted) return;
    setState(() {
      _showWebView = true;
      _status = status;
    });
  }

  /// Card tap opens the shared DTV detail page first (poster /
  /// title / 共1集 / 播放), exactly like every other source; Play
  /// there routes back into the hidden-WebView resolve via
  /// DetailScreen's verification branch, and returning from the
  /// detail page lands on this catalog grid (Chen 2026-12-20).
  Future<void> _openDetail(VerificationCard card) async {
    if (_busy) return;
    // Playback return lands on the 瀏覽 catalog (Chen 2026-12-20),
    // not back on the detail page or the site homepage. Detail
    // Play pushes the resolve screen and then the player; when
    // both have popped and only the detail route remains, pop it
    // too. A failed resolve (resolve screen backed out of without
    // a player ever opening) keeps the detail page for retry.
    var depth = 0;
    var maxDepth = 0;
    var detailPopped = false;
    void onNavigation() {
      final change = appNavigationObserver.changes.value;
      if (change == null) return;
      switch (change.event) {
        case AppNavigationEvent.push:
          depth++;
          if (depth > maxDepth) maxDepth = depth;
        case AppNavigationEvent.pop:
        case AppNavigationEvent.remove:
          depth--;
        case AppNavigationEvent.replace:
          break;
      }
      if (!detailPopped && maxDepth >= 3 && depth == 1 && mounted) {
        detailPopped = true;
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted && ModalRoute.of(context)?.isCurrent == false) {
            Navigator.of(context).pop();
          }
        });
      }
    }

    appNavigationObserver.changes.addListener(onNavigation);
    try {
      await Navigator.of(context).push<void>(
        MaterialPageRoute(
          builder: (_) => DetailScreen(
            drama: verificationCardDrama(widget.config, card),
            repository: VerificationDetailRepository(widget.repository),
            store: widget.store,
          ),
        ),
      );
    } finally {
      appNavigationObserver.changes.removeListener(onNavigation);
    }
  }

  Future<void> _openPlayer(
    VerificationCard card,
    String stream,
    String referer,
  ) async {
    if (!mounted) return;
    final drama = Drama(
      id: '${widget.sourceId}:${Uri.parse(card.url).path}',
      source: widget.sourceId,
      sourceId: Uri.parse(card.url).path,
      title: card.title,
      cover: card.cover,
      episodes: 1,
    );
    final detail = DramaDetail(drama, [
      Episode({'id': drama.id, 'title': card.title, 'currentEpisode': 1}, 1),
    ]);
    await Navigator.of(context).push<void>(
      MaterialPageRoute(
        builder: (_) => PlayerScreen(
          detail: detail,
          initialIndex: 0,
          repository: widget.repository,
          store: widget.store,
          preparedPlan: PlaybackPlan(
            url: stream,
            headers: {
              'Referer': referer,
              'User-Agent': supjavVerificationUserAgent,
            },
          ),
          allowOnlineFallback: false,
        ),
      ),
    );
    if (!mounted) return;
    if (widget.popAfterPlay) {
      // Detail-page play mode: back means back to the detail page,
      // never the site homepage left in the WebView.
      Navigator.of(context).pop();
      return;
    }
    // Embedded catalog: the grid (cards retained in state) is what
    // the user returns to. Park the hidden WebView on about:blank so
    // embed-page ad scripts cannot keep running under the grid; the
    // session cookies persist for the next selection.
    setState(() => _status = '');
    await _loadUrl('about:blank');
  }

  Widget _webview() {
    if (widget.debugInitialCards != null) {
      return const SizedBox.expand();
    }
    if (_error != null) {
      return Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Text(_error!, textAlign: TextAlign.center),
        ),
      );
    }
    if (Platform.isWindows) {
      if (!_winReady || _winController == null) {
        return const Center(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              CircularProgressIndicator(),
              SizedBox(height: 16),
              Text('正在啟動 Windows 內置瀏覽器…'),
            ],
          ),
        );
      }
      return win_webview.Webview(_winController!);
    }
    return WebViewWidget(controller: _controller!);
  }

  @override
  Widget build(BuildContext context) {
    // Same browse-page layout as every other source (Chen
    // 2026-12-20): header search lives on the 瀏覽 page, then the
    // shared category chip row, then the poster grid. No in-catalog
    // search field and no 已載入 N 部 status line; the status row
    // only appears for verification / loading / failure.
    final showStatus = !_verified || _busy || _status.isNotEmpty;
    return Column(
      children: [
        if (showStatus)
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 10, 16, 6),
            child: Row(
              children: [
                if (_busy || !_verified) ...[
                  const SizedBox(
                    width: 18,
                    height: 18,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  ),
                  const SizedBox(width: 10),
                ],
                Expanded(
                  child: Text(
                    AppLayout.isTelevision(context) && _pointerActive
                        ? '$_status\n電視操作：方向鍵移動指標，OK 點擊驗證框'
                        : _status,
                  ),
                ),
              ],
            ),
          ),
        if (_verified && widget.initialPlayUrl == null)
          CatalogFilters(
            key: ValueKey('verification-filters-${widget.sourceId}'),
            categories: [
              for (final category in _categories)
                CatalogCategory(category.name, category.name),
            ],
            category: _selectedCategory,
            onCategory: (name) {
              final category = verificationResolveCategory(_categories, name);
              setState(() => _selectedCategory = category.name);
              unawaited(
                _navigateAndExtract(category.url, '載入${category.name}…'),
              );
            },
            onRetry: () {
              final category = verificationResolveCategory(
                _categories,
                _selectedCategory,
              );
              unawaited(_navigateAndExtract(category.url, '重新載入目錄…'));
            },
          ),
        Expanded(
          child: LayoutBuilder(
            builder: (context, constraints) {
              final size = Size(constraints.maxWidth, constraints.maxHeight);
              final pointerActive =
                  AppLayout.isTelevision(context) && _pointerActive;
              return Focus(
                focusNode: _pointerFocus,
                autofocus: pointerActive,
                canRequestFocus: pointerActive,
                onKeyEvent: pointerActive
                    ? (node, event) => _onPointerKey(event, size)
                    : null,
                child: Stack(
                  children: [
                    // WebView stays alive (session/fingerprint) under the
                    // catalog grid; it is the data path, not just verification.
                    Positioned.fill(child: _webview()),
                    if (!_verified && !_pageLoaded)
                      Positioned.fill(
                        child: ColoredBox(
                          color: Theme.of(context).scaffoldBackgroundColor,
                          child: Center(
                            child: Column(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                const CircularProgressIndicator(),
                                const SizedBox(height: 16),
                                Text(
                                  _loadTimedOut
                                      ? '驗證頁載入逾時，請檢查網路後重試'
                                      : '正在載入 ${widget.config.name} 驗證頁…',
                                ),
                                if (_loadTimedOut) ...[
                                  const SizedBox(height: 16),
                                  FilledButton.icon(
                                    onPressed: () {
                                      setState(() {
                                        _loadTimedOut = false;
                                        _status = '正在重新載入驗證頁…';
                                      });
                                      unawaited(_loadUrl(widget.config.url));
                                    },
                                    icon: const Icon(Icons.refresh_rounded),
                                    label: const Text('重新載入'),
                                  ),
                                ],
                              ],
                            ),
                          ),
                        ),
                      ),
                    if (_verified && !_showWebView)
                      Positioned.fill(
                        child: ColoredBox(
                          color: Theme.of(context).scaffoldBackgroundColor,
                          // Same catalog format as every other source:
                          // dramaGridDelegate + DramaTile (2:3 poster,
                          // two-line title, duration badge, source
                          // subtitle, shared cover cache/fallback).
                          child: LayoutBuilder(
                            builder: (context, gridConstraints) {
                              final padding = gridConstraints.maxWidth < 600
                                  ? 16.0
                                  : 24.0;
                              final gridWidth =
                                  gridConstraints.maxWidth - 2 * padding;
                              return CustomScrollView(
                                controller: _gridScroll,
                                physics: const AlwaysScrollableScrollPhysics(),
                                slivers: [
                                  SliverPadding(
                                    padding: EdgeInsets.fromLTRB(
                                      padding,
                                      0,
                                      padding,
                                      16,
                                    ),
                                    sliver: SliverGrid(
                                      gridDelegate: dramaGridDelegate(
                                        context,
                                        gridWidth,
                                      ),
                                      delegate: SliverChildBuilderDelegate((
                                        context,
                                        index,
                                      ) {
                                        final card = _cards[index];
                                        return DramaTile(
                                          key: ValueKey(card.url),
                                          drama: verificationCardDrama(
                                            widget.config,
                                            card,
                                          ),
                                          repository: widget.repository,
                                          subtitle: widget.config.name,
                                          onTap: () =>
                                              unawaited(_openDetail(card)),
                                        );
                                      }, childCount: _cards.length),
                                    ),
                                  ),
                                  SliverToBoxAdapter(
                                    child: Padding(
                                      padding: const EdgeInsets.only(
                                        bottom: 24,
                                      ),
                                      child: Center(
                                        child: _loadingMore
                                            ? const CircularProgressIndicator()
                                            : _hasMore
                                            ? OutlinedButton.icon(
                                                onPressed: () =>
                                                    unawaited(_loadMore()),
                                                icon: const Icon(
                                                  Icons.expand_more_rounded,
                                                ),
                                                label: const Text('載入更多'),
                                              )
                                            : Text(
                                                '已經看到這裡的全部劇集',
                                                style: TextStyle(
                                                  color: Theme.of(context)
                                                      .colorScheme
                                                      .onSurfaceVariant,
                                                  fontSize: 12,
                                                ),
                                              ),
                                      ),
                                    ),
                                  ),
                                ],
                              );
                            },
                          ),
                        ),
                      ),
                    // Resolution cover: the WebView stays hidden while
                    // resolving, so an ad page can never be seen even if a
                    // redirect slips past the guard before it is aborted.
                    // Only a real challenge sets _showWebView and lifts it.
                    if (_resolving && !_showWebView)
                      Positioned.fill(
                        child: ColoredBox(
                          color: Theme.of(context).scaffoldBackgroundColor,
                          child: Center(
                            child: Column(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                const CircularProgressIndicator(),
                                const SizedBox(height: 16),
                                Text(_status),
                              ],
                            ),
                          ),
                        ),
                      ),
                    if (pointerActive)
                      Positioned(
                        left: _pointer.dx * size.width - 14,
                        top: _pointer.dy * size.height - 14,
                        child: const IgnorePointer(
                          child: Icon(
                            Icons.navigation_rounded,
                            size: 28,
                            color: Colors.amber,
                            shadows: [
                              Shadow(color: Colors.black, blurRadius: 6),
                            ],
                          ),
                        ),
                      ),
                  ],
                ),
              );
            },
          ),
        ),
      ],
    );
  }
}
