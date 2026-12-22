import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

// Chen #2985: www.huaduys.org ERR_SSL_PROTOCOL_ERROR on device,
// ad-block reload loop, catalog never opened. The .org mirrors
// sit on different CDN edges (DoH 2026-12-22), so entry seeds
// rb first and rotates boundedly; paths/categories unchanged.
void main() {
  final huaduys = humanVerificationConfigs['huaduys']!;

  group('huaduys mirror seeds', () {
    test('rb seeds first, www is only a fallback mirror', () {
      expect(huaduys.url, 'https://rb.huaduys.org/');
      expect(huaduys.seedUrls, [
        'https://rb.huaduys.org/',
        'https://www.huaduys.org/',
        'https://long.huaduys.org/',
        'https://ww.huaduys.org/',
        'https://rb1.huaduys.org/',
        'https://rb2.huaduys.org/',
        'https://rb3.huaduys.org/',
      ]);
      // Every seed is a valid-HTTPS mirror host; bare
      // huaduys.org has no A record and is never seeded.
      for (final seed in huaduys.seedUrls) {
        final uri = Uri.parse(seed);
        expect(uri.scheme, 'https');
        expect(uri.host, isNot('huaduys.org'));
        expect(huaduys.hostAllowed(uri.host), isTrue);
      }
    });

    test('five categories and templates keep paths on the seed host', () {
      expect(huaduys.categories.map((c) => Uri.parse(c.url).path).toList(), [
        '/vodshow/zhongwenzimu-----------.html',
        '/vodshow/wuzimu-----------.html',
        '/vodshow/guochan-----------.html',
        '/vodshow/dongman-----------.html',
        '/vodshow/oumei-----------.html',
      ]);
      expect(
        huaduys.searchUrl('測試'),
        startsWith('https://rb.huaduys.org/vodsearch/'),
      );
      expect(
        huaduys.detailUrlTemplate,
        'https://rb.huaduys.org/voddetail{id}.html',
      );
    });

    test('other sources have no mirror rotation', () {
      for (final entry in humanVerificationConfigs.entries) {
        if (entry.key == 'huaduys') continue;
        expect(entry.value.mirrorUrls, isEmpty, reason: entry.key);
        expect(entry.value.seedUrls, [entry.value.url], reason: entry.key);
      }
    });
  });

  group('verificationMirrorNext bounded rotation', () {
    test('deterministic TLS/load error advances at once', () {
      final next = verificationMirrorNext(
        seedCount: 7,
        currentIndex: 0,
        consecutiveFailures: 1,
        deterministicLoadError: true,
      );
      expect(next.action, VerificationMirrorAction.advance);
      expect(next.index, 1);
    });

    test('ad hijack reloads same seed once, then advances', () {
      final first = verificationMirrorNext(
        seedCount: 7,
        currentIndex: 2,
        consecutiveFailures: 1,
        deterministicLoadError: false,
      );
      expect(first.action, VerificationMirrorAction.reloadSame);
      expect(first.index, 2);
      final second = verificationMirrorNext(
        seedCount: 7,
        currentIndex: 2,
        consecutiveFailures: 2,
        deterministicLoadError: false,
      );
      expect(second.action, VerificationMirrorAction.advance);
      expect(second.index, 3);
    });

    test('exhausting every seed fails formally, never loops', () {
      for (final deterministic in [true, false]) {
        final next = verificationMirrorNext(
          seedCount: 7,
          currentIndex: 6,
          consecutiveFailures: 2,
          deterministicLoadError: deterministic,
        );
        expect(next.action, VerificationMirrorAction.exhausted);
      }
      // A full rotation visits each seed at most once per
      // deterministic failure: total attempts are bounded.
      var index = 0;
      var attempts = 0;
      while (true) {
        attempts++;
        final next = verificationMirrorNext(
          seedCount: huaduys.seedUrls.length,
          currentIndex: index,
          consecutiveFailures: 1,
          deterministicLoadError: true,
        );
        if (next.action == VerificationMirrorAction.exhausted) break;
        index = next.index;
        expect(attempts, lessThan(20));
      }
      expect(attempts, huaduys.seedUrls.length);
    });
  });

  group('verificationMirrorRewriteUrl', () {
    test('category/search/detail paths move to the active mirror', () {
      expect(
        verificationMirrorRewriteUrl(
          huaduys,
          'https://long.huaduys.org/',
          'https://rb.huaduys.org/vodshow/dongman-----------.html',
        ),
        'https://long.huaduys.org/vodshow/dongman-----------.html',
      );
      expect(
        verificationMirrorRewriteUrl(
          huaduys,
          'https://ww.huaduys.org/',
          'https://www.huaduys.org/voddetail101.html',
        ),
        'https://ww.huaduys.org/voddetail101.html',
      );
      // Saved .vip card reopens on the working .org mirror.
      expect(
        verificationMirrorRewriteUrl(
          huaduys,
          'https://rb.huaduys.org/',
          'https://skbf.huaduys.vip/voddetail101.html',
        ),
        'https://rb.huaduys.org/voddetail101.html',
      );
    });

    test('foreign hosts and mirrorless sources pass through', () {
      expect(
        verificationMirrorRewriteUrl(
          huaduys,
          'https://rb.huaduys.org/',
          'https://example.com/voddetail101.html',
        ),
        'https://example.com/voddetail101.html',
      );
      final jable = humanVerificationConfigs['jable']!;
      expect(
        verificationMirrorRewriteUrl(jable, jable.url, jable.url),
        jable.url,
      );
    });
  });
}
