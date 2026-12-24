import 'dart:convert';

import 'package:crypto/crypto.dart' as crypto_lib;
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';

// javrate authorization-session reinforcement (structure
// facts only from fekilooo/javbrowser, no license, no code
// copied): a separate authorization session renews the
// short-lived CDN token without restarting playback, the
// refresh carries the player secret's issue time, and 429
// answers are waited out honoring Retry-After. Our gaps:
// the proxy replayed one merged cookie to every host and
// one dying token for the whole title, and the probe
// failed the line on the first 429.
void main() {
  const playerUrl = 'https://www.javrate.com/player/v2?payload=fixture';
  const signedUrl =
      'https://cdn.avking.xyz/20261222/asset/playlist.m3u8'
      '?token=old-token&expires=1000000060&token_path=/asset/';

  VerificationJavrateAuthConfig config() =>
      VerificationJavrateAuthConfig.fromExtracted({
        'apiSecret': 'fixture-secret',
        'apiSecretIssuedAt': 1000000000,
        'movieId': 'movie-fixture',
        'sessionId': 'session-fixture',
        'guidId': 'guid-fixture',
        'timeDiff': 0,
      }, playerUrl)!;

  group('javrate auth config extraction', () {
    test('complete config parses, incomplete refuses', () {
      expect(config().secretIssuedAt, 1000000000);
      expect(
        VerificationJavrateAuthConfig.fromExtracted({
          'apiSecret': 'x',
          'movieId': 'm',
        }, playerUrl),
        isNull,
      );
      expect(
        VerificationJavrateAuthConfig.fromExtracted(null, playerUrl),
        isNull,
      );
      // Issue time as string rides unchanged.
      final stringIssued = VerificationJavrateAuthConfig.fromExtracted({
        'apiSecret': 'x',
        'apiSecretIssuedAt': '1000000000',
        'movieId': 'm',
        'sessionId': 's',
      }, playerUrl);
      expect(stringIssued!.secretIssuedAt, '1000000000');
    });

    test('scripts extract the auth fields', () {
      final fetch = verificationFetchParseScript(playerUrl);
      expect(fetch, contains('javrateAuth'));
      expect(fetch, contains('apiSecretIssuedAt'));
      expect(fetch, contains('authField'));
    });
  });

  group('javrate renewal decision', () {
    test('inside last 12s renews, fresh does not, unsigned never', () {
      // expires=1000000060s; now 50s before expiry: fresh.
      expect(
        verificationJavrateNeedsRenewal(
          expiresSec: 1000000060,
          nowMs: 1000000010000,
        ),
        isFalse,
      );
      // 5s before expiry: renew.
      expect(
        verificationJavrateNeedsRenewal(
          expiresSec: 1000000060,
          nowMs: 1000000055000,
        ),
        isTrue,
      );
      expect(
        verificationJavrateNeedsRenewal(expiresSec: 0, nowMs: 0),
        isFalse,
      );
    });

    test('large player clock offset applies, small ignored', () {
      // Device clock 60s ahead of player clock: token with
      // 30s of player-clock life must not read as dead.
      expect(
        verificationJavrateNeedsRenewal(
          expiresSec: 1000000060,
          nowMs: 1000000090000,
          timeDiffMs: 60000,
        ),
        isFalse,
      );
      expect(
        verificationJavrateNeedsRenewal(
          expiresSec: 1000000060,
          nowMs: 1000000055000,
          timeDiffMs: 5000,
        ),
        isTrue,
      );
    });
  });

  group('javrate auth session isolation', () {
    test('cookies stay per-host, headers carry only own host', () {
      final session = VerificationJavrateAuthSession(
        config: config(),
        headers: const {'Referer': playerUrl, 'User-Agent': 'UA'},
        signedUrl: signedUrl,
        cookiesByHost: const {
          'cdn.avking.xyz': 'cdn=1',
          'www.javrate.com': 'site=2',
        },
      );
      expect(session.cookieFor('cdn.avking.xyz'), 'cdn=1');
      expect(session.cookieFor('www.javrate.com'), 'site=2');
      expect(session.cookieFor('other.example'), '');
      expect(session.headersFor('cdn.avking.xyz')['Cookie'], 'cdn=1');
      expect(
        session.headersFor('other.example').containsKey('Cookie'),
        isFalse,
      );
      // CDN Set-Cookie lands only in the CDN jar.
      session.absorbSetCookie('cdn.avking.xyz', ['token-cookie=3; Path=/']);
      expect(session.cookieFor('cdn.avking.xyz'), contains('token-cookie=3'));
      expect(session.cookieFor('www.javrate.com'), 'site=2');
    });

    test('authorize re-signs only this asset, foreign untouched', () {
      final session = VerificationJavrateAuthSession(
        config: config(),
        headers: const {},
        signedUrl: signedUrl,
      );
      final segment = session.authorize(
        'https://cdn.avking.xyz/20261222/asset/seg1.ts',
      );
      expect(segment, contains('token=old-token'));
      expect(segment, contains('expires=1000000060'));
      expect(
        session.authorize('https://cdn.avking.xyz/other/seg.ts'),
        'https://cdn.avking.xyz/other/seg.ts',
      );
      expect(
        session.authorize('https://ads.example/asset/seg.ts'),
        'https://ads.example/asset/seg.ts',
      );
    });
  });

  group('javrate token renewal', () {
    test('refresh posts issue time and signed body, swaps token', () async {
      Uri? seenUrl;
      Map<String, String>? seenHeaders;
      Map<String, dynamic>? seenBody;
      var nowMs = 1000000055000; // 5s of token life left
      final session = VerificationJavrateAuthSession(
        config: config(),
        headers: const {'User-Agent': 'UA'},
        signedUrl: signedUrl,
        cookiesByHost: const {
          'cdn.avking.xyz': 'cdn=1',
          'www.javrate.com': 'site=2',
        },
        nowMs: () => nowMs,
        transport: (url, headers, body) async {
          seenUrl = url;
          seenHeaders = headers;
          seenBody = jsonDecode(body) as Map<String, dynamic>;
          return (
            status: 200,
            body: jsonEncode({
              'data': {
                'token': 'new-token',
                'expires': 1000000120,
                'tokenPath': '%2Fasset%2F',
              },
            }),
            retryAfter: null as String?,
            setCookies: const <String>[],
          );
        },
      );
      expect(await session.ensureFresh(), isTrue);
      expect(seenUrl!.host, 'www.javrate.com');
      expect(seenUrl!.path, '/api/token/generate');
      // Only the player host's own cookie rides the refresh.
      expect(seenHeaders!['Cookie'], 'site=2');
      expect(seenBody!['apiSecretIssuedAt'], 1000000000);
      expect(seenBody!['timestamp'], 1000000055);
      final expectedSignature = base64Encode(
        crypto_lib.Hmac(
          crypto_lib.sha256,
          utf8.encode('fixture-secret'),
        ).convert(
          utf8.encode('movie-fixture|1000000055|session-fixture'),
        ).bytes,
      );
      expect(seenBody!['signature'], expectedSignature);
      // Fresh token authorizes segments; encoded tokenPath
      // was decoded once, not double-encoded.
      final segment = session.authorize(
        'https://cdn.avking.xyz/20261222/asset/seg2.ts',
      );
      expect(segment, contains('token=new-token'));
      expect(segment, contains('expires=1000000120'));
      expect(segment, isNot(contains('%252F')));
      // Still fresh: no second refresh.
      nowMs += 1000;
      expect(await session.ensureFresh(), isTrue);
    });

    test('concurrent ensureFresh shares one refresh', () async {
      var calls = 0;
      final session = VerificationJavrateAuthSession(
        config: config(),
        headers: const {},
        signedUrl: signedUrl,
        nowMs: () => 1000000055000,
        transport: (url, headers, body) async {
          calls++;
          await Future<void>.delayed(const Duration(milliseconds: 20));
          return (
            status: 200,
            body: jsonEncode({
              'data': {
                'token': 'new-token',
                'expires': 1000000120,
                'tokenPath': '/asset/',
              },
            }),
            retryAfter: null as String?,
            setCookies: const <String>[],
          );
        },
      );
      final results = await Future.wait([
        session.ensureFresh(),
        session.ensureFresh(),
        session.ensureFresh(force: true),
      ]);
      expect(results, everyElement(isTrue));
      expect(calls, 1);
    });

    test('403 from refresh stops renewal, failure backs off', () async {
      var calls = 0;
      final stopped = VerificationJavrateAuthSession(
        config: config(),
        headers: const {},
        signedUrl: signedUrl,
        nowMs: () => 1000000055000,
        transport: (url, headers, body) async {
          calls++;
          return (
            status: 403,
            body: '',
            retryAfter: null as String?,
            setCookies: const <String>[],
          );
        },
      );
      expect(await stopped.ensureFresh(), isFalse);
      expect(await stopped.ensureFresh(force: true), isFalse);
      expect(calls, 1);

      var failCalls = 0;
      final failing = VerificationJavrateAuthSession(
        config: config(),
        headers: const {},
        signedUrl: signedUrl,
        nowMs: () => 1000000055000,
        transport: (url, headers, body) async {
          failCalls++;
          return (
            status: 500,
            body: '',
            retryAfter: null as String?,
            setCookies: const <String>[],
          );
        },
      );
      expect(await failing.ensureFresh(), isFalse);
      // Inside the backoff window: no immediate retry.
      expect(await failing.ensureFresh(force: true), isFalse);
      expect(failCalls, 1);
    });
  });

  group('429 backoff', () {
    test('Retry-After seconds honored, capped, exponential floor', () {
      expect(
        verificationRateLimitDelay(retryAfter: '5', attempt: 0),
        const Duration(seconds: 5),
      );
      expect(
        verificationRateLimitDelay(retryAfter: '120', attempt: 0),
        const Duration(seconds: 15),
      );
      expect(
        verificationRateLimitDelay(attempt: 0),
        const Duration(seconds: 1),
      );
      expect(
        verificationRateLimitDelay(attempt: 2),
        const Duration(seconds: 4),
      );
      // A shorter Retry-After never undercuts the floor.
      expect(
        verificationRateLimitDelay(retryAfter: '1', attempt: 2),
        const Duration(seconds: 4),
      );
    });

    test('Retry-After HTTP date honored', () {
      final now = DateTime.utc(2026, 12, 22, 12);
      expect(
        verificationRateLimitDelay(
          retryAfter: 'Tue, 22 Dec 2026 12:00:07 GMT',
          attempt: 0,
          now: now,
        ),
        const Duration(seconds: 7),
      );
    });
  });
}
