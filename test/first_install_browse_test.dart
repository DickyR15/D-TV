import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/core_bridge.dart';
import 'package:hgtv/home_screen.dart';
import 'package:hgtv/models.dart';

import 'fixtures.dart';

/// First-install browse load: the catalogue starts empty with no cache
/// and the first request also performs device registration cold, so a
/// transient connection failure must retry automatically instead of
/// showing an error panel that only clears after switching tabs.
class _FlakyFirstCatalogRepository extends FixtureRepository {
  _FlakyFirstCatalogRepository(this.failuresBeforeSuccess);
  final int failuresBeforeSuccess;
  int catalogCalls = 0;

  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';

  @override
  Future<CatalogPage> catalog(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
  }) async {
    catalogCalls++;
    if (catalogCalls <= failuresBeforeSuccess) {
      throw AppFailure('紅果裝置註冊連線失敗（合成）');
    }
    await super.catalog(
      source,
      page: page,
      query: query,
      category: category,
      force: force,
    );
    return CatalogPage([
      Drama(
        id: '$source:fixture-$page',
        source: source,
        title: '$source 專屬劇',
        episodes: 1,
        category: '合成資料',
      ),
    ], page: page);
  }
}

Future<void> _pumpTvHome(
  WidgetTester tester,
  _FlakyFirstCatalogRepository repository,
) async {
  SharedPreferences.setMockInitialValues({});
  final store = testStore(await SharedPreferences.getInstance());
  addTearDown(store.dispose);
  await tester.binding.setSurfaceSize(const Size(1280, 720));
  addTearDown(() => tester.binding.setSurfaceSize(null));
  await tester.pumpWidget(
    MaterialApp(
      // Match the real app: AppLayout wraps the Navigator so dialogs
      // (the source sheet) also see the television form factor.
      builder: (context, child) => AppLayout(
        television: true,
        formFactor: FormFactor.television,
        child: child!,
      ),
      home: HomeScreen(repository: repository, store: store),
    ),
  );
  await tester.pump(const Duration(milliseconds: 350));
}

Future<void> _openSourceSheet(WidgetTester tester) async {
  await tester.tap(find.byKey(const ValueKey('home-source-switch-tv')));
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 350));
  expect(find.text('切換站源'), findsOneWidget);
}

