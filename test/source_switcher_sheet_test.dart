import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/local_profiles.dart';
import 'package:hgtv/local_snapshot.dart';
import 'package:hgtv/local_store.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/source_switcher_sheet.dart';

import 'fixtures.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  Future<LocalStore> create([Map<String, Object> initial = const {}]) async {
    SharedPreferences.setMockInitialValues(Map.of(initial));
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    return store;
  }

  Future<void> openSheet(
    WidgetTester tester,
    LocalStore store, {
    String selectedId = 'kkys',
    bool canManage = false,
    void Function(Object?)? onResult,
  }) async {
    await tester.pumpWidget(
      MaterialApp(
        home: AppLayout(
          television: false,
          formFactor: FormFactor.phone,
          child: Builder(
            builder: (context) => Scaffold(
              body: TextButton(
                onPressed: () async {
                  final result = await showSourceSwitcherSheet(
                    context,
                    store: store,
                    selectedId: selectedId,
                    canManage: canManage,
                  );
                  onResult?.call(result);
                },
                child: const Text('open'),
              ),
            ),
          ),
        ),
      ),
    );
    await tester.tap(find.text('open'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 350));
  }

  test('content kinds follow the switcher grouping', () {
    SourceContentKind kind(String id) => SourceSite.byId(id).contentKind;
    // 短劇組只有紅果；影視組是其餘一般片源。
    expect(kind('hongguo'), SourceContentKind.shortDrama);
    for (final id in [
      'hanxiaoquan',
      'duoduo',
      'ikanbot',
      'fourkvm',
      'kkys',
      'xykk',
      'nunuyy',
    ]) {
      expect(kind(id), SourceContentKind.normal, reason: id);
    }
    // 進階片源分限制級短劇與限制級兩組，排在影視下方。
    for (final id in [
      'huangguo-video',
      'huangguoai',
      'yeguo',
      'huangju',
      'jinguo',
    ]) {
      expect(
        kind(id),
        SourceContentKind.restrictedShortDrama,
        reason: id,
      );
    }
    for (final id in ['missav', 'ppp', 'madou', 'chaoliu', 'dsd']) {
      expect(kind(id), SourceContentKind.restricted, reason: id);
    }
    // Every advanced source is in one of the two restricted groups.
    for (final site in SourceSite.restrictedValues) {
      expect(
        kind(site.id),
        anyOf(
          SourceContentKind.restricted,
          SourceContentKind.restrictedShortDrama,
        ),
        reason: site.id,
      );
    }
    // Retired jisuzhuiju keeps only its legacy identity.
    expect(SourceSite.isLegacyRecordOnly('jisuzhuiju'), isTrue);
    expect(SourceSite.isAvailable('jisuzhuiju'), isFalse);
  });

  test('source order seed defaults to 數字→小寫→大寫→繁中', () async {
    final store = await create();
    // 4K影視 (digit), gimyai劇迷/ppnix (lowercase), then 繁中 names
    // in registry order; advanced sources follow in the same order.
    expect(store.sourceOrder.take(8), [
      'fourkvm',
      'gimyai',
      'ppnix',
      'hongguo',
      'hanxiaoquan',
      'duoduo',
      'ikanbot',
      'kkys',
    ]);
  });

  test('reorder persists and rejects junk', () async {
    final store = await create();
    final order = store.sourceOrder;
    final moved = [...order];
    moved.remove('kkys');
    moved.insert(1, 'kkys');
    await store.setSourceOrder(moved);
    expect(store.sourceOrder, moved);
    await expectLater(
      store.setSourceOrder(['kkys', 'kkys']),
      throwsStateError,
    );
  });

  test('old snapshot with pinnedSources loads and keeps sourceOrder',
      () async {
    final order = [
      'xykk',
      'hongguo',
      'hanxiaoquan',
      'duoduo',
      'ikanbot',
      'fourkvm',
      'kkys',
    ];
    final store = await create({
      LocalSnapshot.storageKey: jsonEncode({
        'version': 1,
        'values': {
          'profiles': jsonEncode([
            LocalProfile(
              id: 'default',
              name: '管理員',
              admin: true,
              salt: '0' * 32,
              pinHash: '1' * 64,
            ).toJson(),
          ]),
          'activeProfile': 'default',
          // Written by builds that still had pinning; must be ignored,
          // not crash the upgrade.
          'pinnedSources': jsonEncode(['xykk']),
          'profile.viewer.pinnedSources': jsonEncode(['kkys']),
          'sourceOrder': jsonEncode(order),
        },
      }),
    });
    expect(store.configurationError, isNull);
    expect(store.sourceOrder.take(7), order);
  });

  test('old backup containing pinnedSources still imports', () async {
    final store = await create();
    final order = store.sourceOrder;
    final backup =
        jsonDecode(await store.exportBackup()) as Map<String, dynamic>;
    backup.remove('integrity');
    final library = (backup['libraries'] as Map)['default'] as Map;
    expect(library.containsKey('pinnedSources'), isFalse);
    library['pinnedSources'] = ['xykk', 'jisuzhuiju'];
    await store.importBackup(jsonEncode(backup));
    expect(store.configurationError, isNull);
    expect(store.sourceOrder, order);
  });

  test('upgrade: full general access profile gains xykk', () async {
    final store = await create({
      'profiles': jsonEncode([
        LocalProfile(
          id: 'default',
          name: '管理員',
          admin: true,
          salt: '0' * 32,
          pinHash: '1' * 64,
        ).toJson(),
        const LocalProfile(
          id: 'viewer',
          name: '普通使用者',
          sources: [
            'hongguo',
            'hanxiaoquan',
            'duoduo',
            'ikanbot',
            'fourkvm',
            'kkys',
          ],
        ).toJson(),
        const LocalProfile(
          id: 'limited',
          name: '受限使用者',
          sources: ['hongguo'],
        ).toJson(),
      ]),
      'activeProfile': 'viewer',
    });
    expect(store.profile.allows('xykk'), isTrue);
    expect(store.allowsSource('xykk'), isTrue);
    expect(store.allowsSource('jisuzhuiju'), isFalse);
  });

  testWidgets(
      'sheet groups 短劇/影視/限制級 in order, 3 chips per row, no description',
      (tester) async {
    final store = await create();
    await tester.binding.setSurfaceSize(const Size(800, 1200));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    Object? result;
    await openSheet(tester, store, onResult: (value) => result = value);

    expect(find.text('全部站源'), findsOneWidget);
    expect(find.text('短劇'), findsOneWidget);
    expect(find.text('影視'), findsOneWidget);
    expect(find.text('正常影視'), findsNothing);
    // Restricted sources are disabled by default: no 限制級 group.
    expect(find.text('限制級'), findsNothing);
    expect(find.text('管理站源'), findsNothing);
    // No pin UI and no description/intro text on chips.
    expect(find.byIcon(Icons.push_pin), findsNothing);
    expect(find.byIcon(Icons.push_pin_outlined), findsNothing);
    for (final site in store.sources) {
      expect(find.text(site.description), findsNothing, reason: site.id);
    }

    // Group order: 全部站源, then 短劇 （紅果 first chip), then 影視.
    final allY = tester.getTopLeft(find.text('全部站源')).dy;
    final shortY = tester.getTopLeft(find.text('短劇')).dy;
    final hongguo = find.byKey(const ValueKey('home-source-choice-hongguo'));
    final normalY = tester.getTopLeft(find.text('影視')).dy;
    expect(allY, lessThan(shortY));
    expect(shortY, lessThan(tester.getTopLeft(hongguo).dy));
    expect(tester.getTopLeft(hongguo).dy, lessThan(normalY));
    // 紅果 is the only 短劇 chip and the first chip overall.
    for (final site in store.sources) {
      if (site.id == 'hongguo') continue;
      final chip = find.byKey(ValueKey('home-source-choice-${site.id}'));
      expect(
        tester.getTopLeft(chip).dy,
        greaterThan(tester.getTopLeft(hongguo).dy),
        reason: site.id,
      );
    }

    // Three chips per row in 影視： default order is 4K影視/gimyai劇迷/
    // ppnix on the first row, then 繁中 names wrap to the next row.
    Offset chipTopLeft(String id) =>
        tester.getTopLeft(find.byKey(ValueKey('home-source-choice-$id')));
    expect(chipTopLeft('fourkvm').dy, chipTopLeft('gimyai').dy);
    expect(chipTopLeft('gimyai').dy, chipTopLeft('ppnix').dy);
    expect(chipTopLeft('hanxiaoquan').dy, greaterThan(chipTopLeft('ppnix').dy));
    expect(chipTopLeft('fourkvm').dx, lessThan(chipTopLeft('gimyai').dx));
    expect(chipTopLeft('gimyai').dx, lessThan(chipTopLeft('ppnix').dx));

    // No search box (Chen removed it); 全部站源 stays fixed at the top.
    expect(
      find.byKey(const ValueKey('source-switcher-search')),
      findsNothing,
    );
    expect(find.text('全部站源'), findsOneWidget);
    expect(
      find.byKey(const ValueKey('home-source-choice-xykk')),
      findsOneWidget,
    );

    await tester.tap(find.byKey(const ValueKey('home-source-choice-xykk')));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 350));
    expect(result, isA<SourceGroup>());
    expect((result! as SourceGroup).id, 'xykk');
  });

  testWidgets(
      'opening focuses the current source chip and scrolls it into view',
      (tester) async {
    final store = await create();
    // Short surface: the last general source starts below the
    // fold; focus must land on it AND bring it on screen so
    // arrow keys continue from there (Chen 2027-01-01: 切換到
    // xo 後焦點直接到 xo，不要上下找位置）.
    await tester.binding.setSurfaceSize(const Size(800, 500));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    final selectedId = store.sources.last.id;
    await openSheet(tester, store, selectedId: selectedId);
    await tester.pump(const Duration(milliseconds: 400));

    final primary = tester.binding.focusManager.primaryFocus;
    expect(primary?.debugLabel, 'source-switcher-$selectedId');
    final chip = find.byKey(ValueKey('home-source-choice-$selectedId'));
    final rect = tester.getRect(chip);
    expect(rect.top, greaterThanOrEqualTo(0));
    expect(rect.bottom, lessThanOrEqualTo(500));

    // Arrow up moves from the current source, not from the top.
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
    await tester.pump();
    expect(
      tester.binding.focusManager.primaryFocus?.debugLabel,
      isNot('source-switcher-all'),
    );
    expect(
      tester.binding.focusManager.primaryFocus?.debugLabel,
      startsWith('source-switcher-'),
    );
  });

  testWidgets('long-press drag reorders within group and persists',
      (tester) async {
    final store = await create();
    await tester.binding.setSurfaceSize(const Size(800, 1200));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    await openSheet(tester, store);

    final from = find.byKey(const ValueKey('home-source-choice-xykk'));
    final to = find.byKey(const ValueKey('home-source-choice-hanxiaoquan'));
    final gesture = await tester.startGesture(tester.getCenter(from));
    await tester.pump(const Duration(milliseconds: 600));
    await gesture.moveTo(tester.getCenter(to));
    await tester.pump();
    await gesture.up();
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 350));

    final order = store.sourceOrder;
    expect(order.indexOf('xykk'), lessThan(order.indexOf('hanxiaoquan')));
    expect(
      store.sources.map((site) => site.id).toList().indexOf('xykk'),
      lessThan(store.sources.map((site) => site.id).toList().indexOf('kkys')),
    );
  });
}
