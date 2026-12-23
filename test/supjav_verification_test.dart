import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/app_build.dart';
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

    test('supjav embed fetch 429/403 failure classification', () {
      String disposition({
        String sourceId = 'supjav',
        int status = 200,
        bool challenge = false,
        bool hasStreams = false,
      }) => verificationEmbedFetchDisposition(
        sourceId: sourceId,
        status: status,
        challenge: challenge,
        hasStreams: hasStreams,
      );
      // 429 fails the SERVER line at once (next server), never
      // navigates into the same limit.
      expect(disposition(status: 429), 'rate-limited');
      // 401/403 retries same-origin before any navigation.
      expect(disposition(status: 403), 'same-origin');
      expect(disposition(status: 401), 'same-origin');
      // A challenge body stays on the navigate/reveal path so
      // the user can complete it personally.
      expect(disposition(status: 403, challenge: true), 'parse');
      expect(disposition(status: 429, challenge: true), 'parse');
      // An answer already carrying a stream parses as before.
      expect(disposition(status: 403, hasStreams: true), 'parse');
      expect(disposition(status: 200), 'parse');
      expect(disposition(status: 404), 'parse');
      expect(disposition(status: 0), 'parse');
      // Other sources keep their exact flow; Jable untouched.
      expect(disposition(sourceId: 'jable', status: 429), 'parse');
      expect(disposition(sourceId: 'javrate', status: 403), 'parse');
    });

    test('supjav SERVER lines resolve in clicked order, ambient last', () {
      // Chen 2026-12-22 #2979: stuck at 正在解析播放串流. Lines
      // carried no SERVER attribution, so a dead ambient line
      // could burn its budget ahead of the selected EVS line.
      final ordered = verificationOrderSupjavLines(
        ['ambient', 'vas-line', 'evs-line', 'evs-line-2', 'unknown'],
        {
          'ambient': '',
          'vas-line': 'VAS',
          'evs-line': 'EVS',
          'evs-line-2': 'EVS',
          'unknown': 'XYZ',
        },
        ['EVS', 'VAS', 'ST', 'VOE', 'LUC'],
      );
      expect(ordered, [
        'evs-line',
        'evs-line-2',
        'vas-line',
        'unknown',
        'ambient',
      ]);
      // No clicks recorded: reference EVS/FST/VAS/LUC/VOE/TV/ST
      // priority (ST get_video last).
      expect(
        verificationOrderSupjavLines(
          ['luc', 'evs', 'st'],
          {'luc': 'LUC', 'evs': 'EVS', 'st': 'ST'},
          const [],
        ),
        ['evs', 'luc', 'st'],
      );
      // Duplicates collapse, first occurrence wins.
      expect(
        verificationOrderSupjavLines(['a', 'a', 'b'], {'a': 'EVS'}, ['EVS']),
        ['a', 'b'],
      );
    });

    test('supjav line budget bounds every stage, then next SERVER', () {
      // Stage caps inside one shared line budget.
      expect(
        verificationSupjavStageBudgetMs(stage: 'navigate', elapsedMs: 0),
        15000,
      );
      expect(
        verificationSupjavStageBudgetMs(stage: 'fetch', elapsedMs: 12000),
        5000,
      );
      expect(
        verificationSupjavStageBudgetMs(stage: 'same-origin', elapsedMs: 15000),
        5000,
      );
      // Budget exhausted: zero, the line fails and the next
      // SERVER gets its turn instead of another stage starting.
      expect(
        verificationSupjavStageBudgetMs(stage: 'fetch', elapsedMs: 20000),
        0,
      );
      expect(
        verificationSupjavStageBudgetMs(stage: 'navigate', elapsedMs: 99999),
        0,
      );
    });

    test('supjav allowed lines navigate first, others unchanged', () {
      expect(
        verificationSupjavNavigateFirst(sourceId: 'supjav', allowedLine: true),
        isTrue,
      );
      // Unknown-host lines stay fetch-parse-as-text only.
      expect(
        verificationSupjavNavigateFirst(sourceId: 'supjav', allowedLine: false),
        isFalse,
      );
      // Jable and every other source keep their exact flow.
      expect(
        verificationSupjavNavigateFirst(sourceId: 'jable', allowedLine: true),
        isFalse,
      );
      expect(
        verificationSupjavNavigateFirst(sourceId: 'getav', allowedLine: true),
        isFalse,
      );
    });

    test('ambient lines cannot fill the cap ahead of a SERVER line', () {
      final lines = [for (var i = 0; i < 9; i++) 'line$i'];
      final servers = {for (var i = 0; i < 9; i++) 'line$i': ''};
      // Full of ambient lines: the clicked EVS line evicts the
      // last ambient one instead of being rejected.
      expect(
        verificationSupjavLineEvictionIndex(
          lines: lines,
          lineServers: servers,
          server: 'EVS',
        ),
        8,
      );
      // Another ambient line is rejected at the cap.
      expect(
        verificationSupjavLineEvictionIndex(
          lines: lines,
          lineServers: servers,
          server: '',
        ),
        -2,
      );
      // All lines server-attributed: nothing is evicted.
      expect(
        verificationSupjavLineEvictionIndex(
          lines: lines,
          lineServers: {for (var i = 0; i < 9; i++) 'line$i': 'EVS'},
          server: 'VAS',
        ),
        -2,
      );
      // Below the cap admits without eviction.
      expect(
        verificationSupjavLineEvictionIndex(
          lines: ['a'],
          lineServers: const {},
          server: 'EVS',
        ),
        -1,
      );
    });

    test('supjav failure classes name why each SERVER died', () {
      expect(verificationSupjavFailureClass('timeout'), 'line-timeout');
      expect(verificationSupjavFailureClass('line-timeout'), 'line-timeout');
      expect(verificationSupjavFailureClass('rate-limited'), 'rate-limited');
      expect(verificationSupjavFailureClass('forbidden'), 'forbidden');
      expect(verificationSupjavFailureClass('hijack'), 'blocked-redirect');
      expect(verificationSupjavFailureClass('redirect'), 'blocked-redirect');
      expect(
        verificationSupjavFailureClass('challenge'),
        'challenge-unfinished',
      );
      expect(verificationSupjavFailureClass('nested'), 'nested-line');
      expect(verificationSupjavFailureClass('played'), 'played');
    });

    test('supjav fetch-parse aborts at its stage deadline', () {
      final bounded = verificationFetchParseScript(
        'https://embed.example/embed/x',
        timeoutMs: 6000,
      );
      expect(bounded, contains('AbortController'));
      expect(bounded, contains('6000'));
      expect(bounded, contains('AbortError'));
      // Default script (Jable/other sources) has no abort wiring.
      final plain = verificationFetchParseScript(
        'https://embed.example/embed/x',
      );
      expect(plain, isNot(contains('AbortController')));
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

  // Chen 2026-12-21 #2970: supjav 播放解析失敗「播放線路不在
  // 允許清單（攔截 6 條）」again. Every SERVER line was a frame
  // on the detail page, but its path was not player-shaped and
  // its class generic, no AJAX text named it and the buttons
  // carried no data-* address, so no authorization path ever
  // covered the host the page itself was using. The detail
  // page's own player frame is now the evidence (detail-frame),
  // with same-zone redirect and nested-layer authorization for
  // hosts only named after a line was parsed.
  group('detail-frame embed authorization (Chen 2026-12-21)', () {
    final config = humanVerificationConfigs['supjav']!;
    const detail = 'https://supjav.com/zh/479962.html';

    VerificationEmbedAuthorization bound() =>
        VerificationEmbedAuthorization()
          ..reset(generation: 7, detailUrl: detail);

    VerificationDetailFrame frame(
      String url, {
      int width = 960,
      int height = 540,
      bool embedLike = false,
      bool playerContainer = false,
      bool adContainer = false,
    }) => VerificationDetailFrame(
      url: url,
      width: width,
      height: height,
      embedLike: embedLike,
      playerContainer: playerContainer,
      adContainer: adContainer,
    );

    test('generic-class non-player-path player frame authorizes', () {
      // The #2970 shape: rotated host, /v/<id> path, generic
      // class (not embed-like), but a player-sized box inside
      // the player container, appearing after the SERVER click.
      const line = 'https://zone-a.example/v/abc123';
      expect(verificationIsEmbedLine(config, line), isFalse);
      final candidates = verificationDetailFrameCandidates(
        config,
        [frame(line, playerContainer: true)],
        preClickFrames: const {'https://ambient.example/banner'},
        serverClicked: true,
      );
      expect(candidates, [line]);
      final auth = bound();
      expect(
        auth.authorizeUrls(
          config,
          candidates,
          via: 'detail-frame',
          generation: 7,
          detailUrl: detail,
          requestHost: 'supjav.com',
        ),
        ['zone-a.example'],
      );
      expect(auth.viaOf('zone-a.example'), 'detail-frame');
      // Full line now: navigation (play-icon click) allowed,
      // not just fetch-parse as text.
      expect(
        verificationIsEmbedLine(config, line, authorizedEmbedHosts: auth.hosts),
        isTrue,
      );
      expect(
        verificationNavigationAllowed(
          config,
          line,
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
    });

    test('pre-click default player counts, ad slots never do', () {
      const player = 'https://zone-a.example/v/abc123';
      final candidates = verificationDetailFrameCandidates(
        config,
        [
          // Selected server's default player, already present
          // before any click, player-sized.
          frame(player),
          // Banner and rectangle ad slots.
          frame(
            'https://ads.example/banner/1',
            width: 728,
            height: 90,
            adContainer: true,
          ),
          frame('https://ads.example/rect/1', width: 300, height: 250),
          // Hidden popunder, even inside a player container.
          frame(
            'https://pop.example/x',
            width: 1,
            height: 1,
            playerContainer: true,
          ),
          // Known ad host wearing a player box.
          frame('https://go.mayzaent.com/v/1', playerContainer: true),
          // Source/challenge frames are not embed lines.
          frame('https://supjav.com/zh/479962.html', playerContainer: true),
          frame(
            'https://challenges.cloudflare.com/cdn-cgi/challenge',
            playerContainer: true,
          ),
        ],
        preClickFrames: const {},
        serverClicked: false,
      );
      expect(candidates, [player]);
    });

    test('post-click changed frame counts without player shape', () {
      // Small-ish box, no container hint, non-player path: the
      // only evidence is that this frame appeared after the
      // SERVER click and was not on the page before it.
      const line = 'https://zone-b.example/watch/xyz';
      final candidates = verificationDetailFrameCandidates(
        config,
        [frame(line, width: 320, height: 120)],
        preClickFrames: const {'https://ambient.example/v/old'},
        serverClicked: true,
      );
      expect(candidates, [line]);
      // The same frame already present before the click, with
      // no player evidence, does not authorize.
      expect(
        verificationDetailFrameCandidates(
          config,
          [frame(line, width: 320, height: 120)],
          preClickFrames: const {line},
          serverClicked: true,
        ),
        isEmpty,
      );
      // http frame addresses upgrade to https lines.
      expect(
        verificationDetailFrameCandidates(
          config,
          [frame('http://zone-b.example/watch/xyz', playerContainer: true)],
          preClickFrames: const {},
          serverClicked: false,
        ),
        [line],
      );
    });

    test('frame rows parse extraction evidence, drop malformed', () {
      final frames = verificationDetailFrames([
        {
          'url': 'https://zone-a.example/v/1',
          'width': 960,
          'height': 540,
          'embedLike': false,
          'playerContainer': true,
          'adContainer': false,
        },
        {'url': 'about:blank'},
        'junk',
      ]);
      expect(frames.single.playerSized, isTrue);
      expect(frames.single.playerContainer, isTrue);
    });

    test('same-zone redirect authorizes, off-zone is a hijack', () {
      final auth = bound();
      auth.authorizeUrls(
        config,
        ['https://www.zone-a.example/v/abc123'],
        via: 'detail-frame',
        generation: 7,
        detailUrl: detail,
      );
      // Sibling subdomain redirect: same line moving.
      expect(
        verificationSameEmbedZone('play.zone-a.example', 'www.zone-a.example'),
        isTrue,
      );
      expect(
        auth.authorizeUrls(
          config,
          ['https://play.zone-a.example/v/abc123'],
          via: 'embed-redirect',
          generation: 7,
          detailUrl: detail,
          parentHost: 'www.zone-a.example',
        ),
        ['play.zone-a.example'],
      );
      // Unrelated domain: never authorized this way; the line
      // fails and the next server is tried.
      expect(
        verificationSameEmbedZone('elsewhere.example', 'www.zone-a.example'),
        isFalse,
      );
      expect(
        auth.authorizeUrls(
          config,
          ['https://elsewhere.example/v/abc123'],
          via: 'embed-redirect',
          generation: 7,
          detailUrl: detail,
          parentHost: 'www.zone-a.example',
        ),
        isEmpty,
      );
      // Ad host inside the same zone shape stays blocked, and a
      // parent that was never authorized vouches for nothing.
      expect(
        auth.authorizeUrls(
          config,
          ['https://go.mayzaent.com/v/1'],
          via: 'embed-redirect',
          generation: 7,
          detailUrl: detail,
          parentHost: 'www.zone-a.example',
        ),
        isEmpty,
      );
      final unbound = bound();
      expect(
        unbound.authorizeUrls(
          config,
          ['https://play.zone-a.example/v/abc123'],
          via: 'embed-redirect',
          generation: 7,
          detailUrl: detail,
          parentHost: 'www.zone-a.example',
        ),
        isEmpty,
      );
    });

    test('provider redirect chain authorizes cross-zone hop', () {
      // Chen #2985: the supremejav line address 302s cross-zone
      // to the provider; same-zone-only prevented that hop and
      // every SERVER line timed out on the redirector page.
      bool decide({
        String sourceId = 'supjav',
        String stage = 'navigate',
        bool parent = true,
        String host = 'voe.example',
        int hops = 0,
        int elapsed = 800,
        bool landed = false,
        bool viaFetch = false,
      }) => verificationSupjavProviderRedirect(
        sourceId: sourceId,
        stage: stage,
        parentKnownOrAuthorized: parent,
        candidateHost: host,
        hopsUsed: hops,
        elapsedSinceLineLoadMs: elapsed,
        landed: landed,
        viaFetch: viaFetch,
      );
      expect(decide(), isTrue);
      // VOE's second JS hop from the authorized provider page.
      expect(decide(hops: 1, landed: true, elapsed: 3000), isTrue);
      // A landed page's first off-zone navigation is an ad
      // script, not the line's redirect chain.
      expect(decide(landed: true), isFalse);
      // Bounded hops and load window.
      expect(decide(hops: 2, landed: true), isFalse);
      expect(decide(elapsed: 20000), isFalse);
      expect(decide(elapsed: -1), isFalse);
      // Parent must be the known/authorized line host; ad hosts
      // and other sources never qualify.
      expect(decide(parent: false), isFalse);
      expect(decide(host: 'go.mayzaent.com'), isFalse);
      expect(decide(sourceId: 'jable'), isFalse);
      expect(decide(stage: 'detail'), isFalse);
      // Fetch finalUrl is the same HTTP chain read as text; its
      // provenance survives the navigate stage before it.
      expect(decide(viaFetch: true, elapsed: 60000, landed: true), isTrue);
      expect(decide(viaFetch: true, hops: 2), isFalse);

      // Authorization binding: slug+generation+parent, cross-zone
      // only through server-redirect.
      final auth = bound();
      expect(
        auth.authorizeUrls(
          config,
          ['https://voe.example/e/abc123'],
          via: 'server-redirect',
          generation: 7,
          detailUrl: detail,
          parentHost: 'lk1.supremejav.com',
        ),
        ['voe.example'],
      );
      expect(auth.isAuthorized('voe.example', generation: 7), isTrue);
      expect(auth.isAuthorized('voe.example', generation: 8), isFalse);
      final wrongSlug = bound();
      expect(
        wrongSlug.authorizeUrls(
          config,
          ['https://voe.example/e/abc123'],
          via: 'server-redirect',
          generation: 7,
          detailUrl: 'https://supjav.com/zh/video/other-999',
          parentHost: 'lk1.supremejav.com',
        ),
        isEmpty,
      );
      final unboundParent = bound();
      expect(
        unboundParent.authorizeUrls(
          config,
          ['https://voe.example/e/abc123'],
          via: 'server-redirect',
          generation: 7,
          detailUrl: detail,
          parentHost: 'random.example',
        ),
        isEmpty,
      );
    });

    test('data-link constructs the bound SERVER line', () {
      expect(
        verificationSupjavServerLineUrl('EVS', 'a1b2c3d4e5f6'),
        'https://lk1.supremejav.com/supjav.php?l=a1b2c3d4e5f6',
      );
      expect(
        verificationSupjavServerLineUrl('FST', 'a1b2c3d4e5f6'),
        isNotEmpty,
      );
      // Unknown server, URL-shaped or short token: nothing.
      expect(verificationSupjavServerLineUrl('XYZ', 'a1b2c3d4e5f6'), '');
      expect(
        verificationSupjavServerLineUrl('EVS', 'https://evil.example/x'),
        '',
      );
      expect(verificationSupjavServerLineUrl('EVS', 'short'), '');
      // Buttons carry data-link through extraction rows.
      final buttons = verificationServerButtons([
        {
          'text': 'FST',
          'index': 0,
          'inServer': true,
          'selected': false,
          'attrs': {'data-link': 'a1b2c3d4e5f6', 'class': 'btn-server'},
        },
        {
          'text': 'TV',
          'index': 1,
          'inServer': true,
          'selected': false,
          'attrs': {'data-link': 'f6e5d4c3b2a1'},
        },
      ]);
      expect(buttons.map((b) => b.name), ['FST', 'TV']);
      expect(buttons.first.dataLink, 'a1b2c3d4e5f6');
      // Reference priority EVS,FST,VAS,LUC,VOE,TV,ST for lines
      // with no click order yet; ST (get_video) last.
      final ordered = verificationOrderSupjavLines(
        ['st', 'voe', 'fst', 'evs', 'tv', 'luc', 'vas'],
        {
          'st': 'ST',
          'voe': 'VOE',
          'fst': 'FST',
          'evs': 'EVS',
          'tv': 'TV',
          'luc': 'LUC',
          'vas': 'VAS',
        },
        const [],
      );
      expect(ordered, ['evs', 'fst', 'vas', 'luc', 'voe', 'tv', 'st']);
    });

    test('guard keeps provider scripts and play click for supjav', () {
      final script = verificationGuardScript(config);
      expect(script, contains('script-kept'));
      expect(script, contains('click-play-pass'));
      // Jable guard: supjav branches are flag-gated off.
      final jable = verificationGuardScript(humanVerificationConfigs['jable']!);
      expect(jable, contains('const dtvDetailFrames = false;'));
    });

    test('nested layer authorizes only from an authorized parent', () {
      final auth = bound();
      // Parent not authorized yet: nested naming means nothing.
      expect(
        auth.authorizeUrls(
          config,
          ['https://inner.example/v/abc123'],
          via: 'embed-nested',
          generation: 7,
          detailUrl: detail,
          parentHost: 'zone-a.example',
        ),
        isEmpty,
      );
      auth.authorizeUrls(
        config,
        ['https://zone-a.example/v/abc123'],
        via: 'detail-frame',
        generation: 7,
        detailUrl: detail,
      );
      // Authorization registered after the parent line was
      // parsed still covers its nested player layer.
      expect(
        auth.authorizeUrls(
          config,
          ['https://inner.example/v/abc123'],
          via: 'embed-nested',
          generation: 7,
          detailUrl: detail,
          parentHost: 'zone-a.example',
        ),
        ['inner.example'],
      );
      expect(
        verificationNavigationAllowed(
          config,
          'https://inner.example/v/abc123',
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
    });

    test('every SERVER line authorizes for multi-server fallback', () {
      // Five servers, five rotated hosts, all generic frames:
      // all become lines, best evidence first, so a hijacked
      // first line still leaves the rest to try.
      final servers = [
        for (var i = 0; i < 5; i++)
          frame('https://zone-$i.example/v/abc123', playerContainer: i == 0),
      ];
      final candidates = verificationDetailFrameCandidates(
        config,
        servers,
        preClickFrames: const {},
        serverClicked: true,
      );
      expect(candidates.length, 5);
      expect(candidates.first, 'https://zone-0.example/v/abc123');
      final auth = bound();
      final newly = auth.authorizeUrls(
        config,
        candidates,
        via: 'detail-frame',
        generation: 7,
        detailUrl: detail,
      );
      expect(newly.length, 5);
      final lines = verificationEmbedLines(
        config,
        candidates,
        const [],
        detailUrl: detail,
        authorizedEmbedHosts: auth.hosts,
      );
      expect(lines.length, 5);
    });

    test('stream inside detail player iframe is accepted', () {
      // SERVER click -> player iframe -> play icon: the stream
      // report comes from the authorized embed host while the
      // resolve stage is still detail and no line is being
      // navigated yet. It must not die as wrong-slug.
      expect(
        verificationGuardAccepts(
          kind: 'stream',
          origin: 'fetch',
          sourceId: 'supjav',
          pageHost: 'zone-a.example',
          pagePath: '/v/abc123',
          stage: 'detail',
          detailUrl: detail,
          embedHost: '',
          messageGeneration: 7,
          resolveGeneration: 7,
          streamUrl: 'https://cdn.example/479962.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
          embedHosts: {'zone-a.example'},
        ),
        isTrue,
      );
      // An unauthorized unknown host reporting a stream during
      // detail collection is still rejected.
      expect(
        verificationGuardRejection(
          kind: 'stream',
          origin: 'fetch',
          sourceId: 'supjav',
          pageHost: 'unknown.example',
          pagePath: '/v/abc123',
          stage: 'detail',
          detailUrl: detail,
          embedHost: '',
          messageGeneration: 7,
          resolveGeneration: 7,
          streamUrl: 'https://cdn.example/479962.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
          embedHosts: {'zone-a.example'},
        ),
        'wrong-slug',
      );
    });

    test('authorization never carries across titles or sources', () {
      final auth = bound();
      auth.authorizeUrls(
        config,
        ['https://zone-a.example/v/abc123'],
        via: 'detail-frame',
        generation: 7,
        detailUrl: detail,
      );
      // supjav title A -> Jable -> supjav title B: each play
      // resets, so title A's embed zone authorizes nothing for
      // the next poster.
      auth.reset(generation: 8, detailUrl: 'https://jable.tv/videos/x/');
      expect(auth.hosts, isEmpty);
      auth.reset(generation: 9, detailUrl: 'https://supjav.com/zh/111.html');
      expect(auth.isAuthorized('zone-a.example'), isFalse);
      expect(
        verificationNavigationAllowed(
          config,
          'https://zone-a.example/v/abc123',
          authorizedEmbedHosts: auth.hosts,
        ),
        isFalse,
      );
      // Wrong slug / wrong generation detail-frame attempts
      // authorize nothing.
      expect(
        auth.authorizeUrls(
          config,
          ['https://zone-a.example/v/abc123'],
          via: 'detail-frame',
          generation: 9,
          detailUrl: detail,
        ),
        isEmpty,
      );
      expect(
        auth.authorizeUrls(
          config,
          ['https://zone-a.example/v/abc123'],
          via: 'detail-frame',
          generation: 7,
          detailUrl: 'https://supjav.com/zh/111.html',
        ),
        isEmpty,
      );
    });

    test('guard widening is supjav-only, Jable guard unchanged', () {
      final supjavGuard = verificationGuardScript(config);
      expect(supjavGuard, contains('const dtvDetailFrames = true;'));
      expect(supjavGuard, contains('zoneOf(a) === zoneOf(h)'));
      final jableGuard = verificationGuardScript(
        humanVerificationConfigs['jable']!,
      );
      expect(jableGuard, contains('const dtvDetailFrames = false;'));
      // Jable has no authorized embed hosts, so its navigation
      // allowlist is exactly its own host plus the challenge.
      expect(
        verificationNavigationAllowed(
          humanVerificationConfigs['jable']!,
          'https://zone-a.example/v/abc123',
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

    test('熱門 Day/Week/Month are sort options, never chips', () {
      // Chen 2026-12-21: the 熱門 windows are 排序與篩選
      // options. Both tab shapes (/zh/popular/day and
      // ?period=week) must stay out of the chip row and land
      // in the panel instead.
      final rows = [
        {'name': '熱門', 'url': 'https://supjav.com/zh/popular'},
        {'name': 'Day', 'url': 'https://supjav.com/zh/popular/day'},
        {'name': 'Week', 'url': 'https://supjav.com/zh/popular?period=week'},
        {'name': 'Month', 'url': 'https://supjav.com/zh/popular/month'},
        {'name': '有碼', 'url': 'https://supjav.com/zh/category/censored-jav'},
        {'name': '無碼', 'url': 'https://supjav.com/zh/category/uncensored-jav'},
      ];
      expect(
        verificationSiteCategories(config, rows).map((c) => c.name).toList(),
        ['熱門', '有碼', '無碼'],
      );
      final groups = verificationSupjavFilterGroups(
        config,
        rows,
        selectedCategoryUrl: 'https://supjav.com/zh/popular',
      );
      expect(groups.single.$1, '排序');
      expect(groups.single.$2.map((c) => c.name).toList(), [
        '全部',
        'Day',
        'Week',
        'Month',
      ]);
      // No window tabs harvested: no panel is invented.
      expect(verificationSupjavFilterGroups(config, const []), isEmpty);
      // Chinese window labels land in the panel too (audit B
      // 2026-12-22: 今日/本週/本月 tabs).
      final zhGroups = verificationSupjavFilterGroups(config, [
        {'name': '今日', 'url': 'https://supjav.com/zh/popular/day'},
        {'name': '本週', 'url': 'https://supjav.com/zh/popular/week'},
        {'name': '本月', 'url': 'https://supjav.com/zh/popular/month'},
      ]);
      expect(zhGroups.single.$2.map((c) => c.name).toList(), [
        '今日',
        '本週',
        '本月',
      ]);
    });

    test('partial menu harvest supplements the seed, no duplicate chip', () {
      final merged = verificationSupjavCategories(const [
        HumanVerificationCategory('最新更新', 'https://supjav.com/zh/'),
        HumanVerificationCategory('熱門', 'https://supjav.com/zh/popular/'),
        HumanVerificationCategory(
          '有碼',
          'https://supjav.com/zh/category/censored-jav/',
        ),
      ], config.categories);
      expect(merged.map((c) => c.name).toList(), [
        '最新更新',
        '熱門',
        '有碼',
        '無碼',
        '素人',
        '中文字幕',
        '英文字幕',
        '破壞版',
      ]);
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
      // supjav exists only in the ALL_SOURCES edition; in
      // the standard edition its detail page must refuse to
      // open, so the tap-through only runs there.
    }, skip: !allSourcesEnabled);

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

    testWidgets('javrate category switch resets pagination state', (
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
              sourceId: 'javrate',
              debugInitialCards: const [
                VerificationCard(
                  'ABC-123 測試作品',
                  'https://www.javrate.com/video/abc-123',
                  '',
                ),
              ],
            ),
          ),
        ),
      );
      await tester.pump();
      // Six site categories only (Chen 2026-12-20).
      expect(find.text('最新更新'), findsOneWidget);
      expect(find.text('無碼A片'), findsOneWidget);
      expect(find.text('載入更多'), findsNothing);
      // Switching category starts its own listing load with
      // pagination reset: loading feedback shows and no stale
      // 載入更多 from the previous category stays armed.
      await tester.tap(find.text('無碼A片'));
      await tester.pump(const Duration(milliseconds: 100));
      expect(find.textContaining('載入無碼A片'), findsOneWidget);
      expect(find.text('載入更多'), findsNothing);
      // The debug harness has no WebView, so the load times out
      // formally; pagination must stay reset, not resurrect the
      // previous category's next page.
      await tester.pump(const Duration(seconds: 20));
      expect(find.textContaining('載入逾時'), findsOneWidget);
      expect(find.text('載入更多'), findsNothing);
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
        // Chen 2026-12-23 order: 無碼中文/無碼破解 after
        // 無碼a片, 歐美AV last, rest unchanged.
        '5lxtv': [
          '無碼a片',
          '無碼中文',
          '無碼破解',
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
          '歐美AV',
        ],
        'javrate': ['最新更新', '無碼A片', '日本A片', '國產AV', '中文字幕', '無碼破解'],
        'huaduys': ['中文字幕', '無字幕', '國產', '動漫', '歐美'],
        // Chen 2026-12-22: 最新上傳 plus nine groups only;
        // subcategories live in 排序與篩選.
        'xo': ['最新上傳', '按主題', '衣著', '身材', '交合', '玩法', '劇情', '角色', '地點', '雜項'],
        // Chen 2026-12-23: catalog itself walled, so chips are
        // 全部 (landing) plus the six site-nav categories.
        'gimyai': ['全部', '電視劇', '短劇', '電影', '動漫', '綜藝', '漫劇'],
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
      // 中文字幕 label maps to the 字幕 category (Chen 2026-12-21),
      // and categories the harvest missed are supplemented from
      // their distinct seed listings instead of shrinking the
      // chip row (categories=4 on device).
      expect(site.map((c) => c.name).toList(), [
        '有碼',
        '無碼',
        'AI去碼',
        '字幕',
        '4K',
      ]);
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
      // A partial harvest supplements the verified /channels
      // seed listings instead of shrinking Chen's exact
      // 18-category row (slugs verified live 2026-12-21).
      expect(lxSite.map((c) => c.name).toList(), [
        '無碼a片',
        '無碼中文',
        '無碼破解',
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
        '歐美AV',
      ]);
      // Old stored 最新/短劇 selections resolve, never error.
      expect(verificationResolveCategory(lx.categories, '短劇').name, '成人短劇');
      // A selection stored before the 2026-12-23 reorder still
      // resolves by name to the same listing (names/URLs did
      // not change, only chip order).
      expect(
        verificationResolveCategory(lx.categories, '歐美AV').url,
        'https://5lxtv.com/western',
      );
      expect(
        verificationResolveCategory(lx.categories, '無碼中文').url,
        'https://5lxtv.com/uncensored-chinese',
      );
      expect(
        verificationResolveCategory(lx.categories, '無碼破解').url,
        'https://5lxtv.com/decensored',
      );
      expect(
        verificationResolveCategory(lx.categories, '有碼A片').url,
        'https://5lxtv.com/censored',
      );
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
      // javrate's 最新更新 listing is the landing page, which
      // the harvest never surfaces as a category row; a partial
      // harvest supplements exactly that chip from the seed
      // (the other five stay harvest-only evidence).
      final jrNoLatest = verificationSiteCategories(javrate, [
        {'name': '無碼A片', 'url': 'https://www.javrate.com/uncensored'},
        {'name': '日本A片', 'url': 'https://www.javrate.com/japanese'},
        {'name': '國產AV', 'url': 'https://www.javrate.com/chinese'},
        {'name': '中文字幕', 'url': 'https://www.javrate.com/subtitle'},
        {'name': '無碼破解', 'url': 'https://www.javrate.com/decensored'},
      ]);
      expect(jrNoLatest.map((c) => c.name).toList(), [
        '最新更新',
        '無碼A片',
        '日本A片',
        '國產AV',
        '中文字幕',
        '無碼破解',
      ]);
      expect(jrNoLatest.first.url, 'https://www.javrate.com/');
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
      // A partial huaduys harvest supplements the missing
      // category from its verified vodshow seed aggregate
      // instead of shrinking Chen's exact five-chip row.
      final hdPartial = verificationSiteCategories(huaduys, [
        {
          'name': '中文字幕',
          'url': 'https://rb.huaduys.org/vodshow/zhongwenzimu-----------.html',
        },
        {
          'name': '无字幕',
          'url': 'https://rb.huaduys.org/vodshow/wuzimu-----------.html',
        },
        {
          'name': '国产',
          'url': 'https://rb.huaduys.org/vodshow/guochan-----------.html',
        },
        {
          'name': '动漫',
          'url': 'https://rb.huaduys.org/vodshow/dongman-----------.html',
        },
      ]);
      expect(hdPartial.map((c) => c.name).toList(), [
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
      // Legacy-shaped rows carry no filter address, so no panel
      // options are invented from labels alone.
      expect(verificationPpnixFilterOptions(rows), isEmpty);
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

    test('123kubo deleted: no verification entry or cards', () {
      // 123Kubo deleted outright 2026-12-22 (Chen): no 全部站源
      // prompt and no direct verification entry.
      expect(humanVerificationConfigs.containsKey('123kubo'), isFalse);
      expect(sourceNeedsHumanVerification('123kubo'), isFalse);
      expect(sourceCatalogInWebView('123kubo'), isFalse);
      expect(verificationCoreDetailId('123kubo', 'play/abc/1'), '');
      // ppnix/gimyai core detail id shapes are unchanged.
      expect(
        verificationCoreDetailId('ppnix', 'tw/movie/111.html'),
        'movie/111',
      );
      expect(verificationCoreDetailId('ppnix', 'tw/tv/9501.html'), 'tv/9501');
      expect(verificationCoreDetailId('gimyai', 'detail/1.html'), '');
    });

    test('ppnix filter panel parses site rows per context', () {
      // Chen 2026-12-21 screenshots + live filter pages: 電影
      // 類型/國家/年代 and 電視劇 類型/國家/年代 differ, values
      // ride the site address /tw/{movie|tv}/{類型}-{國家}-
      // {年代}-{page}-{sort}.html.
      Map<String, String> row(String name, String url) => {
        'name': name,
        'url': url,
      };
      final rows = [
        row('全部', 'https://www.ppnix.com/tw/movie/----.html'),
        row('劇情', 'https://www.ppnix.com/tw/movie/劇情----.html'),
        row('喜劇', 'https://www.ppnix.com/tw/movie/喜劇----.html'),
        row('動畫', 'https://www.ppnix.com/tw/movie/動畫----.html'),
        row('美國', 'https://www.ppnix.com/tw/movie/-美國---.html'),
        row('中國大陸', 'https://www.ppnix.com/tw/movie/-中國大陸---.html'),
        row('2026', 'https://www.ppnix.com/tw/movie/--2026--.html'),
        row('按人氣排序', 'https://www.ppnix.com/tw/movie/----onclick.html'),
        row('劇情', 'https://www.ppnix.com/tw/tv/劇情----.html'),
        row('犯罪', 'https://www.ppnix.com/tw/tv/犯罪----.html'),
        row('韓國', 'https://www.ppnix.com/tw/tv/-韓國---.html'),
        row('2028', 'https://www.ppnix.com/tw/tv/--2028--.html'),
        // Combined/pagination/work links are never options.
        row('2', 'https://www.ppnix.com/tw/movie/劇情-美國-2024-1-.html'),
        row('範例', 'https://www.ppnix.com/tw/movie/9497.html'),
        row('外站', 'https://evil.example/tw/movie/劇情----.html'),
      ];
      final options = verificationPpnixFilterOptions(rows);
      expect(options.keys.toSet(), {'movie', 'tv'});
      final movie = options['movie']!;
      expect(movie.map((g) => g.$1).toList(), ['類型', '國家', '年代', '排序']);
      expect(movie[0].$2.map((o) => o.label).toList(), ['劇情', '喜劇', '動漫']);
      // Display 動漫， URL value keeps the site's 動畫.
      expect(movie[0].$2.last.value, '動畫');
      expect(movie[1].$2.map((o) => o.value).toList(), ['美國', '中國大陸']);
      expect(movie[2].$2.single.value, '2026');
      expect(movie[3].$2.single.label, '人氣');
      expect(movie[3].$2.single.value, 'onclick');
      final tv = options['tv']!;
      expect(tv[0].$2.map((o) => o.label).toList(), ['劇情', '犯罪']);
      expect(tv[1].$2.single.value, '韓國');
      expect(tv[2].$2.single.value, '2028');

      // Applying a selection loads the combined site listing,
      // context preserved, page segment 0-based.
      expect(
        Uri.decodeFull(
          ppnixFilterUrl(
            'movie',
            const PpnixFilterSelection(
              genre: '劇情',
              country: '美國',
              year: '2024',
            ),
          ),
        ),
        'https://www.ppnix.com/tw/movie/劇情-美國-2024-0-.html',
      );
      expect(
        Uri.decodeFull(
          ppnixFilterUrl('tv', const PpnixFilterSelection(genre: '犯罪')),
        ),
        'https://www.ppnix.com/tw/tv/犯罪---0-.html',
      );
      expect(
        ppnixFilterUrl('movie', const PpnixFilterSelection()),
        'https://www.ppnix.com/tw/movie/---0-.html',
      );
      // Pagination derivation keeps the filter, 0-based page.
      final ppnix = humanVerificationConfigs['ppnix']!;
      expect(
        Uri.decodeFull(
          verificationNextPageUrl(
            ppnix,
            ppnixFilterUrl(
              'movie',
              const PpnixFilterSelection(genre: '劇情', country: '美國'),
            ),
            2,
          ),
        ),
        'https://www.ppnix.com/tw/movie/劇情-美國--1-.html',
      );
      // A later partial harvest never shrinks the panel.
      final merged = mergePpnixFilterOptions(options, {
        'movie': [
          ('類型', const [PpnixFilterOption('動作', '動作')]),
        ],
      });
      expect(merged['movie']!.first.$2.map((o) => o.value).toList(), [
        '劇情',
        '喜劇',
        '動畫',
        '動作',
      ]);
      expect(merged['tv'], isNotNull);
      // Fetch script reads both contexts' filter pages.
      final script = verificationPpnixFiltersFetchScript();
      expect(script, contains('/tw/movie/----.html'));
      expect(script, contains('/tw/tv/----.html'));
      expect(script, contains('__dtvPpnixFiltersResult'));
      // Chips stay 全部/電影/電視劇 on first-page addresses.
      expect(ppnix.categories.map((c) => '${c.name} ${c.url}').toList(), [
        '全部 https://www.ppnix.com/tw/',
        '電影 https://www.ppnix.com/tw/movie/---0-.html',
        '電視劇 https://www.ppnix.com/tw/tv/---0-.html',
      ]);
    });

    test('ppnix badge titles yield to real titles, movie cards survive', () {
      // Chen 2026-12-21 #2972: 電視劇 posters fine but titles
      // 「20268 / 30」 (year fused with episode fraction from the
      // poster anchor, harvested before the heading anchor);
      // 電影 poster badge is a bare year, which merged first and
      // then dropped the whole card, so 電影 showed no works.
      final tv = verificationMergeCards(const [
        VerificationCard(
          '20268 / 30',
          'https://www.ppnix.com/tw/tv/9430.html',
          'https://img.example/tv.jpg',
        ),
        VerificationCard('範例劇集', 'https://www.ppnix.com/tw/tv/9430.html', ''),
      ]).single;
      expect(tv.title, '範例劇集');
      expect(tv.cover, 'https://img.example/tv.jpg');
      final movie = verificationMergeCards(const [
        VerificationCard(
          '2026',
          'https://www.ppnix.com/tw/movie/9497.html',
          'https://img.example/movie.jpg',
        ),
        VerificationCard(
          '範例電影',
          'https://www.ppnix.com/tw/movie/9497.html',
          '',
        ),
      ]).single;
      expect(movie.title, '範例電影');
      expect(movie.cover, 'https://img.example/movie.jpg');
      expect(
        isVerificationCatalogCard(movie.title, movie.url, cover: movie.cover),
        isTrue,
      );
      // Badge/numeric-only titles are never ppnix works, however
      // good the poster; short real titles still pass.
      for (final badge in [
        '20268 / 30',
        '2026 8 / 30',
        '8 / 30',
        '2026',
        '9497',
        '2026更新至8集',
        '',
      ]) {
        expect(
          isVerificationCatalogCard(
            badge,
            'https://www.ppnix.com/tw/tv/9430.html',
            cover: 'https://img.example/tv.jpg',
          ),
          isFalse,
          reason: badge,
        );
        expect(isYearEpisodeBadgeTitle(badge), badge.isNotEmpty, reason: badge);
      }
      expect(
        isVerificationCatalogCard(
          '狂飆',
          'https://www.ppnix.com/tw/tv/9430.html',
        ),
        isTrue,
      );
      expect(verificationCleanCardTitle('20268 / 30 範例劇集'), '範例劇集');
      // Old cached badge titles normalize away; real titles and
      // other sources are untouched.
      expect(normalizedDramaTitle('ppnix', '20268 / 30'), '');
      expect(normalizedDramaTitle('ppnix', '2026'), '');
      expect(normalizedDramaTitle('ppnix', '範例電影'), '範例電影');
      expect(normalizedDramaTitle('hongguo', '2026'), '2026');
      final cached = Drama.fromJson(const {
        'id': 'ppnix:tw/tv/9430.html',
        'source': 'ppnix',
        'sourceId': 'tw/tv/9430.html',
        'title': '20268 / 30',
        'cover': 'https://img.example/tv.jpg',
      });
      expect(cached.title, '');
      final fresh = Drama.fromJson(const {
        'id': 'ppnix:tw/tv/9430.html',
        'source': 'ppnix',
        'sourceId': 'tw/tv/9430.html',
        'title': '範例劇集',
      });
      expect(cached.merge(fresh).title, '範例劇集');
      expect(fresh.merge(cached).title, '範例劇集');
      // Playback detail address rebuilds to the real work page.
      final ppnix = humanVerificationConfigs['ppnix']!;
      expect(
        ppnix.detailUrl('tw/movie/9497.html'),
        'https://www.ppnix.com/tw/movie/9497.html',
      );
    });

    test('ppnix pagination pages inside the filter address', () {
      // Chen 2026-12-21: 作品數量不完整 — the 0-based page field
      // was unrecognized, so the site next link/pager read as
      // another listing and page 2 failed the target check.
      final ppnix = humanVerificationConfigs['ppnix']!;
      const page1 = 'https://www.ppnix.com/tw/movie/---0-.html';
      const page2 = 'https://www.ppnix.com/tw/movie/---1-.html';
      expect(verificationListingPageNumber(page1), 1);
      expect(verificationListingPageNumber(page2), 2);
      expect(
        verificationListingPageNumber(
          'https://www.ppnix.com/tw/tv/%E5%8A%87%E6%83%85---2-.html',
        ),
        3,
      );
      expect(
        verificationListingPageNumber(
          'https://www.ppnix.com/tw/movie/9497.html',
        ),
        isNull,
      );
      expect(verificationSameListing(page1, page2), isTrue);
      expect(
        verificationSameListing(
          page1,
          'https://www.ppnix.com/tw/tv/---1-.html',
        ),
        isFalse,
      );
      expect(
        verificationSameListing(
          'https://www.ppnix.com/tw/movie/----.html',
          page1,
        ),
        isTrue,
      );
      // Site next link and numbered pager now arm pagination.
      expect(
        verificationSanitizedNextUrl(ppnix, page2, 1, currentUrl: page1),
        page2,
      );
      expect(
        verificationSanitizedNextUrl(ppnix, page1, 1, currentUrl: page1),
        '',
      );
      expect(
        verificationNextFromPageLinks(
          ppnix,
          [
            {'label': '1', 'url': page1},
            {'label': '2', 'url': page2},
            {'label': '3', 'url': 'https://www.ppnix.com/tw/movie/---2-.html'},
          ],
          1,
          currentUrl: page1,
        ),
        page2,
      );
      expect(verificationHasMore(ppnix, 12, ''), isTrue);
      expect(verificationHasMore(ppnix, 12, page2), isTrue);
      // Only the site link + derived filter-address shape are
      // tried; no generic junk shapes.
      expect(verificationNextPageCandidates(ppnix, page1, 2, siteNext: page2), [
        page2,
      ]);
      expect(verificationNextPageCandidates(ppnix, page1, 2), [page2]);
      // Page 2 extraction matches its target; stale page 1 and a
      // canonicalized first page behave correctly.
      expect(
        verificationExtractionMatchesTarget(ppnix, {'url': page2}, page2, 2),
        isTrue,
      );
      expect(
        verificationExtractionMatchesTarget(ppnix, {'url': page1}, page2, 2),
        isFalse,
      );
      expect(
        verificationExtractionMatchesTarget(
          ppnix,
          {'url': 'https://www.ppnix.com/tw/movie/----.html'},
          page1,
          1,
        ),
        isTrue,
      );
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
            'https://www.javrate.com/movie/detail/abc-123.html',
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
          'https://www.javrate.com/movie/detail/abc-123.html',
          cover: 'https://img.example/x.jpg',
        ),
        isTrue,
      );
      // Unknown short posterless labels on these hosts are nav;
      // the same label with a poster or a full title survives.
      expect(
        isVerificationCatalogCard(
          '未知分類',
          'https://www.javrate.com/movie/detail/abc-123.html',
        ),
        isFalse,
      );
      expect(
        isVerificationCatalogCard(
          '未知分類',
          'https://www.javrate.com/movie/detail/abc-123.html',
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
      // No selected category: one group per main category that
      // has harvested subcategories, in site order.
      final groups = verificationHuaduysFilterGroups(huaduys, rows);
      expect(groups.map((g) => g.$1).toList(), ['中文字幕子分類', '國產子分類', '動漫子分類']);
      expect(groups.first.$2.map((c) => c.name).toList(), ['中字無碼']);
      expect(groups[1].$2.map((c) => c.name).toList(), ['糖心Vlog']);
      expect(groups[2].$2.map((c) => c.name).toList(), ['AI短劇']);
    });

    test('huaduys filter panel: per-category subs + A-Z letters', () {
      // Chen 2026-12-21 screenshots: 按類型/按字母 panel per main
      // category; 歐美中字 included; options load their own
      // harvested MacCMS listing address verbatim.
      final huaduys = humanVerificationConfigs['huaduys']!;
      String type(int id) =>
          'https://skbf.huaduys.vip/index.php/vod/type/id/$id.html';
      String show(int id, String letter) =>
          'https://skbf.huaduys.vip/index.php/vod/show/id/$id/letter/$letter.html';
      final rows = [
        {'name': '中文字幕', 'url': type(1)},
        {'name': '无字幕', 'url': type(2)},
        {'name': '国产', 'url': type(3)},
        {'name': '动漫', 'url': type(4)},
        {'name': '欧美', 'url': type(5)},
        {'name': '中字无码', 'url': type(6)},
        {'name': '中字有码', 'url': type(7)},
        {'name': '步兵无码', 'url': type(8)},
        {'name': '骑兵有码', 'url': type(9)},
        {'name': '糖心Vlog', 'url': type(10)},
        {'name': '国产传媒', 'url': type(11)},
        {'name': '国产精品', 'url': type(12)},
        {'name': '中字里番', 'url': type(13)},
        {'name': '3D动漫', 'url': type(14)},
        {'name': 'AI短剧', 'url': type(15)},
        {'name': '欧美中字', 'url': type(16)},
        for (final letter in 'ABCDEFGHIJKLMNOPQRSTUVWXYZ'.split(''))
          {'name': letter, 'url': show(1, letter)},
        // A random one-letter nav label is not a letter filter.
        {'name': 'X', 'url': 'https://skbf.huaduys.vip/about'},
      ];
      expect(
        verificationSiteCategories(huaduys, rows).map((c) => c.name).toList(),
        ['中文字幕', '無字幕', '國產', '動漫', '歐美'],
      );
      final zh = verificationHuaduysFilterGroups(
        huaduys,
        rows,
        selectedCategory: '中文字幕',
        selectedCategoryUrl: type(1),
      );
      expect(zh.map((g) => g.$1).toList(), ['按類型', '按字母']);
      expect(zh.first.$2.map((c) => c.name).toList(), ['全部', '中字無碼', '中字有碼']);
      expect(zh.first.$2[1].url, type(6));
      expect(zh[1].$2.length, 27); // 全部 + A-Z
      expect(zh[1].$2[1].name, 'A');
      expect(zh[1].$2[1].url, show(1, 'A'));
      expect(zh[1].$2.last.name, 'Z');
      final eu = verificationHuaduysFilterGroups(
        huaduys,
        rows,
        selectedCategory: '歐美',
        selectedCategoryUrl: type(5),
      );
      expect(eu.first.$2.map((c) => c.name).toList(), ['全部', '歐美中字']);
      final anime = verificationHuaduysFilterGroups(
        huaduys,
        rows,
        selectedCategory: '動漫',
        selectedCategoryUrl: type(4),
      );
      expect(anime.first.$2.map((c) => c.name).toList(), [
        '全部',
        '中字裡番',
        '3D動漫',
        'AI短劇',
      ]);
      // Letter/subcategory labels never become cards.
      expect(isVerificationCatalogCard('歐美中字', type(16)), isFalse);
      expect(isVerificationCatalogCard('A', show(1, 'A')), isFalse);
      // Show-listing pagination derives inside the path.
      expect(
        verificationNextPageUrl(huaduys, show(1, 'A'), 2),
        'https://skbf.huaduys.vip/index.php/vod/show/id/1/letter/A/page/2.html',
      );
    });

    test('huaduys/xo: exact category addresses, A-Z fallback, xo groups', () {
      // Chen 2026-12-22: huaduys categories loaded then
      // vanished — chip addresses gained a trailing slash
      // after .html (…/id/1.html/), which MacCMS does not
      // serve, and next-page derivation stopped matching.
      final huaduys = humanVerificationConfigs['huaduys']!;
      String type(int id) =>
          'https://skbf.huaduys.vip/index.php/vod/type/id/$id.html';
      final site = verificationSiteCategories(huaduys, [
        {'name': '中文字幕', 'url': type(1)},
        {'name': '无字幕', 'url': type(2)},
        {'name': '国产', 'url': type(3)},
        {'name': '动漫', 'url': type(4)},
        {'name': '欧美', 'url': type(5)},
      ]);
      expect(site.map((c) => c.url).toList(), [
        type(1),
        type(2),
        type(3),
        type(4),
        type(5),
      ]);
      expect(site[3].name, '動漫');
      expect(
        verificationNextPageUrl(huaduys, site.first.url, 2),
        'https://skbf.huaduys.vip/index.php/vod/type/id/1/page/2.html',
      );
      // A-Z panel derives from the selected type id when this
      // extraction harvested no letter links.
      final groups = verificationHuaduysFilterGroups(
        huaduys,
        const [],
        selectedCategory: '國產',
        selectedCategoryUrl: type(3),
      );
      expect(groups.map((g) => g.$1).toList(), ['按字母']);
      expect(groups.single.$2.length, 27);
      expect(
        groups.single.$2[1].url,
        'https://skbf.huaduys.vip/index.php/vod/show/id/3/letter/A.html',
      );
      expect(groups.single.$2.last.name, 'Z');
      // Saved huaduys works reopen on the MacCMS detail page.
      expect(
        verificationCardSourceId(
          huaduys,
          'https://www.huaduys.com/index.php/vod/detail/id/42.html',
        ),
        '42',
      );
      expect(
        huaduys.detailUrl('42'),
        'https://rb.huaduys.org/voddetail42.html',
      );
      // xo subcategories group into 排序與篩選 in site order;
      // group headings and detail links never become options.
      final xo = humanVerificationConfigs['xo']!;
      final xoGroups = verificationXoFilterGroups(xo, [
        {
          'name': '中文字幕 1114 部影片',
          'url': 'https://xojav.tv/categories/chinese-subtitle',
          'group': '按主題',
        },
        {
          'name': '絲襪',
          'url': 'https://xojav.tv/categories/stockings',
          'group': '衣著',
        },
        {
          'name': '巨乳',
          'url': 'https://xojav.tv/categories/big-boobs',
          'group': '身材',
        },
        {
          'name': '按主題',
          'url': 'https://xojav.tv/categories/theme',
          'group': '按主題',
        },
        {'name': '作品', 'url': 'https://xojav.tv/video/ABC-123', 'group': '雜項'},
      ]);
      expect(xoGroups.map((g) => g.$1).toList(), ['按主題', '衣著', '身材']);
      expect(xoGroups.first.$2.single.name, '中文字幕');
      // Chen #2993: the 按主題 category chips directly with
      // its listing address; the other eight groups keep
      // their group chip, subcategories stay in the panel,
      // and a picked subcategory maps back to its group chip.
      // Before the harvest the seed row is 最新上傳 plus the
      // nine groups.
      expect(verificationXoCategories().map((c) => c.name).toList(), [
        '最新上傳',
        '按主題',
        '衣著',
        '身材',
        '交合',
        '玩法',
        '劇情',
        '角色',
        '地點',
        '雜項',
      ]);
      final xoChips = verificationXoCategories(xoGroups);
      expect(xoChips.map((c) => c.name).toList(), [
        '最新上傳',
        '中文字幕',
        '衣著',
        '身材',
        '交合',
        '玩法',
        '劇情',
        '角色',
        '地點',
        '雜項',
      ]);
      expect(xoChips[1].url, 'https://xojav.tv/categories/chinese-subtitle');
      expect(
        verificationXoPanelGroups(
          xoGroups,
          themeAsChips: true,
        ).map((g) => g.$1).toList(),
        ['衣著', '身材'],
      );
      expect(verificationResolveCategory(xoChips, '衣著').name, '衣著');
      expect(
        verificationXoGroupForOption(xoGroups, xoGroups[1].$2.single),
        '衣著',
      );
      // A candidate that named page 2 but landed back on the
      // unmarked page 1 is exhausted, not a duplicate hop —
      // however far the re-served pager links (xo stuck).
      expect(
        verificationDuplicatePageContinues(
          newCount: 0,
          actualPage: null,
          targetPage: 2,
          nextUrl: 'https://xojav.tv/categories/x/3',
          nextPage: 3,
          candidateNamedTargetPage: true,
        ),
        isFalse,
      );
      expect(
        verificationDuplicatePageContinues(
          newCount: 0,
          actualPage: 2,
          targetPage: 2,
          nextUrl: 'https://xojav.tv/categories/x/3',
          nextPage: 3,
          candidateNamedTargetPage: true,
        ),
        isTrue,
      );
    });

    test('GetAV AI去碼 survives label/URL shape variants', () {
      // Chen 2026-12-21: AI去碼 chip missing while the other
      // four showed — spaced/simplified/badge labels and nested
      // listing addresses must still map to the five categories.
      final getav = humanVerificationConfigs['getav']!;
      final site = verificationSiteCategories(getav, [
        {'name': '有码', 'url': 'https://getav.net/zh-TW/censored'},
        {'name': '无码', 'url': 'https://getav.net/zh-TW/uncensored'},
        {'name': 'AI 去碼 NEW', 'url': 'https://getav.net/zh-TW/ai/list'},
        {'name': '中文字幕', 'url': 'https://getav.net/zh-TW/subtitle'},
        {'name': '4K', 'url': 'https://getav.net/zh-TW/4k'},
        {'name': '演員', 'url': 'https://getav.net/zh-TW/actors'},
        {'name': '無碼破解', 'url': 'https://getav.net/zh-TW/decensored'},
      ]);
      expect(site.map((c) => c.name).toList(), [
        '有碼',
        '無碼',
        'AI去碼',
        '字幕',
        '4K',
      ]);
      expect(site[2].url, 'https://getav.net/zh-TW/ai/list/');
      // Detail/index addresses stay refused for category labels.
      expect(
        verificationIsCategoryUrl(
          getav,
          'https://getav.net/zh-TW/videos/snos-525',
        ),
        isFalse,
      );
      expect(
        verificationIsCategoryUrl(getav, 'https://getav.net/zh-TW/actors'),
        isFalse,
      );
    });

    test('huaduys category: works parse, copyright junk never cards', () {
      // Chen 2026-12-21: huaduys category showed no works, only a
      // Copyright © footer card. Sibling-subdomain detail links,
      // MacCMS detail shapes (incl. query-style) are works; the
      // footer line is not, however it is addressed.
      final huaduys = humanVerificationConfigs['huaduys']!;
      expect(
        verificationIsSourceUrl(
          huaduys,
          'https://www.huaduys.vip/index.php/vod/detail/id/9.html',
        ),
        isTrue,
      );
      expect(
        verificationIsSourceUrl(huaduys, 'https://huaduys.vip.evil.example/'),
        isFalse,
      );
      expect(
        isVerificationCatalogCard(
          'Copyright © 2023-2026 huaduys',
          'https://skbf.huaduys.vip/index.php/vod/type/id/1.html',
        ),
        isFalse,
      );
      expect(
        isVerificationCatalogCard(
          '某作品完整標題',
          'https://www.huaduys.vip/index.php/vod/detail/id/9.html',
          cover: 'https://img.example/p.jpg',
        ),
        isTrue,
      );
      expect(
        isVerificationCatalogCard(
          '某作品完整標題',
          'https://skbf.huaduys.vip/index.php?m=vod-detail-id-9.html',
          cover: 'https://img.example/p.jpg',
        ),
        isTrue,
      );
      expect(
        isVerificationCatalogCard(
          '某作品完整標題',
          'https://skbf.huaduys.vip/index.php/voddetail/9.html',
          cover: 'https://img.example/p.jpg',
        ),
        isTrue,
      );
      // Query-style category/subcategory listings chip and filter,
      // query preserved (dropping it loaded the homepage).
      final site = verificationSiteCategories(huaduys, [
        {
          'name': '中文字幕',
          'url': 'https://skbf.huaduys.vip/index.php?m=vod-type-id-1.html',
        },
        {
          'name': '无字幕',
          'url': 'https://skbf.huaduys.vip/index.php?m=vod-type-id-2.html',
        },
        {
          'name': '国产',
          'url': 'https://skbf.huaduys.vip/index.php?m=vod-type-id-3.html',
        },
        {
          'name': '动漫',
          'url': 'https://skbf.huaduys.vip/index.php?m=vod-type-id-4.html',
        },
        {
          'name': '欧美',
          'url': 'https://skbf.huaduys.vip/index.php?m=vod-type-id-5.html',
        },
      ]);
      expect(site.map((c) => c.name).toList(), [
        '中文字幕',
        '無字幕',
        '國產',
        '動漫',
        '歐美',
      ]);
      expect(site.first.url, contains('m=vod-type-id-1.html'));
      final groups = verificationHuaduysFilterGroups(
        huaduys,
        [
          {
            'name': '中字无码（123部）',
            'url': 'https://skbf.huaduys.vip/index.php?m=vod-type-id-6.html',
          },
          {
            'name': '中字有码',
            'url': 'https://skbf.huaduys.vip/index.php?m=vod-type-id-7.html',
          },
        ],
        selectedCategory: '中文字幕',
        selectedCategoryUrl: site.first.url,
      );
      expect(groups.first.$2.map((c) => c.name).toList(), [
        '全部',
        '中字無碼',
        '中字有碼',
      ]);
    });

    test('GetAV AI去碼專區 label and nested listing chip', () {
      final getav = humanVerificationConfigs['getav']!;
      final site = verificationSiteCategories(getav, [
        {'name': '有碼', 'url': 'https://getav.net/zh-TW/censored'},
        {'name': '無碼', 'url': 'https://getav.net/zh-TW/uncensored'},
        {
          'name': 'AI去碼專區',
          'url': 'https://getav.net/zh-TW/videos/ai-decensored',
        },
        {'name': '字幕', 'url': 'https://getav.net/zh-TW/subtitle'},
        {'name': '4K', 'url': 'https://getav.net/zh-TW/4k'},
      ]);
      expect(site.map((c) => c.name).toList(), [
        '有碼',
        '無碼',
        'AI去碼',
        '字幕',
        '4K',
      ]);
    });

    test('stream extraction: protocol-relative, mpd, unicode escapes', () {
      final urls = verificationStreamUrlsIn(
        r'{"a":"//cdn.example/v/master.m3u8","b":"https:\u002f\u002fcdn.example\u002fv\u002fplay.mpd","c":"https://cdn.example/v/movie.mp4"}',
      );
      expect(urls, [
        'https://cdn.example/v/master.m3u8',
        'https://cdn.example/v/play.mpd',
        'https://cdn.example/v/movie.mp4',
      ]);
      // Ranking: m3u8 > mpd > mp4; preview still loses.
      expect(
        verificationRankedStreams([
          'https://cdn.example/movie.mp4',
          'https://cdn.example/play.mpd',
          'https://cdn.example/preview.m3u8',
          'https://cdn.example/master.m3u8',
        ]),
        [
          'https://cdn.example/master.m3u8',
          'https://cdn.example/play.mpd',
          'https://cdn.example/movie.mp4',
          'https://cdn.example/preview.m3u8',
        ],
      );
    });

    test('generic detail play click due; Jable/supjav never', () {
      bool due(
        String source, {
        int attempts = 0,
        int polls = 4,
        int last = -1,
      }) => verificationDetailPlayClickDue(
        sourceId: source,
        onDetailPage: true,
        challenge: false,
        hasServers: false,
        hasLines: false,
        attempts: attempts,
        effectivePolls: polls,
        lastAttemptPoll: last,
      );
      expect(due('getav'), isTrue);
      expect(due('huaduys'), isTrue);
      expect(due('jable'), isFalse);
      expect(due('supjav'), isFalse);
      expect(due('getav', attempts: 3), isFalse);
      expect(due('getav', polls: 2), isFalse);
      expect(due('getav', attempts: 1, polls: 6, last: 4), isFalse);
      expect(due('getav', attempts: 1, polls: 8, last: 4), isTrue);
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
        verificationListingPageNumber('https://xojav.tv/categories/taiwan/3/'),
        3,
      );
      // xo never ends on card count (Chen #2972: short page,
      // missed next link, 已經看到這裡的全部劇集 with an
      // incomplete count); other sources keep their threshold.
      expect(verificationHasMore(xo, 8, ''), isTrue);
      expect(verificationHasMore(xo, 7, ''), isTrue);
      expect(verificationHasMore(xo, 1, ''), isTrue);
      expect(verificationHasMore(xo, 0, ''), isFalse);
      // A lone far number is the pager's last-page/total
      // link, never the next page (xo home, Chen
      // 2026-12-21 log).
      expect(
        verificationNextFromPageLinks(
          xo,
          [
            {'label': '999', 'url': 'https://xojav.tv/999'},
          ],
          1,
          currentUrl: 'https://xojav.tv/',
        ),
        '',
      );
      expect(
        verificationSanitizedNextUrl(
          xo,
          'https://xojav.tv/999',
          1,
          currentUrl: 'https://xojav.tv/',
        ),
        '',
      );
      // The in-page attempt presses the site's own pager
      // control for the target page (numbered, then next,
      // then load-more), once per document, and reports
      // whether a control existed at all.
      final inPage = verificationInPageLoadMoreScript(3, 2);
      expect(inPage, contains('clicked-numbered'));
      expect(inPage, contains('clicked-next'));
      expect(inPage, contains('clicked-load-more'));
      expect(inPage, contains('__dtvPagerResult'));
      expect(inPage, contains("'3'"));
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

    test('javrate/xo load-more tries every page shape, site link first', () {
      // Chen 2026-12-21: javrate and xo 載入更多沒反應 in every
      // category — one derived shape guessed wrong, the pager
      // markup was missed, page 1 was re-served and the load
      // timed out silently at the button.
      final javrate = humanVerificationConfigs['javrate']!;
      final xo = humanVerificationConfigs['xo']!;
      final jr = verificationNextPageCandidates(
        javrate,
        'https://www.javrate.com/list/uncensored',
        2,
      );
      expect(jr.first, 'https://www.javrate.com/list/uncensored?page=2');
      expect(
        jr,
        containsAll([
          'https://www.javrate.com/list/uncensored/page/2/',
          'https://www.javrate.com/list/uncensored/2/',
          'https://www.javrate.com/list/uncensored?p=2',
          'https://www.javrate.com/list/uncensored?from=2',
        ]),
      );
      // The site's own next link always leads.
      expect(
        verificationNextPageCandidates(
          javrate,
          'https://www.javrate.com/list/uncensored',
          2,
          siteNext: 'https://www.javrate.com/list/uncensored/page/2',
        ).first,
        'https://www.javrate.com/list/uncensored/page/2',
      );
      final xoCandidates = verificationNextPageCandidates(
        xo,
        'https://xojav.tv/categories/taiwan/',
        2,
      );
      expect(xoCandidates.first, 'https://xojav.tv/categories/taiwan/2/');
      expect(
        xoCandidates,
        containsAll([
          'https://xojav.tv/categories/taiwan/page/2/',
          'https://xojav.tv/categories/taiwan?page=2',
        ]),
      );
      // Root listing shapes stay well-formed.
      expect(
        verificationNextPageCandidates(javrate, 'https://www.javrate.com/', 2),
        contains('https://www.javrate.com/page/2/'),
      );
      // Jable/supjav keep only their device-verified derivation.
      expect(
        verificationNextPageCandidates(
          humanVerificationConfigs['jable']!,
          'https://jable.tv/latest-updates/',
          2,
        ),
        ['https://jable.tv/latest-updates/2/'],
      );
      expect(
        verificationNextPageCandidates(
          humanVerificationConfigs['supjav']!,
          'https://supjav.com/zh/',
          2,
        ),
        ['https://supjav.com/zh/?page=2'],
      );
    });

    test('same-listing identity across page shapes, never across lists', () {
      expect(
        verificationSameListing(
          'https://www.javrate.com/list/uncensored/page/2/',
          'https://javrate.com/list/uncensored',
        ),
        isTrue,
      );
      expect(
        verificationSameListing(
          'https://xojav.tv/categories/taiwan/?page=3',
          'https://xojav.tv/categories/taiwan/2/',
        ),
        isTrue,
      );
      expect(
        verificationSameListing(
          'https://xojav.tv/categories/japan/2/',
          'https://xojav.tv/categories/taiwan/',
        ),
        isFalse,
      );
      expect(
        verificationSameListing(
          'https://xojav.tv/video/abc-123',
          'https://xojav.tv/categories/taiwan/',
        ),
        isFalse,
      );
      // Search listings keep their term; a different search is a
      // different listing.
      expect(
        verificationSameListing(
          'https://www.javrate.com/search?q=abc&page=2',
          'https://www.javrate.com/search?q=abc',
        ),
        isTrue,
      );
      expect(
        verificationSameListing(
          'https://www.javrate.com/search?q=xyz&page=2',
          'https://www.javrate.com/search?q=abc',
        ),
        isFalse,
      );
      // MacCMS shapes share one identity.
      expect(
        verificationSameListing(
          'https://skbf.huaduys.vip/index.php/vod/type/id/1/page/2.html',
          'https://skbf.huaduys.vip/index.php/vod/type/id/1.html',
        ),
        isTrue,
      );
    });

    test('second page appends new cards; duplicate page is the end', () {
      const page1 = [
        VerificationCard('A', 'https://www.javrate.com/video/a', ''),
        VerificationCard('B', 'https://www.javrate.com/video/b/', ''),
      ];
      const page2 = [
        // www/trailing-slash repeat of a page-1 work.
        VerificationCard('B', 'https://javrate.com/video/b', ''),
        VerificationCard('C', 'https://www.javrate.com/video/c', ''),
        VerificationCard('D', 'https://www.javrate.com/video/d', ''),
      ];
      expect(verificationNewCardCount(page1, page2), 2);
      final merged = verificationMergeCards([...page1, ...page2]);
      expect(merged.map((c) => c.title).toList(), ['A', 'B', 'C', 'D']);
      // A re-served page 1 adds nothing: exhausted, not appended.
      expect(verificationNewCardCount(page1, page1), 0);
      expect(verificationNewCardCount(merged, page2), 0);
    });

    test('xo/javrate end only on site pager or exhausted attempt', () {
      final xo = humanVerificationConfigs['xo']!;
      final javrate = humanVerificationConfigs['javrate']!;
      // Short pages never end these two catalogs by count.
      for (final config in [xo, javrate]) {
        expect(verificationHasMore(config, 3, ''), isTrue);
        expect(verificationHasMore(config, 0, ''), isFalse);
      }
      // The site's own pager with no page past current is the
      // finished signal; a pager still offering pages, a lone
      // self link, another listing's pager, or a next link are
      // not.
      expect(
        verificationPagerExhausted(
          xo,
          [
            {'label': '1', 'url': 'https://xojav.tv/categories/taiwan/'},
            {'label': '2', 'url': 'https://xojav.tv/categories/taiwan/2/'},
            {'label': '3', 'url': 'https://xojav.tv/categories/taiwan/3/'},
          ],
          3,
          currentUrl: 'https://xojav.tv/categories/taiwan/3/',
        ),
        isTrue,
      );
      expect(
        verificationPagerExhausted(
          xo,
          [
            {'label': '1', 'url': 'https://xojav.tv/categories/taiwan/'},
            {'label': '2', 'url': 'https://xojav.tv/categories/taiwan/2/'},
            {'label': '3', 'url': 'https://xojav.tv/categories/taiwan/3/'},
          ],
          2,
          currentUrl: 'https://xojav.tv/categories/taiwan/2/',
        ),
        isFalse,
      );
      expect(
        verificationPagerExhausted(
          xo,
          [
            {'label': '1', 'url': 'https://xojav.tv/categories/taiwan/'},
          ],
          1,
          currentUrl: 'https://xojav.tv/categories/taiwan/',
        ),
        isFalse,
      );
      expect(
        verificationPagerExhausted(
          xo,
          [
            {'label': '1', 'url': 'https://xojav.tv/categories/japan/'},
            {'label': '2', 'url': 'https://xojav.tv/categories/japan/2/'},
          ],
          3,
          currentUrl: 'https://xojav.tv/categories/taiwan/3/',
        ),
        isFalse,
      );
      expect(
        verificationPagerExhausted(
          xo,
          [
            {'label': '2', 'url': 'https://xojav.tv/categories/taiwan/2/'},
            {'label': '3', 'url': 'https://xojav.tv/categories/taiwan/3/'},
            {
              'label': '下一頁',
              'url': 'https://xojav.tv/categories/taiwan/?cursor=xyz',
            },
          ],
          3,
          currentUrl: 'https://xojav.tv/categories/taiwan/3/',
        ),
        isFalse,
      );
    });

    test('duplicate page continues bounded, re-served page 1 does not', () {
      // xo 2026-12-21 log: /categories/slug/2, /3, … each
      // re-served page 1's exact cards with no next link.
      // An advanced address alone is not a genuine duplicate
      // page: exhaust that shape and try the next candidate
      // (other shapes, then the site's own pager click)
      // instead of hopping page numbers with no new cards.
      expect(
        verificationDuplicatePageContinues(
          newCount: 0,
          actualPage: 2,
          targetPage: 2,
          nextUrl: '',
        ),
        isFalse,
      );
      // A harvested next link past the target is the site
      // saying pagination continues: keep fetching.
      expect(
        verificationDuplicatePageContinues(
          newCount: 0,
          actualPage: 2,
          targetPage: 2,
          nextUrl: 'https://xojav.tv/categories/taiwan/3/',
          nextPage: 3,
        ),
        isTrue,
      );
      // The site's own pager/load-more control was pressed
      // for this page and still served only shown cards: a
      // genuine duplicate page, keep fetching boundedly.
      expect(
        verificationDuplicatePageContinues(
          newCount: 0,
          actualPage: null,
          targetPage: 2,
          nextUrl: '',
          siteMechanismClicked: true,
        ),
        isTrue,
      );
      // No control to press is the site offering no next
      // page: exhausted, the catalog is finished.
      expect(
        verificationDuplicatePageContinues(
          newCount: 0,
          actualPage: null,
          targetPage: 2,
          nextUrl: '',
          siteMechanismClicked: false,
        ),
        isFalse,
      );
      // Wrong shape re-served page 1: exhaust that shape.
      expect(
        verificationDuplicatePageContinues(
          newCount: 0,
          actualPage: 1,
          targetPage: 2,
          nextUrl: 'https://xojav.tv/categories/taiwan/2/',
          nextPage: 2,
        ),
        isFalse,
      );
      expect(
        verificationDuplicatePageContinues(
          newCount: 0,
          actualPage: null,
          targetPage: 2,
          nextUrl: 'https://xojav.tv/categories/taiwan/2/',
          nextPage: 2,
        ),
        isFalse,
      );
      // Cursor pagination: no markers, opaque next continues.
      expect(
        verificationDuplicatePageContinues(
          newCount: 0,
          actualPage: null,
          targetPage: 2,
          nextUrl: 'https://xojav.tv/categories/taiwan/?cursor=xyz',
        ),
        isTrue,
      );
      // New cards are an append, not a continuation.
      expect(
        verificationDuplicatePageContinues(
          newCount: 5,
          actualPage: 2,
          targetPage: 2,
          nextUrl: '',
        ),
        isFalse,
      );
    });

    test('winning page shape is tried first on the next press', () {
      const candidates = [
        'https://www.javrate.com/movie/demosaic?page=3',
        'https://www.javrate.com/movie/demosaic/page/3/',
        'https://www.javrate.com/movie/demosaic/3/',
        'https://www.javrate.com/movie/demosaic?p=3',
      ];
      expect(verificationPageShapeOf(candidates[0], 3), 'query:page');
      expect(verificationPageShapeOf(candidates[1], 3), 'path:page');
      expect(verificationPageShapeOf(candidates[2], 3), 'path:trailing');
      expect(
        verificationOrderPageCandidates(candidates, 'path:trailing', 3).first,
        candidates[2],
      );
      // The site's own next link stays pinned at the head.
      expect(
        verificationOrderPageCandidates(
          candidates,
          'path:trailing',
          3,
          keepFirst: true,
        ).first,
        candidates[0],
      );
      expect(verificationOrderPageCandidates(candidates, '', 3), candidates);
    });

    test('javrate only /movie/detail works are cards (Chen #2972)', () {
      // Verified live 2026-12-21 shapes: listing /movie/demosaic
      // （無碼破解） and /menu/uncensored, work
      // /movie/detail/<uuid>.html, actress profile
      // /actor/detail/<uuid>.html, 選片 index /<code>/actor/list.
      expect(
        isVerificationCatalogCard(
          'MIUM-1419 真實作品標題',
          'https://www.javrate.com/movie/detail/4c77eb2a-7023-4bf5-bee9-6dcfe14745a3.html',
          cover: 'https://img.example/x.jpg',
        ),
        isTrue,
      );
      for (final (title, url) in [
        ('AV女優選片', 'https://www.javrate.com/9gc2w7/actor/list'),
        ('全部AV女優', 'https://www.javrate.com/9gc2w7/actor/list'),
        ('AV女優', 'https://www.javrate.com/9gc2w7/actor/list'),
        // Actress profile: poster + long stats title.
        (
          '大槻响 136部AV 38歲 160cm',
          'https://www.javrate.com/actor/detail/34453d3f-6eb0-4a11-9c1d-de1076a8c5f3.html',
        ),
        ('無碼破解', 'https://www.javrate.com/movie/demosaic'),
        ('無碼A片', 'https://www.javrate.com/menu/uncensored'),
        ('某個分類名稱', 'https://www.javrate.com/menu/uncensored'),
      ]) {
        expect(
          isVerificationCatalogCard(
            title,
            url,
            cover: 'https://img.example/x.jpg',
          ),
          isFalse,
          reason: '$title $url',
        );
      }
      // Old-cache junk rows normalize away on load; a real
      // saved work keeps its movie/detail identity.
      expect(
        isSortOptionJunkDrama('javrate', 'AV女優選片', '9gc2w7/actor/list'),
        isTrue,
      );
      expect(
        isSortOptionJunkDrama(
          'javrate',
          '大槻响',
          'actor/detail/34453d3f-6eb0-4a11-9c1d-de1076a8c5f3.html',
        ),
        isTrue,
      );
      expect(
        isSortOptionJunkDrama(
          'javrate',
          'MIUM-1419 真實作品',
          'movie/detail/4c77eb2a-7023-4bf5-bee9-6dcfe14745a3.html',
        ),
        isFalse,
      );
      expect(isSortOptionJunkDrama('xo', '台灣', 'categories/taiwan'), isTrue);
      expect(isSortOptionJunkDrama('xo', '真實作品標題', 'video/abc-123'), isFalse);
    });

    test('harvested page links are filtered to this listing', () {
      final xo = humanVerificationConfigs['xo']!;
      // Site-wide numeric/next anchors: another category's page 2
      // and a detail link must never become this listing's next.
      expect(
        verificationNextFromPageLinks(
          xo,
          [
            {'label': '2', 'url': 'https://xojav.tv/categories/japan/2/'},
            {'label': '2', 'url': 'https://xojav.tv/categories/taiwan/2/'},
            {'label': '下一頁', 'url': 'https://xojav.tv/video/abc-123'},
          ],
          1,
          currentUrl: 'https://xojav.tv/categories/taiwan/',
        ),
        'https://xojav.tv/categories/taiwan/2/',
      );
      // Cursor-style next (opaque query, same listing) is followed.
      expect(
        verificationNextFromPageLinks(
          xo,
          [
            {
              'label': '下一頁',
              'url': 'https://xojav.tv/categories/taiwan/?cursor=xyz',
            },
          ],
          1,
          currentUrl: 'https://xojav.tv/categories/taiwan/',
        ),
        'https://xojav.tv/categories/taiwan/?cursor=xyz',
      );
      // rel=next to another listing is rejected.
      expect(
        verificationSanitizedNextUrl(
          xo,
          'https://xojav.tv/categories/japan/2/',
          1,
          currentUrl: 'https://xojav.tv/categories/taiwan/',
        ),
        '',
      );
      expect(
        verificationSanitizedNextUrl(
          xo,
          'https://xojav.tv/categories/taiwan/2/',
          1,
          currentUrl: 'https://xojav.tv/categories/taiwan/',
        ),
        'https://xojav.tv/categories/taiwan/2/',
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

  // Chen 2026-12-21 #2972: supjav still 攔截 6 條， every SERVER
  // timed out. Log: blocked what=click host= at the EVS click,
  // then only an ad-zone fetch (go.* -> video.* + edge stream)
  // answered; no player iframe ever appeared. Root cause: the
  // guard's capture-phase click blocker stopped the synthetic
  // click on the javascript: SERVER anchor before the site's
  // handler ran. GetAV same log: candidates=2 lines=2 yet the
  // wrong film played, and the previous title's resolve kept
  // running across the next title's playback.
  group('supjav SERVER click + GetAV identity (Chen 2026-12-21)', () {
    final supjav = humanVerificationConfigs['supjav']!;
    final getav = humanVerificationConfigs['getav']!;
    final jable = humanVerificationConfigs['jable']!;
    const getavDetail = 'https://getav.net/zh-TW/videos/abc-123';

    test('guard never stops the SERVER anchor click; Jable unchanged', () {
      // javascript:/void/# anchors are the site's own control.
      for (final href in ['javascript:void(0)', 'javascript:load(1)', '#']) {
        expect(
          verificationGuardClickPasses(
            sourceId: 'supjav',
            href: href,
            isServerButton: true,
            serverClickFresh: true,
          ),
          isTrue,
          reason: href,
        );
      }
      // A tagged SERVER button inside this play's click window
      // passes even with an http href (navigation still faces
      // the allowlist + the click script's preventDefault).
      expect(
        verificationGuardClickPasses(
          sourceId: 'supjav',
          href: 'https://embed.example/v/1',
          isServerButton: true,
          serverClickFresh: true,
        ),
        isTrue,
      );
      // Ordinary external anchors still block, and a stale
      // server marker passes nothing.
      expect(
        verificationGuardClickPasses(
          sourceId: 'supjav',
          href: 'https://ads.example/click',
          isServerButton: false,
          serverClickFresh: true,
        ),
        isFalse,
      );
      expect(
        verificationGuardClickPasses(
          sourceId: 'supjav',
          href: 'https://embed.example/v/1',
          isServerButton: true,
          serverClickFresh: false,
        ),
        isFalse,
      );
      // Jable regression lock: no pass-through at all, and its
      // guard flag stays false while supjav/GetAV enable it.
      expect(
        verificationGuardClickPasses(
          sourceId: 'jable',
          href: 'javascript:void(0)',
          isServerButton: true,
          serverClickFresh: true,
        ),
        isFalse,
      );
      expect(
        verificationGuardScript(jable),
        contains('const dtvClickPass = false;'),
      );
      expect(
        verificationGuardScript(supjav),
        contains('const dtvClickPass = true;'),
      );
      expect(
        verificationGuardScript(getav),
        contains('const dtvClickPass = true;'),
      );
      // The click script itself must not preventDefault a
      // javascript: SERVER href (that cancels the handler).
      final click = verificationServerClickScript(0);
      expect(click, contains('javascript:'));
      expect(click, contains('rawHref'));
    });

    test('ad-zone answer still authorizes nothing', () {
      // The #2972 fetch went to a go.* ad host, not the source:
      // server-ajax binding keeps rejecting it and its stream
      // stays foreign-cdn on the detail page. Authorizing that
      // zone would play the ad, not the film.
      final auth = VerificationEmbedAuthorization()
        ..reset(generation: 3, detailUrl: 'https://supjav.com/zh/111.html');
      expect(
        auth.authorizeUrls(
          supjav,
          ['https://video.ads.example/v/1'],
          via: 'server-ajax',
          generation: 3,
          detailUrl: 'https://supjav.com/zh/111.html',
          serverClickedAtMs: 1000,
          requestStartedAtMs: 1200,
          requestHost: 'go.ads.example',
        ),
        isEmpty,
      );
      expect(
        verificationGuardRejection(
          kind: 'stream',
          origin: 'fetch',
          sourceId: 'supjav',
          pageHost: 'supjav.com',
          pagePath: '/zh/111.html',
          stage: 'detail',
          detailUrl: 'https://supjav.com/zh/111.html',
          embedHost: '',
          messageGeneration: 3,
          resolveGeneration: 3,
          streamUrl: 'https://edge-hls.growcdnssedge.com/ad.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
          requestStartedAtMs: 2500,
          serverAjax: true,
          serverClickedAtMs: 2400,
        ),
        'foreign-cdn',
      );
      // But the same CDN reported BY this play's authorized
      // embed line is bound by that line and plays.
      expect(
        verificationGuardAccepts(
          kind: 'stream',
          origin: 'fetch',
          sourceId: 'supjav',
          pageHost: 'zone-a.example',
          pagePath: '/v/111',
          stage: 'detail',
          detailUrl: 'https://supjav.com/zh/111.html',
          embedHost: '',
          messageGeneration: 3,
          resolveGeneration: 3,
          streamUrl: 'https://edge-hls.growcdnssedge.com/film.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
          embedHosts: {'zone-a.example'},
        ),
        isTrue,
      );
    });

    test('GetAV line/stream naming another title is rejected', () {
      expect(verificationSlugTokensInUrl(getavDetail), {'abc123'});
      expect(
        verificationLineIdentityOk(
          sourceId: 'getav',
          url: 'https://getav.net/player/xyz-999',
          detailUrl: getavDetail,
        ),
        isFalse,
      );
      expect(
        verificationLineIdentityOk(
          sourceId: 'getav',
          url: 'https://getav.net/player/abc-123',
          detailUrl: getavDetail,
        ),
        isTrue,
      );
      // No 番號 token (CDN library id) passes identity here;
      // provenance binding decides it.
      expect(
        verificationLineIdentityOk(
          sourceId: 'getav',
          url: 'https://cdn.example/library/12345/hash.mp4',
          detailUrl: getavDetail,
        ),
        isTrue,
      );
      // Other sources are untouched by the GetAV rule.
      expect(
        verificationLineIdentityOk(
          sourceId: 'jable',
          url: 'https://jable.tv/player/xyz-999',
          detailUrl: 'https://jable.tv/videos/abc-123/',
        ),
        isTrue,
      );
      // candidates=2: only this film's line survives collection.
      final lines = verificationEmbedLines(getav, const [], const [
        'https://getav.net/player/xyz-999',
        'https://getav.net/player/abc-123',
      ], detailUrl: getavDetail);
      expect(lines, ['https://getav.net/player/abc-123']);
    });

    test('GetAV ambient foreign fetch binds nothing; own API does', () {
      String? reject({required String requestHost, String? stream}) =>
          verificationGuardRejection(
            kind: 'stream',
            origin: 'fetch',
            sourceId: 'getav',
            pageHost: 'getav.net',
            pagePath: '/zh-TW/videos/abc-123',
            stage: 'detail',
            detailUrl: getavDetail,
            embedHost: '',
            messageGeneration: 5,
            resolveGeneration: 5,
            streamUrl: stream ?? 'https://cdn.example/library/1/a.mp4',
            requestHost: requestHost,
            capturedAtMs: 3000,
            playStartedAtMs: 1000,
            detailNavCompletedAtMs: 2000,
            sourceHost: 'getav.net',
          );
      expect(reject(requestHost: 'ads.example'), 'foreign-fetch');
      expect(reject(requestHost: 'getav.net'), isNull);
      // A slug-carrying stream binds itself from any host.
      expect(
        reject(
          requestHost: 'ads.example',
          stream: 'https://cdn.example/abc-123.mp4',
        ),
        isNull,
      );
      // A stream naming another title is wrong-slug outright.
      expect(
        reject(
          requestHost: 'getav.net',
          stream: 'https://cdn.example/xyz-999.mp4',
        ),
        'wrong-slug',
      );
    });

    test('weak GetAV capture held until bound, lines or not', () {
      expect(
        verificationWeakCaptureHeld(
          sourceId: 'getav',
          bound: false,
          lineCount: 2,
        ),
        isTrue,
      );
      expect(
        verificationWeakCaptureHeld(
          sourceId: 'getav',
          bound: true,
          lineCount: 2,
        ),
        isFalse,
      );
      // One collected line is already a competing identity: an
      // ambient ad capture must not auto-play beside it.
      expect(
        verificationWeakCaptureHeld(
          sourceId: 'getav',
          bound: false,
          lineCount: 1,
        ),
        isTrue,
      );
      // Even with no line counted yet: Chen's log played a
      // short non-work almost immediately.
      expect(
        verificationWeakCaptureHeld(
          sourceId: 'getav',
          bound: false,
          lineCount: 0,
        ),
        isTrue,
      );
      // Jable/supjav capture flow unchanged.
      expect(
        verificationWeakCaptureHeld(
          sourceId: 'jable',
          bound: false,
          lineCount: 2,
        ),
        isFalse,
      );
      expect(
        verificationWeakCaptureHeld(
          sourceId: 'supjav',
          bound: false,
          lineCount: 5,
        ),
        isFalse,
      );
      // Play-icon activation stamps the bound-capture marker.
      expect(verificationEmbedPlayClickScript, contains('__dtvPlayClickAt'));
      expect(verificationGuardScript(getav), contains('playAjax'));
    });

    test('javrate DOM capture held for activation, browser headers', () {
      // Chen 2026-12-21 log: the unbound DOM-captured
      // playlist answered mpv 403 on every javrate play.
      // Hold it for the activated player's bound capture;
      // bound/network captures and other sources play at once.
      expect(
        verificationActivationCaptureRequired(
          sourceId: 'javrate',
          bound: false,
          origin: 'dom',
        ),
        isTrue,
      );
      expect(
        verificationActivationCaptureRequired(
          sourceId: 'javrate',
          bound: true,
          origin: 'dom',
        ),
        isFalse,
      );
      // Unbound XHR too: the ad capture arrived by XHR.
      expect(
        verificationActivationCaptureRequired(
          sourceId: 'javrate',
          bound: false,
          origin: 'xhr',
        ),
        isTrue,
      );
      expect(
        verificationActivationCaptureRequired(
          sourceId: 'xo',
          bound: false,
          origin: 'dom',
        ),
        isFalse,
      );
      expect(
        verificationActivationCaptureRequired(
          sourceId: 'jable',
          bound: false,
          origin: 'dom',
        ),
        isFalse,
      );
      // Cross-origin stream: the browser player sends an
      // origin-only Referer, never the full detail address.
      final headers = verificationPlaybackHeaders(
        sourceId: 'javrate',
        referer: 'https://www.javrate.com/movie/detail/abc.html',
        userAgent: 'UA',
      );
      expect(headers['Referer'], 'https://www.javrate.com/');
      expect(headers['Origin'], 'https://www.javrate.com');
      expect(headers['User-Agent'], 'UA');
      // Jable keeps its verified set (full referer, no Origin);
      // xo playback is untouched (full referer + Origin).
      final jableHeaders = verificationPlaybackHeaders(
        sourceId: 'jable',
        referer: 'https://jable.tv/videos/abc/',
        userAgent: 'UA',
      );
      expect(jableHeaders['Referer'], 'https://jable.tv/videos/abc/');
      expect(jableHeaders.containsKey('Origin'), isFalse);
      final xoHeaders = verificationPlaybackHeaders(
        sourceId: 'xo',
        referer: 'https://xojav.tv/videos/abc',
        userAgent: 'UA',
      );
      expect(xoHeaders['Referer'], 'https://xojav.tv/videos/abc');
      expect(xoHeaders['Origin'], 'https://xojav.tv');
      // Probe variants: reference full-Referer/no-Origin
      // first, browser cross-origin second, then
      // progressively bare.
      final variants = verificationJavrateHeaderVariants(
        referer: 'https://www.javrate.com/movie/detail/abc.html',
        userAgent: 'UA',
      );
      expect(variants.length, 5);
      expect(
        variants[0]['Referer'],
        'https://www.javrate.com/movie/detail/abc.html',
      );
      expect(variants[0].containsKey('Origin'), isFalse);
      expect(variants[0]['Accept'], '*/*');
      expect(variants[1]['Referer'], 'https://www.javrate.com/');
      expect(variants[1]['Origin'], 'https://www.javrate.com');
      expect(
        variants[2]['Referer'],
        'https://www.javrate.com/movie/detail/abc.html',
      );
      expect(variants[2]['Origin'], 'https://www.javrate.com');
      expect(variants[3].containsKey('Origin'), isFalse);
      expect(variants[4].keys, ['User-Agent', 'Accept', 'Accept-Language']);
    });

    test('superseded resolve is stale and never plays', () {
      expect(verificationResolveIsStale(4, 5), isTrue);
      expect(verificationResolveIsStale(5, 5), isFalse);
      expect(verificationResolveIsStale(-1, 5), isTrue);
      expect(verificationResolveIsStale(0, 0), isTrue);
      // Sequence: supjav A -> Jable B -> supjav C; A's late
      // capture is stale-gen in C and A itself is stale once B
      // starts, so neither A nor B can open C's player.
      final a = verificationNextResolveGeneration();
      final b = verificationNextResolveGeneration();
      expect(verificationResolveIsStale(a, b), isTrue);
      final c = verificationNextResolveGeneration();
      expect(verificationResolveIsStale(b, c), isTrue);
      expect(verificationResolveIsStale(c, c), isFalse);
    });
  });

  group('fixA 2026-12-21 device log', () {
    test('supjav SERVER AJAX to embed-zone API authorizes that line', () {
      final config = humanVerificationConfigs['supjav']!;
      const detail = 'https://supjav.com/zh/111111.html';
      final auth = VerificationEmbedAuthorization()
        ..reset(generation: 11, detailUrl: detail);
      // Device log shape: click EVS, the AJAX request goes to an
      // API host inside the clicked server's embed zone and the
      // answer names three servers' embed hosts. Only the
      // clicked zone's line authorizes; the others wait for
      // their own click, and a foreign analytics fetch naming
      // an unrelated host still authorizes nothing.
      final newly = auth.authorizeUrls(
        config,
        const [
          'https://play.embedzone.example/v/abc',
          'https://play.otherzone.example/v/abc',
          'https://play.thirdzone.example/v/abc',
        ],
        via: 'server-ajax',
        generation: 11,
        detailUrl: detail,
        serverClickedAtMs: 1000,
        requestStartedAtMs: 1100,
        requestHost: 'api.embedzone.example',
      );
      expect(newly, ['play.embedzone.example']);
      expect(auth.isAuthorized('play.otherzone.example'), isFalse);
      expect(
        auth.authorizeUrls(
          config,
          const ['https://play.otherzone.example/v/abc'],
          via: 'server-ajax',
          generation: 11,
          detailUrl: detail,
          serverClickedAtMs: 1000,
          requestStartedAtMs: 1200,
          requestHost: 'analytics.example',
        ),
        isEmpty,
      );
    });

    test('SERVER-AJAX stream referer is the embed line, not detail', () {
      const detail = 'https://supjav.com/zh/111111.html';
      expect(
        verificationStreamReferer(
          streamUrl: 'https://cdn.embedzone.example/hls/a.m3u8',
          detailUrl: detail,
          embedLines: const [
            'https://play.otherzone.example/v/abc',
            'https://play.embedzone.example/v/abc',
          ],
        ),
        'https://play.embedzone.example/v/abc',
      );
      expect(
        verificationStreamReferer(
          streamUrl: 'https://cdn.embedzone.example/hls/a.m3u8',
          detailUrl: detail,
          authorizedHosts: const ['play.embedzone.example'],
        ),
        'https://play.embedzone.example/',
      );
      expect(
        verificationStreamReferer(
          streamUrl: 'https://cdn.unknown.example/hls/a.m3u8',
          detailUrl: detail,
        ),
        detail,
      );
    });

    test('huaduys .com cards are source works, ad cards are not', () {
      final config = humanVerificationConfigs['huaduys']!;
      expect(
        verificationIsSourceUrl(
          config,
          'https://www.huaduys.com/index.php/vod/detail/id/9.html',
        ),
        isTrue,
      );
      expect(
        verificationIsSourceUrl(config, 'https://ads.example/vod/9'),
        isFalse,
      );
      expect(
        isVerificationCatalogCard(
          '中字有碼 完整標題範例',
          'https://www.huaduys.com/detail9.html',
          cover: 'https://img.example/a.jpg',
        ),
        isTrue,
      );
      expect(
        isVerificationCatalogCard(
          '廣告',
          'https://www.huaduys.com/detail9.html',
          cover: 'https://img.example/ad.jpg',
        ),
        isFalse,
      );
      expect(
        isVerificationCatalogCard(
          '广告 注册即送',
          'https://www.huaduys.com/detail9.html',
          cover: 'https://img.example/ad.jpg',
        ),
        isFalse,
      );
    });

    test('GetAV ad playlists are rejected and outranked', () {
      expect(
        verificationIsAdStreamUrl('https://cdn.example/ads/preroll.m3u8'),
        isTrue,
      );
      expect(
        verificationIsAdStreamUrl('https://cdn.example/vast/tag.m3u8'),
        isTrue,
      );
      expect(
        verificationIsAdStreamUrl('https://cdn.example/hls/abc123/master.m3u8'),
        isFalse,
      );
      expect(
        verificationRankedStreams(const [
          'https://cdn.example/ads/preroll.m3u8',
          'https://cdn.example/hls/feature.m3u8',
        ]).first,
        contains('feature'),
      );
    });

    test('GetAV sort links go to 排序與篩選, never chips', () {
      final config = humanVerificationConfigs['getav']!;
      final groups = verificationGetavFilterGroups(config, [
        {'name': '熱門', 'url': 'https://getav.net/zh-TW?sort=hot'},
        {'name': '最新', 'url': 'https://getav.net/zh-TW?sort=new'},
        {'name': '有碼', 'url': 'https://getav.net/zh-TW/censored'},
        {'name': '熱門', 'url': 'https://getav.net/zh-TW/videos/abc-123'},
        {'name': '最新', 'url': 'https://ads.example/?sort=new'},
      ], selectedCategoryUrl: 'https://getav.net/zh-TW/censored');
      expect(groups.length, 1);
      expect(groups.single.$1, '排序');
      expect(groups.single.$2.map((c) => c.name).toList(), ['全部', '最新', '熱門']);
    });

    test('gimyai catalog verifies in WebView like ppnix', () {
      // Chen 2026-12-23 screenshot: the native catalog itself
      // answered HTTP 403 「請在 56 秒後重試」 with no way to
      // verify. Direct selection must verify in place and
      // auto-load the catalog; 全部站源 prompts while
      // unverified (humanVerificationPending follows
      // sourceCatalogInWebView). Jable untouched.
      final config = humanVerificationConfigs['gimyai']!;
      expect(sourceNeedsHumanVerification('gimyai'), isTrue);
      expect(sourceCatalogInWebView('gimyai'), isTrue);
      expect(sourceCatalogInWebView('123kubo'), isFalse);
      expect(sourceCatalogInWebView('ppnix'), isTrue);
      expect(sourceCatalogInWebView('jable'), isTrue);
      expect(config.categories.map((c) => c.name).toList(), [
        '全部',
        '電視劇',
        '短劇',
        '電影',
        '動漫',
        '綜藝',
        '漫劇',
      ]);
      // 全部 is the landing listing verification opens on, so
      // the first chip matches the first catalog shown.
      expect(config.categories.first.url, config.url);
      expect(config.detailUrl('12345'), 'https://gimyai.tw/detail/12345.html');
      // WebView card identity is the native provider's bare
      // numeric id, so detail/favorites/history agree.
      expect(
        verificationCardSourceId(config, 'https://gimyai.tw/detail/12345.html'),
        '12345',
      );
      final drama = verificationCardDrama(
        config,
        const VerificationCard(
          '範例劇',
          'https://gimyai.tw/detail/12345.html',
          'https://img.example/a.jpg',
        ),
      );
      expect(drama.id, 'gimyai:12345');
      expect(drama.sourceId, '12345');
      expect(
        isVerificationCatalogCard('範例劇', 'https://gimyai.tw/detail/12345.html'),
        isTrue,
      );
      expect(
        isVerificationCatalogCard(
          '電視劇',
          'https://gimyai.tw/explore/2-----------.html',
        ),
        isFalse,
      );
      final groups = verificationGimyFilterGroups('電視劇');
      expect(groups.map((g) => g.$1).toList(), ['類型', '地區', '年份', '排序']);
      expect(groups.first.$2.first.name, '陸劇');
      expect(
        groups.first.$2.first.url,
        'https://gimyai.tw/explore/13-----------.html',
      );
      expect(verificationGimyFilterGroups('動漫').first.$2, isEmpty);
    });

    test('GetAV AI去碼 seed is its own listing, not the landing', () {
      final config = humanVerificationConfigs['getav']!;
      final byName = {for (final c in config.categories) c.name: c.url};
      expect(byName['有碼'], 'https://getav.net/zh-TW/censored');
      expect(byName['無碼'], 'https://getav.net/zh-TW/uncensored');
      expect(
        byName['AI去碼'],
        'https://getav.net/zh-TW/censored?source=uc&sort=latest&page=1',
      );
    });

    test('cookie header harvest drops malformed pairs', () {
      expect(
        verificationCookieHeader(const [
          ('session', 'abc'),
          ('bad name', 'x'),
          ('empty', ''),
          ('session', 'dup'),
          ('ok', 'v;evil'),
        ]),
        'session=abc',
      );
    });
  });

  group('fix2976 Chen 2026-12-21 21:38 retest', () {
    test('supjav response pair authorizes go.* embed, referer binds', () {
      final config = humanVerificationConfigs['supjav']!;
      const detail = 'https://supjav.com/zh/video/abc-123';
      VerificationEmbedAuthorization auth() {
        final a = VerificationEmbedAuthorization();
        a.reset(generation: 7, detailUrl: detail);
        return a;
      }

      // go.* request naming only an embed: ad popunder shape.
      expect(
        auth().authorizeUrls(
          config,
          ['https://player.example.net/embed/abc'],
          via: 'server-ajax',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: 1000,
          requestStartedAtMs: 1100,
          requestHost: 'go.example.net',
        ),
        isEmpty,
      );
      // Same response also named the stream: the clicked
      // SERVER's own answer, authorized across zones.
      expect(
        auth().authorizeUrls(
          config,
          ['https://player.example.net/embed/abc'],
          via: 'server-ajax',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: 1000,
          requestStartedAtMs: 1100,
          requestHost: 'go.example.net',
          responseNamedStream: true,
        ),
        ['player.example.net'],
      );
      // Ad hosts never authorize, pair or not.
      expect(
        auth().authorizeUrls(
          config,
          ['https://s.magsrv.com/embed/abc'],
          via: 'server-ajax',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: 1000,
          requestStartedAtMs: 1100,
          requestHost: 'go.example.net',
          responseNamedStream: true,
        ),
        isEmpty,
      );
      // Response embed line is the stream Referer even across
      // zones; without it the detail page remains the fallback.
      expect(
        verificationStreamReferer(
          streamUrl: 'https://cdn.other.example/hls/master.m3u8',
          detailUrl: detail,
          responseEmbedLine: 'https://player.example.net/embed/abc',
        ),
        'https://player.example.net/embed/abc',
      );
    });

    test('GetAV five categories, source identity, preview rejected', () {
      final config = humanVerificationConfigs['getav']!;
      final site = verificationSiteCategories(config, [
        {
          'name': '有碼',
          'url': 'https://getav.net/zh-TW/censored?sort=latest&page=1',
        },
        {
          'name': '無碼',
          'url': 'https://getav.net/zh-TW/uncensored?sort=latest&page=1',
        },
        {
          'name': 'AI 去碼',
          'url':
              'https://getav.net/zh-TW/censored?source=uc&sort=latest&page=1',
        },
        {
          'name': '字幕',
          'url': 'https://getav.net/zh-TW/subtitled?sort=latest&page=1',
        },
        {'name': '4K', 'url': 'https://getav.net/zh-TW/4k?sort=latest&page=1'},
        {'name': '最新', 'url': 'https://getav.net/zh-TW/censored?sort=latest'},
      ]);
      expect(site.map((c) => c.name).toList(), [
        '有碼',
        '無碼',
        'AI去碼',
        '字幕',
        '4K',
      ]);
      // 有碼 vs AI去碼 are different listings (source=uc).
      expect(
        verificationSameListing(
          'https://getav.net/zh-TW/censored?sort=latest&page=1',
          'https://getav.net/zh-TW/censored?source=uc&sort=latest&page=1',
        ),
        isFalse,
      );
      expect(
        verificationSameListing(
          'https://getav.net/zh-TW/censored?source=uc&sort=latest&page=1',
          'https://getav.net/zh-TW/censored?source=uc&sort=latest&page=2',
        ),
        isTrue,
      );
      // Stale 有碼 DOM must not satisfy an AI去碼 switch.
      expect(
        verificationExtractionMatchesTarget(
          config,
          {'url': 'https://getav.net/zh-TW/censored?sort=latest&page=1'},
          'https://getav.net/zh-TW/censored?source=uc&sort=latest&page=1',
          1,
        ),
        isFalse,
      );
      expect(
        verificationIsAdStreamUrl('https://cdn.example/preview/abc.mp4'),
        isTrue,
      );
      expect(
        verificationPlaylistDurationSeconds(
          '#EXTM3U\n#EXTINF:6.0,\na.ts\n#EXTINF:6.0,\nb.ts\n',
        ),
        12,
      );
      expect(
        verificationPlaylistDurationSeconds('#EXTM3U\n#EXT-X-STREAM-INF:x\n'),
        -1,
      );
      expect(verificationIsAdHost('s.magsrv.com'), isTrue);
      expect(verificationIsAdHost('x.bkcdn.net'), isTrue);
    });

    test('javrate segment probe helpers and cookie variants', () {
      expect(
        verificationFirstSegmentUrl(
          '#EXTM3U\n#EXTINF:6,\nseg1.ts\n',
          'https://cdn.example/hls/master.m3u8',
        ),
        'https://cdn.example/hls/seg1.ts',
      );
      expect(
        verificationFirstSegmentUrl(
          '#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\n720.m3u8\n',
          'https://cdn.example/hls/master.m3u8',
        ),
        '',
      );
      // Master playlist: the variant hop the header probe
      // follows before it can prove a segment answers.
      expect(
        verificationFirstVariantUrl(
          '#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\n720/index.m3u8\n',
          'https://cdn.example/hls/master.m3u8',
        ),
        'https://cdn.example/hls/720/index.m3u8',
      );
      expect(
        verificationFirstVariantUrl(
          '#EXTM3U\n#EXTINF:6,\nseg1.ts\n',
          'https://cdn.example/hls/master.m3u8',
        ),
        '',
      );
      final variants = verificationJavrateHeaderVariants(
        referer: 'https://www.javrate.com/movie/detail/abc.html',
        userAgent: 'UA',
        cookieHeader: 'session=abc',
      );
      expect(variants.first['Cookie'], 'session=abc');
      expect(variants.last.containsKey('Cookie'), isFalse);
    });

    test('huaduys MacCMS play line and short titles', () {
      final config = humanVerificationConfigs['huaduys']!;
      expect(
        verificationIsEmbedLine(
          config,
          'https://www.huaduys.com/vodplay/123-1-1.html',
        ),
        isTrue,
      );
      expect(
        isVerificationCatalogCard(
          '遮天',
          'https://www.huaduys.com/voddetail/123.html',
          cover: 'https://img.example/a.jpg',
        ),
        isTrue,
      );
      // Five chips, subcategories never chip.
      final site = verificationSiteCategories(config, [
        {'name': '中文字幕', 'url': 'https://www.huaduys.com/vodtype/1.html'},
        {'name': '无字幕', 'url': 'https://www.huaduys.com/vodtype/2.html'},
        {'name': '国产', 'url': 'https://www.huaduys.com/vodtype/3.html'},
        {'name': '动漫', 'url': 'https://www.huaduys.com/vodtype/4.html'},
        {'name': '欧美', 'url': 'https://www.huaduys.com/vodtype/5.html'},
        {'name': '中字无码', 'url': 'https://www.huaduys.com/vodtype/11.html'},
      ]);
      expect(site.map((c) => c.name).toList(), [
        '中文字幕',
        '无字幕'.replaceAll('无', '無'),
        '國產',
        '動漫',
        '歐美',
      ]);
    });

    test('xo duplicate page never hops on re-served page 1', () {
      // Re-served page 1 at the /2 address with a pager
      // linking to /3: exhausted, try the next shape.
      expect(
        verificationDuplicatePageContinues(
          newCount: 0,
          actualPage: 1,
          targetPage: 2,
          nextUrl: 'https://xojav.tv/categories/jav/3/',
          nextPage: 3,
        ),
        isFalse,
      );
      // Site control pressed but listing never advanced.
      expect(
        verificationDuplicatePageContinues(
          newCount: 0,
          actualPage: 1,
          targetPage: 2,
          nextUrl: 'https://xojav.tv/categories/jav/3/',
          nextPage: 3,
          siteMechanismClicked: true,
        ),
        isFalse,
      );
      // Genuine duplicate page 2 with a next page: continue.
      expect(
        verificationDuplicatePageContinues(
          newCount: 0,
          actualPage: 2,
          targetPage: 2,
          nextUrl: 'https://xojav.tv/categories/jav/3/',
          nextPage: 3,
        ),
        isTrue,
      );
      // Last page: no next, finished.
      expect(
        verificationDuplicatePageContinues(
          newCount: 0,
          actualPage: 5,
          targetPage: 5,
          nextUrl: '',
        ),
        isFalse,
      );
    });

    test('gimyai verification chain', () {
      final gimyai = humanVerificationConfigs['gimyai']!;
      expect(sourceNeedsHumanVerification('gimyai'), isTrue);
      expect(gimyai.categories.map((c) => c.name).toList(), [
        '全部',
        '電視劇',
        '短劇',
        '電影',
        '動漫',
        '綜藝',
        '漫劇',
      ]);
      expect(
        isVerificationCatalogCard(
          '遮天',
          'https://gimyai.tw/detail/123.html',
          cover: 'https://img.example/a.jpg',
        ),
        isTrue,
      );
      expect(
        verificationIsEmbedLine(gimyai, 'https://gimyai.tw/play/123-1-1.html'),
        isTrue,
      );
      // Explore pagination fields.
      expect(
        verificationNextPageUrl(
          gimyai,
          'https://gimyai.tw/explore/2-----------.html',
          2,
        ),
        'https://gimyai.tw/explore/2--------2---.html',
      );
      expect(
        verificationListingPageNumber(
          'https://gimyai.tw/explore/2--------2---.html',
        ),
        2,
      );
      expect(
        verificationSameListing(
          'https://gimyai.tw/explore/2-----------.html',
          'https://gimyai.tw/explore/2--------2---.html',
        ),
        isTrue,
      );
      final groups = verificationGimyaiFilterGroups('電視劇');
      expect(groups.map((g) => g.$1).toList(), ['類型', '地區', '年份', '排序']);
      // Jable/supjav regression: still verification, seeds intact.
      expect(sourceNeedsHumanVerification('jable'), isTrue);
      expect(humanVerificationConfigs['jable']!.categories.first.name, '最新影片');
    });
  });
}
