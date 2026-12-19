import 'package:flutter_test/flutter_test.dart';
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
}
