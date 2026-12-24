// supjav-specific verification tests restored 2026-12-24
// (Chen directed re-adding supjav, superseding its deletion).
// Extracted from the pre-deletion supjav_verification_test.dart;
// generic groups that already live in human_verification_test.dart
// are not duplicated here.
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/app_build.dart';
import 'package:hgtv/catalog_browser.dart';
import 'package:hgtv/detail_screen.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/human_verification.dart';
import 'package:hgtv/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fixtures.dart';

class _CoverFixtureRepository extends FixtureRepository {
  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';
}

void main() {
  group('supjav verification allowlist', () {
    test('allows supjav and challenge hosts', () {
      expect(humanVerificationConfigs['supjav']!.hostAllowed('supjav.com'), isTrue);
      expect(humanVerificationConfigs['supjav']!.hostAllowed('www.supjav.com'), isTrue);
      expect(humanVerificationConfigs['supjav']!.hostAllowed('lk1.supremejav.com'), isTrue);
      expect(
        humanVerificationConfigs['supjav']!.hostAllowed('challenges.cloudflare.com'),
        isTrue,
      );
    });

    test('blocks lookalike and unrelated hosts', () {
      expect(humanVerificationConfigs['supjav']!.hostAllowed('supjav.com.evil.example'), isFalse);
      expect(humanVerificationConfigs['supjav']!.hostAllowed('notsupjav.com'), isFalse);
      expect(humanVerificationConfigs['supjav']!.hostAllowed('example.com'), isFalse);
    });
  });

  group('human verification registry', () {
    test('supjav and jable share the verification flow', () {
      expect(sourceNeedsHumanVerification('supjav'), isTrue);
      expect(sourceNeedsHumanVerification('jable'), isTrue);
      expect(sourceNeedsHumanVerification('hongguo'), isFalse);
      expect(
        humanVerificationConfigs['jable']!.hostAllowed('jable.tv'),
        isTrue,
      );
      expect(
        humanVerificationConfigs['jable']!.hostAllowed('supjav.com'),
        isFalse,
      );
    });
  });

  group('supjav SERVER button line collection', () {
    final config = humanVerificationConfigs['supjav']!;

    test('SERVER buttons are extracted by text, selected first', () {
      final buttons = verificationServerButtons([
        {
          'text': 'EVS',
          'attrs': {},
          'inServer': true,
          'selected': true,
          'index': 0,
        },
        {
          'text': 'VAS',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 1,
        },
        {
          'text': 'ST',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 2,
        },
        {
          'text': 'VOE',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 3,
        },
        {
          'text': 'LUC',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 4,
        },
        // Pagination / category controls are never server buttons.
        {
          'text': '2',
          'attrs': {},
          'inServer': false,
          'selected': false,
          'index': 5,
        },
        {
          'text': '有碼',
          'attrs': {'href': 'https://supjav.com/zh/category/x'},
          'inServer': false,
          'selected': false,
          'index': 6,
        },
      ]);
      expect(buttons.map((b) => b.name), ['EVS', 'VAS', 'ST', 'VOE', 'LUC']);
      expect(buttons.map((b) => b.elementIndex), [0, 1, 2, 3, 4]);
      expect(verificationServerClickOrder(buttons).map((b) => b.name), [
        'EVS',
        'VAS',
        'ST',
        'VOE',
        'LUC',
      ]);
    });

    test('click order starts at the selected server, then DOM order', () {
      final buttons = verificationServerButtons([
        {
          'text': 'EVS',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 0,
        },
        {
          'text': 'VAS',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 1,
        },
        {
          'text': 'ST',
          'attrs': {},
          'inServer': true,
          'selected': true,
          'index': 2,
        },
        {
          'text': 'VOE',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 3,
        },
      ]);
      expect(verificationServerClickOrder(buttons).map((b) => b.name), [
        'ST',
        'EVS',
        'VAS',
        'VOE',
      ]);
      // No selection marked: first button first.
      final unselected = verificationServerButtons([
        {
          'text': 'VAS',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 0,
        },
        {
          'text': 'EVS',
          'attrs': {},
          'inServer': true,
          'selected': false,
          'index': 1,
        },
      ]);
      expect(verificationServerClickOrder(unselected).map((b) => b.name), [
        'VAS',
        'EVS',
      ]);
    });

    test('supjav embed fetch 429/403 failure classification', () {
      String disposition({
        String sourceId = 'supjav',
        int status = 200,
        bool challenge = false,
        bool hasStreams = false,
      }) => verificationEmbedFetchDisposition(
        sourceId: sourceId,
        status: status,
        challenge: challenge,
        hasStreams: hasStreams,
      );
      // 429 fails the SERVER line at once (next server), never
      // navigates into the same limit.
      expect(disposition(status: 429), 'rate-limited');
      // 401/403 retries same-origin before any navigation.
      expect(disposition(status: 403), 'same-origin');
      expect(disposition(status: 401), 'same-origin');
      // A challenge body stays on the navigate/reveal path so
      // the user can complete it personally.
      expect(disposition(status: 403, challenge: true), 'parse');
      expect(disposition(status: 429, challenge: true), 'parse');
      // An answer already carrying a stream parses as before.
      expect(disposition(status: 403, hasStreams: true), 'parse');
      expect(disposition(status: 200), 'parse');
      expect(disposition(status: 404), 'parse');
      expect(disposition(status: 0), 'parse');
      // Other sources keep their exact flow; Jable untouched.
      expect(disposition(sourceId: 'jable', status: 429), 'parse');
      expect(disposition(sourceId: 'javrate', status: 403), 'parse');
    });

    test('supjav SERVER lines resolve in clicked order, ambient last', () {
      // Chen 2026-12-22 #2979: stuck at 正在解析播放串流. Lines
      // carried no SERVER attribution, so a dead ambient line
      // could burn its budget ahead of the selected EVS line.
      final ordered = verificationOrderSupjavLines(
        ['ambient', 'vas-line', 'evs-line', 'evs-line-2', 'unknown'],
        {
          'ambient': '',
          'vas-line': 'VAS',
          'evs-line': 'EVS',
          'evs-line-2': 'EVS',
          'unknown': 'XYZ',
        },
        ['EVS', 'VAS', 'ST', 'VOE', 'LUC'],
      );
      expect(ordered, [
        'evs-line',
        'evs-line-2',
        'vas-line',
        'unknown',
        'ambient',
      ]);
      // No clicks recorded: reference EVS/FST/VAS/LUC/VOE/TV/ST
      // priority (ST get_video last).
      expect(
        verificationOrderSupjavLines(
          ['luc', 'evs', 'st'],
          {'luc': 'LUC', 'evs': 'EVS', 'st': 'ST'},
          const [],
        ),
        ['evs', 'luc', 'st'],
      );
      // Duplicates collapse, first occurrence wins.
      expect(
        verificationOrderSupjavLines(['a', 'a', 'b'], {'a': 'EVS'}, ['EVS']),
        ['a', 'b'],
      );
    });

    test('supjav line budget bounds every stage, then next SERVER', () {
      // Stage caps inside one shared line budget.
      expect(
        verificationSupjavStageBudgetMs(stage: 'navigate', elapsedMs: 0),
        15000,
      );
      expect(
        verificationSupjavStageBudgetMs(stage: 'fetch', elapsedMs: 12000),
        5000,
      );
      expect(
        verificationSupjavStageBudgetMs(stage: 'same-origin', elapsedMs: 15000),
        5000,
      );
      // Budget exhausted: zero, the line fails and the next
      // SERVER gets its turn instead of another stage starting.
      expect(
        verificationSupjavStageBudgetMs(stage: 'fetch', elapsedMs: 20000),
        0,
      );
      expect(
        verificationSupjavStageBudgetMs(stage: 'navigate', elapsedMs: 99999),
        0,
      );
    });

    test('supjav allowed lines navigate first, others unchanged', () {
      expect(
        verificationSupjavNavigateFirst(sourceId: 'supjav', allowedLine: true),
        isTrue,
      );
      // Unknown-host lines stay fetch-parse-as-text only.
      expect(
        verificationSupjavNavigateFirst(sourceId: 'supjav', allowedLine: false),
        isFalse,
      );
      // Jable and every other source keep their exact flow.
      expect(
        verificationSupjavNavigateFirst(sourceId: 'jable', allowedLine: true),
        isFalse,
      );
      expect(
        verificationSupjavNavigateFirst(sourceId: 'getav', allowedLine: true),
        isFalse,
      );
    });

    test('ambient lines cannot fill the cap ahead of a SERVER line', () {
      final lines = [for (var i = 0; i < 9; i++) 'line$i'];
      final servers = {for (var i = 0; i < 9; i++) 'line$i': ''};
      // Full of ambient lines: the clicked EVS line evicts the
      // last ambient one instead of being rejected.
      expect(
        verificationSupjavLineEvictionIndex(
          lines: lines,
          lineServers: servers,
          server: 'EVS',
        ),
        8,
      );
      // Another ambient line is rejected at the cap.
      expect(
        verificationSupjavLineEvictionIndex(
          lines: lines,
          lineServers: servers,
          server: '',
        ),
        -2,
      );
      // All lines server-attributed: nothing is evicted.
      expect(
        verificationSupjavLineEvictionIndex(
          lines: lines,
          lineServers: {for (var i = 0; i < 9; i++) 'line$i': 'EVS'},
          server: 'VAS',
        ),
        -2,
      );
      // Below the cap admits without eviction.
      expect(
        verificationSupjavLineEvictionIndex(
          lines: ['a'],
          lineServers: const {},
          server: 'EVS',
        ),
        -1,
      );
    });

    test('supjav failure classes name why each SERVER died', () {
      expect(verificationSupjavFailureClass('timeout'), 'line-timeout');
      expect(verificationSupjavFailureClass('line-timeout'), 'line-timeout');
      expect(verificationSupjavFailureClass('rate-limited'), 'rate-limited');
      expect(verificationSupjavFailureClass('forbidden'), 'forbidden');
      expect(verificationSupjavFailureClass('hijack'), 'blocked-redirect');
      expect(verificationSupjavFailureClass('redirect'), 'blocked-redirect');
      expect(
        verificationSupjavFailureClass('challenge'),
        'challenge-unfinished',
      );
      expect(verificationSupjavFailureClass('nested'), 'nested-line');
      expect(verificationSupjavFailureClass('played'), 'played');
    });

    test('supjav fetch-parse aborts at its stage deadline', () {
      // The supjav stage budget rides the shared abortAfterMs
      // wiring (merged with the Windows javrate deadline).
      final bounded = verificationFetchParseScript(
        'https://embed.example/embed/x',
        abortAfterMs: 6000,
      );
      expect(bounded, contains('AbortController'));
      expect(bounded, contains('const dtvAbortAfterMs = 6000;'));
      expect(bounded, contains('AbortError'));
      // Default script (no budget/deadline) never aborts.
      final plain = verificationFetchParseScript(
        'https://embed.example/embed/x',
      );
      expect(plain, contains('const dtvAbortAfterMs = 0;'));
    });

    test('SERVER buttons are extracted by data-* attributes', () {
      final buttons = verificationServerButtons([
        // data-server names the button even with empty text.
        {
          'text': '',
          'attrs': {'data-server': 'evs'},
          'inServer': false,
          'selected': true,
          'index': 0,
        },
        // Short label + data-id line identity inside the row.
        {
          'text': 'Server 2',
          'attrs': {'data-id': 'vas-9'},
          'inServer': true,
          'selected': false,
          'index': 1,
        },
        // data-embed identity with a short label.
        {
          'text': 'VOE2',
          'attrs': {'data-embed': 'https://playrandom.click/embed/x'},
          'inServer': false,
          'selected': false,
          'index': 2,
        },
        // A data-server URL is a line address, never a label: the
        // known text wins and no URL reaches diagnostics.
        {
          'text': 'LUC',
          'attrs': {'data-server': 'https://playrandom.click/embed/y?t=secret'},
          'inServer': true,
          'selected': false,
          'index': 3,
        },
        // Duplicate identity collapses.
        {
          'text': 'EVS',
          'attrs': {'data-server': 'evs'},
          'inServer': true,
          'selected': false,
          'index': 4,
        },
      ]);
      expect(buttons.map((b) => b.name), ['EVS', 'SERVER2', 'VOE2', 'LUC']);
      expect(buttons.first.selected, isTrue);
      expect(
        verificationServerDiagnostic(
          servers: buttons.map((b) => b.name),
          clicked: const ['EVS'],
          lines: 1,
        ),
        'servers=EVS,SERVER2,VOE2,LUC clicked=EVS lines=1',
      );
    });

    test('ad iframe hosts never become lines, even embed-shaped', () {
      for (final url in [
        'https://go.mayzaent.com/embed/1',
        'https://pinkyplayground.example/embed/2',
        'https://go.mnaspm.com/player/3',
        'https://ads.go.mayzaent.net/stream/4',
        'https://upload18.to/embed/5',
      ]) {
        expect(verificationIsAdUrl(url), isTrue, reason: url);
        expect(verificationIsEmbedLine(config, url), isFalse, reason: url);
      }
      final lines = verificationEmbedLines(
        config,
        [
          'https://go.mayzaent.com/embed/1',
          'https://playrandom.click/embed/aaa',
        ],
        ['https://pinkyplayground.example/embed/2'],
        detailUrl: 'https://supjav.com/zh/video/abc-123',
      );
      expect(lines, ['https://playrandom.click/embed/aaa']);
      // Ad embeds are reported so Dart can log them blocked by
      // host; they are never authorized and never lines.
      final script = verificationGuardScript(config);
      expect(script, contains('mayzaent|pinkyplayground|mnaspm|upload18'));
      expect(script, contains("post('embed'"));
      expect(
        verificationEmbedUrlsIn(
          '<iframe src="https://go.mnaspm.com/embed/9"></iframe>'
          '<iframe src="https://playrandom.click/embed/aaa"></iframe>',
        ),
        ['https://go.mnaspm.com/embed/9', 'https://playrandom.click/embed/aaa'],
      );
    });

    test('SERVER click AJAX text yields embed lines', () {
      // The click answer carries iframe markup / escaped embed
      // addresses as response text, not a live iframe yet.
      expect(
        verificationEmbedUrlsIn(
          r'{"html":"<iframe src=\"https:\/\/lk1.supremejav.com\/embed\/b1\"></iframe>"}',
        ),
        ['https://lk1.supremejav.com/embed/b1'],
      );
      expect(
        verificationEmbedUrlsIn(
          'var u="https://rotated.example/embed/xyz?t=1";',
        ),
        ['https://rotated.example/embed/xyz?t=1'],
      );
      // Relative iframe sources resolve against the detail page.
      expect(
        verificationEmbedUrlsIn(
          '<iframe data-src="/embed/local"></iframe>',
          baseUrl: 'https://supjav.com/zh/video/abc-123',
        ),
        ['https://supjav.com/embed/local'],
      );
    });

    test('no SERVER buttons fails fast instead of waiting ~21s', () {
      // Settled detail page, nothing found: fail at the minimum
      // poll count once settled, hard cap well under 21s.
      expect(
        verificationDetailNoServerFastFail(
          effectivePolls: verificationDetailNoServerMinPolls,
          settledPolls: verificationDetailNoServerSettledPolls,
          hasServers: false,
          hasLines: false,
          challenge: false,
        ),
        isTrue,
      );
      expect(
        verificationDetailNoServerFastFail(
          effectivePolls: verificationDetailNoServerMaxPolls,
          settledPolls: 0,
          hasServers: false,
          hasLines: false,
          challenge: false,
        ),
        isTrue,
      );
      expect(
        verificationDetailNoServerMaxPolls * verificationDetailPollMs,
        lessThan(21000),
      );
      // Still loading / buttons present / lines present / real
      // challenge: never fast-fail.
      for (final args in [
        (polls: 4, settled: 3, servers: false, lines: false, challenge: false),
        (polls: 28, settled: 3, servers: true, lines: false, challenge: false),
        (polls: 28, settled: 3, servers: false, lines: true, challenge: false),
        (polls: 28, settled: 3, servers: false, lines: false, challenge: true),
      ]) {
        expect(
          verificationDetailNoServerFastFail(
            effectivePolls: args.polls,
            settledPolls: args.settled,
            hasServers: args.servers,
            hasLines: args.lines,
            challenge: args.challenge,
          ),
          isFalse,
        );
      }
    });

    test('each SERVER click wait is bounded', () {
      // New line + brief stability: move on early.
      expect(
        verificationServerWaitDone(waitPolls: 3, newLines: 1, settlePolls: 2),
        isTrue,
      );
      expect(
        verificationServerWaitDone(waitPolls: 3, newLines: 1, settlePolls: 1),
        isFalse,
      );
      // No line: bounded timeout, next server gets its turn.
      expect(
        verificationServerWaitDone(
          waitPolls: verificationServerWaitPolls,
          newLines: 0,
          settlePolls: 0,
        ),
        isTrue,
      );
      expect(
        verificationServerWaitPolls * verificationDetailPollMs,
        lessThan(4000),
      );
    });

    test('diagnostic format carries names/counts, never full URLs', () {
      final diag = verificationServerDiagnostic(
        servers: ['EVS', 'VAS', 'ST', 'VOE', 'LUC'],
        clicked: ['EVS'],
        lines: 0,
      );
      expect(diag, 'servers=EVS,VAS,ST,VOE,LUC clicked=EVS lines=0');
      final hostile = verificationServerDiagnostic(
        servers: ['https://playrandom.click/embed/x?t=secret'],
        clicked: ['EVS; cookie=cf_clearance=abc'],
        lines: 2,
      );
      expect(hostile, 'servers=- clicked=- lines=2');
      expect(
        verificationServerDiagnostic(
          servers: const [],
          clicked: const [],
          lines: 0,
        ),
        'servers=- clicked=- lines=0',
      );
    });

    test('click script hits only the tagged SERVER button', () {
      final script = verificationServerClickScript(2);
      expect(script, contains('[data-dtv-server="2"]'));
      expect(script, contains('el.click()'));
      // Anchor default navigation is prevented; the site AJAX
      // handler still runs and no navigation is triggered by us.
      expect(script, contains('e.preventDefault()'));
      expect(script, isNot(contains('location.href =')));
      expect(script, isNot(contains('location.assign')));
      final retry = verificationServerClickScript(2, mouseSequence: true);
      expect(retry, contains('mousedown'));
      expect(retry, contains('[data-dtv-server="2"]'));
    });

    test('detail page match ignores canonical prefix changes', () {
      expect(
        verificationDetailPageMatches(
          'https://supjav.com/zh/video/abc-123',
          'https://supjav.com/zh/video/abc-123/',
        ),
        isTrue,
      );
      expect(
        verificationDetailPageMatches(
          'https://supjav.com/zh/video/abc-123',
          'https://supjav.com/zh/',
        ),
        isFalse,
      );
    });
  });

  // Chen 2026-12-20 18:44: Jable normal, supjav cannot play —
  // 「播放線路不在允許清單（攔截 3 條）」. The embed zone rotated
  // off the static allowlist (supremejav.com / playrandom.click)
  // after the SERVER click. The host this title's SERVER AJAX
  // answer (or SERVER button data-*) names is authorized for this
  // play only; ad hosts and every other host stay blocked.
  group('dynamic embed host authorization', () {
    final config = humanVerificationConfigs['supjav']!;
    const detail = 'https://supjav.com/zh/479962.html';
    const rotated = 'https://rotated-embed.example/v/abc123';

    VerificationEmbedAuthorization bound() =>
        VerificationEmbedAuthorization()
          ..reset(generation: 7, detailUrl: detail);

    test('SERVER AJAX answer authorizes its new embed host and stream', () {
      final auth = bound();
      // Non-player-shaped path on an unknown host: blocked before
      // authorization, exactly the 18:44 failure.
      expect(verificationIsEmbedLine(config, rotated), isFalse);
      expect(verificationNavigationAllowed(config, rotated), isFalse);
      // The click's AJAX answer names it (JSON url field).
      final named = verificationEmbedUrlsIn(
        r'{"url":"https:\/\/rotated-embed.example\/v\/abc123"}',
      );
      expect(named, [rotated]);
      final newly = auth.authorizeUrls(
        config,
        named,
        via: 'server-ajax',
        generation: 7,
        detailUrl: detail,
        serverClickedAtMs: 2500,
        requestStartedAtMs: 2600,
        requestHost: 'supjav.com',
      );
      expect(newly, ['rotated-embed.example']);
      expect(auth.viaOf('rotated-embed.example'), 'server-ajax');
      // Now a full line: embed navigation/fetch-parse allowed,
      // top-level only to site + authorized embed + challenge.
      expect(
        verificationIsEmbedLine(
          config,
          rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
      expect(
        verificationEmbedLines(
          config,
          [rotated],
          const [],
          detailUrl: detail,
          authorizedEmbedHosts: auth.hosts,
        ),
        [rotated],
      );
      expect(
        verificationNavigationAllowed(
          config,
          rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
      expect(
        verificationDetailNavigationAllowed(
          config,
          rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
      expect(
        verificationRevealAllowed(
          config,
          challenge: true,
          url: rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
      // Its stream is accepted on the authorized embed host, and
      // a stream in the SERVER AJAX answer itself still counts.
      expect(
        verificationGuardAccepts(
          kind: 'stream',
          origin: 'dom',
          sourceId: 'supjav',
          pageHost: 'rotated-embed.example',
          pagePath: '/v/abc123',
          stage: 'navigate',
          detailUrl: detail,
          embedHost: 'rotated-embed.example',
          messageGeneration: 7,
          resolveGeneration: 7,
          streamUrl: 'https://cdn.example/479962.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
        ),
        isTrue,
      );
      expect(
        verificationGuardAccepts(
          kind: 'stream',
          origin: 'xhr',
          sourceId: 'supjav',
          pageHost: 'supjav.com',
          pagePath: '/zh/479962.html',
          stage: 'detail',
          detailUrl: detail,
          embedHost: '',
          messageGeneration: 7,
          resolveGeneration: 7,
          streamUrl: 'https://cdn.example/479962.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
          requestStartedAtMs: 2600,
          serverAjax: true,
          serverClickedAtMs: 2500,
        ),
        isTrue,
      );
      // Identity gates unchanged: detail ambient fetch hls and a
      // foreign (Jable) CDN stream are still rejected.
      expect(
        verificationGuardRejection(
          kind: 'stream',
          origin: 'fetch',
          sourceId: 'supjav',
          pageHost: 'supjav.com',
          pagePath: '/zh/479962.html',
          stage: 'detail',
          detailUrl: detail,
          embedHost: 'rotated-embed.example',
          messageGeneration: 7,
          resolveGeneration: 7,
          streamUrl: 'https://cdn.example/preview.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
        ),
        'detail-fetch-hls',
      );
      expect(
        verificationGuardRejection(
          kind: 'stream',
          origin: 'xhr',
          sourceId: 'supjav',
          pageHost: 'supjav.com',
          pagePath: '/zh/479962.html',
          stage: 'detail',
          detailUrl: detail,
          embedHost: '',
          messageGeneration: 7,
          resolveGeneration: 7,
          streamUrl: 'https://edge-hls.growcdnssedge.com/hls/x.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
          requestStartedAtMs: 2600,
          serverAjax: true,
          serverClickedAtMs: 2500,
        ),
        'foreign-cdn',
      );
    });

    test('SERVER button data-* authorizes its embed host', () {
      final buttons = verificationServerButtons([
        {
          'text': 'EVS',
          'attrs': {
            'data-link': rotated,
            'data-host': 'other-embed.example',
            // href is not data-*: it never authorizes anything.
            'href': 'https://href-only.example/v/x',
          },
          'inServer': true,
          'selected': true,
          'index': 0,
        },
      ]);
      expect(buttons.single.embedUrls, [rotated]);
      expect(buttons.single.embedHosts, ['other-embed.example']);
      final auth = bound();
      final newly = [
        ...auth.authorizeUrls(
          config,
          buttons.single.embedUrls,
          via: 'server-data',
          generation: 7,
          detailUrl: detail,
        ),
        ...auth.authorizeHosts(
          config,
          buttons.single.embedHosts,
          via: 'server-data',
          generation: 7,
          detailUrl: detail,
        ),
      ];
      expect(newly, ['rotated-embed.example', 'other-embed.example']);
      expect(auth.viaOf('other-embed.example'), 'server-data');
      expect(auth.isAuthorized('href-only.example'), isFalse);
      expect(
        verificationNavigationAllowed(
          config,
          'https://href-only.example/v/x',
          authorizedEmbedHosts: auth.hosts,
        ),
        isFalse,
      );
    });

    test('ad hosts in the AJAX answer are still rejected', () {
      final auth = bound();
      for (final url in [
        'https://go.mayzaent.com/embed/1',
        'https://pinkyplayground.example/v/2',
        'https://go.mnaspm.com/player/3',
        'https://upload18.to/login',
      ]) {
        expect(
          auth.authorizeUrls(
            config,
            [url],
            via: 'server-ajax',
            generation: 7,
            detailUrl: detail,
            serverClickedAtMs: 2500,
            requestStartedAtMs: 2600,
            requestHost: 'supjav.com',
          ),
          isEmpty,
          reason: url,
        );
        expect(auth.isAuthorized(Uri.parse(url).host), isFalse, reason: url);
        // Even a manually forced authorized set cannot unblock an
        // ad host line/navigation/reveal.
        final forced = {Uri.parse(url).host};
        expect(
          verificationIsEmbedLine(config, url, authorizedEmbedHosts: forced),
          isFalse,
          reason: url,
        );
        expect(
          verificationNavigationAllowed(
            config,
            url,
            authorizedEmbedHosts: forced,
          ),
          isFalse,
          reason: url,
        );
        expect(
          verificationRevealAllowed(
            config,
            challenge: true,
            url: url,
            authorizedEmbedHosts: forced,
          ),
          isFalse,
          reason: url,
        );
      }
      expect(auth.hosts, isEmpty);
    });

    test('authorization never crosses plays, slugs, or click timing', () {
      final auth = bound();
      expect(
        auth.authorizeUrls(
          config,
          [rotated],
          via: 'server-ajax',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2600,
          requestHost: 'supjav.com',
        ),
        ['rotated-embed.example'],
      );
      // Next play: reset drops it; the old generation cannot
      // re-authorize inside the new play.
      auth.reset(generation: 8, detailUrl: 'https://supjav.com/zh/111.html');
      expect(auth.hosts, isEmpty);
      expect(auth.isAuthorized('rotated-embed.example'), isFalse);
      expect(
        verificationNavigationAllowed(
          config,
          rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isFalse,
      );
      expect(
        auth.authorizeUrls(
          config,
          [rotated],
          via: 'server-ajax',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2600,
          requestHost: 'supjav.com',
        ),
        isEmpty,
      );
      // Wrong slug, request before the click, and ambient (non
      // SERVER) provenance authorize nothing.
      final auth2 = bound();
      expect(
        auth2.authorizeUrls(
          config,
          [rotated],
          via: 'server-ajax',
          generation: 7,
          detailUrl: 'https://supjav.com/zh/999.html',
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2600,
          requestHost: 'supjav.com',
        ),
        isEmpty,
      );
      expect(
        auth2.authorizeUrls(
          config,
          [rotated],
          via: 'server-ajax',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2400,
          requestHost: 'supjav.com',
        ),
        isEmpty,
      );
      expect(
        auth2.authorizeUrls(
          config,
          [rotated],
          via: 'dom',
          generation: 7,
          detailUrl: detail,
        ),
        isEmpty,
      );
      // A fetch to a foreign host after the click (ad/analytics,
      // or our own fetch-parse of an embed page) is not the
      // SERVER AJAX answer and authorizes nothing.
      expect(
        auth2.authorizeUrls(
          config,
          [rotated],
          via: 'server-ajax',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2600,
          requestHost: 'rotated-embed.example',
        ),
        isEmpty,
      );
      expect(auth2.hosts, isEmpty);
      // Revoke at play end drops everything.
      auth2.authorizeUrls(
        config,
        [rotated],
        via: 'server-data',
        generation: 7,
        detailUrl: detail,
      );
      expect(auth2.hosts, isNotEmpty);
      auth2.revoke();
      expect(auth2.hosts, isEmpty);
      expect(
        auth2.isAuthorized('rotated-embed.example', generation: 7),
        isFalse,
      );
    });

    test('unauthorized hosts stay blocked; implausible hosts never '
        'authorize', () {
      final auth = bound();
      // Arbitrary navigation to an unknown host is still blocked,
      // and a player-shaped unknown line is fetch-parse only.
      expect(
        verificationNavigationAllowed(config, 'https://unknown.example/v/x'),
        isFalse,
      );
      expect(
        verificationDetailNavigationAllowed(
          config,
          'https://unknown.example/v/x',
        ),
        isFalse,
      );
      expect(
        verificationIsEmbedLine(config, 'https://unknown.example/embed/x'),
        isTrue,
      );
      expect(
        verificationNavigationAllowed(
          config,
          'https://unknown.example/embed/x',
        ),
        isFalse,
      );
      for (final url in [
        'https://127.0.0.1/v/x',
        'https://192.168.1.5/v/x',
        'https://localhost/v/x',
        'https://player.local/v/x',
        'https://supjav.com/zh/479962.html',
        'https://playrandom.click/embed/x',
        'https://cdn.example/movie.m3u8',
        'http://rotated-embed.example/v/x',
      ]) {
        expect(
          auth.authorizeUrls(
            config,
            [url],
            via: 'server-ajax',
            generation: 7,
            detailUrl: detail,
            serverClickedAtMs: 2500,
            requestStartedAtMs: 2600,
            requestHost: 'supjav.com',
          ),
          isEmpty,
          reason: url,
        );
      }
      expect(auth.hosts, isEmpty);
    });

    test('guard scans SERVER AJAX shapes and mirrors authorized hosts', () {
      final script = verificationGuardScript(config);
      expect(script, contains('serverAjax'));
      expect(script, contains('namedRes'));
      expect(script, contains('__dtvAuthorizedEmbedHosts'));
      expect(
        verificationAuthorizedEmbedHostsScript({'b.example', 'a.example'}),
        contains('["a.example","b.example"]'),
      );
      // AJAX answer shapes naming a rotated embed address.
      expect(
        verificationEmbedUrlsIn(
          '<div data-link="https://rotated-embed.example/v/abc123"></div>',
        ),
        [rotated],
      );
      expect(
        verificationEmbedUrlsIn(
          'iframe.src = "https://rotated-embed.example/v/abc123";',
        ),
        [rotated],
      );
    });

    // Chen 2026-12-20 #2960: 攔截 7 條，dynamic authorization
    // never fired. Three timing/provenance holes: (1) the guard's
    // seen-set let a DOM-scan sighting suppress the SERVER AJAX
    // report of the same embed address; (2) the mouse retry /
    // next SERVER click overwrote the click stamp, so a slow
    // first click's AJAX answer bound against a later stamp and
    // was rejected; (3) when the click handler builds the embed
    // address in page JS, no AJAX text names it at all — only
    // the inserted player iframe does.
    test('slow SERVER AJAX binds to its own click, not the retry', () {
      // Clicks: EVS at 2500, mouse retry at 3900, VAS at 5300.
      // The EVS request started at 2600 and its answer lands
      // after the retry stamp.
      final clicks = [2500, 3900, 5300];
      expect(verificationEffectiveServerClickMs(clicks, 2600), 2500);
      expect(verificationEffectiveServerClickMs(clicks, 4000), 3900);
      expect(verificationEffectiveServerClickMs(clicks, 2400), 0);
      expect(verificationEffectiveServerClickMs(const [], 2600), 0);
      final auth = bound();
      expect(
        auth.authorizeUrls(
          config,
          [rotated],
          via: 'server-ajax',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: verificationEffectiveServerClickMs(clicks, 2600),
          requestStartedAtMs: 2600,
          requestHost: 'supjav.com',
        ),
        ['rotated-embed.example'],
      );
      // Same-millisecond request (guard marks reqAt >= click)
      // also authorizes; a request before any click does not.
      final auth2 = bound();
      expect(
        auth2.authorizeUrls(
          config,
          [rotated],
          via: 'server-ajax',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2500,
          requestHost: 'supjav.com',
        ),
        ['rotated-embed.example'],
      );
    });

    test('guard seen-set keeps AJAX provenance over DOM sighting', () {
      final script = verificationGuardScript(config);
      // Dedup key carries provenance, so the ajax report posts
      // even when the DOM scan saw the address first.
      expect(script, contains("meta.serverAjax) ? 'ajax' : 'dom'"));
      expect(script, contains('seenEmbed.has(key)'));
    });

    test('post-click embed frame authorizes before capture', () {
      // Frames on the detail page before the first click: an ad
      // slot and an ambient embed. After clicking EVS, the
      // player iframe appears on the rotated host (non-player
      // path, so it was exactly the blocked 攔截 line).
      final preClick = {
        'https://go.mayzaent.com/banner/1',
        'https://ambient.example/v/old',
      };
      final postClick = verificationPostClickEmbedFrames(
        embedLikeFrames: ['https://ambient.example/v/old', rotated, rotated],
        preClickFrames: preClick,
        serverClicked: true,
      );
      expect(postClick, [rotated]);
      // No click yet: nothing is eligible.
      expect(
        verificationPostClickEmbedFrames(
          embedLikeFrames: [rotated],
          preClickFrames: const {},
          serverClicked: false,
        ),
        isEmpty,
      );
      // Blocked as a line before authorization...
      expect(verificationIsEmbedLine(config, rotated), isFalse);
      expect(verificationNavigationAllowed(config, rotated), isFalse);
      // ...authorized in the same poll, bound to slug/gen and
      // to the click that inserted it, then a full line.
      final auth = bound();
      expect(
        auth.authorizeUrls(
          config,
          postClick,
          via: 'server-frame',
          generation: 7,
          detailUrl: detail,
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2850,
          requestHost: 'supjav.com',
        ),
        ['rotated-embed.example'],
      );
      expect(auth.viaOf('rotated-embed.example'), 'server-frame');
      expect(
        verificationIsEmbedLine(
          config,
          rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
      expect(
        verificationNavigationAllowed(
          config,
          rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
      // Wrong slug, wrong generation, seen before the click, or
      // off the source detail page: no authorization. Known ad
      // hosts stay blocked even as post-click frames.
      for (final attempt in [
        (
          generation: 7,
          detailUrl: 'https://supjav.com/zh/999.html',
          clickedAt: 2500,
          seenAt: 2850,
          pageHost: 'supjav.com',
          url: rotated,
        ),
        (
          generation: 8,
          detailUrl: detail,
          clickedAt: 2500,
          seenAt: 2850,
          pageHost: 'supjav.com',
          url: rotated,
        ),
        (
          generation: 7,
          detailUrl: detail,
          clickedAt: 2500,
          seenAt: 2400,
          pageHost: 'supjav.com',
          url: rotated,
        ),
        (
          generation: 7,
          detailUrl: detail,
          clickedAt: 0,
          seenAt: 2850,
          pageHost: 'supjav.com',
          url: rotated,
        ),
        (
          generation: 7,
          detailUrl: detail,
          clickedAt: 2500,
          seenAt: 2850,
          pageHost: 'rotated-embed.example',
          url: rotated,
        ),
        (
          generation: 7,
          detailUrl: detail,
          clickedAt: 2500,
          seenAt: 2850,
          pageHost: 'supjav.com',
          url: 'https://go.mayzaent.com/embed/1',
        ),
        (
          generation: 7,
          detailUrl: detail,
          clickedAt: 2500,
          seenAt: 2850,
          pageHost: 'supjav.com',
          url: 'https://upload18.to/login',
        ),
      ]) {
        final rejected = bound();
        expect(
          rejected.authorizeUrls(
            config,
            [attempt.url],
            via: 'server-frame',
            generation: attempt.generation,
            detailUrl: attempt.detailUrl,
            serverClickedAtMs: attempt.clickedAt,
            requestStartedAtMs: attempt.seenAt,
            requestHost: attempt.pageHost,
          ),
          isEmpty,
          reason: '$attempt',
        );
        expect(rejected.hosts, isEmpty, reason: '$attempt');
      }
      // Next play drops the frame-authorized host like any other.
      auth.reset(generation: 8, detailUrl: 'https://supjav.com/zh/111.html');
      expect(auth.hosts, isEmpty);
      expect(
        verificationNavigationAllowed(
          config,
          rotated,
          authorizedEmbedHosts: auth.hosts,
        ),
        isFalse,
      );
    });
  });

  // Chen 2026-12-21 #2970: supjav 播放解析失敗「播放線路不在
  // 允許清單（攔截 6 條）」again. Every SERVER line was a frame
  // on the detail page, but its path was not player-shaped and
  // its class generic, no AJAX text named it and the buttons
  // carried no data-* address, so no authorization path ever
  // covered the host the page itself was using. The detail
  // page's own player frame is now the evidence (detail-frame),
  // with same-zone redirect and nested-layer authorization for
  // hosts only named after a line was parsed.
  group('detail-frame embed authorization (Chen 2026-12-21)', () {
    final config = humanVerificationConfigs['supjav']!;
    const detail = 'https://supjav.com/zh/479962.html';

    VerificationEmbedAuthorization bound() =>
        VerificationEmbedAuthorization()
          ..reset(generation: 7, detailUrl: detail);

    VerificationDetailFrame frame(
      String url, {
      int width = 960,
      int height = 540,
      bool embedLike = false,
      bool playerContainer = false,
      bool adContainer = false,
    }) => VerificationDetailFrame(
      url: url,
      width: width,
      height: height,
      embedLike: embedLike,
      playerContainer: playerContainer,
      adContainer: adContainer,
    );

    test('generic-class non-player-path player frame authorizes', () {
      // The #2970 shape: rotated host, /v/<id> path, generic
      // class (not embed-like), but a player-sized box inside
      // the player container, appearing after the SERVER click.
      const line = 'https://zone-a.example/v/abc123';
      expect(verificationIsEmbedLine(config, line), isFalse);
      final candidates = verificationDetailFrameCandidates(
        config,
        [frame(line, playerContainer: true)],
        preClickFrames: const {'https://ambient.example/banner'},
        serverClicked: true,
      );
      expect(candidates, [line]);
      final auth = bound();
      expect(
        auth.authorizeUrls(
          config,
          candidates,
          via: 'detail-frame',
          generation: 7,
          detailUrl: detail,
          requestHost: 'supjav.com',
        ),
        ['zone-a.example'],
      );
      expect(auth.viaOf('zone-a.example'), 'detail-frame');
      // Full line now: navigation (play-icon click) allowed,
      // not just fetch-parse as text.
      expect(
        verificationIsEmbedLine(config, line, authorizedEmbedHosts: auth.hosts),
        isTrue,
      );
      expect(
        verificationNavigationAllowed(
          config,
          line,
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
    });

    test('pre-click default player counts, ad slots never do', () {
      const player = 'https://zone-a.example/v/abc123';
      final candidates = verificationDetailFrameCandidates(
        config,
        [
          // Selected server's default player, already present
          // before any click, player-sized.
          frame(player),
          // Banner and rectangle ad slots.
          frame(
            'https://ads.example/banner/1',
            width: 728,
            height: 90,
            adContainer: true,
          ),
          frame('https://ads.example/rect/1', width: 300, height: 250),
          // Hidden popunder, even inside a player container.
          frame(
            'https://pop.example/x',
            width: 1,
            height: 1,
            playerContainer: true,
          ),
          // Known ad host wearing a player box.
          frame('https://go.mayzaent.com/v/1', playerContainer: true),
          // Source/challenge frames are not embed lines.
          frame('https://supjav.com/zh/479962.html', playerContainer: true),
          frame(
            'https://challenges.cloudflare.com/cdn-cgi/challenge',
            playerContainer: true,
          ),
        ],
        preClickFrames: const {},
        serverClicked: false,
      );
      expect(candidates, [player]);
    });

    test('post-click changed frame counts without player shape', () {
      // Small-ish box, no container hint, non-player path: the
      // only evidence is that this frame appeared after the
      // SERVER click and was not on the page before it.
      const line = 'https://zone-b.example/watch/xyz';
      final candidates = verificationDetailFrameCandidates(
        config,
        [frame(line, width: 320, height: 120)],
        preClickFrames: const {'https://ambient.example/v/old'},
        serverClicked: true,
      );
      expect(candidates, [line]);
      // The same frame already present before the click, with
      // no player evidence, does not authorize.
      expect(
        verificationDetailFrameCandidates(
          config,
          [frame(line, width: 320, height: 120)],
          preClickFrames: const {line},
          serverClicked: true,
        ),
        isEmpty,
      );
      // http frame addresses upgrade to https lines.
      expect(
        verificationDetailFrameCandidates(
          config,
          [frame('http://zone-b.example/watch/xyz', playerContainer: true)],
          preClickFrames: const {},
          serverClicked: false,
        ),
        [line],
      );
    });

    test('frame rows parse extraction evidence, drop malformed', () {
      final frames = verificationDetailFrames([
        {
          'url': 'https://zone-a.example/v/1',
          'width': 960,
          'height': 540,
          'embedLike': false,
          'playerContainer': true,
          'adContainer': false,
        },
        {'url': 'about:blank'},
        'junk',
      ]);
      expect(frames.single.playerSized, isTrue);
      expect(frames.single.playerContainer, isTrue);
    });

    test('same-zone redirect authorizes, off-zone is a hijack', () {
      final auth = bound();
      auth.authorizeUrls(
        config,
        ['https://www.zone-a.example/v/abc123'],
        via: 'detail-frame',
        generation: 7,
        detailUrl: detail,
      );
      // Sibling subdomain redirect: same line moving.
      expect(
        verificationSameEmbedZone('play.zone-a.example', 'www.zone-a.example'),
        isTrue,
      );
      expect(
        auth.authorizeUrls(
          config,
          ['https://play.zone-a.example/v/abc123'],
          via: 'embed-redirect',
          generation: 7,
          detailUrl: detail,
          parentHost: 'www.zone-a.example',
        ),
        ['play.zone-a.example'],
      );
      // Unrelated domain: never authorized this way; the line
      // fails and the next server is tried.
      expect(
        verificationSameEmbedZone('elsewhere.example', 'www.zone-a.example'),
        isFalse,
      );
      expect(
        auth.authorizeUrls(
          config,
          ['https://elsewhere.example/v/abc123'],
          via: 'embed-redirect',
          generation: 7,
          detailUrl: detail,
          parentHost: 'www.zone-a.example',
        ),
        isEmpty,
      );
      // Ad host inside the same zone shape stays blocked, and a
      // parent that was never authorized vouches for nothing.
      expect(
        auth.authorizeUrls(
          config,
          ['https://go.mayzaent.com/v/1'],
          via: 'embed-redirect',
          generation: 7,
          detailUrl: detail,
          parentHost: 'www.zone-a.example',
        ),
        isEmpty,
      );
      final unbound = bound();
      expect(
        unbound.authorizeUrls(
          config,
          ['https://play.zone-a.example/v/abc123'],
          via: 'embed-redirect',
          generation: 7,
          detailUrl: detail,
          parentHost: 'www.zone-a.example',
        ),
        isEmpty,
      );
    });

    test('provider redirect chain authorizes cross-zone hop', () {
      // Chen #2985: the supremejav line address 302s cross-zone
      // to the provider; same-zone-only prevented that hop and
      // every SERVER line timed out on the redirector page.
      bool decide({
        String sourceId = 'supjav',
        String stage = 'navigate',
        bool parent = true,
        String host = 'voe.example',
        int hops = 0,
        int elapsed = 800,
        bool landed = false,
        bool viaFetch = false,
      }) => verificationSupjavProviderRedirect(
        sourceId: sourceId,
        stage: stage,
        parentKnownOrAuthorized: parent,
        candidateHost: host,
        hopsUsed: hops,
        elapsedSinceLineLoadMs: elapsed,
        landed: landed,
        viaFetch: viaFetch,
      );
      expect(decide(), isTrue);
      // VOE's second JS hop from the authorized provider page.
      expect(decide(hops: 1, landed: true, elapsed: 3000), isTrue);
      // A landed page's first off-zone navigation is an ad
      // script, not the line's redirect chain.
      expect(decide(landed: true), isFalse);
      // Bounded hops and load window.
      expect(decide(hops: 2, landed: true), isFalse);
      expect(decide(elapsed: 20000), isFalse);
      expect(decide(elapsed: -1), isFalse);
      // Parent must be the known/authorized line host; ad hosts
      // and other sources never qualify.
      expect(decide(parent: false), isFalse);
      expect(decide(host: 'go.mayzaent.com'), isFalse);
      expect(decide(sourceId: 'jable'), isFalse);
      expect(decide(stage: 'detail'), isFalse);
      // Fetch finalUrl is the same HTTP chain read as text; its
      // provenance survives the navigate stage before it.
      expect(decide(viaFetch: true, elapsed: 60000, landed: true), isTrue);
      expect(decide(viaFetch: true, hops: 2), isFalse);

      // Authorization binding: slug+generation+parent, cross-zone
      // only through server-redirect.
      final auth = bound();
      expect(
        auth.authorizeUrls(
          config,
          ['https://voe.example/e/abc123'],
          via: 'server-redirect',
          generation: 7,
          detailUrl: detail,
          parentHost: 'lk1.supremejav.com',
        ),
        ['voe.example'],
      );
      expect(auth.isAuthorized('voe.example', generation: 7), isTrue);
      expect(auth.isAuthorized('voe.example', generation: 8), isFalse);
      final wrongSlug = bound();
      expect(
        wrongSlug.authorizeUrls(
          config,
          ['https://voe.example/e/abc123'],
          via: 'server-redirect',
          generation: 7,
          detailUrl: 'https://supjav.com/zh/video/other-999',
          parentHost: 'lk1.supremejav.com',
        ),
        isEmpty,
      );
      final unboundParent = bound();
      expect(
        unboundParent.authorizeUrls(
          config,
          ['https://voe.example/e/abc123'],
          via: 'server-redirect',
          generation: 7,
          detailUrl: detail,
          parentHost: 'random.example',
        ),
        isEmpty,
      );
    });

    test('data-link constructs the bound SERVER line', () {
      expect(
        verificationSupjavServerLineUrl('EVS', 'a1b2c3d4e5f6'),
        'https://lk1.supremejav.com/supjav.php?l=a1b2c3d4e5f6',
      );
      expect(
        verificationSupjavServerLineUrl('FST', 'a1b2c3d4e5f6'),
        isNotEmpty,
      );
      // Unknown server, URL-shaped or short token: nothing.
      expect(verificationSupjavServerLineUrl('XYZ', 'a1b2c3d4e5f6'), '');
      expect(
        verificationSupjavServerLineUrl('EVS', 'https://evil.example/x'),
        '',
      );
      expect(verificationSupjavServerLineUrl('EVS', 'short'), '');
      // Buttons carry data-link through extraction rows.
      final buttons = verificationServerButtons([
        {
          'text': 'FST',
          'index': 0,
          'inServer': true,
          'selected': false,
          'attrs': {'data-link': 'a1b2c3d4e5f6', 'class': 'btn-server'},
        },
        {
          'text': 'TV',
          'index': 1,
          'inServer': true,
          'selected': false,
          'attrs': {'data-link': 'f6e5d4c3b2a1'},
        },
      ]);
      expect(buttons.map((b) => b.name), ['FST', 'TV']);
      expect(buttons.first.dataLink, 'a1b2c3d4e5f6');
      // Reference priority EVS,FST,VAS,LUC,VOE,TV,ST for lines
      // with no click order yet; ST (get_video) last.
      final ordered = verificationOrderSupjavLines(
        ['st', 'voe', 'fst', 'evs', 'tv', 'luc', 'vas'],
        {
          'st': 'ST',
          'voe': 'VOE',
          'fst': 'FST',
          'evs': 'EVS',
          'tv': 'TV',
          'luc': 'LUC',
          'vas': 'VAS',
        },
        const [],
      );
      expect(ordered, ['evs', 'fst', 'vas', 'luc', 'voe', 'tv', 'st']);
    });

    test('guard keeps provider scripts and play click for supjav', () {
      final script = verificationGuardScript(config);
      expect(script, contains('script-kept'));
      expect(script, contains('click-play-pass'));
      // Jable guard: supjav branches are flag-gated off.
      final jable = verificationGuardScript(humanVerificationConfigs['jable']!);
      expect(jable, contains('const dtvDetailFrames = false;'));
    });

    test('nested layer authorizes only from an authorized parent', () {
      final auth = bound();
      // Parent not authorized yet: nested naming means nothing.
      expect(
        auth.authorizeUrls(
          config,
          ['https://inner.example/v/abc123'],
          via: 'embed-nested',
          generation: 7,
          detailUrl: detail,
          parentHost: 'zone-a.example',
        ),
        isEmpty,
      );
      auth.authorizeUrls(
        config,
        ['https://zone-a.example/v/abc123'],
        via: 'detail-frame',
        generation: 7,
        detailUrl: detail,
      );
      // Authorization registered after the parent line was
      // parsed still covers its nested player layer.
      expect(
        auth.authorizeUrls(
          config,
          ['https://inner.example/v/abc123'],
          via: 'embed-nested',
          generation: 7,
          detailUrl: detail,
          parentHost: 'zone-a.example',
        ),
        ['inner.example'],
      );
      expect(
        verificationNavigationAllowed(
          config,
          'https://inner.example/v/abc123',
          authorizedEmbedHosts: auth.hosts,
        ),
        isTrue,
      );
    });

    test('every SERVER line authorizes for multi-server fallback', () {
      // Five servers, five rotated hosts, all generic frames:
      // all become lines, best evidence first, so a hijacked
      // first line still leaves the rest to try.
      final servers = [
        for (var i = 0; i < 5; i++)
          frame('https://zone-$i.example/v/abc123', playerContainer: i == 0),
      ];
      final candidates = verificationDetailFrameCandidates(
        config,
        servers,
        preClickFrames: const {},
        serverClicked: true,
      );
      expect(candidates.length, 5);
      expect(candidates.first, 'https://zone-0.example/v/abc123');
      final auth = bound();
      final newly = auth.authorizeUrls(
        config,
        candidates,
        via: 'detail-frame',
        generation: 7,
        detailUrl: detail,
      );
      expect(newly.length, 5);
      final lines = verificationEmbedLines(
        config,
        candidates,
        const [],
        detailUrl: detail,
        authorizedEmbedHosts: auth.hosts,
      );
      expect(lines.length, 5);
    });

    test('stream inside detail player iframe is accepted', () {
      // SERVER click -> player iframe -> play icon: the stream
      // report comes from the authorized embed host while the
      // resolve stage is still detail and no line is being
      // navigated yet. It must not die as wrong-slug.
      expect(
        verificationGuardAccepts(
          kind: 'stream',
          origin: 'fetch',
          sourceId: 'supjav',
          pageHost: 'zone-a.example',
          pagePath: '/v/abc123',
          stage: 'detail',
          detailUrl: detail,
          embedHost: '',
          messageGeneration: 7,
          resolveGeneration: 7,
          streamUrl: 'https://cdn.example/479962.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
          embedHosts: {'zone-a.example'},
        ),
        isTrue,
      );
      // An unauthorized unknown host reporting a stream during
      // detail collection is still rejected.
      expect(
        verificationGuardRejection(
          kind: 'stream',
          origin: 'fetch',
          sourceId: 'supjav',
          pageHost: 'unknown.example',
          pagePath: '/v/abc123',
          stage: 'detail',
          detailUrl: detail,
          embedHost: '',
          messageGeneration: 7,
          resolveGeneration: 7,
          streamUrl: 'https://cdn.example/479962.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
          embedHosts: {'zone-a.example'},
        ),
        'wrong-slug',
      );
    });

    test('authorization never carries across titles or sources', () {
      final auth = bound();
      auth.authorizeUrls(
        config,
        ['https://zone-a.example/v/abc123'],
        via: 'detail-frame',
        generation: 7,
        detailUrl: detail,
      );
      // supjav title A -> Jable -> supjav title B: each play
      // resets, so title A's embed zone authorizes nothing for
      // the next poster.
      auth.reset(generation: 8, detailUrl: 'https://jable.tv/videos/x/');
      expect(auth.hosts, isEmpty);
      auth.reset(generation: 9, detailUrl: 'https://supjav.com/zh/111.html');
      expect(auth.isAuthorized('zone-a.example'), isFalse);
      expect(
        verificationNavigationAllowed(
          config,
          'https://zone-a.example/v/abc123',
          authorizedEmbedHosts: auth.hosts,
        ),
        isFalse,
      );
      // Wrong slug / wrong generation detail-frame attempts
      // authorize nothing.
      expect(
        auth.authorizeUrls(
          config,
          ['https://zone-a.example/v/abc123'],
          via: 'detail-frame',
          generation: 9,
          detailUrl: detail,
        ),
        isEmpty,
      );
      expect(
        auth.authorizeUrls(
          config,
          ['https://zone-a.example/v/abc123'],
          via: 'detail-frame',
          generation: 7,
          detailUrl: 'https://supjav.com/zh/111.html',
        ),
        isEmpty,
      );
    });

    test('guard widening is supjav-only, Jable guard unchanged', () {
      final supjavGuard = verificationGuardScript(config);
      expect(supjavGuard, contains('const dtvDetailFrames = true;'));
      expect(supjavGuard, contains('zoneOf(a) === zoneOf(h)'));
      final jableGuard = verificationGuardScript(
        humanVerificationConfigs['jable']!,
      );
      expect(jableGuard, contains('const dtvDetailFrames = false;'));
      // Jable has no authorized embed hosts, so its navigation
      // allowlist is exactly its own host plus the challenge.
      expect(
        verificationNavigationAllowed(
          humanVerificationConfigs['jable']!,
          'https://zone-a.example/v/abc123',
        ),
        isFalse,
      );
    });
  });

  group('supjav site categories', () {
    final config = humanVerificationConfigs['supjav']!;

    test('extracted menu dedupes, drops language and blogroll', () {
      final categories = verificationSiteCategories(config, [
        {'name': 'English', 'url': 'https://supjav.com/en/'},
        {'name': '中文', 'url': 'https://supjav.com/zh/'},
        {'name': '日本語', 'url': 'https://supjav.com/ja/'},
        {'name': '熱門', 'url': 'https://supjav.com/zh/popular'},
        {'name': '有碼', 'url': 'https://supjav.com/zh/category/censored-jav'},
        {'name': '無碼', 'url': 'https://supjav.com/zh/category/uncensored-jav'},
        {'name': '素人', 'url': 'https://supjav.com/zh/category/amateur'},
        {
          'name': '中文字幕',
          'url': 'https://supjav.com/zh/category/chinese-subtitles',
        },
        // Footer repeat + external blogroll: never chips.
        {'name': '有碼', 'url': 'https://supjav.com/zh/category/censored-jav/'},
        {'name': '外站', 'url': 'https://njavtv.blog/category/x'},
        {'name': 'supjav', 'url': 'https://supjav.com/zh/category/supjav'},
      ]);
      expect(categories.map((c) => c.name).toList(), [
        '熱門',
        '有碼',
        '無碼',
        '素人',
        '中文字幕',
      ]);
    });

    test('legacy 全部/最新 downgrades to 最新更新', () {
      expect(verificationResolveCategory(config.categories, '全部').name, '最新更新');
      expect(verificationResolveCategory(config.categories, '最新').name, '最新更新');
      expect(verificationResolveCategory(config.categories, '無碼').name, '無碼');
    });

    test('熱門 Day/Week/Month are sort options, never chips', () {
      // Chen 2026-12-21: the 熱門 windows are 排序與篩選
      // options. Both tab shapes (/zh/popular/day and
      // ?period=week) must stay out of the chip row and land
      // in the panel instead.
      final rows = [
        {'name': '熱門', 'url': 'https://supjav.com/zh/popular'},
        {'name': 'Day', 'url': 'https://supjav.com/zh/popular/day'},
        {'name': 'Week', 'url': 'https://supjav.com/zh/popular?period=week'},
        {'name': 'Month', 'url': 'https://supjav.com/zh/popular/month'},
        {'name': '有碼', 'url': 'https://supjav.com/zh/category/censored-jav'},
        {'name': '無碼', 'url': 'https://supjav.com/zh/category/uncensored-jav'},
      ];
      expect(
        verificationSiteCategories(config, rows).map((c) => c.name).toList(),
        ['熱門', '有碼', '無碼'],
      );
      final groups = verificationSupjavFilterGroups(
        config,
        rows,
        selectedCategoryUrl: 'https://supjav.com/zh/popular',
      );
      expect(groups.single.$1, '排序');
      expect(groups.single.$2.map((c) => c.name).toList(), [
        '全部',
        'Day',
        'Week',
        'Month',
      ]);
      // No window tabs harvested: no panel is invented.
      expect(verificationSupjavFilterGroups(config, const []), isEmpty);
      // Chinese window labels land in the panel too (audit B
      // 2026-12-22: 今日/本週/本月 tabs).
      final zhGroups = verificationSupjavFilterGroups(config, [
        {'name': '今日', 'url': 'https://supjav.com/zh/popular/day'},
        {'name': '本週', 'url': 'https://supjav.com/zh/popular/week'},
        {'name': '本月', 'url': 'https://supjav.com/zh/popular/month'},
      ]);
      expect(zhGroups.single.$2.map((c) => c.name).toList(), [
        '今日',
        '本週',
        '本月',
      ]);
    });

    test('partial menu harvest supplements the seed, no duplicate chip', () {
      final merged = verificationSupjavCategories(const [
        HumanVerificationCategory('最新更新', 'https://supjav.com/zh/'),
        HumanVerificationCategory('熱門', 'https://supjav.com/zh/popular/'),
        HumanVerificationCategory(
          '有碼',
          'https://supjav.com/zh/category/censored-jav/',
        ),
      ], config.categories);
      expect(merged.map((c) => c.name).toList(), [
        '最新更新',
        '熱門',
        '有碼',
        '無碼',
        '素人',
        '中文字幕',
        '英文字幕',
        '破壞版',
      ]);
    });
  });

  group('guard identity isolation sequence', () {
    // Chen 2026-12-20: supjav every poster the same film; Jable
    // first play normal, second play supjav's film. Simulate the
    // sequential plays supjav A (gen 1) -> Jable B (gen 2) ->
    // supjav C (gen 3) and assert no capture crosses titles.
    bool accepts({
      required String origin,
      required String pageHost,
      required String pagePath,
      required String stage,
      required String detailUrl,
      String embedHost = '',
      int messageGeneration = 0,
      required int resolveGeneration,
      String kind = 'stream',
      String streamUrl = '',
      String requestHost = '',
      int capturedAtMs = 3000,
      int playStartedAtMs = 1000,
      int detailNavCompletedAtMs = 2000,
      int requestStartedAtMs = 0,
      bool serverAjax = false,
      int serverClickedAtMs = 0,
    }) => verificationGuardAccepts(
      kind: kind,
      origin: origin,
      sourceId: detailUrl.contains('jable.tv') ? 'jable' : 'supjav',
      pageHost: pageHost,
      pagePath: pagePath,
      stage: stage,
      detailUrl: detailUrl,
      embedHost: embedHost,
      messageGeneration: messageGeneration,
      resolveGeneration: resolveGeneration,
      streamUrl: streamUrl,
      requestHost: requestHost,
      capturedAtMs: capturedAtMs,
      playStartedAtMs: playStartedAtMs,
      detailNavCompletedAtMs: detailNavCompletedAtMs,
      requestStartedAtMs: requestStartedAtMs,
      serverAjax: serverAjax,
      serverClickedAtMs: serverClickedAtMs,
    );

    test('supjav A -> jable B -> supjav C never cross-pollute', () {
      const detailA = 'https://supjav.com/zh/111.html';
      const detailB = 'https://jable.tv/videos/abc-123/';
      const detailC = 'https://supjav.com/zh/222.html';

      // Play A: detail DOM preview scan is A's page, but during
      // fetch-parse the same DOM scan must not win over the embed
      // fetch result; the SERVER AJAX fetch answer counts.
      expect(
        accepts(
          origin: 'dom',
          pageHost: 'supjav.com',
          pagePath: '/zh/111.html',
          stage: 'fetch',
          detailUrl: detailA,
          embedHost: 'playrandom.click',
          messageGeneration: 1,
          resolveGeneration: 1,
        ),
        isFalse,
      );
      // Ambient detail-page fetch hls is always rejected; only a
      // SERVER-click AJAX answer (request after the click) or a
      // fetch of the embed line itself may carry supjav's stream.
      expect(
        accepts(
          origin: 'fetch',
          pageHost: 'supjav.com',
          pagePath: '/zh/111.html',
          stage: 'fetch',
          detailUrl: detailA,
          embedHost: 'playrandom.click',
          messageGeneration: 1,
          resolveGeneration: 1,
        ),
        isFalse,
      );
      expect(
        accepts(
          origin: 'fetch',
          pageHost: 'supjav.com',
          pagePath: '/zh/111.html',
          stage: 'detail',
          detailUrl: detailA,
          messageGeneration: 1,
          resolveGeneration: 1,
          serverAjax: true,
          serverClickedAtMs: 2500,
          requestStartedAtMs: 2600,
        ),
        isTrue,
      );
      expect(
        accepts(
          origin: 'fetch',
          pageHost: 'supjav.com',
          pagePath: '/zh/111.html',
          stage: 'fetch',
          detailUrl: detailA,
          embedHost: 'playrandom.click',
          messageGeneration: 1,
          resolveGeneration: 1,
          requestHost: 'playrandom.click',
        ),
        isTrue,
      );

      // Play B (Jable): A's page still posting (stale generation,
      // wrong slug) is rejected in every stage; B's own detail
      // DOM stream counts.
      for (final stage in ['detail', 'fetch', 'navigate']) {
        expect(
          accepts(
            origin: 'dom',
            pageHost: 'supjav.com',
            pagePath: '/zh/111.html',
            stage: stage,
            detailUrl: detailB,
            messageGeneration: 1,
            resolveGeneration: 2,
          ),
          isFalse,
          reason: 'stale supjav A report in stage $stage',
        );
        expect(
          accepts(
            origin: 'fetch',
            pageHost: 'supjav.com',
            pagePath: '/zh/111.html',
            stage: stage,
            detailUrl: detailB,
            messageGeneration: 1,
            resolveGeneration: 2,
          ),
          isFalse,
          reason: 'stale supjav A fetch report in stage $stage',
        );
      }
      expect(
        accepts(
          origin: 'dom',
          pageHost: 'jable.tv',
          pagePath: '/videos/abc-123/',
          stage: 'detail',
          detailUrl: detailB,
          messageGeneration: 2,
          resolveGeneration: 2,
        ),
        isTrue,
      );
      // B's catalog page DOM (previous page before detail loads)
      // never counts as B's stream.
      expect(
        accepts(
          origin: 'dom',
          pageHost: 'jable.tv',
          pagePath: '/latest-updates/',
          stage: 'detail',
          detailUrl: detailB,
          messageGeneration: 2,
          resolveGeneration: 2,
        ),
        isFalse,
      );

      // Play C (supjav again): B's reports and A's slug rejected;
      // C's SERVER fetch answer and landed embed DOM count.
      expect(
        accepts(
          origin: 'dom',
          pageHost: 'jable.tv',
          pagePath: '/videos/abc-123/',
          stage: 'detail',
          detailUrl: detailC,
          messageGeneration: 2,
          resolveGeneration: 3,
        ),
        isFalse,
      );
      expect(
        accepts(
          origin: 'dom',
          pageHost: 'supjav.com',
          pagePath: '/zh/111.html',
          stage: 'detail',
          detailUrl: detailC,
          messageGeneration: 3,
          resolveGeneration: 3,
        ),
        isFalse,
      );
      expect(
        accepts(
          origin: 'xhr',
          pageHost: 'supjav.com',
          pagePath: '/zh/222.html',
          stage: 'detail',
          detailUrl: detailC,
          messageGeneration: 3,
          resolveGeneration: 3,
          kind: 'embed',
        ),
        isTrue,
      );
      expect(
        accepts(
          origin: 'dom',
          pageHost: 'playrandom.click',
          pagePath: '/embed/xyz',
          stage: 'navigate',
          detailUrl: detailC,
          embedHost: 'playrandom.click',
          messageGeneration: 3,
          resolveGeneration: 3,
        ),
        isTrue,
      );
      // Navigate stage before landing: detail-page DOM rejected.
      expect(
        accepts(
          origin: 'dom',
          pageHost: 'supjav.com',
          pagePath: '/zh/222.html',
          stage: 'navigate',
          detailUrl: detailC,
          embedHost: 'playrandom.click',
          messageGeneration: 3,
          resolveGeneration: 3,
        ),
        isFalse,
      );
    });

    // Chen 2026-12-20 log sequence: Jable dsod-169 -> dsod-151
    // (late edge-hls capture 0.1s after play-start) -> idpc-012 ->
    // ebwh-363 -> supjav, every play gen=1, and dsod-151's stream
    // played for all of them. Five consecutive cross-source plays
    // with late captures / replayed old messages must never cross.
    test('five sequential plays jable x3 -> supjav x2 never cross', () {
      final plays =
          <
            ({
              String sourceId,
              String detailUrl,
              String pageHost,
              String pagePath,
              String ownStream,
            })
          >[
            (
              sourceId: 'jable',
              detailUrl: 'https://jable.tv/videos/dsod-169/',
              pageHost: 'jable.tv',
              pagePath: '/videos/dsod-169/',
              ownStream: 'https://edge-hls.growcdnssedge.com/hls/dsod-169.m3u8',
            ),
            (
              sourceId: 'jable',
              detailUrl: 'https://jable.tv/videos/dsod-151/',
              pageHost: 'jable.tv',
              pagePath: '/videos/dsod-151/',
              ownStream: 'https://edge-hls.growcdnssedge.com/hls/dsod-151.m3u8',
            ),
            (
              sourceId: 'jable',
              detailUrl: 'https://jable.tv/videos/idpc-012/',
              pageHost: 'jable.tv',
              pagePath: '/videos/idpc-012/',
              ownStream: 'https://edge-hls.growcdnssedge.com/hls/idpc-012.m3u8',
            ),
            (
              sourceId: 'supjav',
              detailUrl: 'https://supjav.com/zh/111.html',
              pageHost: 'supjav.com',
              pagePath: '/zh/111.html',
              ownStream: 'https://cdn.example.com/supjav/111.m3u8',
            ),
            (
              sourceId: 'supjav',
              detailUrl: 'https://supjav.com/zh/222.html',
              pageHost: 'supjav.com',
              pagePath: '/zh/222.html',
              ownStream: 'https://cdn.example.com/supjav/222.m3u8',
            ),
          ];

      var previousGen = 0;
      // The leaking capture: dsod-151's stream, posted late with
      // its request-start generation, replayed into every later
      // play exactly as the log showed.
      ({int gen, int capturedAtMs, String stream})? leaked;
      for (var i = 0; i < plays.length; i++) {
        final play = plays[i];
        final gen = verificationNextResolveGeneration();
        expect(
          gen,
          greaterThan(previousGen),
          reason: 'generation is global monotonic across plays',
        );
        previousGen = gen;
        final playStart = 100000 + i * 100000;
        final navDone = playStart + 2000;

        String? decide({
          required int messageGeneration,
          required int capturedAtMs,
          required String origin,
          required String streamUrl,
          String? pageHost,
          String? pagePath,
          String stage = 'detail',
          String embedHost = '',
          String requestHost = '',
          bool serverAjax = false,
          int serverClickedAtMs = 0,
          int requestStartedAtMs = 0,
          int navCompletedAtMs = -1,
        }) => verificationGuardRejection(
          kind: 'stream',
          origin: origin,
          sourceId: play.sourceId,
          pageHost: pageHost ?? play.pageHost,
          pagePath: pagePath ?? play.pagePath,
          stage: stage,
          detailUrl: play.detailUrl,
          embedHost: embedHost,
          messageGeneration: messageGeneration,
          resolveGeneration: gen,
          streamUrl: streamUrl,
          requestHost: requestHost,
          capturedAtMs: capturedAtMs,
          playStartedAtMs: playStart,
          detailNavCompletedAtMs: navCompletedAtMs < 0
              ? navDone
              : navCompletedAtMs,
          requestStartedAtMs: requestStartedAtMs,
          serverAjax: serverAjax,
          serverClickedAtMs: serverClickedAtMs,
        );

        // Replay of the previous title's late capture (old rid,
        // fresh arrival time): stale-gen, never this play's stream.
        if (leaked != null) {
          expect(
            decide(
              messageGeneration: leaked.gen,
              capturedAtMs: navDone + 100,
              origin: 'fetch',
              streamUrl: leaked.stream,
            ),
            'stale-gen',
            reason: 'play $i replayed previous capture',
          );
          // Same leak retagged with the current rid (the old bug:
          // response-time rid) still cannot cross: Jable fetch
          // streams must carry this slug, supjav rejects the
          // Jable CDN outright.
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 100,
              origin: 'fetch',
              streamUrl: leaked.stream,
            ),
            play.sourceId == 'supjav' ? 'foreign-cdn' : 'wrong-slug',
            reason: 'play $i retagged previous capture',
          );
        }
        // Untagged reports never count.
        expect(
          decide(
            messageGeneration: 0,
            capturedAtMs: navDone + 100,
            origin: 'dom',
            streamUrl: play.ownStream,
          ),
          'stale-gen',
        );
        // Capture from before this detail navigation completed
        // (alreadyLoaded previous page still posting): before-nav.
        expect(
          decide(
            messageGeneration: gen,
            capturedAtMs: navDone - 100,
            origin: 'dom',
            streamUrl: play.ownStream,
          ),
          'before-nav',
        );
        expect(
          decide(
            messageGeneration: gen,
            capturedAtMs: navDone + 100,
            origin: 'dom',
            streamUrl: play.ownStream,
            navCompletedAtMs: 0,
          ),
          'before-nav',
        );
        // Wrong-slug page fetch (previous detail still live).
        expect(
          decide(
            messageGeneration: gen,
            capturedAtMs: navDone + 100,
            origin: 'fetch',
            streamUrl: play.ownStream,
            pagePath: play.sourceId == 'jable'
                ? '/videos/zzz-999/'
                : '/zh/999.html',
          ),
          'wrong-slug',
        );

        // This play's own stream, by its legitimate route only.
        if (play.sourceId == 'jable') {
          // hlsUrl from this slug's detail DOM.
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 300,
              origin: 'dom',
              streamUrl: play.ownStream,
            ),
            isNull,
            reason: 'play $i own hlsUrl',
          );
          // Fetch capture carrying this slug.
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 300,
              origin: 'fetch',
              streamUrl: play.ownStream,
            ),
            isNull,
          );
        } else {
          // Ambient detail fetch/dom hls always rejected, even
          // after a SERVER click if the request predates it.
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 300,
              origin: 'fetch',
              streamUrl: play.ownStream,
            ),
            'detail-fetch-hls',
          );
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 300,
              origin: 'dom',
              streamUrl: play.ownStream,
            ),
            'detail-dom-hls',
          );
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 300,
              origin: 'fetch',
              streamUrl: play.ownStream,
              serverAjax: true,
              serverClickedAtMs: navDone + 200,
              requestStartedAtMs: navDone + 100,
            ),
            'detail-fetch-hls',
            reason: 'request started before the SERVER click',
          );
          // SERVER AJAX answer and embed navigation are the
          // legitimate supjav routes.
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 300,
              origin: 'fetch',
              streamUrl: play.ownStream,
              serverAjax: true,
              serverClickedAtMs: navDone + 200,
              requestStartedAtMs: navDone + 250,
            ),
            isNull,
            reason: 'play $i own SERVER AJAX stream',
          );
          expect(
            decide(
              messageGeneration: gen,
              capturedAtMs: navDone + 300,
              origin: 'dom',
              streamUrl: play.ownStream,
              pageHost: 'playrandom.click',
              pagePath: '/embed/x',
              stage: 'navigate',
              embedHost: 'playrandom.click',
            ),
            isNull,
          );
        }

        if (i == 1) {
          leaked = (
            gen: gen,
            capturedAtMs: navDone + 100,
            stream: play.ownStream,
          );
        }
      }
    });

    test('guard script tags request-start identity and resets', () {
      final script = verificationGuardScript(
        humanVerificationConfigs['jable']!,
      );
      // Timestamp + request-start meta on every report.
      expect(script, contains('ts: Date.now()'));
      expect(script, contains('requestMeta'));
      expect(script, contains('serverAjax'));
      expect(script, contains('reqAt'));
      // Play-start / nav-complete reset clears captured state.
      expect(script, contains('__dtvGuardReset'));
      expect(script, contains('seenStream.clear()'));
      expect(script, contains('seenEmbed.clear()'));
      expect(verificationGuardResetScript(7), contains('__dtvGuardReset(7)'));
      // SERVER click stamps its time/gen for the AJAX binding.
      expect(
        verificationServerClickScript(0),
        contains('__dtvServerClickAt = Date.now()'),
      );
      // Fetch-parse results carry generation + embed host.
      final fetch = verificationFetchParseScript(
        'https://playrandom.click/embed/1',
      );
      expect(fetch, contains('rid: window.__dtvResolveId'));
      expect(fetch, contains('reqHost'));
    });
  });
  group('supjav 熱門 sort tabs are not works (Chen 2026-12-21)', () {
    test('Day/Week/Month cards are dropped in every link shape', () {
      for (final title in ['Day', 'Week', 'Month']) {
        for (final url in [
          'https://supjav.com/zh/popular',
          'https://supjav.com/zh/popular/${title.toLowerCase()}',
          'https://supjav.com/zh/popular?period=${title.toLowerCase()}',
          'https://supjav.com/zh/popular/page/2',
        ]) {
          expect(
            isVerificationCatalogCard(title, url),
            isFalse,
            reason: '$title $url',
          );
        }
      }
      // A listing link wearing a work-like title is still not a card.
      expect(
        isVerificationCatalogCard(
          'Some Long Title',
          'https://supjav.com/zh/popular/week',
        ),
        isFalse,
      );
      // Real works in both detail shapes survive.
      expect(
        isVerificationCatalogCard(
          'ABC-123 Some Title',
          'https://supjav.com/zh/video/abc-123',
        ),
        isTrue,
      );
      expect(
        isVerificationCatalogCard(
          'ABC-123 Some Title',
          'https://supjav.com/zh/479962.html',
        ),
        isTrue,
      );
    });

    test('old cached sort-option rows normalize away', () {
      expect(isSortOptionJunkDrama('supjav', 'Week', 'popular/week'), isTrue);
      expect(isSortOptionJunkDrama('supjav', 'Month', 'popular'), isTrue);
      expect(isSortOptionJunkDrama('supjav', 'Day', ''), isTrue);
      expect(
        isSortOptionJunkDrama('supjav', 'ABC-123 Title', 'video/abc-123'),
        isFalse,
      );
      expect(
        isSortOptionJunkDrama('supjav', 'ABC-123 Title', '/zh/video/abc-123'),
        isFalse,
      );
      expect(
        isSortOptionJunkDrama('supjav', 'ABC-123 Title', '479962.html'),
        isFalse,
      );
      // Other sources are untouched by the supjav rule.
      expect(isSortOptionJunkDrama('jable', 'Week', 'popular/week'), isFalse);
    });
  });

  group('supjav SERVER then play-icon flow (Chen 2026-12-21)', () {
    test('play click waits for landing and retries boundedly', () {
      // Before landing: never click the page being left.
      expect(
        verificationEmbedPlayClickDue(
          landed: false,
          challengeRevealed: false,
          attempts: 0,
          ticksSinceLanded: 100,
          lastAttemptTick: -1,
        ),
        isFalse,
      );
      // Landed but player icon not rendered yet.
      expect(
        verificationEmbedPlayClickDue(
          landed: true,
          challengeRevealed: false,
          attempts: 0,
          ticksSinceLanded: 2,
          lastAttemptTick: -1,
        ),
        isFalse,
      );
      expect(
        verificationEmbedPlayClickDue(
          landed: true,
          challengeRevealed: false,
          attempts: 0,
          ticksSinceLanded: 4,
          lastAttemptTick: -1,
        ),
        isTrue,
      );
      // Spacing between retries, then the bounded cap.
      expect(
        verificationEmbedPlayClickDue(
          landed: true,
          challengeRevealed: false,
          attempts: 1,
          ticksSinceLanded: 8,
          lastAttemptTick: 4,
        ),
        isFalse,
      );
      expect(
        verificationEmbedPlayClickDue(
          landed: true,
          challengeRevealed: false,
          attempts: 1,
          ticksSinceLanded: 12,
          lastAttemptTick: 4,
        ),
        isTrue,
      );
      expect(
        verificationEmbedPlayClickDue(
          landed: true,
          challengeRevealed: false,
          attempts: verificationEmbedPlayClickMaxAttempts,
          ticksSinceLanded: 1000,
          lastAttemptTick: 4,
        ),
        isFalse,
      );
      // A revealed challenge is the user's to complete personally.
      expect(
        verificationEmbedPlayClickDue(
          landed: true,
          challengeRevealed: true,
          attempts: 0,
          ticksSinceLanded: 100,
          lastAttemptTick: -1,
        ),
        isFalse,
      );
    });

    test('play click script targets the icon, never a blind center', () {
      expect(verificationEmbedPlayClickScript, contains('big-play'));
      expect(verificationEmbedPlayClickScript, contains('jw-icon-display'));
      expect(verificationEmbedPlayClickScript, contains('video.play'));
      expect(verificationEmbedPlayClickScript, contains("'playing'"));
      // Center click is gated on the video/player container.
      expect(
        verificationEmbedPlayClickScript,
        contains("center.tagName === 'VIDEO'"),
      );
    });

    test('detail play click only touches this play\'s collected lines', () {
      final script = verificationDetailEmbedPlayClickScript([
        'https://embed.example/e/1',
      ]);
      expect(script, contains('wanted.has(frame.src)'));
      expect(script, contains('contentDocument'));
    });

    test('post-click server lines resolve before ambient frames', () {
      expect(
        verificationOrderServerLines(
          ['ambient', 'evs-line', 'vas-line'],
          {'ambient'},
        ),
        ['evs-line', 'vas-line', 'ambient'],
      );
      expect(verificationOrderServerLines(['a', 'b'], const {}), ['a', 'b']);
    });
  });

  group('sequential supjav/Jable/supjav identity isolation', () {
    test('generations only move forward across sources', () {
      final first = verificationNextResolveGeneration();
      final second = verificationNextResolveGeneration();
      final third = verificationNextResolveGeneration();
      expect(second, first + 1);
      expect(third, second + 1);
      expect(verificationCurrentResolveGeneration, third);
    });

    test('a late capture never joins the next play', () {
      // Play 1 supjav (gen 11), play 2 Jable (gen 12), play 3
      // supjav (gen 13): play 1's late stream report arriving
      // during play 3 is stale-gen, and a Jable CDN stream inside
      // the supjav play is foreign-cdn even with a fresh rid.
      String? reject({
        required int messageGeneration,
        required int resolveGeneration,
        String streamUrl = 'https://cdn.example/title-a.m3u8',
        String sourceId = 'supjav',
        String pageHost = 'supjav.com',
        String pagePath = '/zh/video/title-c',
        String detailUrl = 'https://supjav.com/zh/video/title-c',
        String embedHost = 'embed.example',
      }) => verificationGuardRejection(
        kind: 'stream',
        origin: 'fetch',
        sourceId: sourceId,
        pageHost: pageHost,
        pagePath: pagePath,
        stage: 'navigate',
        detailUrl: detailUrl,
        embedHost: embedHost,
        messageGeneration: messageGeneration,
        resolveGeneration: resolveGeneration,
        streamUrl: streamUrl,
        capturedAtMs: 5000,
        playStartedAtMs: 1000,
        detailNavCompletedAtMs: 2000,
        requestStartedAtMs: 4000,
        serverAjax: true,
        serverClickedAtMs: 3000,
      );
      expect(reject(messageGeneration: 11, resolveGeneration: 13), 'stale-gen');
      expect(reject(messageGeneration: 12, resolveGeneration: 13), 'stale-gen');
      expect(reject(messageGeneration: 0, resolveGeneration: 13), 'stale-gen');
      expect(
        reject(
          messageGeneration: 13,
          resolveGeneration: 13,
          streamUrl: 'https://edge-hls.growcdnssedge.com/hls/title-b.m3u8',
        ),
        'foreign-cdn',
      );
      // This play's own embed-host capture is accepted.
      expect(
        reject(
          messageGeneration: 13,
          resolveGeneration: 13,
          pageHost: 'embed.example',
          pagePath: '/e/title-c',
          streamUrl: 'https://cdn.example/title-c.m3u8',
        ),
        isNull,
      );
      // A different supjav poster resolves its own slug: play 3's
      // detail page does not accept play 1's page report.
      expect(
        reject(
          messageGeneration: 13,
          resolveGeneration: 13,
          pagePath: '/zh/video/title-a',
          embedHost: '',
        ),
        'wrong-slug',
      );
    });
  });

  // Chen 2026-12-21 #2972: supjav still 攔截 6 條， every SERVER
  // timed out. Log: blocked what=click host= at the EVS click,
  // then only an ad-zone fetch (go.* -> video.* + edge stream)
  // answered; no player iframe ever appeared. Root cause: the
  // guard's capture-phase click blocker stopped the synthetic
  // click on the javascript: SERVER anchor before the site's
  // handler ran. GetAV same log: candidates=2 lines=2 yet the
  // wrong film played, and the previous title's resolve kept
  // running across the next title's playback.
  group('supjav SERVER click + GetAV identity (Chen 2026-12-21)', () {
    final supjav = humanVerificationConfigs['supjav']!;
    final getav = humanVerificationConfigs['getav']!;
    final jable = humanVerificationConfigs['jable']!;
    const getavDetail = 'https://getav.net/zh-TW/videos/abc-123';

    test('guard never stops the SERVER anchor click; Jable unchanged', () {
      // javascript:/void/# anchors are the site's own control.
      for (final href in ['javascript:void(0)', 'javascript:load(1)', '#']) {
        expect(
          verificationGuardClickPasses(
            sourceId: 'supjav',
            href: href,
            isServerButton: true,
            serverClickFresh: true,
          ),
          isTrue,
          reason: href,
        );
      }
      // A tagged SERVER button inside this play's click window
      // passes even with an http href (navigation still faces
      // the allowlist + the click script's preventDefault).
      expect(
        verificationGuardClickPasses(
          sourceId: 'supjav',
          href: 'https://embed.example/v/1',
          isServerButton: true,
          serverClickFresh: true,
        ),
        isTrue,
      );
      // Ordinary external anchors still block, and a stale
      // server marker passes nothing.
      expect(
        verificationGuardClickPasses(
          sourceId: 'supjav',
          href: 'https://ads.example/click',
          isServerButton: false,
          serverClickFresh: true,
        ),
        isFalse,
      );
      expect(
        verificationGuardClickPasses(
          sourceId: 'supjav',
          href: 'https://embed.example/v/1',
          isServerButton: true,
          serverClickFresh: false,
        ),
        isFalse,
      );
      // Jable regression lock: no pass-through at all, and its
      // guard flag stays false while supjav/GetAV enable it.
      expect(
        verificationGuardClickPasses(
          sourceId: 'jable',
          href: 'javascript:void(0)',
          isServerButton: true,
          serverClickFresh: true,
        ),
        isFalse,
      );
      expect(
        verificationGuardScript(jable),
        contains('const dtvClickPass = false;'),
      );
      expect(
        verificationGuardScript(supjav),
        contains('const dtvClickPass = true;'),
      );
      expect(
        verificationGuardScript(getav),
        contains('const dtvClickPass = true;'),
      );
      // The click script itself must not preventDefault a
      // javascript: SERVER href (that cancels the handler).
      final click = verificationServerClickScript(0);
      expect(click, contains('javascript:'));
      expect(click, contains('rawHref'));
    });

    test('ad-zone answer still authorizes nothing', () {
      // The #2972 fetch went to a go.* ad host, not the source:
      // server-ajax binding keeps rejecting it and its stream
      // stays foreign-cdn on the detail page. Authorizing that
      // zone would play the ad, not the film.
      final auth = VerificationEmbedAuthorization()
        ..reset(generation: 3, detailUrl: 'https://supjav.com/zh/111.html');
      expect(
        auth.authorizeUrls(
          supjav,
          ['https://video.ads.example/v/1'],
          via: 'server-ajax',
          generation: 3,
          detailUrl: 'https://supjav.com/zh/111.html',
          serverClickedAtMs: 1000,
          requestStartedAtMs: 1200,
          requestHost: 'go.ads.example',
        ),
        isEmpty,
      );
      expect(
        verificationGuardRejection(
          kind: 'stream',
          origin: 'fetch',
          sourceId: 'supjav',
          pageHost: 'supjav.com',
          pagePath: '/zh/111.html',
          stage: 'detail',
          detailUrl: 'https://supjav.com/zh/111.html',
          embedHost: '',
          messageGeneration: 3,
          resolveGeneration: 3,
          streamUrl: 'https://edge-hls.growcdnssedge.com/ad.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
          requestStartedAtMs: 2500,
          serverAjax: true,
          serverClickedAtMs: 2400,
        ),
        'foreign-cdn',
      );
      // But the same CDN reported BY this play's authorized
      // embed line is bound by that line and plays.
      expect(
        verificationGuardAccepts(
          kind: 'stream',
          origin: 'fetch',
          sourceId: 'supjav',
          pageHost: 'zone-a.example',
          pagePath: '/v/111',
          stage: 'detail',
          detailUrl: 'https://supjav.com/zh/111.html',
          embedHost: '',
          messageGeneration: 3,
          resolveGeneration: 3,
          streamUrl: 'https://edge-hls.growcdnssedge.com/film.m3u8',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
          embedHosts: {'zone-a.example'},
        ),
        isTrue,
      );
    });

    test('GetAV line/stream naming another title is rejected', () {
      expect(verificationSlugTokensInUrl(getavDetail), {'abc123'});
      expect(
        verificationLineIdentityOk(
          sourceId: 'getav',
          url: 'https://getav.net/player/xyz-999',
          detailUrl: getavDetail,
        ),
        isFalse,
      );
      expect(
        verificationLineIdentityOk(
          sourceId: 'getav',
          url: 'https://getav.net/player/abc-123',
          detailUrl: getavDetail,
        ),
        isTrue,
      );
      // No 番號 token (CDN library id) passes identity here;
      // provenance binding decides it.
      expect(
        verificationLineIdentityOk(
          sourceId: 'getav',
          url: 'https://cdn.example/library/12345/hash.mp4',
          detailUrl: getavDetail,
        ),
        isTrue,
      );
      // Other sources are untouched by the GetAV rule.
      expect(
        verificationLineIdentityOk(
          sourceId: 'jable',
          url: 'https://jable.tv/player/xyz-999',
          detailUrl: 'https://jable.tv/videos/abc-123/',
        ),
        isTrue,
      );
      // candidates=2: only this film's line survives collection.
      final lines = verificationEmbedLines(getav, const [], const [
        'https://getav.net/player/xyz-999',
        'https://getav.net/player/abc-123',
      ], detailUrl: getavDetail);
      expect(lines, ['https://getav.net/player/abc-123']);
    });

    test('GetAV ambient foreign fetch binds nothing; own API does', () {
      String? reject({required String requestHost, String? stream}) =>
          verificationGuardRejection(
            kind: 'stream',
            origin: 'fetch',
            sourceId: 'getav',
            pageHost: 'getav.net',
            pagePath: '/zh-TW/videos/abc-123',
            stage: 'detail',
            detailUrl: getavDetail,
            embedHost: '',
            messageGeneration: 5,
            resolveGeneration: 5,
            streamUrl: stream ?? 'https://cdn.example/library/1/a.mp4',
            requestHost: requestHost,
            capturedAtMs: 3000,
            playStartedAtMs: 1000,
            detailNavCompletedAtMs: 2000,
            sourceHost: 'getav.net',
          );
      expect(reject(requestHost: 'ads.example'), 'foreign-fetch');
      expect(reject(requestHost: 'getav.net'), isNull);
      // A slug-carrying stream binds itself from any host.
      expect(
        reject(
          requestHost: 'ads.example',
          stream: 'https://cdn.example/abc-123.mp4',
        ),
        isNull,
      );
      // A stream naming another title is wrong-slug outright.
      expect(
        reject(
          requestHost: 'getav.net',
          stream: 'https://cdn.example/xyz-999.mp4',
        ),
        'wrong-slug',
      );
    });

    test('weak GetAV capture held until bound, lines or not', () {
      expect(
        verificationWeakCaptureHeld(
          sourceId: 'getav',
          bound: false,
          lineCount: 2,
        ),
        isTrue,
      );
      expect(
        verificationWeakCaptureHeld(
          sourceId: 'getav',
          bound: true,
          lineCount: 2,
        ),
        isFalse,
      );
      // One collected line is already a competing identity: an
      // ambient ad capture must not auto-play beside it.
      expect(
        verificationWeakCaptureHeld(
          sourceId: 'getav',
          bound: false,
          lineCount: 1,
        ),
        isTrue,
      );
      // Even with no line counted yet: Chen's log played a
      // short non-work almost immediately.
      expect(
        verificationWeakCaptureHeld(
          sourceId: 'getav',
          bound: false,
          lineCount: 0,
        ),
        isTrue,
      );
      // Jable/supjav capture flow unchanged.
      expect(
        verificationWeakCaptureHeld(
          sourceId: 'jable',
          bound: false,
          lineCount: 2,
        ),
        isFalse,
      );
      expect(
        verificationWeakCaptureHeld(
          sourceId: 'supjav',
          bound: false,
          lineCount: 5,
        ),
        isFalse,
      );
      // Play-icon activation stamps the bound-capture marker.
      expect(verificationEmbedPlayClickScript, contains('__dtvPlayClickAt'));
      expect(verificationGuardScript(getav), contains('playAjax'));
    });

    test('javrate DOM capture held for activation, browser headers', () {
      // Chen 2026-12-21 log: the unbound DOM-captured
      // playlist answered mpv 403 on every javrate play.
      // Hold it for the activated player's bound capture;
      // bound/network captures and other sources play at once.
      expect(
        verificationActivationCaptureRequired(
          sourceId: 'javrate',
          bound: false,
          origin: 'dom',
        ),
        isTrue,
      );
      expect(
        verificationActivationCaptureRequired(
          sourceId: 'javrate',
          bound: true,
          origin: 'dom',
        ),
        isFalse,
      );
      // Unbound XHR too: the ad capture arrived by XHR.
      expect(
        verificationActivationCaptureRequired(
          sourceId: 'javrate',
          bound: false,
          origin: 'xhr',
        ),
        isTrue,
      );
      expect(
        verificationActivationCaptureRequired(
          sourceId: 'xo',
          bound: false,
          origin: 'dom',
        ),
        isFalse,
      );
      expect(
        verificationActivationCaptureRequired(
          sourceId: 'jable',
          bound: false,
          origin: 'dom',
        ),
        isFalse,
      );
      // Cross-origin stream: the browser player sends an
      // origin-only Referer, never the full detail address.
      final headers = verificationPlaybackHeaders(
        sourceId: 'javrate',
        referer: 'https://www.javrate.com/movie/detail/abc.html',
        userAgent: 'UA',
      );
      expect(headers['Referer'], 'https://www.javrate.com/');
      expect(headers['Origin'], 'https://www.javrate.com');
      expect(headers['User-Agent'], 'UA');
      // Jable keeps its verified set (full referer, no Origin);
      // xo playback is untouched (full referer + Origin).
      final jableHeaders = verificationPlaybackHeaders(
        sourceId: 'jable',
        referer: 'https://jable.tv/videos/abc/',
        userAgent: 'UA',
      );
      expect(jableHeaders['Referer'], 'https://jable.tv/videos/abc/');
      expect(jableHeaders.containsKey('Origin'), isFalse);
      final xoHeaders = verificationPlaybackHeaders(
        sourceId: 'xo',
        referer: 'https://xojav.tv/videos/abc',
        userAgent: 'UA',
      );
      expect(xoHeaders['Referer'], 'https://xojav.tv/videos/abc');
      expect(xoHeaders['Origin'], 'https://xojav.tv');
      // Probe variants: reference full-Referer/no-Origin
      // first, browser cross-origin second, then
      // progressively bare.
      final variants = verificationJavrateHeaderVariants(
        referer: 'https://www.javrate.com/movie/detail/abc.html',
        userAgent: 'UA',
      );
      expect(variants.length, 5);
      expect(
        variants[0]['Referer'],
        'https://www.javrate.com/movie/detail/abc.html',
      );
      expect(variants[0].containsKey('Origin'), isFalse);
      expect(variants[0]['Accept'], '*/*');
      expect(variants[1]['Referer'], 'https://www.javrate.com/');
      expect(variants[1]['Origin'], 'https://www.javrate.com');
      expect(
        variants[2]['Referer'],
        'https://www.javrate.com/movie/detail/abc.html',
      );
      expect(variants[2]['Origin'], 'https://www.javrate.com');
      expect(variants[3].containsKey('Origin'), isFalse);
      expect(variants[4].keys, ['User-Agent', 'Accept', 'Accept-Language']);
    });

    test('superseded resolve is stale and never plays', () {
      expect(verificationResolveIsStale(4, 5), isTrue);
      expect(verificationResolveIsStale(5, 5), isFalse);
      expect(verificationResolveIsStale(-1, 5), isTrue);
      expect(verificationResolveIsStale(0, 0), isTrue);
      // Sequence: supjav A -> Jable B -> supjav C; A's late
      // capture is stale-gen in C and A itself is stale once B
      // starts, so neither A nor B can open C's player.
      final a = verificationNextResolveGeneration();
      final b = verificationNextResolveGeneration();
      expect(verificationResolveIsStale(a, b), isTrue);
      final c = verificationNextResolveGeneration();
      expect(verificationResolveIsStale(b, c), isTrue);
      expect(verificationResolveIsStale(c, c), isFalse);
    });
  });

  group('supjav detail play click exclusion', () {
    test('generic detail play click due; Jable/supjav never', () {
      bool due(
        String source, {
        int attempts = 0,
        int polls = 4,
        int last = -1,
      }) => verificationDetailPlayClickDue(
        sourceId: source,
        onDetailPage: true,
        challenge: false,
        hasServers: false,
        hasLines: false,
        attempts: attempts,
        effectivePolls: polls,
        lastAttemptPoll: last,
      );
      expect(due('getav'), isTrue);
      expect(due('huaduys'), isTrue);
      expect(due('jable'), isFalse);
      expect(due('supjav'), isFalse);
      expect(due('getav', attempts: 3), isFalse);
      expect(due('getav', polls: 2), isFalse);
      expect(due('getav', attempts: 1, polls: 6, last: 4), isFalse);
      expect(due('getav', attempts: 1, polls: 8, last: 4), isTrue);
    });
  });
}
