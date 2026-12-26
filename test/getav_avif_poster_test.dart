import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/cover_decoder.dart';
import 'package:hgtv/human_verification_browse.dart';

void main() {
  group('cover format fallback addresses', () {
    test('avif cover yields jpg then webp siblings, query preserved', () {
      expect(
        coverFormatFallbackAddresses(
          'https://static.worldstatic.com/thumb/abc.avif?w=360',
          const [],
        ),
        [
          'https://static.worldstatic.com/thumb/abc.jpg?w=360',
          'https://static.worldstatic.com/thumb/abc.webp?w=360',
        ],
      );
    });

    test('non-avif candidates follow, avif candidates expand', () {
      expect(
        coverFormatFallbackAddresses(
          'https://static.worldstatic.com/thumb/abc.avif',
          const [
            'https://static.worldstatic.com/thumb/abc.avif',
            'https://cdn.example/poster.jpg',
            'https://cdn.example/other.avif',
          ],
        ),
        [
          'https://static.worldstatic.com/thumb/abc.jpg',
          'https://static.worldstatic.com/thumb/abc.webp',
          'https://cdn.example/poster.jpg',
          'https://cdn.example/other.jpg',
          'https://cdn.example/other.webp',
        ],
      );
    });

    test('plain jpg cover with no candidates has no fallback', () {
      expect(
        coverFormatFallbackAddresses('https://cdn.example/poster.jpg', const [
          'https://cdn.example/poster.jpg',
        ]),
        isEmpty,
      );
    });
  });

  group('getav external poster capture chain', () {
    final script = verificationExtractCardsScript;

    test('external candidates are all collected, not just the first', () {
      expect(script, contains('externalCovers'));
      expect(script, contains('externalCovers.length < 4'));
    });

    test('fetch chain tries jpg/webp siblings before the avif original', () {
      expect(script, contains('fetchChain'));
      expect(
        script,
        contains(r"candidate.replace(/\.avif(?=\?|#|$)/i, '.jpg')"),
      );
      expect(
        script,
        contains(r"candidate.replace(/\.avif(?=\?|#|$)/i, '.webp')"),
      );
      expect(script, contains("credentials: isExternal ? 'omit' : 'include'"));
    });

    test('small avif blobs pass the size gate, dimensions guard instead', () {
      expect(script, contains('blob.size < 500'));
      expect(script, contains('decoded.width < 80'));
      expect(script, contains('stash[cover] = {data: data, src: address}'));
      expect(script, contains('card.coverDataSrc = hit.src || cover'));
    });
  });
}
