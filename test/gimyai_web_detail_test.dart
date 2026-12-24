import 'package:flutter_test/flutter_test.dart';

import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/human_verification.dart';

// gimyai #2986: native detail answered HTTP 403 demanding
// browser verification with a 31-second retry message. The
// detail must instead parse inside the in-app WebView session
// (user verifies personally, auto-loads), with episodes bound
// to the work and lines merged like the native parser.
void main() {
  const fallback = Drama(
    id: 'gimyai:12345',
    source: 'gimyai',
    sourceId: '12345',
    title: '律師菲斯克第二季',
    cover: 'https://img.example/card.jpg',
    episodes: 8,
    category: '電視劇',
  );

  Map<String, dynamic> extraction({
    bool challenge = false,
    String url = 'https://gimyai.tw/detail/12345.html',
    List<dynamic>? lines,
  }) => {
    'url': url,
    'challenge': challenge,
    'title': '律師菲斯克第二季',
    'covers': [
      'https://gimyai.tw/static/placeholder.jpg',
      'https://img.example/detail-poster.jpg',
    ],
    'description': '第二季簡介',
    'meta': [
      {
        'key': '主演',
        'value': '主演 甲 乙',
        'names': ['甲', '乙'],
      },
      {
        'key': '類別',
        'value': '類別 美劇 2025',
        'names': ['美劇'],
      },
      {'key': '狀態', 'value': '狀態 連載中', 'names': <String>[]},
    ],
    'genreIds': ['2', '16'],
    'lines':
        lines ??
        [
          {
            'label': '高清雲',
            'episodes': [
              for (var i = 1; i <= 3; i++)
                {
                  'label': '第0$i集',
                  'url': 'https://gimyai.tw/play/12345-1-$i.html',
                },
              // Another work's anchor must never bind here.
              {'label': '第04集', 'url': 'https://gimyai.tw/play/99999-1-4.html'},
            ],
          },
          {
            'label': '清晰雲',
            'episodes': [
              for (var i = 1; i <= 3; i++)
                {
                  'label': '第0$i集',
                  'url': 'https://gimyai.tw/play/12345-2-$i.html',
                },
            ],
          },
          {
            'label': '備用線路',
            'episodes': [
              {'label': '第01集', 'url': 'https://gimyai.tw/play/12345-3-1.html'},
              // Suspect line extras never extend the episode list.
              {'label': '第09集', 'url': 'https://gimyai.tw/play/12345-3-9.html'},
            ],
          },
        ],
    'cards': [
      {
        'title': '律師菲斯克第一季',
        'status': '全8集',
        'url': 'https://gimyai.tw/detail/11111.html',
        'covers': ['https://img.example/s1.jpg'],
      },
      {
        'title': '律師菲斯克第二季',
        'status': '更新至第3集',
        'url': 'https://gimyai.tw/detail/12345.html',
        'covers': ['https://img.example/s2.jpg'],
      },
      {
        'title': '別的劇第二季',
        'status': '全10集',
        'url': 'https://gimyai.tw/detail/22222.html',
        'covers': <String>[],
      },
    ],
  };

  test('native 403 verification detail routes to WebView, others do not', () {
    expect(
      verificationDetailNeedsWebView(
        'gimyai',
        'gimyai劇迷 作品詳情讀取失敗：gimyai.tw HTTP 403：'
            '片源要求瀏覽器驗證，目前的要求無法通過，請在 31 秒後重試',
      ),
      isTrue,
    );
    expect(
      verificationDetailNeedsWebView('gimyai', 'gimyai.tw HTTP 403'),
      isTrue,
    );
    expect(verificationDetailNeedsWebView('gimyai', '連線逾時，請稍後重試'), isFalse);
    expect(verificationDetailNeedsWebView('maple', 'HTTP 403 瀏覽器驗證'), isFalse);
    expect(verificationDetailNeedsWebView('jable', 'HTTP 403 瀏覽器驗證'), isFalse);
  });

  test('web detail binds episodes to the work and merges lines', () {
    final parsed = verificationGimyaiWebDetail(extraction(), fallback)!;
    // 3 canonical episodes, not 3 lines x 3, no suspect extra,
    // no foreign-work anchor.
    expect(parsed.detail.episodes.length, 3);
    expect(parsed.detail.drama.episodes, 3);
    expect(parsed.detail.drama.title, '律師菲斯克第二季');
    expect(parsed.detail.drama.category, '電視劇');
    // Detail poster only; the placeholder never becomes cover.
    expect(parsed.detail.drama.cover, 'https://img.example/detail-poster.jpg');
    expect(parsed.detail.drama.tags, contains('主演：甲/乙'));
    expect(parsed.detail.drama.onlineDate, '2025');
    expect(parsed.detail.drama.releaseStatus, 'ongoing');
    final first = parsed.detail.episodes.first;
    expect(first.raw['pageUrl'], 'https://gimyai.tw/play/12345-1-1.html');
    expect(first.playLine, '高清雲');
    final variants = (first.raw['playbackVariants'] as List).cast<String>();
    expect(variants, contains('清晰雲\thttps://gimyai.tw/play/12345-2-1.html'));
    expect(variants, contains('備用線路\thttps://gimyai.tw/play/12345-3-1.html'));
    for (final episode in parsed.detail.episodes) {
      expect('${episode.raw['pageUrl']}', contains('/play/12345-'));
    }
  });

  // Chen #2993: no 播放線路 picker — the same episode's lines
  // queue in order for automatic switching, deduplicated, and
  // foreign/parser addresses never become a line.
  test('play line urls queue primary then variants for auto-switch', () {
    expect(
      verificationGimyaiPlayLineUrls(
        'https://gimyai.tw/play/12345-1-1.html',
        [
          '清晰雲\thttps://gimyai.tw/play/12345-2-1.html',
          '備用線路\thttps://gimyai.tw/play/12345-3-1.html',
          '高清雲\thttps://gimyai.tw/play/12345-1-1.html',
          'https://jx.example/?url=https://gimyai.tw/play/12345-9-1.html',
          'https://evil.example/play/12345-4-1.html',
          '',
        ],
      ),
      [
        'https://gimyai.tw/play/12345-1-1.html',
        'https://gimyai.tw/play/12345-2-1.html',
        'https://gimyai.tw/play/12345-3-1.html',
      ],
    );
    expect(
      verificationGimyaiPlayLineUrls('https://evil.example/x', null),
      isEmpty,
    );
  });

  test('challenge, wrong page and shell keep waiting (null)', () {
    expect(
      verificationGimyaiWebDetail(extraction(challenge: true), fallback),
      isNull,
    );
    expect(
      verificationGimyaiWebDetail(
        extraction(url: 'https://gimyai.tw/detail/99999.html'),
        fallback,
      ),
      isNull,
    );
    expect(
      verificationGimyaiWebDetail(extraction(lines: const []), fallback),
      isNull,
    );
  });

  test('single-entry lines are one 正片 with variants', () {
    final parsed = verificationGimyaiWebDetail(
      extraction(
        lines: [
          {
            'label': '高清雲',
            'episodes': [
              {'label': 'HD', 'url': 'https://gimyai.tw/play/12345-1-1.html'},
            ],
          },
          {
            'label': '清晰雲',
            'episodes': [
              {'label': 'HD', 'url': 'https://gimyai.tw/play/12345-2-1.html'},
            ],
          },
        ],
      ),
      fallback,
    )!;
    expect(parsed.detail.episodes.length, 1);
    expect(parsed.detail.episodes.single.title, '正片');
  });

  // Chen 2026-12-24: 《沙丘3》電影顯示 5 集，實際 5 條線路。
  // Quality/version labels (1080P/4K/TC中字/國語版) are not
  // episode numbers, and the sid/nid in the play address —
  // not the DOM boxes — separates lines from episodes.
  test('quality-labelled film lines are one 正片, not five episodes', () {
    final parsed = verificationGimyaiWebDetail(
      extraction(
        lines: [
          for (final (index, label) in [
            (1, 'HD'),
            (2, '1080P'),
            (3, 'TC中字'),
            (4, '4K'),
            (5, '國語版'),
          ])
            {
              'label': '線路$index',
              'episodes': [
                {
                  'label': label,
                  'url': 'https://gimyai.tw/play/12345-$index-1.html',
                },
              ],
            },
        ],
      ),
      fallback,
    )!;
    expect(parsed.detail.episodes.length, 1);
    expect(parsed.detail.drama.episodes, 1);
    expect(parsed.detail.episodes.single.title, '正片');
    final variants =
        (parsed.detail.episodes.single.raw['playbackVariants'] as List)
            .cast<String>();
    expect(variants.length, 4);
  });

  // Chen 2026-12-24: 《沙丘3》英語 / TC中字v2 顯示共2集，
  // 英語是語言欄位。Distinct version-only labels are one film.
  test('language version labels are one 正片, not two episodes', () {
    final parsed = verificationGimyaiWebDetail(
      extraction(
        lines: [
          {
            'label': 'DTYun',
            'episodes': [
              {'label': '英語', 'url': 'https://gimyai.tw/play/12345-1-1.html'},
              {
                'label': 'TC中字v2',
                'url': 'https://gimyai.tw/play/12345-1-2.html',
              },
            ],
          },
        ],
      ),
      fallback,
    )!;
    expect(parsed.detail.episodes.length, 1);
    expect(parsed.detail.drama.episodes, 1);
    expect(parsed.detail.episodes.single.title, '正片');
  });

  test('flattened line anchors regroup by sid into one 正片', () {
    final parsed = verificationGimyaiWebDetail(
      extraction(
        lines: [
          {
            'label': '播放',
            'episodes': [
              for (var sid = 1; sid <= 5; sid++)
                {
                  'label': 'HD',
                  'url': 'https://gimyai.tw/play/12345-$sid-1.html',
                },
            ],
          },
        ],
      ),
      fallback,
    )!;
    expect(parsed.detail.episodes.length, 1);
    final variants =
        (parsed.detail.episodes.single.raw['playbackVariants'] as List)
            .cast<String>();
    expect(variants.length, 4);
  });

  test('series HD-labelled line matches numbered line by nid', () {
    final parsed = verificationGimyaiWebDetail(
      extraction(
        lines: [
          {
            'label': '優質雲',
            'episodes': [
              for (var i = 1; i <= 3; i++)
                {
                  'label': '第0$i集',
                  'url': 'https://gimyai.tw/play/12345-1-$i.html',
                },
            ],
          },
          {
            'label': '高速雲',
            'episodes': [
              for (var i = 1; i <= 3; i++)
                {
                  'label': 'HD',
                  'url': 'https://gimyai.tw/play/12345-2-$i.html',
                },
            ],
          },
        ],
      ),
      fallback,
    )!;
    expect(parsed.detail.episodes.length, 3);
    for (var i = 0; i < 3; i++) {
      final variants =
          (parsed.detail.episodes[i].raw['playbackVariants'] as List)
              .cast<String>();
      expect(variants.length, 1);
      expect(variants.single, contains('/play/12345-2-${i + 1}.html'));
    }
  });

  test('season candidates classify exact-base seasons only', () {
    final parsed = verificationGimyaiWebDetail(extraction(), fallback)!;
    final seasons = verificationGimyaiWebSeasons(
      parsed.detail.drama,
      parsed.seasonCandidates,
    );
    expect(seasons.map((s) => s.number).toList(), [1, 2]);
    expect(seasons.first.drama.sourceId, '11111');
    expect(seasons.first.drama.episodes, 8);
    expect(seasons.last.drama.id, 'gimyai:12345');
    // No sibling -> no selector; unrelated rail cards invent none.
    expect(verificationGimyaiWebSeasons(fallback, const []), isEmpty);
  });

  test('title identity mismatch never shows the wrong work', () {
    // Chen: 《快樂老家第二季》 poster opened 《東張西望》粵語.
    expect(
      verificationGimyaiTitleMatches('快樂老家第二季', '東張西望粵語'),
      isFalse,
    );
    expect(
      verificationGimyaiTitleMatches('快樂老家第二季', '快樂老家第2季粵語'),
      isTrue,
    );
    expect(verificationGimyaiTitleMatches('東張西望', '東張西望粵語'), isTrue);
    final wrong = extraction()..['title'] = '東張西望粵語';
    expect(verificationGimyaiWebDetail(wrong, fallback), isNull);
  });

  test('plain-text cast row and suffix seasons integrate', () {
    final data = extraction()
      ..['meta'] = [
        {
          'key': '演員',
          'value': '演員 甲演員、乙演員',
          'names': <String>[],
        },
      ]
      ..['cards'] = [
        {
          'title': '律師菲斯克粵語',
          'status': '全8集',
          'url': 'https://gimyai.tw/detail/11111.html',
          'covers': ['https://img.example/s1.jpg'],
        },
        {
          'title': '律師菲斯克第二季粵語',
          'status': '更新至第3集',
          'url': 'https://gimyai.tw/detail/12345.html',
          'covers': ['https://img.example/s2.jpg'],
        },
      ];
    final parsed = verificationGimyaiWebDetail(data, fallback)!;
    expect(parsed.detail.drama.tags, contains('主演：甲演員/乙演員'));
    final seasons = verificationGimyaiWebSeasons(
      parsed.detail.drama,
      parsed.seasonCandidates,
    );
    expect(seasons.map((s) => s.number).toList(), [1, 2]);
    expect(seasons.first.drama.sourceId, '11111');
  });

  test('catalog verifies in WebView with 全部 plus six categories', () {
    // Chen 2026-12-23: native catalog HTTP 403 dead end, so
    // the catalog loads in the same WebView session as the
    // detail; 全部 is the landing listing, then the six
    // site-nav categories.
    final config = humanVerificationConfigs['gimyai']!;
    expect(sourceCatalogInWebView('gimyai'), isTrue);
    expect(config.categories.map((c) => c.name).toList(), [
      '全部',
      '電視劇',
      '短劇',
      '電影',
      '動漫',
      '綜藝',
      '漫劇',
    ]);
    expect(config.detailUrl('12345'), 'https://gimyai.tw/detail/12345.html');
    // Extraction mirrors the native detail selectors and reports
    // a challenge instead of trying to pass it.
    expect(verificationGimyaiDetailExtractScript, contains('episodes-route'));
    expect(verificationGimyaiDetailExtractScript, contains('route-title'));
    expect(verificationGimyaiDetailExtractScript, contains('detail__title'));
    expect(verificationGimyaiDetailExtractScript, contains('challenge'));
  });

  // Chen iOS 2026-12-23: catalog cards all showed 共1集
  // (detail correct) and search found nothing. The WebView
  // extraction never harvested .poster__status, so every card
  // fell back to episodes=1 with an empty badge; and the
  // search address spelled page 1 explicitly while the site
  // canonicalizes it to the empty page field, so the strict
  // extraction target check never matched the results page.
  test('catalog card status counts episodes, never a fake 共1集', () {
    final config = humanVerificationConfigs['gimyai']!;
    Drama card(String status) => verificationCardDrama(
      config,
      VerificationCard(
        '範例劇',
        'https://gimyai.tw/detail/301.html',
        'https://img.example/a.jpg',
        duration: status,
      ),
    );
    expect(card('更新至25集').episodes, 25);
    expect(card('更新至25集').badge, '更新至25集');
    expect(card('35集全').episodes, 35);
    expect(card('全2期').episodes, 2);
    expect(card('更新至25').episodes, 25);
    expect(card('1集').episodes, 1);
    // No count in the remark: badge the remark itself with
    // episodes unknown, never a fabricated 共1集.
    expect(card('已完結').episodes, 0);
    expect(card('已完結').badge, '已完結');
    expect(card('HD').episodes, 0);
    expect(card('').episodes, 0);
    expect(card('').badge, '');
    // Date remarks are not counts.
    expect(verificationRemarkEpisodeCount('更新至20261127期'), 0);
    expect(verificationRemarkEpisodeCount('更新至20261127'), 0);
    expect(verificationRemarkEpisodeCount('番外集全'), 0);
    // Extraction harvests the status element into duration.
    expect(verificationExtractCardsScript, contains('poster__status'));
    expect(verificationExtractCardsScript, contains('gimyai'));
  });

  test('search uses canonical find address and matches it', () {
    final config = humanVerificationConfigs['gimyai']!;
    // The site's own search form shape (?wd=, 14 empty dash
    // fields), query-encoded.
    expect(
      config.searchUrl('馬國明'),
      'https://gimyai.tw/find/-------------.html'
      '?wd=%E9%A6%AC%E5%9C%8B%E6%98%8E',
    );
    expect(config.searchUrl('a b'), contains('?wd=a+b'));
    expect(config.searchUrl('a-b'), contains('?wd=a-b'));
    // Both spellings of the same search satisfy the target
    // check (form shape served as-is, or canonicalized to
    // the actor-link field shape); a different keyword or a
    // stale category page does not.
    final target = config.searchUrl('馬國明');
    expect(
      verificationExtractionMatchesTarget(
        config,
        {
          'url':
              'https://gimyai.tw/find/-%E9%A6%AC%E5%9C%8B%E6%98%8E------------.html',
        },
        target,
        1,
      ),
      isTrue,
    );
    expect(
      verificationSameListing(
        target,
        'https://gimyai.tw/find/-%E9%A6%AC%E5%9C%8B%E6%98%8E---------2---.html',
      ),
      isTrue,
    );
    expect(
      verificationSameListing(target, config.searchUrl('其他人')),
      isFalse,
    );
    // 載入更多 from the form shape pages in the field shape,
    // keyword moved into its dash field, query dropped.
    expect(
      verificationNextPageUrl(config, target, 2),
      'https://gimyai.tw/find/-%E9%A6%AC%E5%9C%8B%E6%98%8E---------2---.html',
    );
    expect(
      verificationExtractionMatchesTarget(config, {'url': target}, target, 1),
      isTrue,
    );
    expect(
      verificationExtractionMatchesTarget(
        config,
        {
          'url':
              'https://gimyai.tw/find/-%E9%A6%AC%E5%9C%8B%E6%98%8E---------1---.html',
        },
        target,
        1,
      ),
      isTrue,
    );
    expect(
      verificationExtractionMatchesTarget(
        config,
        {'url': config.searchUrl('其他人')},
        target,
        1,
      ),
      isFalse,
    );
    expect(
      verificationExtractionMatchesTarget(
        config,
        {'url': 'https://gimyai.tw/explore/2-----------.html'},
        target,
        1,
      ),
      isFalse,
    );
    // Page 2 of the same search still requires page 2.
    expect(
      verificationExtractionMatchesTarget(config, {'url': target}, target, 2),
      isFalse,
    );
  });

  // Chen 2026-12-23 (after the canonical-address fix): search
  // showed 此分類讀不到作品，已保留目前目錄. The category
  // sparse guard judged by the global poll count and against
  // the fuller catalog on screen, so a search page that
  // matched late was rejected on its first still-empty
  // extraction, and a genuine 1–2-work result was rejected
  // as a sparse category. Search acceptance is judged by
  // matched polls of the search page itself.
  test('search results accept 1-2 works, zero settles empty', () {
    final config = humanVerificationConfigs['gimyai']!;
    expect(verificationIsGimyaiSearchUrl(config.searchUrl('範例')), isTrue);
    expect(
      verificationIsGimyaiSearchUrl(
        'https://gimyai.tw/explore/2-----------.html',
      ),
      isFalse,
    );
    expect(
      verificationIsGimyaiSearchUrl('https://gimyai.tw/detail/301.html'),
      isFalse,
    );
    VerificationSearchDecision decide(
      int items,
      int matched,
      int stable,
    ) => verificationSearchDecision(
      itemCount: items,
      matchedPolls: matched,
      stablePolls: stable,
    );
    // A full result page accepts at once.
    expect(decide(24, 1, 1), VerificationSearchDecision.accept);
    // 1–2 works: first read waits for a confirming read, the
    // same set twice accepts — never rejected for being
    // sparser than the category catalog behind it.
    expect(decide(1, 1, 1), VerificationSearchDecision.wait);
    expect(decide(1, 2, 2), VerificationSearchDecision.accept);
    expect(decide(2, 2, 2), VerificationSearchDecision.accept);
    // A set that keeps changing still settles, bounded.
    expect(decide(2, 6, 1), VerificationSearchDecision.accept);
    // Zero works: late rendering gets its matched-poll
    // budget (a first matched-but-empty read after a slow
    // canonical redirect is not a rejection), then the
    // search settles empty instead of restoring the category.
    expect(decide(0, 1, 1), VerificationSearchDecision.wait);
    expect(decide(0, 11, 11), VerificationSearchDecision.wait);
    expect(decide(0, 12, 12), VerificationSearchDecision.empty);
  });
}

// ci rerun trigger

// ci rerun trigger

// ci rerun trigger

// ci rerun trigger
