import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';

// Chen 2026-12-24 (supjav re-added): playback repeated
// 解析播放串流 in a loop. Discrimination: no stage was
// literally unbounded, but one SERVER was re-run through
// its equivalent ?c=/provider/?l= shapes, ambient lines
// were exempt from every skip rule, the status denominator
// grew as nested lines joined the queue, detail collection
// sat on a frozen status, and the whole-play deadline was
// only consulted between lines (a flickering challenge
// reset the detail clocks). Bounded parse now: one attempt
// per SERVER (strict chain progression only), ambient cap,
// total deadline inside every stage loop, progress status
// naming the SERVER ordinal and the previous failure, and
// a formal failure with an explicit manual retry. Generic
// shapes only, no work identifiers.
void main() {
  group('one attempt per SERVER', () {
    bool skipped({
      String server = 'EVS',
      int tried = 1,
      int? minRank = 1,
      int rank = 1,
      bool landedNoStream = false,
      int ambientTried = 0,
    }) => verificationSupjavServerLineSkipped(
      server: server,
      linesTriedForServer: tried,
      minTriedStageRank: minRank,
      stageRank: rank,
      providerLandedNoStream: landedNoStream,
      ambientLinesTried: ambientTried,
    );

    test('equivalent and regressing shapes never retry', () {
      // Second ?c= after a ?c= attempt.
      expect(skipped(rank: 1), isTrue);
      // ?l= declaration after the direct ?c= jump failed.
      expect(skipped(rank: 2), isTrue);
      // Second provider page after a provider attempt.
      expect(skipped(minRank: 0, rank: 0), isTrue);
      // ?c= after the provider page already ran.
      expect(skipped(minRank: 0, rank: 1), isTrue);
    });

    test('strict chain progression continues the same attempt', () {
      // ?l= (2) declares its ?c= jump (1).
      expect(skipped(minRank: 2, rank: 1), isFalse);
      // ?c= (1) lands on the provider page (0).
      expect(skipped(minRank: 1, rank: 0), isFalse);
      // First line of a SERVER always runs.
      expect(skipped(tried: 0, minRank: null, rank: 2), isFalse);
    });

    test('chain cap and landed-no-stream exhaust the SERVER', () {
      expect(
        skipped(
          tried: verificationSupjavMaxLinesPerServer,
          minRank: 2,
          rank: 0,
        ),
        isTrue,
      );
      expect(skipped(minRank: 2, rank: 0, landedNoStream: true), isTrue);
    });

    test('ambient lines are capped, not exempt', () {
      expect(
        skipped(server: '', tried: 0, minRank: null, ambientTried: 0),
        isFalse,
      );
      expect(
        skipped(
          server: '',
          tried: 0,
          minRank: null,
          ambientTried: verificationSupjavMaxAmbientLines,
        ),
        isTrue,
      );
    });

    test('prune drops ?l= only when its ?c= jump is queued', () {
      const jump = 'https://lk1.supremejav.com/supjav.php?c=abc';
      const decl = 'https://lk1.supremejav.com/supjav.php?l=xyz';
      const otherDecl = 'https://lk1.supremejav.com/supjav.php?l=zzz';
      const ambient = 'https://player.example/embed/1';
      final lines = [decl, jump, otherDecl, ambient];
      final servers = {decl: 'EVS', jump: 'EVS', otherDecl: 'VAS'};
      expect(
        verificationSupjavPruneEquivalentLines(lines, servers),
        [jump, otherDecl, ambient],
      );
      // No jump anywhere: nothing is pruned.
      expect(
        verificationSupjavPruneEquivalentLines([decl, ambient], {
          decl: 'EVS',
        }),
        [decl, ambient],
      );
    });
  });

  group('whole-play deadline', () {
    test('total budget, plus exactly one granted extension', () {
      expect(
        verificationSupjavPlayDeadlineExceeded(
          elapsedMs: verificationSupjavTotalBudgetMs - 1,
          challengeExtensionGranted: false,
        ),
        isFalse,
      );
      expect(
        verificationSupjavPlayDeadlineExceeded(
          elapsedMs: verificationSupjavTotalBudgetMs,
          challengeExtensionGranted: false,
        ),
        isTrue,
      );
      expect(
        verificationSupjavPlayDeadlineExceeded(
          elapsedMs: verificationSupjavTotalBudgetMs,
          challengeExtensionGranted: true,
        ),
        isFalse,
      );
      expect(
        verificationSupjavPlayDeadlineExceeded(
          elapsedMs:
              verificationSupjavTotalBudgetMs +
              verificationSupjavChallengeBudgetMs,
          challengeExtensionGranted: true,
        ),
        isTrue,
      );
    });
  });

  group('progress status', () {
    test('names SERVER ordinal, count and previous failure', () {
      expect(
        verificationSupjavResolveStatus(
          server: 'VAS',
          serverOrdinal: 2,
          serverCount: 5,
          ambientOrdinal: 0,
          previousServer: 'EVS',
          previousResult: 'timeout',
        ),
        '正在解析播放串流（第 2/5 個 SERVER：VAS；EVS 失敗：逾時）…',
      );
      expect(
        verificationSupjavResolveStatus(
          server: 'EVS',
          serverOrdinal: 1,
          serverCount: 5,
          ambientOrdinal: 0,
          progression: true,
        ),
        '正在解析播放串流（第 1/5 個 SERVER：EVS，進階線路）…',
      );
      // A SERVER outside the fixed snapshot shows its name
      // only, never a bogus ordinal.
      expect(
        verificationSupjavResolveStatus(
          server: 'LUC',
          serverOrdinal: 0,
          serverCount: 5,
          ambientOrdinal: 0,
        ),
        '正在解析播放串流（LUC）…',
      );
      expect(
        verificationSupjavResolveStatus(
          server: '',
          serverOrdinal: 0,
          serverCount: 5,
          ambientOrdinal: 1,
          previousServer: 'ST',
          previousResult: 'forbidden',
        ),
        '正在解析播放串流（備用線路 1/2；ST 失敗：拒絕存取（403））…',
      );
    });

    test('nested progression is not labelled a failure', () {
      expect(verificationSupjavFailureLabel('nested'), '');
      expect(verificationSupjavFailureLabel('played'), '');
      expect(verificationSupjavFailureLabel('rate-limited'), '站方限流');
      expect(verificationSupjavFailureLabel('challenge'), '驗證未完成');
    });
  });

  group('wiring (source guards)', () {
    final source = File(
      'lib/human_verification_browse.dart',
    ).readAsStringSync();

    test('deadline is consulted inside every stage loop', () {
      // Definition plus detail collection, navigate and
      // same-origin loops.
      expect(
        '_supjavPlayDeadlineExceeded'.allMatches(source).length,
        greaterThanOrEqualTo(4),
      );
    });

    test('formal failure arms an explicit manual retry only', () {
      expect(source, contains("ValueKey('verification-resolve-retry')"));
      expect(source, contains('_resolveFailedCard = card;'));
      expect(source, contains('已嘗試'));
    });

    test('one player per resolve generation, supjav only', () {
      expect(source, contains('play-duplicate-suppressed'));
      expect(source, contains('_supjavPlayerOpenedGeneration'));
    });
  });
}
