import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification.dart';
import 'package:hgtv/human_verification_browse.dart';

// Chen 2026-12-30: 劇兔 homepage fully loaded with works, but
// the app sat on 驗證頁已載入但讀不到作品 — the card rule
// guessed /detail/<id>.html while gitube works live at
// /title/<id>.html (verified live). GetAV category load also
// stacked poster/stable/capFetch waits into a long blank grid.
void main() {
  group('gitube （劇兔） card shape', () {
    test('/title/<id>.html is a work, listings/nav are not', () {
      expect(
        isVerificationCatalogCard(
          '我們的藍調時光2026',
          'https://gitube.tv/title/490355.html',
          cover: 'https://cdn.example/p.jpg',
        ),
        isTrue,
      );
      expect(
        isVerificationCatalogCard(
          '電視劇',
          'https://gitube.tv/browse/2.html',
        ),
        isFalse,
      );
      expect(
        isVerificationCatalogCard(
          '台劇',
          'https://gitube.tv/filter/14-----------.html',
        ),
        isFalse,
      );
      expect(
        isVerificationCatalogCard('短劇', 'https://gitube.tv/title/1.html'),
        isFalse,
      );
    });

    test('detail template rebuilds the /title/ shape', () {
      final config = humanVerificationConfigs['xykk']!;
      expect(config.detailUrlTemplate, 'https://gitube.tv/title/{id}.html');
    });
  });

  group('getav wait bounds (speed)', () {
    test('poster wait ends after 3 polls, not 6', () {
      expect(
        verificationGetavPosterWait(
          sourceId: 'getav',
          itemCount: 12,
          withCover: 2,
          waits: 2,
        ),
        isTrue,
      );
      expect(
        verificationGetavPosterWait(
          sourceId: 'getav',
          itemCount: 12,
          withCover: 2,
          waits: 3,
        ),
        isFalse,
      );
    });
  });
}
