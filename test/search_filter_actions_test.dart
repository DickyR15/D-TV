import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/catalog_filters.dart';
import 'package:hgtv/catalog_sort.dart';
import 'package:hgtv/catalog_sort_sheet.dart';
import 'package:hgtv/home_screen.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/remote_widgets.dart';

import 'fixtures.dart';

class _NoResultRepository extends FixtureRepository {
  final searched = <(String, String)>[];

  @override
  Future<CatalogPage> catalog(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
  }) async {
    if (query.isEmpty) {
      return super.catalog(
        source,
        page: page,
        query: query,
        category: category,
        force: force,
      );
    }
    searched.add((source, query));
    if (source == 'hongguo') {
      return CatalogPage(const [], page: page, hasMore: false);
    }
    return CatalogPage(
      [
        Drama(
          id: '$source:found',
          source: source,
          title: '其他站源找到的劇',
          episodes: 1,
        ),
      ],
      page: page,
      hasMore: false,
    );
  }

  @override
  Future<String> cover(Drama drama, {bool force = false}) async {
    final file = File(
      '${Directory.systemTemp.path}/d-tv-search-filter-actions-cover.png',
    );
    if (!await file.exists()) {
      await file.writeAsBytes(
        base64Decode(
          'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/G7sAAAAASUVORK5CYII=',
        ),
      );
    }
    return file.path;
  }
}

