import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

// Chen #2993 Windows: (6) supjav stuck at 正在解析播放串流,
// (9) javrate no valid playback URL.
// supjav root cause: the supremejav ?l= address is a jump
// page declaring OLID and building a ?c=<OLID> iframe,
// not a 302 to the provider; navigating it top-level on
// Windows (no Referer header API, guard subframe scrub)
// killed every SERVER line. Jump lines now fetch-parse
// inside the verified session and queue the declared jump.
// javrate root cause: the player iframe id is v2-player
// but its address is /player/v2?payload=…, which the
// v\d+-player matcher never recognized; and the named
// initialSignedUrl (~30s expiry) was neither prioritized
// nor opened fresh. Reference structure only (AGPL/GPL
// parsers), no code copied, no proxy/token rewriting.
void main() {
  group('fix2993 supjav jump line', () {
    const token = 'a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6';
    test('jump line recognized only on supremejav zone', () {
      expect(
        verificationSupjavIsJumpLine(
          'https://lk1.supremejav.com/supjav.php?l=$token',
        ),
        isTrue,
      );
      expect(
        verificationSupjavIsJumpLine(
          'https://lk1.supremejav.com/supjav.php?c=$token',
        ),
        isTrue,
      );
      expect(
        verificationSupjavIsJumpLine(
          'https://evil.example/supjav.php?l=$token',
        ),
        isFalse,
      );
      expect(
        verificationSupjavIsJumpLine('https://lk1.supremejav.com/embed/1'),
        isFalse,
      );
    });

    test('?l= fetch-first, ?c=/provider navigate-first', () {
      expect(
        verificationSupjavNavigateFirst(
          sourceId: 'supjav',
          allowedLine: true,
          embed: 'https://lk1.supremejav.com/supjav.php?l=$token',
        ),
        isFalse,
      );
      expect(
        verificationSupjavNavigateFirst(
          sourceId: 'supjav',
          allowedLine: true,
          embed: 'https://lk1.supremejav.com/supjav.php?c=$token',
        ),
        isTrue,
      );
      expect(
        verificationSupjavNavigateFirst(
          sourceId: 'supjav',
          allowedLine: true,
          embed: 'https://provider.example/e/abc',
        ),
        isTrue,
      );
      // Jable/other sources unchanged.
      expect(
        verificationSupjavNavigateFirst(sourceId: 'jable', allowedLine: true),
        isFalse,
      );
    });

    test('declared OLID constructs verbatim ?c= jump, bound to line', () {
      const olid = '0123456789abcdef0123456789abcdef';
      expect(
        verificationSupjavOlidJumpUrl(
          'https://lk1.supremejav.com/supjav.php?l=$token',
          olid,
          declared: true,
        ),
        // OLID is already the reversed token; ?c= takes it
        // verbatim (reversing again timed out every SERVER).
        'https://lk1.supremejav.com/supjav.php?c=$olid',
      );
      // Undeclared / short / foreign constructs nothing.
      expect(
        verificationSupjavOlidJumpUrl(
          'https://lk1.supremejav.com/supjav.php?l=$token',
          olid,
          declared: false,
        ),
        '',
      );
      expect(
        verificationSupjavOlidJumpUrl(
          'https://lk1.supremejav.com/supjav.php?l=$token',
          'short',
          declared: true,
        ),
        '',
      );
      expect(
        verificationSupjavOlidJumpUrl(
          'https://evil.example/supjav.php?l=$token',
          olid,
          declared: true,
        ),
        '',
      );
    });

    test('fetch-parse script extracts OLID + signed fields', () {
      final script = verificationFetchParseScript(
        'https://lk1.supremejav.com/supjav.php?l=$token',
      );
      expect(script, contains('OLID'));
      expect(script, contains('olidDeclared'));
      expect(script, contains('initialSignedUrl'));
      expect(script, contains('signedStreams'));
    });
  });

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
