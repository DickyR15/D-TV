// Round 13 fix tests.
// CI rerun.
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/tmdb_cast.dart';

import 'fixtures.dart';

// Chen 2026-12-23 log round: (1) ppnix 電視劇還是只有一集 —
// the core parsed every episode but the detail repository
// discarded them; (2) GetAV 無碼 withCover complete yet
// captured=0 (capNoImg+capTainted = every card); (3) javrate
// player-fetch hung the full 8s window twice, result=none.
// Generic shapes only.
class _CoreDetailRepository extends FixtureRepository {
  _CoreDetailRepository(this.result);
  final DramaDetail result;
  Drama? requested;

  @override
  Future<DramaDetail> detail(Drama drama) async {
    requested = drama;
    return result;
  }
}

Episode _ppnixEpisode(int order, {int infoid = 8945}) => Episode({
  'id': 'ppnix:tv/8945:$order',
  'source': 'ppnix',
  'title': '第$order集',
  'currentEpisode': order,
  'pageUrl': 'https://www.ppnix.com/info/m3u8/$infoid/$order.m3u8',
  'videoUrl': 'https://www.ppnix.com/info/m3u8/$infoid/$order.m3u8',
  'referer': 'https://www.ppnix.com/tw/tv/8945.html',
}, order);

const _card = Drama(
  id: 'ppnix:tw/tv/8945.html',
  source: 'ppnix',
  sourceId: 'tw/tv/8945.html',
  title: '範例劇',
  episodes: 1,
);

