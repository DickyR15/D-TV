import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/models.dart';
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

  testWidgets('item4: batch toggle, enabled count, no search', (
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
    expect(find.byKey(const ValueKey('source-management-search')), findsNothing);
    // Batch-disable applies to the whole general section.
    await tester.tap(find.byKey(const ValueKey('general-disable-all')));
    await tester.pumpAndSettle();
    expect(store.sourceEnabled('hongguo'), isFalse);
    expect(store.sourceEnabled('maple'), isFalse);
    // Batch-enable restores the section.
    await tester.tap(find.byKey(const ValueKey('general-enable-all')));
    await tester.pumpAndSettle();
    expect(store.sourceEnabled('hongguo'), isTrue);
    expect(store.sourceEnabled('maple'), isTrue);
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
