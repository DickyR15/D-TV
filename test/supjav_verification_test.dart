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
  });
}
