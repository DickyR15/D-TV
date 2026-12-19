import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/local_files.dart';
import 'package:hgtv/local_snapshot.dart';
import 'package:hgtv/local_store.dart';
import 'package:hgtv/models.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// Regression coverage for the overwrite-upgrade playback stutter: a
/// retained library from the previous build must survive, and saving
/// watch progress must only rewrite the history file instead of
/// re-serializing every retained category on the UI isolate.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  Map<String, Object> retainedValues({double position = 10}) => {
    'profiles': jsonEncode([
      {'id': 'default', 'name': '預設', 'admin': true},
    ]),
    'activeProfile': 'default',
    'themeMode': 'dark',
    'history': jsonEncode([
      {
        'drama': {'id': 'hongguo:1', 'source': 'hongguo', 'title': '舊劇'},
        'episode': 3,
        'position': position,
        'duration': 1800.0,
        'updatedAt': '2026-12-18T12:00:00.000',
      },
    ]),
    'favorites': jsonEncode([
      {'id': 'hongguo:9', 'source': 'hongguo', 'title': '收藏劇'},
    ]),
    'recentSearches': jsonEncode(['舊搜尋']),
    'skipSegments': jsonEncode({
      'hongguo:1': {'intro': 30},
    }),
    'sourceOrder': jsonEncode(['hongguo', 'kkys']),
  };

  test('incremental progress commit rewrites only the history file', () async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final root = await Directory.systemTemp.createTemp('dtv-upgrade');
    addTearDown(() => root.delete(recursive: true));
    final storeDir = Directory('${root.path}/store');
    final files = LocalFiles(storeDir);
    final snapshot = LocalSnapshot.emptyFileBacked(prefs, files);

    await snapshot.commit(retainedValues(), replace: true);
    final favoritesFile = File('${storeDir.path}/users/default/favorites.json');
    final settingsFile = File('${storeDir.path}/users/default/settings.json');
    final favoritesBefore = await favoritesFile.readAsString();
    final settingsBefore = await settingsFile.readAsString();
    final favoritesMtime = (await favoritesFile.stat()).modified;

    // Simulate the periodic progress save during playback.
    final next = retainedValues(position: 42);
    // Unchanged categories keep the identical string instances, exactly
    // like LocalStore._commit copying the snapshot values map.
    for (final key in next.keys.toList()) {
      if (key != 'history') next[key] = snapshot.values[key]!;
    }
    await snapshot.commit(next);

    expect(await favoritesFile.readAsString(), favoritesBefore);
    expect(await settingsFile.readAsString(), settingsBefore);
    expect((await favoritesFile.stat()).modified, favoritesMtime);
    final history =
        jsonDecode(
              await File(
                '${storeDir.path}/users/default/history.json',
              ).readAsString(),
            )
            as List;
    expect((history.single as Map)['position'], 42);

    // Reopen as the upgraded build would: every retained user datum is
    // still there, including skip-segment and source-order settings.
    final reopened = await LocalSnapshot.open(prefs, LocalFiles(storeDir));
    expect(reopened.getString('favorites'), contains('收藏劇'));
    expect(reopened.getString('recentSearches'), contains('舊搜尋'));
    expect(reopened.getString('skipSegments'), contains('hongguo:1'));
    expect(reopened.getString('sourceOrder'), contains('kkys'));
    expect(reopened.getString('history'), contains('42'));
  });

  test('incremental commit handles key removal and profile changes', () async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final root = await Directory.systemTemp.createTemp('dtv-upgrade2');
    addTearDown(() => root.delete(recursive: true));
    final storeDir = Directory('${root.path}/store');
    final snapshot = LocalSnapshot.emptyFileBacked(prefs, LocalFiles(storeDir));
    await snapshot.commit(retainedValues(), replace: true);

    final withoutSearch = retainedValues()..remove('recentSearches');
    await snapshot.commit(withoutSearch);
    var reopened = await LocalSnapshot.open(prefs, LocalFiles(storeDir));
    expect(reopened.getString('recentSearches'), isNull);
    expect(reopened.getString('favorites'), contains('收藏劇'));

    // A profile-list change falls back to the full commit and creates the
    // new user's directory without losing the default user's data.
    final withProfile = retainedValues()
      ..['profiles'] = jsonEncode([
        {'id': 'default', 'name': '預設', 'admin': true},
        {'id': 'kid', 'name': '小孩'},
      ])
      ..['profile.kid.history'] = jsonEncode([
        {
          'drama': {'id': 'hongguo:2', 'source': 'hongguo', 'title': '小孩劇'},
          'episode': 1,
          'position': 5.0,
          'duration': 600.0,
          'updatedAt': '2026-12-18T12:00:00.000',
        },
      ]);
    await snapshot.commit(withProfile);
    reopened = await LocalSnapshot.open(prefs, LocalFiles(storeDir));
    expect(reopened.getString('profile.kid.history'), contains('小孩劇'));
    expect(reopened.getString('favorites'), contains('收藏劇'));
  });

  test('applyFiles rolls back already-applied files on failure', () async {
    final root = await Directory.systemTemp.createTemp('dtv-apply');
    addTearDown(() => root.delete(recursive: true));
    final files = LocalFiles(root);
    await files.writeJson('aaa.json', {'v': 1});
    // Block the second file: its parent path is a regular file.
    await File('${root.path}/zzz').writeAsString('block');

    await expectLater(
      files.applyFiles(
        {
          'aaa.json': {'v': 2},
          'zzz/history.json': {'v': 3},
        },
        {'aaa.json', 'zzz/history.json'},
      ),
      throwsA(anything),
    );
    expect(await files.readJson('aaa.json'), {'v': 1});
    expect(await File('${root.path}/aaa.json.rollback').exists(), isFalse);
  });

  test(
    'saveWatch keeps retained favourites and history across restart',
    () async {
      SharedPreferences.setMockInitialValues({});
      final prefs = await SharedPreferences.getInstance();
      final root = await Directory.systemTemp.createTemp('dtv-store');
      addTearDown(() => root.delete(recursive: true));
      const drama = Drama(id: 'hongguo:1', source: 'hongguo', title: '舊劇');
      const favorite = Drama(id: 'hongguo:9', source: 'hongguo', title: '收藏劇');

      var store = await LocalStore.open(prefs, storageDirectory: root);
      await store.toggleFavorite(favorite);
      for (var tick = 0; tick < 3; tick++) {
        await store.saveWatch(
          WatchEntry(
            drama: drama,
            episode: 3,
            position: 10.0 + tick * 5,
            duration: 1800,
            updatedAt: DateTime(2026, 12, 18, 12, tick),
          ),
          notify: false,
        );
      }
      expect(store.history.single.position, 20);
      expect(store.favorites.single.id, 'hongguo:9');
      store.dispose();

      store = await LocalStore.open(prefs, storageDirectory: root);
      addTearDown(store.dispose);
      expect(store.history.single.position, 20);
      expect(store.favorites.single.title, '收藏劇');
    },
  );
}
