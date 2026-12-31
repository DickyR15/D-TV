import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:hgtv/tmdb_cast.dart';

void main() {
  group('castInitial surname-initial avatar', () {
    test('Chinese name uses the surname character', () {
      expect(castInitial('錢文青'), '錢');
      expect(castInitial('楊天翔'), '楊');
      expect(castInitial(' 谷江山 '), '谷');
    });

    test('Latin name uses upper-cased first letter', () {
      expect(castInitial('ada example'), 'A');
      expect(castInitial('Bob'), 'B');
    });

    test('empty name falls back to placeholder', () {
      expect(castInitial(''), '?');
      expect(castInitial('   '), '?');
    });
  });

  group('tmdbAvatarUrl allowlist', () {
    test('accepts only the TMDB image CDN', () {
      expect(
        tmdbAvatarUrl('https://image.tmdb.org/t/p/w185/abc.jpg'),
        'https://image.tmdb.org/t/p/w185/abc.jpg',
      );
    });

    test('rejects other hosts, schemes and paths', () {
      expect(tmdbAvatarUrl('https://evil.example/t/p/w185/abc.jpg'), '');
      expect(tmdbAvatarUrl('http://image.tmdb.org/t/p/w185/abc.jpg'), '');
      expect(tmdbAvatarUrl('https://image.tmdb.org/other/abc.jpg'), '');
      expect(tmdbAvatarUrl(''), '');
      expect(tmdbAvatarUrl('not a url'), '');
    });
  });

  test('eligible sources are the general primary sources only', () {
    for (final source in [
      'hanxiaoquan',
      'duoduo',
      'ikanbot',
      'fourkvm',
      'kkys',
      'xykk',
      'nunuyy',
    ]) {
      expect(tmdbCastEligibleSource(source), isTrue, reason: source);
    }
    for (final source in [
      'hongguo',
      'missav',
      'chaoliu',
      'huangju',
      'dsd',
      '',
    ]) {
      expect(tmdbCastEligibleSource(source), isFalse, reason: source);
    }
  });

  test('member parsing trims and allowlists the avatar', () {
    final member = TmdbCastMember.fromJson({
      'name': ' 錢文青 ',
      'character': ' 南宮婉 ',
      'profileUrl': 'https://evil.example/x.jpg',
    });
    expect(member.name, '錢文青');
    expect(member.character, '南宮婉');
    expect(member.profileUrl, '');
  });

  testWidgets('cast row shows photo/initial avatars, names and attribution', (
    tester,
  ) async {
    await tester.pumpWidget(
      const MaterialApp(
        home: Scaffold(
          body: TmdbCastRow(
            cast: [
              TmdbCastMember(name: '錢文青', character: '南宮婉'),
              TmdbCastMember(name: '楊天翔', character: '韓立'),
            ],
          ),
        ),
      ),
    );
    await tester.pump();
    expect(find.text('主演陣容'), findsOneWidget);
    expect(find.text('2 位'), findsOneWidget);
    // No profile photo: surname-initial circular avatar.
    expect(find.text('錢'), findsOneWidget);
    expect(find.text('楊'), findsOneWidget);
    expect(find.text('錢文青'), findsOneWidget);
    expect(find.text('南宮婉'), findsOneWidget);
    expect(
      find.textContaining('not endorsed or certified by TMDB'),
      findsOneWidget,
    );
    expect(tester.takeException(), isNull);
  });

  testWidgets('empty cast renders nothing (unconfigured / no match)', (
    tester,
  ) async {
    await tester.pumpWidget(
      const MaterialApp(
        home: Scaffold(body: TmdbCastRow(cast: [])),
      ),
    );
    await tester.pump();
    expect(find.text('主演陣容'), findsNothing);
    expect(find.byType(SizedBox), findsWidgets);
    expect(tester.takeException(), isNull);
  });

  testWidgets('many cast members scroll sideways by mouse drag', (
    tester,
  ) async {
    // Chen 2027-01-01: 主演陣容太多人要可以左右選 — the row
    // overflowed with no mouse drag/wheel on Windows.
    await tester.binding.setSurfaceSize(const Size(400, 300));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: TmdbCastRow(
            cast: [
              for (var i = 0; i < 12; i++)
                TmdbCastMember(name: '演員$i', character: '角色$i'),
            ],
          ),
        ),
      ),
    );
    await tester.pump();
    // Every member is built up front (a lazy list would leave
    // off-screen actors without a focus node for the TV remote),
    // so judge visibility by position, not existence.
    expect(tester.getCenter(find.text('演員11')).dx, greaterThan(400));
    await tester.drag(
      find.byType(SingleChildScrollView),
      const Offset(-900, 0),
      kind: PointerDeviceKind.mouse,
    );
    await tester.pumpAndSettle();
    expect(tester.getCenter(find.text('演員11')).dx, lessThan(400));
    expect(tester.takeException(), isNull);
  });

  testWidgets('TV remote moves cast focus left/right across the row', (
    tester,
  ) async {
    // Chen 2027-01-01: 主演陣容 Android TV 遙控器也可以左右選擇.
    // Narrow surface so most of the 12 members start off-screen:
    // focus must still walk to the last actor and scroll with it,
    // then leave the row vertically both ways.
    await tester.binding.setSurfaceSize(const Size(400, 420));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    var exitedLeft = false;
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              TextButton(
                autofocus: true,
                onPressed: () {},
                child: const Text('上方'),
              ),
              TmdbCastRow(
                cast: [
                  for (var i = 0; i < 12; i++)
                    TmdbCastMember(name: '演員$i', character: '角色$i'),
                ],
                onActorTap: (_) {},
                onExitLeft: () => exitedLeft = true,
              ),
              TextButton(onPressed: () {}, child: const Text('下方')),
            ],
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    String? focused() => FocusManager.instance.primaryFocus?.debugLabel;

    // Down from above enters the row at the first actor.
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pumpAndSettle();
    expect(focused(), 'tmdb-cast-0');

    // Left on the first actor exits the row.
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowLeft);
    await tester.pumpAndSettle();
    expect(exitedLeft, isTrue);

    // The exit callback only records here, so focus is still on
    // the first actor; walk right to the last, off-screen actor.
    exitedLeft = false;
    expect(focused(), 'tmdb-cast-0');
    for (var i = 1; i < 12; i++) {
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
      await tester.pumpAndSettle();
      expect(focused(), 'tmdb-cast-$i', reason: 'right to actor $i');
    }
    // The row scrolled so the last actor is on screen.
    expect(tester.getCenter(find.text('演員11')).dx, lessThan(400));

    // Right on the last actor stays put instead of jumping out.
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
    await tester.pumpAndSettle();
    expect(focused(), 'tmdb-cast-11');

    // Left walks back, down leaves to the control below, and up
    // returns into the row.
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowLeft);
    await tester.pumpAndSettle();
    expect(focused(), 'tmdb-cast-10');
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pumpAndSettle();
    expect(focused(), isNot(startsWith('tmdb-cast-')));
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
    await tester.pumpAndSettle();
    expect(focused(), startsWith('tmdb-cast-'));
    expect(tester.takeException(), isNull);
  });

  group('cast name cleaning (楓林網 leading colon)', () {
    test('cleanCastName strips edge punctuation only', () {
      expect(cleanCastName(': 郭麒麟'), '郭麒麟');
      expect(cleanCastName('：郭麒麟'), '郭麒麟');
      expect(cleanCastName(' 金晨 '), '金晨');
      expect(cleanCastName('晏紫東、'), '晏紫東');
      expect(cleanCastName('Jean-Luc'), 'Jean-Luc');
      expect(cleanCastName(':'), '');
      expect(castInitial(': 郭麒麟'), '郭');
    });

    test('siteActorsFromTags cleans and deduplicates', () {
      final items = siteActorsFromTags(['主演：: 郭麒麟/金晨/郭麒麟/晏紫東、']);
      expect(items.map((m) => m.name), ['郭麒麟', '金晨', '晏紫東']);
      final spaced = siteActorsFromTags(['主演 : 郭麒麟 / 金晨']);
      expect(spaced.map((m) => m.name), ['郭麒麟', '金晨']);
      // ppnix foreign casts keep spaces inside names; placeholder
      // values never become actors.
      final foreign = siteActorsFromTags(['主演：James Stewart/Kim Novak/未知']);
      expect(foreign.map((m) => m.name), ['James Stewart', 'Kim Novak']);
      // Separator-free legacy lists still split on whitespace.
      final legacy = siteActorsFromTags(['主演：演員甲 演員乙']);
      expect(legacy.map((m) => m.name), ['演員甲', '演員乙']);
    });

    test('fromJson cleans TMDB/Douban/cache names', () {
      final member = TmdbCastMember.fromJson({
        'name': ': 郭麒麟',
        'character': '：潘岩',
        'profileUrl': '',
      });
      expect(member.name, '郭麒麟');
      expect(member.character, '潘岩');
    });
  });
}
