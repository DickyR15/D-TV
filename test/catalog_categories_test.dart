import 'dart:async';
import 'package:hgtv/catalog_browser.dart';
import 'package:hgtv/core_bridge.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/ranking_search_cache.dart';
import 'package:flutter_test/flutter_test.dart';

import 'fixtures.dart';

class CategoryRepository extends FixtureRepository {
  final categoryRequests = <String>[];
  final sortRequests = <String>[];
  int cachedReads = 0;
  int cachedPreviewReads = 0;
  int categoryLoads = 0;
  Completer<void>? cachedWaitStarted;
  Completer<void>? releaseCached;
  bool failLegacy = false;
  bool legacyAnimeMenuName = false;
  bool failCategories = false;
  bool paginate = false;

  @override
  Future<CatalogPage?> cachedPreview(
    String source, {
    String category = '',
  }) async {
    cachedPreviewReads++;
    if (category.isNotEmpty) return null;
    final page = cachedPages[source];
    if (page == null || page.items.isEmpty) return null;
    return CatalogPage(
      page.items.take(30).toList(),
      hasMore: false,
      page: page.page,
      warning: page.warning,
      fresh: page.fresh,
    );
  }

  @override
  Future<CatalogPage> cached(String source, {String category = ''}) async {
    cachedReads++;
    final started = cachedWaitStarted;
    final release = releaseCached;
    if (started != null && release != null) {
      if (!started.isCompleted) started.complete();
      await release.future;
    }
    return category.isEmpty
        ? cachedPages[source] ?? CatalogPage([])
        : CatalogPage([]);
  }

  @override
  Future<List<CatalogCategory>> categories(
    String source, {
    bool force = false,
  }) async {
    categoryLoads++;
    if (failCategories) throw AppFailure('分類載入失敗');
    return switch (source) {
    'hongguo' => const [
      CatalogCategory.all,
      CatalogCategory('short_play', '真人劇'),
      CatalogCategory('comic_series', '漫劇'),
      CatalogCategory('ai_series', 'AI 劇'),
    ],
      'huangguo-video' => const [
        CatalogCategory.all,
        CatalogCategory('2', '短片'),
      ],
    'huangguoai' => const [
      CatalogCategory.all,
      CatalogCategory('ai-duanju', 'AI 短劇'),
      CatalogCategory('ai-manju', 'AI 漫劇'),
    ],
    'cloudfront' => const [
      CatalogCategory.all,
      CatalogCategory('old-short', 'AI成人短劇'),
    ],
    'duoduo' => const [
      CatalogCategory.all,
      CatalogCategory('1', '電影'),
      CatalogCategory('2', '劇集'),
      CatalogCategory('3', '動畫'),
      CatalogCategory('4', '綜藝'),
    ],
    'hanxiaoquan' => const [
      CatalogCategory.all,
      CatalogCategory('1', '最新韓劇'),
      CatalogCategory('2', '韓國電影'),
      CatalogCategory('3', '韓國綜藝'),
    ],
    'kkys' => [
      CatalogCategory.all,
      const CatalogCategory('1', '電影'),
      const CatalogCategory('2', '連續劇'),
      CatalogCategory('3', legacyAnimeMenuName ? '動畫' : '動漫'),
      const CatalogCategory('4', '綜藝紀錄'),
      const CatalogCategory('6', '短劇'),
      if (legacyAnimeMenuName) const CatalogCategory('9', '影集'),
    ],
    'fourkvm' => [
      CatalogCategory.all,
      const CatalogCategory('1', '電影'),
      const CatalogCategory('2', '電視劇'),
      CatalogCategory('3', legacyAnimeMenuName ? '动画' : '動漫'),
      if (legacyAnimeMenuName) const CatalogCategory('9', '未分類'),
    ],
    'ikanbot' => const [
      CatalogCategory.all,
      CatalogCategory('movie-热门', '熱門電影'),
      CatalogCategory('tv-热门', '熱門影集'),
      CatalogCategory('tv-国产剧', '中國劇'),
      CatalogCategory('tv-日剧', '日劇'),
      CatalogCategory('tv-韩剧', '韓劇'),
      CatalogCategory('tv-美剧', '美劇'),
      CatalogCategory('tv-英剧', '英劇'),
      CatalogCategory('tv-港剧', '港劇'),
      CatalogCategory('tv-日本动画', '日本動畫'),
      CatalogCategory('tv-综艺', '綜藝'),
      CatalogCategory('tv-纪录片', '紀錄片'),
    ],
    _ => const [CatalogCategory.all],
    };
  }

  @override
  Future<CatalogPage> catalogWithSort(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
    String sort = '',
    Map<String, String> filters = const {},
  }) async {
    sortRequests.add('$source|$sort|$page|$filters');
    return catalog(
      source,
      page: page,
      query: query,
      category: category,
      force: force,
    );
  }

  @override
  Future<CatalogPage> catalog(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
  }) async {
    categoryRequests.add('$source|$category|$page');
    if (source == 'cloudfront' && failLegacy) throw AppFailure('合成入口失敗');
    return CatalogPage(
      [
        Drama(
          id: '$source:$category:$page',
          source: source,
          title: '$source · ${category.isEmpty ? '全部' : category}',
          category: source == 'hongguo' ? '異能' : '',
        ),
      ],
      page: page,
      hasMore: paginate && source == 'huangguo-video' && page == 1,
    );
  }
}

