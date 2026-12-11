import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/core_bridge.dart';
import 'package:hgtv/models.dart';

const seriesId = '1234567890';
const pureDrama = Drama(
  id: 'hongguo-js:$seriesId',
  source: 'hongguo-js',
  sourceId: seriesId,
  title: '合成短劇',
);

class FakeBridge {
  FakeBridge({
    this.enabled = true,
    this.signingConfigured = true,
    this.conflict = false,
  });

  final bool enabled;
  final bool signingConfigured;
  final bool conflict;
  final calls = <Map<String, dynamic>>[];

  List<String> get actions =>
      calls.map((call) => call['action'] as String).toList();
  List<String> get methods => calls
      .where((call) => call['action'] == 'pureCoreInvoke')
      .map((call) => call['customMethod'] as String)
      .toList();

  Map<String, dynamic> _vod() => {
    'vod_id': seriesId,
    'vod_name': '合成短劇',
    'vod_pic': 'https://example.com/cover.jpg',
    'vod_episodes': 2,
    'vod_play_from': '官方直链',
    'vod_play_url':
        '第1集\$https://hongguoduanju.com/player/$seriesId/111#'
        '第2集\$https://hongguoduanju.com/player/$seriesId/222',
    'vod_release_status': 'finished',
    'accessible_count': 0,
  };

  Future<Map<String, dynamic>> call(Map<String, dynamic> input) async {
    calls.add(input);
    switch (input['action']) {
      case 'pureCoreSources':
        return {
          'directory': 'pure_core/sources',
          'modules': [
            {
              'id': 'hongguo',
              'name': '官方免費短劇',
              'version': '1.1.0-dev.23',
              'enabled': enabled,
              'signingConfigured': signingConfigured,
              'conflict': conflict,
            },
          ],
        };
      case 'pureCoreInvoke':
        return switch (input['customMethod']) {
          'home' => {
            'class': [
              {'type_id': 'app:discover:urban', 'type_name': '都市'},
            ],
            'filters': <String, dynamic>{},
          },
          'category' || 'search' => {
            'page': 1,
            'pagecount': 1,
            'list': [_vod()],
          },
          'suggestions' => {
            'items': ['合成'],
          },
          'detail' => {
            'list': [_vod()],
          },
          'seriesSeasons' => {
            'list': [
              {..._vod(), 'season': 1, 'playable': true},
            ],
          },
          'play' => {
            'url': 'https://example.com/raw.m3u8',
            'decryptionKey': 'synthetic-key',
            'playbackPlan': {
              'url': 'https://media.hongguoduanju.com/video.m3u8',
              'quality': 720,
              'qualities': [720],
            },
          },
          _ => <String, dynamic>{},
        };
      default:
        throw StateError('unexpected native action ${input['action']}');
    }
  }
}

NativeRepository repository(FakeBridge bridge) =>
    NativeRepository(testCallOverride: bridge.call);

