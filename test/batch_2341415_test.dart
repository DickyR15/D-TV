import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/models.dart';
import 'package:hgtv/saved_library.dart';
import 'package:hgtv/source_management_screen.dart';
import 'package:hgtv/tmdb_cast.dart';

import 'fixtures.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('item2: cast tap reports the original actor name', (
    tester,
  ) async {
    String? tapped;
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: TmdbCastRow(
            cast: const [TmdbCastMember(name: '钱文青', character: '南宫婉')],
            onActorTap: (name) => tapped = name,
          ),
        ),
      ),
    );
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('tmdb-cast-钱文青')));
    await tester.pump();
    expect(tapped, '钱文青');
  });

  testWidgets('item3: saved search/filter/progress/remaining', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    const a = Drama(
      id: 'kkys:1',
      source: 'kkys',
      title: '星河長明',
      episodes: 10,
    );
    const b = Drama(
      id: 'duoduo:2',
      source: 'duoduo',
      title: '山海食堂',
      episodes: 8,
    );
    await store.toggleFavorite(a);
    await store.toggleFavorite(b);
    await store.saveWatch(
      WatchEntry(
        drama: a,
        episode: 4,
        position: 300,
        duration: 600,
        updatedAt: DateTime(2026, 12, 28),
      ),
    );
    final repository = FixtureRepository();
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SavedLibrary(
            repository: repository,
            store: store,
            history: false,
            onOpen: (_) {},
            onContinue: (_) {},
          ),
        ),
      ),
    );
    await tester.pump();
    expect(find.textContaining('還剩 6 集'), findsOneWidget);
    expect(
      find.byKey(const ValueKey('drama-tile-progress')),
      findsOneWidget,
    );
    // Search narrows to one work.
    await tester.enterText(
      find.byKey(const ValueKey('saved-library-search')),
      '山海',
    );
    await tester.pump();
    expect(find.text('山海食堂'), findsOneWidget);
    expect(find.text('星河長明'), findsNothing);
    // Clear search, filter by source chip.
    await tester.enterText(
      find.byKey(const ValueKey('saved-library-search')),
      '',
    );
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('saved-source-kkys')));
    await tester.pump();
    expect(find.text('星河長明'), findsOneWidget);
    expect(find.text('山海食堂'), findsNothing);
  });

  testWidgets('item4: source search, batch toggle, enabled count', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    await store.saveProfile(
      id: 'default',
      name: '管理員',
      sources: const [],
      download: true,
      pin: 'source-pass-123',
    );
    await tester.pumpWidget(
      MaterialApp(home: SourceManagementScreen(store: store)),
    );
    await tester.pump();
    expect(find.textContaining('已啟用 11/11'), findsOneWidget);
    // Search narrows the general list.
    await tester.enterText(
      find.byKey(const ValueKey('source-management-search')),
      '紅果',
    );
    await tester.pump();
    expect(find.text('紅果'), findsWidgets);
    expect(find.text('楓林網'), findsNothing);
    // Batch-disable the filtered result only.
    await tester.tap(find.byKey(const ValueKey('general-disable-all')));
    await tester.pumpAndSettle();
    expect(store.sourceEnabled('hongguo'), isFalse);
    expect(store.sourceEnabled('maple'), isTrue);
    // Batch-enable restores it.
    await tester.tap(find.byKey(const ValueKey('general-enable-all')));
    await tester.pumpAndSettle();
    expect(store.sourceEnabled('hongguo'), isTrue);
    expect(find.byKey(const ValueKey('general-restore-order')), findsOneWidget);
  });

  test('item4: batch store API rejects restricted while locked', () async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    await store.saveProfile(
      id: 'default',
      name: '管理員',
      sources: const [],
      download: true,
      pin: 'source-pass-123',
    );
    await expectLater(
      store.setSourcesEnabled({'jable': true}),
      throwsA(isA<StateError>()),
    );
    await store.setSourcesEnabled({'hongguo': false, 'maple': false});
    expect(store.sourceEnabled('hongguo'), isFalse);
    expect(store.sourceEnabled('maple'), isFalse);
  });
}
