import 'dart:async';
import 'dart:math';

import 'core_bridge.dart';
import 'duoduo_series_catalog.dart';
import 'models.dart';
import 'ranking_search_cache.dart';
import 'search_aggregation.dart';
import 'ui_localization.dart';

/// The anime category chip reads 動漫, never 動畫, for every source
/// (Chen 2026-12-20). Menu names, cached rows and detail tags can
/// all still carry 動畫/动画/动漫， so the rename happens here in the
/// display layer for every name that becomes a chip or a local
/// filter. Exact names only — 日本動畫 keeps theirs; chaoliu's
/// H動畫 family became H動漫 (Chen #2993).

/// Stored category selections from before a chip rename, mapped
/// onto the current chip name so an old selection keeps loading
/// its catalog instead of downgrading to the default section.
const renamedCategorySelections = {
  'chaoliu': {
    'H 動畫': 'H 動漫',
    'H動畫': 'H 動漫',
    'H 有碼動畫': 'H 有碼動漫',
    'H有碼動畫': 'H 有碼動漫',
    'H 無碼動畫': 'H 無碼動漫',
    'H無碼動畫': 'H 無碼動漫',
    'H 3D 動畫': 'H 3D 動漫',
    'H3D動畫': 'H 3D 動漫',
  },
  // ppp 中國成人影片 chip renamed 中國AV (Chen #2993), same listing.
  'ppp': {'中國成人影片': '中國AV'},
};

/// MissAV retired chips (Chen 2026-12-22): only 最近更新/新作上市/
/// 中文字幕 chips now (order Chen 2026-12-26); 今日/本週/本月熱門 are gone and 無碼流出
/// moved into the 無碼影片 panel group. A stored selection naming
/// one lands on 最近更新 instead of an unlabelled catalog. Kept
/// out of renamedCategorySelections on purpose: that map also
/// renames menu rows in categoryName, which would splice the old
/// hot menu row into the 最近更新 chip's request.
const missAVLegacyChipSelections = {
  '今日熱門': '最近更新',
  '本週熱門': '最近更新',
  '本月熱門': '最近更新',
  '無碼流出': '最近更新',
};

/// Sources whose 排序與篩選 selections are remote: the selection
/// must reach the host catalog request or picking a subcategory
/// silently reloads the same chip catalog. Mirrors home_screen's
/// _remoteFilterSource set (manifest presets, general-new,
/// new-restricted and the older restricted sources).
const remoteFilterCatalogSources = {
  'kkys',
  'fourkvm',
  'xykk',
  'nunuyy',
  'ikanbot',
  'gimyai',
  'maple',
  'xmorex',
  'sex8zy',
  '123av',
  'rou',
  'shise',
  'missav',
  'ppp',
  'madou',
  'dsd',
  'yeguo',
  'huangju',
  'jinguo',
};

/// Verification-walled sources whose catalog exists only inside
/// the in-app WebView (human_verification.dart): the native core
/// has no categories/catalog provider for them, so asking it in
/// the 全部站源 aggregate deterministically failed with
/// 「請選擇有效的片源」/「片源尚未提供劇集」 and the aggregate
/// permanently showed 部分分類暫未載入 + 目錄更新失敗， with
/// retry re-asking the same impossible request (Chen
/// 2026-12-27). In the aggregate they contribute whatever is
/// already cached/remembered and never count as a failure;
/// their own catalog still loads through verification.
const webViewOnlyCatalogSources = {
  'getav',
  '5lxtv',
  'javrate',
  'huaduys',
  'xo',
};

/// Verification-walled sources with a native catalog provider
/// whose native *search* still hits the wall (Chen 2026-12-28:
/// actor tap -> 全部站源搜尋 showed 目錄載入失敗 while the
/// aggregate catalog itself was fine). In an aggregate search
/// they contribute cached/remembered rows only and never count
/// as a failure; selecting the source itself still verifies in
/// the WebView, where its own search works. Jable is excluded:
/// its native search is device-verified.
const aggregateSearchCachedOnlySources = {
  ...webViewOnlyCatalogSources,
  'ppnix',
  'gimyai',
  'huangguo-video',
  'xykk',
};

/// Sources that contribute cached/remembered rows only to the
/// 全部站源 aggregate catalog (never a native request, never a
/// failure): the WebView-only set plus 劇兔 (xykk), whose catalog
/// likewise lives behind in-app human verification — asking the
/// native core in the aggregate intermittently returned a
/// warning that flagged the whole aggregate as 目錄更新失敗
/// (Chen 2027-01-02). Selecting 劇兔 itself still verifies in
/// the WebView.
const aggregateCachedOnlyCatalogSources = {
  ...webViewOnlyCatalogSources,
  'xykk',
};

String categoryName(String name, {String source = ''}) {
  final compact = name.trim().replaceAll(RegExp(r'\s+'), '');
  // 123AV: 最近添加 was renamed to the site's 最近加入 (Chen
  // 2026-12-20); old menus/caches must show the new name only.
  if (source == '123av' && compact == '最近添加') return '最近加入';
  final renamed =
      renamedCategorySelections[source]?[name.trim()] ??
      renamedCategorySelections[source]?[compact];
  if (renamed != null) return renamed;
  if (const {
    '動畫',
    '动画',
    '動漫',
    '动漫',
    // Detail 类型 can carry 動畫連載 for the anime section; it is
    // the same chip as 動漫, never a second one.
    '動畫連載',
    '动画连载',
    '動漫連載',
    '动漫连载',
  }.contains(compact)) {
    return '動漫';
  }
  return switch (compact) {
    'AI成人短劇' || 'AI成人短剧' || 'AI短劇' || 'AI短剧' => 'AI 短劇',
    'AI成人漫劇' || 'AI成人漫剧' || 'AI漫劇' || 'AI漫剧' => 'AI 漫劇',
    'AI換臉' || 'AI换脸' => 'AI 換臉',
    'AI魔改' => 'AI 魔改',
    'AI劇' || 'AI剧' => 'AI 劇',
    // Category chips read 動漫 (duoduo/kkys/fourkvm), never the generic
    // phrase conversion's 動畫.
    '動漫' || '动漫' => '動漫',
    '' => '未分類',
    _ => uiTraditional(name.trim()),
  };
}

