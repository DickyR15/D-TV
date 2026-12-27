import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/home_screen.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/remote_widgets.dart';
import 'package:hgtv/widgets.dart';

import 'fixtures.dart';

class _PosterRepository extends FixtureRepository {
  _PosterRepository(this.path);
  final String path;

  @override
  bool coverCached(Drama drama) => true;

  @override
  Future<String> cover(Drama drama, {bool force = false}) async => path;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  late String posterPath;
  setUpAll(() {
    final dir = Directory.systemTemp.createTempSync('dtv-cover-blur-');
    posterPath = '${dir.path}/poster.png';
    // 1x1 transparent PNG; content does not matter, only that a
    // real poster image layer renders.
    File(posterPath).writeAsBytesSync(
      base64Decode(
        'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8Xw8AAwMCAO+ip1sAAAAASUVORK5CYII=',
      ),
    );
  });

  test('模糊封面只套限制級與限制級短劇 registry 分類', () {
    for (final site in SourceSite.restrictedValues) {
      expect(
        SourceSite.coverBlurApplies(site.id),
        isTrue,
        reason: '${site.id} (${site.contentKind}) 應模糊',
      );
    }
    for (final site in SourceSite.primaryValues) {
      expect(
        SourceSite.coverBlurApplies(site.id),
        isFalse,
        reason: '${site.id} 一般影視不應模糊',
      );
    }
    // 驗證站源與 adult=false 的限制級短劇／帝果同樣套用。
    for (final id in ['jable', 'shise', 'huaduys', 'missav', 'jinguo', 'dsd']) {
      expect(SourceSite.coverBlurApplies(id), isTrue, reason: id);
    }
    // 未知、已退役與自訂來源不模糊。
    for (final id in ['', 'unknown', 'huangdou', 'custom-direct', 'nunuyy']) {
      expect(SourceSite.coverBlurApplies(id), isFalse, reason: id);
    }
  });

  Widget coverRow({required bool enabled}) => MaterialApp(
    home: CoverBlurScope(
      enabled: enabled,
      child: Scaffold(
        body: Row(
          children: [
            for (final drama in const [
              Drama(
                id: 'missav:blur-1',
                source: 'missav',
                title: '限制級作品',
                cover: 'https://example.invalid/a.jpg',
                episodes: 12,
              ),
              Drama(
                id: 'jinguo:blur-2',
                source: 'jinguo',
                title: '限制級短劇作品',
                cover: 'https://example.invalid/b.jpg',
                episodes: 30,
              ),
              Drama(
                id: 'nunuyy:blur-3',
                source: 'nunuyy',
                title: '一般影視作品',
                cover: 'https://example.invalid/c.jpg',
                episodes: 8,
              ),
            ])
              SizedBox(
                width: 120,
                height: 180,
                child: DramaCover(
                  drama: drama,
                  repository: _PosterRepository(posterPath),
                ),
              ),
          ],
        ),
      ),
    ),
  );

  testWidgets('開啟模糊封面只模糊限制級海報，集數徽章在模糊層之上', (tester) async {
    await tester.pumpWidget(coverRow(enabled: true));
    await tester.pump();
    await tester.pump();

    // missav + jinguo blur; nunuyy stays clear.
    expect(find.byKey(const ValueKey('drama-cover-blur')), findsNWidgets(2));
    expect(find.byType(ImageFiltered), findsNWidgets(2));
    // Episode badge renders outside (above) the blur layer.
    expect(find.text('共 12 集'), findsOneWidget);
    expect(
      find.descendant(
        of: find.byType(ImageFiltered),
        matching: find.text('共 12 集'),
      ),
      findsNothing,
    );
  });

  testWidgets('關閉模糊封面時限制級海報也不模糊', (tester) async {
    await tester.pumpWidget(coverRow(enabled: false));
    await tester.pump();
    await tester.pump();

    expect(find.byKey(const ValueKey('drama-cover-blur')), findsNothing);
    expect(find.byType(ImageFiltered), findsNothing);
  });

