import 'dart:async';
import 'dart:convert';
import 'dart:io' show Platform;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:webview_flutter/webview_flutter.dart';
import 'package:webview_flutter_windows/webview_flutter_windows.dart'
    as win_webview;

import 'app_layout.dart';
import 'core_bridge.dart';
import 'diary_service.dart';
import 'local_store.dart';
import 'models.dart';
import 'player_screen.dart';
import 'supjav_verification.dart';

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
  const VerificationCard(this.title, this.url, this.cover);
  final String title;
  final String url;
  final String cover;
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
    this.debugOnPlay,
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

  /// Test hooks: render a verified catalog without a platform WebView.
  final List<VerificationCard>? debugInitialCards;
  final void Function(VerificationCard card)? debugOnPlay;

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

/// Embed lines worth loading: allowlisted hosts only. Non-allowlisted
/// frames are ad slots, never playback lines.
List<String> verificationAllowedFrames(
  HumanVerificationConfig config,
  List<String> frames,
) {
  return frames
      .where((frame) => verificationNavigationAllowed(config, frame))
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
/// (href/data-src/data-embed/onclick…), not only live iframes: some
/// detail pages lazy-load each server line, so the first iframe poll
/// sees one line while the rest exist only as attributes (Chen
/// 2026-12-20 log: only embed=0 was ever tried). Keep allowlisted
/// hosts, drop the source site's own navigation links (a same-host
/// link counts only when its path looks like a player/embed), drop
/// the detail page itself and direct stream URLs (handled elsewhere).
List<String> verificationEmbedCandidates(
  HumanVerificationConfig config,
  List<String> urls, {
  required String detailUrl,
}) {
  final sourceHost = Uri.parse(config.url).host.toLowerCase();
  final seen = <String>{};
  final out = <String>[];
  for (final raw in urls) {
    final url = raw.replaceAll('&amp;', '&').trim();
    if (!verificationNavigationAllowed(config, url)) continue;
    if (url == detailUrl) continue;
    final uri = Uri.parse(url);
    if (RegExp(r'\.(m3u8|mp4)(\?|$)').hasMatch(uri.path)) continue;
    if (uri.host.toLowerCase() == sourceHost &&
        !RegExp(r'embed|player', caseSensitive: false).hasMatch(uri.path)) {
      continue;
    }
    if (seen.add(url)) out.add(url);
  }
  return out;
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
      if (f.src && f.src !== 'about:blank' && !ok(f.src)) {
        reportBlocked('iframe', f.src);
        f.src = 'about:blank';
      }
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

const _extractCardsJs = r'''
(() => {
  const seen = new Set(), out = [];
  const nav = new Set(['english','中文','日本語','简体中文','繁體中文']);
  document.querySelectorAll('a[href]').forEach(a => {
    const href = a.href;
    if (!href || href.includes('#')) return;
    const img = a.querySelector('img');
    if (!img) return;
    const titleEl = a.querySelector('[class*=title], h5, h6, .detail a, .sbox');
    const title = (img.alt || a.title || (titleEl && titleEl.textContent) ||
      a.textContent || '').trim().replace(/\s+/g, ' ');
    if (!title || title.length < 4 || nav.has(title.toLowerCase()) || seen.has(href)) return;
    let path = '';
    try { path = new URL(href).pathname; } catch (e) { return; }
    const segments = path.split('/').filter(Boolean);
    if (segments.length < 2) return;
    if (segments.some(x => ['category','categories','tag','tags','page','search','author','models','channels','latest-updates','hot'].includes(x))) return;
    let cover = img.currentSrc || img.dataset.src || img.dataset.lazySrc ||
      img.dataset.original || '';
    if (!cover && img.srcset) cover = img.srcset.split(',')[0].trim().split(' ')[0];
    if (!cover || /placeholder|blank|logo|flag/i.test(cover)) cover = img.src || '';
    if (/placeholder|blank|logo|flag/i.test(cover)) cover = '';
    seen.add(href);
    out.push({title, url: href, cover});
  });
  return JSON.stringify({
    challenge: document.title.includes('Just a moment') ||
      !!document.querySelector('#challenge-form, .cf-turnstile'),
    url: location.href,
    title: document.title,
    items: out.slice(0, 80),
  });
})()
''';

const _extractStreamJs = r'''
(() => {
  const html = document.documentElement.outerHTML;
  const frames = [...document.querySelectorAll('iframe[src]')]
    .map(f => f.src).filter(Boolean);
  const streams = [...html.matchAll(/https?:[^"'\\\s]+\.(?:m3u8|mp4)(?:\?[^"'\\\s]*)?/g)]
    .map(m => m[0].replace(/\\\//g, '/'));
  // Server lines that lazy-load: their embed addresses often exist
  // only in attributes until the tab is clicked.
  const candidates = [];
  document.querySelectorAll(
    'a[href], [data-src], [data-embed], [data-url], [data-video], [data-player], [onclick]'
  ).forEach(el => {
    for (const attr of ['href','data-src','data-embed','data-url','data-video','data-player','onclick']) {
      const value = el.getAttribute && el.getAttribute(attr);
      if (!value) continue;
      const found = value.match(/https?:\/\/[^"'\s)]+/g) || [];
      found.forEach(u => candidates.push(u.replace(/\\\//g, '/')));
      if (attr !== 'onclick' && value.startsWith('//')) {
        candidates.push('https:' + value);
      }
    }
  });
  return JSON.stringify({
    challenge: document.title.includes('Just a moment') ||
      !!document.querySelector('#challenge-form, .cf-turnstile'),
    url: location.href,
    title: document.title, frames,
    streams: [...new Set(streams)],
    candidates: [...new Set(candidates)].slice(0, 60),
  });
})()
''';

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
  StreamSubscription<String>? _winUrlSub;
  StreamSubscription<dynamic>? _winMessageSub;
  Timer? _loadTimer;
  Timer? _verifyPoll;
  Offset _pointer = const Offset(0.5, 0.45);
  final _pointerFocus = FocusNode(debugLabel: 'verification-browse-pointer');
  String _status = '正在載入驗證頁…';
  List<VerificationCard> _cards = const [];
  String _selectedCategory = '全部';
  final _search = TextEditingController();

  @override
  void initState() {
    super.initState();
    widget.controller?._search = (query) {
      if (query.trim().isEmpty) return;
      unawaited(_navigateAndExtract(widget.config.searchUrl(query), '搜尋中…'));
    };
    widget.controller?._refresh = () {
      if (_busy) return;
      unawaited(_navigateAndExtract(widget.config.url, '重新載入目錄…'));
    };
    if (widget.debugInitialCards != null) {
      _verified = true;
      _pageLoaded = true;
      _cards = widget.debugInitialCards!;
      _status = '驗證完成，目錄已載入（${_cards.length} 部）';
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
        ..loadRequest(Uri.parse(widget.initialPlayUrl ?? widget.config.url));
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
      await controller.loadUrl(widget.initialPlayUrl ?? widget.config.url);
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
    _search.dispose();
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
        _logResolve(
          'stream-captured stage=$_resolveStage embed=$_embedIndex '
          'host=${Uri.tryParse(url)?.host ?? ''}',
        );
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
        !verificationNavigationAllowed(widget.config, pageUrl)) {
      // Ad hijack during verification/catalog load: abort and return to
      // the source page instead of leaving the ad on screen.
      _hijackCount++;
      await _stopLoading();
      setState(() => _status = '已攔截廣告跳轉，正在重新載入驗證頁…');
      await _loadUrl(widget.config.url);
      return;
    }
    final items = (data['items'] as List? ?? const [])
        .whereType<Map>()
        .map(
          (row) => VerificationCard(
            '${row['title'] ?? ''}',
            '${row['url'] ?? ''}',
            '${row['cover'] ?? ''}',
          ),
        )
        .where((card) => isVerificationCatalogCard(card.title, card.url))
        .toList();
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
      _cards = items;
      _status = '驗證完成，目錄已載入（${items.length} 部）';
    });
  }

  Future<void> _navigateAndExtract(String url, String label) async {
    if (_busy) return;
    setState(() {
      _busy = true;
      _status = label;
    });
    try {
      await _loadUrl(url);
      for (var attempt = 0; attempt < 20; attempt++) {
        await Future<void>.delayed(const Duration(milliseconds: 700));
        final data = await _extract(_extractCardsJs);
        final items = (data?['items'] as List? ?? const [])
            .whereType<Map>()
            .map(
              (row) => VerificationCard(
                '${row['title'] ?? ''}',
                '${row['url'] ?? ''}',
                '${row['cover'] ?? ''}',
              ),
            )
            .where((card) => isVerificationCatalogCard(card.title, card.url))
            .toList();
        if (data?['challenge'] != true && items.isNotEmpty) {
          unawaited(SupjavVerificationStore.saveVerifiedAt(widget.sourceId));
          if (mounted) {
            setState(() {
              _verified = true;
              _cards = items;
              _status = '已載入 ${items.length} 部';
            });
          }
          return;
        }
        if (data?['challenge'] == true) {
          if (mounted) {
            setState(() {
              _verified = false;
              _status = '驗證已過期或站方仍阻擋：請在下方頁面重新完成人工驗證，完成後會自動載入';
            });
          }
          return;
        }
      }
      if (mounted) {
        setState(() => _status = '載入逾時：站方沒有回應作品列表，請檢查網路後重試');
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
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
      final nested = verificationAllowedFrames(
        widget.config,
        found,
      ).where((f) => f != embed && !frames.contains(f)).toList();
      _blockedFrameCount +=
          found.length - verificationAllowedFrames(widget.config, found).length;
      if (nested.isNotEmpty && data?['challenge'] != true) {
        frames.addAll(nested);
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

  Future<void> _play(
    VerificationCard card, {
    bool alreadyLoaded = false,
  }) async {
    if (_busy) return;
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
      _status = '正在解析播放串流…';
    });
    _logResolve('detail-start host=${Uri.tryParse(card.url)?.host ?? ''}');
    try {
      if (!alreadyLoaded) await _loadUrl(card.url);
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
      for (var attempt = 0; attempt < 300; attempt++) {
        if (!_challengeSeen && attempt >= 60) break;
        await Future<void>.delayed(const Duration(milliseconds: 350));
        if (_capturedStream != null) {
          await _openPlayer(card, _capturedStream!, card.url);
          return;
        }
        final data = await _extract(_extractStreamJs);
        final pageUrl = '${data?['url'] ?? ''}';
        if (pageUrl.isNotEmpty &&
            pageUrl != 'about:blank' &&
            !verificationNavigationAllowed(widget.config, pageUrl)) {
          // Top-level ad hijack slipped past the guard: stop it,
          // reload the detail page, keep resolving under the overlay.
          _hijackCount++;
          _logResolve(
            'hijack-detail host=${Uri.tryParse(pageUrl)?.host ?? ''}',
          );
          await _stopLoading();
          if (detailReloads >= 2) break;
          detailReloads++;
          await _loadUrl(card.url);
          continue;
        }
        final streams = _stringList(data?['streams']);
        if (streams.isNotEmpty) {
          await _openPlayer(card, streams.first, card.url);
          return;
        }
        final found = _stringList(data?['frames']);
        _blockedFrameCount +=
            found.length -
            verificationAllowedFrames(widget.config, found).length;
        final lines = <String>[
          ...verificationAllowedFrames(widget.config, found),
          ...verificationEmbedCandidates(
            widget.config,
            _stringList(data?['candidates']),
            detailUrl: card.url,
          ),
        ];
        frames.addAll(lines.where((f) => !frames.contains(f)));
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
          fetched = await _sameOriginFetchParse(embed, index);
          if (_capturedStream != null) {
            await _openPlayer(card, _capturedStream!, embed);
            return;
          }
        }
        var navigate = true;
        if (fetched != null && fetched['ok'] == true) {
          final finalUrl = '${fetched['finalUrl'] ?? ''}';
          final streams = _streamsFromFetched(fetched);
          _logResolve(
            'fetch embed=$index host=${Uri.tryParse(embed)?.host ?? ''} '
            'status=${fetched['status']} streams=${streams.length} '
            'challenge=${fetched['challenge'] == true}',
          );
          if (finalUrl.isNotEmpty &&
              !verificationNavigationAllowed(widget.config, finalUrl)) {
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
            final nested = verificationAllowedFrames(
              widget.config,
              _stringList(
                fetched['frames'],
              ).map((f) => Uri.parse(embed).resolve(f).toString()).toList(),
            ).where((f) => f != embed && !frames.contains(f)).toList();
            if (nested.isNotEmpty && fetched['challenge'] != true) {
              frames.addAll(nested);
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
    setState(() => _status = '驗證完成，目錄已載入（${_cards.length} 部）');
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
    return Column(
      children: [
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
        if (_verified)
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 4, 16, 8),
            child: TextField(
              controller: _search,
              decoration: const InputDecoration(
                prefixIcon: Icon(Icons.search_rounded),
                border: OutlineInputBorder(),
                isDense: true,
              ),
              onSubmitted: (query) {
                final q = query.trim();
                if (q.isEmpty) return;
                unawaited(
                  _navigateAndExtract(widget.config.searchUrl(q), '搜尋中…'),
                );
              },
            ),
          ),
        if (_verified && widget.config.categories.isNotEmpty)
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 8),
            child: Row(
              children: [
                for (final category in widget.config.categories)
                  Padding(
                    padding: const EdgeInsets.only(right: 8),
                    child: ChoiceChip(
                      label: Text(category.name),
                      selected: _selectedCategory == category.name,
                      onSelected: _busy
                          ? null
                          : (_) {
                              setState(() => _selectedCategory = category.name);
                              unawaited(
                                _navigateAndExtract(
                                  category.url,
                                  '載入${category.name}…',
                                ),
                              );
                            },
                    ),
                  ),
              ],
            ),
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
                          child: GridView.builder(
                            padding: const EdgeInsets.all(12),
                            gridDelegate:
                                const SliverGridDelegateWithMaxCrossAxisExtent(
                                  maxCrossAxisExtent: 220,
                                  mainAxisSpacing: 12,
                                  crossAxisSpacing: 12,
                                  childAspectRatio: 0.62,
                                ),
                            itemCount: _cards.length,
                            itemBuilder: (context, index) {
                              final card = _cards[index];
                              return InkWell(
                                autofocus:
                                    index == 0 &&
                                    AppLayout.isTelevision(context),
                                onTap: _busy
                                    ? null
                                    : () => widget.debugOnPlay != null
                                          ? widget.debugOnPlay!(card)
                                          : _play(card),
                                child: Column(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: [
                                    Expanded(
                                      child: card.cover.isEmpty
                                          ? const ColoredBox(
                                              color: Colors.black26,
                                              child: Center(
                                                child: Icon(
                                                  Icons.movie_outlined,
                                                ),
                                              ),
                                            )
                                          : Image.network(
                                              card.cover,
                                              headers: {
                                                'User-Agent':
                                                    supjavVerificationUserAgent,
                                                'Referer': widget.config.url,
                                              },
                                              fit: BoxFit.cover,
                                              width: double.infinity,
                                              errorBuilder: (_, _, _) =>
                                                  const ColoredBox(
                                                    color: Colors.black26,
                                                    child: Center(
                                                      child: Icon(
                                                        Icons.movie_outlined,
                                                      ),
                                                    ),
                                                  ),
                                            ),
                                    ),
                                    const SizedBox(height: 6),
                                    Text(
                                      card.title,
                                      maxLines: 2,
                                      overflow: TextOverflow.ellipsis,
                                    ),
                                  ],
                                ),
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
