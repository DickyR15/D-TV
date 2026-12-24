import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';

// Chen 2026-12-23 round9-a: GetAV FC2PPV-class works stayed
// posterless while other rows paired. The pairing chain leaked
// that class at several shape boundaries; each is pinned here.
// Generic shapes only, no work identifiers.
void main() {
  group('getav fc2-class poster pairing', () {
    test('query-endpoint local covers bind by naming parameter', () {
      // Site-hosted local covers served from one endpoint path,
      // differing only in the query parameter that names the
      // image: path-only identity read them as one shared ad
      // creative and rejected every poster in the class.
      final bound = verificationBindSharedCovers(const [
        VerificationCard(
          '作品A',
          'https://getav.net/zh-TW/videos/aaa-111',
          'https://getav.net/api/cover?path=covers/a.jpg',
        ),
        VerificationCard(
          '作品B',
          'https://getav.net/zh-TW/videos/bbb-222',
          'https://getav.net/api/cover?path=covers/b.jpg',
        ),
        VerificationCard(
          '作品C',
          'https://getav.net/zh-TW/videos/ccc-333',
          'https://getav.net/api/img?id=333',
        ),
        VerificationCard(
          '作品D',
          'https://getav.net/zh-TW/videos/ddd-444',
          'https://getav.net/api/img?id=444',
        ),
        // The same named image claimed by two works is still
        // shared artwork and rejected for both.
        VerificationCard(
          '作品E',
          'https://getav.net/zh-TW/videos/eee-555',
          'https://getav.net/api/cover?path=covers/ad.jpg',
        ),
        VerificationCard(
          '作品F',
          'https://getav.net/zh-TW/videos/fff-666',
          'https://getav.net/api/cover?path=covers/ad.jpg&w=320',
        ),
        // Signed variants of one image file still collide:
        // token/sizing parameters are not identity.
        VerificationCard(
          '作品G',
          'https://getav.net/zh-TW/videos/ggg-777',
          'https://img.example/ad.jpg?token=one&w=640',
        ),
        VerificationCard(
          '作品H',
          'https://getav.net/zh-TW/videos/hhh-888',
          'https://img.example/ad.jpg?token=two&w=320',
        ),
      ]);
      expect(bound[0].cover, contains('a.jpg'));
      expect(bound[1].cover, contains('b.jpg'));
      expect(bound[2].cover, contains('id=333'));
      expect(bound[3].cover, contains('id=444'));
      expect(bound[4].cover, isEmpty);
      expect(bound[5].cover, isEmpty);
      expect(bound[6].cover, isEmpty);
      expect(bound[7].cover, isEmpty);
    });

    test('harvest pairs local-cover field and value variants', () {
      final script = verificationExtractCardsScript;
      // Field-name variants and array/object values.
      expect(script, contains('localImg|local_img|localImage'));
      // Object values with the address key not the first
      // (round11-B, keys widened round12-B): bounded sibling
      // fields before the key.
      expect(
        script,
        contains(
          r'"(?:url|src|path|original|large|medium|full|webp|image|img|cover|poster|thumbnail|thumb|file)"\s*:\s*)?"([^"]+)"',
        ),
      );
      // Sibling-field variants incl. snake_case and plurals.
      expect(script, contains('cover_url'));
      expect(script, contains('images|covers|posters|thumbnails'));
      // Nested cover objects bind; person objects refuse.
      expect(script, contains('altNested'));
      expect(script, contains('fieldDepthInSpan'));
      expect(
        script,
        contains(
          r'/"(?:name|avatar|actress|actor|studio|maker|label|series|director)"/i',
        ),
      );
      // Placeholder-first binding must not block the real cover.
      expect(script, contains('placeholderCover'));
      expect(script, contains('img.paired = bindStruct'));
      // Many nested objects ahead of the cover field.
      expect(script, contains('tries < 48'));
      // srcset URLs carrying commas are one entry.
      expect(script, contains('Descriptorless entry'));
      expect(script, isNot(contains("v.split(',')")));
    });
  });
}
