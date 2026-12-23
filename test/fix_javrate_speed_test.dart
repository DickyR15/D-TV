import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';

// javrate plays on Chen's device; this round only shortens
// the resolve. Semantics pinned here: signed-first, bound
// capture inside the grace still wins, no player line =
// full hold, ad/identity gates untouched, probe acceptance
// set unchanged (only candidate order under renewal).
void main() {
  group('javrate resolve speed', () {
    test('hold ends early only with player line after grace', () {
      bool early({
        String sourceId = 'javrate',
        int polls = verificationJavrateHoldGracePolls,
        bool bound = false,
        bool hasPlayerLine = true,
      }) => verificationJavrateHoldEarlyResolve(
        sourceId: sourceId,
        activationWaitPolls: polls,
        bound: bound,
        hasPlayerLine: hasPlayerLine,
      );
      // Grace not yet spent: bound capture may still arrive.
      expect(early(polls: 0), isFalse);
      expect(early(polls: verificationJavrateHoldGracePolls - 1), isFalse);
      expect(early(), isTrue);
      expect(early(polls: verificationJavrateHoldPolls - 1), isTrue);
      // No player line: the full hold still runs.
      expect(early(hasPlayerLine: false), isFalse);
      // Bound capture already won; other sources untouched.
      expect(early(bound: true), isFalse);
      expect(early(sourceId: 'getav'), isFalse);
      expect(early(sourceId: 'supjav'), isFalse);
    });

    test('hold pending mirrors early resolve, defaults unchanged', () {
      bool pending({int polls = 3, bool hasPlayerLine = false}) =>
          verificationJavrateHoldPending(
            sourceId: 'javrate',
            activationWaitPolls: polls,
            bound: false,
            hasPlayerLine: hasPlayerLine,
          );
      // Pre-existing behavior without a player line.
      expect(pending(polls: 0), isTrue);
      expect(pending(polls: 19), isTrue);
      expect(pending(polls: 20), isFalse);
      // With a player line the hold stops owing polls at
      // the grace, so collection cannot stable-wait past it.
      expect(pending(polls: 2, hasPlayerLine: true), isTrue);
      expect(pending(polls: 3, hasPlayerLine: true), isFalse);
      expect(pending(polls: 19, hasPlayerLine: true), isFalse);
    });

    test('quantified hold saving at the shipped poll interval', () {
      // Detail collection polls every verificationDetailPollMs
      // plus one extraction per poll. Ending the hold at the
      // grace instead of expiry skips this many polls when a
      // player line is collected and no bound capture lands
      // inside the grace; extraction time saved is on top.
      final skippedPolls =
          verificationJavrateHoldPolls - verificationJavrateHoldGracePolls;
      expect(skippedPolls, 17);
      expect(skippedPolls * verificationDetailPollMs, 5950);
    });

    test('fetch-parse poll halved for javrate, window unchanged', () {
      expect(verificationFetchParsePollMs('javrate'), 100);
      expect(verificationFetchParsePollMs('supjav'), 200);
      expect(verificationFetchParsePollMs('getav'), 200);
      // Attempt cap scales inversely: same total wait window.
      int windowMs(String sourceId) =>
          40 *
          200 ~/
          verificationFetchParsePollMs(sourceId) *
          verificationFetchParsePollMs(sourceId);
      expect(windowMs('javrate'), windowMs('supjav'));
    });

    test('probe candidates: propagated first only under renewal', () {
      const bare = 'https://cdn.example/seg1.ts';
      const propagated = 'https://cdn.example/seg1.ts?token=t&expires=1';
      // Renewable session plays through the proxy either
      // way: skip the known-403 bare request, keep it as
      // the 401/403 fallback (same acceptance set).
      expect(
        verificationJavrateProbeCandidates(
          renewable: true,
          url: bare,
          propagated: propagated,
        ),
        [propagated, bare],
      );
      // No renewal: bare first, so a directly playable
      // stream still plays direct; propagated is fallback.
      expect(
        verificationJavrateProbeCandidates(
          renewable: false,
          url: bare,
          propagated: propagated,
        ),
        [bare, propagated],
      );
      // No query to propagate: exactly one request, as before.
      expect(
        verificationJavrateProbeCandidates(
          renewable: true,
          url: bare,
          propagated: bare,
        ),
        [bare],
      );
      expect(
        verificationJavrateProbeCandidates(
          renewable: false,
          url: bare,
          propagated: bare,
        ),
        [bare],
      );
    });

    test('load-wait caps bound javrate only, stages named', () {
      expect(verificationResolveLoadCapMs('javrate', 'detail'), 8000);
      expect(verificationResolveLoadCapMs('javrate', 'catalog'), 8000);
      expect(verificationResolveLoadCapMs('javrate', 'same-origin'), 3000);
      expect(verificationResolveLoadCapMs('javrate', 'navigate'), 3000);
      expect(verificationResolveLoadCapMs('javrate', 'fetch'), isNull);
      // Every other source keeps its exact previous flow.
      for (final source in ['supjav', 'jable', 'getav', 'xo']) {
        expect(verificationResolveLoadCapMs(source, 'detail'), isNull);
        expect(verificationResolveLoadCapMs(source, 'navigate'), isNull);
      }
    });

    test('detail collect ends early only settled+stable+player line', () {
      bool done({
        String sourceId = 'javrate',
        int effective = 3,
        int stable = 2,
        int settled = 1,
        bool player = true,
        bool hold = false,
      }) => verificationJavrateDetailCollectDone(
        sourceId: sourceId,
        effectivePolls: effective,
        stablePolls: stable,
        settledPolls: settled,
        hasPlayerLine: player,
        holdPending: hold,
      );
      expect(done(), isTrue);
      expect(done(effective: 2), isFalse);
      expect(done(stable: 1), isFalse);
      expect(done(settled: 0), isFalse);
      // No player line / hold still owed: full collection.
      expect(done(player: false), isFalse);
      expect(done(hold: true), isFalse);
      expect(done(sourceId: 'jable'), isFalse);
      expect(done(sourceId: 'supjav'), isFalse);
      // Saving vs the generic stable break (6 polls):
      // up to 3 polls at 350ms, extractions on top.
      expect((6 - 3) * verificationDetailPollMs, 1050);
    });

    test('stage extract grid halved for javrate, others exact', () {
      expect(
        [for (var t = 0; t < 8; t++) verificationStageExtractDue('javrate', t)],
        [false, true, false, true, false, true, false, true],
      );
      for (final source in ['supjav', 'jable', 'getav']) {
        expect(
          [for (var t = 0; t < 8; t++) verificationStageExtractDue(source, t)],
          [false, false, false, true, false, false, false, true],
        );
      }
    });

    test('fetch-parse first stash check immediate for javrate', () {
      expect(verificationFetchParsePollDelayMs('javrate', 0), 0);
      expect(verificationFetchParsePollDelayMs('javrate', 1), 100);
      expect(verificationFetchParsePollDelayMs('supjav', 0), 200);
      expect(verificationFetchParsePollDelayMs('jable', 0), 200);
    });

    test('return-to-catalog poll sooner, same total window', () {
      final javrate = verificationReturnToSourcePoll('javrate');
      final other = verificationReturnToSourcePoll('getav');
      expect(javrate.delayMs, 150);
      expect(other, (delayMs: 500, attempts: 16));
      // Same ~8s window; only detection granularity moves.
      expect(javrate.delayMs * javrate.attempts, greaterThanOrEqualTo(8000));
      expect(other.delayMs * other.attempts, 8000);
    });

    test('signed priority and ad rejection unchanged', () {
      // The speed round must not reopen ambient/ad streams:
      // named signed addresses still win alone, and ad
      // shapes are still rejected outright.
      final signed = verificationJavrateSignedStreams([
        'https://cdn.example/list.m3u8?token=t&amp;expires=9',
      ], 'https://player.example/player/v2?payload=x');
      expect(signed, ['https://cdn.example/list.m3u8?token=t&expires=9']);
      expect(
        verificationJavrateStreamRejected(
          'https://ads.example/banner/preview.mp4',
        ),
        isTrue,
      );
      expect(verificationJavrateHoldExpiry(hasLines: true), 'resolve-lines');
      expect(verificationJavrateHoldExpiry(hasLines: false), 'probe-held');
    });
  });
}
