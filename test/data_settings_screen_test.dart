import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:hgtv/app_layout.dart';
import 'package:hgtv/data_settings_screen.dart';
import 'package:hgtv/delete_all_data.dart';
import 'package:hgtv/settings_screen.dart';

import 'fixtures.dart';

class _DataRepository extends FixtureRepository {
  int cacheClears = 0;
  int deleteAllCalls = 0;
  bool failDeleteAll = false;
  Directory? supportDirectory;

  @override
  Future<void> clearSourceCache() async {
    cacheClears++;
  }

  @override
  Future<void> deleteAllData() async {
    deleteAllCalls++;
    if (failDeleteAll) {
      throw StateError('模擬刪除失敗');
    }
    // Simulate the native wipe of the support root.
    final directory = supportDirectory;
    if (directory != null && await directory.exists()) {
      await for (final entry in directory.list(followLinks: false)) {
        await entry.delete(recursive: true);
      }
    }
  }
}

Future<void> _pumpSettings(
  WidgetTester tester,
  _DataRepository repository,
  dynamic store, {
  bool television = false,
}) async {
  tester.view.physicalSize = const Size(1920, 1080);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
  await tester.pumpWidget(
    MaterialApp(
      home: AppLayout(
        television: television,
        formFactor: television ? FormFactor.television : FormFactor.phone,
        child: SettingsScreen(repository: repository, store: store),
      ),
    ),
  );
  await tester.pumpAndSettle();
}

