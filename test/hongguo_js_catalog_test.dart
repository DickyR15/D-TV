import 'dart:convert';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/hongguo_js_catalog.dart';
import 'package:hgtv/models.dart';

void main() {
  const id = '7711774188112972825';
  final row = <String, dynamic>{
    'vod_id': id, 'vod_name': '測試短劇', 'vod_pic': 'https://example.test/cover.jpg',
    'vod_episodes': 24, 'vod_rank': 2, 'vod_metric': '100',
  };
  test('catalog keeps exact string IDs, deduplicates and does not verify chapters', () {
    final result = HongguoJsCatalog.catalog(jsonEncode({
      'list': [row, row, {...row, 'vod_id': 7711774188112972825}],
      'pagecount': 2,
    }), 1);
    expect(result.items.single.id, 'hongguo:$id');
    expect(result.items.single.episodesVerified, isFalse);
    expect(result.hasMore, isTrue);
  });
  test('rankings and suggestions use the no-login JS response fields', () {
    final rank = HongguoJsCatalog.rankings(jsonEncode({'list': [row]}), 1);
    expect(rank.items.single.rank, 2);
    expect(rank.items.single.metric, '100');
    expect(HongguoJsCatalog.suggestions('{"items":["測試","測試",""]}'), ['測試']);
    expect(HongguoJsCatalog.boards('{"items":[{"id":"hongguo-app:all:hot","name":"熱門","source":"hongguo"}]}').single.source, 'hongguo');
  });
  test('upcoming seasons never become playable from a JS flag alone', () {
    final result = HongguoJsCatalog.seasons(jsonEncode({'list': [
      {...row, 'season': 1, 'vod_release_status': 'upcoming', 'playable': true}
    ]}));
    expect(result.single.upcoming, isTrue);
    expect(result.single.playable, isFalse);
  });
  test('detail metadata cannot replace native episode identity or access flags', () {
    final episode = Episode({'id': 'verified', 'vip': true}, 1);
    final detail = DramaDetail(const Drama(id: 'hongguo:$id', source: 'hongguo',
        title: '原始', episodesVerified: true, episodes: 1), [episode]);
    final result = HongguoJsCatalog.detailMetadata(jsonEncode({'list': [
      {...row, 'vod_play_url': '第1集$' 'https://example.test/unverified.mp4'}
    ]}), detail);
    expect(result.drama.title, '測試短劇');
    expect(result.drama.episodes, 1);
    expect(result.episodes.single, same(episode));
    expect(result.episodes.single.vip, isTrue);
  });
}
