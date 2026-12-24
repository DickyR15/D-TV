import 'dart:convert';

import 'package:flutter_secure_storage/flutter_secure_storage.dart';

/// Human-verification source registry.
///
/// Chen device evidence (2026-12-20): the user
/// passes Cloudflare inside the WebView, but the Go client reusing the
/// cf_clearance cookie across a different TLS fingerprint is still
/// blocked, so catalog/search/detail/stream extraction must run inside
/// the WebView itself (human_verification_browse.dart). Nothing here
/// bypasses the challenge — the user completes it personally, and the
/// catalog loads automatically right after (Chen's design: selecting
/// the source starts verification directly, selecting 全部站源 prompts
/// for unverified sources, no settings entry, no extra button).
///
/// supjav re-added 2026-12-24 at Chen's explicit direction
/// (superseding the 2026-12-23 deletion): the module-store
/// evidence (SupJAV 限制級模組 1.0.259, supjav-cookie) confirms
/// the same cookie-verification-then-parse shape — the user
/// completes browser verification first, then catalog/detail/
/// SERVER playback parse inside that verified session. The
/// cookie never leaves the WebView; nothing bypasses the wall.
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
    this.catalogInWebView = true,
    this.mirrorUrls = const [],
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

  /// False would keep a native 瀏覽 catalog and route only
  /// detail/playback into the WebView; no source uses that
  /// shape any more. gimyai was the last one (native catalog,
  /// walled play/detail), until its catalog itself answered
  /// HTTP 403 「片源要求瀏覽器驗證，請在 56 秒後重試」 on Chen's
  /// device (2026-12-23 screenshot) — a dead end with no way
  /// to verify. True (default, every source now): selecting
  /// the source verifies in place in the app WebView and the
  /// catalog auto-loads in 瀏覽 right after, 全部站源 prompts
  /// for it while unverified, and no settings entry exists.
  final bool catalogInWebView;

  /// Alternate seed addresses on mirror hosts of the same site
  /// (huaduys .org subdomains sit on different CDN edges; Chen
  /// #2985: www answered ERR_SSL_PROTOCOL_ERROR on his device
  /// while sibling mirrors serve the same catalog). Entry tries
  /// [url] first, then each mirror in order on a main-frame
  /// load/TLS failure or a bounded ad-hijack reload loop; the
  /// rotation is finite and then fails formally. Certificate
  /// errors are never ignored and TLS is never downgraded —
  /// a mirror that cannot do valid HTTPS is simply skipped.
  final List<String> mirrorUrls;

  /// Every seed address in try order: primary, then mirrors.
  List<String> get seedUrls => [url, ...mirrorUrls];

  bool hostAllowed(String host) {
    final value = host.trim().toLowerCase();
    return hosts.any((h) => value == h || value.endsWith('.$h')) ||
        value == 'challenges.cloudflare.com';
  }

  String searchUrl(String query) {
    if (searchUrlTemplate.isNotEmpty) {
      // A keyword riding in the path (gimyai /find/-{q}-…)
      // must be component-encoded: query encoding turns a
      // space into '+', which a path segment reads literally,
      // and a hyphen in the keyword would shift gimyai's dash
      // fields, so it rides percent-encoded too. Query-string
      // templates keep query encoding exactly as verified.
      final inPath = !searchUrlTemplate.contains('?');
      var encoded = inPath
          ? Uri.encodeComponent(query.trim())
          : Uri.encodeQueryComponent(query.trim());
      if (searchUrlTemplate.contains('/find/-{q}') ||
          searchUrlTemplate.contains('/search/{q}--')) {
        // Dash-field search listings (gimyai /find/-{q}-…,
        // ppnix /tw/search/{q}--.html): a hyphen inside the
        // keyword would shift the page/sort fields after it.
        encoded = encoded.replaceAll('-', '%2D');
      }
      return searchUrlTemplate.replaceAll('{q}', encoded);
    }
    return Uri.parse(url)
        .replace(queryParameters: {'s': query.trim()})
        .toString();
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
      slug = slug.replaceFirst(RegExp(r'^(zh|en|ja)/'), '');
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
    // Generic verification sources save the card's full site path
    // as the id; rebuilding it verbatim on the source host is the
    // only shape known to be right, so the template below serves
    // bare slugs only.
    if (sourceId != 'jable' && sourceId != 'supjav' && slug.contains('/')) {
      return Uri.parse(url).resolve('/$slug').toString();
    }
    if (detailUrlTemplate.isNotEmpty) {
      return detailUrlTemplate.replaceAll('{id}', slug);
    }
    return Uri.parse(url).resolve(slug).toString();
  }
}

