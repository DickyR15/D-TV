import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/human_verification.dart';

// Guard popup isolation for click-pass verification sources;
// Jable keeps its exact verified popup behaviour.
void main() {
  group('fix7 popup isolation', () {
    test('guard locks window.open and blocks new-window nav', () {
      final script = verificationGuardScript(
        humanVerificationConfigs['javrate']!,
      );
      expect(script, contains('Object.defineProperty(window, \'open\''));
      expect(script, contains('writable: false, configurable: false'));
      expect(script, contains("what: 'popup'"));
      expect(script, contains("target === '_blank'"));
      // Play icon inside a new-window ad anchor: navigation
      // prevented, handler not stopped (click-play-pass shape).
      expect(script, contains('click-play-pass'));
      // SERVER/javascript controls still pass capture phase.
      expect(script, contains('data-dtv-server'));
    });

    test('jable guard keeps exact old popup behaviour', () {
      final script = verificationGuardScript(
        humanVerificationConfigs['jable']!,
      );
      expect(script, contains('const dtvClickPass = false;'));
      expect(script, contains('window.open = () => null;'));
    });

    test('ad host rejection does not authorize or become a line', () {
      final config = humanVerificationConfigs['javrate']!;
      for (final url in [
        'https://go.mayzaent.example/embed/1',
        'https://upload18.example/login',
      ]) {
        expect(verificationNavigationAllowed(config, url), isFalse);
        expect(verificationIsEmbedLine(config, url), isFalse);
        expect(verificationDetailNavigationAllowed(config, url), isFalse);
      }
      // The detail page itself stays navigable: rejecting the
      // ad popup leaves the SERVER chain on the detail page.
      expect(
        verificationDetailNavigationAllowed(
          config,
          'https://www.javrate.com/movie/detail/uuid-1.html',
        ),
        isTrue,
      );
    });
  });
}