/// Category names that must never become a chip for a source, whether
/// they arrive via the menu (older installed module), cached rows from
/// a former adapter, or detail tags remembered into the local library.
/// 影集 was removed for 愛看機器人/可可影視 and 未分類/影視 are free-form
/// junk for the manifest preset sources (empty category, site type tag).
bool suppressedCategoryChip(String source, String displayName) {
  // A chip named after the source itself （站名 chip: 7MMTV/123AV/…)
  // only duplicates 全部. Restricted catalog rows carry the source
  // name as their category, so cached rows kept resurrecting it for
  // every restricted source (Chen 2026-12-20). The id-normalized
  // comparison covers latin source names for all sources.
  String compactId(String value) =>
      value.toLowerCase().replaceAll(RegExp(r'[\s\-_]'), '');
  if (compactId(displayName) == compactId(source)) return true;
  // Single-全部 menus （劇果/野果）: row categories （短劇 and
  // friends) must never become local chips beside 全部, and a
  // stored local: selection from an older build downgrades to
  // 全部 instead of filtering the catalog empty (audit
  // 2026-12-24). Their real dimensions live in 排序與篩選.
  if (source == 'huangju' || source == 'yeguo') {
    return true;
  }
  // SA影視/劇場TV deleted outright 2026-12-21, 123Kubo
  // 2026-12-22 and 黃豆 2026-12-24 (Chen): retired rows must
  // not resurrect any chip from old caches.
  if (source == 'sa' ||
      source == 'juchangtv' ||
      source == 'huangdou' ||
      source == '123kubo') {
    return true;
  }
  // Retired category names must not reappear as chips from cached
  // rows or a stored selection. sex8zy 視頻一區 is a
  // real chip since 2026-12-20 （全部 aggregates every
  // zone), 7MMTV 中字AV is a real chip since 2026-12-21
  // （全部 aggregates its six categories), and XMOREX 日本AV was
  // retired for 最近更新: old cached rows must not resurrect them.
  const defaultCatalogChips = {
    // 123AV: 趨勢 (and its 今天/本週/本月 windows) and 新發布
    // deleted, 最近添加 renamed 最近加入 (Chen 2026-12-20/21);
    // these names only arrive from old caches/selections and must
    // not reappear as chips. 全部 = /tw/all.
    // 123AV 業餘/無碼 subcategory names live in 排序與篩選
    // (audit B 2026-12-22), never as chips.
    '123av': {
      '最新',
      '趨勢',
      '今天',
      '本週',
      '本月',
      '最近添加',
      '新發布',
      'SIRO',
      'LUXU',
      '200GANA',
      'PRESTIGE',
      'ORECO',
      'S-CUTE',
      'ARA',
      '390JAC',
      'FC2',
      'HEYZO',
      '1pondo',
      'Caribbeancom',
      '10musume',
      'Pacopacomama',
      'Tokyo Hot',
      'XXX-AV',
    },
    'hsck123': {'國產新片', '国产新片'},
    // XMOREX (Chen 2026-12-21): top level is only 最近更新/無碼/
    // 素人; 無碼流出 and the 素人/無碼 subcategory names live in
    // 排序與篩選 and must never chip or become work cards.
    'xmorex': {
      '日本AV',
      '全部',
      '無碼流出',
      'SIRO',
      'LUXU',
      'GANA',
      'PRESTIGE PREMIUM',
      'S-CUTE',
      'FC2',
      'HEYZO',
      '一本道',
      'Caribbeancom',
      'Caribbeancompr',
      '10musume',
      'Pacopacomama',
      'XXX-AV',
      '人妻斬',
      '無碼頑皮4610',
      '無碼頑皮0930',
    },
    // sex8zy zone subcategories live in 排序與篩選 (Chen
    // 2026-12-21), never as chips; 小說專區 is not offered at all.
    'sex8zy': {
      '日韓無碼',
      '國產主播',
      '日韓精品',
      '歐美勁爆',
      '自拍偷拍',
      '倫理影片',
      '成人黃劇',
      '巨乳尤物',
      '顏射系列',
      '口交視頻',
      '自慰系列',
      '教師學生',
      '群P換妻',
      'AI換臉',
      '中文字幕',
      '人妻系列',
      '制服誘惑',
      '強姦亂倫',
      'AV明星',
      'SM重味',
      'AV解說',
      '吃瓜黑料',
      '酒店探花',
      '直播裸聊',
      '反差母狗',
      '顏值正義',
      '熟女少婦',
      '國產傳媒',
      '野戰車震',
      'SM調教',
      '家庭亂倫',
      '百合女同',
      '學生空姐',
      '擼管必看',
      '偷情少婦',
      '小說專區',
    },
    // GetAV/5lxtv/javrate nav+footer junk harvested as chips by
    // the generic extraction (Chen 2026-12-20 screenshots); old
    // cached rows must not resurrect them.
    // GetAV (Chen 2026-12-21): only 有碼/無碼/AI去碼/字幕/4K chip.
    // AI去碼 is a real category now; 熱門/中文字幕/英文字幕/新作/
    // 最新更新 and the index/footer junk normalize away.
    'getav': {
      '演員',
      '題材',
      '片商',
      '系列',
      '番號',
      '導演',
      '資料庫',
      '遊戲中心',
      '服務條款',
      '隱私政策',
      'DMCA',
      '檢舉濫用',
      '4K4K',
      '熱門',
      '中文字幕',
      '英文字幕',
      '新作',
      '最新更新',
    },
    // 5lxtv (Chen 2026-12-21): exactly the 18 /channels categories
    // in site order; 最新/短劇 chips are deleted （短劇's listing is
    // 成人短劇） and nav junk never chips.
    '5lxtv': {
      '女優',
      '標籤',
      '排行',
      '加入桌面',
      '收藏',
      '首頁',
      '分類',
      '最新日本AV',
      '中文字幕A片',
      '無碼片',
      '本土國產',
      'FC2素人',
      '最新',
      '短劇',
      // Sort tabs live in 排序與篩選 (audit C), never chips.
      '最新上架',
      '最多觀看',
    },
    'javrate': {'AV女優', 'A片廠商', '分類找片', '最多人看', '官方電報群', '成人直播', '標籤找A片'},
    // Restricted audit 2026-12-22: subcategories/sort moved to
    // 排序與篩選 must not resurrect as chips from old caches or
    // stored selections; 全部 duplicated the default section on
    // chaoliu/ppp/MissAV.
    'chaoliu': {'全部'},
    // ppp chips since #2993: 最新上架/熱門排行/中國AV/日本片商/
    // 素人自拍/中國/台灣/日本/東南亞/韓國/香港. Only the 主題與
    // 衣著 panel subcategories (and the renamed 中國成人影片）
    // must not resurrect as chips.
    'ppp': {'全部', '角色扮演', '直播主', '第一人稱', '中國成人影片'},
    // madou chips since #2993: 全部/麻豆傳媒/麻豆番外篇/麻豆花絮;
    // the 原創/企劃 panel studios must not chip from old caches.
    'madou': {
      'HongKongDoll',
      'PsychopornTW',
      '91製片廠',
      '果凍傳媒',
      '蜜桃影像',
      '天美傳媒',
      '皇家華人',
      '兔子先生',
      '星空無限傳媒',
      '愛豆',
      '麻豆導演系列',
      '大象傳媒',
      '貓爪影像',
      '精東影業',
      '杏吧',
      '樂播傳媒',
      '草莓',
      '抖陰',
      'SA國際傳媒',
      '起點傳媒／性視界傳媒',
      '大鳥十八',
      '小鵬奇啪行',
      '女優培訓營',
      '淫慾遊戲王',
      '女神羞羞研究所',
      '突襲女優家',
      '情趣 K 歌房',
      'KISS 糖果屋',
    },
    // MissAV chips are only 最近更新/新作上市/中文字幕, in
    // that order (Chen 2026-12-26); the retired hot chips and the 無碼影片/亞洲AV/
    // 素人 panel subcategories must not resurrect as chips from
    // an old cached menu or rows.
    'missav': {
      '全部',
      '今日熱門',
      '本週熱門',
      '本月熱門',
      '無碼流出',
      'FC2',
      'HEYZO',
      '東京熱',
      '一本道',
      'Caribbeancom',
      'Caribbeancompr',
      '10musume',
      'pacopacomama',
      'Gachinco',
      'XXX-AV',
      '人妻斬',
      '頑皮 4610',
      '頑皮 0930',
      '麻豆傳媒',
      'TWAV',
      'Furuke',
      '韓國直播',
      '中國直播',
      'SIRO',
      'LUXU',
      'GANA',
      'PRESTIGE PREMIUM',
      'S-CUTE',
      'ARA',
    },
    'huangju': {'劇果', '剧果', '最新'},
    'yeguo': {'野果', '短劇', '短剧'},
    'jinguo': {'全部', '禁果', '禁果短劇', '禁果短剧'},
    'huangguo-video': {'黃果影片', '黄果影片', 'video', 'series'},
    'huangguoai': {'黃果 AI', '黄果 AI', '黃果AI', '黄果AI'},
    'dsd': {'帝果'},
  };
  if (defaultCatalogChips[source]?.contains(displayName) ?? false) {
    return true;
  }
  const junk = {'未分類', '未分类', '影視', '影视'};
  if (const {
        'kkys',
        'fourkvm',
        'xykk',
        'nunuyy',
        'duoduo',
        'ppnix',
        'gimyai',
        'maple',
      }.contains(source) &&
      junk.contains(displayName)) {
    return true;
  }
  if (const {'kkys', 'ikanbot'}.contains(source) && displayName == '影集') {
    return true;
  }
  // Verification-walled sources keep only 全部/最新 chips (Chen
  // 2026-12-20); a chip named after the source itself showed the same
  // catalog as 全部/最新 and must not reappear from cached rows.
  if (source == 'jable' && const {'jable', 'Jable'}.contains(displayName)) {
    return true;
  }
  // Same source-name chip suppression for the 2026-12-20 batch.
  if (const {
        'xmorex',
        'sex8zy',
        'getav',
        '5lxtv',
        'javrate',
        'huaduys',
        'xo',
        'shise',
      }.contains(source) &&
      displayName.toLowerCase() == source) {
    return true;
  }
  // 2026-12-20 general batch: fixed native menus (allowlist).
  const generalNewMenus = {
    'ppnix': {'電影', '電視劇'},
    // gimyai (Chen 2026-12-21 screenshots): six nav categories in
    // site order; 類型/地區/年份 are 排序與篩選 options, and
    // 首頁/排行 never chip.
    'gimyai': {'電視劇', '短劇', '電影', '動漫', '綜藝', '漫劇'},
    // maple 楓林網 (Chen 2026-12-21): nav categories in site
    // order; 倫理片 excluded, subcategories in 排序與篩選.
    'maple': {'電視劇', '電影', '綜藝', '動漫'},
    // huaduys (Chen 2026-12-20 screenshot): only these five chips;
    // subcategories live in 排序與篩選， never as chips.
    'huaduys': {'中文字幕', '無字幕', '國產', '動漫', '歐美'},
    // javrate (Chen 2026-12-21): only these six chips; nav/tag
    // labels from old caches must not resurrect.
    'javrate': {'最新更新', '無碼A片', '日本A片', '國產AV', '中文字幕', '無碼破解'},
    // xo (Chen 2026-12-23): only 最新上傳 chips statically;
    // the 按主題 categories chip in the WebView catalog from
    // the site harvest (names not known statically), and the
    // eight text-heading groups plus their subcategories
    // live in 排序與篩選 — old cached rows/selections naming
    // them must never resurrect as chips.
    'xo': {'最新上傳'},
    // shise (Chen 2026-12-23): only 日本AV/國產 chip besides
    // 全部， in this order host-side; AI視頻 and the removed
    // mains are not offered and every subcategory lives in
    // 排序與篩選, so an old cached menu must not resurrect
    // either as chips.
    'shise': {'日本AV', '國產'},
  };
  final generalNewMenu = generalNewMenus[source];
  if (generalNewMenu != null) {
    return !generalNewMenu.contains(displayName);
  }
  return false;
}