void main() {
  test('hongguo-js routes catalog/search/categories/suggestions to JS', () async {
    final bridge = FakeBridge();
    final repo = repository(bridge);

    final categories = await repo.categories('hongguo-js');
    expect(categories.map((c) => c.id), ['', 'app:discover:urban']);

    final page = await repo.catalog(
      'hongguo-js',
      category: 'app:discover:urban',
    );
    expect(page.items.single.id, 'hongguo-js:$seriesId');

    final search = await repo.catalog('hongguo-js', query: '合成');
    expect(search.items.single.source, 'hongguo-js');

    expect(
      await repo.suggestions('合', source: 'hongguo-js'),
      ['合成'],
    );
    expect(bridge.methods, ['home', 'category', 'search', 'suggestions']);
    // No native provider action was ever sent.
    expect(
      bridge.actions.where((action) => action != 'pureCoreInvoke'),
      everyElement('pureCoreSources'),
    );
    final categoryCall = bridge.calls.firstWhere(
      (call) => call['customMethod'] == 'category',
    );
    expect(categoryCall['customArgs'], [
      'app:discover:urban',
      1,
      <String, dynamic>{},
      <String, dynamic>{},
    ]);
    final searchCall = bridge.calls.firstWhere(
      (call) => call['customMethod'] == 'search',
    );
    expect(searchCall['customArgs'], ['合成', false, 1]);
  });

  test('detail/seasons/play use pure ids and verified plan only', () async {
    final bridge = FakeBridge();
    final repo = repository(bridge);

    final detail = await repo.detail(pureDrama);
    expect(detail.episodes, hasLength(2));

    final seasons = await repo.seasons(pureDrama);
    expect(seasons.single.drama.source, 'hongguo-js');
    final seasonsCall = bridge.calls.firstWhere(
      (call) => call['customMethod'] == 'seriesSeasons',
    );
    expect(seasonsCall['customArgs'], [seriesId]);

    final plan = await repo.resolve(pureDrama, detail.episodes.first);
    expect(plan.url, 'https://media.hongguoduanju.com/video.m3u8');
    expect(plan.decryptionKey, isEmpty);
    final playCall = bridge.calls.firstWhere(
      (call) => call['customMethod'] == 'play',
    );
    expect(playCall['customArgs'], [
      '官方直链',
      '${seriesId}_111',
      [
        {'seriesId': seriesId, 'quality': 0},
      ],
    ]);

    final preloaded = await repo.preload(pureDrama, detail.episodes.last);
    expect(preloaded?.url, plan.url);
    final followed = await repo.followCheck(pureDrama);
    expect(followed.id, pureDrama.id);
  });

  test('cached/local/supplement/download mappings never hit native', () async {
    final bridge = FakeBridge();
    final repo = repository(bridge);
    expect((await repo.cached('hongguo-js')).items, isEmpty);
    expect((await repo.cachedPreview('hongguo-js'))?.items, isEmpty);
    final episode = Episode({'id': '111', 'currentEpisode': 1}, 1);
    expect(await repo.localPlayback(pureDrama, episode), isNull);
    expect(await repo.supplementMetadata(pureDrama), isNull);
    await expectLater(
      repo.enqueueDownloads(DramaDetail(pureDrama, [episode]), [episode]),
      throwsA(isA<AppFailure>()),
    );
    expect(bridge.calls, isEmpty);
  });

  test('source status and jobs map module state with home probe', () async {
    final bridge = FakeBridge();
    final repo = repository(bridge);
    final status = await repo.sourceStatus('hongguo-js');
    expect(status.source, 'hongguo-js');
    expect(status.stage, '模組已啟用');
    final job = await repo.startSourceJob('hongguo-js', 'update');
    expect(job.operation, 'update');
    expect(bridge.methods, ['home']);
    final cancelled = await repo.cancelSourceJob('hongguo-js');
    expect(cancelled.source, 'hongguo-js');
  });

  test('signing missing preflight fails formally without invoking JS', () async {
    final bridge = FakeBridge(signingConfigured: false);
    final repo = repository(bridge);
    await expectLater(
      repo.catalog('hongguo-js'),
      throwsA(
        isA<AppFailure>().having(
          (error) => error.code,
          'code',
          'pure_core_signing_missing',
        ),
      ),
    );
    expect(bridge.methods, isEmpty);
    // Background job reports status instead of throwing repeatedly.
    final job = await repo.startSourceJob('hongguo-js', 'checkCatalog');
    expect(job.error, contains('未注入簽章'));
    expect(bridge.methods, isEmpty);
  });

  test('disabled and conflict preflight error codes', () async {
    final disabled = repository(FakeBridge(enabled: false));
    await expectLater(
      disabled.categories('hongguo-js'),
      throwsA(
        isA<AppFailure>().having(
          (error) => error.code,
          'code',
          'pure_core_disabled',
        ),
      ),
    );
    final conflict = repository(FakeBridge(conflict: true));
    await expectLater(
      conflict.detail(pureDrama),
      throwsA(
        isA<AppFailure>().having(
          (error) => error.code,
          'code',
          'pure_core_conflict',
        ),
      ),
    );
  });
}
