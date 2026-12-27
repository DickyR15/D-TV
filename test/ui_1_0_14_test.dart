import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:hgtv/episode_browser.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/player_subtitle_layout.dart';

void main() {
  group('player subtitle layout (small window)', () {
    test('minimum-window pane lifts subtitle above the control bar', () {
      // Windows minimum 900x560: non-fullscreen pane is ~320px tall.
      final layout = playerSubtitleLayout(
        paneHeight: 320,
        controlsMayShow: true,
      );
      expect(layout.bottomPadding, playerSubtitleControlClearance);
      expect(layout.bottomPadding, greaterThan(66)); // tool+progress rows
      expect(layout.fontSize, lessThan(32));
      expect(layout.fontSize, greaterThanOrEqualTo(15));
    });

    test('large pane keeps the previous 32px / 24px placement', () {
      final layout = playerSubtitleLayout(
        paneHeight: 1080,
        controlsMayShow: true,
      );
      expect(layout.fontSize, 32);
      expect(layout.bottomPadding, 24);
    });

    test('lift eases monotonically as the pane grows', () {
      var previous = double.infinity;
      for (var height = 320.0; height <= 900; height += 40) {
        final layout = playerSubtitleLayout(
          paneHeight: height,
          controlsMayShow: true,
        );
        expect(layout.bottomPadding, lessThanOrEqualTo(previous));
        previous = layout.bottomPadding;
      }
    });

    test('mini player (no controls) stays near the bottom, font scales', () {
      final layout = playerSubtitleLayout(
        paneHeight: 270,
        controlsMayShow: false,
      );
      expect(layout.bottomPadding, lessThanOrEqualTo(24));
      expect(layout.fontSize, lessThan(32));
    });
  });

  group('default source order 數字→小寫→大寫→繁中', () {
    test('class order and natural order within digit/latin classes', () {
      final sites = [
        const SourceSite('a', '紅果', ''),
        const SourceSite('b', 'MissAV', ''),
        const SourceSite('c', 'ppnix', ''),
        const SourceSite('d', '123AV', ''),
        const SourceSite('e', '4K影視', ''),
        const SourceSite('f', 'gimyai劇迷', ''),
        const SourceSite('g', 'GetAV', ''),
        const SourceSite('h', '可可影視', ''),
        const SourceSite('i', '5lxtv', ''),
      ];
      expect(sortedByDefaultSourceOrder(sites).map((site) => site.name), [
        '4K影視',
        '5lxtv',
        '123AV',
        'gimyai劇迷',
        'ppnix',
        'GetAV',
        'MissAV',
        '紅果',
        '可可影視',
      ]);
    });

    test('primary registry defaults to digit, lowercase, then 繁中', () {
      final names = sortedByDefaultSourceOrder(
        SourceSite.primaryValues,
      ).map((site) => site.name).toList();
      expect(names.first, '4K影視');
      expect(names[1], 'gimyai劇迷');
      expect(names[2], 'ppnix');
      // Chinese-led names keep registry order after the latin classes.
      expect(names.sublist(3), [
        '紅果',
        '韓小圈',
        '多多影視',
        '愛看機器人',
        '可可影視',
        '小鴨看看',
        '努努影院',
        '楓林網',
      ]);
    });

    test('restricted registry defaults across all four classes', () {
      final names = sortedByDefaultSourceOrder(
        SourceSite.restrictedValues,
      ).map((site) => site.name).toList();
      final digitEnd = names.indexWhere(
        (name) => !RegExp(r'^\d').hasMatch(name),
      );
      final lowerEnd = names.indexWhere(
        (name) => !RegExp(r'^[a-z]').hasMatch(name),
        digitEnd,
      );
      final upperEnd = names.indexWhere(
        (name) => !RegExp(r'^[A-Z]').hasMatch(name),
        lowerEnd,
      );
      expect(digitEnd, greaterThan(0));
      expect(lowerEnd, greaterThan(digitEnd));
      expect(upperEnd, greaterThan(lowerEnd));
      expect(names.sublist(digitEnd, lowerEnd), contains('chaoliu'));
      expect(names.sublist(lowerEnd, upperEnd), contains('Jable'));
      expect(names.sublist(upperEnd), contains('帝果'));
    });
  });

  group('episode segment chips horizontal drag', () {
    List<Episode> manyEpisodes() => [
      for (var i = 1; i <= 600; i++)
        Episode({'id': '$i', 'title': '第$i集', 'currentEpisode': i}, i),
    ];

    Future<void> pumpBar(WidgetTester tester) async {
      tester.view.physicalSize = const Size(500, 300);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: EpisodeRangeBar(
              episodes: manyEpisodes(),
              page: 0,
              onLocate: (_) {},
            ),
          ),
        ),
      );
      await tester.pump();
    }

    ScrollPosition chipPosition(WidgetTester tester) => tester
        .state<ScrollableState>(
          find.descendant(
            of: find.byType(EpisodeRangeBar),
            matching: find.byType(Scrollable),
          ),
        )
        .position;

    testWidgets('mouse drag scrolls the segment row sideways', (tester) async {
      await pumpBar(tester);
      expect(chipPosition(tester).maxScrollExtent, greaterThan(0));
      expect(chipPosition(tester).pixels, 0);
      await tester.drag(
        find.byKey(const ValueKey('episode-segment-0')),
        const Offset(-200, 0),
        kind: PointerDeviceKind.mouse,
      );
      await tester.pumpAndSettle();
      expect(chipPosition(tester).pixels, greaterThan(0));
    });

    testWidgets('mouse wheel over the row scrolls it sideways', (tester) async {
      await pumpBar(tester);
      final center = tester.getCenter(
        find.byKey(const ValueKey('episode-segment-0')),
      );
      await tester.sendEventToBinding(
        PointerScrollEvent(position: center, scrollDelta: const Offset(0, 120)),
      );
      await tester.pump();
      expect(chipPosition(tester).pixels, greaterThan(0));
    });

    testWidgets('touch swipe still scrolls the segment row', (tester) async {
      await pumpBar(tester);
      await tester.drag(
        find.byKey(const ValueKey('episode-segment-0')),
        const Offset(-200, 0),
        kind: PointerDeviceKind.touch,
      );
      await tester.pumpAndSettle();
      expect(chipPosition(tester).pixels, greaterThan(0));
    });
  });
}
