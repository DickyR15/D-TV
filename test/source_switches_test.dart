import 'dart:convert';

import 'package:hgtv/app_build.dart';
import 'package:hgtv/local_profiles.dart';
import 'package:hgtv/local_snapshot.dart';
import 'package:hgtv/local_store.dart';
import 'package:hgtv/models.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fixtures.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  Future<LocalStore> create([Map<String, Object> initial = const {}]) async {
    SharedPreferences.setMockInitialValues(Map.of(initial));
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    return store;
  }

  test(
    'removed Sorani source is unavailable and stale settings are ignored',
    () async {
      final store = await create({
        'sourceSwitches': jsonEncode({'sorani': true}),
      });
      expect(SourceSite.isKnown('sorani'), isFalse);
      expect(SourceSite.isAvailable('sorani'), isFalse);
      expect(store.allowsSource('sorani'), isFalse);
      expect(store.sources.map((site) => site.id), isNot(contains('sorani')));
      await expectLater(
        store.setSourceEnabled('sorani', true),
        throwsStateError,
      );
    },
  );

  test(
    'Guipian is retired legacy-record-only; KANMovie stays retired',
    () async {
      final store = await create({
        'sourceSwitches': jsonEncode({'guipian': true, 'kanmovie': true}),
      });
      expect(SourceSite.isKnown('guipian'), isTrue);
      expect(SourceSite.isAvailable('guipian'), isFalse);
      expect(SourceSite.isRestricted('guipian'), isFalse);
      expect(SourceSite.byId('guipian').name, '鬼片');
      expect(SourceSite.byId('guipian').pagedSearch, isFalse);
      expect(SourceSite.byId('guipian').onlineSearch, isFalse);
      expect(SourceSite.isKnown('kanmovie'), isFalse);
      expect(store.sourceEnabled('duoduo'), isTrue);
      expect(store.sourceEnabled('ikanbot'), isTrue);
      expect(store.sourceEnabled('guipian'), isFalse);
      expect(store.allowsSource('guipian'), isTrue);
      expect(store.allowsSource('baofeng'), isFalse);
      expect(store.allowsSource('jisu'), isFalse);
      expect(store.allowsSource('360'), isFalse);
      expect(store.allowsSource('huya'), isFalse);
      expect(store.allowsSource('kanmovie'), isFalse);
    },
  );

  test(
    'legacy profile migration retains Guipian records and maps KANMovie to Duoduo',
    () async {
      final store = await create({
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
            name: '普通使用者',
            sources: ['guipian', 'kanmovie'],
          ).toJson(),
        ]),
        'activeProfile': 'viewer',
      });
      expect(store.configurationError, isNull);
      expect(store.profile.sources, containsAll(['duoduo', 'guipian']));
      expect(store.profile.allows('duoduo'), isTrue);
      expect(store.profile.allows('guipian'), isTrue);
    },
  );

  test('saved KANMovie records are not remapped to unrelated sources', () {
    final drama = Drama.fromJson({
      'id': 'kanmovie:bfzy.tv~12345',
      'source': 'kanmovie',
      'sourceId': 'bfzy.tv~12345',
      'title': '舊收藏影片',
    });
    expect(drama.id, 'kanmovie:bfzy.tv~12345');
    expect(drama.source, 'kanmovie');
    expect(drama.sourceId, 'bfzy.tv~12345');
  });

  test('chaoliu uses its canonical source name in the UI', () {
    final chaoliu = SourceSite.byId('chaoliu');
    expect(chaoliu.id, 'chaoliu');
    expect(chaoliu.name, 'chaoliu');
    expect(chaoliu.adult, isTrue);
    expect(chaoliu.pagedSearch, isTrue);
    expect(SourceSite.isKnown('潮流 AV'), isFalse);
  });

  test('retired sources are legacy-record-only', () {
    for (final id in ['heitao', 'guipian', 'ddys', '4kcz', 'juchangtv']) {
      expect(SourceSite.isKnown(id), isTrue, reason: id);
      expect(SourceSite.isAvailable(id), isFalse, reason: id);
      expect(SourceSite.isRestricted(id), isFalse, reason: id);
      expect(SourceSite.isLegacyRecordOnly(id), isTrue, reason: id);
      expect(
        SourceSite.restrictedValues.any((source) => source.id == id),
        isFalse,
        reason: id,
      );
      expect(SourceSite.byId(id).pagedSearch, isFalse, reason: id);
      expect(SourceSite.byId(id).onlineSearch, isFalse, reason: id);
    }
    expect(SourceSite.byId('heitao').name, '黑桃');
    // Deleted 2026-12-20 at Chen's direction; saved records keep
    // only the identity/name mapping, never a primary entry.
    expect(SourceSite.byId('ddys').name, '低端影視');
    expect(SourceSite.byId('4kcz').name, '廠長資源');
    for (final id in ['ddys', '4kcz']) {
      expect(
        SourceSite.primaryValues.any((source) => source.id == id),
        isFalse,
        reason: id,
      );
      expect(
        SourceSite.currentValues.any((source) => source.id == id),
        isFalse,
        reason: id,
      );
    }
    // A fully removed source keeps no identity at all: unknown
    // ids are neither known, restricted, nor legacy-record-only,
    // so old records of it are dropped instead of reopened.
    expect(SourceSite.isKnown('removed-source'), isFalse);
    expect(SourceSite.isAvailable('removed-source'), isFalse);
    expect(SourceSite.isRestricted('removed-source'), isFalse);
    expect(SourceSite.isLegacyRecordOnly('removed-source'), isFalse);
    // supjav re-added 2026-12-24 as a restricted source behind
    // human verification (Chen direction).
    expect(SourceSite.byId('supjav').name, 'supjav');
    expect(SourceSite.byId('supjav').adult, isTrue);
    expect(SourceSite.isRestricted('supjav'), isTrue);
    expect(SourceSite.isLegacyRecordOnly('supjav'), isFalse);
  });

  test(
    'ten primary sources start enabled and restricted sources start switched off',
    () async {
      final store = await create();
      expect(store.sources.map((site) => site.id), [
        'hongguo',
        'hanxiaoquan',
        'duoduo',
        'ikanbot',
        'fourkvm',
        'kkys',
        'xykk',
        'ppnix',
        'gimyai',
        'maple',
      ]);
      expect(store.permittedSources.length, SourceSite.values.length);
      expect(store.sourceEnabled('hongguo'), isTrue);
      expect(store.allowsSource('hongguo'), isTrue);
      expect(SourceSite.byId('hongguo').name, '紅果');
      expect(SourceSite.isRestricted('hongguo'), isFalse);
      expect(SourceSite.byId('hongguo').pagedSearch, isTrue);
      expect(SourceSite.byId('hongguo').searchSuggestions, isTrue);
      expect(SourceSite.byId('hongguo').hasRankings, isTrue);
      expect(store.sourceEnabled('hanxiaoquan'), isTrue);
      expect(store.sourceEnabled('guipian'), isFalse);
      expect(store.sourceEnabled('duoduo'), isTrue);
      expect(store.sourceEnabled('fourkvm'), isTrue);
      expect(store.sourceEnabled('kkys'), isTrue);
      expect(store.sourceEnabled('jisuzhuiju'), isFalse);
      expect(store.sourceEnabled('xykk'), isTrue);
      expect(store.allowsSource('fourkvm'), isTrue);
      expect(store.allowsSource('kkys'), isTrue);
      expect(store.allowsSource('xykk'), isTrue);
      expect(store.sourceEnabled('huangdou'), isFalse);
      expect(store.allowsSource('huangdou'), isFalse);
    },
  );

  test('switches persist across restarts', () async {
    final store = await create();
    await store.setSourceEnabled('hongguo', false);
    expect(store.allowsSource('hongguo'), isFalse);
    if (allSourcesEnabled) {
      await store.saveProfile(
        id: 'default',
        name: '管理員',
        sources: const [],
        download: true,
        pin: 'source-pass-123',
      );
      await store.unlockAdvancedSources('source-pass-123');
      await store.setSourceEnabled('huangdou', true);
      expect(store.allowsSource('huangdou'), isTrue);
      store.lockAdvancedSources();
      await store.setForceLogin(false);
    }
    final restarted = testStore(store.preferences);
    addTearDown(restarted.dispose);
    expect(restarted.sourceEnabled('hongguo'), isFalse);
    expect(restarted.allowsSource('huangdou'), allSourcesEnabled);
  });

  test(
    'advanced source switches require an unlocked administrator password',
    () async {
      if (!allSourcesEnabled) return;
      final store = await create();
      await expectLater(
        store.setSourceEnabled('huangdou', true),
        throwsStateError,
      );
      await expectLater(
        store.unlockAdvancedSources('source-pass-123'),
        throwsStateError,
      );
      await store.saveProfile(
        id: 'default',
        name: '管理員',
        sources: const [],
        download: true,
        pin: 'source-pass-123',
      );
      await expectLater(
        store.unlockAdvancedSources('incorrect-password'),
        throwsStateError,
      );
      expect(store.advancedSourcesUnlocked, isFalse);
      await store.unlockAdvancedSources('source-pass-123');
      expect(store.advancedSourcesUnlocked, isTrue);
      await store.setSourceEnabled('huangdou', true);
      expect(store.sourceEnabled('huangdou'), isTrue);
      store.lockAdvancedSources();
      expect(store.advancedSourcesUnlocked, isFalse);
      await expectLater(
        store.setSourceEnabled('huangdou', false),
        throwsStateError,
      );
    },
  );

  test('only the administrator can switch sources', () async {
    final store = await create({
      'sourceSwitches': jsonEncode({'huangdou': true}),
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
          name: '普通使用者',
          sources: ['hongguo', 'huangdou'],
        ).toJson(),
      ]),
      'activeProfile': 'viewer',
    });
    expect(store.allowsSource('huangdou'), allSourcesEnabled);
    await expectLater(
      store.setSourceEnabled('hongguo', false),
      throwsStateError,
    );
    expect(store.sourceEnabled('hongguo'), isTrue);
  });

  test('retired password gate records are dropped on load', () async {
    final store = await create({
      LocalSnapshot.storageKey: jsonEncode({
        'version': 1,
        'values': {
          'profiles': jsonEncode([
            const LocalProfile(
              id: 'default',
              name: '管理員',
              admin: true,
            ).toJson(),
          ]),
          'sourceGateEnabled': false,
          'sourceGateOff': true,
          'sourceGateSalt': '',
          'sourceGateHash': '',
        },
      }),
    });
    expect(store.configurationError, isNull);
    expect(store.allowsSource('huangdou'), isFalse);
    await store.setSourceEnabled('hongguo', false);
    expect(
      store.preferences.getString(LocalSnapshot.storageKey),
      isNot(contains('sourceGate')),
    );
  });

  test('a damaged switch record falls back to defaults', () async {
    final store = await create({'sourceSwitches': 'not json'});
    expect(store.configurationError, isNull);
    expect(store.sourceEnabled('hongguo'), isTrue);
    expect(store.sourceEnabled('huangdou'), isFalse);
  });
  test('active Huangguo providers remain independent source groups', () {
    const sources = [
      SourceSite('huangguo-video', '黃果影片', '影片與劇集'),
      SourceSite('huangguoai', '黃果 AI', 'AI 短劇'),
    ];

    final groups = SourceGroup.fromSources(sources);
    expect(groups.map((group) => group.id).toList(), [
      'huangguo-video',
      'huangguoai',
    ]);
    expect(groups.map((group) => group.name).toList(), ['黃果影片', '黃果 AI']);
    expect(sources.map((source) => source.hasRankings).toList(), [false, true]);
  });

  test('retired Huangguo legacy source is hidden but remains recognizable', () {
    expect(SourceSite.isKnown('cloudfront'), isTrue);
    expect(SourceSite.isAvailable('cloudfront'), isFalse);
    expect(SourceSite.isRestricted('cloudfront'), isFalse);
    expect(SourceSite.isLegacyRecordOnly('cloudfront'), isTrue);
    expect(SourceSite.byId('cloudfront').name, '黃果舊版');
    expect(
      SourceSite.restrictedValues.any((source) => source.id == 'cloudfront'),
      isFalse,
    );
    expect(
      SourceSite.values.any((source) => source.id == 'cloudfront'),
      isFalse,
    );
  });

  test(
    'retired Huangguo source is removed from restored advanced ordering',
    () async {
      final storedOrder = [
        ...SourceSite.restrictedValues.map((site) => site.id),
        'cloudfront',
      ];
      final store = await create({
        'advancedSourceOrder': jsonEncode(storedOrder),
      });
      expect(store.advancedSourceOrder, isNot(contains('cloudfront')));
      expect(
        store.advancedSourceOrder.length,
        SourceSite.restrictedValues.length,
      );
    },
  );

  test(
    'new-user save is rejected without admin password and preserves existing profiles',
    () async {
      final store = await create();
      final before = store.profiles
          .map((profile) => jsonEncode(profile.toJson()))
          .toList();
      await expectLater(
        store.saveProfile(
          name: '一般使用者',
          sources: SourceSite.values.map((source) => source.id).toList(),
          download: false,
        ),
        throwsA(isA<StateError>()),
      );
      expect(store.administratorPasswordConfigured, isFalse);
      expect(
        store.profiles.map((profile) => jsonEncode(profile.toJson())).toList(),
        before,
      );
      expect(store.profiles, hasLength(1));
    },
  );

  test('upgrade: profile with full general access gains xykk entry', () async {
      // Pre-xykk stored data: switches mention only the six old
      // general sources, and the viewer profile was granted all six.
      final store = await create({
        'sourceSwitches': jsonEncode({
          'hongguo': true,
          'hanxiaoquan': true,
          'duoduo': true,
          'ikanbot': true,
          'fourkvm': true,
          'kkys': true,
        }),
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
            name: '普通使用者',
            sources: [
              'hongguo',
              'hanxiaoquan',
              'duoduo',
              'ikanbot',
              'fourkvm',
              'kkys',
            ],
          ).toJson(),
        ]),
        'activeProfile': 'viewer',
      });
      expect(store.configurationError, isNull);
      expect(store.profile.allows('xykk'), isTrue);
      expect(store.sourceEnabled('xykk'), isTrue);
      expect(store.allowsSource('xykk'), isTrue);
      // Retired jisuzhuiju is never granted or enabled.
      expect(store.allowsSource('jisuzhuiju'), isFalse);
    expect(store.sources.map((site) => site.id), contains('xykk'));
      // Restricted sources are never granted by the upgrade.
      expect(store.profile.allows('huangdou'), isFalse);
      expect(store.allowsSource('huangdou'), isFalse);
  });

  test('upgrade: deliberately restricted profile does not gain xykk', () async {
      final store = await create({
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
            name: '普通使用者',
            sources: ['hongguo', 'kkys'],
          ).toJson(),
        ]),
        'activeProfile': 'viewer',
      });
      expect(store.profile.allows('xykk'), isFalse);
      expect(store.allowsSource('xykk'), isFalse);
    expect(store.sources.map((site) => site.id), isNot(contains('xykk')));
  });
}
