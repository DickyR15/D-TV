import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';

// Round11-B (Chen): GetAV 無碼 some posters still missing
// (fewer than before). Placeholder filtering is token-scoped
// so real posters whose hash merely contains a marker
// substring survive; extraction covers the local-cover and
// rendered-capture shapes. Generic shapes only.
void main() {
  group('round11b GetAV posters', () {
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
        'https://getav.net/',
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
      // Rendered capture is container-bound.
      expect(script, contains('capturedPosters'));
      expect(script, contains('containerOf(a)'));
      // Remaining lazy shapes.
      expect(script, contains('data-lazy-srcset'));
      expect(script, contains('noscript'));
      expect(script, contains('getComputedStyle'));
    });
  });
}