Future<void> _openDataPage(WidgetTester tester) async {
  final dataTile = find.byKey(const ValueKey('data-setting'));
  await tester.scrollUntilVisible(
    dataTile,
    240,
    scrollable: find.byType(Scrollable).first,
  );
  await tester.tap(dataTile);
  await tester.pumpAndSettle();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('data page holds the five entries in order, moved not copied',
      (tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    final repository = _DataRepository();

    await _pumpSettings(tester, repository, store);

    // Moved entries no longer appear on the settings page itself.
    expect(find.text('資料'), findsOneWidget);
    expect(find.text('播放除錯紀錄'), findsNothing);
    expect(find.text('匯出設定備份'), findsNothing);
    expect(find.text('還原設定備份'), findsNothing);
    expect(find.text('清除片源快取'), findsNothing);
    expect(find.text('刪除全部資料'), findsNothing);

    await _openDataPage(tester);

    const titles = [
      '清除片源快取',
      '播放除錯紀錄',
      '匯出設定備份',
      '還原設定備份',
      '刪除全部資料',
    ];
    var previousTop = -1.0;
    for (final title in titles) {
      final finder = find.text(title);
      expect(finder, findsOneWidget, reason: title);
      final top = tester.getTopLeft(finder).dy;
      expect(top, greaterThan(previousTop), reason: '$title order');
      previousTop = top;
    }
    expect(find.text('清空所有資料後退出程式'), findsOneWidget);
  });

  testWidgets('source cache clearing is confirmed and keeps user data',
      (tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    final repository = _DataRepository();

    await _pumpSettings(tester, repository, store);
    await _openDataPage(tester);

    final clearTile = find.byKey(const ValueKey('resource-clear-source-cache'));
    await tester.tap(clearTile);
    await tester.pumpAndSettle();
    expect(find.text('清除片源快取？'), findsOneWidget);
    expect(
      find.textContaining('收藏、追劇清單、最近觀看、播放進度、使用者帳號及其他設定都會保留。'),
      findsOneWidget,
    );
    await tester.tap(find.text('取消'));
    await tester.pumpAndSettle();
    expect(repository.cacheClears, 0);

    await tester.tap(clearTile);
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('resource-confirm-clear-cache')));
    await tester.pumpAndSettle();
    expect(repository.cacheClears, 1);
    // Clearing pops back through settings so home can refresh the catalog.
    expect(find.text('資料'), findsNothing);
  });

  testWidgets('delete all data cancels safely and confirms once',
      (tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    final repository = _DataRepository();
    var wipeCalls = 0;

    await tester.pumpWidget(
      MaterialApp(
        home: AppLayout(
          television: false,
          formFactor: FormFactor.phone,
          child: DataSettingsScreen(
            repository: repository,
            store: store,
            onBackup: (_) async {},
            deleteAllDataAndExit: () async {
              wipeCalls++;
            },
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    final deleteTile = find.byKey(const ValueKey('data-delete-all'));
    await tester.scrollUntilVisible(
      deleteTile,
      240,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.tap(deleteTile);
    await tester.pumpAndSettle();
    expect(find.text('刪除全部資料？'), findsOneWidget);
    expect(find.textContaining('清空所有資料後退出程式'), findsWidgets);
    expect(find.textContaining('無法復原'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('data-delete-all-cancel')));
    await tester.pumpAndSettle();
    expect(wipeCalls, 0);

    await tester.tap(deleteTile);
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('data-delete-all-confirm')));
    await tester.pumpAndSettle();
    expect(wipeCalls, 1);
  });

  testWidgets('television focus reaches data entries and delete cancel',
      (tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    final repository = _DataRepository();
    var wipeCalls = 0;

    await tester.pumpWidget(
      MaterialApp(
        home: AppLayout(
          television: true,
          formFactor: FormFactor.television,
          child: DataSettingsScreen(
            repository: repository,
            store: store,
            onBackup: (_) async {},
            deleteAllDataAndExit: () async {
              wipeCalls++;
            },
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    // First entry takes initial TV focus: select opens its confirm dialog,
    // and select again hits the autofocused cancel.
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(find.text('清除片源快取？'), findsOneWidget);
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(find.text('清除片源快取？'), findsNothing);
    expect(repository.cacheClears, 0);

    // D-pad down walks to 刪除全部資料 (last entry); its confirm dialog
    // defaults focus to 取消, so select cancels instead of wiping.
    for (var i = 0; i < 4; i++) {
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
      await tester.pumpAndSettle();
    }
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(find.text('刪除全部資料？'), findsOneWidget);
    final cancel = tester.widget<TextButton>(
      find.byKey(const ValueKey('data-delete-all-cancel')),
    );
    expect(cancel.autofocus, isTrue);
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(find.text('刪除全部資料？'), findsNothing);
    expect(wipeCalls, 0);
  });

  test('deleteAllAppDataAndExit wipes prefs and support then exits', () async {
    SharedPreferences.setMockInitialValues({'themeMode': 'dark'});
    final preferences = await SharedPreferences.getInstance();
    final store = testStore(preferences);
    addTearDown(store.dispose);
    final repository = _DataRepository();
    final support = await Directory.systemTemp.createTemp('dtv-delete-all-');
    final cache = await Directory.systemTemp.createTemp('dtv-delete-cache-');
    addTearDown(() async {
      if (await support.exists()) await support.delete(recursive: true);
      if (await cache.exists()) await cache.delete(recursive: true);
    });
    repository.supportDirectory = support;
    for (final name in [
      'catalogs.json',
      'D TV/store/users.json',
      'pure_core/sources/hongguo.js',
      'logs/app.log',
    ]) {
      final file = File('${support.path}/$name');
      await file.parent.create(recursive: true);
      await file.writeAsString('fixture');
    }
    await File('${cache.path}/shader.bin').writeAsString('fixture');

    var exited = false;
    await deleteAllAppDataAndExit(
      store: store,
      repository: repository,
      supportDirectory: () async => support,
      cacheDirectory: () async => cache,
      exitApp: () => exited = true,
    );

    expect(exited, isTrue);
    expect(repository.deleteAllCalls, 1);
    expect(preferences.getKeys(), isEmpty);
    expect(await support.list().isEmpty, isTrue);
    expect(await cache.list().isEmpty, isTrue);
  });

  test('failed delete keeps process running and resumes store writes',
      () async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    final repository = _DataRepository()..failDeleteAll = true;
    final support = await Directory.systemTemp.createTemp('dtv-delete-fail-');
    addTearDown(() async {
      if (await support.exists()) await support.delete(recursive: true);
    });

    var exited = false;
    await expectLater(
      deleteAllAppDataAndExit(
        store: store,
        repository: repository,
        supportDirectory: () async => support,
        cacheDirectory: () async => support,
        exitApp: () => exited = true,
      ),
      throwsA(isA<StateError>()),
    );
    expect(exited, isFalse);
    // Writers resumed: a normal settings write succeeds after the failure.
    await store.setThemeMode('dark');
    expect(store.themeMode, 'dark');
  });
}
