import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/human_verification.dart';

// Chen 2026-12-23 (iOS): javrate/xo 安全驗證跳不過去 while
// the Windows flow is normal. Chen 2027-01-01 (Android TV,
// #3215 log): ticked the box, 驗證失敗， challenge-cleared
// then post-challenge-nav samePath=true still renderedWorks=0
// for 40 polls, then the site re-challenged (rounds=2).
// Two non-Windows differences strand the human verification:
// the navigation delegate is consulted for subframes and the
// https/http-only allowlist cancelled Turnstile's
// about:srcdoc widget document (Windows has no delegate, so
// nothing cancelled it), and the Windows-Chrome UA string is
// incoherent with the iPhone/Android-TV engine presenting
// it. Native identity is not simulating Windows.
void main() {
  group('non-Windows verification WebView identity', () {
    test('reported sources use the native WKWebView identity on iOS', () {
      for (final sourceId in ['javrate', 'xo']) {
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
          humanVerificationUserAgent,
          reason: sourceId,
        );
      }
    });

    test('reported sources use native identity on Android too', () {
      for (final sourceId in ['javrate', 'xo']) {
        expect(
          verificationWebViewUserAgent(
            sourceId: sourceId,
            isIOS: false,
            isAndroid: true,
          ),
          isNull,
          reason: sourceId,
        );
      }
      // Jable keeps its exact UA on Android.
      expect(
        verificationWebViewUserAgent(
          sourceId: 'jable',
          isIOS: false,
          isAndroid: true,
        ),
        humanVerificationUserAgent,
      );
    });

    test('desktop (Windows) keeps the verified Chromium identity', () {
      for (final sourceId in ['javrate', 'xo', 'jable']) {
        expect(
          verificationWebViewUserAgent(sourceId: sourceId, isIOS: false),
          humanVerificationUserAgent,
          reason: sourceId,
        );
      }
    });
  });

  group('Turnstile subframe documents', () {
    for (final sourceId in ['javrate', 'xo']) {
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
      for (final sourceId in ['javrate', 'xo']) {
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
