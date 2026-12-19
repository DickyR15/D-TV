import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/catalog_sort.dart';
import 'package:hgtv/home_screen.dart';
import 'package:hgtv/models.dart';

import 'fixtures.dart';

class _TypingRepository extends FixtureRepository {
  final queries = <String>[];

  @override
  Future<CatalogPage> catalog(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
  }) async {
    queries.add(query);
    return super.catalog(
      source,
      page: page,
      query: query,
      category: category,
      force: force,
    );
  }

  @override
  Future<String> cover(Drama drama, {bool force = false}) async {
    final file = File(
      '${Directory.systemTemp.path}/d-tv-search-typing-cover.png',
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
  testWidgets(
    'desktop typing debounces search instead of searching per keystroke',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      await tester.binding.setSurfaceSize(const Size(1440, 900));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      final repository = _TypingRepository();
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
      repository.queries.clear();

      final field = find.byType(TextField).first;
      // Simulate IME composition updates: several onChanged events in
      // quick succession must not fire a search for intermediate text.
      await tester.enterText(field, '測');
      await tester.pump(const Duration(milliseconds: 300));
      await tester.enterText(field, '測試');
      await tester.pump(const Duration(milliseconds: 300));
      expect(repository.queries, isNot(contains('測')));
      expect(repository.queries, isNot(contains('測試')));

      // After the typing pause the final text searches exactly once.
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pumpAndSettle();
      expect(repository.queries.where((query) => query == '測試'), hasLength(1));
      expect(repository.queries, isNot(contains('測')));
    },
  );

  testWidgets('TV search field shows no hint text and does not overflow', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    await store.setCatalogSource('hongguo', allSources: true);
    await tester.binding.setSurfaceSize(const Size(960, 540));
    addTearDown(() => tester.binding.setSurfaceSize(null));

    await tester.pumpWidget(
      MaterialApp(
        builder: (context, child) => AppLayout(
          television: true,
          child: Theme(
            data: televisionTheme(Theme.of(context)),
            child: FocusTraversalGroup(child: child!),
          ),
        ),
        home: HomeScreen(repository: _TypingRepository(), store: store),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.byKey(const ValueKey('tv-search-trigger')), findsOneWidget);
    // Chen: the search field needs no hint text, on any platform.
    expect(find.text('搜尋全部站源'), findsNothing);
    expect(find.textContaining('搜尋紅果'), findsNothing);
    // A RenderFlex overflow would surface as a framework exception.
    expect(tester.takeException(), isNull);
  });

  test('local query matching with precomputed terms matches plain call', () {
    const drama = Drama(
      id: 'hongguo:1',
      source: 'hongguo',
      title: '凡人修仙傳',
      description: '韓立修仙之路',
      tags: ['仙俠'],
    );
    for (final query in ['凡人', '韓立', '仙俠', '不存在', '凡人 韓立']) {
      expect(
        matchesDramaQuery(drama, query, terms: dramaQueryTerms(query)),
        matchesDramaQuery(drama, query),
        reason: query,
      );
    }
    expect(matchesDramaQuery(drama, '凡人'), isTrue);
    expect(matchesDramaQuery(drama, '不存在'), isFalse);
  });

  test('name and season sorts keep their order with precomputed keys', () {
    const rows = [
      Drama(id: 'a:1', source: 'a', title: '劇場版第10季'),
      Drama(id: 'a:2', source: 'a', title: '劇場版第2季'),
      Drama(id: 'a:3', source: 'a', title: '劇場版第1季'),
    ];
    final bySeason = sortCatalog(
      rows,
      const CatalogView(sort: CatalogSort.season),
    );
    expect(bySeason.map((drama) => drama.id), ['a:3', 'a:2', 'a:1']);
    final byName = sortCatalog(rows, const CatalogView(sort: CatalogSort.name));
    // Plain lexical title order (第10季 < 第1季 < 第2季), unchanged.
    expect(byName.map((drama) => drama.id), ['a:1', 'a:3', 'a:2']);
  });
}