/// Selects a source chip the way an Android TV remote does: focus the
/// chip, then a short OK press (key down + key up). Pointer taps do
/// not select chips on TV (their onTap is null), so a tap-based test
/// would pass without the source ever changing.
Future<void> _remoteSelectSource(WidgetTester tester, String id) async {
  final choice = find.byKey(ValueKey('home-source-choice-$id'));
  expect(choice, findsOneWidget, reason: 'source chip $id');
  final focus = tester
      .widgetList<Focus>(
        find.ancestor(of: choice, matching: find.byType(Focus)),
      )
      .firstWhere(
        (widget) => widget.focusNode?.debugLabel == 'source-switcher-$id',
      );
  focus.focusNode?.requestFocus();
  await tester.pump();
  expect(focus.focusNode?.hasFocus, isTrue, reason: 'chip $id focus');
  await tester.sendKeyDownEvent(LogicalKeyboardKey.select);
  await tester.pump(const Duration(milliseconds: 60));
  await tester.sendKeyUpEvent(LogicalKeyboardKey.select);
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 350));
  expect(
    find.text('切換站源'),
    findsNothing,
    reason: 'sheet must close after selecting $id',
  );
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets(
    'TV first browse load retries a transient failure without an error panel',
    (tester) async {
      final repository = _FlakyFirstCatalogRepository(1);
      await _pumpTvHome(tester, repository);

      // TV starts on the hot ranking; switch to 瀏覽 like a first install.
      await tester.tap(find.text('瀏覽').first);
      await tester.pump();
      // First attempt fails; the automatic retry is still pending, so
      // the loading state stays up and no error panel appears.
      await tester.pump(const Duration(milliseconds: 500));
      expect(find.text('暫時無法載入'), findsNothing);

      // Backoff elapses and the retry succeeds.
      await tester.pump(const Duration(seconds: 2));
      await tester.pump(const Duration(milliseconds: 350));
      expect(repository.catalogCalls, greaterThanOrEqualTo(2));
      expect(find.text('暫時無法載入'), findsNothing);
      expect(find.text('hongguo 專屬劇'), findsWidgets);
    },
  );

  testWidgets('TV switching to all sources before browse loads once on entry', (
    tester,
  ) async {
    final repository = _FlakyFirstCatalogRepository(0);
    await _pumpTvHome(tester, repository);

    // Chen's sequence: open the app (hot ranking), switch to
    // 所有站源 first, then switch to 瀏覽. The hidden catalogue must
    // not start loading behind the ranking tab; entering 瀏覽 then
    // starts a second aggregate load that cancels the first, which
    // surfaced as a connection failure until switching away and back.
    await _openSourceSheet(tester);
    await _remoteSelectSource(tester, 'all');
    expect(find.text('所有片源'), findsWidgets);
    expect(
      repository.catalogCalls,
      0,
      reason: 'catalogue load must wait until 瀏覽 is opened',
    );

    await tester.tap(find.text('瀏覽').first);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 700));
    expect(repository.catalogCalls, greaterThan(0));
    expect(repository.requests, containsAll(['hongguo', 'kkys', 'duoduo']));
    expect(find.text('暫時無法載入'), findsNothing);
    expect(find.text('hongguo 專屬劇'), findsWidgets);
  });

  testWidgets(
    'TV remote source switching changes selection and catalogue content',
    (tester) async {
      final repository = _FlakyFirstCatalogRepository(0);
      await _pumpTvHome(tester, repository);

      // From the ranking tab, pick a single source with the remote.
      // The selection label must change immediately even though the
      // hidden catalogue load is deferred until 瀏覽 opens.
      await _openSourceSheet(tester);
      await _remoteSelectSource(tester, 'kkys');
      expect(find.text('可可影視'), findsWidgets);
      expect(repository.catalogCalls, 0);

      await tester.tap(find.text('瀏覽').first);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 700));
      expect(repository.requests, ['kkys']);
      expect(find.text('kkys 專屬劇'), findsWidgets);
      expect(find.text('暫時無法載入'), findsNothing);

      // Inside 瀏覽, switching source reloads that source's catalogue.
      await _openSourceSheet(tester);
      await _remoteSelectSource(tester, 'duoduo');
      await tester.pump(const Duration(milliseconds: 700));
      expect(find.text('多多追劇'), findsWidgets);
      expect(repository.requests, contains('duoduo'));
      expect(find.text('duoduo 專屬劇'), findsWidgets);

      // And back to a single short-drama source.
      await _openSourceSheet(tester);
      await _remoteSelectSource(tester, 'hongguo');
      await tester.pump(const Duration(milliseconds: 700));
      expect(repository.requests.last, 'hongguo');
      expect(find.text('hongguo 專屬劇'), findsWidgets);
      expect(find.text('暫時無法載入'), findsNothing);
    },
  );

  testWidgets('TV natural remote navigation selects a source', (tester) async {
    final repository = _FlakyFirstCatalogRepository(0);
    await _pumpTvHome(tester, repository);
    await _openSourceSheet(tester);
    expect(
      FocusManager.instance.primaryFocus?.debugLabel,
      'source-switcher-hongguo',
    );
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pump();
    expect(
      FocusManager.instance.primaryFocus?.debugLabel,
      'source-switcher-hanxiaoquan',
    );
    await tester.sendKeyDownEvent(LogicalKeyboardKey.select);
    await tester.pump(const Duration(milliseconds: 60));
    await tester.sendKeyUpEvent(LogicalKeyboardKey.select);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 350));
    expect(find.text('切換站源'), findsNothing);
    expect(find.text('韓小圈'), findsWidgets);

    // Pointer/air-mouse taps select on TV too.
    await _openSourceSheet(tester);
    await tester.tap(find.byKey(const ValueKey('home-source-choice-kkys')));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 350));
    expect(find.text('切換站源'), findsNothing);
    expect(find.text('可可影視'), findsWidgets);

    // A confirm key-up whose key-down went to the previous focus
    // still selects the focused chip.
    await _openSourceSheet(tester);
    final duoduo = find.byKey(const ValueKey('home-source-choice-duoduo'));
    final focus = tester
        .widgetList<Focus>(
          find.ancestor(of: duoduo, matching: find.byType(Focus)),
        )
        .firstWhere(
          (widget) => widget.focusNode?.debugLabel == 'source-switcher-duoduo',
        );
    focus.focusNode?.requestFocus();
    await tester.pump();
    await tester.sendKeyUpEvent(LogicalKeyboardKey.enter);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 350));
    expect(find.text('切換站源'), findsNothing);
    expect(find.text('多多追劇'), findsWidgets);
  });

  testWidgets('TV first browse load still reports a persistent failure', (
    tester,
  ) async {
    final repository = _FlakyFirstCatalogRepository(99);
    await _pumpTvHome(tester, repository);

    await tester.tap(find.text('瀏覽').first);
    await tester.pump();
    // Initial attempt plus two bounded retries (1.5s + 3s backoff).
    await tester.pump(const Duration(seconds: 6));
    await tester.pump(const Duration(milliseconds: 350));
    expect(find.text('暫時無法載入'), findsOneWidget);
    expect(repository.catalogCalls, 3);
  });
}
