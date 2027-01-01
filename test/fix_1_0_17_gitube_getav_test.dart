import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/human_verification.dart';
import 'package:hgtv/human_verification_browse.dart';

// Chen 2026-12-30: 劇兔 homepage fully loaded with works, but
// the app sat on 驗證頁已載入但讀不到作品 — the card rule
// guessed /detail/<id>.html while gitube works live at
// /title/<id>.html (verified live). GetAV category load also
// stacked poster/stable/capFetch waits into a long blank grid.
void main() {
  group('gitube （劇兔） card shape', () {
    test('/title/<id>.html is a work, listings/nav are not', () {
      expect(
        isVerificationCatalogCard(
          '我們的藍調時光2026',
          'https://gitube.tv/title/490355.html',
          cover: 'https://cdn.example/p.jpg',
        ),
        isTrue,
      );
      expect(
        isVerificationCatalogCard('電視劇', 'https://gitube.tv/browse/2.html'),
        isFalse,
      );
      expect(
        isVerificationCatalogCard(
          '台劇',
          'https://gitube.tv/filter/14-----------.html',
        ),
        isFalse,
      );
      expect(
        isVerificationCatalogCard('短劇', 'https://gitube.tv/title/1.html'),
        isFalse,
      );
    });

    test('detail template rebuilds the /title/ shape', () {
      final config = humanVerificationConfigs['xykk']!;
      expect(config.detailUrlTemplate, 'https://gitube.tv/title/{id}.html');
    });

    test('categories match Chen screenshot nav order', () {
      final config = humanVerificationConfigs['xykk']!;
      expect(config.categories.map((c) => c.name).toList(), [
        '全部',
        '電視劇',
        '短劇',
        'AI短劇',
        '電影',
        '動漫',
        '綜藝',
        '陸劇',
        '韓劇',
        '美劇',
        '日劇',
        '台劇',
        '港劇',
        '海外劇',
        '紀錄片',
      ]);
      expect(
        config.categories.firstWhere((c) => c.name == '台劇').url,
        'https://gitube.tv/browse/14.html',
      );
    });

    test('site harvest keeps nav categories, drops filter links', () {
      final config = humanVerificationConfigs['xykk']!;
      final site = verificationSiteCategories(config, [
        {'name': '電視劇', 'url': 'https://gitube.tv/browse/2.html'},
        {'name': '電影', 'url': 'https://gitube.tv/browse/1.html'},
        {'name': '陸劇', 'url': 'https://gitube.tv/browse/13.html'},
        {
          'name': '2026',
          'url': 'https://gitube.tv/filter/2-----------2026.html',
        },
        {'name': '排行榜', 'url': 'https://gitube.tv/rank.html'},
      ]);
      expect(
        site.map((c) => c.name),
        containsAll(['全部', '電視劇', '電影', '陸劇', '台劇']),
      );
      expect(site.map((c) => c.name), isNot(contains('2026')));
    });

    test('filter groups carry subcategories', () {
      final groups = verificationGitubeFilterGroups('電視劇');
      // Chen 2026-12-30: no 類型 row — main categories are
      // the external chips; panel is 地區/年份/排序 only.
      expect(groups.map((g) => g.$1), ['地區', '年份', '排序']);
      final sorts = groups.last.$2;
      expect(
        sorts.firstWhere((c) => c.name == '按更新').url,
        'https://gitube.tv/filter/2--time---------.html',
      );
    });

    test('short drama panel matches site screenshot', () {
      final groups = verificationGitubeFilterGroups('短劇');
      expect(groups.map((g) => g.$1), ['年份', '排序']);
      expect(groups[0].$2.first.name, '全部');
      expect(groups[0].$2[1].name, '2027');
      expect(groups[0].$2.last.name, '2013');
      expect(groups[1].$2.map((c) => c.name), ['按更新', '按上架', '週人氣', '總人氣']);
      // AI短劇 panel has no 類型 row either.
      expect(verificationGitubeFilterGroups('AI短劇').map((g) => g.$1), [
        '年份',
        '排序',
      ]);
    });
  });

  group('gitube detail/playback (Chen 2026-12-30)', () {
    test('card id is the bare numeric id', () {
      final config = humanVerificationConfigs['xykk']!;
      expect(
        verificationCardSourceId(config, 'https://gitube.tv/title/460076.html'),
        '460076',
      );
      expect(
        verificationCardSourceId(
          config,
          'https://gitube.tv/watch/460076-1-2.html',
        ),
        '460076',
      );
      expect(config.detailUrl('460076'), 'https://gitube.tv/title/460076.html');
    });

    test('web detail parses /title/ + /watch/ lines', () {
      final fallback = Drama(
        id: 'xykk:460076',
        source: 'xykk',
        sourceId: '460076',
        title: '太玄胎珠傳',
      );
      final parsed = verificationGimyaiWebDetail({
        'url': 'https://gitube.tv/title/460076.html',
        'title': '太玄胎珠傳線上看 - Gitube 剧兔',
        'covers': ['https://cdn.example/p.jpg'],
        'description': 'intro',
        'meta': [],
        'genreIds': [],
        'cards': [],
        'lines': [
          {
            'label': '清晰雲',
            'episodes': [
              {
                'label': '第 1 集',
                'url': 'https://gitube.tv/watch/460076-1-1.html',
              },
              {
                'label': '第 2 集',
                'url': 'https://gitube.tv/watch/460076-1-2.html',
              },
            ],
          },
          {
            'label': '天堂雲線路',
            'episodes': [
              {
                'label': '第 1 集',
                'url': 'https://gitube.tv/watch/460076-2-1.html',
              },
              {
                'label': '第 2 集',
                'url': 'https://gitube.tv/watch/460076-2-2.html',
              },
            ],
          },
        ],
      }, fallback);
      expect(parsed, isNotNull);
      expect(parsed!.detail.drama.source, 'xykk');
      expect(parsed.detail.episodes.length, 2);
      expect(
        parsed.detail.episodes.first.raw['pageUrl'],
        'https://gitube.tv/watch/460076-1-1.html',
      );
      expect(
        verificationGimyaiPlayLineUrls(
          'https://gitube.tv/watch/460076-1-1.html',
          parsed.detail.episodes.first.raw['playbackVariants'],
        ),
        contains('https://gitube.tv/watch/460076-2-1.html'),
      );
    });

    test('detail falls back to webview, real repository', () {
      expect(verificationDetailUsesRealRepository('xykk'), isTrue);
      expect(
        verificationDetailNeedsWebView('xykk', StateError('HTTP 404')),
        isTrue,
      );
    });

    test('detail skips native, polls fast (Chen 2026-12-30)', () {
      // Native preset fetches the old /album/ shape gitube
      // does not serve; trying it first burned the
      // multi-domain budget before the WebView parse.
      expect(verificationDetailSkipsNative('xykk'), isTrue);
      expect(verificationDetailSkipsNative('gimyai'), isFalse);
      expect(verificationDetailSkipsNative('huangguo-video'), isFalse);
      expect(
        verificationDetailPollInterval(detailMode: true),
        const Duration(milliseconds: 350),
      );
      // Catalog entry polls fast too (javrate/xo sat on
      // 讀不到作品 then suddenly showed posters). Jable
      // joined 350ms 2027-01-01: Android TV catalog sat on
      // 正在載入目錄 long after rendering at the 2s cadence.
      expect(
        verificationDetailPollInterval(detailMode: false, sourceId: 'xo'),
        const Duration(milliseconds: 350),
      );
      expect(
        verificationDetailPollInterval(detailMode: false, sourceId: 'javrate'),
        const Duration(milliseconds: 350),
      );
      expect(
        verificationDetailPollInterval(detailMode: false, sourceId: 'jable'),
        const Duration(milliseconds: 350),
      );
      // Bound scales with cadence: shell wait stays bounded
      // but a slow-rendering page is not failed early.
      expect(verificationDetailEmptyPollLimit(detailMode: true), 90);
      expect(verificationDetailEmptyPollLimit(detailMode: false), 30);
    });
  });

  group('getav wait bounds (speed)', () {
    test('mostly-coverless poster wait is bounded at 4 polls', () {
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
          waits: 4,
        ),
        isFalse,
      );
    });
  });

  test('huaduys poster bytes fetch actually runs in-page', () {
    // The wait existed since +1711 but the fetch block was
    // GetAV-gated: huaduys pending was always 0, no bytes
    // landed, posters took the slow native path.
    final script = verificationExtractCardsScript;
    expect(script, contains('posterBytesHost'));
    expect(script, contains(r'huaduys\.(org|vip|com)'));
    expect(script, contains('end GetAV RSC pairing'));
  });

  test('huaduys poster bytes wait like GetAV (Chen 2026-12-30)', () {
    expect(
      verificationGetavCapFetchWait(
        sourceId: 'huaduys',
        pending: 5,
        waits: 0,
        maxWaits: 2,
      ),
      isTrue,
    );
    expect(
      verificationGetavCapFetchWait(
        sourceId: 'huaduys',
        pending: 5,
        waits: 2,
        maxWaits: 2,
      ),
      isFalse,
    );
    expect(
      verificationGetavCapFetchWait(
        sourceId: 'jable',
        pending: 5,
        waits: 0,
        maxWaits: 2,
      ),
      isFalse,
    );
  });

  test('fast first frame properties (Chen 2026-12-30)', () {
    expect(playbackFastStartProperties['cache-pause-initial'], 'no');
    expect(playbackFastStartProperties['cache-pause-wait'], '0');
    expect(
      int.parse(playbackFastStartProperties['demuxer-lavf-probesize']!),
      lessThan(1048576),
    );
  });

  test('gitube alias-concatenated titles enter detail (Chen 2026-12-31)', () {
    // Card titles concatenate aliases; detail carries one.
    // Duplicate/alias titles must not read as not-found.
    expect(
      verificationGimyaiTitleMatches(
        '哈利·波特與魔法石2026 哈利波特：神祕的魔法石',
        '哈利波特：神祕的魔法石',
      ),
      isTrue,
    );
    expect(verificationGimyaiTitleMatches('第二個訊號 信號2', '信號2'), isTrue);
    expect(verificationGimyaiTitleMatches('哈利·波特與魔法石2026', '東張西望粵語'), isFalse);
    // Canonical card vs site-alias detail (Chen 2027-01-01:
    // gimyai 信號2 identity-mismatch); wrong work still fails.
    expect(verificationGimyaiTitleMatches('信號2', '第二個訊號'), isTrue);
    expect(verificationGimyaiTitleMatches('信號2', '訊號2'), isTrue);
    expect(verificationGimyaiTitleMatches('信號2', '東張西望粵語'), isFalse);
    final fallback = Drama(
      id: 'xykk:490355',
      source: 'xykk',
      sourceId: '490355',
      title: '第二個訊號 信號2',
    );
    final parsed = verificationGimyaiWebDetail({
      'url': 'https://gitube.tv/title/490355.html',
      'title': '信號2',
      'covers': [],
      'meta': [],
      'genreIds': [],
      'cards': [],
      'lines': [
        {
          'label': '清晰雲',
          'episodes': [
            {
              'label': '第 1 集',
              'url': 'https://gitube.tv/watch/490355-1-1.html',
            },
          ],
        },
      ],
    }, fallback);
    expect(parsed, isNotNull);
    expect(parsed!.detail.episodes.length, 1);
  });

  test('gitube card title keeps canonical latter alias (Chen 2026-12-31)', () {
    // External card name was still the concatenated alias pair;
    // Chen: keep the latter correct name.
    expect(
      verificationAliasCardTitle('哈利·波特與魔法石2026 哈利波特：神祕的魔法石'),
      '哈利波特：神祕的魔法石',
    );
    expect(verificationAliasCardTitle('第二個訊號 信號2'), '信號2');
    // Ordinary spaced titles keep every segment.
    expect(verificationAliasCardTitle('哈利波特 神祕的魔法石'), '哈利波特 神祕的魔法石');
    expect(verificationAliasCardTitle('進擊的巨人 最終季'), '進擊的巨人 最終季');
    expect(verificationAliasCardTitle('我的英雄學院 劇場版'), '我的英雄學院 劇場版');
    expect(verificationAliasCardTitle('美順與長生'), '美順與長生');
    expect(verificationAliasCardTitle('第二個訊號'), '第二個訊號');
  });

  test('gitube slug-redirect detail still binds by episode id', () {
    final fallback = Drama(
      id: 'xykk:460076',
      source: 'xykk',
      sourceId: '460076',
      title: '太玄胎珠傳',
    );
    final parsed = verificationGimyaiWebDetail({
      'url': 'https://gitube.tv/title/taixuan-460076.html',
      'title': '太玄胎珠傳',
      'covers': [],
      'meta': [],
      'genreIds': [],
      'cards': [],
      'lines': [
        {
          'label': '清晰雲',
          'episodes': [
            {
              'label': '第 1 集',
              'url': 'https://gitube.tv/watch/460076-1-1.html',
            },
          ],
        },
      ],
    }, fallback);
    expect(parsed, isNotNull);
    expect(parsed!.detail.episodes.length, 1);
  });

  test('gitube canonical card title still enters alias detail', () {
    // +1722 cleaned the card to the canonical latter alias,
    // but the detail page carries the former alias only:
    // identity must match via originalTitle (Chen 2026-12-31).
    for (final (title, original, detailTitle) in [
      ('哈利波特：神祕的魔法石', '哈利·波特與魔法石2026 哈利波特：神祕的魔法石', '哈利·波特與魔法石2026'),
      ('信號2', '第二個訊號 信號2', '第二個訊號'),
    ]) {
      final fallback = Drama(
        id: 'xykk:490355',
        source: 'xykk',
        sourceId: '490355',
        title: title,
        originalTitle: original,
      );
      final parsed = verificationGimyaiWebDetail({
        'url': 'https://gitube.tv/title/490355.html',
        'title': detailTitle,
        'covers': [],
        'meta': [],
        'genreIds': [],
        'cards': [],
        'lines': [
          {
            'label': '清晰雲',
            'episodes': [
              {
                'label': '第 1 集',
                'url': 'https://gitube.tv/watch/490355-1-1.html',
              },
            ],
          },
        ],
      }, fallback);
      expect(parsed, isNotNull, reason: title);
      expect(parsed!.detail.drama.title, title);
      expect(parsed.detail.episodes.length, 1);
    }
  });

  test('readable works enter despite hidden challenge flag', () {
    // javrate first entry: works rendered, Turnstile iframe
    // kept challenge=true and the site page stayed revealed
    // until switching source and back (Chen 2026-12-31).
    expect(
      verificationCatalogEntryDecision(
        challenge: true,
        itemCount: 50,
        emptyPolls: 0,
      ),
      VerificationCatalogEntry.enter,
    );
    expect(
      verificationCatalogEntryDecision(
        challenge: true,
        itemCount: 0,
        emptyPolls: 0,
      ),
      VerificationCatalogEntry.challenge,
    );
    // Rendered work links but extraction read none: masked
    // wait, never reveal site page (javrate +1724).
    expect(
      verificationCatalogEntryDecision(
        challenge: true,
        itemCount: 0,
        emptyPolls: 0,
        renderedWorks: 50,
      ),
      VerificationCatalogEntry.wait,
    );
    expect(verificationExtractCardsScript, contains('renderedWorks'));
    // huaduys external covers fetch via weserv in-page so the
    // grid lands together instead of trickling one by one.
    expect(verificationExtractCardsScript, contains('images.weserv.nl'));
  });

  test('visible tick-box holds stable, loading burns no budget', () {
    // xo/javrate Android TV (Chen 2027-01-01): checkbox
    // popped up then vanished, catalog never appeared, while
    // Windows was normal. Visible widget gates even when
    // work links render behind it; readable works still win.
    expect(
      verificationCatalogEntryDecision(
        challenge: true,
        itemCount: 0,
        emptyPolls: 999,
        renderedWorks: 50,
        challengeWidget: true,
      ),
      VerificationCatalogEntry.challenge,
    );
    expect(
      verificationCatalogEntryDecision(
        challenge: true,
        itemCount: 50,
        emptyPolls: 0,
        renderedWorks: 50,
        challengeWidget: true,
      ),
      VerificationCatalogEntry.enter,
    );
    // Extraction reports the visible widget + readyState.
    expect(verificationExtractCardsScript, contains('challengeWidget'));
    expect(
      verificationExtractCardsScript,
      contains('challenges.cloudflare.com'),
    );
    expect(verificationExtractCardsScript, contains('readyState'));
    // Slow Android page load must not burn the empty budget
    // (60x350ms) and seed-reload mid-load/mid-verification.
    expect(
      verificationCatalogPollCountsTowardEmpty(
        pageReady: false,
        challengeNow: false,
        itemCount: 0,
      ),
      isFalse,
    );
    expect(
      verificationCatalogPollCountsTowardEmpty(
        pageReady: false,
        challengeNow: true,
        itemCount: 0,
      ),
      isTrue,
    );
    expect(
      verificationCatalogPollCountsTowardEmpty(
        pageReady: true,
        challengeNow: false,
        itemCount: 0,
      ),
      isTrue,
    );
    // Flag flicker after reveal: hold revealed, no re-mask,
    // until works enter or the page stays clear+empty.
    expect(
      verificationChallengeHold(
        latched: true,
        challengeNow: false,
        itemCount: 0,
        clearPolls: 0,
      ),
      isTrue,
    );
    expect(
      verificationChallengeHold(
        latched: true,
        challengeNow: false,
        itemCount: 0,
        clearPolls: verificationChallengeHoldPolls,
      ),
      isFalse,
    );
    expect(
      verificationChallengeHold(
        latched: true,
        challengeNow: false,
        itemCount: 12,
        clearPolls: 0,
      ),
      isFalse,
    );
    expect(
      verificationChallengeHold(
        latched: false,
        challengeNow: false,
        itemCount: 0,
        clearPolls: 0,
      ),
      isFalse,
    );
  });

  test('stuck masked catalog reveals boundedly, never loads forever', () {
    // javrate/xo Android TV (Chen 2027-01-01 evening): page
    // never ready + tick-box undetected sat masked on
    // 正在載入目錄 with no bound. Reveal at the limit; works
    // or a detected challenge still take their normal paths.
    final limit = verificationCatalogLoadingPollLimit('xo');
    expect(limit, 34);
    expect(verificationCatalogLoadingPollLimit('jable'), 60);
    expect(
      verificationCatalogStuckReveal(
        loadingPolls: limit - 1,
        limit: limit,
        itemCount: 0,
        challengeNow: false,
      ),
      isFalse,
    );
    expect(
      verificationCatalogStuckReveal(
        loadingPolls: limit,
        limit: limit,
        itemCount: 0,
        challengeNow: false,
      ),
      isTrue,
    );
    expect(
      verificationCatalogStuckReveal(
        loadingPolls: limit + 10,
        limit: limit,
        itemCount: 12,
        challengeNow: false,
      ),
      isFalse,
    );
    expect(
      verificationCatalogStuckReveal(
        loadingPolls: limit + 10,
        limit: limit,
        itemCount: 0,
        challengeNow: true,
      ),
      isFalse,
    );
    // Widened tick-box detection shapes ride the script.
    expect(verificationExtractCardsScript, contains('驗證您是人類'));
    expect(verificationExtractCardsScript, contains('cf-turnstile'));
    expect(verificationExtractCardsScript, contains('challengeText'));
  });

  test('huaduys detail hijack reloads bounded with mirror advance', () {
    expect(
      verificationDetailHijackReload(reloadsSoFar: 0, hasMirrors: true).reload,
      isTrue,
    );
    expect(
      verificationDetailHijackReload(
        reloadsSoFar: 0,
        hasMirrors: true,
      ).advanceMirror,
      isFalse,
    );
    expect(
      verificationDetailHijackReload(
        reloadsSoFar: 2,
        hasMirrors: true,
      ).advanceMirror,
      isTrue,
    );
    expect(
      verificationDetailHijackReload(
        reloadsSoFar: verificationDetailHijackReloadLimit,
        hasMirrors: true,
      ).reload,
      isFalse,
    );
  });

  test('gitube raw card chain keeps original alias for detail', () {
    // +1723 regression: extraction cleaned the card title before
    // verificationCardDrama, so originalTitle stayed empty and
    // detail identity failed on device while the hand-built
    // Drama test passed. Walk the real chain: raw card ->
    // verificationCardDrama -> detail parse. Cached canonical
    // cards (originalTitle lost) heal via the alias pair.
    final config = humanVerificationConfigs['xykk']!;
    for (final (raw, canonical, detailTitle) in [
      ('哈利·波特與魔法石2026 哈利波特：神祕的魔法石', '哈利波特：神祕的魔法石', '哈利·波特與魔法石2026'),
      ('第二個訊號 信號2', '信號2', '第二個訊號'),
    ]) {
      final drama = verificationCardDrama(
        config,
        VerificationCard(
          raw,
          'https://gitube.tv/title/490355.html',
          'https://cdn.example/p.jpg',
        ),
      );
      expect(drama.title, canonical, reason: raw);
      expect(drama.originalTitle, raw, reason: raw);
      Map<String, dynamic> payload() => {
        'url': 'https://gitube.tv/title/490355.html',
        'title': detailTitle,
        'covers': [],
        'meta': [],
        'genreIds': [],
        'cards': [],
        'lines': [
          {
            'label': '清晰雲',
            'episodes': [
              {
                'label': '第 1 集',
                'url': 'https://gitube.tv/watch/490355-1-1.html',
              },
            ],
          },
        ],
      };
      expect(verificationGimyaiWebDetail(payload(), drama), isNotNull);
      final cached = Drama(
        id: drama.id,
        source: 'xykk',
        sourceId: drama.sourceId,
        title: canonical,
      );
      expect(verificationGimyaiWebDetail(payload(), cached), isNotNull);
    }
  });

  test('gitube poster badge carries real episode count', () {
    // Chen 2026-12-31: 劇兔外部海報共多少集數是錯誤的 — every
    // card read 共1集 because the site badge was never harvested
    // and Dart defaulted episodes to 1.
    final config = humanVerificationConfigs['xykk']!;
    for (final (badge, episodes, display) in [
      ('更新至19集', 19, '更新至19集'),
      ('更新至第08集', 8, '更新至第08集'),
      ('更新第02集', 2, '更新第02集'),
      ('全03集', 3, '全03集'),
      ('24集全', 24, '24集全'),
      ('更新至30', 30, '共30集'),
      ('全26', 26, '共26集'),
    ]) {
      final drama = verificationCardDrama(
        config,
        VerificationCard(
          '範例作品',
          'https://gitube.tv/title/123.html',
          'https://cdn.example/p.jpg',
          duration: badge,
        ),
      );
      expect(drama.episodes, episodes, reason: badge);
      expect(drama.displayBadge, display, reason: badge);
    }
    // No harvested count: never fabricate 共1集.
    final unknown = verificationCardDrama(
      config,
      const VerificationCard(
        '範例作品',
        'https://gitube.tv/title/123.html',
        'https://cdn.example/p.jpg',
      ),
    );
    expect(unknown.episodes, 0);
    expect(unknown.displayBadge, isNot(contains('共')));
    final finished = verificationCardDrama(
      config,
      const VerificationCard(
        '範例作品',
        'https://gitube.tv/title/123.html',
        'https://cdn.example/p.jpg',
        duration: '已完結',
      ),
    );
    expect(finished.episodes, 0);
    expect(finished.displayBadge, '已完結');
  });

  test('AI短劇 selection survives spaced/simplified names', () {
    final config = humanVerificationConfigs['xykk']!;
    for (final name in ['AI短劇', 'AI 短劇', 'AI短剧', 'AI 短剧']) {
      expect(
        verificationResolveCategory(config.categories, name).name,
        'AI短劇',
        reason: name,
      );
    }
  });

  test('extra remark count shapes parse', () {
    for (final (remark, count) in [
      ('更新中第12集', 12),
      ('连载至30集', 30),
      ('完结24集', 24),
      ('24集完结', 24),
      ('第24集完結', 24),
    ]) {
      expect(verificationRemarkEpisodeCount(remark), count, reason: remark);
    }
  });

  test('hijack reload grace does not burn budget on landing polls', () {
    expect(verificationDetailHijackGracePolls, greaterThanOrEqualTo(6));
    expect(verificationDetailHijackReloadLimit, 5);
  });

  test('AI短劇 is gitube browse/32, not gimyai 38 (Chen 2027-01-01)', () {
    final config = humanVerificationConfigs['xykk']!;
    final ai = config.categories.singleWhere((c) => c.name == 'AI短劇');
    expect(ai.url, 'https://gitube.tv/browse/32.html');
    final groups = verificationGitubeFilterGroups('AI短劇');
    final urls = [
      for (final group in groups)
        for (final option in group.$2) option.url,
    ];
    expect(urls, isNotEmpty);
    expect(urls.every((u) => u.contains('/filter/32-')), isTrue);
  });

  test('xykk background count proof parses only proven counts', () {
    expect(
      verificationXykkCountsFromResult('{"123":316,"456":1,"x":9,"789":0}'),
      {'123': 316, '456': 1},
    );
    expect(verificationXykkCountsFromResult(null), isEmpty);
    expect(verificationXykkCountsFromResult('challenge'), isEmpty);
    final script = verificationXykkCountsFetchScript(['123']);
    expect(script, contains("/title/' + id + '.html"));
    expect(script, contains('/watch/'));
  });

  test('trailer labels are deleted on film sources', () {
    for (final label in ['預告片', '预告', '先導片', '片花', 'Trailer', 'teaser']) {
      expect(isTrailerEpisodeLabel(label), isTrue, reason: label);
    }
    for (final label in ['正片', '第1集', '國語', 'HD']) {
      expect(isTrailerEpisodeLabel(label), isFalse, reason: label);
    }
  });

  test('ad badge prefix is deleted from card titles', () {
    expect(verificationCleanCardTitle('[廣告] MDX-082 戰女無雙'), 'MDX-082 戰女無雙');
    expect(verificationCleanCardTitle('【廣告】ABC-123 作品'), 'ABC-123 作品');
    expect(verificationCleanCardTitle('［广告］ABC-123 作品'), 'ABC-123 作品');
    expect(verificationCleanCardTitle('（廣告）ABC-123 作品'), 'ABC-123 作品');
    expect(verificationCleanCardTitle('ABC-123 廣告作品'), 'ABC-123 廣告作品');
    // Cached cards heal through verificationCardDrama.
    final drama = verificationCardDrama(
      humanVerificationConfigs['jable']!,
      const VerificationCard(
        '[廣告] MDX-082 戰女無雙',
        'https://jable.tv/videos/mdx-082/',
        'https://cdn.example.com/a.jpg',
      ),
    );
    expect(drama.title, 'MDX-082 戰女無雙');
  });

  test('post-verification empty page never seed-reloads into the loop', () {
    expect(
      verificationCatalogEmptyPollLimitFor(challengeSeen: false),
      verificationCatalogEmptyPollLimit,
    );
    expect(
      verificationCatalogEmptyPollLimitFor(challengeSeen: true),
      verificationPostChallengeEmptyPollLimit,
    );
    expect(
      verificationSeedReloadAllowed(challengeSeen: true, reloads: 0),
      isFalse,
    );
    expect(
      verificationSeedReloadAllowed(challengeSeen: false, reloads: 0),
      isTrue,
    );
    expect(
      verificationSeedReloadAllowed(challengeSeen: false, reloads: 2),
      isFalse,
    );
    // 60 empty polls after a tick is still waiting, not failed.
    expect(
      verificationCatalogEntryDecision(
        challenge: false,
        itemCount: 0,
        emptyPolls: 60,
        emptyPollLimit: verificationCatalogEmptyPollLimitFor(
          challengeSeen: true,
        ),
      ),
      VerificationCatalogEntry.wait,
    );
    expect(
      verificationCatalogEntryDecision(
        challenge: false,
        itemCount: 0,
        emptyPolls: verificationPostChallengeEmptyPollLimit,
        emptyPollLimit: verificationCatalogEmptyPollLimitFor(
          challengeSeen: true,
        ),
      ),
      VerificationCatalogEntry.failed,
    );
  });

  test('getav full page accepts without stability or capFetch wait', () {
    expect(
      verificationGetavStableWait(
        sourceId: 'getav',
        stablePolls: 1,
        attempt: 0,
        maxAttempt: 6,
        itemCount: 40,
      ),
      isFalse,
    );
    expect(
      verificationGetavStableWait(
        sourceId: 'getav',
        stablePolls: 1,
        attempt: 0,
        maxAttempt: 6,
        itemCount: 39,
      ),
      isTrue,
    );
    expect(
      verificationGetavCapFetchWait(
        sourceId: 'getav',
        pending: 40,
        waits: 0,
        maxWaits: 0,
      ),
      isFalse,
    );
  });

  group('category switch residue (Chen 2027-01-01 Android TV)', () {
    test('sparse matched page waits bounded polls on every source', () {
      // Jable read 5/7 of a 24-card page and froze hasMore.
      for (final source in ['jable', 'getav', 'xo', 'ppnix', 'xykk']) {
        expect(
          verificationSparseCatalogWait(
            sourceId: source,
            itemCount: 5,
            previousCount: 24,
            attempt: 0,
          ),
          isTrue,
          reason: source,
        );
        expect(
          verificationSparseCatalogWait(
            sourceId: source,
            itemCount: 5,
            previousCount: 24,
            attempt: 4,
          ),
          isFalse,
          reason: source,
        );
      }
      // Full page / genuinely small previous listing: no wait.
      expect(
        verificationSparseCatalogWait(
          sourceId: 'jable',
          itemCount: 24,
          previousCount: 24,
          attempt: 0,
        ),
        isFalse,
      );
      expect(
        verificationSparseCatalogWait(
          sourceId: 'jable',
          itemCount: 5,
          previousCount: 5,
          attempt: 0,
        ),
        isFalse,
      );
    });

    test('mostly-coverless GetAV page waits for posters, bounded', () {
      // Category switch accepted at covers=5/40 painted
      // title cards; posters land about a second later.
      expect(
        verificationGetavPosterWait(
          sourceId: 'getav',
          itemCount: 40,
          withCover: 5,
          waits: 0,
        ),
        isTrue,
      );
      expect(
        verificationGetavPosterWait(
          sourceId: 'getav',
          itemCount: 40,
          withCover: 5,
          waits: 4,
        ),
        isFalse,
      );
      expect(
        verificationGetavPosterWait(
          sourceId: 'getav',
          itemCount: 40,
          withCover: 40,
          waits: 0,
        ),
        isFalse,
      );
    });
  });
}
