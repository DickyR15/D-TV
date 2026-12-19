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
  });

  final AppRepository repository;
  final LocalStore store;
  final String sourceId;

  HumanVerificationConfig get config =>
      humanVerificationConfigs[sourceId] ??
      humanVerificationConfigs['supjav']!;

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

const _extractCardsJs = r'''
(() => {
  const seen = new Set(), out = [];
  document.querySelectorAll('a[href]').forEach(a => {
    const href = a.href;
    if (!href || href.includes('#')) return;
    const img = a.querySelector('img');
    if (!img) return;
    const title = (img.alt || a.textContent || '').trim().replace(/\s+/g, ' ');
    if (!title || title.length < 2 || seen.has(href)) return;
    seen.add(href);
    out.push({title, url: href,
      cover: img.currentSrc || img.src || img.dataset.src || ''});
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
        ..loadRequest(Uri.parse(widget.config.url));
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
      await controller.loadUrl(widget.config.url);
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
        .where((card) => card.title.isNotEmpty && card.url.isNotEmpty)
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
            .where((card) => card.title.isNotEmpty && card.url.isNotEmpty)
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

  Future<void> _play(_Card card) async {
    if (_busy) return;
    setState(() {
      _busy = true;
      _status = '正在解析播放串流…';
    });
    try {
      await _loadUrl(card.url);
      Map<String, dynamic>? data;
      for (var attempt = 0; attempt < 20; attempt++) {
        await Future<void>.delayed(const Duration(milliseconds: 700));
        data = await _extract(_extractStreamJs);
        final streams = (data?['streams'] as List? ?? const [])
            .map((e) => '$e')
            .where((e) => e.startsWith('http'))
            .toList();
        final frames = (data?['frames'] as List? ?? const [])
            .map((e) => '$e')
            .where((e) => e.startsWith('http'))
            .toList();
        if (streams.isNotEmpty) {
          await _openPlayer(card, streams.first, card.url);
          return;
        }
        if (frames.isNotEmpty) {
          // Embed layer: navigate the same WebView into it and extract
          // the stream there (same session/fingerprint).
          final embed = frames.first;
          await _loadUrl(embed);
          for (var inner = 0; inner < 20; inner++) {
            await Future<void>.delayed(const Duration(milliseconds: 700));
            final embedData = await _extract(_extractStreamJs);
            final embedStreams = (embedData?['streams'] as List? ?? const [])
                .map((e) => '$e')
                .where((e) => e.startsWith('http'))
                .toList();
            if (embedStreams.isNotEmpty) {
              await _openPlayer(card, embedStreams.first, embed);
              return;
            }
          }
          break;
        }
      }
      if (mounted) {
        setState(() => _status = '找不到可播放串流（embed 可能需要再次驗證），請回報此畫面');
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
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
      Episode({
        'id': drama.id,
        'title': card.title,
        'currentEpisode': 1,
      }, 1),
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
                if (_verified)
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
