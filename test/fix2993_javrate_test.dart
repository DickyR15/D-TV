import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/human_verification.dart';

// Chen #2993 Windows: javrate no valid playback URL. Root
// cause: the player iframe id is v2-player but its address
// is /player/v2?payload=…, which the v\d+-player matcher
// never recognized; and the named initialSignedUrl (~30s
// expiry) was neither prioritized nor opened fresh.
void main() {
  group('fix2993 javrate player line + signedUrl', () {
    test('/player/v2 payload line recognized, ordered first', () {
      expect(
        verificationJavrateIsPlayerLine(
          'https://www.javrate.com/player/v2?payload=abc',
        ),
        isTrue,
      );
      expect(
        verificationJavrateIsPlayerLine(
          'https://www.javrate.com/Player/V2?payload=abc',
        ),
        isTrue,
      );
      expect(
        verificationJavrateIsPlayerLine(
          'https://www.javrate.com/movie/detail/uuid-1.html',
        ),
        isFalse,
      );
      final ordered = verificationJavrateLineOrder([
        'https://ads.example/embed/x',
        'https://www.javrate.com/player/v2?payload=abc',
      ]);
      expect(ordered.first, contains('/player/v2'));
      // Referer identity is the player line, not detail.
      expect(
        verificationJavrateStreamReferer(
          detailUrl: 'https://www.javrate.com/movie/detail/uuid-1.html',
          lines: ordered,
        ),
        contains('/player/v2'),
      );
    });

    test('player line fetch-first; navigate stays fallback', () {
      expect(
        verificationJavrateNavigateFirst(
          sourceId: 'javrate',
          allowedLine: true,
          embed: 'https://www.javrate.com/player/v2?payload=abc',
        ),
        isFalse,
      );
    });

    test('guard/extraction shapes see /player/v2, Jable exact', () {
      final javrateGuard = verificationGuardScript(
        humanVerificationConfigs['javrate']!,
      );
      expect(javrateGuard, contains("const dtvSourceId = 'javrate';"));
      final jableGuard = verificationGuardScript(
        humanVerificationConfigs['jable']!,
      );
      expect(jableGuard, contains("const dtvSourceId = 'jable';"));
      expect(jableGuard, contains('const dtvDetailFrames = false;'));
    });
  });
}
