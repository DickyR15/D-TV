import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

// Chen 2026-12-23 (iOS, run 51188686346): supjav/javrate/xo
// 安全驗證跳不過去 on iOS while the Windows flow is normal.
// Two iOS-only differences stranded the human verification:
// WKWebView consults the navigation delegate for subframes and
// the https/http-only allowlist cancelled Turnstile's
// about:srcdoc widget document (Windows has no delegate, so
// nothing cancelled it), and the Windows-Chrome UA string is
// incoherent with the iPhone WebKit engine presenting it.
void main() {
  group('iOS verification WebView identity', () {
    test('reported sources use the native WKWebView identity on iOS', () {
      for (final sourceId in ['supjav', 'javrate', 'xo']) {
        expect(
          verificationWebViewUserAgent(sourceId: sourceId, isIOS: true),
          isNull,
          reason: sourceId,
        );
      }
    });

    test('Jable and other sources keep their exact UA on iOS', () {
      for (final sourceId in ['jable', 'getav', 'ppnix', 'gimyai', '5lxtv']) {
        expect(
          verificationWebViewUserAgent(sourceId: sourceId, isIOS: true),
          supjavVerificationUserAgent,
          reason: sourceId,
        );
      }
    });

    test('non-iOS keeps the verified Chromium identity for all', () {
      for (final sourceId in ['supjav', 'javrate', 'xo', 'jable']) {
        expect(
          verificationWebViewUserAgent(sourceId: sourceId, isIOS: false),
          supjavVerificationUserAgent,
          reason: sourceId,
        );
      }
    });
  });

  group('Turnstile subframe documents', () {
    for (final sourceId in ['supjav', 'javrate', 'xo']) {
      final config = humanVerificationConfigs[sourceId]!;

      test('$sourceId: about:srcdoc loads only as a challenge subframe', () {
        // Default (main frame / other platforms / Jable): blocked,
        // exactly as before.
        expect(verificationNavigationAllowed(config, 'about:srcdoc'), isFalse);
        expect(
          verificationNavigationAllowed(
            config,
            'about:srcdoc',
            allowChallengeSubframeDocuments: true,
          ),
          isTrue,
        );
        expect(verificationNavigationAllowed(config, 'about:blank'), isTrue);
      });

      test('$sourceId: the allowance widens nothing else', () {
        for (final url in [
          'javascript:alert(1)',
          'data:text/html,<p>x</p>',
          'about:config',
          'https://upload18.to/login',
          'https://example.com/',
        ]) {
          expect(
            verificationNavigationAllowed(
              config,
              url,
              allowChallengeSubframeDocuments: true,
            ),
            isFalse,
            reason: url,
          );
        }
        // The challenge host itself stays allowlisted.
        expect(
          verificationNavigationAllowed(
            config,
            'https://challenges.cloudflare.com/cdn-cgi/challenge-platform/x',
          ),
          isTrue,
        );
      });
    }

    test('guard never blanks a srcdoc widget frame (Jable unchanged)', () {
      for (final sourceId in ['supjav', 'javrate', 'xo']) {
        final script = verificationGuardScript(
          humanVerificationConfigs[sourceId]!,
        );
        expect(
          script,
          contains('const dtvClickPass = true;'),
          reason: sourceId,
        );
        expect(
          script,
          contains("dtvClickPass && f.hasAttribute('srcdoc')"),
          reason: sourceId,
        );
      }
      final jable = verificationGuardScript(humanVerificationConfigs['jable']!);
      expect(jable, contains('const dtvClickPass = false;'));
    });
  });

  group('verification completion auto-loads the catalog', () {
    test('challenge waits for the user, works enter immediately', () {
      expect(
        verificationCatalogEntryDecision(
          challenge: true,
          itemCount: 0,
          emptyPolls: 99,
        ),
        VerificationCatalogEntry.challenge,
      );
      expect(
        verificationCatalogEntryDecision(
          challenge: false,
          itemCount: 12,
          emptyPolls: 0,
        ),
        VerificationCatalogEntry.enter,
      );
    });
  });
}
