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
    this.nativeCatalogFail = false,
    this.detailEmpty = false,
    this.nativeDetailFail = false,
    this.headerNotApproved = false,
    this.http444 = false,
    this.play444 = false,
    this.playBare = false,
  });

  final bool enabled;
  final bool signingConfigured;
  final bool conflict;
  bool rankingBoardsFail;
  final bool rankingBoardsMalformed;
  final bool seasonsDiscoveryRejected;
  bool nativeCatalogFail;
  bool detailEmpty;
  bool nativeDetailFail;
  bool headerNotApproved;
  bool http444;
  bool play444;
  bool playBare;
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
        if (headerNotApproved &&
            (input['customMethod'] == 'detail' ||
                input['customMethod'] == 'seriesSeasons')) {
          throw AppFailure(
            '片源 JS 非同步工作遭拒或執行失敗（DTV_FETCH_HEADER_NOT_APPROVED:x-gorgon）',
            code: 'pure_core_failed',
          );
        }
        if (play444 && input['customMethod'] == 'play') {
          throw AppFailure(
            '片源 JS 非同步工作遭拒或執行失敗（HTTP_444）',
            code: 'pure_core_failed',
          );
        }
        if (playBare && input['customMethod'] == 'play') {
          throw AppFailure('播放解析失敗', code: 'pure_core_failed');
        }
        if (http444 &&
            (input['customMethod'] == 'detail' ||
                input['customMethod'] == 'seriesSeasons')) {
          throw AppFailure(
            '片源 JS 非同步工作遭拒或執行失敗（HTTP_444）',
            code: 'pure_core_failed',
          );
        }
        if (detailEmpty && input['customMethod'] == 'detail') {
          throw AppFailure(
            'App 接口返回空正文（EMPTY_RESPONSE） (stage=js attempts=1 session_reset=false)',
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
            {'id': 'huangju-hot', 'source': 'huangju', 'name': '熱門榜'},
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
      case 'categories':
        // Native 1.0.7 category menu.
        return {
          'items': [
            {'id': '', 'name': '全部'},
            {'id': 'short_play', 'name': '真人劇'},
            {'id': 'comic_series', 'name': '漫劇'},
            {'id': 'ai_series', 'name': 'AI 劇'},
          ],
        };
      case 'catalog':
      case 'cached':
      case 'cachedPreview':
        if (nativeCatalogFail && input['action'] == 'catalog') {
          throw AppFailure('紅果 App 接口未返回有效資料（合成）');
        }
        return {
          'items': [
            {
              'id': 'hongguo:$seriesId',
              'source': 'hongguo',
              'sourceId': seriesId,
              'title': '合成短劇',
              'category': '古裝',
            },
          ],
          'page': input['page'] ?? 1,
          'hasMore': false,
          'fresh': true,
        };
      case 'detail':
        if (nativeDetailFail) {
          throw AppFailure(
            'detail stages exhausted: EMPTY_RESPONSE (stage=detail_v5 status=200 body_bytes=0)',
          );
        }
        return {
          'drama': {
            'id': 'hongguo:$seriesId',
            'source': 'hongguo',
            'sourceId': seriesId,
            'title': '合成短劇',
          },
          'chapters': [
            {
              'id': 'hongguo:$seriesId:111',
              'source': 'hongguo',
              'title': '第1集',
              'videoUrl': 'hongguo-cenc://111',
              'currentEpisode': 1,
            },
            {
              'id': 'hongguo:$seriesId:222',
              'source': 'hongguo',
              'title': '第2集',
              'videoUrl': 'hongguo-cenc://222',
              'currentEpisode': 2,
            },
          ],
          'warning': '',
        };
      case 'seasons':
        return {
          'items': [
            {
              'drama': {
                'id': 'hongguo:$seriesId',
                'source': 'hongguo',
                'sourceId': seriesId,
                'title': '合成短劇',
                'episodes': 2,
              },
              'number': 1,
              'label': '第1季',
              'playable': true,
            },
          ],
          'warning': '',
        };
      case 'resolve':
        return {
          'url': 'https://media.hongguoduanju.com/native.m3u8',
          'headers': <String, String>{},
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
  test('hongguo categories native; search/suggestions stay JS', () async {
    final bridge = FakeBridge();
    final repo = repository(bridge);

    final categories = await repo.categories('hongguo');
    expect(categories.map((c) => c.id), [
      '',
      'short_play',
      'comic_series',
      'ai_series',
    ]);
    expect(categories.map((c) => c.name), ['全部', '真人劇', '漫劇', 'AI 劇']);

    // Saved JS discover ids map onto the native genre keys.
    final page = await repo.catalog(
      'hongguo',
      category: 'app:discover:playlet',
    );
    expect(page.items.single.id, 'hongguo:$seriesId');
    final comic = await repo.catalog('hongguo', category: 'comic_series');
    expect(comic.items.single.category, '古裝');
    final ai = await repo.catalog(
      'hongguo',
      category: 'app:discover:ai_playlet',
      page: 2,
    );
    expect(ai.page, 2);

    final search = await repo.catalog('hongguo', query: '合成');
    expect(search.items.single.source, 'hongguo');

    expect(await repo.suggestions('合', source: 'hongguo'), ['合成']);
    // Only search/suggestions went through the JS module; categories
    // used the native catalog action with mapped ids and no query.
    expect(bridge.methods, ['search', 'suggestions']);
    final catalogCalls = bridge.calls
        .where((call) => call['action'] == 'catalog')
        .toList();
    expect(catalogCalls.map((call) => call['category']), [
      'short_play',
      'comic_series',
      'ai_series',
    ]);
    expect(
      catalogCalls.every(
        (call) => call['source'] == 'hongguo' && call['query'] == '',
      ),
      isTrue,
    );
    final searchCall = bridge.calls.firstWhere(
      (call) => call['customMethod'] == 'search',
    );
    expect(searchCall['customArgs'], ['合成', false, 1]);
  });

  test('hongguo native category failure never falls back to JS', () async {
    final bridge = FakeBridge(nativeCatalogFail: true);
    final repo = repository(bridge);
    await expectLater(
      repo.catalog('hongguo', category: 'short_play'),
      throwsA(isA<AppFailure>()),
    );
    expect(bridge.methods, isEmpty);
    // Unknown category ids fail formally without any bridge call.
    final callsBefore = bridge.calls.length;
    await expectLater(
      repo.catalog('hongguo', category: 'app:discover:subscribe'),
      throwsA(isA<AppFailure>()),
    );
    expect(bridge.calls.length, callsBefore);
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

  test('JS detail EMPTY_RESPONSE switches to native detail stage', () async {
    final bridge = FakeBridge(detailEmpty: true);
    final repo = repository(bridge);
    final detail = await repo.detail(pureDrama);
    expect(detail.episodes.map((e) => e.id), ['111', '222']);
    expect(detail.episodes.map((e) => e.number), [1, 2]);
    expect(detail.drama.episodesVerified, isTrue);
    // Exactly one JS detail attempt, then the native stage; playback
    // still resolves through the JS play identity.
    expect(bridge.methods, ['detail']);
    expect(bridge.actions, contains('detail'));
    final plan = await repo.resolve(pureDrama, detail.episodes.first);
    expect(plan.url, 'https://media.hongguoduanju.com/video.m3u8');
  });

  test('native detail stage failure keeps stage diagnostics', () async {
    final bridge = FakeBridge(detailEmpty: true, nativeDetailFail: true);
    final repo = repository(bridge);
    await expectLater(
      repo.detail(pureDrama),
      throwsA(
        isA<AppFailure>().having(
          (e) => e.message,
          'message',
          allOf(contains('EMPTY_RESPONSE'), contains('stage=detail_v5')),
        ),
      ),
    );
  });

  test('JS header rejection switches detail and seasons to native', () async {
    final bridge = FakeBridge(headerNotApproved: true);
    final repo = repository(bridge);
    final detail = await repo.detail(pureDrama);
    expect(detail.episodes.map((e) => e.id), ['111', '222']);
    final seasons = await repo.seasons(pureDrama);
    expect(seasons, hasLength(1));
    expect(seasons.single.drama.id, pureDrama.id);
    expect(bridge.actions, containsAll(<String>['detail', 'seasons']));
  });

  test('JS HTTP_444 switches detail and seasons to native', () async {
    final bridge = FakeBridge(http444: true);
    final repo = repository(bridge);
    final detail = await repo.detail(pureDrama);
    expect(detail.episodes.map((e) => e.id), ['111', '222']);
    final seasons = await repo.seasons(pureDrama);
    expect(seasons, hasLength(1));
    expect(seasons.single.drama.id, pureDrama.id);
    expect(bridge.actions, containsAll(<String>['detail', 'seasons']));
  });

  test('JS play HTTP_444 switches resolve to native', () async {
    final bridge = FakeBridge(play444: true);
    final repo = repository(bridge);
    final episode = Episode({'id': '111', 'currentEpisode': 1}, 1);
    final plan = await repo.resolve(pureDrama, episode);
    expect(plan.url, 'https://media.hongguoduanju.com/native.m3u8');
    expect(bridge.actions, contains('resolve'));
    final resolveCall = bridge.calls.firstWhere(
      (call) => call['action'] == 'resolve',
    );
    expect((resolveCall['chapter'] as Map)['id'], 'hongguo:$seriesId:111');
  });

  test('JS play bare failure switches resolve to native', () async {
    final bridge = FakeBridge(playBare: true);
    final repo = repository(bridge);
    final episode = Episode({'id': '111', 'currentEpisode': 1}, 1);
    final plan = await repo.resolve(pureDrama, episode);
    expect(plan.url, 'https://media.hongguoduanju.com/native.m3u8');
    expect(bridge.actions, contains('resolve'));
  });

  test('seasons discovery rejection falls back to current season', () async {
    final bridge = FakeBridge(seasonsDiscoveryRejected: true);
    final repo = repository(bridge);
    final seasons = await repo.seasons(pureDrama);
    expect(seasons, hasLength(1));
    expect(seasons.single.drama.id, pureDrama.id);
  });

  test(
    'cached paints native disk cache; local mappings stay native-free',
    () async {
      final bridge = FakeBridge();
      final repo = repository(bridge);
      expect(
        (await repo.cached('hongguo')).items.single.id,
        'hongguo:$seriesId',
      );
      expect(
        (await repo.cachedPreview(
          'hongguo',
          category: 'app:discover:motion_comic',
        ))?.items.single.id,
        'hongguo:$seriesId',
      );
      final cachedCalls = bridge.calls
          .where(
            (call) =>
                call['action'] == 'cached' || call['action'] == 'cachedPreview',
          )
          .toList();
      expect(cachedCalls.map((call) => call['category']), ['', 'comic_series']);
      bridge.calls.clear();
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
    },
  );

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
      // not block: the host supplies signing and the JS runs. Categories
      // are native now and need no module preflight at all.
      final page = await repo.catalog('hongguo');
      expect(page.items.single.id, 'hongguo:$seriesId');
      expect(bridge.actions, contains('catalog'));
      expect(bridge.methods, isNot(contains('category')));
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
    // Native categories do not depend on the JS module state; JS search
    // still preflights and fails formally when disabled.
    expect((await disabled.categories('hongguo')).length, 4);
    await expectLater(
      disabled.catalog('hongguo', query: '合成'),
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
