import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/pure_core_adapter.dart';
import 'package:hgtv/ranking_models.dart';

const seriesId = '1234567890';
const requested = Drama(
  id: 'hongguo:$seriesId',
  source: 'hongguo',
  sourceId: seriesId,
  title: '合成短劇',
);

Map<String, dynamic> vodRow({
  String id = seriesId,
  String playUrl = '',
  String status = 'finished',
}) => {
  'vod_id': id,
  'vod_name': '合成短劇',
  'vod_pic': 'https://example.com/cover.jpg',
  'vod_content': '合成簡介',
  'vod_remarks': '更新至第2集',
  'vod_episodes': 2,
  'vod_play_from': '官方直链',
  'vod_play_url': playUrl,
  'vod_release_status': status,
  'vod_category': '都市',
  'vod_tag': '逆襲,爽劇',
  'vod_views': '123萬',
  'vod_year': '2026',
  'accessible_count': 0,
};

void main() {
  test('categories parse home class list behind 全部', () {
    final categories = PureCoreAdapter.categories({
      'class': [
        {'type_id': 'app:discover:urban', 'type_name': '都市'},
        {'type_id': 'app:discover:urban', 'type_name': '重複'},
        {'type_id': '', 'type_name': '無效'},
      ],
      'filters': <String, dynamic>{},
    });
    expect(categories.map((c) => c.id), ['', '__feed', 'app:discover:urban']);
    expect(categories[1].name, '推薦流');
    expect(categories.last.name, '都市');
  });

  test('catalog isolates identity and keeps vip unknown', () {
    final page = PureCoreAdapter.catalog({
      'page': 1,
      'pagecount': 3,
      'hasMore': true,
      'list': [vodRow(), vodRow(id: 'not-numeric')],
    }, 1);
    expect(page.hasMore, isTrue);
    expect(page.items, hasLength(1));
    final drama = page.items.single;
    expect(drama.id, 'hongguo:$seriesId');
    expect(drama.source, 'hongguo');
    expect(drama.sourceId, seriesId);
    expect(drama.vipStatus, isNull);
    expect(drama.episodesVerified, isFalse);
    expect(drama.canShowEpisodeCount, isFalse);
    expect(drama.tags, ['逆襲', '爽劇']);
    expect(drama.views, '123萬');
    expect(drama.onlineDate, '2026');
  });

  test('search pagecount drives hasMore without hasMore field', () {
    final page = PureCoreAdapter.catalog({
      'page': 2,
      'pagecount': 2,
      'list': [vodRow()],
    }, 2);
    expect(page.hasMore, isFalse);
    expect(page.page, 2);
  });

  test('suggestions dedupe and trim', () {
    expect(
      PureCoreAdapter.suggestions({
        'items': ['合成', '合成', '', '短劇'],
      }),
      ['合成', '短劇'],
    );
  });

  test('detail strictly parses play url and stores no media url', () {
    final detail = PureCoreAdapter.detail({
      'list': [
        vodRow(
          playUrl:
              '第1集\$https://hongguoduanju.com/player/$seriesId/111#'
              '第2集\$https://hongguoduanju.com/player/$seriesId/222#'
              '壞集\$https://example.com/player/$seriesId/333#'
              '錯劇\$https://hongguoduanju.com/player/9999999999/444#'
              '壞路徑\$https://hongguoduanju.com/video/$seriesId/555',
        ),
      ],
    }, requested);
    expect(detail.episodes, hasLength(2));
    expect(detail.episodes.first.id, '111');
    expect(detail.episodes.first.playLine, '官方直链');
    expect(detail.episodes.first.raw.keys, isNot(contains('url')));
    expect(detail.drama.episodes, 2);
    expect(detail.drama.episodesVerified, isTrue);
    expect(detail.drama.canShowEpisodeCount, isTrue);
    expect(detail.drama.vipStatus, isNull);
  });

  test('upcoming detail has no fabricated episodes', () {
    final detail = PureCoreAdapter.detail({
      'list': [vodRow(playUrl: '', status: 'upcoming')],
    }, requested);
    expect(detail.episodes, isEmpty);
    expect(detail.drama.releaseStatus, 'upcoming');
    expect(detail.drama.episodesVerified, isFalse);
  });

  test('detail with empty list throws a formal error', () {
    expect(
      () => PureCoreAdapter.detail({'list': []}, requested),
      throwsFormatException,
    );
    expect(
      () => PureCoreAdapter.detail({
        'list': [vodRow(id: '9999999999')],
      }, requested),
      throwsFormatException,
    );
  });

  test('seasons keep hongguo identity and upcoming state', () {
    final seasons = PureCoreAdapter.seasons({
      'list': [
        {...vodRow(), 'season': 1, 'playable': true, 'status': '已完結'},
        {
          ...vodRow(id: '2222222222', status: 'upcoming'),
          'season': 2,
          'playable': true,
          'status': '即將上線',
        },
      ],
    });
    expect(seasons, hasLength(2));
    expect(seasons.first.drama.source, 'hongguo');
    expect(seasons.first.drama.seriesGroupId, seriesId);
    expect(seasons.last.upcoming, isTrue);
    expect(seasons.last.playable, isFalse);
  });

  test('playback plan uses only verified plan and keeps validated key', () {
    final plan = PureCoreAdapter.playbackPlan({
      'url': 'https://example.com/raw.m3u8',
      'header': {'Authorization': 'Bearer synthetic'},
      'decryptionKey': 'synthetic-key',
      'playbackPlan': {
        'url': 'https://media.hongguoduanju.com/video.m3u8',
        'headers': {'Referer': 'https://hongguoduanju.com/'},
        'decryptionKey': '00112233445566778899AABBCCDDEEFF',
        'quality': 720,
        'qualities': [1080, 720],
        'expiresAt': 1893456000000,
      },
    });
    expect(plan.url, 'https://media.hongguoduanju.com/video.m3u8');
    expect(plan.headers, {'Referer': 'https://hongguoduanju.com/'});
    expect(plan.decryptionKey, '00112233445566778899aabbccddeeff');
    expect(plan.quality, 720);
    expect(plan.qualities, [1080, 720]);
    expect(plan.expiresAt, 1893456000000);
    expect(plan.session, isEmpty);
    expect(plan.hasAlternative, isFalse);
  });

  test('playback plan without verified plan throws', () {
    expect(
      () => PureCoreAdapter.playbackPlan({
        'url': 'https://example.com/raw.m3u8',
      }),
      throwsFormatException,
    );
  });

  test('module status mapping and preflight states', () {
    final ready = PureCoreModuleStatus.fromSourcesReply({
      'modules': [
        {
          'id': 'hongguo',
          'name': '紅果',
          'version': '1.1.0-dev.23',
          'enabled': true,
          'signingConfigured': true,
          'signingSource': 'builtin',
        },
      ],
    });
    expect(ready.ready, isTrue);
    expect(ready.signingSource, 'builtin');
    expect(PureCoreAdapter.status(ready.raw).stage, '模組已啟用');

    // Signing is host-supplied: an older reply without signing fields (or
    // reporting it unconfigured) does not block readiness.
    final missing = PureCoreModuleStatus.fromSourcesReply({
      'modules': [
        {'id': 'hongguo', 'enabled': true, 'signingConfigured': false},
      ],
    });
    expect(missing.ready, isTrue);
    expect(missing.signingSource, isEmpty);
    expect(PureCoreAdapter.status(missing.raw).stage, '模組已啟用');
    expect(PureCoreAdapter.status(missing.raw).source, 'hongguo');

    final local = PureCoreModuleStatus.fromSourcesReply({
      'modules': [
        {
          'id': 'hongguo',
          'enabled': true,
          'signingConfigured': true,
          'signingSource': 'local',
        },
      ],
    });
    expect(local.signingSource, 'local');
    final bogus = PureCoreModuleStatus.fromSourcesReply({
      'modules': [
        {'id': 'hongguo', 'enabled': true, 'signingSource': 'synthetic'},
      ],
    });
    expect(bogus.signingSource, isEmpty);
  });

  test('rankingBoards all-dropped reply is a formal error', () {
    expect(
      () => PureCoreAdapter.rankingBoards({
        'items': [
          {'id': 'bogus', 'name': 'x', 'source': 'hongguo'},
          {'id': 'hongguo-app:all:ranklist_hot_sc', 'name': '', 'source': 'hongguo'},
        ],
      }),
      throwsFormatException,
    );
    expect(
      () => PureCoreAdapter.rankingBoards({'items': <dynamic>[]}),
      throwsFormatException,
    );
    final boards = PureCoreAdapter.rankingBoards({
      'items': [
        {
          'id': 'hongguo-app:all:ranklist_hot_sc',
          'name': '熱播榜',
          'source': 'hongguo',
        },
      ],
    });
    expect(boards.single.id, 'hongguo-app:all:ranklist_hot_sc');
  });

  test('legacy hongguo board ids resolve with hot-board preference', () {
    RankingBoard board(String id) =>
        RankingBoard(id: id, source: 'hongguo', name: id);
    final boards = [
      board('hongguo-app:all:ranklist_new_sc'),
      board('hongguo-app:all:ranklist_hot_sc'),
      board('hongguo-app:human:human_new_sc'),
      board('hongguo-app:human:human_hot_sc'),
      board('hongguo-app:ai_playlet:ai_new_sc'),
      board('hongguo-app:ai_playlet:ai_hot_sc'),
      board('hongguo-app:comic_series_rank:comic_new_sc'),
    ];
    expect(
      RankingBoard.resolveLegacyHongguoBoard('hongguo-hot', boards)?.id,
      'hongguo-app:all:ranklist_hot_sc',
    );
    expect(
      RankingBoard.resolveLegacyHongguoBoard('hongguo-real', boards)?.id,
      'hongguo-app:human:human_hot_sc',
    );
    expect(
      RankingBoard.resolveLegacyHongguoBoard('hongguo-ai', boards)?.id,
      'hongguo-app:ai_playlet:ai_hot_sc',
    );
    // No *_hot_sc board in the group: first board wins.
    expect(
      RankingBoard.resolveLegacyHongguoBoard('hongguo-comic', boards)?.id,
      'hongguo-app:comic_series_rank:comic_new_sc',
    );
    expect(
      RankingBoard.resolveLegacyHongguoBoard('hongguo-hot', const []),
      isNull,
    );
    expect(
      RankingBoard.resolveLegacyHongguoBoard('huangdou-all', boards),
      isNull,
    );
  });

  test('series id extraction accepts hongguo and legacy identities', () {
    expect(PureCoreAdapter.seriesIdOf(requested), seriesId);
    expect(
      PureCoreAdapter.seriesIdOf(
        const Drama(id: 'hongguo-js:$seriesId', source: 'hongguo-js', title: 'x'),
      ),
      seriesId,
    );
    expect(
      PureCoreAdapter.seriesIdOf(
        const Drama(id: 'duoduo:$seriesId', source: 'duoduo', title: 'x'),
      ),
      isEmpty,
    );
  });

  test('danmaku parses items sorted and nextMs', () {
    final page = PureCoreAdapter.danmaku({
      'episodeId': '123',
      'startMs': 0,
      'nextMs': 60000,
      'items': [
        {'timeMs': 5000, 'text': '後', 'color': 16711680},
        {'timeMs': 1000, 'text': '先', 'color': 0},
        {'timeMs': 2000, 'text': '  ', 'color': 0},
      ],
    });
    expect(page.nextMs, 60000);
    expect(page.items.map((i) => i.text), ['先', '後']);
    expect(page.items.last.color, 16711680);
  });
}
