import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/diary_service.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

// Chen 2026-12-22 23:00 log: the supjav resolve stages were
// gone entirely — a same-second MPV/Recovery flood (122x the
// same lines) evicted them from the 500-entry diary, so the
// timeout could not be stage-discriminated. Code audit vs
// reference structure (javbrowser / CatVod csp_Supjav /
// UAV-Downloader, facts only) found the remaining breaks:
// 1. Landing on the supremejav jump page counted as provider
//    landing, closing the provider-redirect window before
//    the cross-zone hop and burning play-icon attempts on
//    the interstitial.
// 2. EVS master.txt / Streamtape get_video stream shapes
//    carry no media extension and were never captured.
void main() {
  const token = 'a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6';
  const cLine = 'https://lk1.supremejav.com/supjav.php?c=$token';
  const lLine = 'https://lk1.supremejav.com/supjav.php?l=$token';

  group('round8 supjav provider landing', () {
    test('jump page landing is not provider landing', () {
      expect(
        verificationSupjavProviderLanded(
          embed: cLine,
          landedHost: 'lk1.supremejav.com',
        ),
        isFalse,
      );
      expect(
        verificationSupjavProviderLanded(
          embed: lLine,
          landedHost: 'lk1.supremejav.com',
        ),
        isFalse,
      );
      // Cross-zone provider host: landed.
      expect(
        verificationSupjavProviderLanded(
          embed: cLine,
          landedHost: 'provider.example',
        ),
        isTrue,
      );
      expect(
        verificationSupjavProviderLanded(embed: cLine, landedHost: ''),
        isFalse,
      );
    });

    test('non-jump embed line lands on its own host', () {
      expect(
        verificationSupjavProviderLanded(
          embed: 'https://provider.example/e/abc',
          landedHost: 'provider.example',
        ),
        isTrue,
      );
      expect(
        verificationSupjavProviderLanded(
          embed: 'https://provider.example/e/abc',
          landedHost: 'other.example',
        ),
        isFalse,
      );
    });

    test('hop 0 stays open after interstitial, closes on provider', () {
      bool hop({required bool landed}) => verificationSupjavProviderRedirect(
        sourceId: 'supjav',
        stage: 'navigate',
        parentKnownOrAuthorized: true,
        candidateHost: 'provider.example',
        hopsUsed: 0,
        elapsedSinceLineLoadMs: 2000,
        landed: landed,
      );
      // Interstitial seen first: landed=false, hop authorized.
      expect(
        hop(
          landed: verificationSupjavProviderLanded(
            embed: cLine,
            landedHost: 'lk1.supremejav.com',
          ),
        ),
        isTrue,
      );
      // Provider already landed: a later off-zone hop is a hijack.
      expect(
        hop(
          landed: verificationSupjavProviderLanded(
            embed: cLine,
            landedHost: 'provider.example',
          ),
        ),
        isFalse,
      );
    });
  });

  group('round8 supjav provider stream shapes', () {
    const masterTxt = 'https://cdn.example/v/abc/master.txt?token=x';
    const getVideo = 'https://provider.example/get_video?id=abc&exp=1';

    test('shape predicate is narrow', () {
      expect(verificationIsSupjavProviderStreamUrl(masterTxt), isTrue);
      expect(verificationIsSupjavProviderStreamUrl(getVideo), isTrue);
      expect(
        verificationIsSupjavProviderStreamUrl(
          'https://cdn.example/v/abc/playlist.txt',
        ),
        isFalse,
      );
      expect(
        verificationIsSupjavProviderStreamUrl(
          'https://cdn.example/master.txt/extra',
        ),
        isFalse,
      );
      expect(
        verificationIsSupjavProviderStreamUrl(
          'https://provider.example/get_video2?id=abc',
        ),
        isFalse,
      );
    });

    test('text scan finds both shapes and keeps m3u8', () {
      final found = verificationStreamUrlsIn(
        'a "$masterTxt" b "$getVideo" '
        'c "https://cdn.example/x/index.m3u8?y=1"',
      );
      expect(found, contains(masterTxt));
      expect(found, contains(getVideo));
      expect(found, contains('https://cdn.example/x/index.m3u8?y=1'));
    });

    test('handler accepts shapes only inside supjav resolve', () {
      for (final url in [masterTxt, getVideo]) {
        expect(
          verificationHandlerStreamAccepted(
            sourceId: 'supjav',
            origin: 'dom',
            url: url,
          ),
          isTrue,
        );
        // Jable and every other source: exact old behaviour.
        for (final source in ['jable', 'getav', 'xo']) {
          expect(
            verificationHandlerStreamAccepted(
              sourceId: source,
              origin: 'dom',
              url: url,
            ),
            isFalse,
          );
        }
      }
      // Plain m3u8 still accepted everywhere it was.
      expect(
        verificationHandlerStreamAccepted(
          sourceId: 'jable',
          origin: 'dom',
          url: 'https://cdn.example/x/index.m3u8',
        ),
        isTrue,
      );
    });

    test('guard scan is source-gated, extract names the shapes', () {
      final supjavGuard = verificationGuardScript(
        humanVerificationConfigs['supjav']!,
      );
      expect(supjavGuard, contains("dtvProviderShapes = true"));
      expect(supjavGuard, contains('master'));
      expect(supjavGuard, contains('get_video'));
      final jableGuard = verificationGuardScript(
        humanVerificationConfigs['jable']!,
      );
      // Same script body; the gate keeps Jable on the old regex.
      expect(jableGuard, contains("dtvProviderShapes = false"));
      expect(jableGuard, isNot(contains('supjav')));
      expect(verificationExtractStreamScript, contains('master'));
      expect(verificationExtractStreamScript, contains('get_video'));
    });
  });

  group('round8 diary repeat collapse', () {
    setUp(() async {
      await DiaryService.clear();
    });

    test('identical flood cannot evict resolve stages', () {
      DiaryService.add('[VerifyResolve] embed-start embed=0');
      for (var i = 0; i < 600; i++) {
        DiaryService.add('[MPV] level=error text=Failed to open');
      }
      DiaryService.add('[VerifyResolve] resolve-failed embeds=9');
      final entries = DiaryService.entries;
      expect(entries.length, lessThan(20));
      expect(entries.any((e) => e.contains('embed-start')), isTrue);
      expect(entries.any((e) => e.contains('resolve-failed')), isTrue);
      expect(entries.any((e) => e.contains('suppressed_repeats=597')), isTrue);
    });

    test('distinct messages are never collapsed', () {
      for (var i = 0; i < 10; i++) {
        DiaryService.add('[VerifyResolve] stage=$i');
      }
      expect(DiaryService.entries.length, 10);
    });
  });
}