void main() {
  test(
    'Hongguo categories match 1.0.7: all, types, then genre chips in order',
    () async {
      final repository = CategoryRepository();
      final browser = CatalogBrowser(repository);
      const group = SourceGroup('hongguo', '紅果', [SourceSite.hongguo]);

      await browser.loadCategories(group);
      final names = browser
          .categories(group)
          .map((category) => category.name)
          .toList();
      expect(names.take(14), [
        '全部',
        '真人劇',
        '漫劇',
        'AI 劇',
        '劇情',
        '動作',
        '反轉',
        '古裝',
        '奇幻',
        '家庭',
        '年代',
        '愛情',
        '懸疑',
        '成長',
      ]);
      expect(names, isNot(contains('短劇')));
      // Genre chips are local filters; the type chips keep source ids.
      final genre = browser
          .categories(group)
          .singleWhere((category) => category.name == '古裝');
      expect(genre.id, 'local:古裝');
      expect(genre.local, isTrue);
    },
  );

  test(
    'Duoduo sort choices are passed to the native catalog requests',
    () async {
      final repository = CategoryRepository();
      final browser = CatalogBrowser(repository);
      const group = SourceGroup('duoduo', '多多影視', [SourceSite.duoduo]);

      await browser.loadCategories(group);
      final anime = browser
          .categories(group)
          .singleWhere((category) => category.name == '動漫');
      expect(anime.id, 'category:動漫');
      expect(browser.sourceCategoryId(group, anime.id, 'duoduo'), '3');

      final latest = await browser.load(
        group,
        category: anime.id,
        sort: 'time',
      );
      expect(latest.items, hasLength(1));
      expect(repository.sortRequests, ['duoduo|time|1|{}']);
      expect(repository.categoryRequests.last, 'duoduo|3|1');

      final score = await browser.load(
        group,
        category: anime.id,
        sort: 'score',
      );
      expect(score.items, hasLength(1));
      expect(repository.sortRequests.last, 'duoduo|score|1|{}');
      expect(repository.categoryRequests.last, 'duoduo|3|1');
    },
  );

  test(
    'cached preview paints posters before the full catalog cache finishes reading',
    () async {
      final repository = CategoryRepository();
      repository.cachedPages['hongguo'] = CatalogPage(
        [
          for (var i = 0; i < 45; i++)
            Drama(id: 'hongguo:preview-$i', source: 'hongguo', title: '快取劇 $i'),
        ],
        page: 1,
        hasMore: true,
        fresh: true,
      );
      repository.cachedWaitStarted = Completer<void>();
      repository.releaseCached = Completer<void>();
      final browser = CatalogBrowser(repository);
      const group = SourceGroup('hongguo', '紅果', [SourceSite.hongguo]);
      final painted = Completer<CatalogPage>();
      final loading = browser.load(
        group,
        useCache: true,
        onCached: (page) {
          if (!painted.isCompleted) painted.complete(page);
        },
      );

      final firstPaint = await painted.future.timeout(
        const Duration(seconds: 1),
      );
      expect(firstPaint.items, hasLength(30));
      expect(repository.cachedPreviewReads, 1);
      expect(repository.cachedReads, 1);
      repository.releaseCached!.complete();
      final complete = await loading;
      expect(complete.items, hasLength(45));
    },
  );

  test(
    'category menu starts loading while cached catalog read is still pending',
    () async {
      final repository = CategoryRepository();
      repository.cachedWaitStarted = Completer<void>();
      repository.releaseCached = Completer<void>();
      final browser = CatalogBrowser(repository);
      const group = SourceGroup('hongguo', '紅果', [SourceSite.hongguo]);

      final loading = browser.loadCategories(group);
      await repository.cachedWaitStarted!.future.timeout(
        const Duration(seconds: 1),
      );
      expect(repository.categoryLoads, 1);
      // The category menu should finish while the full catalog cache is pending.
      await loading.timeout(const Duration(seconds: 1));
      repository.releaseCached!.complete();
    },
  );

  test(
    'recent fresh catalog session reuses memory instead of rereading the native cache',
    () async {
      final repository = CategoryRepository();
      repository.cachedPages['hongguo'] = CatalogPage([
        const Drama(
          id: 'hongguo:cached-fresh',
          source: 'hongguo',
          title: '快取熱門劇',
        ),
      ], fresh: true);
      final browser = CatalogBrowser.shared(repository);
      const group = SourceGroup('hongguo', '紅果', [SourceSite.hongguo]);

      final first = await browser.load(group, useCache: true);
      expect(
        first.items.map((item) => item.id),
        contains('hongguo:cached-fresh'),
      );
      expect(repository.cachedReads, 1);

      final recreatedBrowser = CatalogBrowser.shared(repository);
      expect(identical(browser, recreatedBrowser), isTrue);
      final second = await recreatedBrowser.load(group, useCache: true);
      expect(
        second.items.map((item) => item.id),
        contains('hongguo:cached-fresh'),
      );
      expect(repository.cachedReads, 1);
    },
  );

  test(
    'cache-only warmup seeds memory so opening catalog can paint immediately',
    () async {
      final repository = CategoryRepository();
      repository.cachedPages['hongguo'] = CatalogPage(const [
        Drama(id: 'hongguo:warmed', source: 'hongguo', title: '預熱快取劇'),
      ], fresh: true);
      final browser = CatalogBrowser.shared(repository);
      const group = SourceGroup('hongguo', '紅果', [SourceSite.hongguo]);

      final warmed = await browser.load(group, useCache: true, cacheOnly: true);
      expect(warmed.items.map((item) => item.id), contains('hongguo:warmed'));
      expect(repository.categoryRequests, isEmpty);
      expect(repository.cachedReads, 1);

      final visible = await browser.load(group, useCache: true);
      expect(visible.items.map((item) => item.id), contains('hongguo:warmed'));
      expect(repository.cachedReads, 1);
      expect(repository.categoryRequests, isEmpty);
    },
  );

  test(
    'remote content types never hide fine categories from cached pages',
    () async {
      final repository = CategoryRepository();
      repository.cachedPages['hongguo'] = CatalogPage(const [
        Drama(
          id: 'hongguo:old1',
          source: 'hongguo',
          title: '快取劇甲',
          category: '都市',
        ),
        Drama(
          id: 'hongguo:old2',
          source: 'hongguo',
          title: '快取劇乙',
          category: '成長',
        ),
      ], page: 7);
      final browser = CatalogBrowser(repository);
      const group = SourceGroup('hongguo', '紅果', [SourceSite.hongguo]);
      await browser.loadCategories(group);
      await browser.load(group, category: 'category:漫劇');
      expect(
        browser.categories(group).map((category) => category.name),
        containsAll(['真人劇', '漫劇', 'AI 劇', '都市', '成長', '異能']),
      );
      final local = await browser.load(group, category: 'local:都市');
      expect(local.items.map((drama) => drama.id), contains('hongguo:old1'));
    },
  );

  test(
    'empty cache snapshot does not block later local category warmup',
    () async {
      final repository = CategoryRepository();
      final browser = CatalogBrowser(repository);
      const group = SourceGroup('hongguo', '紅果', [SourceSite.hongguo]);

      await browser.loadCategories(group);
      // Allow the background empty cache request to complete before content appears.
      await Future<void>.delayed(Duration.zero);
      repository.cachedPages['hongguo'] = CatalogPage(const [
        Drama(
          id: 'hongguo:later-cache',
          source: 'hongguo',
          title: '後到的科幻短劇',
          category: '科幻',
        ),
      ]);

      await browser.load(group, useCache: true, cacheOnly: true);
      expect(
        browser.categories(group).map((category) => category.name),
        contains('科幻'),
      );
    },
  );

  test(
    'category choices reuse cached results and refresh when new local categories arrive',
    () async {
      final repository = CategoryRepository();
      repository.cachedPages['hongguo'] = CatalogPage(const [
        Drama(
          id: 'hongguo:cached-city',
          source: 'hongguo',
          title: '都市短劇',
          category: '都市',
        ),
      ]);
      final browser = CatalogBrowser(repository);
      const group = SourceGroup('hongguo', '紅果', [SourceSite.hongguo]);

      await browser.loadCategories(group);
      final first = browser.categories(group);
      final second = browser.categories(group);
      expect(identical(first[1], second[1]), isTrue);
      expect(first.map((category) => category.name), contains('都市'));

      repository.cachedPages['hongguo'] = CatalogPage(const [
        Drama(
          id: 'hongguo:cached-city',
          source: 'hongguo',
          title: '都市短劇',
          category: '都市',
        ),
        Drama(
          id: 'hongguo:cached-scifi',
          source: 'hongguo',
          title: '科幻短劇',
          category: '科幻',
        ),
      ]);
      await browser.loadCategories(group, cacheOnly: true);

      expect(
        browser.categories(group).map((category) => category.name),
        contains('科幻'),
      );
    },
  );

  test(
    'revisited stale category paints remembered posters before refresh completes',
    () async {
      final repository = CategoryRepository();
      final browser = CatalogBrowser(repository);
      const group = SourceGroup('hongguo', '紅果', [SourceSite.hongguo]);

      await browser.load(group, useCache: true);
      final remembered = await browser.load(
        group,
        category: 'category:漫劇',
        useCache: true,
      );
      expect(remembered.items, isNotEmpty);
      final callsBeforeRevisit = repository.categoryRequests.length;
      final start = DateTime.now();
      final revisited = await browser.load(
        group,
        category: 'category:漫劇',
        useCache: true,
        onCached: (_) {},
      );
      expect(revisited.items, isNotEmpty);
      expect(
        repository.categoryRequests.length,
        greaterThanOrEqualTo(callsBeforeRevisit),
      );
      expect(
        DateTime.now().difference(start),
        lessThan(const Duration(seconds: 1)),
      );
    },
  );

  test(
    'Huangguo video, AI and legacy catalogs load and paginate independently',
    () async {
      final repository = CategoryRepository()..paginate = true;
      final browser = CatalogBrowser(repository);
      final groups = SourceGroup.fromSources(SourceSite.knownValues);
      final video = groups.firstWhere((group) => group.id == 'huangguo-video');
      final ai = groups.firstWhere((group) => group.id == 'huangguoai');
      final legacy = groups.firstWhere((group) => group.id == 'cloudfront');

      expect(video.sources.map((source) => source.id), ['huangguo-video']);
      expect(ai.sources.map((source) => source.id), ['huangguoai']);
      expect(legacy.sources.map((source) => source.id), ['cloudfront']);

      final firstVideoPage = await browser.load(video);
      expect(firstVideoPage.items.length, 1);
      expect(firstVideoPage.items.single.source, 'huangguo-video');
      expect(firstVideoPage.hasMore, isTrue);
      expect(repository.categoryRequests, ['huangguo-video||1']);

      final secondVideoPage = await browser.load(video, more: true);
      expect(secondVideoPage.items.length, 2);
      expect(
        secondVideoPage.items.every((item) => item.source == 'huangguo-video'),
        isTrue,
      );
      expect(repository.categoryRequests, contains('huangguo-video||2'));
      expect(repository.categoryRequests, isNot(contains('huangguoai||2')));
      expect(repository.categoryRequests, isNot(contains('cloudfront||2')));

      await browser.load(ai);
      expect(repository.categoryRequests, contains('huangguoai||1'));
      expect(repository.categoryRequests, isNot(contains('huangguoai||2')));

      repository.failLegacy = true;
      await expectLater(browser.load(legacy), throwsA(isA<AppFailure>()));
      expect(repository.categoryRequests, contains('cloudfront||1'));
      expect(repository.categoryRequests, isNot(contains('huangguo-video||3')));
      expect(repository.categoryRequests, isNot(contains('huangguoai||3')));

      repository.failLegacy = false;
      final retriedLegacyPage = await browser.load(legacy, force: true);
      expect(retriedLegacyPage.items.single.source, 'cloudfront');
      expect(retriedLegacyPage.warning, isEmpty);
      expect(
        repository.categoryRequests.where((r) => r == 'cloudfront||1').length,
        2,
      );
    },
  );

  test(
    'search merges matches from the loaded catalog and four-board ranking cache',
    () async {
      RankingSearchCache.clearForTesting();
      addTearDown(RankingSearchCache.clearForTesting);
      final repository = CategoryRepository();
      repository.cachedPages['hongguo'] = CatalogPage(const [
          Drama(
            id: 'hongguo:catalog-cache-match',
            source: 'hongguo',
            title: '分類快取命中測試劇',
            category: '真人劇',
          ),
      ], fresh: true);
      const group = SourceGroup('hongguo', '紅果', [SourceSite.hongguo]);
      final browser = CatalogBrowser(repository);

      // Warm the browser's catalog cache, as happens on the home screen.
      await browser.load(group, useCache: true);
      RankingSearchCache.remember(const [
        Drama(
          id: 'hongguo:ranking-cache-match',
          source: 'hongguo',
          title: '真人榜快取命中測試劇',
          category: '真人劇',
        ),
      ]);

      final result = await browser.load(group, query: '快取命中測試劇');
      final ids = result.items.map((item) => item.id).toSet();
      expect(ids, contains('hongguo:catalog-cache-match'));
      expect(ids, contains('hongguo:ranking-cache-match'));
    },
  );

  test(
    'official provider menus do not mix in cached free-form categories',
    () async {
    final repository = CategoryRepository();
    repository.cachedPages['duoduo'] = CatalogPage(const [
        Drama(id: 'duoduo:1', source: 'duoduo', title: '舊快取資料', category: '影視'),
      Drama(
        id: 'duoduo:2',
        source: 'duoduo',
        title: '另一筆舊快取資料',
        category: '院線',
      ),
    ]);
    repository.cachedPages['hanxiaoquan'] = CatalogPage(const [
      Drama(
        id: 'hanxiaoquan:1',
        source: 'hanxiaoquan',
        title: '韓劇快取',
        category: '自訂舊分類',
      ),
    ]);
    final browser = CatalogBrowser(repository);
    const duoduo = SourceGroup('duoduo', '多多影視', [SourceSite.duoduo]);
      const hanxiaoquan = SourceGroup('hanxiaoquan', '韓小圈', [
        SourceSite.hanxiaoquan,
      ]);

    await browser.loadCategories(duoduo);
    await browser.loadCategories(hanxiaoquan);

      expect(browser.categories(duoduo).map((category) => category.name), [
        '全部',
        '電影',
        '劇集',
        '動漫',
        '綜藝',
      ]);
      expect(browser.categories(hanxiaoquan).map((category) => category.name), [
        '全部',
        '最新韓劇',
        '韓國電影',
        '韓國綜藝',
      ]);
    expect(
      browser.categories(duoduo).map((category) => category.name),
      isNot(contains('影視')),
    );
    },
  );

  test('kkys/fourkvm chips are menu-only with 動漫 and no 影視/未分類/綜藝', () async {
    final repository = CategoryRepository();
    // Cached rows carry the free-form names that used to leak in as chips.
    repository.cachedPages['kkys'] = CatalogPage(const [
      Drama(id: 'kkys:1', source: 'kkys', title: '甲', category: '影視'),
      Drama(id: 'kkys:2', source: 'kkys', title: '乙', category: ''),
      Drama(id: 'kkys:3', source: 'kkys', title: '丙', category: '動作'),
    ]);
    repository.cachedPages['fourkvm'] = CatalogPage(const [
      Drama(id: 'fourkvm:1', source: 'fourkvm', title: '甲', category: '影視'),
      Drama(id: 'fourkvm:2', source: 'fourkvm', title: '乙', category: ''),
      Drama(id: 'fourkvm:3', source: 'fourkvm', title: '丙', category: '綜藝'),
    ]);
    final browser = CatalogBrowser(repository);
    const kkys = SourceGroup('kkys', '可可影視', [SourceSite.kkys]);
    const fourkvm = SourceGroup('fourkvm', '4K影視', [SourceSite.fourkvm]);

    await browser.loadCategories(kkys);
    await browser.loadCategories(fourkvm);

    expect(browser.categories(kkys).map((category) => category.name), [
      '全部',
      '電影',
      '連續劇',
      '動漫',
      '綜藝紀錄',
      '短劇',
    ]);
    expect(browser.categories(fourkvm).map((category) => category.name), [
      '全部',
      '電影',
      '電視劇',
      '動漫',
    ]);
  });

  test(
    'manifest remote filters reach the repository and key the session',
    () async {
    final repository = CategoryRepository();
    final browser = CatalogBrowser(repository);
    const kkys = SourceGroup('kkys', '可可影視', [SourceSite.kkys]);
    await browser.loadCategories(kkys);

    await browser.load(
      kkys,
      category: 'category:電影',
      filters: const {'sort': '3', 'area': '美国'},
      force: true,
    );
    expect(repository.sortRequests.last, contains('sort: 3'));
    expect(repository.sortRequests.last, contains('area: 美国'));
    },
  );

  test(
    'kkys/fourkvm legacy menu names still chip as 動漫 with no 影集/未分類',
    () async {
      final repository = CategoryRepository()..legacyAnimeMenuName = true;
      final browser = CatalogBrowser(repository);
      const kkys = SourceGroup('kkys', '可可影視', [SourceSite.kkys]);
      const fourkvm = SourceGroup('fourkvm', '4K影視', [SourceSite.fourkvm]);

      await browser.loadCategories(kkys);
      await browser.loadCategories(fourkvm);

      expect(
        browser.categories(kkys).map((category) => category.name).toList(),
        ['全部', '電影', '連續劇', '動漫', '綜藝紀錄', '短劇'],
      );
      expect(
        browser.categories(fourkvm).map((category) => category.name).toList(),
        ['全部', '電影', '電視劇', '動漫'],
      );
      // The renamed chip keeps the upstream category id for requests.
      expect(browser.sourceCategoryId(kkys, 'category:動漫', 'kkys'), '3');
      expect(browser.sourceCategoryId(fourkvm, 'category:動漫', 'fourkvm'), '3');
    },
  );

  test(
    'cached legacy rows chip as 動漫 and never 影集/未分類 before menu loads',
    () async {
      final repository = CategoryRepository()..failCategories = true;
      repository.cachedPages['kkys'] = CatalogPage(const [
        Drama(id: 'kkys:1', source: 'kkys', title: '甲', category: '動畫'),
        Drama(id: 'kkys:2', source: 'kkys', title: '乙', category: '影集'),
        Drama(id: 'kkys:3', source: 'kkys', title: '丙', category: ''),
        Drama(id: 'kkys:4', source: 'kkys', title: '丁', category: '電影'),
      ]);
      repository.cachedPages['fourkvm'] = CatalogPage(const [
        Drama(id: 'fourkvm:1', source: 'fourkvm', title: '甲', category: '动画'),
        Drama(id: 'fourkvm:2', source: 'fourkvm', title: '乙', category: '未分類'),
        Drama(id: 'fourkvm:3', source: 'fourkvm', title: '丙', category: '電視劇'),
      ]);
      repository.cachedPages['ikanbot'] = CatalogPage(const [
        Drama(id: 'ikanbot:1', source: 'ikanbot', title: '甲', category: '影集'),
        Drama(id: 'ikanbot:2', source: 'ikanbot', title: '乙', category: '動畫'),
        Drama(id: 'ikanbot:3', source: 'ikanbot', title: '丙', category: '電影'),
      ]);
      final browser = CatalogBrowser(repository);
      const kkys = SourceGroup('kkys', '可可影視', [SourceSite.kkys]);
      const fourkvm = SourceGroup('fourkvm', '4K影視', [SourceSite.fourkvm]);
      const ikanbot = SourceGroup('ikanbot', '愛看機器人', [SourceSite.ikanbot]);

      await browser.loadCategories(kkys, cacheOnly: true);
      await browser.loadCategories(fourkvm, cacheOnly: true);
      await browser.loadCategories(ikanbot, cacheOnly: true);

      final kkysNames = browser
          .categories(kkys)
          .map((category) => category.name)
          .toList();
      expect(kkysNames, contains('動漫'));
      expect(kkysNames, isNot(contains('動畫')));
      expect(kkysNames, isNot(contains('影集')));
      expect(kkysNames, isNot(contains('未分類')));
      final fourkvmNames = browser
          .categories(fourkvm)
          .map((category) => category.name)
          .toList();
      expect(fourkvmNames, contains('動漫'));
      expect(fourkvmNames, isNot(contains('動畫')));
      expect(fourkvmNames, isNot(contains('未分類')));
      final ikanbotNames = browser
          .categories(ikanbot)
          .map((category) => category.name)
          .toList();
      expect(ikanbotNames, contains('動漫'));
      expect(ikanbotNames, isNot(contains('影集')));
    },
  );

  test('ikanbot chips are the official menu only, no local 影集', () async {
    final repository = CategoryRepository();
    repository.cachedPages['ikanbot'] = CatalogPage(const [
      Drama(id: 'ikanbot:1', source: 'ikanbot', title: '甲', category: '影集'),
      Drama(id: 'ikanbot:2', source: 'ikanbot', title: '乙', category: '動漫'),
      Drama(id: 'ikanbot:3', source: 'ikanbot', title: '丙', category: '陸劇'),
    ]);
    final browser = CatalogBrowser(repository);
    const ikanbot = SourceGroup('ikanbot', '愛看機器人', [SourceSite.ikanbot]);

    await browser.loadCategories(ikanbot);

    expect(
      browser.categories(ikanbot).map((category) => category.name).toList(),
      [
        '全部',
        '熱門電影',
        '熱門影集',
        '中國劇',
        '日劇',
        '韓劇',
        '美劇',
        '英劇',
        '港劇',
        '日本動畫',
        '綜藝',
        '紀錄片',
      ],
    );
  });

  test('stored drama categories normalize 影集/動畫 per source', () {
    expect(normalizedDramaCategory('kkys', '影集'), '連續劇');
    expect(normalizedDramaCategory('ikanbot', '影集'), '電視劇');
    expect(normalizedDramaCategory('kkys', '動畫'), '動漫');
    expect(normalizedDramaCategory('fourkvm', '动画'), '動漫');
    expect(normalizedDramaCategory('fourkvm', '未分類'), '');
    expect(normalizedDramaCategory('hongguo', '動畫'), '動畫');
    // xo (Chen #2993): 最新上傳 plus the eight panel groups
    // are the statically known chips; 按主題 retired (its
    // categories chip from the harvest) and subcategories
    // from old caches normalize away, never resurrecting.
    expect(normalizedDramaCategory('xo', '按主題'), '');
    expect(normalizedDramaCategory('xo', '最新上傳'), '最新上傳');
    // Eight text-heading groups never chip (Chen 2026-12-23):
    // old cached rows normalize away, chips suppressed.
    expect(normalizedDramaCategory('xo', '衣著'), '');
    expect(normalizedDramaCategory('xo', '絲襪'), '');
    expect(normalizedDramaCategory('xo', '最受歡迎'), '');
    expect(suppressedCategoryChip('xo', '按主題'), isTrue);
    expect(suppressedCategoryChip('xo', '衣著'), isTrue);
    expect(suppressedCategoryChip('xo', '雜項'), isTrue);
    expect(suppressedCategoryChip('xo', '最新上傳'), isFalse);
    final drama = Drama.fromJson({
      'id': 'kkys:1',
      'source': 'kkys',
      'sourceId': '1',
      'title': '舊收藏',
      'category': '影集',
    });
    expect(drama.category, '連續劇');
  });
  test('2026-12-20 general batch keeps fixed menus, ddmf/haopian/SA/juchangtv/123kubo deleted', () {
    // 蛋蛋魔法 deleted outright (Chen 2026-12-20): retired identity
    // only, never a primary/catalog entry.
    expect(SourceSite.isLegacyRecordOnly('ddmf'), isTrue);
    expect(SourceSite.primaryValues.any((site) => site.id == 'ddmf'), isFalse);
    expect(SourceSite.byId('ddmf').name, '蛋蛋魔法');
    // 好片嚴選 deleted outright (Chen 2026-12-21): retired
    // identity only, never a primary/catalog/search entry.
    expect(SourceSite.isLegacyRecordOnly('haopian'), isTrue);
    expect(
      SourceSite.primaryValues.any((site) => site.id == 'haopian'),
      isFalse,
    );
    expect(SourceSite.byId('haopian').name, '好片嚴選');
    expect(SourceSite.byId('haopian').pagedSearch, isFalse);
    // SA影視 deleted outright 2026-12-21 (Chen): retired identity
    // only, never a primary/catalog/search entry; old cached
    // categories/chips never resurrect.
    expect(SourceSite.isLegacyRecordOnly('sa'), isTrue);
    expect(SourceSite.primaryValues.any((site) => site.id == 'sa'), isFalse);
    expect(SourceSite.byId('sa').name, 'SA影視');
    expect(SourceSite.byId('sa').pagedSearch, isFalse);
    expect(normalizedDramaCategory('sa', '電影'), '');
    // ppnix chips: only 全部/電影/電視劇； 熱門電影 deleted and
    // genre/area filters never chip (Chen screenshot).
    for (final chip in ['熱門電影', '首頁', '喜劇', '動作', '中國大陸', '2026']) {
      expect(suppressedCategoryChip('ppnix', chip), isTrue, reason: chip);
    }
    for (final chip in ['電影', '電視劇']) {
      expect(suppressedCategoryChip('ppnix', chip), isFalse, reason: chip);
    }
    // Retired SA影視 chips never resurrect from old caches.
    for (final chip in [
      '電影',
      '電視劇',
      '綜藝',
      '動漫',
      '紀錄片',
      '短劇',
      '音樂',
      '連續劇',
    ]) {
      expect(suppressedCategoryChip('sa', chip), isTrue, reason: chip);
    }
    // 劇場TV deleted outright 2026-12-21 (Chen: 速度慢）: retired
    // identity only, never a primary/catalog/search entry; old
    // cached categories/chips never resurrect.
    expect(SourceSite.isLegacyRecordOnly('juchangtv'), isTrue);
    expect(
      SourceSite.primaryValues.any((site) => site.id == 'juchangtv'),
      isFalse,
    );
    expect(SourceSite.byId('juchangtv').name, '劇場TV');
    expect(SourceSite.byId('juchangtv').pagedSearch, isFalse);
    expect(normalizedDramaCategory('juchangtv', '電影'), '');
    for (final chip in ['電影', '電視劇', '綜藝', '動漫', '紀錄片', '劇集', '短劇']) {
      expect(suppressedCategoryChip('juchangtv', chip), isTrue, reason: chip);
    }
    // gimyai (Chen 2026-12-21 screenshots): six nav categories in
    // site order; 首頁/排行 and 類型/地區/年份 filter values never
    // chip, and subtype rows normalize to their chip category.
    for (final chip in ['電視劇', '短劇', '電影', '動漫', '綜藝', '漫劇']) {
      expect(suppressedCategoryChip('gimyai', chip), isFalse, reason: chip);
      expect(normalizedDramaCategory('gimyai', chip), chip, reason: chip);
    }
    for (final chip in [
      '首頁',
      '排行',
      '陸劇',
      'AI短劇',
      '紀錄片',
      '劇情片',
      '動畫電影',
      '中國大陸',
      '2026',
      'gimyai劇迷',
    ]) {
      expect(suppressedCategoryChip('gimyai', chip), isTrue, reason: chip);
    }
    expect(normalizedDramaCategory('gimyai', '陸劇'), '電視劇');
    expect(normalizedDramaCategory('gimyai', 'AI短劇'), '漫劇');
    expect(normalizedDramaCategory('gimyai', '動畫電影'), '電影');
    expect(normalizedDramaCategory('gimyai', '動畫'), '動漫');
    expect(SourceSite.byId('gimyai').name, 'gimyai劇迷');
    expect(SourceSite.byId('gimyai').contentKind, SourceContentKind.normal);
    // maple 楓林網 (Chen 2026-12-21): nav categories in site
    // order; 倫理片/首頁/最近更新 and subtype/filter values never
    // chip, and subtype rows normalize to their chip category.
    for (final chip in ['電視劇', '電影', '綜藝', '動漫']) {
      expect(suppressedCategoryChip('maple', chip), isFalse, reason: chip);
      expect(normalizedDramaCategory('maple', chip), chip, reason: chip);
    }
    for (final chip in [
      '倫理片',
      '首頁',
      '最近更新',
      '陸劇',
      '泰劇',
      '劇情片',
      '動畫片',
      '日韓綜藝',
      '國產動漫',
      '大陸',
      '2026',
      '楓林網',
    ]) {
      expect(suppressedCategoryChip('maple', chip), isTrue, reason: chip);
    }
    expect(normalizedDramaCategory('maple', '陸劇'), '電視劇');
    expect(normalizedDramaCategory('maple', '劇情片'), '電影');
    expect(normalizedDramaCategory('maple', '日韓綜藝'), '綜藝');
    expect(normalizedDramaCategory('maple', '國產動漫'), '動漫');
    expect(normalizedDramaCategory('maple', '動畫'), '動漫');
    expect(normalizedDramaCategory('maple', '倫理片'), '');
    expect(SourceSite.byId('maple').name, '楓林網');
    expect(SourceSite.byId('maple').contentKind, SourceContentKind.normal);
    expect(SourceSite.byId('maple').pagedSearch, isTrue);
    // huaduys: only the five Chen categories chip (2026-12-20).
    for (final chip in ['中文字幕', '無字幕', '國產', '動漫', '歐美']) {
      expect(suppressedCategoryChip('huaduys', chip), isFalse, reason: chip);
    }
    for (final chip in ['全部', '排行榜', '動畫', '日韓', '有碼']) {
      expect(suppressedCategoryChip('huaduys', chip), isTrue, reason: chip);
    }
    expect(normalizedDramaCategory('huaduys', '动漫'), '動漫');
    expect(normalizedDramaCategory('huaduys', '国产'), '國產');
    expect(normalizedDramaCategory('huaduys', '排行榜'), '');
    // huaduys subcategories are 排序與篩選 options: old cached
    // rows normalize away and never chip (Chen 2026-12-21).
    for (final chip in ['中字無碼', '糖心Vlog', '國產傳媒', 'AI短劇']) {
      expect(suppressedCategoryChip('huaduys', chip), isTrue, reason: chip);
      expect(normalizedDramaCategory('huaduys', chip), '', reason: chip);
    }
    // javrate: only the six nav categories chip; nav/tag labels
    // from the junk-card build normalize away (Chen 2026-12-21).
    for (final chip in ['最新更新', '無碼A片', '日本A片', '國產AV', '中文字幕', '無碼破解']) {
      expect(suppressedCategoryChip('javrate', chip), isFalse, reason: chip);
      expect(normalizedDramaCategory('javrate', chip), chip, reason: chip);
    }
    for (final chip in ['AV女優', '分類找片', '最多人看', '最新A片', '中文字幕A片']) {
      expect(suppressedCategoryChip('javrate', chip), isTrue, reason: chip);
      expect(normalizedDramaCategory('javrate', chip), '', reason: chip);
    }
    // Retired hsck/hsck123 categories never resurrect.
    expect(normalizedDramaCategory('hsck', '麻豆'), '');
    expect(normalizedDramaCategory('hsck123', '國產新片'), '');
    // 動漫 display rule covers every source chip (Chen 2026-12-20).
    expect(categoryName('動漫', source: 'huaduys'), '動漫');
    expect(categoryName('动漫', source: 'hongguo'), '動漫');
    expect(categoryName('動畫', source: 'hongguo'), '動漫');
    expect(categoryName('日本動畫', source: 'ikanbot'), '日本動畫');
    // 123Kubo deleted outright 2026-12-22 (Chen): retired
    // identity only, never a primary/catalog/search entry; old
    // cached categories/chips never resurrect.
    expect(SourceSite.isLegacyRecordOnly('123kubo'), isTrue);
    expect(
      SourceSite.primaryValues.any((site) => site.id == '123kubo'),
      isFalse,
    );
    expect(SourceSite.byId('123kubo').name, '123Kubo');
    expect(SourceSite.byId('123kubo').pagedSearch, isFalse);
    expect(normalizedDramaCategory('123kubo', '電影'), '');
    for (final chip in ['短劇', '電影', 'AI劇集', '劇集', '綜藝', '動漫', '紀錄片', '其他']) {
      expect(suppressedCategoryChip('123kubo', chip), isTrue, reason: chip);
    }
    for (final id in ['ppnix', 'gimyai']) {
      expect(
        SourceSite.byId(id).contentKind,
        SourceContentKind.normal,
        reason: id,
      );
      expect(SourceSite.byId(id).adult, isFalse, reason: id);
      expect(SourceSite.byId(id).pagedSearch, isTrue, reason: id);
      expect(
        SourceSite.primaryValues.any((site) => site.id == id),
        isTrue,
        reason: id,
      );
    }
    expect(SourceSite.isLegacyRecordOnly('jisuzhuiju'), isTrue);
    expect(
      SourceSite.primaryValues.any((site) => site.id == 'jisuzhuiju'),
      isFalse,
    );
  });

  test('restricted sources: no source-name or 全部-duplicate chip', () {
    // Every restricted source enumerated: its own name （站名） and
    // the category 全部 already loads must never become a chip,
    // including from old cached rows.
    const restricted = {
      'hsck123': ['hsck123', '國產新片'],
      '123av': ['123AV', '最新', '趨勢', '今天', '本週', '本月', '最近添加', '新發布'],
      '7mmtv': ['7MMTV'],
      'rou': ['rou'],
      'xmorex': ['XMOREX', '日本AV', '全部', '無碼流出', 'SIRO', 'FC2', '一本道'],
      'sex8zy': ['sex8zy', '日韓無碼', '小說專區'],
      'hsck': ['hsck'],
      'getav': ['GetAV', '熱門', '中文字幕', '演員'],
      '5lxtv': ['5lxtv', '最新', '短劇'],
      'javrate': ['javrate'],
      'huaduys': ['huaduys'],
      'xo': ['xo'],
      'jable': ['Jable'],
      // Restricted audit 2026-12-22 group A: older advanced
      // sources + restricted short drama.
      'missav': ['MissAV', '全部', '今日熱門', '本週熱門', '本月熱門', '無碼流出', 'FC2', '東京熱', '麻豆傳媒', '韓國直播', 'SIRO', 'ARA'],
      'ppp': ['ppp', '全部', '角色扮演', '直播主', '第一人稱', '中國成人影片'],
      'madou': ['madou', 'HongKongDoll', '果凍傳媒', '杏吧'],
      'chaoliu': ['chaoliu', '全部'],
      'huangju': ['劇果', '最新'],
    };
    for (final entry in restricted.entries) {
      for (final chip in entry.value) {
        expect(
          suppressedCategoryChip(entry.key, chip),
          isTrue,
          reason: '${entry.key} chip $chip must be suppressed',
        );
      }
      // Old cached rows stored the source name as the category.
      expect(
        normalizedDramaCategory(entry.key, entry.value.first),
        '',
        reason: '${entry.key} stored category must normalize away',
      );
    }
    // MissAV chips are only 最近更新/新作上市/中文字幕, in
    // that order (Chen 2026-12-26); retired hot/leak chips map onto 最近更新.
    for (final chip in ['最近更新', '新作上市', '中文字幕']) {
      expect(suppressedCategoryChip('missav', chip), isFalse, reason: chip);
    }
    for (final legacy in ['今日熱門', '本週熱門', '本月熱門', '無碼流出']) {
      expect(missAVLegacyChipSelections[legacy], '最近更新', reason: legacy);
    }
    // Chen #2993 ppp chips in his order; 主題與衣著 panel
    // subcategories never chip.
    for (final chip in [
      '最新上架', '熱門排行', '中國AV', '日本片商', '素人自拍',
      '中國', '台灣', '日本', '東南亞', '韓國', '香港',
    ]) {
      expect(suppressedCategoryChip('ppp', chip), isFalse, reason: chip);
    }
    expect(categoryName('中國成人影片', source: 'ppp'), '中國AV');
    expect(renamedCategorySelections['ppp']?['中國成人影片'], '中國AV');
    // Chen #2993 madou chips: 全部/麻豆傳媒/麻豆番外篇/麻豆花絮.
    for (final chip in ['全部', '麻豆傳媒', '麻豆番外篇', '麻豆花絮']) {
      expect(suppressedCategoryChip('madou', chip), isFalse, reason: chip);
    }
    // chaoliu H動畫 family displays H動漫 (Chen #2993), and a
    // stored H 動畫 selection maps onto the renamed chip.
    expect(categoryName('H 動畫', source: 'chaoliu'), 'H 動漫');
    expect(categoryName('H 有碼動畫', source: 'chaoliu'), 'H 有碼動漫');
    expect(categoryName('H 無碼動畫', source: 'chaoliu'), 'H 無碼動漫');
    expect(categoryName('H 3D 動畫', source: 'chaoliu'), 'H 3D 動漫');
    expect(renamedCategorySelections['chaoliu']?['H 動畫'], 'H 動漫');
    for (final chip in ['H 動漫', 'H 有碼動漫', 'H 無碼動漫', 'H 3D 動漫']) {
      expect(suppressedCategoryChip('chaoliu', chip), isFalse, reason: chip);
    }
    // Remote panel selections must reach the host for the older
    // restricted sources too, or picking a subcategory silently
    // reloads the chip catalog.
    for (final source in ['missav', 'ppp', 'madou', 'dsd', 'yeguo', 'huangju']) {
      expect(remoteFilterCatalogSources.contains(source), isTrue, reason: source);
    }
    for (final chip in ['中文字幕', '有碼 AV', '無碼 AV', '國產自拍']) {
      expect(suppressedCategoryChip('chaoliu', chip), isFalse, reason: chip);
    }
    // Legit chips on other sources are untouched.
    expect(suppressedCategoryChip('jable', '最新'), isFalse);
    expect(suppressedCategoryChip('hongguo', '123AV'), isFalse);
    expect(normalizedDramaCategory('123av', '有碼'), '有碼');
    // Chen 2026-12-20/21: chips are 熱門/最近加入/業餘/有碼/無碼/
    // 無碼洩露 (no 趨勢/今天/本週/本月/最近添加/新發布/站名); old
    // cached rows normalize: 趨勢/新發布消失、最近添加→最近加入、
    // 子分類併入大分類.
    for (final chip in ['熱門', '最近加入', '業餘', '有碼', '無碼', '無碼洩露']) {
      expect(suppressedCategoryChip('123av', chip), isFalse, reason: chip);
    }
    expect(categoryName('最近添加', source: '123av'), '最近加入');
    expect(normalizedDramaCategory('123av', '趨勢'), '');
    expect(normalizedDramaCategory('123av', '新發布'), '');
    expect(normalizedDramaCategory('123av', '今天'), '');
    expect(normalizedDramaCategory('123av', '最近添加'), '最近加入');
    // sex8zy 一區 is a real chip （全部 aggregates all
    // zones, Chen 2026-12-20); XMOREX top level is only
    // 最近更新/無碼/素人 (Chen 2026-12-21, 無碼流出 deleted into
    // 排序與篩選); 7MMTV 中字AV/無碼破解 are real chips （全部
    // aggregates its six categories).
    for (final chip in ['視頻一區', '視頻二區', '視頻三區', '視頻四區', '視頻五區']) {
      expect(suppressedCategoryChip('sex8zy', chip), isFalse, reason: chip);
    }
    for (final chip in ['最近更新', '無碼', '素人']) {
      expect(suppressedCategoryChip('xmorex', chip), isFalse, reason: chip);
    }
    for (final chip in ['無碼破解', '中字AV', '有碼AV', '素人AV', '無碼AV', '國產影片']) {
      expect(suppressedCategoryChip('7mmtv', chip), isFalse, reason: chip);
    }
    expect(normalizedDramaCategory('xmorex', '日本AV'), '最近更新');
    expect(normalizedDramaCategory('xmorex', '全部'), '最近更新');
    expect(normalizedDramaCategory('xmorex', '無碼流出'), '無碼');
    expect(normalizedDramaCategory('xmorex', 'SIRO'), '素人');
    expect(normalizedDramaCategory('xmorex', 'FC2'), '無碼');
    expect(normalizedDramaCategory('sex8zy', '日韓無碼'), '視頻一區');
    expect(normalizedDramaCategory('sex8zy', '偷情少婦'), '視頻五區');
    expect(normalizedDramaCategory('sex8zy', '小說專區'), '');
    // GetAV only 有碼/無碼/AI去碼/字幕/4K; 5lxtv 最新 deleted,
    // 短劇 rows map to 成人短劇 (Chen 2026-12-21).
    for (final chip in ['有碼', '無碼', 'AI去碼', '字幕', '4K']) {
      expect(suppressedCategoryChip('getav', chip), isFalse, reason: chip);
    }
    expect(normalizedDramaCategory('getav', 'AI去碼'), 'AI去碼');
    expect(normalizedDramaCategory('getav', '熱門'), '');
    expect(normalizedDramaCategory('5lxtv', '最新'), '');
    expect(normalizedDramaCategory('5lxtv', '短劇'), '成人短劇');
    expect(normalizedDramaCategory('123av', 'SIRO'), '業餘');
    expect(normalizedDramaCategory('123av', '200GANA'), '業餘');
    expect(normalizedDramaCategory('123av', 'FC2'), '無碼');
    expect(normalizedDramaCategory('123av', 'Tokyo Hot'), '無碼');
  });

  test('123AV logo placeholder never replaces a real poster', () {
    const logo = 'https://123av.com/assets/123av/logo-square.png';
    const poster = 'https://icdn.example/real.jpg';
    expect(isPlaceholderCoverUrl(logo), isTrue);
    expect(isPlaceholderCoverUrl(poster), isFalse);
    expect(isPlaceholderCoverUrl('https://icdn.example/catalogo.jpg'), isFalse);
    final cached = Drama.fromJson({
      'id': '123av:abc-123',
      'source': '123av',
      'sourceId': 'abc-123',
      'title': 'ABC-123',
      'cover': logo,
      'coverCandidates': [logo, poster],
      'category': '123AV',
    });
    expect(cached.cover, '');
    expect(cached.coverCandidates, [poster]);
    expect(cached.category, '');
    // Switching category: a stale logo copy merging over the real
    // poster keeps the poster; the reverse keeps it too.
    final real = Drama(
      id: '123av:abc-123',
      source: '123av',
      sourceId: 'abc-123',
      title: 'ABC-123',
      cover: poster,
    );
    final stale = Drama(
      id: '123av:abc-123',
      source: '123av',
      sourceId: 'abc-123',
      title: 'ABC-123',
      cover: logo,
    );
    expect(real.merge(stale).cover, poster);
    expect(stale.merge(real).cover, poster);
    expect(real.merge(stale).coverCandidates, isNot(contains(logo)));
  });

  test('restricted short drama audit: chip suppression and search', () {
    // Single-全部 menus （劇果/野果）: row categories never
    // become local chips, stored local selections downgrade.
    // Retired 黃豆 rows likewise never resurrect a chip.
    expect(suppressedCategoryChip('huangdou', '短劇'), isTrue);
    for (final source in ['huangju', 'yeguo']) {
      expect(suppressedCategoryChip(source, '短剧'), isTrue, reason: source);
      expect(suppressedCategoryChip(source, '短劇'), isTrue, reason: source);
      expect(suppressedCategoryChip(source, '都市'), isTrue, reason: source);
    }
    // 黃果 AI search pages through the site API.
    expect(SourceSite.byId('huangguoai').pagedSearch, isTrue);
    expect(SourceSite.byId('huangguoai').onlineSearch, isTrue);
    // durationSec survives JSON and merges （劇果）.
    final drama = Drama.fromJson({
      'id': 'huangju:yanyu-1259',
      'source': 'huangju',
      'sourceId': 'yanyu-1259',
      'title': '合成劇果',
      'durationSec': 3720,
    });
    expect(drama.durationSec, 3720);
    expect(drama.toJson()['durationSec'], 3720);
    final fresh = Drama(
      id: 'huangju:yanyu-1259',
      source: 'huangju',
      sourceId: 'yanyu-1259',
      title: '合成劇果',
    );
    expect(drama.merge(fresh).durationSec, 3720);
  });
}