/// Hongguo genre chips as shown by formal 1.0.7, in order.
const hongguoGenreChips = [
  '劇情',
  '動作',
  '反轉',
  '古裝',
  '奇幻',
  '家庭',
  '年代',
  '愛情',
  '懸疑',
  '成長',
];

class _CatalogChoice {
  _CatalogChoice(this.category);
  final CatalogCategory category;
  final requests = <String, String>{};
}

class _CatalogEntry {
  List<Drama> items = [];
  int page = 0;
  int nextPage = 1;
  bool hasMore = true;
  bool fresh = false;
  DateTime? checkedAt;
}

class _CatalogSession {
  final entries = <String, _CatalogEntry>{};
  int generation = 0;
}

class CatalogBrowser {
  static final Expando<CatalogBrowser> _sharedByRepository =
      Expando<CatalogBrowser>('D-TV catalog session');

  factory CatalogBrowser.shared(AppRepository repository) =>
      _sharedByRepository[repository] ??= CatalogBrowser(repository);

  CatalogBrowser(this.repository);
  final AppRepository repository;
  final _menus = <String, List<CatalogCategory>>{};
  final _library = <String, Map<String, Drama>>{};
  final _sessions = <String, _CatalogSession>{};
  final _cachedReads = <String, Future<CatalogPage>>{};
  final _rememberedBaseCaches = <String>{};
  // Category chips are rebuilt whenever the home screen rebuilds. Cache both
  // the merged choices and each source's distinct local category names so we
  // never rescan every cached drama just because focus or tabs changed.
  final _choicesCache = <String, List<_CatalogChoice>>{};
  final _localCategoryNames = <String, Set<String>>{};
  int _generation = 0;
  Future<void> _catalogCancellationQueue = Future<void>.value();

