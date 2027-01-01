import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/app_theme.dart';
import 'package:hgtv/home_screen.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/settings_screen.dart';

import 'fixtures.dart';

class _Repo extends FixtureRepository {
  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('pad widths scale, phone/TV/window unchanged', () {
    // 車機 2000x1200 physical; logical ~1280x768 (DPR 1.5625) or
    // 1000x600 (DPR 2). Both must widen past the old fixed 168 rail.
    expect(AppLayout.sideNavigationWidth(1280, FormFactor.pad), 243.2);
    expect(AppLayout.sideNavigationWidth(1000, FormFactor.pad), 208);
    expect(AppLayout.sideNavigationWidth(800, FormFactor.pad), 208);
    expect(AppLayout.sideNavigationWidth(1600, FormFactor.pad), 264);
    expect(AppLayout.sideNavigationWidth(1280, FormFactor.window), 204.8);
    expect(AppLayout.sideNavigationWidth(800, FormFactor.window), 168);
    expect(AppLayout.sideNavigationWidth(1600, FormFactor.window), 240);
    expect(AppLayout.contentMaxWidth(1280, FormFactor.window), 1120);
    expect(AppLayout.contentMaxWidth(800, FormFactor.window), 752);
    expect(AppLayout.sideNavigationWidth(1920, FormFactor.television), 176);
    expect(AppLayout.contentMaxWidth(1280, FormFactor.pad), 1120);
    expect(AppLayout.contentMaxWidth(1000, FormFactor.pad), 940);
    expect(AppLayout.contentMaxWidth(390, FormFactor.phone), 720);
    expect(AppLayout.contentMaxWidth(1920, FormFactor.television), 1120);
    expect(AppLayout.contentMaxWidth(1280, FormFactor.television), 1120);
  });

  testWidgets('car pad home: labels whole, touch targets >= 52', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    addTearDown(tester.view.reset);
    tester.view.physicalSize = const Size(1280, 768);
    tester.view.devicePixelRatio = 1;
    await tester.pumpWidget(
      MaterialApp(
        theme: padTheme(AppTheme.dark),
        home: AppLayout(
          television: false,
          formFactor: FormFactor.pad,
          child: HomeScreen(repository: _Repo(), store: store),
        ),
      ),
    );
    await tester.pump(const Duration(milliseconds: 350));
    expect(tester.takeException(), isNull);
    for (final label in [
      '最近觀看',
      '我的收藏',
      '紅果熱播榜',
      '真人熱播榜',
      'AI熱播榜',
      '漫劇熱播榜',
      '瀏覽',
    ]) {
      expect(find.text(label), findsWidgets, reason: label);
    }
    // Left text enlarged with spacing (Chen 2026-12-31).
    final label = tester.widget<Text>(find.text('紅果熱播榜').first);
    expect(label.style!.fontSize, greaterThanOrEqualTo(17));
    // Logo subtitle fully inside the app bar, not clipped.
    final subtitle = tester.getRect(find.text('短劇・漫劇・AI 劇'));
    expect(subtitle.height, greaterThan(0));
    expect(subtitle.bottom, lessThanOrEqualTo(68));
    // Side-nav entries: 52 content + 12 padding = 64 tall.
    for (final tab in [2, 1, 4, 5, 6, 7, 0]) {
      final rect = tester.getRect(find.byKey(ValueKey('side-nav-$tab')));
      expect(rect.height, greaterThanOrEqualTo(60), reason: 'tab $tab');
      expect(rect.width, greaterThan(200), reason: 'tab $tab');
    }
    // Top-bar icon buttons and source switcher meet touch size.
    expect(
      tester.getSize(find.byKey(const ValueKey('home-theme-toggle'))).height,
      greaterThanOrEqualTo(52),
    );
    expect(
      tester
          .getSize(find.byKey(const ValueKey('home-source-switch-desktop')))
          .height,
      greaterThanOrEqualTo(52),
    );
  });

  testWidgets('pad settings column widens past 720, rows >= 64', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    addTearDown(tester.view.reset);
    tester.view.physicalSize = const Size(1280, 768);
    tester.view.devicePixelRatio = 1;
    await tester.pumpWidget(
      MaterialApp(
        theme: padTheme(AppTheme.dark),
        home: AppLayout(
          television: false,
          formFactor: FormFactor.pad,
          child: SettingsScreen(repository: _Repo(), store: store),
        ),
      ),
    );
    await tester.pump(const Duration(milliseconds: 350));
    expect(tester.takeException(), isNull);
    final tile = tester.getRect(find.byKey(const ValueKey('lan-settings')));
    expect(tile.width, greaterThan(1000));
    expect(tile.height, greaterThanOrEqualTo(64));
  });

  testWidgets('phone home keeps compact density', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    addTearDown(tester.view.reset);
    tester.view.physicalSize = const Size(390, 844);
    tester.view.devicePixelRatio = 1;
    await tester.pumpWidget(
      MaterialApp(
        home: AppLayout(
          television: false,
          formFactor: FormFactor.phone,
          child: HomeScreen(repository: _Repo(), store: store),
        ),
      ),
    );
    await tester.pump(const Duration(milliseconds: 350));
    expect(tester.takeException(), isNull);
    expect(find.byKey(const ValueKey('side-nav-2')), findsNothing);
  });
}
