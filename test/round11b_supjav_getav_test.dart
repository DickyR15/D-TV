import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';

// Round11-B (Chen): supjav playback looped at
// 正在解析播放串流 and some posters missing; GetAV 無碼
// some posters still missing (fewer than before).
// supjav audit: no stage loops forever, but detail +
// resolve + per-line challenge extensions stacked for
// minutes with a frozen status. One whole-play deadline,
// one verification extension, exhausted-SERVER skipping
// and per-SERVER progress now bound it; failure is formal.
// Generic shapes only, no work identifiers.
void main() {
  group('supjav whole-play bound', () {
    test('total remaining counts detail time, one extension', () {
      expect(
        verificationSupjavTotalRemainingMs(
          elapsedMs: 30000,
          challengeExtensionGranted: false,
        ),
        verificationSupjavTotalBudgetMs - 30000,
      );
      expect(
        verificationSupjavTotalRemainingMs(
          elapsedMs: verificationSupjavTotalBudgetMs,
          challengeExtensionGranted: false,
        ),
        0,
      );
      // Granted extension adds exactly one challenge budget.
      expect(
        verificationSupjavTotalRemainingMs(
          elapsedMs: verificationSupjavTotalBudgetMs,
          challengeExtensionGranted: true,
        ),
        verificationSupjavChallengeBudgetMs,
      );
      expect(
        verificationSupjavTotalRemainingMs(
          elapsedMs:
              verificationSupjavTotalBudgetMs +
              verificationSupjavChallengeBudgetMs +
              1,
          challengeExtensionGranted: true,
        ),
        lessThan(0),
      );
    });

    test('exhausted or fully-tried SERVER lines skip, ambient never', () {
      expect(
        verificationSupjavLineSkipped(
          server: 'EVS',
          linesTriedForServer: 1,
          providerLandedNoStream: true,
        ),
        isTrue,
      );
      expect(
        verificationSupjavLineSkipped(
          server: 'EVS',
          linesTriedForServer: verificationSupjavMaxLinesPerServer,
          providerLandedNoStream: false,
        ),
        isTrue,
      );
      expect(
        verificationSupjavLineSkipped(
          server: 'EVS',
          linesTriedForServer: 2,
          providerLandedNoStream: false,
        ),
        isFalse,
      );
      expect(
        verificationSupjavLineSkipped(
          server: '',
          linesTriedForServer: 99,
          providerLandedNoStream: true,
        ),
        isFalse,
      );
    });

    test('only landed no-stream exhausts; nested/challenge do not', () {
      for (final result in ['timeout', 'line-timeout', 'no-stream']) {
        expect(
          verificationSupjavProviderLandedNoStream(
            providerLanded: true,
            result: result,
          ),
          isTrue,
        );
      }
      for (final result in ['nested', 'challenge', 'hijack', 'redirect']) {
        expect(
          verificationSupjavProviderLandedNoStream(
            providerLanded: true,
            result: result,
          ),
          isFalse,
        );
      }
      expect(
        verificationSupjavProviderLandedNoStream(
          providerLanded: false,
          result: 'timeout',
        ),
        isFalse,
      );
    });
  });

  group('supjav/GetAV posters', () {
    test('supjav poster wait bounded, Jable untouched', () {
      expect(
        verificationSupjavPosterWait(
          sourceId: 'supjav',
          itemCount: 20,
          withCover: 15,
          waits: 0,
        ),
        isTrue,
      );
      expect(
        verificationSupjavPosterWait(
          sourceId: 'supjav',
          itemCount: 20,
          withCover: 19,
          waits: 0,
        ),
        isFalse,
      );
      expect(
        verificationSupjavPosterWait(
          sourceId: 'supjav',
          itemCount: 20,
          withCover: 0,
          waits: 6,
        ),
        isFalse,
      );
      expect(
        verificationSupjavPosterWait(
          sourceId: 'jable',
          itemCount: 20,
          withCover: 0,
          waits: 0,
        ),
        isFalse,
      );
    });

    test('placeholder filter is token-scoped, real posters survive', () {
      final covers = verificationCoverCandidates(
        [
          // Hash/file tokens merely containing a marker
          // substring are real posters.
          'https://img.example/catalogo.jpg',
          'https://img.example/flagship-cover.jpg',
          'https://img.example/blanket.jpg',
          // Marker as its own token is placeholder art.
          'https://img.example/logo.png',
          'https://img.example/placeholder.jpg',
          'https://img.example/no-image.jpg',
          'https://img.example/loading.gif',
          'https://img.example/cover.svg',
        ],
        'https://supjav.com/zh/',
        tokenScopedPlaceholder: true,
      );
      // Default (Jable/other sources) keeps the shipped
      // substring rule exactly.
      expect(
        verificationCoverCandidates([
          'https://img.example/catalogo.jpg',
        ], 'https://jable.tv/'),
        isEmpty,
      );
      expect(covers, [
        'https://img.example/catalogo.jpg',
        'https://img.example/flagship-cover.jpg',
        'https://img.example/blanket.jpg',
      ]);
    });

    test('extraction shapes: RSC object values, fields, capture', () {
      final script = verificationExtractCardsScript;
      // GetAV local-cover field variants + object value
      // whose address key is not first.
      expect(script, contains('localCover'));
      expect(script, contains('posterImage'));
      expect(script, contains(r'(?:[^{}]|\{[^{}]*\}){0,160}?'));
      // Rendered capture covers supjav too, container-bound.
      expect(script, contains('capturedPosters'));
      expect(script, contains('supjav'));
      expect(script, contains('containerOf(a)'));
      // Remaining lazy shapes.
      expect(script, contains('data-lazy-srcset'));
      expect(script, contains('noscript'));
      expect(script, contains('getComputedStyle'));
    });
  });
}
