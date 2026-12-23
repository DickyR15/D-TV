import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/catalog_browser.dart';
import 'package:hgtv/catalog_sort.dart';
import 'package:hgtv/models.dart';

void main() {
  test('shise is a restricted source with paged search', () {
    final shise = SourceSite.restrictedValues.singleWhere(
      (site) => site.id == 'shise',
    );
    expect(shise.name, 'shise');
    expect(shise.adult, isTrue);
    expect(shise.contentKind, SourceContentKind.restricted);
    expect(shise.pagedSearch, isTrue);
    expect(SourceSite.isRestricted('shise'), isTrue);
    expect(SourceSite.isLegacyRecordOnly('shise'), isFalse);
    expect(SourceSite.primaryValues.any((site) => site.id == 'shise'), isFalse);
  });

  test('shise poster binding and remote filters are registered', () {
    expect(adultPosterBoundSources, contains('shise'));
    expect(coverUrlKeyedSources, contains('shise'));
    expect(remoteFilterCatalogSources, contains('shise'));
    // Station-name chip never resurrects from cached rows.
    expect(suppressedCategoryChip('shise', 'shise'), isTrue);
    // Jable stays out of the strict poster rule.
    expect(adultPosterBoundSources, isNot(contains('jable')));
  });

  test('shise chips are only 日本AV/國產 besides 全部', () {
    // Chen iOS 2026-12-23, in order host-side.
    for (final chip in const ['日本AV', '國產']) {
      expect(suppressedCategoryChip('shise', chip), isFalse, reason: chip);
    }
    // AI視頻 and subcategory names from an old cached menu must
    // never chip again; subcategories live in 排序與篩選.
    for (final chip in const ['AI視頻', 'AI视频', '中文AV', '模特私拍', '業餘拍攝', '情色電影', '其他影片', '無碼', '有碼', '麻豆傳媒', '全部影片']) {
      expect(suppressedCategoryChip('shise', chip), isTrue, reason: chip);
    }
  });

  test('shise subcategory groups are mutually exclusive listings', () {
    const view = CatalogView(
      remoteFilters: {'shise:sub-0': 'cn-sub1', 'shise:sub': 'tag-xyz'},
    );
    final next = view.withPanelFilter('shise', 'sub-1', 'jp-sub1');
    expect(next.filtersFor('shise'), {'sub-1': 'jp-sub1'});
    // Clearing back to 全部 in one group leaves no stale pick.
    final cleared = next.withPanelFilter('shise', 'sub-1', '');
    expect(cleared.filtersFor('shise'), isEmpty);
  });
}

// ci retrigger
// ci retrigger 2
// ci retrigger 3
