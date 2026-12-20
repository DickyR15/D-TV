import 'dart:async';
import 'dart:convert';
import 'dart:io' show Platform;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:webview_flutter/webview_flutter.dart';
import 'package:webview_flutter_windows/webview_flutter_windows.dart'
    as win_webview;
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import 'app_layout.dart';
import 'core_bridge.dart';
import 'ui_localization.dart';

/// Prototype: in-app human verification for supjav (Cloudflare Managed
/// Challenge). The user personally completes the challenge inside this
/// WebView; the resulting session cookie is stored in secure storage and
/// handed to the native core for catalog/detail requests. Nothing here
/// bypasses the challenge — without the user passing it, no session exists.
const supjavVerificationUrl = 'https://supjav.com/zh/';

/// A source whose site sits behind a browser verification wall the user
/// must pass personally in the in-app WebView (Chen 2026-12-20 design:
/// selecting the source opens verification directly; selecting 全部站源
/// prompts for sources that still need it). New verification-walled
/// sources join by adding one registry entry here plus the matching
/// native session support.
class HumanVerificationConfig {
  const HumanVerificationConfig({
    required this.sourceId,
    required this.name,
    required this.url,
    required this.hosts,
  });

  final String sourceId;
  final String name;
  final String url;
  final List<String> hosts;

  bool hostAllowed(String host) {
    final value = host.trim().toLowerCase();
    return hosts.any((h) => value == h || value.endsWith('.$h')) ||
        value == 'challenges.cloudflare.com';
  }
}

const humanVerificationConfigs = <String, HumanVerificationConfig>{
  'supjav': HumanVerificationConfig(
    sourceId: 'supjav',
    name: 'supjav',
    url: supjavVerificationUrl,
    // Known embed-zone hosts (Chen 2026-12-20: playrandom.click embed
    // returned HTTP 403). Navigation outside this list is treated as an
    // ad hijack and blocked; add rotating embed hosts here as reported.
    hosts: ['supjav.com', 'supremejav.com', 'playrandom.click'],
  ),
  'jable': HumanVerificationConfig(
    sourceId: 'jable',
    name: 'Jable',
    url: 'https://jable.tv/',
    hosts: ['jable.tv'],
  ),
};

bool sourceNeedsHumanVerification(String sourceId) =>
    humanVerificationConfigs.containsKey(sourceId);

/// True when the source is verification-walled and has no fresh
/// user-passed session yet.
Future<bool> humanVerificationPending(String sourceId) async {
  if (!sourceNeedsHumanVerification(sourceId)) return false;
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

  // Cloudflare Challenge Passage defaults to roughly 30 minutes; treat the
  // session as stale after that so the UI asks for re-verification instead
  // of silently failing catalog loads.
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
}

class SupjavVerificationScreen extends StatefulWidget {
  const SupjavVerificationScreen({
    super.key,
    required this.repository,
    this.sourceId = 'supjav',
  });

  final AppRepository repository;
  final String sourceId;

  HumanVerificationConfig get config =>
      humanVerificationConfigs[sourceId] ?? humanVerificationConfigs['supjav']!;

  @override
  State<SupjavVerificationScreen> createState() =>
      _SupjavVerificationScreenState();
}

class _SupjavVerificationScreenState extends State<SupjavVerificationScreen> {
  WebViewController? _controller;
  // Created lazily and never on Windows: webview_flutter has no Windows
  // implementation, so constructing WebViewCookieManager there throws during
  // State creation and the whole screen renders as a grey error widget
  // before build() can show any platform message.
  WebViewCookieManager? _cookieManager;
  win_webview.WebviewController? _winController;
  bool _winReady = false;
  String? _winError;
  Timer? _poll;
  String _status = '請在下方頁面親自完成 Cloudflare 驗證（勾選框）';
  bool _hasClearance = false;
  bool _busy = false;
  Offset _pointer = const Offset(0.5, 0.45);
  final _pointerFocus = FocusNode(debugLabel: 'supjav-verification-pointer');

  @override
  void initState() {
    super.initState();
    if (Platform.isWindows) {
      unawaited(_initWindowsWebview());
    }
  }

