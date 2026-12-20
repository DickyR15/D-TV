import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/catalog_browser.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';
import 'package:hgtv/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fixtures.dart';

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
      expect(script, contains("credentials: 'include'"));
      expect(script, contains('__dtvFetchResult'));
      expect(script, contains('finalUrl'));
      // No navigation is triggered by the fetch-parse script.
      expect(script, isNot(contains('location.href =')));
      expect(script, isNot(contains('location.assign')));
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
      // Chen 2026-12-20: only 全部/最新; the source-name chip showed
      // the same catalog and was removed.
      expect(config.categories.map((category) => category.name).toList(), [
        '全部',
        '最新',
      ]);
      expect(
        humanVerificationConfigs['supjav']!.categories
            .map((category) => category.name)
            .toList(),
        ['全部', '最新'],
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
      expect(supjav.detailUrl('abc-123'), 'https://supjav.blog/abc-123');
      expect(supjav.detailUrl('/abc-123'), 'https://supjav.blog/abc-123');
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

    test('alternate supjav detail host maps both ways', () {
      expect(
        verificationAlternateDetailUrl(
          config,
          'https://supjav.com/zh/video/abc-123',
        ),
        'https://supjav.blog/video/abc-123',
      );
      expect(
        verificationAlternateDetailUrl(
          config,
          'https://supjav.blog/video/abc-123',
        ),
        'https://supjav.com/zh/video/abc-123',
      );
      expect(
        verificationAlternateDetailUrl(
          humanVerificationConfigs['jable']!,
          'https://jable.tv/videos/abc-123/',
        ),
        isNull,
      );
    });
  });

  group('embedded catalog on the browse page', () {
    testWidgets('chips are 全部/最新 and play returns to the grid', (tester) async {
      SharedPreferences.setMockInitialValues({});
      final preferences = await SharedPreferences.getInstance();
      VerificationCard? played;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: HumanVerificationCatalogView(
              repository: FixtureRepository(),
              store: testStore(preferences),
              sourceId: 'supjav',
              debugInitialCards: const [
                VerificationCard(
                  'ABC-123 測試作品',
                  'https://supjav.com/zh/video/abc-123',
                  '',
                  duration: '1:23:45',
                ),
              ],
              debugOnPlay: (card) => played = card,
            ),
          ),
        ),
      );
      await tester.pump();
      expect(find.text('全部'), findsOneWidget);
      expect(find.text('最新'), findsOneWidget);
      expect(find.text('SupJav'), findsNothing);
      // Same DTV catalog card as other sources: DramaTile with the
      // duration as poster badge and the source as subtitle, never
      // the duration as title (Chen 2026-12-20 Jable regression).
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
      await tester.tap(find.byType(DramaTile));
      await tester.pump();
      expect(played?.title, 'ABC-123 測試作品');
      // Returning from playback lands on the same catalog grid.
      expect(find.byType(DramaTile), findsOneWidget);
      expect(find.text('全部'), findsOneWidget);
    });
  });
}
