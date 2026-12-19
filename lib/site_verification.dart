import 'dart:async';
import 'dart:convert';
import 'dart:io' show Platform;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:webview_flutter/webview_flutter.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import 'app_layout.dart';
import 'core_bridge.dart';
import 'ui_localization.dart';

/// In-app human verification for Cloudflare-walled sources, generalized
/// from the supjav prototype (feat/supjav-verification-prototype, PR #62).
/// The user personally completes the challenge inside this WebView; the
/// resulting session cookie is stored in secure storage and handed to the
/// native core for catalog/search/detail/playback requests to that site's
/// allowlisted hosts only. Nothing here bypasses the challenge — without
/// the user passing it, no session exists and loads fail formally with a
/// prompt to re-verify. Sessions go stale after ~30 minutes (Cloudflare
/// Challenge Passage) and must be renewed by hand.
class VerificationSite {
  const VerificationSite({
    required this.source,
    required this.name,
    required this.url,
    required this.domains,
    required this.storageKey,
  });

  final String source;
  final String name;
  final String url;

  /// Matched as exact host or any subdomain.
  final List<String> domains;
  final String storageKey;

  bool hostAllowed(String host) {
    final value = host.trim().toLowerCase();
    if (value == 'challenges.cloudflare.com') return true;
    return domains.any((d) => value == d || value.endsWith('.$d'));
  }
}

/// Prototype site: code path retained, but no UI entry ships for supjav
/// here and its catalog stays retired.
const supjavVerificationSite = VerificationSite(
  source: 'supjav',
  name: 'supjav',
  url: 'https://supjav.com/zh/',
  domains: ['supjav.com', 'supremejav.com'],
  storageKey: 'dtv.supjav.verification.session.v1',
);

const jableVerificationSite = VerificationSite(
  source: 'jable',
  name: 'Jable',
  url: 'https://jable.tv/',
  domains: ['jable.tv'],
  storageKey: 'dtv.jable.verification.session.v1',
);

/// Sources that sit behind a human-verification wall. Selecting one of
/// these sources opens the verification screen directly; selecting
/// 所有片源 shows a reminder dialog naming the unverified ones. There
/// is deliberately no settings entry (Chen, 2026-12-20).
const verificationSitesBySource = <String, VerificationSite>{
  'jable': jableVerificationSite,
  'supjav': supjavVerificationSite,
};

/// True when [source] needs verification and has no fresh session.
Future<bool> sourceNeedsVerification(String source) async {
  final site = verificationSitesBySource[source];
  if (site == null) return false;
  final session = await SiteVerificationStore.read(site);
  return session == null || session.stale;
}

/// Exact WebView user agent; the native core reuses it verbatim with the
/// clearance cookie, since Cloudflare binds cf_clearance to the UA.
const verificationUserAgent =
    'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 '
    '(KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';

bool cookieHeaderHasClearance(String cookieHeader) =>
    cookieHeader.split(';').any((part) {
      final pair = part.trim();
      return pair.startsWith('cf_clearance=') && pair.length > 14;
    });

class SiteVerificationSession {
  const SiteVerificationSession({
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

  static SiteVerificationSession? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final cookie = raw['cookieHeader'];
    final agent = raw['userAgent'];
    final at = DateTime.tryParse('${raw['verifiedAt']}');
    if (cookie is! String || agent is! String || at == null) return null;
    if (!cookieHeaderHasClearance(cookie)) return null;
    return SiteVerificationSession(
      cookieHeader: cookie,
      userAgent: agent,
      verifiedAt: at,
    );
  }
}

class SiteVerificationStore {
  static const _storage = FlutterSecureStorage();

  static Future<SiteVerificationSession?> read(VerificationSite site) async {
    final raw = await _storage.read(key: site.storageKey);
    if (raw == null || raw.isEmpty) return null;
    try {
      return SiteVerificationSession.fromJson(jsonDecode(raw));
    } catch (_) {
      return null;
    }
  }

  static Future<void> save(
    VerificationSite site,
    SiteVerificationSession session,
  ) =>
      _storage.write(key: site.storageKey, value: jsonEncode(session.toJson()));

