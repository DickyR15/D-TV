import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/catalog_filters.dart';
import 'package:hgtv/catalog_sort.dart';
import 'package:hgtv/catalog_sort_sheet.dart';
import 'package:hgtv/filter_collapse.dart';
import 'package:hgtv/models.dart';

void main() {
  group('collapsedFilterOptions', () {
    final years = [for (var year = 2027; year >= 1949; year--) '$year'];

    test('long groups converge to the first options like kkys rows', () {
      final visible = collapsedFilterOptions(years, expanded: false);
      expect(visible.length, filterOptionCollapseLimit);
      expect(visible.first, '2027');
      expect(filterOptionsNeedCollapse(years.length), isTrue);
    });

    test('expanded reveals every site option', () {
      expect(collapsedFilterOptions(years, expanded: true), years);
    });

    test('selected option beyond the cut stays visible', () {
      final visible = collapsedFilterOptions(
        years,
        expanded: false,
        selectedIndex: years.indexOf('1950'),
      );
      expect(visible, contains('1950'));
      expect(visible.length, filterOptionCollapseLimit + 1);
    });

    test('short groups are untouched', () {
      const areas = ['全部', '大陸', '香港', '台灣'];
      expect(collapsedFilterOptions(areas, expanded: false), areas);
      expect(filterOptionsNeedCollapse(areas.length), isFalse);
    });
  });

  testWidgets('long filter group expands in place in the sheet', (
    tester,
  ) async {
    final group = CatalogFilterGroup('years', '年份', [
      const CatalogFilterOption('', '全部年份'),
      for (var year = 2027; year >= 1949; year--)
        CatalogFilterOption('$year', '$year'),
    ]);
    await tester.pumpWidget(
      MaterialApp(
        home: Builder(
          builder: (context) => Scaffold(
            body: TextButton(
              onPressed: () => chooseCatalogView(
                context,
                const CatalogView(),
                filterGroups: [group],
                filterSource: 'fourkvm',
              ),
              child: const Text('開啟排序與篩選'),
            ),
          ),
        ),
      ),
    );

    await tester.tap(find.text('開啟排序與篩選'));
    await tester.pumpAndSettle();

    expect(find.text('2027'), findsOneWidget);
    expect(find.text('1949'), findsNothing);
    final expand = find.text('展開全部（共 80 項）');
    expect(expand, findsOneWidget);

    await tester.ensureVisible(expand);
    await tester.tap(expand);
    await tester.pumpAndSettle();

    expect(find.text('1949'), findsOneWidget);
    expect(find.text('收起'), findsOneWidget);
  });

  // Chen 2027-01-01: selected filters must be named, not only
  // counted/coloured.
  test('active filter labels name sort, release and groups', () {
    final labels = catalogActiveFilterLabels(
      const CatalogView(
        sort: CatalogSort.heat,
        release: 'finished',
        remoteFilters: {'kkys:area': 'tw', 'other:area': 'hk'},
      ),
      filterSource: 'kkys',
      filterGroups: const [
        CatalogFilterGroup('area', '地區', [
          CatalogFilterOption('', '全部'),
          CatalogFilterOption('tw', '台灣'),
        ]),
      ],
    );
    expect(labels, ['排序：熱門程度', '連載狀態：已完結', '地區：台灣']);
  });

  testWidgets('active filter summary names selections', (tester) async {
    await tester.pumpWidget(
      const MaterialApp(
        home: Scaffold(
          body: ActiveFilterSummary(labels: ['地區：台灣', '年份：2026']),
        ),
      ),
    );
    expect(find.text('已選篩選：'), findsOneWidget);
    expect(find.text('地區：台灣'), findsOneWidget);
    expect(find.text('年份：2026'), findsOneWidget);
  });
}