  /// Serialize native cancellation calls so an older cancellation can never
  /// race with (and accidentally cancel) a newer catalog request.
  Future<void> _cancelCatalogSerially() {
    final next = _catalogCancellationQueue.then<void>(
      (_) => repository.cancelCatalog(),
      onError: (Object _) => repository.cancelCatalog(),
    );
    _catalogCancellationQueue = next.catchError((Object _) {});
    return next;
  }

  Future<CatalogPage> cached(String source, {String category = ''}) {
    final key = '$source|$category';
    final existing = _cachedReads[key];
    if (existing != null) return existing;

    late final Future<CatalogPage> request;
    request = repository.cached(source, category: category).whenComplete(() {
      // A cache clear may remove this entry and a fresh read may reuse the same
      // key before this older request completes. Only retire our own Future.
      if (identical(_cachedReads[key], request)) {
        _cachedReads.remove(key);
      }
    });
    _cachedReads[key] = request;
    return request;
  }

  Future<void> cancel() {
    _generation++;
    for (final session in _sessions.values) {
      session.generation++;
    }
    return _cancelCatalogSerially();
  }

  /// Drops process-local catalogue state after the native disk caches are cleared.
  /// User-owned favorites, watch history and playback progress live elsewhere.
  void clearMemoryCache() {
    _generation++;
    for (final session in _sessions.values) {
      session.generation++;
    }
    _menus.clear();
    _library.clear();
    _sessions.clear();
    _cachedReads.clear();
    _rememberedBaseCaches.clear();
    _choicesCache.clear();
    _localCategoryNames.clear();
    RankingSearchCache.clear();
  }

  void _invalidateChoices() => _choicesCache.clear();

  void _refreshLocalCategoryNames(String source) {
    final library = _library[source];
    _localCategoryNames[source] = {
      if (library != null)
        for (final drama in library.values)
          categoryName(drama.category, source: source),
    };
  }

  void _remember(String source, Iterable<Drama> items) {
    final library = _library.putIfAbsent(source, () => {});
    final knownNames = _localCategoryNames.putIfAbsent(
      source,
      () => {
        for (final drama in library.values)
          categoryName(drama.category, source: source),
      },
    );
    var choicesChanged = false;
    for (final drama in items) {
      // Identity-less rows share no library slot: keying them
      // under '' merged unrelated works into one card.
      if (drama.source != source || drama.id.isEmpty) continue;
      final previous = library[drama.id];
      final merged = previous?.merge(drama) ?? drama;
      final mergedName = categoryName(merged.category, source: source);
      if (previous == null) {
        if (knownNames.add(mergedName)) choicesChanged = true;
      } else if (categoryName(previous.category, source: source) !=
          mergedName) {
        choicesChanged = true;
      }
      library[drama.id] = merged;
    }
    if (choicesChanged) {
      _invalidateChoices();
      _refreshLocalCategoryNames(source);
    }
  }

  void _rememberBaseCache(
    String source,
    Iterable<Drama> items, {
    bool refresh = false,
  }) {
    // An empty native snapshot can be transient while the catalog is being
    // written. Never mark a source warmed until it actually returned entries.
    final snapshot = items.toList();
    if (snapshot.isEmpty) return;
    // Avoid rescanning the base catalog on every category navigation. Explicit
    // cache-only refreshes still merge newly added dramas/categories.
    final firstLoad = _rememberedBaseCaches.add(source);
    if (firstLoad || refresh) _remember(source, snapshot);
  }

  void updateDrama(Drama drama) {
    updateDramas([drama]);
  }

  void updateDramas(Iterable<Drama> dramas) {
    final updates = {
      for (final drama in dramas)
        if (drama.id.isNotEmpty) drama.id: drama,
    };
    final categoryChangedSources = <String>{};
    for (final drama in updates.values) {
      final library = _library[drama.source];
      final previous = library?[drama.id];
      if (library == null || previous == null) continue;
      // Detail updates without a poster must not clear the
      // bound catalog poster (missing metadata, not a drop).
      final incoming = drama.cover.isEmpty && previous.cover.isNotEmpty
          ? drama.withCover(previous.cover)
          : drama;
      final merged = previous.merge(incoming);
      if (categoryName(previous.category, source: drama.source) !=
          categoryName(merged.category, source: drama.source)) {
        categoryChangedSources.add(drama.source);
      }
      library[drama.id] = merged;
    }
    if (categoryChangedSources.isNotEmpty) {
      _invalidateChoices();
      for (final source in categoryChangedSources) {
        _refreshLocalCategoryNames(source);
      }
    }
    for (final session in _sessions.values) {
      for (final entry in session.entries.values) {
        entry.items = [
          for (final item in entry.items)
            if (updates[item.id] == null)
              item
            else
              item.merge(
                updates[item.id]!.cover.isEmpty && item.cover.isNotEmpty
                    ? updates[item.id]!.withCover(item.cover)
                    : updates[item.id]!,
              ),
        ];
      }
    }
  }

