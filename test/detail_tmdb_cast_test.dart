import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/detail_screen.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/tmdb_cast.dart';

import 'fixtures.dart';

class _CastFixtureRepository extends FixtureRepository {
  _CastFixtureRepository({required this.episodeCount, this.castMembers = const []});

  final int episodeCount;
  final List<TmdbCastMember> castMembers;
  int castCalls = 0;

  @override
  Future<DramaDetail> detail(Drama drama) async {
    detailCalls++;
    return DramaDetail(drama, [
      for (var i = 1; i <= episodeCount; i++)
        Episode({'id': '$i', 'title': '第$i集', 'currentEpisode': i}, i),
    ]);
  }

  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';

  @override
  Future<CastResult> tmdbCast(Drama drama) async {
    castCalls++;
    return CastResult(castMembers, 'tmdb');
  }
}

Future<void> _pumpDetail(
  WidgetTester tester, {
  required Drama drama,
  required _CastFixtureRepository repository,
  bool television = true,
}) async {
  SharedPreferences.setMockInitialValues({});
  final store = testStore(await SharedPreferences.getInstance());
  addTearDown(store.dispose);
  tester.view.physicalSize = const Size(1920, 1080);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
  await tester.pumpWidget(
    AppLayout(
      television: television,
      formFactor: television ? FormFactor.television : FormFactor.phone,
      child: MaterialApp(
        home: DetailScreen(drama: drama, repository: repository, store: store),
      ),
    ),
  );
  await tester.pumpAndSettle();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  const fanren = Drama(
    id: 'fourkvm:fanren',
    source: 'fourkvm',
    title: '凡人修仙傳',
    category: '動漫',
    episodes: 204,
    tags: ['2020'],
  );

  testWidgets('general source detail shows TMDB cast row and segment chips', (
    tester,
  ) async {
    final repository = _CastFixtureRepository(
      episodeCount: 204,
      castMembers: const [
        TmdbCastMember(name: '錢文青', character: '南宮婉'),
        TmdbCastMember(name: '楊天翔', character: '韓立'),
      ],
    );
    await _pumpDetail(tester, drama: fanren, repository: repository);

    expect(repository.castCalls, 1);
    expect(find.text('主演陣容'), findsOneWidget);
    expect(find.text('錢'), findsOneWidget);
    expect(find.text('錢文青'), findsOneWidget);
    expect(
      find.textContaining('not endorsed or certified by TMDB'),
      findsOneWidget,
    );
    // Segment chips with only the first 30 episodes below.
    expect(find.text('1-30'), findsOneWidget);
    expect(find.text('181-204'), findsOneWidget);
    expect(find.byKey(const ValueKey('episode-30')), findsOneWidget);
    expect(find.byKey(const ValueKey('episode-31')), findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets('no cast (unconfigured/no match) hides row, detail intact', (
    tester,
  ) async {
    final repository = _CastFixtureRepository(episodeCount: 45);
    await _pumpDetail(tester, drama: fanren, repository: repository);

    expect(repository.castCalls, 1);
    expect(find.text('主演陣容'), findsNothing);
    expect(find.text('1-30'), findsOneWidget);
    expect(find.text('31-45'), findsOneWidget);
    expect(find.byKey(const ValueKey('episode-1')), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('Hongguo detail never queries TMDB and does not regress', (
    tester,
  ) async {
    const hongguo = Drama(
      id: 'hongguo:100',
      source: 'hongguo',
      title: '測試短劇',
      episodes: 80,
    );
    final repository = _CastFixtureRepository(
      episodeCount: 80,
      castMembers: const [TmdbCastMember(name: '不應出現')],
    );
    await _pumpDetail(tester, drama: hongguo, repository: repository);

    expect(repository.castCalls, 0);
    expect(find.text('主演陣容'), findsNothing);
    expect(find.text('不應出現'), findsNothing);
    expect(find.text('1-30'), findsOneWidget);
    expect(find.byKey(const ValueKey('episode-1')), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('cast row present hides the left 主演 string', (tester) async {
    const drama = Drama(
      id: 'fourkvm:zise',
      source: 'fourkvm',
      title: '紫色大麗花',
      episodes: 12,
      tags: ['2026', '劇情', '主演：賈靜雯/陳靖可/趙志偉'],
    );
    final repository = _CastFixtureRepository(
      episodeCount: 12,
      castMembers: const [
        TmdbCastMember(name: '賈靜雯', character: 'Xin Lihua'),
        TmdbCastMember(name: '陳靖可', character: 'Qiu Yue'),
      ],
    );
    await _pumpDetail(tester, drama: drama, repository: repository);

    expect(find.text('主演陣容'), findsOneWidget);
    expect(find.textContaining('主演：'), findsNothing);
    expect(find.text('劇情'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('no cast row keeps the left 主演 string', (tester) async {
    // Hongguo never gets the cast row, so its 主演 tag is the only
    // cast display and must stay.
    const drama = Drama(
      id: 'hongguo:200',
      source: 'hongguo',
      title: '測試短劇',
      episodes: 12,
      tags: ['主演：甲演員/乙演員'],
    );
    final repository = _CastFixtureRepository(episodeCount: 12);
    await _pumpDetail(tester, drama: drama, repository: repository);

    expect(find.text('主演陣容'), findsNothing);
    expect(find.text('主演：甲演員/乙演員'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  test('detailVisibleTags hides cast tag only when row visible', () {
    const tags = ['2026', '主演：甲演員/乙演員'];
    expect(detailVisibleTags(tags), tags);
    expect(detailVisibleTags(tags, castRowVisible: true), ['2026']);
    // Single-name cast tag follows the same rule.
    expect(detailVisibleTags(['主演：甲演員']), ['主演：甲演員']);
    expect(
      detailVisibleTags(['主演：甲演員'], castRowVisible: true),
      isEmpty,
    );
  });

  testWidgets('maximized window detail uses the width, not centre only', (
    tester,
  ) async {
    final repository = _CastFixtureRepository(episodeCount: 12);
    await _pumpDetail(tester, drama: fanren, repository: repository);
    // 1920-wide window: the old 1200 cap left the detail centred
    // with empty sides (Chen 2026-12-31).
    final overview = tester.getRect(
      find.byKey(const ValueKey('tv-detail-synopsis-scroll')),
    );
    expect(overview.left, lessThan(200));
    expect(tester.takeException(), isNull);
  });

  testWidgets('phone detail shows cast and chips above the episode grid', (
    tester,
  ) async {
    final repository = _CastFixtureRepository(
      episodeCount: 65,
      castMembers: const [TmdbCastMember(name: '錢文青', character: '南宮婉')],
    );
    await _pumpDetail(
      tester,
      drama: fanren,
      repository: repository,
      television: false,
    );

    expect(find.text('主演陣容'), findsOneWidget);
    expect(find.text('1-30'), findsOneWidget);
    expect(find.text('61-65'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('episode-segment-2')));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('episode-61')), findsOneWidget);
    expect(find.byKey(const ValueKey('episode-1')), findsNothing);
    expect(tester.takeException(), isNull);
  });
}
