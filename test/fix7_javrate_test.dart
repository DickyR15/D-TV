import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

// Chen: javrate still 未提供有效播放網址 after the
// /player/v2 recognition + fetch-first signed fix.
// Remaining chain defects pinned here: the signed window
// probed only the origin-only+Origin header shape (and a
// bound inconclusive failure opened mpv with that same
// shape), foreign-host cookies rode to the stream CDN,
// signed extraction missed quoted-key/assignment/relative/
// already-playlist shapes and left \u0026-joined queries
// broken, a fetch-parsed probe failure killed the line
// without player activation, the pre-activation DOM
// address failing probe failed the navigate line before
// the play icon was pressed, ambient scan playlists were
// probed/opened beside the named signed feature, and a
// short preview playlist passed the probe as the feature.
// Reference structure only (Vashiel/repository.adulthideout
// javrate.py, GPL): detail iframe -> player page fetched
// with detail Referer -> first avking-zone playlist ->
// stream requested with full player Referer, Accept */*,
// no Origin.
void main() {
  group('fix7 javrate signed chain', () {
    test('reference header shape first, browser second, no-cookie last', () {
      final variants = verificationJavrateHeaderVariants(
        referer: 'https://www.javrate.com/player/v2?payload=x',
        userAgent: 'UA',
        cookieHeader: 'cdn=1',
      );
      expect(variants[0]['Referer'], contains('/player/v2'));
      expect(variants[0].containsKey('Origin'), isFalse);
      expect(variants[0]['Accept'], '*/*');
      expect(variants[0]['Cookie'], 'cdn=1');
      expect(variants[1]['Referer'], 'https://www.javrate.com/');
      expect(variants[1]['Origin'], 'https://www.javrate.com');
      expect(variants[2]['Referer'], contains('/player/v2'));
      expect(variants[2]['Origin'], 'https://www.javrate.com');
      // Cookie-mismatch discriminator: reference shape bare.
      expect(variants.last['Referer'], contains('/player/v2'));
      expect(variants.last.containsKey('Cookie'), isFalse);
      expect(variants.last.containsKey('Origin'), isFalse);
    });

    test('signed normalization: escapes, relative, directory, playlist', () {
      const base = 'https://www.javrate.com/player/v2?payload=x';
      // JSON-escaped query separator must not reach the CDN.
      expect(
        verificationJavrateNormalizeSignedUrl(
          r'https://cdn.example/hls/a.m3u8?tok=1\u0026exp=2',
          base,
        ),
        'https://cdn.example/hls/a.m3u8?tok=1&exp=2',
      );
      expect(
        verificationJavrateNormalizeSignedUrl(
          'https://cdn.example/hls/a.m3u8?tok=1&amp;exp=2',
          base,
        ),
        'https://cdn.example/hls/a.m3u8?tok=1&exp=2',
      );
      // Relative and protocol-relative forms resolve.
      expect(
        verificationJavrateNormalizeSignedUrl('/hls/a.m3u8?tok=1', base),
        'https://www.javrate.com/hls/a.m3u8?tok=1',
      );
      expect(
        verificationJavrateNormalizeSignedUrl('//cdn.example/hls/a.m3u8', base),
        'https://cdn.example/hls/a.m3u8',
      );
      // Extensionless endpoint kept exactly as named (the
      // signedUrl directory form gains /playlist.m3u8 in
      // the extraction scripts, where the field is known).
      expect(
        verificationJavrateNormalizeSignedUrl(
          'https://cdn.example/signed/abc?tok=1',
          base,
        ),
        'https://cdn.example/signed/abc?tok=1',
      );
      // Already a playlist / media file: kept as-is.
      expect(
        verificationJavrateNormalizeSignedUrl(
          'https://cdn.example/signed/abc/playlist.m3u8?tok=1',
          base,
        ),
        'https://cdn.example/signed/abc/playlist.m3u8?tok=1',
      );
      expect(verificationJavrateNormalizeSignedUrl('', base), '');
      // Dedup after normalization, order preserved.
      expect(
        verificationJavrateSignedStreams([
          'https://cdn.example/a.m3u8?x=1&amp;y=2',
          'https://cdn.example/a.m3u8?x=1&y=2',
          '/rel/b.m3u8',
        ], base),
        [
          'https://cdn.example/a.m3u8?x=1&y=2',
          'https://www.javrate.com/rel/b.m3u8',
        ],
      );
    });

    test('extraction scripts see quoted-key and assignment shapes', () {
      final fetch = verificationFetchParseScript(
        'https://www.javrate.com/player/v2?payload=x',
      );
      expect(fetch, contains('initialSignedUrl'));
      expect(fetch, contains('signedUrl'));
      // Quoted key / assignment tolerant pattern, both scripts.
      expect(fetch, contains(r'''["']?initialSignedUrl["']?'''));
      expect(fetch, contains('[:=]'));
      // signedUrl directory form gains the playlist in JS.
      expect(fetch, contains('/playlist.m3u8'));
      final guard = verificationGuardScript(
        humanVerificationConfigs['javrate']!,
      );
      expect(guard, contains("const dtvSourceId = 'javrate';"));
      // Jable guard untouched.
      final jableGuard = verificationGuardScript(
        humanVerificationConfigs['jable']!,
      );
      expect(jableGuard, contains("const dtvSourceId = 'jable';"));
      expect(jableGuard, contains('const dtvDetailFrames = false;'));
    });

    test('generic scan ranks reference zone first, ad rejected', () {
      final ranked = verificationJavrateRankedStreams([
        'https://other.example/hls/master.m3u8',
        'https://cdn.avking.xyz/hls/a.m3u8',
        'https://other.example/preview.mp4',
      ]);
      expect(ranked.first, 'https://cdn.avking.xyz/hls/a.m3u8');
      expect(
        verificationJavrateStreamRejected(
          'https://cdn.example/ads/preroll.m3u8',
        ),
        isTrue,
      );
      expect(
        verificationJavrateStreamRejected('https://cdn.avking.xyz/hls/a.m3u8'),
        isFalse,
      );
    });

    test('fetch probe failure falls back to player activation', () {
      expect(
        verificationJavrateFetchProbeFallback(
          sourceId: 'javrate',
          allowedLine: true,
          navigatedFirst: false,
          embed: 'https://www.javrate.com/player/v2?payload=x',
        ),
        isTrue,
      );
      // Already navigated / unauthorized / ambient / other
      // sources keep their exact flow.
      expect(
        verificationJavrateFetchProbeFallback(
          sourceId: 'javrate',
          allowedLine: true,
          navigatedFirst: true,
          embed: 'https://www.javrate.com/player/v2?payload=x',
        ),
        isFalse,
      );
      expect(
        verificationJavrateFetchProbeFallback(
          sourceId: 'javrate',
          allowedLine: false,
          navigatedFirst: false,
          embed: 'https://www.javrate.com/player/v2?payload=x',
        ),
        isFalse,
      );
      expect(
        verificationJavrateFetchProbeFallback(
          sourceId: 'javrate',
          allowedLine: true,
          navigatedFirst: false,
          embed: 'https://other.example/embed/x',
        ),
        isFalse,
      );
      expect(
        verificationJavrateFetchProbeFallback(
          sourceId: 'jable',
          allowedLine: true,
          navigatedFirst: false,
          embed: 'https://www.javrate.com/player/v2?payload=x',
        ),
        isFalse,
      );
    });

    test('segment query propagation and playlist rewrite', () {
      // Chen log shape: playlist 200, bare segment lines 403
      // under every header shape; the signature is the
      // playlist query and must ride to variant/segment/key.
      expect(
        verificationPropagatePlaylistQuery(
          'https://cdn.example/hls/seg1.ts',
          'https://cdn.example/hls/playlist.m3u8?sig=abc',
        ),
        'https://cdn.example/hls/seg1.ts?sig=abc',
      );
      // A line with its own query is left exactly as named.
      expect(
        verificationPropagatePlaylistQuery(
          'https://cdn.example/hls/seg1.ts?own=1',
          'https://cdn.example/hls/playlist.m3u8?sig=abc',
        ),
        'https://cdn.example/hls/seg1.ts?own=1',
      );
      final rewritten = verificationJavrateRewritePlaylist(
        '#EXTM3U\n'
            '#EXT-X-STREAM-INF:BANDWIDTH=1\n'
            '720/index.m3u8\n'
            '#EXT-X-KEY:METHOD=AES-128,URI="key.bin"\n'
            '#EXTINF:6,\n'
            'seg1.ts\n',
        'https://cdn.example/hls/master.m3u8?sig=abc',
        (url) => 'proxy:$url',
      );
      expect(
        rewritten,
        contains('proxy:https://cdn.example/hls/720/index.m3u8?sig=abc'),
      );
      expect(
        rewritten,
        contains('URI="proxy:https://cdn.example/hls/key.bin?sig=abc"'),
      );
      expect(
        rewritten,
        contains('proxy:https://cdn.example/hls/seg1.ts?sig=abc'),
      );
    });

    test('short complete playlist is preview, window/feature not', () {
      String playlist(double seconds, {bool endlist = true}) =>
          '#EXTM3U\n#EXTINF:$seconds,\nseg.ts\n'
          '${endlist ? '#EXT-X-ENDLIST\n' : ''}';
      expect(verificationJavrateShortPreviewPlaylist(playlist(30)), isTrue);
      expect(verificationJavrateShortPreviewPlaylist(playlist(179)), isTrue);
      expect(verificationJavrateShortPreviewPlaylist(playlist(3600)), isFalse);
      // Sliding window without ENDLIST is not judged short.
      expect(
        verificationJavrateShortPreviewPlaylist(playlist(30, endlist: false)),
        isFalse,
      );
      expect(verificationJavrateShortPreviewPlaylist('#EXTM3U\n'), isFalse);
      // Definitive: a bound short preview never opens unprobed.
      expect(
        verificationJavrateProbeDisposition(
          bound: true,
          classes: const ['short-preview'],
        ),
        'fail',
      );
      expect(
        verificationJavrateProbeDisposition(
          bound: true,
          classes: const ['forbidden'],
        ),
        'open-bound-unprobed',
      );
    });
  });
}
