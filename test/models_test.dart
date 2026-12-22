import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/models.dart';

void main() {
  // Synthetic native wire data only; never resolve or open provider media.
  test('PlaybackPlan preserves generated fixture wire fields', () {
    const key = '00112233445566778899aabbccddeeff';
    final plan = PlaybackPlan.fromJson({
      'url': 'http://127.0.0.1:51037/fixture/media.mp4',
      'headers': {'User-Agent': 'DTV-generated-fixture'},
      'decryptionKey': key,
      'local': false,
      'quality': 120,
      'qualities': [120],
      'session': 'fixture-one',
      'routeIndex': 0,
      'routeCount': 1,
    });
    expect(plan.url, 'http://127.0.0.1:51037/fixture/media.mp4');
    expect(plan.headers, {'User-Agent': 'DTV-generated-fixture'});
    expect(plan.decryptionKey, key);
    expect(plan.quality, 120);
    expect(plan.session, 'fixture-one');
    expect(plan.hasAlternative, isFalse);
  });

  test('new clear PlaybackPlan does not inherit previous fixture fields', () {
    final encrypted = PlaybackPlan.fromJson({
      'url': 'http://127.0.0.1:51037/fixture-one/media.mp4',
      'headers': {'User-Agent': 'DTV-generated-fixture'},
      'decryptionKey': '00112233445566778899aabbccddeeff',
      'session': 'fixture-one',
    });
    final clear = PlaybackPlan.fromJson({
      'url': 'http://127.0.0.1:51037/fixture-two/media.mp4',
      'session': 'fixture-two',
    });
    expect(encrypted.decryptionKey, isNotEmpty);
    expect(clear.decryptionKey, isEmpty);
    expect(clear.headers, isEmpty);
    expect(clear.session, isNot(encrypted.session));
  });

  test('native demuxer options replace the previous fixture key', () {
    const encrypted = PlaybackPlan(
      url: 'file:///generated-fixture.mp4',
      local: true,
      decryptionKey: '00112233445566778899aabbccddeeff',
    );
    const clear = PlaybackPlan(
      url: 'file:///generated-clear.mp4',
      local: true,
    );
    final previous = playbackDemuxerOptions(encrypted);
    final next = playbackDemuxerOptions(clear);
    expect(previous, contains('decryption_key=${encrypted.decryptionKey}'));
    expect(next, isNot(contains('decryption_key')));
    expect(next, contains('protocol_whitelist=[file,crypto,data]'));
    expect(next, contains('seg_max_retry=3'));
  });

  test('native demuxer options reject malformed key option injection', () {
    for (final key in ['a', 'ab,other=value', 'abcd\n', 'zz']) {
      expect(
        () => playbackDemuxerOptions(PlaybackPlan(
          url: 'file:///generated-fixture.mp4',
          decryptionKey: key,
        )),
        throwsFormatException,
      );
    }
  });

  test('playback headers discard empty, malformed and duplicate values', () {
    final plan = PlaybackPlan.fromJson({
      'url': 'http://127.0.0.1:51037/fixture/media.mp4',
      'headers': {
        'User-Agent': 'DTV-generated-fixture',
        'user-agent': 'duplicate',
        'Accept': 'video/mp4',
        'Referer': '',
        'X-Null': null,
        'X-Number': 42,
        'X-Blank': '   ',
        'Invalid Name': 'value',
        'X-Control': 'bad\r\nheader',
      },
    });
    expect(plan.headers, {
      'User-Agent': 'DTV-generated-fixture',
      'Accept': 'video/mp4',
    });
    const direct = PlaybackPlan(
      url: 'http://127.0.0.1:51037/fixture/media.mp4',
      headers: {'Referer': '', 'Accept': 'video/mp4'},
    );
    expect(playbackMediaHeaders(direct.headers), {'Accept': 'video/mp4'});
    expect(playbackMediaHeaders('not a map'), isEmpty);
  });

  test('legacy drama with source ID has a stable poster identity', () {
    const drama = Drama(
      id: '',
      source: 'duoduo',
      sourceId: '137937',
      title: '撒旦：黑暗',
    );

    expect(drama.stableId, 'duoduo:137937');
  });

  test('Drama merge matches a legacy row to its canonical provider ID', () {
    const legacy = Drama(
      id: '',
      source: 'duoduo',
      sourceId: '137937',
      title: '撒旦：黑暗',
    );
    const canonical = Drama(
      id: 'duoduo:137937',
      source: 'duoduo',
      sourceId: '137937',
      title: '撒旦：黑暗',
      cover: 'https://img.example.test/poster.jpg',
    );

    final merged = legacy.merge(canonical);
    expect(merged.id, 'duoduo:137937');
    expect(merged.cover, 'https://img.example.test/poster.jpg');
    expect(merged.stableId, 'duoduo:137937');
  });

  test('Drama merge retains the replaced primary poster as a fallback', () {
    const cached = Drama(
      id: 'duoduo:poster-merge',
      source: 'duoduo',
      sourceId: 'poster-merge',
      title: '海報候選保留',
      cover: 'https://img.example.test/catalog-main.jpg',
      coverCandidates: ['https://img.example.test/catalog-alt.jpg'],
    );
    const refreshed = Drama(
      id: 'duoduo:poster-merge',
      source: 'duoduo',
      sourceId: 'poster-merge',
      title: '海報候選保留',
      cover: 'https://img.example.test/detail-main.jpg',
      coverCandidates: ['https://img.example.test/detail-alt.jpg'],
    );

    final merged = cached.merge(refreshed);
    expect(merged.cover, 'https://img.example.test/detail-main.jpg');
    expect(merged.coverCandidates, [
      'https://img.example.test/detail-alt.jpg',
      'https://img.example.test/catalog-main.jpg',
      'https://img.example.test/catalog-alt.jpg',
    ]);
    final roundTrip = Drama.fromJson(merged.toJson());
    expect(roundTrip.coverCandidates, merged.coverCandidates);
  });

  test('Drama keeps provider poster badges through JSON and merge', () {
    final cached = Drama.fromJson({
      'id': 'heitao:123',
      'source': 'heitao',
      'sourceId': '123',
      'title': '測試短劇',
      'badge': '完整版',
    });
    const refreshed = Drama(
      id: 'heitao:123',
      source: 'heitao',
      sourceId: '123',
      title: '測試短劇',
    );

    expect(cached.badge, '完整版');
    expect(cached.toJson()['badge'], '完整版');
    expect(cached.merge(refreshed).badge, '完整版');
  });

  test('Drama preserves Douban ID for later poster recovery', () {
    final drama = Drama.fromJson({
      'id': 'duoduo:54635',
      'source': 'duoduo',
      'sourceId': '54635',
      'title': '玩物',
      'category': '電影',
      'doubanId': '20502443',
    });

    expect(drama.doubanId, '20502443');
    expect(drama.toJson()['doubanId'], '20502443');
  });

  test('Drama merge keeps cached Douban ID when detail omits it', () {
    const cached = Drama(
      id: 'duoduo:54635',
      source: 'duoduo',
      sourceId: '54635',
      title: '玩物',
      category: '電影',
      doubanId: '20502443',
    );
    const refreshed = Drama(
      id: 'duoduo:54635',
      source: 'duoduo',
      sourceId: '54635',
      title: '玩物',
    );

    expect(cached.merge(refreshed).doubanId, '20502443');
  });

  test('Drama merge prefers the refreshed Douban ID', () {
    const cached = Drama(
      id: 'duoduo:54635',
      source: 'duoduo',
      title: '玩物',
      doubanId: '20502443',
    );
    const refreshed = Drama(
      id: 'duoduo:54635',
      source: 'duoduo',
      title: '玩物',
      doubanId: '99999999',
    );

    expect(cached.merge(refreshed).doubanId, '99999999');
  });

  test('Drama removes obsolete generic Duoduo category from cached data', () {
    final old = Drama.fromJson({
      'id': 'duoduo:161235',
      'source': 'duoduo',
      'title': '空槍',
      'category': '影視',
    });
    expect(old.category, isEmpty);

    const cached = Drama(
      id: 'duoduo:161235',
      source: 'duoduo',
      title: '空槍',
      category: '影視',
    );
    const refreshed = Drama(
      id: 'duoduo:161235',
      source: 'duoduo',
      title: '空槍',
    );
    expect(cached.merge(refreshed).category, isEmpty);
  });

  test('zero playback counts from current and legacy caches are hidden', () {
    for (final value in ['0', '0.0', '0.00萬', '0次', '0次播放', ' 0 播放量 ']) {
      final drama = Drama.fromJson({
        'id': 'huangdou:zero',
        'source': 'huangdou',
        'title': '零播放量',
        'views': value,
      });
      expect(drama.displayViews, isEmpty, reason: 'value=$value');
    }

    final numericLegacyCache = Drama.fromJson({
      'id': 'huangdou:legacy-zero',
      'source': 'huangdou',
      'title': '舊快取零播放量',
      'views': 0,
    });
    expect(numericLegacyCache.displayViews, isEmpty);
    expect(Drama.fromJson(numericLegacyCache.toJson()).displayViews, isEmpty);
  });

  test('XMOREX merge never resurrects the previous poster', () {
    const previous = Drama(
      id: 'xmorex:00000000000000000001',
      source: 'xmorex',
      sourceId: '00000000000000000001',
      title: '甲',
      cover: 'https://img.xmorex.com/w_330/media/videos/tmb1/999/default.jpg',
      coverCandidates: [
        'https://img.xmorex.com/w_330/media/videos/tmb1/998/default.jpg',
      ],
    );
    const emptied = Drama(
      id: 'xmorex:00000000000000000001',
      source: 'xmorex',
      sourceId: '00000000000000000001',
      title: '甲',
    );
    final mergedEmpty = previous.merge(emptied);
    expect(mergedEmpty.cover, isEmpty);
    expect(mergedEmpty.coverCandidates, isEmpty);
    const fresh = Drama(
      id: 'xmorex:00000000000000000001',
      source: 'xmorex',
      sourceId: '00000000000000000001',
      title: '甲',
      cover: 'https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg',
    );
    final mergedFresh = previous.merge(fresh);
    expect(mergedFresh.cover, contains('/100/'));
    expect(mergedFresh.coverCandidates, isEmpty);
  });

  test('positive and non-numeric provider playback labels remain visible', () {
    for (final value in ['1', '15,200', '1.2萬', '少量播放']) {
      final drama = Drama(
        id: 'huangdou:positive',
        source: 'huangdou',
        title: '有播放量',
        views: value,
      );
      expect(drama.displayViews, value);
    }
  });

  test('a refreshed zero count hides the old cached display value', () {
    const cached = Drama(
      id: 'huangdou:refresh',
      source: 'huangdou',
      title: '播放量更新',
      views: '1.2萬',
    );
    const refreshed = Drama(
      id: 'huangdou:refresh',
      source: 'huangdou',
      title: '播放量更新',
      views: '0',
    );
    expect(cached.merge(refreshed).displayViews, isEmpty);
  });

}
