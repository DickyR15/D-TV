import 'package:flutter_test/flutter_test.dart';

import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

// ppnix search (Chen 2026-12-23: 搜尋不到作品): the guessed
// /tw/search?q= shape never searched. The site route is
// /tw/search/{keyword}--.html ({keyword}-{page}-{sort} dash
// fields, page empty on page 1 then 0-based; public parser
// references agree on the /cn/ spelling). Search results
// also obey the sparse/zero acceptance rules gimyai uses:
// 1–2 works is a real outcome, not a sparse category.
void main() {
  final config = humanVerificationConfigs['ppnix']!;

  test('search url uses the site dash-field route', () {
    expect(
      config.searchUrl('範例'),
      'https://www.ppnix.com/tw/search/%E7%AF%84%E4%BE%8B--.html',
    );
    // A space in a path keyword is %20, never a literal '+';
    // a hyphen stays one dash field.
    expect(config.searchUrl('a b'), contains('/tw/search/a%20b--.html'));
    expect(config.searchUrl('a-b'), contains('/tw/search/a%2Db--.html'));
  });

  test('search listing identity, page and next page', () {
    final target = config.searchUrl('範例');
    expect(verificationIsPpnixSearchUrl(target), isTrue);
    expect(verificationIsSearchListingUrl(config, target), isTrue);
    expect(
      verificationIsPpnixSearchUrl('https://www.ppnix.com/tw/movie/---0-.html'),
      isFalse,
    );
    // Served page (re-encoded keyword) matches the target; a
    // different keyword or a stale category page does not.
    expect(
      verificationExtractionMatchesTarget(config, {'url': target}, target, 1),
      isTrue,
    );
    expect(
      verificationExtractionMatchesTarget(
        config,
        {'url': config.searchUrl('其他')},
        target,
        1,
      ),
      isFalse,
    );
    expect(
      verificationExtractionMatchesTarget(
        config,
        {'url': 'https://www.ppnix.com/tw/movie/---0-.html'},
        target,
        1,
      ),
      isFalse,
    );
    // Page 2 fills the 0-based page field; the same listing
    // at page 2 still requires page 2.
    final page2 = verificationNextPageUrl(config, target, 2);
    expect(page2, 'https://www.ppnix.com/tw/search/%E7%AF%84%E4%BE%8B-1-.html');
    expect(verificationListingPageNumber(page2), 2);
    expect(verificationSameListing(target, page2), isTrue);
    expect(
      verificationExtractionMatchesTarget(config, {'url': page2}, target, 1),
      isFalse,
    );
    expect(
      verificationExtractionMatchesTarget(config, {'url': page2}, page2, 2),
      isTrue,
    );
  });

  test('search results accept 1-2 works, zero settles empty', () {
    VerificationSearchDecision decide(int items, int matched, int stable) =>
        verificationSearchDecision(
          itemCount: items,
          matchedPolls: matched,
          stablePolls: stable,
        );
    expect(decide(24, 1, 1), VerificationSearchDecision.accept);
    expect(decide(1, 1, 1), VerificationSearchDecision.wait);
    expect(decide(1, 2, 2), VerificationSearchDecision.accept);
    expect(decide(2, 6, 1), VerificationSearchDecision.accept);
    expect(decide(0, 11, 11), VerificationSearchDecision.wait);
    expect(decide(0, 12, 12), VerificationSearchDecision.empty);
  });
}
