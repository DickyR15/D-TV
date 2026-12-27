import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/detail_screen.dart';
import 'package:hgtv/episode_browser.dart';
import 'package:hgtv/local_store.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/playback_preferences.dart';
import 'package:hgtv/playback_settings_screen.dart';
import 'package:hgtv/player_interactions.dart';

import 'fixtures.dart';

List<Episode> numberedEpisodes(int count) => [
  for (var i = 1; i <= count; i++)
    Episode({'id': '$i', 'title': '第$i集', 'currentEpisode': i}, i),
];

class _EpisodeRepository extends FixtureRepository {
  _EpisodeRepository(this.episodeList);

  final List<Episode> episodeList;

  @override
  Future<DramaDetail> detail(Drama drama) async {
    detailCalls++;
    return DramaDetail(drama, episodeList);
  }

  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';

  @override
  Future<List<DramaSeason>> seasons(Drama drama) async => const [];
}

/// Mirrors how DetailScreen drives EpisodeBrowser: display-ordered
/// list in, tapped display index mapped back to playback order.
class _OrderHarness extends StatefulWidget {
  const _OrderHarness({required this.episodes, required this.onPlay});

  final List<Episode> episodes;
  final ValueChanged<int> onPlay;

  @override
  State<_OrderHarness> createState() => _OrderHarnessState();
}

class _OrderHarnessState extends State<_OrderHarness> {
  bool _reversed = false;

  @override
  Widget build(BuildContext context) => EpisodeBrowser(
    episodes: orderedEpisodes(widget.episodes, reversed: _reversed),
    currentNumber: 40,
    reversedOrder: _reversed,
    onToggleOrder: () => setState(() => _reversed = !_reversed),
    onSelected: (index) => widget.onPlay(
      episodeOriginalIndex(
        index,
        length: widget.episodes.length,
        reversed: _reversed,
      ),
    ),
  );
}

