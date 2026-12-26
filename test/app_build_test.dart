import 'dart:convert';

import 'package:hgtv/app_build.dart';
import 'package:hgtv/core_bridge.dart';
import 'package:hgtv/local_profiles.dart';
import 'package:hgtv/models.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fixtures.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('edition sources include DSD only in the all-source build', () async {
    SharedPreferences.setMockInitialValues({'source': 'huangju'});
    final store = testStore(await SharedPreferences.getInstance());
    expect(appSlug, 'dtv');
    // 一般版與全片源版都預設開啟紅果、韓小圈、多多影視及愛看機器人（鬼片已移除）。
    expect(store.sources.length, SourceSite.primaryValues.length);
    // 預設排序：數字（4K影視）→小寫英文（gimyai劇迷、ppnix）→繁中（registry 序）。
    expect(store.sources.map((source) => source.id), [
      'fourkvm',
      'gimyai',
      'ppnix',
      'hongguo',
      'hanxiaoquan',
      'duoduo',
      'ikanbot',
      'kkys',
      'xykk',
      'nunuyy',
      'maple',
    ]);
    expect(
      SourceSite.values.any((source) => source.id == 'dsd'),
      allSourcesEnabled,
    );
    expect(SourceSite.isAvailable('dsd'), allSourcesEnabled);
    expect(SourceSite.isKnown('dsd'), isTrue);
    expect(SourceSite.byId('dsd').name, '帝果');
    expect(store.allowsSource('dsd'), isFalse);
    expect(store.source, 'hongguo');
    if (allSourcesEnabled) {
      await store.saveProfile(
        id: 'default',
        name: '管理員',
        sources: const [],
        download: true,
        pin: 'source-pass-123',
      );
      await store.unlockAdvancedSources('source-pass-123');
      await store.setSourceEnabled('dsd', true);
      expect(store.sources.length, SourceSite.primaryValues.length + 1);
      expect(store.sources.map((source) => source.id), contains('dsd'));
      expect(store.allowsSource('dsd'), isTrue);
    } else {
      await expectLater(store.setSourceEnabled('dsd', true), throwsStateError);
    }
    store.dispose();
  });

  test(
    'a restored foreign-source profile keeps its identity and permissions',
    () async {
      SharedPreferences.setMockInitialValues({
        'sourceSwitches': jsonEncode({'huangju': true}),
        'profiles': jsonEncode([
          LocalProfile(
            id: 'default',
            name: '管理員',
            admin: true,
            salt: '0' * 32,
            pinHash: '1' * 64,
          ).toJson(),
          const LocalProfile(
            id: 'viewer',
            name: '已有使用者',
            sources: ['huangju'],
            download: false,
          ).toJson(),
        ]),
        'activeProfile': 'viewer',
        'profile.viewer.source': 'huangju',
      });
      final store = testStore(await SharedPreferences.getInstance());
      expect(store.profile.id, 'viewer');
      expect(store.profile.admin, isFalse);
      expect(store.profile.sources, ['huangju']);
      expect(store.canDownload, isFalse);
      expect(store.source, allSourcesEnabled ? 'huangju' : '');
      expect(store.allowsSource('hongguo'), isFalse);
      expect(store.allowsSource('huangju'), allSourcesEnabled);
      store.dispose();
    },
  );

  test('old full-general profile auto-grants the 2026-12-20 batch', () {
    final restored = LocalProfile.fromJson({
      'id': 'viewer',
      'name': '舊使用者',
      'admin': false,
      'sources': [
        'hongguo',
        'hanxiaoquan',
        'duoduo',
        'ikanbot',
        'fourkvm',
        'kkys',
        'xykk',
      ],
      'download': true,
    });
    for (final id in ['ppnix', 'gimyai', 'maple']) {
      expect(restored.allows(id), isTrue, reason: id);
    }
    final restricted = LocalProfile.fromJson({
      'id': 'viewer',
      'name': '受限使用者',
      'admin': false,
      'sources': ['hongguo'],
      'download': true,
    });
    expect(restricted.allows('ppnix'), isFalse);
    // 123Kubo deleted outright 2026-12-22 (Chen): never granted.
    expect(restricted.allows('123kubo'), isFalse);
    expect(restored.allows('123kubo'), isFalse);
    expect(restricted.allows('maple'), isFalse);
    expect(restricted.sources, ['hongguo']);
  });

  test('restored DSD profile data follows edition availability', () async {
    SharedPreferences.setMockInitialValues({
      'sourceSwitches': jsonEncode({'dsd': true}),
      'profiles': jsonEncode([
        LocalProfile(
          id: 'default',
          name: '管理員',
          admin: true,
          salt: '0' * 32,
          pinHash: '1' * 64,
        ).toJson(),
        const LocalProfile(
          id: 'viewer',
          name: '帝果舊使用者',
          sources: ['dsd'],
          download: false,
        ).toJson(),
      ]),
      'activeProfile': 'viewer',
      'profile.viewer.source': 'dsd',
    });
    final store = testStore(await SharedPreferences.getInstance());
    expect(store.configurationError, isNull);
    expect(store.profile.sources, ['dsd']);
    expect(
      store.sources.map((source) => source.id),
      allSourcesEnabled ? ['dsd'] : [],
    );
    expect(store.source, allSourcesEnabled ? 'dsd' : '');
    expect(store.allowsSource('dsd'), allSourcesEnabled);
    store.dispose();
  });

  test(
    'background requests reject unavailable sources before native I/O',
    () async {
      final repository = NativeRepository(background: true);
      final denied = [
        ...SourceSite.allValues
            .where((source) => !SourceSite.isAvailable(source.id))
            .map((source) => source.id),
        'unknown',
      ];
      for (final source in denied) {
        final drama = Drama(id: '$source:123', source: source, title: '合成資料');
        final episode = Episode({'id': '1'}, 1);
        for (final request in [
          () => repository.catalog(source),
          () => repository.cached(source),
          () => repository.sourceStatus(source),
          () => repository.startSourceJob(source, 'update'),
          () => repository.cancelSourceJob(source),
          () => repository.detail(drama),
          () => repository.cover(drama),
          () => repository.resolve(drama, episode),
          () => repository.resolveOnline(drama, episode),
          () => repository.enqueueDownloads(DramaDetail(drama, [episode]), [
            episode,
          ]),
          () => repository.localPlayback(drama, episode),
        ]) {
          expect(
            request,
            throwsA(
              isA<AppFailure>().having(
                (error) => error.message,
                'message',
                '目前版本不包含此片源',
              ),
            ),
          );
        }
      }
    },
  );
}
