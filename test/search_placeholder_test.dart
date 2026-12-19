import 'package:flutter_test/flutter_test.dart';

import 'package:hgtv/home_screen.dart';
import 'package:hgtv/models.dart';

void main() {
  test('placeholder names the current source, not a fixed 短劇', () {
    expect(searchPlaceholderForSources([SourceSite.fourkvm]), '搜尋4K影視');
    expect(searchPlaceholderForSources([SourceSite.kkys]), '搜尋可可影視');
    expect(searchPlaceholderForSources([SourceSite.hongguo]), '搜尋紅果');
    expect(
      searchPlaceholderForSources([SourceSite.hanxiaoquan]),
      '搜尋韓小圈',
    );
  });

  test('all-sources placeholder stays short enough for the TV field', () {
    final hint = searchPlaceholderForSources(SourceSite.primaryValues);
    expect(hint, startsWith('搜尋'));
    expect(hint, contains('全部站源'));
    expect(hint, isNot(contains('短劇')));
    // Naming every source overflowed the fixed-width TV search box.
    expect(hint.length, lessThanOrEqualTo(12));
  });

  test('source without online search keeps the local-filter hint', () {
    const localOnly = SourceSite('localonly', '本機源', '');
    expect(searchPlaceholderForSources([localOnly]), '篩選本機已更新劇庫');
    expect(
      searchPlaceholderForSources([SourceSite.hongguo, localOnly]),
      '搜尋紅果及本機劇庫',
    );
  });
}
