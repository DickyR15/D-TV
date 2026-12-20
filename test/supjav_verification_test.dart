import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/catalog_browser.dart';
import 'package:hgtv/detail_screen.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/supjav_verification.dart';
import 'package:hgtv/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fixtures.dart';

class _CoverFixtureRepository extends FixtureRepository {
  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';
}

void main() {
  group('supjav verification allowlist', () {
    test('allows supjav and challenge hosts', () {
      expect(supjavVerificationHostAllowed('supjav.com'), isTrue);
      expect(supjavVerificationHostAllowed('www.supjav.com'), isTrue);
      expect(supjavVerificationHostAllowed('lk1.supremejav.com'), isTrue);
      expect(
        supjavVerificationHostAllowed('challenges.cloudflare.com'),
        isTrue,
      );
    });

    test('blocks lookalike and unrelated hosts', () {
      expect(supjavVerificationHostAllowed('supjav.com.evil.example'), isFalse);
      expect(supjavVerificationHostAllowed('notsupjav.com'), isFalse);
      expect(supjavVerificationHostAllowed('example.com'), isFalse);
    });
  });

  group('human verification registry', () {
    test('supjav and jable share the verification flow', () {
      expect(sourceNeedsHumanVerification('supjav'), isTrue);
      expect(sourceNeedsHumanVerification('jable'), isTrue);
      expect(sourceNeedsHumanVerification('hongguo'), isFalse);
      expect(
        humanVerificationConfigs['jable']!.hostAllowed('jable.tv'),
        isTrue,
      );
      expect(
        humanVerificationConfigs['jable']!.hostAllowed('supjav.com'),
        isFalse,
      );
    });
  });

  group('clearance detection', () {
    test('requires a non-empty cf_clearance cookie', () {
      expect(
        supjavCookieHeaderHasClearance('a=1; cf_clearance=xyz; b=2'),
        isTrue,
      );
      expect(supjavCookieHeaderHasClearance('cf_clearance='), isFalse);
      expect(supjavCookieHeaderHasClearance('a=1'), isFalse);
    });

    test('session round-trips and goes stale after 30 minutes', () {
      final session = SupjavVerificationSession(
        cookieHeader: 'cf_clearance=xyz',
        userAgent: 'UA',
        verifiedAt: DateTime.now().subtract(const Duration(minutes: 31)),
      );
      final restored = SupjavVerificationSession.fromJson(session.toJson());
      expect(restored, isNotNull);
      expect(restored!.stale, isTrue);
      expect(
        SupjavVerificationSession.fromJson({'cookieHeader': 'a=1'}),
        isNull,
      );
    });
  });
  group('catalog card filter', () {
    test('drops language and navigation links', () {
      expect(
        isVerificationCatalogCard('English', 'https://supjav.com/en/'),
        isFalse,
      );
      expect(
        isVerificationCatalogCard('中文', 'https://supjav.com/zh/'),
        isFalse,
      );
      expect(
        isVerificationCatalogCard('日本語', 'https://supjav.com/ja/'),
        isFalse,
      );
      expect(
        isVerificationCatalogCard(
          'Some Category',
          'https://supjav.com/zh/category/x/',
        ),
        isFalse,
      );
    });
    test('keeps work cards', () {
      expect(
        isVerificationCatalogCard(
          'ABC-123 Some Title',
          'https://supjav.com/zh/abc-123.html',
        ),
        isTrue,
      );
    });
  });

  group('ad hijack blocking during stream resolution', () {
    final config = humanVerificationConfigs['supjav']!;

    test('navigation allowlist blocks ad and lookalike hosts', () {
      expect(
        verificationNavigationAllowed(config, 'https://supjav.com/zh/x.html'),
        isTrue,
      );
      expect(
        verificationNavigationAllowed(
          config,
          'https://lk1.supremejav.com/embed/1',
        ),
        isTrue,
      );
      expect(
        verificationNavigationAllowed(
          config,
          'https://playrandom.click/embed/1',
        ),
        isTrue,
      );
      expect(
        verificationNavigationAllowed(
          config,
          'https://challenges.cloudflare.com/cdn-cgi/challenge-platform/x',
        ),
        isTrue,
      );
      expect(verificationNavigationAllowed(config, 'about:blank'), isTrue);
      // Chen 2026-12-20: Upload18.to login page hijacked resolution.
      expect(
        verificationNavigationAllowed(config, 'https://upload18.to/login'),
        isFalse,
      );
      expect(
        verificationNavigationAllowed(
          config,
          'https://supjav.com.evil.example/zh/',
        ),
        isFalse,
      );
      expect(
        verificationNavigationAllowed(config, 'javascript:alert(1)'),
        isFalse,
      );
    });

    test('only a real challenge on an allowlisted host is revealed', () {
      expect(
        verificationRevealAllowed(
          config,
          challenge: true,
          url: 'https://playrandom.click/embed/1',
        ),
        isTrue,
      );
      // Ad/login page: never revealed, challenge flag or not.
      expect(
        verificationRevealAllowed(
          config,
          challenge: false,
          url: 'https://upload18.to/login',
        ),
        isFalse,
      );
      expect(
        verificationRevealAllowed(
          config,
          challenge: true,
          url: 'https://upload18.to/login',
        ),
        isFalse,
      );
      // Ordinary embed page without a challenge stays covered.
      expect(
        verificationRevealAllowed(
          config,
          challenge: false,
          url: 'https://playrandom.click/embed/1',
        ),
        isFalse,
      );
    });

    test('embed frames are filtered to allowlisted lines', () {
      expect(
        verificationAllowedFrames(config, [
          'https://playrandom.click/embed/1',
          'https://upload18.to/banner',
          'https://ads.example/pop',
          'https://lk1.supremejav.com/embed/2',
        ]),
        [
          'https://playrandom.click/embed/1',
          'https://lk1.supremejav.com/embed/2',
        ],
      );
    });

    test('guard script neutralizes popups and off-allowlist redirects', () {
      final script = verificationGuardScript(config);
      expect(script, contains('window.open = () => null'));
      expect(script, contains("'supjav.com'"));
      expect(script, contains("'playrandom.click'"));
      expect(script, contains("'challenges.cloudflare.com'"));
      // upload18 appears only in the ad-host blacklist, never in
      // the navigation allowlist.
      expect(script, contains('mnaspm|upload18'));
      expect(script, isNot(contains("'upload18")));
      // Dart's per-play authorized embed hosts mirror into the
      // guard's navigation checks.
      expect(script, contains('__dtvAuthorizedEmbedHosts'));
    });

    // Chen 2026-12-20 retest: ad page hidden, but all 3 embed lines
    // were hijacked before the 700ms poll extracted a stream.
    test('guard captures streams instantly and reports blocked hosts', () {
      final script = verificationGuardScript(config);
      expect(script, contains('chrome.webview.postMessage'));
      expect(script, contains('DtvGuard'));
      expect(script, contains("post('stream'"));
      expect(script, contains("post('blocked'"));
      // fetch/XHR hooks catch player stream requests as they happen.
      expect(script, contains('origFetch'));
      expect(script, contains('XMLHttpRequest.prototype.open'));
      // Late-injected ad scripts on embed hosts are removed.
      expect(script, contains('onEmbedHost'));
      expect(script, contains('sc.remove()'));
    });

    test('fetch-parse reads embed HTML without executing its scripts', () {
      final script = verificationFetchParseScript(
        'https://playrandom.click/embed/1',
      );
      expect(script, contains("credentials = 'include'"));
      // Wildcard-CORS embeds reject credentialed fetches but answer
      // uncredentialed ones: one omit retry before giving up.
      expect(script, contains("credentials = 'omit'"));
      expect(script, contains('__dtvFetchResult'));
      expect(script, contains('finalUrl'));
      // Diagnosis fields + nested text embeds ride along.
      expect(script, contains('elapsedMs'));
      expect(script, contains('embeds'));
      // No navigation is triggered by the fetch-parse script.
      expect(script, isNot(contains('location.href =')));
      expect(script, isNot(contains('location.assign')));
    });

    test('resolve diagnostics never carry full URLs', () {
      expect(
        verificationUrlShape('https://playrandom.click/embed/abc?t=secret'),
        'host=playrandom.click shape=player',
      );
      expect(
        verificationSanitizedError(
          'Failed to fetch https://playrandom.click/embed/abc?t=secret',
        ),
        'Failed to fetch <url>',
      );
      expect(
        verificationResultSummary(['timeout', 'redirect', 'timeout']),
        'timeout:2,redirect:1',
      );
      expect(verificationResultSummary(const []), '-');
    });

    test('guard captures streams from fetch/XHR response bodies', () {
      final script = verificationGuardScript(
        humanVerificationConfigs['supjav']!,
      );
      expect(script, contains('r.clone().text()'));
      expect(script, contains('responseText'));
    });

    test('categories index fetch harvests only category links', () {
      final script = verificationCategoriesFetchScript(
        'https://jable.tv/categories/',
      );
      expect(script, contains('__dtvCategoriesResult'));
      expect(script, contains(r'\/categories\/'));
      expect(script, contains('telegram'));
    });

    test('stream and frame extraction from fetched HTML', () {
      const html =
          r'<script>var c={file:"https:\/\/cdn.example.com\/v\/a.m3u8?t=1"};</script>'
          '<iframe src="//lk1.supremejav.com/embed/2"></iframe>'
          '<iframe src="/embed/3"></iframe>';
      expect(verificationStreamUrlsIn(html), [
        'https://cdn.example.com/v/a.m3u8?t=1',
      ]);
      expect(
        verificationFramesInHtml(html, 'https://playrandom.click/embed/1'),
        [
          'https://lk1.supremejav.com/embed/2',
          'https://playrandom.click/embed/3',
        ],
      );
      expect(verificationStreamUrlsIn('no media here'), isEmpty);
    });
  });

  group('jable shared verification flow', () {
    final config = humanVerificationConfigs['jable']!;

    test('category chips and search path are registered', () {
      // Chen 2026-12-20 (superseding 全部/最新-only for both):
      // chips mirror each website's navigation; these seeds
      // (evidence-backed paths only) are replaced by the extracted
      // site list on load.
      expect(config.categories.map((category) => category.name).toList(), [
        '最新影片',
        '熱門影片',
        '中文字幕',
        '無碼',
        '角色劇情',
      ]);
      expect(
        humanVerificationConfigs['supjav']!.categories
            .map((category) => category.name)
            .toList(),
        ['最新更新', '熱門', '有碼', '無碼', '素人', '中文字幕', '英文字幕', '破壞版'],
      );
      expect(
        config.categories.every(
          (category) => category.url.startsWith('https://jable.tv/'),
        ),
        isTrue,
      );
      expect(config.searchUrl('abc 123'), 'https://jable.tv/search/?q=abc+123');
    });

    test('detail url builds from the saved source id', () {
      expect(config.detailUrl('HND-765'), 'https://jable.tv/videos/HND-765/');
      expect(
        config.detailUrl('https://jable.tv/videos/HND-765/'),
        'https://jable.tv/videos/HND-765/',
      );
      final supjav = humanVerificationConfigs['supjav']!;
      // Canonical detail lives on supjav.com, never the blog mirror
      // whose page is mostly external blogroll links.
      expect(
        supjav.detailUrl('abc-123'),
        'https://supjav.com/zh/video/abc-123',
      );
      expect(
        supjav.detailUrl('/zh/video/abc-123'),
        'https://supjav.com/zh/video/abc-123',
      );
      expect(
        supjav.detailUrl('video/abc-123'),
        'https://supjav.com/zh/video/abc-123',
      );
      // Catalog cards link /zh/<id>.html; prefixing video/ landed
      // every poster on the same generic page/film.
      expect(
        supjav.detailUrl('479962.html'),
        'https://supjav.com/zh/479962.html',
      );
      // Catalog-path source ids must not double the path segment.
      expect(
        config.detailUrl('/videos/HND-765/'),
        'https://jable.tv/videos/HND-765/',
      );
      // A foreign/ad absolute address never passes through.
      expect(
        supjav.detailUrl('https://ads.example/zh/video/abc-123'),
        'https://supjav.com/zh/video/abc-123',
      );
    });

    test('ranked streams prefer main m3u8 over preview mp4', () {
      final ranked = verificationRankedStreams([
        'https://cdn.example/preview/abc.mp4',
        'https://cdn.example/abc/360/index.m3u8',
        'https://cdn.example/abc/master.m3u8',
        'https://cdn.example/sample.mp4',
      ]);
      expect(ranked.first, 'https://cdn.example/abc/master.m3u8');
      expect(ranked.last, contains('sample'));
      // Two different titles keep their own streams (no shared
      // first-wins capture across posters/sources).
      expect(
        verificationRankedStreams(['https://a.example/1.m3u8']).first,
        isNot(verificationRankedStreams(['https://b.example/2.m3u8']).first),
      );
    });

    test('navigation allowlist is jable-only plus the challenge host', () {
      expect(
        verificationNavigationAllowed(
          config,
          'https://jable.tv/latest-updates/',
        ),
        isTrue,
      );
      expect(
        verificationNavigationAllowed(config, 'https://www.jable.tv/hot/'),
        isTrue,
      );
      expect(
        verificationNavigationAllowed(
          config,
          'https://challenges.cloudflare.com/cdn-cgi/challenge-platform/x',
        ),
        isTrue,
      );
      // supjav embed hosts and ad hosts are not Jable lines.
      expect(
        verificationNavigationAllowed(
          config,
          'https://playrandom.click/embed/1',
        ),
        isFalse,
      );
      expect(
        verificationNavigationAllowed(config, 'https://jable.tv.evil.example/'),
        isFalse,
      );
      expect(
        verificationRevealAllowed(
          config,
          challenge: true,
          url: 'https://jable.tv/latest-updates/',
        ),
        isTrue,
      );
      expect(
        verificationRevealAllowed(
          config,
          challenge: false,
          url: 'https://jable.tv/latest-updates/',
        ),
        isFalse,
      );
    });

    test('catalog card filter drops jable navigation links', () {
      expect(
        isVerificationCatalogCard('最新', 'https://jable.tv/latest-updates/'),
        isFalse,
      );
      expect(isVerificationCatalogCard('熱門', 'https://jable.tv/hot/'), isFalse);
      expect(
        isVerificationCatalogCard(
          '中文字幕',
          'https://jable.tv/categories/chinese-subtitle/',
        ),
        isFalse,
      );
      expect(
        isVerificationCatalogCard(
          'HND-765 Some Title',
          'https://jable.tv/videos/hnd-765/',
        ),
        isTrue,
      );
    });

    test('guard script carries only the jable allowlist', () {
      final script = verificationGuardScript(config);
      expect(script, contains("'jable.tv'"));
      expect(script, contains("'challenges.cloudflare.com'"));
      expect(script, isNot(contains('playrandom')));
      expect(script, isNot(contains('supjav')));
    });
  });

  group('embed line collection and packed streams', () {
    final config = humanVerificationConfigs['supjav']!;

    test('candidates keep every allowlisted line, drop site navigation', () {
      final lines = verificationEmbedCandidates(config, [
        'https://playrandom.click/embed/aaa',
        'https://supremejav.com/embed/bbb',
        'https://supjav.com/zh/category/x',
        'https://supjav.com/zh/video/abc-123',
        'https://ads.example.com/embed/ccc',
        'https://playrandom.click/embed/aaa',
        'https://cdn.example.com/movie.m3u8',
      ], detailUrl: 'https://supjav.com/zh/video/abc-123');
      expect(lines, [
        'https://playrandom.click/embed/aaa',
        'https://supremejav.com/embed/bbb',
        // Player-shaped path on an unknown host: rotated embed
        // zone, fetch-parsed as text only, never navigated to.
        'https://ads.example.com/embed/ccc',
      ]);
    });

    test('packed script unpacks to the stream url', () {
      const packed =
          "eval(function(p,a,c,k,e,d){}('0 1=\\'2://3.4.5/6.7\\'',10,8,"
          "'var|file|https|cdn|example|com|movie|m3u8'.split('|'),0,{}))";
      expect(
        verificationUnpackPacked(packed),
        "var file='https://cdn.example.com/movie.m3u8'",
      );
      expect(verificationStreamsInHtml('<script>$packed</script>'), [
        'https://cdn.example.com/movie.m3u8',
      ]);
      expect(verificationUnpackPacked('not packed'), isNull);
    });

    test('source-name chips are suppressed for verification sources', () {
      expect(suppressedCategoryChip('supjav', 'SupJav'), isTrue);
      expect(suppressedCategoryChip('jable', 'Jable'), isTrue);
      expect(suppressedCategoryChip('supjav', '最新'), isFalse);
      expect(suppressedCategoryChip('jable', '最新'), isFalse);
      // Source-scoped: another source's same-named chip is untouched.
      expect(suppressedCategoryChip('hongguo', 'SupJav'), isFalse);
    });
  });

  group('catalog cards, posters and pagination', () {
    test('lazy poster attributes beat placeholder currentSrc', () {
      // Chen 2026-12-20: covered WebView never scrolled, so
      // currentSrc stayed the placeholder while data-src held the
      // real poster (supjav all placeholder, Jable first row only).
      final covers = verificationCoverCandidates([
        'https://img.example.com/real.jpg',
        'data:image/gif;base64,R0lGODlhAQABAAAAADs=',
        '/images/placeholder.png',
        'https://img.example.com/real.jpg',
        '//cdn.example.com/backup.jpg 480w, //cdn.example.com/big.jpg 800w',
        'https://img.example.com/logo.svg',
      ], 'https://supjav.com/zh/');
      expect(covers, [
        'https://img.example.com/real.jpg',
        'https://cdn.example.com/backup.jpg',
        'https://cdn.example.com/big.jpg',
      ]);
    });

    test('duration is separated from the title', () {
      expect(verificationDurationIn('2:04:31'), '2:04:31');
      expect(verificationCleanCardTitle('2:04:31'), '');
      expect(
        verificationCleanCardTitle('ABC-123 測試作品 1:23:45'),
        'ABC-123 測試作品',
      );
    });

    test('poster and title anchors merge, pages deduplicate', () {
      final merged = verificationMergeCards(const [
        // Jable poster anchor: duration chip, no title.
        VerificationCard(
          '',
          'https://jable.tv/videos/abc-123/',
          'https://cdn.example.com/a.jpg',
          duration: '1:23:45',
        ),
        // Jable title anchor for the same work.
        VerificationCard(
          'ABC-123 測試作品',
          'https://jable.tv/videos/abc-123/',
          '',
        ),
        // Next page repeats the work, then adds a new one.
        VerificationCard(
          'ABC-123 測試作品',
          'https://jable.tv/videos/abc-123/',
          'https://cdn.example.com/a2.jpg',
        ),
        VerificationCard(
          'XYZ-789 另一部',
          'https://jable.tv/videos/xyz-789/',
          'https://cdn.example.com/b.jpg',
        ),
      ]);
      expect(merged.length, 2);
      expect(merged.first.title, 'ABC-123 測試作品');
      expect(merged.first.duration, '1:23:45');
      expect(merged.first.cover, 'https://cdn.example.com/a.jpg');
      expect(merged.first.coverCandidates, ['https://cdn.example.com/a2.jpg']);
    });

    test('card drama carries duration badge and cover candidates', () {
      final drama = verificationCardDrama(
        humanVerificationConfigs['jable']!,
        const VerificationCard(
          'ABC-123 測試作品',
          'https://jable.tv/videos/abc-123/',
          'https://cdn.example.com/a.jpg',
          duration: '1:23:45',
          coverCandidates: ['https://cdn.example.com/b.jpg'],
        ),
      );
      expect(drama.title, 'ABC-123 測試作品');
      expect(drama.badge, '1:23:45');
      expect(drama.category, 'Jable');
      expect(drama.coverCandidates, ['https://cdn.example.com/b.jpg']);
    });

    test('next page urls derive per source registry shape', () {
      final jable = humanVerificationConfigs['jable']!;
      final supjav = humanVerificationConfigs['supjav']!;
      expect(
        verificationNextPageUrl(jable, 'https://jable.tv/latest-updates/', 2),
        'https://jable.tv/latest-updates/2/',
      );
      expect(
        verificationNextPageUrl(jable, 'https://jable.tv/search/?q=abc', 3),
        'https://jable.tv/search/3/?q=abc',
      );
      expect(
        verificationNextPageUrl(jable, 'https://jable.tv/latest-updates/2/', 3),
        'https://jable.tv/latest-updates/3/',
      );
      expect(
        verificationNextPageUrl(supjav, 'https://supjav.com/zh/', 2),
        'https://supjav.com/zh/?page=2',
      );
      expect(
        verificationNextPageUrl(
          supjav,
          'https://supjav.com/zh/search?keyword=abc',
          2,
        ),
        'https://supjav.com/zh/search?keyword=abc&page=2',
      );
      expect(
        verificationNextPageUrl(supjav, 'https://supjav.com/zh/?page=2', 3),
        'https://supjav.com/zh/?page=3',
      );
      expect(
        supjav.searchUrl('abc 123'),
        'https://supjav.com/zh/search?keyword=abc+123',
      );
    });
  });

  group('detail embed line recovery', () {
    final config = humanVerificationConfigs['supjav']!;

    test('allowlisted lines first, unknown embed-like last, ads dropped', () {
      final lines = verificationEmbedLines(
        config,
        [
          'https://go.ads.example/banner/1',
          'https://rotated-embed.example/embed/xyz',
          'https://playrandom.click/embed/aaa',
        ],
        [
          'https://supjav.com/zh/category/x',
          'https://lk1.supremejav.com/embed/bbb',
          'https://popunder.example/pop/1',
        ],
        detailUrl: 'https://supjav.com/zh/video/abc-123',
      );
      expect(lines, [
        'https://playrandom.click/embed/aaa',
        'https://lk1.supremejav.com/embed/bbb',
        'https://rotated-embed.example/embed/xyz',
      ]);
      expect(verificationIsEmbedLikeUrl('https://x.example/embed/1'), isTrue);
      expect(verificationIsEmbedLikeUrl('https://x.example/banner/1'), isFalse);
    });

    test('guard keeps playback iframes and preserves their address', () {
      final script = verificationGuardScript(config);
      // Embed-like frames are never blanked; the original address is
      // preserved for Dart collection either way.
      expect(script, contains('embedLike'));
      expect(script, contains('dataset.dtvSrc'));
      expect(script, contains("reportBlocked('embed-kept'"));
      // Small ad iframes are still blanked.
      expect(script, contains("f.src = 'about:blank'"));
    });

    test('detail navigation is source-host only, blog excluded', () {
      // No blog alternate any more: its detail page produced 43
      // external blogroll candidates (Chen 2026-12-20 log).
      expect(
        verificationNavigationAllowed(config, 'https://supjav.blog/video/x'),
        isFalse,
      );
      expect(
        verificationDetailNavigationAllowed(
          config,
          'https://supjav.com/zh/video/abc-123',
        ),
        isTrue,
      );
      expect(
        verificationDetailNavigationAllowed(
          config,
          'https://playrandom.click/embed/aaa',
        ),
        isFalse,
      );
      expect(
        verificationDetailNavigationAllowed(
          config,
          'https://ads.example/login',
        ),
        isFalse,
      );
      expect(
        verificationIsSourceUrl(config, 'https://www.supjav.com/zh/'),
        isTrue,
      );
      expect(
        verificationIsSourceUrl(config, 'https://supjav.com.evil.example/'),
        isFalse,
      );
    });

    test('blogroll and external links never become embed lines', () {
      final lines = verificationEmbedLines(
        config,
        [
          'https://endlesshandbag.example/banner/1',
          'https://playrandom.click/embed/aaa',
        ],
        [
          // The 2026-12-20 blog-alternate junk shape: external
          // sites' /video/ detail links and footer links.
          'https://njavtv.blog/video/abc-123',
          'https://missavtv.blog/video/abc-123',
          'https://supjav.blog/video/abc-123',
          'https://theporndude.example/video/abc-123',
          'https://supjav.com/zh/category/x',
          'https://supjav.fun/zh/video/abc-123',
          'https://lk1.supremejav.com/embed/bbb',
        ],
        detailUrl: 'https://supjav.com/zh/video/abc-123',
      );
      expect(lines, [
        'https://playrandom.click/embed/aaa',
        'https://lk1.supremejav.com/embed/bbb',
      ]);
    });

    test('embed lines are capped at single digits', () {
      final lines = verificationEmbedLines(config, const [], [
        for (var i = 0; i < 30; i++) 'https://rotated-$i.example/embed/$i',
      ], detailUrl: 'https://supjav.com/zh/video/abc-123');
      expect(lines.length, maxVerificationEmbedLines);
      expect(lines.length, lessThan(10));
    });
  });

  // Chen 2026-12-20: supjav's playback source is a SERVER button
  // row (EVS/VAS/ST/VOE/LUC, EVS selected); the player iframe only
  // loads after a click, so polling alone sat at iframes=0 lines=0
  // for ~21s and resolve failed with embeds=0.
  group('supjav SERVER button line collection', () {
    final config = humanVerificationConfigs['supjav']!;

    test('SERVER buttons are extracted by text, selected first', () {
      final buttons = verificationServerButtons([
        {
          'text': 'EVS',
          'attrs': {},
          'inServer': true,
          'selected': true,
          'index': 0,
        },
        {
          'text': 'VAS',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 1,
        },
        {
          'text': 'ST',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 2,
        },
        {
          'text': 'VOE',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 3,
        },
        {
          'text': 'LUC',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 4,
        },
        // Pagination / category controls are never server buttons.
        {
          'text': '2',
          'attrs': {},
          'inServer': false,
          'selected': false,
          'index': 5,
        },
        {
          'text': '有碼',
          'attrs': {'href': 'https://supjav.com/zh/category/x'},
          'inServer': false,
          'selected': false,
          'index': 6,
        },
      ]);
      expect(buttons.map((b) => b.name), ['EVS', 'VAS', 'ST', 'VOE', 'LUC']);
      expect(buttons.map((b) => b.elementIndex), [0, 1, 2, 3, 4]);
      expect(verificationServerClickOrder(buttons).map((b) => b.name), [
        'EVS',
        'VAS',
        'ST',
        'VOE',
        'LUC',
      ]);
    });

    test('click order starts at the selected server, then DOM order', () {
      final buttons = verificationServerButtons([
        {
          'text': 'EVS',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 0,
        },
        {
          'text': 'VAS',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 1,
        },
        {
          'text': 'ST',
          'attrs': {},
          'inServer': true,
          'selected': true,
          'index': 2,
        },
        {
          'text': 'VOE',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 3,
        },
      ]);
      expect(verificationServerClickOrder(buttons).map((b) => b.name), [
        'ST',
        'EVS',
        'VAS',
        'VOE',
      ]);
      // No selection marked: first button first.
      final unselected = verificationServerButtons([
        {
          'text': 'VAS',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 0,
        },
        {
          'text': 'EVS',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 1,
        },
      ]);
      expect(verificationServerClickOrder(unselected).map((b) => b.name), [
        'VAS',
        'EVS',
      ]);
    });

    test('SERVER buttons are extracted by data-* attributes', () {
      final buttons = verificationServerButtons([
        // data-server names the button even with empty text.
        {
          'text': '',
          'attrs': {'data-server': 'evs'},
          'inServer': false,
          'selected': true,
          'index': 0,
        },
        // Short label + data-id line identity inside the row.
        {
          'text': 'Server 2',
          'attrs': {'data-id': 'vas-9'},
          'inServer': true,
          'selected': false,
          'index': 1,
        },
        // data-embed identity with a short label.
        {
          'text': 'VOE2',
          'attrs': {'data-embed': 'https://playrandom.click/embed/x'},
          'inServer': false,
          'selected': false,
          'index': 2,
        },
        // A data-server URL is a line address, never a label: the
        // known text wins and no URL reaches diagnostics.
        {
          'text': 'LUC',
          'attrs': {'data-server': 'https://playrandom.click/embed/y?t=secret'},
          'inServer': true,
          'selected': false,
          'index': 3,
        },
        // Duplicate identity collapses.
        {
          'text': 'EVS',
          'attrs': {'data-server': 'evs'},
          'inServer': true,
          'selected': false,
          'index': 4,
        },
      ]);
      expect(buttons.map((b) => b.name), ['EVS', 'SERVER2', 'VOE2', 'LUC']);
      expect(buttons.first.selected, isTrue);
      expect(
        verificationServerDiagnostic(
          servers: buttons.map((b) => b.name),
          clicked: const ['EVS'],
          lines: 1,
        ),
        'servers=EVS,SERVER2,VOE2,LUC clicked=EVS lines=1',
      );
    });

    test('ad iframe hosts never become lines, even embed-shaped', () {
      for (final url in [
        'https://go.mayzaent.com/embed/1',
        'https://pinkyplayground.example/embed/2',
        'https://go.mnaspm.com/player/3',
        'https://ads.go.mayzaent.net/stream/4',
        'https://upload18.to/embed/5',
      ]) {
        expect(verificationIsAdUrl(url), isTrue, reason: url);
        expect(verificationIsEmbedLine(config, url), isFalse, reason: url);
      }
      final lines = verificationEmbedLines(
        config,
        [
          'https://go.mayzaent.com/embed/1',
          'https://playrandom.click/embed/aaa',
        ],
        ['https://pinkyplayground.example/embed/2'],
        detailUrl: 'https://supjav.com/zh/video/abc-123',
      );
      expect(lines, ['https://playrandom.click/embed/aaa']);
      // Ad embeds are reported so Dart can log them blocked by
      // host; they are never authorized and never lines.
      final script = verificationGuardScript(config);
      expect(script, contains('mayzaent|pinkyplayground|mnaspm|upload18'));
      expect(script, contains("post('embed'"));
      expect(
        verificationEmbedUrlsIn(
          '<iframe src="https://go.mnaspm.com/embed/9"></iframe>'
          '<iframe src="https://playrandom.click/embed/aaa"></iframe>',
        ),
        ['https://go.mnaspm.com/embed/9', 'https://playrandom.click/embed/aaa'],
      );
    });

    test('SERVER click AJAX text yields embed lines', () {
      // The click answer carries iframe markup / escaped embed
      // addresses as response text, not a live iframe yet.
      expect(
        verificationEmbedUrlsIn(
          r'{"html":"<iframe src=\"https:\/\/lk1.supremejav.com\/embed\/b1\"></iframe>"}',
        ),
        ['https://lk1.supremejav.com/embed/b1'],
      );
      expect(
        verificationEmbedUrlsIn(
          'var u="https://rotated.example/embed/xyz?t=1";',
        ),
        ['https://rotated.example/embed/xyz?t=1'],
      );
      // Relative iframe sources resolve against the detail page.
      expect(
        verificationEmbedUrlsIn(
          '<iframe data-src="/embed/local"></iframe>',
          baseUrl: 'https://supjav.com/zh/video/abc-123',
        ),
        ['https://supjav.com/embed/local'],
      );
    });

    test('no SERVER buttons fails fast instead of waiting ~21s', () {
      // Settled detail page, nothing found: fail at the minimum
      // poll count once settled, hard cap well under 21s.
      expect(
        verificationDetailNoServerFastFail(
          effectivePolls: verificationDetailNoServerMinPolls,
          settledPolls: verificationDetailNoServerSettledPolls,
          hasServers: false,
          hasLines: false,
          challenge: false,
        ),
        isTrue,
      );
      expect(
        verificationDetailNoServerFastFail(
          effectivePolls: verificationDetailNoServerMaxPolls,
          settledPolls: 0,
          hasServers: false,
          hasLines: false,
          challenge: false,
        ),
        isTrue,
      );
      expect(
        verificationDetailNoServerMaxPolls * verificationDetailPollMs,
        lessThan(21000),
      );
      // Still loading / buttons present / lines present / real
      // challenge: never fast-fail.
      for (final args in [
        (polls: 4, settled: 3, servers: false, lines: false, challenge: false),
        (polls: 28, settled: 3, servers: true, lines: false, challenge: false),
        (polls: 28, settled: 3, servers: false, lines: true, challenge: false),
        (polls: 28, settled: 3, servers: false, lines: false, challenge: true),
      ]) {
        expect(
          verificationDetailNoServerFastFail(
            effectivePolls: args.polls,
            settledPolls: args.settled,
            hasServers: args.servers,
            hasLines: args.lines,
            challenge: args.challenge,
          ),
          isFalse,
        );
      }
    });

    test('each SERVER click wait is bounded', () {
      // New line + brief stability: move on early.
      expect(
        verificationServerWaitDone(waitPolls: 3, newLines: 1, settlePolls: 2),
        isTrue,
      );
      expect(
        verificationServerWaitDone(waitPolls: 3, newLines: 1, settlePolls: 1),
        isFalse,
      );
      // No line: bounded timeout, next server gets its turn.
      expect(
        verificationServerWaitDone(
          waitPolls: verificationServerWaitPolls,
          newLines: 0,
          settlePolls: 0,
        ),
        isTrue,
      );
      expect(
        verificationServerWaitPolls * verificationDetailPollMs,
        lessThan(4000),
      );
    });

    test('diagnostic format carries names/counts, never full URLs', () {
      final diag = verificationServerDiagnostic(
        servers: ['EVS', 'VAS', 'ST', 'VOE', 'LUC'],
        clicked: ['EVS'],
        lines: 0,
      );
      expect(diag, 'servers=EVS,VAS,ST,VOE,LUC clicked=EVS lines=0');
      final hostile = verificationServerDiagnostic(
        servers: ['https://playrandom.click/embed/x?t=secret'],
        clicked: ['EVS; cookie=cf_clearance=abc'],
        lines: 2,
      );
      expect(hostile, 'servers=- clicked=- lines=2');
      expect(
        verificationServerDiagnostic(
          servers: const [],
          clicked: const [],
          lines: 0,
        ),
        'servers=- clicked=- lines=0',
      );
    });

    test('click script hits only the tagged SERVER button', () {
      final script = verificationServerClickScript(2);
      expect(script, contains('[data-dtv-server="2"]'));
      expect(script, contains('el.click()'));
      // Anchor default navigation is prevented; the site AJAX
      // handler still runs and no navigation is triggered by us.
      expect(script, contains('e.preventDefault()'));
      expect(script, isNot(contains('location.href =')));
      expect(script, isNot(contains('location.assign')));
      final retry = verificationServerClickScript(2, mouseSequence: true);
      expect(retry, contains('mousedown'));
      expect(retry, contains('[data-dtv-server="2"]'));
    });

    test('detail page match ignores canonical prefix changes', () {
      expect(
        verificationDetailPageMatches(
          'https://supjav.com/zh/video/abc-123',
          'https://supjav.com/zh/video/abc-123/',
        ),
        isTrue,
      );
      expect(
        verificationDetailPageMatches(
          'https://supjav.com/zh/video/abc-123',
          'https://supjav.com/zh/',
        ),
        isFalse,
      );
    });
  });

  // Chen 2026-12-20 18:44: Jable normal, supjav cannot play —
  // 「播放線路不在允許清單（攔截 3 條）」. The embed zone rotated
  // off the static allowlist (supremejav.com / playrandom.click)
  // after the SERVER click. The host this title's SERVER AJAX
  // answer (or SERVER button data-*) names is authorized for this
  // play only; ad hosts and every other host stay blocked.
  group('dynamic embed host authorization', () {
    final config = humanVerificationConfigs['supjav']!;
    const detail = 'https://supjav.com/zh/479962.html';
    const rotated = 'https://rotated-embed.example/v/abc123';

    VerificationEmbedAuthorization bound() =>
        VerificationEmbedAuthorization()
          ..reset(generation: 7, detailUrl: detail);

    test('SERVER AJAX answer authorizes its new embed host and stream', () {
      final auth = bound();
      // Non-player-shaped path on an unknown host: blocked before
      // authorization, exactly the 18:44 failure.
      expect(verificationIsEmbedLine(config, rotated), isFalse);
      expect(verificationNavigationAllowed(config, rotated), isFalse);
      // The click's AJAX answer names it (JSON url field).
      final named = verificationEmbedUrlsIn(
        r'{"url":"https:\/\/rotated-embed.example\/v\/abc123"}',
      );
      expect(named, [rotated]);
      final newly = auth.authorizeUrls(
        config,
        named,
        via: 'server-ajax',
        generation: 7,
        detailUrl: detail,
        serverClickedAtMs: 2500,
        requestStartedAtMs: 2600,
        requestHost: 'supjav.com',
      );
      expect(newly, ['rotated-embed.example']);
      expect(auth.viaOf('rotated-embed.example'), 'server-ajax');
      // Now a full line: embed navigation/fetch-parse allowed,
      // top-level only to site + authorized embed + challenge.
      expect(
        verificationIsEmbedLine(
          config,
          rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
      expect(
        verificationEmbedLines(
          config,
          [rotated],
          const [],
          detailUrl: detail,
          authorizedEmbedHosts: auth.hosts,
        ),
        [rotated],
      );
      expect(
        verificationNavigationAllowed(
          config,
          rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
      expect(
        verificationDetailNavigationAllowed(
          config,
          rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
      expect(
        verificationRevealAllowed(
          config,
          challenge: true,
          url: rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
      // Its stream is accepted on the authorized embed host, and
      // a stream in the SERVER AJAX answer itself still counts.
      expect(
        verificationGuardAccepts(
          kind: 'stream',
          origin: 'dom',
          sourceId: 'supjav',
          pageHost: 'rotated-embed.example',
          pagePath: '/v/abc123',
          stage: 'navigate',
          detailUrl: detail,
          embedHost: 'rotated-embed.example',
          messageGeneration: 7,
          resolveGeneration: 7,
          streamUrl: 'https://cdn.example/479962.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
        ),
        isTrue,
      );
      expect(
        verificationGuardAccepts(
          kind: 'stream',
          origin: 'xhr',
          sourceId: 'supjav',
          pageHost: 'supjav.com',
          pagePath: '/zh/479962.html',
          stage: 'detail',
          detailUrl: detail,
          embedHost: '',
          messageGeneration: 7,
          resolveGeneration: 7,
          streamUrl: 'https://cdn.example/479962.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
          requestStartedAtMs: 2600,
          serverAjax: true,
          serverClickedAtMs: 2500,
        ),
        isTrue,
      );
      // Identity gates unchanged: detail ambient fetch hls and a
      // foreign (Jable) CDN stream are still rejected.
      expect(
        verificationGuardRejection(
          kind: 'stream',
          origin: 'fetch',
          sourceId: 'supjav',
          pageHost: 'supjav.com',
          pagePath: '/zh/479962.html',
          stage: 'detail',
          detailUrl: detail,
          embedHost: 'rotated-embed.example',
          messageGeneration: 7,
          resolveGeneration: 7,
          streamUrl: 'https://cdn.example/preview.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
        ),
        'detail-fetch-hls',
      );
      expect(
        verificationGuardRejection(
          kind: 'stream',
          origin: 'xhr',
          sourceId: 'supjav',
          pageHost: 'supjav.com',
          pagePath: '/zh/479962.html',
          stage: 'detail',
          detailUrl: detail,
          embedHost: '',
          messageGeneration: 7,
          resolveGeneration: 7,
          streamUrl: 'https://edge-hls.growcdnssedge.com/hls/x.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
          requestStartedAtMs: 2600,
          serverAjax: true,
          serverClickedAtMs: 2500,
        ),
        'foreign-cdn',
      );
    });

    test('SERVER button data-* authorizes its embed host', () {
      final buttons = verificationServerButtons([
        {
          'text': 'EVS',
          'attrs': {
            'data-link': rotated,
            'data-host': 'other-embed.example',
            // href is not data-*: it never authorizes anything.
            'href': 'https://href-only.example/v/x',
          },
          'inServer': true,
          'selected': true,
          'index': 0,
        },
      ]);
      expect(buttons.single.embedUrls, [rotated]);
      expect(buttons.single.embedHosts, ['other-embed.example']);
      final auth = bound();
      final newly = [
        ...auth.authorizeUrls(
          config,
          buttons.single.embedUrls,
          via: 'server-data',
          generation: 7,
          detailUrl: detail,
        ),
        ...auth.authorizeHosts(
          config,
          buttons.single.embedHosts,
          via: 'server-data',
          generation: 7,
          detailUrl: detail,
        ),
      ];
      expect(newly, ['rotated-embed.example', 'other-embed.example']);
      expect(auth.viaOf('other-embed.example'), 'server-data');
      expect(auth.isAuthorized('href-only.example'), isFalse);
      expect(
        verificationNavigationAllowed(
          config,
          'https://href-only.example/v/x',
          authorizedEmbedHosts: auth.hosts,
        ),
        isFalse,
      );
    });

    test('ad hosts in the AJAX answer are still rejected', () {
      final auth = bound();
      for (final url in [
        'https://go.mayzaent.com/embed/1',
        'https://pinkyplayground.example/v/2',
        'https://go.mnaspm.com/player/3',
        'https://upload18.to/login',
      ]) {
        expect(
          auth.authorizeUrls(
            config,
            [url],
            via: 'server-ajax',
            generation: 7,
            detailUrl: detail,
            serverClickedAtMs: 2500,
            requestStartedAtMs: 2600,
            requestHost: 'supjav.com',
          ),
          isEmpty,
          reason: url,
        );
        expect(auth.isAuthorized(Uri.parse(url).host), isFalse, reason: url);
        // Even a manually forced authorized set cannot unblock an
        // ad host line/navigation/reveal.
        final forced = {Uri.parse(url).host};
        expect(
          verificationIsEmbedLine(config, url, authorizedEmbedHosts: forced),
          isFalse,
          reason: url,
        );
        expect(
          verificationNavigationAllowed(
            config,
            url,
            authorizedEmbedHosts: forced,
          ),
          isFalse,
          reason: url,
        );
        expect(
          verificationRevealAllowed(
            config,
            challenge: true,
            url: url,
            authorizedEmbedHosts: forced,
          ),
          isFalse,
          reason: url,
        );
      }
      expect(auth.hosts, isEmpty);
    });

    test('authorization never crosses plays, slugs, or click timing', () {
      final auth = bound();
      expect(
        auth.authorizeUrls(
          config,
          [rotated],
          via: 'server-ajax',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2600,
          requestHost: 'supjav.com',
        ),
        ['rotated-embed.example'],
      );
      // Next play: reset drops it; the old generation cannot
      // re-authorize inside the new play.
      auth.reset(generation: 8, detailUrl: 'https://supjav.com/zh/111.html');
      expect(auth.hosts, isEmpty);
      expect(auth.isAuthorized('rotated-embed.example'), isFalse);
      expect(
        verificationNavigationAllowed(
          config,
          rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isFalse,
      );
      expect(
        auth.authorizeUrls(
          config,
          [rotated],
          via: 'server-ajax',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2600,
          requestHost: 'supjav.com',
        ),
        isEmpty,
      );
      // Wrong slug, request before the click, and ambient (non
      // SERVER) provenance authorize nothing.
      final auth2 = bound();
      expect(
        auth2.authorizeUrls(
          config,
          [rotated],
          via: 'server-ajax',
          generation: 7,
          detailUrl: 'https://supjav.com/zh/999.html',
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2600,
          requestHost: 'supjav.com',
        ),
        isEmpty,
      );
      expect(
        auth2.authorizeUrls(
          config,
          [rotated],
          via: 'server-ajax',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2400,
          requestHost: 'supjav.com',
        ),
        isEmpty,
      );
      expect(
        auth2.authorizeUrls(
          config,
          [rotated],
          via: 'dom',
          generation: 7,
          detailUrl: detail,
        ),
        isEmpty,
      );
      // A fetch to a foreign host after the click (ad/analytics,
      // or our own fetch-parse of an embed page) is not the
      // SERVER AJAX answer and authorizes nothing.
      expect(
        auth2.authorizeUrls(
          config,
          [rotated],
          via: 'server-ajax',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2600,
          requestHost: 'rotated-embed.example',
        ),
        isEmpty,
      );
      expect(auth2.hosts, isEmpty);
      // Revoke at play end drops everything.
      auth2.authorizeUrls(
        config,
        [rotated],
        via: 'server-data',
        generation: 7,
        detailUrl: detail,
      );
      expect(auth2.hosts, isNotEmpty);
      auth2.revoke();
      expect(auth2.hosts, isEmpty);
      expect(
        auth2.isAuthorized('rotated-embed.example', generation: 7),
        isFalse,
      );
    });

    test('unauthorized hosts stay blocked; implausible hosts never '
        'authorize', () {
      final auth = bound();
      // Arbitrary navigation to an unknown host is still blocked,
      // and a player-shaped unknown line is fetch-parse only.
      expect(
        verificationNavigationAllowed(config, 'https://unknown.example/v/x'),
        isFalse,
      );
      expect(
        verificationDetailNavigationAllowed(
          config,
          'https://unknown.example/v/x',
        ),
        isFalse,
      );
      expect(
        verificationIsEmbedLine(config, 'https://unknown.example/embed/x'),
        isTrue,
      );
      expect(
        verificationNavigationAllowed(
          config,
          'https://unknown.example/embed/x',
        ),
        isFalse,
      );
      for (final url in [
        'https://127.0.0.1/v/x',
        'https://192.168.1.5/v/x',
        'https://localhost/v/x',
        'https://player.local/v/x',
        'https://supjav.com/zh/479962.html',
        'https://playrandom.click/embed/x',
        'https://cdn.example/movie.m3u8',
        'http://rotated-embed.example/v/x',
      ]) {
        expect(
          auth.authorizeUrls(
            config,
            [url],
            via: 'server-ajax',
            generation: 7,
            detailUrl: detail,
            serverClickedAtMs: 2500,
            requestStartedAtMs: 2600,
            requestHost: 'supjav.com',
          ),
          isEmpty,
          reason: url,
        );
      }
      expect(auth.hosts, isEmpty);
    });

    test('guard scans SERVER AJAX shapes and mirrors authorized hosts', () {
      final script = verificationGuardScript(config);
      expect(script, contains('serverAjax'));
      expect(script, contains('namedRes'));
      expect(script, contains('__dtvAuthorizedEmbedHosts'));
      expect(
        verificationAuthorizedEmbedHostsScript({'b.example', 'a.example'}),
        contains('["a.example","b.example"]'),
      );
      // AJAX answer shapes naming a rotated embed address.
      expect(
        verificationEmbedUrlsIn(
          '<div data-link="https://rotated-embed.example/v/abc123"></div>',
        ),
        [rotated],
      );
      expect(
        verificationEmbedUrlsIn(
          'iframe.src = "https://rotated-embed.example/v/abc123";',
        ),
        [rotated],
      );
    });

    // Chen 2026-12-20 #2960: 攔截 7 條，dynamic authorization
    // never fired. Three timing/provenance holes: (1) the guard's
    // seen-set let a DOM-scan sighting suppress the SERVER AJAX
    // report of the same embed address; (2) the mouse retry /
    // next SERVER click overwrote the click stamp, so a slow
    // first click's AJAX answer bound against a later stamp and
    // was rejected; (3) when the click handler builds the embed
    // address in page JS, no AJAX text names it at all — only
    // the inserted player iframe does.
    test('slow SERVER AJAX binds to its own click, not the retry', () {
      // Clicks: EVS at 2500, mouse retry at 3900, VAS at 5300.
      // The EVS request started at 2600 and its answer lands
      // after the retry stamp.
      final clicks = [2500, 3900, 5300];
      expect(verificationEffectiveServerClickMs(clicks, 2600), 2500);
      expect(verificationEffectiveServerClickMs(clicks, 4000), 3900);
      expect(verificationEffectiveServerClickMs(clicks, 2400), 0);
      expect(verificationEffectiveServerClickMs(const [], 2600), 0);
      final auth = bound();
      expect(
        auth.authorizeUrls(
          config,
          [rotated],
          via: 'server-ajax',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: verificationEffectiveServerClickMs(clicks, 2600),
          requestStartedAtMs: 2600,
          requestHost: 'supjav.com',
        ),
        ['rotated-embed.example'],
      );
      // Same-millisecond request (guard marks reqAt >= click)
      // also authorizes; a request before any click does not.
      final auth2 = bound();
      expect(
        auth2.authorizeUrls(
          config,
          [rotated],
          via: 'server-ajax',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2500,
          requestHost: 'supjav.com',
        ),
        ['rotated-embed.example'],
      );
    });

    test('guard seen-set keeps AJAX provenance over DOM sighting', () {
      final script = verificationGuardScript(config);
      // Dedup key carries provenance, so the ajax report posts
      // even when the DOM scan saw the address first.
      expect(script, contains("meta.serverAjax) ? 'ajax' : 'dom'"));
      expect(script, contains('seenEmbed.has(key)'));
    });

    test('post-click embed frame authorizes before capture', () {
      // Frames on the detail page before the first click: an ad
      // slot and an ambient embed. After clicking EVS, the
      // player iframe appears on the rotated host (non-player
      // path, so it was exactly the blocked 攔截 line).
      final preClick = {
        'https://go.mayzaent.com/banner/1',
        'https://ambient.example/v/old',
      };
      final postClick = verificationPostClickEmbedFrames(
        embedLikeFrames: ['https://ambient.example/v/old', rotated, rotated],
        preClickFrames: preClick,
        serverClicked: true,
      );
      expect(postClick, [rotated]);
      // No click yet: nothing is eligible.
      expect(
        verificationPostClickEmbedFrames(
          embedLikeFrames: [rotated],
          preClickFrames: const {},
          serverClicked: false,
        ),
        isEmpty,
      );
      // Blocked as a line before authorization...
      expect(verificationIsEmbedLine(config, rotated), isFalse);
      expect(verificationNavigationAllowed(config, rotated), isFalse);
      // ...authorized in the same poll, bound to slug/gen and
      // to the click that inserted it, then a full line.
      final auth = bound();
      expect(
        auth.authorizeUrls(
          config,
          postClick,
          via: 'server-frame',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2850,
          requestHost: 'supjav.com',
        ),
        ['rotated-embed.example'],
      );
      expect(auth.viaOf('rotated-embed.example'), 'server-frame');
      expect(
        verificationIsEmbedLine(
          config,
          rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
      expect(
        verificationNavigationAllowed(
          config,
          rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
      // Wrong slug, wrong generation, seen before the click, or
      // off the source detail page: no authorization. Known ad
      // hosts stay blocked even as post-click frames.
      for (final attempt in [
        (
          generation: 7,
          detailUrl: 'https://supjav.com/zh/999.html',
          clickedAt: 2500,
          seenAt: 2850,
          pageHost: 'supjav.com',
          url: rotated,
        ),
        (
          generation: 8,
          detailUrl: detail,
          clickedAt: 2500,
          seenAt: 2850,
          pageHost: 'supjav.com',
          url: rotated,
        ),
        (
          generation: 7,
          detailUrl: detail,
          clickedAt: 2500,
          seenAt: 2400,
          pageHost: 'supjav.com',
          url: rotated,
        ),
        (
          generation: 7,
          detailUrl: detail,
          clickedAt: 0,
          seenAt: 2850,
          pageHost: 'supjav.com',
          url: rotated,
        ),
        (
          generation: 7,
          detailUrl: detail,
          clickedAt: 2500,
          seenAt: 2850,
          pageHost: 'rotated-embed.example',
          url: rotated,
        ),
        (
          generation: 7,
          detailUrl: detail,
          clickedAt: 2500,
          seenAt: 2850,
          pageHost: 'supjav.com',
          url: 'https://go.mayzaent.com/embed/1',
        ),
        (
          generation: 7,
          detailUrl: detail,
          clickedAt: 2500,
          seenAt: 2850,
          pageHost: 'supjav.com',
          url: 'https://upload18.to/login',
        ),
      ]) {
        final rejected = bound();
        expect(
          rejected.authorizeUrls(
            config,
            [attempt.url],
            via: 'server-frame',
            generation: attempt.generation,
            detailUrl: attempt.detailUrl,
            serverClickedAtMs: attempt.clickedAt,
            requestStartedAtMs: attempt.seenAt,
            requestHost: attempt.pageHost,
          ),
          isEmpty,
          reason: '$attempt',
        );
        expect(rejected.hosts, isEmpty, reason: '$attempt');
      }
      // Next play drops the frame-authorized host like any other.
      auth.reset(generation: 8, detailUrl: 'https://supjav.com/zh/111.html');
      expect(auth.hosts, isEmpty);
      expect(
        verificationNavigationAllowed(
          config,
          rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isFalse,
      );
    });
  });

  group('catalog pagination beyond the first pages', () {
    final supjav = humanVerificationConfigs['supjav']!;
    final jable = humanVerificationConfigs['jable']!;

    test('stale next links are rejected, advancing ones kept', () {
      // Chen 2026-12-20: supjav stopped at 80 titles claiming the
      // catalog was finished. A self/stale next link must not end
      // pagination; derivation takes over instead.
      expect(
        verificationSanitizedNextUrl(supjav, 'https://supjav.com/zh/', 1),
        'https://supjav.com/zh/',
      );
      expect(
        verificationSanitizedNextUrl(
          supjav,
          'https://supjav.com/zh/?page=1',
          1,
        ),
        '',
      );
      expect(
        verificationSanitizedNextUrl(
          supjav,
          'https://supjav.com/zh/?page=2',
          2,
        ),
        '',
      );
      expect(
        verificationSanitizedNextUrl(
          supjav,
          'https://supjav.com/zh/?page=3',
          2,
        ),
        'https://supjav.com/zh/?page=3',
      );
      expect(
        verificationSanitizedNextUrl(
          supjav,
          'https://ads.example/zh/?page=3',
          2,
        ),
        '',
      );
      expect(
        verificationSanitizedNextUrl(
          jable,
          'https://jable.tv/categories/x/?from=2',
          1,
        ),
        'https://jable.tv/categories/x/?from=2',
      );
    });

    test('derived pages keep advancing past 80 titles', () {
      // 20-40 titles per page: page 5+ must still derive cleanly
      // for supjav and jable site categories alike.
      expect(
        verificationNextPageUrl(supjav, 'https://supjav.com/zh/', 5),
        'https://supjav.com/zh/?page=5',
      );
      expect(
        verificationNextPageUrl(
          jable,
          'https://jable.tv/categories/chinese-subtitle/',
          5,
        ),
        'https://jable.tv/categories/chinese-subtitle/5/',
      );
      // supjav archives page by /page/N; landing/search by ?page=N.
      expect(
        verificationNextPageUrl(
          supjav,
          'https://supjav.com/zh/category/censored-jav',
          2,
        ),
        'https://supjav.com/zh/category/censored-jav/page/2',
      );
      expect(
        verificationNextPageUrl(supjav, 'https://supjav.com/zh/popular', 3),
        'https://supjav.com/zh/popular/page/3',
      );
      expect(verificationListingPageNumber('https://supjav.com/zh/?page=5'), 5);
      expect(verificationListingPageNumber('https://jable.tv/hot/3/'), 3);
      expect(verificationListingPageNumber('https://supjav.com/zh/'), isNull);
    });

    test('stale previous-page DOM never satisfies a page load', () {
      // The pagination killer: extraction during navigation still
      // shows page 1; accepting it deduplicates to added=0 and
      // reads as "catalog finished".
      expect(
        verificationExtractionMatchesTarget(
          supjav,
          {'url': 'https://supjav.com/zh/'},
          'https://supjav.com/zh/?page=2',
          2,
        ),
        isFalse,
      );
      expect(
        verificationExtractionMatchesTarget(
          supjav,
          {'url': 'https://supjav.com/zh/?page=2'},
          'https://supjav.com/zh/?page=2',
          2,
        ),
        isTrue,
      );
      expect(
        verificationExtractionMatchesTarget(
          jable,
          {'url': 'https://jable.tv/categories/x/2/'},
          'https://jable.tv/categories/x/2/',
          2,
        ),
        isTrue,
      );
      expect(
        verificationExtractionMatchesTarget(
          jable,
          {'url': 'https://jable.tv/latest-updates/1/'},
          'https://jable.tv/latest-updates/',
          1,
        ),
        isTrue,
      );
      expect(
        verificationExtractionMatchesTarget(
          supjav,
          {'url': 'https://ads.example/zh/?page=2'},
          'https://supjav.com/zh/?page=2',
          2,
        ),
        isFalse,
      );
    });
  });

  group('jable site categories', () {
    final config = humanVerificationConfigs['jable']!;

    test('only /categories/<slug>/ links become chips, in page order', () {
      // Chen 2026-12-20: chips showed 新片優先/熱度優先/
      // Telegram頻道. Sort links reuse the listing paths with a
      // sort query; Telegram is external. Neither is a category,
      // and the fixed listings are prepended by the caller, not
      // harvested.
      final categories = verificationSiteCategories(config, [
        {
          'name': '新片優先',
          'url': 'https://jable.tv/latest-updates/?sort_by=post_date',
        },
        {'name': '熱度優先', 'url': 'https://jable.tv/hot/?sort_by=video_viewed'},
        {'name': 'Telegram頻道', 'url': 'https://t.me/jable'},
        {'name': 'Telegram頻道', 'url': 'https://jable.tv/categories/telegram/'},
        {'name': '首頁', 'url': 'https://jable.tv/'},
        {'name': '最新影片', 'url': 'https://jable.tv/latest-updates/'},
        {'name': '熱門影片', 'url': 'https://jable.tv/hot/'},
        {
          'name': '中文字幕',
          'url': 'https://jable.tv/categories/chinese-subtitle/',
        },
        {'name': '無碼', 'url': 'https://jable.tv/categories/uncensored/'},
        {'name': '角色劇情', 'url': 'https://jable.tv/categories/roleplay/'},
        // A category link carrying a sort query is the sort menu,
        // not the category entry.
        {
          'name': '中文字幕',
          'url':
              'https://jable.tv/categories/chinese-subtitle/?sort_by=post_date',
        },
        // Footer repeat and external lookalike: one chip only.
        {'name': '中文字幕', 'url': 'https://jable.tv/categories/chinese-subtitle'},
        {'name': '外站', 'url': 'https://ads.example/categories/x/'},
      ]);
      expect(categories.map((c) => c.name).toList(), ['中文字幕', '無碼', '角色劇情']);
      expect(
        categories.every(
          (c) =>
              RegExp(r'^https://jable\.tv/categories/[^/]+/$').hasMatch(c.url),
        ),
        isTrue,
      );
    });

    test('too few extracted categories keep the seed', () {
      expect(
        verificationSiteCategories(config, [
          {'name': '最新影片', 'url': 'https://jable.tv/latest-updates/'},
          {
            'name': '中文字幕',
            'url': 'https://jable.tv/categories/chinese-subtitle/',
          },
        ]),
        isEmpty,
      );
    });

    test('legacy and stale-chip selections downgrade without error', () {
      final categories = config.categories;
      expect(verificationResolveCategory(categories, '全部').name, '最新影片');
      expect(verificationResolveCategory(categories, '最新').name, '最新影片');
      // Stale chips stored by the build that harvested the sort
      // menu / Telegram link as categories.
      expect(verificationResolveCategory(categories, '新片優先').name, '最新影片');
      expect(verificationResolveCategory(categories, '熱度優先').name, '最新影片');
      expect(
        verificationResolveCategory(categories, 'Telegram頻道').name,
        '最新影片',
      );
      expect(verificationResolveCategory(categories, '熱門影片').name, '熱門影片');
      expect(verificationResolveCategory(categories, '無碼').name, '無碼');
      expect(verificationResolveCategory(categories, '不存在的分類').name, '最新影片');
    });
  });

  group('supjav site categories', () {
    final config = humanVerificationConfigs['supjav']!;

    test('extracted menu dedupes, drops language and blogroll', () {
      final categories = verificationSiteCategories(config, [
        {'name': 'English', 'url': 'https://supjav.com/en/'},
        {'name': '中文', 'url': 'https://supjav.com/zh/'},
        {'name': '日本語', 'url': 'https://supjav.com/ja/'},
        {'name': '熱門', 'url': 'https://supjav.com/zh/popular'},
        {'name': '有碼', 'url': 'https://supjav.com/zh/category/censored-jav'},
        {'name': '無碼', 'url': 'https://supjav.com/zh/category/uncensored-jav'},
        {'name': '素人', 'url': 'https://supjav.com/zh/category/amateur'},
        {
          'name': '中文字幕',
          'url': 'https://supjav.com/zh/category/chinese-subtitles',
        },
        // Footer repeat + external blogroll: never chips.
        {'name': '有碼', 'url': 'https://supjav.com/zh/category/censored-jav/'},
        {'name': '外站', 'url': 'https://njavtv.blog/category/x'},
        {'name': 'supjav', 'url': 'https://supjav.com/zh/category/supjav'},
      ]);
      expect(categories.map((c) => c.name).toList(), [
        '熱門',
        '有碼',
        '無碼',
        '素人',
        '中文字幕',
      ]);
    });

    test('legacy 全部/最新 downgrades to 最新更新', () {
      expect(verificationResolveCategory(config.categories, '全部').name, '最新更新');
      expect(verificationResolveCategory(config.categories, '最新').name, '最新更新');
      expect(verificationResolveCategory(config.categories, '無碼').name, '無碼');
    });
  });

  group('embedded catalog on the browse page', () {
    testWidgets('no in-catalog search or loaded-count, tap opens detail page', (
      tester,
    ) async {
      SharedPreferences.setMockInitialValues({});
      final preferences = await SharedPreferences.getInstance();
      final store = testStore(preferences);
      // As on Chen's device: the restricted source is unlocked and
      // enabled, so its detail page is allowed to open.
      await store.saveProfile(
        id: 'default',
        name: '管理員',
        sources: const [],
        download: true,
        pin: 'source-pass-123',
      );
      await store.unlockAdvancedSources('source-pass-123');
      await store.setSourceEnabled('supjav', true);
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: HumanVerificationCatalogView(
              repository: _CoverFixtureRepository(),
              store: store,
              sourceId: 'supjav',
              debugInitialCards: const [
                VerificationCard(
                  'ABC-123 測試作品',
                  'https://supjav.com/zh/video/abc-123',
                  '',
                  duration: '1:23:45',
                ),
              ],
            ),
          ),
        ),
      );
      await tester.pump();
      // supjav site-menu seed chips, no 全部/最新, no site name.
      expect(find.text('最新更新'), findsOneWidget);
      expect(find.text('熱門'), findsOneWidget);
      expect(find.text('有碼'), findsOneWidget);
      expect(find.text('全部'), findsNothing);
      expect(find.text('SupJav'), findsNothing);
      // Chen 2026-12-20: search is the 瀏覽 page header search
      // only — no second search field, no 已載入 N 部 line.
      expect(find.byType(TextField), findsNothing);
      expect(find.textContaining('已載入'), findsNothing);
      expect(find.textContaining('目錄已載入'), findsNothing);
      // Verified catalog shows no verification page/status at all:
      // success auto-lands on the DTV poster grid (Chen 2026-12-20).
      expect(find.textContaining('驗證'), findsNothing);
      // Same DTV catalog card as other sources: DramaTile with
      // the duration as poster badge and the source as subtitle,
      // never the duration as title.
      expect(find.byType(DramaTile), findsOneWidget);
      expect(find.text('ABC-123 測試作品'), findsWidgets);
      expect(find.text('1:23:45'), findsOneWidget);
      expect(find.text('supjav'), findsOneWidget);
      final aspect = tester.widget<AspectRatio>(
        find
            .descendant(
              of: find.byType(DramaTile),
              matching: find.byType(AspectRatio),
            )
            .first,
      );
      expect(aspect.aspectRatio, closeTo(2 / 3, 0.001));
      // Tap goes to the shared DTV detail page first (poster /
      // title / 共1集 / 播放), not straight into resolution.
      await tester.tap(find.byType(DramaTile));
      await tester.pumpAndSettle();
      expect(find.byType(DetailScreen), findsOneWidget);
      expect(find.textContaining('共 1 集'), findsWidgets);
      expect(find.text('播放'), findsOneWidget);
      // Back returns to the same catalog grid.
      await tester.pageBack();
      await tester.pumpAndSettle();
      expect(find.byType(DetailScreen), findsNothing);
      expect(find.byType(DramaTile), findsOneWidget);
      expect(find.text('最新更新'), findsOneWidget);
    });

    testWidgets('jable chips start from the site-category seed', (
      tester,
    ) async {
      SharedPreferences.setMockInitialValues({});
      final preferences = await SharedPreferences.getInstance();
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: HumanVerificationCatalogView(
              repository: _CoverFixtureRepository(),
              store: testStore(preferences),
              sourceId: 'jable',
              debugInitialCards: const [
                VerificationCard(
                  'ABC-123 測試作品',
                  'https://jable.tv/videos/abc-123/',
                  '',
                  duration: '1:23:45',
                ),
              ],
            ),
          ),
        ),
      );
      await tester.pump();
      expect(find.text('最新影片'), findsOneWidget);
      expect(find.text('熱門影片'), findsOneWidget);
      expect(find.text('中文字幕'), findsOneWidget);
      expect(find.text('全部'), findsNothing);
      expect(find.byType(TextField), findsNothing);
      expect(find.textContaining('已載入'), findsNothing);
    });
  });

  group('guard identity isolation sequence', () {
    // Chen 2026-12-20: supjav every poster the same film; Jable
    // first play normal, second play supjav's film. Simulate the
    // sequential plays supjav A (gen 1) -> Jable B (gen 2) ->
    // supjav C (gen 3) and assert no capture crosses titles.
    bool accepts({
      required String origin,
      required String pageHost,
      required String pagePath,
      required String stage,
      required String detailUrl,
      String embedHost = '',
      int messageGeneration = 0,
      required int resolveGeneration,
      String kind = 'stream',
      String streamUrl = '',
      String requestHost = '',
      int capturedAtMs = 3000,
      int playStartedAtMs = 1000,
      int detailNavCompletedAtMs = 2000,
      int requestStartedAtMs = 0,
      bool serverAjax = false,
      int serverClickedAtMs = 0,
    }) => verificationGuardAccepts(
      kind: kind,
      origin: origin,
      sourceId: detailUrl.contains('jable.tv') ? 'jable' : 'supjav',
      pageHost: pageHost,
      pagePath: pagePath,
      stage: stage,
      detailUrl: detailUrl,
      embedHost: embedHost,
      messageGeneration: messageGeneration,
      resolveGeneration: resolveGeneration,
      streamUrl: streamUrl,
      requestHost: requestHost,
      capturedAtMs: capturedAtMs,
      playStartedAtMs: playStartedAtMs,
      detailNavCompletedAtMs: detailNavCompletedAtMs,
      requestStartedAtMs: requestStartedAtMs,
      serverAjax: serverAjax,
      serverClickedAtMs: serverClickedAtMs,
    );

    test('supjav A -> jable B -> supjav C never cross-pollute', () {
      const detailA = 'https://supjav.com/zh/111.html';
      const detailB = 'https://jable.tv/videos/abc-123/';
      const detailC = 'https://supjav.com/zh/222.html';

      // Play A: detail DOM preview scan is A's page, but during
      // fetch-parse the same DOM scan must not win over the embed
      // fetch result; the SERVER AJAX fetch answer counts.
      expect(
        accepts(
          origin: 'dom',
          pageHost: 'supjav.com',
          pagePath: '/zh/111.html',
          stage: 'fetch',
          detailUrl: detailA,
          embedHost: 'playrandom.click',
          messageGeneration: 1,
          resolveGeneration: 1,
        ),
        isFalse,
      );
      // Ambient detail-page fetch hls is always rejected; only a
      // SERVER-click AJAX answer (request after the click) or a
      // fetch of the embed line itself may carry supjav's stream.
      expect(
        accepts(
          origin: 'fetch',
          pageHost: 'supjav.com',
          pagePath: '/zh/111.html',
          stage: 'fetch',
          detailUrl: detailA,
          embedHost: 'playrandom.click',
          messageGeneration: 1,
          resolveGeneration: 1,
        ),
        isFalse,
      );
      expect(
        accepts(
          origin: 'fetch',
          pageHost: 'supjav.com',
          pagePath: '/zh/111.html',
          stage: 'detail',
          detailUrl: detailA,
          messageGeneration: 1,
          resolveGeneration: 1,
          serverAjax: true,
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2600,
        ),
        isTrue,
      );
      expect(
        accepts(
          origin: 'fetch',
          pageHost: 'supjav.com',
          pagePath: '/zh/111.html',
          stage: 'fetch',
          detailUrl: detailA,
          embedHost: 'playrandom.click',
          messageGeneration: 1,
          resolveGeneration: 1,
          requestHost: 'playrandom.click',
        ),
        isTrue,
      );

      // Play B (Jable): A's page still posting (stale generation,
      // wrong slug) is rejected in every stage; B's own detail
      // DOM stream counts.
      for (final stage in ['detail', 'fetch', 'navigate']) {
        expect(
          accepts(
            origin: 'dom',
            pageHost: 'supjav.com',
            pagePath: '/zh/111.html',
            stage: stage,
            detailUrl: detailB,
            messageGeneration: 1,
            resolveGeneration: 2,
          ),
          isFalse,
          reason: 'stale supjav A report in stage $stage',
        );
        expect(
          accepts(
            origin: 'fetch',
            pageHost: 'supjav.com',
            pagePath: '/zh/111.html',
            stage: stage,
            detailUrl: detailB,
            messageGeneration: 1,
            resolveGeneration: 2,
          ),
          isFalse,
          reason: 'stale supjav A fetch report in stage $stage',
        );
      }
      expect(
        accepts(
          origin: 'dom',
          pageHost: 'jable.tv',
          pagePath: '/videos/abc-123/',
          stage: 'detail',
          detailUrl: detailB,
          messageGeneration: 2,
          resolveGeneration: 2,
        ),
        isTrue,
      );
      // B's catalog page DOM (previous page before detail loads)
      // never counts as B's stream.
      expect(
        accepts(
          origin: 'dom',
          pageHost: 'jable.tv',
          pagePath: '/latest-updates/',
          stage: 'detail',
          detailUrl: detailB,
          messageGeneration: 2,
          resolveGeneration: 2,
        ),
        isFalse,
      );

      // Play C (supjav again): B's reports and A's slug rejected;
      // C's SERVER fetch answer and landed embed DOM count.
      expect(
        accepts(
          origin: 'dom',
          pageHost: 'jable.tv',
          pagePath: '/videos/abc-123/',
          stage: 'detail',
          detailUrl: detailC,
          messageGeneration: 2,
          resolveGeneration: 3,
        ),
        isFalse,
      );
      expect(
        accepts(
          origin: 'dom',
          pageHost: 'supjav.com',
          pagePath: '/zh/111.html',
          stage: 'detail',
          detailUrl: detailC,
          messageGeneration: 3,
          resolveGeneration: 3,
        ),
        isFalse,
      );
      expect(
        accepts(
          origin: 'xhr',
          pageHost: 'supjav.com',
          pagePath: '/zh/222.html',
          stage: 'detail',
          detailUrl: detailC,
          messageGeneration: 3,
          resolveGeneration: 3,
          kind: 'embed',
        ),
        isTrue,
      );
      expect(
        accepts(
          origin: 'dom',
          pageHost: 'playrandom.click',
          pagePath: '/embed/xyz',
          stage: 'navigate',
          detailUrl: detailC,
          embedHost: 'playrandom.click',
          messageGeneration: 3,
          resolveGeneration: 3,
        ),
        isTrue,
      );
      // Navigate stage before landing: detail-page DOM rejected.
      expect(
        accepts(
          origin: 'dom',
          pageHost: 'supjav.com',
          pagePath: '/zh/222.html',
          stage: 'navigate',
          detailUrl: detailC,
          embedHost: 'playrandom.click',
          messageGeneration: 3,
          resolveGeneration: 3,
        ),
        isFalse,
      );
    });

    // Chen 2026-12-20 log sequence: Jable dsod-169 -> dsod-151
    // (late edge-hls capture 0.1s after play-start) -> idpc-012 ->
    // ebwh-363 -> supjav, every play gen=1, and dsod-151's stream
    // played for all of them. Five consecutive cross-source plays
    // with late captures / replayed old messages must never cross.
    test('five sequential plays jable x3 -> supjav x2 never cross', () {
      final plays =
          <
            ({
              String sourceId,
              String detailUrl,
              String pageHost,
              String pagePath,
              String ownStream,
            })
          >[
            (
              sourceId: 'jable',
              detailUrl: 'https://jable.tv/videos/dsod-169/',
              pageHost: 'jable.tv',
              pagePath: '/videos/dsod-169/',
              ownStream: 'https://edge-hls.growcdnssedge.com/hls/dsod-169.m3u8',
            ),
            (
              sourceId: 'jable',
              detailUrl: 'https://jable.tv/videos/dsod-151/',
              pageHost: 'jable.tv',
              pagePath: '/videos/dsod-151/',
              ownStream: 'https://edge-hls.growcdnssedge.com/hls/dsod-151.m3u8',
            ),
            (
              sourceId: 'jable',
              detailUrl: 'https://jable.tv/videos/idpc-012/',
              pageHost: 'jable.tv',
              pagePath: '/videos/idpc-012/',
              ownStream: 'https://edge-hls.growcdnssedge.com/hls/idpc-012.m3u8',
            ),
            (
              sourceId: 'supjav',
              detailUrl: 'https://supjav.com/zh/111.html',
              pageHost: 'supjav.com',
              pagePath: '/zh/111.html',
              ownStream: 'https://cdn.example.com/supjav/111.m3u8',
            ),
            (
              sourceId: 'supjav',
              detailUrl: 'https://supjav.com/zh/222.html',
              pageHost: 'supjav.com',
              pagePath: '/zh/222.html',
              ownStream: 'https://cdn.example.com/supjav/222.m3u8',
            ),
          ];

      var previousGen = 0;
      // The leaking capture: dsod-151's stream, posted late with
      // its request-start generation, replayed into every later
      // play exactly as the log showed.
      ({int gen, int capturedAtMs, String stream})? leaked;
      for (var i = 0; i < plays.length; i++) {
        final play = plays[i];
        final gen = verificationNextResolveGeneration();
        expect(
          gen,
          greaterThan(previousGen),
          reason: 'generation is global monotonic across plays',
        );
        previousGen = gen;
        final playStart = 100000 + i * 100000;
        final navDone = playStart + 2000;

        String? decide({
          required int messageGeneration,
          required int capturedAtMs,
          required String origin,
          required String streamUrl,
          String? pageHost,
          String? pagePath,
          String stage = 'detail',
          String embedHost = '',
          String requestHost = '',
          bool serverAjax = false,
          int serverClickedAtMs = 0,
          int requestStartedAtMs = 0,
          int navCompletedAtMs = -1,
        }) => verificationGuardRejection(
          kind: 'stream',
          origin: origin,
          sourceId: play.sourceId,
          pageHost: pageHost ?? play.pageHost,
          pagePath: pagePath ?? play.pagePath,
          stage: stage,
          detailUrl: play.detailUrl,
          embedHost: embedHost,
          messageGeneration: messageGeneration,
          resolveGeneration: gen,
          streamUrl: streamUrl,
          requestHost: requestHost,
          capturedAtMs: capturedAtMs,
          playStartedAtMs: playStart,
          detailNavCompletedAtMs: navCompletedAtMs < 0
              ? navDone
              : navCompletedAtMs,
          requestStartedAtMs: requestStartedAtMs,
          serverAjax: serverAjax,
          serverClickedAtMs: serverClickedAtMs,
        );

        // Replay of the previous title's late capture (old rid,
        // fresh arrival time): stale-gen, never this play's stream.
        if (leaked != null) {
          expect(
            decide(
              messageGeneration: leaked.gen,
              capturedAtMs: navDone + 100,
              origin: 'fetch',
              streamUrl: leaked.stream,
            ),
            'stale-gen',
            reason: 'play $i replayed previous capture',
          );
          // Same leak retagged with the current rid (the old bug:
          // response-time rid) still cannot cross: Jable fetch
          // streams must carry this slug, supjav rejects the
          // Jable CDN outright.
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 100,
              origin: 'fetch',
              streamUrl: leaked.stream,
            ),
            play.sourceId == 'supjav' ? 'foreign-cdn' : 'wrong-slug',
            reason: 'play $i retagged previous capture',
          );
        }
        // Untagged reports never count.
        expect(
          decide(
            messageGeneration: 0,
            capturedAtMs: navDone + 100,
            origin: 'dom',
            streamUrl: play.ownStream,
          ),
          'stale-gen',
        );
        // Capture from before this detail navigation completed
        // (alreadyLoaded previous page still posting): before-nav.
        expect(
          decide(
            messageGeneration: gen,
            capturedAtMs: navDone - 100,
            origin: 'dom',
            streamUrl: play.ownStream,
          ),
          'before-nav',
        );
        expect(
          decide(
            messageGeneration: gen,
            capturedAtMs: navDone + 100,
            origin: 'dom',
            streamUrl: play.ownStream,
            navCompletedAtMs: 0,
          ),
          'before-nav',
        );
        // Wrong-slug page fetch (previous detail still live).
        expect(
          decide(
            messageGeneration: gen,
            capturedAtMs: navDone + 100,
            origin: 'fetch',
            streamUrl: play.ownStream,
            pagePath: play.sourceId == 'jable'
                ? '/videos/zzz-999/'
                : '/zh/999.html',
          ),
          'wrong-slug',
        );

        // This play's own stream, by its legitimate route only.
        if (play.sourceId == 'jable') {
          // hlsUrl from this slug's detail DOM.
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 300,
              origin: 'dom',
              streamUrl: play.ownStream,
            ),
            isNull,
            reason: 'play $i own hlsUrl',
          );
          // Fetch capture carrying this slug.
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 300,
              origin: 'fetch',
              streamUrl: play.ownStream,
            ),
            isNull,
          );
        } else {
          // Ambient detail fetch/dom hls always rejected, even
          // after a SERVER click if the request predates it.
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 300,
              origin: 'fetch',
              streamUrl: play.ownStream,
            ),
            'detail-fetch-hls',
          );
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 300,
              origin: 'dom',
              streamUrl: play.ownStream,
            ),
            'detail-dom-hls',
          );
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 300,
              origin: 'fetch',
              streamUrl: play.ownStream,
              serverAjax: true,
              serverClickedAtMs: navDone + 200,
              requestStartedAtMs: navDone + 100,
            ),
            'detail-fetch-hls',
            reason: 'request started before the SERVER click',
          );
          // SERVER AJAX answer and embed navigation are the
          // legitimate supjav routes.
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 300,
              origin: 'fetch',
              streamUrl: play.ownStream,
              serverAjax: true,
              serverClickedAtMs: navDone + 200,
              requestStartedAtMs: navDone + 250,
            ),
            isNull,
            reason: 'play $i own SERVER AJAX stream',
          );
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 300,
              origin: 'dom',
              streamUrl: play.ownStream,
              pageHost: 'playrandom.click',
              pagePath: '/embed/x',
              stage: 'navigate',
              embedHost: 'playrandom.click',
            ),
            isNull,
          );
        }

        if (i == 1) {
          leaked = (
            gen: gen,
            capturedAtMs: navDone + 100,
            stream: play.ownStream,
          );
        }
      }
    });

    test('guard script tags request-start identity and resets', () {
      final script = verificationGuardScript(
        humanVerificationConfigs['jable']!,
      );
      // Timestamp + request-start meta on every report.
      expect(script, contains('ts: Date.now()'));
      expect(script, contains('requestMeta'));
      expect(script, contains('serverAjax'));
      expect(script, contains('reqAt'));
      // Play-start / nav-complete reset clears captured state.
      expect(script, contains('__dtvGuardReset'));
      expect(script, contains('seenStream.clear()'));
      expect(script, contains('seenEmbed.clear()'));
      expect(verificationGuardResetScript(7), contains('__dtvGuardReset(7)'));
      // SERVER click stamps its time/gen for the AJAX binding.
      expect(
        verificationServerClickScript(0),
        contains('__dtvServerClickAt = Date.now()'),
      );
      // Fetch-parse results carry generation + embed host.
      final fetch = verificationFetchParseScript(
        'https://playrandom.click/embed/1',
      );
      expect(fetch, contains('rid: window.__dtvResolveId'));
      expect(fetch, contains('reqHost'));
    });
  });
  group('2026-12-20 restricted batch', () {
    test('native and verification sources are restricted', () {
      for (final id in [
        'xmorex',
        'sex8zy',
        'getav',
        '5lxtv',
        'javrate',
        'huaduys',
        'xo',
      ]) {
        expect(SourceSite.isRestricted(id), isTrue, reason: id);
        expect(SourceSite.byId(id).adult, isTrue, reason: id);
        expect(
          SourceSite.byId(id).contentKind,
          SourceContentKind.restricted,
          reason: id,
        );
        expect(SourceSite.byId(id).pagedSearch, isTrue, reason: id);
      }
      // hsck123 deleted outright (Chen 2026-12-20) and hsck
      // deleted outright (Chen 2026-12-21): neither appears in
      // the restricted/list/search entries, identities retained
      // as legacy for old favorites/history only.
      for (final id in ['hsck123', 'hsck']) {
        expect(SourceSite.isRestricted(id), isFalse, reason: id);
        expect(SourceSite.isAvailable(id), isFalse, reason: id);
        expect(SourceSite.isLegacyRecordOnly(id), isTrue, reason: id);
        expect(SourceSite.byId(id).name, id, reason: id);
        expect(SourceSite.byId(id).pagedSearch, isFalse, reason: id);
        expect(
          SourceSite.currentValues.any((site) => site.id == id),
          isFalse,
          reason: id,
        );
      }
    });

    test('verification batch registry seeds and host allowlist', () {
      final seeds = {
        // Chen 2026-12-21: only 有碼/無碼/AI去碼/字幕/4K.
        'getav': ['有碼', '無碼', 'AI去碼', '字幕', '4K'],
        // Chen 2026-12-21: exactly the 18 /channels categories.
        '5lxtv': [
          '無碼a片',
          '歐美AV',
          '有碼A片',
          '偷拍盜攝',
          '中文字幕',
          '素人影片',
          '國產AV',
          'H動漫畫',
          'onlyfans訂閱影音',
          '網紅UP主',
          '黑料吃瓜',
          'FC2外流',
          '綠帽NTR',
          '二次元寫真',
          '美女脫衣',
          '成人短劇',
          '無碼中文',
          '無碼破解',
        ],
        'javrate': ['最新更新', '無碼A片', '日本A片', '國產AV', '中文字幕', '無碼破解'],
        'huaduys': ['中文字幕', '無字幕', '國產', '動漫', '歐美'],
        'xo': ['最新上傳'],
      };
      seeds.forEach((id, names) {
        expect(sourceNeedsHumanVerification(id), isTrue, reason: id);
        final config = humanVerificationConfigs[id]!;
        expect(
          config.categories.map((c) => c.name).toList(),
          names,
          reason: id,
        );
        // Only the site's own domain (plus challenge host).
        expect(config.hostAllowed(Uri.parse(config.url).host), isTrue);
        expect(config.hostAllowed('evil.example'), isFalse, reason: id);
        expect(config.hostAllowed('challenges.cloudflare.com'), isTrue);
      });
    });

    test('generic category extraction replaces the seed', () {
      final config = humanVerificationConfigs['getav']!;
      final site = verificationSiteCategories(config, [
        {'name': '中文字幕', 'url': 'https://getav.net/zh-TW/chinese-subtitle'},
        {'name': '4K', 'url': 'https://getav.net/zh-TW/4k'},
        {'name': '無碼', 'url': 'https://getav.net/zh-TW/uncensored'},
        // Detail/search/sort/external rows never become chips.
        {'name': '作品', 'url': 'https://getav.net/zh-TW/videos/ABC-123'},
        {'name': '搜尋', 'url': 'https://getav.net/zh-TW/search?q=x'},
        {'name': '熱度優先', 'url': 'https://getav.net/zh-TW/4k?sort_by=hot'},
        {'name': '外站', 'url': 'https://evil.example/zh-TW/4k'},
      ]);
      // 中文字幕 label maps to the 字幕 category (Chen 2026-12-21).
      expect(site.map((c) => c.name).toList(), ['無碼', '字幕', '4K']);
      // MacCMS type listings keep their long shape.
      final huaduys = humanVerificationConfigs['huaduys']!;
      expect(
        verificationIsCategoryUrl(
          huaduys,
          'https://skbf.huaduys.vip/index.php/vod/type/id/1.html',
        ),
        isTrue,
      );
      expect(
        verificationIsCategoryUrl(
          huaduys,
          'https://skbf.huaduys.vip/index.php/vod/detail/id/9.html',
        ),
        isFalse,
      );
    });

    test('GetAV/5lxtv/javrate nav junk never chips or cards', () {
      // Chen 2026-12-20 screenshots: index/footer/feature links
      // harvested as categories and posterless junk cards.
      final getav = humanVerificationConfigs['getav']!;
      final site = verificationSiteCategories(getav, [
        {'name': '熱門', 'url': 'https://getav.net/zh-TW/hot'},
        {'name': '有碼', 'url': 'https://getav.net/zh-TW/censored'},
        {'name': '無碼', 'url': 'https://getav.net/zh-TW/uncensored'},
        {'name': 'AI去碼', 'url': 'https://getav.net/zh-TW/ai-decensored'},
        {'name': '字幕', 'url': 'https://getav.net/zh-TW/subtitle'},
        {'name': '4K4K', 'url': 'https://getav.net/zh-TW/4k'},
        {'name': '演員', 'url': 'https://getav.net/zh-TW/actors'},
        {'name': '題材', 'url': 'https://getav.net/zh-TW/genres'},
        {'name': '資料庫', 'url': 'https://getav.net/zh-TW/database'},
        {'name': '遊戲中心', 'url': 'https://getav.net/zh-TW/games'},
        {'name': '服務條款', 'url': 'https://getav.net/zh-TW/terms'},
        {'name': '隱私政策', 'url': 'https://getav.net/zh-TW/privacy'},
      ]);
      expect(site.map((c) => c.name).toList(), [
        '有碼',
        '無碼',
        'AI去碼',
        '字幕',
        '4K',
      ]);
      for (final junk in [
        'AI去碼',
        '4K4K',
        '遊戲中心',
        '服務條款',
        '隱私政策',
        'DMCA',
        '檢舉濫用',
      ]) {
        expect(
          isVerificationCatalogCard(junk, 'https://getav.net/zh-TW/terms'),
          isFalse,
          reason: junk,
        );
      }
      expect(
        isVerificationCatalogCard(
          'SNOS-525 標題',
          'https://getav.net/zh-TW/videos/snos-525',
        ),
        isTrue,
      );
      final lx = humanVerificationConfigs['5lxtv']!;
      final lxSite = verificationSiteCategories(lx, [
        {'name': '女優', 'url': 'https://5lxtv.com/actors'},
        {'name': '標籤', 'url': 'https://5lxtv.com/tags'},
        {'name': '排行', 'url': 'https://5lxtv.com/ranking'},
        {'name': '加入桌面', 'url': 'https://5lxtv.com/install'},
        {'name': '收藏', 'url': 'https://5lxtv.com/favorites'},
        {'name': '最新', 'url': 'https://5lxtv.com/latest'},
        {'name': '短劇', 'url': 'https://5lxtv.com/ai-drama'},
        // /channels cards carry an English prefix (verified live).
        {'name': 'Uncensored 無碼a片', 'url': 'https://5lxtv.com/uncensored'},
        {'name': 'AI Drama 成人短劇', 'url': 'https://5lxtv.com/ai-drama'},
        {'name': 'Decensored 無碼破解', 'url': 'https://5lxtv.com/decensored'},
      ]);
      expect(lxSite.map((c) => c.name).toList(), ['無碼a片', '成人短劇', '無碼破解']);
      // Old stored 最新/短劇 selections resolve, never error.
      expect(verificationResolveCategory(lx.categories, '短劇').name, '成人短劇');
      expect(verificationResolveCategory(lx.categories, '最新').name, '無碼a片');
      expect(verificationResolveCategory(getav.categories, '熱門').name, '有碼');
      expect(verificationResolveCategory(getav.categories, '中文字幕').name, '字幕');
      // 5lxtv category cards are never works; /videos/<id> are.
      expect(
        isVerificationCatalogCard('無碼a片', 'https://5lxtv.com/uncensored'),
        isFalse,
      );
      expect(
        isVerificationCatalogCard('某作品標題', 'https://5lxtv.com/videos/abc123'),
        isTrue,
      );
      final javrate = humanVerificationConfigs['javrate']!;
      final jrSite = verificationSiteCategories(javrate, [
        {'name': 'AV女優', 'url': 'https://www.javrate.com/actors'},
        {'name': '分類找片', 'url': 'https://www.javrate.com/categories'},
        {'name': '官方電報群', 'url': 'https://www.javrate.com/telegram'},
        {'name': '成人直播', 'url': 'https://www.javrate.com/live'},
        {'name': '最新更新', 'url': 'https://www.javrate.com/latest'},
        {'name': '無碼A片', 'url': 'https://www.javrate.com/uncensored'},
        {'name': '日本A片', 'url': 'https://www.javrate.com/japanese'},
        {'name': '無碼破解', 'url': 'https://www.javrate.com/decensored'},
      ]);
      expect(jrSite.map((c) => c.name).toList(), [
        '最新更新',
        '無碼A片',
        '日本A片',
        '無碼破解',
      ]);
      // huaduys (Chen 2026-12-20): only five categories, site
      // simplified labels display traditional, 動漫 never 動畫.
      final huaduys = humanVerificationConfigs['huaduys']!;
      final hdSite = verificationSiteCategories(huaduys, [
        {
          'name': '欧美',
          'url': 'https://skbf.huaduys.vip/index.php/vod/type/id/5.html',
        },
        {
          'name': '动漫',
          'url': 'https://skbf.huaduys.vip/index.php/vod/type/id/4.html',
        },
        {
          'name': '国产',
          'url': 'https://skbf.huaduys.vip/index.php/vod/type/id/3.html',
        },
        {
          'name': '无字幕',
          'url': 'https://skbf.huaduys.vip/index.php/vod/type/id/2.html',
        },
        {
          'name': '中文字幕',
          'url': 'https://skbf.huaduys.vip/index.php/vod/type/id/1.html',
        },
        {'name': '首页', 'url': 'https://skbf.huaduys.vip/'},
        {
          'name': '排行榜',
          'url': 'https://skbf.huaduys.vip/index.php/vod/type/id/9.html',
        },
      ]);
      expect(hdSite.map((c) => c.name).toList(), [
        '中文字幕',
        '無字幕',
        '國產',
        '動漫',
        '歐美',
      ]);
      // xo (Chen 2026-12-20): poster-category index, DOM/group
      // order, counts stripped, duplicates and group headings out.
      final xo = humanVerificationConfigs['xo']!;
      final xoSite = verificationSiteCategories(xo, [
        {
          'name': '中文字幕 1114 部影片',
          'url': 'https://xojav.tv/categories/chinese-subtitle',
          'group': '按主題',
        },
        {
          'name': '無碼解放',
          'url': 'https://xojav.tv/categories/uncensored',
          'group': '按主題',
        },
        {
          'name': '台灣AV',
          'url': 'https://xojav.tv/categories/taiwan',
          'group': '按主題',
        },
        {
          'name': '絲襪',
          'url': 'https://xojav.tv/categories/stockings',
          'group': '按主題',
        },
        {
          'name': '婚紗',
          'url': 'https://xojav.tv/categories/wedding-dress',
          'group': '衣著',
        },
        {
          'name': '絲襪',
          'url': 'https://xojav.tv/categories/stockings',
          'group': '衣著',
        },
        {
          'name': '按主題',
          'url': 'https://xojav.tv/categories/theme',
          'group': '',
        },
        {'name': '作品', 'url': 'https://xojav.tv/video/ABC-123', 'group': '按主題'},
        {
          'name': '巨乳',
          'url': 'https://xojav.tv/categories/big-boobs',
          'group': '身材',
        },
      ]);
      expect(xoSite.map((c) => c.name).toList(), [
        '中文字幕',
        '無碼解放',
        '台灣AV',
        '絲襪',
        '婚紗',
        '巨乳',
      ]);
      final xoScript = verificationPosterCategoriesFetchScript(const [
        'https://xojav.tv/categories/',
      ]);
      expect(xoScript, contains('部影片'));
      expect(xoScript, contains('__dtvCategoriesResult'));
    });

    test('ppnix chips are main categories, filters go to the panel', () {
      // Chen 2026-12-20 screenshot: 首頁/電影/電視劇/全部/喜劇/動作…
      // chipped and filter values became posterless cards.
      final ppnix = humanVerificationConfigs['ppnix']!;
      final rows = [
        {'name': '首頁', 'url': 'https://www.ppnix.com/tw/'},
        {'name': '熱門電影', 'url': 'https://www.ppnix.com/tw/hot/'},
        {'name': '電影', 'url': 'https://www.ppnix.com/tw/movie/'},
        {'name': '電視劇', 'url': 'https://www.ppnix.com/tw/tv/'},
        {'name': '喜劇', 'url': 'https://www.ppnix.com/tw/movie/comedy/'},
        {'name': '動作', 'url': 'https://www.ppnix.com/tw/movie/action/'},
        {'name': '中國大陸', 'url': 'https://www.ppnix.com/tw/movie/cn/'},
        {'name': '2026', 'url': 'https://www.ppnix.com/tw/movie/2026/'},
      ];
      expect(
        verificationSiteCategories(ppnix, rows).map((c) => c.name).toList(),
        ['全部', '電影', '電視劇'],
      );
      final groups = verificationPpnixFilterGroups(ppnix, rows);
      expect(groups.map((g) => g.$1).toList(), ['類型', '地區', '年份']);
      expect(groups.first.$2.map((c) => c.name).toList(), ['喜劇', '動作']);
      for (final junk in ['黑色電影', '中國大陸', '羅馬尼亞', '熱門電影', '2026']) {
        expect(
          isVerificationCatalogCard(
            junk,
            'https://www.ppnix.com/tw/movie/comedy.html',
          ),
          isFalse,
          reason: junk,
        );
      }
      expect(
        isVerificationCatalogCard('範例電影', 'https://www.ppnix.com/tw/movie/'),
        isFalse,
      );
      // Real work shape (live 2026-12-21): /tw/{movie|tv}/{id}.html
      // on the homepage 正在上映 rail and both listings. The old
      // /tw/{id}.html rule rejected every card and the catalog
      // never entered (Chen screenshot: homepage loaded, status
      // stuck on 正在等待頁面完成）.
      expect(
        isVerificationCatalogCard(
          '範例電影',
          'https://www.ppnix.com/tw/movie/9497.html',
        ),
        isTrue,
      );
      expect(
        isVerificationCatalogCard(
          '範例劇集',
          'https://www.ppnix.com/tw/tv/9430.html',
        ),
        isTrue,
      );
      for (final junk in [
        'https://www.ppnix.com/tw/movie/----onclick.html',
        'https://www.ppnix.com/tw/movie/---1-.html',
        'https://www.ppnix.com/tw/abc123.html',
        'https://www.ppnix.com/tw/',
      ]) {
        expect(isVerificationCatalogCard('範例電影', junk), isFalse, reason: junk);
      }
    });

    test('catalog entry decision is bounded, challenge waits', () {
      expect(
        verificationCatalogEntryDecision(
          challenge: true,
          itemCount: 0,
          emptyPolls: 999,
        ),
        VerificationCatalogEntry.challenge,
      );
      expect(
        verificationCatalogEntryDecision(
          challenge: false,
          itemCount: 17,
          emptyPolls: 0,
        ),
        VerificationCatalogEntry.enter,
      );
      expect(
        verificationCatalogEntryDecision(
          challenge: false,
          itemCount: 0,
          emptyPolls: verificationCatalogEmptyPollLimit - 1,
        ),
        VerificationCatalogEntry.wait,
      );
      expect(
        verificationCatalogEntryDecision(
          challenge: false,
          itemCount: 0,
          emptyPolls: verificationCatalogEmptyPollLimit,
        ),
        VerificationCatalogEntry.failed,
      );
    });

    test('javrate/huaduys nav and subcategory labels never cards', () {
      // Chen 2026-12-21 screenshots: javrate nav labels and
      // huaduys subcategory labels became posterless cards above
      // the real works, on listing-shaped addresses.
      for (final junk in [
        '無碼A片',
        '日本A片',
        '國產AV',
        'AV女優',
        '分類找片',
        '最多人看',
        '無碼破解',
        '最新A片',
        '中文字幕A片',
        '手指插入',
      ]) {
        expect(
          isVerificationCatalogCard(
            junk,
            'https://www.javrate.com/list/uncensored',
          ),
          isFalse,
          reason: junk,
        );
        // Even on a detail-shaped address the exact nav label
        // is not a work.
        expect(
          isVerificationCatalogCard(
            junk,
            'https://www.javrate.com/video/abc-123',
            cover: 'https://img.example/x.jpg',
          ),
          isFalse,
          reason: junk,
        );
      }
      for (final junk in [
        '中字無碼',
        '中字有碼',
        '步兵無碼',
        '騎兵有碼',
        '糖心Vlog',
        '國產傳媒',
        '國產精品',
        '中字裡番',
        '3D動漫',
        'AI短劇',
        '中字无码',
        '国产传媒',
      ]) {
        expect(
          isVerificationCatalogCard(
            junk,
            'https://skbf.huaduys.vip/index.php/vod/type/id/6.html',
          ),
          isFalse,
          reason: junk,
        );
      }
      // MacCMS type/search listings are never cards whatever
      // the label; detail/play shapes with a poster are.
      expect(
        isVerificationCatalogCard(
          '某個分類名稱',
          'https://skbf.huaduys.vip/index.php/vod/type/id/6.html',
          cover: 'https://img.example/x.jpg',
        ),
        isFalse,
      );
      expect(
        isVerificationCatalogCard(
          '真實作品標題範例',
          'https://skbf.huaduys.vip/index.php/vod/detail/id/987.html',
          cover: 'https://img.example/x.jpg',
        ),
        isTrue,
      );
      expect(
        isVerificationCatalogCard(
          'ABC-123 真實作品',
          'https://www.javrate.com/video/abc-123',
          cover: 'https://img.example/x.jpg',
        ),
        isTrue,
      );
      // Unknown short posterless labels on these hosts are nav;
      // the same label with a poster or a full title survives.
      expect(
        isVerificationCatalogCard(
          '未知分類',
          'https://www.javrate.com/video/abc-123',
        ),
        isFalse,
      );
      expect(
        isVerificationCatalogCard(
          '未知分類',
          'https://www.javrate.com/video/abc-123',
          cover: 'https://img.example/x.jpg',
        ),
        isTrue,
      );
    });

    test('huaduys subcategories go to 排序與篩選, chips stay five', () {
      final huaduys = humanVerificationConfigs['huaduys']!;
      final rows = [
        {
          'name': '中文字幕',
          'url': 'https://skbf.huaduys.vip/index.php/vod/type/id/1.html',
        },
        {
          'name': '无字幕',
          'url': 'https://skbf.huaduys.vip/index.php/vod/type/id/2.html',
        },
        {
          'name': '国产',
          'url': 'https://skbf.huaduys.vip/index.php/vod/type/id/3.html',
        },
        {
          'name': '动漫',
          'url': 'https://skbf.huaduys.vip/index.php/vod/type/id/4.html',
        },
        {
          'name': '欧美',
          'url': 'https://skbf.huaduys.vip/index.php/vod/type/id/5.html',
        },
        {
          'name': '中字无码',
          'url': 'https://skbf.huaduys.vip/index.php/vod/type/id/6.html',
        },
        {
          'name': '糖心Vlog',
          'url': 'https://skbf.huaduys.vip/index.php/vod/type/id/7.html',
        },
        {
          'name': 'AI短剧',
          'url': 'https://skbf.huaduys.vip/index.php/vod/type/id/8.html',
        },
        // A detail address is not a subcategory option.
        {
          'name': '步兵無碼',
          'url': 'https://skbf.huaduys.vip/index.php/vod/detail/id/9.html',
        },
      ];
      expect(
        verificationSiteCategories(huaduys, rows).map((c) => c.name).toList(),
        ['中文字幕', '無字幕', '國產', '動漫', '歐美'],
      );
      final groups = verificationHuaduysFilterGroups(huaduys, rows);
      expect(groups.length, 1);
      expect(groups.first.$1, '子分類');
      expect(groups.first.$2.map((c) => c.name).toList(), [
        '中字無碼',
        '糖心Vlog',
        'AI短劇',
      ]);
    });

    test('xo pagination follows site links, then path segments', () {
      final xo = humanVerificationConfigs['xo']!;
      // Numbered pagination links in the site's own shape win,
      // smallest page past current, off-host/stale rows ignored.
      expect(
        verificationNextFromPageLinks(xo, [
          {'label': '1', 'url': 'https://xojav.tv/categories/taiwan/'},
          {'label': '3', 'url': 'https://xojav.tv/categories/taiwan/3/'},
          {'label': '2', 'url': 'https://xojav.tv/categories/taiwan/2/'},
          {'label': '2', 'url': 'https://evil.example/categories/taiwan/2/'},
        ], 1),
        'https://xojav.tv/categories/taiwan/2/',
      );
      expect(
        verificationNextFromPageLinks(xo, [
          {'label': '下一頁', 'url': 'https://xojav.tv/categories/taiwan/?page=4'},
        ], 3),
        'https://xojav.tv/categories/taiwan/?page=4',
      );
      // Derived fallback pages by path segment, not ?page=N
      // (which the site ignored, re-serving page 1).
      expect(
        verificationNextPageUrl(xo, 'https://xojav.tv/categories/taiwan/', 2),
        'https://xojav.tv/categories/taiwan/2/',
      );
      expect(
        verificationNextPageUrl(xo, 'https://xojav.tv/', 2),
        'https://xojav.tv/2/',
      );
      expect(verificationListingPageNumber('https://xojav.tv/2/'), 2);
      expect(
        verificationListingPageNumber(
          'https://xojav.tv/categories/taiwan/3/',
        ),
        3,
      );
      // A short xo page still has more; other sources keep 20.
      expect(verificationHasMore(xo, 12, ''), isTrue);
      expect(verificationHasMore(xo, 11, ''), isFalse);
      expect(
        verificationHasMore(humanVerificationConfigs['jable']!, 12, ''),
        isFalse,
      );
      expect(verificationHasMore(xo, 0, 'https://xojav.tv/2/'), isTrue);
    });

    test('huaduys MacCMS pagination shapes derive and parse', () {
      final huaduys = humanVerificationConfigs['huaduys']!;
      expect(
        verificationNextPageUrl(
          huaduys,
          'https://skbf.huaduys.vip/index.php/vod/type/id/1.html',
          2,
        ),
        'https://skbf.huaduys.vip/index.php/vod/type/id/1/page/2.html',
      );
      expect(
        verificationNextPageUrl(
          huaduys,
          'https://skbf.huaduys.vip/index.php/vod/type/id/1/page/2.html',
          3,
        ),
        'https://skbf.huaduys.vip/index.php/vod/type/id/1/page/3.html',
      );
      expect(
        verificationListingPageNumber(
          'https://skbf.huaduys.vip/index.php/vod/type/id/5.html',
        ),
        isNull,
      );
      expect(
        verificationListingPageNumber(
          'https://skbf.huaduys.vip/index.php/vod/type/id/5/page/2.html',
        ),
        2,
      );
    });

    test('saved card path rebuilds verbatim, bare slug uses template', () {
      final getav = humanVerificationConfigs['getav']!;
      expect(
        getav.detailUrl('zh-TW/videos/ABC-123'),
        'https://getav.net/zh-TW/videos/ABC-123',
      );
      expect(
        getav.detailUrl('ABC-123'),
        'https://getav.net/zh-TW/videos/ABC-123',
      );
      expect(getav.searchUrl('ABC 123'), contains('ABC+123'));
    });
  });

  group('supjav 熱門 sort tabs are not works (Chen 2026-12-21)', () {
    test('Day/Week/Month cards are dropped in every link shape', () {
      for (final title in ['Day', 'Week', 'Month']) {
        for (final url in [
          'https://supjav.com/zh/popular',
          'https://supjav.com/zh/popular/${title.toLowerCase()}',
          'https://supjav.com/zh/popular?period=${title.toLowerCase()}',
          'https://supjav.com/zh/popular/page/2',
        ]) {
          expect(
            isVerificationCatalogCard(title, url),
            isFalse,
            reason: '$title $url',
          );
        }
      }
      // A listing link wearing a work-like title is still not a card.
      expect(
        isVerificationCatalogCard(
          'Some Long Title',
          'https://supjav.com/zh/popular/week',
        ),
        isFalse,
      );
      // Real works in both detail shapes survive.
      expect(
        isVerificationCatalogCard(
          'ABC-123 Some Title',
          'https://supjav.com/zh/video/abc-123',
        ),
        isTrue,
      );
      expect(
        isVerificationCatalogCard(
          'ABC-123 Some Title',
          'https://supjav.com/zh/479962.html',
        ),
        isTrue,
      );
    });

    test('old cached sort-option rows normalize away', () {
      expect(isSortOptionJunkDrama('supjav', 'Week', 'popular/week'), isTrue);
      expect(isSortOptionJunkDrama('supjav', 'Month', 'popular'), isTrue);
      expect(isSortOptionJunkDrama('supjav', 'Day', ''), isTrue);
      expect(
        isSortOptionJunkDrama('supjav', 'ABC-123 Title', 'video/abc-123'),
        isFalse,
      );
      expect(
        isSortOptionJunkDrama('supjav', 'ABC-123 Title', '/zh/video/abc-123'),
        isFalse,
      );
      expect(
        isSortOptionJunkDrama('supjav', 'ABC-123 Title', '479962.html'),
        isFalse,
      );
      // Other sources are untouched by the supjav rule.
      expect(isSortOptionJunkDrama('jable', 'Week', 'popular/week'), isFalse);
    });
  });

  group('supjav SERVER then play-icon flow (Chen 2026-12-21)', () {
    test('play click waits for landing and retries boundedly', () {
      // Before landing: never click the page being left.
      expect(
        verificationEmbedPlayClickDue(
          landed: false,
          challengeRevealed: false,
          attempts: 0,
          ticksSinceLanded: 100,
          lastAttemptTick: -1,
        ),
        isFalse,
      );
      // Landed but player icon not rendered yet.
      expect(
        verificationEmbedPlayClickDue(
          landed: true,
          challengeRevealed: false,
          attempts: 0,
          ticksSinceLanded: 2,
          lastAttemptTick: -1,
        ),
        isFalse,
      );
      expect(
        verificationEmbedPlayClickDue(
          landed: true,
          challengeRevealed: false,
          attempts: 0,
          ticksSinceLanded: 4,
          lastAttemptTick: -1,
        ),
        isTrue,
      );
      // Spacing between retries, then the bounded cap.
      expect(
        verificationEmbedPlayClickDue(
          landed: true,
          challengeRevealed: false,
          attempts: 1,
          ticksSinceLanded: 8,
          lastAttemptTick: 4,
        ),
        isFalse,
      );
      expect(
        verificationEmbedPlayClickDue(
          landed: true,
          challengeRevealed: false,
          attempts: 1,
          ticksSinceLanded: 12,
          lastAttemptTick: 4,
        ),
        isTrue,
      );
      expect(
        verificationEmbedPlayClickDue(
          landed: true,
          challengeRevealed: false,
          attempts: verificationEmbedPlayClickMaxAttempts,
          ticksSinceLanded: 1000,
          lastAttemptTick: 4,
        ),
        isFalse,
      );
      // A revealed challenge is the user's to complete personally.
      expect(
        verificationEmbedPlayClickDue(
          landed: true,
          challengeRevealed: true,
          attempts: 0,
          ticksSinceLanded: 100,
          lastAttemptTick: -1,
        ),
        isFalse,
      );
    });

    test('play click script targets the icon, never a blind center', () {
      expect(verificationEmbedPlayClickScript, contains('big-play'));
      expect(verificationEmbedPlayClickScript, contains('jw-icon-display'));
      expect(verificationEmbedPlayClickScript, contains('video.play'));
      expect(verificationEmbedPlayClickScript, contains("'playing'"));
      // Center click is gated on the video/player container.
      expect(
        verificationEmbedPlayClickScript,
        contains("center.tagName === 'VIDEO'"),
      );
    });

    test('detail play click only touches this play\'s collected lines', () {
      final script = verificationDetailEmbedPlayClickScript([
        'https://embed.example/e/1',
      ]);
      expect(script, contains('wanted.has(frame.src)'));
      expect(script, contains('contentDocument'));
    });

    test('post-click server lines resolve before ambient frames', () {
      expect(
        verificationOrderServerLines(
          ['ambient', 'evs-line', 'vas-line'],
          {'ambient'},
        ),
        ['evs-line', 'vas-line', 'ambient'],
      );
      expect(verificationOrderServerLines(['a', 'b'], const {}), ['a', 'b']);
    });
  });

  group('sequential supjav/Jable/supjav identity isolation', () {
    test('generations only move forward across sources', () {
      final first = verificationNextResolveGeneration();
      final second = verificationNextResolveGeneration();
      final third = verificationNextResolveGeneration();
      expect(second, first + 1);
      expect(third, second + 1);
      expect(verificationCurrentResolveGeneration, third);
    });

    test('a late capture never joins the next play', () {
      // Play 1 supjav (gen 11), play 2 Jable (gen 12), play 3
      // supjav (gen 13): play 1's late stream report arriving
      // during play 3 is stale-gen, and a Jable CDN stream inside
      // the supjav play is foreign-cdn even with a fresh rid.
      String? reject({
        required int messageGeneration,
        required int resolveGeneration,
        String streamUrl = 'https://cdn.example/title-a.m3u8',
        String sourceId = 'supjav',
        String pageHost = 'supjav.com',
        String pagePath = '/zh/video/title-c',
        String detailUrl = 'https://supjav.com/zh/video/title-c',
        String embedHost = 'embed.example',
      }) => verificationGuardRejection(
        kind: 'stream',
        origin: 'fetch',
        sourceId: sourceId,
        pageHost: pageHost,
        pagePath: pagePath,
        stage: 'navigate',
        detailUrl: detailUrl,
        embedHost: embedHost,
        messageGeneration: messageGeneration,
        resolveGeneration: resolveGeneration,
        streamUrl: streamUrl,
        capturedAtMs: 5000,
        playStartedAtMs: 1000,
        detailNavCompletedAtMs: 2000,
        requestStartedAtMs: 4000,
        serverAjax: true,
        serverClickedAtMs: 3000,
      );
      expect(reject(messageGeneration: 11, resolveGeneration: 13), 'stale-gen');
      expect(reject(messageGeneration: 12, resolveGeneration: 13), 'stale-gen');
      expect(reject(messageGeneration: 0, resolveGeneration: 13), 'stale-gen');
      expect(
        reject(
          messageGeneration: 13,
          resolveGeneration: 13,
          streamUrl: 'https://edge-hls.growcdnssedge.com/hls/title-b.m3u8',
        ),
        'foreign-cdn',
      );
      // This play's own embed-host capture is accepted.
      expect(
        reject(
          messageGeneration: 13,
          resolveGeneration: 13,
          pageHost: 'embed.example',
          pagePath: '/e/title-c',
          streamUrl: 'https://cdn.example/title-c.m3u8',
        ),
        isNull,
      );
      // A different supjav poster resolves its own slug: play 3's
      // detail page does not accept play 1's page report.
      expect(
        reject(
          messageGeneration: 13,
          resolveGeneration: 13,
          pagePath: '/zh/video/title-a',
          embedHost: '',
        ),
        'wrong-slug',
      );
    });
  });
}
