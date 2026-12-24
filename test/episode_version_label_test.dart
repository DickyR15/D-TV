import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:hgtv/episode_browser.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/remote_widgets.dart';

Episode ep(String title, [int number = 1]) =>
    Episode({'title': title, 'currentEpisode': number}, number);

void main() {
  group('episodeVersionLabel', () {
    test('language/version labels are kept (traditionalized)', () {
      final cases = <String, String>{
        '英語版': '英語版',
        '英语版': '英語版',
        '國語版': '國語版',
        '国语版': '國語版',
        '英語4K版': '英語4K版',
        '粤语版': '粤語版', // uiTraditional keeps 粤
        '日語中字': '日語中字',
        '韓語配音': '韓語配音',
        '雙語版': '雙語版',
        '原聲版': '原聲版',
        '台語版': '台語版',
        '普通話版': '普通話版',
        '英文版': '英文版',
        '字幕版': '字幕版',
      };
      for (final entry in cases.entries) {
        expect(
          episodeVersionLabel(ep(entry.key)),
          entry.value,
          reason: entry.key,
        );
      }
    });

    test('plain episode markers stay numbers', () {
      for (final title in [
        '',
        '1',
        '12',
        '第1集',
        '第12集',
        '第3話',
        '第2期',
        '第5回',
        '正片',
        '全集',
        '1080P',
        '片源 2（來源乙）',
      ]) {
        expect(episodeVersionLabel(ep(title)), isNull, reason: title);
      }
    });

    test('episodesAreVersionOptions requires every episode labelled', () {
      expect(episodesAreVersionOptions([ep('英語版'), ep('國語版', 2)]), isTrue);
      expect(episodesAreVersionOptions([ep('英語版'), ep('第2集', 2)]), isFalse);
      expect(episodesAreVersionOptions(const []), isFalse);
    });

    test('episodeOptionLabel falls back to 第N集', () {
      expect(episodeOptionLabel(ep('英語版')), '英語版');
      expect(episodeOptionLabel(ep('第3集', 3)), '第 3 集');
      expect(episodeOptionLabel(ep('3', 3)), '第 3 集');
    });
  });

  group('episodeDisplayLabel', () {
    test('variety part titles shown, date titles shortened for buttons', () {
      final cases = <String, String>{
        '第1期上': '第1期上',
        '第1期下': '第1期下',
        '加更第1期': '加更第1期',
        '第1期花絮特辑': '第1期花絮特輯',
        '260905回顾特辑': '09/05 回顧特輯',
        '261030直播回放': '10/30 直播回放',
        '第20260905期回顾特辑': '09/05 回顧特輯',
        '第20261010期上': '10/10 上',
        '第20261010期下': '10/10 下',
        '第20261012期加更': '10/12 加更',
        '第20261017期花絮特辑': '10/17 花絮特輯',
        '20261010第1期上': '10/10 第1期上',
        '20260905': '09/05',
        '先导片上': '先導片上',
        '英語版': '英語版',
      };
      for (final entry in cases.entries) {
        expect(
          episodeDisplayLabel(ep(entry.key)),
          entry.value,
          reason: entry.key,
        );
      }
    });

    test('full label keeps the complete date-named title', () {
      expect(episodeFullLabel(ep('第20260905期回顾特辑')), '第20260905期回顧特輯');
      expect(episodeFullLabel(ep('第20261010期上')), '第20261010期上');
      expect(episodeOptionLabel(ep('第20261010期上')), '第20261010期上');
      expect(episodeFullLabel(ep('第3集', 3)), isNull);
    });

    test('plain markers and quality labels stay numbers', () {
      for (final title in ['', '1', '12', '第1集', '第2期', '1080P', '720']) {
        expect(episodeDisplayLabel(ep(title)), isNull, reason: title);
      }
    });

    test('single 正片/全集 keeps its name, not a synthetic number', () {
      expect(episodeDisplayLabel(ep('正片')), '正片');
      expect(episodeDisplayLabel(ep('全集')), '全集');
      expect(episodeFullLabel(ep('正片')), '正片');
      expect(episodeOptionLabel(ep('正片')), '正片');
    });
  });

  group('episodeButtonLabels (Chen 2026-12-24)', () {
    Episode epLine(String title, int number, String line) => Episode({
      'title': title,
      'currentEpisode': number,
      'playLine': line,
    }, number);

    test('multi-episode names become pure numbers （黃果AI shape)', () {
      // Screenshot shape: episode 1 titled "1", the rest episode names.
      final episodes = [
        ep('1', 1),
        ep('劉錚誤闖後山，撞見師姐', 2),
        ep('冷清秋跪請逐出劉錚', 3),
        ep('蘇媚夜闖戒律堂', 4),
      ];
      expect(episodeButtonLabels(episodes), [null, null, null, null]);
      // Raw names survive for tooltip/semantics/playback title.
      expect(episodeFullLabel(episodes[1]), '劉錚誤闖後山，撞見師姐');
      expect(episodeOptionLabel(episodes[1]), '劉錚誤闖後山，撞見師姐');
    });

    test('variety part names without dates become pure numbers', () {
      final episodes = [ep('第1期上', 1), ep('第1期下', 2), ep('第1期加更', 3)];
      expect(episodeButtonLabels(episodes), [null, null, null]);
    });

    test('language/version split shows the language name', () {
      expect(
        episodeButtonLabels([ep('国语版', 1), ep('粤语版', 2), ep('中字版', 3)]),
        ['國語版', '粤語版', '中字版'],
      );
      // A plain 正片 beside language options keeps 正片.
      expect(episodeButtonLabels([ep('正片', 1), ep('國語版', 2)]), [
        '正片',
        '國語版',
      ]);
      expect(episodesAreVersionOptions([ep('正片', 1), ep('國語版', 2)]), isTrue);
      expect(episodesAreVersionOptions([ep('正片', 1)]), isFalse);
    });

    test('merged language routes prefix repeated numbers', () {
      final byTitle = [
        ep('國語第1集', 1),
        ep('粵語第1集', 1),
        ep('國語第2集', 2),
        ep('粵語第2集', 2),
      ];
      expect(episodeButtonLabels(byTitle), ['國語1', '粵語1', '國語2', '粵語2']);
      final byLine = [
        epLine('第1集', 1, '國語線路'),
        epLine('第1集', 1, '粵語線路'),
        epLine('第2集', 2, '中字線路'),
        epLine('第2集', 2, '國語線路'),
      ];
      expect(episodeButtonLabels(byLine), ['國語1', '粵語1', '中字2', '國語2']);
      // Unique numbers on one language line stay pure numbers.
      expect(
        episodeButtonLabels([
          epLine('第1集', 1, '國語線路'),
          epLine('第2集', 2, '國語線路'),
        ]),
        [null, null],
      );
    });

    test('single episode keeps 正片/language/date/name', () {
      expect(episodeButtonLabels([ep('正片')]), ['正片']);
      expect(episodeButtonLabels([ep('国语版')]), ['國語版']);
      expect(episodeButtonLabels([ep('第20261010期上')]), ['10/10 上']);
      expect(episodeButtonLabels([ep('某部電影完整版')]), ['某部電影完整版']);
      expect(episodeButtonLabels([ep('第1集')]), [null]);
      expect(episodeButtonLabels([ep('1080P')]), [null]);
      expect(episodeButtonLabels(const []), isEmpty);
    });

    test('date-named variety episodes keep identifiable dates', () {
      final episodes = [
        ep('第20261010期上', 1),
        ep('第20261010期下', 2),
        ep('第20261017期加更', 3),
        ep('2026-10-24花絮特輯', 4),
        ep('261031直播回放', 5),
      ];
      expect(episodeButtonLabels(episodes), [
        '10/10 上',
        '10/10 下',
        '10/17 加更',
        '10/24 花絮特輯',
        '10/31 直播回放',
      ]);
      expect(episodeDateLabel(ep('第1期上')), isNull);
      expect(episodeDateLabel(ep('第20261340期上')), isNull);
      expect(episodeDateLabel(ep('劉錚誤闖後山')), isNull);
    });

    test('movie options keep the source option name', () {
      final episodes = [
        ep('國語版', 1),
        ep('片源 2（來源乙）', 2),
        ep('1080P', 3),
      ];
      expect(episodeButtonLabels(episodes, movieOptions: true), [
        '國語版',
        '片源 2（來源乙）',
        '1080P',
      ]);
    });
  });

  testWidgets('date episode button shows short label, keeps full name', (
    tester,
  ) async {
    final episode = ep('第20261010期上', 9);
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SizedBox(
            width: 110,
            height: 64,
            child: RemoteEpisodeButton(
              number: episode.number,
              displayLabel: episodeDisplayLabel(episode),
              fullLabel: episodeFullLabel(episode),
              onPressed: () {},
            ),
          ),
        ),
      ),
    );
    expect(find.text('10/10 上'), findsOneWidget);
    expect(find.byTooltip('第20261010期上'), findsOneWidget);
    expect(find.bySemanticsLabel(RegExp('第20261010期上')), findsWidgets);
  });
}