  Future<void> _each<T>(List<T> entries, Future<void> Function(T) visit) async {
    var index = 0;
    Future<void> worker() async {
      while (index < entries.length) {
        final entry = entries[index++];
        await visit(entry);
      }
    }

    await Future.wait(List.generate(min(4, entries.length), (_) => worker()));
  }

  Future<String?> loadCategories(
    SourceGroup group, {
    bool force = false,
    bool cacheOnly = false,
    void Function()? onCacheLoaded,
  }) async {
    final failures = <String>[];
    final loadedMenus = <String, List<CatalogCategory>>{};
    await _each(group.sources, (source) async {
      // The base cache may contain tens of thousands of dramas on Android TV.
      // Seed it in the background, but don't hold category-menu publication
      // hostage to decoding the entire catalog through the native bridge.
      Future<void>? cachedRead;
      if (cacheOnly || !_rememberedBaseCaches.contains(source.id)) {
        cachedRead = cached(source.id)
            .then<void>((page) {
              _rememberBaseCache(source.id, page.items, refresh: cacheOnly);
              onCacheLoaded?.call();
            })
            .catchError((Object _) {});
      }

      if (cacheOnly) {
        if (cachedRead != null) await cachedRead;
        return;
      }

      if (webViewOnlyCatalogSources.contains(source.id) ||
          (group.sources.length > 1 &&
              aggregateSearchCachedOnlySources.contains(source.id))) {
        // Aggregate: verification-walled sources keep their
        // cached menu only; a native categories request hits
        // the wall and permanently flagged 部分分類暫未載入.
        if (cachedRead != null) unawaited(cachedRead);
        return;
      }
      final categoriesRead = repository
          .categories(source.id, force: force)
          .then<void>((categories) {
            loadedMenus[source.id] = categories;
          })
          .catchError((Object _) {
            failures.add(source.groupName);
          });
      if (cachedRead != null) unawaited(cachedRead);
      await categoriesRead;
    });
    // Publish category menus only after every source has finished. Otherwise,
    // an unrelated catalog rebuild can expose a temporarily partial menu and
    // a selected category may query only some sources, intermittently yielding
    // an empty poster grid.
    if (loadedMenus.isNotEmpty) {
      _menus.addAll(loadedMenus);
      _invalidateChoices();
    }
    // Aggregate: one source's menu failing while others loaded
    // is not an overall failure (Chen 2027-01-02) — the chips
    // that did load stay usable and the failed source is
    // retried on the next entry. Only a total failure (no menu
    // at all, or a single-source group) reports.
    if (failures.isEmpty ||
        (group.sources.length > 1 && loadedMenus.isNotEmpty)) {
      return null;
    }
    return '部分分類暫未載入，點選重試';
  }

  List<_CatalogChoice> _choices(SourceGroup group) {
    final cacheKey =
        '${group.id}|${group.sources.map((source) => source.id).join(',')}';
    final cached = _choicesCache[cacheKey];
    if (cached != null) return cached;

    final choices = <String, _CatalogChoice>{};
    for (final source in group.sources) {
      for (final category in _menus[source.id] ?? const <CatalogCategory>[]) {
        if (category.id.isEmpty) continue;
        final name = source.id == 'duoduo' && category.id == '3'
            ? '動漫'
            : categoryName(category.name, source: source.id);
        if (suppressedCategoryChip(source.id, name)) continue;
        final choice = choices.putIfAbsent(
          name,
          () => _CatalogChoice(CatalogCategory('category:$name', name)),
        );
        choice.requests[source.id] = category.id;
      }
    }
    // 1.0.7 Hongguo genre chips, in the formal version's order. They are
    // local filters over loaded/cached dramas (whose genre the host now
    // restores from the module's API responses); seeding them keeps the
    // row stable instead of genres appearing only after enough pages
    // happen to load. Discovered genres beyond this list follow sorted.
    if (group.sources.any((source) => source.id == 'hongguo')) {
      for (final name in hongguoGenreChips) {
        choices.putIfAbsent(
          name,
          () =>
              _CatalogChoice(CatalogCategory('local:$name', name, local: true)),
        );
      }
    }
    // 愛看機器人 joins the menu-authoritative sources: its menu is the
    // static official list, and local item kinds （影集/電影/動漫/…)
    // only duplicate it under different names.
    const menuAuthoritativeSources = {
      'duoduo',
      'hanxiaoquan',
      'ikanbot',
      'kkys',
      'fourkvm',
      'xykk',
      'nunuyy',
      // Restricted sources have fixed native menus; their rows carry
      // the source name as category, which must never add a 站名
      // chip beside the menu (Chen 2026-12-20).
      'hsck123',
      '123av',
      '7mmtv',
      'rou',
      'xmorex',
      'sex8zy',
      // shise chips come from the site navigation menu; row
      // categories must never add chips beside it.
      'shise',
      // Fixed native menus: local row categories must never add
      // chips beside the menu.
      'ppnix',
      'gimyai',
      'maple',
      // Restricted audit 2026-12-22: fixed native menus (or a
      // single 全部）; row categories （站名/短劇/video/series/…)
      // must never add chips beside the menu.
      'missav',
      'ppp',
      'madou',
      'chaoliu',
      'dsd',
      'huangguo-video',
      'huangguoai',
      'yeguo',
      'huangju',
      'jinguo',
    };
    final names = <String>{
      for (final source in group.sources)
        if (!menuAuthoritativeSources.contains(source.id) ||
            !(_menus[source.id] ?? const <CatalogCategory>[]).any(
              (category) => category.id.isNotEmpty,
            ))
          for (final name in _localCategoryNames[source.id] ?? const <String>{})
            if (!suppressedCategoryChip(source.id, name)) name,
    }.toList()..sort();
    final hongguoGroup = group.sources.any((source) => source.id == 'hongguo');
    for (final name in names) {
      // Type labels from pre-enrichment cached rows (短劇/真人劇/…) are
      // not genres and must not reappear as chips next to the type row.
      if (hongguoGroup &&
          const {'短劇', '真人劇', '漫劇', 'AI 劇', 'AI劇'}.contains(name)) {
        continue;
      }
      choices.putIfAbsent(
        name,
        () => _CatalogChoice(CatalogCategory('local:$name', name, local: true)),
      );
    }
    final result = choices.values.toList();
    _choicesCache[cacheKey] = result;
    return result;
  }