Widget detailApp({
  required Drama drama,
  required FixtureRepository repository,
  required LocalStore store,
  bool television = false,
}) {
  return AppLayout(
    television: television,
    formFactor: television ? FormFactor.television : FormFactor.phone,
    child: MaterialApp(
      home: DetailScreen(drama: drama, repository: repository, store: store),
    ),
  );
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('episode order helpers', () {
    test('orderedEpisodes reverses only when asked', () {
      final episodes = numberedEpisodes(5);
      expect(
        orderedEpisodes(episodes, reversed: false).map((e) => e.number),
        [1, 2, 3, 4, 5],
      );
      expect(
        orderedEpisodes(episodes, reversed: true).map((e) => e.number),
        [5, 4, 3, 2, 1],
      );
      // Original list untouched: playback order never changes.
      expect(episodes.map((e) => e.number), [1, 2, 3, 4, 5]);
    });

    test('display/original index mapping round-trips', () {
      for (final reversed in [false, true]) {
        for (var i = 0; i < 65; i++) {
          final display = episodeDisplayIndex(
            i,
            length: 65,
            reversed: reversed,
          );
          expect(
            episodeOriginalIndex(display, length: 65, reversed: reversed),
            i,
          );
        }
      }
      expect(episodeOriginalIndex(0, length: 65, reversed: true), 64);
      expect(episodeDisplayIndex(64, length: 65, reversed: true), 0);
    });

    test('segment labels descend in reverse order', () {
      final display = orderedEpisodes(numberedEpisodes(65), reversed: true);
      expect(episodeSegmentLabel(display, 0), '65-36');
      expect(episodeSegmentLabel(display, 1), '35-6');
      expect(episodeSegmentLabel(display, 2), '5-1');
    });

    test('date episodes reverse with identifiable labels', () {
      final episodes = [
        Episode({'title': '20260905上', 'currentEpisode': 1}, 1),
        Episode({'title': '20260912上', 'currentEpisode': 2}, 2),
        Episode({'title': '20260919加更', 'currentEpisode': 3}, 3),
      ];
      final display = orderedEpisodes(episodes, reversed: true);
      expect(episodeButtonLabels(display), ['09/19 加更', '09/12 上', '09/05 上']);
    });
  });

  group('seek seconds and episode order preferences', () {
    test('defaults preserve current behavior', () {
      const preferences = PlaybackPreferences();
      expect(preferences.seekSeconds, isNull);
      expect(preferences.episodeReverseOrder, isFalse);
      expect(
        PlaybackPreferences.fromJson(const {}).seekSeconds,
        isNull,
      );
    });

    test('values round-trip and invalid seek degrades to default', () {
      final saved = const PlaybackPreferences(
        seekSeconds: 15,
        episodeReverseOrder: true,
      );
      final restored = PlaybackPreferences.fromJson(saved.toJson());
      expect(restored.seekSeconds, 15);
      expect(restored.episodeReverseOrder, isTrue);
      expect(
        PlaybackPreferences.fromJson(const {'seekSeconds': 7}).seekSeconds,
        isNull,
      );
      expect(
        PlaybackPreferences.fromJson(const {'seekSeconds': '15'}).seekSeconds,
        isNull,
      );
    });

    test('copyWith can set, keep and clear the seek step', () {
      final set = const PlaybackPreferences().copyWith(seekSeconds: 30);
      expect(set.seekSeconds, 30);
      expect(set.copyWith(speed: 1.5).seekSeconds, 30);
      expect(set.copyWith(seekSeconds: null).seekSeconds, isNull);
      expect(
        set.copyWith(episodeReverseOrder: true).episodeReverseOrder,
        isTrue,
      );
    });

    test('setting replaces both legacy steps, default keeps the split', () {
      // Shipped split: direction keys 5s, J/L and TV remote 10s.
      expect(resolvePlayerSeekSeconds(null, 5), 5);
      expect(resolvePlayerSeekSeconds(null, 10), 10);
      for (final seconds in playbackSeekSecondsOptions) {
        expect(resolvePlayerSeekSeconds(seconds, 5), seconds);
        expect(resolvePlayerSeekSeconds(seconds, 10), seconds);
      }
      expect(resolvePlayerSeekSeconds(7, 5), 5);
    });
  });

  group('player time display', () {
    test('tap cycles duration, remaining, end clock', () {
      var mode = PlayerTimeDisplayMode.duration;
      mode = nextPlayerTimeDisplayMode(mode);
      expect(mode, PlayerTimeDisplayMode.remaining);
      mode = nextPlayerTimeDisplayMode(mode);
      expect(mode, PlayerTimeDisplayMode.endClock);
      mode = nextPlayerTimeDisplayMode(mode);
      expect(mode, PlayerTimeDisplayMode.duration);
    });

    test('labels for duration, remaining and end clock', () {
      final now = DateTime(2026, 12, 27, 22, 30);
      const position = Duration(minutes: 32, seconds: 26);
      const duration = Duration(minutes: 45);
      expect(
        playerTimeDisplayLabel(
          PlayerTimeDisplayMode.duration,
          position: position,
          duration: duration,
          now: now,
        ),
        '45:00',
      );
      expect(
        playerTimeDisplayLabel(
          PlayerTimeDisplayMode.remaining,
          position: position,
          duration: duration,
          now: now,
        ),
        '-12:34',
      );
      expect(
        playerTimeDisplayLabel(
          PlayerTimeDisplayMode.endClock,
          position: position,
          duration: duration,
          now: now,
        ),
        '結束 22:42',
      );
      // 2x playback halves the wall-clock wait.
      expect(
        playerTimeDisplayLabel(
          PlayerTimeDisplayMode.endClock,
          position: position,
          duration: duration,
          now: now,
          speed: 2,
        ),
        '結束 22:36',
      );
    });

    test('end clock after midnight and edge cases', () {
      expect(
        playerTimeDisplayLabel(
          PlayerTimeDisplayMode.endClock,
          position: Duration.zero,
          duration: const Duration(minutes: 20),
          now: DateTime(2026, 12, 27, 23, 50),
        ),
        '明日 00:10 結束',
      );
      expect(
        playerTimeDisplayLabel(
          PlayerTimeDisplayMode.remaining,
          position: const Duration(minutes: 50),
          duration: const Duration(minutes: 45),
          now: DateTime(2026, 12, 27),
        ),
        '-0:00',
      );
      expect(
        playerTimeDisplayLabel(
          PlayerTimeDisplayMode.remaining,
          position: Duration.zero,
          duration: Duration.zero,
          now: DateTime(2026, 12, 27),
        ),
        '0:00',
      );
    });
  });

  testWidgets('browser toggle: segments descend, current stays, tap maps', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1920, 1080);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    int? played;
    await tester.pumpWidget(
      AppLayout(
        television: true,
        formFactor: FormFactor.television,
        child: MaterialApp(
          home: Scaffold(
            body: _OrderHarness(
              episodes: numberedEpisodes(65),
              onPlay: (index) => played = index,
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    // 正序： segment containing current episode 40 is shown.
    expect(find.text('正序'), findsOneWidget);
    expect(find.text('31-60'), findsOneWidget);
    expect(find.byKey(const ValueKey('episode-40')), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('episode-order-toggle')));
    await tester.pumpAndSettle();

    // 倒序： chips descend and episode 40 is still on screen
    // (first segment 65-36), latest episode first in the grid.
    expect(find.text('倒序'), findsOneWidget);
    expect(find.text('65-36'), findsOneWidget);
    expect(find.text('35-6'), findsOneWidget);
    expect(find.text('5-1'), findsOneWidget);
    expect(find.byKey(const ValueKey('episode-40')), findsOneWidget);
    final first = tester.getTopLeft(
      find.byKey(const ValueKey('episode-65')),
    );
    final later = tester.getTopLeft(
      find.byKey(const ValueKey('episode-36')),
    );
    expect(first.dy < later.dy || first.dx < later.dx, isTrue);

    // Tapping the first (latest) episode plays original index 64.
    await tester.tap(find.byKey(const ValueKey('episode-65')));
    await tester.pumpAndSettle();
    expect(played, 64);

    // TV focus: the toggle stays focusable and Enter switches back.
    Focus.of(tester.element(find.text('倒序'))).requestFocus();
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(find.text('正序'), findsOneWidget);
    expect(find.text('31-60'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('detail toggle persists and survives reopening (phone)', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    const drama = Drama(
      id: 'kkys:order-phone',
      source: 'kkys',
      title: '排序測試劇',
      episodes: 65,
    );
    final repository = _EpisodeRepository(numberedEpisodes(65));

    tester.view.physicalSize = const Size(390, 844);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    await tester.pumpWidget(
      detailApp(drama: drama, repository: repository, store: store),
    );
    await tester.pumpAndSettle();
    expect(find.text('正序'), findsOneWidget);
    expect(find.text('1-30'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('episode-order-toggle')));
    await tester.pumpAndSettle();
    expect(store.playbackPreferences.episodeReverseOrder, isTrue);
    expect(find.text('倒序'), findsOneWidget);
    expect(find.text('65-36'), findsOneWidget);
    expect(tester.takeException(), isNull);

    // Reopen the detail page: still 倒序 without touching the toggle.
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pumpWidget(
      detailApp(drama: drama, repository: repository, store: store),
    );
    await tester.pumpAndSettle();
    expect(find.text('倒序'), findsOneWidget);
    expect(find.text('65-36'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('detail date episodes show newest first when reversed', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({
      'playback': '{"episodeReverseOrder":true}',
    });
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    const drama = Drama(
      id: 'kkys:order-dates',
      source: 'kkys',
      title: '日期綜藝',
      episodes: 3,
    );
    final repository = _EpisodeRepository([
      Episode({'title': '20260905上', 'currentEpisode': 1}, 1),
      Episode({'title': '20260912上', 'currentEpisode': 2}, 2),
      Episode({'title': '20260919加更', 'currentEpisode': 3}, 3),
    ]);

    await tester.pumpWidget(
      detailApp(drama: drama, repository: repository, store: store),
    );
    await tester.pumpAndSettle();

    expect(find.text('倒序'), findsOneWidget);
    final newest = tester.getTopLeft(find.text('09/19 加更'));
    final oldest = tester.getTopLeft(find.text('09/05 上'));
    expect(newest.dy < oldest.dy || newest.dx < oldest.dx, isTrue);
    expect(tester.takeException(), isNull);
  });

  testWidgets('seek seconds setting persists and can return to default', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);

    await tester.pumpWidget(
      MaterialApp(
        home: AppLayout(
          television: false,
          formFactor: FormFactor.window,
          child: PlaybackSettingsScreen(
            store: store,
            portraitBlurSupported: true,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    final finder = find.byKey(const ValueKey('playback-seek-seconds'));
    expect(finder, findsOneWidget);
    expect(store.playbackPreferences.seekSeconds, isNull);

    await tester.ensureVisible(finder);
    await tester.tap(finder);
    await tester.pumpAndSettle();
    await tester.tap(find.text('15 秒').last);
    await tester.pumpAndSettle();
    expect(store.playbackPreferences.seekSeconds, 15);

    await tester.tap(finder);
    await tester.pumpAndSettle();
    await tester.tap(find.text('預設（方向鍵 5 秒／J、L、電視 10 秒）').last);
    await tester.pumpAndSettle();
    expect(store.playbackPreferences.seekSeconds, isNull);
    expect(tester.takeException(), isNull);
  });
}
