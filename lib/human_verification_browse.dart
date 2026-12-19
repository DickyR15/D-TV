import 'dart:async';
import 'dart:convert';
import 'dart:io' show Platform;

import 'package:flutter/material.dart';
import 'package:webview_flutter/webview_flutter.dart';
import 'package:webview_flutter_windows/webview_flutter_windows.dart'
    as win_webview;

import 'core_bridge.dart';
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
class HumanVerificationBrowseScreen extends StatefulWidget {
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

  /// Play mode: open this detail page in the WebView and resolve the
  /// stream there, letting the user pass any embed-zone verification
  /// personally (Chen 2026-12-20: embed host returned HTTP 403).
  final String? initialPlayUrl;
  final String initialPlayTitle;
  final String initialPlayCover;

  HumanVerificationConfig get config =>
      humanVerificationConfigs[sourceId] ?? humanVerificationConfigs['supjav']!;

  @override
  State<HumanVerificationBrowseScreen> createState() =>
      _HumanVerificationBrowseScreenState();
}

class _Card {
  const _Card(this.title, this.url, this.cover);
  final String title;
  final String url;
  final String cover;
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
  const navSegments = {'category', 'tag', 'page', 'search', 'author'};
  if (segments.any(navSegments.contains)) return false;
  return title.trim().length >= 4;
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
    const title = (img.alt || a.title || a.textContent || '').trim().replace(/\s+/g, ' ');
    if (!title || title.length < 4 || nav.has(title.toLowerCase()) || seen.has(href)) return;
    let path = '';
    try { path = new URL(href).pathname; } catch (e) { return; }
    const segments = path.split('/').filter(Boolean);
    if (segments.length < 2) return;
    if (segments.some(x => ['category','tag','page','search','author'].includes(x))) return;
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
  return JSON.stringify({
    challenge: document.title.includes('Just a moment'),
    title: document.title, frames, streams: [...new Set(streams)],
  });
})()
''';

class _HumanVerificationBrowseScreenState
    extends State<HumanVerificationBrowseScreen> {
  WebViewController? _controller;
  win_webview.WebviewController? _winController;
  bool _winReady = false;
  String? _error;
  bool _verified = false;
  bool _busy = false;
  bool _pageLoaded = false;
  bool _loadTimedOut = false;
  bool _showWebView = false;
  bool _initialPlayStarted = false;
  Timer? _loadTimer;
  String _status = '正在載入驗證頁…';
  List<_Card> _cards = const [];
  final _search = TextEditingController();

  @override
  void initState() {
    super.initState();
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
    if (Platform.isWindows) {
      unawaited(_initWindows());
    } else {
      _controller = WebViewController()
        ..setJavaScriptMode(JavaScriptMode.unrestricted)
        ..setUserAgent(supjavVerificationUserAgent)
        ..setNavigationDelegate(
          NavigationDelegate(
            onNavigationRequest: (request) {
              final host = Uri.tryParse(request.url)?.host ?? '';
              // Embed hosts are allowed during stream resolution.
              if (_busy || widget.config.hostAllowed(host)) {
                return NavigationDecision.navigate;
              }
              return NavigationDecision.prevent;
            },
            onPageFinished: (_) {
              if (mounted) setState(() => _pageLoaded = true);
              unawaited(_maybeEnterCatalog());
            },
          ),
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
      controller.loadingState.listen((state) {
        if (state == win_webview.LoadingState.navigationCompleted) {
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

  Future<void> _loadUrl(String url) async {
    if (Platform.isWindows) {
      await _winController?.loadUrl(url);
    } else {
      await _controller?.loadRequest(Uri.parse(url));
    }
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

  Future<void> _maybeEnterCatalog() async {
    if (widget.initialPlayUrl != null) {
      if (_initialPlayStarted || _busy) return;
      _initialPlayStarted = true;
      unawaited(
        _play(
          _Card(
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
    final items = (data['items'] as List? ?? const [])
        .whereType<Map>()
        .map(
          (row) => _Card(
            '${row['title'] ?? ''}',
            '${row['url'] ?? ''}',
            '${row['cover'] ?? ''}',
          ),
        )
        .where((card) => isVerificationCatalogCard(card.title, card.url))
        .toList();
    if (data['challenge'] == true || items.isEmpty) {
      setState(() => _status = '請在下方頁面親自完成 Cloudflare 驗證（勾選框）');
      return;
    }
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
              (row) => _Card(
                '${row['title'] ?? ''}',
                '${row['url'] ?? ''}',
                '${row['cover'] ?? ''}',
              ),
            )
            .where((card) => isVerificationCatalogCard(card.title, card.url))
            .toList();
        if (data?['challenge'] != true && items.isNotEmpty) {
          if (mounted) {
            setState(() {
              _cards = items;
              _status = '已載入 ${items.length} 部';
            });
          }
          return;
        }
      }
      if (mounted) setState(() => _status = '載入失敗或需要重新驗證，請稍後重試');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _play(_Card card, {bool alreadyLoaded = false}) async {
    if (_busy) return;
    setState(() {
      _busy = true;
      _status = '正在解析播放串流…';
    });
    try {
      if (!alreadyLoaded) await _loadUrl(card.url);
      // Detail page: collect every embed line, then try each in turn.
      // An embed zone may demand its own human verification (Chen
      // 2026-12-20: playrandom.click HTTP 403) — uncover the WebView so
      // the user can pass it personally; never bypass it automatically.
      final frames = <String>[];
      for (var attempt = 0; attempt < 30; attempt++) {
        await Future<void>.delayed(const Duration(milliseconds: 700));
        final data = await _extract(_extractStreamJs);
        final streams = _stringList(data?['streams']);
        if (streams.isNotEmpty) {
          await _openPlayer(card, streams.first, card.url);
          return;
        }
        frames.addAll(
          _stringList(data?['frames']).where((f) => !frames.contains(f)),
        );
        if (frames.isNotEmpty) break;
        if (data?['challenge'] == true) {
          _revealWebView('請在下方頁面親自完成驗證，完成後會自動繼續');
        }
      }
      for (final embed in frames) {
        await _loadUrl(embed);
        for (var inner = 0; inner < 120; inner++) {
          await Future<void>.delayed(const Duration(milliseconds: 700));
          final data = await _extract(_extractStreamJs);
          final streams = _stringList(data?['streams']);
          if (streams.isNotEmpty) {
            await _openPlayer(card, streams.first, embed);
            return;
          }
          // Nested embed line inside this embed.
          final nested = _stringList(
            data?['frames'],
          ).where((f) => f != embed && !frames.contains(f)).toList();
          if (nested.isNotEmpty && data?['challenge'] != true) {
            frames.addAll(nested);
            break;
          }
          if (data?['challenge'] == true || inner == 8) {
            _revealWebView('播放站需要人工驗證，請在下方頁面親自完成，完成後會自動播放');
          }
        }
      }
      if (mounted) {
        setState(() => _status = '找不到可播放串流，請回報此畫面');
      }
    } finally {
      if (mounted) {
        setState(() {
          _busy = false;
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

  Future<void> _openPlayer(_Card card, String stream, String referer) async {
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
    // Return the WebView to the catalog page for the next selection.
    await _loadUrl(widget.config.url);
  }

  Widget _webview() {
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
    return Scaffold(
      appBar: AppBar(
        title: Text(widget.config.name),
        actions: [
          if (_verified)
            IconButton(
              tooltip: '重新整理目錄',
              onPressed: _busy
                  ? null
                  : () => _navigateAndExtract(widget.config.url, '重新載入目錄…'),
              icon: const Icon(Icons.refresh_rounded),
            ),
        ],
      ),
      body: Column(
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
                Expanded(child: Text(_status)),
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
                  final base = Uri.parse(widget.config.url);
                  final searchUrl = base
                      .replace(queryParameters: {'s': q})
                      .toString();
                  unawaited(_navigateAndExtract(searchUrl, '搜尋中…'));
                },
              ),
            ),
          Expanded(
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
                            onTap: _busy ? null : () => _play(card),
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Expanded(
                                  child: card.cover.isEmpty
                                      ? const ColoredBox(
                                          color: Colors.black26,
                                          child: Center(
                                            child: Icon(Icons.movie_outlined),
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
              ],
            ),
          ),
        ],
      ),
    );
  }
}
