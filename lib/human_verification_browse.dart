import 'dart:async';
import 'dart:convert';
import 'dart:io'
    show
        ContentType,
        HttpClient,
        HttpDate,
        HttpServer,
        HttpStatus,
        InternetAddress,
        Platform;
import 'dart:math' show Random;

import 'package:flutter/material.dart';
import 'package:crypto/crypto.dart' as crypto_lib;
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
import 'filter_collapse.dart';
import 'local_store.dart';
import 'models.dart';
import 'player_screen.dart';
import 'human_verification.dart';
import 'ui_localization.dart';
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

/// One episode of a grouped verification card (5lxtv, Chen
/// 2026-12-22: the same work's 第2-7集 each took a catalog card).
/// The episode keeps its own detail address so the detail page
/// can list episodes and play the selected one; grouping never
/// invents an address the site did not list.
class VerificationEpisodeRef {
  const VerificationEpisodeRef({
    required this.number,
    required this.title,
    required this.url,
    this.cover = '',
    this.duration = '',
  });
  final int number;
  final String title;
  final String url;
  final String cover;
  final String duration;
}

class VerificationCard {
  const VerificationCard(
    this.title,
    this.url,
    this.cover, {
    this.duration = '',
    this.coverCandidates = const [],
    this.episodes = const [],
    this.coverData = '',
    this.coverDataSrc = '',
  });
  final String title;
  final String url;
  final String cover;

  /// Poster bytes captured from this card's own rendered
  /// <img> inside the verified WebView (base64 JPEG, GetAV
  /// only): the site-hosted cover address is challenged
  /// when re-downloaded natively outside that session, so
  /// the rendered image itself rides the card. Shared-cover
  /// binding still applies — identical captures claimed by
  /// distinct works are dropped （寧缺勿錯圖）.
  final String coverData;

  /// Address of the rendered <img> [coverData] was captured
  /// from (identity only, never displayed/logged in full):
  /// shared-cover binding drops the capture with a rejected
  /// primary only when the capture depicts that same image;
  /// a capture of the card's own DOM poster survives an RSC
  /// primary that binding rejected as shared (round12-B
  /// GetAV 無碼部分海報： the proven bytes were dropped with
  /// a neighbour-claimed RSC address they never depicted).
  final String coverDataSrc;

  /// Runtime label shown as the poster badge (never as the title).
  final String duration;

  /// Alternate poster addresses (lazy-load attributes / srcset) tried
  /// by the shared cover loader when [cover] is hotlink-rejected.
  final List<String> coverCandidates;

  /// Episodes folded into this one work card (5lxtv only; empty
  /// for every single-video card, whose [url] is the work itself).
  final List<VerificationEpisodeRef> episodes;
}

/// Whether a WebView-captured poster payload is a bounded
/// base64 JPEG (the extraction script's canvas thumbnail).
/// Anything else is dropped, never rendered.
bool verificationValidCoverData(String data) {
  final value = data.trim();
  if (value.length < 1400 || value.length > 160000) return false;
  if (!RegExp(r'^[A-Za-z0-9+/]+={0,2}$').hasMatch(value)) return false;
  // JPEG SOI + APPn marker in base64 starts /9j/.
  return value.startsWith('/9j/');
}

/// Cookie header from harvested WebView cookies, for the core
/// verification session (cover downloads on the site's own
/// domain). Names/values with header-breaking characters are
/// dropped; the value is never logged.
String verificationCookieHeader(Iterable<(String, String)> cookies) {
  final seen = <String>{};
  final pairs = <String>[];
  for (final (name, value) in cookies) {
    final key = name.trim();
    if (key.isEmpty ||
        value.isEmpty ||
        key.contains(RegExp(r'[\s;=]')) ||
        value.contains(RegExp(r'[\s;\r\n]')) ||
        !seen.add(key)) {
      continue;
    }
    pairs.add('$key=$value');
  }
  return pairs.join('; ');
}

class HumanVerificationCatalogView extends StatefulWidget {
  const HumanVerificationCatalogView({
    super.key,
    required this.repository,
    required this.store,
    required this.sourceId,
    this.controller,
    this.initialPlayUrl,
    this.initialPlayFallbackUrls = const [],
    this.initialPlayTitle = '',
    this.initialPlayCover = '',
    this.initialPlayPosition = 0,
    this.initialDetailDrama,
    this.popAfterPlay = false,
    this.onCatalogEntered,
    this.debugInitialCards,
    this.debugInitialFilterGroups,
  });

  final AppRepository repository;
  final LocalStore store;
  final String sourceId;
  final HumanVerificationCatalogController? controller;

  /// Play mode: open this detail page in the WebView and resolve the
  /// stream there, letting the user pass any embed-zone verification
  /// personally (Chen 2026-12-20: embed host returned HTTP 403).
  final String? initialPlayUrl;

  /// Same-episode alternate play pages (gimyai lines, Chen
  /// #2993): when resolving [initialPlayUrl] fails formally, the
  /// next line is tried automatically; only when every line has
  /// failed does the formal error stay on screen. Empty for
  /// every other source, whose play flow is unchanged.
  final List<String> initialPlayFallbackUrls;
  final String initialPlayTitle;
  final String initialPlayCover;

  /// Resume position (seconds) for play mode opened from
  /// continue-playing / the player's verification route, so
  /// verifying in the WebView does not restart the work.
  final double initialPlayPosition;

  /// Detail mode (gimyai #2986, supjav 2026-12-23): the native
  /// detail request itself answered HTTP 403 demanding browser
  /// verification, so the detail page loads in this WebView
  /// session instead; the user passes any challenge personally
  /// and the parsed detail (episodes bound to this work) pops
  /// back to the DTV detail page automatically. Playback then
  /// resolves in the same WebView session via play mode.
  final Drama? initialDetailDrama;

  /// Play mode from a detail page: once playback returns, pop this
  /// route too so the user lands back on the detail page instead of
  /// the site homepage (Chen 2026-12-20).
  final bool popAfterPlay;

  /// Sequential-verification queue hook (Chen 2026-12-24): fired
  /// once when this source's catalog is actually entered (the
  /// verification wall passed and works are readable), so the
  /// 全部站源 queue can auto-advance to the next source. Null
  /// for a plain single-source selection — including Jable —
  /// whose behavior is unchanged. Never fired on a challenge,
  /// failure or timeout: the queue stays put for retry/skip.
  final VoidCallback? onCatalogEntered;

  /// Test hook: render a verified catalog without a platform WebView.
  final List<VerificationCard>? debugInitialCards;

  /// Test hook: 排序與篩選 groups as if already harvested.
  final List<(String, List<HumanVerificationCategory>)>?
  debugInitialFilterGroups;

  /// Registered config for [sourceId]. Callers only construct
  /// this view for a registered verification source (the source
  /// list itself comes from the registry), so an unknown id is
  /// a programming error, never a user record: old
  /// favorites/history of a removed source are dropped at load
  /// (LocalStore) and a stored selection falls back to an
  /// available source. Never another source's catalog (supjav
  /// included) under an unknown name.
  HumanVerificationConfig get config {
    final config = humanVerificationConfigs[sourceId];
    if (config == null) {
      throw StateError('目前版本不包含此片源');
    }
    return config;
  }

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
    this.initialPlayFallbackUrls = const [],
    this.initialPlayTitle = '',
    this.initialPlayCover = '',
    this.initialPlayPosition = 0,
    this.initialDetailDrama,
  });

  final AppRepository repository;
  final LocalStore store;
  final String sourceId;
  final String? initialPlayUrl;
  final List<String> initialPlayFallbackUrls;
  final String initialPlayTitle;
  final String initialPlayCover;
  final double initialPlayPosition;
  final Drama? initialDetailDrama;

  @override
  Widget build(BuildContext context) {
    final config = humanVerificationConfigs[sourceId];
    if (config == null) {
      // Removed/unknown source: formal unavailable, never a
      // crash and never another source's catalog under its name.
      return Scaffold(
        appBar: AppBar(title: const Text('片源不可用')),
        body: const Center(child: Text('目前版本不包含此片源')),
      );
    }
    return Scaffold(
      appBar: AppBar(title: Text(config.name)),
      body: HumanVerificationCatalogView(
        repository: repository,
        store: store,
        sourceId: sourceId,
        initialPlayUrl: initialPlayUrl,
        initialPlayFallbackUrls: initialPlayFallbackUrls,
        initialPlayTitle: initialPlayTitle,
        initialPlayCover: initialPlayCover,
        initialPlayPosition: initialPlayPosition,
        initialDetailDrama: initialDetailDrama,
        popAfterPlay: initialPlayUrl != null,
      ),
    );
  }
}

/// Language/navigation links (English/中文/日本語…) share the catalog
/// page and carry flag images; they are not works (Chen 2026-12-20).
bool isVerificationCatalogCard(
  String title,
  String url, {
  String cover = '',
  String duration = '',
}) {
  const navTitles = {'english', '中文', '日本語', '简体中文', '繁體中文', 'home', '首頁'};
  if (navTitles.contains(title.trim().toLowerCase())) return false;
  // Sort-window options are not works (Chen 2026-12-21: supjav's
  // 熱門 page Day/Week/Month tabs became posterless cards; Week and
  // Month passed the old title-length floor and /zh/popular/… was
  // not a nav segment). Exact-label match only.
  const sortWindowTitles = {
    'day',
    'week',
    'month',
    'today',
    '本日',
    '今日',
    '本週',
    '本月',
  };
  if (sortWindowTitles.contains(title.trim().toLowerCase())) return false;
  // Index/footer/feature links are not works (Chen 2026-12-20
  // GetAV screenshot: AI去碼/4K4K/遊戲中心/服務條款/隱私政策/
  // DMCA/檢舉濫用 became posterless junk cards above the real
  // SNOS-525/535 works). Exact-label match only, so a real title
  // merely containing one of these words survives.
  const junkTitles = {
    '演員',
    '題材',
    '片商',
    '系列',
    '番號',
    '導演',
    '資料庫',
    '遊戲中心',
    '服務條款',
    '隱私政策',
    'dmca',
    '檢舉濫用',
    'ai去碼',
    '4k4k',
    '熱門',
    '有碼',
    '無碼',
    '4k',
    '中文字幕',
    '英文字幕',
    '新作',
    '最新更新',
    '最新影片',
    '熱門影片',
    '大家正在看',
    '新作上市',
    // javrate nav/category/tag labels harvested as posterless
    // cards (Chen 2026-12-21 screenshot: 無碼A片/日本A片/國產AV/
    // AV女優/分類找片/最多人看/無碼破解/最新A片/中文字幕A片/
    // 手指插入 above the real works). Exact-label only.
    '無碼a片',
    '日本a片',
    '國產av',
    'av女優',
    // Section heading / index labels (verified live 2026-12-21:
    // homepage AV女優選片 section, 全部AV女優 index) — the exact
    // AV女優 label was already junk, these variants were not
    // (Chen #2972: 無碼破解 catalog carried the 選片 nav link).
    'av女優選片',
    '全部av女優',
    '女優選片',
    '分類找片',
    '最多人看',
    '無碼破解',
    '最新a片',
    '中文字幕a片',
    '手指插入',
    'a片廠商',
    '官方電報群',
    '成人直播',
    '標籤找a片',
    // 5lxtv sort tabs (audit C, live 2026-12-22): 排序與篩選
    // options, never work cards.
    '最新上架',
    '最多觀看',
    // huaduys main categories and subcategories harvested as
    // posterless cards (Chen 2026-12-21 screenshot: 中字無碼/
    // 中字有碼/步兵無碼/騎兵有碼/糖心Vlog/國產傳媒/國產精品/
    // 中字裡番/3D動漫/AI短劇）, traditional and simplified site
    // spellings alike. Subcategories belong to 排序與篩選
    // (verificationHuaduysFilterGroups), never to the card grid.
    '無字幕',
    '无字幕',
    '國產',
    '国产',
    '動漫',
    '动漫',
    '動畫',
    '动画',
    '歐美',
    '欧美',
    '中字無碼',
    '中字无码',
    '中字有碼',
    '中字有码',
    '步兵無碼',
    '步兵无码',
    '騎兵有碼',
    '骑兵有码',
    '糖心vlog',
    '國產傳媒',
    '国产传媒',
    '國產精品',
    '国产精品',
    '中字裡番',
    '中字里番',
    '3d動漫',
    '3d动漫',
    'ai短劇',
    'ai短剧',
    '歐美中字',
    '欧美中字',
  };
  if (junkTitles.contains(title.trim().toLowerCase())) return false;
  // Footer copyright lines harvested as the only "work" in a
  // huaduys category (Chen 2026-12-21 screenshot: Copyright
  // © 2023-2026 …). A copyright/footer label is never a work,
  // however its address is shaped; this also clears the same
  // junk card out of any previously cached extraction.
  final lowerTitle = title.trim().toLowerCase();
  if (lowerTitle.contains('©') ||
      lowerTitle.startsWith('copyright') ||
      lowerTitle.contains('版權所有') ||
      lowerTitle.contains('版权所有') ||
      lowerTitle.contains('保留所有權利') ||
      lowerTitle.contains('保留所有权利') ||
      lowerTitle.contains('all rights reserved')) {
    return false;
  }
  // Ad cards (huaduys homepage: 廣告 badge cards interleaved
  // with real works, Chen 2026-12-21 screenshot) are never
  // works, however same-site their redirect address looks.
  if (lowerTitle == '廣告' ||
      lowerTitle == '广告' ||
      lowerTitle.startsWith('廣告 ') ||
      lowerTitle.startsWith('广告 ')) {
    return false;
  }
  // ppnix filter values harvested as cards (Chen 2026-12-20:
  // 黑色電影/中國大陸/羅馬尼亞… posterless 共1集 cards). Exact
  // genre/area/year labels are filters, never works.
  const filterValueTitles = {
    '喜劇',
    '動作',
    '驚悚',
    '愛情',
    '犯罪',
    '冒險',
    '恐怖',
    '懸疑',
    '奇幻',
    '科幻',
    '劇情',
    '戰爭',
    '歷史',
    '家庭',
    '傳記',
    '音樂',
    '黑色電影',
    '西部',
    '運動',
    '中國大陸',
    '中國香港',
    '中國台灣',
    '美國',
    '日本',
    '韓國',
    '英國',
    '法國',
    '德國',
    '印度',
    '泰國',
    '西班牙',
    '意大利',
    '加拿大',
    '澳大利亞',
    '俄羅斯',
    '馬來西亞',
    '印度尼西亞',
    '羅馬尼亞',
    '熱門電影',
    '影片詳情',
    '立即播放',
  };
  if (filterValueTitles.contains(title.trim())) return false;
  if (RegExp(r'^(19|20)\d{2}$').hasMatch(title.trim())) return false;
  final uri = Uri.tryParse(url);
  if (uri == null || !uri.hasScheme) return false;
  // GetAV works live only at /zh-TW/videos/<番號> (verified
  // 2026-12-20: /zh-TW/videos/snos-525); every other GetAV link
  // is navigation, an index, or a footer page, never a card.
  if (uri.host.toLowerCase() == 'getav.net' ||
      uri.host.toLowerCase().endsWith('.getav.net')) {
    // Category labels are never works (Chen 2026-12-21: only
    // 有碼/無碼/AI去碼/字幕/4K are categories).
    if (const {'有碼', '無碼', 'AI去碼', '字幕', '4K', '熱門'}.contains(title.trim())) {
      return false;
    }
    return RegExp(
          r'^/zh-TW/videos/[a-z0-9][a-z0-9_-]*/?$',
          caseSensitive: false,
        ).hasMatch(uri.path) &&
        title.trim().length >= 4;
  }
  // 5lxtv works live only at /videos/<id> (verified live
  // 2026-12-21); the 18 /channels category cards and nav links
  // are never works, however they are labelled.
  if (uri.host.toLowerCase() == '5lxtv.com' ||
      uri.host.toLowerCase().endsWith('.5lxtv.com')) {
    return RegExp(r'^/videos/[^/]+/?$').hasMatch(uri.path) &&
        title.trim().length >= 4;
  }
  // ppnix works live at /tw/{movie|tv}/{numeric id}.html
  // (verified live 2026-12-21: homepage 正在上映 and the
  // 電影/電視劇 listings all link that shape). The previous
  // /tw/{id}.html-only rule rejected every real card, so the
  // catalog never entered and the page sat on 正在等待頁面完成
  // over a fully loaded homepage (Chen 2026-12-21 screenshot).
  // Filter listings (/tw/movie/----onclick.html, /tw/movie/)
  // carry dashes/no numeric id and stay excluded.
  if (uri.host.toLowerCase().endsWith('ppnix.com')) {
    // The poster anchor carries only year/episode badges
    // (「20268 / 30」 on 電視劇， a bare year on 電影）; a badge or
    // numeric-id title is never the work (Chen 2026-12-21). The
    // merged card must carry the heading's real title — a bare
    // year previously merged first and the year filter above
    // then dropped every 電影 card whole.
    return RegExp(r'^/tw/(movie|tv)/\d+\.html$').hasMatch(uri.path) &&
        title.trim().isNotEmpty &&
        !isYearEpisodeBadgeTitle(title);
  }
  // gimyai works live only at /detail/{numeric id}.html; nav
  // （電視劇/短劇/電影/動漫/綜藝/漫劇）, explore/genre filter
  // listings and footer links are never cards.
  if (uri.host.toLowerCase().endsWith('gimyai.tw')) {
    const junk = {
      '電視劇',
      '短劇',
      '電影',
      '動漫',
      '動畫',
      '綜藝',
      '漫劇',
      '首頁',
      '排行',
      '排行榜',
      '立即播放',
      '查看詳情',
      '詳情',
      '播放',
    };
    return RegExp(r'^/detail/\d+\.html$').hasMatch(uri.path) &&
        title.trim().isNotEmpty &&
        !junk.contains(title.trim());
  }
  // 黃果影片 works live only at /series/<code> and
  // /video/<code> (native provider identity). The generic
  // rule below refuses every series card ('series' is a nav
  // segment) and short Chinese titles, so the whole catalog
  // read as empty. Category/filter listings (/videos?…) and
  // nav labels are never cards.
  if (uri.host.toLowerCase() == 'huangguo.video' ||
      uri.host.toLowerCase().endsWith('.huangguo.video')) {
    const junk = {'黃果影片', '黄果影片', '首頁', '首页', '全部', '立即播放', '查看詳情', '詳情', '播放'};
    return RegExp(r'^/(series|video)/[^/]+/?$').hasMatch(uri.path) &&
        title.trim().length >= 2 &&
        !junk.contains(title.trim());
  }
  // MacCMS listing shapes are categories/search/filter pages,
  // never works (huaduys subcategories link to
  // /index.php/vod/type/id/<n>.html and became cards, Chen
  // 2026-12-21). Detail/play shapes (vod/detail/id, vod/play/id,
  // voddetail, vodplay) stay eligible below.
  final lowerPath = uri.path.toLowerCase();
  if (lowerPath.contains('/vod/type/') ||
      lowerPath.contains('/vodtype/') ||
      lowerPath.contains('/vod/search') ||
      lowerPath.contains('/vodsearch') ||
      lowerPath.contains('/vod/show/') ||
      lowerPath.contains('/vodshow/') ||
      lowerPath.contains('/type/id/')) {
    return false;
  }
  // MacCMS detail/play shapes are works by construction
  // (huaduys): path-style vod/detail/id/<n>, vod/play/id/<n>,
  // old-style voddetail/<n>.html / vodplay/<n>-1-1.html, and
  // query-style index.php?m=vod-detail-id-<n>.html (single path
  // segment, so the generic two-segment rule below dropped
  // every work and only the footer card survived).
  final macQuery = (uri.queryParameters['m'] ?? '').toLowerCase();
  if (RegExp(
        r'/(vod/detail/id/\d+|vod/play/id/\d+|voddetail/?\d+|vodplay/\d+)',
      ).hasMatch(lowerPath) ||
      RegExp(r'^vod-(detail|play)-id-\d+').hasMatch(macQuery)) {
    // Short Chinese titles are real works; a 4-char floor
    // emptied whole huaduys categories (added=0 total=0).
    return title.trim().length >= 2;
  }
  // gimyai works: /detail/<id>.html and /play/<id>-<line>-<ep>.html
  // (native provider evidence). Explore/find/genre listings and
  // the six category labels are never cards.
  if (uri.host.toLowerCase() == 'gimyai.tw' ||
      uri.host.toLowerCase().endsWith('.gimyai.tw')) {
    const junk = {
      '電視劇',
      '短劇',
      '電影',
      '動漫',
      '動畫',
      '綜藝',
      '漫劇',
      '首頁',
      '排行',
      '排行榜',
      '立即播放',
      '查看詳情',
      '詳情',
      '播放',
    };
    return RegExp(
          r'^/(detail/\d+|play/\d+-\d+-\d+)\.html$',
        ).hasMatch(uri.path) &&
        title.trim().length >= 2 &&
        !junk.contains(title.trim());
  }
  // supjav works live only at /<lang>/video/<slug> (and the legacy
  // /<lang>/<id>.html shape); the 熱門 sort tabs (/zh/popular,
  // /zh/popular/day, ?period=week…), category and search listings
  // are never cards, however they were labelled (Chen 2026-12-21).
  final host = uri.host.toLowerCase();
  if (host == 'supjav.com' ||
      host.endsWith('.supjav.com') ||
      host == 'supjav.blog' ||
      host.endsWith('.supjav.blog')) {
    return RegExp(
          r'^/(zh|en|ja)/(video/[^/]+|[^/]+\.html)/?$',
          caseSensitive: false,
        ).hasMatch(uri.path) &&
        title.trim().length >= 4;
  }
  // javrate works live only at /movie/detail/<uuid>.html
  // (verified live 2026-12-21: homepage, /menu/uncensored and
  // /movie/demosaic listings all link that shape). Everything
  // else on the host is navigation or an index — actress
  // profiles (/actor/detail/<uuid>.html, poster + long stats
  // title, so the short-posterless rule below never caught
  // them), the AV女優選片 index (/<code>/actor/list), category
  // listings (/menu/<slug>, /movie/demosaic) and tag links —
  // and must never become a card however it is labelled
  // (Chen #2972).
  if (host == 'javrate.com' || host.endsWith('.javrate.com')) {
    if (!RegExp(
      r'^/movie/detail/[^/]+\.html$',
      caseSensitive: false,
    ).hasMatch(uri.path)) {
      return false;
    }
    if (title.trim().length < 4) return false;
    // A short, posterless, durationless label is navigation
    // even on a detail-shaped address.
    return !(cover.trim().isEmpty &&
        duration.trim().isEmpty &&
        title.trim().length < 8);
  }
  final segments = uri.pathSegments.where((e) => e.isNotEmpty).toList();
  // huaduys work cards carry a poster + badge （中字有碼） and a
  // full title; their detail address may be a single segment
  // the generic two-segment rule dropped, leaving the loaded
  // homepage unreadable (Chen 2026-12-21 screenshot). Poster
  // evidence + a real title on the site's own domain is a work;
  // listing/nav segments and ad cards stay excluded above.
  if ((host == 'huaduys.org' ||
          host.endsWith('.huaduys.org') ||
          host == 'huaduys.vip' ||
          host.endsWith('.huaduys.vip') ||
          host == 'huaduys.com' ||
          host.endsWith('.huaduys.com')) &&
      cover.trim().isNotEmpty &&
      title.trim().length >= 4 &&
      segments.isNotEmpty &&
      !segments.any(
        (e) => const {
          'category',
          'categories',
          'tag',
          'tags',
          'page',
          'search',
          'type',
          'types',
          'list',
          'listing',
          'channel',
          'genre',
          'login',
          'register',
          'about',
          'contact',
        }.contains(e.toLowerCase()),
      )) {
    return true;
  }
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
    // Index/footer/feature sections (GetAV screenshot, generic
    // guard for every verification source).
    'actors',
    'actresses',
    'genres',
    'studios',
    'makers',
    'series',
    'directors',
    'database',
    'codes',
    'games',
    'game',
    'terms',
    'privacy',
    'dmca',
    'report',
    'about',
    'contact',
    'login',
    'register',
    // Listing/index sections whose links carry a slug segment
    // and so passed the two-segment rule (javrate nav cards,
    // Chen 2026-12-21). Detail shapes (/videos/<slug>,
    // /video/<slug>, /zh/<id>.html) contain none of these.
    'type',
    'types',
    'list',
    'listing',
    'channel',
    'genre',
    'actress',
    'star',
    'stars',
    'maker',
    'studio',
    'model',
  };
  if (segments.any((e) => navSegments.contains(e.toLowerCase()))) {
    return false;
  }
  if (title.trim().length < 4) return false;
  // javrate/huaduys (Chen 2026-12-21): the harvested nav and
  // subcategory anchors are posterless, durationless and
  // short-labelled, while a real work card carries a poster
  // (or a duration chip) or a full-length title. A short,
  // posterless, durationless label on these two hosts is
  // navigation however its address is shaped, including
  // label variants the exact lists above have not seen.
  if ((host == 'javrate.com' ||
          host.endsWith('.javrate.com') ||
          host == 'huaduys.org' ||
          host.endsWith('.huaduys.org') ||
          host == 'huaduys.vip' ||
          host.endsWith('.huaduys.vip') ||
          host == 'huaduys.com' ||
          host.endsWith('.huaduys.com')) &&
      cover.trim().isEmpty &&
      duration.trim().isEmpty &&
      title.trim().length < 8) {
    return false;
  }
  return true;
}

/// Catalog-entry decision for one extraction poll. A real
/// challenge waits for the user personally (never timed out);
/// extracted works enter the DTV catalog immediately, homepage
/// sections （正在上映） included; a loaded page with no readable
/// works retries only a bounded number of polls and then fails
/// formally instead of waiting forever (Chen 2026-12-21 ppnix:
/// homepage fully rendered, status stuck on 正在等待頁面完成）.
enum VerificationCatalogEntry { challenge, enter, wait, failed }

const verificationCatalogEmptyPollLimit = 15;

VerificationCatalogEntry verificationCatalogEntryDecision({
  required bool challenge,
  required int itemCount,
  required int emptyPolls,
}) {
  if (challenge) return VerificationCatalogEntry.challenge;
  if (itemCount > 0) return VerificationCatalogEntry.enter;
  if (emptyPolls >= verificationCatalogEmptyPollLimit) {
    return VerificationCatalogEntry.failed;
  }
  return VerificationCatalogEntry.wait;
}

/// Mirror-seed rotation for sources with [HumanVerificationConfig]
/// mirror hosts (huaduys). Chen #2985: www.huaduys.org answered
/// ERR_SSL_PROTOCOL_ERROR on device; the WebView error page is
/// not a source URL, so the ad-hijack branch reloaded the same
/// broken seed every poll forever and the catalog never opened.
/// Rotation is bounded: a deterministic main-frame load/TLS
/// error advances to the next mirror at once, an ad-hijack /
/// error-page sighting reloads the current seed once (a real
/// ad redirect must not abandon a working mirror) and advances
/// on the second consecutive sighting, and exhausting every
/// seed fails formally instead of looping.
enum VerificationMirrorAction { reloadSame, advance, exhausted }

({VerificationMirrorAction action, int index}) verificationMirrorNext({
  required int seedCount,
  required int currentIndex,
  required int consecutiveFailures,
  required bool deterministicLoadError,
}) {
  if (seedCount <= 1) {
    return (action: VerificationMirrorAction.exhausted, index: currentIndex);
  }
  if (!deterministicLoadError && consecutiveFailures <= 1) {
    return (action: VerificationMirrorAction.reloadSame, index: currentIndex);
  }
  if (currentIndex + 1 >= seedCount) {
    return (action: VerificationMirrorAction.exhausted, index: currentIndex);
  }
  return (action: VerificationMirrorAction.advance, index: currentIndex + 1);
}

/// Rewrites a source-family address onto the active mirror host,
/// keeping path/query/fragment identical (huaduys category,
/// search, detail and saved-card addresses seed on one mirror
/// but must load on whichever mirror actually answered).
/// Foreign hosts and sources without mirrors pass through.
String verificationMirrorRewriteUrl(
  HumanVerificationConfig config,
  String activeSeedUrl,
  String url,
) {
  if (config.mirrorUrls.isEmpty) return url;
  final uri = Uri.tryParse(url);
  final seed = Uri.tryParse(activeSeedUrl);
  if (uri == null || seed == null || seed.host.isEmpty) return url;
  if (!verificationIsSourceUrl(config, url)) return url;
  if (uri.host.toLowerCase() == seed.host.toLowerCase()) return url;
  return uri.replace(scheme: 'https', host: seed.host, port: null).toString();
}

/// Strict navigation allowlist (Chen 2026-12-20: stream resolution was
/// hijacked by an ad login page). Only the source host, known embed-zone
/// hosts, the Cloudflare challenge host, and an embed host dynamically
/// authorized for THIS play (see [VerificationEmbedAuthorization]) may
/// ever load; anything else is an ad/redirect hijack and must be
/// blocked before it renders. An authorized embed host widens nothing
/// else: every other host stays blocked, and known ad hosts stay
/// blocked even if somehow authorized.
bool verificationNavigationAllowed(
  HumanVerificationConfig config,
  String url, {
  Set<String> authorizedEmbedHosts = const {},
  bool allowChallengeSubframeDocuments = false,
}) {
  if (url == 'about:blank') return true;
  // Cloudflare Turnstile's embedded implementation requires the
  // host WebView to allow subframe connections to about:blank
  // and about:srcdoc (its widget documents); cancelling them
  // leaves the verification page rendered but unable to
  // complete. Windows never hit this — webview_flutter_windows
  // has no navigation delegate, so nothing cancelled the
  // subframes — while WKWebView consults the delegate for
  // subframes too, and the https/http-only check below
  // cancelled every about:srcdoc (Chen 2026-12-23: supjav/
  // javrate/xo 安全驗證跳不過去 on iOS, Windows normal). The
  // caller sets this only for a non-main-frame request from
  // the reported iOS sources; a main-frame about:srcdoc and
  // every other non-http(s) scheme stay blocked, and Jable's
  // delegate answers exactly as before.
  if (allowChallengeSubframeDocuments && url == 'about:srcdoc') {
    return true;
  }
  final uri = Uri.tryParse(url);
  if (uri == null || (uri.scheme != 'https' && uri.scheme != 'http')) {
    return false;
  }
  if (verificationIsAdHost(uri.host)) return false;
  if (authorizedEmbedHosts.contains(uri.host.toLowerCase())) return true;
  return config.hostAllowed(uri.host);
}

/// The source site's own host (supjav.com / jable.tv), as opposed to
/// known embed-zone hosts in the allowlist.
String verificationSourceHost(HumanVerificationConfig config) =>
    Uri.parse(config.url).host.toLowerCase();

bool _hostIsOrUnder(String host, String domain) =>
    host == domain || host.endsWith('.$domain');

/// Registrable domain approximation (last two labels, three for
/// the common multi-part public suffixes). Embed zones rotate
/// between sibling subdomains of one zone (www./play./cdn. of the
/// same domain); a redirect inside that zone is the same line
/// moving, not a new host to re-prove (Chen 2026-12-21: 攔截 6 條
/// with dynamic authorization never covering the lines).
String verificationRegistrableDomain(String host) {
  final value = host.trim().toLowerCase();
  final labels = value.split('.').where((e) => e.isNotEmpty).toList();
  if (labels.length <= 2) return value;
  const multiPart = {
    'co.uk',
    'org.uk',
    'com.tw',
    'com.hk',
    'com.cn',
    'com.au',
    'co.jp',
    'co.kr',
    'com.br',
    'com.mx',
  };
  final lastTwo = labels.sublist(labels.length - 2).join('.');
  if (multiPart.contains(lastTwo) && labels.length >= 3) {
    return labels.sublist(labels.length - 3).join('.');
  }
  return lastTwo;
}

/// Two hosts in the same embed zone: same registrable domain,
/// both plausible public hosts, neither a known ad host. A
/// sibling subdomain of an authorized embed host may be
/// authorized as that line's redirect target; an unrelated
/// domain never qualifies this way.
bool verificationSameEmbedZone(String a, String b) {
  final left = a.trim().toLowerCase();
  final right = b.trim().toLowerCase();
  if (!verificationIsPlausibleEmbedHost(left) ||
      !verificationIsPlausibleEmbedHost(right)) {
    return false;
  }
  return verificationRegistrableDomain(left) ==
      verificationRegistrableDomain(right);
}

/// Referer for a stream captured from a SERVER click's AJAX
/// answer on the detail page. That stream belongs to the clicked
/// server's embed zone, and its CDN hotlink-checks the embed
/// page, not the detail page: handing mpv the detail address as
/// Referer earned an immediate HTTP 403 on Chen's device
/// (2026-12-21 log: stream-captured bound=true, play-start
/// referer=detail page, MPV curl 403, recovery then failed).
/// Prefer the captured embed line in the stream's own zone,
/// then an authorized host in that zone (origin form), and only
/// fall back to the detail address when no line is known yet.
String verificationStreamReferer({
  required String streamUrl,
  required String detailUrl,
  Iterable<String> embedLines = const [],
  Iterable<String> authorizedHosts = const [],
  String responseEmbedLine = '',
}) {
  // Strongest evidence: the embed line named by the SAME
  // SERVER AJAX response that named this stream (same request
  // host + start stamp). Zone similarity is only a fallback —
  // the clicked server's embed and stream CDNs routinely sit
  // in different zones, and guessing by zone left the detail
  // page as Referer and earned mpv HTTP 403 (Chen 2026-12-21).
  if (responseEmbedLine.isNotEmpty && !verificationIsAdUrl(responseEmbedLine)) {
    return responseEmbedLine;
  }
  final streamHost = Uri.tryParse(streamUrl)?.host.toLowerCase() ?? '';
  if (streamHost.isNotEmpty) {
    for (final line in embedLines) {
      final host = Uri.tryParse(line)?.host.toLowerCase() ?? '';
      if (host.isNotEmpty && verificationSameEmbedZone(host, streamHost)) {
        return line;
      }
    }
    for (final host in authorizedHosts) {
      final value = host.trim().toLowerCase();
      if (value.isNotEmpty && verificationSameEmbedZone(value, streamHost)) {
        return 'https://$value/';
      }
    }
  }
  return detailUrl;
}

/// True only for the source site's own pages. Catalog cards and
/// detail pages must live here: Chen's 2026-12-20 log shows a card
/// whose address was an ad host, so resolution started on the ad
/// page and was hijacked six times with zero embeds.
///
/// The registrable domain decides, not the exact landing host:
/// huaduys lands on a rotating mirror subdomain (skbf.…), so
/// detail/category links on a sibling subdomain (www.…/apex)
/// were all dropped as "foreign" and the category showed only a
/// footer junk card (Chen 2026-12-21). supjav/Jable landing
/// hosts already are their registrable domains, so their embed
/// zones (supremejav.com, playrandom.click) stay excluded.
bool verificationIsSourceUrl(HumanVerificationConfig config, String url) {
  final uri = Uri.tryParse(url);
  if (uri == null || (uri.scheme != 'https' && uri.scheme != 'http')) {
    return false;
  }
  final host = uri.host.toLowerCase();
  if (_hostIsOrUnder(
    host,
    verificationRegistrableDomain(verificationSourceHost(config)),
  )) {
    return true;
  }
  // huaduys mirrors rotate across TLDs of the same name: the
  // registry lands on a .vip mirror while the site's own logo,
  // nav and work cards point at the .com domain (Chen
  // 2026-12-21 screenshot: homepage fully loaded, work cards
  // visible below, status stuck on 驗證頁已載入但讀不到作品 —
  // every card was dropped here as foreign). Same second-level
  // name on the sibling TLD is the same site; unrelated hosts
  // stay foreign.
  if (config.sourceId == 'huaduys') {
    // .org is the live domain family (2026-12-22 probe);
    // .vip/.com are the mirrors Chen's device landed on.
    return _hostIsOrUnder(host, 'huaduys.org') ||
        _hostIsOrUnder(host, 'huaduys.com') ||
        _hostIsOrUnder(host, 'huaduys.vip');
  }
  return false;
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
/// source host, the Cloudflare challenge host, or an embed host
/// authorized for this play only. A merely known embed host or
/// anything else at top level during detail collection is a hijack,
/// however allowlisted it is as an iframe line.
bool verificationDetailNavigationAllowed(
  HumanVerificationConfig config,
  String url, {
  Set<String> authorizedEmbedHosts = const {},
}) {
  if (url == 'about:blank') return true;
  final uri = Uri.tryParse(url);
  if (uri == null) return false;
  if (verificationIsAdHost(uri.host)) return false;
  if (uri.host.toLowerCase() == 'challenges.cloudflare.com') return true;
  if (authorizedEmbedHosts.contains(uri.host.toLowerCase())) return true;
  return verificationIsSourceUrl(config, url);
}

/// The WebView is uncovered ONLY for a real verification challenge on an
/// allowlisted (or this-play authorized embed) host, so the user can
/// complete it personally. Ad, login, or unrelated pages are never
/// revealed.
bool verificationRevealAllowed(
  HumanVerificationConfig config, {
  required bool challenge,
  required String url,
  Set<String> authorizedEmbedHosts = const {},
}) {
  return challenge &&
      verificationNavigationAllowed(
        config,
        url,
        authorizedEmbedHosts: authorizedEmbedHosts,
      );
}

/// A player-shaped path: an embed/player/stream segment, or
/// javrate's v2-player iframe segment (its detail player is a
/// v2-player frame; without this the frame was neither kept by
/// the guard scrub nor collected as a line, so activation had
/// no player to bind — Chen 2026-12-21 still unplayable). A bare
/// /video/ or /watch/ segment is NOT player-shaped — external
/// blogroll/detail links use exactly those paths (Chen 2026-12-20:
/// dozens of *.blog/video/… candidates), so they must not qualify
/// an unknown host as a playback line.
bool verificationIsPlayerPath(String url) {
  final uri = Uri.tryParse(url);
  if (uri == null || !uri.hasScheme) return false;
  return RegExp(
    r'(^|/)(embed|player|stream|v\d+-player)(/|$|[-_])',
    caseSensitive: false,
  ).hasMatch(uri.path);
}

/// Ad-network hosts seen hijacking detail pages (Chen 2026-12-20:
/// go.mayzaent / pinkyplayground / go.mnaspm iframes, upload18 login
/// redirect). They are never playback lines, never revealed, and
/// never dynamically authorized — even when one appears inside a
/// SERVER click's AJAX answer or a SERVER button's data-* attribute,
/// and even with an embed/player-shaped path.
bool verificationIsAdHost(String host) {
  final value = host.trim().toLowerCase();
  return value.contains('mayzaent') ||
      value.contains('pinkyplayground') ||
      value.contains('mnaspm') ||
      value.contains('upload18') ||
      // Ad-network request/stream hosts from Chen's 2026-12-21
      // log: javrate's first play bound an ad CDN mp4 whose
      // request host was an ad network, and GetAV's foreign
      // preview fetch rode the same CDN shape. A stream or
      // embed named by these hosts is advertising, however
      // bound its timing looks.
      value.contains('magsrv') ||
      value.contains('.bkcdn.') ||
      value.startsWith('bkcdn.');
}

bool verificationIsAdUrl(String url) =>
    verificationIsAdHost(Uri.tryParse(url)?.host ?? '');

/// One strict playback-line test shared by frames and candidates:
/// a known embed-zone host (any path — the registry vouches for it),
/// an embed host authorized for this play (any path — the SERVER
/// AJAX answer / button data-* vouched for it, Chen 2026-12-20
/// 18:44: the embed zone rotated off the static allowlist and all
/// 3 lines were blocked), or a player-shaped path on the source
/// host / an unknown https host. Everything else — footer/blogroll/
/// external-site links, source navigation, ad hosts — is excluded,
/// however it was harvested.
bool verificationIsEmbedLine(
  HumanVerificationConfig config,
  String url, {
  Set<String> authorizedEmbedHosts = const {},
}) {
  final uri = Uri.tryParse(url);
  if (uri == null || uri.scheme != 'https') return false;
  if (verificationIsAdHost(uri.host)) return false;
  if (RegExp(r'\.(m3u8|mp4)(\?|$)').hasMatch(uri.path)) return false;
  if (authorizedEmbedHosts.contains(uri.host.toLowerCase())) return true;
  if (verificationIsKnownEmbedHost(config, uri.host)) return true;
  if (verificationIsPlayerPath(url)) return true;
  // MacCMS play pages on the source host itself (huaduys
  // vodplay/<id>-1-1.html, gimyai /play/<id>-1-1.html): the
  // detail page's own play/line address, whose player config
  // carries the stream. Without this the detail collection
  // found no line and no play control to press (huaduys
  // play-click none x3, lines=0, Chen 2026-12-21 log).
  return verificationIsSourceUrl(config, url) &&
      RegExp(
        r'/(vod/play/id/\d+|vodplay/\d+|play/\d+-\d+-\d+\.html)',
      ).hasMatch(uri.path.toLowerCase());
}

/// A host that may be dynamically authorized as this play's embed
/// host: a public dotted hostname, never an ad host, the challenge
/// host, localhost / a private suffix, or a bare IP (a SERVER
/// answer must never point the WebView at the LAN).
bool verificationIsPlausibleEmbedHost(String host) {
  final value = host.trim().toLowerCase();
  if (value.isEmpty || verificationIsAdHost(value)) return false;
  if (value == 'challenges.cloudflare.com' || value == 'localhost') {
    return false;
  }
  if (value.endsWith('.local') || value.endsWith('.internal')) return false;
  if (!RegExp(
    r'^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$',
  ).hasMatch(value)) {
    return false;
  }
  final labels = value.split('.');
  // Bare IPv4 / all-numeric labels and a numeric TLD are not hosts.
  if (labels.every((label) => int.tryParse(label) != null)) return false;
  if (!RegExp(r'^[a-z]{2,}$').hasMatch(labels.last)) return false;
  return true;
}

/// Dynamic embed-host authorization for ONE play (Chen 2026-12-20
/// 18:44: supjav's embed zone rotated off the static allowlist —
/// supremejav.com / playrandom.click — and every line was blocked
/// as 不在允許清單）. A host is authorized only when this title's
/// own SERVER machinery names it:
/// - `server-ajax`: an embed address inside the fetch/XHR answer
///   to a SERVER-button click, the request started after that
///   click, bound to this play's generation and detail slug; or
/// - `server-data`: an embed address/host explicitly in a SERVER
///   button's data-* attributes on this title's detail page; or
/// - `server-frame`: an embed-like iframe (player path/class or
///   player-sized, see `_extractStreamJs`) that first appears on
///   this title's detail page AFTER a SERVER click — the click's
///   handler built the embed address in page JS, so no AJAX answer
///   ever named it as text (Chen 2026-12-20 #2960: 攔截 7 條，
///   dynamic authorization never fired). Frames already present
///   before the first click (ad slots, ambient embeds) never
///   authorize this way, and known ad hosts stay blocked.
/// - `detail-frame`: an iframe actually present on this title's
///   detail page that is player-shaped by evidence the older
///   paths ignored — player container ancestry, player-sized
///   16:9-ish box, or appearing/changing after a SERVER click
///   (see [verificationDetailFrameCandidates]). Chen 2026-12-21
///   #2970: 攔截 6 條 again — every SERVER line sat on the detail
///   page as a frame, but none matched the narrow embed-like
///   shape (non-player path, generic class), no AJAX text named
///   it, and the buttons carried no data-* address, so no path
///   ever authorized the host the page itself was using. The
///   detail page's own player frame is now the evidence; ad
///   containers/hosts and banner/hidden slots still never
///   authorize, and a popup or off-zone redirect from an
///   authorized line fails that line and moves to the next.
/// - `embed-nested`: an iframe named by an already authorized /
///   known embed page (the next player layer), and
///   `embed-redirect`: a redirect target inside the same embed
///   zone (sibling subdomain) as an authorized / known line.
///   Authorization registered only after a line was parsed is
///   therefore covered instead of stranding the line.
/// Authorization is exact-host, this generation only: [reset] for
/// the next play (or [revoke] when the play ends) drops every
/// host, so a previous title's embed zone never carries across
/// plays or sources. Known ad hosts, the source host, known embed
/// hosts, asset/stream addresses and implausible hosts are never
/// authorized. It widens embed navigation/fetch-parse to that host
/// only — arbitrary navigation stays allowlist-blocked.
class VerificationEmbedAuthorization {
  int _generation = 0;
  String _slug = '';
  final Map<String, String> _hosts = {};

  int get generation => _generation;
  Set<String> get hosts => Set.unmodifiable(_hosts.keys);
  String? viaOf(String host) => _hosts[host.trim().toLowerCase()];

  /// Bind to a new play, dropping every prior authorization.
  void reset({required int generation, required String detailUrl}) {
    _generation = generation;
    _slug = verificationDetailSlug(detailUrl);
    _hosts.clear();
  }

  /// The play ended: no host stays authorized.
  void revoke() {
    _generation = 0;
    _slug = '';
    _hosts.clear();
  }

  bool isAuthorized(String host, {int? generation}) {
    if (_generation == 0) return false;
    if (generation != null && generation != _generation) return false;
    return _hosts.containsKey(host.trim().toLowerCase());
  }

  bool _bindingOk(
    HumanVerificationConfig config, {
    required String via,
    required int generation,
    required String detailUrl,
    required int serverClickedAtMs,
    required int requestStartedAtMs,
    required String requestHost,
    String parentHost = '',
    String candidateHost = '',
    bool responseNamedStream = false,
  }) {
    if (_generation == 0 || generation != _generation) return false;
    const vias = {
      'server-ajax',
      'server-data',
      'server-frame',
      'detail-frame',
      'embed-nested',
      'embed-redirect',
      'server-redirect',
    };
    if (!vias.contains(via)) return false;
    // Nested/redirect authorization is only as good as its
    // parent line: the parent host must already be authorized
    // for this play or be a known embed-zone host. An ambient
    // page naming a frame authorizes nothing this way.
    if (via == 'embed-nested' ||
        via == 'embed-redirect' ||
        via == 'server-redirect') {
      final parent = parentHost.trim().toLowerCase();
      if (parent.isEmpty ||
          (!_hosts.containsKey(parent) &&
              !verificationIsKnownEmbedHost(config, parent) &&
              // javrate player line on the source host: the
              // line was collected from this title's detail
              // page (slug gate below), so its redirect chain
              // is provenance even though source hosts are
              // never dynamically authorized.
              !(config.sourceId == 'javrate' &&
                  via == 'server-redirect' &&
                  _hostIsOrUnder(parent, verificationSourceHost(config))))) {
        return false;
      }
    }
    // Slug binding: the naming page/response must be this title's.
    if (_slug.isEmpty ||
        detailUrl.isEmpty ||
        verificationDetailSlug(detailUrl) != _slug) {
      return false;
    }
    // A SERVER AJAX answer counts only for a request the click
    // actually started — ambient detail traffic, an ad/analytics
    // fetch, or our own fetch-parse of an embed page names
    // nothing. Same-millisecond counts: Dart stamps the click
    // before the click script runs, and the guard marks a
    // request serverAjax at reqAt >= click, so a fast handler
    // can legitimately share the millisecond. The request host
    // must be the source site itself OR the candidate embed
    // host's own zone: the 2026-12-21 device log proved the
    // clicked SERVER's AJAX goes to an API host inside that
    // server's embed zone, not to the source host — requiring
    // the source host rejected all 3 named lines
    // (embed-authorize-rejected x3, embed-authorized x0) while
    // the same answer's stream was captured and then 403'd in
    // the player with a detail-page Referer. A foreign fetch
    // naming an unrelated host still authorizes nothing, and
    // only the line whose zone the request actually went to is
    // authorized; sibling servers wait for their own click.
    // A post-click embed frame counts only when first seen after
    // the click, on this title's detail page (requestHost is that
    // page's host) — judged before the frame is captured as a
    // line or navigated to, in the same detail poll.
    if (via == 'server-ajax' || via == 'server-frame') {
      if (serverClickedAtMs <= 0 || requestStartedAtMs < serverClickedAtMs) {
        return false;
      }
      final reqHost = requestHost.trim().toLowerCase();
      final underSource = _hostIsOrUnder(
        reqHost,
        verificationSourceHost(config),
      );
      // Same-zone API evidence, with the ad-zone shape excluded:
      // a go.*/ads.* fetch naming a sibling video.* host is the
      // ad popunder answering the click, not the server's API
      // (#2972), and a request to the candidate host itself is
      // our own fetch-parse, not the click's AJAX.
      bool adShaped(String host) => host
          .split('.')
          .any(
            (label) => const {
              'go',
              'ad',
              'ads',
              'adserver',
              'banner',
              'promo',
              'pop',
              'popunder',
            }.contains(label),
          );
      if (!underSource &&
          !(via == 'server-ajax' &&
              candidateHost.isNotEmpty &&
              reqHost != candidateHost.toLowerCase() &&
              !adShaped(candidateHost.toLowerCase()) &&
              // Response-pair provenance: the SAME clicked-SERVER
              // response (same request host + start stamp) named
              // both this embed and a stream for this title.
              // That pair is the server's own answer even when
              // the request rode a go.* redirector host and the
              // embed/stream zones differ — rejecting it left
              // the bound stream with a detail-page Referer and
              // mpv 403 (Chen 2026-12-21 log). A go.* fetch
              // naming only an embed (the ad popunder shape)
              // still authorizes nothing.
              (responseNamedStream ||
                  (!adShaped(reqHost) &&
                      verificationSameEmbedZone(reqHost, candidateHost))))) {
        return false;
      }
    }
    return true;
  }

  bool _authorizable(HumanVerificationConfig config, String host) {
    if (!verificationIsPlausibleEmbedHost(host)) return false;
    // Already vouched for statically; nothing to authorize.
    if (_hostIsOrUnder(host, verificationSourceHost(config))) return false;
    if (verificationIsKnownEmbedHost(config, host)) return false;
    return true;
  }

  /// Authorize the embed hosts named by [urls]; returns the hosts
  /// newly authorized (for the embed-authorized log), in order.
  List<String> authorizeUrls(
    HumanVerificationConfig config,
    Iterable<String> urls, {
    required String via,
    required int generation,
    String detailUrl = '',
    int serverClickedAtMs = 0,
    int requestStartedAtMs = 0,
    String requestHost = '',
    String parentHost = '',
    bool responseNamedStream = false,
  }) {
    final newly = <String>[];
    for (final raw in urls) {
      var value = raw.replaceAll('&amp;', '&').trim();
      if (value.startsWith('//')) value = 'https:$value';
      final uri = Uri.tryParse(value);
      if (uri == null || uri.scheme != 'https') continue;
      // A stream/asset address names a CDN or a file, not the
      // embed page host this authorization is for.
      if (RegExp(
        r'\.(m3u8|mp4|js|css|jpg|jpeg|png|gif|svg|ico|webp|woff2?|ttf)$',
        caseSensitive: false,
      ).hasMatch(uri.path)) {
        continue;
      }
      final host = uri.host.toLowerCase();
      if (!_bindingOk(
        config,
        via: via,
        generation: generation,
        detailUrl: detailUrl,
        serverClickedAtMs: serverClickedAtMs,
        requestStartedAtMs: requestStartedAtMs,
        requestHost: requestHost,
        parentHost: parentHost,
        candidateHost: host,
        responseNamedStream: responseNamedStream,
      )) {
        continue;
      }
      if (!_authorizable(config, host)) continue;
      // A redirect may only move within the parent line's embed
      // zone; landing on an unrelated domain is a hijack, and
      // that line fails over to the next server instead. The
      // one exception is `server-redirect`: this SERVER line's
      // own supremejav address 302-redirects cross-zone to its
      // provider, judged by chain provenance in
      // [verificationSupjavProviderRedirect] before this call.
      if (via == 'embed-redirect' &&
          !verificationSameEmbedZone(host, parentHost)) {
        continue;
      }
      if (_hosts.containsKey(host)) continue;
      _hosts[host] = via;
      newly.add(host);
    }
    return newly;
  }

  /// Authorize bare embed hosts named explicitly (a SERVER
  /// button's data-host style attribute); returns newly authorized.
  List<String> authorizeHosts(
    HumanVerificationConfig config,
    Iterable<String> hosts, {
    required String via,
    required int generation,
    String detailUrl = '',
    int serverClickedAtMs = 0,
    int requestStartedAtMs = 0,
    String requestHost = '',
    String parentHost = '',
  }) {
    final newly = <String>[];
    for (final raw in hosts) {
      final host = raw.trim().toLowerCase();
      if (!_bindingOk(
        config,
        via: via,
        generation: generation,
        detailUrl: detailUrl,
        serverClickedAtMs: serverClickedAtMs,
        requestStartedAtMs: requestStartedAtMs,
        requestHost: requestHost,
        parentHost: parentHost,
        candidateHost: host,
      )) {
        continue;
      }
      if (!_authorizable(config, host)) continue;
      if (_hosts.containsKey(host)) continue;
      _hosts[host] = via;
      newly.add(host);
    }
    return newly;
  }
}

/// The SERVER click a request belongs to: the latest click at or
/// before the request started, or 0 when no click precedes it.
/// Every click of this play stays on record — the mouse-sequence
/// retry (~1.4s after the first click) and the next SERVER button
/// must not invalidate a slow first click's AJAX answer, whose
/// request started before those later stamps (Chen 2026-12-20
/// #2960: comparing only against the latest click rejected the
/// answer and the rotated embed host was never authorized).
int verificationEffectiveServerClickMs(
  List<int> clickTimesMs,
  int requestStartedAtMs,
) {
  var effective = 0;
  for (final clickMs in clickTimesMs) {
    if (clickMs > 0 && clickMs <= requestStartedAtMs && clickMs > effective) {
      effective = clickMs;
    }
  }
  return effective;
}

/// Embed-like frames eligible for `server-frame` authorization:
/// present after a SERVER click, but NOT already on the detail
/// page before the first click. A frame that was always there is
/// an ad slot or ambient embed, however player-sized; only a
/// frame the click's machinery inserted names this title's embed
/// host. Order preserved, duplicates collapsed; ad-host and
/// plausibility filtering stays in
/// [VerificationEmbedAuthorization].
List<String> verificationPostClickEmbedFrames({
  required List<String> embedLikeFrames,
  required Set<String> preClickFrames,
  required bool serverClicked,
}) {
  if (!serverClicked) return const [];
  final seen = <String>{};
  return [
    for (final frame in embedLikeFrames)
      if (!preClickFrames.contains(frame) && seen.add(frame)) frame,
  ];
}

/// One iframe actually present on a detail page, with the
/// evidence `_extractStreamJs` can see: box size, player/ad
/// container ancestry, and the legacy embed-like shape. The
/// address may be the guard-preserved `data-dtv-src` of a frame
/// the scrub already blanked — the element, its size and its
/// container are still the page's own player slot.
class VerificationDetailFrame {
  const VerificationDetailFrame({
    required this.url,
    this.width = 0,
    this.height = 0,
    this.embedLike = false,
    this.playerContainer = false,
    this.adContainer = false,
  });

  final String url;
  final int width;
  final int height;
  final bool embedLike;
  final bool playerContainer;
  final bool adContainer;

  /// Player-sized box: wide enough for a phone-width player and
  /// roughly video-shaped. Banner slots (728x90, 320x50),
  /// rectangles (300x250) and hidden/popunder frames (0-1px)
  /// are not player-sized.
  bool get playerSized {
    if (width < 300 || height < 160) return false;
    final aspect = width / height;
    // 16:9-ish; the 300x250 ad rectangle (aspect 1.2) is out.
    return aspect >= 1.35 && aspect <= 2.6;
  }

  bool get visibleSized => width >= 200 && height >= 100;
}

/// Detail frames from extraction rows (`frameRows`); malformed
/// rows are dropped, never guessed at.
List<VerificationDetailFrame> verificationDetailFrames(List<dynamic> rows) {
  final out = <VerificationDetailFrame>[];
  for (final row in rows) {
    if (row is! Map) continue;
    final url = '${row['url'] ?? ''}'.trim();
    if (!url.startsWith('http')) continue;
    out.add(
      VerificationDetailFrame(
        url: url,
        width: (row['width'] as num?)?.toInt() ?? 0,
        height: (row['height'] as num?)?.toInt() ?? 0,
        embedLike: row['embedLike'] == true,
        playerContainer: row['playerContainer'] == true,
        adContainer: row['adContainer'] == true,
      ),
    );
  }
  return out;
}

/// Detail-page frames whose host may be authorized for this
/// play (`detail-frame`), best evidence first. This is the
/// redesign after Chen 2026-12-21 #2970 （攔截 6 條）: the lines
/// were frames on this title's own detail page, but their path
/// was not player-shaped and their class was generic, so the
/// embed-like gate never let authorization see them. Evidence
/// that counts, in order: appeared/changed after a SERVER
/// click, player-container ancestry, embed-like shape,
/// player-sized box. A pre-click frame counts only with
/// player evidence (the selected server's default player);
/// banner/hidden/ad-container frames and known ad hosts never
/// count, however they arrived. http addresses upgrade to
/// https (mixed content never loads in the WebView anyway).
/// Returned addresses are the normalized line addresses.
List<String> verificationDetailFrameCandidates(
  HumanVerificationConfig config,
  List<VerificationDetailFrame> frames, {
  required Set<String> preClickFrames,
  required bool serverClicked,
}) {
  final scored = <(int, int, String)>[];
  final seen = <String>{};
  for (var i = 0; i < frames.length; i++) {
    final frame = frames[i];
    var url = frame.url.replaceAll('&amp;', '&').trim();
    if (url.startsWith('http://')) url = 'https://${url.substring(7)}';
    final uri = Uri.tryParse(url);
    if (uri == null || uri.scheme != 'https') continue;
    if (verificationIsAdHost(uri.host)) continue;
    if (!verificationIsPlausibleEmbedHost(uri.host)) continue;
    if (_hostIsOrUnder(
          uri.host.toLowerCase(),
          verificationSourceHost(config),
        ) ||
        uri.host.toLowerCase() == 'challenges.cloudflare.com') {
      continue;
    }
    if (RegExp(
      r'\.(m3u8|mp4|js|css|jpg|jpeg|png|gif|svg|ico|webp|woff2?|ttf)$',
      caseSensitive: false,
    ).hasMatch(uri.path)) {
      continue;
    }
    if (frame.adContainer && !frame.playerContainer) continue;
    final postClickNew =
        serverClicked &&
        !preClickFrames.contains(frame.url) &&
        !preClickFrames.contains(url);
    // Container/shape evidence counts only for a frame that is
    // actually laid out visibly; a hidden popunder inside a
    // player container is still a popunder.
    final playerEvidence =
        ((frame.playerContainer || frame.embedLike) && frame.visibleSized) ||
        frame.playerSized;
    if (!playerEvidence && !(postClickNew && frame.visibleSized)) continue;
    if (!seen.add(url)) continue;
    var score = 0;
    if (postClickNew) score += 100;
    if (frame.playerContainer) score += 40;
    if (frame.embedLike) score += 30;
    if (frame.playerSized) score += 20;
    scored.add((score, i, url));
  }
  scored.sort((a, b) {
    final byScore = b.$1.compareTo(a.$1);
    return byScore != 0 ? byScore : a.$2.compareTo(b.$2);
  });
  return [for (final entry in scored) entry.$3];
}

/// Page-side mirror of the authorized embed hosts: the guard
/// script's navigation/click/scrub checks consult
/// `window.__dtvAuthorizedEmbedHosts`, so an authorized embed page
/// is not fought by the guard while every other host stays
/// blocked. Dart pushes the current set on authorization, on
/// guard injection, and empty when the play ends.
String verificationAuthorizedEmbedHostsScript(Set<String> hosts) =>
    'window.__dtvAuthorizedEmbedHosts = '
    '${jsonEncode(hosts.toList()..sort())}; \'authorized\';';

/// Embed lines worth loading from live iframes: strict playback
/// lines only (see [verificationIsEmbedLine]). Ad-slot iframes and
/// same-site navigation iframes are never playback lines.
List<String> verificationAllowedFrames(
  HumanVerificationConfig config,
  List<String> frames, {
  Set<String> authorizedEmbedHosts = const {},
}) {
  return frames
      .where(
        (frame) => verificationIsEmbedLine(
          config,
          frame.trim(),
          authorizedEmbedHosts: authorizedEmbedHosts,
        ),
      )
      .toList();
}

/// Stream URLs embedded in page HTML / player config text. Handles
/// the escaped-slash and unicode-escaped forms player configs
/// commonly use, protocol-relative addresses, and DASH (.mpd)
/// beside HLS/MP4 (GetAV playback error, Chen 2026-12-21: a
/// stream shape the old https-only m3u8/mp4 scan never saw left
/// nothing playable). Relative addresses are resolved by the
/// in-page extraction, which knows the page origin.
List<String> verificationStreamUrlsIn(String text) {
  // supjav provider shapes (reference structure, javbrowser):
  // EVS names its HLS master playlist master.txt and
  // Streamtape's feature address is a get_video endpoint —
  // neither carries a media extension, so the extension-only
  // scan captured nothing on those lines and they timed out.
  // Both shapes are narrow (exact basename / endpoint segment).
  final pattern = RegExp(
    r'''(?:https?:)?//[^"'\s]+?(?:\.(?:m3u8|mpd|mp4)|/master\.txt|/get_video)(?:\?[^"'\s]*)?''',
  );
  final flat = text
      .replaceAll(r'\/', '/')
      .replaceAll(r'\u002f', '/')
      .replaceAll(r'\u002F', '/');
  final seen = <String>{};
  final out = <String>[];
  for (final match in pattern.allMatches(flat)) {
    var url = match.group(0)!.replaceAll('&amp;', '&');
    if (url.startsWith('//')) url = 'https:$url';
    if (seen.add(url)) out.add(url);
  }
  return out;
}

/// GetAV feature playlists are .txt-suffixed HLS (videoSources
/// raw_*/uc-u_*): the path itself must end in .txt, query allowed.
bool verificationIsTxtPlaylistUrl(String url) {
  final uri = Uri.tryParse(url);
  return uri != null && uri.path.toLowerCase().endsWith('.txt');
}

/// supjav provider stream shapes with no media extension:
/// EVS master.txt HLS playlist, Streamtape get_video feature
/// address (reference structure only). Exact basename /
/// endpoint segment, never any .txt or path containing it.
bool verificationIsSupjavProviderStreamUrl(String url) {
  final uri = Uri.tryParse(url);
  if (uri == null) return false;
  final path = uri.path.toLowerCase();
  return path.endsWith('/master.txt') || path.endsWith('/get_video');
}

/// The guard-message handler's stream-shape gate. A bound
/// getav-api .txt playlist is a feature stream even though the
/// generic scan regex only names m3u8/mpd/mp4 — that mismatch
/// silently dropped every GetAV API capture in the handler
/// (no log, no capture) while guard-accept tests stayed green.
/// Ambient .txt from any other origin/source still fails here:
/// only the identity-bound detail-API provenance may name one.
bool verificationHandlerStreamAccepted({
  required String sourceId,
  required String origin,
  required String url,
}) {
  if (!url.startsWith('http')) return false;
  if (verificationStreamUrlsIn(url).isNotEmpty) {
    // The scan now also names the supjav provider shapes;
    // they count only inside a supjav resolve, where the
    // guard identity gate has already bound the report to
    // this play's line. Other sources keep exact behaviour.
    if (verificationIsSupjavProviderStreamUrl(url)) {
      return sourceId == 'supjav';
    }
    return true;
  }
  return sourceId == 'getav' &&
      origin == 'getav-api' &&
      verificationIsTxtPlaylistUrl(url);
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
  Set<String> authorizedEmbedHosts = const {},
}) {
  final seen = <String>{};
  final out = <String>[];
  for (final raw in urls) {
    final url = raw.replaceAll('&amp;', '&').trim();
    if (url == detailUrl) continue;
    if (!verificationIsEmbedLine(
      config,
      url,
      authorizedEmbedHosts: authorizedEmbedHosts,
    )) {
      continue;
    }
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
    .trim()
    // A fused year+episode badge prefix (ppnix poster anchor text
    // 「20268 / 30」 ahead of the real title in one anchor) is
    // badge, not title; a badge-only title is left for the
    // merge/filter layers to reject in favour of the heading row.
    .replaceFirst(RegExp(r'^(19|20)\d{2}\s*\d{1,4}\s*/\s*\d{1,4}\s*(?=\D)'), '')
    .trim();

bool _verificationPlaceholderCover(String value, {bool tokenScoped = false}) {
  final lower = value.toLowerCase();
  if (!tokenScoped) {
    // Shipped substring rule, exact for every source that
    // did not report the fused-token poster loss (Jable
    // device-verified, untouched).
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
  if (lower.startsWith('data:') || lower.startsWith('blob:')) return true;
  // Token-scoped markers (round11-B): substring matching
  // dropped real posters whose hash/file path merely
  // contained logo/flag/blank inside a longer token
  // (catalogo.jpg class — the same rule models.dart
  // isPlaceholderCoverUrl already applies), leaving those
  // supjav/GetAV cards posterless however well extraction
  // paired them. A marker counts as its own path token;
  // the fused no-image spellings stay substring checks.
  final path = Uri.tryParse(lower)?.path ?? lower;
  if (path.contains('no-image') ||
      path.contains('no_image') ||
      path.contains('noimage') ||
      path.endsWith('.svg')) {
    return true;
  }
  const markers = {
    'placeholder',
    'blank',
    'loading',
    'logo',
    'favicon',
    'flag',
    'spacer',
    'transparent',
    '1x1',
  };
  return path
      .split(RegExp(r'[/\-_.]'))
      .any((segment) => markers.contains(segment));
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
  String baseUrl, {
  bool tokenScopedPlaceholder = false,
}) {
  final base = Uri.tryParse(baseUrl);
  final seen = <String>{};
  final out = <String>[];
  for (final raw in rawValues) {
    var value = raw.replaceAll('&amp;', '&').trim();
    if (value.isEmpty ||
        _verificationPlaceholderCover(
          value,
          tokenScoped: tokenScopedPlaceholder,
        ))
      continue;
    // srcset entries arrive as "url 480w, url2 800w". A single
    // address with no whitespace is one URL even when its path
    // or query carries commas (image-CDN transform parameters
    // like w_400,h_600): splitting it at the comma truncated
    // the poster address into a dead prefix and a relative
    // junk candidate, so every such card stayed blank.
    final entries =
        !value.contains(RegExp(r'\s')) &&
            (value.startsWith('http://') ||
                value.startsWith('https://') ||
                value.startsWith('//') ||
                value.startsWith('/'))
        ? [value]
        : value
              .split(',')
              .map((entry) => entry.trim().split(RegExp(r'\s+')).first);
    for (final entry in entries) {
      value = entry.trim();
      if (value.isEmpty ||
          _verificationPlaceholderCover(
            value,
            tokenScoped: tokenScopedPlaceholder,
          ))
        continue;
      if (value.startsWith('//')) value = 'https:$value';
      var resolved = base?.resolve(value).toString() ?? value;
      // Next.js image optimizer (GetAV): the card <img> points at
      // /_next/image?url=<encoded cover>&w=… on the site host,
      // which the cover cache cannot fetch without the verified
      // session — posters stayed invisible while the real cover
      // sat in the url parameter. The unwrapped cover address
      // (static cover host, per-work hash) is the poster. The
      // inner address is not always absolute: a site-hosted
      // cover rides as a site-relative path (GetAV 無碼/FC2
      // local covers, Chen 2026-12-22 whole grid blank) or
      // protocol-relative, and keeping the optimizer address
      // then gave every card the same /_next/image path, which
      // shared-cover binding rejected for the whole page.
      // Resolve the inner address against the optimizer origin
      // so each card keeps its own poster identity; the cover
      // download carries the verified session for the site host.
      final resolvedUri = Uri.tryParse(resolved);
      if (resolvedUri != null && resolvedUri.path.endsWith('/_next/image')) {
        final inner = (resolvedUri.queryParameters['url'] ?? '').trim();
        if (inner.isNotEmpty &&
            !_verificationPlaceholderCover(
              inner,
              tokenScoped: tokenScopedPlaceholder,
            )) {
          final unwrapped = inner.startsWith('//')
              ? '${resolvedUri.scheme}:$inner'
              : resolvedUri.resolve(inner).toString();
          final unwrappedUri = Uri.tryParse(unwrapped);
          if (unwrappedUri != null &&
              (unwrappedUri.scheme == 'http' ||
                  unwrappedUri.scheme == 'https') &&
              unwrappedUri.host.isNotEmpty &&
              !unwrappedUri.path.endsWith('/_next/image')) {
            resolved = unwrapped;
          }
        }
      }
      if (!resolved.startsWith('http')) continue;
      if (_verificationPlaceholderCover(
        resolved,
        tokenScoped: tokenScopedPlaceholder,
      ))
        continue;
      if (seen.add(resolved)) out.add(resolved);
    }
  }
  return out;
}

/// Work identity for deduplication: www/trailing-slash/fragment
/// variants of one detail address are the same work, so a next
/// page served from the apex host cannot re-append page 1's cards
/// as duplicates (and verificationNewCardCount agrees with the
/// merge about what is new).
String verificationCardKey(String url) {
  final uri = Uri.tryParse(url.split('#').first);
  if (uri == null || uri.host.isEmpty) return url.split('#').first;
  var host = uri.host.toLowerCase();
  if (host.startsWith('www.')) host = host.substring(4);
  // huaduys mirrors rotate across subdomains and TLDs
  // (www/rb/skbf .huaduys.org/.vip/.com, Chen 2026-12-21): the
  // same work served from a sibling mirror is the same card, or
  // a duplicate page reads as genuinely new cards, pagination
  // advances past the real next page, and its works never show
  // (Chen #2979 動漫數量不完整）.
  if (RegExp(r'(^|\.)huaduys\.(org|vip|com)$').hasMatch(host)) {
    host = 'huaduys';
  }
  var path = uri.path;
  if (path.length > 1 && path.endsWith('/')) {
    path = path.substring(0, path.length - 1);
  }
  return '$host$path';
}

/// Episode identity parsed from a 5lxtv card title: the work's
/// base title plus the episode number, or null when the title
/// carries no episode marker. Shapes beyond 《作品》第N集 kept
/// one card per episode on Chen's device (2026-12-22, ten
/// episodes of one work as ten cards), so the marker grammar
/// covers the variants such listings actually use: bracketed
/// markers (《作品》【第1集】), trailing tags/subtitles after the
/// marker (第1集【中字】/ 第1集：副標題 / 第1集 共10集), Chinese
/// numerals （第一集/第十一集）, EP/E/Part numbering, 上/中/下集，
/// bare N集 and dash numbering (作品-01), S02E03, fullwidth
/// digits, and leading category tags (【短劇】《作品》第1集).
/// The base is normalized for grouping (brackets, whitespace
/// and leading tags removed; 第N季/SN season markers kept in
/// canonical form), so 《作品》第1集 and 作品 第2集 fold together
/// while 《作品第二季》 stays distinct from 《作品》 — different
/// seasons never fold into one card. A total-count tail
/// （全10集/共10集） is never an episode marker.
({String base, int number})? verificationEpisodeTitle(String title) {
  var text = title.trim();
  // Fullwidth digits/letters to halfwidth (第０１集 / ＥＰ０２).
  text = text.replaceAllMapped(RegExp(r'[０-９Ａ-Ｚａ-ｚ]'), (m) {
    final code = m.group(0)!.codeUnitAt(0);
    return String.fromCharCode(code - (code >= 0xFF41 ? 0xFEE0 : 0xFEE0));
  });
  text = text.replaceAll(RegExp(r'\s+'), ' ').trim();
  if (text.isEmpty) return null;

  int? chineseNumber(String raw) {
    const digits = {
      '零': 0,
      '〇': 0,
      '一': 1,
      '二': 2,
      '兩': 2,
      '三': 3,
      '四': 4,
      '五': 5,
      '六': 6,
      '七': 7,
      '八': 8,
      '九': 9,
    };
    var total = 0;
    var section = 0;
    var digit = 0;
    var seen = false;
    for (final ch in raw.split('')) {
      if (digits.containsKey(ch)) {
        digit = digits[ch]!;
        seen = true;
      } else if (ch == '十') {
        section += (digit == 0 ? 1 : digit) * 10;
        digit = 0;
        seen = true;
      } else if (ch == '百') {
        section += (digit == 0 ? 1 : digit) * 100;
        digit = 0;
        seen = true;
      } else {
        return null;
      }
    }
    total = section + digit;
    return seen && total > 0 ? total : null;
  }

  String normalizeBase(String raw) {
    var base = raw.trim();
    // Leading category/status tags are not the work's name.
    while (true) {
      final tag = RegExp(r'^[\[【(（][^\]】)）]{1,16}[\]】)）]\s*').firstMatch(base);
      if (tag == null || tag.end >= base.length) break;
      base = base.substring(tag.end).trim();
    }
    base = base
        .replaceAll(RegExp(r'[《〈「『》〉」』"]'), '')
        .replaceAll(RegExp(r'\s+'), '')
        .replaceAll(RegExp(r'[-—_:：·・|｜]+$'), '');
    // Canonical season marker: 第二季 / Season 2 group with
    // 第2季, and never with the seasonless base.
    base = base.replaceAllMapped(
      RegExp(r'第([一二三四五六七八九十兩]+)季'),
      (m) => '第${chineseNumber(m.group(1)!) ?? m.group(1)}季',
    );
    base = base.replaceAllMapped(
      RegExp(r'[Ss]eason(\d{1,2})'),
      (m) => '第${int.parse(m.group(1)!)}季',
    );
    return base;
  }

  ({String base, int number})? finish(String rawBase, int? number) {
    if (number == null || number < 1 || number > 9999) return null;
    final base = normalizeBase(rawBase);
    if (base.length < 2) return null;
    if (!RegExp(r'[A-Za-z0-9\u4E00-\u9FFF]').hasMatch(base)) return null;
    // A base that is only a season/total marker names no work.
    if (RegExp(r'^(第\d+季|全|共)$').hasMatch(base)) return null;
    return (base: base, number: number);
  }

  // What may follow the episode marker: bracketed tags, a
  // subtitle after a separator, quality/language words, or a
  // total-count tail. Anything else means the marker was part
  // of a longer title, not this card's episode number.
  const suffix =
      r'(?:\s*(?:\[[^\]]*\]|【[^】]*】|\([^)]*\)|（[^）]*）|'
      r'[-—_:：|｜·・/]\s*\S.*|完結?|全集|中字|字幕|無碼|有碼|高清|'
      r'HD|4K|1080P?|720P?|共\s*\d+\s*集|更新至\s*第?\d+\s*集?))*\s*$';
  const sep = r'[\s\-—_：:·・|｜]*';

  // S02E03 / S2EP3: the season joins the base identity.
  var match = RegExp(
    '^(.+?)$sep[Ss](\\d{1,2})\\s*[Ee](?:[Pp])?\\s*(\\d{1,4})$suffix',
  ).firstMatch(text);
  if (match != null) {
    return finish(
      '${match.group(1)}第${int.parse(match.group(2)!)}季',
      int.parse(match.group(3)!),
    );
  }
  // 第N集/話/回/期, Arabic or Chinese numerals, marker itself
  // optionally bracketed. 第N季 never matches (季 is not a unit),
  // so 《作品》第2季第1集 keeps its season in the base.
  match = RegExp(
    '^(.+?)$sep[【\\[(（]?\\s*第\\s*'
    '(\\d{1,4}|[一二三四五六七八九十百零〇兩]+)\\s*[集話话回期]'
    '\\s*[】\\])）]?$suffix',
  ).firstMatch(text);
  if (match != null) {
    final raw = match.group(2)!;
    return finish(
      match.group(1)!,
      RegExp(r'^\d+$').hasMatch(raw) ? int.parse(raw) : chineseNumber(raw),
    );
  }
  // EP02 / Part 2 / PT2, and separator-led E02.
  match = RegExp(
    '^(.+?)$sep[【\\[(（]?\\s*(?:EP|PART|PT)\\s*[-_]?\\s*(\\d{1,4})'
    '\\s*[】\\])）]?$suffix',
    caseSensitive: false,
  ).firstMatch(text);
  if (match != null) {
    return finish(match.group(1)!, int.parse(match.group(2)!));
  }
  match = RegExp(
    r'^(.+?)[\s\-—_【\[(（][Ee]\s*(\d{1,4})\s*[】\])）]?' + suffix,
  ).firstMatch(text);
  if (match != null) {
    return finish(match.group(1)!, int.parse(match.group(2)!));
  }
  // 上集/中集/下集 (and 上篇/下篇) as episodes 1/2/3.
  match = RegExp(
    '^(.+?)$sep[【\\[(（]?\\s*([上中下])\\s*[集篇]\\s*[】\\])）]?$suffix',
  ).firstMatch(text);
  if (match != null) {
    return finish(
      match.group(1)!,
      const {'上': 1, '中': 2, '下': 3}[match.group(2)!],
    );
  }
  // Bare N集 behind a separator or the title bracket; 全10集 /
  // 共10集 have 全/共 before the digits, never a separator, so
  // a total count cannot pose as an episode.
  match = RegExp(
    r'^(.+?)[\s\-—_：:·・|｜》〉」』](\d{1,3})\s*[集話话]\s*[】\])）]?' + suffix,
  ).firstMatch(text);
  if (match != null) {
    return finish(match.group(1)!, int.parse(match.group(2)!));
  }
  // Dash/underscore numbering (作品-01) on a CJK base only: a
  // 番號-shaped Latin base (ABC-123) is a different work, not
  // episode 123 of ABC.
  match = RegExp(r'^(.+?)\s*[-_]\s*0*(\d{1,3})\s*' + suffix).firstMatch(text);
  if (match != null && RegExp(r'[\u4E00-\u9FFF]').hasMatch(match.group(1)!)) {
    return finish(match.group(1)!, int.parse(match.group(2)!));
  }
  return null;
}

/// Fold 5lxtv episode cards into one card per work (Chen
/// 2026-12-22: ten episodes of one work took ten catalog cards;
/// one card per work, episodes listed in the detail page).
/// Two independent identity evidences fold, unioned:
/// (1) an identical normalized base title with an episode
/// marker in the title, and (2) an identical title (marker
/// or not) on addresses sharing one series slug stem with
/// distinct trailing episode numbers — the site's own
/// episode addressing, which still folds when the meta
/// episode line is absent or shaped differently on a
/// category listing (Chen iOS 2026-12-23 合卡依舊分卡）.
/// Slug evidence alone never folds: titles must also match,
/// so 番號-shaped neighbours stay distinct works. A repeated
/// episode number under one work is a re-listing of that
/// episode （中字/無字 variants, the same work in two
/// categories): the first listing folds into the work, an
/// identical re-listing is absorbed, and a differently-titled
/// duplicate stays its own card — refusing the whole group
/// over one duplicate left every episode ungrouped.
/// Non-episode cards and lone episode cards pass through
/// untouched; an already-grouped card re-expands so a later
/// page's episodes join the same work instead of a second
/// card.
List<VerificationCard> verificationGroupEpisodeCards(
  List<VerificationCard> cards,
) {
  // Expand grouped cards back to episode rows first, so merging
  // a fresh page into a grouped catalog regroups as a whole.
  final rows = <VerificationCard>[];
  for (final card in cards) {
    if (card.episodes.length > 1) {
      for (final episode in card.episodes) {
        rows.add(
          VerificationCard(
            episode.title,
            episode.url,
            episode.cover,
            duration: episode.duration,
          ),
        );
      }
    } else {
      rows.add(card);
    }
  }
  String normalizedTitle(String value) =>
      value.replaceAll(RegExp(r'[\s《〈「『》〉」』【】\[\]"]'), '').toLowerCase();
  // Series slug stem + trailing episode number from the
  // card's own address (…/videos/<stem>-<NN>[-<variant>]).
  // The stem must itself carry a separator, so a bare
  // 番號-shaped slug never reads as a series address.
  ({String stem, int number})? slugEpisode(String url) {
    final path = Uri.tryParse(url)?.path ?? '';
    final slug = path.split('/').where((e) => e.isNotEmpty).lastOrNull ?? '';
    final match = RegExp(
      r'^(.+[-_][a-z0-9]+?)-(\d{1,3})(?:-([a-z]))?$',
      caseSensitive: false,
    ).firstMatch(slug);
    if (match == null) return null;
    final number = int.parse(match.group(2)!);
    if (number < 1 || number > 200) return null;
    final variant = match.group(3)?.toLowerCase() ?? '';
    return (stem: '${match.group(1)!.toLowerCase()}|$variant', number: number);
  }

  final parsed = [
    for (final card in rows) verificationEpisodeTitle(card.title),
  ];
  final slugEpisodes = [for (final card in rows) slugEpisode(card.url)];
  int? episodeNumber(int i) => parsed[i]?.number ?? slugEpisodes[i]?.number;
  String baseTitle(int i) => parsed[i]?.base ?? normalizedTitle(rows[i].title);

  // Union rows sharing a title-base key or a slug+title key.
  final parent = [for (var i = 0; i < rows.length; i++) i];
  int find(int i) => parent[i] == i ? i : parent[i] = find(parent[i]);
  void union(int a, int b) {
    final ra = find(a);
    final rb = find(b);
    if (ra != rb) parent[rb] = ra;
  }

  final keyOwner = <String, int>{};
  for (var i = 0; i < rows.length; i++) {
    if (episodeNumber(i) == null) continue;
    final keys = <String>[
      if (parsed[i] != null) 'title:${parsed[i]!.base}',
      if (slugEpisodes[i] != null && baseTitle(i).length >= 2)
        'slug:${slugEpisodes[i]!.stem}:${baseTitle(i)}',
    ];
    for (final key in keys) {
      final owner = keyOwner[key];
      if (owner == null) {
        keyOwner[key] = i;
      } else {
        union(owner, i);
      }
    }
  }
  final components = <int, List<int>>{};
  for (var i = 0; i < rows.length; i++) {
    if (episodeNumber(i) == null) continue;
    components.putIfAbsent(find(i), () => []).add(i);
  }
  final groupedAt = <int, VerificationCard>{};
  final folded = <int>{};
  for (final indexes in components.values) {
    final byNumber = <int, int>{};
    for (final i in indexes) {
      byNumber.putIfAbsent(episodeNumber(i)!, () => i);
    }
    if (byNumber.length < 2) continue;
    final sorted = byNumber.values.toList()
      ..sort((a, b) => episodeNumber(a)!.compareTo(episodeNumber(b)!));
    // Display base: a parsed title base when any row carries
    // the marker, else the identical heading itself.
    var base = '';
    for (final i in sorted) {
      if (parsed[i] != null) {
        base = parsed[i]!.base;
        break;
      }
    }
    if (base.isEmpty) {
      base = rows[sorted.first].title
          .replaceAll(RegExp(r'[《〈「『》〉」』"]'), '')
          .trim();
    }
    final episodes = [
      for (final i in sorted)
        VerificationEpisodeRef(
          number: episodeNumber(i)!,
          title: parsed[i] != null
              ? rows[i].title
              : '$base 第${episodeNumber(i)}集',
          url: rows[i].url,
          cover: rows[i].cover,
          duration: rows[i].duration,
        ),
    ];
    final first = rows[sorted.first];
    final cover = episodes
        .map((e) => e.cover)
        .firstWhere((c) => c.isNotEmpty, orElse: () => '');
    // A series badge naming more episodes than this page
    // folded （共3集 over two folded cards) rides the grouped
    // card, so verificationCardDrama can take the max.
    var groupedDuration = '';
    var groupedRemark = 0;
    for (final i in sorted) {
      final count = verificationRemarkEpisodeCount(rows[i].duration);
      if (count > groupedRemark) {
        groupedRemark = count;
        groupedDuration = rows[i].duration;
      }
    }
    groupedAt[indexes.first] = VerificationCard(
      base,
      first.url,
      cover,
      duration: groupedDuration,
      // One card, one poster: only the lowest episode's own
      // candidates ride along, never a sibling episode's.
      coverCandidates: first.coverCandidates,
      episodes: episodes,
      coverData: first.coverData,
      coverDataSrc: first.coverDataSrc,
    );
    folded.addAll(sorted);
    // Identical re-listings of a folded episode are absorbed;
    // a duplicate number under a different title stays visible
    // as its own card rather than playing the wrong work.
    final foldedTitles = {
      for (final i in sorted) normalizedTitle(rows[i].title),
    };
    for (final i in indexes) {
      if (!folded.contains(i) &&
          foldedTitles.contains(normalizedTitle(rows[i].title))) {
        folded.add(i);
      }
    }
  }
  return [
    for (var i = 0; i < rows.length; i++)
      if (groupedAt.containsKey(i))
        groupedAt[i]!
      else if (!folded.contains(i))
        rows[i],
  ];
}

/// Merge catalog pages / duplicate anchors for the same work: first
/// occurrence keeps its position, later rows only fill missing
/// title/cover/duration and union poster candidates. Jable splits a
/// work across a poster anchor (duration chip) and a title anchor;
/// pagination repeats works across pages — both collapse here.
/// 5lxtv additionally folds episode cards into one work card.
List<VerificationCard> verificationMergeCards(
  Iterable<VerificationCard> cards, {
  String sourceId = '',
}) {
  final order = <String>[];
  final byUrl = <String, VerificationCard>{};
  for (final card in cards) {
    final key = verificationCardKey(card.url);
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
    // First occurrence keeps position/cover, but a badge-only
    // title (ppnix poster anchor: year/episode fraction, harvested
    // before the heading anchor) must yield to the real title
    // from the duplicate anchor — first-wins showed 「20268 / 30」
    // on 電視劇 and dropped 電影 cards as bare years (Chen
    // 2026-12-21).
    bool realTitle(String value) =>
        verificationCleanCardTitle(value).isNotEmpty &&
        !isYearEpisodeBadgeTitle(value);
    // GetAV splits a work across a poster anchor (badges +
    // 番號 + duration) and a title anchor (full title); the
    // poster anchor harvested first kept its badge text as
    // the title. A substantially longer real title from the
    // duplicate anchor is the work's name.
    // 5lxtv duplicate anchors: one anchor's box carries the
    // meta episode （第N集 appended by extraction), the other's
    // does not, and the episode suffix is far shorter than
    // the +12 longer-title rule — first-wins kept the
    // markerless title and grouping never saw an episode
    // number (Chen iOS 2026-12-23 合卡依舊分卡）. An
    // episode-marked title always beats the same work's
    // markerless one, in either harvest order.
    final existingEpisode = verificationEpisodeTitle(existing.title);
    final laterEpisode = verificationEpisodeTitle(card.title);
    final preferLaterTitle =
        realTitle(card.title) &&
        (!realTitle(existing.title) ||
            (laterEpisode != null && existingEpisode == null) ||
            (card.title.length >= existing.title.length + 12 &&
                existing.title.length < 40));
    byUrl[key] = VerificationCard(
      preferLaterTitle ? card.title : existing.title,
      existing.url,
      cover,
      // An episode-count remark （共30集 ppnix fraction / 共3集
      // 5lxtv series badge) beats a runtime from the duplicate
      // anchor; runtimes keep first-wins as before (Jable).
      duration:
          verificationRemarkEpisodeCount(card.duration) >
              verificationRemarkEpisodeCount(existing.duration)
          ? card.duration
          : existing.duration.isNotEmpty
          ? existing.duration
          : card.duration,
      coverCandidates: candidates.where((c) => c != cover).toList(),
      episodes: existing.episodes.isNotEmpty
          ? existing.episodes
          : card.episodes,
      coverData: existing.coverData.isNotEmpty
          ? existing.coverData
          : card.coverData,
      coverDataSrc: existing.coverData.isNotEmpty
          ? existing.coverDataSrc
          : card.coverDataSrc,
    );
  }
  final merged = [for (final key in order) byUrl[key]!];
  return sourceId == '5lxtv' ? verificationGroupEpisodeCards(merged) : merged;
}

/// One canonical poster identity per adult verification card
/// (XMOREX/GetAV/5lxtv rule generalized 2026-12-22): a
/// primary cover identity claimed by two or more distinct
/// works is shared ad/rail artwork — rejected for every card,
/// each promoting its next unclaimed candidate or staying
/// empty for detail repair. Candidates claimed by another
/// card are pruned. Identity is scheme+host+path, so signed
/// query variants of one image still collide. Jable and the
/// general sources (ppnix/gimyai, whose seasons may share a
/// poster) never pass through here.
List<VerificationCard> verificationBindSharedCovers(
  List<VerificationCard> cards,
) {
  String identity(String cover) {
    final uri = Uri.tryParse(cover.trim());
    if (uri == null || uri.host.isEmpty) return cover.trim().toLowerCase();
    final base =
        '${uri.scheme.toLowerCase()}://${uri.host.toLowerCase()}'
        '${uri.path.toLowerCase()}';
    // An optimizer/proxy address names its image in the query
    // (/_next/image?url=<cover>, ?src=<cover>): every card
    // shares that one path, so path-only identity read the
    // whole grid as one shared ad creative and rejected every
    // poster (GetAV 無碼， Chen 2026-12-22). Site-hosted local
    // covers ride the same shape under arbitrary parameter
    // names, and enumerating names kept missing the next one
    // (Chen iOS 2026-12-23: 無碼海報依舊看不到）. Identity is
    // therefore path + every query parameter except the
    // known non-naming ones — signing, sizing and
    // cache-busting — so signed/sized variants of one image
    // file (ad.jpg?token=…&w=…) still collide, while any
    // parameter that names a different image separates it.
    // A file-path cover (.jpg/.webp/…) names itself in the
    // path; its query is signing/sizing/tracking only and
    // never separates variants of the same file.
    if (RegExp(r'\.(jpe?g|png|webp|avif|gif)$').hasMatch(uri.path)) {
      return base;
    }
    const nonNamingParams = {
      'token',
      'sign',
      'signature',
      'expires',
      'expire',
      'exp',
      'auth',
      'w',
      'h',
      'width',
      'height',
      'q',
      'quality',
      'format',
      'fm',
      'fit',
      'crop',
      'auto',
      'dpr',
      'resize',
      't',
      'ts',
      'time',
      'timestamp',
      'cb',
      'cache',
      'rand',
      'random',
      'v',
      'ver',
      'version',
    };
    final naming = [
      for (final entry in uri.queryParameters.entries)
        if (!nonNamingParams.contains(entry.key.toLowerCase()) &&
            entry.value.trim().isNotEmpty)
          '${entry.key.toLowerCase()}=${entry.value.trim().toLowerCase()}',
    ]..sort();
    if (naming.isNotEmpty) {
      return '$base?${naming.join('&')}';
    }
    return base;
  }

  final lists = <List<String>>[
    for (final card in cards)
      [
        for (final cover in [card.cover, ...card.coverCandidates])
          if (cover.trim().isNotEmpty && !isPlaceholderCoverUrl(cover.trim()))
            cover.trim(),
      ],
  ];
  final primaryOwners = <String, Set<String>>{};
  for (var i = 0; i < cards.length; i++) {
    if (lists[i].isEmpty) continue;
    (primaryOwners[identity(lists[i].first)] ??= {}).add(cards[i].url);
  }
  for (var i = 0; i < lists.length; i++) {
    lists[i] = [
      for (final cover in lists[i])
        if ((primaryOwners[identity(cover)]?.length ?? 0) <= 1) cover,
    ];
  }
  final claimed = <String, String>{};
  final primary = List<String>.filled(cards.length, '');
  for (var i = 0; i < cards.length; i++) {
    for (final cover in lists[i]) {
      final owner = claimed[identity(cover)];
      if (owner != null && owner != cards[i].url) continue;
      claimed[identity(cover)] = cards[i].url;
      primary[i] = cover;
      break;
    }
  }
  // WebView-captured poster bytes depict the card's original
  // primary image: keep them only when that primary survived
  // binding (or there was no address to bind) and no other
  // distinct work captured identical bytes — an identical
  // capture across works is the shared creative itself
  // （寧缺勿錯圖）.
  final dataOwners = <String, Set<String>>{};
  for (final card in cards) {
    if (card.coverData.isNotEmpty) {
      (dataOwners[card.coverData] ??= {}).add(card.url);
    }
  }
  String boundCoverData(int i) {
    final card = cards[i];
    if (card.coverData.isEmpty) return '';
    if ((dataOwners[card.coverData]?.length ?? 0) > 1) return '';
    final original = card.cover.trim();
    if (original.isNotEmpty &&
        !isPlaceholderCoverUrl(original) &&
        primary[i] != original) {
      // The primary was rejected as shared artwork. The
      // capture drops with it only when it depicts that same
      // image (its rendered <img> address is the rejected
      // primary, optimizer-unwrapped alike); a capture of
      // this card's own DOM poster — the RSC primary was a
      // neighbour-claimed address the capture never depicted
      // — is the one proven image and stays. Unknown capture
      // provenance (no address recorded) keeps the old drop.
      final captureSrc = card.coverDataSrc.trim();
      if (captureSrc.isEmpty ||
          identity(captureSrc) == identity(original)) {
        return '';
      }
    }
    return card.coverData;
  }

  return [
    for (var i = 0; i < cards.length; i++)
      VerificationCard(
        cards[i].title,
        cards[i].url,
        primary[i],
        duration: cards[i].duration,
        coverData: boundCoverData(i),
        coverDataSrc: cards[i].coverDataSrc,
        coverCandidates: [
          for (final cover in lists[i])
            if (cover != primary[i] &&
                (claimed[identity(cover)] == null ||
                    claimed[identity(cover)] == cards[i].url))
              cover,
        ],
        // A grouped work card (5lxtv) keeps its folded
        // episodes through poster binding: dropping them here
        // left the detail page with no episode list and the
        // next page's episodes could no longer join the work,
        // so one work re-split into per-episode cards
        // (Chen 2026-12-22).
        episodes: cards[i].episodes,
      ),
  ];
}

/// How many poster bytes / cover addresses shared-cover
/// binding dropped between [before] and [after] (same works,
/// matched by address): the posterDiag ladder counted
/// pairing and capture, but bytes that landed and were then
/// dropped here — or by the valid-payload gate — were
/// invisible in Chen's log (captured>0 yet withData=0 had no
/// named layer).
({int droppedData, int droppedCover}) verificationBindingDropCounts(
  List<VerificationCard> before,
  List<VerificationCard> after,
) {
  final beforeByUrl = {for (final card in before) card.url: card};
  var droppedData = 0;
  var droppedCover = 0;
  for (final card in after) {
    final prev = beforeByUrl[card.url];
    if (prev == null) continue;
    if (prev.coverData.isNotEmpty && card.coverData.isEmpty) {
      droppedData++;
    }
    if (prev.cover.isNotEmpty && card.cover.isEmpty) {
      droppedCover++;
    }
  }
  return (droppedData: droppedData, droppedCover: droppedCover);
}

/// Adult verification sources whose cards get shared-cover
/// binding. Jable excluded (device-verified normal).
const verificationPosterBoundSources = {
  'supjav',
  'getav',
  '5lxtv',
  'javrate',
  'huaduys',
  'xo',
};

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
    // Every language prefix the catalog harvests (zh/en/ja) and a
    // trailing slash must land on the Go provider's canonical
    // identity (video/<slug> or <id>.html); keeping en/ja produced
    // episode identities detail/playback rejected as invalid.
    path = path.replaceFirst(RegExp(r'^(zh|en|ja)/'), '');
    path = path.replaceFirst(RegExp(r'/+$'), '');
  } else if (config.sourceId == 'huaduys') {
    // MacCMS detail/play addresses carry the work id as the
    // numeric segment; saving the whole path rebuilt through
    // the old /video/{id} template into a nonexistent address,
    // so huaduys favorites/history could never replay.
    final mac = RegExp(
      r'/(?:vod/detail/id/|vod/play/id/|voddetail/?|vodplay/)(\d+)',
    ).firstMatch('/$path');
    if (mac != null) return mac.group(1)!;
  } else if (config.sourceId == 'huangguo-video') {
    // Native identity is series/<code> or video/<code> with
    // no trailing slash (huangguoVideoSourceID); keeping the
    // catalog href's slash split favorites/history from
    // native-catalog records of the same work.
    final work = RegExp(r'^(series|video)/([^/]+)/?$').firstMatch(path);
    if (work != null) return '${work.group(1)}/${work.group(2)}';
  } else if (config.sourceId == 'gimyai') {
    // Works are /detail/{numeric id}.html and the native
    // provider's identity is that bare id (gimyai:256503), so
    // a WebView-catalog card must carry the same id: favorites
    // /history merge with native-catalog records, and the
    // detail page (native, or WebView-parsed on a 403) opens
    // the same work instead of a detail/….html pseudo-id.
    final detail = RegExp(r'^detail/(\d+)\.html$').firstMatch(path);
    if (detail != null) return detail.group(1)!;
    final play = RegExp(r'^play/(\d+)-\d+-\d+\.html$').firstMatch(path);
    if (play != null) return play.group(1)!;
  }
  return path;
}

/// Episode count a card status remark names, mirroring the
/// native gimyai parser (provider_gimyai.go): 更新至第24集 /
/// 更新至25集 / 全2期 / 35集全 / 第10集完結 / 更新至25 / 1集 /
/// 更新至泄漏版06集. 已完結 / HD / 番外集全 and date remarks
/// （更新至20261127期） carry no count and return 0 — every
/// pattern anchors the whole remark or demands a unit right
/// after at most 4 digits, so a date never matches its tail.
int verificationRemarkEpisodeCount(String remark) {
  final text = remark.trim();
  for (final pattern in [
    RegExp(
      r'(?:更新至|更新到|更新|全|共)\s*(?:泄漏版|抢先版|搶先版)?\s*第?\s*([0-9]{1,4})\s*[集話话回期]',
    ),
    RegExp(r'([0-9]{1,4})\s*[集期]全'),
    RegExp(r'第\s*([0-9]{1,4})\s*[集期]完結'),
    RegExp(r'^(?:更新至|更新到)\s*第?\s*([0-9]{1,4})$'),
    RegExp(r'^([0-9]{1,4})[集期]$'),
  ]) {
    final match = pattern.firstMatch(text);
    if (match != null) return int.tryParse(match.group(1)!) ?? 0;
  }
  return 0;
}

Drama verificationCardDrama(
  HumanVerificationConfig config,
  VerificationCard card,
) {
  final sourceId = verificationCardSourceId(config, card.url);
  // A grouped work (5lxtv) counts its folded episodes; a
  // status remark （更新至25集） counts its own number. gimyai
  // cards previously carried neither — the extraction never
  // harvested .poster__status — so every work fell back to a
  // fake 共1集 while its detail page showed the real count
  // (Chen iOS 2026-12-23). A gimyai remark with no count
  // （已完結 / HD) badges that text with episodes unknown (0),
  // never a fabricated 1. Other sources keep the single-work
  // default their cards are built on.
  final remarkCount = verificationRemarkEpisodeCount(card.duration);
  // Folded episodes and a remark count are independent
  // evidences (5lxtv: two folded cards under a 共3集 series
  // badge); the larger is the work's count, never the smaller
  // folded subset. ppnix joins gimyai in never fabricating
  // 共1集: its poster fraction denominator rides duration as
  // 共N集 (extraction below), and a card with no count badges
  // nothing with episodes unknown (0) — the old default made
  // every ppnix 電視劇 read 共1集 outside (Chen 2026-12-24).
  final folded = card.episodes.length > 1 ? card.episodes.length : 0;
  final known = folded > remarkCount ? folded : remarkCount;
  final episodes = known > 0
      ? known
      : (config.sourceId == 'gimyai' ||
            config.sourceId == 'ppnix' ||
            // 黃果影片 series cards badge 更新至N集 (harvested
            // into duration); a card without a count must not
            // fabricate 共1集 either.
            config.sourceId == 'huangguo-video')
      ? 0
      : 1;
  return Drama(
    id: '${config.sourceId}:$sourceId',
    source: config.sourceId,
    sourceId: sourceId,
    title: card.title,
    cover: card.cover,
    coverCandidates: card.coverCandidates,
    coverData: card.coverData,
    episodes: episodes,
    category: config.name,
    // A grouped work card badges its episode count, not one
    // episode's runtime; a remark naming more episodes than
    // were folded badges its own text （共3集 / 更新至25集）.
    badge: folded > 1 && folded >= remarkCount ? '共$folded集' : card.duration,
  );
}

/// Catalog card with its badge upgraded to a detail-adopted
/// core episode count (ppnix/5lxtv): returning from a detail
/// page that adopted N bound episodes, the grid card must not
/// keep reading 共1集 / no badge. Only an upgrade applies — a
/// bound subset smaller than the card's own known count
/// （共30集 denominator, folded episodes) never downgrades the
/// badge, and a single adopted episode never overwrites a
/// runtime/remark badge.
VerificationCard verificationCardWithEpisodeBadge(
  VerificationCard card,
  int adoptedEpisodes,
) {
  final folded = card.episodes.length > 1 ? card.episodes.length : 0;
  final remarkCount = verificationRemarkEpisodeCount(card.duration);
  final known = folded > remarkCount ? folded : remarkCount;
  if (adoptedEpisodes < 2 || adoptedEpisodes <= known) return card;
  return VerificationCard(
    card.title,
    card.url,
    card.cover,
    duration: '共$adoptedEpisodes集',
    coverCandidates: card.coverCandidates,
    episodes: card.episodes,
    coverData: card.coverData,
    coverDataSrc: card.coverDataSrc,
  );
}

/// huaduys aggregate listing for a main category. The site's
/// category page `/vodtype/<slug>.html` is a section page (the
/// latest 40 works of EACH subcategory, no pager — verified
/// live 2026-12-22: 動漫 120 cards = 3 subcategories × 40),
/// while the full aggregated catalog is the same slug's
/// `/vodshow/<slug>-----------.html` listing (40/page, pager
/// 動漫 62 pages = 中字裡番 33 + 3D動漫 23 + AI短劇 6; 中文字幕
/// 506, 國產 164, 歐美 39, 無字幕 31). Paging from the section
/// page as if it were aggregate page 1 made 載入更多 re-walk
/// works already shown （動漫 aggregate pages 2 added 0 new,
/// page 3 only 9), so the count barely grew and read as
/// 作品很多但沒顯示完全 (Chen #2979). Every huaduys category
/// therefore loads its vodshow aggregate from page 1;
/// subcategory/letter vodshow addresses pass through unchanged.
String verificationHuaduysListingUrl(String url) {
  final uri = Uri.tryParse(url.trim());
  if (uri == null ||
      !RegExp(
        r'(^|\.)huaduys\.(org|vip|com)$',
      ).hasMatch(uri.host.toLowerCase())) {
    return url;
  }
  final vodType = RegExp(r'^/vodtype/([^/-]+)\.html$').firstMatch(uri.path);
  if (vodType == null) return url;
  return uri
      .replace(path: '/vodshow/${vodType.group(1)}-----------.html')
      .toString();
}

/// huaduys vodshow listings carry 40 works per page (verified
/// live 2026-12-22 across all five main categories and their
/// subcategories; only a category's last page is short).
const verificationHuaduysPageSize = 40;

/// A huaduys listing page that answered short: materially
/// fewer than a full page while the site gives no evidence
/// this is the last page. The site frequently truncates
/// responses mid-page (verified live 2026-12-22: aggregate
/// pages answering 27/33/35 of 40 works with the pager cut
/// off entirely), and accepting such a page as complete
/// advances pagination past works that were never shown.
/// A genuine last page carries its pager ([pagerExhausted])
/// and is accepted however short; a letter-filtered listing
/// with no next link may genuinely hold one short page, so
/// only aggregate listings (every filter field empty — all
/// five mains and eleven subcategories run 6–506 pages) are
/// judged short on missing pager evidence alone. A short
/// page is a failed response to retry/補齊， never a finished
/// catalog and never a replacement for a fuller one.
bool verificationHuaduysShortPage({
  required String url,
  required int itemCount,
  required String nextUrl,
  required bool pagerExhausted,
}) {
  if (itemCount <= 0 || itemCount >= verificationHuaduysPageSize - 2) {
    return false;
  }
  if (pagerExhausted) return false;
  if (nextUrl.isNotEmpty) return true;
  final uri = Uri.tryParse(url.trim());
  if (uri == null ||
      !RegExp(
        r'(^|\.)huaduys\.(org|vip|com)$',
      ).hasMatch(uri.host.toLowerCase())) {
    return false;
  }
  final vodShow = RegExp(r'^/vodshow/([^/]+)\.html$').firstMatch(uri.path);
  if (vodShow == null) return false;
  final fields = vodShow.group(1)!.split('-');
  // Aggregate: slug plus empty filter fields (page field 9
  // may name the page); any letter/sort/filter value makes
  // this a filtered listing that may truly be one short page.
  for (var i = 1; i < fields.length; i++) {
    if (i != 8 && fields[i].isNotEmpty) return false;
  }
  return true;
}

/// Deepest page 載入更多 may fetch. huaduys 中文字幕 alone runs
/// 506 pages (verified live 2026-12-22), so the generic 200
/// cap silently truncated it; its end is proven by the site's
/// pager / exhausted candidates, not by an arbitrary cap.
/// GetAV 有碼 / 5lxtv categories likewise run far past 200
/// pages (Chen #2993: 有碼數量不完整）, so they share the
/// pager-proven end instead of the arbitrary cap. Other
/// sources keep their existing cap.
int verificationCatalogPageCap(HumanVerificationConfig config) =>
    const {'huaduys', 'getav', '5lxtv'}.contains(config.sourceId) ? 9999 : 200;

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
  // gimyai explore/find listings page inside the dash fields
  // (/explore/{type}-{area}-{by}------{page}---{year}.html,
  // page is field 9 of 12; /find/-{kw}---------{page}---.html,
  // page is field 11 of 14 — native provider evidence). A
  // derived ?page=N is ignored and re-serves page 1.
  final gimyai = RegExp(
    r'^/(explore|find)/([^/]+)\.html$',
  ).firstMatch(uri.path);
  if (gimyai != null && uri.host.toLowerCase().endsWith('gimyai.tw')) {
    final fields = gimyai.group(2)!.split('-');
    final pageField = gimyai.group(1) == 'explore' ? 8 : 10;
    while (fields.length <= pageField) {
      fields.add('');
    }
    fields[pageField] = nextPage > 1 ? '$nextPage' : '';
    // Search submitted via the site form (?wd=) pages in the
    // field spelling: move the keyword into its dash field
    // and drop the query, or ?wd= would re-serve page 1.
    if (gimyai.group(1) == 'find') {
      while (fields.length < 14) {
        fields.add('');
      }
      final wd = (uri.queryParameters['wd'] ?? '').trim();
      if (fields[1].isEmpty && wd.isNotEmpty) {
        fields[1] = Uri.encodeComponent(wd).replaceAll('-', '%2D');
      }
      // Uri.replace cannot drop a query outright (an empty
      // one leaves a trailing '?'), so strip it textually.
      final paged = uri
          .replace(path: '/find/${fields.join('-')}.html', query: '')
          .toString();
      return paged.endsWith('?')
          ? paged.substring(0, paged.length - 1)
          : paged;
    }
    return uri
        .replace(path: '/${gimyai.group(1)}/${fields.join('-')}.html')
        .toString();
  }
  // MacCMS listings page inside the path (huaduys
  // /index.php/vod/type/id/<id>.html -> …/id/<id>/page/<n>.html;
  // old-style vodtype/<id>.html -> vodtype/<id>-<n>.html). A
  // derived ?page=N on those shapes is ignored by the site and
  // re-serves page 1, which read as a finished catalog.
  // feifeicms/stui listings (huaduys, verified live
  // 2026-12-22): /vodshow/<slug>--------<page>---.html pages
  // in dash field 9; the category page `/vodtype/<slug>.html`
  // itself carries no pager, its full listing is the same
  // slug's vodshow address. A derived ?page=N re-serves page
  // 1, which read as a finished/vanishing category.
  final vodShow = RegExp(r'^/vodshow/([^/]+)\.html$').firstMatch(uri.path);
  if (vodShow != null) {
    // Preserve every other dash field (letter/sort/filter):
    // rebuilding from the slug alone paged a letter-filtered
    // listing into the unfiltered aggregate, appending
    // another listing's works and losing the filtered ones
    // (Chen #2979 count audit). Only field 9 (the page) moves.
    final fields = vodShow.group(1)!.split('-');
    while (fields.length < 12) {
      fields.add('');
    }
    fields[8] = '$nextPage';
    return uri.replace(path: '/vodshow/${fields.join('-')}.html').toString();
  }
  final vodTypeSlug = RegExp(r'^/vodtype/([^/-]+)\.html$').firstMatch(uri.path);
  if (vodTypeSlug != null) {
    return uri
        .replace(
          path: '/vodshow/${vodTypeSlug.group(1)}--------$nextPage---.html',
        )
        .toString();
  }
  final macType = RegExp(
    r'^(.*/vod/type/id/\d+)(?:/page/\d+)?\.html$',
  ).firstMatch(uri.path);
  if (macType != null) {
    return uri
        .replace(path: '${macType.group(1)}/page/$nextPage.html')
        .toString();
  }
  // ppnix listings page inside the filter address
  // (/tw/movie/{類型}-{國家}-{年代}-{page}-{sort}.html, page
  // 0-based — verified live 2026-12-21); a derived ?page=N is
  // ignored by the site and re-serves page 1, which would end a
  // filtered catalog at its first page. The listing's own
  // 下一頁 link still wins in the caller.
  final ppnixListing = RegExp(
    r'^(/tw/(?:movie|tv)/[^-]*-[^-]*-[^-]*-)[^-]*(-[^-]*\.html)$',
  ).firstMatch(Uri.decodeFull(uri.path));
  // ppnix search pages in its own dash fields too
  // (/tw/search/{keyword}-{page}-{sort}.html, page empty on
  // page 1, then 0-based like the filter listings).
  final ppnixSearch = RegExp(
    r'^(/tw/search/[^-]*-)[^-]*(-[^-]*\.html)$',
  ).firstMatch(uri.path);
  if (ppnixSearch != null &&
      uri.host.toLowerCase().endsWith('ppnix.com')) {
    return uri
        .replace(
          path:
              '${ppnixSearch.group(1)}${nextPage - 1}'
              '${ppnixSearch.group(2)}',
        )
        .toString();
  }
  if (ppnixListing != null) {
    return uri
        .replace(
          path:
              '${ppnixListing.group(1)}${nextPage - 1}'
              '${ppnixListing.group(2)}',
        )
        .toString();
  }
  final macOldType = RegExp(
    r'^(.*/vodtype/\d+)(?:-\d+)?\.html$',
  ).firstMatch(uri.path);
  if (macOldType != null) {
    return uri
        .replace(path: '${macOldType.group(1)}-$nextPage.html')
        .toString();
  }
  // MacCMS filter listings (huaduys 按類型/按字母 show pages)
  // page inside the path like type listings:
  // /vod/show/id/<n>/letter/<A>.html ->
  // /vod/show/id/<n>/letter/<A>/page/<n>.html. The listing's own
  // next link still wins over this derivation in the caller.
  if (uri.path.toLowerCase().contains('/vod/show/')) {
    final showPage = RegExp(
      r'^(.*?)(?:/page/\d+)?\.html$',
    ).firstMatch(uri.path);
    if (showPage != null) {
      return uri
          .replace(path: '${showPage.group(1)}/page/$nextPage.html')
          .toString();
    }
  }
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
  if (config.sourceId == 'jable' || config.sourceId == 'xo') {
    // xo category listings (/categories/<slug>/) and its landing
    // listing page by trailing path segment like Jable; the
    // derived ?page=N was ignored and re-served page 1, so every
    // xo category stopped at its first page (Chen 2026-12-21).
    // The listing's own pagination links (harvested by the
    // extraction script) still win over this derivation, so a
    // site that pages by query is followed verbatim.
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

/// ppnix filter listing path: /tw/{movie|tv}/{類型}-{國家}-{年代}-
/// {page}-{sort}.html with a 0-based page field (empty on the
/// filter-panel links). Detail paths (/tw/movie/9497.html) carry
/// no dashes and never match.
final _ppnixListingPath = RegExp(
  r'^(/tw/(?:movie|tv)/[^-]*-[^-]*-[^-]*-)(\d*)(-[^-]*\.html)$',
);

Match? _ppnixListingMatch(Uri uri) {
  if (!uri.host.toLowerCase().endsWith('ppnix.com')) return null;
  return _ppnixListingPath.firstMatch(Uri.decodeFull(uri.path));
}

/// ppnix search listing: /tw/search/{keyword}-{page}-{sort}.html
/// (page empty on page 1, then 0-based like the filter
/// listings). Matched on the raw encoded path: decoding first
/// would turn a keyword's %2D back into a field separator.
final _ppnixSearchPath = RegExp(r'^(/tw/search/[^-]*-)(\d*)(-[^-]*\.html)$');

Match? _ppnixSearchMatch(Uri uri) {
  if (!uri.host.toLowerCase().endsWith('ppnix.com')) return null;
  return _ppnixSearchPath.firstMatch(uri.path);
}

/// Page number a listing address names, in whichever shape the site
/// uses (?page=N, ?from=N, or a trailing /N/ path segment). Null
/// when the address is a first page with no marker.
int? verificationListingPageNumber(String url) {
  final uri = Uri.tryParse(url);
  if (uri == null) return null;
  // ppnix pages inside the filter address, 0-based: ---0-.html is
  // page 1, ---1-.html page 2. Without this the page read as
  // unmarked, the strict target check rejected every page past
  // the first, and 載入更多 exhausted as if the catalog had ended
  // (Chen 2026-12-21: 作品數量不完整）.
  final ppnix = _ppnixListingMatch(uri);
  if (ppnix != null) {
    final field = ppnix.group(2) ?? '';
    return field.isEmpty ? null : int.parse(field) + 1;
  }
  final ppnixSearch = _ppnixSearchMatch(uri);
  if (ppnixSearch != null) {
    final field = ppnixSearch.group(2) ?? '';
    return field.isEmpty ? null : int.parse(field) + 1;
  }
  // gimyai explore/find page field (see verificationNextPageUrl).
  final gimyai = RegExp(
    r'^/(explore|find)/([^/]+)\.html$',
  ).firstMatch(uri.path);
  if (gimyai != null && uri.host.toLowerCase().endsWith('gimyai.tw')) {
    final fields = gimyai.group(2)!.split('-');
    final pageField = gimyai.group(1) == 'explore' ? 8 : 10;
    if (fields.length > pageField) {
      return int.tryParse(fields[pageField]);
    }
    return null;
  }
  // feifeicms vodshow dash field 9 is the page
  // (/vodshow/<slug>--------<page>---.html); empty = page 1.
  final vodShowPage = RegExp(r'^/vodshow/[^/]+\.html$').firstMatch(uri.path);
  if (vodShowPage != null) {
    final fields = uri.path
        .substring('/vodshow/'.length)
        .replaceAll(RegExp(r'\.html$'), '')
        .split('-');
    if (fields.length > 8) return int.tryParse(fields[8]);
    return null;
  }
  for (final key in const ['page', 'from', 'p', 'pg']) {
    final value = int.tryParse(uri.queryParameters[key] ?? '');
    if (value != null) return value;
  }
  final segments = uri.pathSegments.where((e) => e.isNotEmpty).toList();
  if (segments.isEmpty) return null;
  // MacCMS: …/page/<n>.html names the page; …/type/id/<n>.html
  // names the category, not a page, and must not read as one
  // (a type-5 listing is page 1, not page 5).
  if (segments.length >= 2 && segments[segments.length - 2] == 'page') {
    return int.tryParse(segments.last.replaceAll(RegExp(r'\.html?$'), ''));
  }
  if (segments.length >= 2 && segments[segments.length - 2] == 'id') {
    return null;
  }
  // Old-style MacCMS vodtype/<id>-<n>.html.
  final oldType = RegExp(r'^\d+-(\d+)\.html?$').firstMatch(segments.last);
  if (oldType != null &&
      segments.length >= 2 &&
      segments[segments.length - 2].toLowerCase().contains('type')) {
    return int.tryParse(oldType.group(1)!);
  }
  final pageSegment = RegExp(
    r'^page[-_]?(\d+)(?:\.html?)?$',
  ).firstMatch(segments.last.toLowerCase());
  if (pageSegment != null) return int.tryParse(pageSegment.group(1)!);
  return int.tryParse(segments.last);
}

/// Identity of a listing independent of its page marker: host
/// (www-insensitive), path with the page shape stripped
/// (?page=N, /page/N(.html), trailing /N/, MacCMS
/// vodtype/id-n.html, page-N), plus the search term when the
/// listing is a search. Two addresses of the same category/search
/// at different pages share a key; a different category, a detail
/// page, or the site home do not. This is what lets pagination
/// accept a next page whose address shape was derived (or
/// canonicalized by the site) instead of demanding the exact
/// guessed URL, while never appending another listing's cards.
String verificationListingKey(String url) {
  final uri = Uri.tryParse(url.trim());
  if (uri == null || uri.host.isEmpty) return '';
  var host = uri.host.toLowerCase();
  if (host.startsWith('www.')) host = host.substring(4);
  // xo (KVS): a name search rides as /search?q=<term> in the
  // seed/panel provisional address but the site canonicalizes
  // it to /search/<term>/ (page as a trailing /<n>/). The two
  // spellings are one listing; keying them apart made the
  // target check reject the served search page, so a group
  // tap loading its first subcategory read as 讀不到作品
  // (Chen 2026-12-23). A different term stays a different
  // listing, and the page check in the caller still separates
  // page 1 from a stale page.
  if (host == 'xojav.tv' || host.endsWith('.xojav.tv')) {
    final segments = uri.pathSegments.where((e) => e.isNotEmpty).toList();
    if (segments.isNotEmpty && segments.first.toLowerCase() == 'search') {
      var term =
          uri.queryParameters['q'] ??
          uri.queryParameters['query'] ??
          uri.queryParameters['keyword'] ??
          '';
      if (term.isEmpty && segments.length >= 2) {
        term = segments[1];
        try {
          term = Uri.decodeComponent(term);
        } catch (_) {}
      }
      if (term.isNotEmpty) return '$host/search?q=$term';
    }
  }
  // ppnix: the page field rides inside the filter address, so
  // ---0-.html and ---1-.html are one listing at two pages, while
  // a different 類型/國家/年代/排序 stays a different listing.
  // The generic key kept the page field, so the site's own next
  // link and numbered pager were rejected as another listing and
  // pagination never armed (Chen 2026-12-21).
  final ppnix = _ppnixListingMatch(uri);
  if (ppnix != null) {
    return '$host${ppnix.group(1)}${ppnix.group(3)}';
  }
  // ppnix search: keyword + sort are listing identity, the
  // page field is not. The keyword compares decoded — the
  // site may canonicalize percent-encoding between the
  // address asked for and the one served.
  final ppnixSearch = _ppnixSearchMatch(uri);
  if (ppnixSearch != null) {
    var prefix = ppnixSearch.group(1)!;
    try {
      prefix = Uri.decodeComponent(prefix);
    } catch (_) {}
    return '$host$prefix${ppnixSearch.group(3)}';
  }
  // gimyai explore/find: the page field rides inside the dash
  // fields; every other field (type/area/sort/year/keyword) is
  // listing identity.
  final gimyai = RegExp(
    r'^/(explore|find)/([^/]+)\.html$',
  ).firstMatch(uri.path);
  if (gimyai != null && host.endsWith('gimyai.tw')) {
    final fields = gimyai.group(2)!.split('-');
    final pageField = gimyai.group(1) == 'explore' ? 8 : 10;
    if (fields.length > pageField) fields[pageField] = '';
    // Keyword/area fields compare decoded: the site may
    // canonicalize percent-encoding (case, raw UTF-8) between
    // the address we asked for and the one it serves, and an
    // encoding-only difference must not read as another
    // listing (search target check, Chen iOS 2026-12-23).
    for (var i = 0; i < fields.length; i++) {
      try {
        fields[i] = Uri.decodeComponent(fields[i]);
      } catch (_) {
        // Keep the raw field; it still compares consistently.
      }
    }
    // Search has two spellings of one listing: the site form
    // /find/-------------.html?wd={keyword} and the actor-link
    // /find/-{keyword}------------.html. Whichever the site
    // canonicalizes to, the keyword field carries identity;
    // keying them apart made the target check reject the
    // served search page (Chen 2026-12-23).
    if (gimyai.group(1) == 'find') {
      while (fields.length < 14) {
        fields.add('');
      }
      final wd = (uri.queryParameters['wd'] ?? '').trim();
      if (fields[1].isEmpty && wd.isNotEmpty) fields[1] = wd;
    }
    return '$host/${gimyai.group(1)}/${fields.join('-')}';
  }
  // feifeicms vodshow: page rides in dash field 9; every other
  // field (slug, letter, sort) is listing identity, and the
  // vodtype category page is the same listing as its vodshow
  // address so pagination from the category page is accepted.
  final vodShowKey = RegExp(
    r'^/(?:vodshow|vodtype)/([^/]+)\.html$',
  ).firstMatch(uri.path);
  if (vodShowKey != null && host.contains('huaduys.')) {
    final fields = vodShowKey.group(1)!.split('-');
    while (fields.length < 12) {
      fields.add('');
    }
    fields[8] = '';
    return '$host/vodshow/${fields.join('-')}';
  }
  var segments = uri.pathSegments.where((e) => e.isNotEmpty).toList();
  String stem(String value) =>
      value.replaceAll(RegExp(r'\.html?$', caseSensitive: false), '');
  if (segments.length >= 2 &&
      segments[segments.length - 2].toLowerCase() == 'page' &&
      int.tryParse(stem(segments.last)) != null) {
    segments = segments.sublist(0, segments.length - 2);
  } else if (segments.isNotEmpty) {
    final last = segments.last;
    final oldType = RegExp(r'^(\d+)-\d+\.html?$').firstMatch(last);
    if (oldType != null &&
        segments.length >= 2 &&
        segments[segments.length - 2].toLowerCase().contains('type')) {
      segments = [
        ...segments.sublist(0, segments.length - 1),
        oldType.group(1)!,
      ];
    } else if (RegExp(
      r'^page[-_]?\d+(?:\.html?)?$',
      caseSensitive: false,
    ).hasMatch(last)) {
      segments = segments.sublist(0, segments.length - 1);
    } else if (int.tryParse(last) != null &&
        !(segments.length >= 2 &&
            segments[segments.length - 2].toLowerCase() == 'id')) {
      segments = segments.sublist(0, segments.length - 1);
    }
  }
  if (segments.isNotEmpty) {
    segments = [
      ...segments.sublist(0, segments.length - 1),
      stem(segments.last),
    ];
  }
  // Distinguishing query identity: GetAV's AI去碼 is
  // /censored?source=uc while 有碼 is /censored — dropping
  // source made the two one listing, so category switches
  // matched the stale DOM and pagination crossed categories
  // (Chen 2026-12-21). Sort/page stay out: they re-order or
  // page the same listing.
  final search = [
    for (final key in [
      'q',
      'query',
      'keyword',
      'search',
      's',
      'source',
      'type',
      'cat',
      'category',
      'genre',
      'area',
      'lang',
      'year',
      'quality',
      'subtitle',
      'filter',
      'wd',
      // 黃果影片 sort/tag selections ARE the listing (the
      // native panel reloads /videos with them): keying them
      // out let 載入更多 page a filtered catalog into the
      // unfiltered one. Scoped to its host; every other
      // source keeps sort out of listing identity.
      if (host == 'huangguo.video' || host.endsWith('.huangguo.video')) ...[
        'sort',
        'order',
        'tag',
        'tags',
      ],
    ])
      if ((uri.queryParameters[key] ?? '').isNotEmpty)
        '$key=${uri.queryParameters[key]}',
  ].join('&');
  return '$host/${segments.join('/')}?$search';
}

bool verificationSameListing(String a, String b) {
  final keyA = verificationListingKey(a);
  return keyA.isNotEmpty && keyA == verificationListingKey(b);
}

/// Ordered next-page addresses to try for 載入更多： the site's own
/// next link first, then the registry-shaped derivation, then the
/// other common shapes (?page=N, /page/N/, trailing /N/, ?p=N,
/// ?from=N). javrate/xo (Chen 2026-12-21: 載入更多沒反應 in every
/// category) page in a shape the single derivation guessed wrong
/// and their pager markup was missed by extraction, so the one
/// derived address re-served page 1, never matched the strict
/// page-number check, and the load timed out with no visible
/// result at the button. Trying each shape and accepting the
/// first that yields genuinely new cards of the same listing
/// (verificationSameListing + verificationNewCardCount) makes
/// the button work whichever shape the site uses; a shape that
/// re-serves page 1 or 404s is definitively exhausted and the
/// next shape is tried. Jable/supjav keep only their verified
/// derivation (plus the site link) — their pagination already
/// works on device and must not change.
List<String> verificationNextPageCandidates(
  HumanVerificationConfig config,
  String baseUrl,
  int nextPage, {
  String siteNext = '',
}) {
  final out = <String>[];
  void add(String url) {
    final value = url.trim();
    if (value.isNotEmpty && !out.contains(value)) out.add(value);
  }

  add(siteNext);
  add(verificationNextPageUrl(config, baseUrl, nextPage));
  // ppnix pages only in its filter-address shape (derived above,
  // 0-based); the generic shapes below would navigate to
  // /tw/movie/---0-/page/2/-style junk and burn the load-more
  // budget before exhausting.
  if (const {'jable', 'supjav', 'ppnix'}.contains(config.sourceId)) {
    return out;
  }
  // huaduys vodshow/vodtype listings page only in the dash
  // field shape derived above (verified live 2026-12-22);
  // the generic shapes below re-serve page 1 or redirect, and
  // walking them after a truncated response burned the
  // load-more budget before the retry state could show.
  if (config.sourceId == 'huaduys' &&
      RegExp(
        r'^/(vodshow|vodtype)/',
      ).hasMatch(Uri.tryParse(baseUrl)?.path ?? '')) {
    return out;
  }
  final uri = Uri.tryParse(baseUrl);
  if (uri == null) return out;
  // Strip any existing page marker so alternatives build on the
  // listing itself, not on page N-1's address.
  final key = verificationListingKey(baseUrl);
  final keyPath = key.isEmpty
      ? uri.path
      : '/${key.substring(key.indexOf('/') + 1).split('?').first}';
  final baseSegments = keyPath.split('/').where((e) => e.isNotEmpty).toList();
  final query = Map<String, String>.from(uri.queryParameters)
    ..removeWhere((k, _) => const {'page', 'p', 'pg', 'from'}.contains(k));
  String withQuery(Map<String, String> extra) => uri
      .replace(
        pathSegments: baseSegments,
        queryParameters: {...query, ...extra},
      )
      .toString();
  add(
    uri
        .replace(
          pathSegments: [...baseSegments, 'page', '$nextPage', ''],
          queryParameters: query.isEmpty ? null : query,
        )
        .toString(),
  );
  add(
    uri
        .replace(
          pathSegments: [...baseSegments, '$nextPage', ''],
          queryParameters: query.isEmpty ? null : query,
        )
        .toString(),
  );
  add(withQuery({'page': '$nextPage'}));
  add(withQuery({'p': '$nextPage'}));
  add(withQuery({'from': '$nextPage'}));
  return out;
}

/// How many of [items] are not already shown: the ground truth
/// for "this really is a next page". A re-served page 1 (wrong
/// derived shape) adds 0 and must not read as a finished catalog
/// until every candidate shape is exhausted; a page with new
/// cards appends even when its address carries no page marker
/// the parser recognizes (cursor pagination).
int verificationNewCardCount(
  Iterable<VerificationCard> existing,
  Iterable<VerificationCard> items,
) {
  // Grouped 5lxtv works: identity is every episode address, or
  // a next page carrying only new episodes of a shown work
  // (its card address already seen) reads as a duplicate page
  // and pagination stops before those episodes ever merge.
  Iterable<String> keysOf(VerificationCard card) => card.episodes.length > 1
      ? card.episodes.map((e) => verificationCardKey(e.url))
      : [verificationCardKey(card.url)];
  final seen = {for (final card in existing) ...keysOf(card)};
  var added = 0;
  for (final card in items) {
    for (final key in keysOf(card)) {
      if (seen.add(key)) added++;
    }
  }
  return added;
}

/// Whether a sparse first extraction (<3 cards) should keep
/// polling instead of settling/restoring. Generic verification
/// sources wait while a fuller catalog is on screen (or while
/// the first catalog settles); a genuinely tiny first catalog
/// still enters. xo's category/search grid can swap in late
/// (async block), so an EMPTY xo extraction waits as long as a
/// sparse non-empty one — restoring at attempt 8 read a slow
/// first-subcategory listing as 此分類讀不到作品 (Chen
/// 2026-12-23, all eight groups). Jable/supjav are not in the
/// sparse set and keep their verified timing exactly.
bool verificationSparseCatalogWait({
  required String sourceId,
  required int itemCount,
  required int previousCount,
  required int attempt,
}) {
  if (itemCount >= 3) return false;
  if (!const {
    'huaduys',
    'getav',
    'javrate',
    'gimyai',
    'xo',
  }.contains(sourceId)) {
    return false;
  }
  if (previousCount < 3 && attempt >= 8) return false;
  final limit = (sourceId == 'xo' || itemCount > 0) ? 16 : 8;
  return attempt < limit;
}

/// Whether a listing page plausibly has a next page: the site's
/// own next/pagination link always decides; without one, a full
/// page keeps pagination alive. xo/javrate listings can carry
/// only a handful of readable cards per page (posterless rows
/// filtered, small category grids), so ANY card-count threshold
/// ends their catalogs early whenever the next link is missed —
/// xo showed 已經看到這裡的全部劇集 with a plainly incomplete
/// count (Chen #2972). For those two, a non-empty page always
/// offers 載入更多； the end is proven only by the site's own
/// pager showing no page past the current one
/// (verificationPagerExhausted) or by a load-more attempt
/// exhausting every candidate shape. A short complete catalog
/// costs at most one extra load. Other sources keep their
/// thresholds (Jable/supjav device-verified, untouched).
bool verificationHasMore(
  HumanVerificationConfig config,
  int itemCount,
  String nextUrl,
) {
  if (nextUrl.isNotEmpty) return true;
  // huaduys joins xo/javrate: its responses truncate mid-page
  // with the pager cut off (verified live 2026-12-22), so a
  // sparse page with no harvested next link is a short
  // response, not a finished catalog — a card-count threshold
  // ended 動漫 early whenever that happened (Chen #2979).
  // Only the site's pager showing no further page
  // (verificationPagerExhausted, checked by the caller) or an
  // exhausted load-more attempt proves the end.
  // GetAV/5lxtv join them (Chen #2993 有碼數量不完整）: their
  // pager may render as buttons with no harvestable next
  // href, and a page under the 20-card threshold then ended
  // the catalog with 載入更多 never offered. A non-empty page
  // always offers it; the pager/exhausted attempt proves
  // the end, exactly as for xo/javrate/huaduys.
  if (const {
    'xo',
    'javrate',
    'huaduys',
    'getav',
    '5lxtv',
  }.contains(config.sourceId)) {
    return itemCount > 0;
  }
  // 8, not 20: a short first page (small category grid) must not
  // end the catalog before 載入更多 is even offered; exhausting
  // every candidate shape is what proves the end.
  final threshold = config.sourceId == 'ppnix' ? 8 : 20;
  return itemCount >= threshold;
}

/// The site's own pager proves there is no next page: at least
/// two distinct numbered pages of THIS listing were harvested
/// and none advances past [currentPage], and no next-labelled
/// link points elsewhere. A single harvested number proves
/// nothing (a lone self link / footer anchor), so a one-page
/// catalog still ends via an exhausted load-more attempt, never
/// via this guess. This is the only card-count-independent
/// "finished" signal besides exhausting every candidate.
bool verificationPagerExhausted(
  HumanVerificationConfig config,
  List<dynamic> rows,
  int currentPage, {
  String currentUrl = '',
}) {
  final pages = <int>{};
  for (final row in rows) {
    if (row is! Map) continue;
    final url = '${row['url'] ?? ''}'.trim();
    if (url.isEmpty || !verificationIsSourceUrl(config, url)) continue;
    if (currentUrl.isNotEmpty && !verificationSameListing(url, currentUrl)) {
      continue;
    }
    final label = '${row['label'] ?? ''}'.trim();
    if (RegExp(r'下一[頁页]|next|›|»|→', caseSensitive: false).hasMatch(label) &&
        url != currentUrl) {
      return false;
    }
    final page = int.tryParse(label) ?? verificationListingPageNumber(url);
    if (page != null) pages.add(page);
  }
  return pages.length >= 2 && pages.every((page) => page <= currentPage);
}

/// Address shape a next-page candidate uses, for remembering
/// which shape actually paged this listing: the next
/// 載入更多 press tries that shape first instead of re-walking
/// every guessed shape (each wrong shape costs a full page
/// load + settle polls — javrate 載入更多 read as 沒反應，
/// Chen #2972).
String verificationPageShapeOf(String url, int page) {
  final uri = Uri.tryParse(url);
  if (uri == null) return 'other';
  for (final key in const ['page', 'p', 'from', 'pg']) {
    if (uri.queryParameters[key] == '$page') return 'query:$key';
  }
  final segments = uri.pathSegments.where((e) => e.isNotEmpty).toList();
  if (segments.length >= 2 &&
      segments[segments.length - 2].toLowerCase() == 'page' &&
      segments.last.replaceAll(RegExp(r'\.html?$'), '') == '$page') {
    return 'path:page';
  }
  if (segments.isNotEmpty && segments.last == '$page') {
    return 'path:trailing';
  }
  return 'other';
}

/// [candidates] with the remembered winning [preferredShape]
/// first (stable within each group). [keepFirst] pins the
/// site's own next link at the head: it is authoritative even
/// when its shape differs from the remembered derivation.
List<String> verificationOrderPageCandidates(
  List<String> candidates,
  String preferredShape,
  int page, {
  bool keepFirst = false,
}) {
  if (preferredShape.isEmpty || candidates.length < 2) return candidates;
  final head = keepFirst ? candidates.first : null;
  final rest = keepFirst ? candidates.skip(1).toList() : candidates;
  final preferred = [
    for (final url in rest)
      if (verificationPageShapeOf(url, page) == preferredShape) url,
  ];
  if (preferred.isEmpty) return candidates;
  return [
    ?head,
    ...preferred,
    for (final url in rest)
      if (verificationPageShapeOf(url, page) != preferredShape) url,
  ];
}

/// A fetched next page added no new cards (every card already
/// shown after dedup, or the page rendered empty) but the site
/// itself says pagination continues past it: a harvested next
/// link advancing past [targetPage], an opaque cursor next, or
/// the site's own in-page pager/load-more control actually
/// being pressed for this page ([siteMechanismClicked]).
/// That must NOT read as a finished catalog — the caller keeps
/// fetching further pages, bounded, within the same 載入更多
/// press. An advanced address alone proves nothing: xo
/// (Chen 2026-12-21 log) re-served page 1's exact cards at
/// /categories/slug/2, /3, … with no next link harvested,
/// and treating the advanced address as a genuine duplicate
/// page hopped forever （一直跳第幾頁但影片數量沒變） without
/// ever trying the other address shapes or the site's own
/// pager click. That shape is exhausted instead; the next
/// candidate is tried, and only every candidate exhausting
/// (including no in-page control to press — the site offers
/// no next page) ends the catalog.
bool verificationDuplicatePageContinues({
  required int newCount,
  required int? actualPage,
  required int targetPage,
  required String nextUrl,
  int? nextPage,
  bool siteMechanismClicked = false,
  bool candidateNamedTargetPage = false,
}) {
  if (newCount > 0) return false;
  // The candidate address itself named the target page but the
  // site canonicalized back to an unmarked page 1 serving only
  // already-shown cards (xo /categories/<slug>/2 -> slug/):
  // that shape is exhausted, however far the re-served page's
  // pager links. Treating it as a genuine duplicate hopped
  // page 2..5 with the total unchanged (Chen 2026-12-22).
  if (candidateNamedTargetPage && actualPage != targetPage) {
    return false;
  }
  // The page that answered must actually BE the target page:
  // xo re-served page 1 at /categories/<slug>/2../5 with a
  // pager linking past the target, and every hop read as a
  // genuine duplicate page (added=0, total fixed, hasMore
  // stuck true, Chen 2026-12-21 log). A mismatched actual
  // page exhausts this shape so the next candidate (other
  // address shape, in-page control) is tried. An opaque
  // cursor listing (no page number anywhere) still counts.
  if (actualPage != null && actualPage != targetPage) return false;
  if (siteMechanismClicked) {
    // Pressing the site's own control proves continuation
    // only when the listing actually advanced to the target
    // (or pages by opaque cursor); a click that changed
    // neither address nor cards is that mechanism exhausted,
    // not an infinite duplicate hop.
    return actualPage == targetPage || nextPage == null;
  }
  if (nextUrl.isEmpty) return false;
  // A re-served page 1 links to the target itself, not past
  // it; an opaque cursor next (no page number) continues.
  return nextPage == null || nextPage > targetPage;
}

/// Next-page address from the listing's own pagination links
/// (harvested by the extraction script as label+url rows): the
/// smallest numbered page past [currentPage], in whichever
/// address shape the site itself uses. This is what makes xo
/// (and MacCMS huaduys) pagination follow the site instead of a
/// derived guess. Rows that stay off-host, name no page, or do
/// not advance are ignored.
String verificationNextFromPageLinks(
  HumanVerificationConfig config,
  List<dynamic> rows,
  int currentPage, {
  String currentUrl = '',
}) {
  String best = '';
  int? bestPage;
  String cursorNext = '';
  for (final row in rows) {
    if (row is! Map) continue;
    final url = '${row['url'] ?? ''}'.trim();
    if (url.isEmpty || !verificationIsSourceUrl(config, url)) continue;
    // Extraction now harvests numeric/next-labelled anchors site-
    // wide (pager markup varies too much for container selectors
    // alone); only links of THIS listing may page it — a numeric
    // label on another category/detail must never become next.
    if (currentUrl.isNotEmpty && !verificationSameListing(url, currentUrl)) {
      continue;
    }
    final label = '${row['label'] ?? ''}'.trim();
    final page = int.tryParse(label) ?? verificationListingPageNumber(url);
    if (page == null) {
      // Cursor-style next （下一頁 with an opaque query): same
      // listing, different address — follow it verbatim.
      if (cursorNext.isEmpty &&
          currentUrl.isNotEmpty &&
          url != currentUrl &&
          RegExp(r'下一[頁页]|next|›|»|→', caseSensitive: false).hasMatch(label)) {
        cursorNext = url;
      }
      continue;
    }
    // Only the immediate next page: a lone far number is the
    // pager's last-page/total link (xo home harvested a far page
    // as its "next", Chen 2026-12-21 log), never a next page
    // to follow — derived shapes / the in-page pager decide.
    if (page != currentPage + 1) continue;
    if (bestPage == null || page < bestPage) {
      bestPage = page;
      best = url;
    }
  }
  return best.isNotEmpty ? best : cursorNext;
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
  int currentPage, {
  String currentUrl = '',
}) {
  final value = next.trim();
  if (value.isEmpty || !verificationIsSourceUrl(config, value)) return '';
  // A rel=next pointing at another listing/detail is not this
  // catalog's next page.
  if (currentUrl.isNotEmpty && !verificationSameListing(value, currentUrl)) {
    return '';
  }
  final page = verificationListingPageNumber(value);
  // An explicit next link names the immediate next page; a
  // far page number is a last-page/total link misread as
  // next (xo home, Chen 2026-12-21 log).
  if (page != null && page != currentPage + 1) return '';
  return value;
}

/// Sort-menu and external-channel labels that must never become
/// category chips (Chen 2026-12-20: Jable chips showed 新片優先/
/// 熱度優先/Telegram頻道 — the sort links reuse the listing paths
/// with a sort query, so a path-only filter let them in, and the
/// Telegram link is an external channel, not a category).
bool verificationIsNonCategoryLabel(String name) {
  final value = name.trim().toLowerCase();
  return value.contains('telegram') ||
      value.contains('優先') ||
      value.contains('排序') ||
      // Sort-window tabs, never categories (supjav 熱門
      // Day/Week/Month, Chen 2026-12-21: they are 排序與篩選
      // options, verificationSupjavFilterGroups). Exact labels
      // only, so a real category containing these words keeps
      // its chip.
      const {
        'day',
        'week',
        'month',
        'today',
        '本日',
        '今日',
        '今天',
        '本週',
        '本月',
      }.contains(value) ||
      const {
        'english',
        '中文',
        '日本語',
        '简体中文',
        '繁體中文',
        'home',
        '首頁',
        // Index entries and footer/feature links, never video
        // categories (Chen 2026-12-20 GetAV screenshot: 演員/題材/
        // 片商/系列/番號/導演/資料庫/遊戲中心/服務條款/隱私政策
        // became chips; 4K4K is the site's duplicated 4K label,
        // normalized to 4K by verificationSiteCategories).
        '演員',
        '題材',
        '片商',
        '系列',
        '番號',
        '導演',
        '資料庫',
        '遊戲中心',
        '服務條款',
        '隱私政策',
        'dmca',
        '檢舉濫用',
        '女優',
        'av女優',
        '標籤',
        '排行',
        '加入桌面',
        '收藏',
        'a片廠商',
        '分類找片',
        '最多人看',
        '官方電報群',
        '成人直播',
        '標籤找a片',
        '最新a片',
        '中文字幕a片',
        '手指插入',
        // 5lxtv sort tabs (audit C): panel options, never chips.
        '最新上架',
        '最多觀看',
        // huaduys subcategories are 排序與篩選 options, never
        // chips (Chen 2026-12-21), trad + simplified.
        '中字無碼',
        '中字无码',
        '中字有碼',
        '中字有码',
        '步兵無碼',
        '步兵无码',
        '騎兵有碼',
        '骑兵有码',
        '糖心vlog',
        '國產傳媒',
        '国产传媒',
        '國產精品',
        '国产精品',
        '中字裡番',
        '中字里番',
        '3d動漫',
        '3d动漫',
        'ai短劇',
        'ai短剧',
        '歐美中字',
        '欧美中字',
        // xo category-page group headings and retired seed chips
        // (Chen 2026-12-20): groups organize the poster cards,
        // they are not loadable catalogs themselves.
        '按主題',
        '衣著',
        '身材',
        '交合',
        '玩法',
        '劇情',
        '角色',
        '地點',
        '雜項',
        '最受歡迎',
      }.contains(value);
}

/// Whether [url] is a real category address for this source.
/// Jable: strictly /categories/`slug`/ (Chen 2026-12-20: the real
/// category list is https://jable.tv/categories/; /latest-updates/
/// and /hot/ are the fixed listings prepended by the caller, and
/// their sort variants must never be harvested as categories).
/// supjav: strictly its menu shapes /zh/popular and
/// /zh/category/`slug`. Any sort query disqualifies the link.
/// Generic verification sources (2026-12-20 batch: GetAV, 5lxtv,
/// javrate, huaduys, xo): the site's own navigation links, harvested
/// by the extraction script from nav/menu/category containers only,
/// accepted when the path is a short listing shape — never a
/// detail/search/account/tag/page address. Their seed categories
/// are replaced by these extracted names/order/URLs.
bool verificationIsCategoryUrl(HumanVerificationConfig config, String url) {
  if (!verificationIsSourceUrl(config, url)) return false;
  final uri = Uri.parse(url);
  // GetAV category links carry ?sort=latest&page=1 (Chen's
  // AI去碼 link); the sort query is the listing's default
  // order, not a sort-menu entry — refusing it dropped
  // AI去碼 and left categories=4. The label allowlist in
  // verificationSiteCategories keeps sort labels out.
  // 黃果影片 category links may likewise carry the listing's
  // default sort; its branch below decides by category id.
  if (config.sourceId != 'getav' &&
      config.sourceId != 'huangguo-video' &&
      uri.queryParameters.keys.any(
        (key) => key.toLowerCase().contains('sort'),
      )) {
    return false;
  }
  if (config.sourceId == 'gimyai') {
    // Explore listings by type id; genre/find/detail/play
    // shapes are filter/search/work addresses, not chips.
    return RegExp(r'^/explore/\d+(?:-[^/]*)?\.html$').hasMatch(uri.path);
  }
  if (config.sourceId == 'huangguo-video') {
    // Existing 黃果影片 spec (native parseHuangguoVideo-
    // Categories): chips are exactly the site's own
    // /videos?category=<numeric id> links. Sort/order/tag
    // links are 排序與篩選 options, page/search are not
    // categories, and the plain /videos listing is 全部.
    if (uri.path != '/videos' && uri.path != '/videos/') return false;
    final category = uri.queryParameters['category'] ?? '';
    if (int.tryParse(category) == null || int.parse(category) <= 0) {
      return false;
    }
    return uri.queryParameters.keys.every(
      (key) =>
          key == 'category' || key == 'page' || key == 'sort' || key == 'order',
    );
  }
  final path = uri.path.endsWith('/') ? uri.path : '${uri.path}/';
  if (config.sourceId == 'jable') {
    return RegExp(r'^/categories/[^/]+/$').hasMatch(path);
  }
  if (config.sourceId == 'xo') {
    // xo subcategories are tag pages, not categories (Chen
    // 2026-12-23: 婚紗 = /tags/wedding-dress, 紋身 =
    // /tags/tattoo, under no big category); 按主題 entries
    // are /categories/<slug>. Both shapes are loadable
    // listings — the generic blocked-segment rule below
    // refused every /tags/ harvest row, so the panel could
    // never upgrade a seed subcategory to its real slug
    // and picks fell back to name search (wrong works).
    final match = RegExp(r'^/(?:tags|categories|category|genres)/([^/]+)/$')
        .firstMatch(path);
    return match != null && int.tryParse(match.group(1)!) == null;
  }
  if (config.sourceId == 'supjav') {
    // The 熱門 sort windows ride the popular listing as
    // /zh/popular/day… or ?period=week: sort options for the
    // 排序與篩選 panel, never category chips, however the tab
    // was labelled.
    if (uri.queryParameters.keys.any(
      (key) => const {
        'period',
        'day',
        'week',
        'month',
        'window',
      }.contains(key.toLowerCase()),
    )) {
      return false;
    }
    return path == '/zh/popular/' ||
        RegExp(r'^/zh/category/[^/]+/$').hasMatch(path);
  }
  if (config.sourceId == 'getav') {
    // GetAV listings are single-segment /zh-TW/<slug> addresses;
    // index sections （演員/題材/片商/系列/番號/導演/資料庫） and
    // footer/feature pages share that shape, so the label
    // allowlist in verificationSiteCategories decides, and these
    // segments are refused outright however they were labelled.
    const blocked = {
      'videos',
      'actors',
      'actresses',
      'genres',
      'studios',
      'makers',
      'series',
      'directors',
      'database',
      'codes',
      'games',
      'game',
      'terms',
      'privacy',
      'dmca',
      'report',
      'about',
      'contact',
      'login',
      'register',
      'search',
      'tags',
      'tag',
    };
    final segments = uri.pathSegments.where((e) => e.isNotEmpty).toList();
    // /zh-TW/<slug> is the known shape; a nested listing segment
    // (/zh-TW/<slug>/<sub>) or a locale-less /<slug> link must not
    // silently drop a real category (Chen 2026-12-21: AI去碼 chip
    // missing while the other four showed). The label allowlist
    // in verificationSiteCategories is the real gate; detail and
    // index segments stay refused however they were labelled.
    if (segments.isEmpty || segments.length > 3) return false;
    final rest = segments.first.toLowerCase() == 'zh-tw'
        ? segments.sublist(1)
        : segments;
    if (rest.isEmpty || rest.length > 2) return false;
    if (rest.any((e) => blocked.contains(e.toLowerCase()))) return false;
    return int.tryParse(rest.last) == null;
  }
  // MacCMS type listings keep their long shape (huaduys may be one),
  // including query-style index.php?m=vod-type-id-<n>.html.
  if (RegExp(
        r'/(vod/type/id/\d+|vodtype/[^/]+|vodshow/[^/]+)(\.html)?/?$',
      ).hasMatch(uri.path) ||
      RegExp(
        r'^vod-(type|show)-id-\d+',
      ).hasMatch((uri.queryParameters['m'] ?? '').toLowerCase())) {
    return true;
  }
  // MacCMS filter listings (huaduys 按類型/按字母 panel links:
  // /index.php/vod/show/id/<n>/letter/<A>.html and kin) are
  // loadable filtered listings for the 排序與篩選 panel; the
  // per-source label allowlists keep them out of the chip row.
  if (RegExp(r'/vod/show(/|$)').hasMatch(uri.path.toLowerCase())) {
    return true;
  }
  final segments = uri.pathSegments.where((e) => e.isNotEmpty).toList();
  if (segments.isEmpty || segments.length > 3) return false;
  const blocked = {
    'video',
    'videos',
    'watch',
    'detail',
    'play',
    'search',
    'login',
    'register',
    'signup',
    'account',
    'tag',
    'tags',
    'actor',
    'actors',
    'model',
    'models',
    'studio',
    'page',
    'feed',
    'api',
    'wp-admin',
    'wp-login.php',
    'voddetail',
    'vodplay',
  };
  if (segments.any((e) => blocked.contains(e.toLowerCase()))) return false;
  final last = segments.last.toLowerCase();
  // A trailing numeric or detail-file segment is a work/page, not a
  // listing; MacCMS type listings (vodtype/1.html) stay allowed.
  if (int.tryParse(last) != null) return false;
  if (RegExp(r'^\d+\.html?$').hasMatch(last) &&
      !segments.any((e) => e.toLowerCase().contains('type'))) {
    return false;
  }
  // Only type/category-style query keys may ride along.
  const allowedQuery = {'type', 'cat', 'category', 'id', 't'};
  if (uri.queryParameters.keys.any(
    (key) => !allowedQuery.contains(key.toLowerCase()),
  )) {
    return false;
  }
  return true;
}

/// Allowlisted category named by a badge-decorated label: the
/// compact label starts or ends with the category name and the
/// remainder is latin/digit badge text only (NEW/HOT/4K…), never
/// more Chinese — so 無碼破解/國產傳媒 style subcategory labels
/// can never masquerade as their big category.
String? _verificationBadgeLabelMatch(String compact, List<String> allowOrder) {
  String? best;
  for (final entry in allowOrder) {
    String? rest;
    if (compact.startsWith(entry) && compact.length > entry.length) {
      rest = compact.substring(entry.length);
    } else if (compact.endsWith(entry) && compact.length > entry.length) {
      rest = compact.substring(0, compact.length - entry.length);
    }
    if (rest == null) continue;
    if (!RegExp(r'^[A-Za-z0-9+\-·|/()（）]+$').hasMatch(rest)) continue;
    if (best == null || entry.length > best.length) best = entry;
  }
  return best;
}

/// Site categories extracted from the verified page's own category
/// links, in DOM order (the categories page's name/order for
/// Jable), deduplicated by address and by name so a repeated
/// nav/footer entry or a same-catalog alias never becomes two
/// chips. Only strict category addresses survive
/// ([verificationIsCategoryUrl]); sort options, Telegram and
/// external links are excluded however they were harvested.
/// Labels arrive with trailing counts stripped by the extraction
/// script. Fewer than three usable entries means extraction
/// missed the list; the caller keeps the registry seed instead of
/// shrinking the chip row.
List<HumanVerificationCategory> verificationSiteCategories(
  HumanVerificationConfig config,
  List<dynamic> rows,
) {
  final seenUrls = <String>{};
  final seenNames = <String>{};
  final out = <HumanVerificationCategory>[];
  // GetAV: only the site's real video categories may chip, in
  // Chen's 2026-12-21 screenshot order 有碼/無碼/AI去碼/字幕/4K
  // （熱門 deleted; index entries 演員/題材/… are not categories).
  // The duplicated 4K4K label normalizes to 4K. Anything else the
  // nav/footer harvest produced is dropped, however it was shaped.
  const getavOrder = ['有碼', '無碼', 'AI去碼', '字幕', '4K'];
  // 5lxtv (Chen 2026-12-21): exactly the 18 /channels
  // categories; 最新/短劇 chips deleted （短劇's listing is
  // 成人短劇）. Order per Chen 2026-12-23: 無碼中文/無碼破解
  // right after 無碼a片 (before 有碼A片), 歐美AV last, the
  // rest unchanged — harvested rows sort into this order
  // whatever order the site served them in.
  const lxOrder = [
    '無碼a片',
    '無碼中文',
    '無碼破解',
    '有碼A片',
    '偷拍盜攝',
    '中文字幕',
    '素人影片',
    '國產AV',
    'H動漫畫',
    'onlyfans訂閱影音',
    '網紅UP主',
    '黑料吃瓜',
    'FC2外流',
    '綠帽NTR',
    '二次元寫真',
    '美女脫衣',
    '成人短劇',
    '歐美AV',
  ];
  // javrate (Chen 2026-12-20): only the six nav categories.
  const javrateOrder = ['最新更新', '無碼A片', '日本A片', '國產AV', '中文字幕', '無碼破解'];
  // huaduys (Chen 2026-12-20 screenshot): only five categories, in
  // site order; the site labels them in simplified Chinese, the
  // chips display traditional (動漫， never 動畫）.
  const huaduysOrder = ['中文字幕', '無字幕', '國產', '動漫', '歐美'];
  const huaduysAliases = {
    '中文字幕': '中文字幕',
    '无字幕': '無字幕',
    '無字幕': '無字幕',
    '国产': '國產',
    '國產': '國產',
    '动漫': '動漫',
    '動漫': '動漫',
    '欧美': '歐美',
    '歐美': '歐美',
  };
  // ppnix (Chen 2026-12-20): chips are only the main categories
  // 全部/電影/電視劇. 熱門電影 is deleted, and genre/area/year
  // filter links the harvest picked up belong to the 排序與篩選
  // panel (verificationPpnixFilterGroups), never to chips.
  const ppnixOrder = ['全部', '電影', '電視劇'];
  // gimyai (Chen 2026-12-21): only the six site-nav categories;
  // 類型/地區/年份/排序 filter links belong to 排序與篩選.
  const gimyaiOrder = ['電視劇', '短劇', '電影', '動漫', '綜藝', '漫劇'];
  final allowOrder = switch (config.sourceId) {
    'ppnix' => ppnixOrder,
    'getav' => getavOrder,
    '5lxtv' => lxOrder,
    'javrate' => javrateOrder,
    'huaduys' => huaduysOrder,
    'gimyai' => gimyaiOrder,
    _ => const <String>[],
  };
  for (final row in rows) {
    if (row is! Map) continue;
    var name = '${row['name'] ?? ''}'
        .trim()
        .replaceAll(RegExp(r'\s+'), ' ')
        .replaceAll(RegExp(r'[\s(（]*[\d,]+\s*(部影片|部|個|个)?[)）]?\s*$'), '')
        .trim();
    final url = '${row['url'] ?? ''}'.trim();
    if (allowOrder.isNotEmpty) {
      if (name.toUpperCase() == '4K4K') name = '4K';
      if (config.sourceId == 'huaduys') {
        name = huaduysAliases[name] ?? name;
      }
      if (!allowOrder.contains(name)) {
        // Compact/alias forms: the site may render a category
        // with a space ("AI 去碼"), in simplified Chinese
        // (AI去码/有码/无码), or under its long label （中文字幕
        // for GetAV's 字幕). Exact-match failure here dropped
        // the AI去碼 chip while the other four showed
        // (Chen 2026-12-21).
        final compact = name.replaceAll(RegExp(r'\s+'), '');
        const labelAliases = {
          '有码': '有碼',
          '无码': '無碼',
          'AI去码': 'AI去碼',
          'ai去碼': 'AI去碼',
          'ai去码': 'AI去碼',
          '中文字幕': '字幕',
          '4k': '4K',
        };
        const javrateAliases = {
          '最新A片': '最新更新',
          '最新a片': '最新更新',
          '最新發佈': '最新更新',
          '最新发布': '最新更新',
          '最新影片': '最新更新',
          '無碼': '無碼A片',
          '无码A片': '無碼A片',
          '日本': '日本A片',
          '日韓A片': '日本A片',
          '國產': '國產AV',
          '国产AV': '國產AV',
          '中文字幕A片': '中文字幕',
          '無碼破解A片': '無碼破解',
        };
        final aliased = config.sourceId == 'getav'
            ? labelAliases[compact] ?? labelAliases[compact.toLowerCase()]
            : config.sourceId == 'javrate'
            ? javrateAliases[compact] ?? javrateAliases[compact.toLowerCase()]
            : null;
        // AI去碼 still missing on device after the alias/badge
        // round (Chen 2026-12-21): the site label evidently
        // carries more than badge text (專區/區/count forms), or
        // only the slug names it. No other GetAV category
        // contains AI去碼， so a contains match is unambiguous;
        // the slug fallback covers a label the harvest mangled.
        final getavAiDecensored =
            config.sourceId == 'getav' &&
            (compact.toLowerCase().contains('ai去碼') ||
                compact.toLowerCase().contains('ai去码') ||
                (compact.length <= 12 &&
                    RegExp(
                      r'ai[-_ ]?(uncensored|decensored|mosaic)',
                      caseSensitive: false,
                    ).hasMatch(url)));
        if (getavAiDecensored) {
          name = 'AI去碼';
        } else if (aliased != null && allowOrder.contains(aliased)) {
          name = aliased;
        } else if (allowOrder.contains(compact)) {
          name = compact;
        } else if (config.sourceId == 'getav' &&
            _verificationBadgeLabelMatch(compact, allowOrder) != null) {
          // Badge-decorated label ("AI去碼NEW", "HOT無碼"): the
          // allowlisted name plus latin/digit badge text only.
          name = _verificationBadgeLabelMatch(compact, allowOrder)!;
        } else {
          // 5lxtv /channels cards label categories with an
          // English prefix ("Uncensored 無碼a片", verified live
          // 2026-12-21); a harvested label ending in an
          // allowlisted category name is that category. Longest
          // match wins （無碼中文 over 無碼）.
          final suffix = allowOrder
              .where((entry) => name.endsWith(entry))
              .fold<String>('', (a, b) => b.length > a.length ? b : a);
          if (suffix.isEmpty) continue;
          name = suffix;
        }
      }
    }
    if (name.isEmpty || name.length > 24) continue;
    if (name.toLowerCase() == config.name.toLowerCase()) continue;
    if (verificationIsNonCategoryLabel(name)) continue;
    // An allowlisted category label is itself the gate for
    // GetAV/huaduys: their listing addresses may nest under a
    // segment the generic shape check refuses (videos/…,
    // query-style MacCMS), which silently dropped AI去碼 while
    // the other four chips showed (Chen 2026-12-21). Detail
    // shapes stay refused however they were labelled.
    final allowlistedListing =
        allowOrder.contains(name) &&
        (config.sourceId == 'getav' ||
            config.sourceId == 'huaduys' ||
            // gimyai listings are /explore/{type}-….html shapes
            // the generic check refuses; label allowlist gates.
            config.sourceId == 'gimyai') &&
        verificationIsSourceUrl(config, url) &&
        !RegExp(
          r'/(vod/detail/id/\d+|vod/play/id/\d+|voddetail/?\d+|vodplay/\d+|play/)',
        ).hasMatch(Uri.tryParse(url)?.path.toLowerCase() ?? '');
    if (!allowlistedListing && !verificationIsCategoryUrl(config, url)) {
      continue;
    }
    final uri = Uri.parse(url);
    // A file-shaped listing (MacCMS …/vod/type/id/1.html) must
    // keep its exact address: appending '/' built …/1.html/,
    // which the site 404s/redirects home, so every huaduys
    // category loaded then vanished (Chen 2026-12-22) and the
    // MacCMS next-page derivation no longer matched either.
    final path =
        uri.path.endsWith('/') ||
            RegExp(r'\.(html?|php)$', caseSensitive: false).hasMatch(uri.path)
        ? uri.path
        : '${uri.path}/';
    // Preserve the query: query-style listings (MacCMS
    // index.php?m=vod-type-id-…, GetAV ?category=…) are the
    // listing identity; dropping it loaded the homepage/footer
    // instead of the category. Sort queries were already
    // refused by the harvest and the shape check.
    var normalized = Uri(
      scheme: uri.scheme,
      host: uri.host,
      path: path,
      queryParameters: uri.queryParameters.isEmpty ? null : uri.queryParameters,
    ).toString();
    if (config.sourceId == 'huangguo-video') {
      // Chip identity is the category id alone (native spec):
      // a harvested default sort/page riding the link must
      // not make the chip a sorted/paged listing, and the
      // listing path keeps its exact /videos shape.
      normalized = Uri(
        scheme: uri.scheme,
        host: uri.host,
        path: '/videos',
        queryParameters: {'category': uri.queryParameters['category']!},
      ).toString();
    }
    // huaduys chips load the vodshow aggregate, never the
    // vodtype section page (see verificationHuaduysListingUrl).
    if (config.sourceId == 'huaduys') {
      normalized = verificationHuaduysListingUrl(normalized);
    }
    if (!seenUrls.add(normalized) || !seenNames.add(name)) continue;
    out.add(HumanVerificationCategory(name, normalized));
  }
  if (allowOrder.isNotEmpty) {
    // Supplement a category the harvest missed from its
    // registry seed when the seed names a distinct, verified
    // listing (GetAV AI去碼 source=uc, gimyai explore type
    // ids, 5lxtv /channels slugs verified live 2026-12-21,
    // huaduys vodshow aggregates verified live 2026-12-22):
    // shrinking the chip row (categories=4) or duplicating
    // the landing listing under two names are both wrong.
    // javrate seeds all point at the landing listing, so only
    // 最新更新 — whose listing IS the landing page — may
    // supplement; the other five chips are harvest-only
    // evidence and a missing one beats a wrong catalog.
    if (out.length >= 3 && config.sourceId == 'javrate') {
      if (!out.any((c) => c.name == '最新更新')) {
        out.add(config.categories.firstWhere((c) => c.name == '最新更新'));
      }
    }
    if (out.isNotEmpty &&
        const {
          'getav',
          'gimyai',
          '5lxtv',
          'huaduys',
        }.contains(config.sourceId)) {
      final have = out.map((c) => c.name).toSet();
      final urls = out.map((c) => c.url).toSet();
      String norm(String value) =>
          value.endsWith('/') ? value.substring(0, value.length - 1) : value;
      final landing = norm(config.url);
      final seedUrlCounts = <String, int>{};
      for (final seed in config.categories) {
        seedUrlCounts[norm(seed.url)] =
            (seedUrlCounts[norm(seed.url)] ?? 0) + 1;
      }
      for (final seed in config.categories) {
        // A seed pointing at the landing page (GetAV 字幕/4K
        // seeds) or shared with another seed is not evidence
        // for that category: supplementing it loaded the
        // homepage under the category name (Chen 2026-12-21
        // GetAV categories wrong). Missing chip beats wrong
        // catalog; the harvest is the only evidence for those.
        if (have.contains(seed.name) ||
            urls.contains(seed.url) ||
            norm(seed.url) == landing ||
            (seedUrlCounts[norm(seed.url)] ?? 0) > 1) {
          continue;
        }
        out.add(seed);
        urls.add(seed.url);
      }
    }
    out.sort(
      (a, b) =>
          allowOrder.indexOf(a.name).compareTo(allowOrder.indexOf(b.name)),
    );
  }
  if (config.sourceId == 'ppnix' || config.sourceId == 'gimyai') {
    // 全部 is the landing listing even when the nav harvest did
    // not surface it; 電影/電視劇 must both be present to adopt.
    final names = out.map((c) => c.name).toSet();
    if (!names.contains('電影') || !names.contains('電視劇')) {
      return const [];
    }
    if (!names.contains('全部')) {
      out.insert(0, HumanVerificationCategory('全部', config.url));
    }
    return out;
  }
  if (config.sourceId == 'huangguo-video') {
    // 全部 (the /videos listing) plus the site's harvested
    // categories in site order, however many the site has;
    // an empty harvest keeps the 全部 seed instead of
    // shrinking the chip row to nothing.
    if (out.isEmpty) return const [];
    return [HumanVerificationCategory('全部', config.url), ...out];
  }
  return out.length >= 3 ? out : const [];
}

/// gimyai 排序與篩選 groups for one chip, mirroring the native
/// panel (provider_gimyai.go): site order 類型/地區/年份/排序，
/// explore listing /explore/{type}-{area}-{by}------{page}---
/// {year}.html. Picking an option loads that filtered listing;
/// it never becomes a chip.
List<(String, List<HumanVerificationCategory>)> verificationGimyFilterGroups(
  String category,
) {
  const typeIds = {
    '電視劇': '2',
    '短劇': '34',
    '電影': '1',
    '動漫': '4',
    '綜藝': '29',
    '漫劇': '38',
  };
  final context = typeIds.containsKey(category) ? category : '電視劇';
  final typeId = typeIds[context]!;
  String explore({
    String? type,
    String area = '',
    String by = '',
    String year = '',
  }) {
    final segments = List<String>.filled(12, '');
    segments[0] = type ?? typeId;
    segments[1] = area;
    segments[2] = by;
    segments[11] = year;
    return 'https://gimyai.tw/explore/${segments.join('-')}.html';
  }

  HumanVerificationCategory option(String name, String url) =>
      HumanVerificationCategory(name, url);
  const seriesTypes = [
    ('13', '陸劇'),
    ('20', '韓劇'),
    ('16', '美劇'),
    ('15', '日劇'),
    ('14', '台劇'),
    ('21', '港劇'),
    ('34', '短劇'),
    ('38', 'AI短劇'),
    ('31', '海外劇'),
    ('22', '紀錄片'),
  ];
  const movieTypes = [
    ('11', '劇情片'),
    ('6', '動作片'),
    ('9', '科幻片'),
    ('7', '喜劇片'),
    ('10', '恐怖片'),
    ('8', '愛情片'),
    ('12', '戰爭片'),
    ('24', '動畫電影'),
  ];
  final types = switch (context) {
    '電影' => movieTypes,
    '動漫' || '綜藝' => const <(String, String)>[],
    _ => seriesTypes,
  };
  final areas = switch (context) {
    '電影' => const [
      '美國',
      '歐美',
      '韓國',
      '中國大陸',
      '日本',
      '台灣',
      '香港',
      '泰國',
      '英國',
      '新加坡',
      '其他',
    ],
    '動漫' => const ['中國大陸', '日本', '美國', '歐美', '台灣', '香港', '韓國'],
    '綜藝' => const ['韓國', '中國大陸', '日本', '美國', '歐美', '台灣', '香港'],
    _ => const [
      '中國大陸',
      '韓國',
      '日本',
      '台灣',
      '香港',
      '美國',
      '歐美',
      '泰國',
      '英國',
      '法國',
      '新加坡',
      '越南',
      '其他',
    ],
  };
  final now = DateTime.now().year;
  return [
    ('類型', [for (final t in types) option(t.$2, explore(type: t.$1))]),
    (
      '地區',
      [
        for (final area in areas)
          option(area, explore(area: Uri.encodeComponent(area))),
      ],
    ),
    (
      '年份',
      [
        for (var year = now + 1; year >= 2013; year--)
          option('$year', explore(year: '$year')),
      ],
    ),
    (
      '排序',
      [
        option('最近更新', explore(by: 'time')),
        option('最新上架', explore(by: 'time_add')),
        option('本週人氣', explore(by: 'hits_week')),
        option('總人氣', explore(by: 'hits')),
      ],
    ),
  ];
}

/// ppnix 排序與篩選 (Chen 2026-12-21 screenshots): 電影 and
/// 電視劇 each carry the site's own 類型/國家/年代 filter rows
/// (plus its 按時間/人氣/評分排序 links). The site encodes a
/// filtered listing as /tw/{movie|tv}/{類型}-{國家}-{年代}-
/// {page}-{sort}.html with empty segments for 全部 (verified
/// live 2026-12-21: 劇情-美國-2024-0-.html lists 24 works,
/// title 2024美國劇情電影； page is 0-based). Options are parsed
/// from the site's own filter links — never hardcoded values —
/// separately per 電影/電視劇 context, because the two rows
/// differ (movie 類型 starts 劇情/喜劇/動作…, tv starts
/// 劇情/犯罪/愛情…; 國家/年代 sets differ too).
class PpnixFilterOption {
  const PpnixFilterOption(this.label, this.value);
  final String label;
  final String value;
}

/// One ppnix filter selection for a 電影/電視劇 context; an
/// empty field is that group's 全部.
class PpnixFilterSelection {
  const PpnixFilterSelection({
    this.genre = '',
    this.country = '',
    this.year = '',
    this.sort = '',
  });
  final String genre;
  final String country;
  final String year;
  final String sort;

  bool get isEmpty =>
      genre.isEmpty && country.isEmpty && year.isEmpty && sort.isEmpty;

  PpnixFilterSelection copyWith({
    String? genre,
    String? country,
    String? year,
    String? sort,
  }) => PpnixFilterSelection(
    genre: genre ?? this.genre,
    country: country ?? this.country,
    year: year ?? this.year,
    sort: sort ?? this.sort,
  );

  String describe() => [
    if (genre.isNotEmpty) genre,
    if (country.isNotEmpty) country,
    if (year.isNotEmpty) year,
  ].join('・');
}

/// Filtered listing address for [context] ('movie'/'tv') and
/// [selection], page 1 (the site's 0-based page segment).
String ppnixFilterUrl(String context, PpnixFilterSelection selection) {
  final segment =
      '${selection.genre}-${selection.country}-${selection.year}'
      '-0-${selection.sort}.html';
  return Uri(
    scheme: 'https',
    host: 'www.ppnix.com',
    pathSegments: ['tw', context, segment],
  ).toString();
}

final _ppnixFilterPath = RegExp(
  r'^/tw/(movie|tv)/([^-]*)-([^-]*)-([^-]*)-([^-]*)-([^-]*)\.html$',
);

/// Parses one harvested ppnix filter link into its context and
/// group （類型/國家/年代/排序）. A link naming exactly one
/// filter value is that group's option; combined/pagination/
/// 全部 links return null. The display label is the link text,
/// with the site's 動畫 shown as 動漫 (Chen: display 動漫，
/// never 動畫） while the URL value keeps the site's spelling.
({String context, String group, PpnixFilterOption option})?
ppnixParseFilterLink(String name, String url) {
  final uri = Uri.tryParse(url);
  if (uri == null || !uri.host.toLowerCase().endsWith('ppnix.com')) {
    return null;
  }
  final match = _ppnixFilterPath.firstMatch(Uri.decodeFull(uri.path));
  if (match == null) return null;
  final values = [match.group(2)!, match.group(3)!, match.group(4)!];
  final sort = match.group(6)!;
  final filled =
      values.where((v) => v.isNotEmpty).length + (sort.isNotEmpty ? 1 : 0);
  if (filled != 1) return null;
  var label = name.trim();
  const groups = ['類型', '國家', '年代'];
  for (var i = 0; i < 3; i++) {
    if (values[i].isEmpty) continue;
    if (label.isEmpty || label == '全部') label = values[i];
    if (label == '動畫') label = '動漫';
    return (
      context: match.group(1)!,
      group: groups[i],
      option: PpnixFilterOption(label, values[i]),
    );
  }
  // 排序 links: 按時間排序/按人氣排序/按評分排序 → 時間/人氣/評分.
  label = label.replaceAll(RegExp(r'^按|排序$'), '').trim();
  if (label.isEmpty) label = sort;
  return (
    context: match.group(1)!,
    group: '排序',
    option: PpnixFilterOption(label, sort),
  );
}

/// Per-context 排序與篩選 groups from harvested filter-link rows,
/// in site order: {'movie': [(類型， […]), （國家， […]), …],
/// 'tv': […]}. Contexts with no harvested options are absent.
Map<String, List<(String, List<PpnixFilterOption>)>>
verificationPpnixFilterOptions(List<dynamic> rows) {
  const groupOrder = ['類型', '國家', '年代', '排序'];
  final byContext = <String, Map<String, List<PpnixFilterOption>>>{};
  final seen = <String>{};
  for (final row in rows) {
    if (row is! Map) continue;
    final parsed = ppnixParseFilterLink(
      '${row['name'] ?? ''}',
      '${row['url'] ?? ''}',
    );
    if (parsed == null) continue;
    final key = '${parsed.context}|${parsed.group}|${parsed.option.value}';
    if (!seen.add(key)) continue;
    byContext
        .putIfAbsent(parsed.context, () => {})
        .putIfAbsent(parsed.group, () => [])
        .add(parsed.option);
  }
  return {
    for (final entry in byContext.entries)
      entry.key: [
        for (final group in groupOrder)
          if ((entry.value[group] ?? const []).isNotEmpty)
            (group, entry.value[group]!),
      ],
  };
}

/// Union of two harvests (current page + fetched filter pages):
/// [primary] order wins, [extra] only appends unseen values, so
/// a later partial harvest never shrinks the panel.
Map<String, List<(String, List<PpnixFilterOption>)>> mergePpnixFilterOptions(
  Map<String, List<(String, List<PpnixFilterOption>)>> primary,
  Map<String, List<(String, List<PpnixFilterOption>)>> extra,
) {
  final merged = <String, Map<String, List<PpnixFilterOption>>>{};
  for (final source in [primary, extra]) {
    for (final entry in source.entries) {
      final groups = merged.putIfAbsent(entry.key, () => {});
      for (final (group, options) in entry.value) {
        final list = groups.putIfAbsent(group, () => []);
        final values = list.map((o) => o.value).toSet();
        for (final option in options) {
          if (values.add(option.value)) list.add(option);
        }
      }
    }
  }
  const groupOrder = ['類型', '國家', '年代', '排序'];
  return {
    for (final entry in merged.entries)
      entry.key: [
        for (final group in groupOrder)
          if ((entry.value[group] ?? const []).isNotEmpty)
            (group, entry.value[group]!),
      ],
  };
}

/// Fetch both ppnix filter pages same-origin inside the verified
/// WebView (the homepage carries no filter links, and each of
/// 電影/電視劇 has its own 類型/國家/年代 rows — Chen
/// 2026-12-21 screenshots). Anchors matching the site's filter
/// address shape stash as {name,url} rows on
/// `window.__dtvPpnixFiltersResult`; Dart re-validates every row
/// (verificationPpnixFilterOptions).
String verificationPpnixFiltersFetchScript() {
  return r"""
(() => {
  window.__dtvPpnixFiltersResult = null;
  (async () => {
    const clean = (t) => (t || '').trim().replace(/\s+/g, ' ');
    const rows = [];
    let ok = false;
    for (const target of [
      'https://www.ppnix.com/tw/movie/----.html',
      'https://www.ppnix.com/tw/tv/----.html',
    ]) {
      try {
        const r = await fetch(target, {
          credentials: 'include', redirect: 'follow',
          referrer: location.href,
        });
        const text = (await r.text()).slice(0, 2000000);
        if (text.includes('Just a moment') ||
            text.includes('challenge-form')) continue;
        const doc = new DOMParser().parseFromString(text, 'text/html');
        doc.querySelectorAll('a[href]').forEach(a => {
          let u;
          try { u = new URL(a.getAttribute('href'), r.url); }
          catch (e) { return; }
          if (!/(^|\.)ppnix\.com$/i.test(u.hostname)) return;
          let path = u.pathname;
          try { path = decodeURIComponent(path); } catch (e) {}
          if (!/^\/tw\/(movie|tv)\/[^-]*-[^-]*-[^-]*-[^-]*-[^-]*\.html$/
              .test(path)) return;
          const name = clean(a.textContent);
          if (name && name.length <= 24) rows.push({name, url: u.href});
        });
        ok = true;
      } catch (e) {}
    }
    window.__dtvPpnixFiltersResult = JSON.stringify({
      ok, categories: rows.slice(0, 1200),
    });
  })();
  return 'started';
})()
""";
}

/// huaduys 子分類 for the 排序與篩選 panel (Chen 2026-12-21
/// screenshots): the site filter panel is 按分類 (the five chips)
/// / 按類型 (全部 + the selected category's subcategories) /
/// 按字母 (全部 + A-Z). Subcategories per main category, in site
/// order: 中文字幕：中字無碼/中字有碼；無字幕：步兵無碼/騎兵有碼；
/// 國產：糖心Vlog/國產傳媒/國產精品；動漫：中字里番/3D動漫/AI短劇；
/// 歐美：歐美中字. Options are the site's own harvested links
/// (MacCMS type/show listings), so picking one loads that exact
/// filtered listing; simplified site labels display traditional.
/// With no selected category, every main category's group is
/// offered. Letter options come from the harvested 按字母 links.
List<(String, List<HumanVerificationCategory>)> verificationHuaduysFilterGroups(
  HumanVerificationConfig config,
  List<dynamic> rows, {
  String selectedCategory = '',
  String selectedCategoryUrl = '',
}) {
  const subsByMain = <String, List<String>>{
    '中文字幕': ['中字無碼', '中字有碼'],
    '無字幕': ['步兵無碼', '騎兵有碼'],
    '國產': ['糖心Vlog', '國產傳媒', '國產精品'],
    // Chen 2026-12-21 spec: 動漫 subcategories display
    // 中字裡番 (traditional 裡), whatever the site prints.
    '動漫': ['中字裡番', '3D動漫', 'AI短劇'],
    '歐美': ['歐美中字'],
  };
  const aliases = {
    '中字无码': '中字無碼',
    '中字有码': '中字有碼',
    '步兵无码': '步兵無碼',
    '骑兵有码': '騎兵有碼',
    '国产传媒': '國產傳媒',
    '国产精品': '國產精品',
    '中字里番': '中字裡番',
    '中字裏番': '中字裡番',
    '3D动漫': '3D動漫',
    'AI短剧': 'AI短劇',
    '欧美中字': '歐美中字',
  };
  final found = <String, HumanVerificationCategory>{};
  final letters = <String, HumanVerificationCategory>{};
  for (final row in rows) {
    if (row is! Map) continue;
    var name = '${row['name'] ?? ''}'
        .trim()
        .replaceAll(RegExp(r'\s+'), '')
        // Trailing counts in every printed form （中字无码（123部）).
        .replaceAll(RegExp(r'[(（]?[\d,]+(部影片|部|個|个)?[)）]?$'), '');
    name = aliases[name] ?? name;
    final url = '${row['url'] ?? ''}'.trim();
    if (url.isEmpty || !verificationIsSourceUrl(config, url)) continue;
    if (RegExp(r'^[A-Z]$').hasMatch(name)) {
      // 按字母 option: only a MacCMS filter/show (or letter-
      // bearing) address qualifies, never a random one-letter
      // nav label.
      final lower = url.toLowerCase();
      if ((lower.contains('/vod/show') ||
              lower.contains('/vodshow/') ||
              lower.contains('letter') ||
              lower.contains('/vod/type/')) &&
          !letters.containsKey(name)) {
        letters[name] = HumanVerificationCategory(name, url);
      }
      continue;
    }
    final known = subsByMain.values.any((subs) => subs.contains(name));
    if (!known || found.containsKey(name)) continue;
    if (!verificationIsCategoryUrl(config, url)) continue;
    found[name] = HumanVerificationCategory(name, url);
  }
  final groups = <(String, List<HumanVerificationCategory>)>[];
  final mains = subsByMain.containsKey(selectedCategory)
      ? [selectedCategory]
      : subsByMain.keys.toList();
  for (final main in mains) {
    final options = [
      for (final name in subsByMain[main]!)
        if (found[name] != null) found[name]!,
    ];
    if (options.isEmpty) continue;
    groups.add((
      mains.length == 1 ? '按類型' : '$main子分類',
      [
        // 全部 is the main category's vodshow aggregate
        // (all subcategories deduplicated), never the vodtype
        // section page.
        if (selectedCategoryUrl.isNotEmpty)
          HumanVerificationCategory(
            '全部',
            verificationHuaduysListingUrl(selectedCategoryUrl),
          ),
        ...options,
      ],
    ));
  }
  // 按字母 fallback: the MacCMS show address shape is the
  // site's own (…/vod/show/id/<type>/letter/<A>.html); when the
  // selected category names its type id, every A-Z option is
  // that exact shape even if this extraction harvested no
  // letter links (panel opened from a page without the filter
  // row). Harvested letter links always win per letter.
  final typeId = RegExp(
    r'/vod/type/id/(\d+)',
  ).firstMatch(selectedCategoryUrl)?.group(1);
  if (typeId != null) {
    final origin = Uri.tryParse(selectedCategoryUrl);
    if (origin != null && origin.host.isNotEmpty) {
      for (var i = 0; i < 26; i++) {
        final letter = String.fromCharCode(65 + i);
        letters.putIfAbsent(
          letter,
          () => HumanVerificationCategory(
            letter,
            '${origin.scheme}://${origin.host}'
            '/index.php/vod/show/id/$typeId/letter/$letter.html',
          ),
        );
      }
    }
  }
  // feifeicms 按字母 fallback: /vodshow/<slug>-----<L>------.html
  // (verified live 2026-12-22) when the selected category is a
  // vodtype/vodshow slug address and no letter links harvested.
  final slugMatch = RegExp(
    r'^/(?:vodtype|vodshow)/([a-z0-9]+)',
  ).firstMatch(Uri.tryParse(selectedCategoryUrl)?.path ?? '');
  if (slugMatch != null) {
    final origin = Uri.tryParse(selectedCategoryUrl);
    if (origin != null && origin.host.isNotEmpty) {
      for (var i = 0; i < 26; i++) {
        final letter = String.fromCharCode(65 + i);
        letters.putIfAbsent(
          letter,
          () => HumanVerificationCategory(
            letter,
            '${origin.scheme}://${origin.host}'
            '/vodshow/${slugMatch.group(1)}-----$letter------.html',
          ),
        );
      }
    }
  }
  if (letters.isNotEmpty) {
    final sorted = letters.keys.toList()..sort();
    groups.add((
      '按字母',
      [
        if (selectedCategoryUrl.isNotEmpty)
          HumanVerificationCategory(
            '全部',
            verificationHuaduysListingUrl(selectedCategoryUrl),
          ),
        for (final letter in sorted) letters[letter]!,
      ],
    ));
  }
  return groups;
}

/// xo's nine poster-category groups in site order. Chen
/// 2026-12-23: the eight groups （衣著…雜項） are plain text
/// headings on the site, not links — they never chip; their
/// subcategories live only in 排序與篩選. Chips are only
/// 最新上傳 plus the harvested 按主題 categories.
const verificationXoGroupNames = [
  '按主題',
  '衣著',
  '身材',
  '交合',
  '玩法',
  '劇情',
  '角色',
  '地點',
  '雜項',
];

/// The eight xo groups that live only in 排序與篩選 (Chen
/// 2026-12-23): text headings on the site, never chips.
const verificationXoPanelGroupNames = [
  '衣著',
  '身材',
  '交合',
  '玩法',
  '劇情',
  '角色',
  '地點',
  '雜項',
];

/// xo chip row (Chen 2026-12-23): 最新上傳 landing plus the
/// harvested 按主題 categories in site order — real listing
/// addresses, tapping one loads that catalog. The eight
/// text-heading groups never chip, before or after the
/// harvest; their 111 subcategories are pickable only in
/// 排序與篩選 (the sort entry is always on the chip row).
/// Before the index harvest the row is 最新上傳 alone and
/// the 按主題 chips join when the harvest lands. A theme
/// entry named like a group heading or 最新上傳， or without
/// a listing address, never chips.
List<HumanVerificationCategory> verificationXoCategories([
  List<(String, List<HumanVerificationCategory>)> groups = const [],
]) {
  final seen = <String>{'最新上傳', ...verificationXoGroupNames};
  return [
    const HumanVerificationCategory('最新上傳', 'https://xojav.tv/'),
    for (final (group, options) in groups)
      if (group == '按主題')
        for (final category in options)
          if (category.url.isNotEmpty && seen.add(category.name)) category,
  ];
}

/// xo 排序與篩選 panel groups (Chen 2026-12-23): exactly
/// the eight text-heading groups and their subcategories.
/// 按主題 categories chip, so they never enter the panel,
/// harvested or not.
List<(String, List<HumanVerificationCategory>)> verificationXoPanelGroups(
  List<(String, List<HumanVerificationCategory>)> groups,
) => [
  for (final entry in groups)
    if (verificationXoPanelGroupNames.contains(entry.$1)) entry,
];

/// Bounded xo index harvest (Chen: 點分組/排序與篩選卡住）.
/// The panel must open immediately and fill in when the harvest
/// lands; nothing on the tap path may wait on the WebView
/// without a deadline. One harvest (script start + result poll)
/// gives up after [verificationXoHarvestTimeout]; the JS fetch
/// itself aborts each candidate address well inside that.
const verificationXoHarvestTimeout = Duration(seconds: 15);
const verificationXoHarvestScriptTimeout = Duration(seconds: 3);

/// xo subcategories in Chen's 2026-12-22 index screenshot, in
/// the site's group and card order. These names are the panel
/// seed: the panel opens with them immediately even when the
/// index harvest reads nothing, and a harvested category with
/// the same name replaces the seed address with the site's own
/// slug (verificationXoMergeFilterGroups). Subcategories live
/// only in 排序與篩選 — never as chips; 按主題 chips are
/// untouched (verificationXoCategories).
const verificationXoSeedSubcategories = <String, List<String>>{
  '衣著': [
    '婚紗',
    '水着',
    '吊帶襪',
    '運動裝',
    '校服',
    '絲襪',
    '女僕',
    '過膝襪',
    '和服',
    '獸耳',
    '眼鏡娘',
    '肉絲',
    '漁網',
    '旗袍',
    '兔女郎',
    '黑絲',
    'Cosplay',
  ],
  '身材': [
    '長身',
    '紋身',
    '黑肉',
    '貧乳',
    '短髮',
    '熟女',
    '嬌小',
    '白虎',
    '少女',
    '軟體',
    '巨乳',
    '美腿',
    '美尻',
  ],
  '交合': ['乳交', '潮吹', '痙攣', '接吻', '腳交', '顏射', '深喉', '口爆', '中出', '口交', '肛交'],
  '玩法': [
    '調教',
    '刑具',
    '泡姬',
    '進犯',
    '瞬間插入',
    '放尿',
    '露出',
    '按摩',
    '男M',
    '凌辱',
    '多P',
    '集團進犯',
    '泥醉',
    '痴女',
    '痴漢',
    '母乳',
    '綑綁',
    '3P',
    '一日十回',
  ],
  '劇情': [
    '童貞',
    '醜男',
    '時間停止',
    '誘惑',
    '夫目前犯',
    '下雨天',
    'NTR',
    '媚藥',
    '流出',
    '親屬',
    '催眠',
    '巨漢',
    '黑人',
    '復仇',
    '年齡差',
    '出軌',
  ],
  '角色': [
    '人妻',
    '未亡人',
    '球隊經理',
    '老師',
    '風俗娘',
    '家庭教師',
    'OL',
    '護士',
    '偶像',
    '家政婦',
    '逃犯',
    '空姐',
    '主播',
    '醫生',
    '搜查官',
    '情侶',
  ],
  '地點': [
    '電車',
    '廁所',
    '泳池',
    '便利店',
    '學校',
    '監獄',
    '魔鏡號',
    '圖書館',
    '溫泉',
    '健身房',
    '處女',
    '汽車',
    '洗浴場',
  ],
  '雜項': ['錄像', '綜藝', '感謝祭', '4小時以上', '節日主題', '處女作/引退作'],
};

/// Tag slugs already known from the site itself: 婚紗/紋身
/// are Chen's own tag addresses (2026-12-23:
/// /tags/wedding-dress, /tags/tattoo); 絲襪/巨乳 slugs came
/// from the site's index harvest. Every other subcategory's
/// slug must come from the in-WebView panel-link harvest
/// (verificationPosterCategoriesFetchScript) — never a
/// guessed slug.
const verificationXoKnownTagSlugs = <String, String>{
  '婚紗': 'wedding-dress',
  '紋身': 'tattoo',
  '絲襪': 'stockings',
  '巨乳': 'big-boobs',
};

/// The tag listing a panel subcategory loads directly,
/// independent of the chip listing on screen （最新上傳
/// included): /tags/<slug> on the site's own host.
String verificationXoTagUrl(String slug) => 'https://xojav.tv/tags/$slug';

bool verificationXoIsTagOption(HumanVerificationCategory option) =>
    RegExp(r'^https://xojav\.tv/tags/[^/]+/?$').hasMatch(option.url);

/// Provisional seed address for a subcategory whose tag slug
/// has not been harvested yet. It is a marker, not a listing
/// to load: picking it waits for the bounded harvest and,
/// if the slug still cannot be read, fails formally naming
/// the subcategory instead of loading name-search results
/// (Chen 2026-12-23: 最新上傳下選篩選，作品不正確 — search
/// hits are not the tag's works). The harvest replaces it
/// by name with the real /tags/<slug> address when it lands.
String verificationXoProvisionalUrl(String name) =>
    'https://xojav.tv/search?q=${Uri.encodeQueryComponent(name)}';

bool verificationXoIsProvisionalOption(HumanVerificationCategory option) =>
    option.url.startsWith('https://xojav.tv/search?');

/// Normalize a panel subcategory option to its tag listing:
/// the slug is taken verbatim from the harvested panel-link
/// href (/tags/, /categories/, /category/ or /genres/ shape
/// — older harvests/caches recorded the category shape),
/// and the route is Chen's tag shape. 按主題 options never
/// pass through here; they keep their category listing.
HumanVerificationCategory verificationXoNormalizePanelOption(
  HumanVerificationCategory option,
) {
  final uri = Uri.tryParse(option.url);
  if (uri == null) return option;
  final segments = uri.pathSegments.where((e) => e.isNotEmpty).toList();
  if (segments.length != 2 ||
      !const {
        'tags',
        'categories',
        'category',
        'genres',
      }.contains(segments.first.toLowerCase()) ||
      !RegExp(r'^[A-Za-z0-9][A-Za-z0-9_-]*$').hasMatch(segments.last)) {
    return option;
  }
  return HumanVerificationCategory(
    option.name,
    verificationXoTagUrl(segments.last),
  );
}

HumanVerificationCategory _verificationXoSeedOption(String name) {
  final slug = verificationXoKnownTagSlugs[name];
  return HumanVerificationCategory(
    name,
    slug != null
        ? verificationXoTagUrl(slug)
        : verificationXoProvisionalUrl(name),
  );
}

/// One panel group's options with the screenshot seed filled
/// in: seed names keep screenshot order, a harvested option of
/// the same name wins its address, and harvested extras the
/// screenshot does not list follow in harvest order. A partial
/// harvest can therefore never blank or shrink a group.
List<HumanVerificationCategory> _verificationXoPanelOptionsWithSeed(
  String group,
  List<HumanVerificationCategory> options,
) {
  // Harvested/cached panel options normalize to the tag
  // route (slug verbatim from the site href); a provisional
  // search marker never overrides a known tag slug.
  final harvested = {
    for (final option in options)
      option.name: verificationXoNormalizePanelOption(option),
  };
  final seedNames = verificationXoSeedSubcategories[group] ?? const [];
  final extras = <String, HumanVerificationCategory>{
    for (final option in options)
      if (!seedNames.contains(option.name))
        option.name: verificationXoNormalizePanelOption(option),
  };
  return [
    for (final name in seedNames)
      if (harvested[name] != null &&
          !verificationXoIsProvisionalOption(harvested[name]!))
        harvested[name]!
      else
        _verificationXoSeedOption(name),
    ...extras.values,
  ];
}

/// xo seed panel: the eight subcategory groups from Chen's
/// list (111 subcategories, xo.txt). Shown the instant the
/// 排序與篩選 entry is tapped,
/// before/without a harvest, so the panel opens immediately
/// with real, pickable subcategories instead of an empty
/// sheet; the bounded harvest then upgrades provisional
/// search addresses to the site's category slugs in place.
List<(String, List<HumanVerificationCategory>)> verificationXoSeedPanelGroups({
  String? onlyGroup,
}) => [
  for (final group in verificationXoPanelGroupNames)
    if (onlyGroup == null || group == onlyGroup)
      (group, _verificationXoPanelOptionsWithSeed(group, const [])),
];

/// True when every one of the eight subcategory groups carries
/// harvested (non-provisional) options for all its seed
/// subcategories; while any seed address is still the
/// provisional name search, the harvest keeps retrying so the
/// real category slugs replace them.
bool verificationXoPanelGroupsComplete(
  List<(String, List<HumanVerificationCategory>)> groups,
) {
  final byGroup = {for (final entry in groups) entry.$1: entry.$2};
  return verificationXoPanelGroupNames.every((group) {
    final options = byGroup[group];
    if (options == null || options.isEmpty) return false;
    final harvested = {
      for (final option in options)
        if (!verificationXoIsProvisionalOption(option)) option.name,
    };
    return (verificationXoSeedSubcategories[group] ?? const []).every(
      harvested.contains,
    );
  });
}

/// Merge a fresh xo harvest over the previous one (or the
/// screenshot seed): a harvested subcategory replaces the seed
/// / previous address of the same name, subcategories the
/// harvest missed keep their seed entry, and 按主題 follows
/// the fresh harvest when it carries one — so a partial
/// re-harvest can never blank a group that was already
/// complete, and the panel never loses a screenshot name.
List<(String, List<HumanVerificationCategory>)> verificationXoMergeFilterGroups(
  List<(String, List<HumanVerificationCategory>)> fresh,
  List<(String, List<HumanVerificationCategory>)> fallback,
) {
  final freshByGroup = {for (final entry in fresh) entry.$1: entry.$2};
  final fallbackByGroup = {for (final entry in fallback) entry.$1: entry.$2};
  final merged = <(String, List<HumanVerificationCategory>)>[];
  for (final group in verificationXoGroupNames) {
    if (group == '按主題') {
      final theme = freshByGroup[group] ?? fallbackByGroup[group] ?? const [];
      if (theme.isNotEmpty) merged.add((group, theme));
    } else {
      // Fresh wins per name (its options come last into the
      // seed fill); missed names keep the seed / previous entry.
      merged.add((
        group,
        _verificationXoPanelOptionsWithSeed(group, [
          ...?fallbackByGroup[group],
          ...?freshByGroup[group],
        ]),
      ));
    }
  }
  return merged;
}

/// What the xo panel renders right now: the screenshot seed
/// groups with harvested addresses merged in by name (extras
/// appended), so every group is pickable the instant the
/// panel opens. [onlyGroup] narrows to that one group.
List<(String, List<HumanVerificationCategory>)>
verificationXoVisiblePanelGroups(
  List<(String, List<HumanVerificationCategory>)> groups, {
  String? onlyGroup,
}) {
  final harvested = {
    for (final entry in verificationXoPanelGroups(groups)) entry.$1: entry.$2,
  };
  return [
    for (final (group, _) in verificationXoSeedPanelGroups(
      onlyGroup: onlyGroup,
    ))
      (
        group,
        _verificationXoPanelOptionsWithSeed(
          group,
          harvested[group] ?? const [],
        ),
      ),
  ];
}

/// Last successful xo harvest this session, kept as the seed
/// fallback for a later catalog view / a failed re-harvest so
/// the panel still offers the site's real subcategories
/// instead of an empty sheet. Replaced by every fresh harvest.
List<(String, List<HumanVerificationCategory>)> _xoFilterGroupsCache = const [];

@visibleForTesting
void debugClearXoFilterGroupsCache() => _xoFilterGroupsCache = const [];

/// Which xo panel group a picked subcategory belongs to
/// (provisional-pick re-resolution after the harvest).
String? verificationXoGroupForOption(
  List<(String, List<HumanVerificationCategory>)> groups,
  HumanVerificationCategory picked,
) {
  for (final (group, options) in groups) {
    if (options.any((o) => o.name == picked.name && o.url == picked.url)) {
      return group;
    }
  }
  return null;
}

/// xo harvested poster-category groups (Chen 2026-12-20/22,
/// #2993): the index groups its ~130 categories under
/// 按主題/衣著/身材/交合/玩法/劇情/角色/地點/雜項, in site order,
/// each loading its own listing. The 按主題 entries become
/// chips (verificationXoCategories); the other eight groups'
/// subcategories belong in the panel
/// (verificationXoPanelGroups). Rows are the
/// index harvest ({name,url,group}); Dart re-validates every
/// row exactly like the chip harvest, and a subcategory listed
/// under two groups appears in both (site order), never as a
/// group-heading chip.
List<(String, List<HumanVerificationCategory>)> verificationXoFilterGroups(
  HumanVerificationConfig config,
  List<dynamic> rows,
) {
  const groupOrder = verificationXoGroupNames;
  final byGroup = <String, List<HumanVerificationCategory>>{};
  final seen = <String>{};
  for (final row in rows) {
    if (row is! Map) continue;
    final group = '${row['group'] ?? ''}'.trim();
    if (!groupOrder.contains(group)) continue;
    var name = '${row['name'] ?? ''}'
        .trim()
        .replaceAll(RegExp(r'\s+'), ' ')
        .replaceAll(RegExp(r'[\s(（]*[\d,]+\s*(部影片|部|個|个)?[)）]?\s*$'), '')
        .trim();
    // Display 動漫， never 動畫 (exact name only, audit C).
    if (name == '動畫' || name == '动画' || name == '动漫') name = '動漫';
    final url = '${row['url'] ?? ''}'.trim();
    if (name.isEmpty || name.length > 24) continue;
    if (verificationIsNonCategoryLabel(name)) continue;
    if (!verificationIsCategoryUrl(config, url)) continue;
    // One option per subcategory name inside a group: a repeat
    // harvest under a variant address must not duplicate it
    // (the same name under two different groups stays, as the
    // site lists it in both).
    if (!seen.add('$group|$name')) continue;
    final option = HumanVerificationCategory(name, url);
    byGroup
        .putIfAbsent(group, () => [])
        // Panel subcategories load their tag listing directly
        // (slug from the harvested href); 按主題 keeps its
        // category listing and chips.
        .add(
          group == '按主題' ? option : verificationXoNormalizePanelOption(option),
        );
  }
  return [
    for (final group in groupOrder)
      if ((byGroup[group] ?? const []).isNotEmpty) (group, byGroup[group]!),
  ];
}

/// 黃果影片 排序與篩選 from the site's own harvested
/// /videos links, mirroring the native panel
/// (parseHuangguoVideoFilterGroups): only sort/order/tag/tags
/// query keys qualify, options are exactly the site's links
/// (no key/value invented), and picking one loads that
/// filtered listing inside the currently selected category
/// — the native panel reloads category + filter together,
/// so a pick must not silently drop the chip's category.
/// 全部 returns to the selected category listing unfiltered.
/// A page without such links yields no panel.
List<(String, List<HumanVerificationCategory>)>
verificationHuangguoFilterGroups(
  HumanVerificationConfig config,
  List<dynamic> rows, {
  String selectedCategoryUrl = '',
}) {
  const keys = {'sort': '排序', 'order': '排序', 'tag': '標籤', 'tags': '標籤'};
  bool validValue(String value) =>
      value.isNotEmpty &&
      value.length <= 64 &&
      value.trim() == value &&
      !RegExp(r'[/\\:?#%|"<>\x00-\x1f]').hasMatch(value);
  final selected = Uri.tryParse(selectedCategoryUrl);
  final category = selected?.queryParameters['category'] ?? '';
  String listingUrl(String key, String value) {
    final query = <String, String>{
      if (category.isNotEmpty) 'category': category,
      if (key.isNotEmpty) key: value,
    };
    return Uri(
      scheme: 'https',
      host: 'huangguo.video',
      path: '/videos',
      queryParameters: query.isEmpty ? null : query,
    ).toString();
  }

  final options = <String, List<HumanVerificationCategory>>{};
  final seen = <String>{};
  for (final row in rows) {
    if (row is! Map) continue;
    final name = '${row['name'] ?? ''}'.trim().replaceAll(RegExp(r'\s+'), ' ');
    final url = '${row['url'] ?? ''}'.trim();
    if (name.isEmpty || name.length > 24) continue;
    final uri = Uri.tryParse(url);
    if (uri == null ||
        !(uri.host.toLowerCase() == 'huangguo.video' ||
            uri.host.toLowerCase().endsWith('.huangguo.video')) ||
        (uri.path != '/videos' && uri.path != '/videos/')) {
      continue;
    }
    for (final entry in keys.entries) {
      final value = uri.queryParameters[entry.key] ?? '';
      // sort/order and tag/tags merge into one group each, so
      // the same value under both spellings is one option.
      if (!validValue(value) || !seen.add('${entry.value}\x00$value')) {
        continue;
      }
      final group = options.putIfAbsent(entry.value, () => []);
      if (group.length < 300) {
        group.add(
          HumanVerificationCategory(name, listingUrl(entry.key, value)),
        );
      }
    }
  }
  return [
    for (final groupName in const ['排序', '標籤'])
      if ((options[groupName] ?? const []).isNotEmpty)
        (
          groupName,
          [
            HumanVerificationCategory('全部', listingUrl('', '')),
            ...options[groupName]!,
          ],
        ),
  ];
}

/// GetAV 排序與篩選 from the site's own harvested sort links
/// (Chen 2026-12-21: chips are only 有碼/無碼/AI去碼/字幕/4K;
/// sort options belong to the panel, never to chips). Only
/// exact sort labels on the site's own domain, never a detail
/// address, qualify — no option URL is ever invented here, so
/// a page without sort links yields no panel rather than a
/// guessed one. 全部 returns to the selected category listing.
List<(String, List<HumanVerificationCategory>)> verificationGetavFilterGroups(
  HumanVerificationConfig config,
  List<dynamic> rows, {
  String selectedCategoryUrl = '',
}) {
  const sortLabels = [
    '最新',
    '最新上傳',
    '最新更新',
    '新作',
    '熱門',
    '熱門影片',
    '最多觀看',
    '觀看次數',
    '最多收藏',
    '收藏次數',
    '評分最高',
    '最長',
    '最短',
    '今日熱門',
    '本週熱門',
    '本月熱門',
  ];
  final found = <String, HumanVerificationCategory>{};
  for (final row in rows) {
    if (row is! Map) continue;
    final name = '${row['name'] ?? ''}'.trim().replaceAll(RegExp(r'\s+'), '');
    final url = '${row['url'] ?? ''}'.trim();
    if (!sortLabels.contains(name) || found.containsKey(name)) continue;
    if (url.isEmpty || !verificationIsSourceUrl(config, url)) continue;
    if (RegExp(r'/videos/[^/]+/?$').hasMatch(Uri.tryParse(url)?.path ?? '')) {
      continue;
    }
    found[name] = HumanVerificationCategory(name, url);
  }
  if (found.isEmpty) return const [];
  return [
    (
      '排序',
      [
        if (selectedCategoryUrl.isNotEmpty)
          HumanVerificationCategory('全部', selectedCategoryUrl),
        for (final label in sortLabels)
          if (found[label] != null) found[label]!,
      ],
    ),
  ];
}

/// 5lxtv 排序與篩選 (audit C, live-verified 2026-12-22): every
/// category listing carries 最新上架 (the plain listing) /
/// 最多觀看 (?sort=views) sort tabs — verified on /uncensored,
/// where ?sort=views reorders by view count. The tabs are sort
/// options, never chips or work cards. Harvested tab links win;
/// when the harvest missed them, the verified shape is rebuilt
/// from the selected category's own listing address (same-site
/// category paths only — the ?sort=views shape on sibling
/// categories is provisional until Chen's device confirms).
/// Picking an option loads that exact sorted listing.
List<(String, List<HumanVerificationCategory>)> verification5lxtvFilterGroups(
  HumanVerificationConfig config,
  List<dynamic> rows, {
  String selectedCategoryUrl = '',
}) {
  const sortLabels = ['最新上架', '最多觀看'];
  final selected = Uri.tryParse(selectedCategoryUrl);
  final categoryPaths = {
    for (final category in config.categories)
      Uri.tryParse(category.url)?.path ?? '',
  }..remove('');
  final found = <String, HumanVerificationCategory>{};
  for (final row in rows) {
    if (row is! Map) continue;
    final name = '${row['name'] ?? ''}'.trim().replaceAll(RegExp(r'\s+'), '');
    final url = '${row['url'] ?? ''}'.trim();
    if (!sortLabels.contains(name) || found.containsKey(name)) continue;
    if (url.isEmpty || !verificationIsSourceUrl(config, url)) continue;
    final uri = Uri.tryParse(url);
    if (uri == null || !categoryPaths.contains(uri.path)) continue;
    // The tab must sort the selected category, not another one.
    if (selected != null &&
        selected.path.isNotEmpty &&
        uri.path != selected.path) {
      continue;
    }
    final sort = uri.queryParameters['sort'];
    if (name == '最多觀看' && sort != 'views') continue;
    if (name == '最新上架' && sort != null && sort.isNotEmpty) continue;
    found[name] = HumanVerificationCategory(name, url);
  }
  if (found.length < sortLabels.length &&
      selected != null &&
      categoryPaths.contains(selected.path)) {
    final base = selected
        .replace(queryParameters: const {})
        .toString()
        .replaceFirst(RegExp(r'\?$'), '');
    found.putIfAbsent('最新上架', () => HumanVerificationCategory('最新上架', base));
    found.putIfAbsent(
      '最多觀看',
      () => HumanVerificationCategory('最多觀看', '$base?sort=views'),
    );
  }
  if (found.isEmpty) return const [];
  return [
    (
      '排序',
      [
        for (final label in sortLabels)
          if (found[label] != null) found[label]!,
      ],
    ),
  ];
}

/// javrate 排序與篩選 (audit C): chips stay the six nav
/// categories; the site's sort listings （最多人看…) and its
/// 熱門標籤/類型 hashtags belong to the panel, never to chips
/// or work cards (Chen spec). Harvest-only, like GetAV: an
/// option exists only when the site's own link was harvested
/// on the source host — no label or URL is invented, so a page
/// without those links yields no panel (provisional until
/// Chen's device harvest confirms the shapes). Tag options
/// keep site order, dedupe by name, and the panel's long-list
/// collapse (first 24 + 展開全部） covers a long hashtag row.
/// Picking an option loads that exact listing.
List<(String, List<HumanVerificationCategory>)> verificationJavrateFilterGroups(
  HumanVerificationConfig config,
  List<dynamic> rows, {
  String selectedCategoryUrl = '',
}) {
  const sortLabels = ['最多人看', '最多觀看', '熱門', '熱門A片', '評分最高', '最高評分', '最多收藏'];
  final sorts = <String, HumanVerificationCategory>{};
  final tags = <HumanVerificationCategory>[];
  final seenTags = <String>{};
  for (final row in rows) {
    if (row is! Map) continue;
    var name = '${row['name'] ?? ''}'.trim().replaceAll(RegExp(r'\s+'), ' ');
    final url = '${row['url'] ?? ''}'.trim();
    if (url.isEmpty || !verificationIsSourceUrl(config, url)) continue;
    final uri = Uri.tryParse(url);
    if (uri == null) continue;
    final path = uri.path.toLowerCase();
    // Detail/actress/index addresses are never panel options.
    if (path.contains('/movie/detail/') ||
        path.contains('/actor/') ||
        path == '/' ||
        path.isEmpty) {
      continue;
    }
    final compact = name.replaceAll(' ', '');
    if (sortLabels.contains(compact)) {
      sorts.putIfAbsent(compact, () => HumanVerificationCategory(compact, url));
      continue;
    }
    final isTagLink =
        name.startsWith('#') ||
        RegExp(r'/(tags?|keywords?|genre|type)/').hasMatch(path);
    if (!isTagLink) continue;
    name = name.replaceFirst(RegExp(r'^#\s*'), '').trim();
    // Display 動漫， never 動畫 (exact name only).
    if (name == '動畫' || name == '动画' || name == '动漫') name = '動漫';
    if (name.isEmpty || name.length > 24) continue;
    if (verificationIsNonCategoryLabel(name)) continue;
    if (!seenTags.add(name)) continue;
    tags.add(HumanVerificationCategory(name, url));
  }
  return [
    if (sorts.isNotEmpty)
      (
        '排序',
        [
          if (selectedCategoryUrl.isNotEmpty)
            HumanVerificationCategory('全部', selectedCategoryUrl),
          for (final label in sortLabels)
            if (sorts[label] != null) sorts[label]!,
        ],
      ),
    if (tags.isNotEmpty) ('標籤', tags),
  ];
}

/// supjav 排序與篩選 from the 熱門 page's own Day/Week/Month
/// sort-window tabs (Chen 2026-12-21: the windows are sort
/// options, never categories or works). Only exact window
/// labels on the site's own 熱門 listing shapes
/// (/zh/popular, /zh/popular/day…, ?period=week) qualify —
/// no option URL is ever invented, so a page without the tabs
/// yields no panel. 全部 returns to the selected listing.
List<(String, List<HumanVerificationCategory>)> verificationSupjavFilterGroups(
  HumanVerificationConfig config,
  List<dynamic> rows, {
  String selectedCategoryUrl = '',
}) {
  const windowLabels = ['Day', 'Week', 'Month', '本日', '今日', '今天', '本週', '本月'];
  final found = <String, HumanVerificationCategory>{};
  for (final row in rows) {
    if (row is! Map) continue;
    final name = '${row['name'] ?? ''}'.trim().replaceAll(RegExp(r'\s+'), '');
    final url = '${row['url'] ?? ''}'.trim();
    if (!windowLabels.contains(name) || found.containsKey(name)) continue;
    if (url.isEmpty || !verificationIsSourceUrl(config, url)) continue;
    final uri = Uri.tryParse(url);
    if (uri == null) continue;
    final path = uri.path.endsWith('/') ? uri.path : '${uri.path}/';
    final windowShape =
        path == '/zh/popular/' ||
        RegExp(r'^/zh/popular/(day|week|month)/$').hasMatch(path);
    if (!windowShape) continue;
    found[name] = HumanVerificationCategory(name, url);
  }
  if (found.isEmpty) return const [];
  return [
    (
      '排序',
      [
        if (selectedCategoryUrl.isNotEmpty)
          HumanVerificationCategory('全部', selectedCategoryUrl),
        for (final label in windowLabels)
          if (found[label] != null) found[label]!,
      ],
    ),
  ];
}

/// supjav chip row from the extracted site menu: 最新更新 (the
/// /zh/ landing listing) first, then the site's categories in
/// Chen's seed order for the known menu names, supplementing a
/// known category the harvest missed from its verified seed
/// listing instead of shrinking the row; site categories beyond
/// the seed keep their DOM order after the known menu. Names
/// never duplicate (a harvested 最新更新 entry does not chip
/// twice beside the landing listing).
List<HumanVerificationCategory> verificationSupjavCategories(
  List<HumanVerificationCategory> site,
  List<HumanVerificationCategory> seed,
) {
  final byName = <String, HumanVerificationCategory>{};
  for (final category in site) {
    byName.putIfAbsent(category.name, () => category);
  }
  final out = <HumanVerificationCategory>[];
  final seen = <String>{};
  for (final entry in seed) {
    final category = byName[entry.name] ?? entry;
    if (seen.add(category.name)) out.add(category);
  }
  for (final category in site) {
    if (seen.add(category.name)) out.add(category);
  }
  return out;
}

/// gimyai 排序與篩選 groups for one chip, mirroring the native
/// panel (provider_gimyai.go evidence): 類型 (subtype ids) /
/// 地區 / 年份 / 排序 as explore-listing field values. Picking
/// an option loads that filtered listing; it never becomes a
/// chip, and 動漫 displays 動漫 (the site's 動畫電影 type label
/// is a filter value, kept as the site prints it only inside
/// the panel).
List<(String, List<HumanVerificationCategory>)> verificationGimyaiFilterGroups(
  String category, {
  int currentYear = 2026,
}) {
  const typeIds = {
    '電視劇': '2',
    '短劇': '34',
    '電影': '1',
    '動漫': '4',
    '綜藝': '29',
    '漫劇': '38',
  };
  final context = typeIds.containsKey(category) ? category : '電視劇';
  String explore({
    String? type,
    String area = '',
    String by = '',
    String year = '',
  }) {
    final fields = List<String>.filled(12, '');
    fields[0] = type ?? typeIds[context]!;
    fields[1] = area;
    fields[2] = by;
    fields[11] = year;
    return 'https://gimyai.tw/explore/${fields.join('-')}.html';
  }

  const seriesTypes = [
    ('13', '陸劇'),
    ('20', '韓劇'),
    ('16', '美劇'),
    ('15', '日劇'),
    ('14', '台劇'),
    ('21', '港劇'),
    ('34', '短劇'),
    ('38', 'AI短劇'),
    ('31', '海外劇'),
    ('22', '紀錄片'),
  ];
  const movieTypes = [
    ('11', '劇情片'),
    ('6', '動作片'),
    ('9', '科幻片'),
    ('7', '喜劇片'),
    ('10', '恐怖片'),
    ('8', '愛情片'),
    ('12', '戰爭片'),
    ('24', '動畫電影'),
  ];
  final types = switch (context) {
    '電影' => movieTypes,
    '動漫' || '綜藝' => const <(String, String)>[],
    _ => seriesTypes,
  };
  final areas = switch (context) {
    '電影' => const [
      '美國',
      '歐美',
      '韓國',
      '中國大陸',
      '日本',
      '台灣',
      '香港',
      '泰國',
      '英國',
      '新加坡',
      '其他',
    ],
    '動漫' => const ['中國大陸', '日本', '美國', '歐美', '台灣', '香港', '韓國'],
    '綜藝' => const ['韓國', '中國大陸', '日本', '美國', '歐美', '台灣', '香港'],
    _ => const [
      '中國大陸',
      '韓國',
      '日本',
      '台灣',
      '香港',
      '美國',
      '歐美',
      '泰國',
      '英國',
      '法國',
      '新加坡',
      '越南',
      '其他',
    ],
  };
  return [
    (
      '類型',
      [
        HumanVerificationCategory('全部', explore()),
        for (final (id, name) in types)
          HumanVerificationCategory(name, explore(type: id)),
      ],
    ),
    (
      '地區',
      [
        HumanVerificationCategory('全部', explore()),
        for (final area in areas)
          HumanVerificationCategory(
            area,
            explore(area: Uri.encodeComponent(area)),
          ),
      ],
    ),
    (
      '年份',
      [
        HumanVerificationCategory('全部', explore()),
        for (var year = currentYear + 1; year >= 2013; year--)
          HumanVerificationCategory('$year', explore(year: '$year')),
      ],
    ),
    (
      '排序',
      [
        HumanVerificationCategory('全部', explore()),
        HumanVerificationCategory('最近更新', explore(by: 'time')),
        HumanVerificationCategory('最新上架', explore(by: 'time_add')),
        HumanVerificationCategory('本週人氣', explore(by: 'hits_week')),
        HumanVerificationCategory('總人氣', explore(by: 'hits')),
      ],
    ),
  ];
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
    // xo's eight group headings never chip (Chen
    // 2026-12-23), so a stored group selection falls through
    // to the latest listing below like any stale heading.
    if (category.name == selectedName &&
        !verificationIsNonCategoryLabel(category.name)) {
      return category;
    }
  }
  // Renamed/deleted chips from older builds land on their current
  // equivalent (Chen 2026-12-21: 5lxtv 短劇 -> 成人短劇, GetAV
  // 中文字幕 -> 字幕）; exact matches above win first, so a source
  // that really has 中文字幕 keeps it.
  const renamed = {'短劇': '成人短劇', '中文字幕': '字幕'};
  final alias = renamed[selectedName];
  if (alias != null) {
    for (final category in categories) {
      if (category.name == alias) return category;
    }
  }
  if (selectedName == '全部' ||
      selectedName == '最新' ||
      verificationIsNonCategoryLabel(selectedName)) {
    // Legacy 全部/最新 — and a stale sort/Telegram chip stored by
    // the build that harvested them as categories — downgrades to
    // the site's latest listing （最新影片 on Jable, 最新更新 on
    // supjav), never an error.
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
/// ([verificationIsEmbedLine]): known/authorized embed-zone
/// frames/candidates first, then player-shaped lines on other
/// hosts. Unknown-host lines are only ever fetch-parsed as text
/// (never navigated to or revealed), so a rotated embed host still
/// yields its stream without exposing ads; a host authorized for
/// this play may also be navigated to. Footer/blogroll/external
/// links and ad slots are dropped entirely, and the result is
/// capped at [maxVerificationEmbedLines].
List<String> verificationEmbedLines(
  HumanVerificationConfig config,
  List<String> frames,
  List<String> candidates, {
  required String detailUrl,
  Set<String> authorizedEmbedHosts = const {},
}) {
  final seen = <String>{};
  final lines = <String>[];
  void add(String raw) {
    final url = raw.replaceAll('&amp;', '&').trim();
    if (url == detailUrl || !seen.add(url)) return;
    if (!verificationIsEmbedLine(
      config,
      url,
      authorizedEmbedHosts: authorizedEmbedHosts,
    )) {
      return;
    }
    // GetAV: a player-shaped line naming a different 番號 is a
    // related title's line, not this film's (candidates=2 wrong
    // film, Chen 2026-12-21). Other sources unchanged.
    if (!verificationLineIdentityOk(
      sourceId: config.sourceId,
      url: url,
      detailUrl: detailUrl,
    )) {
      return;
    }
    lines.add(url);
  }

  // Known/authorized embed-zone hosts first (vouched for), then rest.
  // huaduys keeps DOM order: its lines are same-work play anchors on
  // mirror hosts, and host-based promotion reorders the site's own
  // line sequence (www before rb) for no identity gain.
  for (final raw
      in config.sourceId == 'huaduys'
          ? const <String>[]
          : [...frames, ...candidates]) {
    final host = Uri.tryParse(raw.trim())?.host.toLowerCase() ?? '';
    if (verificationIsKnownEmbedHost(config, host) ||
        authorizedEmbedHosts.contains(host)) {
      add(raw);
    }
  }
  for (final raw in [...frames, ...candidates]) {
    add(raw);
  }
  return lines.take(maxVerificationEmbedLines).toList();
}

/// One SERVER button on a detail page (Chen 2026-12-20 evidence:
/// supjav's playback source is a SERVER row — EVS / VAS / ST / VOE /
/// LUC, EVS selected — and the player iframe only loads via JS/AJAX
/// after a button is clicked; polling for an iframe without clicking
/// sat at iframes=0 lines=0 for ~21s). [elementIndex] addresses the
/// element the extraction script tagged `data-dtv-server="<index>"`
/// so the click script hits exactly this button, never a generic
/// line/episode control.
class VerificationServerButton {
  const VerificationServerButton({
    required this.name,
    required this.key,
    required this.elementIndex,
    this.selected = false,
    this.embedUrls = const [],
    this.embedHosts = const [],
    this.dataLink = '',
  });

  /// Short display/diagnostic label (EVS, VAS, …), sanitized to
  /// `[A-Z0-9_-]` so a log line can never carry a URL or cookie.
  final String name;

  /// Identity across polls (name + data-server/data-id value).
  final String key;
  final int elementIndex;
  final bool selected;

  /// Embed addresses explicitly named in this button's data-*
  /// attributes (data-embed/data-url/…): the server-data source for
  /// dynamic embed-host authorization. Never logged as URLs.
  final List<String> embedUrls;

  /// Bare embed hosts explicitly named in data-* attributes
  /// (data-host style), same authorization source.
  final List<String> embedHosts;

  /// Opaque per-server token from `data-link` (supjav's
  /// `a.btn-server[data-link]` row): the site's own script loads
  /// `lk1.supremejav.com/supjav.php?l=<token>`, which redirects
  /// to that server's provider embed. Never logged.
  final String dataLink;

  VerificationServerButton copyWith({
    int? elementIndex,
    bool? selected,
    List<String>? embedUrls,
    List<String>? embedHosts,
    String? dataLink,
  }) => VerificationServerButton(
    name: name,
    key: key,
    elementIndex: elementIndex ?? this.elementIndex,
    selected: selected ?? this.selected,
    embedUrls: embedUrls ?? this.embedUrls,
    embedHosts: embedHosts ?? this.embedHosts,
    dataLink: dataLink ?? this.dataLink,
  );
}

/// Server labels evidenced on supjav's SERVER row. On supjav the
/// label alone is not enough (an ad overlay can wear the same
/// three letters): the button also needs server corroboration —
/// a server container, the site's btn-server/btnst control class,
/// a data-server name, or a token-shaped data-link (the shape
/// other WebView players key on: `.btn-server[data-link]`
/// controls populating the player iframe; facts only).
const verificationKnownServerNames = {
  'EVS',
  'FST',
  'VAS',
  'LUC',
  'VOE',
  'TV',
  'ST',
};

String _verificationServerLabel(String raw) {
  // URL/cookie-shaped input is dropped whole, never mangled into a
  // label that still carries fragments of it into the log.
  if (RegExp(r'[/:=;?]').hasMatch(raw)) return '';
  final value = raw.trim().toUpperCase().replaceAll(
    RegExp(r'[^A-Z0-9_-]+'),
    '',
  );
  return value.length > 16 ? value.substring(0, 16) : value;
}

/// Token shape of a supjav SERVER button's `data-link`: the
/// opaque value the site's own script feeds its jump chain.
/// A URL, an ad address, or free text in data-link is not a
/// server token, however server-like the button text looks.
bool verificationSupjavDataLinkToken(String value) =>
    RegExp(r'^[A-Za-z0-9+/=_-]{8,512}$').hasMatch(value.trim());

/// Ad-shaped SERVER-button candidate: ad/popup/sponsor container
/// ancestry, ad wording, an ad-host href, a sponsored rel, or a
/// new-window anchor to an absolute address (the popunder shape —
/// a real SERVER control is a javascript:/# handler or a plain
/// button, never a target=_blank navigation). Such a candidate
/// is never clicked and its data-* never authorizes a host, so
/// an ad fake wearing a server label cannot enter the click
/// cycle, shadow the real button's identity, or interrupt the
/// SERVER chain.
bool verificationServerButtonAdShaped({
  required String text,
  String classId = '',
  String containerHints = '',
  bool adContainer = false,
  String href = '',
  String target = '',
  String rel = '',
}) {
  if (adContainer) return true;
  final hints = '${classId.toLowerCase()} ${containerHints.toLowerCase()}';
  if (RegExp(
    r'(^|[\s_-])(ad|ads|advert|banner|popup|popunder|promo|sponsor|sponsored)([\s_-]|$)',
  ).hasMatch(hints)) {
    return true;
  }
  if (RegExp(
    r'advert|sponsor|promo|廣告|贊助|推廣',
    caseSensitive: false,
  ).hasMatch(text)) {
    return true;
  }
  if (rel.toLowerCase().split(RegExp(r'\s+')).contains('sponsored')) {
    return true;
  }
  final uri = Uri.tryParse(href.trim());
  if (uri != null && verificationIsAdHost(uri.host)) return true;
  final windowTarget = target.trim().toLowerCase();
  if ((windowTarget == '_blank' || windowTarget == '_new') &&
      uri != null &&
      (uri.scheme == 'https' || uri.scheme == 'http')) {
    return true;
  }
  return false;
}

/// SERVER buttons from extraction rows (`_extractStreamJs`): each row
/// carries the element's text, data-* attributes, selected state and
/// whether it sits in a server container. Accepted when the text is
/// a known server label, a data-server attribute names it, or a
/// short label sits in a server container / carries a
/// data-embed/data-id line identity. Pagination, category and other
/// short controls outside a server container are rejected, so the
/// click cycle can never wander onto unrelated controls again.
/// Ad-shaped candidates are always rejected. On supjav
/// ([sourceId] == 'supjav') a known label additionally needs
/// server corroboration (container / btn-server class /
/// data-server / token-shaped data-link), a malformed data-link
/// rejects the button outright, and an unknown label is accepted
/// only as a corroborated token-carrying control (a future
/// server), never as a bare short tab in a server container.
/// DOM order is preserved; duplicates collapse by identity.
List<VerificationServerButton> verificationServerButtons(
  List<dynamic> rows, {
  String sourceId = '',
}) {
  final seen = <String>{};
  final out = <VerificationServerButton>[];
  for (final row in rows) {
    if (row is! Map) continue;
    final text = '${row['text'] ?? ''}'.trim().replaceAll(RegExp(r'\s+'), ' ');
    final attrs = row['attrs'] is Map
        ? (row['attrs'] as Map).map((k, v) => MapEntry('$k', '$v'))
        : const <String, String>{};
    final inServer = row['inServer'] == true;
    final textLabel = _verificationServerLabel(text);
    final dataServer = attrs['data-server']?.trim() ?? '';
    // A data-server value that is itself an address is a line URL,
    // not a label; it must never reach the diagnostic log.
    final dataLabel = dataServer.contains('://') || dataServer.contains('/')
        ? ''
        : _verificationServerLabel(dataServer);
    final known =
        verificationKnownServerNames.contains(textLabel) &&
        text.toUpperCase() == textLabel;
    final shortLabel =
        textLabel.isNotEmpty &&
        text.length <= 16 &&
        RegExp(r'^[A-Za-z0-9][A-Za-z0-9 _-]*$').hasMatch(text);
    final hasLineIdentity =
        (attrs['data-embed']?.trim().isNotEmpty ?? false) ||
        (attrs['data-id']?.trim().isNotEmpty ?? false) ||
        (attrs['data-video']?.trim().isNotEmpty ?? false) ||
        (attrs['data-player']?.trim().isNotEmpty ?? false);
    final className = '${row['className'] ?? attrs['class'] ?? ''}';
    final elementId = '${row['elementId'] ?? attrs['id'] ?? ''}';
    if (verificationServerButtonAdShaped(
      text: text,
      classId: '$className $elementId',
      containerHints: '${row['containerHints'] ?? ''}',
      adContainer: row['adContainer'] == true,
      href: attrs['href'] ?? '',
      target: '${row['target'] ?? attrs['target'] ?? ''}',
      rel: attrs['rel'] ?? '',
    )) {
      continue;
    }
    if (sourceId == 'supjav') {
      // DOWNLOAD zone (Chen 2026-12-23): the detail page repeats
      // .btn-server[data-link] controls under DOWNLOAD with the
      // same EVS/VAS/ST/VOE/LUC labels. Identity dedupe below is
      // name-only (no data-id on this site), so a download row
      // seen first shadowed the real SERVER button: its token
      // built the ?c=/?l= lines and the click hit the download
      // control, and every line timed out. Download-section rows
      // never become servers, whatever label/token they carry.
      final section = '${row['section'] ?? ''}'.trim().toLowerCase();
      final hints =
          '${className.toLowerCase()} ${elementId.toLowerCase()} '
          '${'${row['containerHints'] ?? ''}'.toLowerCase()}';
      if (row['inDownload'] == true ||
          section == 'download' ||
          textLabel == 'DOWNLOAD' ||
          textLabel == 'DOWNLOADS' ||
          RegExp(r'(^|[\s_-])download(s)?([\s_-]|$)').hasMatch(hints)) {
        continue;
      }
      final dataLink = attrs['data-link']?.trim() ?? '';
      // A data-link that is not token-shaped (URL, ad address,
      // free text) is not this site's SERVER machinery.
      if (dataLink.isNotEmpty && !verificationSupjavDataLinkToken(dataLink)) {
        continue;
      }
      final btnServer = RegExp(
        r'(^|\s)(btn-server|btnst)(\s|$)',
      ).hasMatch(className);
      final corroborated =
          inServer ||
          btnServer ||
          dataLabel.isNotEmpty ||
          verificationSupjavDataLinkToken(dataLink);
      final accepted =
          (known && corroborated) ||
          (dataLabel.isNotEmpty && corroborated) ||
          // A future server: unknown short label, but the
          // btn-server/data-link shape is the site's own.
          (shortLabel &&
              verificationSupjavDataLinkToken(dataLink) &&
              (btnServer || inServer));
      if (!accepted) continue;
    } else if (!known &&
        dataLabel.isEmpty &&
        !(inServer && shortLabel) &&
        !(hasLineIdentity && shortLabel)) {
      continue;
    }
    final name = known
        ? textLabel
        : dataLabel.isNotEmpty
        ? dataLabel
        : textLabel;
    if (name.isEmpty) continue;
    final identity =
        (dataServer.isNotEmpty ? dataServer : attrs['data-id']?.trim() ?? '')
            .toLowerCase();
    final key = '$name|$identity';
    if (!seen.add(key)) continue;
    // Embed addresses/hosts this button's data-* attributes name
    // explicitly — the only DOM source that may authorize a
    // rotated embed host for this play (server-data). href/title
    // are not data-* and never authorize anything.
    final embedUrls = <String>[];
    final embedHosts = <String>[];
    for (final entry in attrs.entries) {
      if (!entry.key.startsWith('data-')) continue;
      final value = entry.value.replaceAll('&amp;', '&').trim();
      for (final match in RegExp(
        r'''(?:https:)?//[^\s"'<>)]+''',
      ).allMatches(value)) {
        var url = match.group(0)!;
        if (url.startsWith('//')) url = 'https:$url';
        if (!embedUrls.contains(url)) embedUrls.add(url);
      }
      if (RegExp(
        r'^data-(host|domain|embed-host|player-host)$',
      ).hasMatch(entry.key)) {
        final host = value.toLowerCase();
        if (verificationIsPlausibleEmbedHost(host) &&
            !embedHosts.contains(host)) {
          embedHosts.add(host);
        }
      }
    }
    out.add(
      VerificationServerButton(
        name: name,
        key: key,
        elementIndex: (row['index'] as num?)?.toInt() ?? -1,
        selected: row['selected'] == true,
        embedUrls: embedUrls,
        embedHosts: embedHosts,
        dataLink: attrs['data-link']?.trim() ?? '',
      ),
    );
    if (out.length >= maxVerificationEmbedLines) break;
  }
  return out;
}

/// Click order for the SERVER row: the selected button first (its
/// line is the site's default), then the rest in DOM order. With no
/// selection marked, DOM order stands (first button first).
List<VerificationServerButton> verificationServerClickOrder(
  List<VerificationServerButton> buttons,
) {
  return [
    ...buttons.where((b) => b.selected),
    ...buttons.where((b) => !b.selected),
  ];
}

/// Diagnosis-safe SERVER summary, e.g.
/// `servers=EVS,VAS,ST,VOE,LUC clicked=EVS lines=1`. Names are
/// re-sanitized here so no caller can smuggle a full URL, query or
/// cookie into the log Chen sends back.
String verificationServerDiagnostic({
  required Iterable<String> servers,
  required Iterable<String> clicked,
  required int lines,
}) {
  String names(Iterable<String> values) {
    final seen = <String>{};
    final labels = <String>[];
    for (final value in values) {
      final label = _verificationServerLabel(value);
      if (label.isNotEmpty && seen.add(label)) labels.add(label);
    }
    return labels.isEmpty ? '-' : labels.join(',');
  }

  return 'servers=${names(servers)} clicked=${names(clicked)} lines=$lines';
}

/// Embed addresses inside a SERVER click's AJAX response text:
/// iframe sources, embed/player/stream URLs, JSON url/embed/src
/// fields, data-* attribute values and src/url assignments,
/// escaped-slash form included — a rotated embed host's path need
/// not be player-shaped (Chen 2026-12-20 18:44), so the response
/// shape that names it is what counts. This is the Dart mirror of
/// the guard script's fetch/XHR response scan. Ad hosts are kept
/// in the result so the caller can log them blocked; they are
/// never authorized and never lines
/// ([VerificationEmbedAuthorization], [verificationIsEmbedLine]).
List<String> verificationEmbedUrlsIn(String text, {String baseUrl = ''}) {
  final flat = text
      .replaceAll(r'\/', '/')
      .replaceAll(r'\"', '"')
      .replaceAll(r"\'", "'")
      .replaceAll('&amp;', '&');
  final base = Uri.tryParse(baseUrl);
  final seen = <String>{};
  final out = <String>[];
  void add(String raw) {
    var value = raw.trim();
    if (value.isEmpty || value == 'about:blank') return;
    if (value.startsWith('//')) value = 'https:$value';
    final resolved = base?.resolve(value).toString() ?? value;
    if (!resolved.startsWith('https://')) return;
    if (seen.add(resolved)) out.add(resolved);
  }

  for (final pattern in [
    // Iframe markup in the answer.
    r'''<iframe[^>]+(?:src|data-src|data-embed|data-player|data-url)\s*=\s*["']([^"']+)["']''',
    // JSON fields naming the embed address.
    r'''"(?:url|embed|player|src|link|href|iframe|video)"\s*:\s*"(https?://[^"]+)"''',
    // data-* attributes / href in an HTML fragment answer.
    r'''(?:data-[a-z-]+|href)\s*=\s*["'](https?://[^"']+)["']''',
    // JS assignment building the player (iframe.src = "…").
    r'''(?:src|url|embed|player)\s*[:=]\s*["'](https?://[^"']+)["']''',
  ]) {
    for (final match in RegExp(
      pattern,
      caseSensitive: false,
    ).allMatches(flat)) {
      add(match.group(1)!);
    }
  }
  for (final match in RegExp(
    r'''https?://[^"'\s<>]+/(?:embed|player|stream|v\d+-player)[^"'\s<>]*''',
    caseSensitive: false,
  ).allMatches(flat)) {
    add(match.group(0)!);
  }
  return out;
}

/// Detail-collection timing (350ms polls). A detail page with no
/// SERVER buttons, no lines and no challenge fails fast instead of
/// empty-waiting ~21s (Chen 2026-12-20 log): once the target page
/// itself is settled (readyState complete on the detail address)
/// for a few polls, or at a hard ~9.8s cap while it never settles.
/// With buttons, each click gets a bounded wait and the whole
/// collection a bounded budget; a real challenge is exempt (the
/// user needs time to complete it personally).
const verificationDetailPollMs = 350;
const verificationDetailNoServerSettledPolls = 3;
const verificationDetailNoServerMinPolls = 12;
const verificationDetailNoServerMaxPolls = 28;
const verificationServerWaitPolls = 8;
const verificationServerSettlePolls = 2;
const verificationDetailCollectMaxPolls = 64;

bool verificationDetailNoServerFastFail({
  required int effectivePolls,
  required int settledPolls,
  required bool hasServers,
  required bool hasLines,
  required bool challenge,
}) {
  if (hasServers || hasLines || challenge) return false;
  if (effectivePolls >= verificationDetailNoServerMaxPolls) return true;
  return effectivePolls >= verificationDetailNoServerMinPolls &&
      settledPolls >= verificationDetailNoServerSettledPolls;
}

/// A clicked SERVER button is done waiting when a new line arrived
/// and held stable briefly, or when its bounded wait expires — the
/// cycle then moves to the next server instead of stalling.
bool verificationServerWaitDone({
  required int waitPolls,
  required int newLines,
  required int settlePolls,
}) {
  if (waitPolls >= verificationServerWaitPolls) return true;
  return newLines > 0 && settlePolls >= verificationServerSettlePolls;
}

/// Delay before one detail-collection poll. javrate's first
/// poll runs at once: the detail navigation already completed
/// (or was already loaded) before collection starts, so the
/// fixed 350ms only postpones the first extraction on the
/// ~30s signed-window clock. Every other source (Jable
/// included) and every later poll keep 350ms exactly.
int verificationDetailPollDelayMs(String sourceId, int attempt) =>
    sourceId == 'javrate' && attempt == 0 ? 0 : verificationDetailPollMs;

/// Whether supjav detail collection is already done without
/// clicking any SERVER button: every discovered button is an
/// evidenced server carrying a hex data-link, so its ?c= jump
/// and ?l= fallback lines are already queued deterministically
/// (verificationSupjavServerJumpUrl/LineUrl), and the button
/// set has held stable across polls (page settled, or a longer
/// stability run while ads keep readyState busy). The count is
/// whatever this title carries — 4 on some works, 5 on others,
/// 1 would do — never a fixed list to wait for; resolve then
/// tries each queued server in click order (selected first).
/// Clicking every button first only burned the detail budget
/// (click + >=3 wait polls each, extraction-bound) before any
/// line resolved, and a later click could replace the player
/// iframe / churn attribution. Buttons without a hex token
/// (unknown label, non-hex or missing data-link) keep the
/// click cycle: their line is not yet proven to exist.
bool verificationSupjavServerCollectDone({
  required String sourceId,
  required List<VerificationServerButton> buttons,
  required int stablePolls,
  required bool pageSettled,
  required bool challenge,
}) {
  if (sourceId != 'supjav' || challenge || buttons.isEmpty) return false;
  if (!((pageSettled && stablePolls >= 2) || stablePolls >= 4)) {
    return false;
  }
  return buttons.every(
    (b) => verificationSupjavServerJumpUrl(b.name, b.dataLink).isNotEmpty,
  );
}

/// Generic verification sources (GetAV/huaduys/javrate/xo/5lxtv/
/// ppnix): the detail page's own player often loads its stream
/// only after its play icon is clicked (GetAV playback error,
/// Chen 2026-12-21 — no SERVER row, no stream in the page, fast
/// fail). Bounded play-icon activation on the detail page itself,
/// spaced across polls, never on Jable (verified path, untouched)
/// or supjav (its own SERVER-click flow). The captured stream
/// still goes to the DTV player; the web player is only how the
/// stream is obtained.
bool verificationDetailPlayClickDue({
  required String sourceId,
  required bool onDetailPage,
  required bool challenge,
  required bool hasServers,
  required bool hasLines,
  required int attempts,
  required int effectivePolls,
  required int lastAttemptPoll,
}) {
  if (sourceId == 'jable' || sourceId == 'supjav') return false;
  if (!onDetailPage || challenge || hasServers || hasLines) return false;
  if (attempts >= 3) return false;
  if (effectivePolls < 4) return false;
  return lastAttemptPoll < 0 || effectivePolls - lastAttemptPoll >= 4;
}

/// Whether an extraction payload is the detail page we navigated to
/// (same last path segment), not the previous catalog page still
/// showing while navigation commits. Canonical redirects that keep
/// the work slug still match.
/// Stream candidate score: the main feature over previews.
/// Detail pages carry preview/sample mp4s (related titles, hover
/// previews) beside the real stream, and first-in-HTML won, so
/// every poster played the same low-resolution preview (Chen
/// 2026-12-20, supjav and Jable alike). m3u8 (the player's own
/// playlist, mpv picks its highest variant) beats mp4, preview/
/// sample/trailer shapes are penalized hard, and an explicit
/// resolution in the address breaks ties upward.
/// Ad-shaped stream address (pre-roll / VAST / promo playlist):
/// GetAV playback kept landing on advertising (Chen 2026-12-21)
/// because the ad playlist is a perfectly valid m3u8 that
/// outranked or preceded the feature. Path/query tokens only,
/// so a feature CDN path merely containing the letters inside a
/// hash does not match.
bool verificationIsAdStreamUrl(String url) {
  final uri = Uri.tryParse(url);
  if (uri == null) return false;
  final text = Uri.decodeFull('${uri.path}?${uri.query}').toLowerCase();
  return RegExp(
    r'(^|[/_\-.])(ads?|adserver|vast|vpaid|preroll|pre-roll|promo|'
    r'banner|popunder|commercial|sponsor|preview|sample|trailer|'
    r'teaser)([/_\-.]|$)',
  ).hasMatch(text);
}

int verificationStreamScore(String url) {
  final lower = url.toLowerCase();
  var score = 0;
  if (verificationIsAdStreamUrl(url)) score -= 500;
  if (lower.contains('.m3u8')) score += 100;
  // GetAV .txt HLS feature playlist ranks as a playlist, not
  // below an ambient preview mp4.
  if (verificationIsTxtPlaylistUrl(url)) score += 100;
  if (lower.contains('.mpd')) score += 50;
  if (RegExp(r'preview|sample|trailer|teaser|thumb').hasMatch(lower)) {
    score -= 200;
  }
  if (lower.contains('master')) score += 20;
  for (final res in const [2160, 1440, 1080, 720, 576, 480, 360, 240]) {
    if (lower.contains('$res')) {
      score += res ~/ 100;
      break;
    }
  }
  return score;
}

/// [streams] best-first by [verificationStreamScore], stable for
/// equal scores so page order still decides among equals.
List<String> verificationRankedStreams(List<String> streams) {
  final indexed = streams.indexed.toList()
    ..sort((a, b) {
      final byScore = verificationStreamScore(
        b.$2,
      ).compareTo(verificationStreamScore(a.$2));
      return byScore != 0 ? byScore : a.$1.compareTo(b.$1);
    });
  return [for (final e in indexed) e.$2];
}

bool verificationDetailPageMatches(String detailUrl, String pageUrl) {
  final detail = Uri.tryParse(detailUrl);
  final page = Uri.tryParse(pageUrl);
  if (detail == null || page == null) return false;
  String slug(Uri uri) {
    final segments = uri.pathSegments.where((e) => e.isNotEmpty).toList();
    return segments.isEmpty ? '' : segments.last.toLowerCase();
  }

  final value = slug(detail);
  final pageSlug = slug(page);
  if (value.isEmpty || pageSlug.isEmpty) return false;
  if (pageSlug == value) return true;
  // Canonical redirects may restyle the slug (479962.html <->
  // 479962); the stem must still be the same title id.
  String stem(String v) => v.replaceAll(RegExp(r'\.(html?|php)$'), '');
  return stem(pageSlug) == stem(value);
}

/// Global monotonic resolve generation (Chen 2026-12-20 log: every
/// play logged gen=1). The counter must outlive any single catalog /
/// resolve widget and be shared across sources: a fresh widget per
/// play restarted at 1, so a late capture from the previous title
/// (Jable edge-hls) carried a "matching" generation into the next
/// Jable play and even into supjav. Static/top-level, only ever
/// increments; guard rid is compared against it and any older (or
/// untagged rid=0) report is rejected as stale-gen.
int _verificationResolveGenerationCounter = 0;
int verificationNextResolveGeneration() =>
    ++_verificationResolveGenerationCounter;
int get verificationCurrentResolveGeneration =>
    _verificationResolveGenerationCounter;

/// Slug stem of a detail address (`dsod-169`, `479962` from
/// `479962.html`): the identity a captured stream must bind to.
String verificationDetailSlug(String detailUrl) {
  final uri = Uri.tryParse(detailUrl);
  if (uri == null) return '';
  final segments = uri.pathSegments.where((e) => e.isNotEmpty).toList();
  if (segments.isEmpty) return '';
  return segments.last.toLowerCase().replaceAll(RegExp(r'\.(html?|php)$'), '');
}

/// 番號-shaped identity tokens in an address (`abc-123` ->
/// `abc123`), from path/query only. GetAV detail pages carry two
/// player-shaped lines (Chen 2026-12-21 log: candidates=2 lines=2)
/// and the stream that played was the wrong film: a line/stream
/// naming a DIFFERENT 番號 than this title's slug is another
/// title's, however player-shaped it is. Scoped to GetAV — other
/// sources' slug shapes differ and Jable/supjav identity rules
/// are already verified and must not move.
Set<String> verificationSlugTokensInUrl(String url) {
  final uri = Uri.tryParse(url);
  if (uri == null) return const {};
  final tokens = <String>{};
  // Quality/shape words that ride CDN paths as letters+digits
  // (raw1080, hls720, video123) are not 番號.
  const shapeWords = {
    'raw',
    'uc',
    'hls',
    'dash',
    'video',
    'movie',
    'player',
    'stream',
    'cover',
    'image',
    'images',
    'thumb',
    'preview',
    'sample',
    'trailer',
    'seg',
    'segment',
    'index',
    'master',
    'playlist',
    'media',
    'file',
    'cdn',
    'static',
    'upload',
    'uploads',
    'content',
    'play',
    'watch',
    'embed',
    'source',
    'sources',
    'delivery',
    'deliveries',
    'quality',
    'full',
    'main',
    'part',
    'episode',
    'season',
    'page',
    'detail',
    'assets',
    'public',
    'private',
    'secure',
    'token',
    'auth',
    'signed',
    'hash',
    'data',
    'storage',
    'edge',
    'cache',
    'proxy',
    'node',
    'server',
    'site',
    'web',
    'app',
    'mobile',
    'hd',
    'fhd',
    'uhd',
    'av',
    'jav',
    'uncensored',
    'censored',
    'subtitle',
    'chinese',
    'japanese',
    'english',
    'korean',
    'amateur',
    'studio',
    'label',
    'series',
    'actor',
    'actress',
    'genre',
    'category',
    'tag',
    'search',
    'home',
    'latest',
    'popular',
    'ranking',
    'top',
    'new',
    'hot',
    'best',
    'free',
    'premium',
    'vip',
    'member',
    'user',
    'admin',
    'system',
    'default',
    'other',
    'temp',
    'test',
    'demo',
    'release',
    'version',
    'build',
    'dist',
    'src',
    'lib',
    'core',
    'common',
    'shared',
    'global',
    'local',
    'remote',
    'internal',
    'external',
    'backup',
    'archive',
    'old',
  };
  // Hyphenated 番號 anywhere in the path (player/xyz-999,
  // cover/ABC-123_hash.jpg): bounded by non-alphanumerics so a
  // hash that merely contains letters+digits never matches.
  final path = Uri.decodeFull(uri.path).toLowerCase();
  for (final match in RegExp(
    r'(?<![a-z0-9])([a-z]{2,10})-(\d{2,5})(?![0-9])',
  ).allMatches(path)) {
    if (!shapeWords.contains(match.group(1))) {
      tokens.add('${match.group(1)}${match.group(2)}');
    }
  }
  // Unhyphenated 番號 only as a whole path segment (or segment
  // stem): a CDN token segment mixing letters and digits
  // (x7k9p2, ab12cd34) or a query token (?token=ab12345) is not
  // a 番號 and must not false-kill this title's own stream.
  for (final segment in uri.pathSegments) {
    final stem = Uri.decodeFull(
      segment,
    ).toLowerCase().replaceAll(RegExp(r'\.[a-z0-9]{2,5}$'), '');
    final match = RegExp(r'^([a-z]{2,10})(\d{2,5})$').firstMatch(stem);
    if (match != null && !shapeWords.contains(match.group(1))) {
      tokens.add('${match.group(1)}${match.group(2)}');
    }
  }
  return tokens;
}

/// MacCMS work id named by an address (huaduys): detail
/// `/voddetail101.html` / `/vod/detail/id/101`, play
/// `/vodplay/101-1-1.html` / `/vod/play/id/101/...`, and the
/// `?m=vod-play-id-101` query shape. '' when the address names
/// no work (catalog, CDN stream, generic page).
String verificationHuaduysWorkId(String url) {
  final uri = Uri.tryParse(url);
  if (uri == null) return '';
  final path = uri.path.toLowerCase();
  for (final pattern in [
    RegExp(r'/voddetail/?(\d+)'),
    RegExp(r'/vod/detail/id/(\d+)'),
    RegExp(r'/vodplay/(\d+)'),
    RegExp(r'/vod/play/id/(\d+)'),
  ]) {
    final match = pattern.firstMatch(path);
    if (match != null) return match.group(1)!;
  }
  final query = uri.query.toLowerCase();
  final queryMatch = RegExp(
    r'm=vod-(?:play|detail)-id-(\d+)',
  ).firstMatch(query);
  return queryMatch?.group(1) ?? '';
}

/// Whether a huaduys address is bound to the selected work:
/// it must name the same MacCMS work id as the detail address.
/// An address naming a different id is another work's play page
/// (related/熱門推薦 anchors harvested beside the work's own
/// lines played the same featured film for every poster, Chen
/// #2986); an address naming no id proves nothing either way
/// and is judged by capture provenance instead.
bool verificationHuaduysBoundToWork({
  required String url,
  required String detailUrl,
}) {
  final workId = verificationHuaduysWorkId(detailUrl);
  if (workId.isEmpty) return true;
  final named = verificationHuaduysWorkId(url);
  return named.isEmpty || named == workId;
}

/// huaduys streams extracted from page HTML: only the MacCMS
/// player config (`player_aaaa`/`player_data`) whose own `id`
/// field names the selected work is bound to it. The flat HTML
/// scan also finds the fixed ambient/preview/related streams
/// every detail and play page carries, and ranking those by
/// shape opened the same stream for title after title (Chen
/// #2986 串片）. On a play page already bound by its address
/// ([pageBound]) a config without an id field is that page's
/// player and counts; on the detail page it proves nothing.
/// [playerStreams] rows are `{id, url}` from the extraction
/// script. No bound config stream = no stream here; the
/// id-bound play line's navigation capture is the fallback,
/// and formal failure beats playing another work.
List<String> verificationHuaduysBoundStreams({
  required Iterable<Object?> playerStreams,
  required String detailUrl,
  required bool pageBound,
}) {
  final workId = verificationHuaduysWorkId(detailUrl);
  final out = <String>[];
  for (final row in playerStreams) {
    if (row is! Map) continue;
    final url = '${row['url'] ?? ''}'.trim();
    if (!url.startsWith('http')) continue;
    final configId = '${row['id'] ?? ''}'.trim();
    final bound =
        workId.isNotEmpty && configId == workId ||
        (configId.isEmpty && pageBound);
    if (bound && !out.contains(url)) out.add(url);
  }
  return out;
}

/// Why a line/stream address fails identity for the selected
/// work, or null when it may belong to this title. GetAV: a
/// different 番號 token (the token list rides the log so a false
/// kill is distinguishable from a genuine wrong-film capture).
/// huaduys: a different MacCMS work id.
String? verificationLineIdentityReason({
  required String sourceId,
  required String url,
  required String detailUrl,
}) {
  if (sourceId == 'huaduys') {
    if (verificationHuaduysBoundToWork(url: url, detailUrl: detailUrl)) {
      return null;
    }
    return 'wrong-work id=${verificationHuaduysWorkId(url)} '
        'work=${verificationHuaduysWorkId(detailUrl)}';
  }
  if (sourceId != 'getav') return null;
  // Only a real detail address (/videos/<slug>) binds identity;
  // an embed address passed as the base proves nothing.
  if (!Uri.decodeFull(detailUrl).toLowerCase().contains('/videos/')) {
    return null;
  }
  final slug = verificationDetailSlug(detailUrl).replaceAll('-', '');
  if (!RegExp(r'^[a-z]{2,10}\d{2,5}$').hasMatch(slug)) return null;
  final tokens = verificationSlugTokensInUrl(url);
  if (tokens.isEmpty || tokens.contains(slug)) return null;
  final shown = tokens.take(4).join(',');
  return 'wrong-slug tokens=$shown slug=$slug';
}

/// Whether a GetAV line/stream address may belong to this title:
/// it must not name a different 番號 while naming none of this
/// title's. Addresses with no 番號 token (CDN library ids, hashes)
/// pass here — they are bound by capture provenance instead
/// (activation-bound capture, see verificationWeakCaptureHeld).
bool verificationLineIdentityOk({
  required String sourceId,
  required String url,
  required String detailUrl,
}) =>
    verificationLineIdentityReason(
      sourceId: sourceId,
      url: url,
      detailUrl: detailUrl,
    ) ==
    null;

/// Preferred GetAV feature stream from the detail API payload
/// (reference implementations, 2026-12-19 measured: the public
/// /api/movies/<番號> answer carries videoSources — also seen
/// as deliveries — typed raw_1080p/720p/480p/4k and uc-u_*
/// AI去碼 variants, HLS playlists often .txt-suffixed, which
/// the generic .m3u8/.mp4 capture scan never sees; that is
/// why only the ambient preview mp4 ever captured). The
/// previewVideoUrl field is a trailer and is never taken:
/// with no full source this returns '' and resolution fails
/// formally instead of playing a preview. Raw (original)
/// sources beat AI去碼 ones; 1080p beats 4K (bandwidth on TV)
/// unless it is the only raw source.
List<String> verificationGetavRankedStreams(
  Object? payload, {
  String baseUrl = 'https://getav.net',
}) {
  final found = <(String, String)>[];
  void walk(Object? node, String key) {
    if (node is Map) {
      final type = '${node['type'] ?? node['quality'] ?? node['label'] ?? ''}'
          .toLowerCase();
      var url = '${node['url'] ?? node['src'] ?? node['file'] ?? ''}'.trim();
      if (url.startsWith('//')) url = 'https:$url';
      if (url.startsWith('/')) {
        url = Uri.tryParse(baseUrl)?.resolve(url).toString() ?? url;
      }
      if (url.startsWith('http') &&
          key != 'previewVideoUrl' &&
          !url.toLowerCase().contains('preview')) {
        found.add((type, url));
      }
      node.forEach((k, v) {
        if ('$k' != 'previewVideoUrl') walk(v, '$k');
      });
    } else if (node is List) {
      for (final item in node) {
        walk(item, key);
      }
    }
  }

  walk(payload, '');
  int rank(String type) {
    const order = [
      'raw_1080p',
      'raw_720p',
      'raw_4k',
      'raw_480p',
      'raw_240p',
      'uc-u_1080p',
      'uc-u_720p',
      'uc-u_4k',
      'uc-u_480p',
    ];
    final i = order.indexOf(type);
    if (i >= 0) return i;
    if (type.startsWith('raw')) return 20;
    if (type.startsWith('uc')) return 30;
    return 40;
  }

  final indexed = found.indexed.toList()
    ..sort((a, b) {
      final byRank = rank(a.$2.$1).compareTo(rank(b.$2.$1));
      return byRank != 0 ? byRank : a.$1.compareTo(b.$1);
    });
  final seen = <String>{};
  return [
    for (final e in indexed)
      if (seen.add(e.$2.$2)) e.$2.$2,
  ];
}

String verificationGetavPreferredStream(Object? payload) {
  final ranked = verificationGetavRankedStreams(payload);
  return ranked.isEmpty ? '' : ranked.first;
}

/// GetAV catalog entry must not freeze on the first >=3 cards
/// while the RSC localImg posters are still streaming in: a
/// grid with more than a twentieth of its posters still
/// missing waits a bounded number of extra polls (scroll
/// wakes lazy grids) before entering as-is. The old
/// half-covered floor entered at once with a third of the
/// grid coverless (Chen #2993: 有碼多部無海報）, and the
/// nine-tenths floor still entered with several 無碼 posters
/// outstanding on a full page (Chen 2026-12-22); the wait
/// bound keeps a genuinely coverless work from delaying
/// entry beyond a few polls.
bool verificationGetavPosterWait({
  required String sourceId,
  required int itemCount,
  required int withCover,
  required int waits,
}) =>
    sourceId == 'getav' &&
    itemCount >= 3 &&
    withCover * 20 < itemCount * 19 &&
    waits < 6;

/// supjav catalog poster wait (round11-B: 部分海報無法
/// 顯示）: supjav had no equivalent of the GetAV wait, so
/// the first extraction that read cards froze the grid
/// while lazy posters below the fold had neither loaded
/// (capture misses them) nor resolved their data-src in
/// the unscrolled hidden WebView. A grid with more than a
/// tenth of its posters missing waits a bounded number of
/// extra polls, scrolling to wake lazy loading, then
/// enters as-is. Jable acceptance stays untouched.
bool verificationSupjavPosterWait({
  required String sourceId,
  required int itemCount,
  required int withCover,
  required int waits,
}) =>
    sourceId == 'supjav' &&
    itemCount >= 3 &&
    withCover * 10 < itemCount * 9 &&
    waits < 6;

/// Identity of one extracted catalog page for stability
/// judging: every work address plus how many carry a poster,
/// so a grid still streaming cards or RSC posters in reads
/// as changing, never as settled.
String verificationCatalogSignature(List<VerificationCard> items) =>
    '${items.length}|${items.where((c) => c.cover.isNotEmpty).length}|'
    // Captured-poster count too (round12-B): cover addresses
    // settle long before below-fold lazy images load and
    // capture, and a signature blind to captures accepted
    // the page while its site-hosted 無碼 posters — the ones
    // native download cannot fetch — were still uncaptured.
    '${items.where((c) => c.coverData.isNotEmpty).length}|'
    '${items.map((c) => c.url).join(',')}';

/// GetAV pages must settle before they are accepted: the
/// first extraction that reads >=3 cards (or, on 載入更多，
/// the first with any new card) is a partial snapshot while
/// the grid/RSC stream is still landing, and accepting it
/// froze an incomplete 有碼 count with coverless cards —
/// pagination then advanced past works never shown
/// (Chen #2993). Two consecutive identical signatures prove
/// the page landed; the attempt bound still accepts a page
/// that never settles instead of waiting forever. Scoped to
/// GetAV; Jable/supjav acceptance is device-verified.
bool verificationGetavStableWait({
  required String sourceId,
  required int stablePolls,
  required int attempt,
  required int maxAttempt,
}) => sourceId == 'getav' && stablePolls < 2 && attempt < maxAttempt;

/// Poster-bytes fetch (capFetch) still in flight at a catalog
/// finalization point: the bound site-hosted cover addresses
/// already read as covered (withCover counts an address), so
/// entry / category accept / append accepted the page while
/// the in-page fetches that produce the displayable bytes
/// were still pending, and the bytes landing afterwards had
/// no extraction poll left to ride (Chen log: matched=40
/// withCover=40 captured=0 withData=0). While fetches are
/// pending the finalization waits a bounded number of extra
/// polls — never indefinitely: a fetch that never lands
/// still accepts the page as-is, address path standing.
/// Scoped to GetAV; Jable/shise acceptance is untouched.
bool verificationGetavCapFetchWait({
  required String sourceId,
  required int pending,
  required int waits,
  required int maxWaits,
}) => sourceId == 'getav' && pending > 0 && waits < maxWaits;

/// In-flight capFetch count from one extraction's posterDiag
/// (0 when the payload carries none: older page, other
/// source, or every fetch already settled).
int verificationCapFetchPending(Map<String, dynamic>? data) {
  final diag = data?['posterDiag'];
  if (diag is Map) {
    final value = diag['capFetchPending'];
    if (value is num) return value.toInt();
  }
  return 0;
}

/// GetAV entry auto-refresh (#2986 先載入舊圖要手動重新整理）:
/// the seed is the /zh-TW landing page, whose cards are not the
/// selected category's listing （有碼 chip over landing posters).
/// Entering on the landing extraction showed those old posters
/// until Chen refreshed by hand, which loaded the category.
/// When the extracted page is not the selected category listing
/// (path, plus the AI去碼 source=uc query identity), entry must
/// load that category automatically instead of entering with
/// landing cards. Scoped to GetAV; Jable/supjav entry is
/// device-verified and untouched.
bool verificationGetavEntryNeedsCategoryLoad({
  required String sourceId,
  required String pageUrl,
  required String categoryUrl,
}) {
  if (sourceId != 'getav') return false;
  final page = Uri.tryParse(pageUrl);
  final category = Uri.tryParse(categoryUrl);
  if (page == null || category == null) return false;
  String normPath(String path) => path.length > 1 && path.endsWith('/')
      ? path.substring(0, path.length - 1)
      : path;
  if (normPath(page.path) != normPath(category.path)) return true;
  return (page.queryParameters['source'] ?? '') !=
      (category.queryParameters['source'] ?? '');
}

/// A GetAV stream captured ambiently on the detail page (autoplay
/// preview / related / ad fetch) while two or more player lines
/// compete is weak identity: the first fetch to land played the
/// wrong film (Chen 2026-12-21). It is held — never auto-played —
/// until an activation-bound capture (detail play-icon click, or
/// capture inside a collected line) proves which film it is.
/// Even one collected line is a competing identity: with the
/// old two-line floor an ambient ad capture auto-played whenever
/// only the real player line had been collected (Chen
/// 2026-12-21: GetAV playback was advertising).
bool verificationWeakCaptureHeld({
  required String sourceId,
  required bool bound,
  required int lineCount,
}) =>
    // Any unbound GetAV capture is weak, line count or not:
    // Chen's 2026-12-21 log played a very short non-feature
    // almost immediately, before lines were even counted.
    // Only an activation-bound capture or a collected line's
    // own stream may play; if neither proves the feature,
    // resolution fails formally instead of playing a preview.
    sourceId == 'getav' && !bound;

/// javrate's detail page carries its playlist address in the
/// initial HTML, and the guard's DOM scan captures it before
/// the player is ever activated — but that unsigned address
/// answers mpv with HTTP 403 (Chen 2026-12-21 log: every
/// javrate play opened the DOM-captured playlist and failed
/// demuxer_open, then recovery re-resolve had no valid URL).
/// The site's own player only obtains a playable address
/// (signed / authorized for this session) when it is
/// activated, so an unbound DOM capture on javrate is held
/// while the detail play icon is pressed and the player's
/// own network capture (fetch/XHR/performance, bound to the
/// click) replaces it. Other sources keep their capture
/// flow exactly; a bound javrate capture plays at once.
bool verificationActivationCaptureRequired({
  required String sourceId,
  required bool bound,
  required String origin,
}) =>
    // Any unbound javrate capture (DOM playlist or ambient
    // fetch): the ad capture that played first on Chen's
    // device arrived by XHR after the click and read as
    // bound by timing alone; ad provenance is rejected in
    // the guard, and everything else unbound waits for the
    // activated player's own capture.
    sourceId == 'javrate' && !bound;

/// Headers mpv sends for a verification source's stream.
/// javrate's stream CDN is cross-origin from the detail
/// page, so the browser player sends an origin-only Referer
/// (strict-origin-when-cross-origin), never the full detail
/// address the old plan sent; mirror the browser exactly.
/// Other generic sources keep Referer + Origin, and
/// Jable/supjav keep their verified header set (no Origin).
Map<String, String> verificationPlaybackHeaders({
  required String sourceId,
  required String referer,
  required String userAgent,
}) {
  final refererUri = Uri.tryParse(referer);
  final origin = refererUri != null && refererUri.host.isNotEmpty
      ? '${refererUri.scheme}://${refererUri.host}'
      : '';
  if (sourceId == 'javrate' && origin.isNotEmpty) {
    return {'Referer': '$origin/', 'User-Agent': userAgent, 'Origin': origin};
  }
  return {
    'Referer': referer,
    'User-Agent': userAgent,
    if (sourceId != 'jable' && sourceId != 'supjav' && origin.isNotEmpty)
      'Origin': origin,
  };
}

/// Header variants probed, in order, for a javrate stream.
/// Reference structure (Vashiel/repository.adulthideout
/// javrate.py, GPL — facts only): the player page is fetched
/// with the detail page as Referer, the stream it names is
/// then requested with the FULL player-page address as
/// Referer, Accept: */*, and no Origin. That shape is first
/// now: the old order probed only the origin-only Referer +
/// Origin shape inside the ~30s signed window
/// (probeVariantLimit: 1), and a bound stream whose probe
/// failed inconclusively opened in mpv with that same
/// unproven shape — if the CDN policy-checks the full
/// player Referer or refuses Origin, both probe and mpv
/// 403'd and no valid playback URL ever resulted. The
/// browser cross-origin shape (origin-only Referer + Origin,
/// what hls.js sends) is second, then full+Origin, then
/// progressively bare sets, and finally the reference shape
/// without any cookie, so a cookie mismatch is
/// discriminable. The first variant the stream host answers
/// with a real playlist+segment wins for the mpv plan.
List<Map<String, String>> verificationJavrateHeaderVariants({
  required String referer,
  required String userAgent,
  String cookieHeader = '',
}) {
  final browserLike = verificationPlaybackHeaders(
    sourceId: 'javrate',
    referer: referer,
    userAgent: userAgent,
  );
  final origin = browserLike['Origin'] ?? '';
  // The WebView session cookie (harvested device-locally,
  // never logged) is part of the identity the site player
  // presented; segment 403s with a readable playlist are
  // exactly a session/header mismatch (Chen 2026-12-21).
  // Accept: */* is what both the browser player's fetch and
  // mpv/ffmpeg send; the Dart probe sent no Accept at all,
  // which made the probe stricter than either (Chen #2985:
  // 站方串流驗證未通過 before mpv ever saw the stream). The
  // accepted variant becomes the mpv plan, so the probe and
  // mpv present the identical header set.
  Map<String, String> withCookie(Map<String, String> base) => {
    ...base,
    'Accept': '*/*',
    'Accept-Language': 'en-US,en;q=0.9',
    if (cookieHeader.isNotEmpty) 'Cookie': cookieHeader,
  };
  // Reference shape: full player-page Referer, no Origin.
  final reference = {'Referer': referer, 'User-Agent': userAgent};
  final raw = [
    withCookie(reference),
    withCookie(browserLike),
    withCookie({
      'Referer': referer,
      'User-Agent': userAgent,
      if (origin.isNotEmpty) 'Origin': origin,
    }),
    withCookie({
      if (origin.isNotEmpty) 'Referer': '$origin/',
      'User-Agent': userAgent,
    }),
    withCookie({'User-Agent': userAgent}),
    if (cookieHeader.isNotEmpty)
      {...reference, 'Accept': '*/*', 'Accept-Language': 'en-US,en;q=0.9'},
  ];
  // Identical variants (empty cookie / empty origin collapse
  // several shapes) would only re-hammer the same host.
  final seen = <String>{};
  return [
    for (final variant in raw)
      if (seen.add(
        variant.entries.map((e) => '${e.key}=${e.value}').join('\n'),
      ))
        variant,
  ];
}

/// javrate's own player line: the detail page's v2-player
/// iframe (reference structure, Vashiel/repository.adulthideout
/// javrate.py, GPL — structure only: detail iframe -> v2-player
/// page -> the site's own stream, session/header bound to that
/// player page). It resolves BEFORE any other collected line
/// and before the detail-DOM playlist, which is the unsigned
/// address that answered mpv 403 (Chen #2979: still no valid
/// playback URL — the activation hold expired into that DOM
/// address and the v2-player line was never resolved at all).
bool verificationJavrateIsPlayerLine(String url) {
  final uri = Uri.tryParse(url);
  if (uri == null) return false;
  // The detail iframe is id="v2-player" but its address is
  // /player/v2?payload=… (reference structure, GPL/AGPL
  // parsers — facts only). Matching only the id-shaped
  // /v2-player segment meant the real line was never
  // recognized: no detail-frame authorization, no line
  // ordering, no player-page Referer, no redirect parent
  // (Chen #2993: still no valid playback URL). Legacy
  // /v\d+-player shapes stay recognized.
  return RegExp(
    r'(^|/)(v\d+-player|player/v\d+)(/|$|[-_])',
    caseSensitive: false,
  ).hasMatch(uri.path);
}

/// javrate line order: v2-player lines first (the site's own
/// player for THIS title), then the remaining player lines in
/// collection order. Stable within each group.
List<String> verificationJavrateLineOrder(List<String> lines) => [
  ...lines.where(verificationJavrateIsPlayerLine),
  ...lines.where((line) => !verificationJavrateIsPlayerLine(line)),
];

/// Whether one javrate header-probe variant proved a playable
/// stream: playlist AND (for HLS) a segment must answer with
/// the session/Referer/Origin mpv will present. A master
/// playlist whose variant/segment never answered (segment
/// status 0 = no segment was even reached) proves nothing —
/// the old probe accepted it and mpv failed demuxer_open.
/// Non-HLS (mp4) needs only its own 2xx.
bool verificationJavrateProbeAccepts({
  required int status,
  required bool playlist,
  required int segmentStatus,
  required bool isHls,
}) {
  if (status < 200 || status >= 300 || !playlist) return false;
  if (!isHls) return true;
  return segmentStatus >= 200 && segmentStatus < 300;
}

/// Failure class of one javrate probe variant, for the log
/// and for the bound-stream disposition below. Definitive
/// answers (the address is gone, the host is rate-limiting,
/// the playlist names no segment) are kept apart from
/// inconclusive ones (forbidden to the Dart probe's TLS
/// fingerprint, challenge HTML instead of a playlist,
/// timeout, network, 5xx): the file header records that a
/// cookie reused across a different TLS fingerprint earns
/// 403 "Just a moment", so a Dart-probe 403 does not prove
/// mpv — a different stack again, and the one that opened
/// javrate's playlist before the probe gate existed — will
/// be refused with the browser-like header set.
String verificationJavrateProbeClass({
  required String stage,
  required int status,
  required int segmentStatus,
  required String kind,
  String errorKind = '',
}) {
  if (errorKind.isNotEmpty) return errorKind;
  final stageStatus = stage == 'playlist' ? status : segmentStatus;
  if (stageStatus == 429) return 'rate-limited';
  if (stageStatus == 401 || stageStatus == 403) return 'forbidden';
  if (stageStatus == 404 || stageStatus == 410) return 'not-found';
  if (stageStatus >= 500) return 'server-error';
  if (stageStatus < 200 || stageStatus >= 300) {
    return stageStatus == 0 && kind == 'hls'
        ? 'no-segment'
        : 'http-$stageStatus';
  }
  // 2xx that still proved nothing playable.
  if (kind != 'hls') return 'not-hls';
  return segmentStatus == 0 ? 'no-segment' : 'not-hls';
}

/// What to do when every javrate header variant failed the
/// Dart probe. A stream bound to this title by the v2-player
/// line / activation capture (provenance already proven,
/// ad/preview already rejected) whose probe failures are all
/// inconclusive opens in mpv with the browser-like header
/// set: the probe is stricter than mpv there, and gating on
/// it guaranteed 0% playback (Chen #2985). Definitive
/// failure (gone / rate-limited / no segment) still fails
/// the line formally, and an unbound held DOM address never
/// opens unprobed — provenance is not relaxed.
String verificationJavrateProbeDisposition({
  required bool bound,
  required List<String> classes,
}) {
  if (!bound || classes.isEmpty) return 'fail';
  const definitive = {
    'not-found',
    'rate-limited',
    'no-segment',
    'short-preview',
  };
  if (classes.any(definitive.contains)) return 'fail';
  return 'open-bound-unprobed';
}

/// Final address after a redirect chain. Relative variant /
/// segment lines resolve against the address the playlist
/// actually landed on (signed CDN redirect), as mpv and the
/// browser resolve them — resolving against the pre-redirect
/// address sent the probe to the wrong host/path.
String verificationProbeFinalUrl(
  String original,
  Iterable<String> redirectLocations,
) {
  var url = original;
  for (final location in redirectLocations) {
    if (location.isEmpty) continue;
    url = Uri.parse(url).resolve(location).toString();
  }
  return url;
}

/// Cookie header after a response's Set-Cookie headers are
/// applied over [base] (same-name response cookie wins, an
/// empty value deletes). Dart's HttpClient keeps no cookie
/// jar, so the probe dropped the CDN token cookie the
/// playlist response set and its segment request 403'd,
/// where the browser and ffmpeg both replay it.
String verificationMergeCookieHeader(
  String base,
  Iterable<String> setCookieHeaders,
) {
  final cookies = <String, String>{};
  void apply(String pair) {
    final eq = pair.indexOf('=');
    if (eq <= 0) return;
    final name = pair.substring(0, eq).trim();
    final value = pair.substring(eq + 1).trim();
    if (name.isEmpty) return;
    if (value.isEmpty) {
      cookies.remove(name);
    } else {
      cookies[name] = value;
    }
  }

  for (final pair in base.split(';')) {
    apply(pair);
  }
  for (final header in setCookieHeaders) {
    apply(header.split(';').first);
  }
  return cookies.entries.map((e) => '${e.key}=${e.value}').join('; ');
}

/// What a probed stream body actually is, sniffed from the
/// body rather than the address shape: an HLS playlist
/// served from a non-.m3u8 signed address is still HLS (and
/// still owes a segment proof), and a direct media file
/// whose query happens to contain ".m3u8" is not a playlist
/// to reject. Challenge/error HTML is 'unknown'.
String verificationStreamBodyKind(String body, String contentType, String url) {
  if (body.contains('#EXTM3U')) return 'hls';
  final type = contentType.toLowerCase();
  if (type.startsWith('video/')) return 'direct';
  final path = Uri.tryParse(url)?.path.toLowerCase() ?? '';
  if (RegExp(r'\.(mp4|mkv|webm|mov|m4v)$').hasMatch(path) &&
      !type.contains('text/html')) {
    return 'direct';
  }
  return 'unknown';
}

/// Referer identity for a javrate bound capture: the
/// v2-player page that obtained the stream when a player
/// line was collected, never the detail page by default —
/// the detail Referer is the shape that earned mpv 403.
String verificationJavrateStreamReferer({
  required String detailUrl,
  Iterable<String> lines = const [],
}) {
  for (final line in lines) {
    if (verificationJavrateIsPlayerLine(line)) return line;
  }
  return detailUrl;
}

/// One named signed address from the player page, normalized
/// to the address the site's own player would request. The
/// page text carries it HTML-escaped (&amp;), JSON-escaped
/// (\/ and \u0026 separators — the old scan unescaped only
/// \/, so a \u0026-joined query reached the CDN as one
/// broken parameter and answered 403/404), protocol-relative
/// or path-relative (the old _stringList dropped anything
/// not starting with http). The signedUrl directory form
/// gains /playlist.m3u8 in the extraction scripts, where
/// the field identity is known — an extensionless
/// initialSignedUrl endpoint is kept exactly as named.
/// '' when nothing usable remains.
String verificationJavrateNormalizeSignedUrl(String raw, String baseUrl) {
  var value = raw
      .trim()
      .replaceAll('&amp;', '&')
      .replaceAll('&#38;', '&')
      .replaceAll(r'\/', '/')
      .replaceAll(RegExp(r'\\u0026', caseSensitive: false), '&')
      .replaceAll(RegExp(r'\\u002f', caseSensitive: false), '/');
  if (value.isEmpty) return '';
  if (value.startsWith('//')) value = 'https:$value';
  Uri? resolved;
  try {
    final base = Uri.tryParse(baseUrl);
    resolved = base == null ? Uri.tryParse(value) : base.resolve(value);
  } catch (_) {
    return '';
  }
  if (resolved == null ||
      (resolved.scheme != 'http' && resolved.scheme != 'https') ||
      resolved.host.isEmpty) {
    return '';
  }
  return resolved.toString();
}

/// Named signed addresses, normalized, deduplicated, order
/// preserved (initialSignedUrl first as extracted).
List<String> verificationJavrateSignedStreams(
  Iterable<Object?> raw,
  String baseUrl,
) {
  final out = <String>[];
  for (final value in raw) {
    final url = verificationJavrateNormalizeSignedUrl('$value', baseUrl);
    if (url.isNotEmpty && !out.contains(url)) out.add(url);
  }
  return out;
}

/// Generic-scan javrate streams ranked for probing: the
/// reference parser takes the first *.avking.xyz playlist
/// the player page names (structure fact only), so that
/// zone outranks ambient/related playlists elsewhere in the
/// page text; within each group the shared stream score
/// (m3u8 over mp4, preview shapes penalized) decides.
List<String> verificationJavrateRankedStreams(List<String> streams) {
  bool referenceZone(String url) {
    final host = Uri.tryParse(url)?.host.toLowerCase() ?? '';
    return host == 'avking.xyz' || host.endsWith('.avking.xyz');
  }

  final ranked = verificationRankedStreams(streams);
  return [
    ...ranked.where(referenceZone),
    ...ranked.where((url) => !referenceZone(url)),
  ];
}

/// After a javrate player line's fetch-parsed streams all
/// fail the probe, the line must still be navigated and its
/// play icon pressed: activation is what generates a fresh
/// signed address / bound capture. The old flow set
/// navigate=false on probe failure, so a stale, unsigned or
/// mis-extracted address in the player HTML killed the line
/// without the player ever running — the recurring
/// 未提供有效播放網址. Only an allowed player line that was
/// not already navigated qualifies; other sources and
/// ambient lines keep their exact flow.
bool verificationJavrateFetchProbeFallback({
  required String sourceId,
  required bool allowedLine,
  required bool navigatedFirst,
  required String embed,
}) =>
    sourceId == 'javrate' &&
    allowedLine &&
    !navigatedFirst &&
    verificationJavrateIsPlayerLine(embed);

/// Activation-hold expiry decision for javrate: with a
/// collected player line, resolve the line (detail -> iframe
/// -> player page -> bound capture) and keep the held DOM
/// address only as a last resort; without one, probe the held
/// address itself. Never open the held address unprobed.
String verificationJavrateHoldExpiry({required bool hasLines}) =>
    hasLines ? 'resolve-lines' : 'probe-held';

/// Bounded activation retries during the javrate hold: the
/// first click can land before the v2-player frame renders
/// (or on a poster overlay while the frame is cross-origin),
/// so re-press main page + same-origin frame at ~2s/~4s,
/// at most 3 clicks inside the ~7s hold.
bool verificationJavrateActivationRetryDue(int waitPolls) =>
    waitPolls == 6 || waitPolls == 12;

/// Polls the javrate activation hold waits for a bound
/// capture before expiring into line resolution / the
/// probed held address (20 x 350ms poll + extraction).
const verificationJavrateHoldPolls = 20;

/// Grace polls inside the hold once this title's v2-player
/// line is already collected and authorized: the line's
/// fetch-parse names the signed playlist at once (the
/// fetch-first chain), so waiting out the remaining hold
/// polls only delays that resolve. A bound capture inside
/// the grace still wins exactly as before; after it the
/// hold ends early into the same resolve-lines decision,
/// with the held DOM address kept as last resort and
/// navigate+activation still the fetch fallback. Without
/// a player line the full hold is unchanged.
// 1 poll (Chen 2026-12-23, still ~16s to play): the
// player line is already collected from this title's
// detail page and authorized for this play, and its
// fetch-first signed playlist is bound to that line —
// waiting further polls for a bound capture that usually
// never replaces the DOM address only delays the same
// resolve. A bound capture landing inside the first poll
// still wins exactly as before; without a player line the
// full 20-poll hold is unchanged, and navigate+activation
// remains the fallback when fetch-parse names no stream.
const verificationJavrateHoldGracePolls = 1;

/// Skip the activation press entirely when this title's
/// player line is already collected at the moment the
/// unbound DOM capture lands (round12-B ~16s parse): the
/// press (two JS round-trips) plus the grace poll only
/// waited for a bound capture that usually never replaces
/// the DOM address, while the collected line's fetch-parse
/// names the signed playlist independently of the iframe's
/// activation. The held DOM address stays the last resort
/// and navigate+activation remains the line fallback, so
/// no acceptance path is lost. Without a player line the
/// press and full hold run exactly as before.
bool verificationJavrateSkipActivationHold({
  required String sourceId,
  required bool bound,
  required bool hasPlayerLine,
}) => sourceId == 'javrate' && !bound && hasPlayerLine;

bool verificationJavrateHoldEarlyResolve({
  required String sourceId,
  required int activationWaitPolls,
  required bool bound,
  required bool hasPlayerLine,
}) =>
    sourceId == 'javrate' &&
    !bound &&
    hasPlayerLine &&
    activationWaitPolls >= verificationJavrateHoldGracePolls;

/// Fetch-parse result poll interval: the stash check is a
/// trivial JS read, and javrate's signed address expires
/// in ~30s, so its result is detected within 100ms
/// instead of 200ms. The attempt cap scales with the
/// interval, keeping the same total wait window.
int verificationFetchParsePollMs(String sourceId) =>
    sourceId == 'javrate' ? 100 : 200;

/// Delay before one fetch-parse stash poll. javrate's first
/// check runs at once (the fetch may already have landed
/// while the inject round-trip returned); later polls keep
/// the 100ms cadence and the same total window.
int verificationFetchParsePollDelayMs(String sourceId, int attempt) =>
    sourceId == 'javrate' && attempt == 0
    ? 0
    : verificationFetchParsePollMs(sourceId);

/// Fetch-parse stash poll cap. Other sources keep the shipped
/// 8s window (40 × 200ms). javrate's player-page fetch hung
/// the full window twice in Chen's 2026-12-23 log
/// (fetch-timeout 9163/8834ms, result=none; the stream then
/// arrived from the page's own XHR during the navigate stage
/// ~0.3s later, play-start at 9884/9563ms): waiting the whole
/// window for a fetch that names nothing only delays the
/// navigate/capture stage that actually plays. Halve javrate
/// to ~4s; a fetch landing inside 4s still wins exactly as
/// before, and the navigate fallback (with its capture and
/// play-click schedule) starts ~4s sooner.
int verificationFetchParseAttempts(String sourceId) => sourceId == 'javrate'
    ? 40
    : 40 * 200 ~/ verificationFetchParsePollMs(sourceId);

/// Wall-clock cap for the javrate fetch-parse wait on Windows
/// (Chen 2026-12-23: iOS ~6s to picture, Windows slower).
/// Windows log stage split: activate/iframe ~30-50ms,
/// hold-expired ~400ms, then fetch-timeout 8834-9163ms owned
/// almost the whole detail->play time, stream arriving via
/// page XHR ~0.3s after the timeout, probe ~800ms. Each
/// stash poll is a WebView2 JS round-trip, so a poll-count
/// window stretches well past its nominal length on Windows
/// while iOS polls return fast. Cap Windows javrate by wall
/// clock so the navigate/capture stage that actually plays
/// starts sooner; iOS keeps the shipped poll window exactly
/// (its ~6s is the floor reference, do not disturb). The
/// window is ~1.2s, not 2.5s: the navigate fallback (with
/// its capture and play-click schedule) exists and is the
/// stage that actually plays on Windows, so a fetch that
/// has not named a stream inside ~1.2s is only delaying it.
/// The deadline is enforced at every layer — inject
/// timeout, per-poll extract timeout taking the remaining
/// budget, and an in-page AbortController — because the
/// old 2.5s cap was checked only between polls while one
/// extract could block 6s and the fetch itself never
/// aborted.
int verificationFetchParseDeadlineMs(String sourceId, bool isWindows) =>
    sourceId == 'javrate' && isWindows ? 1200 : 0;

/// Timeout for one fetch-parse stash extract: the remaining
/// deadline budget when a wall-clock deadline runs (a fixed
/// 6s extract blew straight through the Windows javrate
/// cap), else the shipped 6s. Never below 1ms; the caller
/// breaks out once the deadline has passed.
int verificationFetchParseExtractTimeoutMs({
  required int deadlineMs,
  required int elapsedMs,
}) {
  if (deadlineMs <= 0) return 6000;
  final remaining = deadlineMs - elapsedMs;
  return remaining < 1 ? 1 : remaining;
}

/// Timeout for one JS round-trip inside the embed navigate
/// stage (DOM extract, play-icon click). javrate's stage
/// polls on a 150ms grid, but one wedged extract/click
/// blocked it for 6s / unboundedly on Windows; ~800ms
/// reads as a missed poll and the stage schedule (landing,
/// activation retries, capture) continues. Other sources
/// keep the shipped 6s extract exactly.
int verificationNavigateEmbedJsTimeoutMs(String sourceId) =>
    sourceId == 'javrate' ? 800 : 6000;

/// Whether a same-origin / navigate stage tick runs the
/// full DOM extraction. Ticks are 150ms; extraction every
/// 4th tick meant landing / player-DOM streams were only
/// seen on a 600ms grid. javrate extracts every 2nd tick
/// (300ms grid): the same stage windows, identity gates
/// and play-click schedule, seen up to 300ms sooner.
/// Other sources keep the shipped 600ms grid exactly.
bool verificationStageExtractDue(String sourceId, int tick) =>
    sourceId == 'javrate' ? tick % 2 == 1 : tick % 4 == 3;

/// Detail collection may end early for javrate once this
/// title's v2-player line is collected, the frame set has
/// held stable, and the detail page itself settled — with
/// no activation hold still owed. The player line is the
/// verified fetch-first chain; the generic stable break
/// (6+ polls, 3 stable) only waited for fallback lines a
/// settled page was no longer producing. Without a player
/// line, or while the hold is pending, collection keeps
/// its exact previous bounds.
bool verificationJavrateDetailCollectDone({
  required String sourceId,
  required int effectivePolls,
  required int stablePolls,
  required int settledPolls,
  required bool hasPlayerLine,
  required bool holdPending,
}) =>
    sourceId == 'javrate' &&
    hasPlayerLine &&
    !holdPending &&
    // One stable poll on a settled detail page: the player
    // line (the verified chain) is already collected, and
    // further polls only hunt fallback lines a settled page
    // is no longer producing (Chen 2026-12-23, ~16s parse).
    ((effectivePolls >= 2 && stablePolls >= 1 && settledPolls > 0) ||
        // readyState 'complete' waits every ad/tracker
        // subresource, which can lag seconds behind the
        // player iframe itself (round12-B ~16s parse): a
        // frame set stable across two polls with the player
        // line collected is the same evidence the settled
        // gate was proxying, so collection ends without it.
        // Fallback lines a late page might still produce are
        // not owed — the held DOM address and the line's
        // navigate+activation fallback remain.
        (effectivePolls >= 3 && stablePolls >= 2));

/// Cap on waiting for a resolve navigation's load future
/// (the navigation itself continues; the stage poll is the
/// landing judge). javrate's detail / return-to-catalog
/// loads waited unboundedly and its same-origin / player
/// navigations had no cap at all, so a load future that
/// only completes on full page load (ads and all) spent
/// the parse budget before polling even started — the
/// same cap supjav already ships. Null = previous flow.
int? verificationResolveLoadCapMs(String sourceId, String stage) {
  if (sourceId != 'javrate') return null;
  return switch (stage) {
    'detail' || 'catalog' => 8000,
    'same-origin' || 'navigate' => 3000,
    _ => null,
  };
}

/// Return-to-catalog landing poll: javrate checks the
/// WebView address every 150ms instead of 500ms, with the
/// attempt cap scaled so the total window (~8s) is the
/// same; landing is only detected sooner.
({int delayMs, int attempts}) verificationReturnToSourcePoll(String sourceId) =>
    sourceId == 'javrate'
    ? (delayMs: 150, attempts: 54)
    : (delayMs: 500, attempts: 16);

/// Probe candidate order for a bare variant/segment line
/// under a signed playlist. With a renewable session the
/// playback goes through the segment proxy regardless, so
/// the query-propagated form (the shape the CDN actually
/// answers; the bare form earned 403 in Chen's log) is
/// probed first and the bare form stays the 401/403
/// fallback — same acceptance set, one wasted request
/// fewer. Without renewal the bare form stays first, so a
/// directly-playable stream still plays direct and only a
/// proven propagated-only segment routes to the proxy.
List<String> verificationJavrateProbeCandidates({
  required bool renewable,
  required String url,
  required String propagated,
  // A previous play on this stream/referer host pair proved
  // only the propagated form answers: probe it first even
  // without renewal, skipping the known-403 bare request.
  // The bare form stays the 401/403 fallback, so the
  // acceptance set is unchanged.
  bool propagatedFirst = false,
}) {
  if (propagated == url) return [url];
  return renewable || propagatedFirst ? [propagated, url] : [url, propagated];
}

/// Probe header-shape order: the shape that proved playable
/// for this stream/referer host pair on an earlier play goes
/// first, the rest keep their shipped order. Same shapes,
/// same acceptance set — only the wasted failed variants
/// ahead of the winner are skipped on later plays (Chen
/// 2026-12-23, ~16s parse; each failed variant costs a
/// playlist+segment round-trip). An out-of-range cached
/// index (shape list changed) is ignored.
List<int> verificationJavrateProbeVariantOrder(int count, int? cached) => [
  if (cached != null && cached >= 0 && cached < count) cached,
  for (var i = 0; i < count; i++)
    if (i != cached) i,
];

/// Winning javrate probe shape per stream/referer host pair
/// this session (header-variant index + whether only the
/// query-propagated segment form answered). Hosts only —
/// never an address, token or header value. Memory only;
/// a wrong entry costs at most the old probe order, since
/// every shape still probes as fallback.
final _javrateProbeShapeCache = <String, ({int variant, bool propagated})>{};

@visibleForTesting
void debugClearJavrateProbeShapeCache() => _javrateProbeShapeCache.clear();

/// Probe-shape cache key: stream registrable domain +
/// player (referer) host. The exact stream host rotates
/// across CDN nodes between titles, so the exact-host key
/// missed on most plays and the winning header shape was
/// re-probed from the top each time (round12-B ~16s parse:
/// each failed variant is a playlist+segment round-trip).
/// Header policy is the CDN zone's, not one node's; a wrong
/// cached winner still costs only its own failed variant,
/// every shape remaining in the probe order as fallback.
String verificationJavrateProbeShapeKey(String stream, String referer) {
  String registrable(String host) {
    final labels = host.toLowerCase().split('.')
      ..removeWhere((label) => label.isEmpty);
    if (labels.length <= 2) return labels.join('.');
    const multiPart = {
      'co.uk',
      'org.uk',
      'com.tw',
      'com.hk',
      'com.cn',
      'com.au',
      'co.jp',
      'co.kr',
      'com.br',
      'com.mx',
    };
    return multiPart.contains(labels.sublist(labels.length - 2).join('.'))
        ? labels.sublist(labels.length - 3).join('.')
        : labels.sublist(labels.length - 2).join('.');
  }

  return '${registrable(Uri.tryParse(stream)?.host ?? '')}|'
      '${Uri.tryParse(referer)?.host.toLowerCase() ?? ''}';
}

/// javrate player line resolves navigate-first, like supjav's
/// SERVER line: the playable (session-bound) stream is only
/// generated when the v2-player page itself runs and its play
/// icon is pressed. Fetch-parsing the player HTML first found
/// only the unsigned playlist text, and a definitive probe
/// failure on that text killed the line without the player
/// ever being activated (Chen #2986: still no valid playback
/// URL). Only an allowed (this-play authorized / source-host)
/// v2-player line navigates first; fetch-parse stays the
/// bounded fallback, and every other source keeps its flow.
bool verificationJavrateNavigateFirst({
  required String sourceId,
  required bool allowedLine,
  required String embed,
}) =>
    // Fetch-first, not navigate-first (Chen #2993): the
    // player page's initialSignedUrl expires in ~30s, and
    // navigate + activation retries + full header probing
    // spent that window before mpv opened anything. A
    // fetch-parse of the player line inside the verified
    // session names the fresh signed playlist at once;
    // navigation + play-icon activation remains the
    // fallback when the fetch names no stream.
    false;

/// Whether the javrate activation hold is still owed polls:
/// collection must not stable-break out of the detail loop
/// while an unbound capture is held, or the held address is
/// dropped (never stored as the last-resort fallback) and a
/// bound capture arriving inside the hold window is lost.
bool verificationJavrateHoldPending({
  required String sourceId,
  required int activationWaitPolls,
  required bool bound,
  bool hasPlayerLine = false,
}) =>
    sourceId == 'javrate' &&
    activationWaitPolls >= 0 &&
    activationWaitPolls < verificationJavrateHoldPolls &&
    !bound &&
    !verificationJavrateHoldEarlyResolve(
      sourceId: sourceId,
      activationWaitPolls: activationWaitPolls,
      bound: bound,
      hasPlayerLine: hasPlayerLine,
    );

/// Whether a redirect off a javrate player line may authorize
/// its landing host for this play: the parent line must be a
/// this-play authorized v2-player host (detail-frame evidence
/// from this title's page), the hop must belong to the line
/// load / fetch chain, and ad or implausible hosts never
/// qualify. The old supjav-only redirect gate read every
/// v2-player sibling/provider hop as a hijack and failed the
/// line before activation could generate a stream.
bool verificationJavrateRedirectOk({
  required String sourceId,
  required String stage,
  required bool parentAuthorized,
  required String candidateHost,
  required int hopsUsed,
  bool viaFetch = false,
}) {
  if (sourceId != 'javrate' || !parentAuthorized) return false;
  if (hopsUsed >= 2) return false;
  if (!viaFetch && stage != 'navigate' && stage != 'same-origin') {
    return false;
  }
  return verificationIsPlausibleEmbedHost(candidateHost);
}

/// A javrate stream that is advertising/preview-shaped is
/// never the feature, however bound its capture timing looks
/// (the ad mp4 that played first on Chen's device).
bool verificationJavrateStreamRejected(String url) =>
    verificationIsAdUrl(url) || verificationIsAdStreamUrl(url);

/// First media segment address in an HLS playlist body,
/// resolved against the playlist address; '' when the body
/// is a master playlist variant list or not a playlist.
/// Header probing must prove a SEGMENT answers, not only
/// the playlist: javrate's playlist opened in mpv while
/// every segment answered 403 (Chen 2026-12-21 log).
/// Total EXTINF duration of a media playlist in seconds;
/// -1 when the body is not a media playlist (master / VOD
/// without durations). GetAV features run well over half an
/// hour; a bound capture whose playlist totals minutes is a
/// preview/ad, not the work (Chen 2026-12-21: playback very
/// short, not the feature).
double verificationPlaylistDurationSeconds(String playlistBody) {
  if (!playlistBody.contains('#EXTM3U')) return -1;
  var total = 0.0;
  var seen = false;
  for (final match in RegExp(
    r'#EXTINF:([0-9]+(?:\.[0-9]+)?)',
  ).allMatches(playlistBody)) {
    total += double.tryParse(match.group(1)!) ?? 0;
    seen = true;
  }
  return seen ? total : -1;
}

/// A complete (ENDLIST) media playlist totalling under
/// three minutes is a preview/ad, never the feature work,
/// however bound its capture provenance looks. A playlist
/// without ENDLIST may be a live/sliding window and is not
/// judged by its visible duration; an unknown duration
/// never blocks playback.
bool verificationJavrateShortPreviewPlaylist(String playlistBody) {
  if (!playlistBody.contains('#EXT-X-ENDLIST')) return false;
  final seconds = verificationPlaylistDurationSeconds(playlistBody);
  return seconds > 0 && seconds < 180;
}

/// Segment/variant address with the playlist's own query
/// propagated when the line itself carries none. A signed
/// playlist (initialSignedUrl …?signature) whose segment
/// lines are bare relative names answers playlist 200 /
/// segment 403 to every header shape — the signature lives
/// only in the playlist query, and neither the Dart probe
/// nor ffmpeg propagates it (Chen log 2026-12-22: playlist
/// 200, segment 403, six header variants all forbidden).
/// Reference structure preserves the query the same way
/// (repository.adulthideout HLS proxy, preserve_query).
String verificationPropagatePlaylistQuery(String url, String playlistUrl) {
  final uri = Uri.tryParse(url);
  final playlist = Uri.tryParse(playlistUrl);
  if (uri == null || playlist == null) return url;
  if (uri.query.isNotEmpty || playlist.query.isEmpty) return url;
  return uri.replace(query: playlist.query).toString();
}

/// HLS playlist rewritten for the local segment proxy:
/// every variant/segment line and every URI="…" attribute
/// (key/map/media) resolves against the playlist address,
/// inherits the playlist query when it carries none, and
/// is handed to [proxyUrlFor] so the proxy fetches it with
/// the probed header/cookie set mpv cannot present to the
/// CDN directly. Ad/preview lines are not special-cased
/// here — identity/ad rejection happened before probing.
String verificationJavrateRewritePlaylist(
  String body,
  String playlistUrl,
  String Function(String absoluteUrl) proxyUrlFor,
) {
  String rewrite(String value) {
    final resolved = Uri.parse(playlistUrl).resolve(value).toString();
    return proxyUrlFor(
      verificationPropagatePlaylistQuery(resolved, playlistUrl),
    );
  }

  return body
      .split('\n')
      .map((line) {
        final value = line.trim();
        if (value.isEmpty) return line;
        if (!value.startsWith('#')) return rewrite(value);
        return line.replaceAllMapped(
          RegExp(r'URI="([^"]+)"'),
          (match) => 'URI="${rewrite(match.group(1)!)}"',
        );
      })
      .join('\n');
}

/// Player-page authorization config for javrate's short-lived
/// CDN token (structure facts only, fekilooo/javbrowser
/// README + site player protocol; no code copied): the
/// player config names a secret, its issue time, and the
/// session/movie/guid identifiers the site's own player
/// posts back to refresh the token before it expires.
/// Values live only in memory for this play — never logged,
/// never persisted, never in code.
class VerificationJavrateAuthConfig {
  const VerificationJavrateAuthConfig({
    required this.playerUrl,
    required this.secret,
    required this.secretIssuedAt,
    required this.movieId,
    required this.sessionId,
    required this.guidId,
    required this.timeDiffMs,
  });

  final String playerUrl;
  final String secret;

  /// Raw issue-time value exactly as the player config named
  /// it (number or string); the refresh request must carry
  /// it back unchanged or the site refuses renewal.
  final Object secretIssuedAt;
  final String movieId;
  final String sessionId;
  final String guidId;

  /// Player clock offset (config timeDiff), applied only
  /// when large, exactly as the site player judges it.
  final int timeDiffMs;

  static VerificationJavrateAuthConfig? fromExtracted(
    Object? raw,
    String playerUrl,
  ) {
    if (raw is! Map) return null;
    String field(String name) => '${raw[name] ?? ''}'.trim();
    final secret = field('apiSecret');
    final movieId = field('movieId');
    final sessionId = field('sessionId');
    final issuedAt = raw['apiSecretIssuedAt'];
    final player = Uri.tryParse(playerUrl);
    if (secret.isEmpty ||
        movieId.isEmpty ||
        sessionId.isEmpty ||
        issuedAt == null ||
        '$issuedAt'.trim().isEmpty ||
        player == null ||
        player.scheme != 'https' ||
        player.host.isEmpty) {
      return null;
    }
    return VerificationJavrateAuthConfig(
      playerUrl: playerUrl,
      secret: secret,
      secretIssuedAt: issuedAt is num ? issuedAt : '$issuedAt'.trim(),
      movieId: movieId,
      sessionId: sessionId,
      guidId: field('guidId'),
      timeDiffMs: (num.tryParse(field('timeDiff')) ?? 0).round(),
    );
  }
}

/// Signed-token expiry (epoch seconds) a stream address
/// carries, 0 when it carries none.
int verificationJavrateSignedExpiresSec(String url) =>
    int.tryParse(Uri.tryParse(url)?.queryParameters['expires'] ?? '') ?? 0;

/// Whether the signed token must be renewed now: under
/// [thresholdMs] of life left on the player's clock. The
/// site player renews inside that window; waiting for the
/// segment 403 strands playback mid-title.
bool verificationJavrateNeedsRenewal({
  required int expiresSec,
  required int nowMs,
  int timeDiffMs = 0,
  int thresholdMs = 12000,
}) {
  if (expiresSec <= 0) return false;
  final serverNowMs = nowMs - (timeDiffMs.abs() > 20000 ? timeDiffMs : 0);
  return expiresSec * 1000 - serverNowMs < thresholdMs;
}

/// Bounded 429 wait: the server's Retry-After (seconds or
/// HTTP date) when it asks for longer, else exponential
/// 1s/2s/4s by attempt, always capped — a throttled CDN is
/// waited out briefly, never hammered and never waited on
/// forever (reference: single connection, longer waits
/// after 429 honoring Retry-After).
Duration verificationRateLimitDelay({
  String? retryAfter,
  required int attempt,
  DateTime? now,
  Duration cap = const Duration(seconds: 15),
}) {
  var delay = Duration(seconds: 1 << attempt.clamp(0, 4));
  final raw = retryAfter?.trim() ?? '';
  final seconds = int.tryParse(raw);
  if (seconds != null) {
    final asked = Duration(seconds: seconds);
    if (asked > delay) delay = asked;
  } else if (raw.isNotEmpty) {
    try {
      final asked = HttpDate.parse(raw).difference(now ?? DateTime.now());
      if (asked > delay) delay = asked;
    } catch (_) {}
  }
  if (delay.isNegative) delay = Duration.zero;
  return delay > cap ? cap : delay;
}

/// One refresh round-trip; injectable for tests. Returns
/// status, body, Retry-After and Set-Cookie headers only.
typedef VerificationJavrateRenewTransport =
    Future<
      ({int status, String body, String? retryAfter, List<String> setCookies})
    >
    Function(Uri url, Map<String, String> headers, String body);

/// Isolated javrate authorization session: its own per-host
/// cookie jar and header snapshot, apart from the catalog
/// WebView session — catalog/detail cookies never ride to
/// the stream CDN, CDN cookies never ride to the player
/// host, and renewal posts only the player host's own
/// cookies (reference structure: a separate authorization
/// session renews short-lived CDN credentials without
/// restarting playback). Renewal is single-flight with
/// bounded failure backoff; a 400/403 from the refresh
/// endpoint stops it for this play instead of looping.
class VerificationJavrateAuthSession {
  VerificationJavrateAuthSession({
    required this.config,
    required Map<String, String> headers,
    required String signedUrl,
    Map<String, String> cookiesByHost = const {},
    VerificationJavrateRenewTransport? transport,
    int Function()? nowMs,
  }) : _headers = Map.of(headers),
       _cookiesByHost = {
         for (final e in cookiesByHost.entries)
           if (e.value.isNotEmpty) e.key.toLowerCase(): e.value,
       },
       _transport = transport,
       _nowMs = nowMs ?? (() => DateTime.now().millisecondsSinceEpoch) {
    final uri = Uri.tryParse(signedUrl);
    _sourceHost = uri?.host.toLowerCase() ?? '';
    _token = uri?.queryParameters['token'] ?? '';
    _expiresSec = verificationJavrateSignedExpiresSec(signedUrl);
    _tokenPath = uri?.queryParameters['token_path'] ?? '';
  }

  final VerificationJavrateAuthConfig config;
  final Map<String, String> _headers;
  final Map<String, String> _cookiesByHost;
  final VerificationJavrateRenewTransport? _transport;
  final int Function() _nowMs;

  String _sourceHost = '';
  String _token = '';
  int _expiresSec = 0;
  String _tokenPath = '';
  int _failures = 0;
  int _nextAttemptMs = 0;
  bool _stopped = false;
  Future<bool>? _pending;

  bool get renewable => _token.isNotEmpty && _expiresSec > 0;
  int get expiresSec => _expiresSec;

  /// Remaining token life in seconds on the player clock
  /// (diagnosis bucket only, never a credential value).
  int get remainingSec {
    if (_expiresSec <= 0) return -1;
    final diff = config.timeDiffMs;
    final serverNowMs = _nowMs() - (diff.abs() > 20000 ? diff : 0);
    return ((_expiresSec * 1000 - serverNowMs) / 1000).round();
  }

  /// This session's cookie header for exactly [host] — the
  /// isolation boundary: no other host's cookies, ever.
  String cookieFor(String host) => _cookiesByHost[host.toLowerCase()] ?? '';

  void absorbSetCookie(String host, Iterable<String> setCookies) {
    if (host.isEmpty || setCookies.isEmpty) return;
    final merged = verificationMergeCookieHeader(cookieFor(host), setCookies);
    if (merged.isEmpty) {
      _cookiesByHost.remove(host.toLowerCase());
    } else {
      _cookiesByHost[host.toLowerCase()] = merged;
    }
  }

  /// Headers for an upstream fetch to [host]: the probed
  /// snapshot with that host's own cookie only.
  Map<String, String> headersFor(String host) {
    final cookie = cookieFor(host);
    return {
      for (final e in _headers.entries)
        if (e.key.toLowerCase() != 'cookie') e.key: e.value,
      if (cookie.isNotEmpty) 'Cookie': cookie,
    };
  }

  bool _belongsToAsset(Uri target) {
    var scope = _tokenPath;
    if (scope.startsWith('%2f') || scope.startsWith('%2F')) {
      try {
        scope = Uri.decodeComponent(scope);
      } catch (_) {}
    }
    if (scope.isEmpty || !scope.startsWith('/')) {
      return (target.queryParameters['token'] ?? '').isNotEmpty;
    }
    if (target.path.startsWith(scope)) return true;
    // Date-prefixed asset root: /YYYYMMDD + scope.
    final date = RegExp(r'^/[0-9]{8}(?=/)').firstMatch(target.path);
    return date != null && target.path.startsWith('${date.group(0)}$scope');
  }

  /// [target] re-authorized with the current token when it
  /// belongs to this asset; anything else rides unchanged
  /// (a foreign/ambient address never gains this title's
  /// credential).
  String authorize(String target) {
    if (!renewable) return target;
    final uri = Uri.tryParse(target);
    if (uri == null || uri.host.isEmpty) return target;
    final host = uri.host.toLowerCase();
    final sameZone =
        host == _sourceHost ||
        host == 'avking.xyz' ||
        host.endsWith('.avking.xyz');
    if (!sameZone || !_belongsToAsset(uri)) return target;
    final query = Map<String, String>.of(uri.queryParameters);
    query['token'] = _token;
    query['expires'] = '$_expiresSec';
    if (_tokenPath.isNotEmpty) query['token_path'] = _tokenPath;
    return uri.replace(queryParameters: query).toString();
  }

  /// Renew when the token is inside its last seconds (or
  /// [force] after a segment 401/403 proved it dead).
  /// Single-flight: concurrent segment fetches share one
  /// refresh. True when a fresh token is in hand.
  Future<bool> ensureFresh({bool force = false}) {
    if (!renewable || _stopped) return Future.value(false);
    if (!force &&
        !verificationJavrateNeedsRenewal(
          expiresSec: _expiresSec,
          nowMs: _nowMs(),
          timeDiffMs: config.timeDiffMs,
        )) {
      return Future.value(true);
    }
    if (_nowMs() < _nextAttemptMs) return Future.value(false);
    return _pending ??= _renew().whenComplete(() => _pending = null);
  }

  Future<bool> _renew() async {
    try {
      final diff = config.timeDiffMs;
      final serverNowMs = _nowMs() - (diff.abs() > 20000 ? diff : 0);
      final timestamp = serverNowMs ~/ 1000;
      final signature = base64Encode(
        crypto_lib.Hmac(crypto_lib.sha256, utf8.encode(config.secret))
            .convert(
              utf8.encode('${config.movieId}|$timestamp|${config.sessionId}'),
            )
            .bytes,
      );
      final player = Uri.parse(config.playerUrl);
      final endpoint = player.replace(
        path: '/api/token/generate',
        query: '',
        fragment: '',
      );
      final body = jsonEncode({
        'sessionId': config.sessionId,
        'movieId': config.movieId,
        'guidId': config.guidId,
        'apiSecretIssuedAt': config.secretIssuedAt,
        'timestamp': timestamp,
        'url': config.playerUrl,
        'signature': signature,
      });
      final headers = {
        ...headersFor(player.host),
        'Content-Type': 'application/json',
        'Referer': config.playerUrl,
      };
      final result = await (_transport ?? _defaultTransport)(
        endpoint,
        headers,
        body,
      );
      absorbSetCookie(player.host, result.setCookies);
      if (result.status == 400 || result.status == 403) {
        // The site refused this session's renewal outright;
        // retrying only hammers it. Playback continues on
        // the current token until it dies, then fails
        // formally instead of looping.
        _stopped = true;
        return false;
      }
      if (result.status == 429) {
        _failures++;
        _nextAttemptMs =
            _nowMs() +
            verificationRateLimitDelay(
              retryAfter: result.retryAfter,
              attempt: _failures - 1,
              cap: const Duration(seconds: 30),
            ).inMilliseconds;
        return false;
      }
      if (result.status < 200 || result.status >= 300) {
        throw StateError('renew-http-${result.status}');
      }
      final decoded = jsonDecode(result.body);
      final data = decoded is Map ? decoded['data'] : null;
      if (data is! Map) throw StateError('renew-shape');
      final token = '${data['token'] ?? ''}';
      final expires =
          (data['expires'] as num?)?.toInt() ??
          int.tryParse('${data['expires'] ?? ''}') ??
          0;
      var tokenPath = '${data['tokenPath'] ?? ''}';
      if (tokenPath.startsWith('%2f') || tokenPath.startsWith('%2F')) {
        // The refresh answer already percent-encodes the
        // path; carrying it encoded double-encodes it in
        // the query and the CDN refuses the segment.
        try {
          tokenPath = Uri.decodeComponent(tokenPath);
        } catch (_) {}
      }
      if (token.isEmpty || expires <= 0 || tokenPath.isEmpty) {
        throw StateError('renew-shape');
      }
      _token = token;
      _expiresSec = expires;
      _tokenPath = tokenPath;
      _failures = 0;
      _nextAttemptMs = 0;
      return true;
    } catch (_) {
      _failures++;
      final backoffMs = _failures * 3000 > 30000 ? 30000 : _failures * 3000;
      _nextAttemptMs = _nowMs() + backoffMs;
      return false;
    }
  }

  Future<
    ({int status, String body, String? retryAfter, List<String> setCookies})
  >
  _defaultTransport(Uri url, Map<String, String> headers, String body) async {
    final client = HttpClient()..connectionTimeout = const Duration(seconds: 8);
    try {
      final request = await client
          .postUrl(url)
          .timeout(const Duration(seconds: 8));
      headers.forEach(request.headers.set);
      request.write(body);
      final response = await request.close().timeout(
        const Duration(seconds: 8),
      );
      final bytes = <int>[];
      await for (final chunk in response.timeout(const Duration(seconds: 8))) {
        bytes.addAll(chunk);
        if (bytes.length > 65536) break;
      }
      return (
        status: response.statusCode,
        body: utf8.decode(bytes, allowMalformed: true),
        retryAfter: response.headers.value('retry-after'),
        setCookies: response.headers['set-cookie'] ?? const [],
      );
    } finally {
      client.close(force: true);
    }
  }
}

String verificationFirstSegmentUrl(String playlistBody, String playlistUrl) {
  if (!playlistBody.contains('#EXTM3U')) return '';
  // Master playlist (variant list, .m3u8 or GetAV .txt shaped):
  // its entries are variants, never segments.
  if (playlistBody.contains('#EXT-X-STREAM-INF')) return '';
  for (final line in playlistBody.split('\n')) {
    final value = line.trim();
    if (value.isEmpty || value.startsWith('#')) continue;
    return Uri.parse(playlistUrl).resolve(value).toString();
  }
  return '';
}

/// First variant playlist address in a master playlist body,
/// resolved against the master address; '' when the body is a
/// media playlist or not a playlist. javrate header probing
/// must follow the variant before it can prove a segment
/// answers: a master playlist that opens while its variant /
/// segments answer 403 otherwise chose the failing header set
/// on playlist evidence alone. GetAV variants may be .txt.
String verificationFirstVariantUrl(String playlistBody, String playlistUrl) {
  final variants = verificationVariantUrls(playlistBody, playlistUrl);
  return variants.isEmpty ? '' : variants.first;
}

/// Every variant playlist address in a master playlist, in
/// listed order, resolved against the master address.
/// Probing only the first variant made the gate stricter
/// than mpv, which selects its own variant: a refused or
/// audio-only first variant failed a stream whose other
/// variants answer under the same header set.
List<String> verificationVariantUrls(String playlistBody, String playlistUrl) {
  if (!playlistBody.contains('#EXTM3U')) return const [];
  if (!playlistBody.contains('#EXT-X-STREAM-INF')) return const [];
  final variants = <String>[];
  for (final line in playlistBody.split('\n')) {
    final value = line.trim();
    if (value.isEmpty || value.startsWith('#')) continue;
    final resolved = Uri.parse(playlistUrl).resolve(value).toString();
    if (!variants.contains(resolved)) variants.add(resolved);
  }
  return variants;
}

/// A resolve whose generation is no longer the global current
/// one (a newer play started in another widget, or this widget
/// was disposed) is stale: it must abort and never open the
/// player. Chen 2026-12-21 log: the previous title's embed stage
/// kept running for ~40s across the next title's playback.
bool verificationResolveIsStale(int generation, int currentGeneration) =>
    generation <= 0 || generation != currentGeneration;

/// Whether the guard script may stop a click in capture phase.
/// It must NOT stop this play's own SERVER-button click or a
/// javascript:/void/# anchor control: supjav's SERVER row is such
/// an anchor, and the capture-phase stopPropagation killed the
/// event before the site's handler ever ran — no supjav AJAX, no
/// player iframe, only the ad popunder fetch answered (Chen
/// 2026-12-21 #2972: blocked what=click host= at the click, then
/// every server timed out, 攔截 6 條）. Those anchors carry no
/// navigation to block; the site's own handler is the control.
/// Jable keeps the exact old behaviour (its verified path never
/// clicks a SERVER row).
bool verificationGuardClickPasses({
  required String sourceId,
  required String href,
  required bool isServerButton,
  required bool serverClickFresh,
}) {
  if (sourceId == 'jable') return false;
  if (RegExp(
    r'^\s*(javascript:|void\s*\(|#)',
    caseSensitive: false,
  ).hasMatch(href)) {
    return true;
  }
  return isServerButton && serverClickFresh;
}

/// Jable's CDN hosts. A stream from here can only be a Jable title;
/// appearing inside a supjav resolve it is by definition the
/// previous Jable play leaking across (Chen 2026-12-20 log:
/// supjav EVS click played the edge-hls stream 0.3s later).
bool verificationIsJableCdnHost(String host) {
  final value = host.toLowerCase();
  return value.contains('growcdnssedge.com') || value.startsWith('edge-hls.');
}

/// Whether one guard-script report may join the current resolve,
/// returning the rejection reason (null = accept) for the log.
///
/// Identity isolation (Chen, 2026-12-20: sequential plays kept
/// playing an earlier title — Jable dsod-151's late edge-hls
/// capture then played for idpc-012, ebwh-363 and a supjav title).
/// A capture counts only when it proves it belongs to THIS play:
/// - generation: rid must equal the current global generation;
///   stale or untagged (rid=0) reports never count. Fetch/XHR
///   reports carry the generation captured when the REQUEST
///   started, so a late response cannot adopt the new play's rid.
/// - time: capturedAtMs must be after this play started AND after
///   this title's detail navigation completed (before-nav);
///   ambient page state from before the navigation is the
///   previous title's.
/// - slug: the reporting page must be this title's detail page,
///   or the embed host of the line being resolved.
/// - supjav streams come only from embed navigation, a fetch of
///   the embed line itself, or a SERVER-button AJAX response
///   (request started after the click); an hls sniffed from the
///   detail page's own ambient fetch/DOM is a preview or a leak
///   and is always rejected (detail-fetch-hls), as is any Jable
///   CDN host inside supjav (foreign-cdn).
/// - Jable streams must contain this slug, except origin=dom on
///   this slug's detail page (the hlsUrl variable); fetch-origin
///   streams on a wrong-slug page are the previous title's.
String? verificationGuardRejection({
  required String kind,
  required String origin,
  required String sourceId,
  required String pageHost,
  required String pagePath,
  required String stage,
  required String detailUrl,
  required String embedHost,
  required int messageGeneration,
  required int resolveGeneration,
  String streamUrl = '',
  String requestHost = '',
  int capturedAtMs = 0,
  int playStartedAtMs = 0,
  int detailNavCompletedAtMs = 0,
  int requestStartedAtMs = 0,
  bool serverAjax = false,
  int serverClickedAtMs = 0,
  Set<String> embedHosts = const {},
  String sourceHost = '',
}) {
  if (kind != 'stream' && kind != 'embed') return 'wrong-kind';
  if (messageGeneration == 0 || messageGeneration != resolveGeneration) {
    return 'stale-gen';
  }
  if (capturedAtMs <= playStartedAtMs) return 'before-play';
  if (detailNavCompletedAtMs == 0 || capturedAtMs <= detailNavCompletedAtMs) {
    return 'before-nav';
  }
  final slug = verificationDetailSlug(detailUrl);
  final pageSlugMatches =
      pageHost.isNotEmpty &&
      verificationDetailPageMatches(detailUrl, 'https://$pageHost$pagePath');
  // The reporting page is this play's embed line: the line being
  // navigated, a host authorized for this play, a known embed
  // host, or a sibling subdomain of the line's zone (redirect).
  // During detail collection _resolveEmbedHost is still empty,
  // so without the authorized set a stream captured inside the
  // detail page's own player iframe was rejected wrong-slug and
  // the in-page SERVER -> play-icon flow could never yield it
  // (Chen 2026-12-21). Jable passes no embed hosts, unchanged.
  final pageHostLower = pageHost.toLowerCase();
  final onEmbedHost =
      (embedHost.isNotEmpty && pageHostLower == embedHost.toLowerCase()) ||
      embedHosts.contains(pageHostLower) ||
      (embedHost.isNotEmpty &&
          embedHosts.contains(embedHost.toLowerCase()) &&
          verificationSameEmbedZone(pageHostLower, embedHost));
  final streamHost = Uri.tryParse(streamUrl)?.host ?? '';
  // huaduys (Chen #2986 串片）: identity is the MacCMS work id,
  // not the host. The play page lives on the source host (or a
  // sibling mirror after rotation), so host equality alone
  // accepted captures from the detail page being left and from
  // another work's play page, while a mirror-host landing of
  // this work's own play page was rejected wrong-slug. A page
  // naming this work's id binds its reports on any mirror; a
  // page naming a different id binds nothing.
  final huaduysPageWorkId = sourceId == 'huaduys'
      ? verificationHuaduysWorkId('https://$pageHost$pagePath')
      : '';
  final huaduysWorkId = sourceId == 'huaduys'
      ? verificationHuaduysWorkId(detailUrl)
      : '';
  final huaduysPageBound =
      huaduysWorkId.isNotEmpty && huaduysPageWorkId == huaduysWorkId;
  if (sourceId == 'huaduys' &&
      huaduysPageWorkId.isNotEmpty &&
      !huaduysPageBound) {
    return 'wrong-work';
  }
  if (kind == 'embed') {
    // Embed lines are collected from this detail page (SERVER AJAX
    // markup) or from the embed line being resolved; anything else
    // is another page's line.
    if (pageSlugMatches || onEmbedHost || huaduysPageBound) return null;
    return 'wrong-slug';
  }
  final streamHasSlug =
      slug.isNotEmpty && Uri.decodeFull(streamUrl).toLowerCase().contains(slug);
  // A capture reported BY this play's authorized/known embed page
  // is bound by that line's identity, whatever CDN the line
  // streams from — the same edge CDN serves more than one site,
  // and rejecting it there stranded a legitimately authorized
  // supjav line. Ambient detail-page reports keep the foreign-cdn
  // rejection below (ad/preview/previous-title leak).
  if (onEmbedHost &&
      (stage == 'navigate' ||
          stage == 'same-origin' ||
          stage == 'fetch' ||
          stage == 'detail')) {
    return null;
  }
  if (sourceId == 'supjav' && verificationIsJableCdnHost(streamHost)) {
    return 'foreign-cdn';
  }
  // GetAV: a stream naming a different 番號 is another film, and
  // an ambient fetch/XHR answer from a foreign host (ad/preview
  // machinery on the detail page) binds nothing — the main
  // player's own API is on the source host, and a slug-carrying
  // stream binds itself. Chen 2026-12-21 wrong film.
  if (sourceId == 'getav') {
    if (!verificationLineIdentityOk(
      sourceId: sourceId,
      url: streamUrl,
      detailUrl: detailUrl,
    )) {
      return 'wrong-slug';
    }
    if ((origin == 'fetch' || origin == 'xhr') &&
        sourceHost.isNotEmpty &&
        !streamHasSlug &&
        !_hostIsOrUnder(requestHost.trim().toLowerCase(), sourceHost)) {
      return 'foreign-fetch';
    }
    // The detail API answer (origin getav-api) is identity-
    // bound by the 番號 in its request address and carries the
    // feature source the DOM scan cannot see (.txt HLS);
    // previewVideoUrl is never posted by the guard.
    if (origin == 'getav-api') return null;
  }
  if (sourceId == 'huaduys') {
    // Detail-stage ambient capture (autoplay preview / related /
    // ad fetch on the detail page) is unbound: the feature lives
    // behind this work's own id-bound play line, whose player
    // config / navigation capture is the only stream accepted.
    // A capture inside this play's authorized embed frame was
    // already accepted above; everything else on the detail
    // page played the same stream for every title (#2986).
    if (stage == 'detail') return 'detail-ambient';
    if (huaduysPageBound) return null;
    if (!pageSlugMatches) return 'wrong-slug';
    return stage == 'fetch' || stage == 'navigate' || stage == 'same-origin'
        ? null
        : 'wrong-stage';
  }
  if (!pageSlugMatches) return 'wrong-slug';
  if (sourceId == 'supjav') {
    if (origin == 'fetch' || origin == 'xhr') {
      // Fetch of the embed line itself (fetch-parse) is bound to
      // this title by the line collection; a SERVER AJAX answer
      // is bound by the click that started the request.
      if (embedHost.isNotEmpty &&
          requestHost.toLowerCase() == embedHost.toLowerCase()) {
        return null;
      }
      if (serverAjax &&
          serverClickedAtMs > 0 &&
          requestStartedAtMs > serverClickedAtMs) {
        return null;
      }
      return 'detail-fetch-hls';
    }
    return 'detail-dom-hls';
  }
  if (sourceId == 'jable') {
    if (origin == 'dom' && stage == 'detail') return null;
    if (streamHasSlug) return null;
    return 'wrong-slug';
  }
  if (origin == 'fetch' || origin == 'xhr' || origin == 'getav-api') {
    return stage == 'detail' || stage == 'fetch' ? null : 'wrong-stage';
  }
  return stage == 'detail' ? null : 'wrong-stage';
}

bool verificationGuardAccepts({
  required String kind,
  required String origin,
  required String sourceId,
  required String pageHost,
  required String pagePath,
  required String stage,
  required String detailUrl,
  required String embedHost,
  required int messageGeneration,
  required int resolveGeneration,
  String streamUrl = '',
  String requestHost = '',
  int capturedAtMs = 0,
  int playStartedAtMs = 0,
  int detailNavCompletedAtMs = 0,
  int requestStartedAtMs = 0,
  bool serverAjax = false,
  int serverClickedAtMs = 0,
  Set<String> embedHosts = const {},
  String sourceHost = '',
}) =>
    verificationGuardRejection(
      kind: kind,
      origin: origin,
      sourceId: sourceId,
      pageHost: pageHost,
      pagePath: pagePath,
      stage: stage,
      detailUrl: detailUrl,
      embedHost: embedHost,
      messageGeneration: messageGeneration,
      resolveGeneration: resolveGeneration,
      streamUrl: streamUrl,
      requestHost: requestHost,
      capturedAtMs: capturedAtMs,
      playStartedAtMs: playStartedAtMs,
      detailNavCompletedAtMs: detailNavCompletedAtMs,
      requestStartedAtMs: requestStartedAtMs,
      serverAjax: serverAjax,
      serverClickedAtMs: serverClickedAtMs,
      embedHosts: embedHosts,
      sourceHost: sourceHost,
    ) ==
    null;

/// Page-side guard reset for a new play (and again once the detail
/// navigation completes): clears the captured-stream/embed seen
/// sets and the fetch-hook server-click state, and retags the page
/// with the new global generation. Without this, the reused
/// WebView page kept its seen set across plays (legit re-captures
/// suppressed) while late fetch responses posted under whatever
/// rid was current when they landed. Pending fetch promises cannot
/// be cancelled, but they post with the request-start rid, so Dart
/// rejects them as stale-gen.
String verificationGuardResetScript(int generation) =>
    '''
(() => {
  if (typeof window.__dtvGuardReset === 'function') {
    window.__dtvGuardReset($generation);
  } else {
    window.__dtvResolveId = $generation;
    window.__dtvServerClickAt = 0;
    window.__dtvServerClickGen = 0;
    window.__dtvPlayClickAt = 0;
    window.__dtvPlayClickGen = 0;
  }
  return 'reset';
})()
''';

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
///
/// A credentialed cross-origin fetch also fails when the embed
/// answers `Access-Control-Allow-Origin: *` (wildcard is invalid
/// with credentials), while the same fetch without credentials is
/// readable — so a TypeError retries once with
/// `credentials: 'omit'` and reports which mode answered. The
/// result carries counts/length/status for diagnosis; Dart logs
/// host/status/counts only, never the full URL or cookies.
String verificationFetchParseScript(
  String embedUrl, {
  int abortAfterMs = 0,
}) {
  final encoded = jsonEncode(embedUrl);
  // A stage budget (supjav SERVER line, Windows javrate cap)
  // arrives as abortAfterMs: the fetch itself aborts at the
  // deadline instead of hanging past the line budget and
  // landing as a stale result during the next SERVER.
  return '''
(() => {
  window.__dtvFetchResult = null;
  const started = Date.now();
  // Stage deadline (Windows javrate): abort the fetch itself
  // when the budget runs out, instead of leaving it running
  // behind the navigate fallback that superseded it. The
  // old placeholder signal never aborted anything.
  const dtvAbortAfterMs = $abortAfterMs;
  const dtvCtl = dtvAbortAfterMs > 0 &&
      typeof AbortController !== 'undefined'
    ? new AbortController() : null;
  const dtvSignal = dtvCtl ? dtvCtl.signal : undefined;
  const dtvTimer = dtvCtl
    ? setTimeout(() => dtvCtl.abort(), dtvAbortAfterMs) : null;
  (async () => {
    let credentials = 'include';
    let r;
    try {
      r = await fetch($encoded, {
        credentials, mode: 'cors',
        redirect: 'follow',
        referrer: location.href,
        signal: dtvSignal,
      });
    } catch (first) {
      if (first && first.name === 'AbortError') {
        if (dtvTimer) clearTimeout(dtvTimer);
        window.__dtvFetchResult = JSON.stringify({
          ok: false, credentials,
          error: 'AbortError',
          message: 'fetch aborted at stage deadline',
          elapsedMs: Date.now() - started,
        });
        return;
      }
      try {
        credentials = 'omit';
        r = await fetch($encoded, {
          credentials, mode: 'cors',
          redirect: 'follow',
          referrer: location.href,
          signal: dtvSignal,
        });
      } catch (e) {
        if (dtvTimer) clearTimeout(dtvTimer);
        window.__dtvFetchResult = JSON.stringify({
          ok: false, credentials,
          error: String((e && e.name) || e),
          message: String((e && e.message) || '').slice(0, 160),
          elapsedMs: Date.now() - started,
        });
        return;
      }
    }
    try {
      const text = (await r.text()).slice(0, 2000000);
      const flat = text.replace(/\\\\\\//g, '/');
      const streams = [...new Set(
        [...flat.matchAll(
          /https?:[^"'\\s]+\\.(?:m3u8|mp4)(?:\\?[^"'\\s]*)?/g)]
          .map(m => m[0].replace(/&amp;/g, '&')))];
      // Relative playlist addresses in the player config
      // (same-origin /path/stream.m3u8) never matched the
      // absolute scan above; resolve them against the line.
      for (const m of flat.matchAll(
          /["'](\\/[^"'\\s]+\\.(?:m3u8|mp4)(?:\\?[^"'\\s]*)?)["']/g)) {
        try {
          const u = new URL(m[1], $encoded).href;
          if (!streams.includes(u)) streams.push(u);
        } catch (e) {}
      }
      const frames = [...text.matchAll(
        /<iframe[^>]+(?:src|data-src|data-embed|data-url)\\s*=\\s*["']([^"']+)["']/gi)]
        .map(m => m[1].replace(/&amp;/g, '&'));
      // Nested embed/player addresses that exist only in script or
      // attribute text (no iframe element yet).
      const embeds = [...new Set(
        (flat.match(
          /https?:\\/\\/[^"'\\s<>]+\\/(?:embed|player|stream|v\\d+-player)[^"'\\s<>]*/g) || [])
          .map(u => u.replace(/&amp;/g, '&')))].slice(0, 20);
      // MacCMS player config (huaduys play page): decode like
      // the extraction script and carry the config's work id,
      // so Dart accepts only the selected work's stream.
      const playerStreams = [];
      for (const m of flat.matchAll(
          /player_(?:aaaa|data)\\s*=\\s*(\\{[\\s\\S]*?\\})\\s*[;<]/g)) {
        try {
          const cfg = JSON.parse(m[1]);
          let v = String(cfg.url || '');
          for (let i = 0; i < 3 && v; i++) {
            if (/^https?:\\/\\//i.test(v)) break;
            let decoded = '';
            try { decoded = decodeURIComponent(v); } catch (e) {}
            if (!decoded || decoded === v) {
              try { decoded = atob(v); } catch (e) {}
              try { decoded = decodeURIComponent(decoded); } catch (e) {}
            }
            if (!decoded || decoded === v) break;
            v = decoded;
          }
          if (/^https?:\\/\\//i.test(v) &&
              /\\.(m3u8|mpd|mp4)(\\?|\$)/i.test(v)) {
            playerStreams.push({id: String(cfg.id || ''), url: v});
          }
        } catch (e) {}
      }
      const packed = [...text.matchAll(
        /eval\\(function\\(p,a,c,k,e,d\\)[\\s\\S]*?\\.split\\('\\|'\\)[^)]*\\)\\)/g)]
        .slice(0, 3).map(m => m[0].slice(0, 300000));
      // supjav supremejav jump page: declared OLID + the
      // ?c= iframe it builds (Dart constructs the jump line,
      // token never logged). javrate player page: the named
      // initialSignedUrl playlist first, then the signedUrl
      // directory + /playlist.m3u8 — the generic m3u8 scan
      // ranked ambient playlists beside the feature and
      // missed the directory form entirely.
      const olidMatch = text.match(
        /var\\s+OLID\\s*=\\s*'([A-Za-z0-9]{32,512})'/);
      const olid = olidMatch ? olidMatch[1] : '';
      const olidDeclared = /src="\\?c='\\s*\\+\\s*OLID/.test(text);
      // Quoted JSON keys ("initialSignedUrl": …) and
      // assignment form (initialSignedUrl = …) are the same
      // named field; the old bare-key colon-only pattern
      // missed both, leaving only the generic scan. Values
      // ride raw (relative / directory forms included) —
      // Dart normalizes them in one place.
      const signedStreams = [];
      const cleanSigned = (v) => {
        const u = v.replace(/&amp;/g, '&')
          .replace(/\\\\u0026/gi, '&').replace(/\\\\u002f/gi, '/');
        try { return new URL(u, $encoded).href; }
        catch (e) { return u; }
      };
      const initialMatch = flat.match(
        /["']?initialSignedUrl["']?\\s*[:=]\\s*['"]([^'"]+)['"]/);
      if (initialMatch) signedStreams.push(cleanSigned(initialMatch[1]));
      const signedMatch = flat.match(
        /(^|[^A-Za-z])["']?signedUrl["']?\\s*[:=]\\s*['"]([^'"]+)['"]/);
      if (signedMatch) {
        // signedUrl names a directory (playlist under it)
        // or, in newer shapes, the playlist itself — the
        // old scan dropped the latter from the signed list.
        let u = cleanSigned(signedMatch[2]);
        if (!/\\.(m3u8|mp4|mpd)(\\?|\$)/i.test(u)) {
          const q = u.indexOf('?');
          const p = (q < 0 ? u : u.slice(0, q)).replace(/\\/+\$/, '');
          u = p + '/playlist.m3u8' + (q < 0 ? '' : u.slice(q));
        }
        signedStreams.push(u);
      }
      // Player authorization config (javrate): secret + its
      // issue time + session/movie/guid ids ride to Dart for
      // the isolated renewal session; never logged there.
      // Double-quoted JS strings here: in this Dart string
      // an escaped quote collapses to a bare quote, which
      // terminated the JS string early and made the WHOLE
      // fetch-parse script a syntax error — the stash was
      // never set and every fetch-parse poll ran to its
      // timeout (javrate log: fetch-timeout ~9s,
      // result=none, stream only via the navigate stage)
      // however fast the fetch would have answered.
      const authField = (name) => {
        const m = flat.match(new RegExp(
          "[\\"']?" + name + "[\\"']?\\\\s*[:=]\\\\s*" +
          "(?:[\\"']([^\\"']*)[\\"']|(-?\\\\d+(?:\\\\.\\\\d+)?))"));
        if (!m) return '';
        return m[1] !== undefined ? m[1] : Number(m[2]);
      };
      const javrateAuth = {
        apiSecret: authField('apiSecret'),
        apiSecretIssuedAt: authField('apiSecretIssuedAt'),
        movieId: authField('movieId'),
        sessionId: authField('sessionId'),
        guidId: authField('guidId'),
        timeDiff: authField('timeDiff'),
        cloudType: authField('cloudType'),
      };
      if (dtvTimer) clearTimeout(dtvTimer);
      window.__dtvFetchResult = JSON.stringify({
        ok: true, status: r.status, finalUrl: r.url, credentials,
        rid: window.__dtvResolveId || 0,
        reqHost: (() => { try { return new URL($encoded).hostname; }
          catch (e) { return ''; } })(),
        length: text.length, elapsedMs: Date.now() - started,
        challenge: text.includes('Just a moment') ||
          text.includes('challenge-form') || text.includes('cf-turnstile'),
        streams, frames, embeds, packed, playerStreams,
        olid, olidDeclared, signedStreams, javrateAuth,
      });
    } catch (e) {
      if (dtvTimer) clearTimeout(dtvTimer);
      window.__dtvFetchResult = JSON.stringify({
        ok: false, credentials,
        error: String((e && e.name) || e),
        message: String((e && e.message) || '').slice(0, 160),
        elapsedMs: Date.now() - started,
      });
    }
  })();
  return 'started';
})()
''';
}

/// Diagnosis-safe one-liner pieces: host + path shape only, never
/// the full URL, query, or any cookie/session material.
String verificationUrlShape(String url) {
  final uri = Uri.tryParse(url);
  if (uri == null || uri.host.isEmpty) return 'host=- shape=-';
  final shape = verificationIsPlayerPath(url)
      ? 'player'
      : uri.pathSegments.where((e) => e.isNotEmpty).length <= 1
      ? 'root'
      : 'page';
  return 'host=${uri.host} shape=$shape';
}

/// Fetch error text with any embedded URL stripped and length
/// capped, safe for the debug log Chen sends back.
String verificationSanitizedError(Object? raw) {
  final text = '${raw ?? ''}'
      .replaceAll(RegExp(r'https?://\S+'), '<url>')
      .replaceAll(RegExp(r'\s+'), ' ')
      .trim();
  return text.length <= 80 ? text : text.substring(0, 80);
}

/// Per-result counts for the resolve-failed summary line
/// (e.g. `timeout:2,redirect:1`), so one log line says how every
/// line died without reading the whole resolve.
String verificationResultSummary(List<String> results) {
  if (results.isEmpty) return '-';
  final counts = <String, int>{};
  for (final result in results) {
    counts[result] = (counts[result] ?? 0) + 1;
  }
  return counts.entries.map((e) => '${e.key}:${e.value}').join(',');
}

/// What one supjav SERVER line's embed fetch-parse answer means
/// for that line. fetch() resolves on HTTP errors, so a 403/429
/// answer used to read as ok=true with an error body: the line
/// then navigated the WebView into the same refusal and burned
/// its full navigation wait, and the final failure read as a
/// generic timeout. Classification, supjav only (other sources
/// keep their exact flow, Jable untouched):
/// - `rate-limited`: HTTP 429 with no stream in the answer —
///   fail this SERVER line at once and move to the next server;
///   navigating or same-origin refetching only hammers a host
///   that just asked for backoff.
/// - `same-origin`: HTTP 401/403 with no stream and no
///   challenge — the cross-origin fetch identity (detail-page
///   referrer) was refused; retry the fetch-parse same-origin
///   from the embed origin before any navigation runs its
///   scripts. A challenge body stays on the parse/navigate
///   path so the user can complete it personally.
/// - `parse`: everything else, including any answer that
///   already carries a stream.
String verificationEmbedFetchDisposition({
  required String sourceId,
  required int status,
  required bool challenge,
  required bool hasStreams,
}) {
  if (sourceId != 'supjav' || challenge || hasStreams) return 'parse';
  if (status == 429) return 'rate-limited';
  if (status == 401 || status == 403) return 'same-origin';
  return 'parse';
}

/// supjav resolve wall-clock budgets (Chen 2026-12-22 #2979: stuck
/// at 正在解析播放串流 with no formal failure). Every stage used to
/// be bounded only by poll counts, and each poll could itself wait
/// seconds on a wedged JS evaluation, so one dead SERVER line could
/// burn fetch + same-origin + navigate for minutes and nine lines
/// never formally failed. Now each SERVER line gets one wall-clock
/// budget shared by its stages; exhausting it fails that line and
/// moves to the next SERVER. A revealed human-verification
/// challenge is exempt from the line budget (the user needs time),
/// but still bounded by [verificationSupjavChallengeBudgetMs].
const verificationSupjavLineBudgetMs = 20000;
const verificationSupjavResolveBudgetMs = 110000;
const verificationSupjavDetailBudgetMs = 50000;
const verificationSupjavChallengeBudgetMs = 90000;

/// Whole-play wall clock for one supjav resolve, detail
/// collection included (round11-B, Chen: 播放反覆迴圈
/// 「正在解析播放串流」). Code audit: no stage loops
/// forever — every stage is individually bounded — but the
/// bounds stacked: detail 50s, then up to 18 queued lines
/// (every SERVER in ?c=/provider/?l= shapes plus ambient
/// lines) inside a 110s resolve budget that was only
/// checked between lines, each line re-running
/// navigate/fetch/same-origin, and every line that revealed
/// a challenge extending itself another 90s. The status
/// never changed, so minutes of bounded retries read as an
/// endless loop. Now one total deadline governs the play:
/// a line's budget is whatever total time remains, the
/// human-verification extension is granted once per play
/// across detail and provider stages, a SERVER whose
/// provider page landed and produced no stream is not
/// retried through its equivalent jump shapes, and the
/// status names the SERVER being tried. Exhausting the
/// total fails formally; it never spins past it.
const verificationSupjavTotalBudgetMs = 120000;

/// Lines tried per SERVER before its remaining shapes are
/// skipped: ?c= jump, provider page, ?l= declaration is the
/// whole chain; a fourth line for one server is an
/// equivalent retry, not a new route.
const verificationSupjavMaxLinesPerServer = 3;

/// Milliseconds of the whole-play budget still available:
/// the total cap, plus the one human-verification
/// extension when it was granted, minus elapsed. Zero or
/// less means the play is done and must fail formally.
int verificationSupjavTotalRemainingMs({
  required int elapsedMs,
  required bool challengeExtensionGranted,
  int totalBudgetMs = verificationSupjavTotalBudgetMs,
  int challengeBudgetMs = verificationSupjavChallengeBudgetMs,
}) =>
    totalBudgetMs +
    (challengeExtensionGranted ? challengeBudgetMs : 0) -
    elapsedMs;

/// Whether one queued supjav line is skipped without
/// spending budget: its SERVER already tried the whole
/// chain, or its provider page already landed and produced
/// no stream (the remaining jump shapes name that same
/// provider page, so retrying them is the loop Chen saw).
/// A nested result is the chain advancing, never a skip
/// reason; a challenge keeps the line eligible because the
/// user completing verification can still unlock it.
/// Ambient lines (no SERVER) are never skipped here — the
/// total deadline bounds them.
bool verificationSupjavLineSkipped({
  required String server,
  required int linesTriedForServer,
  required bool providerLandedNoStream,
}) {
  if (server.trim().isEmpty) return false;
  if (providerLandedNoStream) return true;
  return linesTriedForServer >= verificationSupjavMaxLinesPerServer;
}

/// Whether a finished line proves its SERVER's provider
/// page landed and produced no stream: landed, and the
/// result is a plain no-stream/timeout — not nested (chain
/// advancing), not challenge (user can still unlock), not
/// hijack/redirect (the provider never really landed).
bool verificationSupjavProviderLandedNoStream({
  required bool providerLanded,
  required String result,
}) =>
    providerLanded &&
    const {'timeout', 'line-timeout', 'no-stream'}.contains(result);

/// Ambient (no SERVER attribution) lines tried per supjav
/// play. Ambient lines used to be exempt from every skip
/// rule, so a queue of unattributed provider-shaped lines
/// each burned a full line budget after the named servers
/// were done — the tail of the 解析 loop Chen saw. Two
/// bounded chances, then formal failure.
const verificationSupjavMaxAmbientLines = 2;

/// Whether one queued supjav line is skipped under the
/// one-attempt-per-SERVER rule (Chen 2026-12-24: 重複解析
/// 播放串流 loop). One attempt is the SERVER's chain
/// progressing toward the provider page (?l= declaration
/// -> ?c= jump -> provider, stage ranks 2 -> 1 -> 0): a
/// strictly progressing shape continues the same attempt,
/// while an equivalent or regressing shape (another
/// provider page, ?l= after ?c=, a second ?c=) is a repeat
/// of a route that already failed and is never retried.
/// The chain itself is capped by
/// [verificationSupjavMaxLinesPerServer], a landed
/// provider page with no stream exhausts the SERVER, and
/// ambient lines are capped separately. Retrying a failed
/// SERVER is the user's explicit 重試解析, never automatic.
bool verificationSupjavServerLineSkipped({
  required String server,
  required int linesTriedForServer,
  required int? minTriedStageRank,
  required int stageRank,
  required bool providerLandedNoStream,
  required int ambientLinesTried,
}) {
  if (server.trim().isEmpty) {
    return ambientLinesTried >= verificationSupjavMaxAmbientLines;
  }
  if (providerLandedNoStream) return true;
  if (linesTriedForServer >= verificationSupjavMaxLinesPerServer) {
    return true;
  }
  if (minTriedStageRank != null && stageRank >= minTriedStageRank) {
    return true;
  }
  return false;
}

/// Drop supjav ?l= declaration lines whose SERVER already
/// has its direct ?c= jump queued: the ?c= attempt is the
/// same route one step further, and running ?l= after it
/// fails is exactly the repeated parse Chen reported. A
/// ?l= line with no ?c= sibling stays — it is that
/// SERVER's only route and its declared jump continues
/// the same attempt. Order and attribution are preserved.
List<String> verificationSupjavPruneEquivalentLines(
  List<String> lines,
  Map<String, String> lineServers,
) {
  final serversWithJump = <String>{
    for (final line in lines)
      if (verificationSupjavJumpKind(line) == 'c' &&
          (lineServers[line] ?? '').trim().isNotEmpty)
        lineServers[line]!.trim(),
  };
  if (serversWithJump.isEmpty) return [...lines];
  return [
    for (final line in lines)
      if (!(verificationSupjavJumpKind(line) == 'l' &&
          serversWithJump.contains((lineServers[line] ?? '').trim())))
        line,
  ];
}

/// Whether the whole supjav play has spent its total
/// budget (plus the single granted human-verification
/// extension). Checked inside every stage loop, not only
/// between lines: a flickering challenge or wedged
/// extractions in detail collection previously stretched
/// past the total because only the line loop consulted it.
bool verificationSupjavPlayDeadlineExceeded({
  required int elapsedMs,
  required bool challengeExtensionGranted,
}) =>
    verificationSupjavTotalRemainingMs(
      elapsedMs: elapsedMs,
      challengeExtensionGranted: challengeExtensionGranted,
    ) <=
    0;

/// User-facing reason one supjav SERVER attempt failed, for
/// the progress status and the formal failure. Empty for
/// results that are not failures (nested progression,
/// played), so they never read as a failed server.
String verificationSupjavFailureLabel(String result) => switch (result) {
  'timeout' || 'line-timeout' => '逾時',
  'rate-limited' => '站方限流',
  'forbidden' => '拒絕存取（403）',
  'hijack' || 'redirect' => '廣告跳轉攔截',
  'challenge' => '驗證未完成',
  'probe-failed' => '串流驗證未通過',
  'no-stream' => '找不到可播放串流',
  _ => '',
};

/// Progress status for one supjav resolve attempt: which
/// SERVER of how many is being tried (the count is fixed
/// when the line loop starts, so nested lines joining the
/// queue cannot grow the denominator and read as a loop),
/// and why the previous SERVER failed. Ambient lines name
/// themselves as the bounded fallback they are.
String verificationSupjavResolveStatus({
  required String server,
  required int serverOrdinal,
  required int serverCount,
  required int ambientOrdinal,
  String previousServer = '',
  String previousResult = '',
  bool progression = false,
}) {
  final previousLabel = verificationSupjavFailureLabel(previousResult);
  final previous =
      previousServer.isNotEmpty &&
          previousServer != server &&
          previousLabel.isNotEmpty
      ? '；$previousServer 失敗：$previousLabel'
      : '';
  if (server.trim().isEmpty) {
    return '正在解析播放串流（備用線路 $ambientOrdinal/'
        '$verificationSupjavMaxAmbientLines$previous）…';
  }
  final ordinal =
      serverCount > 0 && serverOrdinal >= 1 && serverOrdinal <= serverCount
      ? '第 $serverOrdinal/$serverCount 個 SERVER：$server'
      : server;
  return '正在解析播放串流（$ordinal'
      '${progression ? '，進階線路' : ''}$previous）…';
}

// Navigate is the stage that can actually succeed on a
// provider page (land + play-icon + stream capture), so it
// gets most of the line budget; fetch-parse is a bounded
// text probe and must not starve it (Chen 2026-12-22: every
// SERVER line timed out before the provider page ever got a
// full navigate+play-click window).
const verificationSupjavStageBudgetCapsMs = {
  'navigate': 15000,
  'fetch': 5000,
  'same-origin': 8000,
};

/// Queue cap for supjav lines. One SERVER chain is up to
/// three lines (?c= jump, provider page, ?l= fallback) and
/// five servers share the queue, so the generic 9-line cap
/// silently rejected the provider line — the only line that
/// can play — once ?l=/?c= lines filled it (Chen 2026-12-22).
/// The resolve wall-clock budget still bounds total time and
/// depth-first ordering (verificationSupjavReorderRemaining)
/// spends it on the first SERVER's chain before the next.
const verificationSupjavMaxEmbedLines = 18;

/// Milliseconds one supjav stage may still spend inside its line
/// budget: the stage cap, but never past the line deadline. Zero
/// means the line is done and the next SERVER gets its turn.
int verificationSupjavStageBudgetMs({
  required String stage,
  required int elapsedMs,
  int lineBudgetMs = verificationSupjavLineBudgetMs,
}) {
  final remaining = lineBudgetMs - elapsedMs;
  if (remaining <= 0) return 0;
  final cap = verificationSupjavStageBudgetCapsMs[stage] ?? remaining;
  return remaining < cap ? remaining : cap;
}

/// Whether a supjav line resolves by navigating the hidden WebView
/// to the embed and sniffing the stream the native player loads
/// (the site's own SERVER -> play-icon flow, and the architecture
/// other WebView players use), instead of fetch-parsing first.
/// Fetch-parse cross-origin is refused/CORS-blocked on supjav's
/// embed zone and same-origin refetch navigates away from the
/// detail page, so fetch-first burned most of the line budget
/// before the native flow ever ran. Only lines already allowed to
/// navigate (known/authorized embed host) go navigate-first;
/// unknown-host lines stay fetch-parse-as-text only, and every
/// other source (Jable included) keeps its exact flow.
bool verificationSupjavNavigateFirst({
  required String sourceId,
  required bool allowedLine,
  String embed = '',
}) =>
    sourceId == 'supjav' &&
    allowedLine &&
    // Only the ?l= page fetch-parses first: it is not a
    // player, it declares an OLID and builds an iframe to
    // ?c=<OLID> (reference structure — facts only), and
    // top-level navigation of it on Windows sends no
    // Referer while the guard fights its provider frame
    // (Chen #2993). The ?c= address itself is a plain 302
    // to the provider: navigating it needs no iframe and
    // the redirect hop authorizes the provider host, while
    // fetch-parsing it can never read the cross-origin
    // finalUrl (CORS rejects the redirected response), so
    // every ?c= line burned fetch + same-origin and timed
    // out without the provider page ever loading
    // (Chen 2026-12-22). ?c= and provider lines navigate
    // first; ?l= stays fetch-first as the declared fallback.
    verificationSupjavJumpKind(embed) != 'l';

/// supjav's supremejav jump address (supjav.php?l=<token>
/// from a SERVER button, supjav.php?c=<jump> from that
/// page's declared OLID), on the known supremejav zone.
bool verificationSupjavIsJumpLine(String url) =>
    verificationSupjavJumpKind(url).isNotEmpty;

/// Which supremejav jump step [url] is: 'l' (the OLID
/// declaration page), 'c' (the 302 to the provider), or ''
/// (not a jump line). Diagnosis-safe: never the token.
String verificationSupjavJumpKind(String url) {
  final uri = Uri.tryParse(url);
  if (uri == null || uri.scheme != 'https') return '';
  final host = uri.host.toLowerCase();
  if (host != 'supremejav.com' && !host.endsWith('.supremejav.com')) {
    return '';
  }
  if (!uri.path.toLowerCase().endsWith('/supjav.php')) return '';
  if (uri.queryParameters.containsKey('c')) return 'c';
  if (uri.queryParameters.containsKey('l')) return 'l';
  return '';
}

/// The jump line a supremejav ?l= page declares: it sets
/// OLID (already the reversed SERVER token, per the
/// reference structure) and loads an iframe at
/// src="?c=' + OLID — OLID verbatim. Reversing it again
/// sent the original token to ?c=, which names no provider
/// and left every SERVER line timing out (Chen 2026-12-22).
/// Constructing that address from the fetched page text is
/// the site's own declared flow, bound to this play by the
/// SERVER button token that produced the ?l= line. Only a
/// declared jump with a token-shaped OLID on the
/// supremejav zone constructs anything; never logged.
String verificationSupjavOlidJumpUrl(
  String embed,
  String olid, {
  required bool declared,
}) {
  if (!declared || verificationSupjavJumpKind(embed) != 'l') return '';
  final token = olid.trim();
  if (!RegExp(r'^[A-Za-z0-9]{32,512}$').hasMatch(token)) return '';
  final uri = Uri.parse(embed);
  return uri.replace(queryParameters: {'c': token}).toString();
}

/// Rank of a SERVER name for line ordering: the order the buttons
/// were actually clicked (selected first), then the evidenced
/// EVS/VAS/ST/VOE/LUC priority, then unknown labels, with
/// ambient/pre-click lines (no server) last.
int verificationSupjavServerRank(String server, List<String> clickedOrder) {
  final name = server.trim().toUpperCase();
  if (name.isEmpty) return 300;
  final clicked = clickedOrder.indexOf(name);
  if (clicked >= 0) return clicked;
  const priority = ['EVS', 'FST', 'VAS', 'LUC', 'VOE', 'TV', 'ST'];
  final known = priority.indexOf(name);
  return known >= 0 ? 100 + known : 200;
}

/// supjav lines in resolve order: attributed to their SERVER by
/// [lineServers] (the click that produced the line, bound to this
/// play's generation + detail slug by the collection gates),
/// clicked-server order first, ambient lines last, stable within
/// one server. Duplicates collapse, first occurrence wins.
List<String> verificationOrderSupjavLines(
  List<String> lines,
  Map<String, String> lineServers,
  List<String> clickedOrder,
) {
  final seen = <String>{};
  final indexed = <(int, String)>[];
  for (var i = 0; i < lines.length; i++) {
    if (seen.add(lines[i])) indexed.add((i, lines[i]));
  }
  indexed.sort((a, b) {
    final rankA = verificationSupjavServerRank(
      lineServers[a.$2] ?? '',
      clickedOrder,
    );
    final rankB = verificationSupjavServerRank(
      lineServers[b.$2] ?? '',
      clickedOrder,
    );
    return rankA != rankB ? rankA.compareTo(rankB) : a.$1.compareTo(b.$1);
  });
  return [for (final entry in indexed) entry.$2];
}

/// Chain stage of one supjav line within its SERVER:
/// provider/nested page (furthest along) first, then the
/// ?c= jump, then the ?l= declaration fallback.
int verificationSupjavLineStageRank(String url) =>
    switch (verificationSupjavJumpKind(url)) {
      'c' => 1,
      'l' => 2,
      _ => 0,
    };

/// Identity of one supjav line for dedupe: jump lines are
/// the same line whatever cosmetic parameters (bg=…) the
/// iframe variant carries — detail collection queues both
/// the constructed ?l= line and the click iframe's variant
/// per SERVER, and the pair filled the old 9-line cap
/// before any ?c= line could queue (Chen 2026-12-22 log:
/// embeds=9, every olid-jump rejected, nested:9). The key
/// contains the token and is never logged.
String verificationSupjavLineKey(String url) {
  final kind = verificationSupjavJumpKind(url);
  if (kind.isEmpty) return url;
  final uri = Uri.parse(url);
  return '${uri.host}${uri.path}?$kind=${uri.queryParameters[kind]}';
}

/// Depth-first resolve order for the not-yet-tried tail of
/// the queue: one SERVER's whole chain (?c= -> provider,
/// ?l= fallback) runs before the next SERVER starts.
/// Nested lines used to append behind every other server's
/// ?l= line, so five fetch/same-origin rounds burned the
/// resolve budget before any provider page navigated
/// (Chen 2026-12-22). Lines before [fromIndex] already ran
/// and keep their places; ambient lines stay last.
List<String> verificationSupjavReorderRemaining(
  List<String> frames,
  Map<String, String> lineServers,
  List<String> clickedOrder,
  int fromIndex,
) {
  if (fromIndex >= frames.length) return [...frames];
  final seen = <String>{
    for (var i = 0; i < fromIndex; i++) verificationSupjavLineKey(frames[i]),
  };
  final tail = <(int, String)>[];
  for (var i = fromIndex; i < frames.length; i++) {
    if (seen.add(verificationSupjavLineKey(frames[i]))) {
      tail.add((i, frames[i]));
    }
  }
  tail.sort((a, b) {
    final rankA = verificationSupjavServerRank(
      lineServers[a.$2] ?? '',
      clickedOrder,
    );
    final rankB = verificationSupjavServerRank(
      lineServers[b.$2] ?? '',
      clickedOrder,
    );
    if (rankA != rankB) return rankA.compareTo(rankB);
    final stageA = verificationSupjavLineStageRank(a.$2);
    final stageB = verificationSupjavLineStageRank(b.$2);
    return stageA != stageB ? stageA.compareTo(stageB) : a.$1.compareTo(b.$1);
  });
  return [...frames.take(fromIndex), for (final entry in tail) entry.$2];
}

/// Admission of one newly collected supjav line into the capped
/// frame list: -1 admits without eviction, -2 rejects, otherwise
/// the index of the line to evict. Ambient lines collected
/// before the first SERVER click used to fill the cap so the
/// clicked server's own line never entered the queue; later
/// other servers' ?l= fallbacks filled it so the provider
/// line could not queue. Eviction prefers ambient lines,
/// then a different server's ?l= fallback that still has
/// another line queued. Lines at or before
/// [protectedThrough] already ran (or are running) and are
/// never evicted — removing one would shift the resolve
/// index and silently skip the next line.
int verificationSupjavLineEvictionIndex({
  required List<String> lines,
  required Map<String, String> lineServers,
  required String server,
  int cap = maxVerificationEmbedLines,
  String incomingLine = '',
  int protectedThrough = -1,
}) {
  if (lines.length < cap) return -1;
  if (server.trim().isEmpty) return -2;
  for (var i = lines.length - 1; i > protectedThrough; i--) {
    if ((lineServers[lines[i]] ?? '').trim().isEmpty) return i;
  }
  if (incomingLine.isNotEmpty &&
      verificationSupjavLineStageRank(incomingLine) < 2) {
    for (var i = lines.length - 1; i > protectedThrough; i--) {
      final owner = (lineServers[lines[i]] ?? '').trim();
      if (owner.isEmpty || owner == server.trim()) continue;
      if (verificationSupjavJumpKind(lines[i]) != 'l') continue;
      final ownerKeepsLine = lines.asMap().entries.any(
        (e) => e.key != i && (lineServers[e.value] ?? '').trim() == owner,
      );
      if (ownerKeepsLine) return i;
    }
  }
  return -2;
}

/// Failure class for one supjav SERVER line's result, logged on
/// the embed-done line so one log line says why that server died:
/// 429 switches server at once, 403 already spent its same-origin
/// retry, timeouts are wall-clock bounded, hijack/redirect are
/// guard blocks, challenge means the user did not complete it.
String verificationSupjavFailureClass(String result) => switch (result) {
  'timeout' || 'line-timeout' => 'line-timeout',
  'rate-limited' => 'rate-limited',
  'forbidden' => 'forbidden',
  'hijack' || 'redirect' => 'blocked-redirect',
  'challenge' => 'challenge-unfinished',
  'nested' => 'nested-line',
  'played' => 'played',
  _ => 'no-stream',
};

/// The embed line a supjav SERVER button names through its
/// opaque `data-link` token: the site's own script loads this
/// supremejav address, which 302-redirects to the provider
/// embed (turbovid/fc2stream/streamtape/voe/…). Constructing it
/// from the button on THIS title's detail page binds the line
/// to slug+generation exactly like the click-produced iframe,
/// and survives a click handler the guard or a DOM replacement
/// ate. Only evidenced server names and a token-shaped value
/// qualify; anything else constructs nothing.
String verificationSupjavServerLineUrl(String server, String dataLink) {
  if (!verificationKnownServerNames.contains(server.trim().toUpperCase())) {
    return '';
  }
  final token = dataLink.trim();
  if (!RegExp(r'^[A-Za-z0-9+/=_-]{8,512}$').hasMatch(token)) return '';
  return 'https://lk1.supremejav.com/supjav.php?l='
      '${Uri.encodeQueryComponent(token)}';
}

/// The direct provider jump a SERVER button's hex `data-link`
/// names: OLID is the token reversed, and ?c=<OLID>
/// 302-redirects to the provider (reference structure —
/// facts only, no code copied). Navigating it skips the
/// ?l= declaration page entirely — no cross-origin fetch,
/// no same-origin detour — while the ?l= line stays queued
/// as the declared fallback if this shape ever changes.
/// Only evidenced servers and a long hex token qualify;
/// the token is never logged.
String verificationSupjavServerJumpUrl(String server, String dataLink) {
  if (!verificationKnownServerNames.contains(server.trim().toUpperCase())) {
    return '';
  }
  final token = dataLink.trim();
  if (!RegExp(r'^[0-9a-fA-F]{32,512}$').hasMatch(token)) return '';
  final olid = token.split('').reversed.join();
  return 'https://lk1.supremejav.com/supjav.php?c=$olid';
}

/// Whether an off-allowlist navigation is this supjav SERVER
/// line's own provider redirect, authorizable for this play.
/// The line address lives on the known supremejav zone and
/// 302-redirects cross-zone to the provider (VOE then JS-
/// redirects once more to its /e/<code> page); the old
/// same-zone-only rule prevented that first hop, so every
/// SERVER line timed out on the redirector page (Chen #2985).
/// Provenance is the chain, not the zone: the parent must be
/// the known/authorized line host, the hop must land inside
/// the line-load window, at most two hops per line, the first
/// before any page for this line has landed (a server redirect
/// chain, not a landed page's ad script), and known ad hosts
/// never qualify. A fetch-parse finalUrl is the same HTTP
/// redirect chain read as text, so it qualifies as hop one.
bool verificationSupjavProviderRedirect({
  required String sourceId,
  required String stage,
  required bool parentKnownOrAuthorized,
  required String candidateHost,
  required int hopsUsed,
  required int elapsedSinceLineLoadMs,
  required bool landed,
  bool viaFetch = false,
}) {
  if (sourceId != 'supjav' || !parentKnownOrAuthorized) return false;
  if (!viaFetch && stage != 'navigate' && stage != 'same-origin') {
    return false;
  }
  if (!verificationIsPlausibleEmbedHost(candidateHost)) return false;
  // A fetch finalUrl is an HTTP redirect chain the line's own
  // address produced; its provenance does not decay with the
  // navigate stage that ran before the fetch fallback.
  if (viaFetch) return hopsUsed < 2;
  // Window covers a slow 302 inside the 15s navigate
  // stage; a landed page's later hop still fails below.
  if (elapsedSinceLineLoadMs < 0 || elapsedSinceLineLoadMs > 12000) {
    return false;
  }
  if (hopsUsed == 0) return !landed;
  return hopsUsed == 1;
}

/// Whether the page extraction just saw is the supjav
/// PROVIDER page, as opposed to the supremejav jump page
/// itself. A ?c=/?l= line that answers 200 with an
/// interstitial (JS/meta redirect) lands on the redirector
/// host first; counting that as landed made the following
/// cross-zone hop fail verificationSupjavProviderRedirect
/// (hop 0 requires not-landed) and burned the play-icon
/// attempts on the interstitial, so every SERVER line
/// timed out (Chen 2026-12-22). A non-jump embed line's
/// own host IS the provider host.
bool verificationSupjavProviderLanded({
  required String embed,
  required String landedHost,
}) {
  final host = landedHost.trim().toLowerCase();
  if (host.isEmpty) return false;
  final lineHost = Uri.tryParse(embed)?.host.toLowerCase() ?? '';
  if (lineHost.isEmpty) return false;
  if (verificationSupjavJumpKind(embed).isEmpty) {
    return host == lineHost;
  }
  return host != lineHost;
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
///   so a later ad redirect cannot take the stream with it. Embed
///   addresses in the same text (a SERVER click's AJAX answer:
///   iframe markup, JSON url fields, data-* values, src
///   assignments) post as kind=embed with the request's
///   serverAjax/gen/timestamp meta; Dart authorizes a rotated
///   embed host from that answer for this play only, logs blocked
///   hosts, and never authorizes known ad hosts
///   (mayzaent/pinkyplayground/mnaspm/upload18 class). The guard's
///   own navigation checks consult Dart's authorized-host mirror
///   (`__dtvAuthorizedEmbedHosts`) beside the static allowlist.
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
  // supjav-only widening (Chen 2026-12-21 #2970): its embed zone
  // rotates between sibling subdomains and its player frame is
  // not embed-like shaped. Jable's verified path keeps the exact
  // guard it shipped with (flag false, branches never taken).
  final supjav = config.sourceId == 'supjav';
  // javrate's v2-player page needs the same player-page guard
  // treatment: without it the scrub removed the player core /
  // hls.js scripts served from CDN hosts off the allowlist, so
  // the activated player never initialized and never generated
  // a stream (Chen #2986), and a play icon inside an ad anchor
  // was stopped in capture phase. Jable stays exact.
  final detailFrames = supjav || config.sourceId == 'javrate';
  // Click pass-through for javascript:/SERVER-anchor controls
  // (verificationGuardClickPasses): every source except Jable,
  // whose verified guard behaviour stays byte-identical in effect.
  final clickPass = config.sourceId != 'jable';
  return '''
(() => {
  if (window.__dtvGuard) return;
  window.__dtvGuard = true;
  const allowed = [$hosts];
  const sourceHost = '$sourceHost';
  const dtvDetailFrames = $detailFrames;
  const dtvClickPass = $clickPass;
  const dtvSourceId = '${config.sourceId}';
  const dtvProviderShapes = ${config.sourceId == 'supjav'};
  const adHost = (h) =>
    /mayzaent|pinkyplayground|mnaspm|upload18/.test(h || '');
  const zoneOf = (h) => {
    const labels = String(h || '').split('.').filter(Boolean);
    if (labels.length <= 2) return labels.join('.');
    const multi = ['co.uk','org.uk','com.tw','com.hk','com.cn',
      'com.au','co.jp','co.kr','com.br','com.mx'];
    const lastTwo = labels.slice(-2).join('.');
    return multi.indexOf(lastTwo) >= 0
      ? labels.slice(-3).join('.') : lastTwo;
  };
  const ok = (u) => {
    try {
      const h = new URL(u, location.href).hostname.toLowerCase();
      if (adHost(h)) return false;
      // Embed host Dart authorized for this play only (SERVER AJAX
      // answer / button data-*); cleared when the play ends.
      const authorized = window.__dtvAuthorizedEmbedHosts || [];
      if (authorized.indexOf(h) >= 0) return true;
      // Same embed zone as an authorized host (sibling subdomain
      // redirect): the same line moving, not a hijack. Dart
      // registers the exact host on sight; popups and off-zone
      // navigation stay blocked.
      if (dtvDetailFrames && authorized.some(a => zoneOf(a) === zoneOf(h))) {
        return true;
      }
      return allowed.some(a => h === a || h.endsWith('.' + a));
    } catch (e) { return false; }
  };
  const hostOf = (u) => {
    try { return new URL(u, location.href).hostname.toLowerCase(); }
    catch (e) { return ''; }
  };
  // Identity meta captured when a fetch/XHR REQUEST starts, not
  // when its response lands: a late response from the previous
  // title must post with the old rid/reqAt so Dart rejects it as
  // stale-gen instead of adopting the new play (Chen 2026-12-20:
  // dsod-151's edge-hls capture played for the next three titles).
  const requestMeta = (url) => {
    const rid = window.__dtvResolveId || 0;
    const reqAt = Date.now();
    return {
      rid: rid,
      reqAt: reqAt,
      reqHost: hostOf(url),
      serverAjax: !!window.__dtvServerClickAt &&
        window.__dtvServerClickGen === rid &&
        reqAt >= window.__dtvServerClickAt &&
        reqAt - window.__dtvServerClickAt < 30000,
      // Activation-bound capture (GetAV wrong film): a request
      // the detail player's own play-icon click started binds
      // its stream to this title; ambient autoplay/preview
      // fetches before any activation do not.
      playAjax: !!window.__dtvPlayClickAt &&
        window.__dtvPlayClickGen === rid &&
        reqAt >= window.__dtvPlayClickAt &&
        reqAt - window.__dtvPlayClickAt < 30000,
    };
  };
  const post = (kind, data, meta) => {
    try {
      const m = Object.assign({
        dtv: 1, kind: kind,
        page: location.pathname,
        host: location.hostname,
        rid: (meta && meta.rid) || window.__dtvResolveId || 0,
        ts: Date.now(),
        reqAt: (meta && meta.reqAt) || 0,
        reqHost: (meta && meta.reqHost) || '',
        serverAjax: !!(meta && meta.serverAjax),
        playAjax: !!(meta && meta.playAjax),
      }, data || {});
      if (window.chrome && window.chrome.webview) {
        window.chrome.webview.postMessage(m);
      }
      if (window.DtvGuard) window.DtvGuard.postMessage(JSON.stringify(m));
    } catch (e) {}
  };
  const seenStream = new Set();
  const seenEmbed = new Set();
  // GetAV detail-API fetch state (see getavApiFetch): cleared by
  // every guard reset, so a fetch consumed before the detail
  // navigation completed (rejected before-nav/not-resolving/
  // stale-gen in Dart) is retried for the same title instead of
  // the generation staying spent with nothing captured.
  const getavApiState = {gen: -1, slug: '', attempts: 0,
    lastAt: 0, done: false, inFlight: false};
  // Dart calls this at every play start and again once the detail
  // navigation completes: captured-stream/embed state and the
  // fetch-hook server-click marker never carry across plays, and
  // clearing seen lets this title's own stream re-post with a
  // timestamp after the navigation instead of staying suppressed
  // by the previous page's scan.
  window.__dtvGuardReset = (gen) => {
    seenStream.clear();
    seenEmbed.clear();
    getavApiState.gen = -1;
    getavApiState.slug = '';
    getavApiState.attempts = 0;
    getavApiState.lastAt = 0;
    getavApiState.done = false;
    getavApiState.inFlight = false;
    window.__dtvResolveId = gen;
    window.__dtvServerClickAt = 0;
    window.__dtvServerClickGen = 0;
    window.__dtvPlayClickAt = 0;
    window.__dtvPlayClickGen = 0;
  };
  const postEmbed = (raw, origin, meta) => {
    try {
      const u = new URL(
        String(raw).replace(/\\\\\\//g, '/').replace(/&amp;/g, '&'),
        location.href).href;
      // Ad hosts post too: Dart is the authority that rejects and
      // logs them blocked; dropping them here hid the host name.
      if (!u.startsWith('https://')) return;
      // Provenance is part of the dedup key: the same embed
      // address first spotted by the 50ms DOM scan (origin=dom,
      // authorizes nothing) must not suppress the SERVER AJAX
      // answer naming it moments later — that suppression is
      // exactly how the rotated embed host stayed unauthorized
      // while its frame sat blocked on the detail page (Chen
      // 2026-12-20 #2960). The ajax report is the one Dart may
      // authorize from, so it always posts.
      const key = u + '|' + ((meta && meta.serverAjax) ? 'ajax' : 'dom');
      if (!seenEmbed.has(key)) {
        seenEmbed.add(key);
        post('embed', {url: u, origin: origin || 'dom'}, meta);
      }
    } catch (e) {}
  };
  const scanText = (t, origin, meta) => {
    if (!t) return;
    const text = String(t);
    // Some provider shapes carry no media extension
    // (master.txt playlist, get_video endpoint);
    // source-gated so other sources scan exactly as before.
    const streamRe = dtvProviderShapes
      ? /https?:[^\"'\\s]+?(?:\\.(?:m3u8|mp4)|\\/master\\.txt|\\/get_video)(?:\\?[^\"'\\s]*)?/g
      : /https?:[^\"'\\s]+\\.(?:m3u8|mp4)(?:\\?[^\"'\\s]*)?/g;
    const ms = text.match(streamRe) || [];
    ms.forEach((u) => {
      u = u.replace(/\\\\\\//g, '/').replace(/&amp;/g, '&');
      // Provenance is part of the dedup key (same rule as
      // postEmbed): javrate's detail DOM names the playlist
      // before activation, and the activated v2-player then
      // fetches that SAME address inside the verified session.
      // URL-only dedup suppressed the bound re-fetch, so the
      // hold only ever saw the unbound DOM capture and expired
      // into the address that answers mpv 403 (Chen #2979).
      const key = u + '|' +
        ((meta && (meta.playAjax || meta.serverAjax)) ? 'ajax' : 'dom');
      if (!seenStream.has(key)) {
        seenStream.add(key);
        post('stream', {url: u, origin: origin || 'dom'}, meta);
      }
    });
    // A SERVER-button click loads its player by JS/AJAX: the answer
    // is often iframe markup or an embed address inside a fetch/XHR
    // response body, captured here the moment it lands instead of
    // waiting for a live iframe poll. A rotated embed host's path
    // need not be player-shaped, so a serverAjax answer is also
    // scanned for the shapes that name an embed address (JSON
    // url/embed/src fields, data-*/href values, src assignments);
    // Dart authorizes that host for this play only and rejects ad
    // hosts outright. Ambient DOM/performance text keeps the
    // strict iframe/player-path shapes and authorizes nothing.
    const serverAjax = !!(meta && meta.serverAjax);
    if (!serverAjax &&
        !/embed|player|stream|<iframe/i.test(text)) return;
    const flat = text.replace(/\\\\\\//g, '/').replace(/\\\\"/g, '"');
    const frameRe =
      /<iframe[^>]+(?:src|data-src|data-embed|data-player|data-url)\\s*=\\s*["']([^"']+)["']/gi;
    let fm;
    while ((fm = frameRe.exec(flat)) !== null) postEmbed(fm[1], origin, meta);
    if (serverAjax) {
      const namedRes = [
        /"(?:url|embed|player|src|link|href|iframe|video)"\\s*:\\s*"(https?:\\/\\/[^"]+)"/gi,
        /(?:data-[a-z-]+|href)\\s*=\\s*["'](https?:\\/\\/[^"']+)["']/gi,
        /(?:src|url|embed|player)\\s*[:=]\\s*["'](https?:\\/\\/[^"']+)["']/gi,
      ];
      for (const re of namedRes) {
        let nm;
        while ((nm = re.exec(flat)) !== null) postEmbed(nm[1], origin, meta);
      }
    }
    const embedRe =
      /https?:\\/\\/[^"'\\s<>]+\\/(?:embed|player|stream|v\\d+-player)[^"'\\s<>]*/gi;
    let em;
    while ((em = embedRe.exec(flat)) !== null) postEmbed(em[0], origin, meta);
  };
  const scanDom = () => {
    try {
      if (document.documentElement) {
        scanText(document.documentElement.outerHTML.slice(0, 2000000), 'dom');
      }
      performance.getEntriesByType('resource').forEach(
        (e) => scanText(e.name, 'performance'));
    } catch (e) {}
  };
  let scans = 0;
  // GetAV feature source: the detail page's own public API
  // (/api/movies/<番號>, same verified session) carries
  // videoSources/deliveries typed raw_*/uc-u_* with .txt HLS
  // playlists the .m3u8/.mp4 scan never sees — only the
  // ambient preview mp4 captured, and playback was a short
  // non-feature (Chen 2026-12-21). Fetch it once per resolve
  // generation, post the preferred full source identity-bound
  // by the 番號 in the request; previewVideoUrl is never
  // taken, and no full source posts nothing (formal failure
  // in Dart, never a preview).
  const getavApiFetch = () => {
    if (dtvSourceId !== 'getav') return;
    const m = location.pathname.match(/[/]videos[/]([a-z0-9][a-z0-9-]*)/i);
    if (!m) return;
    const gen = window.__dtvResolveId || 0;
    const slug = m[1].toLowerCase();
    if (getavApiState.gen !== gen || getavApiState.slug !== slug) {
      getavApiState.gen = gen;
      getavApiState.slug = slug;
      getavApiState.attempts = 0;
      getavApiState.lastAt = 0;
      getavApiState.done = false;
      getavApiState.inFlight = false;
    }
    if (getavApiState.done || getavApiState.inFlight) return;
    // Bounded retry: an HTTP error / empty answer / network
    // failure does not spend the generation — the same title
    // refetches after a pause, up to 4 attempts per reset.
    if (getavApiState.attempts >= 4) return;
    if (Date.now() - getavApiState.lastAt < 1500) return;
    getavApiState.attempts++;
    getavApiState.lastAt = Date.now();
    getavApiState.inFlight = true;
    const attempt = getavApiState.attempts;
    const meta = requestMeta(location.href);
    const diag = (fields) => post('getav-api',
      Object.assign({attempt: attempt}, fields), meta);
    try {
      fetch('/api/movies/' + encodeURIComponent(m[1]),
          {credentials: 'same-origin'})
        .then(r => {
          if (!r.ok) {
            diag({status: r.status, found: 0,
              result: 'http-error'});
            return null;
          }
          return r.json().then(
            data => ({status: r.status, data: data}),
            () => {
              diag({status: r.status, found: 0,
                result: 'json-error'});
              return null;
            });
        })
        .then(answer => {
          getavApiState.inFlight = false;
          if (!answer) return;
          const found = [];
          const walk = (node, key) => {
            if (!node || typeof node !== 'object') return;
            if (Array.isArray(node)) {
              node.forEach(v => walk(v, key));
              return;
            }
            const type = String(
              node.type || node.quality || node.label || '')
              .toLowerCase();
            let url = String(
              node.url || node.src || node.file || '').trim();
            if (url.indexOf('//') === 0) url = 'https:' + url;
            if (url.indexOf('/') === 0) {
              try { url = new URL(url, location.href).href; }
              catch (e) {}
            }
            if (/^https?:[/][/]/i.test(url) &&
                key !== 'previewVideoUrl' &&
                !/preview/i.test(url)) {
              found.push([type, url]);
            }
            Object.keys(node).forEach(k => {
              if (k !== 'previewVideoUrl') walk(node[k], k);
            });
          };
          walk(answer.data, '');
          if (!found.length) {
            diag({status: answer.status, found: 0,
              result: 'no-full-source'});
            return;
          }
          const order = ['raw_1080p','raw_720p','raw_4k',
            'raw_480p','raw_240p','uc-u_1080p','uc-u_720p',
            'uc-u_4k','uc-u_480p'];
          const rank = (t) => {
            const i = order.indexOf(t);
            if (i >= 0) return i;
            if (t.indexOf('raw') === 0) return 20;
            if (t.indexOf('uc') === 0) return 30;
            return 40;
          };
          found.sort((a, b) => rank(a[0]) - rank(b[0]));
          // Post the ranked full sources (best first, bounded):
          // Dart probes in this order and only a proven
          // playlist+segment opens the player. Not added to
          // seenStream: a Dart-side rejection must not suppress
          // the repost after the next guard reset.
          const seen = new Set();
          let posted = 0;
          for (const entry of found) {
            if (posted >= 4 || seen.has(entry[1])) continue;
            seen.add(entry[1]);
            post('stream',
              {url: entry[1], origin: 'getav-api'}, meta);
            posted++;
          }
          getavApiState.done = posted > 0;
          diag({status: answer.status, found: found.length,
            posted: posted, type: found[0][0] || '-',
            result: 'posted'});
        })
        .catch(e => {
          getavApiState.inFlight = false;
          diag({status: 0, found: 0, result: 'network-error',
            error: String((e && e.name) || 'error')});
        });
    } catch (e) {
      getavApiState.inFlight = false;
      diag({status: 0, found: 0, result: 'network-error',
        error: String((e && e.name) || 'error')});
    }
  };
  const scanTimer = setInterval(() => {
    scanDom();
    getavApiFetch();
    if (++scans > 400) clearInterval(scanTimer);
  }, 50);
  try {
    const origFetch = window.fetch;
    if (origFetch) {
      window.fetch = function(input) {
        const reqUrl = typeof input === 'string' ? input : input && input.url;
        const meta = requestMeta(reqUrl);
        try {
          scanText(reqUrl, 'fetch', meta);
        } catch (e) {}
        const pending = origFetch.apply(this, arguments);
        // Player configs often arrive as a fetch/XHR response body
        // and never enter the DOM: scan a clone as text the moment
        // it lands, before any ad redirect can destroy the page.
        try {
          pending.then((r) => {
            try {
              r.clone().text().then(
                (t) => scanText(String(t).slice(0, 500000), 'fetch', meta),
                () => {});
            } catch (e) {}
          }, () => {});
        } catch (e) {}
        return pending;
      };
    }
    const origOpen = XMLHttpRequest.prototype.open;
    XMLHttpRequest.prototype.open = function(method, url) {
      const meta = requestMeta(url);
      try { scanText(url, 'xhr', meta); } catch (e) {}
      try {
        this.addEventListener('load', function() {
          try {
            if (typeof this.responseText === 'string') {
              scanText(this.responseText.slice(0, 500000), 'xhr', meta);
            }
          } catch (e) {}
        });
      } catch (e) {}
      return origOpen.apply(this, arguments);
    };
  } catch (e) {}
  // Popup isolation: a new window must never hijack the main
  // parse (other WebView players refuse window creation
  // outright; Windows denies popups natively and Android routes
  // a popup URL back through the navigation allowlist, where an
  // allowed host would load over the detail/provider page).
  // window.open is locked non-writable so page script cannot
  // restore the native opener after the guard runs; blocked
  // popup hosts post once for diagnosis and the SERVER chain
  // keeps resolving. Jable keeps its exact old behaviour.
  const popupReported = new Set();
  const reportPopup = (url) => {
    const host = hostOf(url);
    if (host && !popupReported.has(host)) {
      popupReported.add(host);
      post('blocked', {what: 'popup', host: host});
    }
  };
  if (dtvClickPass) {
    const blockedOpen = (url) => { reportPopup(url); return null; };
    try {
      Object.defineProperty(window, 'open', {
        value: blockedOpen, writable: false, configurable: false});
    } catch (e) { window.open = blockedOpen; }
  } else {
    window.open = () => null;
  }
  document.addEventListener('click', (e) => {
    const a = e.target && e.target.closest && e.target.closest('a[href]');
    if (!a) return;
    // Never stop this play's own SERVER-button click or a
    // javascript:/void/# anchor control in capture phase: that
    // stopPropagation killed the SERVER handler before it
    // ran (no AJAX, no player iframe; only the ad popunder fetch
    // answered — Chen 2026-12-21 #2972, blocked what=click
    // host=). Those anchors carry no navigation; the site's
    // handler is the control, and any navigation it attempts
    // still faces the allowlist below / in Dart. Jable's guard
    // keeps the old behaviour exactly (dtvClickPass false).
    if (dtvClickPass) {
      const raw = a.getAttribute('href') || '';
      if (/^\\s*(javascript:|void\\s*\\(|#)/i.test(raw)) return;
      const tagged = e.target.closest &&
        e.target.closest('[data-dtv-server]');
      if (tagged && window.__dtvServerClickAt &&
          window.__dtvServerClickGen ===
            (window.__dtvResolveId || 0) &&
          Date.now() - window.__dtvServerClickAt < 5000) return;
      // New-window anchor: even an allowlisted host must not
      // open over the detail/provider page and hijack the main
      // parse (Android loads a popup URL into this same view).
      // Prevent only the navigation when the click is the
      // player's own play icon inside such an anchor, so its
      // handler still runs; otherwise stop the click whole.
      const target = (a.getAttribute('target') || '').toLowerCase();
      if (target === '_blank' || target === '_new') {
        e.preventDefault();
        if (!(dtvDetailFrames && e.target.closest &&
            e.target.closest(
              '.vjs-big-play-button, .jw-icon-display, ' +
              '.plyr__control--overlaid, [class*=big-play], ' +
              '[class*=play-button], [class*=play_btn], ' +
              '[class*=play-icon], video'))) {
          e.stopPropagation();
        }
        reportPopup(a.href);
        return;
      }
    }
    if (!ok(a.href)) {
      // Provider page: the play icon may sit inside an
      // ad anchor; stopping propagation in capture phase killed
      // the player's own handler before it ran. Prevent only
      // the navigation and let the click reach the player.
      if (dtvDetailFrames && e.target.closest &&
          e.target.closest(
            '.vjs-big-play-button, .jw-icon-display, ' +
            '.plyr__control--overlaid, [class*=big-play], ' +
            '[class*=play-button], [class*=play_btn], ' +
            '[class*=play-icon], video')) {
        e.preventDefault();
        post('blocked', {what: 'click-play-pass', host: hostOf(a.href)});
        return;
      }
      e.preventDefault();
      e.stopPropagation();
      post('blocked', {what: 'click', host: hostOf(a.href)});
    }
  }, true);
  document.addEventListener('submit', (e) => {
    const f = e.target;
    if (!f || !f.action) return;
    // A new-window form submit is a popup however allowlisted
    // its action host is; the main parse stays where it is.
    const target = dtvClickPass
      ? (f.getAttribute('target') || '').toLowerCase() : '';
    if (target === '_blank' || target === '_new') {
      e.preventDefault();
      reportPopup(f.action);
      return;
    }
    if (!ok(f.action)) {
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
      // A srcdoc frame's document is the inline content the
      // page itself supplied (Cloudflare Turnstile's widget
      // documents ride about:srcdoc on iOS); blanking its src
      // would destroy that document and strand the human
      // verification. It loads nothing from the network, so
      // keeping it widens no allowlist. Jable's guard keeps
      // its exact old behaviour (dtvClickPass false).
      if (dtvClickPass && f.hasAttribute('srcdoc')) return;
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
      // the detail player frame may have a generic class and a
      // non-player path (Chen 2026-12-21 #2970: blanked before
      // Dart's poll could authorize it, so the in-page player
      // never loaded). Player-container ancestry or a
      // video-shaped box keeps it loaded under the cover; Dart
      // authorizes its host from the detail frame evidence.
      let containerHints = '';
      if (dtvDetailFrames) {
        let node = f;
        for (let depth = 0; depth < 4 && node; depth++) {
          containerHints += ' ' + (node.className || '') + ' ' +
            (node.id || '');
          node = node.parentElement;
        }
      }
      const aspect = f.offsetHeight > 0
        ? f.offsetWidth / f.offsetHeight : 0;
      const embedLike =
        /(^|\\/)(embed|player|stream|v\\d+-player)(\\/|\$|[-_])/i.test(path) ||
        /player|embed|video/i.test((f.className || '') + ' ' + (f.id || '')) ||
        (f.offsetWidth >= 400 && f.offsetHeight >= 225) ||
        (dtvDetailFrames &&
          (/player|embed|video|server/i.test(containerHints) ||
            (f.offsetWidth >= 300 && f.offsetHeight >= 160 &&
              aspect >= 1.35 && aspect <= 2.6)));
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
          // Provider players load their core/hls.js from
          // CDN hosts off the allowlist; removing those scripts
          // left a player page that never initializes and never
          // names a stream. Keep them under the cover (popups
          // and off-allowlist navigation stay blocked, the
          // stream still binds to this authorized page).
          if (dtvDetailFrames) {
            sc.__dtvKept = true;
            reportBlocked('script-kept', sc.src);
            return;
          }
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
    'author','models','channels','latest-updates','hot','actors',
    'actresses','genres','studios','makers','series','directors',
    'database','codes','games','game','terms','privacy','dmca',
    'report','about','contact','login','register',
    // Listing/index sections with a slug segment (javrate nav
    // cards, Chen 2026-12-21); detail shapes contain none.
    'type','types','list','listing','channel','genre','actress',
    'star','stars','maker','studio','model'];
  const clean = (t) => (t || '').trim().replace(/\s+/g, ' ');
  const durationOf = (t) => {
    const m = (t || '').match(/\b\d{1,2}:\d{2}(?::\d{2})?\b/);
    return m ? m[0] : '';
  };
  // GetAV/huaduys precise runtime (Chen 2026-12-23: GetAV
  // poster time wrong, some works none; huaduys 動漫 some
  // show, some do not). The first colon-time in the whole
  // card text can be an upload date's time-of-day or another
  // meta number, and minute-shaped runtimes (120分鐘 /
  // 1小時30分 / 120:30) never matched at all. Prefer a leaf
  // element whose whole text is the runtime (the site's own
  // duration chip), then a 3-part h:mm:ss, never a time
  // glued to a date; normalize minute shapes to h:mm:ss.
  // No site-given runtime -> '' (never a fabricated time).
  const preciseDurationOf = (box) => {
    const shape = /^\d{1,3}:\d{2}(?::\d{2})?$/;
    const minutes = /^(\d{1,4})\s*(?:分鐘|分钟|min)$/i;
    const hours = /^(\d{1,2})\s*(?:小時|小时|h)\s*(\d{1,2})?\s*(?:分鐘|分钟|分|m)?$/i;
    const normalize = (t) => {
      if (shape.test(t)) {
        const parts = t.split(':').map(Number);
        if (parts.some(x => x > 599)) return '';
        if (parts.length === 3 && (parts[1] > 59 || parts[2] > 59)) return '';
        if (parts.length === 2 && parts[1] > 59) return '';
        return t;
      }
      let m = t.match(minutes);
      if (m) {
        const total = parseInt(m[1]);
        if (total < 1 || total > 999) return '';
        return Math.floor(total / 60) + ':' +
          String(total % 60).padStart(2, '0') + ':00';
      }
      m = t.match(hours);
      if (m) {
        const total = parseInt(m[1]) * 60 + parseInt(m[2] || '0');
        if (total < 1 || total > 999) return '';
        return Math.floor(total / 60) + ':' +
          String(total % 60).padStart(2, '0') + ':00';
      }
      return '';
    };
    const leaves = [...box.querySelectorAll('span,div,time,em,i,b,small,p')]
      .filter(el => el.children.length === 0);
    for (const el of leaves) {
      const value = normalize(clean(el.textContent));
      if (value) return value;
    }
    const text = clean(box.textContent)
      .replace(/\d{4}[-/]\d{1,2}[-/]\d{1,2}\s+\d{1,2}:\d{2}(?::\d{2})?/g, ' ')
      .replace(/\d{1,2}[-/]\d{1,2}\s+\d{1,2}:\d{2}(?::\d{2})?/g, ' ');
    const three = text.match(/\b\d{1,2}:\d{2}:\d{2}\b/);
    if (three && normalize(three[0])) return three[0];
    const two = text.match(/\b\d{1,3}:\d{2}\b/);
    if (two && normalize(two[0])) return two[0];
    const mins = text.match(/\b\d{1,4}\s*(?:分鐘|分钟)\b/);
    if (mins) return normalize(clean(mins[0]));
    return '';
  };
  const workPath = (href) => {
    let path = '';
    try { path = new URL(href).pathname; } catch (e) { return false; }
    // GetAV/5lxtv works have one exact shape (verified 2026-12-21:
    // /zh-TW/videos/<番號> and /videos/<id>). Without this, their
    // category links (/zh-TW/censored, /uncensored) counted as
    // foreign work links, the card container never climbed to the
    // poster sibling, and every poster was invisible.
    const host = location.hostname.toLowerCase();
    if (host === 'getav.net' || host.endsWith('.getav.net')) {
      return /^\/zh-TW\/videos\/[a-z0-9][a-z0-9_-]*\/?$/i.test(path);
    }
    if (host === '5lxtv.com' || host.endsWith('.5lxtv.com')) {
      return /^\/videos\/[^/]+\/?$/.test(path);
    }
    // javrate works have one exact shape (verified live
    // 2026-12-21: /movie/detail/<uuid>.html). Without this,
    // actress profiles (/actor/detail/<uuid>.html, poster +
    // stats) and the AV女優選片 index passed as work links,
    // became cards, and also blocked the card container from
    // climbing to the real poster's sibling (Chen #2972).
    if (host === 'javrate.com' || host.endsWith('.javrate.com')) {
      return /^\/movie\/detail\/[^/]+\.html$/i.test(path);
    }
    // ppnix works live only at /tw/{movie|tv}/{numeric id}.html;
    // the filter listings (/tw/movie/---0-.html) otherwise count
    // as foreign work links and stop the card container climbing
    // to the heading that carries the real title (Chen
    // 2026-12-21: 電視劇 titles showed the year/episode badge).
    if (host === 'ppnix.com' || host.endsWith('.ppnix.com')) {
      return /^\/tw\/(movie|tv)\/\d+\.html$/.test(path);
    }
    // gimyai works: /detail/<id>.html, /play/<id>-<line>-<ep>.html;
    // explore/find/genre listings never count as work links.
    if (host === 'gimyai.tw' || host.endsWith('.gimyai.tw')) {
      return /^\/(detail\/\d+|play\/\d+-\d+-\d+)\.html$/.test(path);
    }
    // 黃果影片 works: /series/<code> and /video/<code> only;
    // the generic rule's 'series' nav segment rejected every
    // series card, and /videos category/filter listings must
    // never count as work links.
    if (host === 'huangguo.video' || host.endsWith('.huangguo.video')) {
      return /^\/(series|video)\/[^/]+\/?$/.test(path);
    }
    // MacCMS listing shapes (huaduys subcategory type links,
    // Chen 2026-12-21) are categories, never works.
    const lower = path.toLowerCase();
    if (lower.includes('/vod/type/') || lower.includes('/vodtype/') ||
        lower.includes('/vod/search') || lower.includes('/vodsearch') ||
        lower.includes('/vod/show/') || lower.includes('/vodshow/') ||
        lower.includes('/type/id/')) {
      return false;
    }
    // MacCMS detail/play shapes are works by construction,
    // including query-style index.php?m=vod-detail-id-<n>.html
    // whose single path segment failed the generic rule below
    // (huaduys category with no works, Chen 2026-12-21).
    let query = '';
    try { query = new URL(href).search.toLowerCase(); } catch (e) {}
    if (/\/(vod\/detail\/id\/\d+|vod\/play\/id\/\d+|voddetail\/?\d+|vodplay\/\d+)/
          .test(lower) ||
        /[?&]m=vod-(detail|play)-id-\d+/.test(query)) {
      return true;
    }
    if (host === 'supjav.com' || host.endsWith('.supjav.com') ||
        host === 'supjav.blog' || host.endsWith('.supjav.blog')) {
      return /^\/(zh|en|ja)\/(video\/[^/]+|[^/]+\.html)\/?$/i.test(path);
    }
    const segments = path.split('/').filter(Boolean);
    // huaduys detail addresses may be single-segment; the
    // poster/badge card evidence is judged in Dart, and nav /
    // category labels are junk-filtered there and below.
    if (/(^|\.)huaduys\.(org|vip|com)$/i.test(host)) {
      return segments.length >= 1 &&
        !segments.some(x => navSeg.includes(x.toLowerCase()));
    }
    if (segments.length < 2) return false;
    return !segments.some(x => navSeg.includes(x.toLowerCase()));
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
    // Jable extraction is device-verified and untouched:
    // the round11-B shapes below never run on its host.
    const jableHost = /(^|\.)jable\.tv$/i.test(location.hostname);
    const lazyAttrs = ['data-src','data-lazy-src','data-original',
      'data-lazyload','data-lazy','data-echo','data-bg','data-background',
      'data-poster','data-cover','data-thumb','data-image','poster',
      'data-background-image','data-srcset',
      // Remaining lazy shapes (round11-B supjav/GetAV
      // posterless cards): srcset/original variants and
      // full-size names other themes use for the same slot.
      ...(jableHost ? [] : ['data-lazy-srcset','data-original-src',
        'data-img','data-full','data-full-src','data-large','data-hd',
        'data-thumbnail'])];
    const imgEls = root.matches && root.matches('img, source, video')
      ? [root, ...root.querySelectorAll('img, source, video')]
      : [...root.querySelectorAll('img, source, video')];
    imgEls.forEach(img => {
      for (const attr of [...lazyAttrs, 'srcset', 'src']) {
        const v = img.getAttribute(attr);
        if (!v) continue;
        if (attr === 'srcset' || attr === 'data-srcset' ||
            attr === 'data-lazy-srcset') {
          // Largest candidate first: Dart takes the first
          // usable cover, and the smallest srcset entry is a
          // blurry thumb (GetAV covers only partly readable).
          // A srcset URL may itself carry commas (image-CDN
          // transforms w_400,h_600, optimizer queries): the
          // entry boundary is whitespace + descriptor, never a
          // bare comma — splitting on commas truncated such
          // covers into dead prefixes (FC2-class local covers
          // stayed posterless while hash-path covers showed).
          const entries = [];
          const tokens = v.split(/\s+/).filter(Boolean);
          for (let ti = 0; ti < tokens.length; ti++) {
            let url = tokens[ti];
            if (url.endsWith(',')) {
              // Descriptorless entry; commas inside the URL
              // itself survive because only the token-final
              // comma is the separator.
              url = url.replace(/,+$/, '');
              if (url) entries.push([url, '']);
              continue;
            }
            let descriptor = '';
            const next = tokens[ti + 1] || '';
            if (/^\d+(?:\.\d+)?[wx],?$/.test(next)) {
              descriptor = next.replace(/,$/, '');
              ti++;
            }
            entries.push([url, descriptor]);
          }
          entries.sort((a, b) =>
            (parseInt(b[1]) || 0) - (parseInt(a[1]) || 0));
          entries.forEach(e => raws.push(e[0]));
        } else {
          raws.push(v);
        }
      }
      if (img.currentSrc) raws.push(img.currentSrc);
    });
    // MacCMS themes (huaduys) often carry the poster only as a
    // lazy attribute or CSS background on the thumb anchor/div,
    // with no <img> at all — every poster read empty (Chen
    // 2026-12-21). Harvest those from the card box too; Dart
    // drops placeholders/logos from the candidates.
    const boxEls = [root, ...root.querySelectorAll(
      'a, div, span, [data-original], [data-src], [style]')];
    for (const el of boxEls.slice(0, 24)) {
      if (!el.getAttribute) continue;
      for (const attr of lazyAttrs) {
        const v = el.getAttribute(attr);
        if (v) raws.push(v);
      }
      const style = el.getAttribute('style') || '';
      const bg = style.match(/url\(\s*['"]?([^'")]+)['"]?\s*\)/i);
      if (bg) raws.push(bg[1]);
    }
    // <noscript> poster (round11-B): with JS on, the
    // noscript <img> is inert text, never a DOM image, so
    // themes that park the real poster there read coverless.
    // Parse its markup text for the same lazy/src shapes.
    if (!jableHost && root.querySelectorAll) {
      for (const ns of root.querySelectorAll('noscript')) {
        const html = ns.textContent || '';
        const re = /(?:data-src|data-original|data-lazy-src|src)\s*=\s*["']([^"']+)["']/gi;
        let m;
        while ((m = re.exec(html)) !== null) raws.push(m[1]);
      }
    }
    // CSS-class background poster: no inline style and no
    // <img>, the cover rides a stylesheet background on the
    // card box. Computed style is the only read; bounded to
    // the first few box elements and only when nothing else
    // named a cover, so the common path pays nothing.
    if (!jableHost && raws.length === 0 && root.querySelectorAll) {
      const els = [root,
        ...root.querySelectorAll('a, div, span')].slice(0, 8);
      for (const el of els) {
        try {
          const bg = getComputedStyle(el).backgroundImage || '';
          const m = bg.match(/url\(\s*['"]?([^'")]+)['"]?\s*\)/i);
          if (m) raws.push(m[1]);
        } catch (e) {}
      }
    }
    return raws.slice(0, 16);
  };
  // javrate/huaduys nav and subcategory anchors live in nav /
  // header / footer / menu containers and became posterless
  // cards (Chen 2026-12-21); on those two hosts a work card is
  // never inside one. Other sources keep the generic rule.
  const navCardHost = /(^|\.)(javrate\.com|huaduys\.(org|vip|com))$/i
    .test(location.hostname);
  // 5lxtv ranking rail (Chen #2993: 排行影片誤入目錄/集數、
  // 多張海報）: the category/detail page carries a ranking /
  // related rail whose /videos/<id> anchors harvested exactly
  // like grid cards, so other categories' works entered this
  // catalog (and a work in both grid and rail unioned the
  // rail's poster candidates onto its card). A work anchor
  // inside a ranking/related/aside section is never a catalog
  // card. Section evidence is structural: an <aside>, a
  // rank/ranking/related/recommend marker on a small section,
  // or a ranking heading labelling a small section — the
  // main grid container (many works, category heading) can
  // never match, so the real catalog is untouched. Cached
  // per section node; the work-count scan runs once each.
  const lxHost = /(^|\.)5lxtv\.com$/i.test(location.hostname);
  const railHeading =
    /排行|排行榜|熱門榜|人氣榜|觀看榜|相關推薦|推薦影片|推薦視頻|猜你喜歡|ranking|leaderboard/i;
  const railSectionCache = new WeakMap();
  const isRailSection = (node) => {
    if (railSectionCache.has(node)) return railSectionCache.get(node);
    let rail = false;
    const tag = (node.tagName || '').toLowerCase();
    if (tag === 'aside') {
      rail = true;
    } else if (tag !== 'body' && tag !== 'main' && node.querySelectorAll) {
      const className = typeof node.className === 'string'
        ? node.className : '';
      const marker = className + ' ' + (node.id || '') + ' ' +
        (node.getAttribute ? (node.getAttribute('aria-label') || '') : '');
      let labelled = /rank|ranking|leaderboard|sidebar|related|recommend/i
        .test(marker);
      if (!labelled) {
        const heads = node.querySelectorAll(
          ':scope > h1, :scope > h2, :scope > h3, :scope > h4, ' +
          ':scope > [class*="title" i], :scope > [class*="head" i]');
        // Short labels only: a work title mentioning 排行 is
        // a card heading, never a rail heading.
        heads.forEach(h => {
          const label = clean(h.textContent);
          if (label.length <= 16 && railHeading.test(label)) {
            labelled = true;
          }
        });
        const prev = node.previousElementSibling;
        if (!labelled && prev &&
            /^(h1|h2|h3|h4)$/i.test(prev.tagName || '') &&
            clean(prev.textContent).length <= 16 &&
            railHeading.test(clean(prev.textContent))) {
          labelled = true;
        }
      }
      if (labelled) {
        const works = [...node.querySelectorAll('a[href]')]
          .filter(x => workPath(x.href)).length;
        rail = works > 0 && works <= 30;
      }
    }
    railSectionCache.set(node, rail);
    return rail;
  };
  const inRankingRail = (a) => {
    if (!lxHost) return false;
    let node = a.parentElement;
    for (let depth = 0; depth < 7 && node; depth++) {
      if (isRailSection(node)) return true;
      node = node.parentElement;
    }
    return false;
  };
  document.querySelectorAll('a[href]').forEach(a => {
    const href = a.href;
    // A fragment suffix must not discard a real detail link
    // (themes append #… anchors); a bare '#'/same-page link has
    // a listing path and fails workPath on shape alone.
    if (!href || !workPath(href)) return;
    if (inRankingRail(a)) return;
    if (navCardHost && a.closest(
        'nav, header, footer, [class*="nav" i], [class*="menu" i], ' +
        '[class*="categor" i], [class*="filter" i], [id*="nav" i], ' +
        '[id*="menu" i], [id*="categor" i]')) return;
    const box = containerOf(a);
    // ppnix titles live in an h2/h3 heading beside the poster
    // anchor; the h4-h6-only selector missed it, so the poster
    // anchor's badge text (year + episode fraction) became the
    // title (Chen 2026-12-21). Other sources keep their selector.
    const ppnixHost = /(^|\.)ppnix\.com$/i.test(location.hostname);
    const heading = box.querySelector(ppnixHost
      ? 'h2 a, h3 a, h6 a, h5 a, h4 a, h2, h3, h6, h5, h4, ' +
        '[class*=title] a, [class*=title]'
      : 'h6 a, h5 a, h4 a, h6, h5, h4, [class*=title] a, [class*=title]');
    const detail = box.querySelector('.detail a, .detail, .sbox');
    const img = box.querySelector('img');
    // On javrate/huaduys the anchor's own title / poster alt is
    // the work title; a heading found by climbing the card box
    // can be the section/category heading instead (Chen
    // 2026-12-21 cards titled with category names). Other
    // sources keep the heading-first order their cards need.
    // ppnix: first candidate that is not a year/episode/score
    // badge or bare numeric id — the poster anchor's own text is
    // exactly that badge (「20268 / 30」, or a bare year on 電影）.
    const badgeTitle = (t) =>
      /^(19|20)\d{2}$/.test(t) ||
      /^(19|20)\d{2}\s*\d{1,4}\s*\/\s*\d{1,4}$/.test(t) ||
      /^\d{1,4}\s*\/\s*\d{1,4}$/.test(t) ||
      /^(19|20)\d{2}\s*(更新至|第)?\d{1,4}\s*集$/.test(t) ||
      /^\d{1,4}\s*集$/.test(t) ||
      /^(19|20)\d{2}\s*\d\.\d$/.test(t) ||
      /^\d+$/.test(t);
    let title = ppnixHost
      ? [clean(heading && heading.textContent), clean(a.title),
         clean(img && img.alt), clean(detail && detail.textContent),
         clean(a.textContent)].find(t => t && !badgeTitle(t)) || ''
      : navCardHost
      ? clean(a.title) || clean(img && img.alt) ||
        clean(heading && heading.textContent) ||
        clean(detail && detail.textContent) || clean(a.textContent)
      : clean(heading && heading.textContent) ||
        clean(detail && detail.textContent) ||
        clean(a.title) || clean(img && img.alt) || clean(a.textContent);
    let duration = /(^|\.)(getav\.net|huaduys\.(org|vip|com))$/i
          .test(location.hostname)
        ? preciseDurationOf(box)
        : durationOf(box.textContent);
    // gimyai cards badge their status (.poster__status:
    // 更新至25集 / 35集全 / 已完結 / HD), never a runtime.
    // Harvesting only a runtime left duration empty, so Dart
    // badged every work 共1集 while the detail page showed
    // the real count (Chen iOS 2026-12-23). The status rides
    // the duration field; Dart parses its episode count.
    if (/(^|\.)gimyai\.tw$/i.test(location.hostname)) {
      const status = a.querySelector('.poster__status') ||
        box.querySelector('.poster__status');
      const statusText = clean(status && status.textContent);
      if (statusText) duration = statusText;
    }
    // 黃果影片 series cards badge 更新至N集/共N集/全N集
    // (native huangguoCardEpisodeTotal); harvesting only a
    // runtime left the count unknown. The badge rides
    // duration; Dart parses its episode count. A bare 第N集
    // is an episode label, never a total.
    if (/(^|\.)huangguo\.video$/i.test(location.hostname)) {
      const badge = clean(box.textContent).match(
        /(?:更新至|更新到|共|全)\s*0*\d+\s*(?:集|话|話|期)/);
      if (badge) duration = clean(badge[0]);
    }
    // ppnix poster anchor badges 「2026 8 / 30」 (year, current
    // episode / total; fused 「20268 / 30」 in one text node).
    // The denominator is the work's episode count and must
    // ride duration as 共N集 — harvesting only a runtime left
    // it empty, so Dart badged every 電視劇 共1集 outside while
    // the detail page listed all episodes (Chen 2026-12-24).
    // Year-prefixed in the card box, or a bare fraction as the
    // poster anchor's whole text; a date (2026/8/30) never
    // matches, and total must cover the current episode.
    if (ppnixHost) {
      const fractionOf = (t) => {
        const m = clean(t).match(
          /(?:^|\s)(?:19|20)\d{2}\s*(\d{1,4})\s*\/\s*(\d{1,4})(?=\s|$)/) ||
          clean(t).match(/^(\d{1,4})\s*\/\s*(\d{1,4})$/);
        if (!m) return 0;
        const current = parseInt(m[1]);
        const total = parseInt(m[2]);
        return total >= 1 && total <= 9999 && current >= 1 &&
            current <= total ? total : 0;
      };
      const ppnixTotal = fractionOf(a.textContent) ||
        fractionOf(box.textContent);
      if (ppnixTotal > 0) duration = '共' + ppnixTotal + '集';
    }
    title = clean(title.replace(/\b\d{1,2}:\d{2}(?::\d{2})?\b/g, ' '));
    // 5lxtv episode identity lives in the card meta line, never
    // the heading (verified live 2026-12-22): every episode of
    // one work carries the identical heading （沉淪之血 ×10 in
    // search, heading sometimes ending in a dangling 【 as in
    // 孤獨人妻【) and only the meta says 更新中第 N 集 · date /
    // 第 N 集 · date. Harvesting the heading alone gave Dart
    // ten identical titles with no episode number, so no title
    // grammar could ever fold them. Append the meta episode to
    // the title for Dart's grouping; a series card instead
    // badges its total (沉淪之血 10 集 ▶ views, no runtime) —
    // carry that as the 共N集 badge, never an episode number.
    if (lxHost && title) {
      const boxText = clean(box.textContent);
      if (!/第\s*\d+\s*[集話话回]/.test(title)) {
        // Meta shapes: 更新中第 N 集 · date (verified live),
        // plus separator/date variants and a bare 更新中第N集
        // tail. H動漫畫 cards badge 第N話 with no date at all
        // (Chen 2026-12-24: 3 episodes showed as 1) — a bare
        // 第N[話回] meta tail / separator / view count is this
        // card's episode too. 更新至/共/全第N集 is a
        // total/latest marker, never this card's episode, and
        // must not append (prefix guard below).
        const meta = boxText.match(
          /第\s*(\d{1,4})\s*集\s*[·・]\s*\d{4}[-/]\d{1,2}[-/]\d{1,2}/) ||
          boxText.match(
            /第\s*(\d{1,4})\s*[集話话回]\s*[·・|｜]\s*(?:\d{1,2}[-/]\d{1,2}|\d+\s*(?:小時|小时|天|分鐘|分钟)前)/) ||
          boxText.match(/更新中\s*第\s*(\d{1,4})\s*[集話话回](?!\s*集)/) ||
          boxText.match(
            /第\s*(\d{1,4})\s*[話话回](?=\s*(?:[·・|｜/▶]|$|\d+\s*(?:次|觀看|观看|views?)))/i) ||
          boxText.match(
            /第\s*(\d{1,4})\s*集(?=\s*[·・|｜▶])/);
        if (meta && !/(?:更新至|更新到|共|全)\s*$/.test(
            boxText.slice(0, meta.index))) {
          title = clean(title.replace(/[【\[(（]+$/, '') +
            ' 第' + meta[1] + '集');
        }
      }
      if (!duration) {
        const total = boxText.match(/(?:^|\s)(\d{1,4})\s*集\s*▶/);
        if (total && parseInt(total[1]) > 1) {
          duration = '共' + total[1] + '集';
        }
      }
    }
    if (nav.has(title.toLowerCase())) title = '';
    // Index/footer/feature labels are not works (GetAV junk cards).
    const junkTitles = new Set(['演員','題材','片商','系列','番號','導演',
      '資料庫','遊戲中心','服務條款','隱私政策','dmca','檢舉濫用',
      'ai去碼','字幕','4k4k','熱門','有碼','無碼','4k','中文字幕','英文字幕',
      '新作','最新更新','女優','標籤','排行','加入桌面','收藏',
      // javrate nav + huaduys category/subcategory labels
      // (Chen 2026-12-21 screenshots), trad + simplified.
      '無碼a片','日本a片','國產av','av女優','av女優選片',
      '全部av女優','女優選片','分類找片','最多人看',
      '無碼破解','最新a片','中文字幕a片','手指插入','a片廠商',
      '官方電報群','成人直播','標籤找a片','最新上架','最多觀看',
      '無字幕','无字幕','國產',
      '国产','動漫','动漫','動畫','动画','歐美','欧美','中字無碼',
      '中字无码','中字有碼','中字有码','步兵無碼','步兵无码',
      '騎兵有碼','骑兵有码','糖心vlog','國產傳媒','国产传媒',
      '國產精品','国产精品','中字裡番','中字里番','3d動漫',
      '3d动漫','ai短劇','ai短剧','歐美中字','欧美中字','廣告','广告',
      // Sort-window tabs, never works (supjav 熱門 Day/Week/Month).
      'day','week','month','today','本日','今日','本週','本月']);
    if (junkTitles.has(title.trim().toLowerCase())) return;
    // Footer copyright line, never a work (huaduys category
    // showing only Copyright © …, Chen 2026-12-21).
    const lowerTitle = title.trim().toLowerCase();
    if (lowerTitle.includes('©') || lowerTitle.startsWith('copyright') ||
        lowerTitle.includes('版權所有') || lowerTitle.includes('版权所有') ||
        lowerTitle.includes('all rights reserved')) return;
    // 5lxtv one card, one poster (Chen #2993 多張海報）: the
    // climbed container can hold neighbouring rail/avatar
    // images whose addresses unioned onto this card as
    // candidates. Only an image bound to this work may
    // poster it: the anchor's own image, an image inside a
    // same-work anchor, or the container's sole image (a
    // sibling poster with no rival). With several unbound
    // images, only the anchor's own lazy/background
    // attributes count. Srcset variants of that one image
    // stay.
    const boxImgs = lxHost ? [...box.querySelectorAll('img')] : [];
    const ownImg = a.querySelector('img') ||
      boxImgs.find(im => {
        const link = im.closest('a[href]');
        return link && link.href === a.href;
      }) ||
      (boxImgs.length === 1 ? boxImgs[0] : null);
    const covers = lxHost
      ? (ownImg ? coverRaws(ownImg) : coverRaws(a))
      : coverRaws(box);
    if (!title && covers.length === 0) return;
    out.push({title, url: href, covers, duration});
  });
  let next = '';
  // rel=next usually lives on a <link> in <head>, not an <a> —
  // the a-only selector missed it on every such site.
  const relNext = document.querySelector(
      'link[rel="next"][href], a[rel="next"][href]');
  if (relNext) next = relNext.href;
  // Every pagination link (numbered pages included), so Dart
  // can follow the site's own page address shape instead of a
  // derived guess (xo/javrate 載入更多沒反應， Chen 2026-12-21:
  // their pager markup matched none of the container selectors,
  // so no site next link was ever harvested). Container shapes
  // first, then any anchor whose label is a page number or a
  // next-page label, or whose href carries a page marker —
  // Dart re-validates every row against this listing's identity
  // (verificationSameListing), so site-wide harvesting cannot
  // page the catalog into another category.
  const pages = [];
  const pageSeen = new Set();
  const addPage = (label, url) => {
    const key = label + '|' + url;
    if (!url || pageSeen.has(key)) return;
    pageSeen.add(key);
    pages.push({label, url});
  };
  const nextLabel = /下一[頁页]|next\s*(page)?|›|»|→/i;
  for (const a of document.querySelectorAll(
      '.pagination a[href], [class*=pagination] a[href], ' +
      '[id*=pagination] a[href], .pager a[href], ' +
      '[class*=pager] a[href], .page a[href], .pages a[href], ' +
      '[class*=paging] a[href], [class*=pagenavi] a[href], ' +
      '[class*=page-numbers] a[href], .nav-links a[href], ' +
      '[class*=page-nav] a[href], [aria-label*=pagination i] a[href]')) {
    const label = clean(a.textContent);
    if (label && label.length <= 16) addPage(label, a.href);
    if (!next && (nextLabel.test(label) ||
        /next/i.test(a.className || '') ||
        /next/i.test(a.getAttribute('title') || ''))) {
      next = a.href;
    }
  }
  document.querySelectorAll('a[href]').forEach(a => {
    let u;
    try { u = new URL(a.href); } catch (e) { return; }
    if (u.hostname !== location.hostname) return;
    const label = clean(a.textContent);
    const pageHref = /[?&](page|p|pg|from)=\d+/.test(u.search) ||
        /\/page\/\d+(\.html?)?\/?$/.test(u.pathname) ||
        /\/\d+\/?$/.test(u.pathname);
    if (/^\d{1,4}$/.test(label) || nextLabel.test(label) ||
        (pageHref && label.length <= 16)) {
      if (label.length <= 16) addPage(label, a.href);
      if (!next && nextLabel.test(label)) next = a.href;
    }
  });
  // Site categories in DOM order, strictly category addresses
  // only: Jable /categories/`slug`/, supjav /zh/popular and
  // /zh/category/`slug` (Chen 2026-12-20). The sort menu reuses
  // the listing paths with a ?sort_by= query （新片優先/熱度優先)
  // and the Telegram/external links are not categories — both
  // are excluded here and again in Dart
  // (verificationSiteCategories). Labels lose trailing counts.
  const categories = [];
  const macCategories = [];
  // Same registrable domain, not the exact host: huaduys lands
  // on a rotating mirror subdomain and its nav links may point
  // at a sibling subdomain (Chen 2026-12-21). Dart re-validates.
  const sameSite = (host) => {
    const reg = (h) => h.toLowerCase().split('.').slice(-2).join('.');
    if (reg(host) === reg(location.hostname)) return true;
    // huaduys mirrors rotate across TLDs (.org live family,
    // .vip/.com mirrors): nav on a sibling TLD is the same
    // site; Dart re-validates every row.
    return /(^|\.)huaduys\.(org|vip|com)$/i.test(host) &&
      /(^|\.)huaduys\.(org|vip|com)$/i.test(location.hostname);
  };
  document.querySelectorAll('a[href]').forEach(a => {
    let path = '';
    let search = '';
    try {
      const u = new URL(a.href);
      if (!sameSite(u.hostname)) return;
      // GetAV category links carry ?sort=latest&page=1 (Chen's
      // AI去碼 link); dropping sort-query links here is why
      // categories=4 on device. Dart's label allowlist keeps
      // sort-menu labels out of chips and routes them to
      // 排序與篩選 instead.
      // 5lxtv sort tabs ride ?sort=views and javrate sort
      // listings may carry a sort query too (audit C): those
      // rows feed 排序與篩選 in Dart, never chips.
      // 黃果影片 sort/order/tag links are its 排序與篩選
      // options (Dart verificationHuangguoFilterGroups);
      // dropping sort-query rows here left the panel empty.
      const sortHost =
        /(^|\.)(getav\.net|5lxtv\.com|javrate\.com|huangguo\.video)$/i
        .test(location.hostname);
      if (!sortHost &&
          [...u.searchParams.keys()].some(k => /sort/i.test(k))) return;
      path = u.pathname;
      search = u.search.toLowerCase();
    } catch (e) { return; }
    const strictShape = /^\/categories\/[^\/]+\/?$/.test(path) ||
        /^\/zh\/(popular|category\/[^\/]+)\/?$/.test(path);
    // Generic verification sources (2026-12-20 batch) harvest
    // their own navigation links; Dart re-validates the path
    // shape per source, so detail/search links never chip.
    const inNav = !!a.closest(
        'nav, header, aside, [class*="nav" i], [class*="menu" i], ' +
        '[class*="categor" i], [class*="sidebar" i], ' +
        '[class*="drawer" i], [class*="filter" i], ' +
        '[class*="screen" i], [class*="type" i], [id*="nav" i], ' +
        '[id*="menu" i], [id*="categor" i], [id*="sidebar" i]');
    // Generic verification sources keep category links in
    // sidebars/drawers/channel grids (GetAV/5lxtv) and MacCMS
    // type listings are categories by shape (huaduys); Dart
    // re-validates against per-source allowlists (Chen 2026-12-21).
    const segments = path.split('/').filter(Boolean);
    const listingShape = segments.length >= 1 && segments.length <= 3 &&
        !segments.some(x => navSeg.includes(x));
    const macType = /\/(vod\/type\/id\/\d+|vodtype\/[^/]+)(\.html)?\/?$/
          .test(path) ||
        /[?&]m=vod-(type|show)-id-\d+/.test(search);
    // MacCMS filter-panel links (huaduys 按類型/按字母：
    // /index.php/vod/show/id/<n>/letter/<A>.html) are harvested
    // for the 排序與篩選 panel; Dart label allowlists keep them
    // out of the chip row and the card grid.
    const macShow = /\/(vod\/show(\/|$)|vodshow\/)/i.test(path);
    // javrate hashtag/tag listings are 排序與篩選 options
    // (audit C); harvest them by shape even outside nav
    // containers — Dart re-validates label and host.
    const tagShape = /(^|\.)javrate\.com$/i.test(location.hostname) &&
        /\/(tags?|keywords?|genre|type)\//i.test(path);
    if (!strictShape && !inNav && !listingShape && !macType && !macShow &&
        !tagShape) return;
    if (path === '/') return;
    const heading = a.querySelector('h6, h5, h4, [class*=title]');
    const name = clean(heading && heading.textContent) ||
      clean(a.textContent)
        .replace(/[\s(（]*[\d,]+\s*(部影片|部|個|个)?[)）]?\s*$/, '').trim();
    if (name && !/telegram|優先|排序/i.test(name) &&
        !['演員','題材','片商','系列','番號','導演','資料庫','遊戲中心',
          '服務條款','隱私政策','DMCA','檢舉濫用','女優','標籤',
          '排行','加入桌面','收藏','首頁'].includes(name)) {
      // MacCMS type/show rows (huaduys chips + 排序與篩選
      // subcategories/A-Z) go first: the site-wide harvest
      // otherwise fills the 240-row cap with work/nav anchors
      // and the filter links never reach Dart.
      (macType || macShow ? macCategories : categories)
        .push({name, url: a.href});
    }
  });
  // GetAV/5lxtv duplicate anchors (poster + title, grid +
  // rail) merge here, before the item cap: rows were sliced
  // at 240 anchors, so a full page of split-anchor works
  // truncated at roughly half its works and the count read
  // incomplete however complete the page was (Chen #2993
  // 有碼數量不完整）. First position wins; a substantially
  // longer later title is the work's name (poster anchor
  // carries badges + 番號）, covers union bounded. Other
  // sources keep their Dart-side merge untouched.
  const dedupeHost = /(^|\.)(getav\.net|5lxtv\.com)$/i
    .test(location.hostname);
  let cardsOut = out;
  if (dedupeHost) {
    const byUrl = new Map();
    const merged = [];
    for (const card of out) {
      const key = card.url.split('#')[0].replace(/\/$/, '');
      const prev = byUrl.get(key);
      if (!prev) {
        byUrl.set(key, card);
        merged.push(card);
        continue;
      }
      // An episode-marked duplicate title （第N集 from the
      // meta line) beats the same work's markerless heading
      // however short the suffix is; first-wins here dropped
      // the only episode number before Dart grouping.
      const episodeMarked = (t) => /第\s*\d+\s*[集話话]/.test(t || '');
      if (card.title &&
          (!prev.title ||
           (episodeMarked(card.title) && !episodeMarked(prev.title)) ||
           (card.title.length >= prev.title.length + 12 &&
            prev.title.length < 40))) {
        prev.title = card.title;
      }
      if (!prev.coverData && card.coverData) {
        prev.coverData = card.coverData;
        // Provenance rides with the bytes: without it Dart
        // binding treated the capture as unknown-origin and
        // dropped it with any rejected primary.
        prev.coverDataSrc = card.coverDataSrc || '';
      }
      for (const cover of card.covers) {
        if (!prev.covers.includes(cover)) prev.covers.push(cover);
      }
      prev.covers = prev.covers.slice(0, 16);
      if (!prev.duration) prev.duration = card.duration;
    }
    cardsOut = merged;
  }
  // GetAV posters: DOM <img> entries are mostly placeholders;
  // the full cover for every work rides the Next.js RSC
  // stream (self.__next_f) as localImg beside the work id
  // (reference implementations). Pair 番號 -> localImg
  // structurally first: the object chunk holding the
  // localImg names its work, however long the title/metadata
  // between id and image runs. A chunk naming two works at
  // its own field level is ambiguous and pairs nothing
  // （寧缺勿錯圖）; ids nested inside it (related works,
  // actress/tag objects) do not veto the work's own direct
  // id — that over-rejection left many 無碼 works coverless
  // while their localImg sat beside a direct id. Only a
  // chunk naming none (nested cover object) expands to its
  // parent object, then falls back to the nearest id with
  // no other work id between them.
  // The RSC stream arrives split across many
  // self.__next_f.push([1,"…"]) script fragments, and a
  // fragment boundary can cut a work object (or the
  // localImg address itself) in half: reading raw innerHTML
  // paired a truncated address or none at all. Stitching
  // the fragments' parsed contents back together restores
  // the stream before pairing; innerHTML is the fallback
  // when no fragment carries localImg.
  // The id side is anchored on the harvested cards' own
  // slugs, never on a guessed 番號 shape: 無碼 slugs match
  // no censored pattern, so a guessed id regex found no ids
  // on the 無碼 listing and every localImg went unpaired
  // (Chen #2985). A quoted token counts as a work id only
  // when its separator-free form equals a card slug's, or
  // uniquely suffix/prefix-matches one card slug (RSC id
  // variants with a dropped or added prefix segment); Dart
  // still drops placeholders/logos and identity-mismatched
  // covers.
  // Rendered-poster capture (Chen iOS 2026-12-23 GetAV
  // 無碼海報依舊看不到； round11-B supjav 部分海報無法
  // 顯示）: pairing/extraction can succeed and the address
  // still never display, because the cover is challenged
  // when re-downloaded natively outside this WebView's
  // session/fingerprint (hotlink protection). The image
  // the site itself rendered for this card is already
  // here: capture this card's own loaded <img> as a
  // bounded JPEG thumbnail and ride it on the card; Dart
  // drops identical captures claimed by distinct works
  // （寧缺勿錯圖）. The poster <img> is not always inside
  // the work anchor — split poster/title cards and
  // overlay-anchor themes park it as a container sibling —
  // so an image inside this card's container (which by
  // construction holds no other work link) whose own
  // anchor is absent or this same work also counts, the
  // largest eligible image winning. A tainted canvas
  // (cross-origin without CORS), an unloaded lazy image,
  // or a placeholder simply captures nothing and the
  // address path stands.
  let capturedPosters = 0;
  // Capture failure ladder (counts only): which layer still
  // loses 無碼 posters — noImg (no rendered img in the card
  // box), unloaded (lazy image never loaded in the hidden
  // WebView), small/placeholder (shape gates), tainted
  // (cross-origin canvas without CORS: the address path is
  // the only route and the CDN decides), size (encoded
  // thumbnail outside the bounded range).
  const captureDiag = {noImg: 0, unloaded: 0, small: 0,
    placeholder: 0, tainted: 0, size: 0};
  if (/(^|\.)(getav\.net|supjav\.com)$/i.test(location.hostname)) {
    try {
      const ownImgByUrl = new Map();
      document.querySelectorAll('a[href]').forEach(a => {
        if (!workPath(a.href)) return;
        const box = containerOf(a);
        const candidates = [...box.querySelectorAll('img')].filter(im => {
          const link = im.closest('a[href]');
          return !link || link.href === a.href;
        });
        if (candidates.length === 0) return;
        candidates.sort((x, y) =>
          ((y.naturalWidth || 0) * (y.naturalHeight || 0)) -
          ((x.naturalWidth || 0) * (x.naturalHeight || 0)));
        const img = candidates[0];
        const key = a.href.split('#')[0].replace(/\/$/, '');
        const prev = ownImgByUrl.get(key);
        if (!prev ||
            (img.naturalWidth || 0) > (prev.naturalWidth || 0)) {
          ownImgByUrl.set(key, img);
        }
      });
      const canvas = document.createElement('canvas');
      const ctx2d = canvas.getContext('2d');
      for (const card of cardsOut) {
        const img = ownImgByUrl.get(
          card.url.split('#')[0].replace(/\/$/, ''));
        if (!img || !ctx2d) { captureDiag.noImg++; continue; }
        const nw = img.naturalWidth || 0;
        const nh = img.naturalHeight || 0;
        if (nw === 0 || nh === 0) { captureDiag.unloaded++; continue; }
        if (nw < 80 || nh < 45) { captureDiag.small++; continue; }
        const src = (img.currentSrc || img.src || '').toLowerCase();
        if (!src || src.startsWith('data:') || src.startsWith('blob:') ||
            /(^|[\/_.-])(placeholder|blank|loading|logo|spacer|transparent|1x1)([\/_.-]|$)|\.svg(\?|#|$)/
              .test(src)) { captureDiag.placeholder++; continue; }
        try {
          const scale = Math.min(1, 360 / nw);
          canvas.width = Math.max(1, Math.round(nw * scale));
          canvas.height = Math.max(1, Math.round(nh * scale));
          ctx2d.drawImage(img, 0, 0, canvas.width, canvas.height);
          const dataUrl = canvas.toDataURL('image/jpeg', 0.8);
          const comma = dataUrl.indexOf(',');
          if (comma < 0) continue;
          const data = dataUrl.slice(comma + 1);
          if (data.length < 1400 || data.length > 160000) {
            captureDiag.size++;
            continue;
          }
          card.coverData = data;
          // Identity of the depicted image, so Dart binding
          // can tell this capture apart from a rejected RSC
          // primary it never depicted (round12-B).
          card.coverDataSrc = img.currentSrc || img.src || '';
          capturedPosters++;
        } catch (e) {
          /* tainted canvas: address path stands */
          captureDiag.tainted++;
        }
      }
    } catch (e) { capturedPosters = 0; }
  }
  let posterDiag = null;
  if (/(^|\.)getav\.net$/i.test(location.hostname)) {
    try {
      let text = '';
      try {
        const pushRe =
          /__next_f\.push\(\[\d+,\s*("(?:[^"\\]|\\.)*")\]\)/g;
        for (const script of document.scripts || []) {
          const src = script.textContent || '';
          let pm;
          pushRe.lastIndex = 0;
          while ((pm = pushRe.exec(src)) !== null) {
            try { text += JSON.parse(pm[1]); } catch (e) {}
          }
        }
      } catch (e) { text = ''; }
      // The stitched stream is the pairing source whenever the
      // fragments parsed at all — a listing whose works carry
      // no localImg (null/absent) still names its covers under
      // sibling fields there, and falling back to raw innerHTML
      // re-escaped the stream the stitching had just restored.
      const stitched = text.includes('localImg') ||
        /"(?:img|image|cover|poster|thumbnail|thumb)"/.test(text) ||
        text.includes('/videos/');
      // Address punctuation also rides unicode-escaped
      // (\u003a colon, \u003d equals, \u003f question) in
      // some RSC serializations: left escaped, the cover
      // value parsed as a relative junk path and the card
      // stayed posterless however well it paired.
      const unescapeAddr = (t) => t
        .replace(/\\u002[fF]/g, '/')
        .replace(/\\u0026/g, '&')
        .replace(/\\u003[aA]/g, ':')
        .replace(/\\u003[dD]/g, '=')
        .replace(/\\u003[fF]/g, '?');
      if (!stitched) {
        text = unescapeAddr(document.documentElement.innerHTML)
          .replace(/\\"/g, '"').replace(/\\\//g, '/');
      } else {
        text = unescapeAddr(text).replace(/\\\//g, '/');
      }
      const normSlug = (s) => {
        let value = String(s);
        try { value = decodeURIComponent(value); } catch (e) {}
        return value.toLowerCase().replace(/[-_.+\s]/g, '');
      };
      const cardSlugOf = (url) => {
        const sm = String(url)
          .match(/\/videos\/([^/?#"'\s]+)/i);
        return sm ? normSlug(sm[1].replace(/\.html?$/i, '')) : '';
      };
      const cardSlugs = new Set();
      for (const card of cardsOut) {
        const slug = cardSlugOf(card.url);
        if (slug) cardSlugs.add(slug);
      }
      const resolveSlug = (token) => {
        const norm = normSlug(String(token).replace(/\.+$/, ''));
        if (!norm) return '';
        if (cardSlugs.has(norm)) return norm;
        if (norm.length < 6) return '';
        let hit = '';
        for (const slug of cardSlugs) {
          if (slug.length < 6) continue;
          const suffix = slug.endsWith(norm) || norm.endsWith(slug);
          // Slug plus a letter-led suffix segment (a variant
          // marker); a digit-led remainder is a longer 番號,
          // a different work, and never matches.
          const prefix = slug.length >= 8 &&
            norm.startsWith(slug) &&
            /[a-z]/.test(norm.charAt(slug.length));
          if (suffix || prefix) {
            if (hit && hit !== slug) return '';
            hit = slug;
          }
        }
        return hit;
      };
      const ids = [];
      const idRe = /"([a-zA-Z0-9][a-zA-Z0-9_.-]{2,60})"/g;
      let im;
      while ((im = idRe.exec(text)) !== null) {
        const slug = resolveSlug(im[1]);
        if (slug) ids.push({slug: slug, pos: im.index});
      }
      const hrefIdRe = /\/videos\/([a-zA-Z0-9][a-zA-Z0-9_.-]*)/g;
      while ((im = hrefIdRe.exec(text)) !== null) {
        const slug = resolveSlug(im[1].replace(/\.html?$/i, ''));
        if (slug) ids.push({slug: slug, pos: im.index});
      }
      const resolveCover = (raw) => {
        let cover = String(raw || '').trim();
        if (!cover || cover === 'null') return '';
        if (cover.indexOf('//') === 0) cover = 'https:' + cover;
        if (!/^https?:\/\//i.test(cover)) {
          // Site-relative cover path, with or without the
          // leading slash.
          try {
            cover = new URL(
              cover.indexOf('/') === 0 ? cover : '/' + cover,
              location.href).href;
          } catch (e) { return ''; }
        }
        return cover;
      };
      const imgs = [];
      // The local-cover field also rides as local_img /
      // localImage, and its value as a one-element array or a
      // {url|src|path} object on the site-hosted （無碼/FC2)
      // rows: the bare "localImg":"…" shape paired the
      // censored grid while those rows collected no image at
      // all (Chen 2026-12-23 FC2PPV-class posterless works).
      // Object values whose address key is not the first
      // key ({"width":…,"url":…} / {"image":{"url":…}})
      // missed the old first-key shape and stayed
      // posterless (round11-B 無碼剩餘形狀）: allow bounded
      // sibling fields before the address key, never
      // crossing the object's own close brace.
      const imgRe = /"(?:localImg|local_img|localImage|localCover|localPoster|localThumb|localImageUrl|local_img_url)"\s*:\s*(?:\[\s*)?(?:(?:\{(?:[^{}]|\{[^{}]*\}){0,160}?|\{[^{}]{0,80}?\{(?:[^{}]|\{[^{}]*\}){0,160}?)"(?:url|src|path|original|large|medium|full|webp|image|img|cover|poster|thumbnail|thumb|file)"\s*:\s*)?"([^"]+)"/gi;
      while ((im = imgRe.exec(text)) !== null) {
        const cover = resolveCover(im[1]);
        if (cover) imgs.push({cover: cover, pos: im.index});
      }
      // Works whose localImg is null/absent (the 無碼/FC2 grid
      // stayed coverless while 有碼 paired, Chen 2026-12-22)
      // may carry the cover under a sibling image field.
      // Collect those too, but pair them under a stricter rule
      // below: only a direct field of an object that directly
      // names the work, never a nested actress/avatar image,
      // never a preview/sample/trailer address, and only to
      // fill a card localImg left coverless （寧缺勿錯圖）.
      const altImgs = [];
      // Sibling-field name variants (snake_case, *Image,
      // plural arrays) and array/object values ride the same
      // site-hosted rows; collect them under the same strict
      // pairing rule below.
      const altRe = /"(?:img|image|cover|poster|thumbnail|thumb|coverImg|coverImage|imageUrl|posterUrl|thumbUrl|imgUrl|cover_url|image_url|poster_url|thumb_url|mainImage|mainImg|images|covers|posters|thumbnails|posterImage|cover_image|thumbnailUrl|thumbImage|imagePath|coverPath|posterPath|imgPath|picture|backdrop|verticalCover|horizontalCover)"\s*:\s*(?:\[\s*)?(?:(?:\{(?:[^{}]|\{[^{}]*\}){0,160}?|\{[^{}]{0,80}?\{(?:[^{}]|\{[^{}]*\}){0,160}?)"(?:url|src|path|original|large|medium|full|webp|image|img|cover|poster|thumbnail|thumb|file)"\s*:\s*)?"([^"]+)"/gi;
      while ((im = altRe.exec(text)) !== null) {
        const raw = im[1].trim();
        const lower = raw.toLowerCase();
        if (!raw || raw === 'null' ||
            lower.includes('preview') || lower.includes('sample') ||
            lower.includes('trailer') || lower.includes('avatar')) continue;
        // No extension/path-shape gate: site-hosted local
        // covers ride extensionless endpoint addresses, and
        // the strict span pairing below (direct field of an
        // object directly naming exactly one work) is the
        // identity proof — the shape gate only dropped those
        // rows' covers before pairing could judge them.
        const cover = resolveCover(raw);
        if (cover) altImgs.push({cover: cover, pos: im.index});
      }
      // Matching close brace for an object open, string-aware
      // and bounded; -1 when the object never closes here.
      const matchClose = (open) => {
        let depth = 0;
        let inString = false;
        const limit = Math.min(text.length, open + 200000);
        for (let i = open; i < limit; i++) {
          const ch = text[i];
          if (inString) {
            if (ch === '\\') i++;
            else if (ch === '"') inString = false;
            continue;
          }
          if (ch === '"') inString = true;
          else if (ch === '{') depth++;
          else if (ch === '}') {
            depth--;
            if (depth === 0) return i;
          }
        }
        return -1;
      };
      // Innermost object span truly enclosing pos: the last
      // '{' before it may open a nested object that already
      // closed (actress/tag list ahead of localImg), and the
      // first '}' after it may close a nested object behind
      // it — the old lastIndexOf/indexOf chunk then held the
      // wrong fields and named no work (or two). Walk outward
      // until an object's matching close passes pos.
      const enclosingSpan = (pos) => {
        let searchFrom = pos;
        // A work object carrying many nested tag/actress
        // objects ahead of its cover field walks past a dozen
        // already-closed siblings before reaching its own
        // open brace; the old 12-try cap then found no span
        // and the cover never paired.
        for (let tries = 0; tries < 48; tries++) {
          const open = text.lastIndexOf('{', searchFrom);
          if (open < 0) return null;
          const close = matchClose(open);
          if (close > pos) return {open: open, close: close};
          if (open === 0) return null;
          searchFrom = open - 1;
        }
        return null;
      };
      // Card slugs named inside a span, split by field level:
      // direct fields of the object (brace depth 1, outside
      // any array) versus ids nested in related/actress/tag
      // structures.
      const slugsInSpan = (span) => {
        const all = new Set();
        const direct = new Set();
        let depth = 0;
        let brackets = 0;
        let i = span.open;
        while (i <= span.close) {
          const ch = text[i];
          if (ch === '"') {
            let j = i + 1;
            let token = '';
            while (j <= span.close && text[j] !== '"') {
              if (text[j] === '\\' && j < span.close) {
                token += text[j + 1];
                j += 2;
              } else {
                token += text[j];
                j++;
              }
            }
            const href = token.match(
              /\/videos\/([a-zA-Z0-9][a-zA-Z0-9_.-]*)/);
            const slug = resolveSlug(href
              ? href[1].replace(/\.html?$/i, '') : token);
            if (slug) {
              all.add(slug);
              if (depth === 1 && brackets === 0) direct.add(slug);
            }
            i = j + 1;
            continue;
          }
          if (ch === '{') depth++;
          else if (ch === '}') depth--;
          else if (ch === '[') brackets++;
          else if (ch === ']') brackets--;
          i++;
        }
        return {all: all, direct: direct};
      };
      // Brace/bracket depth of pos inside span, string-aware:
      // a direct field sits at brace depth 1 outside arrays.
      const fieldDepthInSpan = (span, pos) => {
        let depth = 0;
        let brackets = 0;
        let inString = false;
        for (let i = span.open; i < pos; i++) {
          const ch = text[i];
          if (inString) {
            if (ch === '\\') i++;
            else if (ch === '"') inString = false;
            continue;
          }
          if (ch === '"') inString = true;
          else if (ch === '{') depth++;
          else if (ch === '}') depth--;
          else if (ch === '[') brackets++;
          else if (ch === ']') brackets--;
        }
        return {depth: depth, brackets: brackets};
      };
      const directFieldInSpan = (span, pos) => {
        const at = fieldDepthInSpan(span, pos);
        return at.depth === 1 && at.brackets === 0;
      };
      const bySlug = {};
      const bySlugDist = {};
      const structPaired = new Set();
      let ambiguous = 0;
      let fallbackBound = 0;
      // A placeholder/logo cover bound first (series/SEO
      // chunk naming the work) blocked the work's real
      // localImg behind first-wins, and Dart then dropped
      // the placeholder, leaving the card posterless.
      const placeholderCover = (cover) =>
        /(^|[\/_.\-])(placeholder|blank|loading|logo|spacer|transparent|1x1)([\/_.\-]|$)|\.svg(\?|#|$)/i
          .test(cover);
      const bindStruct = (slug, cover) => {
        if (placeholderCover(cover)) return false;
        if (!structPaired.has(slug)) {
          bySlug[slug] = cover;
          structPaired.add(slug);
        }
        return true;
      };
      for (const img of imgs) {
        let span = enclosingSpan(img.pos);
        for (let level = 0; span && level < 5; level++) {
          const found = slugsInSpan(span);
          if (found.all.size === 1) {
            img.paired = bindStruct([...found.all][0], img.cover);
            break;
          }
          if (found.all.size > 1) {
            if (found.direct.size === 1) {
              // Nested ids (related/actress/tag) beside the
              // work's own direct id: the direct id owns the
              // image, at the innermost object or an expanded
              // parent alike.
              img.paired =
                bindStruct([...found.direct][0], img.cover);
            } else if (level === 0) {
              ambiguous++;
              img.paired = true;
            }
            // An expanded parent naming several works with no
            // single direct id proves nothing; the bounded
            // fallback below decides.
            break;
          }
          // No work named at this level (nested cover
          // object): expand to the parent object.
          if (span.open === 0) break;
          span = enclosingSpan(span.open - 1);
        }
      }
      // Sibling image fields, strict rule (see altImgs): the
      // field must belong to an object directly naming
      // exactly one work, and it only fills a slug localImg
      // left unpaired. Direct fields bind as before. The
      // site-hosted （無碼/FC2) rows nest the cover one level
      // down ({"cover":{"url":…}} / {"images":[{…}]}): that
      // nested shape binds only when its innermost object
      // names no work and carries no person/studio field —
      // a nested avatar object (name/avatar beside the
      // image) is still refused, as is any span naming a
      // different or second work （寧缺勿錯圖）.
      let altBound = 0;
      let altNested = 0;
      for (const img of altImgs) {
        if (placeholderCover(img.cover)) continue;
        let span = enclosingSpan(img.pos);
        const innerSpan = span;
        for (let level = 0; span && level < 5; level++) {
          const found = slugsInSpan(span);
          if (found.direct.size === 1) {
            const at = fieldDepthInSpan(span, img.pos);
            const direct = at.depth === 1 && at.brackets === 0;
            const nested = !direct && level > 0 &&
              at.depth <= 2 && at.brackets <= 1 &&
              innerSpan &&
              !/"(?:name|avatar|actress|actor|studio|maker|label|series|director)"/i
                .test(text.slice(innerSpan.open, innerSpan.close + 1));
            if (direct || nested) {
              const slug = [...found.direct][0];
              if (!structPaired.has(slug) && !bySlug[slug]) {
                bySlug[slug] = img.cover;
                structPaired.add(slug);
                altBound++;
                if (nested) altNested++;
              }
            }
            break;
          }
          if (found.all.size > 0) break;
          if (span.open === 0) break;
          span = enclosingSpan(span.open - 1);
        }
      }
      for (const img of imgs) {
        if (img.paired || placeholderCover(img.cover)) continue;
        // Nearest id on either side within the window, with
        // no other work's id between image and that id (a
        // repeat of the same work's id is not a crossing).
        let best = null;
        for (const id of ids) {
          const dist = Math.abs(id.pos - img.pos);
          if (dist > 3000) continue;
          const lo = Math.min(id.pos, img.pos);
          const hi = Math.max(id.pos, img.pos);
          const crossed = ids.some(other =>
            other.slug !== id.slug &&
            other.pos > lo && other.pos < hi);
          if (crossed) continue;
          if (!best || dist < best.dist) {
            best = {slug: id.slug, dist: dist};
          }
        }
        if (best && !structPaired.has(best.slug) &&
            (bySlugDist[best.slug] === undefined ||
             best.dist < bySlugDist[best.slug])) {
          if (bySlugDist[best.slug] === undefined) fallbackBound++;
          bySlug[best.slug] = img.cover;
          bySlugDist[best.slug] = best.dist;
        }
      }
      let matched = 0;
      for (const card of cardsOut) {
        const cover = bySlug[cardSlugOf(card.url)];
        if (cover) {
          matched++;
          if (!card.covers.includes(cover)) {
            card.covers.unshift(cover);
          }
        }
      }
      // Poster-bytes fetch fallback (Chen 2026-12-23 log:
      // 無碼 withCover=40/40 all site-hosted addresses, but
      // captured=0 — capNoImg+capTainted covered every card,
      // so no bytes ever rode the card and display depended
      // on a native re-download the site challenges). The
      // bound cover address is fetched inside this verified
      // session instead; a blob bitmap is origin-clean, so
      // the JPEG re-encode cannot taint like the rendered
      // cross-origin <img> did. Extraction is synchronous, so
      // fetches stash on window and the next extraction poll
      // picks the bytes up; identity rides coverDataSrc =
      // the bound address itself, and Dart's shared-bytes
      // drop still applies. Bounded: one fetch per distinct
      // address per page at limited concurrency, failures
      // marked with their layer and never retried in-page
      // (the address path stands); pending fetches are
      // counted apart from failures so Dart finalization
      // can wait for the bytes instead of truncating them.
      let capFetchApplied = 0;
      let capFetchStarted = 0;
      let capFetchFailed = 0;
      // Pending is its own count, never folded into failed:
      // Dart finalization waits (boundedly) on pending>0, and
      // a pending fetch counted as failed both hid the wait
      // signal and read as a definitive loss in the log.
      // Failures carry their layer (http incl. transport /
      // CORS throw, type = non-image body such as a challenge
      // page, size, bitmap = neither decoder could read it,
      // encode = canvas JPEG outside the bounded range).
      let capFetchPending = 0;
      const capFetchFailReasons =
        {http: 0, type: 0, size: 0, bitmap: 0, encode: 0};
      try {
        const stash = window.__dtvPosterBytes ||
          (window.__dtvPosterBytes = {});
        // Bounded concurrency (7): firing one fetch per card
        // at once (40 on a full grid) queued behind the
        // browser's per-host limit anyway and starved the
        // first posters; a small pool lands bytes steadily
        // inside the finalization wait. Queue state lives on
        // window so it survives across extraction polls of
        // the same document.
        const fetchState = window.__dtvPosterFetchState ||
          (window.__dtvPosterFetchState = {active: 0, queue: []});
        const pumpPosterFetches = () => {
          while (fetchState.active < 7 &&
              fetchState.queue.length > 0) {
            const task = fetchState.queue.shift();
            fetchState.active++;
            task().finally(() => {
              fetchState.active--;
              pumpPosterFetches();
            });
          }
        };
        // Decode a fetched poster blob: createImageBitmap
        // first, blob-URL <img> as fallback (bitmap decode
        // rejects some formats the image element reads, and
        // older WebViews lack it entirely — either way the
        // old code marked the poster failed with no second
        // route). Both failing is the bitmap layer.
        const decodePosterBlob = async (blob) => {
          if (typeof createImageBitmap === 'function') {
            try {
              const bmp = await createImageBitmap(blob);
              return {
                source: bmp, width: bmp.width, height: bmp.height,
                release: () => { if (bmp.close) bmp.close(); },
              };
            } catch (e) { /* fall through to <img> decode */ }
          }
          const objectUrl = URL.createObjectURL(blob);
          try {
            const img = new Image();
            await new Promise((resolve, reject) => {
              img.onload = () => resolve();
              img.onerror = () => reject(new Error('bitmap'));
              img.src = objectUrl;
            });
            if (!img.naturalWidth || !img.naturalHeight) {
              throw new Error('bitmap');
            }
            return {
              source: img,
              width: img.naturalWidth, height: img.naturalHeight,
              release: () => URL.revokeObjectURL(objectUrl),
            };
          } catch (e) {
            URL.revokeObjectURL(objectUrl);
            throw new Error('bitmap');
          }
        };
        for (const card of cardsOut) {
          if (card.coverData) continue;
          // First site-hosted cover, not covers[0]: the
          // primary may be an external address while a later
          // candidate is the site-hosted one this session can
          // fetch — covers[0]-only never tried it.
          let cover = '';
          for (const candidate of (card.covers || [])) {
            if (!candidate || placeholderCover(candidate)) continue;
            let host = '';
            try {
              host = new URL(candidate, location.href).hostname;
            } catch (e) { continue; }
            if (/(^|\.)getav\.net$/i.test(host)) {
              cover = candidate;
              break;
            }
          }
          if (!cover) continue;
          const hit = stash[cover];
          if (hit && hit.data) {
            card.coverData = hit.data;
            card.coverDataSrc = cover;
            capturedPosters++;
            capFetchApplied++;
            continue;
          }
          if (hit && hit.pending) { capFetchPending++; continue; }
          if (hit) {
            capFetchFailed++;
            const reason =
              capFetchFailReasons[hit.reason] !== undefined
                ? hit.reason : 'http';
            capFetchFailReasons[reason]++;
            continue;
          }
          stash[cover] = {pending: true};
          capFetchStarted++;
          capFetchPending++;
          fetchState.queue.push(async () => {
            let stage = 'http';
            try {
              const r = await fetch(cover, {credentials: 'include'});
              if (!r.ok) throw new Error('http');
              const blob = await r.blob();
              stage = 'type';
              const blobType =
                String((blob && blob.type) || '').toLowerCase();
              if (blobType && !blobType.startsWith('image/') &&
                  blobType !== 'application/octet-stream') {
                throw new Error('type');
              }
              stage = 'size';
              if (!blob || blob.size < 2000 || blob.size > 600000) {
                throw new Error('size');
              }
              stage = 'bitmap';
              const decoded = await decodePosterBlob(blob);
              try {
                stage = 'encode';
                const scale = Math.min(1, 360 / decoded.width);
                const cv = document.createElement('canvas');
                cv.width = Math.max(1, Math.round(decoded.width * scale));
                cv.height =
                  Math.max(1, Math.round(decoded.height * scale));
                const ctx = cv.getContext('2d');
                if (!ctx) throw new Error('encode');
                ctx.drawImage(
                  decoded.source, 0, 0, cv.width, cv.height);
                const dataUrl = cv.toDataURL('image/jpeg', 0.8);
                const comma = dataUrl.indexOf(',');
                const data = comma < 0 ? '' : dataUrl.slice(comma + 1);
                if (data.length < 1400 || data.length > 160000) {
                  throw new Error('encode');
                }
                stash[cover] = {data: data};
              } finally {
                decoded.release();
              }
            } catch (e) {
              const reason =
                capFetchFailReasons[e && e.message] !== undefined
                  ? e.message : stage;
              stash[cover] = {failed: true, reason: reason};
            }
          });
        }
        pumpPosterFetches();
      } catch (e) { /* address path stands */ }
      // Discriminator ladder for Chen's log: localImgs=0 is
      // an RSC shape/timing miss, ids=0 with localImgs>0 is
      // a slug-shape miss, bySlug=0 with both present is a
      // pairing miss (ambig counts chunks refused as naming
      // two works), matched=0 with bySlug>0 is a card-slug
      // mismatch, and matched>0 with Dart withCover=0 is a
      // Dart-side cover filter drop.
      posterDiag = {
        ids: ids.length, cardSlugs: cardSlugs.size,
        localImgs: imgs.length, altImgs: altImgs.length,
        altBound: altBound, altNested: altNested,
        bySlug: Object.keys(bySlug).length,
        struct: structPaired.size,
        ambig: ambiguous, fallback: fallbackBound,
        stitched: stitched ? 1 : 0,
        matched: matched, captured: capturedPosters, cards: cardsOut.length,
        capNoImg: captureDiag.noImg, capUnloaded: captureDiag.unloaded,
        capSmall: captureDiag.small,
        capPlaceholder: captureDiag.placeholder,
        capTainted: captureDiag.tainted, capSize: captureDiag.size,
        capFetchApplied: capFetchApplied,
        capFetchStarted: capFetchStarted,
        capFetchFailed: capFetchFailed,
        capFetchPending: capFetchPending,
        capFetchFailHttp: capFetchFailReasons.http,
        capFetchFailType: capFetchFailReasons.type,
        capFetchFailSize: capFetchFailReasons.size,
        capFetchFailBitmap: capFetchFailReasons.bitmap,
        capFetchFailEncode: capFetchFailReasons.encode,
      };
    } catch (e) {
      posterDiag = {error: String((e && e.name) || 'error')};
    }
  } else if (/(^|\.)supjav\.(com|blog)$/i.test(location.hostname)) {
    posterDiag = {captured: capturedPosters, cards: cardsOut.length};
  }
  return JSON.stringify({
    // A rendered catalog with readable works is not a challenge
    // even when the page also embeds a turnstile widget (login/
    // search captcha): that widget kept a source waiting over a
    // fully loaded page (Chen 2026-12-21 screenshot).
    challenge: document.title.includes('Just a moment') ||
      (!!document.querySelector('#challenge-form, .cf-turnstile') &&
        cardsOut.length === 0),
    url: location.href,
    title: document.title,
    // Merged unique works on GetAV/5lxtv (see dedupe above):
    // the cap counts works there, not split anchors.
    items: cardsOut.slice(0, dedupeHost ? 480 : 240),
    next,
    pages: pages.slice(0, 80),
    navMark: window.__dtvNavMark || '',
    categories: [...macCategories, ...categories].slice(0, 240),
    posterDiag,
  });
})()
""";

/// Catalog extraction script, exposed for regression tests
/// pinning the GetAV RSC poster pairing shapes.
const String verificationExtractCardsScript = _extractCardsJs;

/// Drive a listing's own in-page pagination: scroll to the
/// bottom (infinite-scroll sites fetch the next page on
/// scroll) and press the site's own control for [targetPage]
/// — its numbered pager link first, then its next-page
/// control, then an exact load-more label. xo (Chen
/// 2026-12-21) re-serves page 1 at every derived /N address;
/// only the site's own pager click (AJAX) advances its grid,
/// and the old script never pressed it, so 載入更多 hopped
/// page numbers with the card count unchanged. The listing
/// reloads at its current address before this runs, so
/// reaching a deeper target may need [clicksNeeded] presses
/// of next/load-more; they are scheduled in-page (re-querying
/// each time, so a numbered target link appearing as the
/// pager window shifts is pressed directly) and Dart waits
/// for them before accepting cards. Pressed once per
/// document however often Dart polls; the returned token
/// ('clicked-numbered' / 'clicked-next' / 'clicked-load-more'
/// / 'scrolled' / 'none') tells Dart whether the site
/// offered a next page at all — no control to press is the
/// site's own "no next page" answer.
String verificationInPageLoadMoreScript(int targetPage, int clicksNeeded) {
  final clicks = clicksNeeded < 1 ? 1 : clicksNeeded;
  return '''
(() => {
  if (window.__dtvPagerResult) return window.__dtvPagerResult;
  try {
    window.scrollTo(0, document.documentElement.scrollHeight);
    document.dispatchEvent(new Event('scroll', {bubbles: true}));
    window.dispatchEvent(new Event('scroll'));
  } catch (e) {}
  const clean = (t) => (t || '').trim().replace(/\\s+/g, ' ');
  const visible = (el) => {
    if (!el) return false;
    // The catalog WebView sits hidden under the DTV grid:
    // offsetParent/getClientRects read empty there even for a
    // real pager control, so xo's own next control was never
    // pressed and 載入更多 only walked dead address shapes.
    // Computed display/visibility is the honest test here.
    try {
      const st = getComputedStyle(el);
      return st.display !== 'none' && st.visibility !== 'hidden';
    } catch (e) { return true; }
  };
  const pagerEls = () => [...document.querySelectorAll(
    '.pagination a[href], [class*=pagination] a[href], ' +
    '[id*=pagination] a[href], .pager a[href], ' +
    '[class*=pager] a[href], .page a[href], .pages a[href], ' +
    '[class*=paging] a[href], [class*=pagenavi] a[href], ' +
    '[class*=page-numbers] a[href], .nav-links a[href], ' +
    '[class*=page-nav] a[href], [aria-label*=pagination i] a[href], ' +
    '.pagination button, [class*=pagination] button, .pager button, ' +
    '[class*=pager] button, [aria-label*=pagination i] button')];
  const nextLabel = /下一[頁页]|next\\s*(page)?|›|»|→/i;
  const loadMoreLabel =
    /^(載入更多|加载更多|顯示更多|显示更多|查看更多|更多影片|更多視頻|load more|show more|more videos)\$/i;
  const findControl = () => {
    for (const el of pagerEls()) {
      if (visible(el) && clean(el.textContent) === '$targetPage') {
        return {el, kind: 'clicked-numbered'};
      }
    }
    for (const el of pagerEls()) {
      const label = clean(el.textContent);
      if (visible(el) && label.length <= 16 &&
          (nextLabel.test(label) ||
           /next/i.test(el.className || '') ||
           /next/i.test(el.getAttribute('title') || ''))) {
        return {el, kind: 'clicked-next'};
      }
    }
    for (const el of document.querySelectorAll(
        'button, a[href], [role="button"], input[type="button"]')) {
      const text = clean(el.textContent || el.value || '');
      if (visible(el) && loadMoreLabel.test(text)) {
        return {el, kind: 'clicked-load-more'};
      }
    }
    // Pager controls without href/labels the selectors above
    // know: data-page targets and load-more class/id hooks
    // (xo 載入更多卡住 — the site's own control is the only
    // mechanism that advances its grid).
    for (const el of document.querySelectorAll(
        '[data-page], [class*=load-more i], [id*=load-more i], ' +
        '[class*=loadmore i], [data-load-more]')) {
      if (!visible(el)) continue;
      const pageAttr = el.getAttribute('data-page') || '';
      if (pageAttr && pageAttr !== '$targetPage') continue;
      return {el, kind: pageAttr ? 'clicked-numbered'
                                 : 'clicked-load-more'};
    }
    return null;
  };
  // xo (KVS): the grid pages through the site's own async
  // block endpoint — <listing>?mode=async&format=json&
  // function=get_block&block_id=<list block>&sort_by=<sort>
  // &from=<page> (reference implementation; derived /N
  // addresses re-serve page 1 and the pager click alone left
  // 載入更多卡住, Chen 2026-12-21). Same verified session,
  // same-origin: discover the list block/sort from the DOM
  // (block element id / data-parameters), fall back to the
  // reference block ids by listing shape, fetch the target
  // page's block HTML and swap it into the list container;
  // Dart's harvest poll then reads the new cards and dedups.
  // Playback is untouched.
  if (/(^|[.])xojav[.]tv\$/i.test(location.hostname)) {
    try {
      let blockId = '';
      let sortBy = '';
      const blockEl = document.querySelector(
        '[id^="list_videos"], [data-block-id]');
      if (blockEl) {
        blockId = blockEl.getAttribute('data-block-id') ||
          blockEl.id || '';
      }
      const paramEl = document.querySelector(
        '[data-parameters*="from:"], [data-parameters*="sort_by:"]');
      const params = paramEl
        ? (paramEl.getAttribute('data-parameters') || '') : '';
      const sortM = params.match(/sort_by:([a-z_]+)/i);
      if (sortM) sortBy = sortM[1];
      const path = location.pathname;
      if (!blockId) {
        if (/[/]search([/]|\$)/.test(path)) {
          blockId = 'list_videos_videos_list_search_result';
          sortBy = sortBy || 'most_relevant';
        } else if (/latest-updates/.test(path) || path === '/') {
          blockId = 'list_videos_latest_videos_list';
          sortBy = sortBy || 'release_at';
        } else {
          blockId = 'list_videos_common_videos_list';
          sortBy = sortBy || 'release_at';
        }
      }
      sortBy = sortBy || 'release_at';
      const pageUrl = path === '/'
        ? location.origin + '/latest-updates'
        : location.origin + path;
      const sep = pageUrl.includes('?') ? '&' : '?';
      const asyncUrl = pageUrl + sep +
        'mode=async&format=json&function=get_block&block_id=' +
        encodeURIComponent(blockId) + '&sort_by=' +
        encodeURIComponent(sortBy) + '&from=$targetPage';
      window.__dtvPagerResult = 'clicked-async';
      fetch(asyncUrl, {credentials: 'same-origin'})
        .then(r => r.ok ? r.text() : '')
        .then(text => {
          if (!text) return;
          let html = text;
          try {
            const data = JSON.parse(text);
            html = data.html || data.content || '';
          } catch (e) {}
          if (!html || html.length < 200) return;
          const host = document.getElementById(blockId) ||
            document.querySelector('[id^="list_videos"]');
          if (host) {
            host.innerHTML = html;
          } else {
            const box = document.createElement('div');
            box.innerHTML = html;
            document.body.appendChild(box);
          }
        })
        .catch(() => {});
      return 'clicked-async';
    } catch (e) {}
  }
  const first = findControl();
  if (!first) {
    window.__dtvPagerResult = 'none';
    return 'none';
  }
  window.__dtvPagerResult = first.kind;
  let remaining = $clicks;
  const press = (control) => {
    try { control.el.scrollIntoView({block: 'center'}); } catch (e) {}
    control.el.click();
    remaining--;
  };
  press(first);
  if (remaining > 0 && first.kind !== 'clicked-numbered') {
    const timer = setInterval(() => {
      if (remaining <= 0) { clearInterval(timer); return; }
      const control = findControl();
      if (!control) { clearInterval(timer); return; }
      press(control);
      if (control.kind === 'clicked-numbered' || remaining <= 0) {
        clearInterval(timer);
      }
    }, 900);
  }
  return first.kind;
})()
''';
}

/// Fetch the site's categories index page same-origin inside the
/// verified WebView and harvest its category links (Jable:
/// https://jable.tv/categories/ — the catalog page's nav may only
/// carry a few categories, and navigating away would lose the
/// catalog grid, so the index is read as text via DOMParser
/// instead). Strictly /categories/`slug`/ links, in page order,
/// sort/Telegram/external excluded; Dart re-validates every row
/// (verificationSiteCategories). Result stashes on
/// `window.__dtvCategoriesResult` for Dart to poll.
String verificationCategoriesFetchScript(String categoriesUrl) {
  final encoded = jsonEncode(categoriesUrl);
  return '''
(() => {
  window.__dtvCategoriesResult = null;
  (async () => {
    try {
      const r = await fetch($encoded, {
        credentials: 'include',
        redirect: 'follow',
        referrer: location.href,
      });
      const text = (await r.text()).slice(0, 2000000);
      const doc = new DOMParser().parseFromString(text, 'text/html');
      const clean = (t) => (t || '').trim().replace(/\\s+/g, ' ');
      const categories = [];
      doc.querySelectorAll('a[href]').forEach(a => {
        let u;
        try { u = new URL(a.getAttribute('href'), r.url); }
        catch (e) { return; }
        if (u.hostname !== location.hostname) return;
        if ([...u.searchParams.keys()].some(k => /sort/i.test(k))) return;
        if (!/^\\/categories\\/[^\\/]+\\/?\$/.test(u.pathname)) return;
        const heading = a.querySelector('h6, h5, h4, [class*=title]');
        const name = clean(heading && heading.textContent) ||
          clean(a.textContent)
            .replace(/[\\s(（]*[\\d,]+[)）]?\\s*\$/, '').trim();
        if (name && !/telegram|優先|排序/i.test(name)) {
          categories.push({name, url: u.href});
        }
      });
      window.__dtvCategoriesResult = JSON.stringify({
        ok: true, status: r.status,
        challenge: text.includes('Just a moment') ||
          text.includes('challenge-form'),
        categories: categories.slice(0, 200),
      });
    } catch (e) {
      window.__dtvCategoriesResult = JSON.stringify({
        ok: false, error: String((e && e.name) || e),
      });
    }
  })();
  return 'started';
})()
''';
}

/// xo index harvest inside the verified WebView session
/// (same-origin fetch, credentials included — the build
/// network is walled, the device session is not). 按主題
/// entries are poster cards on the category index; the
/// eight panel groups are plain text headings whose
/// subcategories are tag links (/tags/<slug>, Chen
/// 2026-12-23) with no poster and no count — the old
/// harvest required an image/count and stopped at the
/// first page yielding three cards, so tag links never
/// landed and panel picks fell back to name search.
/// Now: every candidate index address is read and merged
/// (stopping early only once ~all 111 panel subcategories
/// are in), plain tag links under a panel heading count,
/// and a tag link whose label is one of Chen's 111 seed
/// subcategories is assigned its seed group even on a
/// heading-less tags index. The slug always comes from
/// the site's own href; Dart re-validates every row
/// (verificationXoFilterGroups) and normalizes panel
/// options to /tags/<slug>. Result stashes on
/// `window.__dtvCategoriesResult` for Dart to poll.
String verificationPosterCategoriesFetchScript(List<String> urls) {
  final encoded = jsonEncode(urls);
  final seedGroups = jsonEncode({
    for (final entry in verificationXoSeedSubcategories.entries)
      for (final name in entry.value) name: entry.key,
  });
  return r"""
(() => {
  window.__dtvCategoriesResult = null;
  (async () => {
    const clean = (t) => (t || '').trim().replace(/\s+/g, ' ');
    const blocked = new Set(['video','videos','watch','detail','play',
      'search','login','register','signup','account','actor','actors',
      'model','models','studio','page','feed','api','voddetail',
      'vodplay','wp-admin']);
    const groupNames = new Set(['按主題','衣著','身材','交合','玩法',
      '劇情','角色','地點','雜項']);
    const panelGroups = new Set(['衣著','身材','交合','玩法','劇情',
      '角色','地點','雜項']);
    const seedGroup = __DTv_SEED_GROUPS__;
    // Merged across candidate pages: one entry per
    // group|name, a /tags/ href replacing a category-shaped
    // href for the same panel subcategory.
    const byKey = new Map();
    const addRow = (name, url, group) => {
      const key = group + '|' + name;
      const prev = byKey.get(key);
      if (!prev || (panelGroups.has(group) &&
          /\/tags\//.test(url) && !/\/tags\//.test(prev.url))) {
        byKey.set(key, {name, url, group});
      }
    };
    const panelCount = () => [...byKey.values()]
      .filter(r => panelGroups.has(r.group)).length;
    let last = {ok: false, error: 'no-url'};
    for (const target of __DTv_URLS__) {
      try {
        // Bounded per address: a fetch that never answers must
        // not hold the whole harvest (and the panel) forever.
        const ctl = new AbortController();
        const timer = setTimeout(() => ctl.abort(), 3000);
        const r = await fetch(target, {
          credentials: 'include', redirect: 'follow',
          referrer: location.href, signal: ctl.signal,
        });
        const text = (await r.text()).slice(0, 3000000);
        clearTimeout(timer);
        const doc = new DOMParser().parseFromString(text, 'text/html');
        let group = '';
        doc.querySelectorAll(
          'h1, h2, h3, h4, h5, h6, div, span, li, p, strong, b, a[href]'
        ).forEach(el => {
          if (el.tagName !== 'A') {
            // Only an exact known group heading moves the
            // current group; headings may be plain text
            // elements, not just h-tags. A container holding
            // links is never a heading.
            const heading = clean(el.textContent);
            if (groupNames.has(heading) && !el.querySelector('a')) {
              group = heading;
            }
            return;
          }
          let u;
          try { u = new URL(el.getAttribute('href'), r.url); }
          catch (e) { return; }
          if (u.hostname !== location.hostname) return;
          if ([...u.searchParams.keys()].some(k => /sort/i.test(k))) return;
          const segments = u.pathname.split('/').filter(Boolean);
          if (segments.length !== 2) return;
          if (blocked.has(segments[0].toLowerCase())) return;
          if (!['categories','category','genres','tags']
              .includes(segments[0].toLowerCase())) return;
          if (/^\d+$/.test(segments[1])) return;
          const raw = clean(el.textContent);
          const hasCount = /[\d,]+\s*部影片/.test(raw);
          const headingEl = el.querySelector(
            'h6, h5, h4, [class*=title], [class*=label], [class*=name]');
          let name = clean(headingEl && headingEl.textContent) || raw;
          name = name.replace(/[\s(（]*[\d,]+\s*部影片[)）]?\s*$/, '')
                     .replace(/[\s(（]*[\d,]+[)）]?\s*$/, '').trim();
          if (!name || name.length > 24) return;
          if (/telegram|優先|排序/i.test(name)) return;
          const isTag = segments[0].toLowerCase() === 'tags';
          // A seed subcategory's tag link belongs to its seed
          // group wherever it appears (heading-less tags
          // index included); other links take the heading
          // group they sit under.
          const rowGroup = (isTag && seedGroup[name]) || group;
          if (!groupNames.has(rowGroup)) return;
          // Plain tag link under a panel heading (or a seed
          // tag link anywhere): no poster/count required —
          // these are the 111 subcategories. Poster cards
          // and counted cards keep the old acceptance.
          const plainTag = isTag && panelGroups.has(rowGroup);
          const posterCard = !!el.querySelector('img') &&
            raw.length <= 24;
          if (!plainTag && !hasCount && !headingEl && !posterCard) return;
          if (!plainTag && !el.querySelector('img') && !hasCount) return;
          addRow(name, u.href, rowGroup);
        });
        last = {
          ok: true, status: r.status, indexUrl: target,
          challenge: text.includes('Just a moment') ||
            text.includes('challenge-form'),
          categories: [...byKey.values()].slice(0, 300),
        };
        // Stop early only when the panel is essentially
        // complete; a page with just 按主題 cards must not
        // end the harvest before the tag links are read.
        if (!last.challenge && panelCount() >= 100) break;
      } catch (e) {
        if (byKey.size === 0) {
          last = {ok: false, error: String((e && e.name) || e)};
        } else {
          last = {ok: true, status: 0, challenge: false,
            categories: [...byKey.values()].slice(0, 300)};
        }
      }
    }
    window.__dtvCategoriesResult = JSON.stringify(last);
  })();
  return 'started';
})()
"""
      .replaceAll('__DTv_URLS__', encoded)
      .replaceAll('__DTv_SEED_GROUPS__', seedGroups);
}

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
  // Embed-like frames (same test as the guard scrub: player
  // path, player/embed/video class or id, or a player-sized
  // box). Dart authorizes a rotated embed host from one of
  // these only when it first appears after a SERVER click on
  // this title's detail page (server-frame); banner-sized ad
  // slots and hidden popunder frames never qualify.
  const embedLikeFrames = [];
  // Frame evidence rows for Dart's detail-frame authorization
  // (Chen 2026-12-21 #2970): box size and player/ad container
  // ancestry, because supjav's player frame may carry a generic
  // class and a non-player path and match no embed-like shape.
  const frameRows = [];
  iframeEls.forEach(f => {
    let path = '';
    try { path = new URL(f.src, location.href).pathname; } catch (e) {}
    const embedLike =
      /(^|\/)(embed|player|stream|v\d+-player)(\/|$|[-_])/i.test(path) ||
      /player|embed|video/i.test((f.className || '') + ' ' + (f.id || '')) ||
      (f.offsetWidth >= 400 && f.offsetHeight >= 225);
    let hints = '';
    let node = f;
    for (let depth = 0; depth < 4 && node; depth++) {
      hints += ' ' + (node.className || '') + ' ' + (node.id || '');
      node = node.parentElement;
    }
    const playerContainer = /player|embed|video|server/i.test(hints);
    const adContainer =
      /(^|[\s_-])(ad|ads|banner|popup|popunder|promo|sponsor)([\s_-]|$)/i
        .test(hints);
    for (const attr of ['src','data-src','data-lazy-src','data-embed',
        'data-url','data-dtv-src']) {
      const v = f.getAttribute(attr);
      if (!v || v === 'about:blank') continue;
      const u = resolve(v.replace(/\\\//g, '/'));
      if (u.startsWith('http')) {
        frames.push(u);
        if (embedLike) embedLikeFrames.push(u);
        frameRows.push({
          url: u,
          width: f.offsetWidth || 0,
          height: f.offsetHeight || 0,
          embedLike, playerContainer, adContainer,
        });
      }
    }
  });
  const playerStreams = [];
  const flatHtml = html.replace(/\\\//g, '/')
    .replace(/\\u002f/gi, '/');
  const streams = [...flatHtml.matchAll(
      /(?:https?:)?\/\/[^"'\\\s]+?(?:\.(?:m3u8|mpd|mp4)|\/master\.txt|\/get_video)(?:\?[^"'\\\s]*)?/g)]
    .map(m => m[0].startsWith('//') ? 'https:' + m[0] : m[0]);
  // Relative stream addresses and the player element itself
  // (GetAV playback error, Chen 2026-12-21): a same-origin
  // /path/stream.m3u8 config value or a <video>/<source> src
  // never matched the absolute-URL scan above.
  for (const m of flatHtml.matchAll(
      /["'](\/[^"'\\\s]+\.(?:m3u8|mpd|mp4)(?:\?[^"'\\\s]*)?)["']/g)) {
    const u = resolve(m[1]);
    if (u.startsWith('http')) streams.push(u);
  }
  document.querySelectorAll('video, video source').forEach(el => {
    for (const v of [el.currentSrc, el.src,
        el.getAttribute && el.getAttribute('src'),
        el.getAttribute && el.getAttribute('data-src')]) {
      if (!v) continue;
      const u = resolve(String(v).replace(/\\\//g, '/'));
      // Streamtape's live <video> src is a get_video address
      // with no media extension; only the element's computed
      // src counts (the page text carries a decoy robotlink).
      if (/^https?:/.test(u) &&
          (/\.(m3u8|mpd|mp4)(\?|$)/i.test(u) ||
           /\/get_video\?/i.test(u))) {
        streams.push(u);
      }
    }
  });
  // 5lxtv keeps no m3u8 in the page (Chen 2026-12-20 resolve
  // timeout): the player fetches /api/play/<slug>?t=&n= on play
  // click and feeds the playlist text to hls.js. The slug/t/n
  // vars are in the page script; build the same signed playlist
  // address (native-HLS form) as a stream candidate. Segments
  // are AES-128 .jpg files — playback needs extension_picky=0
  // (playbackDemuxerOptions). Verified decodable 2026-12-20.
  const apiPlay = html.match(/\/api\/play\//);
  if (apiPlay) {
    const slugM = html.match(/var slug\s*=\s*["']([^"']+)["']/);
    const tM = html.match(/var t\s*=\s*(\d+)/);
    const nM = html.match(/var n\s*=\s*["']([^"']+)["']/);
    if (slugM && tM && nM) {
      streams.unshift(location.origin + '/api/play/' +
        encodeURIComponent(slugM[1]) + '?t=' + tM[1] +
        '&n=' + encodeURIComponent(nM[1]) + '&hls=1');
    }
  }
  // MacCMS play pages (huaduys) carry the stream only inside
  // the player config (player_aaaa/player_data JSON-ish text),
  // often URL-encoded or base64-wrapped (encrypt modes), so
  // the absolute-URL scan above finds nothing and playback
  // fails with no line. Decode the config's url field the
  // same way the site's player does; Dart identity-filters
  // the result like every extracted stream.
  for (const m of flatHtml.matchAll(
      /player_(?:aaaa|data)\s*=\s*(\{[\s\S]*?\})\s*[;<]/g)) {
    try {
      const cfg = JSON.parse(m[1]);
      let v = String(cfg.url || '');
      for (let i = 0; i < 3 && v; i++) {
        if (/^https?:\/\//i.test(v)) break;
        let decoded = '';
        try { decoded = decodeURIComponent(v); } catch (e) {}
        if (!decoded || decoded === v) {
          try { decoded = atob(v); } catch (e) {}
          try { decoded = decodeURIComponent(decoded); } catch (e) {}
        }
        if (!decoded || decoded === v) break;
        v = decoded;
      }
      if (/^https?:\/\//i.test(v) &&
          /\.(m3u8|mpd|mp4)(\?|$)/i.test(v)) {
        streams.unshift(v);
        // Identity-bound form: the config's own work id rides
        // along so Dart can accept only the selected work's
        // player stream (huaduys #2986: the flat scan's ambient
        // streams played the same film for every title).
        playerStreams.push({id: String(cfg.id || ''), url: v});
      }
    } catch (e) {}
  }
  // Jable's main stream is the hlsUrl variable (Go provider trusts
  // only it / <source> m3u8); the page also carries dozens of
  // related-title preview streams that must never win.
  const hlsMatch = html.replace(/\\\//g, '/')
    .match(/hlsUrl\s*[:=]\s*["'](https?:[^"']+\.m3u8[^"']*)["']/);
  const hlsUrl = hlsMatch ? hlsMatch[1] : '';
  // javrate player page named signed playlist (see the
  // fetch-parse script): initialSignedUrl first, then the
  // signedUrl directory form. Dart ranks these ahead of
  // the generic scan for javrate only.
  // Quoted-key / assignment shapes included (see the
  // fetch-parse script); values ride raw, Dart normalizes.
  const signedStreams = [];
  const cleanSigned = (v) => {
    const u = v.replace(/&amp;/g, '&').replace(/\\u0026/gi, '&');
    return resolve(u) || u;
  };
  const initialMatch = flatHtml.match(
    /["']?initialSignedUrl["']?\s*[:=]\s*['"]([^'"]+)['"]/);
  if (initialMatch) signedStreams.push(cleanSigned(initialMatch[1]));
  const signedMatch = flatHtml.match(
    /(^|[^A-Za-z])["']?signedUrl["']?\s*[:=]\s*['"]([^'"]+)['"]/);
  if (signedMatch) {
    let u = cleanSigned(signedMatch[2]);
    if (!/\.(m3u8|mp4|mpd)(\?|$)/i.test(u)) {
      const q = u.indexOf('?');
      const p = (q < 0 ? u : u.slice(0, q)).replace(/\/+$/, '');
      u = p + '/playlist.m3u8' + (q < 0 ? '' : u.slice(q));
    }
    signedStreams.push(u);
  }
  // Playback-line candidates ONLY: server-line controls and
  // data-embed/data-player/data-video attributes, plus
  // embed/player/stream URLs in script text. Ordinary anchors are
  // never harvested — footer/blogroll/external links flooded the
  // candidate list with junk lines (Chen 2026-12-20: 43 external
  // candidates tried one by one). Dart re-filters strictly.
  const candidates = [];
  // Attribute-named candidates only (data-embed/data-player/… on
  // a control): stronger evidence than script text, so Dart may
  // authorize their host as this detail page's embed host.
  const attrCandidates = [];
  const controlEls = document.querySelectorAll(
    '[data-embed], [data-player], [data-video], [data-server], ' +
    '[class*=server] a[href], [class*=server] button, [class*=server] li, ' +
    '[id*=server] a[href], [id*=server] button, [id*=server] li, ' +
    '.server-item, [class*=line] a[href], ' +
    '[onclick*=embed i], [onclick*=player i]'
  );
  controlEls.forEach(el => {
    for (const attr of ['data-embed','data-player','data-video',
        'data-server','data-src','data-url','href','onclick']) {
      const value = el.getAttribute && el.getAttribute(attr);
      if (!value) continue;
      const found = value.match(/https?:\/\/[^"'\s)]+/g) || [];
      found.forEach(u => {
        candidates.push(u.replace(/\\\//g, '/'));
        if (attr.startsWith('data-')) {
          attrCandidates.push(u.replace(/\\\//g, '/'));
        }
      });
      if (attr !== 'onclick' && attr !== 'href' &&
          (/^\//.test(value) || /embed|player|stream/i.test(value))) {
        const u = resolve(value.trim().replace(/\\\//g, '/'));
        if (u.startsWith('http')) {
          candidates.push(u);
          if (attr.startsWith('data-')) attrCandidates.push(u);
        }
      }
    }
  });
  // MacCMS play/line anchors on the detail page itself
  // (huaduys vodplay/<id>-1-1.html, gimyai /play/<id>-1-1.html):
  // the play page carries the player config. Ordinary anchors
  // stay unharvested; only same-host play shapes qualify, and
  // Dart re-filters (verificationIsEmbedLine).
  document.querySelectorAll('a[href]').forEach(a => {
    let u;
    try { u = new URL(a.href); } catch (e) { return; }
    // Same site, not necessarily same host: huaduys mirrors
    // across TLDs and its detail page's play links may point
    // at the sibling domain (Chen 2026-12-21 screenshot), so
    // the exact-host test dropped every play line.
    const reg = (h) => h.toLowerCase().split('.').slice(-2).join('.');
    const huaduysMirror =
      /(^|\.)huaduys\.(org|vip|com)$/i.test(u.hostname) &&
      /(^|\.)huaduys\.(org|vip|com)$/i.test(location.hostname);
    if (u.hostname !== location.hostname &&
        reg(u.hostname) !== reg(location.hostname) &&
        !huaduysMirror) return;
    if (/\/(vod\/play\/id\/\d+|vodplay\/\d+|play\/\d+-\d+-\d+\.html)/i
        .test(u.pathname) ||
        /[?&]m=vod-play-id-\d+/i.test(u.search)) {
      // huaduys detail pages also carry related/熱門 play anchors
      // for OTHER works; harvesting them beside this work's own
      // lines (and the 40-candidate cap) resolved the same
      // featured film for every poster (Chen #2986). On a
      // huaduys detail page only this work's own play anchors
      // are lines; Dart re-checks the id binding regardless.
      if (/(^|\.)huaduys\.(org|vip|com)$/i.test(location.hostname)) {
        const detailId = (location.pathname.match(
          /\/voddetail\/?(\d+)/i) ||
          location.pathname.match(/\/vod\/detail\/id\/(\d+)/i) ||
          [])[1];
        const playId = (u.pathname.match(/\/vodplay\/(\d+)/i) ||
          u.pathname.match(/\/vod\/play\/id\/(\d+)/i) ||
          u.search.match(/[?&]m=vod-play-id-(\d+)/i) || [])[1];
        if (detailId && playId && playId !== detailId) return;
      }
      candidates.push(u.href);
    }
  });
  // Embed addresses that exist only in script/JSON text.
  const textEmbeds = html.replace(/\\\//g, '/')
    .match(/https?:\/\/[^"'\s<>]+\/(?:embed|player|stream|v\d+-player)[^"'\s<>]*/g) || [];
  textEmbeds.forEach(u => candidates.push(u));
  // Packed player configs on the detail page itself: the stream
  // only exists after unpacking, which Dart does as text.
  const packed = [...html.matchAll(
    /eval\(function\(p,a,c,k,e,d\)[\s\S]*?\.split\('\|'\)[^)]*\)\)/g)]
    .slice(0, 3).map(m => m[0].slice(0, 300000));
  // SERVER button row (Chen 2026-12-20: EVS/VAS/ST/VOE/LUC): the
  // player iframe only loads after one of these is clicked, so the
  // buttons themselves are the collection targets. Plausible rows
  // are tagged data-dtv-server="<index>" for the click script;
  // Dart (verificationServerButtons) makes the final call, so
  // pagination/category controls harvested here are rejected there
  // and never clicked.
  const knownServers = new Set(['EVS','FST','VAS','LUC','VOE','TV','ST']);
  const clean = (t) => (t || '').trim().replace(/\s+/g, ' ');
  const servers = [];
  const seenServerEl = new Set();
  // Section headings (Chen 2026-12-23): supjav's detail page
  // repeats .btn-server[data-link] under a DOWNLOAD heading
  // with the same server labels. A candidate's section is the
  // nearest preceding SERVER/DOWNLOAD heading in document
  // order, or a download class/id ancestor. Rows are only
  // MARKED here; Dart rejects download rows for supjav, so
  // other sources keep their exact acceptance.
  const sectionHeadings = [...document.querySelectorAll(
      'h1,h2,h3,h4,h5,h6,legend,[class*=title i],[class*=heading i]')]
    .filter(el => /^(SERVER|DOWNLOAD)S?\s*:?$/i.test(clean(el.textContent)))
    .map(el => ({el, kind: clean(el.textContent).toUpperCase()
      .startsWith('DOWNLOAD') ? 'download' : 'server'}));
  const sectionOf = (el) => {
    let node = el;
    for (let depth = 0; depth < 6 && node; depth++) {
      if (/(^|[\s_-])downloads?([\s_-]|$)/i.test(
          (node.className || '') + ' ' + (node.id || ''))) {
        return 'download';
      }
      node = node.parentElement;
    }
    let kind = '';
    for (const h of sectionHeadings) {
      // DOCUMENT_POSITION_FOLLOWING: el follows the heading.
      if (h.el.compareDocumentPosition(el) & 4) kind = h.kind;
      else break;
    }
    return kind;
  };
  const serverCandEls = document.querySelectorAll(
    '[data-server], [data-embed], [data-id], [data-video], ' +
    '[data-player], [data-link], .btn-server, .btnst, button, a, li, ' +
    '[class*=server] *, [id*=server] *');
  for (const el of serverCandEls) {
    // Download rows must not fill the cap ahead of the real
    // SERVER row; only non-download rows count toward it
    // (total still bounded so the payload cannot bloat).
    if (servers.filter(r => !r.inDownload).length >= 24 ||
        servers.length >= 48) break;
    if (seenServerEl.has(el)) continue;
    seenServerEl.add(el);
    // Prefer the deepest control: a wrapper li/div around an a/button
    // (or around the site's own .btn-server/[data-link] control,
    // which may be a span/div) would double-report the same
    // button and shadow it in Dart's identity dedupe, leaving
    // the click on the wrapper instead of the handler element.
    const ownControl = /^(A|BUTTON)$/.test(el.tagName) ||
      (el.classList && (el.classList.contains('btn-server') ||
        el.classList.contains('btnst'))) ||
      (el.getAttribute && el.getAttribute('data-link'));
    if (!ownControl && el.querySelector &&
        el.querySelector('a, button, .btn-server, .btnst, [data-link]')) {
      continue;
    }
    const text = clean(el.textContent).slice(0, 40);
    const attrs = {};
    for (const attr of ['data-server','data-embed','data-id',
        'data-video','data-player','data-url','data-src','data-name',
        'href','title','aria-label','class','id','target','rel']) {
      const v = el.getAttribute && el.getAttribute(attr);
      if (v) attrs[attr] = v.slice(0, 1000);
    }
    // Every other data-* attribute too: a SERVER button may name
    // its (rotated) embed host in any of them (data-host,
    // data-link, …), which Dart may authorize for this play.
    if (el.attributes) {
      for (const a of el.attributes) {
        if (a.name.startsWith('data-') && a.value && !attrs[a.name]) {
          attrs[a.name] = a.value.slice(0, 1000);
        }
      }
    }
    const classId = ((el.className || '') + ' ' + (el.id || ''));
    const container = el.closest &&
      el.closest('[class*=server i], [id*=server i]');
    const inServer = !!container || /server/i.test(classId);
    // Ad-shaped ancestry/target (Dart re-checks and rejects):
    // skipped here too so ad fakes cannot fill the 24-row cap
    // ahead of the real SERVER row.
    let containerHints = '';
    let hintNode = el;
    for (let depth = 0; depth < 4 && hintNode; depth++) {
      containerHints += ' ' + (hintNode.className || '') + ' ' +
        (hintNode.id || '');
      hintNode = hintNode.parentElement;
    }
    const adContainer =
      /(^|[\s_-])(ad|ads|advert|banner|popup|popunder|promo|sponsor|sponsored)([\s_-]|$)/i
        .test(containerHints);
    const target = (attrs['target'] || '').toLowerCase();
    const popupAnchor = (target === '_blank' || target === '_new') &&
      /^https?:\/\//i.test(attrs['href'] || '');
    if (adContainer || popupAnchor) continue;
    const label = text.toUpperCase();
    const shortLabel = text.length >= 1 && text.length <= 16 &&
      /^[A-Za-z0-9][A-Za-z0-9 _-]*$/.test(text);
    const btnServer = /(^|\s)(btn-server|btnst)(\s|$)/
      .test(el.className || '');
    const dataLinkToken = /^[A-Za-z0-9+/=_-]{8,512}$/
      .test((attrs['data-link'] || '').trim());
    const plausible = knownServers.has(label) || !!attrs['data-server'] ||
      (inServer && shortLabel) ||
      (shortLabel && (btnServer || dataLinkToken)) ||
      (shortLabel && (attrs['data-embed'] || attrs['data-id'] ||
        attrs['data-video'] || attrs['data-player']));
    if (!plausible) continue;
    const rect = el.getBoundingClientRect
      ? el.getBoundingClientRect() : {width: 1, height: 1};
    if ((rect.width === 0 || rect.height === 0) &&
        !attrs['data-server'] && !knownServers.has(label)) continue;
    const selected =
      /(^|[\s_-])(active|selected|current|on)([\s_-]|$)/i.test(classId) ||
      el.getAttribute('aria-selected') === 'true' ||
      el.getAttribute('aria-pressed') === 'true' ||
      ['true','1'].includes(
        (el.getAttribute('data-selected') || '').toLowerCase());
    const section = sectionOf(el);
    el.dataset.dtvServer = String(servers.length);
    servers.push({
      text, attrs, inServer, selected,
      className: String(el.className || ''),
      elementId: String(el.id || ''),
      target: attrs['target'] || '',
      adContainer, containerHints,
      section, inDownload: section === 'download',
      index: servers.length,
    });
  }
  const authField = (name) => {
    const m = flatHtml.match(new RegExp(
      '["\']?' + name + '["\']?\\s*[:=]\\s*' +
      '(?:["\']([^"\']*)["\']|(-?\\d+(?:\\.\\d+)?))'));
    if (!m) return '';
    return m[1] !== undefined ? m[1] : Number(m[2]);
  };
  const javrateAuth = {
    apiSecret: authField('apiSecret'),
    apiSecretIssuedAt: authField('apiSecretIssuedAt'),
    movieId: authField('movieId'),
    sessionId: authField('sessionId'),
    guidId: authField('guidId'),
    timeDiff: authField('timeDiff'),
    cloudType: authField('cloudType'),
  };
  return JSON.stringify({
    challenge: document.title.includes('Just a moment') ||
      !!document.querySelector('#challenge-form, .cf-turnstile'),
    url: location.href,
    title: document.title,
    readyState: document.readyState,
    iframeCount: iframeEls.length,
    controlCount: controlEls.length,
    servers,
    frames: [...new Set(frames)],
    embedLikeFrames: [...new Set(embedLikeFrames)],
    frameRows: frameRows.slice(0, 40),
    streams: [...new Set(streams)],
    playerStreams,
    hlsUrl,
    signedStreams,
    javrateAuth,
    packed,
    candidates: [...new Set(candidates)].slice(0, 40),
    attrCandidates: [...new Set(attrCandidates)].slice(0, 40),
  });
})()
""";

/// Test-visible alias of the detail extraction script.
const verificationExtractStreamScript = _extractStreamJs;

/// Click exactly one SERVER button: the element the extraction
/// script tagged `data-dtv-server="<elementIndex>"` and Dart
/// accepted ([verificationServerButtons]). Generic episode/source/
/// line controls are never clicked — that was the wrong-control
/// cycle that left supjav at iframes=0 (Chen 2026-12-20). The
/// button is scrolled into view first (the WebView sits covered
/// under the catalog grid, lazy players load near the viewport),
/// and an anchor button's default navigation is prevented while
/// the site's own JS/AJAX handler still runs, so clicking a server
/// can never navigate the detail page away or reveal an ad.
/// [mouseSequence] retries with pointer/mouse events for handlers
/// bound to mousedown instead of click. Returns JSON
/// `{clicked, reason}`; the button label is logged from Dart's
/// sanitized copy, never from page text.
String verificationServerClickScript(
  int elementIndex, {
  bool mouseSequence = false,
}) =>
    '''
(() => {
  const el = document.querySelector(
    '[data-dtv-server="$elementIndex"]');
  if (!el) {
    return JSON.stringify({clicked: false, reason: 'missing'});
  }
  try { el.scrollIntoView({block: 'center'}); } catch (e) {}
  try {
    document.querySelectorAll('iframe').forEach(
      f => f.scrollIntoView({block: 'center'}));
  } catch (e) {}
  // Prevent only real navigation: a javascript: href IS the
  // site's SERVER handler, and preventDefault would cancel its
  // execution exactly like the guard's old capture-phase block
  // did (Chen 2026-12-21 #2972).
  const rawHref = (el.getAttribute && el.getAttribute('href')) || '';
  if (!/^\\s*javascript:/i.test(rawHref)) {
    el.addEventListener('click', (e) => e.preventDefault(),
      {capture: true, once: true});
  }
  // Stamp the SERVER click so the guard fetch/XHR hooks can prove
  // a response belongs to this click (serverAjax) instead of the
  // detail page's ambient traffic or a previous title's late reply.
  window.__dtvServerClickAt = Date.now();
  window.__dtvServerClickGen = window.__dtvResolveId || 0;
  if ($mouseSequence) {
    const r = el.getBoundingClientRect();
    const cx = r.left + r.width / 2, cy = r.top + r.height / 2;
    for (const type of ['pointerdown','mousedown','pointerup',
        'mouseup','click']) {
      el.dispatchEvent(new MouseEvent(type, {
        bubbles: true, cancelable: true,
        clientX: cx, clientY: cy, view: window}));
    }
  } else {
    el.click();
  }
  return JSON.stringify({clicked: true, reason: 'ok'});
})()
''';

/// Embed play-icon activation (Chen 2026-12-21: in a normal
/// browser supjav playback is click SERVER, wait for the player,
/// then click its play icon — the stream only loads after that).
/// That browser flow is only how the stream is obtained: the
/// WebView stays hidden under the catalog as a resolver, the
/// captured stream is handed to the DTV player (PlayerScreen,
/// DTV controls, back returns to 瀏覽）, and the user is never
/// left watching inside the web page player.
/// Runs on the embed page itself (top-level navigation of the line
/// the SERVER click produced): finds a visible play affordance,
/// dispatches a full pointer/mouse sequence on it, and also tries
/// the player APIs / video.play(). A blind center click is never
/// used — that landed on ad overlays; the center element is only
/// clicked when it is the video or a player container. Returns a
/// bare token (playing/clicked/api-play/video-play/center/none),
/// never page text or a URL, so the log stays diagnosis-safe.
const verificationEmbedPlayClickScript = r'''
(() => {
  const visible = (el) => {
    if (!el) return false;
    const r = el.getBoundingClientRect();
    if (r.width < 8 || r.height < 8) return false;
    const s = getComputedStyle(el);
    return s.display !== 'none' && s.visibility !== 'hidden' &&
      Number(s.opacity || 1) > 0;
  };
  const video = document.querySelector('video');
  if (video && !video.paused && !video.ended &&
      video.readyState >= 2) {
    return 'playing';
  }
  // Stamp activation so the guard fetch/XHR hooks can prove a
  // stream belongs to this play-icon click (playAjax), not to
  // ambient autoplay/preview traffic (GetAV wrong film).
  const stampPlayClick = () => {
    window.__dtvPlayClickAt = Date.now();
    window.__dtvPlayClickGen = window.__dtvResolveId || 0;
  };
  const press = (el) => {
    stampPlayClick();
    try { el.scrollIntoView({block: 'center'}); } catch (e) {}
    const r = el.getBoundingClientRect();
    const cx = r.left + r.width / 2, cy = r.top + r.height / 2;
    for (const type of ['pointerdown','mousedown','pointerup',
        'mouseup','click']) {
      try {
        el.dispatchEvent(new MouseEvent(type, {
          bubbles: true, cancelable: true,
          clientX: cx, clientY: cy, view: window}));
      } catch (e) {}
    }
    try { el.click(); } catch (e) {}
  };
  const selectors = [
    '.vjs-big-play-button', '.jw-icon-display', '.jw-display-icon-container',
    '.plyr__control--overlaid', '.art-state', '.dplayer-play-icon',
    '.fluid_initial_play_button', '[class*=big-play]', '[class*=play-button]',
    '[class*=play_btn]', '[class*=play-icon]', '[id*=play-button]',
    'button[aria-label*="Play" i]', 'button[aria-label*="播放"]',
    '[role=button][aria-label*="Play" i]', '[role=button][aria-label*="播放"]',
  ];
  for (const selector of selectors) {
    for (const el of document.querySelectorAll(selector)) {
      // An ad/close affordance wearing a play class is not the
      // player's icon; skip anything labelled as an ad or close.
      const label = ((el.getAttribute && (el.getAttribute('aria-label') ||
        el.getAttribute('title'))) || '').toLowerCase();
      if (/close|skip|ad\b|廣告|關閉|跳過/.test(label)) continue;
      if (visible(el)) { press(el); return 'clicked'; }
    }
  }
  // Player APIs: the icon may be canvas/SVG with no clickable
  // element, but the player object still accepts play().
  try {
    if (typeof window.jwplayer === 'function') {
      const p = window.jwplayer();
      if (p && typeof p.play === 'function') { stampPlayClick(); p.play(); return 'api-play'; }
    }
  } catch (e) {}
  try {
    const vjs = window.videojs;
    if (vjs && vjs.getPlayers) {
      for (const p of Object.values(vjs.getPlayers())) {
        if (p && typeof p.play === 'function') { stampPlayClick(); p.play(); return 'api-play'; }
      }
    }
  } catch (e) {}
  if (video && visible(video)) {
    press(video);
    try {
      const pending = video.play();
      if (pending && pending.catch) pending.catch(() => {});
    } catch (e) {}
    return 'video-play';
  }
  const center = document.elementFromPoint(
    window.innerWidth / 2, window.innerHeight / 2);
  if (center && visible(center) &&
      (center.tagName === 'VIDEO' ||
       /player|video|embed/i.test(
         (center.className || '') + ' ' + (center.id || '')))) {
    press(center);
    return 'center';
  }
  return 'none';
})()
''';

/// Same play-icon activation inside a same-origin embed iframe on
/// the detail page (Chen's in-page flow: SERVER click, player
/// appears, click its play icon). Only iframes whose src exactly
/// matches a line collected for THIS play are touched, and
/// cross-origin frames throw on access and are skipped — those
/// lines go through top-level embed navigation instead, where
/// [verificationEmbedPlayClickScript] runs on the player page.
/// Returns the same bare token set; never a URL or page text.
String verificationDetailEmbedPlayClickScript(List<String> frameUrls) {
  final encoded = jsonEncode(frameUrls);
  return '''
(() => {
  const wanted = new Set($encoded);
  const inner = ${jsonEncode(verificationEmbedPlayClickScript)};
  for (const frame of document.querySelectorAll('iframe')) {
    if (!wanted.has(frame.src) &&
        !(frame.dataset && wanted.has(frame.dataset.dtvSrc))) continue;
    try {
      const doc = frame.contentDocument;
      const win = frame.contentWindow;
      if (!doc || !win) continue;
      const result = win.eval(inner);
      if (result && result !== 'none') return result;
    } catch (e) {
      // Cross-origin embed: unreachable from the detail page.
    }
  }
  return 'none';
})()
''';
}

/// Bounded play-icon attempt schedule for one embed line: only
/// after navigation has landed on the embed host (clicking the
/// page being left could hit the previous title's controls), at
/// most [verificationEmbedPlayClickMaxAttempts] attempts spaced
/// ~1.2s apart so a slow player gets time to render its icon
/// (the old fixed two clicks at ~2s/~6s fired before some
/// players existed and never retried).
const verificationEmbedPlayClickMaxAttempts = 6;
const verificationEmbedPlayClickSpacingTicks = 8;

bool verificationEmbedPlayClickDue({
  required bool landed,
  required bool challengeRevealed,
  required int attempts,
  required int ticksSinceLanded,
  required int lastAttemptTick,
  int maxAttempts = verificationEmbedPlayClickMaxAttempts,
}) {
  if (!landed || challengeRevealed) return false;
  if (attempts >= maxAttempts) return false;
  if (attempts == 0) return ticksSinceLanded >= 4;
  return ticksSinceLanded - lastAttemptTick >=
      verificationEmbedPlayClickSpacingTicks;
}

/// Line order for the resolve loop: lines that appeared after a
/// SERVER click (this title's chosen servers, in click order)
/// before ambient pre-click frames (ad slots / preview embeds
/// already on the detail page), so bounded per-line fallback
/// spends its budget on the servers Chen's flow selects first.
List<String> verificationOrderServerLines(
  List<String> frames,
  Set<String> preClickLines,
) {
  if (preClickLines.isEmpty) return frames;
  return [
    ...frames.where((f) => !preClickLines.contains(f)),
    ...frames.where(preClickLines.contains),
  ];
}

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
  // ppnix may canonicalize the filter address (---0-.html vs
  // ----.html); same listing at the same page is the target,
  // however the empty fields are spelled. A stale previous page
  // still fails the page check above. gimyai explore/find
  // addresses canonicalize the same way (explicit page 1
  // /find/-{kw}---------1---.html vs the site's own empty
  // page field /find/-{kw}------------.html): the exact-path
  // check below never matched the canonicalized search page,
  // so search polled to timeout and found nothing (Chen iOS
  // 2026-12-23). The listing key keeps every other dash field
  // (type/area/sort/year/keyword), so a different category or
  // keyword still fails. xo likewise: its search listing
  // canonicalizes /search?q=<term> to /search/<term>/ and its
  // category listing may gain/drop the trailing page segment,
  // so the exact-path check below rejected the served first-
  // subcategory page of a group tap (Chen 2026-12-23). The
  // listing key keeps the category slug / search term, so a
  // stale previous listing still fails, as does a stale page
  // (page check above). Jable/supjav keep the exact-path rule.
  if ((config.sourceId == 'ppnix' ||
          config.sourceId == 'gimyai' ||
          config.sourceId == 'xo') &&
      verificationSameListing(pageUrl, targetUrl)) {
    return true;
  }
  String normPath(String path) {
    var value = path.length > 1 && path.endsWith('/')
        ? path.substring(0, path.length - 1)
        : path;
    // Sites may canonicalize page 1 to a /1/ suffix (or the
    // reverse); a trailing segment naming this page is not a
    // different listing.
    final segments = value.split('/');
    // MacCMS page segment may carry .html (…/page/2.html) while
    // the site canonicalizes to …/page/2 or the reverse.
    final lastStem = segments.last.replaceAll(RegExp(r'\.html?$'), '');
    if (segments.length > 3 &&
        segments[segments.length - 2] == 'page' &&
        int.tryParse(lastStem) == page) {
      value = segments.sublist(0, segments.length - 2).join('/');
    } else if (segments.length > 2 && int.tryParse(segments.last) == page) {
      value = segments.sublist(0, segments.length - 1).join('/');
    }
    return value;
  }

  if (normPath(actual.path) != normPath(target.path)) return false;
  // Same path, different listing query (GetAV 有碼 vs AI去碼
  // source=uc): the stale previous category must not satisfy
  // the switch. 黃果影片 sort/order/tag picks are listing
  // identity too (scoped: other sources may canonicalize a
  // default sort away).
  for (final key in [
    if (config.sourceId == 'huangguo-video') ...[
      'sort',
      'order',
      'tag',
      'tags',
    ],
    'source',
    'type',
    'cat',
    'category',
    'genre',
    'area',
    'lang',
    'year',
    'quality',
    'subtitle',
    'filter',
    'q',
    'query',
    'keyword',
    'search',
    's',
    'wd',
  ]) {
    if ((target.queryParameters[key] ?? '') !=
        (actual.queryParameters[key] ?? '')) {
      return false;
    }
  }
  return true;
}

/// True for a gimyai search listing (either spelling:
/// /find/-{keyword}… or the site form
/// /find/-------------.html?wd={keyword}), as opposed to a
/// category listing (/explore/…). Search results obey
/// different acceptance rules below: a keyword may
/// legitimately match one or two works, or none.
bool verificationIsGimyaiSearchUrl(String url) {
  final uri = Uri.tryParse(url.trim());
  return uri != null &&
      uri.host.toLowerCase().endsWith('gimyai.tw') &&
      uri.path.startsWith('/find/') &&
      (uri.path.startsWith('/find/-') ||
          (uri.queryParameters['wd'] ?? '').trim().isNotEmpty);
}

/// True for a ppnix search listing
/// (/tw/search/{keyword}--.html), as opposed to the
/// 電影/電視劇 filter listings.
bool verificationIsPpnixSearchUrl(String url) {
  final uri = Uri.tryParse(url.trim());
  return uri != null && _ppnixSearchMatch(uri) != null;
}

/// Whether [url] is a search listing of [config]'s source
/// whose sparse/zero results are a real search outcome, not
/// a sparse category to reject (gimyai/ppnix).
bool verificationIsSearchListingUrl(
  HumanVerificationConfig config,
  String url,
) => switch (config.sourceId) {
  'gimyai' => verificationIsGimyaiSearchUrl(url),
  'ppnix' => verificationIsPpnixSearchUrl(url),
  // 黃果影片 search rides the /videos listing query; a
  // keyword matching one/two/no works is a real outcome.
  'huangguo-video' => () {
    final uri = Uri.tryParse(url.trim());
    return uri != null &&
        (uri.host.toLowerCase() == 'huangguo.video' ||
            uri.host.toLowerCase().endsWith('.huangguo.video')) &&
        (uri.path == '/videos' || uri.path == '/videos/') &&
        (uri.queryParameters['q'] ?? '').trim().isNotEmpty;
  }(),
  _ => false,
};

enum VerificationSearchDecision { wait, accept, empty }

/// Whether a matched search extraction (gimyai/ppnix) may settle.
/// [matchedPolls] counts only extractions of the search page
/// itself (target matched), never the polls spent waiting for
/// navigation/canonicalization to land — the category sparse
/// guard judged by the global attempt count, so a search page
/// that matched late was rejected on its first, still-empty
/// extraction, and a genuine 1–2-work result was rejected as
/// a sparse category against the fuller catalog on screen
/// （此分類讀不到作品，已保留目前目錄， Chen 2026-12-23).
/// 1–2 works accept once the same set reads twice (or after
/// a bounded settle); zero works wait a bounded matched-poll
/// budget for late rendering, then settle as an empty search
/// — never as the previous category restored.
VerificationSearchDecision verificationSearchDecision({
  required int itemCount,
  required int matchedPolls,
  required int stablePolls,
}) {
  if (itemCount >= 3) return VerificationSearchDecision.accept;
  if (itemCount > 0) {
    return stablePolls >= 2 || matchedPolls >= 6
        ? VerificationSearchDecision.accept
        : VerificationSearchDecision.wait;
  }
  return matchedPolls >= 12
      ? VerificationSearchDecision.empty
      : VerificationSearchDecision.wait;
}

/// True when a native detail failure is the site's browser
/// verification wall (gimyai, Chen #2986: 詳情頁「gimyai.tw
/// HTTP 403 片源要求瀏覽器驗證，請在31秒後重試」; supjav, Chen
/// 2026-12-23: 「SupJav 作品詳情讀取失敗：supjav.com HTTP 403：
/// 片源要求瀏覽器驗證，目前的要求無法通過，請在 46 秒後重試」).
/// That error must route into the in-app WebView detail resolve
/// — where the user passes verification personally and the
/// detail auto-loads in the same session — never end at a
/// retry-later message. Other failures (timeout, offline,
/// parse) keep their formal error; only gimyai, supjav and
/// 黃果影片 (Chen 2026-12-24: 「huangguo.video HTTP 403：
/// 片源要求瀏覽器驗證，請在 50 秒後重試」) have a WebView
/// detail shape, so other sources (Jable included) are
/// untouched.
bool verificationDetailNeedsWebView(String sourceId, Object error) {
  if (sourceId != 'gimyai' &&
      sourceId != 'supjav' &&
      sourceId != 'huangguo-video') {
    return false;
  }
  final message = '$error';
  return message.contains('瀏覽器驗證') ||
      message.contains('浏览器验证') ||
      RegExp(r'HTTP 403\b').hasMatch(message) ||
      message.contains('Just a moment');
}

/// Catalog cards of these sources open DetailScreen through
/// the real repository, exactly like a native catalog card:
/// native detail first (the harvested verification session
/// may carry it), and a verification-walled answer falls
/// back to the WebView detail parse (detail_screen). The
/// local single-episode VerificationDetailRepository is for
/// sources whose card IS the work; for 黃果影片 it stranded
/// every series on a fabricated one-episode detail whose
/// play opened the /series/ page — no episode page, no
/// data-hls stream — so playback always ended 解析失敗
/// (Chen 2026-12-24 device report), and the WebView detail
/// parse above was unreachable from the catalog. gimyai
/// already worked this way; supjav/Jable keep the local
/// detail their verified paths are built on.
bool verificationDetailUsesRealRepository(String sourceId) =>
    sourceId == 'gimyai' || sourceId == 'huangguo-video';

/// Ordered same-episode gimyai play-page lines for automatic
/// switching (Chen #2993: 詳情不顯示選播放線路，失敗自動切下一
/// 線，全部失敗才正式錯誤）: the primary page first, then each
/// playbackVariants entry ("label\\turl" or a plain url) that is
/// this source's own /play/ or /detail/ shape, deduplicated.
/// Foreign/parser addresses never become a line.
List<String> verificationGimyaiPlayLineUrls(String primary, Object? variants) {
  bool valid(String url) =>
      url.startsWith('https://gimyai.tw/play/') ||
      url.startsWith('https://gimyai.tw/detail/');
  final urls = <String>[];
  void add(String raw) {
    var url = raw.trim();
    final tab = url.lastIndexOf('\t');
    if (tab >= 0) url = url.substring(tab + 1).trim();
    if (valid(url) && !urls.contains(url)) urls.add(url);
  }

  add(primary);
  if (variants is List) {
    for (final variant in variants) {
      add('$variant');
    }
  }
  return urls;
}

/// Detail parsed inside the verified WebView session, plus the
/// detail page's own poster cards as season candidates (the
/// native season search is walled by the same 403, so 系列季
/// chips would otherwise silently vanish with the detail).
class VerificationWebDetail {
  const VerificationWebDetail(this.detail, this.seasonCandidates);
  final DramaDetail detail;
  final List<Drama> seasonCandidates;
}

/// In-page extraction for the gimyai detail page, mirroring the
/// native parser's selectors (provider_gimyai.go:
/// .detail__title / .detail__poster / .detail__meta / [data-desc]
/// / .route-title + .episodes-route, a.poster rails). Runs only
/// inside the WebView session the user verified in; nothing here
/// bypasses the challenge — a challenge page reports
/// `challenge: true` and Dart uncovers the WebView for the user.
const verificationGimyaiDetailExtractScript = r"""
(() => {
  const clean = (t) => (t || '').trim().replace(/\s+/g, ' ');
  const text = (el) => clean(el && el.textContent);
  const lazy = ['data-original', 'data-src', 'data-lazy-src', 'src'];
  const imgCovers = (root) => {
    const out = [];
    if (!root) return out;
    root.querySelectorAll('img').forEach(img => {
      for (const attr of lazy) {
        const v = img.getAttribute(attr);
        if (v) { try { out.push(new URL(v, location.href).href); } catch (e) {} }
      }
    });
    return out;
  };
  const metaOf = (name) => {
    const el = document.querySelector(
      'meta[property="' + name + '"], meta[name="' + name + '"]');
    return clean(el && el.getAttribute('content'));
  };
  const lines = [];
  document.querySelectorAll('.episodes-route').forEach(box => {
    let label = '';
    let prev = box.previousElementSibling;
    if (prev && prev.classList.contains('route-title')) label = text(prev);
    const episodes = [];
    box.querySelectorAll('a[href]').forEach(a => {
      episodes.push({label: text(a), url: a.href});
    });
    if (episodes.length) lines.push({label: label, episodes: episodes});
  });
  if (!lines.length) {
    // Template drift: every play anchor of this page as one line;
    // Dart still binds each anchor to this work's numeric id.
    const episodes = [];
    document.querySelectorAll('a[href*="/play/"]').forEach(a => {
      episodes.push({label: text(a), url: a.href});
    });
    if (episodes.length) lines.push({label: '', episodes: episodes});
  }
  const meta = [];
  const metaBox = document.querySelector('.detail__meta');
  if (metaBox) {
    [...metaBox.children].forEach(row => {
      const key = text(row.querySelector('.k'));
      if (!key) return;
      const names = [...row.querySelectorAll('a')].map(text).filter(Boolean);
      meta.push({key: key, value: text(row), names: names});
    });
  }
  const genreIds = [];
  document.querySelectorAll('a[href*="/genre/"]').forEach(a => {
    const m = a.getAttribute('href').match(/\/genre\/(\d{1,3})(?:[-.]|$)/);
    if (m) genreIds.push(m[1]);
  });
  const cards = [];
  document.querySelectorAll('a.poster[href]').forEach(a => {
    cards.push({
      title: text(a.querySelector('.poster__title')),
      status: text(a.querySelector('.poster__status')),
      url: a.href,
      covers: imgCovers(a),
    });
  });
  const descEl = document.querySelector('[data-desc]');
  return JSON.stringify({
    url: location.href,
    challenge: document.title.includes('Just a moment') ||
      !!document.querySelector('#challenge-form, .cf-turnstile'),
    title: text(document.querySelector('.detail__title')) ||
      metaOf('og:title'),
    covers: [
      ...imgCovers(document.querySelector('.detail__poster')),
      metaOf('og:image'),
      metaOf('twitter:image'),
    ].filter(Boolean),
    description: text(descEl) || metaOf('description') ||
      metaOf('og:description'),
    meta: meta,
    genreIds: genreIds,
    lines: lines,
    cards: cards.slice(0, 60),
  });
})()
""";

String _gimyClean(Object? raw) =>
    '${raw ?? ''}'.trim().replaceAll(RegExp(r'\s+'), ' ');

/// Episode identity across lines, mirroring gimyEpisodeKey:
/// dates and numbers match across lines; 上/下/特輯 extras stay
/// distinct episodes instead of merging into the numbered one.
String _gimyEpisodeKey(String label) {
  final compact = label.replaceAll(' ', '');
  final date = RegExp(
    r'(?:^|[^0-9])(20[0-9]{2})[-.]?(0[1-9]|1[0-2])[-.]?([0-3][0-9])(?:[^0-9]|$)',
  ).firstMatch(compact);
  if (date != null) return '${date.group(1)}${date.group(2)}${date.group(3)}';
  final short = RegExp(
    r'^(?:E[0-9]+\.)?([0-9]{2})(0[1-9]|1[0-2])([0-3][0-9])P?$',
    caseSensitive: false,
  ).firstMatch(compact);
  if (short != null) {
    return '20${short.group(1)}${short.group(2)}${short.group(3)}';
  }
  if (compact.runes.length <= 12) {
    // Mirrors generalNewEpisodeNumber: only an explicit
    // 第N集 / EPn / bare number is an episode number. The old
    // unanchored pattern read quality labels as numbers
    // (1080P -> 1080, 4K -> 4), so a film whose lines label it
    // by quality failed the single-feature check and showed
    // one fake episode per line (Chen 2026-12-24: 《沙丘3》).
    final number = RegExp(
      r'第\s*([0-9]+)\s*[集話话期回]|EP?\s*([0-9]+)\b|^\s*([0-9]+)\s*$',
      caseSensitive: false,
    ).firstMatch(compact);
    if (number != null) {
      final digits =
          number.group(1) ?? number.group(2) ?? number.group(3)!;
      final key = '${int.parse(digits)}';
      for (final suffix in const [
        '上',
        '下',
        '中',
        '特輯',
        '特辑',
        '花絮',
        '純享',
        '纯享',
        '加更',
      ]) {
        if (compact.contains(suffix)) return '$key$suffix';
      }
      return key;
    }
  }
  return compact;
}

bool _gimyIsDateKey(String key) => RegExp(r'^20[0-9]{6}$').hasMatch(key);

/// Whether a label names a quality/language/version (1080P /
/// 4K / HD / TC中字 / 國語版 / 正片 / 全集) rather than an
/// episode, mirroring gimyVersionOnlyLabel. Such a label
/// carries no episode identity: lines labelling the one film
/// differently are routes of one episode, never extra
/// episodes.
bool _gimyVersionOnlyLabel(String label) {
  final compact = label.replaceAll(' ', '');
  if (compact.isEmpty) return true;
  if (_gimyIsDateKey(_gimyEpisodeKey(compact))) return false;
  var trimmed = compact
      .toLowerCase()
      .replaceAll(
        RegExp(
          r'(?:4320|2160|1440|1080|720|576|540|480|360|240)p|4k|8k|fhd|uhd|hd|sd',
        ),
        '',
      );
  for (final word in const [
    'tc', 'sc', '中字', '字幕', '國語', '国语', '粵語', '粤语',
    '英語', '英语', '英文', '日語', '日语', '韓語', '韩语',
    '台語', '台语', '雙語', '双语', '原聲', '原声', '配音',
    '正片', '全集', '高清', '超清', '藍光', '蓝光', '標清', '标清',
    '完整版', '完結版', '完结版', '版',
  ]) {
    trimmed = trimmed.replaceAll(word, '');
  }
  return trimmed.replaceAll(RegExp(r'[-_·:：()（）【\[\]]'), '').isEmpty;
}

/// Explicit episode number in a label, or 0 (quality/version
/// labels and dates carry none). Mirrors
/// generalNewEpisodeNumber.
int _gimyEpisodeNumber(String label) {
  if (_gimyVersionOnlyLabel(label)) return 0;
  final match = RegExp(
    r'第\s*([0-9]+)\s*[集話话期回]|EP?\s*([0-9]+)\b|^\s*([0-9]+)\s*$',
    caseSensitive: false,
  ).firstMatch(label.replaceAll(' ', ''));
  if (match == null) return 0;
  return int.tryParse(match.group(1) ?? match.group(2) ?? match.group(3)!) ??
      0;
}

/// Site type id -> chip category, mirroring gimyTypeParent.
String _gimyTypeParent(String typeId) => switch (typeId) {
  '2' || '13' || '14' || '15' || '16' || '20' || '21' || '22' || '31' => '電視劇',
  '34' => '短劇',
  '38' => '漫劇',
  '1' || '6' || '7' || '8' || '9' || '10' || '11' || '12' || '24' => '電影',
  '4' => '動漫',
  '29' => '綜藝',
  _ => '',
};

bool _gimyCoverUsable(String url) {
  final uri = Uri.tryParse(url);
  if (uri == null || (uri.scheme != 'https' && uri.scheme != 'http')) {
    return false;
  }
  final lower = url.toLowerCase();
  return !lower.contains('placeholder') &&
      !lower.contains('loading') &&
      !lower.contains('/default') &&
      !lower.endsWith('logo.png');
}

const _gimyTitleSuffixes = [
  '粵語版',
  '粤语版',
  '國語版',
  '国语版',
  '普通話版',
  '普通话版',
  '粵語',
  '粤语',
  '國語',
  '国语',
  '普通話',
  '普通话',
  '中字版',
  '字幕版',
  '完整版',
  '完結版',
  '完结版',
  '高清版',
  '中字',
  '字幕',
  '線上看',
  '在线看',
];

/// Strip language/version tails （東張西望粵語, 快樂老家第二季粵語）
/// that name the same work/season. Mirrors gimyStripTitleSuffix.
String _gimyStripTitleSuffix(String title) {
  var value = title.trim();
  while (true) {
    var next = value
        .replaceAll(RegExp(r'[（(](?:19|20)[0-9]{2}[）)]$'), '')
        .replaceAll(RegExp(r'^[（()【\[]+|[）()】\]]+$'), '')
        .trim();
    for (final suffix in _gimyTitleSuffixes) {
      if (next.endsWith(suffix) &&
          next.runes.length > suffix.runes.length + 1) {
        next = next
            .substring(0, next.length - suffix.length)
            .replaceAll(RegExp(r'[（()【】\[\]\-—_·:：\s]+$'), '')
            .trim();
        break;
      }
    }
    if (next == value) return value;
    value = next;
  }
}

String _gimyTitleIdentityKey(String title) {
  const numerals = {
    '一': 1,
    '二': 2,
    '三': 3,
    '四': 4,
    '五': 5,
    '六': 6,
    '七': 7,
    '八': 8,
    '九': 9,
    '十': 10,
  };
  var value = _gimyStripTitleSuffix(_gimyClean(title));
  value = value.replaceAllMapped(
    RegExp(r'第\s*([0-9]{1,3}|[一二三四五六七八九十]+)\s*([季部])'),
    (match) {
      final raw = match.group(1)!;
      var number = int.tryParse(raw);
      if (number == null) {
        number = raw == '十'
            ? 10
            : raw.length == 2 && raw.startsWith('十')
            ? 10 + (numerals[raw[1]] ?? 0)
            : raw.length == 2 && raw.endsWith('十')
            ? (numerals[raw[0]] ?? 0) * 10
            : numerals[raw];
      }
      return number == null || number <= 0
          ? match.group(0)!
          : '第$number${match.group(2)}';
    },
  );
  return uiTraditional(
    value,
  ).toLowerCase().replaceAll(RegExp(r'[\s\p{P}\p{S}]+', unicode: true), '');
}

/// Whether a gimyai catalog card title and a detail title name
/// the same work (Chen: 《快樂老家第二季》 poster opened
/// 《東張西望》粵語). Empty/garbage sides cannot prove a
/// mismatch; slash aliases match on any segment. Mirrors
/// gimyTitlesMatch in the Go core.
bool verificationGimyaiTitleMatches(String cardTitle, String detailTitle) {
  final card = _gimyTitleIdentityKey(cardTitle);
  final detail = _gimyTitleIdentityKey(detailTitle);
  if (card.isEmpty || detail.isEmpty || card == detail) return true;
  for (final segment in cardTitle.split(RegExp(r'[/／]'))) {
    if (_gimyTitleIdentityKey(segment) == detail) return true;
  }
  for (final segment in detailTitle.split(RegExp(r'[/／]'))) {
    if (_gimyTitleIdentityKey(segment) == card) return true;
  }
  return false;
}

/// Parse one WebView extraction of [fallback]'s gimyai detail
/// page. Identity is bound three ways: the page address must be
/// this work's /detail/{id}.html, every episode anchor must be
/// /play/{same id}-… on gimyai.tw, and the poster comes only
/// from the detail poster/og:image (never a rail card's). Lines
/// merge exactly like the native parser (gimyChapters): the most
/// complete direct line is canonical, other lines ride as
/// same-episode variants, 「…線路」 lines are variant-only — so
/// the episode count never multiplies by line count. Returns
/// null while the page is still a challenge/shell (no bound
/// episodes yet), which the caller treats as keep-waiting.
VerificationWebDetail? verificationGimyaiWebDetail(
  Map<String, dynamic> data,
  Drama fallback,
) {
  if (data['challenge'] == true) return null;
  // Saved records may carry the card path (detail/123.html)
  // instead of the bare numeric id; both bind to the same work.
  final idMatch = RegExp(
    r'^(?:detail/)?([0-9]{1,12})(?:\.html)?$',
  ).firstMatch(fallback.sourceId.trim());
  if (idMatch == null) return null;
  final id = idMatch.group(1)!;
  final pageUri = Uri.tryParse('${data['url'] ?? ''}');
  if (pageUri == null ||
      !(pageUri.host == 'gimyai.tw' || pageUri.host.endsWith('.gimyai.tw')) ||
      pageUri.path != '/detail/$id.html') {
    return null;
  }
  final playPattern = RegExp(
    r'^/play/([0-9]{1,12})-([0-9]{1,3})-([0-9]{1,5})\.html$',
  );
  // sid/nid ride in the play address itself
  // (/play/{id}-{sid}-{nid}.html): sid is the playback line,
  // nid the episode position within it. Grouping by sid —
  // not by the DOM boxes the extraction happened to find —
  // is what keeps five nid=1 film routes from reading as
  // five episodes (Chen 2026-12-24: 《沙丘3》), mirroring
  // gimyRegroupLinesBySID in the native parser.
  final rawLines =
      <
        ({
          String label,
          bool suspect,
          List<({String label, String url, String key, int sid, int nid})>
          episodes,
        })
      >[];
  for (final rawLine in (data['lines'] as List? ?? const [])) {
    if (rawLine is! Map) continue;
    final label = _gimyClean(rawLine['label']);
    final episodes =
        <({String label, String url, String key, int sid, int nid})>[];
    final seen = <String>{};
    for (final rawEpisode in (rawLine['episodes'] as List? ?? const [])) {
      if (rawEpisode is! Map) continue;
      final url = '${rawEpisode['url'] ?? ''}'.trim();
      final uri = Uri.tryParse(url);
      if (uri == null ||
          !(uri.host == 'gimyai.tw' || uri.host.endsWith('.gimyai.tw'))) {
        continue;
      }
      final match = playPattern.firstMatch(uri.path);
      if (match == null || match.group(1) != id || !seen.add(url)) continue;
      final episodeLabel = _gimyClean(rawEpisode['label']);
      episodes.add((
        label: episodeLabel,
        url: url,
        key: _gimyEpisodeKey(episodeLabel),
        sid: int.parse(match.group(2)!),
        nid: int.parse(match.group(3)!),
      ));
    }
    if (episodes.isNotEmpty) {
      rawLines.add((
        label: label.isEmpty ? '播放' : label,
        suspect: label.contains('線路') || label.contains('线路'),
        episodes: episodes,
      ));
    }
  }
  if (rawLines.isEmpty) return null;
  final lines =
      <
        ({
          String label,
          bool suspect,
          List<({String label, String url, String key, int sid, int nid})>
          episodes,
        })
      >[];
  {
    final bySid = <int, int>{};
    final suspectAll = <int, bool>{};
    for (final rawLine in rawLines) {
      for (final episode in rawLine.episodes) {
        final index = bySid.putIfAbsent(episode.sid, () {
          lines.add((
            label: rawLine.label,
            suspect: false,
            episodes: <({String label, String url, String key, int sid, int nid})>[],
          ));
          suspectAll[episode.sid] = true;
          return lines.length - 1;
        });
        if (!rawLine.suspect) suspectAll[episode.sid] = false;
        final group = lines[index];
        if (!group.episodes.any((e) => e.url == episode.url)) {
          group.episodes.add(episode);
        }
        if ((group.label.isEmpty || group.label == '播放') &&
            rawLine.label.isNotEmpty) {
          lines[index] = (
            label: rawLine.label,
            suspect: group.suspect,
            episodes: group.episodes,
          );
        }
      }
    }
    for (var i = 0; i < lines.length; i++) {
      final group = lines[i];
      final sid = group.episodes.first.sid;
      lines[i] = (
        label: group.label,
        suspect:
            (suspectAll[sid] ?? false) &&
            (group.label.contains('線路') || group.label.contains('线路')),
        episodes: group.episodes,
      );
    }
  }
  // Dart's sort is not stable; keep the site's own line order
  // as the final tiebreak, like the native parser's stable sort.
  final indexed = [for (var i = 0; i < lines.length; i++) (i, lines[i])]
    ..sort((a, b) {
      if (a.$2.suspect != b.$2.suspect) return a.$2.suspect ? 1 : -1;
      final aClear = a.$2.label.contains('清晰');
      final bClear = b.$2.label.contains('清晰');
      if (aClear != bClear) return aClear ? 1 : -1;
      final byCount = b.$2.episodes.length.compareTo(a.$2.episodes.length);
      return byCount != 0 ? byCount : a.$1.compareTo(b.$1);
    });
  final ordered = [for (final entry in indexed) entry.$2];
  final primary = ordered.first;
  // A film: every line holds a single entry at the same nid,
  // however the anchors are labelled (HD / 1080P / TC中字 /
  // 第1集). Differing nids are different episodes.
  final single =
      ordered.every((line) => line.episodes.length == 1) &&
      ordered.every(
        (line) => line.episodes.single.nid == primary.episodes.single.nid,
      ) &&
      !_gimyIsDateKey(primary.episodes.single.key);
  final entries =
      <({String label, String lineName, String url, List<String> variants})>[];
  if (single) {
    entries.add((
      label: '正片',
      lineName: primary.label,
      url: primary.episodes.single.url,
      variants: [
        for (final line in ordered.skip(1))
          if (line.episodes.single.url != primary.episodes.single.url)
            '${line.label}\t${line.episodes.single.url}',
      ],
    ));
  } else {
    final dated = primary.episodes.where((e) => _gimyIsDateKey(e.key)).length;
    final byDate = dated * 2 > primary.episodes.length;
    // Entry identity mirrors the native parser: date, explicit
    // number (with 上/下/特輯 suffix), name, or — for a
    // quality/version label, which names no episode — the
    // nid/position within its line.
    final entryList =
        <
          ({
            String label,
            String lineName,
            String url,
            List<String> variants,
            String key,
            int number,
            int nid,
          })
        >[];
    final byKey = <String, int>{};
    (String, int) entryKey(
      ({String label, String url, String key, int sid, int nid}) episode,
      int position,
    ) {
      if (_gimyIsDateKey(episode.key)) return (episode.key, 0);
      if (_gimyVersionOnlyLabel(episode.label)) {
        final number = episode.nid > 0 ? episode.nid : position + 1;
        return ('pos:$number', number);
      }
      final number = _gimyEpisodeNumber(episode.label);
      if (number > 0) return (episode.key, number);
      return (episode.key, 0);
    }

    int? findEntry(
      ({String label, String url, String key, int sid, int nid}) episode,
      int position,
    ) {
      final (key, number) = entryKey(episode, position);
      final exact = byKey[key];
      if (exact != null) return exact;
      if (_gimyVersionOnlyLabel(episode.label)) {
        for (var i = 0; i < entryList.length; i++) {
          final existing = entryList[i];
          if (episode.nid > 0 && existing.nid == episode.nid) return i;
          if (number > 0 &&
              existing.number == number &&
              !_gimyIsDateKey(existing.key)) {
            return i;
          }
        }
        if (position < entryList.length && !byDate) return position;
        return null;
      }
      if (number > 0) return byKey['pos:$number'];
      return null;
    }

    void addVariant(int index, String lineLabel, String url) {
      final target = entryList[index];
      if (url != target.url &&
          !target.variants.any((v) => v.endsWith('\t$url'))) {
        target.variants.add('$lineLabel\t$url');
      }
    }

    for (final line in ordered) {
      for (var position = 0; position < line.episodes.length; position++) {
        final episode = line.episodes[position];
        if (line.suspect && !primary.suspect) {
          final target = findEntry(episode, position);
          if (target != null) addVariant(target, line.label, episode.url);
          continue;
        }
        if (byDate &&
            !_gimyIsDateKey(episode.key) &&
            line.label != primary.label) {
          continue;
        }
        final target = findEntry(episode, position);
        if (target != null) {
          addVariant(target, line.label, episode.url);
          continue;
        }
        final (key, number) = entryKey(episode, position);
        byKey[key] = entryList.length;
        entryList.add((
          label: episode.label,
          lineName: line.label,
          url: episode.url,
          variants: <String>[],
          key: key,
          number: number,
          nid: episode.nid,
        ));
      }
    }
    if (byDate) {
      entryList.sort((a, b) {
        final aDate = _gimyIsDateKey(a.key);
        final bDate = _gimyIsDateKey(b.key);
        if (aDate != bDate) return aDate ? -1 : 1;
        return a.key.compareTo(b.key);
      });
    } else if (entryList.isNotEmpty &&
        entryList.every((e) => e.number > 0)) {
      // Union extras belong at their episode number, not
      // appended after the finale; Dart sort is not stable,
      // so tie-break on the original order.
      final decorated = [
        for (var i = 0; i < entryList.length; i++) (i, entryList[i]),
      ]..sort((a, b) {
        final byNumber = a.$2.number.compareTo(b.$2.number);
        return byNumber != 0 ? byNumber : a.$1.compareTo(b.$1);
      });
      entryList
        ..clear()
        ..addAll([for (final item in decorated) item.$2]);
    }
    entries.addAll([
      for (final entry in entryList)
        (
          label: entry.label,
          lineName: entry.lineName,
          url: entry.url,
          variants: entry.variants,
        ),
    ]);
  }
  if (entries.isEmpty) return null;
  final pageUrl = 'https://gimyai.tw/detail/$id.html';
  final episodes = <Episode>[
    for (var i = 0; i < entries.length; i++)
      Episode({
        'id': 'gimyai:$id:${i + 1}',
        'title': entries[i].label.isEmpty ? '第${i + 1}集' : entries[i].label,
        'currentEpisode': i + 1,
        'pageUrl': entries[i].url,
        'referer': pageUrl,
        'playLine': entries[i].lineName,
        'playbackVariants': entries[i].variants,
        'videoUrl': 'adult-page://${entries[i].url}',
      }, i + 1),
  ];
  var title = _gimyClean(data['title'])
      .replaceAll(
        RegExp(
          r'\s*(?:線上看|在线看)?\s*[-|—_]\s*(?:Gimy.*|gimyai.*|劇迷.*)$',
          caseSensitive: false,
        ),
        '',
      )
      .trim();
  if (title.isEmpty || title == id || title.length > 200) {
    title = fallback.title;
  }
  // Identity: the page address/episodes bind to the card id,
  // but a spliced card (one work's title/poster under another
  // work's id, Chen 《快樂老家第二季》 -> 《東張西望》粵語)
  // would still display the wrong work. A real title mismatch
  // keeps waiting/fails formally, never shows the other work.
  if (!verificationGimyaiTitleMatches(fallback.title, title)) {
    return null;
  }
  final covers = <String>[
    for (final raw in (data['covers'] as List? ?? const []))
      if (_gimyCoverUsable('${raw ?? ''}'.trim())) '${raw ?? ''}'.trim(),
  ];
  var category = '';
  for (final raw in (data['genreIds'] as List? ?? const [])) {
    final parent = _gimyTypeParent('${raw ?? ''}'.trim());
    if (parent.isNotEmpty) {
      category = parent;
      if ('${raw ?? ''}'.trim() == '34' || '${raw ?? ''}'.trim() == '38') {
        break;
      }
    }
  }
  if (category.isEmpty) category = fallback.category;
  final tags = <String>[];
  var releaseStatus = fallback.releaseStatus;
  var onlineDate = fallback.onlineDate;
  for (final rawRow in (data['meta'] as List? ?? const [])) {
    if (rawRow is! Map) continue;
    final key = _gimyClean(rawRow['key']);
    final value = _gimyClean(rawRow['value']).replaceFirst(key, '').trim();
    final names = <String>[
      for (final raw in (rawRow['names'] as List? ?? const []))
        if (_gimyClean(raw).isNotEmpty) _gimyClean(raw),
    ];
    if (key.startsWith('主演') || key.startsWith('演員') || key.startsWith('演员')) {
      // Anchored names first; a plain-text 主演 row （主演：甲、乙
      // with no actor links) is still the site cast — reading
      // only anchors left those details with no 主演陣容.
      final castNames = names.isNotEmpty
          ? names
          : value
                .replaceFirst(RegExp(r'^[：:\s]+'), '')
                .split(RegExp(r'[/／,，、;；|]'))
                .map(_gimyClean)
                .where(
                  (name) =>
                      name.isNotEmpty &&
                      name.runes.length <= 40 &&
                      !const {'未知', '內詳', '内详', '暫無', '暂无'}.contains(name),
                )
                .toList();
      if (castNames.isNotEmpty) {
        tags.add('主演：${castNames.take(12).join('/')}');
      }
    } else if (key.startsWith('類別') || key.startsWith('类别')) {
      for (final name in names) {
        if (tags.length < 8 && !tags.contains(name)) tags.add(name);
      }
      final year = RegExp(r'\b(?:19|20)[0-9]{2}\b').firstMatch(value);
      if (year != null) onlineDate = year.group(0)!;
    } else if (key.startsWith('地區') ||
        key.startsWith('地区') ||
        key.startsWith('語言') ||
        key.startsWith('语言') ||
        key.startsWith('年份')) {
      if (key.startsWith('年份')) {
        final year = RegExp(r'\b(?:19|20)[0-9]{2}\b').firstMatch(value);
        if (year != null) onlineDate = year.group(0)!;
      } else if (value.isNotEmpty && tags.length < 8 && !tags.contains(value)) {
        tags.add(value);
      }
    } else if (key.startsWith('狀態') || key.startsWith('状态')) {
      if (value.contains('完結') || value.contains('完结')) {
        releaseStatus = 'finished';
      } else if (value.isNotEmpty) {
        releaseStatus = 'ongoing';
      }
    }
  }
  final description = _gimyClean(data['description']);
  final drama = Drama(
    id: fallback.id.isNotEmpty ? fallback.id : 'gimyai:$id',
    source: 'gimyai',
    sourceId: id,
    title: title,
    description: description.isNotEmpty ? description : fallback.description,
    cover: covers.isNotEmpty ? covers.first : fallback.cover,
    coverCandidates: covers.length > 1
        ? covers.skip(1).toList()
        : fallback.coverCandidates,
    episodes: episodes.length,
    episodesVerified: episodes.length > 1,
    category: category,
    onlineDate: onlineDate,
    tags: tags.isNotEmpty ? tags : fallback.tags,
    releaseStatus: releaseStatus,
    badge: fallback.badge,
  );
  final candidates = <Drama>[];
  final seenCards = <String>{};
  final detailPattern = RegExp(r'^/detail/([0-9]{1,12})\.html$');
  for (final rawCard in (data['cards'] as List? ?? const [])) {
    if (rawCard is! Map) continue;
    final uri = Uri.tryParse('${rawCard['url'] ?? ''}'.trim());
    if (uri == null ||
        !(uri.host == 'gimyai.tw' || uri.host.endsWith('.gimyai.tw'))) {
      continue;
    }
    final match = detailPattern.firstMatch(uri.path);
    final cardTitle = _gimyClean(rawCard['title']);
    if (match == null || cardTitle.isEmpty || !seenCards.add(match.group(1)!)) {
      continue;
    }
    final cardCovers = <String>[
      for (final raw in (rawCard['covers'] as List? ?? const []))
        if (_gimyCoverUsable('${raw ?? ''}'.trim())) '${raw ?? ''}'.trim(),
    ];
    final remark = _gimyClean(rawCard['status']);
    final count = RegExp(
      r'(?:更新至|更新到|更新|全|共)\s*第?\s*([0-9]{1,4})\s*[集話话回]|([0-9]{1,4})\s*集全',
    ).firstMatch(remark);
    candidates.add(
      Drama(
        id: 'gimyai:${match.group(1)}',
        source: 'gimyai',
        sourceId: match.group(1)!,
        title: cardTitle,
        cover: cardCovers.isNotEmpty ? cardCovers.first : '',
        coverCandidates: cardCovers.length > 1
            ? cardCovers.skip(1).toList()
            : const [],
        episodes: count == null
            ? 0
            : int.parse(count.group(1) ?? count.group(2) ?? '0'),
        category: category,
        badge: remark,
      ),
    );
  }
  return VerificationWebDetail(DramaDetail(drama, episodes), candidates);
}

/// In-page extraction for the 黃果影片 detail page, mirroring
/// the native parser's shapes (provider_huangguo.go: works
/// are /series/<code> and /video/<code>, episodes are the
/// series page's /video/<code> anchors, a single work carries
/// data-hls, og/canonical bind the poster). Runs only inside
/// the WebView session the user verified in; a challenge page
/// reports `challenge: true` and Dart uncovers the WebView.
/// Readable episode anchors / data-hls prove the work page
/// rendered, so a merely embedded turnstile widget is not a
/// challenge (supjav lesson).
const verificationHuangguoDetailExtractScript = r"""
(() => {
  const clean = (t) => (t || '').trim().replace(/\s+/g, ' ');
  const text = (el) => clean(el && el.textContent);
  const metaOf = (name) => {
    const el = document.querySelector(
      'meta[property="' + name + '"], meta[name="' + name + '"]');
    return clean(el && el.getAttribute('content'));
  };
  const episodes = [];
  const seen = new Set();
  document.querySelectorAll('a[href*="/video/"]').forEach(a => {
    let path = '';
    try { path = new URL(a.href).pathname; } catch (e) { return; }
    if (!/^\/video\/[^/]+\/?$/.test(path) || seen.has(a.href)) return;
    seen.add(a.href);
    // VIP marker on the episode anchor or its card box
    // (native huangguoBlockVIP); bounded climb so a page-wide
    // VIP banner never marks every episode.
    let boxText = text(a);
    let node = a.parentElement;
    for (let depth = 0; depth < 3 && node; depth++, node = node.parentElement) {
      const t = text(node);
      if (t.length > 200) break;
      boxText = t;
    }
    episodes.push({
      label: clean(a.getAttribute('title')) || text(a),
      url: a.href,
      vip: /\bVIP\b|付費|付费|會員專享|会员专享|會員限定|会员限定/i
        .test(boxText),
    });
  });
  const hlsEl = document.querySelector('[data-hls]');
  const dataHls = hlsEl ? clean(hlsEl.getAttribute('data-hls')) : '';
  const canonicalEl = document.querySelector('link[rel="canonical"]');
  const tags = [];
  document.querySelectorAll('a[href*="/tag/"], .hg-tag').forEach(el => {
    const name = text(el);
    if (name && name.length <= 24 && !tags.includes(name)) tags.push(name);
  });
  const h1 = document.querySelector('h1');
  return JSON.stringify({
    url: location.href,
    challenge: document.title.includes('Just a moment') ||
      (!!document.querySelector('#challenge-form, .cf-turnstile') &&
        episodes.length === 0 && !dataHls),
    title: text(h1) || metaOf('og:title'),
    covers: [metaOf('og:image'), metaOf('twitter:image')].filter(Boolean),
    description: metaOf('description') || metaOf('og:description'),
    canonical: canonicalEl ? canonicalEl.href : '',
    episodes: episodes.slice(0, 2000),
    dataHls: dataHls,
    tags: tags.slice(0, 12),
  });
})()
""";

/// Parse one WebView extraction of [fallback]'s 黃果影片
/// detail page. Identity is bound by address: the page must
/// be this exact work's /series/<code> or /video/<code> on
/// huangguo.video (series and video codes are different
/// works, never equated — native parseHuangguoSortDetail),
/// and a canonical naming another work binds nothing.
/// Episodes mirror parseHuangguoVideoEpisodes: /video/<code>
/// anchors, numbered labels win (unnumbered related anchors
/// drop when numbered ones exist), VIP flags kept. A video
/// work, or a series page carrying only data-hls, is one
/// episode. Playback resolves per episode page inside the
/// verified session. Returns null while the page is still a
/// challenge/shell, which the caller treats as keep-waiting.
VerificationWebDetail? verificationHuangguoWebDetail(
  Map<String, dynamic> data,
  Drama fallback,
) {
  if (data['challenge'] == true) return null;
  final idMatch = RegExp(r'^(?:(series|video)/)?([^/\s]+)/?$')
      .firstMatch(fallback.sourceId.trim());
  if (idMatch == null) return null;
  final kind = idMatch.group(1) ?? 'series';
  final code = idMatch.group(2)!;
  bool boundPath(String path) =>
      RegExp('^/$kind/${RegExp.escape(code)}/?\$').hasMatch(path);
  final pageUri = Uri.tryParse('${data['url'] ?? ''}');
  if (pageUri == null ||
      !(pageUri.host.toLowerCase() == 'huangguo.video' ||
          pageUri.host.toLowerCase().endsWith('.huangguo.video')) ||
      !boundPath(pageUri.path)) {
    return null;
  }
  final canonical = '${data['canonical'] ?? ''}'.trim();
  if (canonical.isNotEmpty) {
    final canonicalUri = Uri.tryParse(canonical);
    if (canonicalUri == null || !boundPath(canonicalUri.path)) return null;
  }
  final pageUrl = 'https://huangguo.video/$kind/$code';
  final entries =
      <({String label, String url, String epCode, int number, bool vip})>[];
  final seen = <String>{};
  for (final raw in (data['episodes'] as List? ?? const [])) {
    if (raw is! Map) continue;
    final url = '${raw['url'] ?? ''}'.trim();
    final uri = Uri.tryParse(url);
    if (uri == null ||
        !(uri.host.toLowerCase() == 'huangguo.video' ||
            uri.host.toLowerCase().endsWith('.huangguo.video'))) {
      continue;
    }
    final match = RegExp(r'^/video/([^/]+)/?$').firstMatch(uri.path);
    if (match == null || !seen.add(match.group(1)!)) continue;
    // The series page linking itself / the work's own video
    // page is not an episode of itself.
    if (kind == 'video' && match.group(1) == code) continue;
    final label = _gimyClean(raw['label']);
    final numberMatch = RegExp(r'第\s*0*([0-9]{1,4})\s*(?:集|话|話|期)')
        .firstMatch(label);
    entries.add((
      label: label,
      url: 'https://huangguo.video/video/${match.group(1)}',
      epCode: match.group(1)!,
      number: numberMatch == null ? 0 : int.parse(numberMatch.group(1)!),
      vip: raw['vip'] == true,
    ));
  }
  var episodeEntries = entries;
  if (kind == 'series' && entries.any((e) => e.number > 0)) {
    episodeEntries = [
      for (final entry in entries)
        if (entry.number > 0) entry,
    ];
  }
  // Site order is the tiebreak; numbered episodes sort by
  // number like the native parser.
  final indexed =
      [for (var i = 0; i < episodeEntries.length; i++) (i, episodeEntries[i])]
        ..sort((a, b) {
          final byNumber = (a.$2.number > 0 ? a.$2.number : 1 << 30).compareTo(
            b.$2.number > 0 ? b.$2.number : 1 << 30,
          );
          return byNumber != 0 ? byNumber : a.$1.compareTo(b.$1);
        });
  final ordered = [for (final entry in indexed) entry.$2];
  final episodes = <Episode>[];
  if (kind == 'video' || ordered.isEmpty) {
    // Single work (native: data-hls on the page, or no
    // episode anchors at all): one episode on this page.
    // A series shell with neither anchors nor data-hls is
    // still rendering — keep waiting instead of inventing
    // a one-episode detail.
    if (kind == 'series' && '${data['dataHls'] ?? ''}'.trim().isEmpty) {
      return null;
    }
    episodes.add(
      Episode({
        'id': 'huangguo-video:$kind/$code:1',
        'title': '正片',
        'currentEpisode': 1,
        'pageUrl': pageUrl,
        'referer': pageUrl,
        'videoUrl': 'adult-page://$pageUrl',
      }, 1),
    );
  } else {
    final usedNumbers = <int>{};
    for (var i = 0; i < ordered.length; i++) {
      var number = ordered[i].number > 0 ? ordered[i].number : i + 1;
      while (!usedNumbers.add(number)) {
        number++;
      }
      episodes.add(
        Episode({
          'id': 'huangguo-video:$kind/$code:${ordered[i].epCode}',
          'title': ordered[i].label.isEmpty ? '第$number集' : ordered[i].label,
          'currentEpisode': number,
          'pageUrl': ordered[i].url,
          'referer': pageUrl,
          'vip': ordered[i].vip,
          'videoUrl': 'adult-page://${ordered[i].url}',
        }, number),
      );
    }
  }
  var title = _gimyClean(data['title'])
      .replaceAll(
        RegExp(
          r'\s*[-|—_]\s*(?:黃果影片|黄果影片|huangguo\.video).*$',
          caseSensitive: false,
        ),
        '',
      )
      .trim();
  if (title.isEmpty ||
      title == '黃果影片' ||
      title == '黄果影片' ||
      title == '短剧' ||
      title.length > 200) {
    title = fallback.title;
  }
  final covers = <String>[
    for (final raw in (data['covers'] as List? ?? const []))
      if (_gimyCoverUsable('${raw ?? ''}'.trim())) '${raw ?? ''}'.trim(),
  ];
  final description = _gimyClean(data['description']);
  final tags = <String>[
    for (final raw in (data['tags'] as List? ?? const []))
      if (_gimyClean(raw).isNotEmpty) _gimyClean(raw),
  ];
  final drama = Drama(
    id: fallback.id.isNotEmpty ? fallback.id : 'huangguo-video:$kind/$code',
    source: 'huangguo-video',
    sourceId: '$kind/$code',
    title: title,
    description: description.isNotEmpty ? description : fallback.description,
    cover: covers.isNotEmpty ? covers.first : fallback.cover,
    coverCandidates: covers.length > 1
        ? covers.skip(1).toList()
        : fallback.coverCandidates,
    episodes: episodes.length,
    episodesVerified: episodes.length > 1,
    category: fallback.category,
    onlineDate: fallback.onlineDate,
    tags: tags.isNotEmpty ? tags : fallback.tags,
    releaseStatus: fallback.releaseStatus,
    badge: fallback.badge,
  );
  return VerificationWebDetail(DramaDetail(drama, episodes), const []);
}

/// Canonical supjav work identity, mirroring supjavCanonicalID
/// in the Go core plus the Dart detailUrl bare-slug rule: every
/// evidenced shape (catalog /lang/video/slug, legacy
/// /lang/id.html, saved zh/video/slug, video.php?slug=,
/// a bare slug, or a full detail address) lands on one of
/// video/slug, video.php?slug=slug, id.html. Anything
/// else (catalog/category/search paths, foreign shapes) is not
/// a work identity and returns ''.
String verificationSupjavCanonicalId(String raw) {
  var value = raw.trim();
  final uri = Uri.tryParse(value);
  if (uri != null && (uri.scheme == 'http' || uri.scheme == 'https')) {
    value = uri.path;
    final slug = uri.queryParameters['slug']?.trim() ?? '';
    if (value.endsWith('video.php') && slug.isNotEmpty) {
      value = 'video.php?slug=$slug';
    }
  }
  value = value.replaceFirst(RegExp(r'^/+'), '');
  value = value.replaceFirst(RegExp(r'^(zh|en|ja)/'), '');
  value = value.replaceFirst(RegExp(r'/+$'), '');
  if (RegExp(
    r'^(video/[A-Za-z0-9._-]{1,180}|video\.php\?slug=[A-Za-z0-9._-]{1,180}|[A-Za-z0-9][A-Za-z0-9._-]{0,179}\.html)$',
  ).hasMatch(value)) {
    return value;
  }
  // A bare slug is the one shape detailUrl prefixes with
  // video/; catalog words never become a work.
  if (RegExp(r'^[A-Za-z0-9][A-Za-z0-9._-]{0,179}$').hasMatch(value) &&
      !const {
        'zh',
        'en',
        'ja',
        'category',
        'popular',
        'search',
        'video',
      }.contains(value.toLowerCase())) {
    return 'video/$value';
  }
  return '';
}

/// Detail-page address for opening a supjav work directly in
/// the verification WebView (continue-playing and the player's
/// verification route): '' when the record is not a supjav work
/// with a canonical identity, so those callers keep their
/// formal native path instead of resolving the site homepage.
String verificationSupjavDirectPlayUrl(Drama drama) {
  if (drama.source != 'supjav') return '';
  final canonical = verificationSupjavCanonicalId(drama.sourceId);
  if (canonical.isEmpty) return '';
  return humanVerificationConfigs['supjav']!.detailUrl(canonical);
}

/// In-page extraction for the supjav detail page. Runs only
/// inside the WebView session the user verified in; nothing
/// here bypasses the challenge — a challenge page reports
/// `challenge: true` and Dart uncovers the WebView for the
/// user. A loaded detail page that merely embeds a turnstile
/// widget is not a challenge (catalog lesson, Chen
/// 2026-12-21): readable SERVER controls prove the work page
/// rendered. DOWNLOAD-zone controls never count as servers
/// (Chen 2026-12-23 shadow buttons).
const verificationSupjavDetailExtractScript = r"""
(() => {
  const clean = (t) => (t || '').trim().replace(/\s+/g, ' ');
  const metaOf = (name) => {
    const el = document.querySelector(
      'meta[property="' + name + '"], meta[name="' + name + '"]');
    return clean(el && el.getAttribute('content'));
  };
  let serverCount = 0;
  document.querySelectorAll('.btn-server[data-link], .btnst[data-link]')
    .forEach(el => {
      let node = el;
      let download = false;
      for (let i = 0; node && i < 6; i++, node = node.parentElement) {
        const hint = ((node.className || '') + ' ' + (node.id || ''))
          .toLowerCase();
        if (/(^|[\s_-])download(s)?([\s_-]|$)/.test(hint)) {
          download = true;
          break;
        }
      }
      if (!download) serverCount++;
    });
  const h1 = document.querySelector('h1');
  return JSON.stringify({
    url: location.href,
    challenge: document.title.includes('Just a moment') ||
      (!!document.querySelector('#challenge-form, .cf-turnstile') &&
        serverCount === 0),
    ogTitle: metaOf('og:title') || metaOf('twitter:title'),
    h1Title: clean(h1 && h1.textContent),
    documentTitle: clean(document.title),
    covers: [metaOf('og:image'), metaOf('twitter:image')].filter(Boolean),
    description: metaOf('description') || metaOf('og:description'),
    serverCount: serverCount,
  });
})()
""";

/// Parse one WebView extraction of [fallback]'s supjav detail
/// page. Identity is bound by address: the page must sit on a
/// supjav detail host and its canonical identity must equal
/// the requested work's, so a catalog/home redirect or another
/// work's page never becomes this detail. Content proof is a
/// readable work title (og/h1, or the document title beside
/// SERVER controls) — the challenge page shares the detail
/// address but carries neither. Returns null while the page
/// is still a challenge/shell, which the caller treats as
/// keep-waiting (the WebView is uncovered for verification).
VerificationWebDetail? verificationSupjavWebDetail(
  Map<String, dynamic> data,
  Drama fallback,
) {
  if (data['challenge'] == true) return null;
  final expected = verificationSupjavCanonicalId(fallback.sourceId);
  if (expected.isEmpty) return null;
  final pageUrl = '${data['url'] ?? ''}'.trim();
  final pageUri = Uri.tryParse(pageUrl);
  if (pageUri == null ||
      !(pageUri.host == 'supjav.com' ||
          pageUri.host.endsWith('.supjav.com') ||
          pageUri.host == 'supremejav.com' ||
          pageUri.host.endsWith('.supremejav.com')) ||
      verificationSupjavCanonicalId(pageUrl) != expected) {
    return null;
  }
  final serverCount = data['serverCount'] is num
      ? (data['serverCount'] as num).toInt()
      : 0;
  String cleanTitle(Object? raw) => _gimyClean(
    raw,
  ).replaceAll(RegExp(r'\s*[-|]\s*(?:SupJav|supjav\.com).*$'), '').trim();
  var title = cleanTitle(data['ogTitle']);
  if (title.isEmpty) title = cleanTitle(data['h1Title']);
  if (title.isEmpty && serverCount > 0) {
    title = cleanTitle(data['documentTitle']);
  }
  if (title.isEmpty || title.contains('Just a moment') || title.length > 512) {
    return null;
  }
  final covers = <String>[
    for (final raw in (data['covers'] as List? ?? const []))
      if (_gimyCoverUsable('${raw ?? ''}'.trim())) '${raw ?? ''}'.trim(),
  ];
  final description = _gimyClean(data['description']);
  final drama = Drama(
    id: fallback.id.isNotEmpty ? fallback.id : 'supjav:$expected',
    source: 'supjav',
    sourceId: expected,
    title: title,
    description: description.isNotEmpty ? description : fallback.description,
    cover: covers.isNotEmpty ? covers.first : fallback.cover,
    coverCandidates: covers.length > 1
        ? covers.skip(1).toList()
        : fallback.coverCandidates,
    episodes: 1,
    category: fallback.category,
    onlineDate: fallback.onlineDate,
    tags: fallback.tags,
    badge: fallback.badge,
  );
  final episode = Episode({
    'id': drama.id,
    'title': '正片',
    'currentEpisode': 1,
    'pageUrl': humanVerificationConfigs['supjav']!.detailUrl(expected),
    'referer': humanVerificationConfigs['supjav']!.detailUrl(expected),
    'videoUrl':
        'adult-page://${humanVerificationConfigs['supjav']!.detailUrl(expected)}',
  }, 1);
  return VerificationWebDetail(DramaDetail(drama, [episode]), const []);
}

/// Season chips from the WebView detail page's own cards, used
/// only when the native season lookup is walled/empty. Same
/// exact-base rule as the native classifier: 第N季/部 marker (or
/// gimyai's bare trailing season digit, never for 電影/短劇/漫劇
/// sequels), exact unnumbered base counts as season 1 only when
/// numbered siblings exist, fewer than two seasons shows no
/// selector. Recommendation rails cannot invent a season.
List<DramaSeason> verificationGimyaiWebSeasons(
  Drama current,
  List<Drama> candidates,
) {
  const numerals = {
    '一': 1,
    '二': 2,
    '三': 3,
    '四': 4,
    '五': 5,
    '六': 6,
    '七': 7,
    '八': 8,
    '九': 9,
    '十': 10,
  };
  (String, int, String)? parseSeason(String title) {
    // Language/version tails ride after the season marker
    // （快樂老家第二季粵語）; strip before the anchored pattern.
    final trimmed = _gimyStripTitleSuffix(title);
    final marked = RegExp(
      r'^(.+?)\s*第\s*([0-9]+|[一二三四五六七八九十])\s*([季部])$',
    ).firstMatch(trimmed);
    if (marked != null) {
      final raw = marked.group(2)!;
      final number = int.tryParse(raw) ?? numerals[raw] ?? 0;
      if (number > 0 && marked.group(1)!.trim().runes.length >= 2) {
        return (marked.group(1)!.trim(), number, marked.group(3)!);
      }
      return null;
    }
    if (const {'電影', '短劇', '漫劇'}.contains(current.category)) return null;
    final runes = trimmed.runes.toList();
    if (runes.length < 3) return null;
    final last = String.fromCharCode(runes.last);
    final digit = int.tryParse(last);
    if (digit == null || digit < 2 || digit > 9) return null;
    final prev = String.fromCharCode(runes[runes.length - 2]);
    if (int.tryParse(prev) != null) return null;
    final base = trimmed.substring(0, trimmed.length - 1).trim();
    if (base.runes.length < 2) return null;
    return (base, digit, '季');
  }

  String normalize(String value) =>
      value.replaceAll(RegExp(r'[\s·・:：\-—_《》「」]'), '').toLowerCase();
  final currentParsed = parseSeason(current.title);
  final base = currentParsed?.$1 ?? _gimyStripTitleSuffix(current.title);
  final baseKey = normalize(base);
  if (baseKey.isEmpty) return const [];
  var unit = currentParsed?.$3 ?? '';
  final byNumber = <int, Drama>{};
  final unnumbered = <Drama>[];
  final seen = <String>{};
  for (final item in candidates) {
    if (item.source != 'gimyai' || !seen.add(item.id)) continue;
    final parsed = parseSeason(item.title);
    if (parsed != null) {
      if (normalize(parsed.$1) != baseKey) continue;
      if (unit.isEmpty) {
        unit = parsed.$3;
      } else if (parsed.$3 != unit) {
        continue;
      }
      byNumber.putIfAbsent(parsed.$2, () => item);
    } else if (normalize(_gimyStripTitleSuffix(item.title)) == baseKey) {
      unnumbered.add(item);
    }
  }
  if (!byNumber.containsKey(1) &&
      unnumbered.isNotEmpty &&
      byNumber.isNotEmpty) {
    byNumber[1] = unnumbered.first;
  }
  final currentNumber = currentParsed?.$2 ?? 0;
  if (currentNumber > 0) {
    byNumber[currentNumber] = current;
  } else if (byNumber.isNotEmpty &&
      normalize(_gimyStripTitleSuffix(current.title)) == baseKey) {
    byNumber[1] = current;
  }
  if (byNumber.length < 2) return const [];
  if (unit.isEmpty) unit = '季';
  final numbers = byNumber.keys.toList()..sort();
  return [
    for (final number in numbers)
      DramaSeason(
        drama: byNumber[number]!,
        number: number,
        label: '第$number$unit',
      ),
  ];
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
/// Core provider id for a verification card's saved path, or ''
/// when the shape is not one the native provider accepts.
/// ppnix cards save tw/{movie|tv}/{id}.html. The core wants
/// the bare work id / {movie|tv}/{id}.
String verificationCoreDetailId(String source, String sourceId) {
  final path = sourceId.trim().replaceFirst(RegExp(r'^/+'), '');
  if (source == 'ppnix') {
    final match = RegExp(r'^(?:tw/)?((?:movie|tv)/\d+)\.html$')
        .firstMatch(path);
    if (match != null) return match.group(1)!;
    if (RegExp(r'^(?:movie|tv)/\d+$').hasMatch(path)) return path;
    return '';
  }
  if (source == '5lxtv') {
    // Cards save videos/<slug>; the core detail wants the slug.
    // Slugs are not all lowercase/short: an uppercase or longer
    // slug silently produced no core id, so the detail never
    // asked the core and stayed at one episode (Chen
    // 2026-12-24). Mirrors the Go lxtvIDPattern bound.
    final match = RegExp(r'^(?:videos/)?([A-Za-z0-9][A-Za-z0-9_-]{0,159})/?$')
        .firstMatch(path);
    if (match != null) return match.group(1)!;
    return '';
  }
  return '';
}

/// Whether [episode] is a ppnix core episode whose stream
/// address is bound to this work: the inline player params
/// resolve straight to /info/m3u8/{infoid}/{param}.m3u8 on the
/// source host, and infoid must equal the card id's numeric
/// suffix (Chen 2026-12-23: 電視劇還是只有一集 — the core parsed
/// every episode, but the detail repository discarded them and
/// kept the local single episode, and Play always opened the
/// detail page, which autoplays episode 1). A bound stream
/// plays through the native resolver, which addresses the
/// selected episode directly; anything else keeps the WebView
/// detail-page resolve exactly as before.
bool verificationPpnixBoundStream(Drama drama, Episode episode) {
  if (drama.source != 'ppnix') return false;
  final coreId = verificationCoreDetailId(drama.source, drama.sourceId);
  final numeric = coreId.split('/').last;
  if (numeric.isEmpty || int.tryParse(numeric) == null) return false;
  for (final raw in [episode.raw['pageUrl'], episode.raw['videoUrl']]) {
    final uri = Uri.tryParse('${raw ?? ''}'.trim());
    if (uri == null || uri.scheme != 'https') continue;
    final host = uri.host.toLowerCase();
    if (host != 'ppnix.com' && !host.endsWith('.ppnix.com')) continue;
    final match = RegExp(
      r'^/info/m3u8/([0-9]{1,12})/[A-Za-z0-9][A-Za-z0-9._-]{0,31}\.m3u8$',
    ).firstMatch(uri.path);
    if (match != null && match.group(1) == numeric) return true;
  }
  return false;
}

/// Play-page address for a selected verification episode, or
/// '' when the episode carries none the source owns. 5lxtv
/// grouped works (Chen 2026-12-22): each episode is its own
/// `/videos/<id>` page on the source host, and playing the
/// selected episode must open that page, never episode 1's.
/// 黃果影片 likewise: each episode is its own
/// `/video/<code>` page; the series detail address would
/// resolve episode 1 for every pick.
String verificationEpisodePageUrl(String sourceId, Object? rawPageUrl) {
  final pageUrl = '${rawPageUrl ?? ''}'.trim();
  final uri = Uri.tryParse(pageUrl);
  if (uri == null || uri.scheme != 'https') return '';
  if (sourceId == '5lxtv') {
    if (!(uri.host.toLowerCase() == '5lxtv.com' ||
            uri.host.toLowerCase().endsWith('.5lxtv.com')) ||
        !RegExp(r'^/videos/[^/]+/?$').hasMatch(uri.path)) {
      return '';
    }
    return pageUrl;
  }
  if (sourceId == 'huangguo-video') {
    if (!(uri.host.toLowerCase() == 'huangguo.video' ||
            uri.host.toLowerCase().endsWith('.huangguo.video')) ||
        !RegExp(r'^/video/[^/]+/?$').hasMatch(uri.path)) {
      return '';
    }
    return pageUrl;
  }
  return '';
}

/// How long the detail page waits for the core provider
/// (ppnix/5lxtv episode adoption). The Go fetch attempt itself
/// is bounded at ~12s; the old 6s Dart timeout silently
/// discarded a core answer that was still legitimately in
/// flight and kept the local single episode (Chen 2026-12-24).
/// 14s covers the Go bound plus bridge overhead.
const verificationCoreDetailTimeout = Duration(seconds: 14);

/// Title identity for the ppnix metadata merge, normalized
/// across 簡/繁 (OpenCC via uiTraditional), case, whitespace
/// and punctuation: the card title and the core detail title
/// spell the same work differently often enough that raw
/// containment rejected bound episodes.
bool verificationTitlesMatch(String a, String b) {
  String normalize(String value) =>
      uiTraditional(value)
          .toLowerCase()
          .replaceAll(RegExp(r'[\s《〈「『》〉」』【】\[\]()（）:：·・\-—_|｜/]'), '');
  final left = normalize(a);
  final right = normalize(b);
  if (left.isEmpty || right.isEmpty) return true;
  return left.contains(right) || right.contains(left);
}

class VerificationDetailRepository extends AppRepository {
  VerificationDetailRepository(this.inner, {this.episodes = const []});
  final AppRepository inner;

  /// Episodes folded into the tapped card (5lxtv grouped work);
  /// empty for single-video cards.
  final List<VerificationEpisodeRef> episodes;

  /// Core episode count adopted by the last detail() call
  /// (0 = local detail kept). _openDetail reads it on return
  /// to upgrade the catalog card's badge to match.
  int adoptedEpisodeCount = 0;

  @override
  CatalogUpdates get catalogUpdates => inner.catalogUpdates;

  @override
  Future<DramaDetail> detail(Drama drama) async {
    final local = DramaDetail(
      drama,
      episodes.length > 1
          ? [
              for (final episode in episodes)
                Episode({
                  'id': '${drama.source}:${episode.url}',
                  'title': '第${episode.number}集',
                  'currentEpisode': episode.number,
                  'pageUrl': episode.url,
                }, episode.number),
            ]
          : [
              Episode({
                'id': drama.id,
                'title': drama.title,
                'currentEpisode': 1,
              }, 1),
            ],
    );
    // ppnix site 主演 and the episode list live on the detail
    // page the local card never saw (Chen 2026-12-21 逐站主演
    // 檢查； 2026-12-23 電視劇還是只有一集）. Ask the core
    // provider with a bounded wait and merge metadata (tags
    // incl. 主演， description, year) plus the bound subset of
    // its episodes (verificationPpnixBoundStream);
    // DetailScreen then plays
    // the selected episode through the native resolver. A
    // verification wall / timeout / unbound answer keeps the
    // local single-episode detail and its WebView play button
    // exactly as before. Counts only in the diary: which layer
    // still loses the episodes is attributable from Chen's log.
    if (drama.source == '5lxtv') {
      // H動漫共3集 card opened a 1-episode detail (Chen
      // 2026-12-23): folded refs may not reach here (series
      // card / aggregate entry), so ask the core for the
      // detail page's own episode selector and union it with
      // any folded episodes by number. The Go selector parser
      // already binds its chapters to this work's slug before
      // returning more than one, so a bound subset of >=2 is
      // adopted even when this card's own episode sits in a
      // different selector segment; playback stays the WebView
      // resolve per episode page.
      final coreId = verificationCoreDetailId(drama.source, drama.sourceId);
      if (coreId.isEmpty) {
        DiaryService.add(
          '[VerifyDetail] source=5lxtv stage=core-id-invalid '
          'episodes=${local.episodes.length}',
        );
        return local;
      }
      try {
        final core = await inner
            .detail(
              Drama(
                id: '${drama.source}:$coreId',
                source: drama.source,
                sourceId: coreId,
                title: drama.title,
                cover: drama.cover,
              ),
            )
            .timeout(verificationCoreDetailTimeout);
        // Bound subset: own-host episode pages, one per number.
        final boundByNumber = <int, Episode>{};
        for (final episode in core.episodes) {
          if (verificationEpisodePageUrl(
            '5lxtv',
            episode.raw['pageUrl'],
          ).isEmpty) {
            continue;
          }
          boundByNumber.putIfAbsent(episode.number, () => episode);
        }
        final bound = boundByNumber.values.toList();
        final selfBound = bound.any(
          (episode) => '${episode.raw['pageUrl']}'.contains('/videos/$coreId'),
        );
        DiaryService.add(
          '[VerifyDetail] source=5lxtv stage=core '
          'coreEpisodes=${core.episodes.length} bound=${bound.length} '
          'selfBound=$selfBound local=${local.episodes.length}',
        );
        if (bound.length < 2) return local;
        final byNumber = <int, Episode>{
          for (final episode in bound) episode.number: episode,
          if (episodes.length > 1)
            for (final episode in local.episodes) episode.number: episode,
        };
        final merged = byNumber.values.toList()
          ..sort((a, b) => a.number.compareTo(b.number));
        if (merged.length < 2) return local;
        adoptedEpisodeCount = merged.length;
        return DramaDetail(
          Drama(
            id: drama.id,
            source: drama.source,
            sourceId: drama.sourceId,
            title: drama.title,
            description: drama.description.isNotEmpty
                ? drama.description
                : core.drama.description,
            cover: drama.cover,
            coverCandidates: drama.coverCandidates,
            coverData: drama.coverData,
            episodes: merged.length,
            episodesVerified: true,
            category: drama.category,
            badge: '共${merged.length}集',
          ),
          merged,
        );
      } catch (error) {
        DiaryService.add(
          '[VerifyDetail] source=5lxtv stage=core-failed '
          'error=${error.runtimeType} episodes=${local.episodes.length}',
        );
        return local;
      }
    }
    if (drama.source != 'ppnix') return local;
    final coreId = verificationCoreDetailId(drama.source, drama.sourceId);
    if (coreId.isEmpty) {
      DiaryService.add(
        '[VerifyDetail] source=ppnix stage=core-id-invalid episodes=1',
      );
      return local;
    }
    try {
      final core = await inner
          .detail(
            Drama(
              id: '${drama.source}:$coreId',
              source: drama.source,
              sourceId: coreId,
              title: drama.title,
              cover: drama.cover,
            ),
          )
          .timeout(verificationCoreDetailTimeout);
      final coreDrama = core.drama;
      // Bound subset, one per number: every bound stream's
      // infoid is this work's id, so adopting the subset is
      // safe even when some core episodes are unbound — the
      // old all-or-nothing rule discarded 29 bound episodes
      // over one unbound line and kept the local single
      // episode (Chen 2026-12-24). A lone bound episode among
      // many unbound ones is not adopted (it cannot be told
      // from a stray), while a single-episode work adopts its
      // one bound stream as before.
      final boundByNumber = <int, Episode>{};
      for (final episode in core.episodes) {
        if (!verificationPpnixBoundStream(drama, episode)) continue;
        boundByNumber.putIfAbsent(episode.number, () => episode);
      }
      final boundEpisodes = boundByNumber.values.toList()
        ..sort((a, b) => a.number.compareTo(b.number));
      final adoptEpisodes =
          boundEpisodes.length >= 2 ||
          (boundEpisodes.isNotEmpty &&
              boundEpisodes.length == core.episodes.length);
      DiaryService.add(
        '[VerifyDetail] source=ppnix stage=core '
        'coreEpisodes=${core.episodes.length} '
        'bound=${boundEpisodes.length} adopted=$adoptEpisodes',
      );
      if (coreDrama.source != drama.source ||
          (!adoptEpisodes &&
              coreDrama.tags.isEmpty &&
              coreDrama.description.isEmpty)) {
        DiaryService.add(
          '[VerifyDetail] source=ppnix stage=core-rejected '
          'coreEpisodes=${core.episodes.length} '
          'bound=${boundEpisodes.length} '
          'tags=${coreDrama.tags.length} '
          'desc=${coreDrama.description.length}',
        );
        return local;
      }
      // Identity binding: never merge another work's cast.
      // Adopted episodes are already infoid-bound to this
      // work, so a title spelling difference （簡/繁， suffixes)
      // must not discard them; the normalized title check
      // still guards the metadata-only merge.
      if (!adoptEpisodes &&
          !verificationTitlesMatch(drama.title, coreDrama.title)) {
        DiaryService.add(
          '[VerifyDetail] source=ppnix stage=title-mismatch '
          'cardTitle=${drama.title.trim().length} '
          'coreTitle=${coreDrama.title.trim().length} '
          'bound=${boundEpisodes.length}',
        );
        return local;
      }
      final tags = <String>[
        ...drama.tags,
        for (final tag in coreDrama.tags)
          if (!drama.tags.contains(tag)) tag,
      ];
      final episodes = adoptEpisodes ? boundEpisodes : local.episodes;
      if (adoptEpisodes) adoptedEpisodeCount = episodes.length;
      return DramaDetail(
        Drama(
          id: drama.id,
          source: drama.source,
          sourceId: drama.sourceId,
          title: drama.title,
          description: drama.description.isNotEmpty
              ? drama.description
              : coreDrama.description,
          cover: drama.cover.isNotEmpty ? drama.cover : coreDrama.cover,
          coverCandidates: drama.coverCandidates,
          episodes: episodes.length,
          episodesVerified: episodes.length > 1,
          category: drama.category,
          onlineDate: drama.onlineDate.isNotEmpty
              ? drama.onlineDate
              : coreDrama.onlineDate,
          tags: tags,
          // Adopted count badges the detail page too; a bound
          // subset never downgrades a larger card badge.
          badge: adoptEpisodes && episodes.length > drama.episodes
              ? '共${episodes.length}集'
              : drama.badge,
        ),
        episodes,
      );
    } catch (error) {
      DiaryService.add(
        '[VerifyDetail] source=ppnix stage=core-failed '
        'error=${error.runtimeType} episodes=1',
      );
      return local;
    }
  }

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

/// Loopback HLS segment proxy for a javrate signed playlist
/// whose segments only answer with the playlist query
/// propagated (probe-proven; mpv/ffmpeg will not propagate
/// it, so opening the playlist directly is a guaranteed
/// segment 403 — Chen log 2026-12-22), and for every signed
/// playlist with a renewal session: the token dies in
/// about a minute, so direct mpv playback strands
/// mid-title, while the proxy renews it in place and mpv's
/// proxy addresses never change. Playlists are rewritten
/// to proxy addresses; every upstream fetch presents the
/// exact header set the probe proved, cookies come from
/// the authorization session's per-host jar (never another
/// host's), a 429 is waited out bounded honoring
/// Retry-After, and a segment 401/403 forces one renewal
/// and retry. Loopback only, unguessable path token,
/// public https upstreams only, closed when the player
/// returns. The upstream address rides base64url in the
/// proxy query — device-local, never logged.
class _JavrateHlsProxy {
  _JavrateHlsProxy(this._headers, {VerificationJavrateAuthSession? session})
    : _session = session;

  final Map<String, String> _headers;
  final VerificationJavrateAuthSession? _session;
  HttpServer? _server;
  String _token = '';

  /// Fallback jar when no renewal session exists: still
  /// per-host, seeded only for the playlist host — the old
  /// single merged cookie replayed CDN cookies to any
  /// upstream host the playlist named.
  final Map<String, String> _cookiesByHost = {};

  String get _base => 'http://127.0.0.1:${_server!.port}/$_token';

  String _proxyUrlFor(String absoluteUrl) =>
      '$_base/p?u=${base64Url.encode(utf8.encode(absoluteUrl))}';

  Future<String?> start(String playlistUrl) async {
    try {
      final cookie = _headers['Cookie'] ?? '';
      final host = Uri.tryParse(playlistUrl)?.host.toLowerCase() ?? '';
      if (cookie.isNotEmpty && host.isNotEmpty) {
        _cookiesByHost[host] = cookie;
      }
      _token = List.generate(
        24,
        (_) =>
            'abcdefghijklmnopqrstuvwxyz0123456789'[Random.secure().nextInt(36)],
      ).join();
      _server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      _server!.listen(_handle, onError: (_) {});
      return _proxyUrlFor(playlistUrl);
    } catch (_) {
      await close();
      return null;
    }
  }

  Future<void> close() async {
    final server = _server;
    _server = null;
    try {
      await server?.close(force: true);
    } catch (_) {}
  }

  Map<String, String> _headersFor(String host) {
    // Header shape is the one the probe proved; only the
    // cookie comes from the session's per-host jar.
    final cookie =
        _session?.cookieFor(host) ?? _cookiesByHost[host.toLowerCase()] ?? '';
    return {
      for (final e in _headers.entries)
        if (e.key.toLowerCase() != 'cookie') e.key: e.value,
      if (cookie.isNotEmpty) 'Cookie': cookie,
    };
  }

  void _absorbSetCookie(String host, Iterable<String> setCookies) {
    final session = _session;
    if (session != null) {
      session.absorbSetCookie(host, setCookies);
      return;
    }
    if (host.isEmpty || setCookies.isEmpty) return;
    final merged = verificationMergeCookieHeader(
      _cookiesByHost[host.toLowerCase()] ?? '',
      setCookies,
    );
    if (merged.isEmpty) {
      _cookiesByHost.remove(host.toLowerCase());
    } else {
      _cookiesByHost[host.toLowerCase()] = merged;
    }
  }

  Future<void> _handle(dynamic request) async {
    try {
      final uri = request.uri as Uri;
      if (!uri.path.startsWith('/$_token/')) {
        request.response.statusCode = HttpStatus.notFound;
        await request.response.close();
        return;
      }
      final upstream = utf8.decode(
        base64Url.decode(uri.queryParameters['u'] ?? ''),
      );
      final upstreamUri = Uri.tryParse(upstream);
      if (upstreamUri == null ||
          upstreamUri.scheme != 'https' ||
          !verificationIsPlausibleEmbedHost(upstreamUri.host)) {
        request.response.statusCode = HttpStatus.forbidden;
        await request.response.close();
        return;
      }
      final range = request.headers.value('range');
      // Bounded upstream attempts: 429 waits (Retry-After,
      // capped) and one forced renewal after a 401/403;
      // anything else answers mpv exactly as upstream did.
      var renewedAfterForbidden = false;
      for (var attempt = 0; ; attempt++) {
        final session = _session;
        var target = upstream;
        if (session != null) {
          await session.ensureFresh();
          target = session.authorize(upstream);
        }
        final targetUri = Uri.parse(target);
        final client = HttpClient()
          ..connectionTimeout = const Duration(seconds: 8);
        try {
          final upstreamRequest = await client
              .getUrl(targetUri)
              .timeout(const Duration(seconds: 8));
          _headersFor(targetUri.host).forEach(upstreamRequest.headers.set);
          if (range != null) upstreamRequest.headers.set('Range', range);
          final upstreamResponse = await upstreamRequest.close().timeout(
            const Duration(seconds: 15),
          );
          _absorbSetCookie(
            targetUri.host,
            upstreamResponse.headers['set-cookie'] ?? const [],
          );
          final status = upstreamResponse.statusCode;
          if (status == 429 && attempt < 2) {
            final wait = verificationRateLimitDelay(
              retryAfter: upstreamResponse.headers.value('retry-after'),
              attempt: attempt,
            );
            await upstreamResponse.listen((_) {}).cancel();
            await Future<void>.delayed(wait);
            continue;
          }
          if ((status == 401 || status == 403) &&
              session != null &&
              !renewedAfterForbidden) {
            renewedAfterForbidden = true;
            await upstreamResponse.listen((_) {}).cancel();
            if (await session.ensureFresh(force: true)) continue;
            // Renewal refused/failed: fall through and
            // answer mpv with a fresh fetch's real status
            // rather than the drained one.
            continue;
          }
          final contentType =
              upstreamResponse.headers.contentType?.mimeType ?? '';
          final isPlaylist =
              contentType.contains('mpegurl') ||
              targetUri.path.toLowerCase().endsWith('.m3u8');
          request.response.statusCode = status;
          if (isPlaylist && status >= 200 && status < 300) {
            final bytes = <int>[];
            await for (final chunk in upstreamResponse.timeout(
              const Duration(seconds: 15),
            )) {
              bytes.addAll(chunk);
              if (bytes.length > 1048576) break;
            }
            final body = latin1.decode(bytes, allowInvalid: true);
            final finalUrl = verificationProbeFinalUrl(
              target,
              upstreamResponse.redirects.map((r) => r.location.toString()),
            );
            final rewritten = body.contains('#EXTM3U')
                ? verificationJavrateRewritePlaylist(
                    body,
                    finalUrl,
                    _proxyUrlFor,
                  )
                : body;
            request.response.headers.contentType = ContentType(
              'application',
              'vnd.apple.mpegurl',
            );
            request.response.write(rewritten);
            await request.response.close();
            return;
          }
          if (contentType.isNotEmpty) {
            request.response.headers.set('Content-Type', contentType);
          }
          for (final name in const [
            'content-range',
            'accept-ranges',
            'content-length',
          ]) {
            final value = upstreamResponse.headers.value(name);
            if (value != null) request.response.headers.set(name, value);
          }
          await request.response.addStream(upstreamResponse);
          await request.response.close();
          return;
        } finally {
          client.close(force: true);
        }
      }
    } catch (_) {
      try {
        request.response.statusCode = HttpStatus.badGateway;
        await request.response.close();
      } catch (_) {}
    }
  }
}

class _HumanVerificationCatalogViewState
    extends State<HumanVerificationCatalogView> {
  // supjav chains need more queue slots than the generic cap
  // (verificationSupjavMaxEmbedLines); every other source
  // keeps the exact cap it shipped with.
  int get _embedLineCap => widget.sourceId == 'supjav'
      ? verificationSupjavMaxEmbedLines
      : maxVerificationEmbedLines;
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
  // Distinct embed-line addresses blocked this play (not on the
  // static allowlist and not authorized): the 攔截 N 條 count in
  // the failure message, deduplicated across polls/captures.
  final Set<String> _blockedEmbedUrls = {};
  int get _blockedFrameCount => _blockedEmbedUrls.length;
  bool _challengeSeen = false;
  bool _initialPlayStarted = false;
  // Detail mode (gimyai #2986): polls spent on a loaded,
  // non-challenge page that still yields no bound episodes.
  // Challenge time is the user's and never counts; the bounded
  // non-challenge wait fails formally with a retry instead of
  // spinning or falling back to the native 403 message.
  bool _detailResolveBusy = false;
  bool _detailResolved = false;
  int _detailEmptyPolls = 0;
  int _detailHijackReloads = 0;
  // Bounded catalog-entry wait: consecutive polls where the page
  // loaded without a challenge but yielded no readable works.
  // Reset by a challenge (user still verifying) or by entering.
  int _catalogEmptyPolls = 0;
  bool _catalogEntryFailed = false;
  // onCatalogEntered fires at most once per view instance, even
  // when entry passes through both _maybeEnterCatalog and a
  // following _navigateAndExtract (GetAV category auto-load).
  bool _catalogEnteredNotified = false;
  // Mirror-seed rotation (huaduys): index into config.seedUrls,
  // consecutive entry failures on the current seed, and whether
  // entry already exhausted every seed. Reset only by an
  // explicit user retry, never by the poll loop.
  int _mirrorIndex = 0;
  int _mirrorConsecutiveFailures = 0;
  // Resolution diagnostics (Chen 2026-12-20): which stage each embed
  // line died in, host only — never cookies/session/full URLs.
  String _resolveStage = 'idle';
  int _embedIndex = -1;
  // supjav SERVER line being resolved and its provider
  // redirect-chain state (see verificationSupjavProviderRedirect):
  // hops spent, when this line's load started, whether a page
  // for this line has landed, and the provider page address
  // (the Referer/Origin the stream CDN policy-checks).
  String _resolveServerName = '';
  int _lineRedirectHops = 0;
  int _lineLoadStartedAtMs = 0;
  bool _lineLanded = false;
  String _lineProviderUrl = '';
  // supjav whole-play bound (round11-B): the human-
  // verification extension is granted once per play across
  // detail and provider stages, and whether the current
  // line's provider page actually landed (a landed page
  // with no stream exhausts its SERVER's equivalent jump
  // shapes instead of retrying them).
  bool _supjavChallengeExtensionGranted = false;
  bool _lineProviderLanded = false;
  // supjav bounded resolve (Chen 2026-12-24): the card whose
  // resolve formally failed, kept so the failure state offers
  // an explicit 重試解析 instead of trapping the user into
  // backing out and re-entering (each re-entry silently
  // restarted the whole parse). Cleared when a new resolve
  // starts or one succeeds; retry is always the user's tap,
  // never automatic.
  VerificationCard? _resolveFailedCard;
  // Generation whose captured stream already opened the
  // player (supjav): a repeated guard capture for the same
  // play must never push a second player / re-enter resolve.
  int _supjavPlayerOpenedGeneration = -1;
  // Per-play identity: the generation comes from the GLOBAL
  // monotonic counter (verificationNextResolveGeneration), never a
  // per-widget field — a fresh resolve widget per play restarted
  // at gen=1 and let the previous title's late capture match the
  // next play across sources (Chen 2026-12-20 log). Timestamps
  // pin captures to after this play started and after this
  // title's detail navigation completed; detailUrl/embedHost pin
  // where a capture may legitimately come from
  // (see verificationGuardRejection).
  int _resolveGeneration = 0;
  String _resolveDetailUrl = '';
  String _resolveEmbedHost = '';
  String _resolveEmbedUrl = '';
  int _playStartedAtMs = 0;
  int _detailNavCompletedAtMs = 0;
  int _serverClickedAtMs = 0;
  // Every SERVER click stamp this play (first click, mouse retry,
  // each next button): a slow click's AJAX answer binds to the
  // click that started its request, not the latest stamp
  // (verificationEffectiveServerClickMs).
  final List<int> _serverClickTimesMs = [];
  String? _capturedStream;
  String _capturedStreamOrigin = '';
  // Identity strength of the captured stream: bound when its
  // request was started by this play's play-icon activation
  // (playAjax) or a SERVER click (serverAjax), or it carries
  // this title's slug. An unbound ambient capture on GetAV with
  // competing lines is held, never auto-played (wrong film).
  bool _capturedStreamBound = false;
  // The capture came from a SERVER click's AJAX answer: its
  // Referer must be that server's embed line, not the detail
  // page (verificationStreamReferer).
  bool _capturedStreamServerAjax = false;
  int _capturedStreamAtMs = 0;
  // SERVER AJAX response pairing (same request host + start
  // stamp named both an embed line and a stream): the embed
  // is that stream's Referer and its host is authorized by
  // the pair, whatever zones they sit in (supjav, Chen
  // 2026-12-21). Reset every play; never logged as URLs.
  final Map<String, List<String>> _serverAjaxPairEmbeds = {};
  final Map<String, String> _serverAjaxPairStream = {};
  String _capturedStreamEmbedReferer = '';
  // javrate stream the guard scanned out of a fetch-parse
  // response (the player HTML itself): held, never opened
  // ahead of the fetch result's named signedStreams. The
  // guard scan races the parse and won with a generic
  // playlist whose segments 403, while stage=signed-url
  // never ran (Chen log 2026-12-22). Fallback only when
  // the fetch itself produced nothing.
  String? _javrateHeldFetchStream;
  // Player authorization config captured from this play's
  // player page (secret + issue time + ids): builds the
  // isolated renewal session in _openPlayer. Memory only,
  // cleared every play, never logged.
  VerificationJavrateAuthConfig? _javrateAuthConfig;
  // WebView UA for the javrate stream plan: constant for
  // the WebView's life, so harvest once (kicked off at
  // play start, overlapping detail collection) instead of
  // serially in _openPlayer ahead of the probe. Empty
  // harvests are not cached; _openPlayer retries then.
  String _javrateUserAgent = '';
  Future<String>? _javrateUaInFlight;

  Future<String> _harvestJavrateUa() {
    if (_javrateUserAgent.isNotEmpty) {
      return Future.value(_javrateUserAgent);
    }
    return _javrateUaInFlight ??= () async {
      try {
        final raw = await _runJs(
          'navigator.userAgent',
          timeout: const Duration(seconds: 2),
        );
        final ua = '${raw ?? ''}'.replaceAll('"', '').trim();
        if (ua.startsWith('Mozilla/')) _javrateUserAgent = ua;
        return _javrateUserAgent;
      } catch (_) {
        return '';
      } finally {
        _javrateUaInFlight = null;
      }
    }();
  }

  // Embed lines the guard captured instantly from DOM/fetch/XHR
  // text (a SERVER click's AJAX iframe markup may never become a
  // live iframe before the poll). Strictly filtered on arrival;
  // unioned into detail collection and the resolve queue.
  final List<String> _capturedEmbedLines = [];
  // Embed hosts authorized for THIS play from its SERVER AJAX
  // answers / SERVER button data-* (rotated embed zone, Chen
  // 2026-12-20 18:44). Reset at play start, revoked at play end;
  // never carries across titles or sources.
  final VerificationEmbedAuthorization _embedAuthorization =
      VerificationEmbedAuthorization();
  final Set<String> _loggedEmbedHosts = {};
  final Set<String> _loggedBlocked = {};
  final Set<String> _loggedEmbedBlocked = {};
  // embed-authorize-rejected log dedup (host + via, once per play).
  final Set<String> _loggedAuthorizeRejected = {};
  // stream-captured log dedup: one line per stream host per resolve
  // (Jable's detail HTML carries dozens of same-host stream URLs).
  final Set<String> _loggedStreamHosts = {};
  // Rejected-capture log dedup: one line per reason/host/gen per
  // play, so a leaking previous page is visible without flooding.
  final Set<String> _loggedRejected = {};
  // Ranked bound GetAV detail-API sources for this play (best
  // first, as posted): the player probe tries them in order, so
  // one dead CDN playlist does not strand a title whose API
  // named a working alternate. Cleared every play.
  final List<String> _getavApiStreams = [];
  int _getavPosterWaits = 0;
  int _getavCapFetchWaits = 0;
  String _lastPosterDiag = '';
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
  // An unregistered source id (removed source) seeds empty and
  // build shows formal unavailable.
  late List<HumanVerificationCategory> _categories =
      humanVerificationConfigs[widget.sourceId]?.categories ?? const [];
  late String _selectedCategory = _categories.isEmpty
      ? ''
      : _categories.first.name;
  // xo panel pick on screen (Chen 2026-12-23): the eight
  // groups never chip, so a picked subcategory's listing is
  // tracked apart from the selected chip; refresh/retry/
  // search-clear reload it, and any chip tap clears it.
  HumanVerificationCategory? _xoPanelPick;
  // Latest catalog navigation requested while busy (header search /
  // chip tap during a load): queued, never silently dropped.
  ({String url, String label})? _pendingCatalogNav;
  // Catalog navigation generation: a superseded category /
  // search load must never apply its (stale) cards or
  // categories over the newer selection (huaduys category
  // loaded then vanished, Chen 2026-12-21).
  int _catalogNavGeneration = 0;
  // Catalog pagination: current listing (category/search) page 1
  // address, pages loaded so far, and the listing's own next link
  // when extraction found one.
  String _catalogBaseUrl = '';
  String _catalogCurrentUrl = '';
  String _catalogNextUrl = '';
  int _catalogPage = 1;
  bool _hasMore = false;
  bool _loadingMore = false;
  // 載入更多 failure shown at the button itself (the top status
  // row is off-screen when the user is at the grid bottom, so a
  // failure reported only there read as 沒反應， Chen 2026-12-21).
  String _loadMoreError = '';
  // Visible 載入更多 progress/result at the button (which page
  // is loading, how many cards the last press added): a press
  // that only spins, or appends off-screen, read as 沒反應
  // (Chen #2972 javrate/xo).
  String _loadMoreInfo = '';
  // Address shape that actually paged this listing last time
  // (verificationPageShapeOf); tried first on the next press.
  String _preferredPageShape = '';
  final _gridScroll = ScrollController();

  /// First page to load: the play-mode detail address only when it
  /// is on the source host; a foreign/ad address never loads.
  String get _initialLoadUrl {
    final play = widget.initialPlayUrl;
    if (play != null && verificationIsSourceUrl(widget.config, play)) {
      return verificationMirrorRewriteUrl(widget.config, _activeSeedUrl, play);
    }
    final detailDrama = widget.initialDetailDrama;
    if (detailDrama != null) {
      final detail = widget.config.detailUrl(detailDrama.sourceId);
      if (verificationIsSourceUrl(widget.config, detail)) return detail;
    }
    return _activeSeedUrl;
  }

  /// Seed address entry currently tries (primary, then mirrors).
  String get _activeSeedUrl {
    final seeds = widget.config.seedUrls;
    return seeds[_mirrorIndex.clamp(0, seeds.length - 1)];
  }

  bool get _hasMirrors => widget.config.mirrorUrls.isNotEmpty;

  /// Bounded mirror rotation on an entry failure. Returns true
  /// when the failure was handled here (reload/advance/formal
  /// failure); false for sources without mirrors, whose entry
  /// flow stays exactly as before (Jable/supjav untouched).
  Future<bool> _handleMirrorEntryFailure({
    required String reason,
    required bool deterministicLoadError,
  }) async {
    if (!_hasMirrors || _verified || _catalogEntryFailed) return false;
    _mirrorConsecutiveFailures++;
    final next = verificationMirrorNext(
      seedCount: widget.config.seedUrls.length,
      currentIndex: _mirrorIndex,
      consecutiveFailures: _mirrorConsecutiveFailures,
      deterministicLoadError: deterministicLoadError,
    );
    DiaryService.add(
      '[VerifyMirror] source=${widget.sourceId} reason=$reason '
      'seed=${Uri.tryParse(_activeSeedUrl)?.host ?? ''} '
      'failures=$_mirrorConsecutiveFailures action=${next.action.name}',
    );
    switch (next.action) {
      case VerificationMirrorAction.reloadSame:
        setState(() => _status = '已攔截廣告跳轉，正在重新載入驗證頁…');
        await _stopLoading();
        await _loadUrl(_activeSeedUrl);
      case VerificationMirrorAction.advance:
        _mirrorIndex = next.index;
        _mirrorConsecutiveFailures = 0;
        _catalogEmptyPolls = 0;
        setState(
          () => _status =
              '目前站台連線失敗，正在切換鏡像站台重新載入…'
              '（${Uri.tryParse(_activeSeedUrl)?.host ?? ''}）',
        );
        await _stopLoading();
        await _loadUrl(_activeSeedUrl);
      case VerificationMirrorAction.exhausted:
        _catalogEntryFailed = true;
        setState(
          () => _status =
              '所有鏡像站台都連線失敗（可能站方 TLS/網路異常），'
              '請檢查網路後按重試',
        );
    }
    return true;
  }

  /// Explicit user retry restarts mirror rotation from the
  /// primary seed; the poll loop itself never resets it.
  void _resetMirrorRotation() {
    _mirrorIndex = 0;
    _mirrorConsecutiveFailures = 0;
  }

  @override
  void initState() {
    super.initState();
    if (!humanVerificationConfigs.containsKey(widget.sourceId)) {
      // Removed/unknown source: formal unavailable in build,
      // no WebView, timers or controller hooks ever start.
      _status = '目前版本不包含此片源';
      return;
    }
    _gridScroll.addListener(() {
      if (!_gridScroll.hasClients || _loadingMore || _busy || !_hasMore) {
        return;
      }
      // Prefetch well before the bottom so scrolling never
      // waits on the button (xo: 往下拉很多沒反應， Chen
      // #2972); Jable/supjav keep their verified distance.
      final prefetch = const {'jable', 'supjav'}.contains(widget.sourceId)
          ? 600
          : 1400;
      if (_gridScroll.position.extentAfter < prefetch) {
        unawaited(_loadMore());
      }
    });
    // Search comes from the 瀏覽 page's own header search (Chen
    // 2026-12-20: no second search field inside the catalog).
    // Clearing it returns to the selected category listing.
    widget.controller?._search = (query) {
      if (query.trim().isEmpty) {
        unawaited(
          _navigateAndExtract(_selectedListingUrl(), '載入$_selectedCategory…'),
        );
        return;
      }
      unawaited(_navigateAndExtract(widget.config.searchUrl(query), '搜尋中…'));
    };
    widget.controller?._refresh = () {
      unawaited(_navigateAndExtract(_selectedListingUrl(), '重新載入目錄…'));
    };
    if (widget.sourceId == 'xo') {
      // Seed fallback: the last successful harvest (this
      // session) fills chips + panel immediately; before any
      // harvest the screenshot seed subcategories fill the
      // panel (provisional name-search addresses), and a fresh
      // harvest replaces them by name with the site's slugs.
      _filterGroups =
          widget.debugInitialFilterGroups ??
          (_xoFilterGroupsCache.isNotEmpty
              ? _xoFilterGroupsCache
              : verificationXoSeedPanelGroups());
      if (_filterGroups.isNotEmpty) {
        _categories = verificationXoCategories(_filterGroups);
        _selectedCategory = verificationResolveCategory(
          _categories,
          _selectedCategory,
        ).name;
      }
    } else if (widget.debugInitialFilterGroups != null) {
      _filterGroups = widget.debugInitialFilterGroups!;
    }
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
        // iOS supjav/javrate/xo: WKWebView's native identity
        // (null), never the Windows-Chrome string the Chromium
        // engines present coherently — see
        // verificationWebViewUserAgent. Jable and all other
        // sources/platforms keep the exact previous UA.
        ..setUserAgent(
          verificationWebViewUserAgent(
            sourceId: widget.sourceId,
            isIOS: Platform.isIOS,
          ),
        )
        ..setNavigationDelegate(
          NavigationDelegate(
            onNavigationRequest: (request) {
              // Strict allowlist at all times, including during stream
              // resolution: ad redirects must never load or render.
              // Top level may load only the source host, the
              // challenge host, a known embed host, or an embed host
              // authorized for this play.
              if (verificationNavigationAllowed(
                    widget.config,
                    request.url,
                    authorizedEmbedHosts: _embedAuthorization.hosts,
                    // WKWebView consults this delegate for
                    // subframes; Turnstile's about:srcdoc widget
                    // document must load or the human
                    // verification can never complete on iOS
                    // (supjav/javrate/xo, Chen 2026-12-23).
                    // Subframe only, reported sources only —
                    // Jable's answers are unchanged.
                    allowChallengeSubframeDocuments:
                        Platform.isIOS &&
                        !request.isMainFrame &&
                        verificationIosChallengeSources.contains(
                          widget.sourceId,
                        ),
                  ) ||
                  // Same-zone redirect of the line being resolved:
                  // authorize the landing host, keep resolving.
                  (_resolving && _authorizeEmbedRedirect(request.url))) {
                return NavigationDecision.navigate;
              }
              // Prevented before loading: the embed page stays alive
              // and resolution continues; count + log the attempt.
              _hijackCount++;
              _logResolve(
                'guard-block hijack-blocked stage=$_resolveStage '
                'embed=$_embedIndex '
                'server=${_resolveServerName.isEmpty ? '-' : _resolveServerName} '
                'host=${Uri.tryParse(request.url)?.host ?? ''} '
                'class=blocked-redirect reason=not-allowlisted',
              );
              return NavigationDecision.prevent;
            },
            onWebResourceError: (error) {
              // Main-frame load/TLS failure on a mirror source
              // (huaduys www ERR_SSL_PROTOCOL_ERROR, Chen
              // #2985): deterministic for this seed, rotate to
              // the next mirror instead of reloading it forever.
              // Certificate errors are never ignored; the seed
              // is skipped. Subresource errors never rotate.
              if (error.isForMainFrame != true || _verified) return;
              DiaryService.add(
                '[VerifyMirror] source=${widget.sourceId} '
                'web-error code=${error.errorCode} '
                'host=${Uri.tryParse(error.url ?? '')?.host ?? ''}',
              );
              unawaited(
                _handleMirrorEntryFailure(
                  reason: 'web-resource-error-${error.errorCode}',
                  deterministicLoadError: true,
                ),
              );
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
      await controller.setUserAgent(humanVerificationUserAgent);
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
        if (verificationNavigationAllowed(
              widget.config,
              url,
              authorizedEmbedHosts: _embedAuthorization.hosts,
            ) ||
            _authorizeEmbedRedirect(url)) {
          return;
        }
        _hijackCount++;
        _logResolve(
          'guard-block hijack-url stage=$_resolveStage embed=$_embedIndex '
          'server=${_resolveServerName.isEmpty ? '-' : _resolveServerName} '
          'host=${Uri.tryParse(url)?.host ?? ''} '
          'class=blocked-redirect reason=not-allowlisted',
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
    _resolving = false;
    _resolveGeneration = -1;
    _embedAuthorization.revoke();
    _capturedStream = null;
    _capturedStreamBound = false;
    _capturedStreamServerAjax = false;

    _capturedEmbedLines.clear();
    _loadTimer?.cancel();
    _verifyPoll?.cancel();
    _pointerFocus.dispose();
    unawaited(_winUrlSub?.cancel() ?? Future<void>.value());
    unawaited(_winMessageSub?.cancel() ?? Future<void>.value());
    _gridScroll.dispose();
    _filterRevision.dispose();
    unawaited(_winController?.dispose() ?? Future<void>.value());
    super.dispose();
  }

  Future<Object?> _runJs(String script, {Duration? timeout}) async {
    final run = () async {
      if (Platform.isWindows) {
        return _winController?.executeScript(script);
      }
      return _controller?.runJavaScriptReturningResult(script);
    }();
    // A JS evaluation that never answers (page mid-navigation,
    // wedged renderer) must not wedge resolve forever: supjav
    // passes a deadline on every resolve-path evaluation and the
    // stage fails over to the next SERVER. Callers without a
    // timeout keep the previous behavior exactly.
    if (timeout == null) return run;
    return run.timeout(timeout);
  }

  /// Deadline for one resolve-path JS evaluation, supjav only;
  /// other sources keep their exact previous flow.
  Duration? get _supjavJsTimeout =>
      widget.sourceId == 'supjav' ? const Duration(seconds: 3) : null;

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

  Future<void> _loadUrl(
    String url, {
    Duration? timeout,
    String referer = '',
  }) async {
    final load = () async {
      if (Platform.isWindows) {
        await _winController?.loadUrl(url);
      } else {
        // The site's player iframe sends the detail page as
        // Referer; a programmatic top-level load sends none and
        // the embed zone may refuse it. Windows' plugin exposes
        // no header API, so it keeps the plain load.
        await _controller?.loadRequest(
          Uri.parse(url),
          headers: referer.isEmpty ? const {} : {'Referer': referer},
        );
      }
    }();
    if (timeout == null) {
      await load;
    } else {
      // Catalog navigation must never wedge 載入更多/切分類
      // forever on a platform load that never answers; the
      // extraction poll that follows is the real judge.
      await load.timeout(timeout, onTimeout: () {});
    }
  }

  Future<void> _injectGuard() async {
    try {
      await _runJs(
        verificationGuardScript(widget.config),
        timeout: _supjavJsTimeout,
      );
      await _runJs(
        'window.__dtvResolveId = window.__dtvResolveId || '
        '$_resolveGeneration',
        timeout: _supjavJsTimeout,
      );
      // A fresh page's guard starts with no authorized hosts;
      // re-push this play's set so the embed page is not fought.
      await _runJs(
        verificationAuthorizedEmbedHostsScript(_embedAuthorization.hosts),
        timeout: _supjavJsTimeout,
      );
    } catch (_) {}
  }

  Future<void> _stopLoading() async {
    try {
      final stop = () async {
        if (Platform.isWindows) {
          await _winController?.stop();
        } else {
          await _controller?.runJavaScript('window.stop()');
        }
      }();
      final timeout = _supjavJsTimeout;
      if (timeout == null) {
        await stop;
      } else {
        await stop.timeout(timeout, onTimeout: () {});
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

  Future<Map<String, dynamic>?> _extract(
    String script, {
    Duration timeout = const Duration(seconds: 6),
  }) async {
    try {
      // A JS evaluation that never answers (page mid-navigation
      // on some WebViews) must read as a missed poll, not wedge
      // catalog/load-more/resolve state forever (xo 載入更多
      // 卡住, Chen 2026-12-22). supjav stage polls pass their
      // remaining line budget so one poll cannot overrun it.
      return _decode(await _runJs(script, timeout: timeout));
    } catch (_) {
      return null;
    }
  }

  void _logResolve(String message) =>
      DiaryService.add('[VerifyResolve] $message');

  /// Milliseconds since this play started, for stage timing
  /// logs (javrate ~20s parse: which stage owns the time).
  int get _resolveElapsedMs => _playStartedAtMs == 0
      ? -1
      : DateTime.now().millisecondsSinceEpoch - _playStartedAtMs;

  /// supjav whole-play deadline, consulted inside every
  /// stage loop (detail collection, navigate, same-origin)
  /// so no stage can stretch past the total budget plus
  /// the one granted verification extension. Other sources
  /// keep their exact flow.
  bool get _supjavPlayDeadlineExceeded =>
      widget.sourceId == 'supjav' &&
      _playStartedAtMs > 0 &&
      verificationSupjavPlayDeadlineExceeded(
        elapsedMs: _resolveElapsedMs,
        challengeExtensionGranted: _supjavChallengeExtensionGranted,
      );

  /// Log a blocked embed line's host (once per address per play)
  /// and count it toward the 攔截 N 條 failure message. Host only,
  /// never the full URL. This is the line that names a rotated
  /// embed host when authorization could not vouch for it.
  void _logEmbedBlocked(
    String url, {
    String reason = 'not-allowlisted',
    bool count = true,
  }) {
    final host = Uri.tryParse(url)?.host.toLowerCase() ?? '';
    if (host.isEmpty) return;
    // A same-site/challenge iframe is not a blocked playback line.
    if (_hostIsOrUnder(host, verificationSourceHost(widget.config)) ||
        host == 'challenges.cloudflare.com') {
      return;
    }
    if (count) _blockedEmbedUrls.add(url);
    if (_loggedEmbedBlocked.add('$host:$reason')) {
      _logResolve(
        'embed-blocked host=$host reason=$reason '
        'stage=$_resolveStage embed=$_embedIndex gen=$_resolveGeneration',
      );
    }
  }

  /// Authorize embed hosts named by [urls]/[hosts] for this play
  /// and log each newly authorized host; returns them. Ad hosts
  /// named the same way are logged blocked and never authorized.
  List<String> _authorizeEmbedHosts({
    Iterable<String> urls = const [],
    Iterable<String> hosts = const [],
    required String via,
    required int generation,
    String detailUrl = '',
    int serverClickedAtMs = 0,
    int requestStartedAtMs = 0,
    String requestHost = '',
    String parentHost = '',
    bool countBlockedAd = true,
    bool responseNamedStream = false,
  }) {
    for (final url in urls) {
      if (verificationIsAdUrl(url)) {
        _logEmbedBlocked(url, reason: 'ad-host', count: countBlockedAd);
      }
    }
    for (final host in hosts) {
      if (verificationIsAdHost(host)) {
        _logEmbedBlocked('https://$host/', reason: 'ad-host');
      }
    }
    final newly = [
      ..._embedAuthorization.authorizeUrls(
        widget.config,
        urls,
        via: via,
        generation: generation,
        detailUrl: detailUrl,
        serverClickedAtMs: serverClickedAtMs,
        requestStartedAtMs: requestStartedAtMs,
        requestHost: requestHost,
        parentHost: parentHost,
        responseNamedStream: responseNamedStream,
      ),
      ..._embedAuthorization.authorizeHosts(
        widget.config,
        hosts,
        via: via,
        generation: generation,
        detailUrl: detailUrl,
        serverClickedAtMs: serverClickedAtMs,
        requestStartedAtMs: requestStartedAtMs,
        requestHost: requestHost,
        parentHost: parentHost,
      ),
    ];
    // A named host authorization could not vouch for (binding
    // mismatch, implausible host): log the blocked host — host
    // only, never the URL — so the next device log names exactly
    // which host stayed off the allowlist and via which path it
    // was offered (Chen 2026-12-20 #2960: 攔截 7 條 with no
    // embed-authorized line and no way to tell why). Known ad
    // hosts already logged embed-blocked above; source/known
    // embed hosts need no authorization and are not noise here.
    final candidateHosts = <String>{
      for (final url in urls) Uri.tryParse(url)?.host.toLowerCase() ?? '',
      for (final host in hosts) host.trim().toLowerCase(),
    }..remove('');
    for (final host in candidateHosts) {
      if (_embedAuthorization.isAuthorized(host) ||
          verificationIsAdHost(host) ||
          _hostIsOrUnder(host, verificationSourceHost(widget.config)) ||
          verificationIsKnownEmbedHost(widget.config, host) ||
          host == 'challenges.cloudflare.com') {
        continue;
      }
      if (_loggedAuthorizeRejected.add('$host:$via')) {
        _logResolve(
          'embed-authorize-rejected host=$host via=$via '
          'reqHost=${requestHost.trim().toLowerCase()} '
          'gen=$_resolveGeneration',
        );
      }
    }
    for (final host in newly) {
      // A frame polled before this authorization landed may have
      // been counted blocked; it is a line now, not a block.
      // Subdomains of the authorized host count the same way.
      _blockedEmbedUrls.removeWhere((url) {
        final blockedHost = Uri.tryParse(url)?.host.toLowerCase() ?? '';
        return _hostIsOrUnder(blockedHost, host);
      });
      _logResolve(
        'embed-authorized host=$host via=$via gen=$_resolveGeneration',
      );
    }
    if (newly.isNotEmpty) {
      unawaited(
        _runJs(
          verificationAuthorizedEmbedHostsScript(_embedAuthorization.hosts),
        ).catchError((_) => null),
      );
    }
    return newly;
  }

  /// Hosts whose pages may legitimately report this play's
  /// stream/embed lines: authorized for this play plus the
  /// registry's known embed-zone hosts.
  Set<String> get _embedLineHosts => {
    ..._embedAuthorization.hosts,
    for (final host in widget.config.hosts)
      if (verificationIsKnownEmbedHost(widget.config, host)) host.toLowerCase(),
  };

  /// A line redirecting inside its own embed zone (sibling
  /// subdomain) authorizes the landing host for this play and
  /// keeps resolving; a redirect off-zone stays a hijack and
  /// that line fails over to the next server. Returns true when
  /// [url] may proceed. supjav only — Jable has no embed zone.
  bool _authorizeEmbedRedirect(
    String url, {
    String parentHost = '',
    bool viaFetch = false,
  }) {
    if (widget.sourceId != 'supjav' && widget.sourceId != 'javrate') {
      return false;
    }
    final host = Uri.tryParse(url)?.host.toLowerCase() ?? '';
    if (host.isEmpty || verificationIsAdHost(host)) return false;
    if (_embedAuthorization.isAuthorized(host) ||
        verificationIsKnownEmbedHost(widget.config, host)) {
      return true;
    }
    final parent = parentHost.isNotEmpty
        ? parentHost.toLowerCase()
        : _resolveEmbedHost.toLowerCase();
    if (parent.isEmpty) return false;
    if (verificationSameEmbedZone(host, parent)) {
      _authorizeEmbedHosts(
        urls: [url],
        via: 'embed-redirect',
        generation: _resolveGeneration,
        detailUrl: _resolveDetailUrl,
        parentHost: parent,
      );
      return _embedAuthorization.isAuthorized(host);
    }
    if (widget.sourceId == 'javrate') {
      // v2-player sibling/provider hop: chain provenance is
      // the this-play authorized player parent (see
      // verificationJavrateRedirectOk); ad hosts never qualify
      // and the landing page becomes the stream Referer.
      if (!verificationJavrateRedirectOk(
        sourceId: widget.sourceId,
        stage: _resolveStage,
        parentAuthorized:
            _embedAuthorization.isAuthorized(parent) ||
            // Player line on the source host itself is never
            // dynamically authorized (source hosts need none),
            // but it is still this title's collected line.
            (parent == _resolveEmbedHost.toLowerCase() &&
                verificationJavrateIsPlayerLine(_resolveEmbedUrl)),
        candidateHost: host,
        hopsUsed: _lineRedirectHops,
        viaFetch: viaFetch,
      )) {
        return false;
      }
      _authorizeEmbedHosts(
        urls: [url],
        // server-redirect is the cross-zone chain-provenance
        // via; embed-redirect is zone-locked in authorizeUrls.
        via: 'server-redirect',
        generation: _resolveGeneration,
        detailUrl: _resolveDetailUrl,
        parentHost: parent,
      );
      if (!_embedAuthorization.isAuthorized(host)) return false;
      _lineRedirectHops++;
      _lineProviderUrl = url;
      _logResolve(
        'javrate-chain stage=iframe result=redirect-authorized '
        'hop=$_lineRedirectHops host=$host parentHost=$parent',
      );
      return true;
    }
    // Cross-zone provider hop: this SERVER line's supremejav
    // address redirects to the provider embed. Chain provenance
    // (parent is the known/authorized line host, hop inside the
    // line-load window, bounded hops) is the evidence; a landed
    // page's later off-zone navigation stays a hijack.
    final parentKnownOrAuthorized =
        _embedAuthorization.isAuthorized(parent) ||
        verificationIsKnownEmbedHost(widget.config, parent);
    if (!verificationSupjavProviderRedirect(
      sourceId: widget.sourceId,
      stage: _resolveStage,
      parentKnownOrAuthorized: parentKnownOrAuthorized,
      candidateHost: host,
      hopsUsed: _lineRedirectHops,
      elapsedSinceLineLoadMs: _lineLoadStartedAtMs == 0
          ? -1
          : DateTime.now().millisecondsSinceEpoch - _lineLoadStartedAtMs,
      landed: _lineLanded,
      viaFetch: viaFetch,
    )) {
      return false;
    }
    _authorizeEmbedHosts(
      urls: [url],
      via: 'server-redirect',
      generation: _resolveGeneration,
      detailUrl: _resolveDetailUrl,
      parentHost: parent,
    );
    if (!_embedAuthorization.isAuthorized(host)) return false;
    _lineRedirectHops++;
    _lineProviderUrl = url;
    _logResolve(
      'embed-redirect-authorized server='
      '${_resolveServerName.isEmpty ? '-' : _resolveServerName} '
      'stage=$_resolveStage embed=$_embedIndex hop=$_lineRedirectHops '
      'host=$host slug=${verificationDetailSlug(_resolveDetailUrl)} '
      'gen=$_resolveGeneration',
    );
    return true;
  }

  /// Guard-script reports: a stream captured the instant it appeared
  /// (before any ad redirect could destroy the page), or a blocked
  /// ad script/iframe/redirect host for the debug log. Every
  /// stream/embed report is identity-checked
  /// (verificationGuardRejection); rejections are logged with the
  /// reason and capture time delta (host only, never a full URL or
  /// cookie) so a leaking previous title is visible in the log
  /// instead of silently playing (Chen 2026-12-20).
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
    final origin = '${value['origin'] ?? 'dom'}';
    final url = '${value['url'] ?? ''}';
    final messageGeneration = (value['rid'] as num?)?.toInt() ?? 0;
    final capturedAtMs = (value['ts'] as num?)?.toInt() ?? 0;
    final requestStartedAtMs = (value['reqAt'] as num?)?.toInt() ?? 0;
    final serverAjax = value['serverAjax'] == true;
    // Bind to the click that started this request, not the
    // latest stamp: a retry/next-button click after a slow
    // SERVER AJAX started must not reject its answer.
    final effectiveServerClickMs = verificationEffectiveServerClickMs(
      _serverClickTimesMs,
      requestStartedAtMs,
    );
    final rejection = !_resolving
        ? 'not-resolving'
        : verificationGuardRejection(
            kind: kind,
            origin: origin,
            sourceId: widget.sourceId,
            pageHost: '${value['host'] ?? ''}',
            pagePath: '${value['page'] ?? ''}',
            stage: _resolveStage,
            detailUrl: _resolveDetailUrl,
            embedHost: _resolveEmbedHost,
            messageGeneration: messageGeneration,
            resolveGeneration: _resolveGeneration,
            streamUrl: url,
            requestHost: '${value['reqHost'] ?? ''}',
            capturedAtMs: capturedAtMs,
            playStartedAtMs: _playStartedAtMs,
            detailNavCompletedAtMs: _detailNavCompletedAtMs,
            requestStartedAtMs: requestStartedAtMs,
            serverAjax: serverAjax,
            serverClickedAtMs: effectiveServerClickMs,
            // javrate too: a stream reported by this play's
            // authorized v2-player frame during detail
            // collection was rejected wrong-slug because only
            // supjav passed its authorized embed hosts.
            embedHosts:
                widget.sourceId == 'supjav' || widget.sourceId == 'javrate'
                ? _embedLineHosts
                : const {},
            sourceHost: verificationSourceHost(widget.config),
          );
    final deltaMs = capturedAtMs - _playStartedAtMs;
    final navDeltaMs = _detailNavCompletedAtMs == 0
        ? -1
        : capturedAtMs - _detailNavCompletedAtMs;
    void logRejected(String reason) {
      final host = Uri.tryParse(url)?.host ?? '';
      // Identity rejections carry the offending 番號 tokens so a
      // CDN-token false kill is visible as such in Chen's log.
      final identity = reason == 'wrong-slug'
          ? verificationLineIdentityReason(
              sourceId: widget.sourceId,
              url: url,
              detailUrl: _resolveDetailUrl,
            )
          : null;
      if (_loggedRejected.add('$kind:$reason:$host:$messageGeneration')) {
        if (widget.sourceId == 'javrate' && kind == 'stream') {
          _logResolve(
            'javrate-chain stage=binding result=rejected '
            'reason=$reason origin=$origin host=$host '
            'pageHost=${(value as Map)['host'] ?? ''}',
          );
        }
        _logResolve(
          '$kind-rejected reason=$reason stage=$_resolveStage '
          'embed=$_embedIndex origin=$origin host=$host '
          'gen=$messageGeneration currentGen=$_resolveGeneration '
          'deltaMs=$deltaMs navDeltaMs=$navDeltaMs'
          '${identity == null ? '' : ' $identity'}',
        );
      }
    }

    // GetAV detail-API diagnostic (guard fetch outcome): status /
    // found count / result only, never a stream address. Logged
    // even when not resolving — that timing is itself the
    // discriminator for a fetch consumed too early.
    if (kind == 'getav-api') {
      _logResolve(
        'getav-api attempt=${value['attempt'] ?? 0} '
        'status=${value['status'] ?? 0} found=${value['found'] ?? 0} '
        'posted=${value['posted'] ?? 0} type=${value['type'] ?? '-'} '
        'result=${value['result'] ?? '-'} '
        'error=${value['error'] ?? '-'} '
        'resolving=$_resolving stage=$_resolveStage '
        'gen=$messageGeneration currentGen=$_resolveGeneration',
      );
      return;
    }

    if (kind == 'stream') {
      final requestHost = '${value['reqHost'] ?? ''}'.toLowerCase();
      if (_resolving &&
          widget.sourceId != 'jable' &&
          verificationIsAdHost(requestHost)) {
        // Ad provenance: a stream named by an ad-network
        // request is advertising however bound its timing
        // looks (javrate first play, Chen 2026-12-21 log).
        _logEmbedBlocked(url, reason: 'ad-request-host');
      } else if (_resolving &&
          (widget.sourceId == 'getav' || widget.sourceId == 'javrate') &&
          verificationIsAdStreamUrl(url)) {
        // Pre-roll/promo playlist captured ambiently: never the
        // feature, however bound its provenance looks.
        _logEmbedBlocked(url, reason: 'ad-stream');
      } else if (_resolving && verificationIsAdUrl(url)) {
        // An ad host's stream never plays, however it was captured
        // (including inside a SERVER AJAX answer).
        _logEmbedBlocked(url, reason: 'ad-host');
      } else if (rejection != null) {
        logRejected(rejection);
      } else if (verificationHandlerStreamAccepted(
        sourceId: widget.sourceId,
        origin: origin,
        url: url,
      )) {
        if (origin == 'getav-api' && !_getavApiStreams.contains(url)) {
          _getavApiStreams.add(url);
        }
        // Identity strength: bound when this play's activation
        // (SERVER click / play-icon click) started the request,
        // the reporting page is this play's embed line, or the
        // stream carries this title's slug. Ambient detail-page
        // autoplay/preview captures are unbound.
        final slug = verificationDetailSlug(_resolveDetailUrl);
        // Pair this stream with embed lines the same SERVER
        // response named (and authorize pending embeds by
        // the pair), so its Referer is that embed line.
        var pairReferer = '';
        if (serverAjax && requestStartedAtMs > 0) {
          final key = '$requestHost|$requestStartedAtMs';
          _serverAjaxPairStream[key] = url;
          final embeds = _serverAjaxPairEmbeds[key] ?? const <String>[];
          if (embeds.isNotEmpty) {
            pairReferer = embeds.first;
            _authorizeEmbedHosts(
              urls: embeds,
              via: 'server-ajax',
              generation: messageGeneration,
              detailUrl: _resolveDetailUrl,
              serverClickedAtMs: effectiveServerClickMs,
              requestStartedAtMs: requestStartedAtMs,
              requestHost: requestHost,
              responseNamedStream: true,
            );
            for (final embed in embeds) {
              if (verificationIsEmbedLine(
                    widget.config,
                    embed,
                    authorizedEmbedHosts: _embedAuthorization.hosts,
                  ) &&
                  !_capturedEmbedLines.contains(embed) &&
                  _capturedEmbedLines.length < _embedLineCap) {
                _capturedEmbedLines.add(embed);
              }
            }
          }
        }
        final bound =
            origin == 'getav-api' ||
            ((serverAjax || value['playAjax'] == true) &&
                !verificationIsAdHost(requestHost) &&
                !verificationIsAdUrl(url)) ||
            (_resolveEmbedHost.isNotEmpty &&
                '${value['host'] ?? ''}'.toLowerCase() ==
                    _resolveEmbedHost.toLowerCase()) ||
            _embedAuthorization.isAuthorized('${value['host'] ?? ''}') ||
            (slug.isNotEmpty &&
                Uri.decodeFull(url).toLowerCase().contains(slug));
        // javrate fetch-parse race (Chen log 2026-12-22):
        // the guard scans the player-HTML fetch response and
        // reports a generic playlist bound=true before the
        // parse result lands; opening it short-circuited
        // stage=signed-url entirely and its segments 403'd
        // under every header shape. Hold fetch-stage scans;
        // the named signedStreams from the same response
        // judge first, this is fallback only.
        final heldFetchScan =
            widget.sourceId == 'javrate' && _resolveStage == 'fetch';
        if (heldFetchScan) {
          if (_javrateHeldFetchStream == null ||
              verificationStreamScore(url) >
                  verificationStreamScore(_javrateHeldFetchStream!)) {
            _javrateHeldFetchStream = url;
          }
        }
        // Bound beats unbound however it ranks; within the same
        // strength best-ranked wins, not first: a preview mp4
        // captured early must yield to the real m3u8 later, and
        // an ambient capture must never displace a bound one
        // (GetAV wrong film, Chen 2026-12-21).
        if (!heldFetchScan &&
            (_capturedStream == null ||
                (bound && !_capturedStreamBound) ||
                (bound == _capturedStreamBound &&
                    verificationStreamScore(url) >
                        verificationStreamScore(_capturedStream!)))) {
          _capturedStream = url;
          _capturedStreamOrigin = origin;
          _capturedStreamAtMs = capturedAtMs;
          _capturedStreamBound = bound;
          _capturedStreamServerAjax = serverAjax;
          _capturedStreamEmbedReferer = pairReferer;
        } else if (_capturedStream == url && pairReferer.isNotEmpty) {
          _capturedStreamEmbedReferer = pairReferer;
        }
        // One log line per stream host per resolve: Jable detail
        // pages carry dozens of same-host stream URLs and flooded
        // the log (49 lines, 45 from one host, Chen 2026-12-20).
        final host = Uri.tryParse(url)?.host ?? '';
        if (_loggedStreamHosts.add(host)) {
          if (widget.sourceId == 'javrate') {
            _logResolve(
              'javrate-chain stage=binding '
              'result=${heldFetchScan
                  ? 'held-fetch'
                  : bound
                  ? 'bound'
                  : 'unbound'} '
              'origin=$origin host=$host '
              'pageHost=${value['host'] ?? ''} '
              'reqHost=${value['reqHost'] ?? ''}',
            );
          }
          _logResolve(
            'stream-captured stage=$_resolveStage embed=$_embedIndex '
            'origin=$origin host=$host '
            'reqHost=${value['reqHost'] ?? ''} bound=$bound '
            'gen=$_resolveGeneration '
            'deltaMs=$deltaMs navDeltaMs=$navDeltaMs',
          );
        }
      } else if (_resolving) {
        // A stream-shaped report the handler gate refused must
        // never vanish silently again (the .txt drop): host and
        // shape only.
        final host = Uri.tryParse(url)?.host ?? '';
        if (_loggedRejected.add('stream:shape:$host:$messageGeneration')) {
          _logResolve(
            'stream-rejected reason=shape stage=$_resolveStage '
            'origin=$origin host=$host '
            'ext=${Uri.tryParse(url)?.path.split('.').lastOrNull ?? ''} '
            'gen=$messageGeneration currentGen=$_resolveGeneration',
          );
        }
      }
    } else if (kind == 'embed') {
      // Identity first (gen/slug/time): a stale or wrong-title
      // report authorizes and captures nothing. Then, an embed
      // named by THIS click's SERVER AJAX answer authorizes its
      // host for this play (rotated embed zone); ambient DOM
      // embeds authorize nothing. Ad hosts never become lines and
      // are never revealed, AJAX answer or not.
      if (rejection != null) {
        logRejected(rejection);
      } else {
        if (serverAjax) {
          final requestHost = '${value['reqHost'] ?? ''}'.toLowerCase();
          var pairStream = '';
          if (requestStartedAtMs > 0) {
            final key = '$requestHost|$requestStartedAtMs';
            final embeds = _serverAjaxPairEmbeds.putIfAbsent(
              key,
              () => <String>[],
            );
            if (!embeds.contains(url)) embeds.add(url);
            pairStream = _serverAjaxPairStream[key] ?? '';
            if (pairStream.isNotEmpty && _capturedStream == pairStream) {
              _capturedStreamEmbedReferer = url;
            }
          }
          _authorizeEmbedHosts(
            urls: [url],
            via: 'server-ajax',
            generation: messageGeneration,
            detailUrl: _resolveDetailUrl,
            serverClickedAtMs: effectiveServerClickMs,
            requestStartedAtMs: requestStartedAtMs,
            requestHost: requestHost,
            responseNamedStream: pairStream.isNotEmpty,
          );
        } else if (widget.sourceId == 'supjav') {
          // An embed named by this play's own authorized/known
          // embed page is the next player layer: authorize its
          // host before judging it as a line, so authorization
          // landing after the parse still covers the line.
          final pageHost = '${value['host'] ?? ''}'.toLowerCase();
          if (_embedLineHosts.contains(pageHost)) {
            _authorizeEmbedHosts(
              urls: [url],
              via: 'embed-nested',
              generation: messageGeneration,
              detailUrl: _resolveDetailUrl,
              parentHost: pageHost,
            );
          }
        }
        if (verificationIsEmbedLine(
              widget.config,
              url,
              authorizedEmbedHosts: _embedAuthorization.hosts,
            ) &&
            verificationLineIdentityOk(
              sourceId: widget.sourceId,
              url: url,
              detailUrl: _resolveDetailUrl,
            )) {
          if (!_capturedEmbedLines.contains(url) &&
              _capturedEmbedLines.length < _embedLineCap) {
            _capturedEmbedLines.add(url);
          }
          final host = Uri.tryParse(url)?.host ?? '';
          if (_loggedEmbedHosts.add(host)) {
            _logResolve(
              'embed-captured stage=$_resolveStage embed=$_embedIndex '
              'origin=$origin ${verificationUrlShape(url)} '
              'gen=$_resolveGeneration deltaMs=$deltaMs '
              'navDeltaMs=$navDeltaMs',
            );
          }
        } else {
          final identity = verificationLineIdentityReason(
            sourceId: widget.sourceId,
            url: url,
            detailUrl: _resolveDetailUrl,
          );
          _logEmbedBlocked(
            url,
            reason: verificationIsAdUrl(url)
                ? 'ad-host'
                : identity ?? 'not-allowlisted',
          );
        }
      }
    } else if (kind == 'blocked') {
      final key = '${value['what']}:${value['host']}';
      if (_loggedBlocked.add(key)) {
        _logResolve(
          'guard-block blocked stage=$_resolveStage embed=$_embedIndex '
          'server=${_resolveServerName.isEmpty ? '-' : _resolveServerName} '
          'what=${value['what']} host=${value['host']} '
          'class=blocked-redirect',
        );
      }
    }
  }

  /// Fetch-parse one embed line without navigating to it: the HTML is
  /// fetched inside the WebView (session/fingerprint intact) and parsed
  /// as text, so ad scripts never execute. Returns the parsed result,
  /// or null on timeout. CORS-blocked embeds report ok=false.
  Future<Map<String, dynamic>?> _fetchParseEmbed(
    String embed, {
    int? budgetMs,
    String serverName = '',
  }) async {
    _resolveStage = 'fetch';
    final startedAtMs = DateTime.now().millisecondsSinceEpoch;
    int elapsedMs() => DateTime.now().millisecondsSinceEpoch - startedAtMs;
    // Wall-clock deadline (Windows javrate ~1.2s) enforced at
    // every layer: the in-page fetch aborts at the deadline,
    // the inject round-trip itself times out with it, and
    // each stash extract takes only the remaining budget —
    // the old cap was checked between polls while inject had
    // no timeout and one extract could block 6s.
    final deadlineMs = verificationFetchParseDeadlineMs(
      widget.sourceId,
      Platform.isWindows,
    );
    // supjav passes its SERVER stage budget as budgetMs; the
    // effective deadline is whichever bound is tighter, so a
    // budgeted stage can never stretch past its line budget
    // (the pre-deletion supjav bound, kept) and the Windows
    // javrate cap is unchanged.
    final effectiveDeadlineMs = budgetMs == null
        ? deadlineMs
        : deadlineMs > 0 && deadlineMs < budgetMs
        ? deadlineMs
        : budgetMs;
    try {
      await _runJs(
        verificationFetchParseScript(embed, abortAfterMs: effectiveDeadlineMs),
        timeout: effectiveDeadlineMs > 0
            ? Duration(
                milliseconds: effectiveDeadlineMs < 3000
                    ? effectiveDeadlineMs
                    : 3000,
              )
            : null,
      );
    } catch (error) {
      // Script injection itself failed (page mid-navigation): log
      // it distinctly from a CORS TypeError or a fetch timeout.
      _logResolve(
        'fetch-inject-failed embed=$_embedIndex '
        '${serverName.isEmpty ? '' : 'server=$serverName '}'
        '${verificationUrlShape(embed)} '
        'error=${verificationSanitizedError(error)}',
      );
      return null;
    }
    // Poll-count bound as before; the effective wall-clock
    // deadline (supjav stage budget and/or Windows javrate
    // cap, whichever is tighter) is one every poll must also
    // respect, so slow extractions cannot stretch the stage
    // past its line budget. javrate polls the stash twice as
    // often (signed window), cap scaled, window unchanged.
    for (
      var attempt = 0;
      attempt < verificationFetchParseAttempts(widget.sourceId);
      attempt++
    ) {
      if (_resolveStale) return null;
      if (effectiveDeadlineMs > 0 && elapsedMs() >= effectiveDeadlineMs) {
        break;
      }
      final pollDelayMs = verificationFetchParsePollDelayMs(
        widget.sourceId,
        attempt,
      );
      final remainingMs = effectiveDeadlineMs > 0
          ? effectiveDeadlineMs - elapsedMs()
          : pollDelayMs;
      await Future<void>.delayed(
        Duration(
          milliseconds: pollDelayMs < remainingMs
              ? pollDelayMs
              : remainingMs,
        ),
      );
      if (effectiveDeadlineMs > 0 && elapsedMs() >= effectiveDeadlineMs) {
        break;
      }
      if (_capturedStream != null) return null;
      final data = await _extract(
        'window.__dtvFetchResult ? window.__dtvFetchResult : null',
        timeout: Duration(
          milliseconds: verificationFetchParseExtractTimeoutMs(
            deadlineMs: effectiveDeadlineMs,
            elapsedMs: elapsedMs(),
          ),
        ),
      );
      if (data != null) {
        // The stash is page state shared across plays/lines: only
        // a result tagged with this play's generation and this
        // embed's host may join; a previous play's late fetch
        // result is stale identity, not this title's stream.
        final rid = (data['rid'] as num?)?.toInt() ?? 0;
        final reqHost = '${data['reqHost'] ?? ''}';
        final embedHost = Uri.tryParse(embed)?.host ?? '';
        if (data['ok'] == true &&
            (rid != _resolveGeneration ||
                reqHost.toLowerCase() != embedHost.toLowerCase())) {
          _logResolve(
            'fetch-rejected reason=stale-gen embed=$_embedIndex '
            'gen=$rid currentGen=$_resolveGeneration '
            'host=$reqHost embedHost=$embedHost',
          );
          return null;
        }
        return data;
      }
    }
    _logResolve(
      'fetch-timeout embed=$_embedIndex '
      '${serverName.isEmpty ? '' : 'server=$serverName stage=fetch class=line-timeout '}'
      'elapsedMs=${elapsedMs()} '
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
    var coverDroppedIdentity = 0;
    var coverCandidatesSeen = 0;
    var droppedInvalidData = 0;
    final rows = (data?['items'] as List? ?? const []).whereType<Map>().map((
      row,
    ) {
      final cardUrl = '${row['url'] ?? ''}';
      // Poster identity binding (GetAV): a harvested cover that
      // names a different 番號 than the card is a neighbour's
      // poster chunk-stealing, never this card's — drop it so
      // the card's own candidate (or repair) fills the slot.
      final rawCovers = verificationCoverCandidates(
        [
          ...(row['covers'] as List? ?? const []).map((e) => '$e'),
          '${row['cover'] ?? ''}',
        ],
        base,
        // Fused-token posters (catalogo.jpg class) survive
        // only where that loss was reported (round11-B).
        tokenScopedPlaceholder: const {
          'supjav',
          'getav',
        }.contains(widget.sourceId),
      );
      coverCandidatesSeen += rawCovers.length;
      final covers = rawCovers.where((cover) {
        final ok = verificationLineIdentityOk(
          sourceId: widget.sourceId,
          url: cover,
          detailUrl: cardUrl,
        );
        if (!ok) coverDroppedIdentity++;
        return ok;
      }).toList();
      final rawTitle = '${row['title'] ?? ''}';
      final duration = '${row['duration'] ?? ''}'.isNotEmpty
          ? '${row['duration']}'
          : verificationDurationIn(rawTitle);
      final coverData = '${row['coverData'] ?? ''}'.trim();
      final validCoverData = verificationValidCoverData(coverData);
      if (coverData.isNotEmpty && !validCoverData) {
        droppedInvalidData++;
      }
      final coverDataSrc = verificationCoverCandidates(
        ['${row['coverDataSrc'] ?? ''}'],
        base,
        tokenScopedPlaceholder: widget.sourceId == 'getav',
      );
      return VerificationCard(
        verificationCleanCardTitle(rawTitle),
        '${row['url'] ?? ''}',
        covers.isEmpty ? '' : covers.first,
        duration: duration,
        coverCandidates: covers.skip(1).toList(),
        coverData: validCoverData ? coverData : '',
        coverDataSrc: coverDataSrc.isEmpty ? '' : coverDataSrc.first,
      );
    });
    var cards = verificationMergeCards(rows, sourceId: widget.sourceId)
        .where(
          (card) =>
              isVerificationCatalogCard(
                card.title,
                card.url,
                cover: card.cover,
                duration: card.duration,
              ) &&
              verificationIsSourceUrl(widget.config, card.url),
        )
        .toList();
    var droppedBindingData = 0;
    var droppedBindingCover = 0;
    if (verificationPosterBoundSources.contains(widget.sourceId)) {
      final beforeBinding = cards;
      cards = verificationBindSharedCovers(cards);
      final drops = verificationBindingDropCounts(beforeBinding, cards);
      droppedBindingData = drops.droppedData;
      droppedBindingCover = drops.droppedCover;
    }
    // Poster-harvest discriminator (GetAV): localImg bySlug
    // hits vs cards, and cover drops by identity, separate
    // "RSC shape missed" from "cover filtered" from "cover
    // download rejected" in Chen's log. Counts only; logged
    // once per distinct signature, not per poll.
    if (widget.sourceId == 'getav') {
      final diag = data?['posterDiag'];
      final withCover = cards
          .where((c) => c.cover.isNotEmpty || c.coverData.isNotEmpty)
          .length;
      // Route rides the signature so a 無碼-only failure is
      // attributable per category, and the ladder separates
      // localImgs=0 (RSC shape/timing) from ids=0 (slug
      // shape) from bySlug=0 (pairing window) from matched=0
      // (card-slug mismatch) from withCover=0 (Dart filter).
      final route = Uri.tryParse(base)?.path ?? '';
      // Address-vs-bytes split (round12-B): withCover counts
      // an address as covered, but a site-hosted address can
      // still be challenged natively — withData vs
      // siteHosted separates "paired but download-blocked"
      // from "never paired", and the cap* ladder names why
      // the rendered poster was not captured instead.
      final withData = cards.where((c) => c.coverData.isNotEmpty).length;
      final siteHosted = cards.where((c) {
        final host = Uri.tryParse(c.cover)?.host.toLowerCase() ?? '';
        return host == 'getav.net' || host.endsWith('.getav.net');
      }).length;
      final signature =
          'route=$route '
          'ids=${diag is Map ? diag['ids'] : '-'} '
          'cardSlugs=${diag is Map ? diag['cardSlugs'] : '-'} '
          'localImgs=${diag is Map ? diag['localImgs'] : '-'} '
          'altImgs=${diag is Map ? diag['altImgs'] : '-'} '
          'altBound=${diag is Map ? diag['altBound'] : '-'} '
          'altNested=${diag is Map ? diag['altNested'] : '-'} '
          'bySlug=${diag is Map ? diag['bySlug'] : '-'} '
          'struct=${diag is Map ? diag['struct'] : '-'} '
          'ambig=${diag is Map ? diag['ambig'] : '-'} '
          'fallback=${diag is Map ? diag['fallback'] : '-'} '
          'stitched=${diag is Map ? diag['stitched'] : '-'} '
          'matched=${diag is Map ? diag['matched'] : '-'} '
          'captured=${diag is Map ? diag['captured'] : '-'} '
          'capNoImg=${diag is Map ? diag['capNoImg'] : '-'} '
          'capUnloaded=${diag is Map ? diag['capUnloaded'] : '-'} '
          'capSmall=${diag is Map ? diag['capSmall'] : '-'} '
          'capPlaceholder=${diag is Map ? diag['capPlaceholder'] : '-'} '
          'capTainted=${diag is Map ? diag['capTainted'] : '-'} '
          'capSize=${diag is Map ? diag['capSize'] : '-'} '
          'capFetchApplied=${diag is Map ? diag['capFetchApplied'] : '-'} '
          'capFetchStarted=${diag is Map ? diag['capFetchStarted'] : '-'} '
          'capFetchFailed=${diag is Map ? diag['capFetchFailed'] : '-'} '
          'capFetchPending=${diag is Map ? diag['capFetchPending'] : '-'} '
          'capFetchFailHttp=${diag is Map ? diag['capFetchFailHttp'] : '-'} '
          'capFetchFailType=${diag is Map ? diag['capFetchFailType'] : '-'} '
          'capFetchFailSize=${diag is Map ? diag['capFetchFailSize'] : '-'} '
          'capFetchFailBitmap=${diag is Map ? diag['capFetchFailBitmap'] : '-'} '
          'capFetchFailEncode=${diag is Map ? diag['capFetchFailEncode'] : '-'} '
          'cards=${cards.length} withCover=$withCover '
          'withData=$withData siteHosted=$siteHosted '
          'candidates=$coverCandidatesSeen '
          'droppedIdentity=$coverDroppedIdentity '
          'droppedInvalidData=$droppedInvalidData '
          'droppedBindingData=$droppedBindingData '
          'droppedBindingCover=$droppedBindingCover '
          'error=${diag is Map ? diag['error'] ?? '-' : '-'}';
      if (signature != _lastPosterDiag) {
        _lastPosterDiag = signature;
        DiaryService.add('[VerifyCatalog] source=getav poster $signature');
      }
    }
    // supjav poster discriminator (round11-B): cards vs
    // withCover vs captured separates extraction-missed
    // (candidates=0) from Dart-filtered/shared-bound
    // (candidates>0, withCover low) from download-rejected
    // (withCover full, captured low) in Chen's log.
    if (widget.sourceId == 'supjav') {
      final diag = data?['posterDiag'];
      final withCover = cards
          .where((c) => c.cover.isNotEmpty || c.coverData.isNotEmpty)
          .length;
      final route = Uri.tryParse(base)?.path ?? '';
      final signature =
          'route=$route cards=${cards.length} withCover=$withCover '
          'captured=${diag is Map ? diag['captured'] : '-'} '
          'candidates=$coverCandidatesSeen';
      if (signature != _lastPosterDiag) {
        _lastPosterDiag = signature;
        DiaryService.add('[VerifyCatalog] source=supjav poster $signature');
      }
    }
    return cards;
  }

  String _nextFromExtraction(Map<String, dynamic>? data, int page) {
    final extractedUrl = '${data?['url'] ?? ''}';
    final currentUrl =
        extractedUrl.isNotEmpty &&
            verificationIsSourceUrl(widget.config, extractedUrl)
        ? extractedUrl
        : _catalogBaseUrl;
    final next = verificationSanitizedNextUrl(
      widget.config,
      '${data?['next'] ?? ''}',
      page,
      currentUrl: currentUrl,
    );
    if (next.isNotEmpty) return next;
    // No explicit next link: follow the listing's own numbered
    // pagination links in the site's address shape (xo/huaduys,
    // Chen 2026-12-21) before any derived guess.
    final rows = data?['pages'];
    return rows is List
        ? verificationNextFromPageLinks(
            widget.config,
            rows,
            page,
            currentUrl: currentUrl,
          )
        : '';
  }

  /// Has-more for one extraction: the site's own pager showing
  /// no page past [page] is the finished signal; otherwise the
  /// count/next-link rule (xo/javrate never end on card count).
  bool _hasMoreFromExtraction(
    Map<String, dynamic>? data,
    int itemCount,
    String next,
    int page,
  ) {
    if (next.isNotEmpty) return true;
    // Jable/supjav pagination is device-verified; do not
    // change its end判定.
    if (const {'jable', 'supjav'}.contains(widget.sourceId)) {
      return verificationHasMore(widget.config, itemCount, next);
    }
    final rows = data?['pages'];
    final currentUrl = '${data?['url'] ?? ''}';
    if (rows is List &&
        verificationPagerExhausted(
          widget.config,
          rows,
          page,
          currentUrl: currentUrl.isNotEmpty ? currentUrl : _catalogBaseUrl,
        )) {
      return false;
    }
    return verificationHasMore(widget.config, itemCount, next);
  }

  bool _siteCategoriesFetched = false;

  /// In-flight index harvest, shared by every caller: a panel
  /// tap while the entry harvest is still running must join it,
  /// never start a second script that overwrites the first
  /// one's result slot (xo panel 卡住 / stacked sheets).
  Future<void>? _siteCategoriesFetch;
  String _categoriesSignature = '';

  /// 排序與篩選 groups harvested beside the main categories:
  /// huaduys subcategories (Chen 2026-12-21); empty for others.
  List<(String, List<HumanVerificationCategory>)> _filterGroups = const [];
  String _filterGroupsCategory = '';

  /// Bumped whenever _filterGroups or the xo harvest state
  /// changes, so an already-open 排序與篩選 sheet rebuilds with
  /// the subcategories the moment they arrive instead of
  /// freezing the empty snapshot from tap time.
  final _filterRevision = ValueNotifier<int>(0);

  /// One filter sheet at a time: repeated taps while a harvest
  /// is pending must not stack sheets that each resume later
  /// (cancelling one revealed another — read as 卡住）.
  bool _filterSheetOpen = false;

  /// xo harvest in flight (join/cooldown guard only; the
  /// panel shows seed subcategories with no loading banner).
  bool _xoHarvestLoading = false;
  DateTime? _xoHarvestFinishedAt;

  /// Latest xo chip/panel intent: a group tap that waits for
  /// the index harvest (below) must not navigate after a newer
  /// chip/panel pick superseded it.
  int _xoTapGeneration = 0;

  void _bumpFilterRevision() => _filterRevision.value++;

  /// ppnix 排序與篩選 (Chen 2026-12-21): per-電影/電視劇
  /// 類型/國家/年代/排序 options parsed from the site's own
  /// filter links, and the applied selection per context. The
  /// selection only ever describes the listing on screen: a
  /// chip tap loads the unfiltered listing and clears it, so a
  /// filtered result never masquerades as the plain catalog
  /// (and vice versa).
  Map<String, List<(String, List<PpnixFilterOption>)>> _ppnixFilters = const {};
  final _ppnixSelection = <String, PpnixFilterSelection>{
    'movie': const PpnixFilterSelection(),
    'tv': const PpnixFilterSelection(),
  };
  bool _ppnixFiltersFetched = false;

  /// Chips mirror the website's categories (Chen 2026-12-20, both
  /// Jable and supjav): replace the registry seed with the
  /// extracted site categories, keeping the current selection (or
  /// its legacy/stale-chip downgrade). The fixed listings stay in
  /// front: supjav's 最新更新 (the /zh/ landing, not a menu entry)
  /// and Jable's 最新影片/熱門影片 (listings, not
  /// /categories/`slug`/ entries), so the landing catalog always
  /// matches its selected chip.
  void _applySiteCategories(
    Map<String, dynamic>? data, {
    bool fromIndex = false,
  }) {
    final rows = data?['categories'];
    if (rows is! List) return;
    // xo chips come only from its poster-category index page
    // (Chen 2026-12-20); landing-page nav harvest must not shrink
    // them to a handful of nav entries.
    if (widget.sourceId == 'xo' && !fromIndex) return;
    if (widget.sourceId == 'ppnix') {
      // Merge, never replace: the homepage harvests no filter
      // links and one context's page harvests only its own rows.
      _ppnixFilters = mergePpnixFilterOptions(
        _ppnixFilters,
        verificationPpnixFilterOptions(rows),
      );
    } else if (const {
      'getav',
      'supjav',
      '5lxtv',
      'javrate',
      'huangguo-video',
    }.contains(widget.sourceId)) {
      final selected = verificationResolveCategory(
        _categories,
        _selectedCategory,
      );
      // 5lxtv 最新上架/最多觀看 sort tabs and javrate sort/tag
      // links are 排序與篩選 options (audit C), harvested beside
      // the chips exactly like GetAV's sort links.
      final groups = switch (widget.sourceId) {
        'getav' => verificationGetavFilterGroups(
          widget.config,
          rows,
          selectedCategoryUrl: selected.url,
        ),
        '5lxtv' => verification5lxtvFilterGroups(
          widget.config,
          rows,
          selectedCategoryUrl: selected.url,
        ),
        'javrate' => verificationJavrateFilterGroups(
          widget.config,
          rows,
          selectedCategoryUrl: selected.url,
        ),
        'huangguo-video' => verificationHuangguoFilterGroups(
          widget.config,
          rows,
          selectedCategoryUrl: selected.url,
        ),
        _ => verificationSupjavFilterGroups(
          widget.config,
          rows,
          selectedCategoryUrl: selected.url,
        ),
      };
      // Same guard as huaduys: an extraction of the SAME
      // category that harvested no sort links must not blank a
      // panel that was already correct; a category switch
      // replaces it.
      if (groups.isNotEmpty || _filterGroupsCategory != selected.name) {
        _filterGroups = groups;
        _filterGroupsCategory = selected.name;
      }
    } else if (widget.sourceId == 'huaduys') {
      final selected = verificationResolveCategory(
        _categories,
        _selectedCategory,
      );
      final groups = verificationHuaduysFilterGroups(
        widget.config,
        rows,
        selectedCategory: selected.name,
        selectedCategoryUrl: selected.url,
      );
      // Replace on a category switch: keeping the previous
      // category's groups showed the wrong subcategories
      // under the new chip (stale 排序與篩選）. But an
      // extraction of the SAME category that harvested no
      // filter links (page without the filter row) must not
      // blank a panel that was already correct.
      if (groups.isNotEmpty || _filterGroupsCategory != selected.name) {
        _filterGroups = groups;
        _filterGroupsCategory = selected.name;
      }
    } else if (widget.sourceId == 'xo' && fromIndex) {
      final groups = verificationXoFilterGroups(widget.config, rows);
      if (groups.isNotEmpty) {
        // Merge over what is already known (seed cache / prior
        // harvest): a partial harvest must not blank a group
        // that was complete, and the merged result becomes the
        // new seed fallback. An open panel rebuilds at once.
        _filterGroups = verificationXoMergeFilterGroups(
          groups,
          _filterGroups.isNotEmpty ? _filterGroups : _xoFilterGroupsCache,
        );
        _xoFilterGroupsCache = _filterGroups;
        _bumpFilterRevision();
      }
      // Chen 2026-12-23: chips are 最新上傳 plus the
      // harvested 按主題 categories (site order, real
      // listing addresses); the eight text-heading groups
      // and their subcategories stay in 排序與篩選 only.
      _categories = verificationXoCategories(_filterGroups);
      final chipNames = {for (final c in _categories) c.name};
      if (!chipNames.contains(_selectedCategory)) {
        // Older build's group/subcategory selection (or a
        // cached 按主題 heading): follow the listing on
        // screen to its chip when it is one of the 按主題
        // categories; a subcategory listing stays on screen
        // as the panel pick; otherwise the resolve below
        // lands on 最新上傳. Never an error, never a
        // resurrected group chip.
        var followed = false;
        for (final category in _categories) {
          if (category.url.isNotEmpty && category.url == _catalogCurrentUrl) {
            _selectedCategory = category.name;
            followed = true;
            break;
          }
        }
        if (!followed && _xoPanelPick == null) {
          for (final (_, options) in verificationXoPanelGroups(
            _filterGroups,
          )) {
            for (final option in options) {
              if (option.name == _selectedCategory &&
                  verificationListingKey(option.url) ==
                      verificationListingKey(_catalogCurrentUrl)) {
                _xoPanelPick = option;
                break;
              }
            }
            if (_xoPanelPick != null) break;
          }
        }
      }
      _selectedCategory = verificationResolveCategory(
        _categories,
        _selectedCategory,
      ).name;
      final signature = _categories.map((c) => c.name).join('/');
      if (signature != _categoriesSignature) {
        _categoriesSignature = signature;
        DiaryService.add(
          '[VerifyCatalog] source=${widget.sourceId} '
          'categories=${_categories.length} selected=$_selectedCategory',
        );
      }
      return;
    }
    final site = verificationSiteCategories(widget.config, rows);
    if (site.isEmpty) return;
    _categories = switch (widget.sourceId) {
      'supjav' => verificationSupjavCategories(site, widget.config.categories),
      'jable' => [
        const HumanVerificationCategory(
          '最新影片',
          'https://jable.tv/latest-updates/',
        ),
        const HumanVerificationCategory('熱門影片', 'https://jable.tv/hot/'),
        ...site,
      ],
      _ => site,
    };
    _selectedCategory = verificationResolveCategory(
      _categories,
      _selectedCategory,
    ).name;
    final signature = _categories.map((c) => c.name).join('/');
    if (signature != _categoriesSignature) {
      _categoriesSignature = signature;
      DiaryService.add(
        '[VerifyCatalog] source=${widget.sourceId} '
        'categories=${_categories.length} selected=$_selectedCategory',
      );
    }
  }

  /// 排序與篩選 panel. ppnix (Chen 2026-12-21): 電影/電視劇
  /// context toggle plus that context's 類型/國家/年代/排序
  /// groups, each single-select with 全部； applying loads the
  /// combined filtered listing and selects the matching main
  /// chip （全部/電影/電視劇 stay the only chips). huaduys keeps
  /// its single-pick subcategory panel.
  /// Listing address behind the current selection. An xo
  /// panel pick (Chen 2026-12-23) is the listing on screen,
  /// so refresh/retry/search-clear reload that subcategory,
  /// not the chip that was selected before it.
  String _selectedListingUrl() {
    if (widget.sourceId == 'xo' && _xoPanelPick != null) {
      return _xoPanelPick!.url;
    }
    final category = verificationResolveCategory(
      _categories,
      _selectedCategory,
    );
    if (category.url.isNotEmpty) return category.url;
    if (_catalogCurrentUrl.isNotEmpty) return _catalogCurrentUrl;
    return widget.config.url;
  }

  /// Kick (or join) the xo index harvest without blocking the
  /// panel: the sheet opens on the seed skeleton / last harvest
  /// and rebuilds when subcategories land. A complete harvest
  /// is not re-run; an incomplete one retries on panel open,
  /// at most once per cooldown so repeated taps cannot hammer
  /// the site or stack competing harvests.
  Future<void> _kickXoHarvest({bool force = false}) {
    if (widget.sourceId != 'xo') return Future<void>.value();
    if (_xoHarvestLoading) {
      return _siteCategoriesFetch ?? Future<void>.value();
    }
    if (verificationXoPanelGroupsComplete(_filterGroups)) {
      return Future<void>.value();
    }
    final finished = _xoHarvestFinishedAt;
    if (!force &&
        finished != null &&
        DateTime.now().difference(finished) < const Duration(seconds: 10)) {
      return Future<void>.value();
    }
    _siteCategoriesFetched = false;
    return _fetchSiteCategoriesOnce();
  }

  /// Wait (bounded by the harvest's own deadline) for the xo
  /// index harvest before resolving a group/panel listing.
  /// Kicking the harvest and navigating in the same tap
  /// aborted its fetch with the navigation, so a direct group
  /// tap forever resolved the seed address (provisional name
  /// search / stale slug) and read 此分類讀不到作品， while a
  /// panel pick — harvest given sheet-open time to land —
  /// loaded the real subcategory slug (Chen 2026-12-23, all
  /// eight groups). A complete harvest returns at once; an
  /// explicit tap forces past the retry cooldown. Failure
  /// still falls back to the seed listing, never a dead tap.
  Future<void> _xoAwaitHarvest() async {
    if (widget.sourceId != 'xo') return;
    if (verificationXoPanelGroupsComplete(_filterGroups)) return;
    try {
      await _kickXoHarvest(
        force: true,
      ).timeout(verificationXoHarvestTimeout + const Duration(seconds: 2));
    } catch (_) {
      // Bounded harvest already gave up / timed out: seed
      // listing below is the fallback.
    }
  }

  Future<void> _showFilters({String? onlyGroup}) async {
    // One sheet at a time (see _filterSheetOpen).
    if (_filterSheetOpen) return;
    _filterSheetOpen = true;
    try {
      if (widget.sourceId == 'ppnix') {
        await _showPpnixFilters();
        return;
      }
      if (widget.sourceId == 'gimyai') {
        _filterGroups = verificationGimyaiFilterGroups(
          _selectedCategory,
          currentYear: DateTime.now().year,
        );
      }
      // xo: open NOW on whatever is known (seed skeleton / last
      // harvest) and let the harvest fill the sheet in place.
      // The old flow awaited the harvest before showing
      // anything — an unbounded JS evaluation, then up to
      // 30 polls of up to 6s each — so tapping a group chip
      // looked frozen, and repeated taps stacked sheets.
      if (widget.sourceId == 'xo') unawaited(_kickXoHarvest());
      final expandedGroups = <String>{};
      final picked = await showModalBottomSheet<HumanVerificationCategory>(
        context: context,
        showDragHandle: true,
        // Eight groups must not be squeezed into the default
        // half-height sheet nor built all at once: cap at 85%
        // and build groups lazily (ListView.builder below).
        isScrollControlled: true,
        builder: (sheetContext) => StatefulBuilder(
          builder: (sheetContext, update) => ValueListenableBuilder<int>(
            valueListenable: _filterRevision,
            builder: (sheetContext, _, _) {
              // Read current state on every rebuild — never
              // the tap-time snapshot.
              final visibleGroups = widget.sourceId == 'xo'
                  ? verificationXoVisiblePanelGroups(
                      _filterGroups,
                      onlyGroup: onlyGroup,
                    )
                  : onlyGroup == null
                  ? _filterGroups
                  : [
                      for (final entry in _filterGroups)
                        if (entry.$1 == onlyGroup) entry,
                    ];
              return SafeArea(
                child: ConstrainedBox(
                  constraints: BoxConstraints(
                    maxHeight: MediaQuery.sizeOf(sheetContext).height * 0.85,
                  ),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Padding(
                        padding: const EdgeInsets.fromLTRB(16, 4, 16, 0),
                        child: Text(
                          '排序與篩選',
                          style: Theme.of(sheetContext).textTheme.titleMedium,
                        ),
                      ),
                      if (visibleGroups.isEmpty)
                        const Padding(
                          padding: EdgeInsets.symmetric(
                            horizontal: 16,
                            vertical: 24,
                          ),
                          child: Text('正在讀取站方篩選選項…'),
                        ),
                      Flexible(
                        child: ListView.builder(
                          shrinkWrap: true,
                          padding: const EdgeInsets.fromLTRB(16, 4, 16, 16),
                          itemCount: visibleGroups.length,
                          itemBuilder: (sheetContext, groupIndex) {
                            final (group, options) = visibleGroups[groupIndex];
                            final visible = collapsedFilterOptions(
                              options,
                              expanded: expandedGroups.contains(group),
                            );
                            return Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                const SizedBox(height: 14),
                                Text(
                                  group,
                                  style: Theme.of(
                                    sheetContext,
                                  ).textTheme.labelLarge,
                                ),
                                const SizedBox(height: 8),
                                if (options.isNotEmpty)
                                  Wrap(
                                    spacing: 8,
                                    runSpacing: 8,
                                    children: [
                                      for (var i = 0; i < visible.length; i++)
                                        ChoiceChip(
                                          // TV D-pad lands on the
                                          // first subcategory.
                                          autofocus: groupIndex == 0 && i == 0,
                                          label: Text(visible[i].name),
                                          selected: false,
                                          onSelected: (_) => Navigator.pop(
                                            sheetContext,
                                            visible[i],
                                          ),
                                        ),
                                      if (filterOptionsNeedCollapse(
                                        options.length,
                                      ))
                                        ActionChip(
                                          avatar: Icon(
                                            expandedGroups.contains(group)
                                                ? Icons.expand_less_rounded
                                                : Icons.expand_more_rounded,
                                            size: 18,
                                          ),
                                          label: Text(
                                            expandedGroups.contains(group)
                                                ? '收起'
                                                : '展開全部（共 ${options.length} 項）',
                                          ),
                                          onPressed: () => update(() {
                                            if (!expandedGroups.remove(group)) {
                                              expandedGroups.add(group);
                                            }
                                          }),
                                        ),
                                    ],
                                  ),
                              ],
                            );
                          },
                        ),
                      ),
                    ],
                  ),
                ),
              );
            },
          ),
        ),
      );
      // Cancelling changes nothing: no selection, no reload.
      if (picked == null || !mounted) return;
      var effective = picked;
      if (widget.sourceId == 'xo') {
        // The eight groups never chip (Chen 2026-12-23): the
        // picked subcategory is tracked as the panel pick,
        // the selected chip stays as it was, and the group
        // is only needed to re-resolve a provisional pick in
        // the group it was picked from (a name also listed
        // under 按主題 chips separately).
        final panelGroups = verificationXoPanelGroups(_filterGroups);
        final group =
            onlyGroup ?? verificationXoGroupForOption(panelGroups, picked);
        // A provisional (seed search) pick taken before the
        // harvest landed must load the subcategory's real
        // listing, exactly as a group tap does: wait for the
        // bounded harvest, then re-resolve the same name in
        // the same group. A newer chip/panel intent wins.
        if (verificationXoIsProvisionalOption(picked)) {
          final generation = ++_xoTapGeneration;
          setState(() => _status = '篩選：${picked.name}…');
          await _xoAwaitHarvest();
          if (!mounted || generation != _xoTapGeneration) return;
          final visible = verificationXoVisiblePanelGroups(
            _filterGroups,
            onlyGroup: group,
          );
          for (final (_, options) in visible) {
            for (final option in options) {
              if (option.name == picked.name &&
                  !verificationXoIsProvisionalOption(option)) {
                effective = option;
              }
            }
          }
          if (verificationXoIsProvisionalOption(effective)) {
            // Still no harvested tag slug: fail formally
            // naming the subcategory and keep the current
            // catalog. Loading the provisional name search
            // showed works that are not the tag's (Chen
            // 2026-12-23, 最新上傳下選篩選作品不正確）; a
            // guessed slug is never substituted either.
            DiaryService.add(
              '[VerifyCatalog] source=xo tag slug unresolved '
              'name=${picked.name} group=${group ?? '-'}',
            );
            setState(
              () => _status =
                  'xo 子分類「${picked.name}」尚未取得站方標籤路徑，'
                  '已保留目前目錄，請重新開啟排序與篩選再選一次',
            );
            return;
          }
        } else {
          _xoTapGeneration++;
        }
      }
      if (widget.sourceId == 'xo') _xoPanelPick = effective;
      unawaited(_navigateAndExtract(effective.url, '篩選：${effective.name}…'));
    } finally {
      _filterSheetOpen = false;
    }
  }

  Future<void> _showPpnixFilters() async {
    // Options normally arrive with the catalog (fetched filter
    // pages); if the panel opens first, fetch now and rebuild.
    unawaited(_fetchPpnixFiltersOnce());
    var contextId = _selectedCategory == '電視劇' ? 'tv' : 'movie';
    var draft = _ppnixSelection[contextId]!;
    final expandedGroups = <String>{};
    final applied = await showModalBottomSheet<(String, PpnixFilterSelection)>(
      context: context,
      showDragHandle: true,
      isScrollControlled: true,
      builder: (sheetContext) => StatefulBuilder(
        builder: (sheetContext, setSheetState) {
          final groups = _ppnixFilters[contextId] ?? const [];
          String valueOf(String group) => switch (group) {
            '類型' => draft.genre,
            '國家' => draft.country,
            '年代' => draft.year,
            _ => draft.sort,
          };
          void pick(String group, String value) {
            setSheetState(() {
              draft = switch (group) {
                '類型' => draft.copyWith(genre: value),
                '國家' => draft.copyWith(country: value),
                '年代' => draft.copyWith(year: value),
                _ => draft.copyWith(sort: value),
              };
            });
          }

          return SafeArea(
            child: ConstrainedBox(
              constraints: BoxConstraints(
                maxHeight: MediaQuery.sizeOf(sheetContext).height * 0.85,
              ),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Padding(
                    padding: const EdgeInsets.fromLTRB(16, 4, 16, 0),
                    child: Row(
                      children: [
                        Text(
                          '排序與篩選',
                          style: Theme.of(sheetContext).textTheme.titleMedium,
                        ),
                        const SizedBox(width: 16),
                        SegmentedButton<String>(
                          segments: const [
                            ButtonSegment(value: 'movie', label: Text('電影')),
                            ButtonSegment(value: 'tv', label: Text('電視劇')),
                          ],
                          selected: {contextId},
                          onSelectionChanged: (selected) {
                            setSheetState(() {
                              contextId = selected.first;
                              draft = _ppnixSelection[contextId]!;
                            });
                          },
                        ),
                      ],
                    ),
                  ),
                  Flexible(
                    child: SingleChildScrollView(
                      padding: const EdgeInsets.fromLTRB(16, 4, 16, 16),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          if (groups.isEmpty)
                            const Padding(
                              padding: EdgeInsets.symmetric(vertical: 24),
                              child: Text('正在讀取站方篩選選項…'),
                            ),
                          for (final (group, options) in groups) ...[
                            const SizedBox(height: 14),
                            Text(
                              group,
                              style: Theme.of(
                                sheetContext,
                              ).textTheme.labelLarge,
                            ),
                            const SizedBox(height: 8),
                            Wrap(
                              spacing: 8,
                              runSpacing: 8,
                              children: [
                                ChoiceChip(
                                  label: const Text('全部'),
                                  selected: valueOf(group).isEmpty,
                                  onSelected: (_) => pick(group, ''),
                                ),
                                // 國家/年年代數十項先收斂呈現（參考
                                // 可可影視短清單），展開後站方選項
                                // 一個不少；目前選取永遠可見。
                                for (final option in collapsedFilterOptions(
                                  options,
                                  expanded: expandedGroups.contains(group),
                                  selectedIndex: options.indexWhere(
                                    (entry) => entry.value == valueOf(group),
                                  ),
                                ))
                                  ChoiceChip(
                                    label: Text(option.label),
                                    selected: valueOf(group) == option.value,
                                    onSelected: (_) =>
                                        pick(group, option.value),
                                  ),
                                if (filterOptionsNeedCollapse(options.length))
                                  ActionChip(
                                    avatar: Icon(
                                      expandedGroups.contains(group)
                                          ? Icons.expand_less_rounded
                                          : Icons.expand_more_rounded,
                                      size: 18,
                                    ),
                                    label: Text(
                                      expandedGroups.contains(group)
                                          ? '收起'
                                          : '展開全部（共 ${options.length} 項）',
                                    ),
                                    onPressed: () => setSheetState(() {
                                      if (!expandedGroups.remove(group)) {
                                        expandedGroups.add(group);
                                      }
                                    }),
                                  ),
                              ],
                            ),
                          ],
                        ],
                      ),
                    ),
                  ),
                  Padding(
                    padding: const EdgeInsets.fromLTRB(16, 8, 16, 16),
                    child: Row(
                      children: [
                        TextButton(
                          onPressed: () => setSheetState(
                            () => draft = const PpnixFilterSelection(),
                          ),
                          child: const Text('清除'),
                        ),
                        const Spacer(),
                        FilledButton(
                          key: const ValueKey('ppnix-filter-apply'),
                          onPressed: groups.isEmpty
                              ? null
                              : () => Navigator.pop(sheetContext, (
                                  contextId,
                                  draft,
                                )),
                          child: const Text('套用篩選'),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
          );
        },
      ),
    );
    if (applied == null || !mounted) return;
    final (appliedContext, selection) = applied;
    setState(() {
      _ppnixSelection[appliedContext] = selection;
      _selectedCategory = appliedContext == 'tv' ? '電視劇' : '電影';
    });
    final label = selection.describe();
    unawaited(
      _navigateAndExtract(
        ppnixFilterUrl(appliedContext, selection),
        label.isEmpty
            ? '載入$_selectedCategory…'
            : '篩選：$_selectedCategory・$label…',
      ),
    );
  }

  /// Read ppnix's 電影/電視劇 filter pages same-origin once per
  /// catalog session (the homepage has no filter links, so the
  /// panel would otherwise stay empty until a listing visit —
  /// Chen 2026-12-21). Failure keeps whatever the current page
  /// harvested; the panel retries on open.
  Future<void> _fetchPpnixFiltersOnce() async {
    if (widget.sourceId != 'ppnix' || _ppnixFiltersFetched) return;
    _ppnixFiltersFetched = true;
    try {
      await _runJs(verificationPpnixFiltersFetchScript());
    } catch (_) {
      _ppnixFiltersFetched = false;
      return;
    }
    for (var attempt = 0; attempt < 40; attempt++) {
      await Future<void>.delayed(const Duration(milliseconds: 250));
      final data = await _extract(
        'window.__dtvPpnixFiltersResult ? '
        'window.__dtvPpnixFiltersResult : null',
      );
      if (data == null) continue;
      final rows = data['categories'];
      if (data['ok'] == true && rows is List && mounted) {
        setState(() {
          _ppnixFilters = mergePpnixFilterOptions(
            verificationPpnixFilterOptions(rows),
            _ppnixFilters,
          );
        });
        DiaryService.add(
          '[VerifyCatalog] source=ppnix filters '
          'movie=${_ppnixFilters['movie']?.fold(0, (a, g) => a + g.$2.length) ?? 0} '
          'tv=${_ppnixFilters['tv']?.fold(0, (a, g) => a + g.$2.length) ?? 0}',
        );
      } else {
        _ppnixFiltersFetched = false;
      }
      return;
    }
    _ppnixFiltersFetched = false;
  }

  /// Jable's full category list lives on /categories/; the catalog
  /// page's nav may carry only a few of them. Once verified, read
  /// the index same-origin inside the WebView (no navigation, the
  /// catalog grid stays) and adopt its names/order. One attempt
  /// per catalog session; any failure keeps the seed/nav list.
  Future<void> _fetchSiteCategoriesOnce() {
    if (!const {'jable', 'xo'}.contains(widget.sourceId)) {
      return Future<void>.value();
    }
    // Join an in-flight harvest instead of starting a competing
    // one that overwrites window.__dtvCategoriesResult.
    final inFlight = _siteCategoriesFetch;
    if (inFlight != null) return inFlight;
    if (_siteCategoriesFetched) return Future<void>.value();
    _siteCategoriesFetched = true;
    final fetch = _fetchSiteCategoriesBounded();
    _siteCategoriesFetch = fetch;
    return fetch.whenComplete(() {
      if (identical(_siteCategoriesFetch, fetch)) {
        _siteCategoriesFetch = null;
      }
    });
  }

  /// One index harvest, hard-bounded end to end (xo panel
  /// 卡住）: the script-start evaluation times out, each result
  /// poll times out, and the whole attempt gives up at
  /// [verificationXoHarvestTimeout] — previously the start
  /// evaluation had no timeout at all and 30 polls of up to 6s
  /// could stretch past three minutes with nothing on screen.
  /// Failure keeps whatever groups are already known (seed
  /// cache); it never wedges and never banners the panel —
  /// seed subcategories stay pickable throughout (Chen
  /// 2026-12-22: no 分類未讀齊/讀不到 text).
  Future<void> _fetchSiteCategoriesBounded() async {
    final isXo = widget.sourceId == 'xo';
    if (isXo) {
      _xoHarvestLoading = true;
      _bumpFilterRevision();
    }
    try {
      final deadline = DateTime.now().add(verificationXoHarvestTimeout);
      try {
        await _runJs(
          widget.sourceId == 'jable'
              ? verificationCategoriesFetchScript(
                  'https://jable.tv/categories/',
                )
              : verificationPosterCategoriesFetchScript(const [
                  'https://xojav.tv/categories/',
                  'https://xojav.tv/tags/',
                  'https://xojav.tv/category/',
                  'https://xojav.tv/genres/',
                ]),
          timeout: verificationXoHarvestScriptTimeout,
        );
      } catch (_) {
        return;
      }
      // Attempt cap as a second bound: even if every poll
      // somehow returns instantly, the loop itself terminates.
      var attempts = 0;
      while (attempts++ < 80 && DateTime.now().isBefore(deadline)) {
        await Future<void>.delayed(const Duration(milliseconds: 250));
        final remaining = deadline.difference(DateTime.now());
        if (remaining.isNegative) break;
        final data = await _extract(
          'window.__dtvCategoriesResult ? window.__dtvCategoriesResult : null',
          timeout: remaining < const Duration(seconds: 2)
              ? remaining
              : const Duration(seconds: 2),
        );
        if (data == null) continue;
        DiaryService.add(
          '[VerifyCatalog] source=${widget.sourceId} categories-fetch '
          'ok=${data['ok'] == true} status=${data['status'] ?? '-'} '
          'challenge=${data['challenge'] == true} '
          'rows=${(data['categories'] as List? ?? const []).length}',
        );
        if (data['ok'] == true && data['challenge'] != true && mounted) {
          setState(() => _applySiteCategories(data, fromIndex: true));
        }
        return;
      }
      DiaryService.add(
        '[VerifyCatalog] source=${widget.sourceId} categories-fetch '
        'timeout after ${verificationXoHarvestTimeout.inSeconds}s',
      );
    } finally {
      if (isXo) {
        _xoHarvestLoading = false;
        _xoHarvestFinishedAt = DateTime.now();
        if (mounted) _bumpFilterRevision();
      }
    }
  }

  /// Catalog pagination diagnostic: page/added/next host+path only
  /// (never query/session), so a stuck-at-N report is diagnosable
  /// from the log Chen sends.
  void _logCatalog(int page, int added, String next) {
    final uri = Uri.tryParse(next);
    final nextLabel = uri == null || next.isEmpty
        ? '-'
        : '${uri.host}${uri.path}';
    // Poster-parse diagnostic (counts + image hosts only, never a
    // full URL): separates "no poster address harvested" from
    // "poster host rejected the download" in the log Chen sends
    // back (GetAV/huaduys blank posters, 2026-12-21).
    final withCover = _cards.where((c) => c.cover.isNotEmpty).length;
    final coverHosts = <String>{
      for (final card in _cards)
        if (card.cover.isNotEmpty) Uri.tryParse(card.cover)?.host ?? '',
    }..remove('');
    DiaryService.add(
      '[VerifyCatalog] source=${widget.sourceId} page=$page '
      'added=$added total=${_cards.length} next=$nextLabel '
      'hasMore=$_hasMore covers=$withCover/${_cards.length} '
      'coverHosts=${coverHosts.join(',')}',
    );
  }

  /// Hand the user-passed WebView session to the core so cover
  /// downloads on the site's own domain carry it (GetAV/huaduys
  /// posters invisible, Chen 2026-12-21: applyVerificationSession
  /// existed in the core but Dart never called
  /// setVerificationSession, so the stored session was always
  /// empty and every poster request went out bare). The cookie
  /// stays device-local in the core (0600), is injected only for
  /// that source's allowlisted hosts, and is never logged.
  /// Jable/supjav keep their verified paths untouched.
  Future<void> _harvestVerificationSession() async {
    if (const {'jable', 'supjav'}.contains(widget.sourceId)) return;
    try {
      final pairs = <(String, String)>[];
      if (Platform.isWindows) {
        final cookies =
            await _winController?.getCookies(_activeSeedUrl) ??
            const <win_webview.WebviewCookie>[];
        pairs.addAll([for (final c in cookies) (c.name, c.value)]);
      } else {
        final cookies = await WebViewCookieManager().getCookies(
          domain: Uri.parse(_activeSeedUrl),
        );
        pairs.addAll([for (final c in cookies) (c.name, c.value)]);
      }
      final header = verificationCookieHeader(pairs);
      if (header.isEmpty) {
        // Counts only, never cookie names/values: an empty
        // harvest silently left the core session bare, which
        // reads downstream as a verification wall (Chen
        // 2026-12-24 ppnix/5lxtv detail diagnosis).
        DiaryService.add(
          '[VerifySession] source=${widget.sourceId} '
          'stage=harvest-empty pairs=${pairs.length}',
        );
        return;
      }
      // The session identity is the UA the WebView actually
      // presented when the user passed verification: the
      // configured string on Chromium engines (navigator
      // reports it back verbatim), WKWebView's native identity
      // for iOS javrate/xo. Handing the core the Windows-Chrome
      // string beside a clearance cookie issued to the iPhone
      // identity would mismatch the pair Cloudflare bound
      // together. Fallback is the configured UA, as before.
      var sessionUserAgent =
          verificationWebViewUserAgent(
            sourceId: widget.sourceId,
            isIOS: Platform.isIOS,
          ) ??
          humanVerificationUserAgent;
      try {
        final raw = await _runJs(
          'navigator.userAgent',
          timeout: const Duration(seconds: 2),
        );
        final ua = '${raw ?? ''}'.replaceAll('"', '').trim();
        if (ua.startsWith('Mozilla/')) sessionUserAgent = ua;
      } catch (_) {}
      await widget.repository.setVerificationSession(
        source: widget.sourceId,
        cookieHeader: header,
        userAgent: sessionUserAgent,
      );
    } catch (_) {
      // Session harvest is best-effort cover support; catalog
      // and playback inside the WebView never depend on it.
    }
  }

  /// Wake lazy/IntersectionObserver catalog grids in the
  /// hidden WebView (never scrolled, so below-fold cards and
  /// posters never rendered — huaduys/GetAV sparse
  /// categories). Jable/supjav verified paths untouched.
  Future<void> _scrollCatalogForLazy() async {
    if (const {'jable', 'supjav'}.contains(widget.sourceId)) return;
    try {
      await _runJs(
        'window.scrollTo(0, document.documentElement.scrollHeight);'
        'window.dispatchEvent(new Event("scroll"));'
        'setTimeout(() => window.scrollTo(0, 0), 250);',
      );
    } catch (_) {}
  }

  /// Detail mode poll (gimyai #2986, supjav 2026-12-23):
  /// extract the detail page inside this verified session; a
  /// challenge uncovers the WebView for the user personally,
  /// and once the page reads as this work's detail with bound
  /// episodes the parsed detail pops back automatically — no
  /// extra button, and the native 403/cooldown message never
  /// surfaces.
  Future<void> _maybeResolveWebDetail() async {
    final drama = widget.initialDetailDrama;
    if (drama == null ||
        _detailResolveBusy ||
        _detailResolved ||
        _catalogEntryFailed) {
      return;
    }
    _detailResolveBusy = true;
    try {
      final data = await _extract(
        widget.sourceId == 'supjav'
            ? verificationSupjavDetailExtractScript
            : widget.sourceId == 'huangguo-video'
            ? verificationHuangguoDetailExtractScript
            : verificationGimyaiDetailExtractScript,
      );
      if (!mounted || data == null || _detailResolved) return;
      final pageUrl = '${data['url'] ?? ''}';
      if (data['challenge'] == true) {
        _detailEmptyPolls = 0;
        if (!_challengeSeen) {
          _challengeSeen = true;
          DiaryService.add(
            '[VerifyDetail] source=${widget.sourceId} stage=challenge',
          );
        }
        _revealWebView('請完成瀏覽器驗證，完成後自動載入詳情…');
        return;
      }
      if (pageUrl.isNotEmpty &&
          pageUrl != 'about:blank' &&
          !verificationIsSourceUrl(widget.config, pageUrl)) {
        // Ad hijack / error page: bounded reload of this work's
        // detail address, never the catalog seed.
        if (++_detailHijackReloads > 3) {
          _catalogEntryFailed = true;
          setState(() => _status = '詳情頁載入失敗，請按重試');
          DiaryService.add(
            '[VerifyDetail] source=${widget.sourceId} stage=failed '
            'class=hijack',
          );
          return;
        }
        await _stopLoading();
        await _loadUrl(_initialLoadUrl);
        return;
      }
      // Definitive identity mismatch (gimyai bound page +
      // episodes, another work's title): formal failure now
      // instead of 30 shell polls ending in a misleading
      // no-episodes message, and never the wrong work's
      // detail. supjav binds identity by canonical address
      // inside its parser instead.
      final rawTitle = '${data['title'] ?? ''}'
          .replaceAll(
            RegExp(
              r'\s*(?:線上看|在线看)?\s*[-|—_]\s*(?:Gimy.*|gimyai.*|劇迷.*)$',
              caseSensitive: false,
            ),
            '',
          )
          .trim();
      if (widget.sourceId == 'gimyai' &&
          rawTitle.isNotEmpty &&
          (data['lines'] as List? ?? const []).isNotEmpty &&
          !verificationGimyaiTitleMatches(drama.title, rawTitle)) {
        _catalogEntryFailed = true;
        setState(() {
          _showWebView = false;
          _status = '作品身分不一致，請重新整理目錄後重試';
        });
        DiaryService.add(
          '[VerifyDetail] source=${widget.sourceId} stage=failed '
          'class=identity-mismatch',
        );
        return;
      }
      final parsed = widget.sourceId == 'supjav'
          ? verificationSupjavWebDetail(data, drama)
          : widget.sourceId == 'huangguo-video'
          ? verificationHuangguoWebDetail(data, drama)
          : verificationGimyaiWebDetail(data, drama);
      if (parsed == null) {
        // Loaded but no bound episodes yet (shell still
        // rendering): bounded wait, then formal failure.
        if (++_detailEmptyPolls >= 30) {
          _catalogEntryFailed = true;
          setState(() {
            _showWebView = false;
            _status = widget.sourceId == 'supjav'
                ? '詳情頁讀不到作品資訊，請按重試'
                : '詳情頁讀不到集數，請按重試';
          });
          DiaryService.add(
            '[VerifyDetail] source=${widget.sourceId} stage=failed '
            'class=no-episodes polls=$_detailEmptyPolls',
          );
        } else if (!_showWebView) {
          setState(() => _status = '正在載入詳情…');
        }
        return;
      }
      _detailResolved = true;
      _verified = true;
      _showWebView = false;
      unawaited(HumanVerificationStore.saveVerifiedAt(widget.sourceId));
      DiaryService.add(
        '[VerifyDetail] source=${widget.sourceId} stage=loaded '
        'episodes=${parsed.detail.episodes.length} '
        'seasonCandidates=${parsed.seasonCandidates.length}',
      );
      if (mounted) Navigator.of(context).pop(parsed);
    } finally {
      _detailResolveBusy = false;
    }
  }

  /// Play-mode entry with automatic line switching (gimyai,
  /// Chen #2993): try the primary play page, and on a formal
  /// resolve failure try the same episode's next line by
  /// itself — no 播放線路 picker anywhere. Success pops this
  /// route (popAfterPlay), which unmounts the state and ends
  /// the loop; the user backing out mid-resolve does the same.
  /// Only when every line has failed does the last line's
  /// formal error remain. Without fallback urls this is exactly
  /// the previous single attempt.
  Future<void> _playInitialWithLineFallback() async {
    final urls = <String>[
      widget.initialPlayUrl!,
      for (final url in widget.initialPlayFallbackUrls)
        if (url != widget.initialPlayUrl) url,
    ];
    for (var index = 0; index < urls.length; index++) {
      if (index > 0) {
        _logResolve(
          'line-fallback source=${widget.sourceId} '
          'line=${index + 1}/${urls.length}',
        );
        if (mounted) {
          setState(() => _status = '目前線路無法播放，正在自動切換下一條線路…');
        }
      }
      await _play(
        VerificationCard(
          widget.initialPlayTitle.isEmpty
              ? widget.config.name
              : widget.initialPlayTitle,
          urls[index],
          widget.initialPlayCover,
        ),
        alreadyLoaded: index == 0,
      );
      // Played (route popped) or the user left: never switch.
      if (!mounted) return;
      // Anything but a formal resolve failure (e.g. a revealed
      // verification page still awaiting the user) is not a
      // dead line; do not abandon it for the next line.
      if (!_status.startsWith('播放解析失敗')) return;
    }
  }

  void _notifyCatalogEntered() {
    if (_catalogEnteredNotified) return;
    final callback = widget.onCatalogEntered;
    if (callback == null) return;
    _catalogEnteredNotified = true;
    callback();
  }

  Future<void> _maybeEnterCatalog() async {
    if (widget.initialDetailDrama != null) {
      unawaited(_maybeResolveWebDetail());
      return;
    }
    if (widget.initialPlayUrl != null) {
      if (_initialPlayStarted || _busy) return;
      _initialPlayStarted = true;
      unawaited(_playInitialWithLineFallback());
      return;
    }
    if (_verified || _busy || _catalogEntryFailed) return;
    // Give the challenge page a moment to settle / auto-pass.
    await Future<void>.delayed(const Duration(milliseconds: 800));
    final data = await _extract(_extractCardsJs);
    if (!mounted || data == null) return;
    final pageUrl = '${data['url'] ?? ''}';
    if (pageUrl.isNotEmpty &&
        !verificationIsSourceUrl(widget.config, pageUrl) &&
        pageUrl != 'about:blank') {
      // Ad hijack during verification/catalog load: abort and return to
      // the source page instead of leaving the ad on screen. A
      // WebView TLS error page also lands here (its URL is not a
      // source URL); mirror sources rotate seeds boundedly
      // instead of reloading the broken seed every poll
      // (huaduys www ERR_SSL_PROTOCOL_ERROR loop, Chen #2985).
      _hijackCount++;
      if (await _handleMirrorEntryFailure(
        reason: 'hijack-or-error-page',
        deterministicLoadError: false,
      )) {
        return;
      }
      await _stopLoading();
      setState(() => _status = '已攔截廣告跳轉，正在重新載入驗證頁…');
      await _loadUrl(widget.config.url);
      return;
    }
    final items = _cardsFromExtraction(data);
    // Landing extraction with only a footer/junk card readable
    // must keep waiting for the real listing instead of
    // entering a one-card catalog (huaduys, Chen 2026-12-21;
    // gimyai/GetAV lazy grids likewise); the bounded
    // poll limit still fails formally if nothing renders.
    // Scrolling wakes lazy/IntersectionObserver grids the
    // hidden WebView never scrolled.
    final sparseHuaduys =
        const {
          'huaduys',
          'gimyai',
          'getav',
          'huangguo-video',
        }.contains(widget.sourceId) &&
        items.length < 3 &&
        _catalogEmptyPolls < 8;
    if (sparseHuaduys && data['challenge'] != true) {
      unawaited(_scrollCatalogForLazy());
    }
    if (data['challenge'] != true && (items.isEmpty || sparseHuaduys)) {
      _catalogEmptyPolls++;
    } else {
      _catalogEmptyPolls = 0;
    }
    // GetAV: cards readable but posters still streaming in via
    // RSC — bounded extra polls (scroll wakes lazy grids)
    // instead of freezing a coverless grid at items>=3. A
    // landing page that is about to auto-load the selected
    // category (#2986) never waits: its posters are discarded
    // anyway, and the category load applies its own wait.
    final getavWillLoadCategory =
        widget.sourceId == 'getav' &&
        verificationGetavEntryNeedsCategoryLoad(
          sourceId: widget.sourceId,
          pageUrl: pageUrl,
          categoryUrl: verificationResolveCategory(
            _categories,
            _selectedCategory,
          ).url,
        );
    if (data['challenge'] != true &&
        !getavWillLoadCategory &&
        (verificationGetavPosterWait(
              sourceId: widget.sourceId,
              itemCount: items.length,
              withCover: items
                  .where((c) => c.cover.isNotEmpty || c.coverData.isNotEmpty)
                  .length,
              waits: _getavPosterWaits,
            ) ||
            verificationSupjavPosterWait(
              sourceId: widget.sourceId,
              itemCount: items.length,
              withCover: items
                  .where((c) => c.cover.isNotEmpty || c.coverData.isNotEmpty)
                  .length,
              waits: _getavPosterWaits,
            ))) {
      _getavPosterWaits++;
      unawaited(_scrollCatalogForLazy());
      setState(() => _status = '作品已載入，正在等待海報…');
      return;
    }
    _getavPosterWaits = 0;
    // Poster bytes still fetching in-page (capFetch): the
    // addresses already read as covered, so the wait above
    // never held entry and the bytes landed after the grid
    // froze (matched=40 withCover=40 captured=0). Bounded
    // extra entry polls (the verify poll is ~2s) while
    // fetches are pending; a landing page about to load the
    // selected category never waits, exactly as above.
    if (data['challenge'] != true &&
        !getavWillLoadCategory &&
        verificationGetavCapFetchWait(
          sourceId: widget.sourceId,
          pending: verificationCapFetchPending(data),
          waits: _getavCapFetchWaits,
          maxWaits: 4,
        )) {
      _getavCapFetchWaits++;
      setState(() => _status = '作品已載入，正在等待海報…');
      return;
    }
    _getavCapFetchWaits = 0;
    switch (verificationCatalogEntryDecision(
      challenge: data['challenge'] == true,
      itemCount: sparseHuaduys ? 0 : items.length,
      emptyPolls: _catalogEmptyPolls,
    )) {
      case VerificationCatalogEntry.challenge:
        setState(
          () => _status = '站方仍顯示驗證頁：請在下方頁面親自完成 Cloudflare 驗證（勾選框），完成後會自動載入目錄',
        );
        return;
      case VerificationCatalogEntry.wait:
        setState(() => _status = '驗證頁已載入但讀不到作品，正在等待頁面完成…');
        return;
      case VerificationCatalogEntry.failed:
        // A seed that loads but never yields works (blank/error
        // page on a dead mirror) rotates to the next mirror;
        // only exhausting every seed fails formally.
        if (_hasMirrors &&
            await _handleMirrorEntryFailure(
              reason: 'entry-empty-polls',
              deterministicLoadError: true,
            )) {
          return;
        }
        // Bounded wait exhausted: formal error, no infinite
        // polling. Raw vs filtered counts in the log tell a
        // selector miss apart from an empty page.
        _catalogEntryFailed = true;
        DiaryService.add(
          '[VerifyCatalog] source=${widget.sourceId} entry-failed '
          'raw=${(data['items'] as List? ?? const []).length} '
          'polls=$_catalogEmptyPolls',
        );
        setState(() => _status = '讀不到作品列表：站方頁面已載入但沒有可辨識的作品，請切換分類或重新進入此片源重試');
        return;
      case VerificationCatalogEntry.enter:
        break;
    }
    unawaited(HumanVerificationStore.saveVerifiedAt(widget.sourceId));
    unawaited(_harvestVerificationSession());
    // GetAV: landing-page cards are not the selected category
    // （有碼）; load that category automatically rather than
    // showing the old landing posters until a manual refresh
    // (#2986). Categories apply first so the resolved chip is
    // the site's own; the grid stays empty (status only) while
    // the category loads — old images never impersonate it.
    if (widget.sourceId == 'getav') {
      _applySiteCategories(data);
      final category = verificationResolveCategory(
        _categories,
        _selectedCategory,
      );
      if (verificationGetavEntryNeedsCategoryLoad(
        sourceId: widget.sourceId,
        pageUrl: pageUrl,
        categoryUrl: category.url,
      )) {
        setState(() {
          _verified = true;
          _cards = const [];
          _status = '載入${category.name}…';
        });
        _notifyCatalogEntered();
        unawaited(_navigateAndExtract(category.url, '載入${category.name}…'));
        return;
      }
    }
    setState(() {
      _verified = true;
      _applySiteCategories(data);
      _cards = items;
      // A search page that challenged mid-search and was
      // solved in place enters as that search listing, not
      // as the seed catalog: pagination identity and 載入更多
      // must stay on the search (gimyai/ppnix).
      final enteredSearch =
          pageUrl.isNotEmpty &&
          verificationIsSearchListingUrl(widget.config, pageUrl);
      _catalogBaseUrl = enteredSearch ? pageUrl : _activeSeedUrl;
      _catalogCurrentUrl = pageUrl.isNotEmpty ? pageUrl : _activeSeedUrl;
      _catalogNextUrl = _nextFromExtraction(data, 1);
      _catalogPage = 1;
      _hasMore = _hasMoreFromExtraction(data, items.length, _catalogNextUrl, 1);
      _loadMoreInfo = '';
      _preferredPageShape = '';
      _status = '';
    });
    _logCatalog(1, items.length, _catalogNextUrl);
    _notifyCatalogEntered();
    unawaited(_fetchSiteCategoriesOnce());
    unawaited(_fetchPpnixFiltersOnce());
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
    if (append) {
      await _appendNextPage(page);
      return;
    }
    // Legacy/filter 全部 addresses may still name the vodtype
    // section page; the catalog always loads the aggregate.
    if (widget.sourceId == 'huaduys') {
      url = verificationHuaduysListingUrl(url);
    }
    // Category/search/filter addresses seed on the primary
    // mirror; load them on whichever mirror actually answered.
    url = verificationMirrorRewriteUrl(widget.config, _activeSeedUrl, url);
    final generation = ++_catalogNavGeneration;
    // Previous listing snapshot: a zero-result / timed-out
    // category load keeps the catalog on screen instead of
    // vanishing it (huaduys added=0 total=0, Chen log).
    final previousCards = _cards;
    final previousBaseUrl = _catalogBaseUrl;
    final previousCurrentUrl = _catalogCurrentUrl;
    final previousNextUrl = _catalogNextUrl;
    final previousPage = _catalogPage;
    final previousHasMore = _hasMore;
    final previousSelected = _selectedCategory;
    setState(() {
      _busy = true;
      _status = label;
      // The previous listing's posters must not sit under the
      // new chip while it loads （舊圖冒充新目錄， GetAV #2986,
      // generalized 2026-12-22); clear the grid now. The
      // previousCards snapshot above still restores the old
      // listing whole, with a formal status, if this load
      // definitively fails — never a splice of old posters
      // under new titles. Jable keeps its verified
      // keep-on-screen behavior.
      if (widget.sourceId != 'jable') {
        _cards = const [];
      }
      // 切分類/搜尋/重新整理： pagination state resets with the
      // listing, immediately — a failed or slow category load
      // must never leave the previous category's page/next link
      // armed behind the new chip (載入更多 would append the old
      // category, or silently do nothing while busy).
      _catalogBaseUrl = url;
      _catalogCurrentUrl = url;
      _catalogNextUrl = '';
      _catalogPage = 1;
      _hasMore = false;
      _loadMoreError = '';
      _loadMoreInfo = '';
      _preferredPageShape = '';
    });
    var huaduysSignature = '';
    var huaduysStablePolls = 0;
    var huaduysReloads = 0;
    var huaduysPartial = false;
    var getavSignature = '';
    var getavStablePolls = 0;
    var getavCapFetchWaits = 0;
    // Search acceptance (gimyai/ppnix, see
    // verificationSearchDecision): settling is judged
    // by polls of the matched search page itself, and a
    // 1–2-work / zero-work result is a real search outcome,
    // not a sparse category to reject against the catalog
    // already on screen.
    final isSearchListing = verificationIsSearchListingUrl(
      widget.config,
      url,
    );
    var searchMatchedPolls = 0;
    var searchSignature = '';
    var searchStablePolls = 0;
    var lastRawCount = -1;
    var lastItemCount = -1;
    var lastPagePath = '';
    try {
      await _loadUrl(url, timeout: const Duration(seconds: 10));
      // A search page that only matches late (slow search /
      // canonical redirect) still gets its full matched-poll
      // settle budget instead of expiring on the global cap.
      for (
        var attempt = 0;
        attempt < 24 ||
            (isSearchListing &&
                searchMatchedPolls > 0 &&
                searchMatchedPolls < 12 &&
                attempt < 40);
        attempt++
      ) {
        await Future<void>.delayed(const Duration(milliseconds: 700));
        if (generation != _catalogNavGeneration) return;
        final data = await _extract(_extractCardsJs);
        if (generation != _catalogNavGeneration) return;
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
        lastRawCount = (data?['items'] as List? ?? const []).length;
        lastItemCount = items.length;
        lastPagePath = Uri.tryParse('${data?['url'] ?? ''}')?.path ?? '';
        if (isSearchListing) {
          searchMatchedPolls++;
          final signature =
              '${items.length}|${items.map((c) => c.url).join('|')}';
          searchStablePolls = signature == searchSignature
              ? searchStablePolls + 1
              : 1;
          searchSignature = signature;
          final decision = verificationSearchDecision(
            itemCount: items.length,
            matchedPolls: searchMatchedPolls,
            stablePolls: searchStablePolls,
          );
          if (decision == VerificationSearchDecision.wait) {
            if (searchMatchedPolls >= 2) {
              unawaited(_scrollCatalogForLazy());
            }
            continue;
          }
          // Counts only (never the keyword): raw vs filtered
          // separates "site returned nothing" from "cards
          // harvested but filtered" in Chen's next log.
          DiaryService.add(
            '[VerifyCatalog] source=${widget.sourceId} search '
            'decision=${decision.name} attempt=$attempt '
            'matchedPolls=$searchMatchedPolls '
            'raw=${(data?['items'] as List? ?? const []).length} '
            'items=${items.length}',
          );
          if (decision == VerificationSearchDecision.empty) {
            if (mounted) {
              setState(() {
                _verified = true;
                _applySiteCategories(data);
                _cards = const [];
                _catalogBaseUrl = url;
                _catalogCurrentUrl = '${data?['url'] ?? url}';
                _catalogNextUrl = '';
                _catalogPage = page;
                _hasMore = false;
                _status = '找不到作品，請換個關鍵字';
                _loadMoreError = '';
              });
              _logCatalog(page, 0, '');
              _notifyCatalogEntered();
            }
            return;
          }
          // Accept: fall through to the shared accept below,
          // bypassing the category sparse/zero-result guards.
        }
        // A footer-only / partially rendered extraction must not
        // win over the real listing still rendering (huaduys
        // category showing a single junk card, Chen 2026-12-21):
        // keep polling a few rounds when only a handful of cards
        // are readable on the generic verification sources.
        // Sparse is never a finished catalog while a fuller
        // one is on screen: at attempt 8 the old code fell
        // through and replaced the whole grid with 1-2 junk
        // cards (huaduys 分類載入後消失, Chen 2026-12-22).
        // Keep polling; the zero-result restore below owns
        // the end state. A genuinely tiny first catalog
        // (nothing fuller to keep) still enters. xo's empty
        // extraction waits the full sparse budget — its grid
        // swaps in late (verificationSparseCatalogWait). A
        // A search result is exempt: 1-2/zero works is a
        // real search outcome (see isSearchListing above).
        if (!isSearchListing &&
            verificationSparseCatalogWait(
              sourceId: widget.sourceId,
              itemCount: items.length,
              previousCount: previousCards.length,
              attempt: attempt,
            )) {
          if (attempt >= 2) unawaited(_scrollCatalogForLazy());
          continue;
        }
        if (!isSearchListing &&
            (items.isEmpty ||
                (items.length < 3 && previousCards.length >= 3))) {
          // Target page reached but still empty/sparse after
          // settling.
          // Zero results never overwrite an existing catalog:
          // keep the previous listing on screen with a formal
          // status (huaduys category vanishing, Chen log). A
          // first-ever empty load shows the no-result state.
          if (attempt >= 8 && mounted) {
            setState(() {
              _verified = true;
              _applySiteCategories(data);
              if (previousCards.isNotEmpty) {
                _cards = previousCards;
                _catalogBaseUrl = previousBaseUrl;
                _catalogCurrentUrl = previousCurrentUrl;
                _catalogNextUrl = previousNextUrl;
                _catalogPage = previousPage;
                _hasMore = previousHasMore;
                _selectedCategory = previousSelected;
                _status = '此分類讀不到作品，已保留目前目錄，請重試或切換分類';
              } else {
                _cards = const [];
                _catalogBaseUrl = url;
                _catalogCurrentUrl = '${data?['url'] ?? url}';
                _catalogNextUrl = '';
                _catalogPage = page;
                _hasMore = false;
                _status = '找不到作品，請換個關鍵字或分類';
              }
              _loadMoreError = '';
            });
            if (widget.sourceId == 'xo') {
              DiaryService.add(
                '[VerifyCatalog] source=xo listing-empty '
                'target=${Uri.tryParse(url)?.path ?? ''} '
                'served=$lastPagePath raw=$lastRawCount '
                'items=$lastItemCount attempt=$attempt',
              );
            }
            _logCatalog(page, 0, '');
            return;
          }
          continue;
        }
        // huaduys vodshow pages: a first poll can catch the
        // page still streaming, and the site often truncates
        // the response mid-page (27–35 of 40 works, pager cut
        // off — verified live 2026-12-22). Accepting that as
        // page 1 loses the rest of the page forever once
        // pagination advances (Chen #2979). Wait for a stable
        // card set, reload a stable short page twice, and if
        // it still answers short keep what arrived as a
        // partial page: pagination stays on this page so
        // 載入更多 re-fetches and merges the missing works
        // instead of skipping them.
        if (widget.sourceId == 'huaduys' &&
            url.contains('/vodshow/') &&
            items.isNotEmpty) {
          final signature =
              '${items.length}|${items.first.url}|${items.last.url}';
          huaduysStablePolls = signature == huaduysSignature
              ? huaduysStablePolls + 1
              : 1;
          huaduysSignature = signature;
          if (items.length < verificationHuaduysPageSize &&
              huaduysStablePolls < 2 &&
              attempt < 20) {
            continue;
          }
          final pageRows = data?['pages'];
          final short = verificationHuaduysShortPage(
            url: '${data?['url'] ?? url}',
            itemCount: items.length,
            nextUrl: _nextFromExtraction(data, page),
            pagerExhausted:
                pageRows is List &&
                verificationPagerExhausted(
                  widget.config,
                  pageRows,
                  page,
                  currentUrl: '${data?['url'] ?? url}',
                ),
          );
          if (short && attempt < 20) {
            if (huaduysReloads < 2) {
              huaduysReloads++;
              huaduysStablePolls = 0;
              huaduysSignature = '';
              await _loadUrl(url, timeout: const Duration(seconds: 10));
              continue;
            }
            huaduysPartial = true;
          }
        }
        // GetAV poster wait (see _maybeEnterCatalog): a category
        // whose cards landed before their RSC localImg posters
        // polls a bounded few more rounds instead of freezing
        // coverless; attempt bound guarantees entry regardless.
        if (attempt < 8 &&
            (verificationGetavPosterWait(
                  sourceId: widget.sourceId,
                  itemCount: items.length,
                  withCover: items
                      .where(
                        (c) => c.cover.isNotEmpty || c.coverData.isNotEmpty,
                      )
                      .length,
                  waits: attempt,
                ) ||
                verificationSupjavPosterWait(
                  sourceId: widget.sourceId,
                  itemCount: items.length,
                  withCover: items
                      .where(
                        (c) => c.cover.isNotEmpty || c.coverData.isNotEmpty,
                      )
                      .length,
                  waits: attempt,
                ))) {
          unawaited(_scrollCatalogForLazy());
          continue;
        }
        // GetAV stability (Chen #2993 有碼數量不完整）: cards
        // and posters stream in after the first readable
        // snapshot; accept only a settled page (two identical
        // signatures), bounded so a never-settling page still
        // enters. Scrolling wakes the lazy grid meanwhile.
        if (widget.sourceId == 'getav' && items.length >= 3) {
          final signature = verificationCatalogSignature(items);
          getavStablePolls = signature == getavSignature
              ? getavStablePolls + 1
              : 1;
          getavSignature = signature;
          if (verificationGetavStableWait(
            sourceId: widget.sourceId,
            stablePolls: getavStablePolls,
            attempt: attempt,
            maxAttempt: 20,
          )) {
            unawaited(_scrollCatalogForLazy());
            continue;
          }
        }
        // Poster bytes still fetching (capFetch): two stable
        // signatures (~1.4s) accepted the page while the
        // in-page fetches were still pending, truncating the
        // byte backfill. Bounded extra polls while pending;
        // the attempt guard keeps the accept inside the loop
        // budget instead of timing the listing out.
        if (attempt < 20 &&
            verificationGetavCapFetchWait(
              sourceId: widget.sourceId,
              pending: verificationCapFetchPending(data),
              waits: getavCapFetchWaits,
              maxWaits: 8,
            )) {
          getavCapFetchWaits++;
          unawaited(_scrollCatalogForLazy());
          continue;
        }
        unawaited(HumanVerificationStore.saveVerifiedAt(widget.sourceId));
        unawaited(_harvestVerificationSession());
        if (mounted) {
          setState(() {
            _verified = true;
            _applySiteCategories(data);
            final next = _nextFromExtraction(data, page);
            _cards = items;
            _catalogBaseUrl = url;
            _catalogCurrentUrl = '${data?['url'] ?? url}';
            _hasMore = huaduysPartial
                ? true
                : _hasMoreFromExtraction(data, items.length, next, page);
            _catalogNextUrl = huaduysPartial ? '' : next;
            _catalogPage = huaduysPartial ? page - 1 : page;
            _status = huaduysPartial ? '站方回應不完整，已顯示目前讀到的作品，按載入更多可補齊這一頁' : '';
            _loadMoreError = '';
            _loadMoreInfo = huaduysPartial ? '共${items.length}部（這一頁尚未讀完整）' : '';
          });
          _logCatalog(page, items.length, _catalogNextUrl);
          _notifyCatalogEntered();
          unawaited(_fetchSiteCategoriesOnce());
          unawaited(_fetchPpnixFiltersOnce());
        }
        return;
      }
      if (mounted && generation == _catalogNavGeneration) {
        if (widget.sourceId == 'xo') {
          DiaryService.add(
            '[VerifyCatalog] source=xo listing-timeout '
            'target=${Uri.tryParse(url)?.path ?? ''} '
            'served=$lastPagePath raw=$lastRawCount '
            'items=$lastItemCount',
          );
        }
        if (isSearchListing) {
          // Counts only (never the keyword): matchedPolls=0
          // separates "target never matched" (canonical shape
          // still wrong) from "matched but no cards".
          DiaryService.add(
            '[VerifyCatalog] source=${widget.sourceId} '
            'search-timeout matchedPolls=$searchMatchedPolls '
            'raw=$lastRawCount items=$lastItemCount',
          );
        }
        setState(() {
          if (previousCards.isNotEmpty) {
            _cards = previousCards;
            _catalogBaseUrl = previousBaseUrl;
            _catalogCurrentUrl = previousCurrentUrl;
            _catalogNextUrl = previousNextUrl;
            _catalogPage = previousPage;
            _hasMore = previousHasMore;
            _selectedCategory = previousSelected;
          }
          _loadMoreError = '';
          _status = '載入逾時：站方沒有回應作品列表，已保留目前目錄，請檢查網路後重試';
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

  /// 載入更多： try, in order, the site's own next link, the
  /// remembered winning address shape, each other derived
  /// shape, and only lastly the in-page mechanism (infinite
  /// scroll / the site's own load-more button) — accepting the
  /// first that yields genuinely new cards of this listing.
  /// The in-page attempt used to run FIRST whenever no site
  /// next link was harvested: it reloads the whole listing and
  /// settles for seconds before any address shape is even
  /// tried, which read as 載入更多沒反應 (Chen #2972 javrate).
  /// A candidate that definitively re-serves this page is
  /// exhausted and the next shape is tried; only when every
  /// candidate is definitively exhausted is the catalog
  /// finished （已經看到這裡的全部劇集）. A page that advanced
  /// but added no new cards after dedup is NOT the end while
  /// the site says pagination continues: fetching continues
  /// to further pages within this press, bounded to 4 pages,
  /// then keeps the button armed with the progress shown
  /// (xo #2972). Inconclusive timeouts likewise keep the
  /// button armed for retry with the failure shown at the
  /// button. Jable/supjav keep their verified single
  /// derivation and poll timing.
  Future<void> _appendNextPage(int page) async {
    setState(() {
      _loadingMore = true;
      _loadMoreError = '';
      _loadMoreInfo = '載入更多…（第$page頁）';
    });
    final pressClock = Stopwatch()..start();
    try {
      var targetPage = page;
      // Bounded continuation past duplicate/empty pages.
      for (var hop = 0; hop < 4; hop++) {
        if (!mounted) return;
        if (hop > 0) {
          setState(() => _loadMoreInfo = '載入更多…（第$targetPage頁）');
        }
        final siteNext = _catalogNextUrl;
        final urls = verificationOrderPageCandidates(
          verificationNextPageCandidates(
            widget.config,
            _catalogBaseUrl,
            targetPage,
            siteNext: siteNext,
          ),
          _preferredPageShape,
          targetPage,
          keepFirst: siteNext.isNotEmpty,
        );
        final verifiedShape = const {
          'jable',
          'supjav',
          'ppnix',
        }.contains(widget.sourceId);
        // null = in-page site-pager/load-more attempt: it
        // reloads the current listing, the slowest candidate,
        // so it runs last — unless it is the mechanism that
        // actually paged this listing last time (xo: every
        // derived address re-serves page 1 and only the
        // site's own pager click advances, Chen 2026-12-21),
        // when re-walking the dead shapes first would waste
        // the press.
        // xo: the site's own pager is the only mechanism that
        // advances its grid (every derived address re-serves
        // page 1, Chen 2026-12-21 log); walking six dead
        // shapes first on every category's first press read
        // as 載入更多卡住. Its in-page attempt goes first.
        final inPageFirst =
            _preferredPageShape == 'in-page' || widget.sourceId == 'xo';
        final attempts = <String?>[
          if (!verifiedShape && inPageFirst) null,
          ...urls,
          if (!verifiedShape && !inPageFirst) null,
        ];
        var definitive = 0;
        var inconclusive = 0;
        var duplicate = false;
        for (final attempt in attempts) {
          if (!mounted) return;
          // One press, one bounded wait: past ~45s the press
          // ends in the formal retry state below instead of
          // spinning at the button indefinitely.
          if (pressClock.elapsed > const Duration(seconds: 45)) {
            inconclusive++;
            break;
          }
          final result = await _tryAppendCandidate(attempt, targetPage);
          if (result == 'added') return;
          if (result == 'challenge') {
            if (mounted) {
              setState(() {
                _verified = false;
                _hasMore = false;
                _loadMoreInfo = '';
                _status = '驗證已過期或站方仍阻擋：請在下方頁面重新完成人工驗證，完成後會自動載入';
              });
            }
            return;
          }
          if (result == 'duplicate') {
            // Pagination advanced with no new cards; state was
            // updated by the candidate. Fetch the next page in
            // this same press instead of declaring the end.
            duplicate = true;
            break;
          }
          if (result == 'exhausted') {
            definitive++;
          } else {
            inconclusive++;
          }
        }
        if (duplicate) {
          targetPage = _catalogPage + 1;
          if (targetPage > verificationCatalogPageCap(widget.config)) {
            setState(() {
              _hasMore = false;
              _loadMoreInfo = '';
            });
            return;
          }
          continue;
        }
        if (!mounted) return;
        if (definitive > 0 && inconclusive == 0) {
          // Every shape definitively added nothing and the site
          // offers no further page: the end, shown at the
          // button as 已經看到這裡的全部劇集.
          setState(() {
            _hasMore = false;
            _catalogNextUrl = '';
            _status = '';
            _loadMoreError = '';
            _loadMoreInfo = '共${_cards.length}部';
          });
          _logCatalog(targetPage, 0, '');
        } else {
          setState(() {
            // A timed-out page after duplicate hops must be
            // re-fetched on retry, not skipped: rewind to the
            // page before it and drop the beyond-it next link.
            if (_catalogPage >= targetPage) {
              _catalogPage = targetPage - 1;
              _catalogNextUrl = '';
            }
            _hasMore = true;
            _loadMoreError = '載入更多失敗：站方沒有回應，可再按載入更多重試';
            _loadMoreInfo = '共${_cards.length}部';
            _status = '載入更多失敗：站方沒有回應，已顯示目前目錄，可再按載入更多重試';
          });
          _logCatalog(targetPage, 0, _catalogNextUrl);
        }
        return;
      }
      // Bounded duplicate continuation used up while the site
      // still offers more pages: keep the button armed and say
      // where pagination reached — never claim the catalog is
      // finished.
      if (!mounted) return;
      setState(() {
        _hasMore = true;
        _loadMoreInfo = '已載入到第$_catalogPage頁，共${_cards.length}部，可再按載入更多';
        _loadMoreError = '';
      });
      _logCatalog(_catalogPage, 0, _catalogNextUrl);
    } finally {
      if (mounted) {
        setState(() => _loadingMore = false);
      }
      final pending = _pendingCatalogNav;
      _pendingCatalogNav = null;
      if (pending != null && mounted) {
        unawaited(_navigateAndExtract(pending.url, pending.label));
      }
    }
  }

  /// One 載入更多 candidate: [url] navigates to that address;
  /// null reloads the current listing page and drives its own
  /// infinite-scroll / load-more button. Returns 'added' (new
  /// cards appended), 'duplicate' (page advanced, no new cards
  /// after dedup, site says more pages exist — pagination
  /// state updated), 'exhausted' (this listing definitively
  /// answered with no new cards and no further page),
  /// 'challenge', or 'inconclusive' (no definitive answer —
  /// retryable).
  Future<String> _tryAppendCandidate(String? url, int page) async {
    // Mark the current document: extraction still carrying the
    // mark is the stale previous page, however long navigation
    // takes — it must neither satisfy nor exhaust this attempt.
    final token = '${DateTime.now().microsecondsSinceEpoch}';
    try {
      await _runJs("window.__dtvNavMark = '$token'");
    } catch (_) {}
    await _loadUrl(
      url ??
          (_catalogCurrentUrl.isNotEmpty
              ? _catalogCurrentUrl
              : _catalogBaseUrl),
      timeout: const Duration(seconds: 10),
    );
    final verifiedShape = const {'jable', 'supjav'}.contains(widget.sourceId);
    // Faster polling off the verified shapes: a rendered next
    // page is accepted on the first poll that sees it, and a
    // wrong shape is abandoned in ~0.7s instead of ~2.8s.
    final poll = Duration(milliseconds: verifiedShape ? 700 : 350);
    var settledNoNew = 0;
    var misses = 0;
    var lastItemSignature = '';
    var stablePolls = 0;
    var capFetchWaits = 0;
    // In-page attempt: the listing reloads at its current
    // address, so reaching [page] may take several presses of
    // the site's next/load-more control (scheduled in-page).
    // Cards are not accepted until those presses have had
    // time to land (an intermediate page's new cards would
    // be appended under the target page number and the real
    // target skipped next press), unless the landed address
    // itself names the target page.
    final inPageStartPage =
        verificationListingPageNumber(_catalogCurrentUrl) ?? 1;
    final inPageClicksRaw = page - inPageStartPage;
    final inPageClicks = url != null || inPageClicksRaw < 1
        ? 1
        : inPageClicksRaw > 40
        ? 40
        : inPageClicksRaw;
    final inPageAcceptAfterMs = inPageClicks * 900;
    final candidateClock = Stopwatch()..start();
    var inPageClickResult = '';
    var maxAttempts = verifiedShape ? 16 : 24;
    for (var attempt = 0; attempt < maxAttempts; attempt++) {
      await Future<void>.delayed(poll);
      if (url == null && settledNoNew > 0) {
        // On the listing with no new cards yet: scroll and
        // press the site's own pager/load-more control for
        // the target page (once per document; the token says
        // whether the site offered a next page at all).
        try {
          final raw = await _runJs(
            verificationInPageLoadMoreScript(page, inPageClicks),
          );
          inPageClickResult = '${raw ?? ''}'.replaceAll('"', '');
          if (inPageClickResult.startsWith('clicked-') && maxAttempts < 48) {
            // Scheduled presses + AJAX settle need a longer
            // window than a plain navigation candidate.
            maxAttempts = 48;
          }
        } catch (_) {}
      }
      final data = await _extract(_extractCardsJs);
      if (data == null) continue;
      if (data['challenge'] == true) return 'challenge';
      if ('${data['navMark'] ?? ''}' == token) continue; // stale DOM
      final pageUrl = '${data['url'] ?? ''}';
      if (pageUrl.isEmpty || pageUrl == 'about:blank') continue;
      if (!verificationIsSourceUrl(widget.config, pageUrl)) {
        // Ad hijack / foreign landing: not a definitive answer.
        if (++misses >= 5) return 'inconclusive';
        continue;
      }
      final sameListing = verificationSameListing(pageUrl, _catalogBaseUrl);
      final matchesTarget =
          url != null &&
          verificationExtractionMatchesTarget(widget.config, data, url, page);
      final items = _cardsFromExtraction(data);
      final newCount = verificationNewCardCount(_cards, items);
      // A changing card set is a page still rendering (xo
      // grid swaps in after the shell): it must not settle
      // as a duplicate on the first identical polls.
      final itemSignature = items.isEmpty
          ? ''
          : '${items.length}|${items.first.url}|${items.last.url}|'
                '${items.where((c) => c.cover.isNotEmpty).length}'
                // GetAV appended pages settle on captures too
                // (see verificationCatalogSignature).
                '${widget.sourceId == 'getav' ? '|${items.where((c) => c.coverData.isNotEmpty).length}' : ''}';
      stablePolls =
          itemSignature.isNotEmpty && itemSignature == lastItemSignature
          ? stablePolls + 1
          : 1;
      if (itemSignature != lastItemSignature) {
        lastItemSignature = itemSignature;
        settledNoNew = 0;
      }
      // huaduys vodshow page answered short (truncated
      // response, pager cut off — verified live 2026-12-22):
      // never advance past its unseen works and never read
      // it as a finished catalog (Chen #2979). A stable short
      // page with new cards merges as a partial page below;
      // with none it is inconclusive and retryable.
      final huaduysVodShow =
          widget.sourceId == 'huaduys' && pageUrl.contains('/vodshow/');
      final huaduysPageRows = data['pages'];
      final huaduysPagerExhausted =
          huaduysPageRows is List &&
          verificationPagerExhausted(
            widget.config,
            huaduysPageRows,
            page,
            currentUrl: pageUrl,
          );
      final huaduysShort =
          huaduysVodShow &&
          verificationHuaduysShortPage(
            url: pageUrl,
            itemCount: items.length,
            nextUrl: _nextFromExtraction(data, page),
            pagerExhausted: huaduysPagerExhausted,
          );
      // Still streaming: wait for the card set to settle
      // before judging a not-full huaduys page.
      if (huaduysVodShow &&
          items.isNotEmpty &&
          items.length < verificationHuaduysPageSize &&
          stablePolls < 2 &&
          attempt < maxAttempts - 1 &&
          (sameListing || matchesTarget)) {
        continue;
      }
      final inPagePressesPending =
          url == null &&
          inPageClicks > 1 &&
          inPageClickResult.startsWith('clicked-') &&
          inPageClickResult != 'clicked-numbered' &&
          verificationListingPageNumber(pageUrl) != page &&
          candidateClock.elapsedMilliseconds < inPageAcceptAfterMs;
      // GetAV stability (Chen #2993): an appended page whose
      // cards/posters are still streaming in must settle
      // before acceptance — the first poll with any new card
      // merged a partial page and pagination advanced past
      // the works (and posters) not yet landed. Bounded by
      // the poll budget; the settled page then accepts below.
      if (items.isNotEmpty &&
          newCount > 0 &&
          (sameListing || matchesTarget) &&
          verificationGetavStableWait(
            sourceId: widget.sourceId,
            stablePolls: stablePolls,
            attempt: attempt,
            maxAttempt: maxAttempts - 1,
          )) {
        continue;
      }
      // Poster bytes still fetching (capFetch): the append
      // stability window is even shorter (350ms polls), so
      // appended pages accepted before any byte landed.
      // Bounded extra polls while pending, with the attempt
      // budget extended once so the wait cannot eat the
      // accept poll and read as inconclusive.
      if (items.isNotEmpty &&
          newCount > 0 &&
          !inPagePressesPending &&
          (sameListing || matchesTarget) &&
          verificationGetavCapFetchWait(
            sourceId: widget.sourceId,
            pending: verificationCapFetchPending(data),
            waits: capFetchWaits,
            maxWaits: 12,
          )) {
        capFetchWaits++;
        if (maxAttempts < 40) maxAttempts = 40;
        continue;
      }
      // Never accept on page number alone: an invalid shape can
      // redirect to the home listing's page 2, whose new cards
      // are not this category's.
      if (items.isNotEmpty &&
          newCount > 0 &&
          !inPagePressesPending &&
          (sameListing || matchesTarget)) {
        unawaited(HumanVerificationStore.saveVerifiedAt(widget.sourceId));
        unawaited(_harvestVerificationSession());
        if (!mounted) return 'added';
        var added = 0;
        setState(() {
          _verified = true;
          _applySiteCategories(data);
          final next = _nextFromExtraction(data, page);
          var merged = verificationMergeCards([
            ..._cards,
            ...items,
          ], sourceId: widget.sourceId);
          if (verificationPosterBoundSources.contains(widget.sourceId)) {
            merged = verificationBindSharedCovers(merged);
          }
          // 5lxtv grouping can absorb a page's new episodes
          // into shown works: the card delta understates (or
          // goes negative), the episode-aware count does not.
          added = widget.sourceId == '5lxtv'
              ? newCount
              : merged.length - _cards.length;
          _cards = merged;
          _catalogCurrentUrl = pageUrl;
          // A short (truncated) page merges what arrived but
          // pagination stays on this page, so the next press
          // re-fetches it and distinct-new merging補齊 the
          // works the short response never showed.
          _catalogNextUrl = huaduysShort ? '' : next;
          _catalogPage = huaduysShort ? page - 1 : page;
          // No added>0 gate and no card-count end for
          // xo/javrate/huaduys: only the site's pager / an
          // exhausted attempt ends it.
          _hasMore = huaduysShort
              ? true
              : _hasMoreFromExtraction(data, items.length, next, page);
          _preferredPageShape = url != null
              ? verificationPageShapeOf(url, page)
              : 'in-page';
          _status = huaduysShort ? '站方回應不完整，已顯示目前讀到的作品，按載入更多可補齊這一頁' : '';
          _loadMoreError = '';
          _loadMoreInfo = huaduysShort
              ? '新增$added部，共${_cards.length}部（這一頁尚未讀完整）'
              : '新增$added部，共${_cards.length}部';
        });
        _logCatalog(page, added, _catalogNextUrl);
        unawaited(_fetchSiteCategoriesOnce());
        return 'added';
      }
      if (sameListing || matchesTarget) {
        // This listing answered with only already-shown (or no)
        // cards. A rendered duplicate page settles fast; an
        // empty page may still be lazy-rendering, and the
        // in-page mechanism needs polls to fetch. Then decide:
        // advanced-with-more-pages continues (duplicate), a
        // re-served page 1 exhausts this shape.
        final settleLimit = verifiedShape
            ? 4
            : url == null
            ? 10
            : items.isEmpty
            ? 5
            : 2;
        if (inPagePressesPending) {
          // Scheduled site-pager presses are still landing;
          // this duplicate reading is an intermediate page.
          settledNoNew = 0;
        } else if (++settledNoNew >= settleLimit) {
          // A short or empty huaduys answer with no pager
          // evidence of the end is a truncated response, not
          // a finished catalog: retryable, never exhausted.
          if (huaduysShort ||
              (huaduysVodShow && items.isEmpty && !huaduysPagerExhausted)) {
            return 'inconclusive';
          }
          final next = _nextFromExtraction(data, page);
          if (!verifiedShape &&
              verificationDuplicatePageContinues(
                newCount: newCount,
                actualPage: verificationListingPageNumber(pageUrl),
                targetPage: page,
                nextUrl: next,
                nextPage: verificationListingPageNumber(next),
                // The site's own control was pressed for this
                // page and still served only shown cards: a
                // genuine duplicate page, keep fetching. No
                // control to press ('none') is the site
                // offering no next page: exhausted, finished.
                siteMechanismClicked:
                    url == null && inPageClickResult.startsWith('clicked-'),
                candidateNamedTargetPage:
                    url != null && verificationListingPageNumber(url) == page,
              )) {
            if (mounted) {
              setState(() {
                _catalogCurrentUrl = pageUrl;
                _catalogNextUrl = next;
                _catalogPage = page;
                _hasMore = true;
                _preferredPageShape = url != null
                    ? verificationPageShapeOf(url, page)
                    : 'in-page';
              });
            }
            _logCatalog(page, 0, next);
            return 'duplicate';
          }
          return 'exhausted';
        }
      } else {
        // Redirected to another listing/home: this address shape
        // does not page this catalog.
        if (++misses >= (verifiedShape ? 4 : 3)) return 'exhausted';
      }
    }
    return 'inconclusive';
  }

  /// Scroll/button pagination for 全部/最新 and search alike: the
  /// listing's own next link first, registry-shaped derivation as
  /// fallback; appended pages are deduplicated by work URL.
  /// A click that cannot run still answers visibly at the button
  /// instead of silently returning （沒反應）.
  Future<void> _loadMore() async {
    if (_loadingMore) return;
    if (_busy) {
      setState(() => _loadMoreError = '正在載入目錄，請稍候再按載入更多');
      return;
    }
    if (!_hasMore || _catalogBaseUrl.isEmpty) {
      setState(() => _loadMoreError = '目錄尚未載入完成，請稍候再試');
      return;
    }
    final nextPage = _catalogPage + 1;
    if (nextPage > verificationCatalogPageCap(widget.config)) {
      setState(() => _hasMore = false);
      return;
    }
    await _navigateAndExtract(
      _catalogNextUrl,
      '載入更多…',
      append: true,
      page: nextPage,
    );
  }

  /// Streams from a fetch-parse result or a detail/navigate
  /// extraction payload, including packed-script blocks (the
  /// detail page's own player config may be packed too).
  List<String> _streamsFromFetched(
    Map<String, dynamic>? fetched, {
    bool detailDom = false,
  }) {
    if (fetched == null) return const [];
    // Identity filter for extracted (non-guard) streams: a Jable
    // CDN stream inside supjav is the previous Jable title, and
    // on a Jable detail page only the hlsUrl variable (detail DOM,
    // page slug already verified by the caller) or streams
    // carrying this slug may play — the page's related-title
    // preview streams must never win (Chen 2026-12-20).
    bool identityOk(String url, {bool isHlsUrl = false}) {
      final host = Uri.tryParse(url)?.host ?? '';
      if (verificationIsAdHost(host)) {
        _logEmbedBlocked(url, reason: 'ad-host');
        return false;
      }
      if (widget.sourceId == 'supjav' && verificationIsJableCdnHost(host)) {
        // Bound by the line being parsed: a stream inside this
        // play's authorized/known embed line is that line's,
        // whatever CDN it uses. Detail-DOM extraction keeps the
        // rejection (ambient preview / previous-title leak).
        final lineBound =
            !detailDom &&
            (_embedAuthorization.isAuthorized(_resolveEmbedHost) ||
                verificationIsKnownEmbedHost(widget.config, _resolveEmbedHost));
        if (!lineBound) {
          _logResolve(
            'stream-rejected reason=foreign-cdn stage=$_resolveStage '
            'embed=$_embedIndex origin=extract host=$host '
            'gen=$_resolveGeneration',
          );
          return false;
        }
      }
      if ((widget.sourceId == 'getav' || widget.sourceId == 'javrate') &&
          verificationIsAdStreamUrl(url)) {
        _logEmbedBlocked(url, reason: 'ad-stream');
        return false;
      }
      if (!verificationLineIdentityOk(
        sourceId: widget.sourceId,
        url: url,
        detailUrl: _resolveDetailUrl,
      )) {
        return false;
      }
      if (detailDom && widget.sourceId == 'jable' && !isHlsUrl) {
        final slug = verificationDetailSlug(_resolveDetailUrl);
        return slug.isNotEmpty &&
            Uri.decodeFull(url).toLowerCase().contains(slug);
      }
      return true;
    }

    if (widget.sourceId == 'huaduys') {
      // Only the selected work's player-config stream counts
      // (verificationHuaduysBoundStreams): the flat HTML scan's
      // ambient/preview/related streams are the same on every
      // page and opened as 串片 (Chen #2986). A fetch/navigate
      // extraction from this work's id-bound play line is
      // page-bound, so its id-less config counts; the detail
      // page's does not.
      final bound = verificationHuaduysBoundStreams(
        playerStreams: fetched['playerStreams'] is List
            ? fetched['playerStreams'] as List
            : const [],
        detailUrl: _resolveDetailUrl,
        pageBound:
            !detailDom &&
            verificationHuaduysWorkId(
                  '${fetched['finalUrl'] ?? fetched['url'] ?? ''}',
                ) ==
                verificationHuaduysWorkId(_resolveDetailUrl) &&
            verificationHuaduysWorkId(_resolveDetailUrl).isNotEmpty,
      ).where(identityOk).toList();
      if (bound.isEmpty &&
          _stringList(fetched['streams']).isNotEmpty &&
          _loggedRejected.add('huaduys-unbound:$_resolveGeneration')) {
        _logResolve(
          'stream-rejected reason=unbound-config stage=$_resolveStage '
          'embed=$_embedIndex origin=extract '
          'gen=$_resolveGeneration',
        );
      }
      return bound;
    }
    final hlsUrl = '${fetched['hlsUrl'] ?? ''}';
    if (hlsUrl.startsWith('http') && identityOk(hlsUrl, isHlsUrl: true)) {
      return [hlsUrl];
    }
    // javrate: the player page's named initialSignedUrl is
    // this title's feature playlist and expires in ~30s
    // (Chen #2993). When the page names a signed address,
    // ONLY it (and the signedUrl form) may play: the
    // generic scan beside it is ambient/related/unsigned
    // playlists, and probing each in turn both spent the
    // signed window and could open another film as a
    // "bound" stream. A signed probe failure falls to
    // player activation for a fresh address, never to the
    // ambient scan. Without a named signed address the
    // generic scan ranks reference-zone first.
    if (widget.sourceId == 'javrate') {
      final base = '${fetched['finalUrl'] ?? fetched['url'] ?? ''}';
      // Authorization config from this player page, for the
      // isolated renewal session; a later line's config
      // replaces an earlier line's, matching the stream
      // that line produces. Presence only is ever logged.
      final authConfig = VerificationJavrateAuthConfig.fromExtracted(
        fetched['javrateAuth'],
        base.startsWith('http') ? base : _resolveEmbedUrl,
      );
      if (authConfig != null && authConfig.playerUrl.contains('/player/')) {
        _javrateAuthConfig = authConfig;
      }
      final signed = verificationJavrateSignedStreams(
        fetched['signedStreams'] is List
            ? fetched['signedStreams'] as List
            : const [],
        base.startsWith('http') ? base : _resolveEmbedUrl,
      ).where(identityOk).toList();
      if (signed.isNotEmpty) return signed;
      final generic = _stringList(
        fetched['streams'],
      ).where(identityOk).toList();
      for (final snippet in (fetched['packed'] as List? ?? const []).map(
        (e) => '$e',
      )) {
        final unpacked = verificationUnpackPacked(snippet);
        if (unpacked == null) continue;
        for (final url in verificationStreamUrlsIn(unpacked)) {
          if (identityOk(url) && !generic.contains(url)) generic.add(url);
        }
      }
      return verificationJavrateRankedStreams(generic);
    }
    final streams = _stringList(fetched['streams']).where(identityOk).toList();
    final seen = streams.toSet();
    for (final snippet in (fetched['packed'] as List? ?? const []).map(
      (e) => '$e',
    )) {
      final unpacked = verificationUnpackPacked(snippet);
      if (unpacked == null) continue;
      for (final url in verificationStreamUrlsIn(unpacked)) {
        if (identityOk(url) && seen.add(url)) streams.add(url);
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
    int index, {
    int? budgetMs,
    String serverName = '',
  }) async {
    final uri = Uri.parse(embed);
    _resolveStage = 'same-origin';
    final startedAtMs = DateTime.now().millisecondsSinceEpoch;
    int elapsedMs() => DateTime.now().millisecondsSinceEpoch - startedAtMs;
    // A revealed challenge extends the stage to the human budget;
    // everything else stays inside the SERVER line budget.
    var deadlineMs = budgetMs;
    _logResolve(
      'same-origin embed=$index '
      '${serverName.isEmpty ? '' : 'server=$serverName stage=same-origin '}'
      'host=${uri.host}',
    );
    await _loadUrl(
      '${uri.scheme}://${uri.host}/',
      // Cap the load-future wait (navigation continues past
      // it) so the same-origin fetch itself keeps budget.
      timeout: budgetMs == null
          ? switch (verificationResolveLoadCapMs(
              widget.sourceId,
              'same-origin',
            )) {
              final cap? => Duration(milliseconds: cap),
              null => null,
            }
          : Duration(milliseconds: budgetMs < 3000 ? budgetMs : 3000),
    );
    var challengeRevealed = false;
    for (var attempt = 0; attempt < 440; attempt++) {
      if (_resolveStale) return null;
      if (_supjavPlayDeadlineExceeded) break;
      if (!challengeRevealed && attempt >= 40) break;
      if (deadlineMs != null && elapsedMs() >= deadlineMs) break;
      await Future<void>.delayed(const Duration(milliseconds: 150));
      if (_capturedStream != null) return null;
      if (!verificationStageExtractDue(widget.sourceId, attempt)) continue;
      final remainingMs = deadlineMs == null ? 6000 : deadlineMs - elapsedMs();
      if (remainingMs <= 0) break;
      final data = await _extract(
        _extractStreamJs,
        timeout: Duration(
          milliseconds: remainingMs < 6000 ? remainingMs : 6000,
        ),
      );
      final pageUrl = '${data?['url'] ?? ''}';
      if (pageUrl.isEmpty || pageUrl == 'about:blank') continue;
      if (!verificationNavigationAllowed(
            widget.config,
            pageUrl,
            authorizedEmbedHosts: _embedAuthorization.hosts,
          ) &&
          !_authorizeEmbedRedirect(pageUrl, parentHost: uri.host)) {
        _hijackCount++;
        _logResolve(
          'hijack-same-origin embed=$index '
          'host=${Uri.tryParse(pageUrl)?.host ?? ''} '
          'reason=not-allowlisted',
        );
        _logEmbedBlocked(pageUrl);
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
          authorizedEmbedHosts: _embedAuthorization.hosts,
        )) {
          _challengeSeen = true;
          if (!challengeRevealed &&
              deadlineMs != null &&
              !_supjavChallengeExtensionGranted) {
            _supjavChallengeExtensionGranted = true;
            deadlineMs = elapsedMs() + verificationSupjavChallengeBudgetMs;
          }
          challengeRevealed = true;
          _revealWebView('播放站需要人工驗證，請在下方頁面親自完成，完成後會自動播放');
        }
        continue;
      }
      final landedHost = Uri.tryParse(pageUrl)?.host.toLowerCase() ?? '';
      if (landedHost == uri.host.toLowerCase() ||
          _embedAuthorization.isAuthorized(landedHost)) {
        if (mounted && _showWebView) {
          setState(() => _showWebView = false);
        }
        _logResolve(
          'same-origin-landed embed=$index '
          '${serverName.isEmpty ? '' : 'server=$serverName stage=same-origin '}'
          '${verificationUrlShape(pageUrl)} attempt=$attempt',
        );
        final fetchBudgetMs = deadlineMs == null
            ? null
            : deadlineMs - elapsedMs();
        if (fetchBudgetMs != null && fetchBudgetMs <= 0) return null;
        return _fetchParseEmbed(
          embed,
          budgetMs: fetchBudgetMs,
          serverName: serverName,
        );
      }
    }
    _logResolve(
      'same-origin-timeout embed=$index '
      '${serverName.isEmpty ? '' : 'server=$serverName stage=same-origin class=${challengeRevealed ? 'challenge-unfinished' : 'line-timeout'} '}'
      'elapsedMs=${elapsedMs()} host=${uri.host}',
    );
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
    List<String> frames, {
    int? budgetMs,
    String serverName = '',
  }) async {
    _resolveStage = 'navigate';
    _resolveEmbedHost = Uri.tryParse(embed)?.host ?? '';
    _resolveEmbedUrl = embed;
    final startedAtMs = DateTime.now().millisecondsSinceEpoch;
    int elapsedMs() => DateTime.now().millisecondsSinceEpoch - startedAtMs;
    // A revealed challenge extends the stage to the human budget;
    // everything else stays inside the SERVER line budget.
    var deadlineMs = budgetMs;
    // Nothing captured before this navigation may play: the page
    // being left (detail preview, previous line) is not this line.
    _capturedStream = null;
    _capturedStreamOrigin = '';
    _capturedStreamBound = false;
    _capturedStreamServerAjax = false;

    _capturedStreamAtMs = 0;
    // Provider redirect-chain state for this line load: the
    // supremejav address 302s cross-zone to the provider, and
    // only hops inside this window may authorize that host.
    if (widget.sourceId == 'supjav' || widget.sourceId == 'javrate') {
      _lineRedirectHops = 0;
      _lineLanded = false;
      _lineProviderUrl = '';
      _lineProviderLanded = false;
      _lineLoadStartedAtMs = DateTime.now().millisecondsSinceEpoch;
    }
    await _loadUrl(
      embed,
      // The load future timing out does not stop the
      // navigation; cap the wait so landing + play-icon
      // keep most of the stage budget.
      timeout: budgetMs == null
          ? switch (verificationResolveLoadCapMs(widget.sourceId, 'navigate')) {
              final cap? => Duration(milliseconds: cap),
              null => null,
            }
          : Duration(milliseconds: budgetMs < 3000 ? budgetMs : 3000),
      // The detail page is the Referer the site's own iframe
      // sends; a bare top-level load may be refused.
      referer: widget.sourceId == 'supjav' || widget.sourceId == 'javrate'
          ? _resolveDetailUrl
          : '',
    );
    var challengeRevealed = false;
    var result = 'timeout';
    // Play-icon activation state (Chen 2026-12-21): the stream
    // loads only after the player's play icon is clicked, and the
    // icon may render seconds after navigation lands.
    var landedTick = -1;
    var playClickAttempts = 0;
    var lastPlayClickTick = -1;
    var playClickDone = false;
    var lastClickResult = 'none';
    // javrate addresses already probe-failed on this line:
    // never re-probe the same address every extraction poll,
    // but do not fail the line on the first DOM address
    // either — it is visible before the play icon is ever
    // pressed, and activation is what generates the fresh
    // signed address / bound capture.
    final javrateTriedStreams = <String>{};
    // Poll fast (150ms) and check instant capture first; full DOM
    // extraction every ~600ms. ~15s per line normally; once a real
    // challenge is revealed the user gets ~84s to complete it.
    for (var inner = 0; inner < 560; inner++) {
      if (_resolveStale) return 'stale';
      if (_supjavPlayDeadlineExceeded) break;
      if (!challengeRevealed && inner >= (budgetMs == null ? 100 : 200)) {
        break;
      }
      if (deadlineMs != null && elapsedMs() >= deadlineMs) break;
      await Future<void>.delayed(const Duration(milliseconds: 150));
      if (_capturedStream != null &&
          !javrateTriedStreams.contains(_capturedStream)) {
        final captured = _capturedStream!;
        final opened = await _openPlayer(
          card,
          captured,
          _lineProviderUrl.isNotEmpty ? _lineProviderUrl : embed,
          probeHeaders: widget.sourceId == 'javrate',
          boundStream: widget.sourceId == 'javrate',
        );
        if (opened || widget.sourceId != 'javrate') return 'played';
        javrateTriedStreams.add(captured);
        final retryActivation =
            !playClickDone &&
            playClickAttempts < verificationEmbedPlayClickMaxAttempts;
        _logResolve(
          'javrate-chain stage=player-capture result=probe-failed '
          'embed=$index host=${Uri.tryParse(embed)?.host ?? ''} '
          'attempts=$playClickAttempts '
          'retry=${retryActivation ? 'activation' : 'none'}',
        );
        if (!retryActivation) return 'probe-failed';
        _capturedStream = null;
        _capturedStreamOrigin = '';
        _capturedStreamBound = false;
        _capturedStreamServerAjax = false;
        _capturedStreamAtMs = 0;
      }
      // Click the play icon once the player page has landed,
      // retrying boundedly while it renders (guard still blocks
      // popups and off-allowlist navigation; the overlay keeps
      // ads unseen). Never click before landing: that page is
      // still the detail/previous line being left.
      if (!playClickDone &&
          verificationEmbedPlayClickDue(
            landed: landedTick >= 0,
            challengeRevealed: challengeRevealed,
            attempts: playClickAttempts,
            ticksSinceLanded: landedTick < 0 ? 0 : inner - landedTick,
            lastAttemptTick: lastPlayClickTick,
            // supjav provider icons can render late; cover
            // most of the navigate budget. Other sources
            // keep the shipped attempt count.
            maxAttempts: widget.sourceId == 'supjav'
                ? 10
                : verificationEmbedPlayClickMaxAttempts,
          )) {
        playClickAttempts++;
        lastPlayClickTick = inner - landedTick;
        var clickResult = 'error';
        try {
          final raw = await _runJs(
            verificationEmbedPlayClickScript,
            // A wedged click round-trip must not stall the
            // stage schedule: javrate ~800ms, a budgeted
            // (supjav) stage 3s, either reads as a missed
            // attempt and the retry cadence continues.
            timeout: widget.sourceId == 'javrate'
                ? Duration(
                    milliseconds: verificationNavigateEmbedJsTimeoutMs(
                      widget.sourceId,
                    ),
                  )
                : budgetMs == null
                ? null
                : const Duration(seconds: 3),
          );
          clickResult = '${raw ?? ''}'.replaceAll('"', '');
        } catch (_) {}
        _logResolve(
          'auto-click embed=$index '
          '${serverName.isEmpty ? '' : 'server=$serverName stage=navigate '}'
          'attempt=$playClickAttempts '
          'result=$clickResult',
        );
        lastClickResult = clickResult;
        if (clickResult == 'playing') playClickDone = true;
        continue;
      }
      if (!verificationStageExtractDue(widget.sourceId, inner)) continue;
      final remainingMs = deadlineMs == null ? 6000 : deadlineMs - elapsedMs();
      if (remainingMs <= 0) break;
      final extractCapMs = budgetMs == null ? 6000 : 2500;
      final data = await _extract(
        _extractStreamJs,
        timeout: Duration(
          milliseconds: () {
            final capMs = verificationNavigateEmbedJsTimeoutMs(
              widget.sourceId,
            );
            final budgetedMs = remainingMs < extractCapMs
                ? remainingMs
                : extractCapMs;
            return capMs < budgetedMs ? capMs : budgetedMs;
          }(),
        ),
      );
      final pageUrl = '${data?['url'] ?? ''}';
      if (pageUrl.isNotEmpty &&
          pageUrl != 'about:blank' &&
          !verificationNavigationAllowed(
            widget.config,
            pageUrl,
            authorizedEmbedHosts: _embedAuthorization.hosts,
          ) &&
          // Same-zone redirect authorizes the landing host and
          // keeps this line (play-icon click then runs there);
          // off-zone is a hijack and the next server is tried.
          !_authorizeEmbedRedirect(pageUrl, parentHost: _resolveEmbedHost)) {
        // Hijacked despite the guard (Windows has no navigation
        // interception): abort at once, next line, still covered.
        await _stopLoading();
        if (mounted && _showWebView) {
          setState(() => _showWebView = false);
        }
        _logResolve(
          'guard-block hijack-navigate embed=$index '
          'server=${serverName.isEmpty ? '-' : serverName} '
          'stage=navigate host=${Uri.tryParse(pageUrl)?.host ?? ''} '
          'class=blocked-redirect reason=not-allowlisted',
        );
        _logEmbedBlocked(pageUrl);
        result = 'hijack';
        break;
      }
      // Extraction counts only once navigation has landed on the
      // embed host (or a known embed host): before that the DOM
      // is still the page being left, whose streams are another
      // title's (Chen, 2026-12-20).
      final landedHost = Uri.tryParse(pageUrl)?.host.toLowerCase() ?? '';
      // huaduys play pages share the source host with the detail
      // page being left, so host equality counted the detail DOM
      // as landed and its ambient streams opened as this title
      // (Chen #2986). Landed means this work's own play page,
      // on whichever mirror answered.
      final huaduysLanded =
          widget.sourceId != 'huaduys' ||
          (verificationHuaduysWorkId(pageUrl).isNotEmpty &&
              verificationHuaduysBoundToWork(
                url: pageUrl,
                detailUrl: _resolveDetailUrl,
              ) &&
              !verificationDetailPageMatches(_resolveDetailUrl, pageUrl));
      final landed =
          landedHost.isNotEmpty &&
          huaduysLanded &&
          (landedHost == _resolveEmbedHost.toLowerCase() ||
              _embedAuthorization.isAuthorized(landedHost) ||
              verificationIsKnownEmbedHost(widget.config, landedHost) ||
              (widget.sourceId == 'huaduys' &&
                  verificationIsSourceUrl(widget.config, pageUrl)));
      // supjav: landing on the supremejav jump page is not
      // provider landing — it must neither close the
      // provider-redirect window nor start play-icon
      // attempts (verificationSupjavProviderLanded).
      final providerLanded =
          landed &&
          (widget.sourceId != 'supjav' ||
              verificationSupjavProviderLanded(
                embed: embed,
                landedHost: landedHost,
              ));
      if (providerLanded && landedTick < 0) landedTick = inner;
      if (providerLanded) _lineProviderLanded = true;
      if (landed &&
          (widget.sourceId == 'supjav' || widget.sourceId == 'javrate')) {
        _lineLanded = widget.sourceId == 'supjav' ? providerLanded : true;
        // The provider page actually landed is the Referer/
        // Origin its stream CDN policy-checks, not the
        // supremejav redirector address that named the line.
        if (landedHost != _resolveEmbedHost.toLowerCase()) {
          _lineProviderUrl = pageUrl;
        }
      }
      final streams = landed
          ? _streamsFromFetched(
              data,
            ).where((s) => !javrateTriedStreams.contains(s)).toList()
          : const <String>[];
      if (streams.isNotEmpty) {
        // javrate: try ranked player-page streams in order
        // until one proves playlist+segment (or opens as a
        // bound stream on inconclusive probe failure). A
        // definitive failure of the pre-activation DOM
        // address does not fail the line while play-icon
        // attempts remain: activation generates the fresh
        // signed address / bound capture, and tried
        // addresses are never re-probed.
        for (final stream
            in widget.sourceId == 'javrate'
                ? streams
                : verificationRankedStreams(streams)) {
          final opened = await _openPlayer(
            card,
            stream,
            _lineProviderUrl.isNotEmpty ? _lineProviderUrl : embed,
            probeHeaders: widget.sourceId == 'javrate',
            boundStream: widget.sourceId == 'javrate',
            probeVariantLimit: widget.sourceId == 'javrate' ? 3 : null,
          );
          if (opened || widget.sourceId != 'javrate') return 'played';
          javrateTriedStreams.add(stream);
        }
        final retryActivation =
            widget.sourceId == 'javrate' &&
            !playClickDone &&
            playClickAttempts < verificationEmbedPlayClickMaxAttempts;
        _logResolve(
          'javrate-chain stage=player-dom result=probe-failed '
          'embed=$index streams=${streams.length} '
          'attempts=$playClickAttempts '
          'retry=${retryActivation ? 'activation' : 'none'}',
        );
        if (!retryActivation) return 'probe-failed';
        result = 'probe-failed';
      }
      final found = landed ? _stringList(data?['frames']) : const <String>[];
      // Nested player layer on the landed embed page: authorize
      // player-evidence frames before judging them as lines.
      if (landed && widget.sourceId == 'supjav') {
        final nestedCandidates = verificationDetailFrameCandidates(
          widget.config,
          verificationDetailFrames(
            data?['frameRows'] is List ? data!['frameRows'] as List : const [],
          ),
          preClickFrames: const {},
          serverClicked: false,
        );
        if (nestedCandidates.isNotEmpty) {
          _authorizeEmbedHosts(
            urls: nestedCandidates,
            via: 'embed-nested',
            generation: _resolveGeneration,
            detailUrl: _resolveDetailUrl,
            parentHost: landedHost,
          );
        }
      }
      final nested = verificationEmbedLines(
        widget.config,
        found,
        _stringList(data?['candidates']),
        detailUrl: _resolveDetailUrl,
        authorizedEmbedHosts: _embedAuthorization.hosts,
      ).where((f) => f != embed && !frames.contains(f)).toList();
      for (final frame in found.toSet()) {
        if (!verificationIsEmbedLine(
          widget.config,
          frame,
          authorizedEmbedHosts: _embedAuthorization.hosts,
        )) {
          _logEmbedBlocked(
            frame,
            reason: verificationIsAdUrl(frame) ? 'ad-host' : 'not-allowlisted',
          );
        }
      }
      if (nested.isNotEmpty && data?['challenge'] != true) {
        for (final line in nested) {
          if (frames.length >= _embedLineCap) break;
          frames.add(line);
        }
        result = 'nested';
        break;
      }
      if (verificationRevealAllowed(
        widget.config,
        challenge: data?['challenge'] == true,
        url: pageUrl,
        authorizedEmbedHosts: _embedAuthorization.hosts,
      )) {
        _challengeSeen = true;
        // One human-verification extension per play
        // (round11-B): every provider line revealing a
        // challenge used to extend itself another 90s.
        if (!challengeRevealed &&
            deadlineMs != null &&
            !_supjavChallengeExtensionGranted) {
          _supjavChallengeExtensionGranted = true;
          deadlineMs = elapsedMs() + verificationSupjavChallengeBudgetMs;
        }
        challengeRevealed = true;
        result = 'challenge';
        _revealWebView('播放站需要人工驗證，請在下方頁面親自完成，完成後會自動播放');
      }
    }
    if (serverName.isNotEmpty) {
      // Discriminators only (no URL/token): did the provider
      // page land, did a play icon ever answer, how many
      // redirect hops authorized — timeout vs never-landed
      // vs landed-but-no-icon are different failures.
      _logResolve(
        'navigate-done embed=$index server=$serverName stage=navigate '
        'kind=${verificationSupjavJumpKind(embed).isEmpty ? 'embed' : 'jump-${verificationSupjavJumpKind(embed)}'} '
        'result=$result class=${verificationSupjavFailureClass(result)} '
        'landed=${landedTick >= 0} playClicks=$playClickAttempts '
        'lastClick=$lastClickResult hops=$_lineRedirectHops '
        'provider=${_lineProviderUrl.isNotEmpty} '
        'elapsedMs=${elapsedMs()}',
      );
    }
    if (challengeRevealed && result == 'challenge') {
      // Challenge was revealed but never cleared within the window.
      return 'challenge';
    }
    return result;
  }

  Future<String> _currentWebViewUrl() async {
    try {
      final raw = await _runJs(
        'location.href',
        timeout:
            _supjavJsTimeout ??
            (widget.sourceId == 'javrate' ? const Duration(seconds: 3) : null),
      );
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
      timeout:
          widget.sourceId == 'supjav' ||
              verificationResolveLoadCapMs(widget.sourceId, 'catalog') != null
          ? const Duration(seconds: 8)
          : null,
    );
    final returnPoll = verificationReturnToSourcePoll(widget.sourceId);
    for (var attempt = 0; attempt < returnPoll.attempts; attempt++) {
      await Future<void>.delayed(Duration(milliseconds: returnPoll.delayMs));
      final url = await _currentWebViewUrl();
      if (verificationIsSourceUrl(widget.config, url)) return;
    }
  }

  /// This resolve was superseded (newer play elsewhere) or its
  /// widget disposed: abort, never open the player for a title
  /// the user already left (Chen 2026-12-21: previous embed
  /// stage ran ~40s across the next title's playback).
  bool get _resolveStale =>
      !mounted ||
      verificationResolveIsStale(
        _resolveGeneration,
        verificationCurrentResolveGeneration,
      );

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
        timeout: widget.sourceId == 'supjav'
            ? const Duration(seconds: 8)
            : null,
      );
      return;
    }
    setState(() {
      _busy = true;
      _resolving = true;
      _showWebView = false;
      _hijackCount = 0;
      _blockedEmbedUrls.clear();
      _challengeSeen = false;
      _supjavChallengeExtensionGranted = false;
      _lineProviderLanded = false;
      _resolveStage = 'detail';
      _embedIndex = -1;
      // Global monotonic generation across widgets/sources/plays:
      // the previous title's late reports can never match again.
      _resolveGeneration = verificationNextResolveGeneration();
      _resolveDetailUrl = card.url;
      _resolveEmbedHost = '';
      _playStartedAtMs = DateTime.now().millisecondsSinceEpoch;
      _detailNavCompletedAtMs = 0;
      _serverClickedAtMs = 0;
      _serverClickTimesMs.clear();
      _serverAjaxPairEmbeds.clear();
      _serverAjaxPairStream.clear();
      _capturedStreamEmbedReferer = '';
      _javrateHeldFetchStream = null;
      _javrateAuthConfig = null;
      _getavApiStreams.clear();
      _capturedStream = null;
      _capturedStreamOrigin = '';
      _capturedStreamBound = false;
      _capturedStreamServerAjax = false;

      _capturedStreamAtMs = 0;
      _capturedEmbedLines.clear();
      _loggedEmbedHosts.clear();
      _loggedBlocked.clear();
      _loggedEmbedBlocked.clear();
      _loggedAuthorizeRejected.clear();
      _loggedStreamHosts.clear();
      _loggedRejected.clear();
      _status = '正在解析播放串流…';
      _resolveFailedCard = null;
    });
    _logResolve(
      'detail-start source=${widget.sourceId} '
      'slug=${Uri.tryParse(card.url)?.pathSegments.where((e) => e.isNotEmpty).lastOrNull ?? ''} '
      'gen=$_resolveGeneration '
      '${verificationUrlShape(card.url)} alreadyLoaded=$alreadyLoaded',
    );
    // Dynamic embed authorization is bound to this play's
    // generation + slug and starts empty: the previous title's
    // authorized embed host never carries into this play.
    _embedAuthorization.reset(
      generation: _resolveGeneration,
      detailUrl: card.url,
    );
    if (widget.sourceId == 'javrate') {
      // Overlap the UA harvest with detail collection; the
      // value is stream-independent and cached per WebView.
      unawaited(_harvestJavrateUa());
    }
    // Reset the page-side guard state (seen stream/embed sets,
    // fetch-hook server-click marker) and tag this play's global
    // generation, so reports from a previous title's still-live
    // page or its late fetch responses carry a stale rid and are
    // rejected (embedded catalog WebView reuse). Dart-side pending
    // state was cleared above; any platform-channel message queued
    // from before this play fails the generation/timestamp check.
    try {
      if (widget.sourceId == 'javrate') {
        // Same two statements, same order, one JS round-trip:
        // resolve start is on the signed-window clock.
        await _runJs(
          '${verificationGuardResetScript(_resolveGeneration)};'
          '${verificationAuthorizedEmbedHostsScript(const {})}',
          timeout: const Duration(seconds: 3),
        );
      } else {
        await _runJs(
          verificationGuardResetScript(_resolveGeneration),
          timeout: _supjavJsTimeout,
        );
        await _runJs(
          verificationAuthorizedEmbedHostsScript(const {}),
          timeout: _supjavJsTimeout,
        );
      }
    } catch (_) {}
    // supjav resolve navigations carry a wall-clock deadline: a
    // platform load that never answers must fail the stage and
    // move on, not stick at 正在解析播放串流 (Chen 2026-12-22).
    Future<void> loadResolveUrl(String url) => _loadUrl(
      verificationMirrorRewriteUrl(widget.config, _activeSeedUrl, url),
      timeout:
          widget.sourceId == 'supjav' ||
              verificationResolveLoadCapMs(widget.sourceId, 'detail') != null
          ? const Duration(seconds: 8)
          : null,
    );
    final resolveSlug =
        Uri.tryParse(
          card.url,
        )?.pathSegments.where((e) => e.isNotEmpty).lastOrNull ??
        '';
    try {
      if (!alreadyLoaded) {
        await _returnToSourcePageIfNeeded();
        await loadResolveUrl(card.url);
      }
      // Detail page: collect ALL allowlisted embed lines, then try
      // each in turn. On supjav the lines do not exist until the
      // SERVER buttons (EVS/VAS/ST/VOE/LUC) are clicked — each
      // click loads its player iframe by JS/AJAX (Chen 2026-12-20:
      // polling alone sat at iframes=0 lines=0 for ~21s, and the
      // old generic activation clicked the wrong controls). So:
      // extract the SERVER row, click it one button at a time
      // (selected first), wait boundedly after each click for the
      // iframe/embed/stream (guard instant capture + poll), union
      // every line, and move to the next server on timeout. No
      // buttons and no lines fails fast instead of empty-waiting.
      // Only a real challenge uncovers the WebView, for the user
      // to pass personally; ad redirects/iframes are blocked and
      // never revealed. Jable exposes its stream immediately, so
      // the click cycle never runs on its working path.
      final frames = <String>[];
      var detailReloads = 0;
      var embedNavReloads = 0;
      var stablePolls = 0;
      var lastFrameCount = 0;
      var controlCount = 0;
      var detailUrl = card.url;
      var lastDiagSignature = '';
      // SERVER row state across polls (DOM may be replaced by the
      // click's AJAX, so element indexes refresh every extraction).
      final servers = <VerificationServerButton>[];
      final clickedKeys = <String>{};
      final clickedNames = <String>[];
      // Resolve order when collection ends without clicks
      // (hex data-link lines already queued): selected first,
      // then DOM order, however many servers this title has.
      var serverOrderNames = <String>[];
      List<String> effectiveServerOrder() =>
          clickedNames.isNotEmpty ? clickedNames : serverOrderNames;
      var lastServerSignature = '';
      var stableServerPolls = 0;
      // Frames already on the detail page before the first SERVER
      // click: ad slots / ambient embeds. Only an embed-like
      // frame appearing after a click may authorize its host
      // (server-frame); these never do.
      final preClickFrames = <String>{};
      // Lines already collected before the first SERVER click
      // (ambient/ad/preview embeds): they resolve after the
      // post-click server lines (verificationOrderServerLines).
      final preClickLines = <String>{};
      var preClickSnapshotTaken = false;
      var detailPlayClicks = 0;
      var lastDetailPlayClickPoll = -1;
      VerificationServerButton? awaitingServer;
      var awaitingWaitPolls = 0;
      var awaitingSettlePolls = 0;
      var awaitingLinesBefore = 0;
      var awaitingRetried = false;
      var settledPolls = 0;
      final clickMissingCounts = <String, int>{};
      var budgetResetAttempt = 0;
      var challengeActive = false;
      // GetAV weak-identity capture hold (wrong film): ambient
      // capture + competing lines waits for an activation-bound
      // capture, then yields to line resolution instead of
      // auto-playing the first fetch that landed.
      var detailPollsSeen = 0;
      var weakCaptureWaitPolls = -1;
      var serverStreamHoldPolls = 0;
      var weakCaptureHeld = false;
      // supjav SERVER-AJAX stream held for embed-first
      // resolution: never opened with a detail-page Referer
      // (mpv 403); the clicked server's embed line resolves
      // first, this stream is only the fallback with that
      // line as Referer.
      String? heldServerAjaxStream;
      // GetAV bound mp4 held while collected lines resolve:
      // the feature is the main player's playlist; an mp4
      // beside competing lines is preview-shaped until the
      // lines prove otherwise.
      String? heldFallbackStream;
      final shortStreamsRejected = <String>{};
      // javrate activation hold (see
      // verificationActivationCaptureRequired): polls spent
      // waiting for the activated player's bound capture,
      // -1 before the play icon is pressed.
      var activationWaitPolls = -1;
      // javrate held DOM address (unbound/unsigned): last
      // resort only, after every collected player line failed.
      String? javrateHeldStream;
      var javrateProbeFailed = false;
      var javrateIframeLogged = false;
      // One javrate activation press: main page, then a
      // same-origin player frame. Cross-origin v2-player
      // frames throw on access and are resolved top-level
      // instead (embed loop), never left unactivated.
      Future<void> javrateActivate(List<String> frameUrls) async {
        detailPlayClicks++;
        var clickResult = 'error';
        try {
          final raw = await _runJs(
            verificationEmbedPlayClickScript,
            timeout: const Duration(seconds: 3),
          );
          clickResult = '${raw ?? ''}'.replaceAll('"', '');
        } catch (_) {}
        if (clickResult == 'none' || clickResult == 'error') {
          try {
            final raw = await _runJs(
              verificationDetailEmbedPlayClickScript(frameUrls),
              timeout: const Duration(seconds: 3),
            );
            final embedResult = '${raw ?? ''}'.replaceAll('"', '');
            if (embedResult != 'none' && embedResult != 'error') {
              clickResult = embedResult;
            }
          } catch (_) {}
        }
        _logResolve(
          'javrate-chain stage=activate attempt=$detailPlayClicks '
          'result=$clickResult frames=${frameUrls.length} '
          'lines=${frames.length} elapsedMs=$_resolveElapsedMs',
        );
      }

      String serverDiag() => verificationServerDiagnostic(
        servers: servers.map((s) => s.name),
        clicked: clickedNames,
        lines: frames.length,
      );
      // supjav line -> SERVER attribution: the click that produced
      // the line (or the button whose data-* named it), recorded
      // under this play's generation + slug gates. It orders the
      // resolve queue by clicked-server priority, keeps ambient
      // lines from filling the cap ahead of a server's own line,
      // and names the server on every stage/failure log line.
      // Empty = ambient/pre-click, resolves last.
      final lineServers = <String, String>{};
      void attributeLine(String line, String server) {
        if (widget.sourceId != 'supjav') return;
        final current = lineServers[line] ?? '';
        if (current.isEmpty && server.isNotEmpty) {
          lineServers[line] = server;
        } else {
          lineServers.putIfAbsent(line, () => '');
        }
      }

      // Index of the line currently resolving (-1 during
      // detail collection): eviction must never remove a
      // line at or before it, or the loop index shifts and
      // the next SERVER is silently skipped.
      var currentResolveIndex = -1;
      bool addFrame(String line, String server) {
        if (frames.contains(line)) {
          attributeLine(line, server);
          return false;
        }
        if (widget.sourceId == 'supjav') {
          final evict = verificationSupjavLineEvictionIndex(
            lines: frames,
            lineServers: lineServers,
            server: server,
            cap: _embedLineCap,
            incomingLine: line,
            protectedThrough: currentResolveIndex,
          );
          if (evict == -2) {
            if (currentResolveIndex >= 0) {
              _logResolve(
                'line-rejected server=${server.isEmpty ? '-' : server} '
                'stage=queue class=cap kind='
                '${verificationSupjavJumpKind(line).isEmpty ? 'embed' : 'jump-${verificationSupjavJumpKind(line)}'} '
                'queue=${frames.length} slug=$resolveSlug '
                'gen=$_resolveGeneration',
              );
            }
            return false;
          }
          if (evict >= 0) {
            final evicted = frames.removeAt(evict);
            lineServers.remove(evicted);
            _logResolve(
              'line-evicted server=$server slug=$resolveSlug '
              'gen=$_resolveGeneration reason=ambient-cap',
            );
          }
        } else if (frames.length >= maxVerificationEmbedLines) {
          return false;
        }
        frames.add(line);
        attributeLine(line, server);
        return true;
      }

      final detailStartedAtMs = DateTime.now().millisecondsSinceEpoch;
      var challengeSinceMs = 0;
      for (var attempt = 0; attempt < 300; attempt++) {
        if (_resolveStale) {
          _logResolve(
            'resolve-stale gen=$_resolveGeneration '
            'currentGen=$verificationCurrentResolveGeneration '
            'stage=detail',
          );
          return;
        }
        // Non-challenge collection is bounded (~22s with buttons,
        // fast-fail below without); a revealed challenge gets the
        // full window for the user to complete it personally.
        if (!_challengeSeen &&
            attempt - budgetResetAttempt >= verificationDetailCollectMaxPolls) {
          break;
        }
        // supjav wall-clock bound on top of the poll bound: slow
        // extractions stretched 64 polls into minutes, and a once-
        // seen challenge disabled the poll bound entirely, so the
        // page sat at 正在解析播放串流 with no formal failure
        // (Chen 2026-12-22). Challenge time is the user's, bounded
        // separately; everything else fails formally at the cap
        // and whatever lines exist still resolve below.
        if (widget.sourceId == 'supjav') {
          final nowMs = DateTime.now().millisecondsSinceEpoch;
          // Whole-play hard deadline inside collection too:
          // a challenge flickering clear/active reset the
          // per-activation challenge clock and the poll
          // bound, stretching detail collection past the
          // total budget (Chen 2026-12-24 解析 loop).
          if (_supjavPlayDeadlineExceeded) {
            _logResolve(
              'resolve-deadline slug=$resolveSlug '
              'gen=$_resolveGeneration class=line-timeout '
              'stage=detail elapsedMs=$_resolveElapsedMs '
              '${serverDiag()}',
            );
            break;
          }
          if (challengeActive &&
              challengeSinceMs > 0 &&
              nowMs - challengeSinceMs >= verificationSupjavChallengeBudgetMs) {
            _logResolve(
              'detail-challenge-timeout slug=$resolveSlug '
              'gen=$_resolveGeneration class=challenge-unfinished '
              '${serverDiag()}',
            );
            break;
          }
          if (!challengeActive &&
              nowMs - detailStartedAtMs >= verificationSupjavDetailBudgetMs) {
            _logResolve(
              'detail-deadline slug=$resolveSlug '
              'gen=$_resolveGeneration class=line-timeout '
              'elapsedMs=${nowMs - detailStartedAtMs} ${serverDiag()}',
            );
            break;
          }
        }
        await Future<void>.delayed(
          Duration(
            milliseconds: verificationDetailPollDelayMs(
              widget.sourceId,
              attempt,
            ),
          ),
        );
        final extractWatch = Stopwatch()..start();
        final data = await _extract(
          _extractStreamJs,
          timeout: widget.sourceId == 'supjav'
              ? const Duration(seconds: 3)
              : const Duration(seconds: 6),
        );
        final extractMs = extractWatch.elapsedMilliseconds;
        final pageUrl = '${data?['url'] ?? ''}';
        final pageHost = Uri.tryParse(pageUrl)?.host.toLowerCase() ?? '';
        if (pageUrl.isNotEmpty &&
            pageUrl != 'about:blank' &&
            pageHost.isNotEmpty &&
            !verificationIsSourceUrl(widget.config, pageUrl) &&
            pageHost != 'challenges.cloudflare.com' &&
            ((_embedAuthorization.isAuthorized(pageHost) &&
                    verificationIsEmbedLine(
                      widget.config,
                      pageUrl,
                      authorizedEmbedHosts: _embedAuthorization.hosts,
                    )) ||
                // A SERVER click navigated straight to a rotated
                // embed host nothing had authorized yet: the
                // click's own landing is the detail page's embed
                // evidence. Authorize and collect it as a line;
                // known ad hosts stay hijacks, and an off-zone
                // redirect while resolving it fails to the next
                // server.
                (widget.sourceId == 'supjav' &&
                    awaitingServer != null &&
                    pageUrl.startsWith('https://') &&
                    !verificationIsAdHost(pageHost) &&
                    verificationIsPlausibleEmbedHost(pageHost)))) {
          if (!_embedAuthorization.isAuthorized(pageHost)) {
            _authorizeEmbedHosts(
              urls: [pageUrl],
              via: 'detail-frame',
              generation: _resolveGeneration,
              detailUrl: detailUrl,
              requestHost: verificationSourceHost(widget.config),
            );
          }
          // Collect the line, then return to the detail page so
          // the remaining SERVER buttons still get clicked.
          addFrame(pageUrl, awaitingServer?.name ?? '');
          _logResolve(
            'detail-embed-navigation host=$pageHost '
            'server=${awaitingServer?.name ?? '-'} ${serverDiag()}',
          );
          await _stopLoading();
          if (embedNavReloads >= maxVerificationEmbedLines) break;
          embedNavReloads++;
          awaitingServer = null;
          budgetResetAttempt = attempt;
          settledPolls = 0;
          await loadResolveUrl(detailUrl);
          continue;
        }
        if (pageUrl.isNotEmpty &&
            pageUrl != 'about:blank' &&
            !verificationDetailNavigationAllowed(
              widget.config,
              pageUrl,
              authorizedEmbedHosts: _embedAuthorization.hosts,
            )) {
          // Top-level navigation off the source host during detail
          // collection (ad hijack or mirror redirect): stop it,
          // reload the detail page, keep resolving under the overlay.
          // A SERVER click that navigated straight to its embed line
          // still yields that line before the reload.
          if (verificationIsEmbedLine(
            widget.config,
            pageUrl,
            authorizedEmbedHosts: _embedAuthorization.hosts,
          )) {
            addFrame(pageUrl, awaitingServer?.name ?? '');
          } else {
            _logEmbedBlocked(
              pageUrl,
              reason: verificationIsAdUrl(pageUrl)
                  ? 'ad-host'
                  : 'not-allowlisted',
              count: false,
            );
          }
          _hijackCount++;
          _logResolve(
            'hijack-detail host=${Uri.tryParse(pageUrl)?.host ?? ''} '
            'reason=not-allowlisted ${serverDiag()}',
          );
          await _stopLoading();
          if (detailReloads >= 2) break;
          detailReloads++;
          awaitingServer = null;
          budgetResetAttempt = attempt;
          settledPolls = 0;
          await loadResolveUrl(detailUrl);
          continue;
        }
        // Identity gate: streams only count on THIS title's detail
        // page. A wrong/redirected address landing on a generic
        // page previously resolved that page's featured film for
        // every poster (Chen 2026-12-20). Off-detail source pages
        // discard any guard capture and reload the detail address
        // (bounded); challenge pages keep waiting for the user.
        final onDetailNow =
            verificationIsSourceUrl(widget.config, pageUrl) &&
            verificationDetailPageMatches(detailUrl, pageUrl);
        if (onDetailNow && _detailNavCompletedAtMs == 0) {
          // This title's detail navigation has completed: captures
          // before this moment were the previous page's and were
          // rejected as before-nav. Reset the page guard so this
          // page's own stream/embed state re-posts with a fresh
          // timestamp instead of staying suppressed by seen sets.
          _detailNavCompletedAtMs = DateTime.now().millisecondsSinceEpoch;
          _logResolve(
            'detail-nav-complete gen=$_resolveGeneration '
            'deltaMs=${_detailNavCompletedAtMs - _playStartedAtMs} '
            'alreadyLoaded=$alreadyLoaded',
          );
          try {
            await _runJs(
              verificationGuardResetScript(_resolveGeneration),
              timeout:
                  _supjavJsTimeout ??
                  (widget.sourceId == 'javrate'
                      ? const Duration(seconds: 3)
                      : null),
            );
          } catch (_) {}
        }
        if (onDetailNow) detailPollsSeen++;
        // A guard-accepted capture already proved its identity
        // (generation, after-nav, detail slug or this play's
        // authorized embed host; supjav detail preview/ambient
        // streams are rejected in verificationGuardRejection).
        // The old extra supjav gate (clicked + fetch/xhr origin)
        // also discarded the in-page player iframe's own capture
        // after SERVER + play-icon, stranding a playable stream.
        // GetAV exception: an UNBOUND ambient capture while two
        // player lines compete is weak identity (autoplay
        // preview/related fetch played the wrong film, Chen
        // 2026-12-21). Activate the detail player once and wait
        // boundedly for a bound capture to replace it; failing
        // that, hold it and resolve the collected lines, whose
        // in-line capture is bound to the line itself.
        if (onDetailNow && _capturedStream != null) {
          // javrate: the unbound DOM playlist answers mpv
          // 403; hold it, press the detail play icon (main
          // page, then a same-origin player frame), and wait
          // boundedly for the activated player's bound
          // network capture to replace it. Only when no bound
          // capture arrives does the held address open, with
          // header probing (see _openPlayer).
          if (verificationActivationCaptureRequired(
            sourceId: widget.sourceId,
            bound: _capturedStreamBound,
            origin: _capturedStreamOrigin,
          )) {
            if (activationWaitPolls < 0 &&
                verificationJavrateSkipActivationHold(
                  sourceId: widget.sourceId,
                  bound: _capturedStreamBound,
                  // Collected lines only: this poll's raw
                  // data frames merge into `frames` below the
                  // capture branch, and breaking before that
                  // merge would drop the very line being
                  // resolved.
                  hasPlayerLine: [
                    ...frames,
                    ..._capturedEmbedLines,
                  ].any(verificationJavrateIsPlayerLine),
                )) {
              // Player line already collected: resolve it now
              // instead of pressing play and spending the
              // grace poll first (see
              // verificationJavrateSkipActivationHold). The
              // held DOM address stays last resort, exactly
              // as at hold expiry.
              _logResolve(
                'javrate-chain stage=hold-expired '
                'decision=resolve-lines early=true polls=0 '
                'reason=player-line-present '
                'elapsedMs=$_resolveElapsedMs ${serverDiag()}',
              );
              javrateHeldStream = _capturedStream;
              _capturedStream = null;
              _capturedStreamOrigin = '';
              _capturedStreamBound = false;
              _capturedStreamAtMs = 0;
              break;
            } else if (activationWaitPolls < 0) {
              activationWaitPolls = 0;
              await javrateActivate([
                ...frames,
                ..._stringList(data?['frames']),
              ]);
            } else if (++activationWaitPolls >= verificationJavrateHoldPolls ||
                verificationJavrateHoldEarlyResolve(
                  sourceId: widget.sourceId,
                  activationWaitPolls: activationWaitPolls,
                  bound: _capturedStreamBound,
                  hasPlayerLine: [
                    ...frames,
                    ..._capturedEmbedLines,
                  ].any(verificationJavrateIsPlayerLine),
                )) {
              // No bound capture inside the hold (or inside
              // the grace, with the v2-player line already
              // collected: its fetch-parse names the signed
              // playlist, so the remaining hold polls would
              // only delay the same resolve). The v2-player
              // line is the site's own player: resolve it
              // instead of opening the unsigned DOM address
              // that 403'd (#2979). The held address stays
              // as last resort only.
              final hasLines =
                  frames.isNotEmpty || _capturedEmbedLines.isNotEmpty;
              _logResolve(
                'javrate-chain stage=hold-expired '
                'decision=${verificationJavrateHoldExpiry(hasLines: hasLines)} '
                'early=${activationWaitPolls < verificationJavrateHoldPolls} '
                'polls=$activationWaitPolls elapsedMs=$_resolveElapsedMs ${serverDiag()}',
              );
              if (hasLines) {
                javrateHeldStream = _capturedStream;
                _capturedStream = null;
                _capturedStreamOrigin = '';
                _capturedStreamBound = false;
                _capturedStreamAtMs = 0;
                break;
              }
              final opened = await _openPlayer(
                card,
                _capturedStream!,
                detailUrl,
                probeHeaders: true,
              );
              if (!opened && mounted && !_resolveStale) {
                setState(() {
                  _status = '播放解析失敗：站方串流驗證未通過（playlist/segment），請換一部或稍後重試';
                });
              }
              return;
            } else if (verificationJavrateActivationRetryDue(
              activationWaitPolls,
            )) {
              await javrateActivate([
                ...frames,
                ..._stringList(data?['frames']),
              ]);
            }
          } else {
            final weak = verificationWeakCaptureHeld(
              sourceId: widget.sourceId,
              bound: _capturedStreamBound,
              lineCount: frames.length,
            );
            final lineCountUnknown =
                widget.sourceId == 'getav' &&
                !_capturedStreamBound &&
                detailPollsSeen < 2;
            if (!weak && !lineCountUnknown) {
              // A SERVER-AJAX stream's Referer is that server's
              // embed line (verificationStreamReferer); with a
              // detail-page Referer its CDN answered 403 in mpv
              // (Chen 2026-12-21 log). The embed report from the
              // same answer can land a poll after the stream, so
              // hold briefly for it while a server is awaited
              // instead of opening with the wrong Referer.
              final referer = verificationStreamReferer(
                streamUrl: _capturedStream!,
                detailUrl: detailUrl,
                embedLines: [...frames, ..._capturedEmbedLines],
                authorizedHosts: _embedAuthorization.hosts,
                responseEmbedLine: _capturedStreamEmbedReferer,
              );
              if (widget.sourceId == 'supjav' &&
                  _capturedStreamServerAjax &&
                  referer == detailUrl) {
                // No embed Referer proven for this stream yet:
                // hold it and let collection/resolve load the
                // clicked server's embed line in the hidden
                // WebView (popup/ad guard on) and capture its
                // stream for the DTV player. Opening now with
                // the detail Referer is the mpv 403 in Chen's
                // log. Brief hold first for a late embed
                // report from the same response.
                if (awaitingServer != null && serverStreamHoldPolls < 4) {
                  serverStreamHoldPolls++;
                } else {
                  heldServerAjaxStream = _capturedStream;
                  _logResolve(
                    'server-stream-held embed-first '
                    'lines=${frames.length} ${serverDiag()}',
                  );
                  _capturedStream = null;
                  _capturedStreamOrigin = '';
                  _capturedStreamBound = false;
                  _capturedStreamServerAjax = false;
                  _capturedStreamAtMs = 0;
                  _capturedStreamEmbedReferer = '';
                  if (frames.isNotEmpty || _capturedEmbedLines.isNotEmpty) {
                    break;
                  }
                }
              } else if (widget.sourceId == 'getav' &&
                  _capturedStreamBound &&
                  _capturedStream!.toLowerCase().contains('.mp4') &&
                  (frames.isNotEmpty || _capturedEmbedLines.isNotEmpty)) {
                heldFallbackStream = _capturedStream;
                _logResolve(
                  'getav-mp4-held lines=${frames.length} ${serverDiag()}',
                );
                _capturedStream = null;
                _capturedStreamOrigin = '';
                _capturedStreamBound = false;
                _capturedStreamServerAjax = false;
                _capturedStreamAtMs = 0;
                break;
              } else if (widget.sourceId == 'getav' &&
                  _capturedStreamBound &&
                  (_capturedStreamOrigin == 'getav-api' ||
                      verificationIsTxtPlaylistUrl(_capturedStream!))) {
                // Bound detail-API feature source: probe playlist
                // + segment (ranked alternates in order) before
                // the DTV player; every candidate failing is a
                // formal failure via line resolution / the
                // resolve-failed tail, never a preview.
                final candidates = <String>[
                  _capturedStream!,
                  ..._getavApiStreams.where((u) => u != _capturedStream),
                ];
                var opened = false;
                for (final candidate in candidates) {
                  if (shortStreamsRejected.contains(candidate)) continue;
                  final probe = await _probeGetavPlaylist(candidate, referer);
                  if (_resolveStale) return;
                  if (probe.ok) {
                    await _openPlayer(card, candidate, referer);
                    opened = true;
                    break;
                  }
                  if (probe.reason == 'short') {
                    shortStreamsRejected.add(candidate);
                  }
                }
                if (opened) return;
                _logResolve(
                  'getav-probe-all-failed candidates=${candidates.length} '
                  'lines=${frames.length} ${serverDiag()}',
                );
                _capturedStream = null;
                _capturedStreamOrigin = '';
                _capturedStreamBound = false;
                _capturedStreamServerAjax = false;
                _capturedStreamAtMs = 0;
                break;
              } else if (widget.sourceId == 'getav' &&
                  _capturedStreamBound &&
                  _capturedStream!.toLowerCase().contains('.m3u8') &&
                  !shortStreamsRejected.contains(_capturedStream)) {
                final seconds = await _probePlaylistDuration(
                  _capturedStream!,
                  referer,
                );
                if (seconds > 0 && seconds < 600) {
                  // Preview/ad playlist: never the feature.
                  // Reject it and keep resolving (activation /
                  // collected lines); formal failure beats
                  // playing the wrong short video.
                  shortStreamsRejected.add(_capturedStream!);
                  _logResolve(
                    'short-stream-rejected seconds=${seconds.round()} '
                    'lines=${frames.length} ${serverDiag()}',
                  );
                  _capturedStream = null;
                  _capturedStreamOrigin = '';
                  _capturedStreamBound = false;
                  _capturedStreamServerAjax = false;
                  _capturedStreamAtMs = 0;
                  if (frames.isNotEmpty || _capturedEmbedLines.isNotEmpty) {
                    break;
                  }
                } else {
                  await _openPlayer(card, _capturedStream!, referer);
                  return;
                }
              } else {
                final opened = await _openPlayer(
                  card,
                  _capturedStream!,
                  widget.sourceId == 'javrate'
                      ? verificationJavrateStreamReferer(
                          detailUrl: referer,
                          lines: [...frames, ..._capturedEmbedLines],
                        )
                      : referer,
                  probeHeaders: widget.sourceId == 'javrate',
                  boundStream: _capturedStreamBound,
                );
                if (opened || widget.sourceId != 'javrate') return;
                // Definitive probe failure (gone / throttled /
                // no segment): try the collected player lines
                // next instead of handing mpv a dead address.
                javrateProbeFailed = true;
                _logResolve(
                  'javrate-chain stage=bound-capture '
                  'result=probe-failed elapsedMs=$_resolveElapsedMs ${serverDiag()}',
                );
                _capturedStream = null;
                _capturedStreamOrigin = '';
                _capturedStreamBound = false;
                _capturedStreamAtMs = 0;
                if (frames.isNotEmpty || _capturedEmbedLines.isNotEmpty) {
                  break;
                }
                if (attempt >= 12) {
                  if (mounted && !_resolveStale) {
                    setState(() {
                      _status = '播放解析失敗：站方串流驗證未通過（playlist/segment），請換一部或稍後重試';
                    });
                  }
                  return;
                }
                // Lines may not be collected yet; keep
                // collecting instead of failing formally on
                // an early bound capture.
              }
            }
            if (weak) {
              var holdNow = false;
              if (weakCaptureWaitPolls < 0) {
                weakCaptureWaitPolls = 0;
                detailPlayClicks++;
                var clickResult = 'error';
                try {
                  final raw = await _runJs(
                    verificationEmbedPlayClickScript,
                    timeout: _supjavJsTimeout,
                  );
                  clickResult = '${raw ?? ''}'.replaceAll('"', '');
                } catch (_) {}
                _logResolve(
                  'detail-play-click source=${widget.sourceId} '
                  'attempt=$detailPlayClicks result=$clickResult '
                  'weak-capture lines=${frames.length} ${serverDiag()}',
                );
                if (clickResult == 'none' || clickResult == 'error') {
                  holdNow = true;
                }
              } else if (++weakCaptureWaitPolls >= 6) {
                holdNow = true;
              }
              if (holdNow) {
                weakCaptureHeld = true;
                _logResolve(
                  'weak-capture-held source=${widget.sourceId} '
                  'lines=${frames.length} ${serverDiag()}',
                );
                _capturedStream = null;
                _capturedStreamOrigin = '';
                _capturedStreamBound = false;
                _capturedStreamServerAjax = false;
                _capturedStreamAtMs = 0;
              }
            }
          }
        }
        if (!onDetailNow &&
            pageUrl.isNotEmpty &&
            pageUrl != 'about:blank' &&
            verificationIsSourceUrl(widget.config, pageUrl) &&
            data?['challenge'] != true &&
            '${data?['readyState'] ?? ''}' == 'complete') {
          _capturedStream = null;
          _capturedStreamOrigin = '';
          _capturedStreamBound = false;
          _capturedStreamServerAjax = false;

          _capturedStreamAtMs = 0;
          _capturedEmbedLines.clear();
          _detailNavCompletedAtMs = 0;
          if (detailReloads >= 2) break;
          detailReloads++;
          _logResolve(
            'detail-mismatch host=${Uri.tryParse(pageUrl)?.host ?? ''} '
            'reload=$detailReloads ${serverDiag()}',
          );
          awaitingServer = null;
          budgetResetAttempt = attempt;
          settledPolls = 0;
          await loadResolveUrl(detailUrl);
          continue;
        }
        // supjav detail pages carry fixed preview streams; the
        // real line only exists after a SERVER click, so direct
        // detail streams never short-circuit that cycle.
        final streams = onDetailNow && widget.sourceId != 'supjav'
            ? _streamsFromFetched(data, detailDom: true)
            : const <String>[];
        if (streams.isNotEmpty) {
          // GetAV: several distinct detail-DOM streams with
          // competing lines and none carrying this slug is the
          // same weak identity as an ambient capture — resolve
          // the lines instead of ranking previews by shape.
          final slug = verificationDetailSlug(detailUrl);
          // GetAV detail-DOM streams are preview/ad candidates
          // until proven: only a slug-carrying m3u8 (the main
          // player's playlist for THIS title) may open
          // directly; everything else resolves through
          // activation / collected lines (Chen 2026-12-21:
          // playback was a very short non-work).
          final weakDom =
              widget.sourceId == 'getav' &&
              !streams.any(
                (u) =>
                    slug.isNotEmpty &&
                    u.toLowerCase().contains('.m3u8') &&
                    Uri.decodeFull(u).toLowerCase().contains(slug),
              );
          if (!weakDom) {
            // javrate detail-DOM stream is the same unsigned
            // address the guard DOM scan captures: while the
            // activation hold is still waiting for a bound
            // capture, do not short-circuit it here.
            if (widget.sourceId == 'javrate' &&
                activationWaitPolls < verificationJavrateHoldPolls &&
                !_capturedStreamBound) {
              // Activate once and wait boundedly for the
              // player's bound capture; collection continues
              // meanwhile and the captured-stream branch (or
              // this counter, when the guard never captured)
              // owns the deadline.
              if (activationWaitPolls < 0) {
                activationWaitPolls = 0;
                await javrateActivate([
                  ...frames,
                  ..._stringList(data?['frames']),
                ]);
              } else if (_capturedStream == null) {
                activationWaitPolls++;
                if (verificationJavrateHoldEarlyResolve(
                  sourceId: widget.sourceId,
                  activationWaitPolls: activationWaitPolls,
                  bound: _capturedStreamBound,
                  hasPlayerLine: [
                    ...frames,
                    ..._capturedEmbedLines,
                  ].any(verificationJavrateIsPlayerLine),
                )) {
                  // Player line already collected and the
                  // grace passed without a bound capture:
                  // resolve the line now (fetch-parse names
                  // the signed playlist) instead of waiting
                  // out the hold; DOM address is last resort.
                  javrateHeldStream = streams.first;
                  _logResolve(
                    'javrate-chain stage=hold-expired '
                    'decision=resolve-lines dom-streams early=true '
                    'polls=$activationWaitPolls elapsedMs=$_resolveElapsedMs ${serverDiag()}',
                  );
                  break;
                }
                if (verificationJavrateActivationRetryDue(
                  activationWaitPolls,
                )) {
                  await javrateActivate([
                    ...frames,
                    ..._stringList(data?['frames']),
                  ]);
                }
              }
            } else if (widget.sourceId == 'javrate' &&
                !_capturedStreamBound &&
                (frames.isNotEmpty || _capturedEmbedLines.isNotEmpty)) {
              // Hold expired with a player line collected:
              // resolve the line; DOM address is last resort.
              javrateHeldStream = streams.first;
              _logResolve(
                'javrate-chain stage=hold-expired '
                'decision=resolve-lines dom-streams elapsedMs=$_resolveElapsedMs '
                '${serverDiag()}',
              );
              break;
            } else {
              final opened = await _openPlayer(
                card,
                // javrate: the activation-bound capture is the
                // player's own address; the detail-DOM playlist
                // is the unsigned one that 403'd.
                widget.sourceId == 'javrate' &&
                        _capturedStreamBound &&
                        _capturedStream != null
                    ? _capturedStream!
                    : widget.sourceId == 'javrate'
                    ? streams.first
                    : verificationRankedStreams(streams).first,
                widget.sourceId == 'javrate' && _capturedStreamBound
                    ? verificationJavrateStreamReferer(
                        detailUrl: detailUrl,
                        lines: [...frames, ..._capturedEmbedLines],
                      )
                    : detailUrl,
                probeHeaders: widget.sourceId == 'javrate',
                boundStream:
                    widget.sourceId == 'javrate' &&
                    _capturedStreamBound &&
                    _capturedStream != null,
              );
              if (opened || widget.sourceId != 'javrate') return;
              javrateProbeFailed = true;
              if (frames.isNotEmpty || _capturedEmbedLines.isNotEmpty) {
                break;
              }
              if (attempt < 12) {
                // Re-hold while collection catches up; lines
                // appearing later still get resolved.
                activationWaitPolls = 0;
              } else {
                if (mounted && !_resolveStale) {
                  setState(() {
                    _status = '播放解析失敗：站方串流驗證未通過（playlist/segment），請換一部或稍後重試';
                  });
                }
                return;
              }
            }
          }
          if (!weakCaptureHeld) {
            weakCaptureHeld = true;
            _logResolve(
              'weak-capture-held source=${widget.sourceId} '
              'dom-streams=${streams.toSet().length} '
              'lines=${frames.length} ${serverDiag()}',
            );
          }
        }
        final found = _stringList(data?['frames']);
        final candidateUrls = _stringList(data?['candidates']);
        // Lines count only from THIS title's detail page (or its
        // challenge): early polls can still extract the previous
        // page's DOM (catalog, or the last title's detail in the
        // reused WebView), and unioning those frames resolved the
        // previous film for the next poster (Chen, 2026-12-20).
        final onDetailPage =
            verificationIsSourceUrl(widget.config, pageUrl) &&
            verificationDetailPageMatches(detailUrl, pageUrl);
        // Refresh the SERVER row from this extraction (only on the
        // detail page itself, never the previous catalog DOM):
        // known buttons keep their identity with a fresh element
        // index, new buttons append in DOM order. A button's data-*
        // embed address/host authorizes that (rotated) embed host
        // for this play before lines are judged below, so its
        // frame is a line in this same poll, not a blocked one.
        if (onDetailPage && data?['servers'] is List) {
          for (final button in verificationServerButtons(
            data!['servers'] as List,
            sourceId: widget.sourceId,
          )) {
            _authorizeEmbedHosts(
              urls: button.embedUrls,
              hosts: button.embedHosts,
              via: 'server-data',
              generation: _resolveGeneration,
              detailUrl: detailUrl,
            );
            if (widget.sourceId == 'supjav') {
              // The button's data-link token names its line
              // deterministically (supremejav redirector), even
              // when the click handler never produced an iframe
              // the poll could collect. Bound to this detail
              // page's slug+generation like the click's frame.
              final constructed = verificationSupjavServerLineUrl(
                button.name,
                button.dataLink,
              );
              if (constructed.isNotEmpty) {
                addFrame(constructed, button.name);
              }
              // Direct ?c= jump (hex data-link reversed):
              // navigate-first 302 to the provider, ahead of
              // the ?l= declaration fallback in chain order.
              final jump = verificationSupjavServerJumpUrl(
                button.name,
                button.dataLink,
              );
              if (jump.isNotEmpty) {
                addFrame(jump, button.name);
              }
            }
            for (final url in button.embedUrls) {
              // The button's own data-* names its line: attribute
              // it to this SERVER before it can join the queue.
              attributeLine(url, button.name);
              if (verificationIsEmbedLine(
                    widget.config,
                    url,
                    authorizedEmbedHosts: _embedAuthorization.hosts,
                  ) &&
                  !_capturedEmbedLines.contains(url) &&
                  _capturedEmbedLines.length < _embedLineCap) {
                _capturedEmbedLines.add(url);
              }
            }
            final existing = servers.indexWhere((s) => s.key == button.key);
            if (existing >= 0) {
              servers[existing] = servers[existing].copyWith(
                elementIndex: button.elementIndex,
                selected: button.selected,
                embedUrls: button.embedUrls,
                embedHosts: button.embedHosts,
                dataLink: button.dataLink,
              );
            } else if (servers.length < maxVerificationEmbedLines) {
              servers.add(button);
            }
          }
        }
        // Detail-frame authorization (supjav only; Jable's path
        // is untouched): the player iframe actually present on
        // this title's detail page is the naming evidence. The
        // older paths each missed the real shape in turn —
        // server-ajax needs AJAX text naming the address,
        // server-data needs button data-*, server-frame needs
        // an embed-like path/class/size — and Chen 2026-12-21
        // #2970 still showed 攔截 6 條 with every SERVER line
        // sitting on the page as a frame. Now player-container
        // ancestry, a player-sized box, or appearing/changing
        // after a SERVER click authorizes that frame's host for
        // this play, BEFORE lines are judged/blocked below, in
        // this same poll, bound to generation + detail slug.
        // Banner/hidden/ad-container frames and known ad hosts
        // never authorize; popups and off-zone redirects from an
        // authorized line fail that line to the next server.
        var detailFrameLines = const <String>[];
        if (onDetailPage && widget.sourceId == 'supjav') {
          if (clickedNames.isEmpty) {
            preClickFrames.addAll(found);
          } else {
            final postClickFrames = verificationPostClickEmbedFrames(
              embedLikeFrames: _stringList(data?['embedLikeFrames']),
              preClickFrames: preClickFrames,
              serverClicked: _serverClickedAtMs > 0,
            );
            if (postClickFrames.isNotEmpty) {
              _authorizeEmbedHosts(
                urls: postClickFrames,
                via: 'server-frame',
                generation: _resolveGeneration,
                detailUrl: detailUrl,
                serverClickedAtMs: _serverClickedAtMs,
                requestStartedAtMs: DateTime.now().millisecondsSinceEpoch,
                requestHost: pageHost,
              );
            }
          }
          detailFrameLines = verificationDetailFrameCandidates(
            widget.config,
            verificationDetailFrames(
              data?['frameRows'] is List
                  ? data!['frameRows'] as List
                  : const [],
            ),
            preClickFrames: preClickFrames,
            serverClicked: clickedNames.isNotEmpty,
          );
          if (detailFrameLines.isNotEmpty) {
            _authorizeEmbedHosts(
              urls: detailFrameLines,
              via: 'detail-frame',
              generation: _resolveGeneration,
              detailUrl: detailUrl,
              requestHost: pageHost,
            );
          }
          // data-embed/data-player attributes on detail controls
          // name the embed host the same way a SERVER button's
          // data-* does; script-text URLs do not authorize.
          final attrCandidates = _stringList(data?['attrCandidates']);
          if (attrCandidates.isNotEmpty) {
            _authorizeEmbedHosts(
              urls: attrCandidates,
              via: 'detail-frame',
              generation: _resolveGeneration,
              detailUrl: detailUrl,
              requestHost: pageHost,
              countBlockedAd: false,
            );
          }
        }
        // Guard-captured embeds (SERVER-click AJAX markup) union
        // with polled frames/candidates under the same strict
        // filter; ad iframes never enter either list as lines.
        // Detail-frame lines lead, best evidence first, so the
        // bounded per-line fallback spends its budget on the
        // page's actual player before ambient frames.
        final lines = onDetailPage || data?['challenge'] == true
            ? verificationEmbedLines(
                widget.config,
                [...detailFrameLines, ...found],
                [...candidateUrls, ..._capturedEmbedLines],
                detailUrl: detailUrl,
                authorizedEmbedHosts: _embedAuthorization.hosts,
              )
            : const <String>[];
        // Blocked frames on this title's detail page (ad slots, or
        // a rotated embed host nothing authorized): log the host
        // and count distinct addresses toward 攔截 N 條.
        if (onDetailPage) {
          for (final frame in found.toSet()) {
            // An http frame whose https upgrade was authorized
            // above is a collected line, not a block.
            if (_embedAuthorization.isAuthorized(
              Uri.tryParse(frame)?.host ?? '',
            )) {
              continue;
            }
            if (!verificationIsEmbedLine(
              widget.config,
              frame,
              authorizedEmbedHosts: _embedAuthorization.hosts,
            )) {
              _logEmbedBlocked(
                frame,
                reason: verificationIsAdUrl(frame)
                    ? 'ad-host'
                    : 'not-allowlisted',
              );
            }
          }
        }
        for (final line in lines) {
          // A line first seen while a SERVER click is awaited (or
          // right after it) belongs to that server; before any
          // click it is ambient and resolves last.
          addFrame(
            line,
            awaitingServer?.name ??
                (clickedNames.isEmpty ? '' : clickedNames.last),
          );
        }
        if (widget.sourceId == 'javrate' && onDetailPage) {
          // Authorize the v2-player host the moment its iframe
          // is collected on this title's detail page, not only
          // after collection ends: until then the guard fought
          // the player frame, its stream reports were rejected
          // wrong-slug, and a top-level hop to the player read
          // as a hijack (Chen #2986).
          final playerLines = frames
              .where(verificationJavrateIsPlayerLine)
              .toList();
          if (playerLines.isNotEmpty) {
            _authorizeEmbedHosts(
              urls: playerLines,
              via: 'detail-frame',
              generation: _resolveGeneration,
              detailUrl: detailUrl,
              requestHost: verificationSourceHost(widget.config),
            );
            if (!javrateIframeLogged) {
              javrateIframeLogged = true;
              _logResolve(
                'javrate-chain stage=iframe result=generated '
                'lines=${frames.length} '
                'playerLines=${playerLines.length} '
                'playerHost=${Uri.tryParse(playerLines.first)?.host ?? ''} '
                'authorized=${_embedAuthorization.isAuthorized(Uri.tryParse(playerLines.first)?.host ?? '')} '
                'elapsedMs=$_resolveElapsedMs',
              );
            }
          }
        }
        final challengeNow = data?['challenge'] == true;
        if (challengeNow && !challengeActive) {
          challengeActive = true;
          challengeSinceMs = DateTime.now().millisecondsSinceEpoch;
          // The extension is granted only when the challenge
          // is actually revealed for the user to complete
          // (below): a challenge flag that auto-passes in a
          // poll must not add 90s to the whole-play budget
          // and stretch the parse (Chen 2026-12-24).
        } else if (!challengeNow && challengeActive) {
          // Challenge cleared by the user: restart the collection
          // budget so buttons get their full click cycle.
          challengeActive = false;
          challengeSinceMs = 0;
          budgetResetAttempt = attempt;
          settledPolls = 0;
        }
        if (onDetailPage &&
            '${data?['readyState'] ?? ''}' == 'complete' &&
            !challengeNow) {
          settledPolls++;
        } else if (!onDetailPage) {
          settledPolls = 0;
        }
        // Diagnosis (names/hosts/counts only, never a full URL or
        // cookie): logged only when the picture changes.
        final hosts = <String>{
          for (final f in [...found, ...candidateUrls])
            Uri.tryParse(f)?.host ?? '',
        }..remove('');
        controlCount = (data?['controlCount'] as num?)?.toInt() ?? 0;
        final signature =
            '${data?['iframeCount']}/$controlCount/${found.length}/'
            '${candidateUrls.length}/${frames.length}/'
            '$challengeNow/${hosts.join(',')}/${serverDiag()}';
        if (signature != lastDiagSignature) {
          lastDiagSignature = signature;
          _logResolve(
            'detail-poll iframes=${data?['iframeCount'] ?? -1} '
            'controls=$controlCount '
            'frames=${found.length} candidates=${candidateUrls.length} '
            '${serverDiag()} '
            'challenge=$challengeNow extractMs=$extractMs '
            'elapsedMs=${DateTime.now().millisecondsSinceEpoch - _playStartedAtMs} '
            'hosts=${hosts.join(',')}',
          );
        }
        if (frames.length == lastFrameCount) {
          stablePolls++;
        } else {
          stablePolls = 0;
          lastFrameCount = frames.length;
        }
        if (verificationRevealAllowed(
          widget.config,
          challenge: challengeNow,
          url: pageUrl,
          authorizedEmbedHosts: _embedAuthorization.hosts,
        )) {
          // Real challenge only: reveal for the user personally,
          // pause the click cycle, never reveal an ad page.
          _challengeSeen = true;
          // Revealed to the user: this spends the play's one
          // human-verification extension (round11-B), so a
          // provider challenge later in the same play does
          // not extend again.
          if (widget.sourceId == 'supjav') {
            _supjavChallengeExtensionGranted = true;
          }
          _revealWebView('請在下方頁面親自完成驗證，完成後會自動繼續');
          continue;
        }
        if (_showWebView && !challengeNow && mounted) {
          setState(() => _showWebView = false);
        }
        if (challengeNow) continue;
        // Detail-collection progress (supjav): the status
        // used to sit frozen at 正在解析播放串流… for the
        // whole collection window, which read as a loop.
        // Name the phase and how many SERVERs are known;
        // update only when the text changes.
        if (widget.sourceId == 'supjav' && mounted && !_showWebView) {
          final collectStatus = servers.isEmpty
              ? '正在解析播放串流（讀取 SERVER 線路…）'
              : '正在解析播放串流（已找到 ${servers.length} 個 SERVER，'
                    '收集線路中…）';
          if (_status != collectStatus) {
            setState(() => _status = collectStatus);
          }
        }
        final effectivePolls = attempt - budgetResetAttempt;
        // supjav hex SERVER row: lines already queued for every
        // discovered server (count varies per title); once the
        // set is stable, resolve them in order instead of
        // clicking each button and waiting out its polls first.
        if (widget.sourceId == 'supjav' && onDetailPage) {
          final signature = servers.map((b) => b.key).join(',');
          if (signature.isNotEmpty && signature == lastServerSignature) {
            stableServerPolls++;
          } else {
            lastServerSignature = signature;
            stableServerPolls = signature.isEmpty ? 0 : 1;
          }
          if (verificationSupjavServerCollectDone(
            sourceId: widget.sourceId,
            buttons: servers,
            stablePolls: stableServerPolls,
            pageSettled: settledPolls > 0,
            challenge: challengeNow,
          )) {
            serverOrderNames = verificationServerClickOrder(
              servers,
            ).map((b) => b.name).toList();
            _logResolve(
              'detail-server-collect-done count=${servers.length} '
              'order=${serverOrderNames.join(',')} lines=${frames.length} '
              'stablePolls=$stableServerPolls '
              'elapsedMs=${DateTime.now().millisecondsSinceEpoch - _playStartedAtMs} '
              '${serverDiag()}',
            );
            break;
          }
        }
        // Await the clicked server's line: guard instant capture
        // and this poll both feed `frames`. One mouse-sequence
        // retry midway for mousedown-bound handlers, then the
        // bounded wait expires and the next server gets its turn.
        if (awaitingServer != null) {
          var awaiting = awaitingServer;
          // The click's AJAX may have replaced the DOM; keep the
          // awaited button's element index fresh for the retry.
          for (final button in servers) {
            if (button.key == awaiting.key) {
              awaiting = button;
              awaitingServer = button;
              break;
            }
          }
          awaitingWaitPolls++;
          final newLines = frames.length - awaitingLinesBefore;
          awaitingSettlePolls = newLines > 0 && stablePolls > 0
              ? awaitingSettlePolls + 1
              : 0;
          if (newLines == 0 &&
              !awaitingRetried &&
              awaitingWaitPolls >= verificationServerWaitPolls ~/ 2) {
            awaitingRetried = true;
            _serverClickedAtMs = DateTime.now().millisecondsSinceEpoch;
            _serverClickTimesMs.add(_serverClickedAtMs);
            final retry = await _extract(
              verificationServerClickScript(
                awaiting.elementIndex,
                mouseSequence: true,
              ),
            );
            _logResolve(
              'detail-server-retry clicked=${awaiting.name} '
              'ok=${retry?['clicked'] == true} ${serverDiag()}',
            );
          }
          // Chen's in-page flow (2026-12-21): after the SERVER
          // click the player appears and its play icon must be
          // clicked before the stream loads. Same-origin embed
          // iframes can be activated right here, bound to lines
          // collected for this play; cross-origin lines fall
          // through to top-level embed navigation + play click.
          // Bounded: at most 3 attempts per play, supjav only.
          if (widget.sourceId == 'supjav' &&
              newLines > 0 &&
              detailPlayClicks < 3 &&
              awaitingWaitPolls >= 2 &&
              awaitingWaitPolls.isEven) {
            detailPlayClicks++;
            var clickResult = 'error';
            try {
              final raw = await _runJs(
                verificationDetailEmbedPlayClickScript(frames),
                timeout: _supjavJsTimeout,
              );
              clickResult = '${raw ?? ''}'.replaceAll('"', '');
            } catch (_) {}
            _logResolve(
              'detail-play-click server=${awaiting.name} '
              'attempt=$detailPlayClicks result=$clickResult '
              '${serverDiag()}',
            );
          }
          final hasConstructedLine =
              widget.sourceId == 'supjav' &&
              frames.any((f) => lineServers[f] == awaiting.name);
          if (verificationServerWaitDone(
                waitPolls: awaitingWaitPolls,
                newLines: newLines,
                settlePolls: awaitingSettlePolls,
              ) ||
              // The data-link line is already queued for this
              // SERVER; a brief wait for the click's own frame
              // is enough, the full wait only burns detail budget.
              (hasConstructedLine && awaitingWaitPolls >= 3)) {
            _logResolve(
              'detail-server-done clicked=${awaiting.name} '
              'result=${newLines > 0 ? 'line' : 'timeout'} '
              '${serverDiag()}',
            );
            awaitingServer = null;
          }
          continue;
        }
        // Click the next unclicked SERVER button, selected first.
        final pending = verificationServerClickOrder(
          servers,
        ).where((s) => !clickedKeys.contains(s.key)).toList();
        if (pending.isNotEmpty && onDetailPage) {
          final next = pending.first;
          if (!preClickSnapshotTaken) {
            preClickSnapshotTaken = true;
            preClickLines.addAll(frames);
          }
          clickedKeys.add(next.key);
          clickedNames.add(next.name);
          awaitingServer = next;
          awaitingWaitPolls = 0;
          awaitingSettlePolls = 0;
          awaitingLinesBefore = frames.length;
          awaitingRetried = false;
          _serverClickedAtMs = DateTime.now().millisecondsSinceEpoch;
          _serverClickTimesMs.add(_serverClickedAtMs);
          final click = await _extract(
            verificationServerClickScript(next.elementIndex),
          );
          _logResolve(
            'detail-server-click ${serverDiag()} '
            'ok=${click?['clicked'] == true}',
          );
          if (click?['clicked'] != true) {
            // Element vanished (DOM replaced between extract and
            // click): unmark so the next extraction's fresh index
            // retries it, but give up on a button that keeps
            // vanishing instead of clicking at air every poll.
            awaitingServer = null;
            final missing = (clickMissingCounts[next.key] ?? 0) + 1;
            clickMissingCounts[next.key] = missing;
            if (missing < 3) {
              clickedKeys.remove(next.key);
              clickedNames.remove(next.name);
            }
          }
          continue;
        }
        if (servers.isNotEmpty &&
            pending.isEmpty &&
            !verificationJavrateHoldPending(
              sourceId: widget.sourceId,
              activationWaitPolls: activationWaitPolls,
              bound: _capturedStreamBound,
              hasPlayerLine: frames.any(verificationJavrateIsPlayerLine),
            )) {
          // Every SERVER button clicked and awaited: collection is
          // done, lines (if any) go to the resolve loop below.
          break;
        }
        if (servers.isNotEmpty &&
            !onDetailPage &&
            effectivePolls >= verificationDetailNoServerMaxPolls) {
          // Buttons were seen but the page moved off the detail
          // address: do not burn the full collection budget.
          break;
        }
        // No SERVER buttons: lines already present settle briefly
        // (Jable shape); nothing at all fails fast, never ~21s.
        if (frames.isNotEmpty) {
          // Never stable-break inside the javrate activation
          // hold: that dropped the held DOM address and any
          // bound capture still inside its window.
          final holdPending = verificationJavrateHoldPending(
            sourceId: widget.sourceId,
            activationWaitPolls: activationWaitPolls,
            bound: _capturedStreamBound,
            hasPlayerLine: frames.any(verificationJavrateIsPlayerLine),
          );
          if ((effectivePolls >= 6 && stablePolls >= 3 && !holdPending) ||
              verificationJavrateDetailCollectDone(
                sourceId: widget.sourceId,
                effectivePolls: effectivePolls,
                stablePolls: stablePolls,
                settledPolls: settledPolls,
                hasPlayerLine: frames.any(verificationJavrateIsPlayerLine),
                holdPending: holdPending,
              )) {
            break;
          }
          continue;
        }
        // Generic detail player: click its play icon (bounded)
        // so the stream loads and the guard/poll can capture it,
        // instead of fast-failing on a page that simply had not
        // been played yet (GetAV, Chen 2026-12-21).
        if (verificationDetailPlayClickDue(
          sourceId: widget.sourceId,
          onDetailPage: onDetailPage,
          challenge: challengeNow,
          hasServers: servers.isNotEmpty,
          hasLines: frames.isNotEmpty,
          attempts: detailPlayClicks,
          effectivePolls: effectivePolls,
          lastAttemptPoll: lastDetailPlayClickPoll,
        )) {
          detailPlayClicks++;
          lastDetailPlayClickPoll = effectivePolls;
          var clickResult = 'error';
          try {
            final raw = await _runJs(
              verificationEmbedPlayClickScript,
              timeout: _supjavJsTimeout,
            );
            clickResult = '${raw ?? ''}'.replaceAll('"', '');
          } catch (_) {}
          _logResolve(
            'detail-play-click source=${widget.sourceId} '
            'attempt=$detailPlayClicks result=$clickResult '
            '${serverDiag()}',
          );
          continue;
        }
        if (verificationDetailNoServerFastFail(
              effectivePolls: effectivePolls,
              settledPolls: settledPolls,
              hasServers: servers.isNotEmpty,
              hasLines: frames.isNotEmpty,
              challenge: challengeNow,
            ) &&
            // Play-icon activation still owed: do not fast-fail
            // before the bounded clicks have had their chance.
            !(widget.sourceId != 'jable' &&
                widget.sourceId != 'supjav' &&
                detailPlayClicks < 3 &&
                effectivePolls < verificationDetailNoServerMaxPolls)) {
          _logResolve(
            'detail-no-servers polls=$effectivePolls '
            'settled=$settledPolls ${serverDiag()}',
          );
          break;
        }
      }
      // Last-moment guard captures (a click answer landing after
      // its bounded wait) still join the resolve queue.
      for (final line in verificationEmbedLines(
        widget.config,
        const [],
        _capturedEmbedLines,
        detailUrl: detailUrl,
        authorizedEmbedHosts: _embedAuthorization.hosts,
      )) {
        // Guard captures keep any SERVER attribution recorded when
        // the button data-* / click named them; unattributed ones
        // are ambient and resolve after the clicked servers.
        addFrame(line, lineServers[line] ?? '');
      }
      if (widget.sourceId == 'supjav') {
        // Resolve in clicked-SERVER order (selected EVS first),
        // ambient/pre-click lines last: a dead ambient line must
        // not burn its budget ahead of the server Chen picked.
        final ordered = verificationSupjavReorderRemaining(
          verificationOrderSupjavLines(
            frames,
            lineServers,
            effectiveServerOrder(),
          ),
          lineServers,
          effectiveServerOrder(),
          0,
        );
        frames
          ..clear()
          ..addAll(ordered);
      }
      if (widget.sourceId == 'javrate') {
        if (!javrateIframeLogged) {
          _logResolve(
            'javrate-chain stage=iframe result=none '
            'lines=${frames.length} playerLines=0 '
            'held=${javrateHeldStream != null} '
            'captured=${_capturedStream != null} '
            'bound=$_capturedStreamBound elapsedMs=$_resolveElapsedMs',
          );
        }
        // Collection ended (poll cap / stable / reload bound)
        // with the unbound DOM capture still held: keep it as
        // the probed last resort instead of dropping it when
        // the embed loop clears captures per line.
        if (javrateHeldStream == null &&
            _capturedStream != null &&
            !_capturedStreamBound &&
            frames.isNotEmpty) {
          javrateHeldStream = _capturedStream;
          _logResolve(
            'javrate-chain stage=hold-expired '
            'decision=resolve-lines reason=collection-ended '
            'elapsedMs=$_resolveElapsedMs ${serverDiag()}',
          );
          _capturedStream = null;
          _capturedStreamOrigin = '';
          _capturedStreamBound = false;
          _capturedStreamAtMs = 0;
        }
      }
      if (widget.sourceId == 'javrate' && frames.isNotEmpty) {
        // The detail page's own v2-player iframe is this
        // title's player (reference chain): authorize its
        // exact host for THIS play (detail-frame evidence,
        // slug-bound, ad hosts never) so the player page can
        // be navigated/activated top-level when fetch-parse
        // cannot name the stream, and resolve it first.
        _authorizeEmbedHosts(
          urls: frames.where(verificationJavrateIsPlayerLine),
          via: 'detail-frame',
          generation: _resolveGeneration,
          detailUrl: detailUrl,
          requestHost: verificationSourceHost(widget.config),
        );
        final ordered = verificationJavrateLineOrder(frames);
        frames
          ..clear()
          ..addAll(ordered);
        _logResolve(
          'javrate-chain stage=iframe lines=${frames.length} '
          'playerLines=${frames.where(verificationJavrateIsPlayerLine).length} '
          'firstHost=${Uri.tryParse(frames.first)?.host ?? ''} '
          'elapsedMs=$_resolveElapsedMs',
        );
      }
      _logResolve(
        'detail-done embeds=${frames.length} controls=$controlCount '
        '${widget.sourceId == 'javrate' ? 'polls=$detailPollsSeen elapsedMs=$_resolveElapsedMs ' : ''}'
        '${serverDiag()} '
        '${widget.sourceId == 'supjav' ? 'slug=$resolveSlug gen=$_resolveGeneration lineServers=${frames.map((f) => (lineServers[f] ?? '').isEmpty ? '-' : lineServers[f]).join(',')} ' : ''}'
        'blocked=$_blockedFrameCount '
        'hijacks=$_hijackCount challenge=$_challengeSeen',
      );
      final embedResults = <String>[];
      // Index loop: nested allowlisted lines append while iterating,
      // and EVERY line is tried. Per line: fetch-parse first (no
      // navigation, ad scripts never run); on CORS failure retry
      // fetch-parse same-origin from the embed origin; only then
      // navigate the embed under the guard, where stream capture
      // posts back instantly. supjav exception: an allowed SERVER
      // line navigates FIRST (the site's own SERVER -> play-icon
      // flow in the hidden WebView, stream sniffed and handed to
      // the DTV player), because cross-origin fetch-parse is
      // refused on its embed zone and burned the line budget
      // before the native flow ran (Chen 2026-12-22); fetch-parse
      // stays as the bounded fallback, 429 switches server at
      // once and 403 spends one same-origin retry. Every supjav
      // stage shares the line's wall-clock budget.
      final resolveStartedAtMs = DateTime.now().millisecondsSinceEpoch;
      // supjav one attempt per SERVER (Chen 2026-12-24
      // 重複解析 loop): ?l= lines whose SERVER already has
      // the direct ?c= jump are pruned before the loop, and
      // the loop skips equivalent/regressing shapes of a
      // SERVER already attempted (verificationSupjav
      // ServerLineSkipped). Only strict chain progression
      // (?l= -> ?c= -> provider) continues the same
      // attempt. The SERVER count shown in the status is
      // fixed here so nested lines cannot grow it.
      if (widget.sourceId == 'supjav') {
        final pruned = verificationSupjavPruneEquivalentLines(
          frames,
          lineServers,
        );
        if (pruned.length != frames.length) {
          _logResolve(
            'line-pruned count=${frames.length - pruned.length} '
            'slug=$resolveSlug gen=$_resolveGeneration '
            'class=equivalent-shape ${serverDiag()}',
          );
          frames
            ..clear()
            ..addAll(pruned);
        }
      }
      final supjavServerOrderSnapshot = <String>[];
      if (widget.sourceId == 'supjav') {
        for (final name in effectiveServerOrder()) {
          if (name.isNotEmpty &&
              !supjavServerOrderSnapshot.contains(name) &&
              frames.any((f) => lineServers[f] == name)) {
            supjavServerOrderSnapshot.add(name);
          }
        }
        for (final frame in frames) {
          final name = lineServers[frame] ?? '';
          if (name.isNotEmpty && !supjavServerOrderSnapshot.contains(name)) {
            supjavServerOrderSnapshot.add(name);
          }
        }
      }
      final supjavLinesTriedByServer = <String, int>{};
      final supjavMinTriedRankByServer = <String, int>{};
      final supjavExhaustedServers = <String>{};
      var supjavAmbientLinesTried = 0;
      var supjavPreviousServer = '';
      var supjavPreviousResult = '';
      lineLoop:
      for (var index = 0; index < frames.length; index++) {
        if (widget.sourceId == 'supjav') {
          // Depth-first per SERVER: a nested ?c=/provider
          // line queued by the previous line runs next,
          // before other servers' fallbacks burn budget.
          final reordered = verificationSupjavReorderRemaining(
            frames,
            lineServers,
            effectiveServerOrder(),
            index,
          );
          frames
            ..clear()
            ..addAll(reordered);
          currentResolveIndex = index;
        }
        if (_resolveStale) {
          _logResolve(
            'resolve-stale gen=$_resolveGeneration '
            'currentGen=$verificationCurrentResolveGeneration '
            'stage=embed embed=$index',
          );
          return;
        }
        // supjav whole-play deadline (round11-B): detail
        // collection and every SERVER line share one total
        // budget from play start, plus the single granted
        // human-verification extension. The old resolve-only
        // budget (110s, checked between lines, +90s whenever
        // any challenge had been seen) stacked on top of the
        // detail budget and per-line challenge extensions,
        // so a dead title spun at 正在解析播放串流 for
        // minutes before failing formally.
        var supjavTotalRemainingMs = verificationSupjavLineBudgetMs;
        if (widget.sourceId == 'supjav') {
          supjavTotalRemainingMs = verificationSupjavTotalRemainingMs(
            elapsedMs: DateTime.now().millisecondsSinceEpoch - _playStartedAtMs,
            challengeExtensionGranted: _supjavChallengeExtensionGranted,
          );
          // The resolve-phase cap still applies when detail
          // collection was fast.
          final resolveRemainingMs =
              verificationSupjavResolveBudgetMs +
              (_supjavChallengeExtensionGranted
                  ? verificationSupjavChallengeBudgetMs
                  : 0) -
              (DateTime.now().millisecondsSinceEpoch - resolveStartedAtMs);
          if (resolveRemainingMs < supjavTotalRemainingMs) {
            supjavTotalRemainingMs = resolveRemainingMs;
          }
          if (supjavTotalRemainingMs <= 0) {
            _logResolve(
              'resolve-deadline slug=$resolveSlug gen=$_resolveGeneration '
              'class=line-timeout embed=$index '
              'elapsedMs=${DateTime.now().millisecondsSinceEpoch - _playStartedAtMs} '
              '${serverDiag()}',
            );
            break;
          }
        }
        final embed = frames[index];
        final serverName = lineServers[embed] ?? '';
        _resolveServerName = serverName;
        final supjavStageRank = widget.sourceId == 'supjav'
            ? verificationSupjavLineStageRank(embed)
            : 0;
        if (widget.sourceId == 'supjav' &&
            verificationSupjavServerLineSkipped(
              server: serverName,
              linesTriedForServer: supjavLinesTriedByServer[serverName] ?? 0,
              minTriedStageRank: supjavMinTriedRankByServer[serverName],
              stageRank: supjavStageRank,
              providerLandedNoStream: supjavExhaustedServers.contains(
                serverName,
              ),
              ambientLinesTried: supjavAmbientLinesTried,
            )) {
          _logResolve(
            'line-skipped server=${serverName.isEmpty ? '-' : serverName} '
            'embed=$index slug=$resolveSlug gen=$_resolveGeneration '
            'class=server-exhausted '
            'tried=${supjavLinesTriedByServer[serverName] ?? 0} '
            'rank=$supjavStageRank ${serverDiag()}',
          );
          continue;
        }
        final supjavProgression =
            widget.sourceId == 'supjav' &&
            serverName.isNotEmpty &&
            (supjavLinesTriedByServer[serverName] ?? 0) > 0;
        if (widget.sourceId == 'supjav') {
          if (serverName.isEmpty) {
            supjavAmbientLinesTried++;
          } else {
            supjavLinesTriedByServer[serverName] =
                (supjavLinesTriedByServer[serverName] ?? 0) + 1;
            final minRank = supjavMinTriedRankByServer[serverName];
            if (minRank == null || supjavStageRank < minRank) {
              supjavMinTriedRankByServer[serverName] = supjavStageRank;
            }
          }
        }
        if (widget.sourceId == 'supjav' && mounted) {
          // Progress, not a frozen spinner: which SERVER of
          // how many (fixed count), and why the previous
          // SERVER failed, so switching reads as progress
          // instead of a repeating parse.
          setState(
            () => _status = verificationSupjavResolveStatus(
              server: serverName,
              serverOrdinal: supjavServerOrderSnapshot.indexOf(serverName) + 1,
              serverCount: supjavServerOrderSnapshot.length,
              ambientOrdinal: supjavAmbientLinesTried,
              previousServer: supjavPreviousServer,
              previousResult: supjavPreviousResult,
              progression: supjavProgression,
            ),
          );
        }
        if (widget.sourceId == 'supjav' || widget.sourceId == 'javrate') {
          _lineRedirectHops = 0;
          _lineLanded = false;
          _lineProviderUrl = '';
          _lineProviderLanded = false;
          _lineLoadStartedAtMs = DateTime.now().millisecondsSinceEpoch;
        }
        final lineStartedAtMs = DateTime.now().millisecondsSinceEpoch;
        int lineElapsedMs() =>
            DateTime.now().millisecondsSinceEpoch - lineStartedAtMs;
        // A line may not spend past the whole-play deadline:
        // its stage budgets share whatever total time is left.
        final effectiveLineBudgetMs =
            widget.sourceId == 'supjav' &&
                supjavTotalRemainingMs < verificationSupjavLineBudgetMs
            ? supjavTotalRemainingMs
            : verificationSupjavLineBudgetMs;
        int stageBudgetMs(String stage) => verificationSupjavStageBudgetMs(
          stage: stage,
          elapsedMs: lineElapsedMs(),
          lineBudgetMs: effectiveLineBudgetMs,
        );
        _embedIndex = index;
        _resolveEmbedHost = Uri.tryParse(embed)?.host ?? '';
        _resolveEmbedUrl = embed;
        _capturedStream = null;
        _capturedStreamOrigin = '';
        _capturedStreamBound = false;
        _capturedStreamServerAjax = false;

        _capturedStreamAtMs = 0;
        _loggedBlocked.clear();
        var result = 'timeout';
        // A landed provider page with no stream exhausts its
        // SERVER (round11-B): its remaining jump shapes name
        // that same page and are skipped at the loop top.
        void recordLineOutcome() {
          if (widget.sourceId == 'supjav' &&
              serverName.isNotEmpty &&
              verificationSupjavProviderLandedNoStream(
                providerLanded: _lineProviderLanded,
                result: result,
              )) {
            supjavExhaustedServers.add(serverName);
          }
          // Previous-SERVER failure for the next status line;
          // nested progression is not a failure.
          if (widget.sourceId == 'supjav' &&
              serverName.isNotEmpty &&
              verificationSupjavFailureLabel(result).isNotEmpty) {
            supjavPreviousServer = serverName;
            supjavPreviousResult = result;
          }
        }

        // Join guard-captured nested lines, record + log this
        // line's outcome. Used by the normal end of the loop
        // and by javrate probe-failure line switches.
        void finishLine() {
          recordLineOutcome();
          // Guard-captured nested embeds from this line's fetch/
          // navigation join the queue and are tried in turn;
          // supjav lines keep their SERVER attribution (addFrame
          // also enforces the per-server cap/eviction).
          for (final line in verificationEmbedLines(
            widget.config,
            const [],
            _capturedEmbedLines,
            detailUrl: _resolveDetailUrl,
            authorizedEmbedHosts: _embedAuthorization.hosts,
          )) {
            addFrame(line, lineServers[line] ?? serverName);
          }
          embedResults.add(result);
          _logResolve(
            'embed-done embed=$index of=${frames.length} '
            '${widget.sourceId == 'supjav' ? 'server=${serverName.isEmpty ? '-' : serverName} slug=$resolveSlug gen=$_resolveGeneration ' : ''}'
            '${verificationUrlShape(embed)} '
            'result=$result '
            '${widget.sourceId == 'supjav' ? 'class=${verificationSupjavFailureClass(result)} elapsedMs=${lineElapsedMs()} next=${index + 1 < frames.length ? ((lineServers[frames[index + 1]] ?? '').isEmpty ? '-' : lineServers[frames[index + 1]]) : '-'} ' : ''}'
            'hijacks=$_hijackCount',
          );
        }

        // Unknown-host embed-like lines are fetch-parsed as text
        // only: never navigated to, never revealed, no same-origin
        // visit to their origin. A host authorized for this play
        // (SERVER AJAX / button data-*) is a full line: fetch-parse,
        // same-origin and navigation all allowed for that host.
        final allowedLine = verificationNavigationAllowed(
          widget.config,
          embed,
          authorizedEmbedHosts: _embedAuthorization.hosts,
        );
        _logResolve(
          'embed-start embed=$index of=${frames.length} '
          '${widget.sourceId == 'supjav' ? 'server=${serverName.isEmpty ? '-' : serverName} slug=$resolveSlug gen=$_resolveGeneration budgetMs=$effectiveLineBudgetMs kind=${verificationSupjavJumpKind(embed).isEmpty ? 'embed' : 'jump-${verificationSupjavJumpKind(embed)}'} ' : ''}'
          '${verificationUrlShape(embed)} allowed=$allowedLine '
          'authorized=${_embedAuthorization.isAuthorized(_resolveEmbedHost)} '
          'knownEmbed=${verificationIsKnownEmbedHost(widget.config, Uri.tryParse(embed)?.host ?? '')}'
          '${widget.sourceId == 'javrate' ? ' elapsedMs=$_resolveElapsedMs' : ''}',
        );
        var navigatedFirst = false;
        if (verificationSupjavNavigateFirst(
              sourceId: widget.sourceId,
              allowedLine: allowedLine,
              embed: embed,
            ) ||
            verificationJavrateNavigateFirst(
              sourceId: widget.sourceId,
              allowedLine: allowedLine,
              embed: embed,
            )) {
          navigatedFirst = true;
          final budgetMs = widget.sourceId == 'supjav'
              ? stageBudgetMs('navigate')
              : null;
          if (widget.sourceId == 'javrate') {
            _logResolve(
              'javrate-chain stage=player-navigate result=start '
              'embed=$index host=$_resolveEmbedHost '
              'allowed=$allowedLine '
              'authorized=${_embedAuthorization.isAuthorized(_resolveEmbedHost)}',
            );
          } else {
            _logResolve(
              'server-stage server=${serverName.isEmpty ? '-' : serverName} '
              'stage=navigate embed=$index slug=$resolveSlug '
              'gen=$_resolveGeneration budgetMs=$budgetMs',
            );
          }
          final framesBeforeNavigate = frames.length;
          result = await _navigateEmbed(
            card,
            embed,
            index,
            frames,
            budgetMs: budgetMs,
            serverName: serverName,
          );
          if (result == 'played' || result == 'stale') return;
          // Nested lines the navigation queued inherit this
          // SERVER's attribution; lines already queued keep theirs.
          for (final line in frames.skip(framesBeforeNavigate)) {
            attributeLine(line, serverName);
          }
          if (widget.sourceId == 'javrate') {
            _logResolve(
              'javrate-chain stage=player-navigate result=$result '
              'embed=$index host=$_resolveEmbedHost '
              'captured=${_capturedStream != null} '
              'bound=$_capturedStreamBound '
              'elapsedMs=${lineElapsedMs()}',
            );
          }
          if (_capturedStream != null) {
            if (widget.sourceId == 'javrate') {
              // Activation capture still owes the playlist+
              // segment probe (bound disposition inside); a
              // definitive failure falls to fetch-parse below
              // instead of opening an unproven address.
              final opened = await _openPlayer(
                card,
                _capturedStream!,
                _lineProviderUrl.isNotEmpty ? _lineProviderUrl : embed,
                probeHeaders: true,
                boundStream: true,
              );
              if (opened) return;
              javrateProbeFailed = true;
              result = 'probe-failed';
            } else {
              await _openPlayer(card, _capturedStream!, embed);
              return;
            }
          }
          if (result == 'challenge' || result == 'nested') {
            if (widget.sourceId == 'javrate') {
              finishLine();
              continue;
            }
            embedResults.add(result);
            _logResolve(
              'embed-done embed=$index of=${frames.length} '
              'server=${serverName.isEmpty ? '-' : serverName} '
              'slug=$resolveSlug gen=$_resolveGeneration '
              '${verificationUrlShape(embed)} '
              'result=$result class=${verificationSupjavFailureClass(result)} '
              'elapsedMs=${lineElapsedMs()} '
              'next=${index + 1 < frames.length ? ((lineServers[frames[index + 1]] ?? '').isEmpty ? '-' : lineServers[frames[index + 1]]) : '-'} '
              'hijacks=$_hijackCount',
            );
            continue;
          }
          // Navigate timed out / was hijacked: one bounded
          // fetch-parse fallback inside the same line budget,
          // then the next SERVER. A late capture from this line
          // must not play under the next line's identity.
          _capturedStream = null;
          _capturedStreamOrigin = '';
          _capturedStreamBound = false;
          _capturedStreamServerAjax = false;
          _capturedStreamAtMs = 0;
        }
        if (navigatedFirst &&
            widget.sourceId == 'supjav' &&
            verificationSupjavJumpKind(embed) == 'c') {
          _logResolve(
            'server-stage server=${serverName.isEmpty ? '-' : serverName} '
            'stage=fetch embed=$index slug=$resolveSlug '
            'gen=$_resolveGeneration result=skipped '
            'class=jump-c-navigated elapsedMs=${lineElapsedMs()}',
          );
          finishLine();
          continue;
        }
        final fetchBudgetMs = widget.sourceId == 'supjav'
            ? stageBudgetMs('fetch')
            : null;
        if (fetchBudgetMs != null && fetchBudgetMs <= 0) {
          result = 'line-timeout';
          recordLineOutcome();
          embedResults.add(result);
          _logResolve(
            'embed-done embed=$index of=${frames.length} '
            'server=${serverName.isEmpty ? '-' : serverName} '
            'slug=$resolveSlug gen=$_resolveGeneration '
            '${verificationUrlShape(embed)} '
            'result=$result class=line-timeout '
            'elapsedMs=${lineElapsedMs()} '
            'next=${index + 1 < frames.length ? ((lineServers[frames[index + 1]] ?? '').isEmpty ? '-' : lineServers[frames[index + 1]]) : '-'} '
            'hijacks=$_hijackCount',
          );
          continue;
        }
        if (widget.sourceId == 'supjav') {
          _logResolve(
            'server-stage server=${serverName.isEmpty ? '-' : serverName} '
            'stage=fetch embed=$index slug=$resolveSlug '
            'gen=$_resolveGeneration budgetMs=$fetchBudgetMs',
          );
        }
        var fetched = await _fetchParseEmbed(
          embed,
          budgetMs: fetchBudgetMs,
          serverName: serverName,
        );
        if (widget.sourceId == 'javrate') {
          _logResolve(
            'javrate-chain stage=player-fetch '
            'result=${fetched == null
                ? 'none'
                : fetched['ok'] == true
                ? 'ok'
                : 'failed'} '
            'embed=$index fetchMs=${fetched?['elapsedMs'] ?? '-'} '
            'lineMs=${lineElapsedMs()} elapsedMs=$_resolveElapsedMs',
          );
        }
        if (_capturedStream != null) {
          final opened = await _openPlayer(
            card,
            _capturedStream!,
            embed,
            probeHeaders: widget.sourceId == 'javrate',
            boundStream: widget.sourceId == 'javrate',
          );
          if (opened || widget.sourceId != 'javrate') return;
          javrateProbeFailed = true;
          result = 'probe-failed';
          finishLine();
          continue lineLoop;
        }
        // Held guard scan fallback: only when the fetch
        // produced nothing and this line cannot be navigated
        // for activation — otherwise signedStreams / the
        // activated player judge first.
        if (widget.sourceId == 'javrate' &&
            fetched == null &&
            !allowedLine &&
            _javrateHeldFetchStream != null) {
          _logResolve(
            'javrate-chain stage=held-fetch result=open '
            'embed=$index '
            'streamHost=${Uri.tryParse(_javrateHeldFetchStream!)?.host ?? ''} '
            'elapsedMs=$_resolveElapsedMs',
          );
          final opened = await _openPlayer(
            card,
            _javrateHeldFetchStream!,
            embed,
            probeHeaders: true,
            boundStream: true,
            probeVariantLimit: 3,
          );
          if (opened) return;
          javrateProbeFailed = true;
          result = 'probe-failed';
          finishLine();
          continue lineLoop;
        }
        if (fetched != null && fetched['ok'] != true) {
          _logResolve(
            'fetch-failed embed=$index '
            '${verificationUrlShape(embed)} '
            'error=${fetched['error']} '
            'credentials=${fetched['credentials'] ?? '-'} '
            'elapsedMs=${fetched['elapsedMs'] ?? '-'} '
            'message=${verificationSanitizedError(fetched['message'])}',
          );
          fetched =
              allowedLine &&
                  (widget.sourceId != 'supjav' ||
                      stageBudgetMs('same-origin') > 0)
              ? await _sameOriginFetchParse(
                  embed,
                  index,
                  budgetMs: widget.sourceId == 'supjav'
                      ? stageBudgetMs('same-origin')
                      : null,
                  serverName: serverName,
                )
              : null;
          if (_capturedStream != null) {
            final opened = await _openPlayer(
              card,
              _capturedStream!,
              embed,
              probeHeaders: widget.sourceId == 'javrate',
              boundStream: widget.sourceId == 'javrate',
            );
            if (opened || widget.sourceId != 'javrate') return;
            javrateProbeFailed = true;
            result = 'probe-failed';
            finishLine();
            continue lineLoop;
          }
        }
        // supjav 401/403 fetch-parse answer (fetch resolves on
        // HTTP errors, so ok=true): the cross-origin identity
        // was refused — retry same-origin from the embed origin
        // before navigating into the same refusal. See
        // verificationEmbedFetchDisposition.
        if (fetched != null &&
            fetched['ok'] == true &&
            allowedLine &&
            verificationEmbedFetchDisposition(
                  sourceId: widget.sourceId,
                  status: (fetched['status'] as num?)?.toInt() ?? 0,
                  challenge: fetched['challenge'] == true,
                  hasStreams:
                      _stringList(fetched['streams']).isNotEmpty ||
                      (fetched['packed'] as List? ?? const []).isNotEmpty,
                ) ==
                'same-origin') {
          _logResolve(
            'fetch-forbidden embed=$index '
            'server=${serverName.isEmpty ? '-' : serverName} '
            'stage=fetch class=forbidden '
            '${verificationUrlShape(embed)} '
            'status=${fetched['status']} retry=same-origin',
          );
          fetched =
              (stageBudgetMs('same-origin') > 0
                  ? await _sameOriginFetchParse(
                      embed,
                      index,
                      budgetMs: stageBudgetMs('same-origin'),
                      serverName: serverName,
                    )
                  : null) ??
              fetched;
          if (_capturedStream != null) {
            final opened = await _openPlayer(
              card,
              _capturedStream!,
              embed,
              probeHeaders: widget.sourceId == 'javrate',
              boundStream: widget.sourceId == 'javrate',
            );
            if (opened || widget.sourceId != 'javrate') return;
            javrateProbeFailed = true;
            result = 'probe-failed';
            finishLine();
            continue lineLoop;
          }
        }
        var navigate = allowedLine && !navigatedFirst;
        if (fetched != null && fetched['ok'] == true) {
          final finalUrl = '${fetched['finalUrl'] ?? ''}';
          final streams = _streamsFromFetched(fetched);
          _logResolve(
            'fetch embed=$index ${verificationUrlShape(embed)} '
            'status=${fetched['status']} '
            'credentials=${fetched['credentials'] ?? '-'} '
            'length=${fetched['length'] ?? '-'} '
            'elapsedMs=${fetched['elapsedMs'] ?? '-'} '
            'streams=${streams.length} '
            'frames=${_stringList(fetched['frames']).length} '
            'embeds=${_stringList(fetched['embeds']).length} '
            'packed=${(fetched['packed'] as List? ?? const []).length} '
            '${widget.sourceId == 'supjav' ? 'olid=${'${fetched['olid'] ?? ''}'.isNotEmpty ? 'present' : 'absent'} declared=${fetched['olidDeclared'] == true} ' : ''}'
            '${widget.sourceId == 'javrate' ? 'signed=${_stringList(fetched['signedStreams']).length} ' : ''}'
            'final=${verificationUrlShape(finalUrl)} '
            'challenge=${fetched['challenge'] == true}',
          );
          if (finalUrl.isNotEmpty &&
              !verificationNavigationAllowed(
                widget.config,
                finalUrl,
                authorizedEmbedHosts: _embedAuthorization.hosts,
              ) &&
              Uri.tryParse(finalUrl)?.host != Uri.tryParse(embed)?.host &&
              // Same-zone redirect (sibling subdomain) authorizes
              // the landing host and keeps this line; only an
              // off-zone landing is a hijack.
              !_authorizeEmbedRedirect(
                finalUrl,
                parentHost: Uri.tryParse(embed)?.host ?? '',
                viaFetch: true,
              )) {
            // Embed server itself redirects off-zone (ad host):
            // navigating would be hijacked too — this line fails
            // and the next server line is tried.
            _hijackCount++;
            _logResolve(
              'guard-block hijack-fetch-redirect embed=$index '
              'server=${serverName.isEmpty ? '-' : serverName} '
              'stage=fetch host=${Uri.tryParse(finalUrl)?.host ?? ''} '
              'class=blocked-redirect reason=not-allowlisted',
            );
            _logEmbedBlocked(finalUrl, count: false);
            result = 'redirect';
            navigate = false;
          } else if (widget.sourceId == 'huaduys' &&
              finalUrl.isNotEmpty &&
              verificationHuaduysWorkId(finalUrl).isNotEmpty &&
              !verificationHuaduysBoundToWork(
                url: finalUrl,
                detailUrl: detailUrl,
              )) {
            // Mirror rotation landed the fetch on another work's
            // page: its player config is that work's stream,
            // never this title's (Chen #2986). Fail this line;
            // the next id-bound line / navigation judges.
            _logResolve(
              'fetch-rejected reason=wrong-work embed=$index '
              'gen=$_resolveGeneration',
            );
            result = 'wrong-work';
            navigate = false;
          } else if (widget.sourceId == 'supjav' &&
              verificationSupjavOlidJumpUrl(
                embed,
                '${fetched['olid'] ?? ''}',
                declared: fetched['olidDeclared'] == true,
              ).isNotEmpty) {
            // Declared supremejav jump: queue the ?c= line
            // under this SERVER; it navigates the site's
            // 302 to the provider page next (depth-first).
            final jump = verificationSupjavOlidJumpUrl(
              embed,
              '${fetched['olid'] ?? ''}',
              declared: fetched['olidDeclared'] == true,
            );
            final queued = frames.contains(jump) || addFrame(jump, serverName);
            _logResolve(
              'server-stage server=${serverName.isEmpty ? '-' : serverName} '
              'stage=olid-jump embed=$index slug=$resolveSlug '
              'gen=$_resolveGeneration '
              'result=${queued ? 'queued' : 'rejected'} '
              'class=jump-line queue=${frames.length}',
            );
            result = 'nested';
            navigate = false;
          } else if (streams.isNotEmpty) {
            if (widget.sourceId == 'javrate') {
              final namedSigned = fetched['signedStreams'] is List
                  ? (fetched['signedStreams'] as List).length
                  : 0;
              _logResolve(
                'javrate-chain stage=signed-url '
                'result=${namedSigned > 0 ? 'named' : 'scan-only'} '
                'signed=$namedSigned '
                'embed=$index streams=${streams.length} '
                'streamHost=${Uri.tryParse(streams.first)?.host ?? ''} '
                'lineMs=${lineElapsedMs()} elapsedMs=$_resolveElapsedMs',
              );
            }
            for (final stream
                in widget.sourceId == 'javrate'
                    ? streams
                    : verificationRankedStreams(streams)) {
              final opened = await _openPlayer(
                card,
                stream,
                _lineProviderUrl.isNotEmpty ? _lineProviderUrl : embed,
                probeHeaders: widget.sourceId == 'javrate',
                boundStream: widget.sourceId == 'javrate',
                // Fresh signed playlist (~30s expiry): probe
                // the first three header shapes fast, then
                // open (see _probeJavrateHeaders).
                probeVariantLimit: widget.sourceId == 'javrate' ? 3 : null,
              );
              if (opened || widget.sourceId != 'javrate') return;
            }
            javrateProbeFailed = true;
            result = 'probe-failed';
            // A stale/unsigned/mis-extracted address in the
            // player HTML must not kill the line: navigate
            // the player page and press play, which is what
            // generates a fresh signed address / bound
            // capture. navigate=false here was the recurring
            // no-valid-URL dead end.
            navigate = verificationJavrateFetchProbeFallback(
              sourceId: widget.sourceId,
              allowedLine: allowedLine,
              navigatedFirst: navigatedFirst,
              embed: embed,
            );
            _logResolve(
              'javrate-chain stage=player-fetch result=probe-failed '
              'embed=$index streams=${streams.length} '
              'fallback=${navigate ? 'navigate-activation' : 'none'} '
              'elapsedMs=${lineElapsedMs()}',
            );
          } else {
            final fetchedFrames = _stringList(
              fetched['frames'],
            ).map((f) => Uri.parse(embed).resolve(f).toString()).toList();
            // Authorization after parse: this authorized/known
            // embed page's own nested player layer names the
            // next host. Authorize before judging nested lines
            // (supjav only; ad hosts still never authorize, and
            // nested lines queue behind the remaining servers).
            if (widget.sourceId == 'supjav' ||
                (widget.sourceId == 'javrate' &&
                    verificationJavrateIsPlayerLine(embed))) {
              _authorizeEmbedHosts(
                urls: [...fetchedFrames, ..._stringList(fetched['embeds'])],
                via: 'embed-nested',
                generation: _resolveGeneration,
                detailUrl: _resolveDetailUrl,
                parentHost: Uri.tryParse(embed)?.host ?? '',
              );
            }
            for (final frame in fetchedFrames.toSet()) {
              if (!verificationIsEmbedLine(
                widget.config,
                frame,
                authorizedEmbedHosts: _embedAuthorization.hosts,
              )) {
                _logEmbedBlocked(
                  frame,
                  reason: verificationIsAdUrl(frame)
                      ? 'ad-host'
                      : 'not-allowlisted',
                );
              }
            }
            final nested = verificationEmbedLines(
              widget.config,
              fetchedFrames,
              _stringList(fetched['embeds']),
              detailUrl: _resolveDetailUrl,
              authorizedEmbedHosts: _embedAuthorization.hosts,
            ).where((f) => f != embed && !frames.contains(f)).toList();
            if (nested.isNotEmpty && fetched['challenge'] != true) {
              for (final line in nested) {
                addFrame(line, serverName);
              }
              result = 'nested';
              navigate = false;
            } else if (widget.sourceId == 'supjav' &&
                finalUrl.isNotEmpty &&
                finalUrl != embed &&
                !frames.contains(finalUrl) &&
                fetched['challenge'] != true &&
                _embedAuthorization.isAuthorized(
                  Uri.tryParse(finalUrl)?.host ?? '',
                )) {
              // The ?c= jump fetch landed on the provider
              // page (authorized by the redirect chain) but
              // its HTML named no stream/nested line: queue
              // the provider page itself to navigate +
              // play-click under this SERVER instead of
              // failing the line as no-stream (Chen #2993).
              final queued = addFrame(finalUrl, serverName);
              _logResolve(
                'server-stage server=${serverName.isEmpty ? '-' : serverName} '
                'stage=provider-redirect embed=$index '
                'slug=$resolveSlug gen=$_resolveGeneration '
                'result=${queued ? 'queued' : 'rejected'} '
                'class=provider-line queue=${frames.length} '
                'host=${Uri.tryParse(finalUrl)?.host ?? ''}',
              );
              result = 'nested';
              navigate = false;
            } else if (verificationEmbedFetchDisposition(
                  sourceId: widget.sourceId,
                  status: (fetched['status'] as num?)?.toInt() ?? 0,
                  challenge: fetched['challenge'] == true,
                  hasStreams: false,
                ) ==
                'rate-limited') {
              // HTTP 429: this SERVER line is rate-limited —
              // fail it now and move to the next server instead
              // of navigating into the same limit.
              result = 'rate-limited';
              navigate = false;
            } else if (widget.sourceId == 'supjav' &&
                verificationEmbedFetchDisposition(
                      sourceId: widget.sourceId,
                      status: (fetched['status'] as num?)?.toInt() ?? 0,
                      challenge: fetched['challenge'] == true,
                      hasStreams: false,
                    ) ==
                    'same-origin') {
              // 401/403 survived the same-origin retry (or the
              // line budget ran out): this SERVER is forbidden,
              // fail it and move to the next server instead of
              // navigating into the same refusal.
              result = 'forbidden';
              navigate = false;
            }
            // Challenge HTML or a stream built only by page scripts:
            // navigate so the user can verify / the player can run.
          }
        }
        if (navigate) {
          final framesBeforeNavigate = frames.length;
          result = await _navigateEmbed(
            card,
            embed,
            index,
            frames,
            budgetMs: widget.sourceId == 'supjav'
                ? stageBudgetMs('navigate')
                : null,
            serverName: serverName,
          );
          for (final line in frames.skip(framesBeforeNavigate)) {
            attributeLine(line, serverName);
          }
          if (result == 'played' || result == 'stale') return;
        }
        if (result == 'probe-failed') javrateProbeFailed = true;
        finishLine();
      }
      if (javrateHeldStream != null && !_resolveStale) {
        // Every player line failed: the held detail-DOM
        // address gets one probed chance (the session may
        // have warmed by visiting the player page), with the
        // player line as Referer when one was collected.
        final heldReferer = verificationJavrateStreamReferer(
          detailUrl: detailUrl,
          lines: verificationJavrateLineOrder(frames),
        );
        _logResolve(
          'javrate-chain stage=held-fallback '
          'refererHost=${Uri.tryParse(heldReferer)?.host ?? ''} '
          'elapsedMs=$_resolveElapsedMs ${serverDiag()}',
        );
        final opened = await _openPlayer(
          card,
          javrateHeldStream,
          heldReferer,
          probeHeaders: true,
        );
        if (opened) return;
        javrateProbeFailed = true;
      }
      if (heldFallbackStream != null && !_resolveStale) {
        _logResolve('getav-mp4-fallback ${serverDiag()}');
        await _openPlayer(card, heldFallbackStream, detailUrl);
        return;
      }
      if (heldServerAjaxStream != null && !_resolveStale) {
        // Embed lines could not produce a stream: the held
        // SERVER-AJAX stream opens with the clicked server's
        // embed line as Referer/Origin (never the detail
        // page), still in the DTV player.
        final fallbackReferer = frames.isNotEmpty
            ? frames.first
            : _capturedEmbedLines.isNotEmpty
            ? _capturedEmbedLines.first
            : detailUrl;
        _logResolve(
          'server-stream-fallback refererHost='
          '${Uri.tryParse(fallbackReferer)?.host ?? ''} ${serverDiag()}',
        );
        await _openPlayer(card, heldServerAjaxStream, fallbackReferer);
        return;
      }
      _resolveStage = 'done';
      _logResolve(
        'resolve-failed embeds=${frames.length} '
        '${serverDiag()} '
        '${widget.sourceId == 'supjav' ? 'slug=$resolveSlug gen=$_resolveGeneration lineServers=${frames.map((f) => (lineServers[f] ?? '').isEmpty ? '-' : lineServers[f]).join(',')} classes=${embedResults.map(verificationSupjavFailureClass).join(',')} ' : ''}'
        'results=${verificationResultSummary(embedResults)} '
        '${widget.sourceId == 'javrate' ? 'javratePlayerLines=${frames.where(verificationJavrateIsPlayerLine).length} javrateHeld=${javrateHeldStream != null} javrateProbeFailed=$javrateProbeFailed elapsedMs=$_resolveElapsedMs ' : ''}'
        'hijacks=$_hijackCount '
        'blocked=$_blockedFrameCount challenge=$_challengeSeen',
      );
      // Park the hidden WebView; the catalog grid stays in front.
      await loadResolveUrl('about:blank');
      if (mounted) {
        // Failure category stays screenshot-distinguishable without
        // exposing ad domains or English errors.
        setState(() {
          _status = _hijackCount > 0
              ? '播放解析失敗：線路被廣告跳轉攔截（$_hijackCount 次），請換一部或稍後重試（詳情見播放除錯紀錄）'
              : _challengeSeen
              ? '播放解析失敗：驗證未完成或已逾時，請再試一次'
              : embedResults.contains('rate-limited')
              ? '播放解析失敗：站方線路限流，請稍後再試'
              : embedResults.isNotEmpty &&
                    embedResults.every((r) => r == 'forbidden')
              ? '播放解析失敗：站方線路拒絕存取（403），請稍後再試'
              : javrateProbeFailed || embedResults.contains('probe-failed')
              ? '播放解析失敗：站方串流驗證未通過（playlist/segment），請換一部或稍後重試'
              : frames.isEmpty && _blockedFrameCount > 0
              ? '播放解析失敗：播放線路不在允許清單（攔截 $_blockedFrameCount 條），請回報此畫面'
              : '播放解析失敗：找不到可播放串流（線路逾時），請換一部或稍後重試';
          if (widget.sourceId == 'supjav') {
            // Formal failure, bounded and final: name how
            // many SERVERs were tried (each once) and arm
            // the explicit 重試解析 action. Nothing retries
            // automatically past this point.
            if (supjavServerOrderSnapshot.isNotEmpty) {
              _status =
                  '$_status（已嘗試 ${supjavServerOrderSnapshot.length} 個 SERVER）';
            }
            _resolveFailedCard = card;
          }
        });
      }
    } finally {
      // Generation over: every dynamically authorized embed host
      // is revoked, in Dart and in the page-side guard mirror.
      _embedAuthorization.revoke();
      unawaited(
        _runJs(
          verificationAuthorizedEmbedHostsScript(const {}),
        ).catchError((_) => null),
      );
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
    final detailRepository =
        verificationDetailUsesRealRepository(widget.sourceId)
        ? null
        : VerificationDetailRepository(
            widget.repository,
            episodes: card.episodes,
          );
    try {
      await Navigator.of(context).push<void>(
        MaterialPageRoute(
          builder: (_) => DetailScreen(
            drama: verificationCardDrama(widget.config, card),
            // gimyai/黃果影片 have a real detail page behind
            // the card (episodes/lines/cast/seasons): open it
            // through the real repository exactly like a
            // native catalog card — native detail first, and
            // a verification-walled answer falls back to the
            // WebView detail parse in the same session
            // (detail_screen, #2986). The local single-episode
            // VerificationDetailRepository would strand a
            // series on episode 1 with no episode list (and
            // 黃果 playback on the streamless /series/ page).
            repository: detailRepository ?? widget.repository,
            store: widget.store,
          ),
        ),
      );
      // Detail adopted a core episode count (ppnix/5lxtv):
      // write it back onto this catalog card so the grid
      // badge matches the detail page instead of reverting
      // to 共1集 / no badge on return (Chen 2026-12-24).
      // Upgrade-only inside the helper; other sources never
      // set adoptedEpisodeCount.
      final adopted = detailRepository?.adoptedEpisodeCount ?? 0;
      if (adopted >= 2 && mounted) {
        final key = verificationCardKey(card.url);
        var changed = false;
        final updated = [
          for (final existing in _cards)
            if (verificationCardKey(existing.url) == key)
              () {
                final next = verificationCardWithEpisodeBadge(
                  existing,
                  adopted,
                );
                if (!identical(next, existing)) changed = true;
                return next;
              }()
            else
              existing,
        ];
        if (changed) setState(() => _cards = updated);
      }
    } finally {
      appNavigationObserver.changes.removeListener(onNavigation);
    }
  }

  /// WebView session cookie header for [urls]' hosts,
  /// device-local only: handed to the DTV player's stream
  /// plan so mpv presents the identity the browser player
  /// used, never logged, never persisted by Dart. Jable's
  /// verified path does not use it.
  Future<String> _sessionCookieHeader(List<String> urls) async {
    final pairs = <(String, String)>[];
    final seen = <String>{};
    for (final url in urls) {
      final uri = Uri.tryParse(url);
      if (uri == null || uri.host.isEmpty || !seen.add(uri.host)) {
        continue;
      }
      try {
        if (Platform.isWindows) {
          final cookies =
              await _winController?.getCookies(url) ??
              const <win_webview.WebviewCookie>[];
          pairs.addAll([for (final c in cookies) (c.name, c.value)]);
        } else {
          final cookies = await WebViewCookieManager().getCookies(domain: uri);
          pairs.addAll([for (final c in cookies) (c.name, c.value)]);
        }
      } catch (_) {}
    }
    return verificationCookieHeader(pairs);
  }

  /// Playlist duration probe for GetAV bound captures:
  /// fetch the playlist (and one master variant) with the
  /// browser identity and sum EXTINF. -1 = unknown (probe
  /// failed / master without durations); unknown never
  /// blocks playback, a proven-short playlist does.
  Future<double> _probePlaylistDuration(String stream, String referer) async {
    final client = HttpClient()..connectionTimeout = const Duration(seconds: 4);
    try {
      var url = stream;
      for (var hop = 0; hop < 2; hop++) {
        final request = await client
            .getUrl(Uri.parse(url))
            .timeout(const Duration(seconds: 4));
        request.headers.set('Referer', referer);
        request.headers.set('User-Agent', humanVerificationUserAgent);
        final cookie = await _sessionCookieHeader([referer, url]);
        if (cookie.isNotEmpty) request.headers.set('Cookie', cookie);
        final response = await request.close().timeout(
          const Duration(seconds: 4),
        );
        if (response.statusCode < 200 || response.statusCode >= 300) {
          await response.listen((_) {}).cancel();
          return -1;
        }
        final buffer = StringBuffer();
        await for (final chunk
            in response
                .transform(utf8.decoder)
                .timeout(const Duration(seconds: 4))) {
          buffer.write(chunk);
          if (buffer.length > 262144) break;
        }
        final body = buffer.toString();
        final seconds = verificationPlaylistDurationSeconds(body);
        if (seconds >= 0) return seconds;
        // Master playlist: follow the first variant (.m3u8 or
        // GetAV .txt shaped).
        final variant = verificationFirstVariantUrl(body, url);
        if (variant.isEmpty) return -1;
        url = variant;
      }
      return -1;
    } catch (_) {
      return -1;
    } finally {
      client.close(force: true);
    }
  }

  /// Strict playlist+segment probe for a bound GetAV detail-API
  /// source (.txt HLS): mpv handling of the .txt playlist shape
  /// is unproven, so the playlist and its first segment must
  /// answer with the browser identity (Referer/UA/session)
  /// before the player opens; failure is formal, never a
  /// preview fallback. Statuses/reason only are logged.
  Future<({bool ok, String reason})> _probeGetavPlaylist(
    String stream,
    String referer,
  ) async {
    var status = 0;
    var segmentStatus = 0;
    var seconds = -1.0;
    var reason = 'network';
    final client = HttpClient()..connectionTimeout = const Duration(seconds: 4);
    try {
      final headers = verificationPlaybackHeaders(
        sourceId: widget.sourceId,
        referer: referer,
        userAgent: humanVerificationUserAgent,
      );
      final cookie = await _sessionCookieHeader([referer, stream]);
      if (cookie.isNotEmpty) headers['Cookie'] = cookie;
      Future<String?> fetchBody(String url, {bool range = false}) async {
        final request = await client
            .getUrl(Uri.parse(url))
            .timeout(const Duration(seconds: 4));
        headers.forEach(request.headers.set);
        if (range) request.headers.set('Range', 'bytes=0-1023');
        final response = await request.close().timeout(
          const Duration(seconds: 4),
        );
        if (range) {
          segmentStatus = response.statusCode;
        } else {
          status = response.statusCode;
        }
        if (response.statusCode < 200 || response.statusCode >= 300) {
          await response.listen((_) {}).cancel();
          return null;
        }
        if (range) {
          await response.listen((_) {}).cancel();
          return '';
        }
        final buffer = StringBuffer();
        await for (final chunk
            in response
                .transform(utf8.decoder)
                .timeout(const Duration(seconds: 4))) {
          buffer.write(chunk);
          if (buffer.length > 262144) break;
        }
        return buffer.toString();
      }

      var url = stream;
      String? body;
      for (var hop = 0; hop < 2; hop++) {
        body = await fetchBody(url);
        if (body == null) {
          reason = 'playlist-http';
          break;
        }
        if (!body.contains('#EXTM3U')) {
          reason = 'not-playlist';
          body = null;
          break;
        }
        final variant = verificationFirstVariantUrl(body, url);
        if (variant.isEmpty) break;
        url = variant;
        body = null;
      }
      if (body != null) {
        seconds = verificationPlaylistDurationSeconds(body);
        if (seconds > 0 && seconds < 600) {
          reason = 'short';
        } else {
          final segment = verificationFirstSegmentUrl(body, url);
          if (segment.isEmpty) {
            reason = 'no-segment';
          } else {
            final segmentBody = await fetchBody(segment, range: true);
            reason = segmentBody == null ? 'segment-http' : 'ok';
          }
        }
      }
    } catch (_) {
      reason = 'network';
    } finally {
      client.close(force: true);
    }
    _logResolve(
      'getav-probe ok=${reason == 'ok'} reason=$reason '
      'status=$status segment=$segmentStatus '
      'seconds=${seconds < 0 ? -1 : seconds.round()} '
      'host=${Uri.tryParse(stream)?.host ?? ''} '
      'ext=${Uri.tryParse(stream)?.path.split('.').lastOrNull ?? ''}',
    );
    return (ok: reason == 'ok', reason: reason);
  }

  /// Probe [stream] with each header variant and return the
  /// first set that proves playlist+segment (or a direct
  /// media body), plus every variant's failure class for
  /// the bound-stream disposition. The probe mirrors what
  /// the embed player and mpv actually do, because each
  /// divergence made it stricter than both (Chen #2985):
  /// Accept: */* on every variant, relative variant/segment
  /// lines resolved against the post-redirect address,
  /// Set-Cookie from the playlist replayed to variant and
  /// segment, a plain segment GET (a Range: bytes=0-0 probe
  /// earns 416/403 from CDNs that serve mpv's GET), HLS
  /// sniffed from the body not the address shape, and up to
  /// three master variants tried. A 429 is waited out
  /// bounded (Retry-After honored, capped by the probe
  /// budget) and retried, never hammered variant after
  /// variant. With a renewal session, a token inside its
  /// last seconds is refreshed before probing instead of
  /// spending the probe on a dying credential, and the
  /// returned stream carries the fresh token.
  /// Statuses/stage/class only are logged.
  Future<
    ({
      Map<String, String>? headers,
      List<String> classes,
      bool proxyRequired,
      String stream,
    })
  >
  _probeJavrateHeaders(
    String stream,
    String referer,
    String userAgent, {
    String cookieHeader = '',
    bool boundStream = false,
    int? variantLimit,
    VerificationJavrateAuthSession? session,
  }) async {
    if (session != null && await session.ensureFresh()) {
      stream = session.authorize(stream);
    }
    final uri = Uri.tryParse(stream);
    if (uri == null || !uri.hasScheme) {
      return (
        headers: null,
        classes: const ['network'],
        proxyRequired: false,
        stream: stream,
      );
    }
    final allVariants = verificationJavrateHeaderVariants(
      referer: referer,
      userAgent: userAgent,
      cookieHeader: cookieHeader,
    );
    // Fresh signed playlist (~30s expiry, Chen #2993): the
    // first three header shapes (reference full-Referer,
    // browser cross-origin, full+Origin) are probed with a
    // short per-request deadline so probing discriminates
    // the CDN's header policy without spending the signed
    // window; probing only one shape left mpv opening with
    // that same unproven shape on inconclusive failure.
    final freshSigned = variantLimit != null;
    // Winning shape from an earlier play on this host pair
    // probes first; the fresh-signed limit still covers the
    // shipped first shapes plus the cached winner when it
    // sits outside them, so no shape is ever dropped.
    final shapeKey = verificationJavrateProbeShapeKey(stream, referer);
    final cachedShape = _javrateProbeShapeCache[shapeKey];
    final order = verificationJavrateProbeVariantOrder(
      allVariants.length,
      cachedShape?.variant,
    );
    final indexes = variantLimit == null
        ? order
        : [
            for (final index in order)
              if (index < variantLimit || index == cachedShape?.variant) index,
          ];
    final variants = [for (final index in indexes) allVariants[index]];
    final requestTimeout = freshSigned
        ? const Duration(seconds: 3)
        : const Duration(seconds: 5);
    final client = HttpClient()..connectionTimeout = requestTimeout;
    // Whole-probe budget across variants; then this line
    // fails (or a bound stream opens unprobed) instead of
    // stalling resolution for a minute.
    final probeWatch = Stopwatch()..start();
    final probeBudget = freshSigned
        ? const Duration(seconds: 12)
        : const Duration(seconds: 15);
    bool probeExpired() => probeWatch.elapsed > probeBudget;
    final classes = <String>[];

    try {
      for (var i = 0; i < variants.length; i++) {
        if (probeExpired()) {
          _logResolve(
            'javrate-chain stage=probe result=budget-exceeded '
            'variant=${indexes[i]} streamHost=${uri.host}',
          );
          if (classes.isEmpty) classes.add('timeout');
          break;
        }
        var stage = 'playlist';
        var status = 0;
        var segmentStatus = 0;
        var kind = 'unknown';
        var errorKind = '';
        // Cookie state for this variant: the harvested
        // session cookie, then whatever the playlist/variant
        // responses set, replayed exactly as the browser
        // and ffmpeg replay it.
        var cookie = variants[i]['Cookie'] ?? '';
        final variantHasCookie = variants[i].containsKey('Cookie');
        // Per-host cookie: this variant's jar entry for the
        // exact host being fetched. The no-cookie variant
        // stays bare (cookie-mismatch discriminator), and
        // one host's Set-Cookie never rides to another.
        Map<String, String> currentHeaders([String? url]) {
          final host = Uri.tryParse(url ?? '')?.host ?? '';
          final hostCookie = !variantHasCookie
              ? ''
              : session != null && host.isNotEmpty
              ? session.cookieFor(host)
              : host.isEmpty || host == uri.host
              ? cookie
              : '';
          return {
            for (final e in variants[i].entries)
              if (e.key != 'Cookie') e.key: e.value,
            if (hostCookie.isNotEmpty) 'Cookie': hostCookie,
          };
        }

        // One GET; returns status, bounded body ('' for a
        // segment, whose body is never pulled), the final
        // post-redirect address and the content type. A 429
        // waits bounded (Retry-After honored, never past
        // the probe budget) and retries the same address
        // up to twice instead of failing the line at once.
        Future<({int status, String body, String finalUrl, String contentType})>
        fetch(String url, {bool segment = false}) async {
          for (var attempt = 0; ; attempt++) {
            final request = await client
                .getUrl(Uri.parse(url))
                .timeout(requestTimeout);
            currentHeaders(url).forEach(request.headers.set);
            final response = await request.close().timeout(requestTimeout);
            final host = Uri.tryParse(url)?.host ?? '';
            session?.absorbSetCookie(
              host,
              response.headers['set-cookie'] ?? const [],
            );
            if (host == uri.host) {
              cookie = verificationMergeCookieHeader(
                cookie,
                response.headers['set-cookie'] ?? const [],
              );
            }
            if (response.statusCode == 429 && attempt < 2) {
              final wait = verificationRateLimitDelay(
                retryAfter: response.headers.value('retry-after'),
                attempt: attempt,
              );
              await response.listen((_) {}).cancel();
              if (probeWatch.elapsed + wait > probeBudget) {
                return (status: 429, body: '', finalUrl: url, contentType: '');
              }
              _logResolve(
                'javrate-chain stage=probe result=rate-limit-wait '
                'attempt=$attempt waitMs=${wait.inMilliseconds} '
                'streamHost=${uri.host}',
              );
              await Future<void>.delayed(wait);
              continue;
            }
            final finalUrl = verificationProbeFinalUrl(
              url,
              response.redirects.map((r) => r.location.toString()),
            );
            final contentType = response.headers.contentType?.mimeType ?? '';
            if (segment) {
              await response.listen((_) {}).cancel();
              return (
                status: response.statusCode,
                body: '',
                finalUrl: finalUrl,
                contentType: contentType,
              );
            }
            // Bounded byte read, latin1-decoded: a playlist is
            // ASCII, and a direct-media or challenge body must
            // not throw the probe into a masked status=0 the
            // way utf8 decoding binary bytes did.
            final bytes = <int>[];
            await for (final chunk in response.timeout(requestTimeout)) {
              bytes.addAll(chunk);
              if (bytes.length > 65536) break;
            }
            return (
              status: response.statusCode,
              body: latin1.decode(bytes, allowInvalid: true),
              finalUrl: finalUrl,
              contentType: contentType,
            );
          }
        }

        var accepted = false;
        var proxyRequired = false;
        var segmentQuery = 'as-is';
        var shortPreview = false;
        var durationSeconds = -1.0;
        try {
          final playlist = await fetch(stream);
          status = playlist.status;
          if (status >= 200 && status < 300) {
            kind = verificationStreamBodyKind(
              playlist.body,
              playlist.contentType,
              playlist.finalUrl,
            );
            if (kind == 'direct') {
              accepted = verificationJavrateProbeAccepts(
                status: status,
                playlist: true,
                segmentStatus: 0,
                isHls: false,
              );
            } else if (kind == 'hls') {
              // Media playlist: its own first segment. Master:
              // up to three variants, each owing a segment.
              final variantUrls = verificationVariantUrls(
                playlist.body,
                playlist.finalUrl,
              );
              // Prove one media playlist's first segment;
              // false keeps trying the next master variant,
              // as mpv selects its own variant rather than
              // dying on the first listed one.
              Future<bool> proveSegment(String body, String url) async {
                // A complete playlist totalling minutes is a
                // preview/ad, not the feature: reject before
                // spending a segment request on it.
                durationSeconds = verificationPlaylistDurationSeconds(body);
                if (verificationJavrateShortPreviewPlaylist(body)) {
                  shortPreview = true;
                  stage = 'duration';
                  return false;
                }
                final segment = verificationFirstSegmentUrl(body, url);
                if (segment.isEmpty) return false;
                stage = 'segment';
                var propagated = verificationPropagatePlaylistQuery(
                  segment,
                  url,
                );
                if (propagated == segment) {
                  // Master-playlist signature: the variant
                  // answered bare, its segments still owe
                  // the master query.
                  propagated = verificationPropagatePlaylistQuery(
                    segment,
                    stream,
                  );
                }
                // Signed-playlist shape: segment lines are
                // bare, the signature is the playlist query
                // (playlist 200 / segment 403 under every
                // header shape). Propagating it proves the
                // segment; mpv cannot, so playback then goes
                // through the local segment proxy. With a
                // renewable session the proxy is used either
                // way, so the propagated form is probed
                // first and the known-403 bare request is
                // skipped; the other form stays the 401/403
                // fallback in both orders.
                final candidates = verificationJavrateProbeCandidates(
                  renewable: session?.renewable ?? false,
                  url: segment,
                  propagated: propagated,
                  propagatedFirst: cachedShape?.propagated ?? false,
                );
                var seg = await fetch(candidates.first, segment: true);
                segmentStatus = seg.status;
                var acceptedCandidate = candidates.first;
                if ((segmentStatus == 401 || segmentStatus == 403) &&
                    candidates.length > 1) {
                  seg = await fetch(candidates[1], segment: true);
                  segmentStatus = seg.status;
                  acceptedCandidate = candidates[1];
                }
                if (segmentStatus >= 200 &&
                    segmentStatus < 300 &&
                    acceptedCandidate == propagated &&
                    propagated != segment) {
                  proxyRequired = true;
                  segmentQuery = 'propagated';
                }
                return verificationJavrateProbeAccepts(
                  status: status,
                  playlist: true,
                  segmentStatus: segmentStatus,
                  isHls: true,
                );
              }

              if (variantUrls.isEmpty) {
                accepted = await proveSegment(playlist.body, playlist.finalUrl);
              } else {
                for (final variantUrl in variantUrls.take(3)) {
                  stage = 'variant';
                  // Same candidate order as segments: with a
                  // renewable session (proxy playback either
                  // way) the propagated variant is probed
                  // first, skipping the known-403 bare one.
                  final candidates = verificationJavrateProbeCandidates(
                    renewable: session?.renewable ?? false,
                    url: variantUrl,
                    propagated: verificationPropagatePlaylistQuery(
                      variantUrl,
                      playlist.finalUrl,
                    ),
                    propagatedFirst: cachedShape?.propagated ?? false,
                  );
                  var variant = await fetch(candidates.first);
                  var acceptedCandidate = candidates.first;
                  if ((variant.status == 401 || variant.status == 403) &&
                      candidates.length > 1) {
                    variant = await fetch(candidates[1]);
                    acceptedCandidate = candidates[1];
                  }
                  if (variant.status >= 200 &&
                      variant.status < 300 &&
                      acceptedCandidate != variantUrl) {
                    proxyRequired = true;
                    segmentQuery = 'propagated';
                  }
                  segmentStatus = variant.status;
                  if (variant.status < 200 || variant.status >= 300) {
                    continue;
                  }
                  if (!variant.body.contains('#EXTM3U')) continue;
                  accepted = await proveSegment(variant.body, variant.finalUrl);
                  if (accepted) break;
                }
              }
            }
          }
        } on TimeoutException {
          // Preserve the statuses already proven; the old
          // catch reset status to 0 and masked which stage
          // actually timed out.
          errorKind = 'timeout';
        } catch (_) {
          errorKind = 'network';
        }
        final failureClass = accepted
            ? 'ok'
            : shortPreview && errorKind.isEmpty
            ? 'short-preview'
            : verificationJavrateProbeClass(
                stage: stage,
                status: status,
                segmentStatus: segmentStatus,
                kind: kind,
                errorKind: errorKind,
              );
        // Header-shape discriminators only (full/origin
        // Referer, Origin present, cookie present) — never
        // a header value, address or identifier.
        final variantReferer = variants[i]['Referer'] ?? '';
        _logResolve(
          'header-probe source=${widget.sourceId} variant=${indexes[i]} '
          'stage=$stage class=$failureClass kind=$kind '
          'status=$status segment=$segmentStatus '
          'bound=$boundStream fresh=$freshSigned '
          'refererShape=${variantReferer.isEmpty
              ? 'none'
              : variantReferer == referer
              ? 'full'
              : 'origin'} '
          'origin=${variants[i].containsKey('Origin')} '
          'cookie=${variants[i].containsKey('Cookie')} '
          'durationSec=${durationSeconds < 0 ? -1 : durationSeconds.round()} '
          'segmentQuery=$segmentQuery '
          'streamHost=${uri.host} '
          'refererHost=${Uri.tryParse(referer)?.host ?? ''} '
          'elapsedMs=${probeWatch.elapsedMilliseconds}',
        );
        if (accepted) {
          // Remember the winning shape for the next title on
          // this host pair (hosts only, memory only).
          _javrateProbeShapeCache[shapeKey] = (
            variant: indexes[i],
            propagated: proxyRequired,
          );
          _logResolve(
            'javrate-chain stage=probe result=accepted '
            'variant=${indexes[i]} cached=${cachedShape != null} '
            'probeMs=${probeWatch.elapsedMilliseconds} '
            'elapsedMs=$_resolveElapsedMs streamHost=${uri.host}',
          );
          return (
            headers: currentHeaders(stream),
            classes: classes,
            proxyRequired: proxyRequired,
            stream: stream,
          );
        }
        classes.add(failureClass);
        if (failureClass == 'rate-limited') break;
      }
    } finally {
      client.close(force: true);
    }
    return (
      headers: null,
      classes: classes,
      proxyRequired: false,
      stream: stream,
    );
  }

  /// Opens the DTV player; false when nothing was opened
  /// (stale resolve, or javrate probe proved no playable
  /// playlist+segment) so the caller can try the next line
  /// or fail formally instead of handing mpv an invalid URL
  /// (Chen #2979: 未能提供有效播放網址).
  Future<bool> _openPlayer(
    VerificationCard card,
    String stream,
    String referer, {
    bool probeHeaders = false,
    // Provenance-bound to this title (v2-player line /
    // activation capture): only such a stream may open
    // when the Dart probe's failure is inconclusive.
    bool boundStream = false,
    int? probeVariantLimit,
  }) async {
    if (!mounted) return false;
    // A superseded resolve never opens the player: its capture
    // belongs to a title the user already left.
    if (_resolveStale) {
      _logResolve(
        'resolve-stale gen=$_resolveGeneration '
        'currentGen=$verificationCurrentResolveGeneration '
        'stage=open-player',
      );
      return false;
    }
    // One player per supjav resolve generation: a repeated
    // guard capture for the same play (the stream report
    // re-posting after a guard reset) must not push a
    // second player or re-enter parsing when it pops.
    if (widget.sourceId == 'supjav') {
      if (_supjavPlayerOpenedGeneration == _resolveGeneration) {
        _logResolve(
          'play-duplicate-suppressed gen=$_resolveGeneration '
          'stage=open-player',
        );
        return true;
      }
      _supjavPlayerOpenedGeneration = _resolveGeneration;
      _resolveFailedCard = null;
    }
    // Resolution succeeded and the stream is handed to the
    // player: if playback still fails after this line, the fault
    // is stream access (referer/UA/CDN), not line collection.
    _logResolve(
      'play-start source=${widget.sourceId} '
      'slug=${Uri.tryParse(card.url)?.pathSegments.where((e) => e.isNotEmpty).lastOrNull ?? ''} '
      'gen=$_resolveGeneration origin=$_capturedStreamOrigin '
      'captureDeltaMs=${_capturedStreamAtMs == 0 ? -1 : _capturedStreamAtMs - _playStartedAtMs} '
      'stage=$_resolveStage embed=$_embedIndex '
      'streamHost=${Uri.tryParse(stream)?.host ?? ''} '
      'referer=${verificationUrlShape(referer)} '
      'elapsedMs=$_resolveElapsedMs',
    );
    // javrate: mpv must present the same identity the
    // WebView player used to obtain the stream (its actual
    // UA, not the registry's Chrome string — WebView2's UA
    // differs), with browser-like cross-origin headers.
    var userAgent = humanVerificationUserAgent;
    var uaSource = 'fallback';
    // javrate identity harvests are independent platform
    // round-trips (WebView UA, stream-host cookie, player-
    // host cookie for the renewal session): launch all
    // three at once instead of serially spending the ~30s
    // signed window on each (worst-case timeouts 2s+3s+3s
    // serially, 3s in parallel). Same values, same bounds,
    // same per-host isolation; other sources keep their
    // exact serial flow below.
    Future<String>? javrateUaFuture;
    Future<String>? javrateCookieFuture;
    Future<String>? javratePlayerCookieFuture;
    final javrateIdentityWatch = Stopwatch()..start();
    if (widget.sourceId == 'javrate') {
      javrateUaFuture = _harvestJavrateUa();
      javrateCookieFuture = _sessionCookieHeader([
        stream,
      ]).timeout(const Duration(seconds: 3), onTimeout: () => '');
      if (probeHeaders &&
          _javrateAuthConfig != null &&
          verificationJavrateSignedExpiresSec(stream) > 0) {
        javratePlayerCookieFuture = _sessionCookieHeader([
          _javrateAuthConfig!.playerUrl,
        ]).timeout(const Duration(seconds: 3), onTimeout: () => '');
      }
    }
    if (widget.sourceId == 'javrate') {
      final ua = await javrateUaFuture!;
      if (ua.isNotEmpty) {
        userAgent = ua;
        uaSource = 'webview';
      }
    } else if (widget.sourceId != 'jable') {
      try {
        // javrate too: a wedged renderer must not spend the
        // ~30s signed window before the probe even starts
        // (the timeout was supjav-only, i.e. none here).
        final raw = await _runJs(
          'navigator.userAgent',
          timeout:
              _supjavJsTimeout ??
              (widget.sourceId == 'javrate'
                  ? const Duration(seconds: 2)
                  : null),
        );
        final ua = '${raw ?? ''}'.replaceAll('"', '').trim();
        if (ua.startsWith('Mozilla/')) {
          userAgent = ua;
          uaSource = 'webview';
        }
      } catch (_) {}
    }
    var headers = verificationPlaybackHeaders(
      sourceId: widget.sourceId,
      referer: referer,
      userAgent: userAgent,
    );
    // supjav stream from a SERVER embed zone: the browser
    // player sends Origin beside Referer and the CDN may
    // policy-check both; detail-page Referer alone earned a
    // 403 (Chen 2026-12-21). Jable unchanged.
    if (widget.sourceId == 'supjav') {
      final refererUri = Uri.tryParse(referer);
      if (refererUri != null &&
          refererUri.host.isNotEmpty &&
          refererUri.host.toLowerCase() !=
              verificationSourceHost(widget.config)) {
        headers = {
          ...headers,
          'Origin': '${refererUri.scheme}://${refererUri.host}',
        };
      }
    }
    // Session identity for the stream plan (never logged):
    // the browser player obtained this stream inside the
    // verified WebView session; mpv must present the same
    // cookie/UA/Referer/Origin or segment CDNs 403.
    var cookieHeader = '';
    if (widget.sourceId != 'jable') {
      // javrate: ONLY the stream host's own cookies. The
      // merged header also carried the player/detail hosts'
      // cookies (cf_clearance and friends) to the stream
      // CDN — a cookie the browser player never sends
      // cross-origin, and exactly the session mismatch a
      // policy-checking CDN answers 403 to. When the stream
      // is same-host as the player this still harvests the
      // session; cross-origin it harvests only what the CDN
      // itself set. Bounded, like supjav: cookie harvest
      // must not spend the signed window.
      if (widget.sourceId == 'javrate') {
        // Already running in parallel with the UA harvest.
        cookieHeader = await javrateCookieFuture!;
      } else {
        final cookieFuture = _sessionCookieHeader([
          referer,
          widget.config.url,
          stream,
        ]);
        cookieHeader = widget.sourceId == 'supjav'
            ? await cookieFuture.timeout(
                const Duration(seconds: 3),
                onTimeout: () => '',
              )
            : await cookieFuture;
      }
      if (cookieHeader.isNotEmpty) {
        headers = {...headers, 'Cookie': cookieHeader};
      }
      if (widget.sourceId == 'javrate') {
        _logResolve(
          'javrate-chain stage=session '
          'cookie=${cookieHeader.isEmpty ? 'absent' : 'present'} '
          'uaSource=$uaSource bound=$boundStream '
          'identityMs=${javrateIdentityWatch.elapsedMilliseconds} '
          'streamHost=${Uri.tryParse(stream)?.host ?? ''} '
          'refererHost=${Uri.tryParse(referer)?.host ?? ''}',
        );
      }
    }
    var playUrl = stream;
    _JavrateHlsProxy? segmentProxy;
    // Isolated authorization session for a signed javrate
    // stream whose player config was captured: its own
    // per-host cookie jar (stream host + player host,
    // harvested separately, never merged with the catalog
    // session) and token renewal for the proxy/probe.
    VerificationJavrateAuthSession? authSession;
    if (probeHeaders &&
        widget.sourceId == 'javrate' &&
        _javrateAuthConfig != null &&
        verificationJavrateSignedExpiresSec(stream) > 0) {
      final config = _javrateAuthConfig!;
      // Already running in parallel with the UA/cookie
      // harvests above; the fallback keeps the exact
      // previous fetch if it was not launched.
      final playerCookie =
          await (javratePlayerCookieFuture ??
              _sessionCookieHeader([
                config.playerUrl,
              ]).timeout(const Duration(seconds: 3), onTimeout: () => ''));
      authSession = VerificationJavrateAuthSession(
        config: config,
        headers: verificationJavrateHeaderVariants(
          referer: referer,
          userAgent: userAgent,
          cookieHeader: cookieHeader,
        ).first,
        signedUrl: stream,
        cookiesByHost: {
          Uri.tryParse(stream)?.host ?? '': cookieHeader,
          Uri.tryParse(config.playerUrl)?.host ?? '': playerCookie,
        },
      );
      _logResolve(
        'javrate-chain stage=auth-session result=created '
        'renewable=${authSession.renewable} '
        'remainingSec=${authSession.remainingSec} '
        'elapsedMs=$_resolveElapsedMs '
        'streamHost=${Uri.tryParse(stream)?.host ?? ''}',
      );
    }
    if (probeHeaders && widget.sourceId == 'javrate') {
      _logResolve(
        'javrate-chain stage=probe result=start '
        'elapsedMs=$_resolveElapsedMs '
        'streamHost=${Uri.tryParse(stream)?.host ?? ''}',
      );
      final probed = await _probeJavrateHeaders(
        stream,
        referer,
        userAgent,
        cookieHeader: cookieHeader,
        boundStream: boundStream,
        variantLimit: probeVariantLimit,
        session: authSession,
      );
      // A pre-probe renewal replaced the dying token.
      stream = probed.stream;
      playUrl = stream;
      if (probed.headers == null) {
        final disposition = verificationJavrateProbeDisposition(
          bound: boundStream,
          classes: probed.classes,
        );
        if (disposition != 'open-bound-unprobed') {
          _logResolve(
            'javrate-chain stage=probe result=failed '
            'bound=$boundStream classes=${probed.classes.join(',')} '
            'uaSource=$uaSource '
            'streamHost=${Uri.tryParse(stream)?.host ?? ''} '
            'refererHost=${Uri.tryParse(referer)?.host ?? ''}',
          );
          return false;
        }
        // Bound stream, inconclusive Dart-probe failure
        // (forbidden / not-hls / timeout / network / 5xx):
        // the probe's stack is stricter than mpv's, so mpv
        // judges with the reference header set instead
        // of the gate guaranteeing failure (Chen #2985).
        _logResolve(
          'javrate-chain stage=probe result=bound-unprobed-open '
          'classes=${probed.classes.join(',')} uaSource=$uaSource '
          'streamHost=${Uri.tryParse(stream)?.host ?? ''} '
          'refererHost=${Uri.tryParse(referer)?.host ?? ''}',
        );
        headers = verificationJavrateHeaderVariants(
          referer: referer,
          userAgent: userAgent,
          cookieHeader: cookieHeader,
        ).first;
      } else {
        headers = probed.headers!;
        if (probed.proxyRequired ||
            (authSession != null && authSession.renewable)) {
          // Segment only answered with the playlist query
          // propagated, or the signed token dies in about
          // a minute: either way mpv opening the playlist
          // directly strands mid-title, so playback goes
          // through the loopback segment proxy with the
          // probed header set and the renewal session
          // refreshing the token in place.
          segmentProxy = _JavrateHlsProxy(headers, session: authSession);
          final proxyUrl = await segmentProxy.start(stream);
          _logResolve(
            'javrate-chain stage=segment-proxy '
            'result=${proxyUrl == null ? 'failed' : 'started'} '
            'elapsedMs=$_resolveElapsedMs '
            'streamHost=${Uri.tryParse(stream)?.host ?? ''}',
          );
          if (proxyUrl == null) return false;
          playUrl = proxyUrl;
          headers = const {};
        }
      }
    }
    if (!mounted || _resolveStale) {
      await segmentProxy?.close();
      return false;
    }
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
          initialPosition: widget.initialPlayPosition,
          repository: widget.repository,
          store: widget.store,
          preparedPlan: PlaybackPlan(url: playUrl, headers: headers),
          allowOnlineFallback: false,
        ),
      ),
    );
    await segmentProxy?.close();
    if (!mounted) return true;
    if (widget.popAfterPlay) {
      // Detail-page play mode: back means back to the detail page,
      // never the site homepage left in the WebView. True tells
      // the player's verification route playback happened (a
      // plain back-out pops with no result).
      Navigator.of(context).pop(true);
      return true;
    }
    // Embedded catalog: the grid (cards retained in state) is what
    // the user returns to. Park the hidden WebView on about:blank so
    // embed-page ad scripts cannot keep running under the grid; the
    // session cookies persist for the next selection.
    setState(() => _status = '');
    await _loadUrl('about:blank');
    return true;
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
                if (_busy || (!_verified && !_catalogEntryFailed)) ...[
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
                // Never trap the user in the bounded wait with no
                // action (Chen 2026-12-21: page loaded,
                // 讀不到作品，無法跳過）: reload is always offered
                // while entry is pending, not only after failure.
                if (!_verified && !_catalogEntryFailed && _pageLoaded)
                  TextButton(
                    key: const ValueKey('verification-entry-reload'),
                    onPressed: () {
                      setState(() {
                        _catalogEmptyPolls = 0;
                        _detailEmptyPolls = 0;
                        _detailHijackReloads = 0;
                        _status = widget.initialDetailDrama != null
                            ? '重新載入詳情…'
                            : '重新載入目錄…';
                      });
                      unawaited(_loadUrl(_initialLoadUrl));
                    },
                    child: const Text('重新載入'),
                  ),
                if (_catalogEntryFailed)
                  TextButton(
                    key: const ValueKey('verification-entry-retry'),
                    onPressed: () {
                      setState(() {
                        _catalogEntryFailed = false;
                        _catalogEmptyPolls = 0;
                        _detailEmptyPolls = 0;
                        _detailHijackReloads = 0;
                        _resetMirrorRotation();
                        _status = widget.initialDetailDrama != null
                            ? '重新載入詳情…'
                            : '重新載入目錄…';
                      });
                      unawaited(_loadUrl(_initialLoadUrl));
                    },
                    child: const Text('重試'),
                  ),
                // Formal resolve failure (supjav bounded
                // parse): retry is an explicit user action
                // that starts one fresh bounded attempt;
                // nothing re-parses on its own.
                if (_resolveFailedCard != null && !_busy)
                  TextButton(
                    key: const ValueKey('verification-resolve-retry'),
                    onPressed: () {
                      final card = _resolveFailedCard!;
                      setState(() => _resolveFailedCard = null);
                      unawaited(_play(card));
                    },
                    child: const Text('重試解析'),
                  ),
              ],
            ),
          ),
        if (_verified &&
            widget.initialPlayUrl == null &&
            widget.initialDetailDrama == null)
          CatalogFilters(
            key: ValueKey('verification-filters-${widget.sourceId}'),
            categories: [
              for (final category in _categories)
                CatalogCategory(category.name, category.name),
            ],
            category: _selectedCategory,
            onCategory: (name) {
              final category = verificationResolveCategory(_categories, name);
              // A chip tap is a newer intent than a panel pick
              // still waiting on the xo harvest, and clears
              // the panel pick: the chip listing is on screen.
              _xoTapGeneration++;
              _xoPanelPick = null;
              setState(() {
                _selectedCategory = category.name;
                if (widget.sourceId == 'ppnix') {
                  // Chip loads the unfiltered listing; the panel
                  // selection must not claim otherwise.
                  if (category.name == '電影') {
                    _ppnixSelection['movie'] = const PpnixFilterSelection();
                  } else if (category.name == '電視劇') {
                    _ppnixSelection['tv'] = const PpnixFilterSelection();
                  } else {
                    _ppnixSelection['movie'] = const PpnixFilterSelection();
                    _ppnixSelection['tv'] = const PpnixFilterSelection();
                  }
                }
              });
              unawaited(
                _navigateAndExtract(category.url, '載入${category.name}…'),
              );
            },
            onRetry: () {
              unawaited(_navigateAndExtract(_selectedListingUrl(), '重新載入目錄…'));
            },
            trailing:
                widget.sourceId == 'ppnix' ||
                    widget.sourceId == 'gimyai' ||
                    // xo: always reachable — the panel opens on
                    // the seed skeleton / last harvest and fills
                    // in, instead of the button appearing only
                    // after a harvest the user cannot trigger.
                    widget.sourceId == 'xo' ||
                    ((widget.sourceId == 'huaduys' ||
                            widget.sourceId == 'getav' ||
                            widget.sourceId == '5lxtv' ||
                            widget.sourceId == 'javrate' ||
                            widget.sourceId == 'supjav') &&
                        _filterGroups.isNotEmpty)
                // Same entry as every other source (Chen iOS
                // 2026-12-23): a small sort icon at the end of
                // the chip row; tapping it expands the
                // 排序與篩選 panel. No wide labelled button.
                ? IconButton(
                    key: ValueKey('${widget.sourceId}-sort-filter'),
                    tooltip: '排序與篩選',
                    onPressed: _showFilters,
                    icon: const Icon(Icons.sort_rounded),
                  )
                : null,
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
                                        _resetMirrorRotation();
                                        _status = '正在重新載入驗證頁…';
                                      });
                                      unawaited(_loadUrl(_initialLoadUrl));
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
                    // Detail mode: the site page stays covered
                    // while parsing; only a real challenge
                    // (_showWebView) uncovers it for the user.
                    if (widget.initialDetailDrama != null &&
                        !_showWebView &&
                        _pageLoaded)
                      Positioned.fill(
                        child: ColoredBox(
                          color: Theme.of(context).scaffoldBackgroundColor,
                          child: Center(
                            child: Column(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                if (!_catalogEntryFailed) ...[
                                  const CircularProgressIndicator(),
                                  const SizedBox(height: 16),
                                ],
                                Text(_catalogEntryFailed ? _status : '正在載入詳情…'),
                              ],
                            ),
                          ),
                        ),
                      ),
                    if (_verified &&
                        !_showWebView &&
                        widget.initialDetailDrama == null)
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
                                            ? Row(
                                                mainAxisSize: MainAxisSize.min,
                                                children: [
                                                  const SizedBox(
                                                    width: 18,
                                                    height: 18,
                                                    child:
                                                        CircularProgressIndicator(
                                                          strokeWidth: 2,
                                                        ),
                                                  ),
                                                  const SizedBox(width: 10),
                                                  Text(
                                                    _loadMoreInfo.isNotEmpty
                                                        ? _loadMoreInfo
                                                        : '載入更多…',
                                                  ),
                                                ],
                                              )
                                            : _busy
                                            ? const Row(
                                                mainAxisSize: MainAxisSize.min,
                                                children: [
                                                  SizedBox(
                                                    width: 18,
                                                    height: 18,
                                                    child:
                                                        CircularProgressIndicator(
                                                          strokeWidth: 2,
                                                        ),
                                                  ),
                                                  SizedBox(width: 10),
                                                  Text('載入中…'),
                                                ],
                                              )
                                            : _hasMore
                                            ? Column(
                                                mainAxisSize: MainAxisSize.min,
                                                children: [
                                                  if (_loadMoreInfo
                                                      .isNotEmpty) ...[
                                                    Text(
                                                      _loadMoreInfo,
                                                      style: TextStyle(
                                                        color: Theme.of(context)
                                                            .colorScheme
                                                            .onSurfaceVariant,
                                                        fontSize: 12,
                                                      ),
                                                    ),
                                                    const SizedBox(height: 8),
                                                  ],
                                                  if (_loadMoreError
                                                      .isNotEmpty) ...[
                                                    Text(
                                                      _loadMoreError,
                                                      style: TextStyle(
                                                        color: Theme.of(
                                                          context,
                                                        ).colorScheme.error,
                                                        fontSize: 12,
                                                      ),
                                                    ),
                                                    const SizedBox(height: 8),
                                                  ],
                                                  OutlinedButton.icon(
                                                    onPressed: () =>
                                                        unawaited(_loadMore()),
                                                    icon: const Icon(
                                                      Icons.expand_more_rounded,
                                                    ),
                                                    label: const Text('載入更多'),
                                                  ),
                                                ],
                                              )
                                            : Text(
                                                _loadMoreInfo.isNotEmpty
                                                    ? '已經看到這裡的全部劇集（$_loadMoreInfo）'
                                                    : '已經看到這裡的全部劇集',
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