  testWidgets('眼睛開關切換提示並持久記住，備份含新鍵且舊備份可驗證', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final preferences = await SharedPreferences.getInstance();
    final store = testStore(preferences);
    addTearDown(store.dispose);
    expect(store.blurRestrictedCovers, isFalse);

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: AnimatedBuilder(
            animation: store,
            builder: (context, _) => CoverBlurToggle(store: store),
          ),
        ),
      ),
    );
    expect(find.byTooltip('模糊封面'), findsOneWidget);
    expect(find.byIcon(Icons.visibility_rounded), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('toggle-cover-blur')));
    await tester.pump();
    await tester.pump();
    expect(store.blurRestrictedCovers, isTrue);
    expect(find.byTooltip('顯示封面'), findsOneWidget);
    expect(find.byIcon(Icons.visibility_off_rounded), findsOneWidget);

    // A fresh store over the same preferences reads it back.
    final restarted = testStore(preferences);
    addTearDown(restarted.dispose);
    expect(restarted.blurRestrictedCovers, isTrue);

    final backup = await store.exportBackup();
    final decoded = jsonDecode(backup) as Map<String, dynamic>;
    final libraries = decoded['libraries'] as Map<String, dynamic>;
    expect((libraries.values.first as Map)['blurRestrictedCovers'], isTrue);
    // 舊備份沒有這個鍵：移除鍵與完整性資訊後仍可驗證（視為關閉）。
    for (final library in libraries.values) {
      (library as Map).remove('blurRestrictedCovers');
    }
    decoded.remove('integrity');
    expect(() => store.validateBackup(jsonEncode(decoded)), returnsNormally);
  });

  testWidgets('TV 版開關是遙控器可聚焦的 RemoteTarget 並可切換', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);

    await tester.pumpWidget(
      AppLayout(
        television: true,
        formFactor: FormFactor.television,
        child: MaterialApp(
          home: Scaffold(
            body: AnimatedBuilder(
              animation: store,
              builder: (context, _) => CoverBlurToggle(store: store),
            ),
          ),
        ),
      ),
    );
    final toggle = find.byKey(const ValueKey('toggle-cover-blur'));
    expect(tester.widget<RemoteTarget>(toggle).label, '模糊封面');

    await tester.tap(toggle);
    await tester.pump();
    await tester.pump();
    expect(store.blurRestrictedCovers, isTrue);
    expect(tester.widget<RemoteTarget>(toggle).label, '顯示封面');
    expect(tester.widget<RemoteTarget>(toggle).selected, isTrue);
  });

  testWidgets('寬版面 TV 搜尋框左邊有模糊封面開關且不溢位', (tester) async {
    tester.view.physicalSize = const Size(1920, 1080);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);

    await tester.pumpWidget(
      MaterialApp(
        home: AppLayout(
          television: true,
          formFactor: FormFactor.television,
          child: HomeScreen(repository: FixtureRepository(), store: store),
        ),
      ),
    );
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));

    final toggle = find.byKey(const ValueKey('toggle-cover-blur'));
    final search = find.byKey(const ValueKey('tv-search-trigger'));
    expect(toggle, findsOneWidget);
    expect(search, findsOneWidget);
    expect(
      tester.getTopLeft(toggle).dx,
      lessThan(tester.getTopLeft(search).dx),
    );
    expect(tester.takeException(), isNull);

    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
  });

  testWidgets('寬版面下限 840 寬 TV 搜尋列加開關不溢位', (tester) async {
    tester.view.physicalSize = const Size(840, 600);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);

    await tester.pumpWidget(
      MaterialApp(
        home: AppLayout(
          television: true,
          formFactor: FormFactor.television,
          child: HomeScreen(repository: FixtureRepository(), store: store),
        ),
      ),
    );
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));

    expect(find.byKey(const ValueKey('toggle-cover-blur')), findsOneWidget);
    expect(tester.takeException(), isNull);

    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
  });

  testWidgets('遙控器方向鍵可聚焦開關並以 OK 切換', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);

    await tester.pumpWidget(
      AppLayout(
        television: true,
        formFactor: FormFactor.television,
        child: MaterialApp(
          home: Scaffold(
            body: AnimatedBuilder(
              animation: store,
              builder: (context, _) => Row(
                children: [
                  CoverBlurToggle(store: store),
                  RemoteButton(label: '搜尋', onPressed: () {}),
                ],
              ),
            ),
          ),
        ),
      ),
    );
    await tester.sendKeyEvent(LogicalKeyboardKey.tab);
    await tester.pump();
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pump();
    await tester.pump();
    expect(store.blurRestrictedCovers, isTrue);
  });

  // iOS phone (and any narrow layout): the eye toggle must be a
  // visible shortcut in the app bar, left of the search icon,
  // without first expanding the search field. Opening search must
  // not duplicate it.
  for (final size in const [Size(428, 926), Size(390, 844), Size(375, 667)]) {
    testWidgets('手機窄版面 ${size.width.toInt()} 寬搜尋圖示左邊有模糊封面開關', (tester) async {
      tester.view.physicalSize = size;
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);

      await tester.pumpWidget(
        MaterialApp(
          home: AppLayout(
            television: false,
            formFactor: FormFactor.phone,
            child: HomeScreen(repository: FixtureRepository(), store: store),
          ),
        ),
      );
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));

      final toggle = find.byKey(const ValueKey('toggle-cover-blur'));
      final search = find.byKey(const ValueKey('toggle-search'));
      expect(toggle, findsOneWidget);
      expect(search, findsOneWidget);
      expect(
        tester.getTopLeft(toggle).dx,
        lessThan(tester.getTopLeft(search).dx),
      );
      expect(tester.takeException(), isNull);
      expect(store.blurRestrictedCovers, isFalse);

      await tester.tap(toggle);
      await tester.pump();
      await tester.pump();
      expect(store.blurRestrictedCovers, isTrue);
      expect(find.byTooltip('顯示封面'), findsOneWidget);

      // Expanding the search field keeps exactly one toggle.
      await tester.tap(search);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(find.byKey(const ValueKey('toggle-cover-blur')), findsOneWidget);
      expect(tester.takeException(), isNull);

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    });
  }

  // Narrow TV opens on a ranking tab (no search field) and a
  // narrow pad on the catalog; the toggle must be in the app
  // bar on both (TV: a focusable RemoteTarget), not only on
  // wide layouts.
  for (final (factor, size) in const [
    (FormFactor.television, Size(800, 600)),
    (FormFactor.pad, Size(744, 1133)),
  ]) {
    testWidgets('窄版面 ${factor.name} 榜單頁頂欄有模糊封面開關', (tester) async {
      tester.view.physicalSize = size;
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);

      await tester.pumpWidget(
        MaterialApp(
          home: AppLayout(
            television: factor == FormFactor.television,
            formFactor: factor,
            child: HomeScreen(repository: FixtureRepository(), store: store),
          ),
        ),
      );
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));

      final toggle = find.byKey(const ValueKey('toggle-cover-blur'));
      expect(toggle, findsOneWidget);
      if (factor == FormFactor.television) {
        expect(tester.widget<RemoteTarget>(toggle).label, '模糊封面');
      }
      expect(tester.takeException(), isNull);

      await tester.tap(toggle);
      await tester.pump();
      await tester.pump();
      expect(store.blurRestrictedCovers, isTrue);

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    });
  }
}