void main() {
  group('ppnix core episodes', () {
    test('bound stream shape binds to the card numeric id', () {
      expect(verificationPpnixBoundStream(_card, _ppnixEpisode(2)), isTrue);
      // Another work's infoid never binds.
      expect(
        verificationPpnixBoundStream(_card, _ppnixEpisode(2, infoid: 9999)),
        isFalse,
      );
      // A detail-page address is not a bound stream.
      expect(
        verificationPpnixBoundStream(
          _card,
          Episode({
            'id': 'ppnix:tw/tv/8945.html',
            'title': '範例劇',
            'currentEpisode': 1,
          }, 1),
        ),
        isFalse,
      );
    });

    test('detail adopts every bound core episode', () async {
      final inner = _CoreDetailRepository(
        DramaDetail(
          const Drama(
            id: 'ppnix:tv/8945',
            source: 'ppnix',
            sourceId: 'tv/8945',
            title: '範例劇',
            episodes: 9,
            tags: ['主演：甲/乙'],
          ),
          [for (var i = 1; i <= 9; i++) _ppnixEpisode(i)],
        ),
      );
      final detail = await VerificationDetailRepository(inner).detail(_card);
      expect(inner.requested?.sourceId, 'tv/8945');
      expect(detail.episodes.length, 9);
      expect(detail.episodes[8].title, '第9集');
      expect(detail.drama.episodes, 9);
      expect(detail.drama.episodesVerified, isTrue);
      // Card identity is preserved for favorites/history.
      expect(detail.drama.id, 'ppnix:tw/tv/8945.html');
      expect(detail.drama.tags, contains('主演：甲/乙'));
    });

    test('unbound core episodes keep the local single episode', () async {
      final inner = _CoreDetailRepository(
        DramaDetail(
          const Drama(
            id: 'ppnix:tv/8945',
            source: 'ppnix',
            sourceId: 'tv/8945',
            title: '範例劇',
            episodes: 3,
          ),
          [for (var i = 1; i <= 3; i++) _ppnixEpisode(i, infoid: 9999)],
        ),
      );
      final detail = await VerificationDetailRepository(inner).detail(_card);
      expect(detail.episodes.length, 1);
      expect(detail.drama.episodes, 1);
    });
  });

  group('javrate fetch-parse window', () {
    test('javrate waits ~4s, other sources keep 8s', () {
      expect(verificationFetchParseAttempts('javrate'), 40);
      expect(
        verificationFetchParseAttempts('javrate') *
            verificationFetchParsePollMs('javrate'),
        4000,
      );
      expect(verificationFetchParseAttempts('getav'), 40);
      expect(
        verificationFetchParseAttempts('getav') *
            verificationFetchParsePollMs('getav'),
        8000,
      );
    });
  });

  group('all-sources verification reminder', () {
    test('only enabled pending sources are listed, all at once', () {
      // Chen 2026-12-23: selecting 全部站源 never prompted for
      // never-opened verification sources. Chen 2026-12-24: one
      // dialog now lists every enabled unverified source and
      // starting walks them sequentially (VerificationQueue,
      // covered in verification_queue_test.dart) instead of
      // rotating one source per entry.
      // Verified sources are not pending, so they never prompt.
      // supjav re-added 2026-12-24 (Chen direction, superseding
      // its deletion): registered again, and it joins the
      // reminder/sequential queue only when enabled, exactly
      // like every other verification source.
      expect(sourceNeedsHumanVerification('supjav'), isTrue);
      expect(humanVerificationConfigs.containsKey('supjav'), isTrue);
      expect(
        verificationPromptEligible(['supjav', 'ppnix'], {'ppnix'}),
        ['ppnix'],
      );
      expect(
        verificationPromptEligible(['supjav', 'ppnix'], {'supjav', 'ppnix'}),
        ['supjav', 'ppnix'],
      );
      // Chen clarification: only enabled sources prompt. A
      // not-enabled verification source never appears, even
      // though it is pending (never opened/verified).
      expect(
        verificationPromptEligible(['ppnix', 'getav', 'javrate'], {'ppnix'}),
        ['ppnix'],
      );
      expect(verificationPromptEligible(['getav'], <String>{}), isEmpty);
      expect(
        verificationPromptEligible(
          ['getav', 'ppnix', 'gimyai'],
          {'ppnix', 'gimyai'},
        ),
        ['ppnix', 'gimyai'],
      );
    });
  });

  group('getav poster bytes fetch fallback', () {
    test('extraction fetches bound covers in-page with a stash', () {
      final script = verificationExtractCardsScript;
      expect(script, contains('__dtvPosterBytes'));
      expect(script, contains('createImageBitmap'));
      expect(script, contains('capFetchApplied'));
      expect(script, contains('capFetchStarted'));
      expect(script, contains('capFetchFailed'));
      // Identity rides the bound address itself.
      expect(script, contains('card.coverDataSrc = cover'));
    });
  });

  group('sex8zy detail poster', () {
    test('posterless detail keeps same-id catalog poster', () {
      const card = Drama(
        id: 'sex8zy:12345',
        source: 'sex8zy',
        title: '測試',
        cover: 'https://img.example/own.jpg',
      );
      const detail = Drama(
        id: 'sex8zy:12345',
        source: 'sex8zy',
        title: '測試',
        description: '簡介',
      );
      expect(card.merge(detail).cover, 'https://img.example/own.jpg');
      // Other strict sources keep the clearing rule.
      const xCard = Drama(
        id: 'xmorex:abc',
        source: 'xmorex',
        title: '測試',
        cover: 'https://img.example/own.jpg',
      );
      const xDetail = Drama(id: 'xmorex:abc', source: 'xmorex', title: '測試');
      expect(xCard.merge(xDetail).cover, isEmpty);
    });
  });

  group('5lxtv detail episodes + duration shapes', () {
    test('core id from card path', () {
      expect(verificationCoreDetailId('5lxtv', 'videos/abc-123'), 'abc-123');
      expect(verificationCoreDetailId('5lxtv', 'abc-123'), 'abc-123');
      expect(verificationCoreDetailId('5lxtv', 'videos/a/b'), isEmpty);
    });

    test('detail unions core episode selector with folded refs', () async {
      Episode ep(int n, String slug) => Episode({
        'id': '5lxtv:$slug',
        'title': '第$n集',
        'currentEpisode': n,
        'pageUrl': 'https://5lxtv.com/videos/$slug',
      }, n);
      final inner = _CoreDetailRepository(
        DramaDetail(
          const Drama(
            id: '5lxtv:work-2',
            source: '5lxtv',
            sourceId: 'work-2',
            title: '範例動漫',
            episodes: 2,
          ),
          [ep(2, 'work-2'), ep(3, 'work-3')],
        ),
      );
      const card = Drama(
        id: '5lxtv:videos/work-2',
        source: '5lxtv',
        sourceId: 'videos/work-2',
        title: '範例動漫',
        episodes: 3,
        badge: '共3集',
      );
      final detail = await VerificationDetailRepository(
        inner,
        episodes: const [
          VerificationEpisodeRef(
            number: 1,
            title: '範例動漫 第1集',
            url: 'https://5lxtv.com/videos/work-1',
          ),
        ],
      ).detail(card);
      // Folded refs length 1 -> local single, core segment
      // 2-3 adopted; union keeps every bound episode page.
      expect(detail.episodes.map((e) => e.number), [2, 3]);
      expect(detail.drama.episodes, 2);
    });

    test('precise duration extraction for getav/huaduys', () {
      final script = verificationExtractCardsScript;
      expect(script, contains('preciseDurationOf'));
      expect(script, contains('getav'));
      expect(script, contains('huaduys'));
      // Date-glued times are stripped before matching.
      expect(script, contains(r'\d{4}[-/]'));
    });

    test('windows javrate fetch wait is wall-clock capped, iOS untouched', () {
      expect(verificationFetchParseDeadlineMs('javrate', true), 1200);
      expect(verificationFetchParseDeadlineMs('javrate', false), 0);
      expect(verificationFetchParseDeadlineMs('getav', true), 0);
    });

    test('duplicate cast tag drops, 主演 tag stays', () {
      final tags = detailVisibleTags([
        '導演甲/演員乙,演員丙,演員丁,演員戊',
        '主演：演員乙/演員丙/演員丁/演員戊',
        '劇情',
      ]);
      expect(tags, ['主演：演員乙/演員丙/演員丁/演員戊', '劇情']);
      // No 主演 tag: nothing is a duplicate.
      expect(detailVisibleTags(['演員乙,演員丙']), ['演員乙,演員丙']);
    });
  });
}

// ci retrigger