const humanVerificationConfigs = <String, HumanVerificationConfig>{
  // ppnix (Chen 2026-12-20 #2960): native catalog hit the site's
  // verification/access restriction, so it joins the WebView-internal
  // path like Jable — selecting ppnix verifies directly,
  // 全部站源 prompts, catalog returns to 瀏覽 in DTV poster format.
  // Categories mirror the site menu （電影/電視劇）; extraction inside
  // the verified WebView replaces seed URLs with the site's own.
  'ppnix': HumanVerificationConfig(
    sourceId: 'ppnix',
    name: 'ppnix',
    url: 'https://www.ppnix.com/tw/',
    hosts: ['ppnix.com'],
    categories: [
      HumanVerificationCategory('全部', 'https://www.ppnix.com/tw/'),
      HumanVerificationCategory(
        '電影',
        'https://www.ppnix.com/tw/movie/---0-.html',
      ),
      HumanVerificationCategory(
        '電視劇',
        'https://www.ppnix.com/tw/tv/---0-.html',
      ),
    ],
    // Site search route /tw/search/{keyword}--.html
    // ({keyword}-{page}-{sort} dash fields, page empty on
    // page 1; public parser references agree on the /cn/
    // spelling of the same shape). The guessed ?q= shape
    // never searched (Chen 2026-12-23: 搜尋不到作品).
    searchUrlTemplate: 'https://www.ppnix.com/tw/search/{q}--.html',
    detailUrlTemplate: 'https://www.ppnix.com/tw/{id}.html',
  ),
  // gimyai劇迷 (Chen 2026-12-21 log, #2986, 2026-12-23
  // screenshot): playback and intermittently the detail page
  // got HTTP 403 「片源要求瀏覽器驗證」 first; now the catalog
  // itself does too, and reusing a WebView cookie in the
  // native client cannot pass (TLS fingerprint binding). So
  // the catalog joins detail/playback inside the app WebView
  // session like ppnix: selecting gimyai劇迷 verifies in
  // place on 瀏覽 and the catalog auto-loads right after
  // (never a 請在 N 秒後重試 dead end), 全部站源 prompts while
  // unverified, Play still resolves at the episode's own
  // /play/{id}-{line}-{episode}.html address and a walled
  // detail still parses there (verificationGimyaiWebDetail).
  // Chips are 全部 (the landing listing the verification page
  // opens on) plus the site navigation
  // 電視劇/短劇/電影/動漫/綜藝/漫劇 (explore type ids
  // 2/34/1/4/29/38); 類型/地區/年份/排序 live in the WebView
  // catalog's 排序與篩選 panel (verificationGimyaiFilterGroups).
  // No settings entry.
  'gimyai': HumanVerificationConfig(
    sourceId: 'gimyai',
    name: 'gimyai劇迷',
    url: 'https://gimyai.tw/',
    hosts: ['gimyai.tw'],
    categories: [
      HumanVerificationCategory('全部', 'https://gimyai.tw/'),
      HumanVerificationCategory(
        '電視劇',
        'https://gimyai.tw/explore/2-----------.html',
      ),
      HumanVerificationCategory(
        '短劇',
        'https://gimyai.tw/explore/34-----------.html',
      ),
      HumanVerificationCategory(
        '電影',
        'https://gimyai.tw/explore/1-----------.html',
      ),
      HumanVerificationCategory(
        '動漫',
        'https://gimyai.tw/explore/4-----------.html',
      ),
      HumanVerificationCategory(
        '綜藝',
        'https://gimyai.tw/explore/29-----------.html',
      ),
      HumanVerificationCategory(
        '漫劇',
        'https://gimyai.tw/explore/38-----------.html',
      ),
    ],
    // The site's own search form submits
    // /find/-------------.html?wd={keyword} (14 empty dash
    // fields; public parser references agree). The actor-link
    // spelling /find/-{keyword}------------.html also serves
    // results, but submitting the form shape is what the
    // site's search box does, and verificationListingKey
    // unifies both spellings so a canonical redirect either
    // way still matches the target (Chen 2026-12-23:
    // 搜尋不到作品 with the field spelling alone).
    searchUrlTemplate: 'https://gimyai.tw/find/-------------.html?wd={q}',
    detailUrlTemplate: 'https://gimyai.tw/detail/{id}.html',
  ),
  // 黃果影片 (Chen 2026-12-24 screenshot): the native detail
  // answered 「huangguo.video HTTP 403：片源要求瀏覽器驗證，
  // 目前的要求無法通過，請在 50 秒後重試」 with no way to
  // verify. It joins the WebView-internal path like gimyai:
  // selecting 黃果影片 verifies in place on 瀏覽 and the
  // catalog auto-loads right after, 全部站源 prompts for it
  // while unverified (only when this advanced source is
  // enabled — verificationPromptEligible), a catalog/detail
  // 403 opens verification instead of the retry-seconds dead
  // end, and detail/playback parse inside the verified
  // session. Chips keep the existing 黃果影片 spec: 全部
  // (the /videos listing) plus the site's own
  // /videos?category=<id> categories harvested in the
  // WebView; the harvested sort/order/tag links live in
  // 排序與篩選 (verificationHuangguoFilterGroups), never as
  // chips. Works are /series/<code> and /video/<code> (the
  // native provider's identity, kept verbatim as sourceId).
  // The search shape is untested — the site is 403-walled
  // from the build network and the native provider only
  // ever local-searched — so /videos?q= follows the site's
  // query-listing shape (category/page/sort all ride
  // /videos) and stays device-pending. No settings entry.
  'huangguo-video': HumanVerificationConfig(
    sourceId: 'huangguo-video',
    name: '黃果影片',
    url: 'https://huangguo.video/videos',
    hosts: ['huangguo.video'],
    categories: [
      HumanVerificationCategory('全部', 'https://huangguo.video/videos'),
    ],
    searchUrlTemplate: 'https://huangguo.video/videos?q={q}',
    // Bare codes are series works (native default); saved
    // series/<code> and video/<code> ids rebuild verbatim
    // through detailUrl's path rule.
    detailUrlTemplate: 'https://huangguo.video/series/{id}',
  ),
  'supjav': HumanVerificationConfig(
    sourceId: 'supjav',
    name: 'supjav',
    url: supjavVerificationUrl,
    // Known embed-zone hosts (Chen 2026-12-20: playrandom.click
    // embed returned HTTP 403). Navigation outside this list is
    // treated as an ad hijack and blocked, except an embed host
    // dynamically authorized for one play from that title's
    // SERVER AJAX answer or SERVER button data-* (the embed
    // zone rotates) — see VerificationEmbedAuthorization in
    // human_verification_browse.dart. The former supjav.blog
    // mirror is deliberately NOT allowlisted: its detail page
    // is mostly external blogroll links, which flooded
    // resolution with junk candidates (Chen 2026-12-20 log),
    // and catalog/detail live on supjav.com itself.
    hosts: ['supjav.com', 'supremejav.com', 'playrandom.click'],
    // Chips mirror the website's own menu, in the site's names
    // and order — 最新更新 (the /zh/ landing listing) then
    // 熱門/有碼/無碼/素人/中文字幕/英文字幕/破壞版 under
    // /zh/category/<slug> （熱門 is /zh/popular; its Day/Week/
    // Month windows are 排序與篩選 sort options, never chips).
    // The extracted site list replaces this seed once the
    // catalog loads; language-switch and external blogroll
    // links are never categories, and a stored 全部/最新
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
  // 2026-12-20 batch (Chen). Category names below are seeds only:
  // their URL shapes are unconfirmed from the build network, so
  // every seed points at the landing listing and the site's own
  // navigation links extracted inside the verified WebView
  // (verificationSiteCategories) replace names/order/URLs on first
  // catalog load. Search/detail templates are reasonable shapes,
  // likewise untested; saved card paths rebuild verbatim (see
  // detailUrl). Hosts allow only the site's own domain.
  'getav': HumanVerificationConfig(
    sourceId: 'getav',
    name: 'GetAV',
    url: 'https://getav.net/zh-TW',
    hosts: ['getav.net'],
    // Chen 2026-12-21 screenshot: only 有碼/無碼/AI去碼/字幕/4K,
    // in that order （熱門 deleted). Index entries 演員/題材/片商/
    // 系列/番號/導演/資料庫 are NOT categories. Seed URLs point at
    // the landing listing; the extracted nav links replace them
    // (allowlist-filtered in verificationSiteCategories).
    // Seed addresses are the site's own listing shapes
    // (Chen log 2026-12-21 next-page links /zh-TW/censored and
    // /zh-TW/uncensored; AI去碼 is the censored listing with
    // source=uc, verified live 2026-12-21 — seeding it at the
    // landing page loaded the 有碼 catalog under the AI去碼
    // chip whenever extraction missed). 字幕/4K seeds follow
    // the reference implementations' /subtitle and /4k listing
    // slugs (getav.co/zh, 2026-12-19 measured; getav.net is
    // CF-walled from the build network so the zh-TW form is
    // device-pending) instead of the landing page, which
    // loaded the landing catalog under both chips; extracted
    // nav links still replace them when harvest sees them.
    categories: [
      HumanVerificationCategory('有碼', 'https://getav.net/zh-TW/censored'),
      HumanVerificationCategory('無碼', 'https://getav.net/zh-TW/uncensored'),
      HumanVerificationCategory(
        'AI去碼',
        'https://getav.net/zh-TW/censored?source=uc&sort=latest&page=1',
      ),
      HumanVerificationCategory('字幕', 'https://getav.net/zh-TW/subtitle'),
      HumanVerificationCategory('4K', 'https://getav.net/zh-TW/4k'),
    ],
    // Untested shapes; detail /zh-TW/videos/{番號} per Chen.
    searchUrlTemplate: 'https://getav.net/zh-TW/search?q={q}',
    detailUrlTemplate: 'https://getav.net/zh-TW/videos/{id}',
  ),
  '5lxtv': HumanVerificationConfig(
    sourceId: '5lxtv',
    name: '5lxtv',
    url: 'https://5lxtv.com/',
    hosts: ['5lxtv.com'],
    // Chen 2026-12-21: exactly the 18 /channels categories;
    // 最新/短劇 chips deleted （短劇's /ai-drama listing is
    // 成人短劇）. Order per Chen 2026-12-23: 無碼中文/無碼破解
    // right after 無碼a片 (before 有碼A片), 歐美AV last, the
    // rest unchanged. Names/URLs are unchanged, so a stored
    // selection still resolves to the same listing. Slugs
    // verified live from /channels links 2026-12-21. 女優/標籤/
    // 排行/加入桌面/收藏/首頁 are nav, never chips.
    categories: [
      HumanVerificationCategory('無碼a片', 'https://5lxtv.com/uncensored'),
      HumanVerificationCategory('無碼中文', 'https://5lxtv.com/uncensored-chinese'),
      HumanVerificationCategory('無碼破解', 'https://5lxtv.com/decensored'),
      HumanVerificationCategory('有碼A片', 'https://5lxtv.com/censored'),
      HumanVerificationCategory('偷拍盜攝', 'https://5lxtv.com/selfie'),
      HumanVerificationCategory('中文字幕', 'https://5lxtv.com/chinese'),
      HumanVerificationCategory('素人影片', 'https://5lxtv.com/amateur'),
      HumanVerificationCategory('國產AV', 'https://5lxtv.com/exclusive'),
      HumanVerificationCategory('H動漫畫', 'https://5lxtv.com/anime'),
      HumanVerificationCategory('onlyfans訂閱影音', 'https://5lxtv.com/of'),
      HumanVerificationCategory('網紅UP主', 'https://5lxtv.com/upzhu'),
      HumanVerificationCategory('黑料吃瓜', 'https://5lxtv.com/scandal'),
      HumanVerificationCategory('FC2外流', 'https://5lxtv.com/fc2'),
      HumanVerificationCategory('綠帽NTR', 'https://5lxtv.com/cuckold'),
      HumanVerificationCategory('二次元寫真', 'https://5lxtv.com/cos'),
      HumanVerificationCategory('美女脫衣', 'https://5lxtv.com/ai'),
      HumanVerificationCategory('成人短劇', 'https://5lxtv.com/ai-drama'),
      HumanVerificationCategory('歐美AV', 'https://5lxtv.com/western'),
    ],
    searchUrlTemplate: 'https://5lxtv.com/search?q={q}',
    detailUrlTemplate: 'https://5lxtv.com/videos/{id}',
  ),
  'javrate': HumanVerificationConfig(
    sourceId: 'javrate',
    name: 'javrate',
    url: 'https://www.javrate.com/',
    hosts: ['javrate.com'],
    // Chen 2026-12-20 screenshot nav order: 最新更新/無碼A片/
    // 日本A片/國產AV/中文字幕/無碼破解 — only these six chip.
    // AV女優/A片廠商/分類找片/最多人看/官方電報群/成人直播 and
    // the 標籤找A片 hashtags are not categories. Seed URLs point
    // at the landing listing; extracted nav links replace them
    // (allowlist-filtered in verificationSiteCategories).
    categories: [
      HumanVerificationCategory('最新更新', 'https://www.javrate.com/'),
      HumanVerificationCategory('無碼A片', 'https://www.javrate.com/'),
      HumanVerificationCategory('日本A片', 'https://www.javrate.com/'),
      HumanVerificationCategory('國產AV', 'https://www.javrate.com/'),
      HumanVerificationCategory('中文字幕', 'https://www.javrate.com/'),
      HumanVerificationCategory('無碼破解', 'https://www.javrate.com/'),
    ],
    searchUrlTemplate: 'https://www.javrate.com/search?q={q}',
    // Verified live 2026-12-21: works are
    // /movie/detail/<uuid>.html (listings /menu/<slug>,
    // /movie/demosaic); the old /video/{id} guess never existed.
    detailUrlTemplate: 'https://www.javrate.com/movie/detail/{id}.html',
  ),
  'huaduys': HumanVerificationConfig(
    sourceId: 'huaduys',
    name: 'huaduys',
    // feifeicms/stui site whose live domain family is .org
    // (2026-12-22 probe: www/rb/hd .huaduys.org answer 200 with
    // the stui catalog; the .vip mirror answers 403 from the
    // build network). The .org subdomains resolve through a CDN
    // onto different edges (2026-12-22 DoH: www/rb1 ->
    // 192.238.178.169, rb/long/rb3 -> 23.145.136.178,
    // ww/rb2 -> 23.145.136.179; bare huaduys.org has no A
    // record), and Chen #2985 hit ERR_SSL_PROTOCOL_ERROR on
    // www from his device, so the seed is rb (first in the
    // cluntop/tvbox + zzq1234567890/tvbox1 MIT host lists,
    // a different edge than www) and entry rotates through the
    // sibling mirrors on failure. The .vip/.com mirrors stay
    // allowlisted for saved cards.
    url: 'https://rb.huaduys.org/',
    mirrorUrls: [
      'https://www.huaduys.org/',
      'https://long.huaduys.org/',
      'https://ww.huaduys.org/',
      'https://rb1.huaduys.org/',
      'https://rb2.huaduys.org/',
      'https://rb3.huaduys.org/',
    ],
    hosts: ['huaduys.org', 'huaduys.vip', 'huaduys.com'],
    // Chen 2026-12-20 screenshot: only 中文字幕/無字幕/國產/動漫/
    // 歐美， in site order. Category listings verified live
    // 2026-12-22: the /vodtype/<slug>.html page is a section
    // page (latest 40 per subcategory, no pager), so chips
    // load the aggregated /vodshow/<slug>-----------.html
    // catalog (40/page; 動漫 62 pages over its three
    // subcategories); subcategories are the same vodshow
    // shape under their own slugs. Paths are identical on
    // every mirror; only the host rotates.
    categories: [
      HumanVerificationCategory(
        '中文字幕',
        'https://rb.huaduys.org/vodshow/zhongwenzimu-----------.html',
      ),
      HumanVerificationCategory(
        '無字幕',
        'https://rb.huaduys.org/vodshow/wuzimu-----------.html',
      ),
      HumanVerificationCategory(
        '國產',
        'https://rb.huaduys.org/vodshow/guochan-----------.html',
      ),
      HumanVerificationCategory(
        '動漫',
        'https://rb.huaduys.org/vodshow/dongman-----------.html',
      ),
      HumanVerificationCategory(
        '歐美',
        'https://rb.huaduys.org/vodshow/oumei-----------.html',
      ),
    ],
    searchUrlTemplate:
        'https://rb.huaduys.org/vodsearch/-------------.html?wd={q}',
    // Verified detail shape /voddetail<id>.html (no slash);
    // the old index.php/vod/detail/id/{id}.html guess never
    // existed on this site, so saved huaduys works reopened
    // onto a generic page and could not play.
    detailUrlTemplate: 'https://rb.huaduys.org/voddetail{id}.html',
  ),
  'xo': HumanVerificationConfig(
    sourceId: 'xo',
    name: 'xo',
    url: 'https://xojav.tv/',
    hosts: ['xojav.tv'],
    // Seed row before the poster-category index harvest
    // (verificationPosterCategoriesFetchScript, inside the
    // WebView): 最新上傳 only. Chen 2026-12-23: chips are
    // 最新上傳 plus the harvested 按主題 categories; the
    // eight groups （衣著…雜項） are text headings on the
    // site, never chips — their 111 subcategories live in
    // 排序與篩選 (seed panel + harvest slugs).
    categories: [
      HumanVerificationCategory('最新上傳', 'https://xojav.tv/'),
    ],
    searchUrlTemplate: 'https://xojav.tv/search?q={q}',
    detailUrlTemplate: 'https://xojav.tv/video/{id}',
  ),
};

bool sourceNeedsHumanVerification(String sourceId) =>
    humanVerificationConfigs.containsKey(sourceId);

/// True when selecting the source shows the WebView catalog on
/// 瀏覽 (verification in place, then auto-load).
bool sourceCatalogInWebView(String sourceId) =>
    humanVerificationConfigs[sourceId]?.catalogInWebView ?? false;

/// True when the source is verification-walled and the user has not
/// passed verification inside the WebView within the last ~30 minutes
/// (Cloudflare Challenge Passage lifetime). A source never opened
/// has no stored record and is pending; a storage read failure is
/// also pending, never a silent no-prompt for an enabled source
/// (the prompt loop previously died on the first unreadable
/// record). Whether a pending source may prompt at all is the
/// enabled filter's call (verificationPromptEligible).
Future<bool> humanVerificationPending(String sourceId) async {
  // Only WebView-catalog sources prompt from 全部站源.
  if (!sourceCatalogInWebView(sourceId)) return false;
  try {
    final verifiedAt = await HumanVerificationStore.readVerifiedAt(sourceId);
    if (verifiedAt != null &&
        DateTime.now().difference(verifiedAt) <=
            const Duration(minutes: 30)) {
      return false;
    }
    final session = await HumanVerificationStore.read(sourceId);
    return session == null || session.stale;
  } catch (_) {
    return true;
  }
}

/// Sequential verification queue for the 全部站源 reminder
/// (Chen 2026-12-24): one dialog lists every enabled unverified
/// source; starting walks them one by one — each verified
/// catalog auto-advances to the next source, and finishing the
/// last one returns to the 全部站源 catalog. Pure in-memory
/// state (never persisted): a failure simply stays on the
/// current source for retry/skip, and cancelling (button or a
/// manual source switch taking over) ends the walk. Duplicate
/// ids collapse to their first position so a source is never
/// queued twice.
class VerificationQueue {
  VerificationQueue(List<String> sourceIds)
    : _sourceIds = List.unmodifiable({...sourceIds});

  final List<String> _sourceIds;
  int _index = 0;
  bool _active = true;

  /// Sources in walk order.
  List<String> get sourceIds => _sourceIds;

  int get total => _sourceIds.length;

  /// 1-based position of the current source, for the 連續驗證
  /// i/N label; stays at [total] once finished.
  int get position => total == 0 ? 0 : _index.clamp(0, total - 1) + 1;

  bool get isActive => _active && _index < total;

  /// Source currently being verified, or null when the queue is
  /// finished/cancelled (or was empty).
  String? get currentId => isActive ? _sourceIds[_index] : null;

  /// Current source verified: move to the next one and return
  /// its id, or null when that was the last (queue finished).
  String? advance() => _step();

  /// Current source skipped by the user: same step as [advance],
  /// kept distinct so callers log skip vs verified-advance.
  String? skip() => _step();

  String? _step() {
    if (!isActive) return null;
    _index++;
    if (_index >= total) {
      _active = false;
      return null;
    }
    return _sourceIds[_index];
  }

  /// End the walk without visiting the remaining sources.
  void cancel() {
    _active = false;
  }
}

/// Pending sources eligible for the 全部站源 reminder: only
/// sources the user has enabled. A verification source that is
/// not enabled (advanced source never switched on) never
/// prompts and never appears in the reminder (Chen 2026-12-23
/// clarification); enabled-but-unverified sources prompt,
/// verified ones are not pending in the first place.
List<String> verificationPromptEligible(
  List<String> pendingSourceIds,
  Set<String> enabledSourceIds,
) => [
  for (final sourceId in pendingSourceIds)
    if (enabledSourceIds.contains(sourceId)) sourceId,
];

const humanVerificationUserAgent =
    'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 '
    '(KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';

/// Sources Chen reported stuck at the security verification on
/// iOS (2026-12-23: supjav/javrate/xo 安全驗證跳不過去，
/// Windows flow normal). Only these change on iOS; Jable and
/// every other source keep their exact previous WebView
/// identity. supjav re-added 2026-12-24 keeps the native
/// WKWebView identity on iOS — the desktop-Chrome UA mismatch
/// was its iOS verification-loop failure mode.
const verificationIosChallengeSources = {'supjav', 'javrate', 'xo'};

/// User-Agent for the verification WebView; null means the
/// platform default (WKWebView's own iPhone Safari identity).
///
/// On Windows (WebView2/Chromium) and Android (Chromium
/// WebView) the desktop-Chrome string above is coherent with
/// the engine, and that flow is device-verified. On iOS the
/// same string claims Windows Chrome while every other signal
/// (WebKit build, navigator.platform, touch, TLS fingerprint)
/// says iPhone — Cloudflare cross-checks the UA against those
/// signals and its guidance for embedded WebViews is a
/// consistent UA, ideally the default WebView one; the
/// mismatch is exactly what makes an interactive challenge
/// loop instead of completing. So the three reported sources
/// present WKWebView's native identity on iOS, consistently
/// for the whole session (catalog, detail and playback
/// resolve share the one controller, and the stream/session
/// identity is harvested from navigator.userAgent).
String? verificationWebViewUserAgent({
  required String sourceId,
  required bool isIOS,
}) {
  if (isIOS && verificationIosChallengeSources.contains(sourceId)) {
    return null;
  }
  return humanVerificationUserAgent;
}

bool verificationCookieHeaderHasClearance(String cookieHeader) =>
    cookieHeader.split(';').any((part) {
      final pair = part.trim();
      return pair.startsWith('cf_clearance=') && pair.length > 14;
    });

class HumanVerificationSession {
  const HumanVerificationSession({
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

  static HumanVerificationSession? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final cookie = raw['cookieHeader'];
    final agent = raw['userAgent'];
    final at = DateTime.tryParse('${raw['verifiedAt']}');
    if (cookie is! String || agent is! String || at == null) return null;
    if (!verificationCookieHeaderHasClearance(cookie)) return null;
    return HumanVerificationSession(
      cookieHeader: cookie,
      userAgent: agent,
      verifiedAt: at,
    );
  }
}

class HumanVerificationStore {
  static const _storage = FlutterSecureStorage();
  static String _key(String sourceId) =>
      'dtv.$sourceId.verification.session.v1';
  static String _verifiedKey(String sourceId) =>
      'dtv.$sourceId.verification.verifiedAt.v1';

  static Future<HumanVerificationSession?> read(String sourceId) async {
    final raw = await _storage.read(key: _key(sourceId));
    if (raw == null || raw.isEmpty) return null;
    try {
      return HumanVerificationSession.fromJson(jsonDecode(raw));
    } catch (_) {
      return null;
    }
  }

  static Future<void> save(
    HumanVerificationSession session,
    String sourceId,
  ) =>
      _storage.write(key: _key(sourceId), value: jsonEncode(session.toJson()));

  static Future<void> clear(String sourceId) =>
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
