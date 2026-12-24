import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/catalog_browser.dart';
import 'package:hgtv/catalog_updates.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/models.dart';

import 'fixtures.dart';

// Chen 2026-12-22 cache audit: restricted / browser-imported
// sources must not read old-cache posters under new titles.
// Jable is device-verified normal — audit only, its behavior
// is pinned unchanged below.
void main() {
  Drama row(String source, String cover) => Drama(
    id: '$source:a',
    source: source,
    sourceId: 'a',
    title: '作品A',
    cover: cover,
    coverCandidates: cover.isEmpty
        ? const []
        : const ['https://imgs.example/candidate.jpg'],
  );

  test('adult fresh cover is authoritative in merge', () {
    for (final source in adultPosterBoundSources) {
      final merged = row(
        source,
        'https://imgs.example/old.jpg',
      ).merge(row(source, ''));
      if (source == 'sex8zy' || source == 'madou') {
        // sex8zy catalog poster binds by work id in the thumb
        // anchor; a posterless detail answer keeps it (Chen
        // 2026-12-23 detail poster vanished). Candidates still
        // never resurrect.
        expect(merged.cover, 'https://imgs.example/old.jpg', reason: source);
      } else {
        expect(merged.cover, isEmpty, reason: '$source stale poster refill');
      }
      expect(merged.coverCandidates, isEmpty, reason: source);
    }
  });

  test('gimyai fresh cover is authoritative like adult sources', () {
    // Chen: 《快樂老家第二季》 poster opened another work — the
    // previous row's poster must never refill under a fresh row.
    expect(posterBoundSources, contains('gimyai'));
    final merged = row(
      'gimyai',
      'https://imgs.example/old.jpg',
    ).merge(row('gimyai', ''));
    expect(merged.cover, isEmpty);
    expect(merged.coverCandidates, isEmpty);
  });

  test('jable and general sources keep poster refill', () {
    for (final source in ['jable', 'ppnix', 'maple', 'hongguo']) {
      final merged = row(
        source,
        'https://imgs.example/old.jpg',
      ).merge(row(source, ''));
      expect(merged.cover, 'https://imgs.example/old.jpg', reason: source);
    }
  });

  test('cover URL keying covers audited sources, never jable', () {
    for (final source in [
      'missav',
      'supjav',
      'getav',
      '5lxtv',
      'javrate',
      'huaduys',
      'xo',
      'huangju',
      'ppnix',
      'gimyai',
      'maple',
    ]) {
      expect(coverUrlKeyedSources, contains(source), reason: source);
    }
    expect(coverUrlKeyedSources, isNot(contains('jable')));
    expect(adultPosterBoundSources, isNot(contains('jable')));
  });

  test('identity-less rows never merge into one card', () {
    const previous = Drama(
      id: '',
      source: 'missav',
      title: '舊作品',
      cover: 'https://imgs.example/old.jpg',
    );
    const fresh = Drama(id: '', source: 'missav', title: '新作品');
    final merged = previous.merge(fresh);
    expect(merged.title, '新作品');
    expect(merged.cover, isEmpty);

    final updates = CatalogUpdates();
    updates.publish(previous);
    expect(updates.current(fresh).cover, isEmpty);
    expect(updates.current(fresh).title, '新作品');
  });

  test('shared primary artwork is rejected for every card', () {
    final bound = verificationBindSharedCovers(const [
      VerificationCard(
        '作品A',
        'https://site.example/videos/a',
        'https://imgs.example/ad.jpg?token=1',
        coverCandidates: ['https://imgs.example/a.jpg'],
      ),
      VerificationCard(
        '作品B',
        'https://site.example/videos/b',
        'https://imgs.example/ad.jpg?token=2',
      ),
      VerificationCard(
        '作品C',
        'https://site.example/videos/c',
        'https://imgs.example/c.jpg',
      ),
    ]);
    expect(bound[0].cover, 'https://imgs.example/a.jpg');
    expect(bound[1].cover, isEmpty);
    expect(bound[2].cover, 'https://imgs.example/c.jpg');
    expect(verificationPosterBoundSources, isNot(contains('jable')));
  });

  test('missav chip catalog does not splice library rows', () async {
    final repository = _MissAvRepository();
    final browser = CatalogBrowser(repository);
    const missav = SourceSite(
      'missav',
      'MissAV',
      '分類 · 搜尋 · 播放',
      adult: true,
      contentKind: SourceContentKind.restricted,
    );
    const group = SourceGroup('missav', 'MissAV', [missav]);
    await browser.loadCategories(group);

    final first = await browser.load(group, category: 'category:最近更新');
    expect(first.items.map((item) => item.id), ['missav:a', 'missav:stale']);

    final refreshed = await browser.load(
      group,
      category: 'category:最近更新',
      force: true,
    );
    expect(refreshed.items.map((item) => item.id), ['missav:a']);
    expect(refreshed.items.single.cover, 'https://imgs.example/a2.jpg');
  });
}

class _MissAvRepository extends FixtureRepository {
  var round = 0;

  @override
  Future<List<CatalogCategory>> categories(
    String source, {
    bool force = false,
  }) async => const [CatalogCategory('new', '最近更新')];

  Drama _row(String id, String cover) => Drama(
    id: 'missav:$id',
    source: 'missav',
    sourceId: id,
    title: '作品$id',
    cover: cover,
    category: '最近更新',
  );

  @override
  Future<CatalogPage> catalog(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
  }) async {
    round++;
    if (round == 1) {
      return CatalogPage([
        _row('a', 'https://imgs.example/a.jpg'),
        _row('stale', 'https://imgs.example/stale.jpg'),
      ], fresh: true);
    }
    return CatalogPage([_row('a', 'https://imgs.example/a2.jpg')], fresh: true);
  }
}
