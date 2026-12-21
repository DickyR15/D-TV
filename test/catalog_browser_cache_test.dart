import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/catalog_browser.dart';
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

void main() {
  test('a stale cache read cannot evict a newer read after cache clear', () async {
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
      reason: 'the completed old Future must not remove the replacement entry',
    );
    expect(identical(reusedRead, currentRead), isTrue);

    repository.pending[1].complete(CatalogPage([]));
    await currentRead;
  });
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
}
