import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/catalog_browser.dart';
import 'package:hgtv/filter_collapse.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/human_verification.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fixtures.dart';

// Audit C (sex8zy/GetAV/5lxtv/javrate/huaduys/xo): main chips
// match the site, subcategories/sort live in 排序與篩選, no
// station-name/duplicate/external options, 動漫 never 動畫,
// panel picks route to that exact listing, long lists collapse
// to the first 24 + 展開全部.
class _XoFixtureRepository extends FixtureRepository {
  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';
}

void main() {
  group('audit C 5lxtv sort panel', () {
    final config = humanVerificationConfigs['5lxtv']!;

    test('chips are exactly the 18 site categories', () {
      expect(config.categories.length, 18);
      // Chen 2026-12-23 order: 無碼中文/無碼破解 right after
      // 無碼a片 (before 有碼A片), 歐美AV last, rest unchanged.
      expect(config.categories.map((c) => c.name).take(4).toList(), [
        '無碼a片',
        '無碼中文',
        '無碼破解',
        '有碼A片',
      ]);
      expect(config.categories.last.name, '歐美AV');
      expect(config.categories.map((c) => c.name).toSet().length, 18);
    });

    test('harvested sort tabs route to the selected listing', () {
      final groups = verification5lxtvFilterGroups(config, [
        {'name': '最新上架', 'url': 'https://5lxtv.com/uncensored'},
        {'name': '最多觀看', 'url': 'https://5lxtv.com/uncensored?sort=views'},
        // Another category's tab, an external tab and a detail
        // link must never become options.
        {'name': '最多觀看', 'url': 'https://5lxtv.com/western?sort=views'},
        {'name': '最新上架', 'url': 'https://ads.example/uncensored'},
        {'name': '最多觀看', 'url': 'https://5lxtv.com/videos/abc'},
      ], selectedCategoryUrl: 'https://5lxtv.com/uncensored');
      expect(groups.length, 1);
      expect(groups.single.$1, '排序');
      expect(groups.single.$2.map((c) => '${c.name}|${c.url}').toList(), [
        '最新上架|https://5lxtv.com/uncensored',
        '最多觀看|https://5lxtv.com/uncensored?sort=views',
      ]);
    });

    test('missed harvest rebuilds the verified shape per category', () {
      final groups = verification5lxtvFilterGroups(
        config,
        const [],
        selectedCategoryUrl: 'https://5lxtv.com/anime',
      );
      expect(groups.single.$2.map((c) => c.url).toList(), [
        'https://5lxtv.com/anime',
        'https://5lxtv.com/anime?sort=views',
      ]);
      // A non-category selection invents nothing.
      expect(
        verification5lxtvFilterGroups(
          config,
          const [],
          selectedCategoryUrl: 'https://5lxtv.com/',
        ),
        isEmpty,
      );
    });

    test('sort tabs never chip or card', () {
      expect(suppressedCategoryChip('5lxtv', '最新上架'), isTrue);
      expect(suppressedCategoryChip('5lxtv', '最多觀看'), isTrue);
      expect(normalizedDramaCategory('5lxtv', '最新上架'), '');
      expect(normalizedDramaCategory('5lxtv', '最多觀看'), '');
      expect(
        isVerificationCatalogCard(
          '最多觀看',
          'https://5lxtv.com/uncensored?sort=views',
        ),
        isFalse,
      );
      expect(verificationIsNonCategoryLabel('最新上架'), isTrue);
      expect(verificationIsNonCategoryLabel('最多觀看'), isTrue);
    });
  });

  group('audit C javrate sort/tag panel', () {
    final config = humanVerificationConfigs['javrate']!;

    test('chips are only the six nav categories', () {
      expect(config.categories.map((c) => c.name).toList(), [
        '最新更新',
        '無碼A片',
        '日本A片',
        '國產AV',
        '中文字幕',
        '無碼破解',
      ]);
    });

    test('sort and hashtag links go to the panel, deduped', () {
      final groups = verificationJavrateFilterGroups(config, [
        {'name': '最多人看', 'url': 'https://www.javrate.com/movie/hot'},
        {'name': '#人妻', 'url': 'https://www.javrate.com/tags/wife'},
        {'name': '#人妻', 'url': 'https://www.javrate.com/tags/wife2'},
        {'name': '#動畫', 'url': 'https://www.javrate.com/tags/anime'},
        // External, detail and actress links never qualify.
        {'name': '#外部', 'url': 'https://ads.example/tags/x'},
        {'name': '#作品', 'url': 'https://www.javrate.com/movie/detail/abc.html'},
        {'name': '#女優', 'url': 'https://www.javrate.com/actor/list'},
        {'name': '無碼A片', 'url': 'https://www.javrate.com/menu/uncensored'},
      ], selectedCategoryUrl: 'https://www.javrate.com/menu/uncensored');
      expect(groups.map((g) => g.$1).toList(), ['排序', '標籤']);
      expect(groups.first.$2.map((c) => c.name).toList(), ['全部', '最多人看']);
      expect(groups.first.$2.last.url, 'https://www.javrate.com/movie/hot');
      // 動畫 displays 動漫; the duplicate hashtag appears once.
      expect(groups.last.$2.map((c) => c.name).toList(), ['人妻', '動漫']);
    });

    test('no harvested links means no invented panel', () {
      expect(
        verificationJavrateFilterGroups(
          config,
          const [],
          selectedCategoryUrl: 'https://www.javrate.com/menu/uncensored',
        ),
        isEmpty,
      );
    });

    test('long hashtag list collapses to first 24', () {
      final rows = [
        for (var i = 0; i < 40; i++)
          {'name': '#標籤$i', 'url': 'https://www.javrate.com/tags/t$i'},
      ];
      final groups = verificationJavrateFilterGroups(config, rows);
      final options = groups.single.$2;
      expect(options.length, 40);
      expect(filterOptionsNeedCollapse(options.length), isTrue);
      expect(
        collapsedFilterOptions(options, expanded: false).length,
        filterOptionCollapseLimit,
      );
      expect(collapsedFilterOptions(options, expanded: true).length, 40);
    });
  });

  group('audit C xo panel routing', () {
    final config = humanVerificationConfigs['xo']!;

    test('duplicate name in one group appears once, 動漫 rename', () {
      final groups = verificationXoFilterGroups(config, [
        {
          'name': '絲襪',
          'url': 'https://xojav.tv/categories/stockings',
          'group': '衣著',
        },
        {
          'name': '絲襪',
          'url': 'https://xojav.tv/categories/stockings-2',
          'group': '衣著',
        },
        {
          'name': '動畫',
          'url': 'https://xojav.tv/categories/anime',
          'group': '按主題',
        },
        {
          'name': '外部',
          'url': 'https://ads.example/categories/x',
          'group': '雜項',
        },
      ]);
      final byGroup = {for (final g in groups) g.$1: g.$2};
      expect(byGroup['衣著']!.length, 1);
      // Panel subcategory: slug from the harvested href,
      // route is the tag listing (Chen 2026-12-23).
      expect(
        byGroup['衣著']!.single.url,
        'https://xojav.tv/tags/stockings',
      );
      expect(byGroup['按主題']!.single.name, '動漫');
      expect(byGroup.containsKey('雜項'), isFalse);
      // Picked subcategory maps back to its group chip.
      expect(verificationXoGroupForOption(groups, byGroup['衣著']!.single), '衣著');
    });

    test('seed chips are 最新上傳 only, eight groups never chip', () {
      // Chen 2026-12-23: the eight groups are text headings
      // on the site, not links. Pre-harvest (or a harvest
      // with no 按主題 categories) the chip row is 最新上傳
      // alone; the panel stays reachable from the sort entry.
      expect(verificationXoCategories().map((c) => c.name).toList(), ['最新上傳']);
      final noTheme = verificationXoFilterGroups(config, [
        {
          'name': '絲襪',
          'url': 'https://xojav.tv/categories/stockings',
          'group': '衣著',
        },
      ]);
      expect(
        verificationXoCategories(noTheme).map((c) => c.name).toList(),
        verificationXoCategories().map((c) => c.name).toList(),
      );
    });

    // Chen 2026-12-23: chips are 最新上傳 plus the 按主題
    // categories in site order; the eight text-heading
    // groups and their subcategories live only in the panel.
    test('按主題 categories chip in site order, panel keeps eight groups', () {
      final groups = verificationXoFilterGroups(config, [
        {
          'name': '中文字幕 1114 部影片',
          'url': 'https://xojav.tv/categories/chinese-subtitle',
          'group': '按主題',
        },
        {
          'name': '動畫',
          'url': 'https://xojav.tv/categories/anime',
          'group': '按主題',
        },
        {
          'name': '日本AV',
          'url': 'https://xojav.tv/categories/japanese',
          'group': '按主題',
        },
        {
          'name': '絲襪',
          'url': 'https://xojav.tv/categories/stockings',
          'group': '衣著',
        },
        {
          'name': '巨乳',
          'url': 'https://xojav.tv/categories/big-boobs',
          'group': '身材',
        },
      ]);
      final chips = verificationXoCategories(groups);
      expect(chips.map((c) => c.name).toList(), [
        '最新上傳',
        '中文字幕',
        '動漫',
        '日本AV',
      ]);
      // Theme chips carry their real listing address (tap
      // loads that catalog); group chips carry none (tap
      // opens the panel).
      expect(
        chips[1].url,
        'https://xojav.tv/categories/chinese-subtitle',
      );
      expect(chips[3].url, 'https://xojav.tv/categories/japanese');
      for (final chip in chips) {
        expect(chip.url, isNotEmpty, reason: chip.name);
        expect(verificationXoGroupNames.contains(chip.name), isFalse);
      }
      // Panel: exactly the eight groups; 按主題 never enters
      // it whether harvested or not.
      expect(
        verificationXoPanelGroups(groups).map((g) => g.$1).toList(),
        ['衣著', '身材'],
      );
      // Old selections stay compatible: a 按主題 category
      // resolves to its own chip (exact match beats the
      // 中文字幕→字幕 rename alias), the retired 按主題 group
      // and a panel subcategory land on 最新上傳, never error.
      expect(verificationResolveCategory(chips, '中文字幕').name, '中文字幕');
      expect(verificationResolveCategory(chips, '按主題').name, '最新上傳');
      expect(verificationResolveCategory(chips, '絲襪').name, '最新上傳');
      expect(verificationResolveCategory(chips, '衣著').name, '最新上傳');
    });

    test('theme chip duplicates and collisions never chip twice', () {
      final chips = verificationXoCategories([
        (
          '按主題',
          [
            const HumanVerificationCategory(
              '中文字幕',
              'https://xojav.tv/categories/chinese-subtitle',
            ),
            const HumanVerificationCategory(
              '中文字幕',
              'https://xojav.tv/categories/chinese-subtitle-2',
            ),
            const HumanVerificationCategory(
              '最新上傳',
              'https://xojav.tv/categories/latest',
            ),
            const HumanVerificationCategory(
              '衣著',
              'https://xojav.tv/categories/clothing',
            ),
            const HumanVerificationCategory('無地址', ''),
          ],
        ),
      ]);
      // A theme entry named like a group heading never chips.
      expect(chips.map((c) => c.name).toList(), ['最新上傳', '中文字幕']);
      expect(
        chips[1].url,
        'https://xojav.tv/categories/chinese-subtitle',
      );
    });

    test('panel pick listed under 按主題 too maps to its panel group', () {
      // Same name+address under 按主題 (now a chip) and 衣著:
      // picking it from the panel selects 衣著, never the
      // retired 按主題 group chip.
      final groups = verificationXoFilterGroups(config, [
        {
          'name': '制服',
          'url': 'https://xojav.tv/categories/uniform',
          'group': '按主題',
        },
        {
          'name': '制服',
          'url': 'https://xojav.tv/categories/uniform',
          'group': '衣著',
        },
      ]);
      final panel = verificationXoPanelGroups(groups);
      expect(
        verificationXoGroupForOption(panel, panel.single.$2.single),
        '衣著',
      );
      // And the chip row still offers it once as a category.
      expect(
        verificationXoCategories(groups).map((c) => c.name).toList(),
        contains('制服'),
      );
    });
  });

  group('audit C huaduys/GetAV panel invariants', () {
    test('huaduys chips five with 動漫, letters collapse at 24', () {
      final config = humanVerificationConfigs['huaduys']!;
      expect(config.categories.map((c) => c.name).toList(), [
        '中文字幕',
        '無字幕',
        '國產',
        '動漫',
        '歐美',
      ]);
      final groups = verificationHuaduysFilterGroups(
        config,
        const [],
        selectedCategory: '動漫',
        selectedCategoryUrl:
            'https://rb.huaduys.org/vodshow/dongman-----------.html',
      );
      final letters = groups.firstWhere((g) => g.$1 == '按字母').$2;
      // 全部 + A-Z = 27 options: first 24 shown, expand reveals all.
      expect(letters.length, 27);
      expect(collapsedFilterOptions(letters, expanded: false).length, 24);
      expect(collapsedFilterOptions(letters, expanded: true).length, 27);
      expect(letters[1].url, contains('-----A------'));
    });

    test('GetAV chips five, sort panel harvest-only', () {
      final config = humanVerificationConfigs['getav']!;
      expect(config.categories.map((c) => c.name).toList(), [
        '有碼',
        '無碼',
        'AI去碼',
        '字幕',
        '4K',
      ]);
      expect(
        verificationGetavFilterGroups(
          config,
          const [],
          selectedCategoryUrl: 'https://getav.net/zh-TW/censored',
        ),
        isEmpty,
      );
    });
  });

  group('xo panel never wedges (Chen: 點分組/排序與篩選卡住)', () {
    setUp(debugClearXoFilterGroupsCache);

    test('seed panel: screenshot subcategories, panel only', () {
      // Chen 2026-12-22 screenshot,逐組名稱與順序為準.
      final seed = verificationXoSeedPanelGroups();
      expect(seed.map((g) => g.$1).toList(), verificationXoPanelGroupNames);
      expect(
        {for (final g in seed) g.$1: g.$2.length},
        {
          '衣著': 17,
          '身材': 13,
          '交合': 11,
          '玩法': 19,
          '劇情': 16,
          '角色': 16,
          '地點': 13,
          '雜項': 6,
        },
      );
      final byGroup = {for (final g in seed) g.$1: g.$2};
      expect(byGroup['衣著']!.first.name, '婚紗');
      expect(byGroup['衣著']!.last.name, 'Cosplay');
      expect(byGroup['玩法']!.map((o) => o.name), contains('瞬間插入'));
      expect(byGroup['雜項']!.last.name, '處女作/引退作');
      // Known tag slugs load the tag listing directly
      // （婚紗/紋身 are Chen's own tag addresses); the rest
      // are provisional markers (never a guessed slug, and
      // never loaded as name search), replaced by name when
      // the panel-link harvest lands.
      expect(
        byGroup['衣著']!.first.url,
        'https://xojav.tv/tags/wedding-dress',
      );
      expect(
        byGroup['衣著']!
            .firstWhere((o) => o.name == '絲襪')
            .url,
        'https://xojav.tv/tags/stockings',
      );
      expect(
        byGroup['身材']!.firstWhere((o) => o.name == '紋身').url,
        'https://xojav.tv/tags/tattoo',
      );
      expect(
        byGroup['身材']!.firstWhere((o) => o.name == '巨乳').url,
        'https://xojav.tv/tags/big-boobs',
      );
      final provisional = byGroup['衣著']!
          .firstWhere((o) => o.name == '水着');
      expect(verificationXoIsProvisionalOption(provisional), isTrue);
      expect(
        provisional.url,
        'https://xojav.tv/search?q=${Uri.encodeQueryComponent('水着')}',
      );
      expect(
        seed.expand((g) => g.$2).where(verificationXoIsProvisionalOption).length,
        111 - 4,
      );
      // Subcategories and group headings never chip; the
      // seed chip row is 最新上傳 alone and the panel is
      // exactly the eight groups with all 111 subcategories.
      final chipNames = verificationXoCategories().map((c) => c.name).toSet();
      expect(chipNames, {'最新上傳'});
      expect(
        seed.expand((g) => g.$2).any((o) => chipNames.contains(o.name)),
        isFalse,
      );
      expect(seed.expand((g) => g.$2).length, 111);
      expect(
        verificationXoSeedPanelGroups(onlyGroup: '衣著').single.$2.length,
        17,
      );
    });

    test('visible groups seed-fill, harvested slug wins by name', () {
      final visible = verificationXoVisiblePanelGroups(
        [
          (
            '衣著',
            [
              const HumanVerificationCategory(
                '水着',
                'https://xojav.tv/categories/swimsuit',
              ),
              const HumanVerificationCategory(
                '制服',
                'https://xojav.tv/categories/uniform',
              ),
            ],
          ),
        ],
      );
      expect(visible.map((g) => g.$1).toList(),
          verificationXoPanelGroupNames);
      // Screenshot order kept, harvested 水着 slug replaces the
      // provisional search, harvested extra 制服 appended, and
      // unharvested groups still offer their seed subcategories.
      final clothing = visible.first.$2;
      expect(clothing.length, 18);
      expect(clothing[1].name, '水着');
      expect(clothing[1].url, 'https://xojav.tv/tags/swimsuit');
      expect(clothing.last.name, '制服');
      expect(visible[1].$2.length, 13);
      // One group only, seed options before any harvest.
      final only = verificationXoVisiblePanelGroups(
        const [],
        onlyGroup: '雜項',
      );
      expect(only.single.$1, '雜項');
      expect(only.single.$2.length, 6);
    });

    test('partial harvest merges over seed, completeness judged', () {
      // Seed alone is pickable but not complete: provisional
      // search addresses remain until the harvest lands.
      final seed = verificationXoSeedPanelGroups();
      expect(verificationXoPanelGroupsComplete(seed), isFalse);
      expect(verificationXoPanelGroupsComplete(const []), isFalse);

      // A partial harvest upgrades the names it carries and
      // keeps every other screenshot subcategory.
      final merged = verificationXoMergeFilterGroups(
        [
          (
            '衣著',
            [
              const HumanVerificationCategory(
                '水着',
                'https://xojav.tv/categories/swimsuit',
              ),
            ],
          ),
          (
            '按主題',
            [
              const HumanVerificationCategory(
                '中文字幕',
                'https://xojav.tv/categories/chinese-subtitle',
              ),
            ],
          ),
        ],
        seed,
      );
      final byGroup = {for (final g in merged) g.$1: g.$2};
      expect(byGroup['按主題']!.single.name, '中文字幕');
      expect(byGroup['衣著']!.length, 17);
      expect(
        byGroup['衣著']!.firstWhere((o) => o.name == '水着').url,
        'https://xojav.tv/tags/swimsuit',
      );
      expect(byGroup['雜項']!.length, 6);
      expect(verificationXoPanelGroupsComplete(merged), isFalse);

      // Harvesting every seed name completes the panel; the
      // 按主題 categories then chip, subcategories stay panel.
      final full = verificationXoMergeFilterGroups(
        [
          for (final entry in verificationXoSeedSubcategories.entries)
            (
              entry.key,
              [
                for (var i = 0; i < entry.value.length; i++)
                  HumanVerificationCategory(
                    entry.value[i],
                    'https://xojav.tv/tags/tag-$i',
                  ),
              ],
            ),
        ],
        merged,
      );
      expect(verificationXoPanelGroupsComplete(full), isTrue);
      expect(
        full
            .where((g) => g.$1 != '按主題')
            .expand((g) => g.$2)
            .any(verificationXoIsProvisionalOption),
        isFalse,
      );
    });

    test('harvest is hard-bounded in Dart and in the JS fetch', () {
      expect(
        verificationXoHarvestTimeout,
        lessThanOrEqualTo(const Duration(seconds: 20)),
      );
      expect(
        verificationXoHarvestScriptTimeout,
        lessThan(verificationXoHarvestTimeout),
      );
      final script = verificationPosterCategoriesFetchScript(const [
        'https://xojav.tv/categories/',
      ]);
      expect(script, contains('AbortController'));
      expect(script, contains('ctl.abort()'));
      // Screenshot cards are poster + short label only (no
      // 部影片 count / heading element): the harvest accepts
      // them under a known group heading.
      expect(script, contains('posterCard'));
      expect(script, contains('groupNames'));
      // Plain tag links are the 111 subcategories: accepted
      // without poster/count, seed-labelled tag links get
      // their seed group, and the harvest does not stop at
      // the first page with a few 按主題 cards.
      expect(script, contains('plainTag'));
      expect(script, contains('seedGroup'));
      expect(script, contains('panelCount() >= 100'));
      expect(script, contains('婚紗'));
    });

    test('every panel subcategory resolves a works listing + paging', () {
      // Chen 2026-12-23: groups never chip; every one of the
      // 111 panel subcategories carries an address (known
      // tag slug or provisional marker upgraded by harvest),
      // and 載入更多 derives page candidates from that
      // listing like any chip catalog.
      final xo = humanVerificationConfigs['xo']!;
      final panel = verificationXoVisiblePanelGroups(const []);
      expect(panel.map((g) => g.$1).toList(), verificationXoPanelGroupNames);
      var total = 0;
      for (final (group, options) in panel) {
        expect(options.length, verificationXoSeedSubcategories[group]!.length);
        for (final option in options) {
          total++;
          expect(option.url, startsWith('https://xojav.tv/'),
              reason: option.name);
          final candidates = verificationNextPageCandidates(xo, option.url, 2);
          expect(candidates, isNotEmpty, reason: option.name);
          expect(
            candidates.any((url) => verificationSameListing(url, option.url)),
            isTrue,
            reason: '${option.name} paging stays on its listing',
          );
        }
      }
      expect(total, 111);
      // Harvested slug replaces the provisional seed address.
      final harvested = verificationXoVisiblePanelGroups([
        (
          '身材',
          [
            const HumanVerificationCategory(
              '長身',
              'https://xojav.tv/categories/tall',
            ),
          ],
        ),
      ]);
      expect(
        harvested[1].$2.firstWhere((o) => o.name == '長身').url,
        'https://xojav.tv/tags/tall',
      );
    });

    test('group listing target accepts xo canonical forms only', () {
      final xo = humanVerificationConfigs['xo']!;
      // Seed first-subcategory search canonicalized by the
      // site to the path form is the same listing (Chen
      // 2026-12-23: eight groups read 此分類讀不到作品）.
      final search = verificationXoProvisionalUrl('長身');
      expect(
        verificationExtractionMatchesTarget(
          xo,
          {'url': 'https://xojav.tv/search/${Uri.encodeComponent('長身')}/'},
          search,
          1,
        ),
        isTrue,
      );
      expect(
        verificationSameListing(
          search,
          'https://xojav.tv/search/${Uri.encodeComponent('長身')}/2/',
        ),
        isTrue,
      );
      // A different term / category is still a stale listing.
      expect(
        verificationExtractionMatchesTarget(
          xo,
          {'url': 'https://xojav.tv/search/${Uri.encodeComponent('巨乳')}/'},
          search,
          1,
        ),
        isFalse,
      );
      expect(
        verificationExtractionMatchesTarget(
          xo,
          {'url': 'https://xojav.tv/categories/stockings/'},
          'https://xojav.tv/categories/wedding-dress',
          1,
        ),
        isFalse,
      );
      // Category trailing-slash / explicit page-1 forms match;
      // a stale page 1 never satisfies page 2.
      expect(
        verificationExtractionMatchesTarget(
          xo,
          {'url': 'https://xojav.tv/categories/wedding-dress/1/'},
          'https://xojav.tv/categories/wedding-dress',
          1,
        ),
        isTrue,
      );
      expect(
        verificationExtractionMatchesTarget(
          xo,
          {'url': 'https://xojav.tv/categories/wedding-dress/'},
          'https://xojav.tv/categories/wedding-dress/2/',
          2,
        ),
        isFalse,
      );
    });

    test('panel pick routes to tag listing, paging stays on it', () {
      final xo = humanVerificationConfigs['xo']!;
      // Harvested tag hrefs survive Dart validation (the
      // generic blocked-segment rule used to refuse every
      // /tags/ row) and panel options load /tags/<slug>
      // directly, independent of the 最新上傳 chip listing.
      final groups = verificationXoFilterGroups(xo, [
        {
          'name': '婚紗',
          'url': 'https://xojav.tv/tags/wedding-dress',
          'group': '衣著',
        },
        {
          'name': '紋身',
          'url': 'https://xojav.tv/tags/tattoo/',
          'group': '身材',
        },
        {
          'name': '中文字幕',
          'url': 'https://xojav.tv/categories/chinese-subtitle',
          'group': '按主題',
        },
      ]);
      final byGroup = {for (final g in groups) g.$1: g.$2};
      expect(byGroup['衣著']!.single.url,
          'https://xojav.tv/tags/wedding-dress');
      expect(byGroup['身材']!.single.url, 'https://xojav.tv/tags/tattoo');
      // 按主題 keeps its category listing and chips.
      expect(byGroup['按主題']!.single.url,
          'https://xojav.tv/categories/chinese-subtitle');
      expect(verificationIsCategoryUrl(xo, 'https://xojav.tv/tags/tattoo'),
          isTrue);
      expect(
          verificationIsCategoryUrl(xo, 'https://xojav.tv/tags/123'), isFalse);
      expect(verificationIsCategoryUrl(xo, 'https://xojav.tv/video/abc'),
          isFalse);
      // 載入更多 stays inside the same tag listing; a
      // different tag is a different listing.
      expect(
        verificationNextPageUrl(xo, 'https://xojav.tv/tags/wedding-dress', 2),
        'https://xojav.tv/tags/wedding-dress/2/',
      );
      expect(
        verificationSameListing('https://xojav.tv/tags/wedding-dress',
            'https://xojav.tv/tags/wedding-dress/2/'),
        isTrue,
      );
      expect(
        verificationSameListing('https://xojav.tv/tags/wedding-dress',
            'https://xojav.tv/tags/tattoo'),
        isFalse,
      );
      expect(
        verificationExtractionMatchesTarget(
          xo,
          {'url': 'https://xojav.tv/tags/wedding-dress/'},
          'https://xojav.tv/tags/wedding-dress',
          1,
        ),
        isTrue,
      );
      // Known-slug coverage is exactly the four evidenced
      // slugs; every other seed subcategory is provisional
      // until the harvest supplies its href slug.
      final seed = verificationXoSeedPanelGroups();
      final tagOptions = seed
          .expand((g) => g.$2)
          .where(verificationXoIsTagOption)
          .map((o) => o.name)
          .toSet();
      expect(tagOptions, {'婚紗', '紋身', '絲襪', '巨乳'});
      expect(verificationXoKnownTagSlugs.length, 4);
    });

    test('xo empty listing waits the full sparse budget', () {
      // Empty xo extraction with a fuller catalog on screen
      // keeps polling past attempt 8 (late async grid), then
      // the restore owns the end state at 16.
      expect(
        verificationSparseCatalogWait(
          sourceId: 'xo',
          itemCount: 0,
          previousCount: 24,
          attempt: 8,
        ),
        isTrue,
      );
      expect(
        verificationSparseCatalogWait(
          sourceId: 'xo',
          itemCount: 0,
          previousCount: 24,
          attempt: 16,
        ),
        isFalse,
      );
      // Other sources keep their exact previous timing, and a
      // genuinely tiny first xo catalog still settles at 8.
      expect(
        verificationSparseCatalogWait(
          sourceId: 'huaduys',
          itemCount: 0,
          previousCount: 24,
          attempt: 8,
        ),
        isFalse,
      );
      expect(
        verificationSparseCatalogWait(
          sourceId: 'xo',
          itemCount: 0,
          previousCount: 0,
          attempt: 8,
        ),
        isFalse,
      );
      expect(
        verificationSparseCatalogWait(
          sourceId: 'jable',
          itemCount: 0,
          previousCount: 24,
          attempt: 0,
        ),
        isFalse,
      );
    });

    Future<void> pumpXo(
      WidgetTester tester, {
      List<(String, List<HumanVerificationCategory>)>? groups,
    }) async {
      SharedPreferences.setMockInitialValues({});
      final preferences = await SharedPreferences.getInstance();
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: HumanVerificationCatalogView(
              repository: _XoFixtureRepository(),
              store: testStore(preferences),
              sourceId: 'xo',
              debugInitialCards: const [
                VerificationCard(
                  'ABC-123 測試作品',
                  'https://xojav.tv/video/abc-123',
                  '',
                ),
              ],
              debugInitialFilterGroups: groups,
            ),
          ),
        ),
      );
      await tester.pump();
    }

    final fullGroups = <(String, List<HumanVerificationCategory>)>[
      (
        '按主題',
        [
          const HumanVerificationCategory(
            '中文字幕',
            'https://xojav.tv/categories/chinese-subtitle',
          ),
        ],
      ),
      // Every seed subcategory harvested: panel complete, so
      // opening it starts no background harvest in the test.
      for (final entry in verificationXoSeedSubcategories.entries)
        (
          entry.key,
          [
            for (var i = 0; i < entry.value.length; i++)
              HumanVerificationCategory(
                entry.value[i],
                entry.value[i] == '絲襪'
                    ? 'https://xojav.tv/categories/stockings'
                    : 'https://xojav.tv/categories/${entry.key}-$i',
              ),
          ],
        ),
    ];

    testWidgets('theme chip loads, panel pick loads its listing',
        (tester) async {
      await pumpXo(tester, groups: fullGroups);
      // Chen 2026-12-23: chips are 最新上傳 + 按主題 categories
      // only; the eight text-heading groups never chip.
      expect(find.text('中文字幕'), findsOneWidget);
      expect(find.byKey(const ValueKey('category-衣著')), findsNothing);
      expect(find.byKey(const ValueKey('category-最新上傳')), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('category-中文字幕')));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.textContaining('未讀齊'), findsNothing);
      expect(find.textContaining('讀不到'), findsNothing);
      var chip = tester.widget<ChoiceChip>(
        find.byKey(const ValueKey('category-中文字幕')),
      );
      expect(chip.selected, isTrue);
      // Drain the (WebView-less) listing load first: a panel
      // pick during a load queues behind it by design.
      await tester.pump(const Duration(seconds: 20));
      // Subcategories live in 排序與篩選 and really load; the
      // pick does not move the selected chip.
      await tester.tap(find.byKey(const ValueKey('xo-sort-filter')));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.text('排序與篩選'), findsWidgets);
      expect(find.text('絲襪'), findsOneWidget);
      await tester.tap(find.text('絲襪'));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.text('絲襪'), findsNothing);
      // +1737 selected-filter labels: the catalog row and the
      // panel summary both name the pick.
      expect(find.textContaining('篩選：絲襪'), findsWidgets);
      chip = tester.widget<ChoiceChip>(
        find.byKey(const ValueKey('category-中文字幕')),
      );
      expect(chip.selected, isTrue);
      // Drain the (WebView-less) listing load timeout.
      await tester.pump(const Duration(seconds: 20));
    });

    testWidgets('sort button opens panel, cancel changes nothing',
        (tester) async {
      await pumpXo(tester, groups: fullGroups);
      // Chen iOS 2026-12-23: the entry is the same small sort
      // icon as other sources, not a wide labelled button;
      // tapping it expands the panel.
      final entry = find.byKey(const ValueKey('xo-sort-filter'));
      expect(find.descendant(of: entry, matching: find.byType(IconButton)), findsOneWidget);
      expect(find.text('排序與篩選'), findsNothing);
      expect(find.byIcon(Icons.sort_rounded), findsOneWidget);
      expect(tester.getSize(entry).width, lessThanOrEqualTo(48));
      await tester.tap(entry);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.text('絲襪'), findsOneWidget);
      await tester.tapAt(const Offset(400, 40));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.text('絲襪'), findsNothing);
      expect(find.text('ABC-123 測試作品'), findsWidgets);
      final chip = tester.widget<ChoiceChip>(
        find.byKey(const ValueKey('category-最新上傳')),
      );
      expect(chip.selected, isTrue);
      // Reopening works after a cancel (no stuck sheet state).
      await tester.tap(find.byKey(const ValueKey('xo-sort-filter')));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.text('絲襪'), findsOneWidget);
      await tester.tapAt(const Offset(400, 40));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump(const Duration(milliseconds: 300));
    });

    testWidgets('no harvest yet: provisional pick fails formally, no group chip',
        (tester) async {
      await pumpXo(tester, groups: const []);
      // 排序與篩選 is reachable before any harvest, and no
      // group chip exists to tap (Chen 2026-12-23).
      expect(find.byKey(const ValueKey('xo-sort-filter')), findsOneWidget);
      expect(find.byKey(const ValueKey('category-衣著')), findsNothing);
      expect(find.byKey(const ValueKey('category-最新上傳')), findsOneWidget);
      // The panel opens on the Chen-list seed — pickable
      // subcategories, no loading/未讀齊 banner.
      await tester.tap(find.byKey(const ValueKey('xo-sort-filter')));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.text('婚紗'), findsOneWidget);
      expect(find.text('水着'), findsOneWidget);
      expect(find.textContaining('未讀齊'), findsNothing);
      expect(find.textContaining('讀不到'), findsNothing);
      expect(find.byKey(const ValueKey('xo-filter-retry')), findsNothing);
      // Picking a provisional subcategory waits for the
      // bounded harvest; with no tag slug read it fails
      // formally naming the subcategory and keeps the
      // current catalog — never name-search works (Chen
      // 2026-12-23). The chip stays 最新上傳.
      await tester.tap(find.text('水着'));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.text('水着'), findsNothing);
      expect(find.textContaining('篩選：水着'), findsOneWidget);
      final chip = tester.widget<ChoiceChip>(
        find.byKey(const ValueKey('category-最新上傳')),
      );
      expect(chip.selected, isTrue);
      // The harvest attempt itself is bounded: it gives up
      // instead of polling forever, the provisional pick
      // reports formally, and reopening the panel still
      // shows the seed with no 未讀齊/讀不到 text.
      await tester.pump(const Duration(seconds: 35));
      expect(find.textContaining('尚未取得站方標籤路徑'), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('xo-sort-filter')));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.textContaining('未讀齊'), findsNothing);
      expect(find.textContaining('讀不到'), findsNothing);
      expect(find.text('婚紗'), findsOneWidget);
      await tester.tapAt(const Offset(400, 40));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump(const Duration(milliseconds: 300));
      // Drain the bounded harvest the panel reopen kicked.
      await tester.pump(const Duration(seconds: 20));
    });
  });
}
