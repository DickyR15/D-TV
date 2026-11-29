import 'dart:convert';

import 'package:hgtv/local_profiles.dart';
import 'package:hgtv/local_snapshot.dart';
import 'package:hgtv/local_store.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/playback_preferences.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:shared_preferences_platform_interface/shared_preferences_platform_interface.dart';

class FailingPreferences extends InMemorySharedPreferencesStore {
  FailingPreferences(super.data) : super.withData();
  String failure = '';
  int snapshots = 0;

  @override
  Future<bool> setValue(String valueType, String key, Object value) async {
    if (key.endsWith(LocalSnapshot.storageKey)) {
      snapshots++;
      if (failure == 'false') return false;
      if (failure == 'throw') throw StateError('synthetic write failure');
      if (failure == 'after') {
        failure = '';
        await super.setValue(valueType, key, value);
        throw StateError('synthetic acknowledgement failure');
      }
    }
    return super.setValue(valueType, key, value);
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const drama = Drama(id: 'hongguo:1', source: 'hongguo', title: '舊資料');
  const next = Drama(id: 'hongguo:2', source: 'hongguo', title: '新資料');

  Future<(LocalStore, FailingPreferences)> create([
    Map<String, Object> initial = const {},
  ]) async {
    SharedPreferences.resetStatic();
    final platform = FailingPreferences({
      for (final entry in initial.entries) 'flutter.${entry.key}': entry.value,
    });
    SharedPreferencesStorePlatform.instance = platform;
    final store = LocalStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    return (store, platform);
  }

  Future<LocalStore> restart(FailingPreferences platform) async {
    SharedPreferences.resetStatic();
    SharedPreferencesStorePlatform.instance = platform;
    final store = LocalStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    return store;
  }

  for (final failure in ['false', 'throw', 'after']) {
    test(
      'failed $failure writes keep favorites, preferences and progress after restart',
      () async {
        final (store, platform) = await create({
          'plugin_secret': 'outside-the-backup',
        });
        await store.toggleFavorite(drama);
        await store.saveWatch(
          WatchEntry(
            drama: drama,
            episode: 1,
            position: 15,
            duration: 100,
            updatedAt: DateTime.now(),
          ),
        );
        for (final change in <Future<void> Function()>[
          () => store.toggleFavorite(next),
          () => store.clearHistory(),
          () => store.setThemeMode('light'),
          () => store.setPlaybackPreferences(
            const PlaybackPreferences(
              speed: 2,
              quality: 720,
              autoAdvance: false,
            ),
          ),
        ]) {
          platform.failure = failure;
          await expectLater(change(), throwsStateError);
          expect(store.favorites.map((entry) => entry.id), [drama.id]);
          expect(store.watched(drama.id)?.position, 15);
          expect(store.themeMode, 'system');
          expect(store.playbackPreferences.speed, 1);
          final restored = await restart(platform);
          expect(restored.favorites.single.id, drama.id);
          expect(restored.watched(drama.id)?.position, 15);
          expect(restored.themeMode, 'system');
          expect(
            restored.preferences.getString('plugin_secret'),
            'outside-the-backup',
          );
        }
        platform.failure = '';
        await store.toggleFavorite(next);
        expect((await restart(platform)).favorites.length, 2);
      },
    );
  }

  test('custom source selection persists and can be disabled', () async {
    final (store, platform) = await create();
    final digest = List.filled(64, 'a').join();
    await store.setDirectSourceEnabled('sample', digest, true);
    expect(store.activeDirectSources['sample'], digest);
    final reopened = await restart(platform);
    expect(reopened.activeDirectSources['sample'], digest);
    await reopened.setDirectSourceEnabled('sample', digest, false);
    expect(reopened.activeDirectSources, isEmpty);
  });

  test('player volume persists explicit mute and restores zero after restart', () async {
    final (store, platform) = await create();
    expect(store.playerVolume, 100);
    await store.setPlayerVolume(42);
    expect(store.playerVolume, 42);
    await store.setPlayerVolume(0);
    expect(store.playerVolume, 0);
    final restored = await restart(platform);
    expect(restored.playerVolume, 0);
    await restored.setPlayerVolume(36);
    expect(restored.playerVolume, 36);
  });

  test(
    'backup restoration is one snapshot and never mixes old and new data',
    () async {
      final (store, platform) = await create({'plugin_secret': 'preserved'});
      await store.toggleFavorite(drama);
      await store.saveWatch(
        WatchEntry(
          drama: drama,
          episode: 1,
          position: 10,
          duration: 100,
          updatedAt: DateTime.now(),
        ),
      );
      final old = await store.exportBackup();
      final backup = jsonDecode(old) as Map<String, dynamic>;
      // Simulate a pre-integrity schema-1 backup and retain backward compatibility.
      backup.remove('integrity');
      backup['themeMode'] = 'light';
      final library = (backup['libraries'] as Map)['default'] as Map;
      library.remove('followSync');
      library['favorites'] = [next.toJson()];
      library['followStates'] = {};
      library['history'] = [
        WatchEntry(
          drama: next,
          episode: 2,
          position: 30,
          duration: 100,
          updatedAt: DateTime.now(),
        ).toJson(),
      ];
      library['playback'] = const PlaybackPreferences(
        speed: 1.5,
        quality: 1080,
        autoAdvance: false,
      ).toJson();
      final content = jsonEncode(backup);
      for (final failure in ['false', 'throw', 'after']) {
        platform.failure = failure;
        await expectLater(
          store.importBackup(content),
          throwsA(anyOf(isA<StateError>(), isA<FormatException>())),
        );
        expect(await store.exportBackup(), old);
        expect(await (await restart(platform)).exportBackup(), old);
      }
      platform.failure = '';
      final before = platform.snapshots;
      await store.importBackup(content);
      expect(platform.snapshots - before, 1);
      final restored = await restart(platform);
      expect(restored.favorites.single.id, next.id);
      expect(restored.history.single.episode, 2);
      expect(restored.themeMode, 'light');
      expect(restored.playbackPreferences.toJson(), library['playback']);
      expect(restored.preferences.getString('plugin_secret'), 'preserved');
      final compatible = jsonDecode(content) as Map<String, dynamic>;
      ((compatible['libraries'] as Map)['default'] as Map).remove('playback');
      await store.importBackup(jsonEncode(compatible));
      expect(
        store.playbackPreferences.toJson(),
        const PlaybackPreferences().toJson(),
      );
    },
  );

  test(
    'queued mutations preserve all successful records and isolate playback preferences',
    () async {
      final (store, platform) = await create();
      await Future.wait([
        store.toggleFavorite(drama),
        store.toggleFavorite(next),
      ]);
      await store.saveProfile(
        id: 'default',
        name: '管理員',
        sources: [],
        download: true,
        pin: 'abcdef12',
      );
      await store.setPlaybackPreferences(
        const PlaybackPreferences(speed: 1.5, quality: 720, autoAdvance: false),
      );
      await store.saveProfile(
        name: '訪客',
        sources: ['hongguo'],
        download: false,
      );
      final visitor = store.profiles.firstWhere((profile) => !profile.admin);
      await store.switchProfile(visitor.id);
      expect(store.playbackPreferences.speed, 1);
      await store.setPlaybackPreferences(const PlaybackPreferences(speed: .75));
      await store.switchProfile('default', pin: 'abcdef12');
      expect(store.playbackPreferences.speed, 1.5);
      final restored = await restart(platform);
      expect(restored.locked, isTrue);
      await restored.switchProfile('default', pin: 'abcdef12');
      expect(restored.favorites.length, 2);
      expect(restored.playbackPreferences.autoAdvance, isFalse);
    },
  );

  for (final records in <Object>[
    'broken-json',
    '[]',
    jsonEncode([
      const LocalProfile(
        id: 'default',
        name: '管理員',
        admin: true,
        salt: '11111111111111111111111111111111',
        pinHash:
            'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
      ).toJson(),
      {'id': 'visitor', 'name': 7},
    ]),
    jsonEncode([
      {
        'id': 'default',
        'name': '管理員',
        'admin': true,
        'sources': [],
        'salt': 'bad',
      },
    ]),
  ]) {
    test(
      'damaged profiles remain locked without replacing raw data: $records',
      () async {
        final (store, platform) = await create({
          'profiles': records,
          'favorites': jsonEncode([drama.toJson()]),
        });
        expect(store.configurationError, isNotNull);
        expect(store.locked, isTrue);
        expect(store.profile.admin, isFalse);
        expect(store.canDownload, isFalse);
        expect(store.favorites, isEmpty);
        expect(store.sources, isEmpty);
        await expectLater(store.switchProfile('default'), throwsStateError);
        expect(platform.snapshots, 0);
        final restored = await restart(platform);
        expect(restored.configurationError, isNotNull);
        expect(restored.preferences.get('profiles'), records);
        expect(await store.exportRecoveryData(), contains('舊資料'));
      },
    );
  }

  test('exported settings backups detect corruption and keep legacy schema-1 support', () async {
    final (store, _) = await create();
    final content = await store.exportBackup();
    final backup = jsonDecode(content) as Map<String, dynamic>;
    final integrity = backup['integrity'] as Map<String, dynamic>;
    expect(integrity['algorithm'], 'sha256');
    final digest = integrity['digest'] as String;
    expect(digest.length, 64);
    expect(digest.codeUnits.every((unit) =>
        (unit >= 48 && unit <= 57) || (unit >= 97 && unit <= 102)), isTrue);
    expect(() => store.validateBackup(content), returnsNormally);

    // JSON key ordering and whitespace must not invalidate an unchanged backup.
    final reordered = <String, dynamic>{
      'libraries': backup['libraries'],
      'integrity': backup['integrity'],
      'app': backup['app'],
      'schema': backup['schema'],
      'profiles': backup['profiles'],
      'profileTombstones': backup['profileTombstones'],
      'displayMode': backup['displayMode'],
      'themeMode': backup['themeMode'],
      'themeAccent': backup['themeAccent'],
      'pureBlackTheme': backup['pureBlackTheme'],
      'forceLogin': backup['forceLogin'],
      'ignoredUpdateVersion': backup['ignoredUpdateVersion'],
      'checkForUpdatesOnStartup': backup['checkForUpdatesOnStartup'],
      'advancedSourceOrder': backup['advancedSourceOrder'],
    };
    expect(() => store.validateBackup(jsonEncode(reordered)), returnsNormally);

    final corrupted = Map<String, dynamic>.from(backup)
      ..['themeMode'] = 'light';
    expect(
      () => store.validateBackup(jsonEncode(corrupted)),
      throwsA(isA<FormatException>().having(
        (error) => error.message,
        'message',
        contains('完整性檢查失敗'),
      )),
    );

    // Existing schema-1 backups without a digest remain importable.
    final legacy = Map<String, dynamic>.from(backup)..remove('integrity');
    expect(() => store.validateBackup(jsonEncode(legacy)), returnsNormally);
  });
  test('update preferences persist and are included in a settings backup', () async {
    final (store, platform) = await create();
    expect(store.checkForUpdatesOnStartup, isTrue);
    await store.ignoreUpdateVersion('v1.0.1');
    await store.setCheckForUpdatesOnStartup(false);
    expect(store.ignoredUpdateVersion, 'v1.0.1');
    expect(store.checkForUpdatesOnStartup, isFalse);

    final backup = jsonDecode(await store.exportBackup()) as Map<String, dynamic>;
    backup.remove('integrity');
    expect(backup['ignoredUpdateVersion'], 'v1.0.1');
    expect(backup['checkForUpdatesOnStartup'], isFalse);
    backup['ignoredUpdateVersion'] = 'v1.0.2';
    backup['checkForUpdatesOnStartup'] = true;
    await store.importBackup(jsonEncode(backup));
    expect(store.ignoredUpdateVersion, 'v1.0.2');
    expect(store.checkForUpdatesOnStartup, isTrue);

    final restored = await restart(platform);
    expect(restored.ignoredUpdateVersion, 'v1.0.2');
    expect(restored.checkForUpdatesOnStartup, isTrue);
    await restored.setCheckForUpdatesOnStartup(false);
    await restored.clearIgnoredUpdateVersion();
    expect(restored.ignoredUpdateVersion, isEmpty);
    expect(restored.checkForUpdatesOnStartup, isFalse);
  });


  test('silent playback progress saves persist without notifying background pages', () async {
    final (store, _) = await create();
    var notifications = 0;
    store.addListener(() => notifications++);

    final first = WatchEntry(
      drama: drama,
      episode: 1,
      position: 15,
      duration: 100,
      updatedAt: DateTime.now(),
    );
    await store.saveWatch(first, notify: false);
    expect(store.watched(drama.id)?.position, 15);
    expect(notifications, 0);

    final finalFlush = WatchEntry(
      drama: drama,
      episode: 1,
      position: 20,
      duration: 100,
      updatedAt: DateTime.now(),
    );
    await store.saveWatch(finalFlush, notify: true);
    expect(store.watched(drama.id)?.position, 20);
    expect(notifications, 1);
  });


}
