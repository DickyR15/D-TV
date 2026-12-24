import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/catalog_browser.dart';
import 'package:hgtv/models.dart';

void main() {
  test('jinguo is a restricted short-drama source with paged search', () {
    final jinguo = SourceSite.restrictedValues.singleWhere(
      (site) => site.id == 'jinguo',
    );
    expect(jinguo.name, '禁果');
    expect(jinguo.contentKind, SourceContentKind.restrictedShortDrama);
    expect(jinguo.pagedSearch, isTrue);
    expect(SourceSite.isRestricted('jinguo'), isTrue);
    expect(SourceSite.isLegacyRecordOnly('jinguo'), isFalse);
    expect(
      SourceSite.primaryValues.any((site) => site.id == 'jinguo'),
      isFalse,
    );
  });

  test('jinguo remote filters and chip suppression are registered', () {
    expect(remoteFilterCatalogSources, contains('jinguo'));
    expect(coverUrlKeyedSources, contains('jinguo'));
    // 全部 duplicated 推薦; station-name/short-drama row categories
    // must never chip beside the site menu.
    for (final chip in const ['全部', '禁果', '禁果短劇']) {
      expect(suppressedCategoryChip('jinguo', chip), isTrue, reason: chip);
    }
    for (final chip in const ['推薦', '熱度', '原創', '精選', '單集', '短劇', '漫劇']) {
      expect(suppressedCategoryChip('jinguo', chip), isFalse, reason: chip);
    }
    expect(normalizedDramaCategory('jinguo', '禁果短剧'), '');
  });
}
