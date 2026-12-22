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

    // Chen #2985: 站方串流驗證未通過 (playlist/segment) —
    // the Dart probe was stricter than the embed player and
    // mpv, and its failure masked stage/status.
    test('probe failure classes discriminate stage/status', () {
      String cls({
        String stage = 'playlist',
        int status = 0,
        int segmentStatus = 0,
        String kind = 'unknown',
        String errorKind = '',
      }) => verificationJavrateProbeClass(
        stage: stage,
        status: status,
        segmentStatus: segmentStatus,
        kind: kind,
        errorKind: errorKind,
      );
      expect(cls(status: 403), 'forbidden');
      expect(cls(stage: 'segment', status: 200, segmentStatus: 403, kind: 'hls'),
          'forbidden');
      expect(cls(status: 404), 'not-found');
      expect(cls(stage: 'variant', status: 200, segmentStatus: 410),
          'not-found');
      expect(cls(status: 429), 'rate-limited');
      expect(cls(status: 503), 'server-error');
      expect(cls(status: 200, kind: 'unknown'), 'not-hls');
      expect(cls(status: 200, kind: 'hls'), 'no-segment');
      expect(cls(errorKind: 'timeout'), 'timeout');
      expect(cls(errorKind: 'network'), 'network');
    });

    test('bound inconclusive probe opens, definitive/unbound fail', () {
      // Dart-fingerprint-shaped failures of a provenance-
      // bound stream: mpv judges with browser-like headers.
      for (final classes in [
        ['forbidden'],
        ['forbidden', 'not-hls', 'timeout'],
        ['network', 'server-error'],
      ]) {
        expect(
          verificationJavrateProbeDisposition(bound: true, classes: classes),
          'open-bound-unprobed',
          reason: '$classes',
        );
      }
      // Gone / throttled / segmentless still fail formally.
      for (final classes in [
        ['not-found'],
        ['forbidden', 'rate-limited'],
        ['no-segment'],
        <String>[],
      ]) {
        expect(
          verificationJavrateProbeDisposition(bound: true, classes: classes),
          'fail',
          reason: '$classes',
        );
      }
      // Unbound held DOM address never opens unprobed.
      expect(
        verificationJavrateProbeDisposition(
          bound: false,
          classes: const ['forbidden'],
        ),
        'fail',
      );
    });

    test('redirect-final resolution, set-cookie replay, body sniff', () {
      // Relative segment resolves against the signed CDN
      // address the playlist redirected to, not the origin.
      final finalUrl = verificationProbeFinalUrl(
        'https://www.javrate.com/hls/abc.m3u8',
        const ['https://cdn.example/signed/abc/master.m3u8?tok=1'],
      );
      expect(finalUrl, 'https://cdn.example/signed/abc/master.m3u8?tok=1');
      expect(
        verificationFirstSegmentUrl(
          '#EXTM3U\n#EXTINF:6,\nseg1.ts\n',
          finalUrl,
        ),
        'https://cdn.example/signed/abc/seg1.ts',
      );
      // Master variants all listed, resolved, deduplicated.
      expect(
        verificationVariantUrls(
          '#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nlow.m3u8\n'
          '#EXT-X-STREAM-INF:BANDWIDTH=2\nhigh.m3u8\nlow.m3u8\n',
          finalUrl,
        ),
        [
          'https://cdn.example/signed/abc/low.m3u8',
          'https://cdn.example/signed/abc/high.m3u8',
        ],
      );
      // Playlist Set-Cookie token replays to the segment;
      // same-name wins, empty deletes, attributes stripped.
      expect(
        verificationMergeCookieHeader('session=1; tok=old', const [
          'tok=new; Path=/; HttpOnly',
          'cdn=2; Secure',
        ]),
        'session=1; tok=new; cdn=2',
      );
      expect(
        verificationMergeCookieHeader('session=1; tok=old', const [
          'tok=; Path=/',
        ]),
        'session=1',
      );
      // HLS sniffed from body, not the .m3u8 address shape.
      expect(
        verificationStreamBodyKind(
          '#EXTM3U\n#EXTINF:6,\nseg.ts\n',
          'application/octet-stream',
          'https://cdn.example/signed/abc?tok=1',
        ),
        'hls',
      );
      expect(
        verificationStreamBodyKind(
          'binary',
          'video/mp4',
          'https://cdn.example/v.mp4?next=.m3u8',
        ),
        'direct',
      );
      expect(
        verificationStreamBodyKind(
          '<html>Just a moment</html>',
          'text/html',
          'https://cdn.example/abc.m3u8',
        ),
        'unknown',
      );
    });

    test('bound capture referer is the v2-player line', () {
      expect(
        verificationJavrateStreamReferer(
          detailUrl: 'https://www.javrate.com/movie/detail/abc.html',
          lines: const [
            'https://ads.example/embed/x',
            'https://player.example/v2-player/abc',
          ],
        ),
        'https://player.example/v2-player/abc',
      );
      expect(
        verificationJavrateStreamReferer(
          detailUrl: 'https://www.javrate.com/movie/detail/abc.html',
        ),
        'https://www.javrate.com/movie/detail/abc.html',
      );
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
      // Accept matches the browser fetch and mpv/ffmpeg;
      // the probe previously sent none.
      expect(variants.first['Accept'], '*/*');
      // Full player-page referer variant second.
      expect(variants[1]['Referer'], 'https://player.example/v2-player/abc');
      // Full referer without Origin is probed too, and no
      // variant repeats another.
      expect(
        variants.any(
          (v) =>
              v['Referer'] == 'https://player.example/v2-player/abc' &&
              !v.containsKey('Origin'),
        ),
        isTrue,
      );
      final shapes = variants
          .map((v) => v.entries.map((e) => '${e.key}=${e.value}').join('\n'))
          .toList();
      expect(shapes.toSet().length, shapes.length);
      // Empty cookie collapses duplicates instead of
      // re-probing identical header sets.
      final bare = verificationJavrateHeaderVariants(
        referer: 'https://player.example/v2-player/abc',
        userAgent: 'UA',
      );
      final bareShapes = bare
          .map((v) => v.entries.map((e) => '${e.key}=${e.value}').join('\n'))
          .toList();
      expect(bareShapes.toSet().length, bareShapes.length);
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