  Future<void> _initWindowsWebview() async {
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
      // webview_flutter_windows has no navigation-request interception;
      // watch the URL stream and bounce disallowed hosts back.
      controller.url.listen((url) {
        final host = Uri.tryParse(url)?.host ?? '';
        if (host.isEmpty || widget.config.hostAllowed(host)) return;
        if (mounted) {
          setState(() => _status = '已阻擋前往非允許網域：$host');
        }
        unawaited(controller.loadUrl(widget.config.url));
      });
      controller.loadingState.listen((state) {
        if (state == win_webview.LoadingState.navigationCompleted) {
          unawaited(_refreshClearance());
        }
      });
      await controller.loadUrl(widget.config.url);
      _poll = Timer.periodic(
        const Duration(seconds: 2),
        (_) => unawaited(_refreshClearance()),
      );
      if (mounted) setState(() => _winReady = true);
    } catch (error) {
      if (mounted) {
        setState(() {
          _winError =
              'Windows 內置瀏覽器啟動失敗：$error\n'
              '請確認已安裝 Microsoft Edge WebView2 Runtime，'
              '或改用 Android TV／手機完成驗證。';
        });
      }
    }
  }

  @override
  void dispose() {
    _poll?.cancel();
    _pointerFocus.dispose();
    unawaited(_winController?.dispose() ?? Future<void>.value());
    super.dispose();
  }

  Future<String> _cookieHeader() async {
    if (Platform.isWindows) {
      final controller = _winController;
      if (controller == null || !_winReady) return '';
      final cookies = await controller.getCookies(widget.config.url);
      return cookies.map((c) => '${c.name}=${c.value}').join('; ');
    }
    final cookies = await (_cookieManager ??= WebViewCookieManager())
        .getCookies(domain: Uri.parse(widget.config.url));
    return cookies.map((c) => '${c.name}=${c.value}').join('; ');
  }

  Future<void> _clearWebviewCookies() async {
    if (Platform.isWindows) {
      await _winController?.clearCookies();
    } else {
      await (_cookieManager ??= WebViewCookieManager()).clearCookies();
    }
  }

  Future<void> _refreshClearance() async {
    try {
      final header = await _cookieHeader();
      final has = supjavCookieHeaderHasClearance(header);
      if (!mounted || has == _hasClearance) return;
      setState(() {
        _hasClearance = has;
        _status = has
            ? '已取得驗證 cookie，請按「完成驗證並測試連線」'
            : '尚未偵測到驗證 cookie，請完成頁面上的驗證';
      });
    } catch (_) {
      // Cookie store not ready yet; the next poll retries.
    }
  }

  Future<void> _finishAndProbe() async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      final header = await _cookieHeader();
      if (!supjavCookieHeaderHasClearance(header)) {
        setState(() => _status = '尚未通過驗證：找不到 cf_clearance cookie，請先完成驗證');
        return;
      }
      final session = SupjavVerificationSession(
        cookieHeader: header,
        userAgent: supjavVerificationUserAgent,
        verifiedAt: DateTime.now(),
      );
      await SupjavVerificationStore.save(session, widget.sourceId);
      await widget.repository.setVerificationSession(
        source: widget.sourceId,
        cookieHeader: header,
        userAgent: supjavVerificationUserAgent,
      );
      final probe = await widget.repository.verificationProbe(widget.sourceId);
      if (!mounted) return;
      setState(() {
        _status =
            '測試結果：HTTP ${probe['status']}，標題「${probe['title']}」，'
            '挑戰頁=${probe['challenge'] == true ? '是（session 未生效）' : '否'}，'
            '頁面連結數 ${probe['links']}。'
            '${probe['challenge'] == true ? '請截圖回報此畫面。' : '驗證完成，正在載入目錄…'}';
      });
      if (probe['challenge'] != true) {
        // Verification passed: return to the catalog, which reloads
        // with the fresh session automatically.
        await Future<void>.delayed(const Duration(milliseconds: 600));
        if (mounted) Navigator.of(context).pop(true);
      }
    } catch (error) {
      if (mounted) setState(() => _status = '測試失敗：$error');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _clickAtPointer(Size size) async {
    final controller = _controller;
    if (controller == null) return;
    final x = (_pointer.dx * size.width).round();
    final y = (_pointer.dy * size.height).round();
    // Convert widget coordinates to CSS pixels, then dispatch a real
    // mouse click at the element under the pointer (TV Bro style).
    await controller.runJavaScript('''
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
    unawaited(_refreshClearance());
  }

  KeyEventResult _onKey(FocusNode node, KeyEvent event, Size size) {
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

  WebViewController _webController() {
    final existing = _controller;
    if (existing != null) return existing;
    final controller = WebViewController()
      ..setJavaScriptMode(JavaScriptMode.unrestricted)
      ..setUserAgent(supjavVerificationUserAgent)
      ..setNavigationDelegate(
        NavigationDelegate(
          onNavigationRequest: (request) {
            final host = Uri.tryParse(request.url)?.host ?? '';
            if (widget.config.hostAllowed(host)) {
              return NavigationDecision.navigate;
            }
            if (mounted) {
              setState(() => _status = '已阻擋前往非允許網域：$host');
            }
            return NavigationDecision.prevent;
          },
          onPageFinished: (_) => unawaited(_refreshClearance()),
        ),
      )
      ..loadRequest(Uri.parse(widget.config.url));
    _controller = controller;
    _poll = Timer.periodic(
      const Duration(seconds: 2),
      (_) => unawaited(_refreshClearance()),
    );
    return controller;
  }

  @override
  Widget build(BuildContext context) {
    final television = AppLayout.isTelevision(context);
    return Scaffold(
      appBar: AppBar(title: Text('${widget.config.name} 人工驗證')),
      body: Column(
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 12, 16, 8),
            child: Align(
              alignment: Alignment.centerLeft,
              child: Text(
                uiTraditional(
                  '$_status\n'
                  '${television ? '電視操作：方向鍵移動指標，OK 點擊驗證框；' : ''}'
                  '驗證約 30 分鐘後過期，需重新驗證。',
                ),
              ),
            ),
          ),
          Expanded(
            child: LayoutBuilder(
              builder: (context, constraints) {
                final size = Size(constraints.maxWidth, constraints.maxHeight);
                return Focus(
                  focusNode: _pointerFocus,
                  autofocus: television,
                  onKeyEvent: (node, event) => _onKey(node, event, size),
                  child: Stack(
                    children: [
                      if (Platform.isWindows)
                        if (_winError != null)
                          Center(
                            child: Padding(
                              padding: const EdgeInsets.all(24),
                              child: Text(
                                _winError!,
                                textAlign: TextAlign.center,
                              ),
                            ),
                          )
                        else if (_winReady && _winController != null)
                          win_webview.Webview(_winController!)
                        else
                          const Center(
                            child: Column(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                CircularProgressIndicator(),
                                SizedBox(height: 16),
                                Text('正在啟動 Windows 內置瀏覽器…'),
                              ],
                            ),
                          )
                      else
                        WebViewWidget(controller: _webController()),
                      if (television)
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
          SafeArea(
            child: Padding(
              padding: const EdgeInsets.all(12),
              child: Wrap(
                spacing: 12,
                runSpacing: 8,
                children: [
                  FilledButton.icon(
                    onPressed: _busy ? null : _finishAndProbe,
                    icon: const Icon(Icons.verified_user_outlined),
                    label: Text(
                      _hasClearance ? '完成驗證並測試連線' : '完成驗證並測試連線（尚未偵測到 cookie）',
                    ),
                  ),
                  OutlinedButton.icon(
                    onPressed: () {
                      if (Platform.isWindows) {
                        unawaited(
                          _winController?.reload() ?? Future<void>.value(),
                        );
                      } else {
                        unawaited(
                          _controller?.reload() ?? Future<void>.value(),
                        );
                      }
                    },
                    icon: const Icon(Icons.refresh_rounded),
                    label: const Text('重新整理'),
                  ),
                  OutlinedButton.icon(
                    onPressed: () async {
                      await SupjavVerificationStore.clear(widget.sourceId);
                      await _clearWebviewCookies();
                      if (mounted) {
                        setState(() {
                          _hasClearance = false;
                          _status = '已清除驗證 session，請重新完成驗證';
                        });
                      }
                    },
                    icon: const Icon(Icons.delete_outline_rounded),
                    label: const Text('清除 session'),
                  ),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }
}
