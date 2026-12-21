import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

// Chen #2979: javrate still produced no valid playback URL.
// Root causes pinned here: the activation hold expired into
// the unsigned detail-DOM playlist without ever resolving the
// v2-player iframe line; the guard's URL-only stream dedup
// suppressed the activated player's bound re-fetch of that
// same address; several text scans missed the v2-player
// segment; and a probe that proved nothing still opened mpv.
void main() {
  group('fix-javrate playback chain', () {
    test('v2-player line recognized and resolved first', () {
      expect(
        verificationJavrateIsPlayerLine(
          'https://player.example/v2-player/abc123',
        ),
        isTrue,
      );
      expect(
        verificationJavrateIsPlayerLine(
          'https://www.javrate.com/v2-player?id=abc',
        ),
        isTrue,
      );
      expect(
        verificationJavrateIsPlayerLine(
          'https://www.javrate.com/movie/detail/abc.html',
        ),
        isFalse,
      );
      final ordered = verificationJavrateLineOrder([
        'https://ads.example/embed/x',
        'https://player.example/v2-player/abc',
        'https://other.example/player/y',
        'https://player.example/v3-player/def',
      ]);
      expect(ordered, [
        'https://player.example/v2-player/abc',
        'https://player.example/v3-player/def',
        'https://ads.example/embed/x',
        'https://other.example/player/y',
      ]);
    });

    test('hold expiry resolves lines, never opens DOM unprobed', () {
      expect(verificationJavrateHoldExpiry(hasLines: true), 'resolve-lines');
      expect(verificationJavrateHoldExpiry(hasLines: false), 'probe-held');
      // Bounded activation retries inside the hold.
      expect(verificationJavrateActivationRetryDue(0), isFalse);
      expect(verificationJavrateActivationRetryDue(6), isTrue);
      expect(verificationJavrateActivationRetryDue(12), isTrue);
      expect(verificationJavrateActivationRetryDue(20), isFalse);
    });

    test('probe accepts only proven playlist+segment', () {
      // Playlist opens, segment 403: the #2979 failure shape.
      expect(
        verificationJavrateProbeAccepts(
          status: 200,
          playlist: true,
          segmentStatus: 403,
          isHls: true,
        ),
        isFalse,
      );
      // Master playlist, segment never reached (status 0):
      // proves nothing, must not open mpv.
      expect(
        verificationJavrateProbeAccepts(
          status: 200,
          playlist: true,
          segmentStatus: 0,
          isHls: true,
        ),
        isFalse,
      );
      expect(
        verificationJavrateProbeAccepts(
          status: 200,
          playlist: true,
          segmentStatus: 206,
          isHls: true,
        ),
        isTrue,
      );
      expect(
        verificationJavrateProbeAccepts(
          status: 403,
          playlist: false,
          segmentStatus: 0,
          isHls: true,
        ),
        isFalse,
      );
      // mp4 needs only its own 2xx.
      expect(
        verificationJavrateProbeAccepts(
          status: 200,
          playlist: true,
          segmentStatus: 0,
          isHls: false,
        ),
        isTrue,
      );
    });

    test('ad/preview streams rejected for javrate', () {
      expect(
        verificationJavrateStreamRejected(
          'https://cdn.example/preview/abc.mp4',
        ),
        isTrue,
      );
      expect(
        verificationJavrateStreamRejected(
          'https://cdn.example/ads/preroll.m3u8',
        ),
        isTrue,
      );
      expect(
        verificationJavrateStreamRejected(
          'https://cdn.example/hls/abc/master.m3u8',
        ),
        isFalse,
      );
    });

    test('guard dedup keeps bound re-fetch; scans see v2-player', () {
      final javrate = humanVerificationConfigs['javrate']!;
      final guard = verificationGuardScript(javrate);
      // Provenance-keyed stream dedup: DOM sighting must not
      // suppress the playAjax re-fetch of the same address.
      expect(guard, contains('meta.playAjax || meta.serverAjax'));
      expect(guard, contains("? 'ajax' : 'dom'"));
      // v2-player segment in guard embed scan + iframe scrub.
      expect(guard, contains(r'v\d+-player'));
      // Jable guard allowlist untouched by the javrate work.
      final jableGuard = verificationGuardScript(
        humanVerificationConfigs['jable']!,
      );
      expect(jableGuard, contains("const allowed = ['jable.tv'"));
      expect(jableGuard, contains("const dtvSourceId = 'jable';"));
    });

    test('header variants bind session/referer/origin', () {
      final variants = verificationJavrateHeaderVariants(
        referer: 'https://player.example/v2-player/abc',
        userAgent: 'UA',
        cookieHeader: 'session=1',
      );
      // Browser-like first: origin-only Referer + Origin of
      // the PLAYER page (the page that obtained the stream),
      // session cookie presented.
      expect(variants.first['Referer'], 'https://player.example/');
      expect(variants.first['Origin'], 'https://player.example');
      expect(variants.first['Cookie'], 'session=1');
      // Full player-page referer variant second.
      expect(variants[1]['Referer'], 'https://player.example/v2-player/abc');
    });
  });

  group('fix-javrate six categories audit', () {
    final javrate = humanVerificationConfigs['javrate']!;
    // Harvested nav shapes: /movie/new + /menu/<slug> listings
    // and /movie/demosaic are the evidenced listing shapes;
    // the 中文字幕 slug here is a fixture shape only — the
    // audit pins order/exclusion/distinctness, not that slug.
    final rows = [
      {'name': '標籤找A片', 'url': 'https://www.javrate.com/tags'},
      {'name': 'AV女優', 'url': 'https://www.javrate.com/actors'},
      {'name': 'A片廠商', 'url': 'https://www.javrate.com/studios'},
      {'name': '官方電報群', 'url': 'https://www.javrate.com/telegram'},
      {'name': '成人直播', 'url': 'https://www.javrate.com/live'},
      {'name': '分類找片', 'url': 'https://www.javrate.com/categories'},
      {'name': '最多人看', 'url': 'https://www.javrate.com/hot'},
      {'name': '無碼破解', 'url': 'https://www.javrate.com/movie/demosaic'},
      {'name': '中文字幕', 'url': 'https://www.javrate.com/menu/subtitle'},
      {'name': '國產AV', 'url': 'https://www.javrate.com/menu/chinese'},
      {'name': '日本A片', 'url': 'https://www.javrate.com/menu/censored'},
      {'name': '無碼A片', 'url': 'https://www.javrate.com/menu/uncensored'},
      {'name': '最新A片', 'url': 'https://www.javrate.com/movie/new'},
    ];

    test('exactly six chips in site order, junk excluded', () {
      final site = verificationSiteCategories(javrate, rows);
      expect(site.map((c) => c.name).toList(), [
        '最新更新',
        '無碼A片',
        '日本A片',
        '國產AV',
        '中文字幕',
        '無碼破解',
      ]);
      // Every chip is a distinct listing, never the landing
      // page duplicated under another name.
      expect(site.map((c) => c.url).toSet().length, 6);
      for (final category in site) {
        expect(category.url, isNot('https://www.javrate.com/'));
        expect(category.url, isNot('https://www.javrate.com'));
      }
    });

    test('cards/posters: only detail works, poster preserved', () {
      for (final junk in [
        ('AV女優', 'https://www.javrate.com/actors'),
        ('標籤找A片', 'https://www.javrate.com/tags/abc'),
        ('無碼A片', 'https://www.javrate.com/menu/uncensored'),
        ('某女優名字', 'https://www.javrate.com/actor/detail/uuid-1.html'),
      ]) {
        expect(
          isVerificationCatalogCard(
            junk.$1,
            junk.$2,
            cover: 'https://img.example/p.jpg',
          ),
          isFalse,
          reason: junk.$2,
        );
      }
      expect(
        isVerificationCatalogCard(
          'ABC-123 作品標題',
          'https://www.javrate.com/movie/detail/uuid-1.html',
          cover: 'https://img.example/cover-uuid-1.jpg',
        ),
        isTrue,
      );
      final covers = verificationCoverCandidates([
        '//img.example/cover-uuid-1.jpg',
      ], 'https://www.javrate.com/menu/uncensored');
      expect(covers, ['https://img.example/cover-uuid-1.jpg']);
    });

    test('load more: every category offers distinct next shapes', () {
      final site = verificationSiteCategories(javrate, rows);
      for (final category in site) {
        // Non-empty javrate page always offers 載入更多; the
        // end is proven only by pager exhaustion / shapes.
        expect(
          verificationHasMore(javrate, 1, ''),
          isTrue,
          reason: category.name,
        );
        final candidates = verificationNextPageCandidates(
          javrate,
          category.url,
          2,
        );
        expect(
          candidates.length,
          greaterThanOrEqualTo(3),
          reason: category.name,
        );
        expect(candidates.toSet().length, candidates.length);
        // No candidate re-serves the category page itself.
        for (final candidate in candidates) {
          expect(candidate, isNot(category.url), reason: category.name);
        }
        // Site next link wins when harvested.
        final withSiteNext = verificationNextPageCandidates(
          javrate,
          category.url,
          2,
          siteNext: '${category.url}?page=2',
        );
        expect(withSiteNext.first, '${category.url}?page=2');
      }
    });
  });
}
