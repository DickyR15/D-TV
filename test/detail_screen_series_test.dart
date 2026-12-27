import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/core_bridge.dart';
import 'package:hgtv/detail_screen.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/remote_widgets.dart';

import 'fixtures.dart';

class _SeriesFixtureRepository extends FixtureRepository {
  _SeriesFixtureRepository(this.seasonRows, {this.episodes = const []});

  final List<DramaSeason> seasonRows;
  final List<Episode> episodes;
  String lastDetailId = '';
  Completer<void>? detailGate;

  @override
  Future<DramaDetail> detail(Drama drama) async {
    detailCalls++;
    lastDetailId = drama.id;
    final gate = detailGate;
    if (gate != null) await gate.future;
    return DramaDetail(drama, episodes);
  }

  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';

  @override
  Future<List<DramaSeason>> seasons(Drama drama) async => seasonRows;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('Ikanbot movie merge folds stale track count to one work', () {
    const cached = Drama(
      id: 'ikanbot:movie-1',
      source: 'ikanbot',
      title: '電影測試',
      episodes: 31,
      episodesVerified: true,
      category: '電影',
    );
    const fresh = Drama(
      id: 'ikanbot:movie-1',
      source: 'ikanbot',
      title: '電影測試',
      category: '電影',
    );
    final merged = cached.merge(fresh);
    // 31 was selectable tracks, not episodes: one movie work.
    expect(merged.episodes, 1);
    expect(merged.episodesVerified, isTrue);
  });

