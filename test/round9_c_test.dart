import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';

// Chen 2026-12-23: detail SERVER rows (.btn-server) vary per
// title (one work has only 4 servers); acceptance is generic
// across verification sources. javrate parse still ~20s.
void main() {
  // Synthetic hex tokens only; real values never in tests.
  const hexA = '0123456789abcdef0123456789abcdef';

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

  group('round9c variable server count', () {
    List<VerificationServerButton> buttonsOf(List<String> names) =>
        verificationServerButtons([
          for (var i = 0; i < names.length; i++)
            row(names[i], index: i, selected: i == 0),
        ]);

    test('four servers accepted; resolve order selected first', () {
      final four = buttonsOf(['EVS', 'VAS', 'ST', 'VOE']);
      expect(four.length, 4);
      expect(
        verificationServerClickOrder(four).map((b) => b.name),
        ['EVS', 'VAS', 'ST', 'VOE'],
      );
      // One or five work the same way.
      expect(buttonsOf(['EVS']).length, 1);
      expect(buttonsOf(['EVS', 'VAS', 'ST', 'VOE', 'LUC']).length, 5);
    });

    test('ad-shaped candidates never enter the click cycle', () {
      for (final r in [
        row('ST', containerHints: 'wrap sponsor-box'),
      ]) {
        expect(verificationServerButtons([r]), isEmpty, reason: '$r');
      }
      expect(verificationServerButtons([row('ST')]).single.name, 'ST');
    });

    test('extraction marks section and download rows', () {
      final script = verificationExtractStreamScript;
      expect(script, contains('sectionOf'));
      expect(script, contains('inDownload'));
      expect(script, contains('DOWNLOAD'));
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
        verificationDetailPollDelayMs('xo', 0),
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
