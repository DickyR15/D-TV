import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

void main() {
  group('fix-next-b GetAV/javrate', () {
    test('GetAV evidenced 字幕/4K seeds supplement missing chips', () {
      final getav = humanVerificationConfigs['getav']!;
      final site = verificationSiteCategories(getav, [
        {'name': '有碼', 'url': 'https://getav.net/zh-TW/censored'},
        {'name': '無碼', 'url': 'https://getav.net/zh-TW/uncensored'},
      ]);
      // AI去碼/字幕/4K supplement from distinct evidenced
      // seeds (reference listing slugs, fix-next-e); landing-
      // identical seeds still never supplement.
      expect(site.map((c) => c.name).toList(), [
        '有碼',
        '無碼',
        'AI去碼',
        '字幕',
        '4K',
      ]);
      expect(site.map((c) => c.url).toSet().length, site.length);
    });

    test('GetAV Next.js optimizer cover unwraps to the real poster', () {
      final covers = verificationCoverCandidates([
        '/_next/image?url=https%3A%2F%2Fstatic.worldstatic.com%2Fimages%2Fcover%2FABC-123_hash.jpg&w=640&q=75',
      ], 'https://getav.net/zh-TW/censored');
      expect(covers, [
        'https://static.worldstatic.com/images/cover/ABC-123_hash.jpg',
      ]);
    });

    test('GetAV cover naming another 番號 is not this card poster', () {
      expect(
        verificationLineIdentityOk(
          sourceId: 'getav',
          url: 'https://static.worldstatic.com/images/cover/XYZ-999_h.jpg',
          detailUrl: 'https://getav.net/zh-TW/videos/abc-123',
        ),
        isFalse,
      );
      expect(
        verificationLineIdentityOk(
          sourceId: 'getav',
          url: 'https://static.worldstatic.com/images/cover/ABC-123_h.jpg',
          detailUrl: 'https://getav.net/zh-TW/videos/abc-123',
        ),
        isTrue,
      );
    });

    test('javrate v2-player frame is a player line; junk nav excluded', () {
      expect(
        verificationIsPlayerPath('https://player.example/v2-player/abc'),
        isTrue,
      );
      final javrate = humanVerificationConfigs['javrate']!;
      expect(
        verificationIsEmbedLine(
          javrate,
          'https://player.example/v2-player/abc',
        ),
        isTrue,
      );
      final site = verificationSiteCategories(javrate, [
        {'name': '最新A片', 'url': 'https://www.javrate.com/movie/new'},
        {'name': '無碼A片', 'url': 'https://www.javrate.com/menu/uncensored'},
        {'name': '日本A片', 'url': 'https://www.javrate.com/menu/censored'},
        {'name': '國產AV', 'url': 'https://www.javrate.com/menu/chinese'},
        {'name': 'AV女優', 'url': 'https://www.javrate.com/actors'},
        {'name': '官方電報群', 'url': 'https://www.javrate.com/telegram'},
        {'name': '成人直播', 'url': 'https://www.javrate.com/live'},
      ]);
      expect(site.map((c) => c.name).toList(), [
        '最新更新',
        '無碼A片',
        '日本A片',
        '國產AV',
      ]);
    });
  });
}
