import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/core_bridge.dart';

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
    expect(supportsNativeSeriesSeasons('heitao'), isFalse);
    expect(supportsNativeSeriesSeasons('huangdou'), isFalse);
    expect(supportsNativeSeriesSeasons(''), isFalse);
  });
}
