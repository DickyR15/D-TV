import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

// Chen 2026-12-22: supjav 播放解析失敗（線路逾時）even after
// the OLID jump was queued. Root causes fixed here:
// 1. OLID is already the reversed SERVER token and the ?l=
//    page loads src="?c=' + OLID verbatim; reversing OLID
//    again sent the original token to ?c=, naming no
//    provider (reference structure only, facts, no code).
// 2. ?c= was fetch-parsed first, but its 302 lands on a
//    cross-origin provider page whose finalUrl a CORS fetch
//    can never read; fetch + same-origin burned the line.
//    ?c= now navigates first (302 hop authorizes provider).
// 3. Nested lines appended behind every other SERVER and
//    the 9-line cap silently rejected the provider line;
//    resolve is now depth-first per SERVER with a supjav
//    queue cap that fits five 3-line chains, still bounded
//    by the resolve wall-clock budget.
void main() {
  const token = 'a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6';
  const lLine = 'https://lk1.supremejav.com/supjav.php?l=$token';
  const cLine = 'https://lk1.supremejav.com/supjav.php?c=$token';

  group('fix7 supjav jump chain', () {
    test('jump kind distinguishes declaration from redirect', () {
      expect(verificationSupjavJumpKind(lLine), 'l');
      expect(verificationSupjavJumpKind(cLine), 'c');
      expect(verificationSupjavJumpKind('https://provider.example/e/x'), '');
      expect(
        verificationSupjavJumpKind('https://evil.example/supjav.php?c=$token'),
        '',
      );
      expect(verificationSupjavIsJumpLine(lLine), isTrue);
      expect(verificationSupjavIsJumpLine(cLine), isTrue);
    });

    test('declared OLID goes to ?c= verbatim, never re-reversed', () {
      const olid = '0123456789abcdef0123456789abcdef';
      expect(
        verificationSupjavOlidJumpUrl(lLine, olid, declared: true),
        'https://lk1.supremejav.com/supjav.php?c=$olid',
      );
      // A ?c= line declares nothing; undeclared/short neither.
      expect(verificationSupjavOlidJumpUrl(cLine, olid, declared: true), '');
      expect(verificationSupjavOlidJumpUrl(lLine, olid, declared: false), '');
      expect(verificationSupjavOlidJumpUrl(lLine, 'short', declared: true), '');
    });

    test('hex data-link constructs direct ?c= jump, bound to server', () {
      // OLID = token reversed (reference structure).
      expect(
        verificationSupjavServerJumpUrl('EVS', token),
        'https://lk1.supremejav.com/supjav.php?c='
        '6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b1a',
      );
      expect(verificationSupjavServerJumpUrl('VOE', token), isNotEmpty);
      // Unknown server / non-hex / short token: no direct jump,
      // the ?l= declared fallback still applies.
      expect(verificationSupjavServerJumpUrl('XYZ', token), '');
      expect(
        verificationSupjavServerJumpUrl(
          'EVS',
          'zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz',
        ),
        '',
      );
      expect(verificationSupjavServerJumpUrl('EVS', 'a1b2c3d4e5f6'), '');
      expect(
        verificationSupjavServerJumpUrl('EVS', 'https://evil.example/x'),
        '',
      );
    });

    test('?c= and provider navigate first, ?l= fetch first', () {
      bool nav(String embed) => verificationSupjavNavigateFirst(
        sourceId: 'supjav',
        allowedLine: true,
        embed: embed,
      );
      expect(nav(cLine), isTrue);
      expect(nav('https://provider.example/e/abc'), isTrue);
      expect(nav(lLine), isFalse);
      // Unknown-host lines never navigate; other sources exact.
      expect(
        verificationSupjavNavigateFirst(
          sourceId: 'supjav',
          allowedLine: false,
          embed: cLine,
        ),
        isFalse,
      );
      expect(
        verificationSupjavNavigateFirst(
          sourceId: 'jable',
          allowedLine: true,
          embed: cLine,
        ),
        isFalse,
      );
    });

    test('provider redirect hop authorized inside window only', () {
      bool hop({int hops = 0, int elapsed = 1000, bool landed = false}) =>
          verificationSupjavProviderRedirect(
            sourceId: 'supjav',
            stage: 'navigate',
            parentKnownOrAuthorized: true,
            candidateHost: 'provider.example',
            hopsUsed: hops,
            elapsedSinceLineLoadMs: elapsed,
            landed: landed,
          );
      expect(hop(), isTrue);
      expect(hop(hops: 1, landed: true), isTrue);
      expect(hop(hops: 2), isFalse);
      expect(hop(elapsed: 12001), isFalse);
      expect(hop(landed: true), isFalse);
    });
  });

  group('fix7 supjav queue order and cap', () {
    const evsL = 'https://lk1.supremejav.com/supjav.php?l=evs';
    const evsC = 'https://lk1.supremejav.com/supjav.php?c=evs';
    const vasL = 'https://lk1.supremejav.com/supjav.php?l=vas';
    const vasC = 'https://lk1.supremejav.com/supjav.php?c=vas';
    const provider = 'https://provider.example/e/abc';
    final owners = {
      evsL: 'EVS',
      evsC: 'EVS',
      vasL: 'VAS',
      vasC: 'VAS',
      provider: 'EVS',
      'ambient': '',
    };

    test('depth-first: one SERVER chain before the next SERVER', () {
      final ordered = verificationSupjavReorderRemaining(
        [vasL, evsL, vasC, evsC, 'ambient'],
        owners,
        const ['EVS', 'VAS', 'ST', 'VOE', 'LUC'],
        0,
      );
      // EVS ?c= (navigate) before its ?l= fallback, whole EVS
      // chain before VAS, ambient last.
      expect(ordered, [evsC, evsL, vasC, vasL, 'ambient']);
    });

    test('nested provider line runs next, tried lines keep place', () {
      // EVS ?c= just ran (index 0); its provider page queued
      // at the end must jump ahead of VAS and the ?l= fallback.
      final ordered = verificationSupjavReorderRemaining(
        [evsC, vasC, evsL, provider],
        owners,
        const ['EVS', 'VAS'],
        1,
      );
      expect(ordered, [evsC, provider, evsL, vasC]);
    });

    test('duplicate ?l= variants collapse to one line per SERVER', () {
      // Chen 2026-12-22 log: constructed ?l= + iframe variant
      // per SERVER filled embeds=9, every olid-jump was
      // rejected at the cap, resolve-failed nested:9 with no
      // provider navigation at all.
      const evsLBg = 'https://lk1.supremejav.com/supjav.php?l=evs&bg=1';
      expect(
        verificationSupjavLineKey(evsLBg),
        verificationSupjavLineKey(evsL),
      );
      final ordered = verificationSupjavReorderRemaining(
        [evsL, evsLBg, vasL, evsC],
        {...owners, evsLBg: 'EVS'},
        const ['EVS', 'VAS'],
        0,
      );
      expect(ordered, [evsC, evsL, vasL]);
    });

    test('cap fits five chains; eviction never removes tried lines', () {
      expect(verificationSupjavMaxEmbedLines, greaterThanOrEqualTo(15));
      final lines = [evsC, vasL, vasC];
      // Full queue, provider line for EVS displaces VAS's ?l=
      // fallback (VAS keeps its ?c=), not a tried line.
      expect(
        verificationSupjavLineEvictionIndex(
          lines: lines,
          lineServers: owners,
          server: 'EVS',
          cap: 3,
          incomingLine: provider,
          protectedThrough: 0,
        ),
        1,
      );
      // Ambient eviction also respects the protected prefix.
      expect(
        verificationSupjavLineEvictionIndex(
          lines: ['ambient', evsC, vasC],
          lineServers: owners,
          server: 'EVS',
          cap: 3,
          incomingLine: provider,
          protectedThrough: 0,
        ),
        -2,
      );
      // A ?l= fallback never displaces another server's line.
      expect(
        verificationSupjavLineEvictionIndex(
          lines: lines,
          lineServers: owners,
          server: 'ST',
          cap: 3,
          incomingLine: 'https://lk1.supremejav.com/supjav.php?l=st',
          protectedThrough: 0,
        ),
        -2,
      );
    });
  });

  group('fix7 supjav budgets and play click', () {
    test('navigate gets most of the line budget, fetch bounded', () {
      expect(
        verificationSupjavStageBudgetMs(stage: 'navigate', elapsedMs: 0),
        15000,
      );
      expect(
        verificationSupjavStageBudgetMs(stage: 'fetch', elapsedMs: 0),
        5000,
      );
      // Shared line budget still ends the line formally.
      expect(
        verificationSupjavStageBudgetMs(stage: 'navigate', elapsedMs: 20000),
        0,
      );
    });

    test('play-click attempts extend only when asked', () {
      bool due(int attempts, {int max = 6}) => verificationEmbedPlayClickDue(
        landed: true,
        challengeRevealed: false,
        attempts: attempts,
        ticksSinceLanded: 100,
        lastAttemptTick: 0,
        maxAttempts: max,
      );
      expect(due(5), isTrue);
      expect(due(6), isFalse);
      expect(due(9, max: 10), isTrue);
      expect(due(10, max: 10), isFalse);
      // Never before landing or during a challenge.
      expect(
        verificationEmbedPlayClickDue(
          landed: false,
          challengeRevealed: false,
          attempts: 0,
          ticksSinceLanded: 100,
          lastAttemptTick: -1,
          maxAttempts: 10,
        ),
        isFalse,
      );
    });
  });

  // Reference structure (fekilooo/javbrowser, no license — facts
  // only): the real supjav SERVER control is .btn-server[data-link]
  // populating the player iframe, window creation is refused, and
  // advertisements cannot replace the main page. Gaps closed here:
  // a known label alone (ad overlay wearing "EVS") was accepted and
  // shadowed the real button, [data-link]/.btn-server non-anchor
  // controls were never harvested, and target=_blank anchors/forms
  // (even to allowlisted hosts) could open over the main parse.
  group('fix7 supjav SERVER detection vs ad fakes', () {
    Map<String, Object?> row(
      String text, {
      Map<String, String> attrs = const {},
      bool inServer = false,
      String className = '',
      bool adContainer = false,
      String containerHints = '',
      int index = 0,
    }) => {
      'text': text,
      'attrs': attrs,
      'inServer': inServer,
      'selected': false,
      'className': className,
      'adContainer': adContainer,
      'containerHints': containerHints,
      'index': index,
    };

    test('real btn-server[data-link] row accepted, fake EVS rejected', () {
      final buttons = verificationServerButtons([
        // Ad overlay wearing the selected server's label,
        // ahead of the real row: must not shadow its identity.
        row(
          'EVS',
          attrs: {'href': 'https://ads.example/click', 'target': '_blank'},
          index: 0,
        ),
        row(
          'EVS',
          attrs: {'data-link': token},
          inServer: true,
          className: 'btn-server active',
          index: 1,
        ),
        row(
          'VAS',
          attrs: {'data-link': token},
          className: 'btn-server',
          index: 2,
        ),
      ], sourceId: 'supjav');
      expect(buttons.map((b) => b.name), ['EVS', 'VAS']);
      expect(buttons.map((b) => b.elementIndex), [1, 2]);
      expect(buttons.first.dataLink, token);
    });

    test('known label needs corroboration on supjav', () {
      // Bare label, no container/class/data: not a server.
      expect(
        verificationServerButtons([row('VOE')], sourceId: 'supjav'),
        isEmpty,
      );
      // Container, btnst class, or token each corroborate.
      for (final r in [
        row('VOE', inServer: true),
        row('VOE', className: 'btnst'),
        row('VOE', attrs: {'data-link': token}),
      ]) {
        expect(
          verificationServerButtons([r], sourceId: 'supjav').single.name,
          'VOE',
        );
      }
      // Generic sources keep the old label acceptance.
      expect(verificationServerButtons([row('VOE')]).single.name, 'VOE');
    });

    test('malformed data-link and ad shapes reject outright', () {
      final fakes = [
        // data-link as URL / ad address / free text.
        row(
          'ST',
          attrs: {'data-link': 'https://go.mayzaent.example/embed/1'},
          inServer: true,
          className: 'btn-server',
        ),
        row(
          'ST',
          attrs: {'data-link': 'click here now'},
          inServer: true,
          className: 'btn-server',
        ),
        // Ad container ancestry, sponsored rel, ad-host href.
        row(
          'ST',
          attrs: {'data-link': token},
          inServer: true,
          className: 'btn-server',
          adContainer: true,
        ),
        row(
          'ST',
          attrs: {'data-link': token, 'rel': 'sponsored noopener'},
          inServer: true,
          className: 'btn-server',
        ),
        row(
          'ST',
          attrs: {'data-link': token, 'href': 'https://upload18.example/login'},
          inServer: true,
          className: 'btn-server',
        ),
        row(
          '廣告 ST',
          attrs: {'data-link': token},
          inServer: true,
          className: 'btn-server',
        ),
      ];
      for (final fake in fakes) {
        expect(
          verificationServerButtons([fake], sourceId: 'supjav'),
          isEmpty,
          reason: '$fake',
        );
      }
      expect(verificationSupjavDataLinkToken(token), isTrue);
      expect(verificationSupjavDataLinkToken('https://x.example/'), isFalse);
      expect(verificationSupjavDataLinkToken('short'), isFalse);
    });

    test('unknown label only as corroborated token control', () {
      // Future server shape: btn-server + token.
      expect(
        verificationServerButtons([
          row('XYZ', attrs: {'data-link': token}, className: 'btn-server'),
        ], sourceId: 'supjav').single.name,
        'XYZ',
      );
      // Bare short tab in a server container: not a server.
      expect(
        verificationServerButtons([
          row('HD', inServer: true),
        ], sourceId: 'supjav'),
        isEmpty,
      );
      // Token without container/class: not corroborated.
      expect(
        verificationServerButtons([
          row('XYZ', attrs: {'data-link': token}),
        ], sourceId: 'supjav'),
        isEmpty,
      );
    });

    test('extraction harvests data-link controls, skips ad rows', () {
      final script = verificationExtractStreamScript;
      expect(script, contains('[data-link], .btn-server, .btnst'));
      expect(script, contains('adContainer'));
      expect(script, contains('popupAnchor'));
      expect(script, contains('containerHints'));
    });
  });

  group('fix7 supjav popup isolation', () {
    test('guard locks window.open and blocks new-window nav', () {
      final script = verificationGuardScript(
        humanVerificationConfigs['supjav']!,
      );
      expect(script, contains('Object.defineProperty(window, \'open\''));
      expect(script, contains('writable: false, configurable: false'));
      expect(script, contains("what: 'popup'"));
      expect(script, contains("target === '_blank'"));
      // Play icon inside a new-window ad anchor: navigation
      // prevented, handler not stopped (click-play-pass shape).
      expect(script, contains('click-play-pass'));
      // SERVER/javascript controls still pass capture phase.
      expect(script, contains('data-dtv-server'));
    });

    test('jable guard keeps exact old popup behaviour', () {
      final script = verificationGuardScript(
        humanVerificationConfigs['jable']!,
      );
      expect(script, contains('const dtvClickPass = false;'));
      expect(script, contains('window.open = () => null;'));
    });

    test('ad host rejection does not authorize or become a line', () {
      final config = humanVerificationConfigs['supjav']!;
      for (final url in [
        'https://go.mayzaent.example/embed/1',
        'https://upload18.example/login',
      ]) {
        expect(verificationNavigationAllowed(config, url), isFalse);
        expect(verificationIsEmbedLine(config, url), isFalse);
        expect(verificationDetailNavigationAllowed(config, url), isFalse);
      }
      // The detail page itself stays navigable: rejecting the
      // ad popup leaves the SERVER chain on the detail page.
      expect(
        verificationDetailNavigationAllowed(
          config,
          'https://supjav.com/zh/123456.html',
        ),
        isTrue,
      );
    });
  });
}
