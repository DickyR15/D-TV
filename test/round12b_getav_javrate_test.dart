import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';

// Round12-B: GetAV 無碼海報仍部分無法顯示 + javrate 解析
// 約16秒. Generic shapes only, no work identifiers, no
// stream addresses.
void main() {
  group('getav poster remaining layers', () {
    test('capture survives a shared-rejected RSC primary it '
        'never depicted', () {
      final dataOwn = '/9j/${'A' * 2000}';
      final dataSharedImg = '/9j/${'B' * 2000}';
      final bound = verificationBindSharedCovers([
        // RSC primary claimed by two works (neighbour
        // pairing): rejected for both. This card's capture
        // depicts its own DOM poster, a different address,
        // so the proven bytes stay.
        VerificationCard(
          '作品A',
          'https://getav.net/zh-TW/videos/aaa-111',
          'https://img.example/shared.jpg',
          coverCandidates: const ['https://getav.net/cover?f=alpha'],
          coverData: dataOwn,
          coverDataSrc: 'https://getav.net/cover?f=alpha',
        ),
        const VerificationCard(
          '作品B',
          'https://getav.net/zh-TW/videos/bbb-222',
          'https://img.example/shared.jpg',
        ),
        // Capture depicts the rejected shared image itself:
        // drops with it, exactly as before.
        VerificationCard(
          '作品C',
          'https://getav.net/zh-TW/videos/ccc-333',
          'https://img.example/ad.jpg',
          coverData: dataSharedImg,
          coverDataSrc: 'https://img.example/ad.jpg',
        ),
        const VerificationCard(
          '作品D',
          'https://getav.net/zh-TW/videos/ddd-444',
          'https://img.example/ad.jpg',
        ),
        // Unknown capture provenance keeps the old drop.
        VerificationCard(
          '作品E',
          'https://getav.net/zh-TW/videos/eee-555',
          'https://img.example/banner.jpg',
          coverData: '/9j/${'C' * 2000}',
        ),
        const VerificationCard(
          '作品F',
          'https://getav.net/zh-TW/videos/fff-666',
          'https://img.example/banner.jpg',
        ),
      ]);
      expect(bound[0].cover, contains('f=alpha'));
      expect(bound[0].coverData, dataOwn);
      expect(bound[2].cover, isEmpty);
      expect(bound[2].coverData, isEmpty);
      expect(bound[4].coverData, isEmpty);
    });

    test('catalog signature settles on captures, not only '
        'addresses', () {
      VerificationCard card(String slug, {bool captured = false}) =>
          VerificationCard(
            '作品$slug',
            'https://getav.net/zh-TW/videos/$slug',
            'https://getav.net/cover?f=$slug',
            coverData: captured ? '/9j/${'A' * 2000}' : '',
          );
      final addressesOnly = [card('aaa-111'), card('bbb-222')];
      final oneCaptured = [card('aaa-111', captured: true), card('bbb-222')];
      // Same cards, same cover addresses: only the capture
      // landed, and stability must read that as changing.
      expect(
        verificationCatalogSignature(addressesOnly),
        isNot(verificationCatalogSignature(oneCaptured)),
      );
      expect(
        verificationCatalogSignature(oneCaptured),
        verificationCatalogSignature([...oneCaptured]),
      );
    });

    test('extraction carries capture identity, failure '
        'ladder, and wider RSC shapes', () {
      final script = verificationExtractCardsScript;
      expect(script, contains('card.coverDataSrc ='));
      expect(script, contains('capTainted: captureDiag.tainted'));
      expect(script, contains('capUnloaded: captureDiag.unloaded'));
      expect(script, contains('capNoImg: captureDiag.noImg'));
      // Object-valued localImg address keys beyond url/src/path.
      expect(script, contains('original|large|medium|full|webp'));
      // Unicode-escaped address punctuation decodes.
      expect(script, contains(r'\\u003[aA]'));
      expect(script, contains(r'\\u003[dD]'));
      expect(script, contains(r'\\u003[fF]'));
    });
  });

  group('javrate resolve speed round12-B', () {
    test('activation press skipped only with player line '
        'already collected', () {
      bool skip({
        String sourceId = 'javrate',
        bool bound = false,
        bool hasPlayerLine = true,
      }) => verificationJavrateSkipActivationHold(
        sourceId: sourceId,
        bound: bound,
        hasPlayerLine: hasPlayerLine,
      );
      expect(skip(), isTrue);
      // No player line: press + full hold exactly as before.
      expect(skip(hasPlayerLine: false), isFalse);
      // Bound capture already won; other sources untouched.
      expect(skip(bound: true), isFalse);
      expect(skip(sourceId: 'getav'), isFalse);
      expect(skip(sourceId: 'jable'), isFalse);
    });

    test('collect ends on stable frames without waiting '
        'readyState complete', () {
      bool done({
        int effective = 3,
        int stable = 2,
        int settled = 0,
        bool player = true,
        bool hold = false,
      }) => verificationJavrateDetailCollectDone(
        sourceId: 'javrate',
        effectivePolls: effective,
        stablePolls: stable,
        settledPolls: settled,
        hasPlayerLine: player,
        holdPending: hold,
      );
      // Ad/tracker subresources keep readyState busy: two
      // stable polls with the player line collected end it.
      expect(done(), isTrue);
      expect(done(effective: 2, stable: 2), isFalse);
      expect(done(stable: 1), isFalse);
      // Settled fast path unchanged.
      expect(done(effective: 2, stable: 1, settled: 1), isTrue);
      // No player line / hold still owed: full collection.
      expect(done(player: false), isFalse);
      expect(done(hold: true), isFalse);
    });

    test('probe shape cache key survives CDN node rotation', () {
      const referer = 'https://player.example/player/v2';
      final a = verificationJavrateProbeShapeKey(
        'https://node1.cdn.example/list.m3u8',
        referer,
      );
      final b = verificationJavrateProbeShapeKey(
        'https://node9.cdn.example/list.m3u8',
        referer,
      );
      expect(a, b);
      // A different CDN zone or player host is a different
      // policy and must not share the cached winner.
      expect(
        verificationJavrateProbeShapeKey(
          'https://node1.other.example/list.m3u8',
          referer,
        ),
        isNot(a),
      );
      expect(
        verificationJavrateProbeShapeKey(
          'https://node1.cdn.example/list.m3u8',
          'https://player2.example/player/v2',
        ),
        isNot(a),
      );
      // Multi-part public suffix keeps three labels.
      expect(
        verificationJavrateProbeShapeKey(
          'https://a.b.example.com.tw/list.m3u8',
          referer,
        ),
        startsWith('example.com.tw|'),
      );
    });
  });
}

// ci retrigger
