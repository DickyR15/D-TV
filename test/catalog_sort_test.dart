import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/catalog_sort.dart';
import 'package:hgtv/catalog_sort_sheet.dart';
import 'package:hgtv/models.dart';

void main() {
  test('uses Taiwan Traditional Chinese labels for catalog sorting', () {
    expect(CatalogSort.source.label, '預設排序');
    expect(CatalogSort.name.label, '片名');
    expect(CatalogSort.season.label, '季數');
    expect(CatalogSort.date.label, '年份（由新到舊）');
    expect(CatalogSort.heat.label, '熱門程度');
    expect(CatalogSort.views.label, '播放次數');
    expect(CatalogSort.popular.label, '熱門');
    expect(CatalogSort.latest.label, '最新');
    expect(CatalogSort.score.label, '評分');
    expect(CatalogSort.year.label, '年份');
  });

  test('catalog sort tooltip reflects the active Duoduo website sort', () {
    final rows = [
      const Drama(id: 'duoduo:1', source: 'duoduo', title: '短劇甲'),
      const Drama(id: 'duoduo:2', source: 'duoduo', title: '短劇乙'),
    ];
    for (final sort in [
      CatalogSort.popular,
      CatalogSort.latest,
      CatalogSort.score,
      CatalogSort.year,
    ]) {
      final view = CatalogView(duoduoSort: sort);
      expect(
        catalogSortButtonTooltip(view, rows, duoduoCatalog: true),
        '排序：${sort.label}',
      );
    }

    const otherRows = [
      Drama(id: 'hongguo:1', source: 'hongguo', title: '新劇', onlineDate: '2026'),
    ];
    expect(
      catalogSortButtonTooltip(
        const CatalogView(sort: CatalogSort.date, duoduoSort: CatalogSort.latest),
        otherRows,
        duoduoCatalog: false,
      ),
      '排序：年份（由新到舊）',
    );

    // Combined-source categories can temporarily return only Duoduo rows.
    // Include local date metadata so the shared year sort is actually available.
    const combinedCategoryRows = [
      Drama(
        id: 'duoduo:1',
        source: 'duoduo',
        title: '電影甲',
        onlineDate: '2024-01-01',
      ),
      Drama(
        id: 'duoduo:2',
        source: 'duoduo',
        title: '電影乙',
        onlineDate: '2026-01-01',
      ),
    ];
    expect(
      catalogSortButtonTooltip(
        const CatalogView(
          sort: CatalogSort.date,
          duoduoSort: CatalogSort.latest,
        ),
        combinedCategoryRows,
        duoduoCatalog: false,
      ),
      '排序：年份（由新到舊）',
    );
  });

  test('Duoduo sort preference is isolated from provider default sorting', () {
    final saved = const CatalogView(
      sort: CatalogSort.date,
      duoduoSort: CatalogSort.latest,
    );
    final restored = CatalogView.fromJson(saved.toJson());

    expect(restored.sort, CatalogSort.date);
    expect(restored.duoduoSort, CatalogSort.latest);

    final legacy = CatalogView.fromJson({
      'sort': 'heat',
      'release': '',
      'allSources': false,
    });
    expect(legacy.sort, CatalogSort.heat);
    expect(legacy.duoduoSort, CatalogSort.popular);

    final previousDuoduoPreference = CatalogView.fromJson({
      'sort': 'latest',
      'release': '',
      'allSources': false,
    });
    expect(previousDuoduoPreference.sort, CatalogSort.date);
    expect(previousDuoduoPreference.duoduoSort, CatalogSort.latest);

    const rows = [
      Drama(
        id: 'hongguo:1',
        source: 'hongguo',
        title: '新劇',
        onlineDate: '2026',
      ),
      Drama(
        id: 'hongguo:2',
        source: 'hongguo',
        title: '舊劇',
        onlineDate: '2024',
      ),
    ];
    final normalProviderView = effectiveCatalogView(restored, rows);
    expect(normalProviderView.sort, CatalogSort.date);
    expect(
      sortCatalog(rows, normalProviderView).map((item) => item.id),
      ['hongguo:1', 'hongguo:2'],
    );
  });

  group('catalog year sorting', () {
    test('sorts newest release year first across mixed sources', () {
      final rows = [
        const Drama(
          id: 'duoduo:older',
          source: 'duoduo',
          title: '舊片',
          onlineDate: '2022-11-09',
        ),
        const Drama(
          id: 'source-b:newest',
          source: 'source-b',
          title: '最新片',
          onlineDate: '2026年',
        ),
        const Drama(
          id: 'source-c:year-only',
          source: 'source-c',
          title: '年度資料',
          onlineDate: '2025',
        ),
        const Drama(
          id: 'source-d:dated',
          source: 'source-d',
          title: '日期資料',
          onlineDate: '2024-12-31',
        ),
        const Drama(
          id: 'source-e:unknown',
          source: 'source-e',
          title: '沒有年份',
          onlineDate: '待定',
        ),
      ];

      final sorted = sortCatalog(
        rows,
        const CatalogView(sort: CatalogSort.date),
      );

      expect(
        sorted.map((drama) => drama.id),
        [
          'source-b:newest',
          'source-c:year-only',
          'source-d:dated',
          'duoduo:older',
          'source-e:unknown',
        ],
      );
    });

    test('recognizes year-only and full-date source formats', () {
      expect(catalogYear('2026'), 2026);
      expect(catalogYear('2025年'), 2025);
      expect(catalogYear('2024-08-19'), 2024);
      expect(catalogYear('2023/01/05'), 2023);
      expect(catalogYear('待定'), isNull);
      expect(catalogYear('1899-12-31'), isNull);
    });

    test('preserves stable source order when year and date are both missing', () {
      final rows = [
        const Drama(id: 'a', source: 'one', title: 'A'),
        const Drama(id: 'b', source: 'two', title: 'B'),
      ];

      final sorted = sortCatalog(
        rows,
        const CatalogView(sort: CatalogSort.date),
      );

      expect(sorted.map((drama) => drama.id), ['a', 'b']);
    });
  });

  group('provider-aware sort and filters', () {
    test('Hanxiaoquan without metadata uses source order and no release filter', () {
      const rows = [
        Drama(id: 'hanxiaoquan:1', source: 'hanxiaoquan', title: '韓劇甲'),
        Drama(id: 'hanxiaoquan:2', source: 'hanxiaoquan', title: '韓劇乙'),
      ];
      final options = availableCatalogSorts(rows);
      expect(options, {CatalogSort.source, CatalogSort.name});
      expect(hasCatalogReleaseStatus(rows), isFalse);

      final effective = effectiveCatalogView(
        const CatalogView(sort: CatalogSort.date, release: 'finished'),
        rows,
      );
      expect(effective.sort, CatalogSort.source);
      expect(effective.release, isEmpty);
      expect(
        sortCatalog(rows, effective).map((drama) => drama.id),
        ['hanxiaoquan:1', 'hanxiaoquan:2'],
      );
    });

    test(
      'combined-source categories use local sorting even when all rows are Duoduo',
      () {
        const rows = [
          Drama(
            id: 'duoduo:older',
            source: 'duoduo',
            title: '乙片',
            onlineDate: '2024-01-01',
            releaseStatus: 'ongoing',
          ),
          Drama(
            id: 'duoduo:newer',
            source: 'duoduo',
            title: '甲片',
            onlineDate: '2026-01-01',
            releaseStatus: 'finished',
          ),
        ];

        final options = availableCatalogSorts(rows, duoduoCatalog: false);
        expect(options, containsAll({
          CatalogSort.source,
          CatalogSort.name,
          CatalogSort.date,
        }));
        expect(options, isNot(contains(CatalogSort.popular)));
        expect(options, isNot(contains(CatalogSort.latest)));
        expect(hasCatalogReleaseStatus(rows), isTrue);

        final effective = effectiveCatalogView(
          const CatalogView(sort: CatalogSort.name, release: 'finished'),
          rows,
          duoduoCatalog: false,
        );
        expect(effective.sort, CatalogSort.name);
        expect(effective.release, 'finished');
        expect(
          sortCatalog(rows, effective).map((drama) => drama.id),
          ['duoduo:newer'],
        );
      },
    );

    test('Duoduo website sorting remains available for its own source group', () {
      const rows = [
        Drama(id: 'duoduo:1', source: 'duoduo', title: '電影甲'),
        Drama(id: 'duoduo:2', source: 'duoduo', title: '電影乙'),
      ];
      expect(
        availableCatalogSorts(rows, duoduoCatalog: true),
        {
          CatalogSort.popular,
          CatalogSort.latest,
          CatalogSort.score,
          CatalogSort.year,
        },
      );
    });

    test('Duoduo offers website sort choices without local metadata', () {
      const rows = [
        Drama(id: 'duoduo:1', source: 'duoduo', title: '電影甲'),
        Drama(id: 'duoduo:2', source: 'duoduo', title: '電影乙'),
      ];
      final options = availableCatalogSorts(
        rows,
        duoduoCatalog: true,
      );
      expect(options, {
        CatalogSort.popular,
        CatalogSort.latest,
        CatalogSort.score,
        CatalogSort.year,
      });
      expect(hasCatalogReleaseStatus(rows), isFalse);

      final effective = effectiveCatalogView(
        const CatalogView(sort: CatalogSort.score, release: 'finished'),
        rows,
        duoduoCatalog: true,
      );
      expect(effective.sort, CatalogSort.score);
      expect(effective.release, isEmpty);
    });

    test('Red Fruit retains season, date, heat, views and episode state filters', () {
      const rows = [
        Drama(
          id: 'hongguo:1',
          source: 'hongguo',
          title: '第3季都市短劇',
          onlineDate: '2026-05-01',
          heat: '2.1萬',
          views: '100萬',
          releaseStatus: 'ongoing',
        ),
      ];
      final options = availableCatalogSorts(rows);
      expect(options, containsAll({
        CatalogSort.source,
        CatalogSort.name,
        CatalogSort.season,
        CatalogSort.date,
        CatalogSort.heat,
        CatalogSort.views,
      }));
      expect(hasCatalogReleaseStatus(rows), isTrue);
      final effective = effectiveCatalogView(
        const CatalogView(sort: CatalogSort.season, release: 'ongoing'),
        rows,
      );
      expect(effective.sort, CatalogSort.season);
      expect(effective.release, 'ongoing');
    });
  });


  testWidgets('selecting a sort applies immediately and closes the sheet', (
    tester,
  ) async {
    CatalogView? result;
    await tester.pumpWidget(
      MaterialApp(
        home: Builder(
          builder: (context) => Scaffold(
            body: TextButton(
              onPressed: () async {
                result = await chooseCatalogView(context, const CatalogView());
              },
              child: const Text('開啟排序與篩選'),
            ),
          ),
        ),
      ),
    );

    await tester.tap(find.text('開啟排序與篩選'));
    await tester.pumpAndSettle();

    expect(find.text('套用'), findsNothing);
    expect(find.text('應用'), findsNothing);
    await tester.tap(find.text('片名'));
    await tester.pumpAndSettle();

    expect(result, isA<CatalogView>());
    expect(result!.sort, CatalogSort.name);
    expect(find.text('排序與篩選'), findsNothing);
  });

  test('remote filters round-trip and stay per-source', () {
    const view = CatalogView(
      remoteFilters: {'kkys:sort': '3', 'fourkvm:areas': '5'},
    );
    final restored = CatalogView.fromJson(view.toJson());
    expect(restored.filtersFor('kkys'), {'sort': '3'});
    expect(restored.filtersFor('fourkvm'), {'areas': '5'});
    expect(restored.withRemoteFilter('kkys', 'sort', '').filtersFor('kkys'),
        isEmpty);
    expect(
      restored.withoutRemoteFilters('kkys').filtersFor('fourkvm'),
      {'areas': '5'},
    );
  });

  test('score sort uses score metadata and is offered only with data', () {
    const rows = [
      Drama(id: 'fourkvm:1', source: 'fourkvm', title: '甲', score: '6.3'),
      Drama(id: 'fourkvm:2', source: 'fourkvm', title: '乙', score: '8.1'),
      Drama(id: 'fourkvm:3', source: 'fourkvm', title: '丙'),
    ];
    expect(availableCatalogSorts(rows), contains(CatalogSort.score));
    final sorted = sortCatalog(
      rows,
      const CatalogView(sort: CatalogSort.score),
    );
    expect(sorted.map((drama) => drama.id), [
      'fourkvm:2',
      'fourkvm:1',
      'fourkvm:3',
    ]);
    expect(
      availableCatalogSorts(rows.where((drama) => drama.score.isEmpty)),
      isNot(contains(CatalogSort.score)),
    );
  });


  test('local filter groups derive from loaded metadata and apply', () {
    final rows = [
      const Drama(
        id: 'hongguo:1',
        source: 'hongguo',
        title: '甲',
        onlineDate: '2025-01-01',
        tags: ['愛情', '都市'],
      ),
      const Drama(
        id: 'hongguo:2',
        source: 'hongguo',
        title: '乙',
        onlineDate: '2025-06-01',
        tags: ['愛情'],
      ),
      const Drama(
        id: 'hongguo:3',
        source: 'hongguo',
        title: '丙',
        onlineDate: '2024-03-01',
        tags: ['懸疑'],
      ),
    ];
    final groups = localFilterGroups(rows);
    expect(groups.map((group) => group.id), ['localTag', 'localYear']);
    final byTag = sortCatalog(
      rows,
      const CatalogView(
        sort: CatalogSort.source,
        remoteFilters: {'hongguo:localTag': '愛情'},
      ),
    );
    expect(byTag.map((drama) => drama.id), ['hongguo:1', 'hongguo:2']);
    final byYear = sortCatalog(
      rows,
      const CatalogView(
        sort: CatalogSort.source,
        remoteFilters: {'hongguo:localYear': '2024'},
      ),
    );
    expect(byYear.map((drama) => drama.id), ['hongguo:3']);
    // Long local groups are not truncated at 24/30: the panel
    // collapses to the first 24 plus 展開全部 (2026-12-22).
    final manyRows = [
      for (var i = 0; i < 40; i++)
        Drama(
          id: 'huangdou:$i',
          source: 'huangdou',
          title: '劇$i',
          onlineDate: '${1980 + i}-01-01',
          tags: ['類型${i % 30}'],
        ),
      for (var i = 40; i < 70; i++)
        Drama(
          id: 'huangdou:$i',
          source: 'huangdou',
          title: '劇$i',
          onlineDate: '2025-01-01',
          tags: ['類型${i % 30}'],
        ),
    ];
    final manyGroups = localFilterGroups(manyRows);
    final tagGroup = manyGroups.firstWhere((group) => group.id == 'localTag');
    final yearGroup = manyGroups.firstWhere(
      (group) => group.id == 'localYear',
    );
    expect(tagGroup.options.length, 31);
    expect(yearGroup.options.length, greaterThan(31));
    // Bare rows (ikanbot cards) offer no local groups.
    expect(
      localFilterGroups(const [
        Drama(id: 'ikanbot:1', source: 'ikanbot', title: '甲'),
      ]),
      isEmpty,
    );
  });

  test('panel subcategory picks clear sibling groups, dimensions combine', () {
    // XMOREX/123AV 素人・業餘 vs 無碼 and sex8zy zone groups are
    // single-listing picks: the newest pick must win instead of
    // the earlier stored one (audit B 2026-12-22).
    const xmorex = CatalogView(
      remoteFilters: {'xmorex:uncensored-sub': 'fc2', 'xmorex:sort': 'mv'},
    );
    final picked = xmorex.withPanelFilter('xmorex', 'amateur-sub', 'siro');
    expect(picked.filtersFor('xmorex'), {
      'sort': 'mv',
      'amateur-sub': 'siro',
    });
    const av123 = CatalogView(
      remoteFilters: {'123av:amateur-sub': 'siro'},
    );
    expect(
      av123.withPanelFilter('123av', 'uncensored-sub', 'heyzo').filtersFor(
        '123av',
      ),
      {'uncensored-sub': 'heyzo'},
    );
    const sex8zy = CatalogView(remoteFilters: {'sex8zy:sub-1': '54'});
    expect(
      sex8zy.withPanelFilter('sex8zy', 'sub-90', '97').filtersFor('sex8zy'),
      {'sub-90': '97'},
    );
    // Combinable dimensions （類型/地區/年份/排序） never clear
    // each other, and rou's single sort group just replaces.
    const gimyai = CatalogView(
      remoteFilters: {'gimyai:genre': '13', 'gimyai:area': '韓國'},
    );
    expect(
      gimyai.withPanelFilter('gimyai', 'year', '2026').filtersFor('gimyai'),
      {'genre': '13', 'area': '韓國', 'year': '2026'},
    );
    // MissAV 無碼影片/亞洲AV/素人/類型 are single-listing picks.
    const missav = CatalogView(
      remoteFilters: {'missav:genre': 'vr', 'missav:amateur-sub': 'siro'},
    );
    expect(
      missav.withPanelFilter('missav', 'uncensored-sub', 'fc2').filtersFor(
        'missav',
      ),
      {'uncensored-sub': 'fc2'},
    );
    const rou = CatalogView(remoteFilters: {'rou:sort': 'viewCount'});
    expect(rou.withPanelFilter('rou', 'sort', 'likeCount').filtersFor('rou'), {
      'sort': 'likeCount',
    });
    expect(rou.withPanelFilter('rou', 'sort', '').filtersFor('rou'), isEmpty);
  });
}
