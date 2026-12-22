import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/catalog_browser.dart';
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
}
