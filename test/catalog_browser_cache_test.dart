import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/catalog_browser.dart';
import 'package:hgtv/core_bridge.dart';
import 'package:hgtv/models.dart';

import 'fixtures.dart';

class _DelayedCacheRepository extends FixtureRepository {
  final pending = <Completer<CatalogPage>>[];

  @override
  Future<CatalogPage> cached(String source, {String category = ''}) {
    final request = Completer<CatalogPage>();
    pending.add(request);
    return request.future;
  }
}

class _GimyRepository extends FixtureRepository {
  var tvRound = 0;

  @override
  Future<List<CatalogCategory>> categories(
    String source, {
    bool force = false,
  }) async => const [
    CatalogCategory('tv', '電視劇'),
    CatalogCategory('short', '短劇'),
  ];

  Drama _row(String id, String cover, String category) => Drama(
    id: 'gimyai:$id',
    source: 'gimyai',
    sourceId: id,
    title: '新聊齋',
    cover: cover,
    category: category,
  );

  @override
  Future<CatalogPage> catalog(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
  }) async {
    if (category == 'short') {
      return CatalogPage([
        _row('302', 'https://imgs.example/short.jpg', '短劇'),
      ], fresh: true);
    }
    tvRound++;
    if (tvRound == 1) {
      return CatalogPage([
        _row('301', 'https://imgs.example/old.jpg', '電視劇'),
        _row('999', 'https://imgs.example/stale.jpg', '電視劇'),
      ], fresh: true);
    }
    return CatalogPage([
      _row('301', 'https://imgs.example/tv.jpg', '電視劇'),
    ], fresh: true);
  }
}

// Chen #2993: catalog update rounds — success, throw, empty
// warning, success — plus a native-cache last listing.
class _GimyUpdateRepository extends _GimyRepository {
  var round = 0;

  Drama lastRow(String id) => Drama(
    id: 'gimyai:$id',
    source: 'gimyai',
    sourceId: id,
    title: '上次作品$id',
    cover: 'https://imgs.example/$id.jpg',
    category: '電視劇',
  );

  @override
  Future<CatalogPage> cached(String source, {String category = ''}) async =>
      CatalogPage([lastRow('301'), lastRow('302')], page: 1, hasMore: true);

  @override
  Future<CatalogPage> catalog(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
  }) async {
    round++;
    switch (round) {
      case 1:
        return CatalogPage([lastRow('301'), lastRow('302')], fresh: true);
      case 2:
        throw AppFailure('目錄更新失敗');
      case 3:
        return CatalogPage(const [], warning: '目錄更新失敗');
      default:
        return CatalogPage([lastRow('401')], fresh: true);
    }
  }
}

// Chen 2026-12-27: 全部站源 permanently showed
// 部分分類暫未載入 + 目錄更新失敗 and retry changed nothing.
// The native core has no categories/catalog provider for the
// WebView-only verification sources, so the aggregate must not
// ask it (this fixture mimics the native errors) nor count
// them as failures.
class _AllSourcesRepository extends FixtureRepository {
  final categoryRequests = <String>[];

  @override
  Future<List<CatalogCategory>> categories(
    String source, {
    bool force = false,
  }) async {
    categoryRequests.add(source);
    if (webViewOnlyCatalogSources.contains(source)) {
      throw AppFailure('請選擇有效的片源');
    }
    return const [CatalogCategory('', '全部')];
  }

  @override
  Future<CatalogPage> catalog(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
  }) async {
    if (webViewOnlyCatalogSources.contains(source) ||
        (query.isNotEmpty &&
            aggregateSearchCachedOnlySources.contains(source))) {
      requests.add(source);
      throw AppFailure('片源尚未提供劇集，請稍後重新整理');
    }
    return super.catalog(
      source,
      page: page,
      query: query,
      category: category,
      force: force,
    );
  }
}

// Chen 2027-01-02: 全部站源 showed 目錄更新失敗，顯示上次內容,
// retry cleared it, then it returned on a later refresh. One
// source failing transiently (kkys here; 劇兔 native-asked in
// the aggregate was another) must not flag the whole aggregate
// while other rows are on screen; only a total failure reports.
class _PartialFailureRepository extends FixtureRepository {
  var kkysFails = true;

  @override
  Future<List<CatalogCategory>> categories(
    String source, {
    bool force = false,
  }) async {
    if (source == 'kkys' && kkysFails) throw AppFailure('連線逾時');
    return const [CatalogCategory('', '全部')];
  }

