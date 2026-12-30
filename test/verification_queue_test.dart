// Sequential verification queue (Chen 2026-12-24): selecting
// 全部站源 lists every enabled unverified source in one dialog;
// starting walks them one by one, each entered catalog
// auto-advances, skip/cancel are available mid-walk, and a
// manual source switch takes over. Not-enabled advanced
// verification sources never appear.
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
// The fake WebView platform below extends the platform
// interface classes webview_flutter only re-exports in part.
// ignore: depend_on_referenced_packages
import 'package:webview_flutter_platform_interface/webview_flutter_platform_interface.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/home_screen.dart';
import 'package:hgtv/human_verification.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/local_store.dart';
import 'package:hgtv/models.dart';

import 'fixtures.dart';

/// FixtureRepository.cover throws; catalog posters need a
/// quiet empty cover instead.
class _CoverFixtureRepository extends FixtureRepository {
  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';
}

/// Inert WebView platform for the test host: the verification
/// catalog view can be created/disposed (its timers cancel on
/// dispose) but no page ever loads, so no catalog is entered
/// and the queue stays on the current source.
class _FakeWebViewPlatform extends WebViewPlatform {
  @override
  PlatformWebViewController createPlatformWebViewController(
    PlatformWebViewControllerCreationParams params,
  ) => _FakeWebViewController(params);

  @override
  PlatformNavigationDelegate createPlatformNavigationDelegate(
    PlatformNavigationDelegateCreationParams params,
  ) => _FakeNavigationDelegate(params);

  @override
  PlatformWebViewWidget createPlatformWebViewWidget(
    PlatformWebViewWidgetCreationParams params,
  ) => _FakeWebViewWidget(params);
}

class _FakeWebViewController extends PlatformWebViewController {
  _FakeWebViewController(super.params) : super.implementation();

  @override
  Future<void> loadRequest(LoadRequestParams params) async {}

  @override
  Future<String?> currentUrl() async => null;

  @override
  Future<void> setPlatformNavigationDelegate(
    PlatformNavigationDelegate handler,
  ) async {}

  @override
  Future<void> runJavaScript(String javaScript) async {}

  @override
  Future<Object> runJavaScriptReturningResult(String javaScript) async => '';

  @override
  Future<void> addJavaScriptChannel(
    JavaScriptChannelParams javaScriptChannelParams,
  ) async {}

  @override
  Future<void> setJavaScriptMode(JavaScriptMode javaScriptMode) async {}

  @override
  Future<void> setUserAgent(String? userAgent) async {}
}

class _FakeNavigationDelegate extends PlatformNavigationDelegate {
  _FakeNavigationDelegate(super.params) : super.implementation();

  @override
  Future<void> setOnNavigationRequest(
    NavigationRequestCallback onNavigationRequest,
  ) async {}

  @override
  Future<void> setOnPageStarted(PageEventCallback onPageStarted) async {}

  @override
  Future<void> setOnPageFinished(PageEventCallback onPageFinished) async {}

  @override
  Future<void> setOnWebResourceError(
    WebResourceErrorCallback onWebResourceError,
  ) async {}
}

class _FakeWebViewWidget extends PlatformWebViewWidget {
  _FakeWebViewWidget(super.params) : super.implementation();

  @override
  Widget build(BuildContext context) => const SizedBox.expand();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  WebViewPlatform.instance = _FakeWebViewPlatform();

  // No stored verification session: every enabled verification
  // source is pending. Without the mock the secure-storage
  // channel answer depends on the test host platform.
  TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
      .setMockMethodCallHandler(
        const MethodChannel('plugins.it_nomads.com/flutter_secure_storage'),
        (call) async => null,
      );

  group('VerificationQueue', () {
    test('walks in order, advance finishes after the last source', () {
      final queue = VerificationQueue(['ppnix', 'gimyai', 'jable']);
      expect(queue.isActive, isTrue);
      expect(queue.total, 3);
      expect(queue.position, 1);
      expect(queue.currentId, 'ppnix');

      expect(queue.advance(), 'gimyai');
      expect(queue.position, 2);
      expect(queue.currentId, 'gimyai');

      expect(queue.advance(), 'jable');
      expect(queue.position, 3);

      // Last source verified: queue finishes, no next source.
      expect(queue.advance(), isNull);
      expect(queue.isActive, isFalse);
      expect(queue.currentId, isNull);
      expect(queue.position, 3);
      // Stepping a finished queue stays finished.
      expect(queue.advance(), isNull);
      expect(queue.skip(), isNull);
    });

    test('skip steps like advance, including finishing', () {
      final queue = VerificationQueue(['ppnix', 'gimyai']);
      expect(queue.skip(), 'gimyai');
      expect(queue.currentId, 'gimyai');
      expect(queue.skip(), isNull);
      expect(queue.isActive, isFalse);
      expect(queue.currentId, isNull);
    });

    test('cancel ends the walk without visiting the rest', () {
      final queue = VerificationQueue(['ppnix', 'gimyai', 'jable']);
      expect(queue.advance(), 'gimyai');
      queue.cancel();
      expect(queue.isActive, isFalse);
      expect(queue.currentId, isNull);
      expect(queue.advance(), isNull);
      expect(queue.skip(), isNull);
      queue.cancel();
      expect(queue.isActive, isFalse);
    });

    test('empty and duplicate ids never queue a source twice', () {
      final empty = VerificationQueue([]);
      expect(empty.isActive, isFalse);
      expect(empty.total, 0);
      expect(empty.position, 0);
      expect(empty.currentId, isNull);
      expect(empty.advance(), isNull);

      final queue = VerificationQueue(['ppnix', 'ppnix', 'gimyai', 'ppnix']);
      expect(queue.sourceIds, ['ppnix', 'gimyai']);
      expect(queue.total, 2);
      expect(queue.advance(), 'gimyai');
    });

    test('single source finishes on its first advance', () {
      final queue = VerificationQueue(['jable']);
      expect(queue.position, 1);
      expect(queue.advance(), isNull);
      expect(queue.isActive, isFalse);
    });
  });

