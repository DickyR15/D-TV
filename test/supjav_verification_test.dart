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
      expect(script, isNot(contains('upload18')));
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
      // Source-scoped: another source's same-named chip is untouched
      // (ddys now has its own fixed-menu allowlist in catalog_browser).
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
      // Guard never posts ad embeds; Dart scan drops them too.
      final script = verificationGuardScript(config);
      expect(script, contains('mayzaent|pinkyplayground|mnaspm'));
      expect(script, contains("post('embed'"));
      expect(
        verificationEmbedUrlsIn(
          '<iframe src="https://go.mnaspm.com/embed/9"></iframe>'
          '<iframe src="https://playrandom.click/embed/aaa"></iframe>',
        ),
        ['https://playrandom.click/embed/aaa'],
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
    }) => verificationGuardAccepts(
      kind: kind,
      origin: origin,
      pageHost: pageHost,
      pagePath: pagePath,
      stage: stage,
      detailUrl: detailUrl,
      embedHost: embedHost,
      messageGeneration: messageGeneration,
      resolveGeneration: resolveGeneration,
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
  });
}