  static Future<void> clear(VerificationSite site) =>
      _storage.delete(key: site.storageKey);
}

class SiteVerificationScreen extends StatefulWidget {
  const SiteVerificationScreen({
    super.key,
    required this.repository,
    required this.site,
  });

  final AppRepository repository;
  final VerificationSite site;

  @override
  State<SiteVerificationScreen> createState() => _SiteVerificationScreenState();
}

class _SiteVerificationScreenState extends State<SiteVerificationScreen> {
  WebViewController? _controller;
  final _cookieManager = WebViewCookieManager();
  Timer? _poll;
  String _status = '請在下方頁面親自完成 Cloudflare 驗證（勾選框）';
  bool _hasClearance = false;
  bool _busy = false;
  Offset _pointer = const Offset(0.5, 0.45);
  final _pointerFocus = FocusNode(debugLabel: 'site-verification-pointer');

  @override
  void initState() {
    super.initState();
    unawaited(_reportStoredSession());
  }

  Future<void> _reportStoredSession() async {
    try {
      final stored = await SiteVerificationStore.read(widget.site);
      if (!mounted || stored == null) return;
      setState(() {
        _status = stored.stale
            ? '上次驗證已過期（約 30 分鐘），請在下方頁面重新完成 Cloudflare 驗證'
            : '已有未過期的驗證 session；若 ${widget.site.name} 仍無法載入，請重新完成驗證';
      });
    } catch (_) {
      // Secure storage unavailable; verification can still proceed.
    }
  }

  @override
  void dispose() {
    _poll?.cancel();
    _pointerFocus.dispose();
    super.dispose();
  }

  Future<String> _cookieHeader() async {
    final cookies = await _cookieManager.getCookies(
      domain: Uri.parse(widget.site.url),
    );
    return cookies.map((c) => '${c.name}=${c.value}').join('; ');
  }

  Future<void> _refreshClearance() async {
    try {
      final header = await _cookieHeader();
      final has = cookieHeaderHasClearance(header);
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
      if (!cookieHeaderHasClearance(header)) {
        setState(() => _status = '尚未通過驗證：找不到 cf_clearance cookie，請先完成驗證');
        return;
      }
      final session = SiteVerificationSession(
        cookieHeader: header,
        userAgent: verificationUserAgent,
        verifiedAt: DateTime.now(),
      );
      await SiteVerificationStore.save(widget.site, session);
      await widget.repository.setVerificationSession(
        source: widget.site.source,
        cookieHeader: header,
        userAgent: verificationUserAgent,
      );
      final probe = await widget.repository.verificationProbe(
        widget.site.source,
      );
      if (!mounted) return;
      setState(() {
        _status =
            '測試結果：HTTP ${probe['status']}，標題「${probe['title']}」，'
            '挑戰頁=${probe['challenge'] == true ? '是（session 未生效）' : '否'}，'
            '頁面連結數 ${probe['links']}。'
            '${probe['challenge'] == true ? '請截圖回報此畫面。' : 'session 已生效，請截圖回報。'}';
      });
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
      ..setUserAgent(verificationUserAgent)
      ..setNavigationDelegate(
        NavigationDelegate(
          onNavigationRequest: (request) {
            final host = Uri.tryParse(request.url)?.host ?? '';
            if (widget.site.hostAllowed(host)) {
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
      ..loadRequest(Uri.parse(widget.site.url));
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
      appBar: AppBar(title: Text('${widget.site.name} 人工驗證')),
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
                        const Center(
                          child: Padding(
                            padding: EdgeInsets.all(24),
                            child: Text(
                              'Windows 版原型尚未支援內置瀏覽器驗證，請用 Android TV 或手機完成驗證。',
                              textAlign: TextAlign.center,
                            ),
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
                    onPressed: () => _controller?.reload(),
                    icon: const Icon(Icons.refresh_rounded),
                    label: const Text('重新整理'),
                  ),
                  OutlinedButton.icon(
                    onPressed: () async {
                      await SiteVerificationStore.clear(widget.site);
                      await widget.repository.clearVerificationSession(
                        widget.site.source,
                      );
                      await _cookieManager.clearCookies();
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
