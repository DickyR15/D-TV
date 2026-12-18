import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/local_profiles.dart';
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

  test('content kinds follow the switcher grouping', () {
    SourceContentKind kind(String id) => SourceSite.byId(id).contentKind;
    for (final id in ['hongguo', 'huangdou', 'huangju', 'yeguo', 'huangguoai']) {
      expect(kind(id), SourceContentKind.shortDrama, reason: id);
    }
    for (final id in [
      'hanxiaoquan',
      'duoduo',
      'ikanbot',
      'fourkvm',
      'kkys',
      'jisuzhuiju',
      'xykk',
      'dsd',
      'huangguo-video',
    ]) {
      expect(kind(id), SourceContentKind.normal, reason: id);
    }
    for (final id in ['missav', 'ppp', 'madou', 'chaoliu']) {
      expect(kind(id), SourceContentKind.restricted, reason: id);
    }
  });

  test('source order seed preserves registry then advanced order', () async {
    final store = await create();
    expect(store.sourceOrder.take(8), [
      'hongguo',
      'hanxiaoquan',
      'duoduo',
      'ikanbot',
      'fourkvm',
      'kkys',
      'jisuzhuiju',
      'xykk',
    ]);
    expect(store.pinnedSources, isEmpty);
  });

  test('pin moves source to its group top and persists per profile', () async {
    final store = await create();
    await store.setSourcePinned('xykk', true);
    expect(store.isSourcePinned('xykk'), isTrue);
    // xykk is 正常影視: it now leads that group in the full order,
    // ahead of hanxiaoquan but after the short-drama hongguo seed slot.
    final order = store.sourceOrder;
    expect(order.indexOf('xykk'), lessThan(order.indexOf('hanxiaoquan')));
    expect(
      store.sources.map((site) => site.id).toList().indexOf('xykk'),
      lessThan(store.sources.map((site) => site.id).toList().indexOf('kkys')),
    );
    await store.setSourcePinned('xykk', false);
    expect(store.isSourcePinned('xykk'), isFalse);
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
            'jisuzhuiju',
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
  });

  testWidgets('sheet groups sources, searches, and hides manage for non-admin', (
    tester,
  ) async {
    final store = await create();
    await tester.binding.setSurfaceSize(const Size(800, 1200));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    Object? result;
    await tester.pumpWidget(
      MaterialApp(
        home: AppLayout(
          television: false,
          formFactor: FormFactor.phone,
          child: Builder(
            builder: (context) => Scaffold(
              body: TextButton(
                onPressed: () async {
                  result = await showSourceSwitcherSheet(
                    context,
                    store: store,
                    selectedId: 'kkys',
                    canManage: false,
                  );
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

    expect(find.text('全部站源'), findsOneWidget);
    expect(find.text('正常影視'), findsOneWidget);
    expect(find.text('短劇'), findsOneWidget);
    // Restricted sources are disabled by default: no 限制級 group.
    expect(find.text('限制級'), findsNothing);
    expect(find.text('管理站源'), findsNothing);
    expect(
      find.byKey(const ValueKey('home-source-choice-xykk')),
      findsOneWidget,
    );

    await tester.enterText(
      find.byKey(const ValueKey('source-switcher-search')),
      '小鴨',
    );
    await tester.pump();
    expect(
      find.byKey(const ValueKey('home-source-choice-xykk')),
      findsOneWidget,
    );
    expect(
      find.byKey(const ValueKey('home-source-choice-kkys')),
      findsNothing,
    );
    // 全部站源 stays fixed only outside search.
    expect(find.text('全部站源'), findsNothing);

    await tester.tap(find.byKey(const ValueKey('home-source-choice-xykk')));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 350));
    expect(result, isA<SourceGroup>());
    expect((result! as SourceGroup).id, 'xykk');
  });
}
