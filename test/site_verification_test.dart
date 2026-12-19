import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/site_verification.dart';

void main() {
  group('jable verification allowlist', () {
    test('allows jable subdomains and challenge host', () {
      expect(jableVerificationSite.hostAllowed('jable.tv'), isTrue);
      expect(jableVerificationSite.hostAllowed('www.jable.tv'), isTrue);
      expect(
        jableVerificationSite.hostAllowed('challenges.cloudflare.com'),
        isTrue,
      );
    });

    test('blocks lookalike and unrelated hosts', () {
      expect(
        jableVerificationSite.hostAllowed('jable.tv.evil.example'),
        isFalse,
      );
      expect(jableVerificationSite.hostAllowed('notjable.tv'), isFalse);
      expect(jableVerificationSite.hostAllowed('supjav.com'), isFalse);
      expect(jableVerificationSite.hostAllowed('example.com'), isFalse);
    });
  });

  group('supjav prototype allowlist retained', () {
    test('allows supjav and challenge hosts only', () {
      expect(supjavVerificationSite.hostAllowed('supjav.com'), isTrue);
      expect(supjavVerificationSite.hostAllowed('lk1.supremejav.com'), isTrue);
      expect(
        supjavVerificationSite.hostAllowed('challenges.cloudflare.com'),
        isTrue,
      );
      expect(supjavVerificationSite.hostAllowed('jable.tv'), isFalse);
      expect(
        supjavVerificationSite.hostAllowed('supjav.com.evil.example'),
        isFalse,
      );
    });
  });

  group('clearance detection', () {
    test('requires a non-empty cf_clearance cookie', () {
      expect(cookieHeaderHasClearance('a=1; cf_clearance=xyz; b=2'), isTrue);
      expect(cookieHeaderHasClearance('cf_clearance='), isFalse);
      expect(cookieHeaderHasClearance('a=1'), isFalse);
    });

    test('session round-trips and goes stale after 30 minutes', () {
      final session = SiteVerificationSession(
        cookieHeader: 'cf_clearance=xyz',
        userAgent: 'UA',
        verifiedAt: DateTime.now().subtract(const Duration(minutes: 31)),
      );
      final restored = SiteVerificationSession.fromJson(session.toJson());
      expect(restored, isNotNull);
      expect(restored!.stale, isTrue);
      expect(SiteVerificationSession.fromJson({'cookieHeader': 'a=1'}), isNull);
    });

    test('sites use separate secure-storage keys', () {
      expect(
        jableVerificationSite.storageKey,
        isNot(supjavVerificationSite.storageKey),
      );
    });
  });
}
