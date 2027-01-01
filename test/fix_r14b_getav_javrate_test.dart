// R14-B: GetAV poster byte backfill truncated by catalog
// finalization + javrate Windows fetch-parse deadline not
// enforced. Generic shapes only.
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';

void main() {
  group('getav capFetch pending wait', () {
    test('waits only for getav, only while pending, bounded', () {
      expect(
        verificationGetavCapFetchWait(
          sourceId: 'getav',
          pending: 40,
          waits: 0,
          maxWaits: 8,
        ),
        isTrue,
      );
      expect(
        verificationGetavCapFetchWait(
          sourceId: 'getav',
          pending: 1,
          waits: 7,
          maxWaits: 8,
        ),
        isTrue,
      );
      // Bound reached: accept as-is, never wait indefinitely.
      expect(
        verificationGetavCapFetchWait(
          sourceId: 'getav',
          pending: 40,
          waits: 8,
          maxWaits: 8,
        ),
        isFalse,
      );
      // Nothing pending: no wait.
      expect(
        verificationGetavCapFetchWait(
          sourceId: 'getav',
          pending: 0,
          waits: 0,
          maxWaits: 8,
        ),
        isFalse,
      );
      // Jable/shise acceptance untouched.
      for (final source in ['jable', 'shise', 'javrate', 'xo']) {
        expect(
          verificationGetavCapFetchWait(
            sourceId: source,
            pending: 40,
            waits: 0,
            maxWaits: 8,
          ),
          isFalse,
        );
      }
    });

    test('pending count reads from posterDiag only', () {
      expect(
        verificationCapFetchPending({
          'posterDiag': {'capFetchPending': 17},
        }),
        17,
      );
      expect(verificationCapFetchPending({'posterDiag': {}}), 0);
      expect(verificationCapFetchPending({}), 0);
      expect(verificationCapFetchPending(null), 0);
    });

    test('extraction counts pending apart from failed, with reasons', () {
      final script = verificationExtractCardsScript;
      expect(script, contains('capFetchPending'));
      expect(script, contains('hit.pending'));
      for (final field in [
        'capFetchFailHttp',
        'capFetchFailType',
        'capFetchFailSize',
        'capFetchFailBitmap',
        'capFetchFailEncode',
      ]) {
        expect(script, contains(field), reason: field);
      }
      // Failure layer rides the stash entry, not just a count.
      expect(script, contains('reason: lastReason'));
    });

    test('capFetch tries first site-host cover at limited concurrency', () {
      final script = verificationExtractCardsScript;
      // Iterates candidates for a site-hosted cover instead of
      // covers[0] only.
      expect(script, contains('for (const candidate of (card.covers'));
      expect(script, isNot(contains("(card.covers || [])[0]")));
      // Concurrency pool bounded at 12.
      expect(script, contains('fetchState.active < 12'));
      expect(script, contains('__dtvPosterFetchState'));
    });

    test('bitmap decode falls back to blob URL image', () {
      final script = verificationExtractCardsScript;
      expect(script, contains('createImageBitmap'));
      expect(script, contains('URL.createObjectURL'));
      expect(script, contains('new Image()'));
      expect(script, contains('URL.revokeObjectURL'));
    });

    test('dedupe merge carries coverDataSrc with the bytes', () {
      expect(
        verificationExtractCardsScript,
        contains('prev.coverDataSrc = card.coverDataSrc'),
      );
    });

    test('binding drop counts name data and cover losses', () {
      final data = '/9j/${'A' * 2000}';
      final before = [
        VerificationCard(
          '作品A',
          'https://getav.net/zh-TW/videos/aaa-111',
          'https://img.example/shared.jpg',
          coverData: data,
          coverDataSrc: 'https://img.example/shared.jpg',
        ),
        const VerificationCard(
          '作品B',
          'https://getav.net/zh-TW/videos/bbb-222',
          'https://img.example/shared.jpg',
        ),
        VerificationCard(
          '作品C',
          'https://getav.net/zh-TW/videos/ccc-333',
          'https://getav.net/cover?f=ccc',
          coverData: '/9j/${'C' * 2000}',
          coverDataSrc: 'https://getav.net/cover?f=ccc',
        ),
      ];
      final after = verificationBindSharedCovers(before);
      final drops = verificationBindingDropCounts(before, after);
      // A: shared primary rejected and its capture depicted
      // it, so both cover and bytes drop. B: cover only.
      // C: untouched.
      expect(drops.droppedData, 1);
      expect(drops.droppedCover, 2);
      expect(after[2].coverData, '/9j/${'C' * 2000}');
    });
  });

  group('javrate windows fetch-parse deadline', () {
    test('windows window is ~1.2s, other platforms untouched', () {
      expect(verificationFetchParseDeadlineMs('javrate', true), 1200);
      expect(verificationFetchParseDeadlineMs('javrate', false), 0);
      expect(verificationFetchParseDeadlineMs('getav', true), 0);
      expect(verificationFetchParseDeadlineMs('jable', true), 0);
    });

    test('extract timeout takes the remaining deadline budget', () {
      expect(
        verificationFetchParseExtractTimeoutMs(deadlineMs: 1200, elapsedMs: 0),
        1200,
      );
      expect(
        verificationFetchParseExtractTimeoutMs(
          deadlineMs: 1200,
          elapsedMs: 900,
        ),
        300,
      );
      // Past the deadline: clamped, caller breaks out.
      expect(
        verificationFetchParseExtractTimeoutMs(
          deadlineMs: 1200,
          elapsedMs: 5000,
        ),
        1,
      );
      // No deadline: shipped 6s extract exactly.
      expect(
        verificationFetchParseExtractTimeoutMs(deadlineMs: 0, elapsedMs: 900),
        6000,
      );
    });

    test('fetch-parse script wires a real AbortController', () {
      final script = verificationFetchParseScript(
        'https://player.example/embed/1',
        abortAfterMs: 1200,
      );
      expect(script, contains('const dtvAbortAfterMs = 1200;'));
      expect(script, contains('new AbortController()'));
      expect(script, contains('setTimeout(() => dtvCtl.abort()'));
      expect(script, contains('signal: dtvSignal'));
      expect(script, isNot(contains('dtvSignal = undefined;')));
      // The authField RegExp strings must not collapse into
      // the syntax-error shape that killed the whole script
      // (stash never set, every poll timed out).
      expect(script, contains('authField'));
      expect(script, isNot(contains("'[\"']?'")));
      // Default (no deadline) never aborts.
      final plain = verificationFetchParseScript(
        'https://player.example/embed/1',
      );
      expect(plain, contains('const dtvAbortAfterMs = 0;'));
    });

    test('navigate embed JS timeout is short for javrate only', () {
      expect(verificationNavigateEmbedJsTimeoutMs('javrate'), 800);
      expect(verificationNavigateEmbedJsTimeoutMs('getav'), 6000);
      expect(verificationNavigateEmbedJsTimeoutMs('jable'), 6000);
      expect(verificationNavigateEmbedJsTimeoutMs('shise'), 6000);
    });
  });
}
