import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/app_build.dart';
import 'package:hgtv/core_bridge.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/supjav_verification.dart';

// GetAV full repair (Chen 2026-12-22): the bound detail-API .txt
// feature playlist was silently dropped by the guard-message
// handler gate, the API fetch spent its generation on the first
// attempt with no diagnostic, identity tokens could false-kill
// CDN addresses, posters froze before RSC localImg arrived, and
// a bound .txt opened the player unprobed. These tests pin the
// handler layer itself, not only guard acceptance.
void main() {
  group('getav handler gate (.txt drop)', () {
    test('bound getav-api .txt playlist is accepted by the handler', () {
      expect(
        verificationHandlerStreamAccepted(
          sourceId: 'getav',
          origin: 'getav-api',
          url: 'https://cdn.example/hls/raw1080.txt?token=abc',
        ),
        isTrue,
      );
      expect(
        verificationHandlerStreamAccepted(
          sourceId: 'getav',
          origin: 'getav-api',
          url: 'https://cdn.example/hls/raw1080.m3u8',
        ),
        isTrue,
      );
    });

    test('ambient .txt and other sources still fail the handler gate', () {
      for (final origin in ['dom', 'fetch', 'xhr', 'performance']) {
        expect(
          verificationHandlerStreamAccepted(
            sourceId: 'getav',
            origin: origin,
            url: 'https://cdn.example/hls/raw1080.txt',
          ),
          isFalse,
          reason: origin,
        );
      }
      expect(
        verificationHandlerStreamAccepted(
          sourceId: 'jable',
          origin: 'getav-api',
          url: 'https://cdn.example/hls/raw1080.txt',
        ),
        isFalse,
      );
      // .txt only as a query value is not a playlist path.
      expect(
        verificationHandlerStreamAccepted(
          sourceId: 'getav',
          origin: 'getav-api',
          url: 'https://cdn.example/watch?file=a.txt',
        ),
        isFalse,
      );
    });

    test('guard script carries retry, reset and diagnostic paths', () {
      final guard = verificationGuardScript(humanVerificationConfigs['getav']!);
      // Diagnostic post kind + outcome vocabulary Dart logs.
      expect(guard, contains("post('getav-api'"));
      expect(guard, contains('no-full-source'));
      expect(guard, contains('http-error'));
      expect(guard, contains('network-error'));
      // Bounded retry instead of a spent generation.
      expect(guard, contains('getavApiState.attempts >= 4'));
      // Guard reset clears the fetch state so a pre-nav fetch is
      // retried for the same title after navigation completes.
      expect(guard, contains('getavApiState.done = false'));
      expect(guard, isNot(contains('getavApiGen')));
      // previewVideoUrl is never taken.
      expect(guard, contains("k !== 'previewVideoUrl'"));
    });
  });

  group('getav identity tokens', () {
    const detail = 'https://getav.net/zh-TW/videos/abc-123';

    test('CDN token shapes do not false-kill this title', () {
      for (final url in [
        'https://cdn.example/hls/x7k9p2/index.txt?token=ab12345',
        'https://cdn.example/hls/ab12cd34/seg.txt',
        'https://cdn.example/library/12345/hash.mp4',
        'https://static.example/images/cover/a1b2c3d4.jpg',
        'https://cdn.example/raw1080/hls720/index.txt',
        'https://cdn.example/raw1080/hls720/index.txt',
      ]) {
        expect(
          verificationLineIdentityOk(
            sourceId: 'getav',
            url: url,
            detailUrl: detail,
          ),
          isTrue,
          reason: url,
        );
      }
    });

    test('another 番號 still rejects, with a loggable reason', () {
      expect(
        verificationLineIdentityReason(
          sourceId: 'getav',
          url: 'https://cdn.example/hls/xyz-999/index.txt',
          detailUrl: detail,
        ),
        contains('wrong-slug'),
      );
      expect(
        verificationLineIdentityOk(
          sourceId: 'getav',
          url: 'https://static.example/images/cover/XYZ-999_h.jpg',
          detailUrl: detail,
        ),
        isFalse,
      );
      expect(
        verificationLineIdentityOk(
          sourceId: 'getav',
          url: 'https://static.example/images/cover/ABC-123_h.jpg',
          detailUrl: detail,
        ),
        isTrue,
      );
    });
  });

  group('getav ranked sources', () {
    test('ranked alternates, relative shapes, preview excluded', () {
      final ranked = verificationGetavRankedStreams({
        'previewVideoUrl': 'https://cdn.example/preview.mp4',
        'videoSources': [
          {'type': 'uc-u_1080p', 'url': 'https://cdn.example/uc.txt'},
          {'quality': 'raw_720p', 'src': '/hls/720.txt'},
          {'type': 'raw_1080p', 'url': '//cdn.example/1080.txt'},
          {'type': 'raw_1080p', 'url': 'https://cdn.example/1080.txt'},
        ],
      });
      expect(ranked, [
        'https://cdn.example/1080.txt',
        'https://getav.net/hls/720.txt',
        'https://cdn.example/uc.txt',
      ]);
      expect(
        verificationGetavRankedStreams({
          'previewVideoUrl': 'https://cdn.example/preview.mp4',
        }),
        isEmpty,
      );
    });
  });

  group('getav playlist shapes', () {
    test('.txt master variant and segment resolution', () {
      const master = '#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\n720/index.txt\n';
      expect(
        verificationFirstVariantUrl(
          master,
          'https://cdn.example/hls/master.txt',
        ),
        'https://cdn.example/hls/720/index.txt',
      );
      expect(
        verificationFirstSegmentUrl(
          master,
          'https://cdn.example/hls/master.txt',
        ),
        '',
      );
      const media = '#EXTM3U\n#EXTINF:6,\nseg1.txt\n';
      expect(
        verificationFirstSegmentUrl(media, 'https://cdn.example/hls/index.txt'),
        'https://cdn.example/hls/seg1.txt',
      );
      expect(
        verificationFirstVariantUrl(media, 'https://cdn.example/hls/index.txt'),
        '',
      );
    });

    test('.txt feature playlist ranks as a playlist', () {
      expect(
        verificationStreamScore('https://cdn.example/hls/raw.txt'),
        greaterThan(verificationStreamScore('https://cdn.example/preview.mp4')),
      );
    });
  });

  group('getav poster wait', () {
    test('coverless grid waits boundedly, covered grid enters', () {
      expect(
        verificationGetavPosterWait(
          sourceId: 'getav',
          itemCount: 12,
          withCover: 2,
          waits: 0,
        ),
        isTrue,
      );
      expect(
        verificationGetavPosterWait(
          sourceId: 'getav',
          itemCount: 12,
          withCover: 2,
          waits: 6,
        ),
        isFalse,
      );
      // #2993: a grid still missing posters keeps waiting
      // (the half-covered floor froze 有碼 with many coverless
      // cards); only a near-complete grid enters, and the
      // nine-tenths floor still entered with several 無碼
      // posters outstanding (Chen 2026-12-22).
      expect(
        verificationGetavPosterWait(
          sourceId: 'getav',
          itemCount: 12,
          withCover: 10,
          waits: 0,
        ),
        isTrue,
      );
      expect(
        verificationGetavPosterWait(
          sourceId: 'getav',
          itemCount: 12,
          withCover: 11,
          waits: 0,
        ),
        isTrue,
      );
      expect(
        verificationGetavPosterWait(
          sourceId: 'getav',
          itemCount: 20,
          withCover: 19,
          waits: 0,
        ),
        isFalse,
      );
      expect(
        verificationGetavPosterWait(
          sourceId: 'jable',
          itemCount: 12,
          withCover: 0,
          waits: 0,
        ),
        isFalse,
      );
    });
  });

  group('getav uncensored posters (#2985)', () {
    // Chen #2985: only 無碼 had no posters. Its slugs
    // (fc2-ppv-1234567, 123456-789, 123456_01, n1234) match
    // no censored abc-123 pattern, so the harvest id regex
    // found no ids and every RSC localImg went unpaired.
    // Pairing now anchors on the cards' own slugs.
    test('harvest pairs localImg by card slug, not 番號 shape', () {
      final script = verificationExtractCardsScript;
      expect(script, contains('cardSlugs'));
      expect(script, contains('resolveSlug'));
      expect(script, contains('normSlug'));
      // The censored-only id shape must not return.
      expect(script, isNot(contains('[a-z]{2,10}-?')));
      // Discriminator ladder fields ride posterDiag.
      for (final field in [
        'ids:',
        'cardSlugs:',
        'localImgs:',
        'bySlug:',
        'matched:',
      ]) {
        expect(script, contains(field), reason: field);
      }
    });

    test('uncensored slug shapes are catalog cards', () {
      for (final slug in [
        'fc2-ppv-1234567',
        '123456-789',
        '123456_01',
        'n1234',
        'heyzo-1234',
        'snos-525',
      ]) {
        expect(
          isVerificationCatalogCard(
            'Some work title',
            'https://getav.net/zh-TW/videos/$slug',
          ),
          isTrue,
          reason: slug,
        );
      }
      // Category/index links still never card.
      expect(
        isVerificationCatalogCard(
          'Some work title',
          'https://getav.net/zh-TW/uncensored',
        ),
        isFalse,
      );
    });

    test('uncensored covers pass identity, playback gate intact', () {
      expect(
        verificationLineIdentityOk(
          sourceId: 'getav',
          url: 'https://cdn.example/cover/fc2-ppv-1234567.jpg',
          detailUrl: 'https://getav.net/zh-TW/videos/fc2-ppv-1234567',
        ),
        isTrue,
      );
      // .txt handler gate unchanged by the poster fix.
      expect(
        verificationHandlerStreamAccepted(
          sourceId: 'getav',
          origin: 'getav-api',
          url: 'https://cdn.example/hls/raw1080.txt',
        ),
        isTrue,
      );
      expect(
        verificationHandlerStreamAccepted(
          sourceId: 'getav',
          origin: 'dom',
          url: 'https://cdn.example/hls/raw1080.txt',
        ),
        isFalse,
      );
    });
  });

  group('getav stale posters (#2986)', () {
    // Chen #2986: GetAV first loaded old posters and needed a
    // manual refresh. Entry extracted the /zh-TW landing cards
    // under the 有碼 chip; the selected category must load
    // automatically, and a changed poster URL for the same work
    // must not be served the old image file from the id-only
    // cover path cache.
    test('landing entry auto-loads the selected category', () {
      expect(
        verificationGetavEntryNeedsCategoryLoad(
          sourceId: 'getav',
          pageUrl: 'https://getav.net/zh-TW',
          categoryUrl: 'https://getav.net/zh-TW/censored',
        ),
        isTrue,
      );
      expect(
        verificationGetavEntryNeedsCategoryLoad(
          sourceId: 'getav',
          pageUrl: 'https://getav.net/zh-TW/censored?sort=latest&page=1',
          categoryUrl: 'https://getav.net/zh-TW/censored',
        ),
        isFalse,
      );
      // AI去碼 shares the 有碼 path; source=uc is the identity.
      expect(
        verificationGetavEntryNeedsCategoryLoad(
          sourceId: 'getav',
          pageUrl: 'https://getav.net/zh-TW/censored?sort=latest&page=1',
          categoryUrl:
              'https://getav.net/zh-TW/censored?source=uc&sort=latest&page=1',
        ),
        isTrue,
      );
      // Jable/supjav entry is device-verified and untouched.
      expect(
        verificationGetavEntryNeedsCategoryLoad(
          sourceId: 'jable',
          pageUrl: 'https://jable.tv/',
          categoryUrl: 'https://jable.tv/categories/chinese-subtitle/',
        ),
        isFalse,
      );
    });

    // GetAV exists only in the ALL_SOURCES edition; in the
    // standard edition cover() must refuse the source, so
    // this repository-level test only runs there (CI runs
    // the full suite with ALL_SOURCES=true).
    test('changed poster URL refetches instead of serving old file', () async {
      final dir = await Directory.systemTemp.createTemp('dtv-cover-key');
      addTearDown(() => dir.delete(recursive: true));
      final oldFile = File('${dir.path}/old.img')..writeAsStringSync('old');
      final newFile = File('${dir.path}/new.img')..writeAsStringSync('new');
      var calls = 0;
      final repo = NativeRepository(
        testCallOverride: (input) async {
          calls++;
          final drama = input['drama'] as Map;
          final cover = '${drama['cover'] ?? ''}';
          return {'path': cover.contains('new') ? newFile.path : oldFile.path};
        },
      );
      const base = Drama(
        id: 'getav:zh-TW/videos/fc2-ppv-2986',
        source: 'getav',
        sourceId: 'zh-TW/videos/fc2-ppv-2986',
        title: 'FC2-PPV-2986',
        cover: 'https://img.example/old.jpg',
        episodes: 1,
      );
      expect(await repo.cover(base), oldFile.path);
      // Same work, new category poster URL: automatic refresh,
      // never the old image impersonating the new catalog.
      const updated = Drama(
        id: 'getav:zh-TW/videos/fc2-ppv-2986',
        source: 'getav',
        sourceId: 'zh-TW/videos/fc2-ppv-2986',
        title: 'FC2-PPV-2986',
        cover: 'https://img.example/new.jpg',
        episodes: 1,
      );
      expect(repo.coverCached(updated), isFalse);
      expect(await repo.cover(updated), newFile.path);
      expect(calls, 2);
      // Same URL again is served from the remembered path.
      expect(await repo.cover(updated), newFile.path);
      expect(calls, 2);
    }, skip: !allSourcesEnabled);
  });

  group('getav categories', () {
    test('five categories in site order, AI去碼 source=uc', () {
      final getav = humanVerificationConfigs['getav']!;
      expect(getav.categories.map((c) => c.name).toList(), [
        '有碼',
        '無碼',
        'AI去碼',
        '字幕',
        '4K',
      ]);
      expect(
        getav.categories[2].url,
        'https://getav.net/zh-TW/censored?source=uc&sort=latest&page=1',
      );
    });
  });
}
