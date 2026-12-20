import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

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
      expect(config.categories.map((category) => category.name).toList(), [
        '最新',
        '熱門',
        '中文字幕',
        '無碼',
      ]);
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
}
