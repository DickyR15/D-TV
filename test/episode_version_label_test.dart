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
      for (final title in [
        '',
        '1',
        '12',
        '第1集',
        '第2期',
        '正片',
        '全集',
        '1080P',
        '720',
      ]) {
        expect(episodeDisplayLabel(ep(title)), isNull, reason: title);
      }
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
