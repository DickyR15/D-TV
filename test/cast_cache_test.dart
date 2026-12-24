import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/cast_cache.dart';
import 'package:hgtv/detail_screen.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/tmdb_cast.dart';

import 'fixtures.dart';

const _drama = Drama(
  id: 'fourkvm:fanren',
  source: 'fourkvm',
  title: '凡人修仙傳',
  episodes: 204,
  tags: ['2020'],
);

const _result = CastResult([
  TmdbCastMember(
    name: '錢文青',
    character: '南宮婉',
    profileUrl: 'https://image.tmdb.org/t/p/w185/abc.jpg',
  ),
  TmdbCastMember(name: '楊天翔', character: '韓立'),
], 'tmdb');

Future<SharedPreferences> _prefs([Map<String, Object> values = const {}]) {
  SharedPreferences.setMockInitialValues(values);
  return SharedPreferences.getInstance();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('hit returns actors, avatars and source across instances', () async {
    final prefs = await _prefs();
    await CastPersistentCache(prefs).write(_drama, _result);

    // A fresh instance (new process) reads the same entry, and the
    // same title+year from another general source shares it.
    const otherSource = Drama(
      id: 'kkys:9',
      source: 'kkys',
      title: '凡人修仙傳',
      onlineDate: '2020-07-25',
    );
    final hit = await CastPersistentCache(prefs).read(otherSource);
    expect(hit, isNotNull);
    expect(hit!.source, 'tmdb');
    expect(hit.items.map((m) => m.name), ['錢文青', '楊天翔']);
    expect(hit.items.first.profileUrl, contains('image.tmdb.org'));
  });

  test('different year or title misses; empty results not cached', () async {
    final prefs = await _prefs();
    final cache = CastPersistentCache(prefs);
    await cache.write(_drama, _result);
    const remake = Drama(
      id: 'kkys:10',
      source: 'kkys',
      title: '凡人修仙傳',
      tags: ['2025'],
    );
    expect(await cache.read(remake), isNull);

    await cache.write(remake, CastResult.empty);
    expect(await cache.read(remake), isNull);
  });

  test('expired entry is dropped and re-queried', () async {
    final prefs = await _prefs();
    var now = DateTime(2026, 12, 18);
    final cache = CastPersistentCache(prefs, now: () => now);
    await cache.write(_drama, _result);
    now = now.add(const Duration(days: 29));
    expect(await cache.read(_drama), isNotNull);
    now = now.add(const Duration(days: 2));
    expect(await cache.read(_drama), isNull);
    // The expired entry was removed, not left to shadow a re-query.
    expect(prefs.getString(CastPersistentCache.storageKey), isNull);
  });

  test('corrupt payload fails closed and is discarded', () async {
    final prefs = await _prefs({CastPersistentCache.storageKey: '{not json'});
    final cache = CastPersistentCache(prefs);
    expect(await cache.read(_drama), isNull);
    expect(prefs.getString(CastPersistentCache.storageKey), isNull);

    // After corruption the cache rewrites cleanly on the next lookup.
    await cache.write(_drama, _result);
    expect((await cache.read(_drama))!.items, hasLength(2));
  });

  test('corrupt entry dropped, valid entries survive', () async {
    final prefs = await _prefs();
    final cache = CastPersistentCache(prefs);
    await cache.write(_drama, _result);
    final raw = prefs.getString(CastPersistentCache.storageKey)!;
    await prefs.setString(
      CastPersistentCache.storageKey,
      raw.replaceFirst('"entries":[', '"entries":[{"k":123},'),
    );
    expect((await cache.read(_drama))!.items, hasLength(2));
  });

  test('LRU eviction keeps recently used entries within the cap', () async {
    final prefs = await _prefs();
    final cache = CastPersistentCache(prefs, maxEntries: 2);
    Drama work(String title) =>
        Drama(id: 'kkys:$title', source: 'kkys', title: title, tags: ['2024']);
    await cache.write(work('甲片'), _result);
    await cache.write(work('乙片'), _result);
    // Touch 甲片 so 乙片 becomes least recently used.
    expect(await cache.read(work('甲片')), isNotNull);
    await cache.write(work('丙片'), _result);
    expect(await cache.read(work('乙片')), isNull);
    expect(await cache.read(work('甲片')), isNotNull);
    expect(await cache.read(work('丙片')), isNotNull);
  });

  test('non-allowlisted avatar URLs are never persisted', () async {
    final prefs = await _prefs();
    final cache = CastPersistentCache(prefs);
    await cache.write(
      _drama,
      const CastResult([
        TmdbCastMember(name: '錢文青', profileUrl: 'https://evil.example/x.jpg'),
      ], 'douban'),
    );
    final hit = await cache.read(_drama);
    expect(hit!.source, 'douban');
    expect(hit.items.single.profileUrl, '');
    expect(
      prefs.getString(CastPersistentCache.storageKey),
      isNot(contains('evil.example')),
    );
  });

  testWidgets('detail page paints cached cast without querying', (
    tester,
  ) async {
    final prefs = await _prefs();
    await CastPersistentCache(prefs).write(_drama, _result);
    final store = testStore(prefs);
    addTearDown(store.dispose);
    final repository = _CountingRepository();
    tester.view.physicalSize = const Size(1920, 1080);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(
      AppLayout(
        television: true,
        formFactor: FormFactor.television,
        child: MaterialApp(
          home: DetailScreen(
            drama: _drama,
            repository: repository,
            store: store,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(repository.castCalls, 0);
    expect(find.text('主演陣容'), findsOneWidget);
    expect(find.text('錢文青'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });
  test('retained entry with leading-colon name reads back clean', () async {
    // Entry written before cast-name cleaning (Chen 2026-12-21:
    // 楓林網 ": 郭麒麟") must not keep showing the colon, and the
    // duplicate cleans to one member.
    final prefs = await _prefs({
      CastPersistentCache.storageKey:
          '{"v":1,"entries":[{"k":"平凡之路|2023","at":'
          '${DateTime.now().millisecondsSinceEpoch},'
          '"source":"site","items":['
          '{"name":": 郭麒麟","character":"","profileUrl":""},'
          '{"name":"郭麒麟","character":"","profileUrl":""},'
          '{"name":"金晨","character":"","profileUrl":""}]}]}',
    });
    const drama = Drama(
      id: 'maple:fixture',
      source: 'maple',
      title: '平凡之路',
      onlineDate: '2023',
    );
    final hit = await CastPersistentCache(prefs).read(drama);
    expect(hit, isNotNull);
    expect(hit!.items.map((m) => m.name), ['郭麒麟', '金晨']);
  });
}

class _CountingRepository extends FixtureRepository {
  int castCalls = 0;

  @override
  Future<DramaDetail> detail(Drama drama) async => DramaDetail(drama, [
    for (var i = 1; i <= 3; i++)
      Episode({'id': '$i', 'title': '第$i集', 'currentEpisode': i}, i),
  ]);

  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';

  @override
  Future<CastResult> tmdbCast(Drama drama) async {
    castCalls++;
    return CastResult.empty;
  }
}
