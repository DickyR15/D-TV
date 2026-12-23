import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';

// Chen 2026-12-23: supjav detail SERVER row is
// .btn-server[data-link] with a hex token, labels vary per
// title (one work has only 4 servers), and a DOWNLOAD zone
// repeats the same controls. javrate parse still ~20s.
void main() {
  // Synthetic hex tokens only; real values never in tests.
  const hexA = '0123456789abcdef0123456789abcdef';
  const hexB = 'fedcba9876543210fedcba9876543210';

  Map<String, dynamic> row(
    String text, {
    String token = hexA,
    int index = 0,
    bool selected = false,
    String section = 'server',
    bool inDownload = false,
    String containerHints = '',
  }) => {
    'text': text,
    'attrs': {'data-link': token},
    'inServer': true,
    'selected': selected,
    'className': 'btn-server',
    'adContainer': false,
    'containerHints': containerHints,
    'section': section,
    'inDownload': inDownload,
    'index': index,
  };

  group('round9c supjav DOWNLOAD exclusion', () {
    test('download row first cannot shadow the real SERVER button', () {
      final buttons = verificationServerButtons([
        row(
          'EVS',
          token: hexB,
          index: 0,
          section: 'download',
          inDownload: true,
        ),
        row('EVS', token: hexA, index: 1, selected: true),
        row('VAS', token: hexB, index: 2),
      ], sourceId: 'supjav');
      expect(buttons.map((b) => b.name), ['EVS', 'VAS']);
      expect(buttons.first.elementIndex, 1);
      expect(buttons.first.dataLink, hexA);
    });

    test('download hints and DOWNLOAD label reject on supjav only', () {
      for (final r in [
        row('ST', containerHints: 'wrap download-box'),
        row('DOWNLOAD'),
        row('VOE', section: 'download'),
      ]) {
        expect(
          verificationServerButtons([r], sourceId: 'supjav'),
          isEmpty,
          reason: '$r',
        );
      }
      // Other sources keep exact old acceptance.
      expect(verificationServerButtons([row('ST')]).single.name, 'ST');
    });

    test('extraction marks section and download rows', () {
      final script = verificationExtractStreamScript;
      expect(script, contains('sectionOf'));
      expect(script, contains('inDownload'));
      expect(script, contains('DOWNLOAD'));
    });
  });

  group('round9c supjav variable server count', () {
    List<VerificationServerButton> buttonsOf(List<String> names) =>
        verificationServerButtons([
          for (var i = 0; i < names.length; i++)
            row(names[i], index: i, selected: i == 0),
        ], sourceId: 'supjav');

    bool done(
      List<VerificationServerButton> buttons, {
      int stablePolls = 2,
      bool pageSettled = true,
      bool challenge = false,
      String sourceId = 'supjav',
    }) => verificationSupjavServerCollectDone(
      sourceId: sourceId,
      buttons: buttons,
      stablePolls: stablePolls,
      pageSettled: pageSettled,
      challenge: challenge,
    );

    test('four servers collect-done; no fifth is waited for', () {
      final four = buttonsOf(['EVS', 'VAS', 'ST', 'VOE']);
      expect(four.length, 4);
      expect(done(four), isTrue);
      // Resolve order is exactly those four, selected first.
      expect(
        verificationServerClickOrder(four).map((b) => b.name),
        ['EVS', 'VAS', 'ST', 'VOE'],
      );
      // One or five work the same way.
      expect(done(buttonsOf(['EVS'])), isTrue);
      expect(done(buttonsOf(['EVS', 'VAS', 'ST', 'VOE', 'LUC'])), isTrue);
    });

    test('stability, challenge and hex token are all required', () {
      final four = buttonsOf(['EVS', 'VAS', 'ST', 'VOE']);
      expect(done(four, stablePolls: 1), isFalse);
      expect(done(four, pageSettled: false, stablePolls: 3), isFalse);
      expect(done(four, pageSettled: false, stablePolls: 4), isTrue);
      expect(done(four, challenge: true), isFalse);
      expect(done(four, sourceId: 'jable'), isFalse);
      expect(done(const []), isFalse);
      // Non-hex token: jump line unproven, click cycle stays.
      final nonHex = verificationServerButtons([
        row('EVS', token: 'not-hex-token-value'),
      ], sourceId: 'supjav');
      expect(nonHex.single.name, 'EVS');
      expect(done(nonHex), isFalse);
    });
  });

  group('round9c javrate timing and speed', () {
    test('first detail poll immediate for javrate only', () {
      expect(verificationDetailPollDelayMs('javrate', 0), 0);
      expect(
        verificationDetailPollDelayMs('javrate', 1),
        verificationDetailPollMs,
      );
      expect(
        verificationDetailPollDelayMs('jable', 0),
        verificationDetailPollMs,
      );
      expect(
        verificationDetailPollDelayMs('supjav', 0),
        verificationDetailPollMs,
      );
    });

    test('hold grace is 1 poll, full hold unchanged without line', () {
      // Round11-C: grace 3 -> 1 (fetch-first signed line is
      // already authorized; bound landing in poll 1 still wins).
      expect(verificationJavrateHoldGracePolls, 1);
      expect(verificationJavrateHoldPolls, 20);
      bool early(int polls, {bool hasPlayerLine = true}) =>
          verificationJavrateHoldEarlyResolve(
            sourceId: 'javrate',
            activationWaitPolls: polls,
            bound: false,
            hasPlayerLine: hasPlayerLine,
          );
      expect(early(0), isFalse);
      expect(early(1), isTrue);
      expect(early(1, hasPlayerLine: false), isFalse);
    });
  });
}
