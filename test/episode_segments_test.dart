import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/episode_browser.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/remote_widgets.dart';

List<Episode> episodes(int count) => [
  for (var i = 1; i <= count; i++)
    Episode({'id': '$i', 'title': '第$i集', 'currentEpisode': i}, i),
];

Widget browser(int count, {int? currentNumber, bool television = true}) {
  return AppLayout(
    television: television,
    formFactor: television ? FormFactor.television : FormFactor.phone,
    child: MaterialApp(
      home: Scaffold(
        body: EpisodeBrowser(
          episodes: episodes(count),
          currentNumber: currentNumber,
          onSelected: (_) {},
        ),
      ),
    ),
  );
}

void main() {
  group('segment logic', () {
    test('segment count is ceil(count / 30)', () {
      expect(episodeSegmentCount(0), 0);
      expect(episodeSegmentCount(1), 1);
      expect(episodeSegmentCount(30), 1);
      expect(episodeSegmentCount(31), 2);
      expect(episodeSegmentCount(204), 7);
    });

    test('labels use actual episode numbers, partial last segment', () {
      final list = episodes(204);
      expect(episodeSegmentLabel(list, 0), '1-30');
      expect(episodeSegmentLabel(list, 1), '31-60');
      expect(episodeSegmentLabel(list, 6), '181-204');
      expect(episodeSegmentLabel(episodes(31), 1), '31');
    });

    test('segment for index', () {
      expect(episodeSegmentForIndex(0), 0);
      expect(episodeSegmentForIndex(29), 0);
      expect(episodeSegmentForIndex(30), 1);
      expect(episodeSegmentForIndex(203), 6);
    });
  });

  testWidgets('204 episodes: chips 1-30..181-204, grid shows only 30', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1920, 1080);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(browser(204, currentNumber: 1));
    await tester.pumpAndSettle();

    for (final label in ['1-30', '31-60', '61-90', '181-204']) {
      expect(find.text(label), findsOneWidget, reason: label);
    }
    expect(find.byKey(const ValueKey('episode-1')), findsOneWidget);
    expect(find.byKey(const ValueKey('episode-30')), findsOneWidget);
    expect(find.byKey(const ValueKey('episode-31')), findsNothing);
    expect(find.byType(RemoteEpisodeButton), findsNWidgets(30));

    await tester.tap(find.byKey(const ValueKey('episode-segment-1')));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('episode-1')), findsNothing);
    expect(find.byKey(const ValueKey('episode-31')), findsOneWidget);
    expect(find.byKey(const ValueKey('episode-60')), findsOneWidget);
    expect(find.byKey(const ValueKey('episode-61')), findsNothing);
    expect(find.byType(RemoteEpisodeButton), findsNWidgets(30));
    expect(tester.takeException(), isNull);
  });

  testWidgets('30 or fewer episodes show no segment chips', (tester) async {
    await tester.pumpWidget(browser(30, currentNumber: 1));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('episode-segment-0')), findsNothing);
    expect(find.text('1-30'), findsNothing);
    expect(find.byType(RemoteEpisodeButton), findsNWidgets(30));

    await tester.pumpWidget(browser(12, currentNumber: 1));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('episode-segment-0')), findsNothing);
    expect(find.byType(RemoteEpisodeButton), findsNWidgets(12));
    expect(tester.takeException(), isNull);
  });

  testWidgets('TV remote: focus chip, arrow right, enter switches segment', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1920, 1080);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(browser(204, currentNumber: 1));
    await tester.pumpAndSettle();

    // Focus the first segment chip, as D-pad navigation from the
    // episode grid would land there.
    FocusNode chipFocus(int segment) => tester
        .widget<RemoteTarget>(
          find.byKey(ValueKey('episode-segment-$segment')),
        )
        .focusNode!;
    chipFocus(0).requestFocus();
    await tester.pumpAndSettle();
    expect(chipFocus(0).hasFocus, isTrue);

    await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
    await tester.pumpAndSettle();
    expect(chipFocus(1).hasFocus, isTrue);
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();

    expect(find.byKey(const ValueKey('episode-31')), findsOneWidget);
    expect(find.byKey(const ValueKey('episode-1')), findsNothing);
    // Focus stays on the chip row so the remote can keep browsing
    // segments; arrow down enters the episode grid.
    expect(chipFocus(1).hasFocus, isTrue);
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pumpAndSettle();
    expect(chipFocus(1).hasFocus, isFalse);
    expect(tester.takeException(), isNull);
  });
}
