import 'package:flutter/material.dart';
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
    return super.catalog(
      source,
      page: page,
      query: query,
      category: category,
      force: force,
    );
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
      home: AppLayout(
        television: true,
        formFactor: FormFactor.television,
        child: HomeScreen(repository: repository, store: store),
      ),
    ),
  );
  await tester.pump(const Duration(milliseconds: 350));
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
      expect(find.text('測試短劇'), findsWidgets);
    },
  );

  testWidgets(
    'TV switching to all sources before browse loads once on entry',
    (tester) async {
      final repository = _FlakyFirstCatalogRepository(0);
      await _pumpTvHome(tester, repository);

      // Chen's sequence: open the app (hot ranking), switch to
      // 所有站源 first, then switch to 瀏覽. The hidden catalogue must
      // not start loading behind the ranking tab; entering 瀏覽 then
      // starts a second aggregate load that cancels the first, which
      // surfaced as a connection failure until switching away and back.
      await tester.tap(
        find.byKey(const ValueKey('home-source-switch-tv')),
      );
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 350));
      await tester.tap(find.text('全部站源'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 350));
      expect(
        repository.catalogCalls,
        0,
        reason: 'catalogue load must wait until 瀏覽 is opened',
      );

      await tester.tap(find.text('瀏覽').first);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 700));
      expect(repository.catalogCalls, greaterThan(0));
      expect(find.text('暫時無法載入'), findsNothing);
      expect(find.text('測試短劇'), findsWidgets);
    },
  );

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