  group('catalog-entered callback', () {
    testWidgets('a failed catalog load never fires onCatalogEntered', (
      tester,
    ) async {
      SharedPreferences.setMockInitialValues({});
      final preferences = await SharedPreferences.getInstance();
      var entered = 0;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: HumanVerificationCatalogView(
              repository: _CoverFixtureRepository(),
              store: testStore(preferences),
              sourceId: 'jable',
              onCatalogEntered: () => entered++,
              debugInitialCards: const [
                VerificationCard(
                  'ABC-123 測試作品',
                  'https://jable.tv/videos/abc-123/',
                  '',
                  duration: '1:23:45',
                ),
              ],
            ),
          ),
        ),
      );
      await tester.pump();
      // Debug-seeded catalog is not a verification entry.
      expect(entered, 0);
      // Category load with no WebView behind it times out
      // formally; the queue must stay on this source (retry /
      // skip), never auto-advance on a failure.
      await tester.tap(find.text('熱門影片'));
      await tester.pump(const Duration(milliseconds: 100));
      await tester.pump(const Duration(seconds: 20));
      expect(find.textContaining('載入逾時'), findsOneWidget);
      expect(entered, 0);
    });
  });

  group('全部站源 sequential verification', () {
    Future<LocalStore> pumpHome(WidgetTester tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      await tester.binding.setSurfaceSize(const Size(1280, 800));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      await tester.pumpWidget(
        MaterialApp(
          home: AppLayout(
            television: false,
            formFactor: FormFactor.window,
            child: HomeScreen(
              repository: _CoverFixtureRepository(),
              store: store,
            ),
          ),
        ),
      );
      await tester.pump(const Duration(milliseconds: 350));
      return store;
    }

    Future<void> selectAllSources(WidgetTester tester) async {
      await tester.tap(
        find.byKey(const ValueKey('home-source-switch-desktop')),
      );
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 350));
      await tester.tap(find.byKey(const ValueKey('home-source-choice-all')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 350));
      await tester.pump(const Duration(milliseconds: 350));
    }

    // Any stray framework exception from the inert WebView
    // would surface here instead of failing the bar assertions.
    void drainWebViewExceptions(WidgetTester tester) {
      while (tester.takeException() != null) {}
    }

    testWidgets(
      'dialog lists enabled unverified sources, walk skips and cancels',
      (tester) async {
        await pumpHome(tester);
        await selectAllSources(tester);

        // One dialog, every enabled unverified source listed
        // (ppnix/gimyai/劇兔 are the enabled verification sources;
        // not-enabled advanced sources never appear).
        expect(
          find.byKey(const ValueKey('verification-prompt-dialog')),
          findsOneWidget,
        );
        expect(find.text('需要人工驗證'), findsOneWidget);
        expect(find.text('・ppnix'), findsOneWidget);
        expect(find.text('・gimyai劇迷'), findsOneWidget);
        expect(find.text('・劇兔'), findsOneWidget);
        expect(find.textContaining('Jable'), findsNothing);
        expect(find.text('稍後'), findsOneWidget);
        expect(find.text('開始驗證（3站）'), findsOneWidget);

        await tester.tap(
          find.byKey(const ValueKey('verification-prompt-start')),
        );
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 350));
        drainWebViewExceptions(tester);

        // Walk starts on the first listed source with progress
        // plus skip/cancel above its catalog.
        expect(
          find.byKey(const ValueKey('verification-queue-bar')),
          findsOneWidget,
        );
        expect(find.text('連續驗證 1/3・gimyai劇迷'), findsOneWidget);
        expect(find.text('跳過此站'), findsOneWidget);
        expect(find.text('取消'), findsOneWidget);

        await tester.tap(find.byKey(const ValueKey('verification-queue-skip')));
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 350));
        drainWebViewExceptions(tester);
        expect(find.text('連續驗證 2/3・ppnix'), findsOneWidget);

        // Cancel ends the walk back on the 全部站源 catalog, with
        // no reminder re-opening for the listed sources.
        await tester.tap(
          find.byKey(const ValueKey('verification-queue-cancel')),
        );
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 350));
        drainWebViewExceptions(tester);
        expect(
          find.byKey(const ValueKey('verification-queue-bar')),
          findsNothing,
        );
        expect(
          find.byKey(const ValueKey('verification-prompt-dialog')),
          findsNothing,
        );

        // Listed sources were recorded once: re-selecting
        // 全部站源 this session does not prompt again.
        await selectAllSources(tester);
        expect(
          find.byKey(const ValueKey('verification-prompt-dialog')),
          findsNothing,
        );
      },
    );

    testWidgets('稍後 dismisses and listed sources do not re-prompt', (
      tester,
    ) async {
      await pumpHome(tester);
      await selectAllSources(tester);
      expect(
        find.byKey(const ValueKey('verification-prompt-dialog')),
        findsOneWidget,
      );

      await tester.tap(find.byKey(const ValueKey('verification-prompt-later')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 350));
      expect(
        find.byKey(const ValueKey('verification-prompt-dialog')),
        findsNothing,
      );
      expect(
        find.byKey(const ValueKey('verification-queue-bar')),
        findsNothing,
      );

      await selectAllSources(tester);
      expect(
        find.byKey(const ValueKey('verification-prompt-dialog')),
        findsNothing,
      );
    });
  });
}