  @override
  Future<CatalogPage> catalog(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
  }) async {
    requests.add(source);
    if (source == 'kkys' && kkysFails) throw AppFailure('連線逾時');
    if (source == 'xykk') throw AppFailure('需要人機驗證');
    return CatalogPage([
      Drama(id: '$source:1', source: source, title: '作品'),
    ], fresh: true);
  }
}

class _ProgressiveRepository extends FixtureRepository {
  final slow = Completer<CatalogPage>();

  @override
  Future<CatalogPage> catalog(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
  }) {
    if (source == 'kkys') return slow.future;
    return Future.value(
      CatalogPage([
        Drama(id: '$source:1', source: source, title: '先到作品'),
      ], fresh: true),
    );
  }
}

void main() {
  test('aggregate paints each source as it lands', () async {
    final repository = _ProgressiveRepository();
    final browser = CatalogBrowser(repository);
    final group = SourceGroup('all', '全部站源', [
      SourceSite.hongguo,
      SourceSite.byId('kkys'),
    ]);
    final partials = <CatalogPage>[];
    final load = browser.load(group, onProgress: partials.add);
    await Future<void>.delayed(Duration.zero);
    await Future<void>.delayed(Duration.zero);
    expect(partials, isNotEmpty);
    expect(partials.last.items.map((item) => item.id), ['hongguo:1']);
    expect(partials.last.warning, isEmpty);
    repository.slow.complete(
      CatalogPage(const [
        Drama(id: 'kkys:1', source: 'kkys', title: '後到作品'),
      ], fresh: true),
    );
    final page = await load;
    expect(
      page.items.map((item) => item.id),
      containsAll(['hongguo:1', 'kkys:1']),
    );
  });

  test(
    'a stale cache read cannot evict a newer read after cache clear',
    () async {
      final repository = _DelayedCacheRepository();
      final browser = CatalogBrowser(repository);

      final previousRead = browser.cached('hongguo');
      expect(repository.pending, hasLength(1));

      browser.clearMemoryCache();

      final currentRead = browser.cached('hongguo');
      expect(repository.pending, hasLength(2));

      repository.pending[0].complete(CatalogPage([]));
      await previousRead;

      final reusedRead = browser.cached('hongguo');
      expect(
        repository.pending,
        hasLength(2),
        reason:
            'the completed old Future must not remove the replacement entry',
      );
      expect(identical(reusedRead, currentRead), isTrue);

      repository.pending[1].complete(CatalogPage([]));
      await currentRead;
    },
  );
  // Chen 2026-12-22 (#2979): gimyai posters mismatched titles and
  // the same title duplicated across chips. A chip catalog is
  // exactly its fetched listing: library rows remembered from an
  // earlier load/other chip must not splice back in.
  test('gimyai chip catalog does not splice library rows', () async {
    final repository = _GimyRepository();
    final browser = CatalogBrowser(repository);
    const group = SourceGroup('gimyai', 'gimyai劇迷', [SourceSite.gimyai]);
    await browser.loadCategories(group);

    final first = await browser.load(group, category: 'category:電視劇');
    expect(first.items.map((item) => item.id), ['gimyai:301', 'gimyai:999']);

    final refreshed = await browser.load(
      group,
      category: 'category:電視劇',
      force: true,
    );
    expect(refreshed.items.map((item) => item.id), ['gimyai:301']);
    expect(refreshed.items.single.cover, 'https://imgs.example/tv.jpg');

    final short = await browser.load(group, category: 'category:短劇');
    expect(short.items.map((item) => item.id), ['gimyai:302']);
    expect(short.items.single.cover, 'https://imgs.example/short.jpg');
    expect(short.items.single.category, '短劇');
  });

  // Chen #2993: a failed gimyai catalog update keeps the last
  // complete listing (retryable warning), never splices or
  // discards it; only a complete success replaces it. A forced
  // refresh in a fresh session restores the native-cache last
  // listing instead of an empty error screen.
  test('gimyai catalog update failure keeps last complete listing', () async {
    final repository = _GimyUpdateRepository();
    final browser = CatalogBrowser(repository);
    const group = SourceGroup('gimyai', 'gimyai劇迷', [SourceSite.gimyai]);
    await browser.loadCategories(group);

    final first = await browser.load(group, category: 'category:電視劇');
    expect(first.items.map((item) => item.id), ['gimyai:301', 'gimyai:302']);

    final failed = await browser.load(
      group,
      category: 'category:電視劇',
      force: true,
    );
    expect(failed.items.map((item) => item.id), ['gimyai:301', 'gimyai:302']);
    expect(failed.warning, contains('目錄更新失敗'));
    expect(failed.fresh, isFalse);
    expect(failed.hasMore, isTrue, reason: 'failure stays retryable');

    final empty = await browser.load(
      group,
      category: 'category:電視劇',
      force: true,
    );
    expect(empty.items.map((item) => item.id), ['gimyai:301', 'gimyai:302']);
    expect(empty.warning, contains('目錄更新失敗'));
    expect(empty.fresh, isFalse);

    final replaced = await browser.load(
      group,
      category: 'category:電視劇',
      force: true,
    );
    expect(replaced.items.map((item) => item.id), ['gimyai:401']);
    expect(replaced.warning, isEmpty);
    expect(replaced.fresh, isTrue);

    // Fresh session, first action is a forced refresh that
    // fails: the last complete listing comes back from cache.
    final freshRepository = _GimyUpdateRepository()..round = 1;
    final freshBrowser = CatalogBrowser(freshRepository);
    await freshBrowser.loadCategories(group);
    final restored = await freshBrowser.load(
      group,
      category: 'category:電視劇',
      force: true,
    );
    expect(restored.items.map((item) => item.id), ['gimyai:301', 'gimyai:302']);
    expect(restored.warning, contains('目錄更新失敗'));
    expect(restored.fresh, isFalse);
    expect(restored.hasMore, isTrue);
  });

  test('all-sources aggregate ignores webview-only sources', () async {
    final repository = _AllSourcesRepository();
    final browser = CatalogBrowser(repository);
    final group = SourceGroup('all', '全部站源', [
      SourceSite.hongguo,
      for (final id in webViewOnlyCatalogSources) SourceSite.byId(id),
    ]);

    expect(await browser.loadCategories(group, force: true), isNull);
    expect(
      repository.categoryRequests,
      isNot(contains(anyOf(webViewOnlyCatalogSources))),
    );

    final page = await browser.load(group, useCache: true);
    expect(page.items, isNotEmpty);
    expect(page.warning, isEmpty);

    // The retry Chen tapped: forced reload must also succeed
    // instead of re-asking the impossible native request.
    final retried = await browser.load(group, force: true);
    expect(retried.items, isNotEmpty);
    expect(retried.warning, isEmpty);
    expect(
      repository.requests,
      isNot(contains(anyOf(webViewOnlyCatalogSources))),
    );
    expect(await browser.loadCategories(group, force: true), isNull);
  });

  test(
    'aggregate partial failure shows rows without overall warning',
    () async {
      final repository = _PartialFailureRepository();
      final browser = CatalogBrowser(repository);
      final group = SourceGroup('all', '全部站源', [
        SourceSite.hongguo,
        SourceSite.byId('kkys'),
        SourceSite.byId('xykk'),
      ]);

      // One menu fails, others load: no 部分分類暫未載入.
      expect(await browser.loadCategories(group, force: true), isNull);

      final page = await browser.load(group, useCache: true);
      expect(page.items, isNotEmpty);
      expect(page.warning, isEmpty);
      // 劇兔 is never native-asked in the aggregate.
      expect(repository.requests, isNot(contains('xykk')));

      // Background refresh after the fresh window: the same
      // transient failure must not bring the banner back.
      final refreshed = await browser.load(group, useCache: true);
      expect(refreshed.items, isNotEmpty);
      expect(refreshed.warning, isEmpty);

      // Total failure still reports formally.
      repository.kkysFails = true;
      final failing = _PartialFailureRepository();
      final failingBrowser = CatalogBrowser(failing);
      final onlyFailing = SourceGroup('all', '全部站源', [
        SourceSite.byId('kkys'),
      ]);
      await expectLater(
        failingBrowser.load(onlyFailing, force: true),
        throwsA(isA<AppFailure>()),
      );
    },
  );

  // Chen 2026-12-28: actor tap -> 全部站源搜尋 showed
  // 目錄載入失敗. Aggregate search must not native-search
  // verification-walled sources (ppnix/gimyai included), nor
  // count them as failures.
  test('all-sources search ignores verification-walled sources', () async {
    final repository = _AllSourcesRepository();
    final browser = CatalogBrowser(repository);
    final group = SourceGroup('all', '全部站源', [
      SourceSite.hongguo,
      SourceSite.byId('ppnix'),
      SourceSite.byId('gimyai'),
      for (final id in webViewOnlyCatalogSources) SourceSite.byId(id),
    ]);
    final page = await browser.load(group, query: '某演員');
    expect(page.warning, isEmpty);
    expect(
      repository.requests,
      isNot(contains(anyOf(aggregateSearchCachedOnlySources))),
    );
  });
}