void main() {
  group('item 9 active condition count / clear all', () {
    test('counts sort, release and current-source filters only', () {
      const view = CatalogView(
        sort: CatalogSort.name,
        release: 'ongoing',
        remoteFilters: {
          'kkys:genre': '13',
          'kkys:year': '2026',
          'fourkvm:areas': '5',
        },
      );
      expect(view.activeConditionCount(filterSource: 'kkys'), 4);
      expect(view.activeConditionCount(filterSource: 'fourkvm'), 3);
      expect(view.activeConditionCount(), 2);
      expect(const CatalogView().activeConditionCount(), 0);
    });

    test('clear resets defaults and keeps other sources / all-sources', () {
      const view = CatalogView(
        sort: CatalogSort.name,
        release: 'finished',
        allSources: true,
        remoteFilters: {'kkys:genre': '13', 'fourkvm:areas': '5'},
      );
      final cleared = view.clearedConditions(filterSource: 'kkys');
      expect(cleared.sort, CatalogSort.date);
      expect(cleared.release, '');
      expect(cleared.allSources, isTrue);
      expect(cleared.filtersFor('kkys'), isEmpty);
      expect(cleared.filtersFor('fourkvm'), {'areas': '5'});
      expect(cleared.activeConditionCount(filterSource: 'kkys'), 0);
    });

    test('duoduo sort defaults to 熱門 and clears back to it', () {
      const view = CatalogView(
        sort: CatalogSort.latest,
        duoduoSort: CatalogSort.latest,
        remoteFilters: {'duoduo:year': '2026'},
      );
      expect(
        view.activeConditionCount(
          filterSource: 'duoduo',
          duoduoCatalog: true,
        ),
        2,
      );
      final cleared = view.clearedConditions(
        filterSource: 'duoduo',
        duoduoCatalog: true,
      );
      expect(cleared.sort, CatalogSort.popular);
      expect(cleared.duoduoSort, CatalogSort.popular);
      expect(
        cleared.activeConditionCount(
          filterSource: 'duoduo',
          duoduoCatalog: true,
        ),
        0,
      );
    });

    testWidgets('badge shows dot + count on the icon, hidden at zero', (
      tester,
    ) async {
      var taps = 0;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Row(
              children: [
                CatalogSortFilterButton(
                  key: const ValueKey('active'),
                  activeCount: 3,
                  onPressed: () => taps++,
                ),
                CatalogSortFilterButton(
                  key: const ValueKey('idle'),
                  activeCount: 0,
                  onPressed: () {},
                ),
              ],
            ),
          ),
        ),
      );
      expect(
        find.byKey(const ValueKey('catalog-filter-active-badge')),
        findsOneWidget,
      );
      expect(find.text('3'), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('active')));
      expect(taps, 1);
    });

    testWidgets('panel offers 清除全部篩選 for sort/release-only state', (
      tester,
    ) async {
      CatalogView? result;
      await tester.pumpWidget(
        MaterialApp(
          home: Builder(
            builder: (context) => Scaffold(
              body: TextButton(
                onPressed: () async {
                  result = await chooseCatalogView(
                    context,
                    const CatalogView(
                      sort: CatalogSort.name,
                      release: 'ongoing',
                    ),
                  );
                },
                child: const Text('開啟'),
              ),
            ),
          ),
        ),
      );
      await tester.tap(find.text('開啟'));
      await tester.pumpAndSettle();
      expect(find.text('清除全部篩選'), findsOneWidget);
      await tester.tap(
        find.byKey(const ValueKey('catalog-clear-all-filters')),
      );
      await tester.pumpAndSettle();
      expect(result!.sort, CatalogSort.date);
      expect(result!.release, '');
    });

    testWidgets('panel hides clear-all at defaults', (tester) async {
      await tester.pumpWidget(
        MaterialApp(
          home: Builder(
            builder: (context) => Scaffold(
              body: TextButton(
                onPressed: () =>
                    chooseCatalogView(context, const CatalogView()),
                child: const Text('開啟'),
              ),
            ),
          ),
        ),
      );
      await tester.tap(find.text('開啟'));
      await tester.pumpAndSettle();
      expect(find.text('清除全部篩選'), findsNothing);
    });
  });

  group('item 8 search no-result actions', () {
    testWidgets('both actions fire; all-sources hides when already all', (
      tester,
    ) async {
      var all = 0;
      var clear = 0;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SearchNoResultActions(
              onSearchAllSources: () => all++,
              onClearSearch: () => clear++,
            ),
          ),
        ),
      );
      await tester.tap(find.text('改搜全部站源'));
      await tester.tap(find.text('清除搜尋'));
      expect(all, 1);
      expect(clear, 1);

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SearchNoResultActions(onClearSearch: () => clear++),
          ),
        ),
      );
      expect(find.text('改搜全部站源'), findsNothing);
      expect(find.text('清除搜尋'), findsOneWidget);
    });

    testWidgets('home: no result in one source, 改搜全部站源 finds it', (
      tester,
    ) async {
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      await store.setCatalogSource('hongguo', allSources: false);
      await tester.binding.setSurfaceSize(const Size(1440, 900));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      final repository = _NoResultRepository();
      await tester.pumpWidget(
        MaterialApp(
          home: AppLayout(
            television: false,
            formFactor: FormFactor.window,
            child: HomeScreen(repository: repository, store: store),
          ),
        ),
      );
      await tester.pumpAndSettle();

      await tester.enterText(find.byType(TextField).first, '找不到的劇');
      await tester.pump(const Duration(milliseconds: 700));
      await tester.pumpAndSettle();
      expect(find.text('沒有找到符合的影片'), findsOneWidget);
      expect(find.text('改搜全部站源'), findsOneWidget);
      expect(find.text('清除搜尋'), findsOneWidget);

      await tester.tap(find.text('改搜全部站源'));
      await tester.pumpAndSettle();
      // Same keyword re-searched beyond the original source.
      expect(
        repository.searched.where(
          (entry) => entry.$1 != 'hongguo' && entry.$2 == '找不到的劇',
        ),
        isNotEmpty,
      );
      expect(find.text('改搜全部站源'), findsNothing);
      expect(tester.takeException(), isNull);
    });

    testWidgets('home: 清除搜尋 leaves the no-result panel', (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      await store.setCatalogSource('hongguo', allSources: false);
      await tester.binding.setSurfaceSize(const Size(1440, 900));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      await tester.pumpWidget(
        MaterialApp(
          home: AppLayout(
            television: false,
            formFactor: FormFactor.window,
            child: HomeScreen(repository: _NoResultRepository(), store: store),
          ),
        ),
      );
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(TextField).first, '找不到的劇');
      await tester.pump(const Duration(milliseconds: 700));
      await tester.pumpAndSettle();
      expect(find.text('清除搜尋'), findsOneWidget);

      await tester.tap(find.text('清除搜尋'));
      await tester.pumpAndSettle();
      expect(find.text('沒有找到符合的影片'), findsNothing);
      expect(find.text('清除搜尋'), findsNothing);
      expect(tester.takeException(), isNull);
    });

    testWidgets('home: filter badge count is visible on the sort icon', (
      tester,
    ) async {
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      await store.setCatalogSource('hongguo', allSources: false);
      await store.setCatalogView(
        const CatalogView(sort: CatalogSort.name, release: 'ongoing'),
      );
      await tester.binding.setSurfaceSize(const Size(1440, 900));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      await tester.pumpWidget(
        MaterialApp(
          home: AppLayout(
            television: false,
            formFactor: FormFactor.window,
            child: HomeScreen(repository: _NoResultRepository(), store: store),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('catalog-filter-active-badge')),
        findsOneWidget,
      );
      expect(find.text('2'), findsOneWidget);
      expect(tester.takeException(), isNull);
    });
  });

  group('item 8 delete single recent search', () {
    test('store removes one entry and keeps the rest', () async {
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      await store.rememberSearch('第一部');
      await store.rememberSearch('第二部');
      expect(store.recentSearches, ['第二部', '第一部']);
      await store.removeRecentSearch('第二部');
      expect(store.recentSearches, ['第一部']);
      await store.removeRecentSearch('不存在');
      expect(store.recentSearches, ['第一部']);
    });

    testWidgets('TV dialog: D-pad right + OK deletes one recent search', (
      tester,
    ) async {
      await tester.binding.setSurfaceSize(const Size(960, 540));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      final deleted = <String>[];

      await tester.pumpWidget(
        MaterialApp(
          home: Builder(
            builder: (context) => Scaffold(
              body: Center(
                child: FilledButton(
                  onPressed: () {
                    showDialog<void>(
                      context: context,
                      builder: (_) => TelevisionSearchDialog(
                        initialValue: '',
                        title: '搜尋短劇',
                        recentSearches: const ['要刪的劇', '保留的劇'],
                        onClearRecentSearches: () {},
                        onDeleteRecentSearch: deleted.add,
                      ),
                    );
                  },
                  child: const Text('開啟搜尋'),
                ),
              ),
            ),
          ),
        ),
      );
      await tester.tap(find.text('開啟搜尋'));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('recent-search-delete-要刪的劇')),
        findsOneWidget,
      );

      await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
      await tester.pumpAndSettle();
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
      await tester.pumpAndSettle();
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pumpAndSettle();

      expect(deleted, ['要刪的劇']);
      expect(
        find.byKey(const ValueKey('recent-search-要刪的劇')),
        findsNothing,
      );
      expect(
        find.byKey(const ValueKey('recent-search-保留的劇')),
        findsOneWidget,
      );
      // Clear-all remains available alongside single delete.
      expect(
        find.byKey(const ValueKey('tv-drama-search-clear-recent')),
        findsOneWidget,
      );
      expect(tester.takeException(), isNull);
    });
  });
}
