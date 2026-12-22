import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

// Chen #2986: huaduys played the same stream for title after
// title （串片）. Identity was host-shaped, not work-shaped: the
// detail page's ambient/preview streams opened directly, play
// anchors for other works (related/熱門） joined the line queue,
// host-equality "landed" counted the detail DOM being left, and
// a mirror landing of the work's own play page was rejected.
// Only the selected work's id-bound stream may play now.
void main() {
  const detail = 'https://rb.huaduys.org/voddetail101.html';
  final config = humanVerificationConfigs['huaduys']!;

  group('work id extraction', () {
    test('detail and play shapes name the same work', () {
      expect(verificationHuaduysWorkId(detail), '101');
      expect(
        verificationHuaduysWorkId(
          'https://www.huaduys.org/vod/detail/id/101.html',
        ),
        '101',
      );
      expect(
        verificationHuaduysWorkId(
          'https://ww.huaduys.org/vodplay/101-1-1.html',
        ),
        '101',
      );
      expect(
        verificationHuaduysWorkId(
          'https://skbf.huaduys.vip/vod/play/id/101/sid/1/nid/1.html',
        ),
        '101',
      );
      expect(
        verificationHuaduysWorkId(
          'https://rb.huaduys.org/index.php?m=vod-play-id-101-src-1-num-1',
        ),
        '101',
      );
      expect(
        verificationHuaduysWorkId('https://rb.huaduys.org/vodshow/x.html'),
        '',
      );
      expect(
        verificationHuaduysWorkId('https://cdn.example.com/101/index.m3u8'),
        '',
      );
    });
  });

  group('line identity', () {
    test('other works play anchors never join the queue', () {
      final lines = verificationEmbedLines(config, const [], const [
        // Related/熱門 anchor harvested first in DOM order.
        'https://rb.huaduys.org/vodplay/999-1-1.html',
        'https://rb.huaduys.org/vodplay/101-1-1.html',
        'https://www.huaduys.org/vodplay/101-2-1.html',
        'https://rb.huaduys.org/vodplay/202-1-1.html',
      ], detailUrl: detail);
      expect(lines, [
        'https://rb.huaduys.org/vodplay/101-1-1.html',
        'https://www.huaduys.org/vodplay/101-2-1.html',
      ]);
    });

    test('identity reason names the mismatch, mirror host is fine', () {
      expect(
        verificationLineIdentityOk(
          sourceId: 'huaduys',
          url: 'https://long.huaduys.org/vodplay/101-1-1.html',
          detailUrl: detail,
        ),
        isTrue,
      );
      expect(
        verificationLineIdentityReason(
          sourceId: 'huaduys',
          url: 'https://rb.huaduys.org/vodplay/999-1-1.html',
          detailUrl: detail,
        ),
        contains('wrong-work'),
      );
      // Other sources keep their exact previous identity rules.
      expect(
        verificationLineIdentityOk(
          sourceId: 'xo',
          url: 'https://example.com/vodplay/999-1-1.html',
          detailUrl: detail,
        ),
        isTrue,
      );
    });
  });

  group('bound player-config streams', () {
    final rows = [
      {'id': '999', 'url': 'https://cdn.example.com/featured/index.m3u8'},
      {'id': '101', 'url': 'https://cdn.example.com/work101/index.m3u8'},
      {'id': '', 'url': 'https://cdn.example.com/ambient/index.m3u8'},
    ];

    test('detail page: only the selected work config counts', () {
      expect(
        verificationHuaduysBoundStreams(
          playerStreams: rows,
          detailUrl: detail,
          pageBound: false,
        ),
        ['https://cdn.example.com/work101/index.m3u8'],
      );
    });

    test('id-bound play page: id-less config is that page player', () {
      expect(
        verificationHuaduysBoundStreams(
          playerStreams: rows,
          detailUrl: detail,
          pageBound: true,
        ),
        [
          'https://cdn.example.com/work101/index.m3u8',
          'https://cdn.example.com/ambient/index.m3u8',
        ],
      );
    });

    test('no bound config = no stream, never the ambient one', () {
      expect(
        verificationHuaduysBoundStreams(
          playerStreams: [
            {'id': '999', 'url': 'https://cdn.example.com/f/index.m3u8'},
          ],
          detailUrl: detail,
          pageBound: false,
        ),
        isEmpty,
      );
    });
  });

  group('guard rejection', () {
    String? reject({
      String kind = 'stream',
      String origin = 'fetch',
      String pageHost = 'rb.huaduys.org',
      String pagePath = '/voddetail101.html',
      String stage = 'detail',
      String detailUrl = detail,
      String embedHost = '',
      int messageGeneration = 7,
      int resolveGeneration = 7,
      int capturedAtMs = 3000,
      int playStartedAtMs = 1000,
      int detailNavCompletedAtMs = 2000,
    }) => verificationGuardRejection(
      kind: kind,
      origin: origin,
      sourceId: 'huaduys',
      pageHost: pageHost,
      pagePath: pagePath,
      stage: stage,
      detailUrl: detailUrl,
      embedHost: embedHost,
      messageGeneration: messageGeneration,
      resolveGeneration: resolveGeneration,
      streamUrl: 'https://cdn.example.com/x/index.m3u8',
      capturedAtMs: capturedAtMs,
      playStartedAtMs: playStartedAtMs,
      detailNavCompletedAtMs: detailNavCompletedAtMs,
    );

    test('detail-page ambient capture never plays', () {
      expect(reject(), 'detail-ambient');
      expect(reject(origin: 'dom'), 'detail-ambient');
      expect(reject(origin: 'xhr'), 'detail-ambient');
    });

    test('own play page capture binds on any mirror host', () {
      expect(
        reject(
          stage: 'navigate',
          pageHost: 'ww.huaduys.org',
          pagePath: '/vodplay/101-1-1.html',
          embedHost: 'rb.huaduys.org',
        ),
        isNull,
      );
    });

    test('another work play page capture is rejected', () {
      expect(
        reject(
          stage: 'navigate',
          pagePath: '/vodplay/999-1-1.html',
          embedHost: 'rb.huaduys.org',
        ),
        'wrong-work',
      );
      expect(
        reject(kind: 'embed', stage: 'detail', pagePath: '/voddetail999.html'),
        'wrong-work',
      );
    });

    test('consecutive plays: previous title reports stay stale', () {
      // Play A (work 101, gen 7) then play B (work 202, gen 8):
      // A late capture carries gen 7 and is rejected in B even
      // though it arrives after B detail navigation completed.
      const detailB = 'https://rb.huaduys.org/voddetail202.html';
      expect(
        reject(
          stage: 'navigate',
          pagePath: '/vodplay/101-1-1.html',
          detailUrl: detailB,
          messageGeneration: 7,
          resolveGeneration: 8,
          capturedAtMs: 9000,
          playStartedAtMs: 5000,
          detailNavCompletedAtMs: 6000,
        ),
        'stale-gen',
      );
      // Even retagged, A page names the wrong work for B.
      expect(
        reject(
          stage: 'navigate',
          pagePath: '/vodplay/101-1-1.html',
          detailUrl: detailB,
          messageGeneration: 8,
          resolveGeneration: 8,
          capturedAtMs: 9000,
          playStartedAtMs: 5000,
          detailNavCompletedAtMs: 6000,
        ),
        'wrong-work',
      );
      // B own play page on a rotated mirror still binds.
      expect(
        reject(
          stage: 'navigate',
          pageHost: 'long.huaduys.org',
          pagePath: '/vodplay/202-1-1.html',
          detailUrl: detailB,
          messageGeneration: 8,
          resolveGeneration: 8,
          capturedAtMs: 9000,
          playStartedAtMs: 5000,
          detailNavCompletedAtMs: 6000,
        ),
        isNull,
      );
      // A ambient detail capture cannot leak into B either.
      expect(
        reject(
          detailUrl: detailB,
          pagePath: '/voddetail202.html',
          messageGeneration: 8,
          resolveGeneration: 8,
          capturedAtMs: 9000,
          playStartedAtMs: 5000,
          detailNavCompletedAtMs: 6000,
        ),
        'detail-ambient',
      );
    });

    test('superseded generation is stale for the player gate', () {
      final genA = verificationNextResolveGeneration();
      final genB = verificationNextResolveGeneration();
      expect(genB, greaterThan(genA));
      expect(
        verificationResolveIsStale(genA, verificationCurrentResolveGeneration),
        isTrue,
      );
      expect(
        verificationResolveIsStale(genB, verificationCurrentResolveGeneration),
        isFalse,
      );
    });
  });
}
