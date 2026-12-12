import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/core_bridge.dart';
import 'package:hgtv/models.dart';

const seriesId = '1234567890';
const pureDrama = Drama(
  id: 'hongguo:$seriesId',
  source: 'hongguo',
  sourceId: seriesId,
  title: '合成短劇',
);

class FakeBridge {
  FakeBridge({
    this.enabled = true,
    this.signingConfigured = true,
    this.conflict = false,
    this.rankingBoardsFail = false,
    this.rankingBoardsMalformed = false,
    this.seasonsDiscoveryRejected = false,
  });

  final bool enabled;
  final bool signingConfigured;
  final bool conflict;
  bool rankingBoardsFail;
  final bool rankingBoardsMalformed;
  final bool seasonsDiscoveryRejected;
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
              'name': '紅果',
              'version': '1.1.0-dev.23',
              'enabled': enabled,
              'signingConfigured': signingConfigured,
              'conflict': conflict,
            },
          ],
        };
      case 'pureCoreInvoke':
        if (seasonsDiscoveryRejected &&
            input['customMethod'] == 'seriesSeasons') {
          throw AppFailure(
            '片源 JS 非同步工作遭拒或執行失敗（DISCOVERY_REJECTED）',
            code: 'pure_core_failed',
          );
        }
        if (rankingBoardsFail && input['customMethod'] == 'rankingBoards') {
          throw AppFailure('紅果榜單請求失敗（合成）', code: 'pure_core_failed');
        }
        return switch (input['customMethod']) {
          'home' => {
            'class': [
              {'type_id': 'app:discover:all', 'type_name': '全部'},
              {'type_id': 'app:discover:playlet', 'type_name': '真人剧'},
              {'type_id': 'app:discover:motion_comic', 'type_name': '漫剧'},
              {'type_id': 'app:discover:ai_playlet', 'type_name': 'AI剧'},
              {'type_id': 'app:discover:subscribe', 'type_name': '新剧预约'},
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
          'rankingBoards' =>
            rankingBoardsMalformed
                ? {
                    'items': [
                      {'id': 'bogus', 'name': 'x', 'source': 'hongguo'},
                    ],
                  }
                : {
                    'items': [
                      {
                        'id': 'hongguo-app:all:ranklist_new_sc',
                        'name': '新劇榜',
                        'description': '',
                        'source': 'hongguo',
                      },
                      {
                        'id': 'hongguo-app:all:ranklist_hot_sc',
                        'name': '熱播榜',
                        'description': '',
                        'source': 'hongguo',
                      },
                      {
                        'id': 'hongguo-app:human:human_hot_sc',
                        'name': '真人熱播榜',
                        'description': '',
                        'source': 'hongguo',
                      },
                    ],
                  },
          'rankings' => {
            'page': 1,
            'pagecount': 1,
            'list': [
              {..._vod(), 'vod_rank': 1, 'vod_metric': '熱度 100'},
            ],
          },
          'recommendations' => {
            'page': 1,
            'pagecount': 2,
            'hasMore': true,
            'list': [_vod()],
          },
          'feed' => {
            'page': 1,
            'pagecount': 2,
            'hasMore': true,
            'list': [_vod()],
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
      case 'rankingBoards':
        if (rankingBoardsFail) {
          throw AppFailure('紅果榜單請求失敗（合成）', code: 'pure_core_failed');
        }
        // Native boards: the four legacy Hongguo hot boards are the
        // official website ranking; JS App API boards are not listed.
        return {
          'items': [
            {'id': 'hongguo-hot', 'source': 'hongguo', 'name': '總熱播榜'},
            {'id': 'hongguo-real', 'source': 'hongguo', 'name': '真人劇榜'},
            {'id': 'hongguo-ai', 'source': 'hongguo', 'name': 'AI劇榜'},
            {'id': 'hongguo-comic', 'source': 'hongguo', 'name': '漫劇榜'},
            {'id': 'huangdou-all', 'source': 'huangdou', 'name': '總榜'},
          ],
        };
      case 'rankings':
        return {
          'boardId': input['board'],
          'page': input['cacheOnly'] == true ? 5 : input['page'],
          'hasMore': false,
          'fetchedAt': '2026-12-12T00:00:00Z',
          'stale': input['cacheOnly'] == true,
          'items': [
            {
              'rank': 1,
              'metric': '1亿热度',
              'drama': {
                'id': 'hongguo:$seriesId',
                'source': 'hongguo',
                'sourceId': seriesId,
                'title': '合成短劇',
              },
            },
          ],
        };
      case 'localPlayback':
        return <String, dynamic>{};
      default:
        throw StateError('unexpected native action ${input['action']}');
    }
  }
}

NativeRepository repository(FakeBridge bridge) =>
    NativeRepository(testCallOverride: bridge.call);

void main() {
  test('hongguo routes catalog/search/categories/suggestions to JS', () async {
    final bridge = FakeBridge();
    final repo = repository(bridge);

    final categories = await repo.categories('hongguo');
    expect(categories.map((c) => c.id), [
      '',
      'app:discover:playlet',
      'app:discover:motion_comic',
      'app:discover:ai_playlet',
    ]);

    final page = await repo.catalog(
      'hongguo',
      category: 'app:discover:playlet',
    );
    expect(page.items.single.id, 'hongguo:$seriesId');

    final search = await repo.catalog('hongguo', query: '合成');
    expect(search.items.single.source, 'hongguo');

    expect(await repo.suggestions('合', source: 'hongguo'), ['合成']);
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
      'app:discover:playlet',
      1,
      false,
      <String, dynamic>{'initialBatch': 24},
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
    expect(seasons.single.drama.source, 'hongguo');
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

  test('seasons discovery rejection falls back to current season', () async {
    final bridge = FakeBridge(seasonsDiscoveryRejected: true);
    final repo = repository(bridge);
    final seasons = await repo.seasons(pureDrama);
    expect(seasons, hasLength(1));
    expect(seasons.single.drama.id, pureDrama.id);
  });

  test('cached/local/supplement/download mappings never hit native', () async {
    final bridge = FakeBridge();
    final repo = repository(bridge);
    expect((await repo.cached('hongguo')).items, isEmpty);
    expect((await repo.cachedPreview('hongguo'))?.items, isEmpty);
    final episode = Episode({'id': '111', 'currentEpisode': 1}, 1);
    expect(await repo.localPlayback(pureDrama, episode), isNull);
    expect(await repo.supplementMetadata(pureDrama), isNull);
    await expectLater(
      repo.enqueueDownloads(DramaDetail(pureDrama, [episode]), [episode]),
      throwsA(isA<AppFailure>()),
    );
    // Only the existing-download local playback lookup touched native;
    // no native provider catalog/detail/resolve action was sent.
    expect(bridge.actions, ['localPlayback']);
  });

  test('hot boards are native official; JS boards still route to JS', () async {
    final bridge = FakeBridge();
    final repo = repository(bridge);
    final boards = await repo.rankingBoards();
    // The four legacy hot boards come from the native official
    // website ranking; JS App API boards are not listed.
    expect(boards.map((board) => board.id), contains('hongguo-hot'));
    expect(boards.map((board) => board.id), contains('hongguo-ai'));
    expect(
      boards.map((board) => board.id),
      isNot(contains('hongguo-app:all:ranklist_hot_sc')),
    );
    final page = await repo.rankings('hongguo-app:all:ranklist_hot_sc');
    expect(page.items.single.rank, 1);
    expect(page.items.single.drama.id, 'hongguo:$seriesId');
    expect(page.items.single.metric, '熱度 100');
    final recommendations = await repo.recommendations('short_play');
    expect(recommendations.items.single.source, 'hongguo');
    final more = await repo.recommendations('short_play', more: true);
    expect(more.page, 2);
    expect(bridge.methods, ['rankings', 'recommendations', 'recommendations']);
  });

  test('legacy hongguo-js records migrate to the hongguo identity', () {
    final drama = Drama.fromJson({
      'id': 'hongguo-js:$seriesId',
      'source': 'hongguo-js',
      'sourceId': seriesId,
      'title': '合成短劇',
    });
    expect(drama.id, 'hongguo:$seriesId');
    expect(drama.source, 'hongguo');
  });

  test('source status and jobs map module state with home probe', () async {
    final bridge = FakeBridge();
    final repo = repository(bridge);
    final status = await repo.sourceStatus('hongguo');
    expect(status.source, 'hongguo');
    expect(status.stage, '模組已啟用');
    final job = await repo.startSourceJob('hongguo', 'update');
    expect(job.operation, 'update');
    expect(bridge.methods, ['home']);
    final cancelled = await repo.cancelSourceJob('hongguo');
    expect(cancelled.source, 'hongguo');
  });

  test(
    'signing is host-supplied: no preflight gate on signing state',
    () async {
      final bridge = FakeBridge(signingConfigured: false);
      final repo = repository(bridge);
      // Even a status reply reporting signing unconfigured (older core) must
      // not block: the host supplies signing and the JS runs.
      final page = await repo.catalog('hongguo');
      expect(page.items.single.id, 'hongguo:$seriesId');
      expect(bridge.methods, contains('category'));
      final job = await repo.startSourceJob('hongguo', 'checkCatalog');
      expect(job.error, isNot(contains('未注入')));
    },
  );

  test('rankingBoards hongguo failure propagates as formal error', () async {
    final bridge = FakeBridge(rankingBoardsFail: true);
    final repo = repository(bridge);
    await expectLater(
      repo.rankingBoards(),
      throwsA(
        isA<AppFailure>().having(
          (error) => error.message,
          'message',
          contains('紅果榜單請求失敗'),
        ),
      ),
    );
    // Retry really refetches once the native board list recovers.
    bridge.rankingBoardsFail = false;
    final boards = await repo.rankingBoards();
    expect(boards.first.id, 'hongguo-hot');
    expect(
      bridge.actions.where((action) => action == 'rankingBoards').length,
      2,
    );
  });

  test('cachedRankingTop100 paints legacy boards, not JS boards', () async {
    final bridge = FakeBridge();
    final repo = repository(bridge);
    final cached = await repo.cachedRankingTop100('hongguo-ai');
    expect(cached?.items.single.rank, 1);
    expect(cached?.stale, isTrue);
    expect(cached?.displayUpdated, contains('快取'));
    expect(
      await repo.cachedRankingTop100('hongguo-app:all:ranklist_hot_sc'),
      isNull,
    );
  });

  test('legacy board id rankings use the native official board', () async {
    final bridge = FakeBridge();
    final repo = repository(bridge);
    final page = await repo.rankings('hongguo-hot');
    expect(page.items.single.rank, 1);
    expect(page.items.single.drama.id, 'hongguo:$seriesId');
    final real = await repo.rankings('hongguo-real');
    expect(real.items.single.rank, 1);
    // No JS rankings invoke for legacy boards; native action carries
    // the legacy board id.
    expect(bridge.methods, isNot(contains('rankings')));
    expect(
      bridge.calls
          .where((call) => call['action'] == 'rankings')
          .map((call) => call['board']),
      ['hongguo-hot', 'hongguo-real'],
    );
  });

  test('disabled and conflict preflight error codes', () async {
    final disabled = repository(FakeBridge(enabled: false));
    await expectLater(
      disabled.categories('hongguo'),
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

  test('feed category routes to JS module', () async {
    final bridge = FakeBridge();
    final repo = repository(bridge);
    final feed = await repo.catalog('hongguo', category: '__feed');
    expect(feed.items.single.id, 'hongguo:$seriesId');
    expect(feed.hasMore, isTrue);
    final page2 = await repo.catalog('hongguo', category: '__feed', page: 2);
    expect(page2.items, isNotEmpty);
    final feedCalls = bridge.calls
        .where((c) => c['customMethod'] == 'feed')
        .toList();
    expect(feedCalls.length, 2);
    expect((feedCalls[1]['customArgs'] as List)[1], 'feed_1');
  });

  test('account interface formally unsupported by bundled module', () async {
    final repo = repository(FakeBridge());
    await expectLater(
      repo.pureCoreInvoke('hongguo', 'accountParse', ['profile', '{}']),
      throwsA(
        isA<AppFailure>().having(
          (error) => error.code,
          'code',
          'pure_core_account_unsupported',
        ),
      ),
    );
  });
}
