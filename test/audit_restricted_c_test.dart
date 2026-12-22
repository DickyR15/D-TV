import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/catalog_browser.dart';
import 'package:hgtv/filter_collapse.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/supjav_verification.dart';

// Audit C (sex8zy/GetAV/5lxtv/javrate/huaduys/xo): main chips
// match the site, subcategories/sort live in 排序與篩選, no
// station-name/duplicate/external options, 動漫 never 動畫,
// panel picks route to that exact listing, long lists collapse
// to the first 24 + 展開全部.
void main() {
  group('audit C 5lxtv sort panel', () {
    final config = humanVerificationConfigs['5lxtv']!;

    test('chips are exactly the 18 site categories', () {
      expect(config.categories.length, 18);
      expect(config.categories.first.name, '無碼a片');
      expect(config.categories.last.name, '無碼破解');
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
      expect(
        byGroup['衣著']!.single.url,
        'https://xojav.tv/categories/stockings',
      );
      expect(byGroup['按主題']!.single.name, '動漫');
      expect(byGroup.containsKey('雜項'), isFalse);
      // Picked subcategory maps back to its group chip.
      expect(verificationXoGroupForOption(groups, byGroup['衣著']!.single), '衣著');
    });

    test('seed chips are 最新上傳 plus the nine groups', () {
      // Pre-harvest (or a harvest with no 按主題 categories):
      // the seed row stays so the panel remains reachable.
      expect(verificationXoCategories().length, 10);
      expect(verificationXoCategories().map((c) => c.name).toSet().length, 10);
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

    // Chen #2993: 按主題 categories chip directly in site
    // order and load their listings; the other eight groups
    // keep group chip + panel, subcategories only in panel.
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
        '衣著',
        '身材',
        '交合',
        '玩法',
        '劇情',
        '角色',
        '地點',
        '雜項',
      ]);
      // Theme chips carry their real listing address (tap
      // loads that catalog); group chips carry none (tap
      // opens the panel).
      expect(
        chips[1].url,
        'https://xojav.tv/categories/chinese-subtitle',
      );
      expect(chips[3].url, 'https://xojav.tv/categories/japanese');
      for (final chip in chips.skip(4)) {
        expect(chip.url, isEmpty, reason: chip.name);
      }
      // Panel: 按主題 leaves once its categories chip; the
      // eight subcategory groups stay. Seed row keeps all.
      expect(
        verificationXoPanelGroups(groups, themeAsChips: true)
            .map((g) => g.$1)
            .toList(),
        ['衣著', '身材'],
      );
      expect(
        verificationXoPanelGroups(groups, themeAsChips: false)
            .map((g) => g.$1)
            .toList(),
        ['按主題', '衣著', '身材'],
      );
      // Old selections stay compatible: a 按主題 category
      // resolves to its own chip (exact match beats the
      // 中文字幕→字幕 rename alias), the retired 按主題 group
      // and a panel subcategory land on 最新上傳, never error.
      expect(verificationResolveCategory(chips, '中文字幕').name, '中文字幕');
      expect(verificationResolveCategory(chips, '按主題').name, '最新上傳');
      expect(verificationResolveCategory(chips, '絲襪').name, '最新上傳');
      expect(verificationResolveCategory(chips, '衣著').name, '衣著');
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
      expect(chips.map((c) => c.name).toList(), [
        '最新上傳',
        '中文字幕',
        '衣著',
        '身材',
        '交合',
        '玩法',
        '劇情',
        '角色',
        '地點',
        '雜項',
      ]);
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
      final panel = verificationXoPanelGroups(groups, themeAsChips: true);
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
}