  List<CatalogCategory> categories(SourceGroup group) => [
    CatalogCategory.all,
    for (final choice in _choices(group)) choice.category,
  ];

  _CatalogChoice? _choice(SourceGroup group, String category) => _choices(
    group,
  ).where((choice) => choice.category.id == category).firstOrNull;

  /// Returns the source's native category ID behind a display-only category
  /// chip ID such as "category:動漫". The upstream ID is required for sorting
  /// and filtering requests.
  String sourceCategoryId(
    SourceGroup group,
    String displayCategoryId,
    String sourceId,
  ) => _choice(group, displayCategoryId)?.requests[sourceId] ?? '';

  static String _searchText(String value) =>
      value.toLowerCase().replaceAll(RegExp(r'\s+'), '');

  Future<CatalogPage> load(
    SourceGroup group, {
    String category = '',
    String query = '',
    String sort = '',
    Map<String, String> filters = const {},
    bool more = false,
    bool force = false,
    bool useCache = false,
    bool cacheOnly = false,
    void Function(CatalogPage)? onCached,
    void Function(CatalogPage)? onProgress,
  }) async {
    if (cacheOnly && (more || force || query.trim().isNotEmpty)) {
      throw AppFailure('快取讀取不能同時請求搜尋或續頁');
    }
    final request = ++_generation;
    for (final session in _sessions.values) {
      session.generation++;
    }
    // Start cancelling obsolete network work immediately, but let disk cache
    // reads run in parallel so a previously seen catalog can paint the UI
    // before the native cancellation round-trip finishes.
    final cancellation = _cancelCatalogSerially();
    // A stored selection naming a suppressed chip (e.g. local:喜劇
    // from an older build) downgrades to 全部 instead of querying a
    // category that no longer exists.
    final storedName = category.startsWith('category:')
        ? category.substring('category:'.length)
        : category.startsWith('local:')
        ? category.substring('local:'.length)
        : '';
    // 123AV old selection 最近添加 follows the rename to 最近加入
    // instead of downgrading to 全部 (Chen 2026-12-20).
    // Renamed chips (chaoliu H動畫→H動漫, ppp 中國成人影片→
    // 中國AV, Chen #2993): a stored selection follows the rename
    // instead of downgrading to the default section.
    final renamedSelection = group.sources
        .map((source) => renamedCategorySelections[source.id]?[storedName])
        .whereType<String>()
        .firstOrNull;
    if (renamedSelection != null) {
      category = 'category:$renamedSelection';
    } else if (storedName == '最近添加' &&
        group.sources.any((source) => source.id == '123av')) {
      category = 'category:最近加入';
    } else if (missAVLegacyChipSelections.containsKey(storedName) &&
        group.sources.any((source) => source.id == 'missav')) {
      // Retired MissAV chip (Chen 2026-12-22) lands on 最近更新;
      // 無碼流出 itself is in the 無碼影片 panel group now.
      category = 'category:${missAVLegacyChipSelections[storedName]}';
    } else if (storedName == '無碼流出' &&
        group.sources.any((source) => source.id == 'xmorex')) {
      // Deleted XMOREX top chip (Chen 2026-12-21) lands on its
      // parent 無碼 instead of downgrading to 最近更新.
      category = 'category:無碼';
    } else if (storedName.isNotEmpty &&
        group.sources.every(
          (source) => suppressedCategoryChip(source.id, storedName),
        )) {
      category = '';
    }
    final choice = query.isEmpty ? _choice(group, category) : null;
    final requests = choice != null && !choice.category.local
        ? choice.requests
        : {for (final source in group.sources) source.id: ''};
    final filterSignature =
        (filters.entries
                .where((entry) => entry.value.isNotEmpty)
                .map((entry) => '${entry.key}=${entry.value}')
                .toList()
              ..sort())
            .join('&');
    final key =
        '${group.sources.map((s) => s.id).join(',')}|'
        '${choice?.category.local == false ? category : ''}|$query|$sort|'
        '$filterSignature';
    final session = _sessions.putIfAbsent(key, _CatalogSession.new);
    final generation = ++session.generation;
    final failures = <String, String>{};
    final sourceOrder = requests.keys.toList();
    for (final source in sourceOrder) {
      session.entries.putIfAbsent(source, _CatalogEntry.new);
    }

    final queryText = _searchText(query);
    final bypassDefaultDuoduoCache =
        queryText.isEmpty &&
        ((sort.isNotEmpty &&
                sort != 'hits' &&
                group.sources.length == 1 &&
                group.sources.single.id == 'duoduo') ||
            filterSignature.isNotEmpty);

    CatalogPage snapshot() {
      final rows = sourceOrder
          .map((source) => session.entries[source]!.items)
          .toList();
      final items = <String, Drama>{};

      void mergeItem(Drama item) {
        if (item.id.isEmpty) return;
        final previous = items[item.id];
        items[item.id] = previous == null ? item : previous.merge(item);
      }

      final count = rows.fold<int>(0, (count, row) => max(count, row.length));
      for (var index = 0; index < count; index++) {
        for (final row in rows) {
          if (index < row.length) mergeItem(row[index]);
        }
      }

      if (queryText.isNotEmpty) {
        // Search already-loaded category catalog items before relying on network results alone.
        for (final source in group.sources) {
          for (final item in _library[source.id]?.values ?? const <Drama>[]) {
            if (_searchText(item.title).contains(queryText)) mergeItem(item);
          }
        }
        for (final item in RankingSearchCache.matching(
          query,
          sources: group.sources.map((source) => source.id).toSet(),
        )) {
          mergeItem(item);
        }
      } else if (choice != null && filterSignature.isEmpty) {
        // Under an active remote filter the library merge would leak
        // unfiltered titles back into the filtered result.
        for (final source in group.sources) {
          // Remote-listing chips (gimyai rule generalized
          // 2026-12-22 to every restricted source except
          // device-verified Jable, plus ppnix/gimyai/maple):
          // splicing library rows remembered from other
          // chips/pages back in produced duplicate titles with
          // mismatched posters/categories, and kept stale
          // copies after a failed refresh (Chen 2026-12-22).
          // The catalog is exactly the fetched/cached listing
          // for the selected chip; local-category chips still
          // filter the library by design.
          if (coverUrlKeyedSources.contains(source.id) &&
              !choice.category.local) {
            continue;
          }
          for (final item in _library[source.id]?.values ?? const <Drama>[]) {
            if (choice.category.local ||
                categoryName(item.category, source: item.source) ==
                    choice.category.name) {
              mergeItem(item);
            }
          }
        }
      }

      // Multi-source search: collapse the same title returned by
      // several sources to the healthiest source's copy and order by
      // relevance, then the user's source order. Sources that failed
      // this round are demoted as representatives.
      final visibleItems = queryText.isEmpty
          ? items.values.toList()
          : aggregateSearchResults(
              items.values.toList(),
              query: query,
              sourceOrder: sourceOrder,
              failedSources: failures.keys.toSet(),
            );
      final displayItems =
          queryText.isEmpty &&
              group.sources.length == 1 &&
              group.sources.single.id == 'duoduo'
          ? collapseDuoduoSeriesCatalogItems(visibleItems)
          : visibleItems;
      return CatalogPage(
        displayItems,
        hasMore: sourceOrder.any((source) => session.entries[source]!.hasMore),
        page: sourceOrder.fold<int>(
          1,
          (page, source) => max(page, session.entries[source]!.page),
        ),
        fresh: sourceOrder.every((source) => session.entries[source]!.fresh),
        // Aggregate: a single source failing transiently must
        // not flag the whole 全部站源 catalog as 目錄更新失敗
        // while other sources' rows are on screen (Chen
        // 2027-01-02: banner appeared, retry cleared it, then
        // it returned on the next background refresh after the
        // fresh window expired). The failed entry stays
        // non-fresh, so the next entry/refresh retries it
        // silently. Only an aggregate with no rows at all —
        // or a single-source catalog — reports the failure.
        warning: group.sources.length > 1 && displayItems.isNotEmpty
            ? ''
            : failures.values.toSet().join('；'),
      );
    }

    // Progressive display (1.0.15 item 5): each source that
    // lands paints immediately instead of waiting for the
    // slowest source in the aggregate/search. Partial
    // snapshots carry no warning yet — a failure is only
    // reported once the whole round settles, so a slow
    // source never flashes an error over usable rows.
    void emitProgress() {
      if (onProgress == null || generation != session.generation) return;
      final partial = snapshot();
      if (partial.items.isEmpty) return;
      onProgress(
        CatalogPage(
          partial.items,
          hasMore: partial.hasMore,
          page: partial.page,
          fresh: false,
        ),
      );
    }

    final canReuseFreshSession =
        useCache &&
        !cacheOnly &&
        !force &&
        !more &&
        query.isEmpty &&
        sourceOrder.isNotEmpty &&
        sourceOrder.every((source) {
          final entry = session.entries[source]!;
          final checkedAt = entry.checkedAt;
          if (!entry.fresh || checkedAt == null) return false;
          final age = DateTime.now().difference(checkedAt);
          return !age.isNegative && age < const Duration(minutes: 14);
        });
    if (canReuseFreshSession) {
      final memorySnapshot = snapshot();
      if (memorySnapshot.items.isNotEmpty) onCached?.call(memorySnapshot);
      // A fresh in-memory session requires no network refresh or cancellation.
      // Cancel any obsolete read in the background without delaying this result.
      unawaited(cancellation.catchError((Object _) {}));
      return memorySnapshot;
    }

    // A category switch should paint whatever is already known for that
    // exact category immediately, then refresh only if that snapshot is stale.
    // This avoids a second catalog round-trip before showing previously seen
    // posters when the selected category has already been visited.
    final hasUsableCategorySession =
        useCache &&
        !cacheOnly &&
        !force &&
        !more &&
        query.isEmpty &&
        sourceOrder.isNotEmpty &&
        sourceOrder.every((source) {
          final entry = session.entries[source]!;
          return entry.items.isNotEmpty;
        });
    if (hasUsableCategorySession) {
      final memorySnapshot = snapshot();
      if (memorySnapshot.items.isNotEmpty) onCached?.call(memorySnapshot);
      unawaited(cancellation.catchError((Object _) {}));
      final hasFreshEntries = sourceOrder.every((source) {
        final entry = session.entries[source]!;
        final checkedAt = entry.checkedAt;
        if (!entry.fresh || checkedAt == null) return false;
        final age = DateTime.now().difference(checkedAt);
        return !age.isNegative && age < const Duration(minutes: 14);
      });
      if (hasFreshEntries) return memorySnapshot;
    }

    if ((useCache || cacheOnly) &&
        !force &&
        !more &&
        query.isEmpty &&
        !bypassDefaultDuoduoCache) {
      if (useCache && !cacheOnly) {
        await _each(sourceOrder, (source) async {
          try {
            final preview = await repository.cachedPreview(
              source,
              category: requests[source]!,
            );
            if (preview == null ||
                preview.items.isEmpty ||
                generation != session.generation) {
              return;
            }
            final entry = session.entries[source]!;
            entry.items = preview.items;
            entry.page = preview.page;
            entry.nextPage = preview.page + 1;
            // Don't allow a remote "load more" to race the full-cache read.
            // The full snapshot below will restore the real pagination state.
            entry.hasMore = false;
            entry.fresh = preview.fresh;
            entry.checkedAt = DateTime.now();
            if (preview.warning.isNotEmpty &&
                !webViewOnlyCatalogSources.contains(source) &&
                !(group.sources.length > 1 &&
                    aggregateCachedOnlyCatalogSources.contains(source))) {
              failures[source] = preview.warning;
            }
            _remember(source, preview.items);
          } catch (_) {
            // Fast preview is opportunistic; the full cache path below remains
            // authoritative and preserves the existing error behavior.
          }
        });
        if (generation == session.generation) {
          final preview = snapshot();
          if (preview.items.isNotEmpty) onCached?.call(preview);
        }
      }
      await _each(sourceOrder, (source) async {
        try {
          final cached = await this.cached(source, category: requests[source]!);
          if (generation != session.generation || cached.items.isEmpty) return;
          final entry = session.entries[source]!;
          entry.items = cached.items;
          entry.page = cached.page;
          entry.nextPage = cached.page + 1;
          entry.hasMore = cached.hasMore || cached.warning.isNotEmpty;
          entry.fresh = cached.fresh && cached.warning.isEmpty;
          entry.checkedAt = DateTime.now();
          if (cached.warning.isNotEmpty &&
              !webViewOnlyCatalogSources.contains(source) &&
              !(group.sources.length > 1 &&
                  aggregateCachedOnlyCatalogSources.contains(source))) {
            failures[source] = cached.warning;
          }
          if (requests[source]!.isEmpty) {
            _rememberBaseCache(source, cached.items);
          } else {
            _remember(source, cached.items);
          }
        } catch (error) {
          if (cacheOnly && !webViewOnlyCatalogSources.contains(source)) {
            failures[source] = error.toString();
          }
        }
      });
      if (generation != session.generation) {
        unawaited(cancellation.catchError((Object _) {}));
        return snapshot();
      }
      final cached = snapshot();
      if (cached.items.isNotEmpty) onCached?.call(cached);
      if (cacheOnly) {
        unawaited(cancellation.catchError((Object _) {}));
        return cached;
      }
      if (cached.fresh && cached.items.isNotEmpty) {
        unawaited(cancellation.catchError((Object _) {}));
        return cached;
      }
    }

    await cancellation;
    if (request != _generation) throw AppFailure('已取消載入');

    await _each(sourceOrder, (source) async {
      if (generation != session.generation) return;
      final entry = session.entries[source]!;
      if (webViewOnlyCatalogSources.contains(source) ||
          (group.sources.length > 1 &&
              aggregateCachedOnlyCatalogSources.contains(source)) ||
          (query.isNotEmpty &&
              group.sources.length > 1 &&
              aggregateSearchCachedOnlySources.contains(source))) {
        // Cache/remembered rows only (see
        // webViewOnlyCatalogSources /
        // aggregateSearchCachedOnlySources): no native request,
        // no failure, and no load-more of its own in the
        // aggregate.
        entry.hasMore = false;
        entry.fresh = true;
        entry.checkedAt = DateTime.now();
        failures.remove(source);
        return;
      }
      if (more && !entry.hasMore) return;
      if (useCache && !force && !more && entry.fresh) return;
      final page = more ? entry.nextPage : 1;
      try {
        final result =
            (source == 'duoduo' && sort.isNotEmpty) ||
                (filterSignature.isNotEmpty &&
                    remoteFilterCatalogSources.contains(source))
            ? await repository.catalogWithSort(
                source,
                category: requests[source]!,
                query: query,
                page: page,
                force: force,
                sort: sort,
                filters: remoteFilterCatalogSources.contains(source)
                    ? filters
                    : const {},
              )
            : await repository.catalog(
                source,
                category: requests[source]!,
                query: query,
                page: page,
                force: force,
              );
        if (generation != session.generation) return;
        // gimyai update failure (Chen #2993): an empty result
        // beside a warning is a failed update, not a new empty
        // catalog — keep the last complete listing on screen
        // (retryable via the warning) instead of discarding it.
        // Only a complete successful result replaces it below.
        if (source == 'gimyai' &&
            !more &&
            result.items.isEmpty &&
            result.warning.isNotEmpty &&
            entry.items.isNotEmpty) {
          entry.nextPage = page;
          entry.hasMore = true;
          entry.fresh = false;
          entry.checkedAt = DateTime.now();
          failures[source] = result.warning;
          return;
        }
        final items = <String, Drama>{
          if (more)
            for (final item in entry.items) item.id: item,
          for (final item in result.items) item.id: item,
        };
        entry.items = items.values.toList();
        entry.page = result.page;
        entry.nextPage = result.warning.isEmpty ? result.page + 1 : page;
        entry.hasMore =
            (query.isEmpty || SourceSite.byId(source).pagedSearch) &&
            (result.hasMore || result.warning.isNotEmpty);
        entry.fresh = result.fresh && result.warning.isEmpty;
        entry.checkedAt = DateTime.now();
        if (query.isEmpty) _remember(source, result.items);
        if (result.warning.isNotEmpty) {
          failures[source] = result.warning;
        } else {
          failures.remove(source);
        }
      } catch (error) {
        if (generation != session.generation) return;
        entry.nextPage = page;
        entry.hasMore = query.isEmpty || SourceSite.byId(source).pagedSearch;
        entry.fresh = false;
        failures[source] = error.toString();
        // gimyai update failure (Chen #2993): a forced refresh
        // in a fresh session never seeded the entry from cache,
        // so keeping entry.items alone showed an empty error
        // screen while the last complete listing sat in the
        // native cache. Restore exactly that listing (unfiltered
        // chip only — a filtered failure must not be answered
        // with the unfiltered catalog) and keep the failure as
        // a retryable warning.
        if (source == 'gimyai' &&
            entry.items.isEmpty &&
            query.isEmpty &&
            filterSignature.isEmpty) {
          try {
            final last = await cached(source, category: requests[source]!);
            if (generation != session.generation) return;
            if (last.items.isNotEmpty) {
              entry.items = last.items;
              entry.page = last.page;
              entry.nextPage = page;
              entry.hasMore = true;
              entry.fresh = false;
              entry.checkedAt = DateTime.now();
            }
          } catch (_) {
            // No last listing to restore; the formal failure
            // above stands.
          }
        }
      }
      emitProgress();
    });
    final result = snapshot();
    if (result.items.isEmpty && failures.isNotEmpty) {
      throw AppFailure(result.warning);
    }
    return result;
  }
}