  testWidgets(
    'Ikanbot movie choices use source labels instead of episode numbers',
    (tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    const movie = Drama(
      id: 'ikanbot:movie-ui-test',
      source: 'ikanbot',
      title: '測試電影',
      category: '電影',
      episodes: 31,
    );
      final repository = _SeriesFixtureRepository(
        const [],
        episodes: [
      Episode({'title': '國語版', 'currentEpisode': 1}, 1),
      Episode({'title': '日語版', 'currentEpisode': 2}, 2),
      Episode({'title': '片源 2（來源乙）', 'currentEpisode': 3}, 3),
        ],
      );
    await tester.pumpWidget(
      AppLayout(
        television: false,
        formFactor: FormFactor.phone,
        child: MaterialApp(
            home: DetailScreen(
              drama: movie,
              repository: repository,
              store: store,
            ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('片源 · 3 個選項'), findsOneWidget);
    expect(find.text('國語版'), findsOneWidget);
    expect(find.text('日語版'), findsOneWidget);
    expect(find.text('片源 2（來源乙）'), findsOneWidget);
    expect(find.text('選集 · 3 集'), findsNothing);
    expect(find.text('共 31 集'), findsNothing);
    expect(find.text('第 1 集'), findsNothing);
    expect(find.text('播放電影'), findsOneWidget);
    expect(tester.takeException(), isNull);
    },
  );

  testWidgets('kkys language options show labels, not synthetic episodes', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    const movie = Drama(
      id: 'kkys:movie-ui-test',
      source: 'kkys',
      title: '測試電影',
      category: '電影',
    );
    final repository = _SeriesFixtureRepository(
      const [],
      episodes: [
      Episode({'title': '英语版', 'currentEpisode': 1}, 1),
      Episode({'title': '国语版', 'currentEpisode': 2}, 2),
      ],
    );
    await tester.pumpWidget(
      AppLayout(
        television: false,
        formFactor: FormFactor.phone,
        child: MaterialApp(
          home: DetailScreen(
            drama: movie,
            repository: repository,
            store: store,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('片源 · 2 個選項'), findsOneWidget);
    expect(find.text('英語版'), findsOneWidget);
    expect(find.text('國語版'), findsOneWidget);
    expect(find.text('第 1 集'), findsNothing);
    expect(find.text('第 2 集'), findsNothing);
    expect(find.text('選集 · 2 集'), findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets('kkys series numeric titles stay episode numbers', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    const series = Drama(
      id: 'kkys:series-ui-test',
      source: 'kkys',
      title: '測試劇集',
      category: '連續劇',
    );
    final repository = _SeriesFixtureRepository(
      const [],
      episodes: [
      Episode({'title': '1', 'currentEpisode': 1}, 1),
      Episode({'title': '2', 'currentEpisode': 2}, 2),
      Episode({'title': '3', 'currentEpisode': 3}, 3),
      ],
    );
    await tester.pumpWidget(
      AppLayout(
        television: false,
        formFactor: FormFactor.phone,
        child: MaterialApp(
          home: DetailScreen(
            drama: series,
            repository: repository,
            store: store,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.textContaining('選集 · 3 集'), findsOneWidget);
    expect(find.text('片源 · 3 個選項'), findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets(
    'TV can select an upcoming Redfruit season when current season has no episodes',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);

      const currentSeason = Drama(
        id: 'hongguo:1001',
        source: 'hongguo',
        title: '測試系列第一季',
        seriesGroupId: '123456',
      );
      const upcomingSeason = Drama(
        id: 'hongguo:1002',
        source: 'hongguo',
        title: '測試系列第二季',
        seriesGroupId: '123456',
      );
      final repository = _SeriesFixtureRepository([
        const DramaSeason(drama: currentSeason, number: 1, label: '第1季'),
        const DramaSeason(
          drama: upcomingSeason,
          number: 2,
          label: '第2季',
          subtitle: '即將上線',
          upcoming: true,
          playable: false,
        ),
      ]);

      await tester.pumpWidget(
        AppLayout(
          television: true,
          formFactor: FormFactor.television,
          child: MaterialApp(
            home: DetailScreen(
              drama: currentSeason,
              repository: repository,
              store: store,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('系列劇'), findsOneWidget);
      final upcomingChipFinder = find.byKey(
        const ValueKey('official-season-hongguo:1002'),
      );
      expect(upcomingChipFinder, findsOneWidget);
      final upcomingButton = tester.widget<RemoteButton>(upcomingChipFinder);
      expect(upcomingButton.onPressed, isNotNull);
      final currentButton = tester.widget<RemoteButton>(
        find.byKey(const ValueKey('official-season-hongguo:1001')),
      );
      expect(currentButton.focusNode!.hasFocus, isTrue);

      await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
      await tester.pumpAndSettle();
      expect(
        tester.widget<RemoteButton>(upcomingChipFinder).focusNode!.hasFocus,
        isTrue,
      );
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pumpAndSettle();

      expect(repository.lastDetailId, upcomingSeason.id);
      expect(find.widgetWithText(AppBar, '測試系列第二季'), findsOneWidget);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets('TV synopsis can be scrolled with the remote directional keys', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    final longSynopsis = List.filled(100, '這是一段測試劇情簡介。').join();
    final drama = Drama(
      id: 'hongguo:synopsis-test',
      source: 'hongguo',
      title: '簡介捲動測試',
      description: longSynopsis,
      seriesGroupId: 'synopsis-series',
    );
    final repository = _SeriesFixtureRepository(const []);
    tester.view.physicalSize = const Size(1920, 1080);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(
      AppLayout(
        television: true,
        formFactor: FormFactor.television,
        child: MaterialApp(
          home: DetailScreen(
            drama: drama,
            repository: repository,
            store: store,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    final scrollFinder = find.byKey(
      const ValueKey('tv-detail-synopsis-scroll'),
    );
    expect(scrollFinder, findsOneWidget);
    final scroll = tester.widget<SingleChildScrollView>(scrollFinder);
    expect(scroll.controller!.position.maxScrollExtent, greaterThan(0));
    final focus = tester.widget<Focus>(
      find.byKey(const ValueKey('tv-detail-synopsis-focus')),
    );
    focus.focusNode!.requestFocus();
    await tester.pump();
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pumpAndSettle();
    expect(scroll.controller!.offset, greaterThan(0));
    expect(tester.takeException(), isNull);
  });

  testWidgets('TV detail收藏 can be focused and activated with the remote', (
    tester,
  ) async {
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      const drama = Drama(
        id: 'hongguo:favorite-remote-test',
        source: 'hongguo',
        title: '收藏遙控器測試',
        episodes: 1,
      );
      final repository = _SeriesFixtureRepository(
        const [],
        episodes: [
        Episode({'id': '1', 'title': '第1集', 'currentEpisode': 1}, 1),
        ],
      );
      tester.view.physicalSize = const Size(1920, 1080);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      await tester.pumpWidget(
        AppLayout(
          television: true,
          formFactor: FormFactor.television,
          child: MaterialApp(
            home: DetailScreen(
              drama: drama,
              repository: repository,
              store: store,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      final playFinder = find.byKey(const ValueKey('start-play'));
      final favoriteFinder = find.byKey(const ValueKey('favorite-toggle'));
      expect(playFinder, findsOneWidget);
      expect(favoriteFinder, findsOneWidget);
      expect(
        tester.widget<FilledButton>(playFinder).focusNode!.hasPrimaryFocus,
        isTrue,
      );

      // The bottom play action provides a direct D-pad route to 收藏.
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowLeft);
      await tester.pump();
      expect(
        tester.widget<FilledButton>(favoriteFinder).focusNode!.hasPrimaryFocus,
        isTrue,
      );

      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pumpAndSettle();
      expect(store.following(drama.id), isNotNull);
      expect(find.text('取消收藏'), findsOneWidget);
      expect(tester.takeException(), isNull);
  });

  testWidgets('Redfruit seasons appear before the episode list finishes', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    const first = Drama(id: 'hongguo:1001', source: 'hongguo', title: '第一季');
    const second = Drama(id: 'hongguo:1002', source: 'hongguo', title: '第二季');
    final repository = _SeriesFixtureRepository(const [
      DramaSeason(drama: first, number: 1, label: '第1季'),
      DramaSeason(drama: second, number: 2, label: '第2季'),
    ]);
    final gate = Completer<void>();
    repository.detailGate = gate;
    await tester.pumpWidget(
      AppLayout(
        television: true,
        formFactor: FormFactor.television,
        child: MaterialApp(
          home: DetailScreen(
            drama: first,
            repository: repository,
            store: store,
          ),
        ),
      ),
    );
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    expect(gate.isCompleted, isFalse);
    expect(
      find.byKey(const ValueKey('official-season-hongguo:1002')),
      findsOneWidget,
    );
    gate.complete();
    await tester.pumpAndSettle();
    expect(
      find.byKey(const ValueKey('official-season-hongguo:1002')),
      findsOneWidget,
    );
    expect(tester.takeException(), isNull);
  });

  // Chen 2026-12-24 （黃果AI 《合歡宗小弟子》): episode 1 showed "1"
  // and the rest showed episode names. Multi-episode buttons are
  // pure numbers on every source; a single 正片 keeps 正片.
  testWidgets('named multi-episode list shows pure numbers', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    const drama = Drama(
      id: 'kkys:named-eps',
      source: 'kkys',
      title: '合歡宗小弟子',
      category: 'AI 漫劇',
      episodes: 4,
    );
    final repository = _SeriesFixtureRepository(
      const [],
      episodes: [
        Episode({'title': '1', 'currentEpisode': 1}, 1),
        Episode({'title': '劉錚誤闖後山，撞見師姐', 'currentEpisode': 2}, 2),
        Episode({'title': '冷清秋跪請逐出劉錚', 'currentEpisode': 3}, 3),
        Episode({'title': '蘇媚夜闖戒律堂', 'currentEpisode': 4}, 4),
      ],
    );
    tester.view.physicalSize = const Size(1280, 800);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(
      AppLayout(
        television: false,
        formFactor: FormFactor.window,
        child: MaterialApp(
          home: DetailScreen(drama: drama, repository: repository, store: store),
        ),
      ),
    );
    await tester.pumpAndSettle();
    for (final number in [1, 2, 3, 4]) {
      expect(find.text('$number'), findsOneWidget, reason: 'episode $number');
    }
    expect(find.textContaining('劉錚誤闖後山'), findsNothing);
    expect(find.textContaining('冷清秋跪請'), findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets('single 正片 episode keeps 正片 label', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    const drama = Drama(
      id: 'kkys:single-feature',
      source: 'kkys',
      title: '單片測試',
      category: '電影',
      episodes: 1,
    );
    final repository = _SeriesFixtureRepository(
      const [],
      episodes: [Episode({'title': '正片', 'currentEpisode': 1}, 1)],
    );
    await tester.pumpWidget(
      AppLayout(
        television: false,
        formFactor: FormFactor.phone,
        child: MaterialApp(
          home: DetailScreen(drama: drama, repository: repository, store: store),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('正片'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  test('season lookup covers general sources, not restricted ones', () {
    const supported = {
      'hongguo',
      'duoduo',
      'hanxiaoquan',
      'ikanbot',
      'fourkvm',
      'kkys',
      'xykk',
      'nunuyy',
      'ppnix',
      'gimyai',
      'maple',
    };
    for (final id in supported) {
      expect(supportsNativeSeriesSeasons(id), isTrue, reason: id);
    }
    for (final source in SourceSite.knownValues) {
      if (supported.contains(source.id)) continue;
      expect(
        supportsNativeSeriesSeasons(source.id),
        isFalse,
        reason: '${source.name} does not yet have a native season endpoint',
      );
    }
  });
  testWidgets(
    'iKanBot keeps all episodes and hides manual playback-line selection',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      const drama = Drama(
        id: 'ikanbot:1023900',
        source: 'ikanbot',
        title: '愛看多線測試',
        episodes: 3,
      );
      final repository = _SeriesFixtureRepository(
        const [],
        episodes: [
          Episode({
            'id': 'ikanbot:1023900:1',
            'title': '第1集',
            'currentEpisode': 1,
            'playLine': '1080P',
          }, 1),
          Episode({
            'id': 'ikanbot:1023900:2',
            'title': '第2集',
            'currentEpisode': 2,
            'playLine': '720P',
          }, 2),
          Episode({
            'id': 'ikanbot:1023900:3',
            'title': '第3集',
            'currentEpisode': 3,
            'playLine': '480P',
          }, 3),
        ],
      );
      tester.view.physicalSize = const Size(1920, 1080);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      await tester.pumpWidget(
        AppLayout(
          television: true,
          formFactor: FormFactor.television,
          child: MaterialApp(
            home: DetailScreen(
              drama: drama,
              repository: repository,
              store: store,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('播放線路'), findsNothing);
      for (final episode in [1, 2, 3]) {
        expect(
          find.byKey(ValueKey('episode-$episode')),
          findsOneWidget,
          reason: 'episode $episode must remain visible across source lines',
        );
      }
      expect(tester.takeException(), isNull);
    },
  );

  // Chen 2026-12-22 #2979 《來自遠方》: 楓林網 detail showed a
  // manual 播放線路 picker, 左欄共14集 vs 分組12集 and category
  // 電影 beside many episodes. Lines are automatic fallback
  // only: no picker, every episode visible, and the count is
  // the loaded list itself.
  testWidgets(
    'maple hides line picker and keeps count and category consistent',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      const drama = Drama(
        id: 'maple:Ab12',
        source: 'maple',
        sourceId: 'Ab12',
        title: '來自遠方',
        episodes: 14,
        category: '電影',
        cover: 'https://cdn02.kolvod.com/upload/vod/far.jpg',
        tags: ['主演：甲/乙/丙/丁/戊'],
      );
      final repository = _SeriesFixtureRepository(
        const [],
        episodes: [
          for (var episode = 1; episode <= 12; episode++)
            Episode({
              'id': 'maple:Ab12:$episode',
              'title': '第$episode集',
              'currentEpisode': episode,
              'playLine': episode <= 10 ? '速通線路' : '無界線路',
            }, episode),
        ],
      );
      tester.view.physicalSize = const Size(1920, 1080);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      await tester.pumpWidget(
        AppLayout(
          television: true,
          formFactor: FormFactor.television,
          child: MaterialApp(
            home: DetailScreen(
              drama: drama,
              repository: repository,
              store: store,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('播放線路'), findsNothing);
      expect(find.text('速通線路'), findsNothing);
      for (var episode = 1; episode <= 12; episode++) {
        expect(
          find.byKey(ValueKey('episode-$episode')),
          findsOneWidget,
          reason: 'episode $episode must stay visible across lines',
        );
      }
      expect(find.textContaining('共 12 集'), findsWidgets);
      expect(find.textContaining('共 14 集'), findsNothing);
      // Detail metadata shows 電視劇; the title-artwork cover
      // placeholder repeats it as small print while no poster
      // is loaded. The catalog's 電影 must appear nowhere.
      expect(find.text('電視劇'), findsNWidgets(2));
      expect(
        find.descendant(
          of: find.byKey(
            const ValueKey<String>('drama-cover-placeholder'),
          ),
          matching: find.text('電視劇'),
        ),
        findsOneWidget,
      );
      expect(find.text('電影'), findsNothing);
      expect(tester.takeException(), isNull);
    },
  );

  // Chen #2993 (Windows): gimyai劇迷 detail showed a manual
  // 播放線路 picker. Lines are automatic fallback only: no
  // picker, every episode visible even when the per-episode
  // playLine varies by whichever line listed it, and 共N集 is
  // the loaded list itself.
  testWidgets('gimyai hides line picker and keeps every episode', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    const drama = Drama(
      id: 'gimyai:12345',
      source: 'gimyai',
      sourceId: '12345',
      title: '範例劇',
      episodes: 14,
      category: '電視劇',
    );
    final repository = _SeriesFixtureRepository(
      const [],
      episodes: [
        for (var episode = 1; episode <= 12; episode++)
          Episode({
            'id': 'gimyai:12345:$episode',
            'title': '第$episode集',
            'currentEpisode': episode,
            'playLine': episode <= 10 ? '高清雲' : '清晰雲',
            'pageUrl': 'https://gimyai.tw/play/12345-1-$episode.html',
            'playbackVariants': [
              '清晰雲\thttps://gimyai.tw/play/12345-2-$episode.html',
            ],
          }, episode),
      ],
    );
    tester.view.physicalSize = const Size(1920, 1080);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    await tester.pumpWidget(
      AppLayout(
        television: true,
        formFactor: FormFactor.television,
        child: MaterialApp(
          home: DetailScreen(
            drama: drama,
            repository: repository,
            store: store,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('播放線路'), findsNothing);
    expect(find.text('高清雲'), findsNothing);
    expect(find.text('清晰雲'), findsNothing);
    for (var episode = 1; episode <= 12; episode++) {
      expect(
        find.byKey(ValueKey('episode-$episode')),
        findsOneWidget,
        reason: 'episode $episode must stay visible across lines',
      );
    }
    expect(find.textContaining('共 12 集'), findsWidgets);
    expect(find.textContaining('共 14 集'), findsNothing);
    expect(tester.takeException(), isNull);
  });

  test('maple merge: placeholder poster and movie label yield', () {
    const placeholder =
        'https://8maple.st/template/mytheme/statics/img/load.jpg';
    const poster = 'https://cdn02.kolvod.com/upload/vod/far.jpg';
    expect(isPlaceholderCoverUrl(placeholder), isTrue);
    expect(
      isPlaceholderCoverUrl(
        'https://8maple.st/template/mytheme/statics/img/load_f.jpg',
      ),
      isTrue,
    );
    expect(
      isPlaceholderCoverUrl(
        'https://cdn02.kolvod.com/upload/vod/20260101/load.jpg',
      ),
      isFalse,
    );
    const catalog = Drama(
      id: 'maple:Ab12',
      source: 'maple',
      sourceId: 'Ab12',
      title: '來自遠方',
      episodes: 14,
      category: '電影',
      cover: poster,
    );
    const detail = Drama(
      id: 'maple:Ab12',
      source: 'maple',
      sourceId: 'Ab12',
      title: '來自遠方',
      episodes: 12,
      category: '',
      cover: placeholder,
      coverCandidates: [placeholder],
    );
    final merged = catalog.merge(detail);
    expect(merged.cover, poster);
    expect(merged.coverCandidates, isNot(contains(placeholder)));
    expect(merged.episodes, 12);
    expect(merged.category, '電視劇');
    // A single-episode maple movie keeps 電影.
    const movieCatalog = Drama(
      id: 'maple:Mv01',
      source: 'maple',
      sourceId: 'Mv01',
      title: '單片',
      episodes: 1,
      category: '電影',
    );
    const movieDetail = Drama(
      id: 'maple:Mv01',
      source: 'maple',
      sourceId: 'Mv01',
      title: '單片',
      episodes: 1,
      category: '電影',
    );
    expect(movieCatalog.merge(movieDetail).category, '電影');
  });
}
