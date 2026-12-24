import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/core_bridge.dart';
import 'package:hgtv/models.dart';

void main() {
  test('native series lookup supports general sources with seasons', () {
    expect(supportsNativeSeriesSeasons('hongguo'), isTrue);
    expect(supportsNativeSeriesSeasons('duoduo'), isTrue);
    expect(supportsNativeSeriesSeasons('hanxiaoquan'), isTrue);
    expect(supportsNativeSeriesSeasons('ikanbot'), isTrue);
    expect(supportsNativeSeriesSeasons('fourkvm'), isTrue);
    expect(supportsNativeSeriesSeasons('kkys'), isTrue);
    expect(supportsNativeSeriesSeasons('xykk'), isTrue);
    expect(supportsNativeSeriesSeasons('nunuyy'), isTrue);
    expect(supportsNativeSeriesSeasons('ppnix'), isTrue);
    expect(supportsNativeSeriesSeasons('gimyai'), isTrue);
    expect(supportsNativeSeriesSeasons('maple'), isTrue);
    // Retired 2026-12-20: no season dispatch for deleted sources.
    expect(supportsNativeSeriesSeasons('ddys'), isFalse);
    expect(supportsNativeSeriesSeasons('4kcz'), isFalse);
    expect(supportsNativeSeriesSeasons('heitao'), isFalse);
    expect(supportsNativeSeriesSeasons('huangdou'), isFalse);
    expect(supportsNativeSeriesSeasons(''), isFalse);
  });

  test('season lookup session is core-safe for slash drama ids', () async {
    // Detail ids can be paths (movie_bt/.../x.html); embedding one
    // raw in the read session made the core reject every season lookup
    // with 請求標記無效 (Chen, 2026-12-20).
    Map<String, dynamic>? captured;
    final repo = NativeRepository(
      testCallOverride: (input) async {
        captured = input;
        return {'items': <dynamic>[]};
      },
    );
    final seasons = await repo.seasons(
      const Drama(
        id: 'ppnix:movie_bt/movie_bt_series/sample.html',
        source: 'ppnix',
        title: '範例電影',
        episodes: 1,
      ),
    );
    expect(seasons, isEmpty);
    final session = captured?['session'] as String? ?? '';
    expect(session, matches(RegExp(r'^[A-Za-z0-9\-_:.]{1,128}$')));
    expect(captured?['sequence'], greaterThan(0));
  });
}
