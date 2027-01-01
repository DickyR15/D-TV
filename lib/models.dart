import 'dart:convert';

import 'app_build.dart';

/// Content grouping for the source switcher sheet. Restricted
/// （限制級） sources only appear there when enabled and authorized for
/// the current profile; they are never merged into 影視.
enum SourceContentKind { normal, shortDrama, restrictedShortDrama, restricted }

/// Adult restricted sources whose poster is bound to the
/// current card only (XMOREX/GetAV/5lxtv rule generalized
/// 2026-12-22 after Chen asked whether old caches cause wrong
/// posters): a fresh row's cover is authoritative in merges,
/// shared primary artwork across distinct works is rejected,
/// and persisted fallback/repair artwork never resurrects.
/// Jable is deliberately absent — device-verified normal,
/// audit only, its paths stay byte-identical. Mirrors
/// nativeAdultPosterSource in the Go core.
const adultPosterBoundSources = {
  'missav',
  'ppp',
  'madou',
  'chaoliu',
  '7mmtv',
  '123av',
  'rou',
  'xmorex',
  'sex8zy',
  'getav',
  '5lxtv',
  'javrate',
  'huaduys',
  'xo',
  'shise',
};

/// Poster-bound sources: the adult set plus gimyai, whose
/// poster/title spliced across works in cache merges (Chen:
/// 《快樂老家第二季》 poster opened 《東張西望》粵語). A fresh
/// gimyai row's cover is authoritative; the previous row's
/// poster/candidates never refill under a new title. Mirrors
/// nativePosterBoundSource in the Go core.
const posterBoundSources = {...adultPosterBoundSources, 'gimyai'};

/// Sources whose in-memory poster path is keyed by work id +
/// cover URL instead of work id alone: a corrected or
/// other-category poster URL must fetch its own image instead
/// of painting the previous poster's file for the whole
/// process. Same URL keeps the same key, so nothing changes
/// for a stable poster. Jable excluded (verified normal).
/// Mirrors nativeCacheEpochPurgeSource in the Go core.
const coverUrlKeyedSources = {
  ...adultPosterBoundSources,
  'huangju',
  'yeguo',
  'jinguo',
  'dsd',
  'huangguo-video',
  'huangguoai',
  'ppnix',
  'gimyai',
  'maple',
};

class SourceSite {
  const SourceSite(
    this.id,
    this.name,
    this.description, {
    this.adult = false,
    this.contentKind = SourceContentKind.normal,
  });
  final String id;
  final String name;
  final String description;

  /// True only when the provider itself is explicitly adult-oriented.
  final bool adult;
  final SourceContentKind contentKind;
  bool get onlineSearch => id == 'hongguo' || pagedSearch;
  bool get pagedSearch =>
      id == 'hongguo' ||
      id == 'fourkvm' ||
      id == 'kkys' ||
      id == 'xykk' ||
      id == 'nunuyy' ||
      id == 'huangju' ||
      id == 'huangguoai' ||
      id == 'yeguo' ||
      id == 'jinguo' ||
      id == 'dsd' ||
      id == 'duoduo' ||
      id == 'hanxiaoquan' ||
      id == 'missav' ||
      id == 'ppp' ||
      id == 'madou' ||
      id == 'ikanbot' ||
      id == 'ppnix' ||
      id == 'gimyai' ||
      id == 'maple' ||
      id == 'jable' ||
      id == 'chaoliu' ||
      id == '123av' ||
      id == '7mmtv' ||
      id == 'rou' ||
      id == 'xmorex' ||
      id == 'sex8zy' ||
      id == 'getav' ||
      id == '5lxtv' ||
      id == 'javrate' ||
      id == 'huaduys' ||
      id == 'xo' ||
      id == 'shise';
  bool get searchSuggestions => id == 'hongguo';

  /// 模糊封面只套用在限制級與限制級短劇片源；一般影視
  /// （含短劇）永遠不模糊。依 registry 分類判別，不看 adult
  /// 旗標（帝果／限制級短劇 adult 為 false 也要模糊）。
  bool get restrictedCover =>
      contentKind == SourceContentKind.restricted ||
      contentKind == SourceContentKind.restrictedShortDrama;

  /// Whether [id]'s posters blur under 模糊封面. Unknown or
  /// retired ids never blur (byId's hongguo fallback must not
  /// decide this), and neither do general sources.
  static bool coverBlurApplies(String id) =>
      knownValues.any((site) => site.id == id && site.restrictedCover);
  // These providers must remain independent in
  // source switching and ranking filters.
  String get groupId => id;
  String get groupName => name;
  bool get hasRankings =>
      const {'hongguo', 'huangguoai', 'huangju', 'yeguo', 'dsd'}.contains(id);
  String get entryName => switch (id) {
    'huangguo-video' => '影片',
    'huangguoai' => 'AI',
    'cloudfront' => '舊版',
    _ => name,
  };

  /// The Hongguo source is the bundled pure_core JS module itself: same
  /// id, same name, same `hongguo:<seriesId>` drama identity as the former
  /// built-in provider, so favorites and history carry over. There is no
  /// separate JS source entry and no native fallback.
  static const hongguo = SourceSite(
    'hongguo',
    '紅果',
    '短劇 · 漫劇 · AI 劇',
    contentKind: SourceContentKind.shortDrama,
  );
  static const dsd = SourceSite(
    'dsd',
    '帝果',
    '影片分類 · 線上搜尋',
    contentKind: SourceContentKind.restricted,
  );
  static const duoduo = SourceSite('duoduo', '多多影視', '電影 · 電視劇 · 動漫 · 綜藝');
  static const hanxiaoquan = SourceSite(
    'hanxiaoquan',
    '韓小圈',
    '韓劇 · 韓國電影 · 綜藝節目 · 動漫',
  );
  static const ikanbot = SourceSite('ikanbot', '愛看機器人', '電影 · 電視劇 · 動漫 · 綜藝');
  static const fourkvm = SourceSite('fourkvm', '4K影視', '電影 · 電視劇 · 動漫');
  static const kkys = SourceSite('kkys', '可可影視', '電影 · 連續劇 · 動漫 · 綜藝 · 短劇');
  static const xykk = SourceSite('xykk', '劇兔', '動漫 · 電影 · 電視劇 · 綜藝 · 短劇');
  // 2026-12-20 batch (Chen): general sources, default on like the
  // rest of primaryValues. Descriptions mirror each site's main
  // navigation; subcategories live in 排序與篩選.
  static const ppnix = SourceSite('ppnix', 'ppnix', '電影 · 電視劇');
  // 2026-12-21 (Chen): description mirrors the site navigation
  // order; 類型/地區/年份 live in 排序與篩選.
  static const gimyai = SourceSite(
    'gimyai',
    'gimyai劇迷',
    '電視劇 · 短劇 · 電影 · 動漫 · 綜藝 · 漫劇',
  );
  // 2026-12-21 (Chen): description mirrors the site navigation
  // order; 倫理片 is excluded (adult content on a general
  // source) and 類型/劇情/地區/年份/語言/排序 live in 排序與篩選.
  static const maple = SourceSite('maple', '楓林網', '電視劇 · 電影 · 綜藝 · 動漫');
  static const jable = SourceSite(
    'jable',
    'Jable',
    '分類 · 搜尋 · 播放（需人工驗證）',
    adult: true,
    contentKind: SourceContentKind.restricted,
  );
  static const nunuyy = SourceSite('nunuyy', '努努影院', '電影 · 電視劇 · 綜藝 · 動漫');
  static const chaoliu = SourceSite(
    'chaoliu',
    'chaoliu',
    '分類 · 搜尋 · 多畫質播放',
    adult: true,
    contentKind: SourceContentKind.restricted,
  );
  static const missav = SourceSite(
    'missav',
    'MissAV',
    '分類 · 搜尋 · 播放',
    adult: true,
    contentKind: SourceContentKind.restricted,
  );

  /// 預設開啟的一般片源；新片源不改變既有片源的身分與排序。
  static const primaryValues = [
    hongguo,
    hanxiaoquan,
    duoduo,
    ikanbot,
    fourkvm,
    kkys,
    xykk,
    nunuyy,
    ppnix,
    gimyai,
    maple,
  ];

  /// 進階片源：預設關閉，需通過管理員密碼驗證後才能管理。
  /// 站源 sheet 分組：進階片源依限制級短劇（黃果影片/黃果AI/野果/
  /// 劇果/禁果）與限制級（MissAV/ppp/madou/chaoliu/帝果）兩組排在下方。
  static const restrictedValues = [
    SourceSite(
      'huangju',
      '劇果',
      '熱門 · 最新 · 短劇分類',
      contentKind: SourceContentKind.restrictedShortDrama,
    ),
    SourceSite(
      'yeguo',
      '野果',
      '短劇分類 · 線上搜尋',
      contentKind: SourceContentKind.restrictedShortDrama,
    ),
    // 2026-12-24 (Chen): restricted short drama; chips are
    // 推薦/熱度 plus the site's top-navigation sections and the
    // filter-config tag groups live in 排序與篩選.
    SourceSite(
      'jinguo',
      '禁果',
      '推薦 · 熱度 · 短劇分類',
      contentKind: SourceContentKind.restrictedShortDrama,
    ),
    dsd,
    SourceSite(
      'huangguo-video',
      '黃果影片',
      '影片與劇集',
      contentKind: SourceContentKind.restrictedShortDrama,
    ),
    SourceSite(
      'huangguoai',
      '黃果 AI',
      'AI 短劇',
      contentKind: SourceContentKind.restrictedShortDrama,
    ),
    missav,
    SourceSite(
      'ppp',
      'ppp',
      '分類 · 搜尋 · 播放',
      adult: true,
      contentKind: SourceContentKind.restricted,
    ),
    SourceSite(
      'madou',
      'madou',
      '分類 · 搜尋 · 多線播放',
      adult: true,
      contentKind: SourceContentKind.restricted,
    ),
    chaoliu,
    jable,
    SourceSite(
      '7mmtv',
      '7MMTV',
      '分類 · 搜尋 · 播放',
      adult: true,
      contentKind: SourceContentKind.restricted,
    ),
    SourceSite(
      '123av',
      '123AV',
      '分類 · 搜尋 · 播放',
      adult: true,
      contentKind: SourceContentKind.restricted,
    ),
    SourceSite(
      'rou',
      'rou',
      '分類 · 搜尋 · 播放',
      adult: true,
      contentKind: SourceContentKind.restricted,
    ),
    // 2026-12-20 batch (Chen): native providers first, then the
    // human-verification WebView sources. All restricted,
    // admin-authorized, default off like the rest of this list.
    SourceSite(
      'xmorex',
      'XMOREX',
      '分類 · 搜尋 · 播放',
      adult: true,
      contentKind: SourceContentKind.restricted,
    ),
    SourceSite(
      'sex8zy',
      'sex8zy',
      '分類 · 搜尋 · 播放',
      adult: true,
      contentKind: SourceContentKind.restricted,
    ),
    SourceSite(
      'getav',
      'GetAV',
      '分類 · 搜尋 · 播放（需人工驗證）',
      adult: true,
      contentKind: SourceContentKind.restricted,
    ),
    SourceSite(
      '5lxtv',
      '5lxtv',
      '分類 · 搜尋 · 播放（需人工驗證）',
      adult: true,
      contentKind: SourceContentKind.restricted,
    ),
    SourceSite(
      'javrate',
      'javrate',
      '分類 · 搜尋 · 播放（需人工驗證）',
      adult: true,
      contentKind: SourceContentKind.restricted,
    ),
    SourceSite(
      'huaduys',
      'huaduys',
      '分類 · 搜尋 · 播放（需人工驗證）',
      adult: true,
      contentKind: SourceContentKind.restricted,
    ),
    SourceSite(
      'xo',
      'xo',
      '分類 · 搜尋 · 播放（需人工驗證）',
      adult: true,
      contentKind: SourceContentKind.restricted,
    ),
    // 2026-12-22 (Chen): native provider; only 全部/日本AV/
    // 國產 chip (2026-12-23), subcategories live in
    // 排序與篩選. Restricted, admin-
    // authorized, default off like the rest of this list.
    SourceSite(
      'shise',
      'shise',
      '分類 · 搜尋 · 播放',
      adult: true,
      contentKind: SourceContentKind.restricted,
    ),
  ];

  /// Retired providers remain recognizable for saved library records only.
  /// They are not available for new catalog browsing or source management.
  static const legacyValues = [
    SourceSite('cloudfront', '黃果舊版', '已停止提供新目錄；保留舊紀錄相容性'),
    // 黑桃全站付費牆不繞過；停用新目錄，
    // 僅保留舊紀錄的身分與名稱對照。
    SourceSite('heitao', '黑桃', '已停止提供新目錄；保留舊紀錄相容性'),
    // 鬼片站已失效（2026-12-17 實測列表/詳情為空殼頁），移除入口；
    // 僅保留舊收藏/歷史紀錄的身分與名稱對照。
    SourceSite('guipian', '鬼片', '已停止提供新目錄；保留舊紀錄相容性'),
    // 極速追劇站 TLS 後空回應、無 HTTP 回應（2026-12-18 雙網路實測），
    // 無法驗證播放，移除入口；僅保留舊收藏/歷史紀錄的身分與名稱對照。
    SourceSite('jisuzhuiju', '極速追劇', '已停止提供新目錄；保留舊紀錄相容性'),
    // 低端影視/廠長資源於 2026-12-20 依 Chen 指示直接刪除、不再修復；
    // 僅保留舊收藏/歷史紀錄的身分與名稱對照，開啟時正式回報已停止提供。
    SourceSite('ddys', '低端影視', '已停止提供新目錄；保留舊紀錄相容性'),
    SourceSite('4kcz', '廠長資源', '已停止提供新目錄；保留舊紀錄相容性'),
    // hsck123 （黃色倉庫舊入口，25img/26img) deleted outright
    // 2026-12-20 (Chen), and hsck (hsck.la) deleted outright
    // 2026-12-21 (Chen): neither appears in any list, search
    // aggregate or authorization entry and there is no mirror
    // fallback; identities retained so old favorites/history
    // resolve and formally report 已停止提供， like other
    // retired sources （蛋蛋魔法/低端影視/廠長資源）.
    SourceSite('hsck123', 'hsck123', '已停止提供新目錄；保留舊紀錄相容性'),
    SourceSite('hsck', 'hsck', '已停止提供新目錄；保留舊紀錄相容性'),
    // 蛋蛋魔法於 2026-12-20 依 Chen 指示直接刪除、不再修復；
    // 僅保留舊收藏/歷史紀錄的身分與名稱對照，開啟時正式回報已停止提供。
    SourceSite('ddmf', '蛋蛋魔法', '已停止提供新目錄；保留舊紀錄相容性'),
    // 好片嚴選於 2026-12-21 依 Chen 指示直接刪除、不再修復；
    // 僅保留舊收藏/歷史紀錄的身分與名稱對照，開啟時正式回報已停止提供。
    SourceSite('haopian', '好片嚴選', '已停止提供新目錄；保留舊紀錄相容性'),
    // SA影視於 2026-12-21 依 Chen 指示刪除：播放/海報無合法路徑
    // （海報為不可解的 .bnc、播放走混淆 API 不觸碰），不再修復；
    // 僅保留舊收藏/歷史紀錄的身分與名稱對照，開啟時正式回報已停止提供。
    SourceSite('sa', 'SA影視', '已停止提供新目錄；保留舊紀錄相容性'),
    // 劇場TV於 2026-12-21 依 Chen 指示直接刪除（速度慢）；
    // 僅保留舊收藏/歷史紀錄的身分與名稱對照，開啟時正式回報已停止提供。
    SourceSite('juchangtv', '劇場TV', '已停止提供新目錄；保留舊紀錄相容性'),
    // 123Kubo於 2026-12-22 依 Chen 指示整站刪除、不再修復；
    // 僅保留舊收藏/歷史紀錄的身分與名稱對照，開啟時正式回報已停止提供。
    SourceSite('123kubo', '123Kubo', '已停止提供新目錄；保留舊紀錄相容性'),
    // 黃豆於 2026-12-24 依 Chen 指示直接刪除、不再修復；
    // 僅保留舊收藏/歷史紀錄的身分與名稱對照，開啟時正式回報已停止提供。
    SourceSite('huangdou', '黃豆', '已停止提供新目錄；保留舊紀錄相容性'),
  ];
  static const currentValues = [...primaryValues, ...restrictedValues];
  static const knownValues = [...currentValues, ...legacyValues];
  static const allValues = knownValues;
  static const values = allSourcesEnabled ? currentValues : primaryValues;
  static bool isAvailable(String id) => values.any((site) => site.id == id);
  static bool isKnown(String id) => allValues.any((site) => site.id == id);
  static bool isLegacyRecordOnly(String id) =>
      legacyValues.any((site) => site.id == id);
  static bool isRestricted(String id) =>
      restrictedValues.any((site) => site.id == id);
  static const customDirect = SourceSite('custom-direct', '自訂直接串流', '管理員匯入清單');
  static SourceSite byId(String id) => id == customDirect.id
      ? customDirect
      : allValues.firstWhere((site) => site.id == id, orElse: () => hongguo);
}

/// Default source-list order (Chen 2026-12-26, 1.0.14): by display
/// name, digit-led first, then lowercase-led, then uppercase-led,
/// then Traditional Chinese （繁中） names. Within the digit/latin
/// classes names compare naturally (numeric chunks by value, so
/// 4K影視 before 123AV; gimyai劇迷 before ppnix). Chinese-led names
/// keep their registry order: there is no agreed stroke/zhuyin
/// collation to sort them by, and inventing codepoint order would
/// look random. This only seeds the default order; a user's saved
/// drag-reorder always wins, and category chips inside a source keep
/// the site's own order (untouched here).
int _sourceNameClass(String name) {
  if (name.isEmpty) return 3;
  final first = name.codeUnitAt(0);
  if (first >= 0x30 && first <= 0x39) return 0; // 0-9
  if (first >= 0x61 && first <= 0x7a) return 1; // a-z
  if (first >= 0x41 && first <= 0x5a) return 2; // A-Z
  return 3; // 繁中 and anything else
}

/// Natural comparison for digit/latin-led names: digit runs compare
/// by numeric value, other characters by code unit. A Chinese suffix
/// (gimyai劇迷） sorts after a latin character at the same position
/// so it never reorders against another latin prefix.
int _compareSourceNamesNatural(String a, String b) {
  var i = 0;
  var j = 0;
  bool isDigit(int c) => c >= 0x30 && c <= 0x39;
  while (i < a.length && j < b.length) {
    final ca = a.codeUnitAt(i);
    final cb = b.codeUnitAt(j);
    if (isDigit(ca) && isDigit(cb)) {
      var endA = i;
      while (endA < a.length && isDigit(a.codeUnitAt(endA))) {
        endA++;
      }
      var endB = j;
      while (endB < b.length && isDigit(b.codeUnitAt(endB))) {
        endB++;
      }
      final numA = int.parse(a.substring(i, endA));
      final numB = int.parse(b.substring(j, endB));
      if (numA != numB) return numA.compareTo(numB);
      i = endA;
      j = endB;
      continue;
    }
    if (ca != cb) {
      if (ca > 0x7f && cb <= 0x7f) return 1;
      if (cb > 0x7f && ca <= 0x7f) return -1;
      return ca.compareTo(cb);
    }
    i++;
    j++;
  }
  return (a.length - i).compareTo(b.length - j);
}

/// [sites] in default source-list order, stable for Chinese-led
/// names (registry order preserved).
List<SourceSite> sortedByDefaultSourceOrder(Iterable<SourceSite> sites) {
  final indexed = sites.toList().asMap().entries.toList();
  indexed.sort((a, b) {
    final classA = _sourceNameClass(a.value.name);
    final classB = _sourceNameClass(b.value.name);
    if (classA != classB) return classA.compareTo(classB);
    if (classA < 3) {
      final byName = _compareSourceNamesNatural(a.value.name, b.value.name);
      if (byName != 0) return byName;
    }
    return a.key.compareTo(b.key);
  });
  return [for (final entry in indexed) entry.value];
}

class SourceGroup {
  const SourceGroup(this.id, this.name, this.sources);
  final String id;
  final String name;
  final List<SourceSite> sources;

  static List<SourceGroup> fromSources(Iterable<SourceSite> sources) {
    final groups = <String, List<SourceSite>>{};
    for (final source in sources) {
      (groups[source.groupId] ??= []).add(source);
    }
    return [
      for (final group in groups.entries)
        SourceGroup(group.key, group.value.first.groupName, group.value),
    ];
  }
}

class CatalogCategory {
  const CatalogCategory(this.id, this.name, {this.local = false});
  static const all = CatalogCategory('', '全部');
  final String id;
  final String name;
  final bool local;
  factory CatalogCategory.fromJson(Map<String, dynamic> json) =>
      CatalogCategory(
        json['id'] as String? ?? '',
        json['name'] as String? ?? '全部',
      );
}

/// One remote sort/filter group offered by a source (kkys/fourkvm module
/// filters). Option ids are the site's own values, forwarded verbatim.
class CatalogFilterOption {
  const CatalogFilterOption(this.id, this.name);
  final String id;
  final String name;
  factory CatalogFilterOption.fromJson(Map<String, dynamic> json) =>
      CatalogFilterOption(
        json['id'] as String? ?? '',
        json['name'] as String? ?? '',
      );
}

class CatalogFilterGroup {
  const CatalogFilterGroup(this.id, this.name, this.options);
  final String id;
  final String name;
  final List<CatalogFilterOption> options;
  factory CatalogFilterGroup.fromJson(Map<String, dynamic> json) =>
      CatalogFilterGroup(
        json['id'] as String? ?? '',
        json['name'] as String? ?? '',
        [
          for (final row in json['options'] as List? ?? const [])
            CatalogFilterOption.fromJson(Map<String, dynamic>.from(row as Map)),
        ],
      );
}

int intValue(Object? value) =>
    value is num ? value.toInt() : int.tryParse('$value') ?? 0;

bool _isZeroMetric(String value) {
  var normalized = value.trim().replaceAll(RegExp(r'[,，\s]'), '');
  if (normalized.isEmpty) return true;

  // Provider data may append localized units to a bare numeric value.
  const suffixes = ['次播放', '播放量', '播放', '人次', '次', '人', '萬', '万', '億', '亿'];
  var changed = true;
  while (changed) {
    changed = false;
    for (final suffix in suffixes) {
      if (normalized.endsWith(suffix)) {
        normalized = normalized.substring(0, normalized.length - suffix.length);
        changed = true;
        break;
      }
    }
  }
  return double.tryParse(normalized) == 0;
}

/// Normalizes a stored drama category for display and local filtering:
/// free-form junk （影視/未分類） from manifest preset sources is dropped,
/// the removed 影集 label maps to the source's series category, and the
/// anime category reads 動漫 for the sources that use that wording.
/// Saved favorites/history and old catalog caches pass through here.
/// Site-logo / loading-placeholder artwork is not a poster (123AV
/// detail og:image is its logo). Such URLs must never be cached or
/// shown as a cover, and must never overwrite a real poster when
/// category copies merge. Logo matches as a path token so legit
/// names like catalogo.jpg stay usable.
bool isPlaceholderCoverUrl(String value) {
  final path = (Uri.tryParse(value.trim())?.path ?? value).toLowerCase();
  for (final marker in const [
    'placeholder',
    'no-image',
    'no_image',
    'noimage',
    'default-cover',
    'default_cover',
    'no-cover',
    'no_cover',
    'nocover',
    'loading',
    'spacer',
    'transparent',
  ]) {
    if (path.contains(marker)) return true;
  }
  for (final segment in path.split(RegExp(r'[/\-_.]'))) {
    if (segment == 'logo' || segment == 'favicon') return true;
  }
  // MacCMS mytheme lazyload artwork （楓林網 detail img src=
  // /template/mytheme/statics/img/load.jpg, real poster in
  // data-original): template-static load* files are the loading
  // placeholder, never a poster, and must not overwrite the real
  // catalog cover on merge. Scoped to template/static paths so a
  // real upload named load.jpg survives.
  if (RegExp(
    r'/(?:template|statics?|assets?)/.*/(?:load|loading)(?:[_-][a-z0-9]+)?\.(?:jpg|jpeg|png|webp|gif)$',
  ).hasMatch(path)) {
    return true;
  }
  return false;
}

/// A cached row that is a sort-window option or navigation
/// link, not a work (Chen #2972: javrate's AV女優選片 nav
/// link and actress profiles were harvested as cards and
/// could persist in favorites/history). Old caches normalize
/// away on load; a real work keeps its verified identity
/// shape (javrate `movie/detail/<uuid>.html`).
bool isSortOptionJunkDrama(String source, String title, String sourceId) {
  final id = sourceId.trim().toLowerCase().replaceAll(RegExp(r'^/+|/+$'), '');
  if (source == 'javrate') {
    const navTitles = {
      'av女優',
      'av女優選片',
      '全部av女優',
      '女優選片',
      'a片廠商',
      '分類找片',
      '最多人看',
      '官方電報群',
      '成人直播',
      '標籤找a片',
      '無碼a片',
      '日本a片',
      '國產av',
      '無碼破解',
      '最新更新',
      '中文字幕',
    };
    if (navTitles.contains(title.trim().toLowerCase())) return true;
    // Actress profiles (actor/detail/…), the 選片 index
    // (<code>/actor/list), category listings (menu/…,
    // movie/demosaic) and every other non-work identity from
    // the old harvest are junk rows.
    return id.isNotEmpty && !RegExp(r'^movie/detail/[^/]+\.html$').hasMatch(id);
  }
  if (source == 'xo') {
    // Category-index rows (categories/<slug>) and group
    // headings harvested as cards are not works.
    const groupTitles = {'按主題', '衣著', '身材', '交合', '玩法', '劇情', '角色', '地點', '雜項'};
    if (groupTitles.contains(title.trim())) return true;
    return id == 'categories' || id.startsWith('categories/');
  }
  return false;
}

String normalizedDramaCategory(String source, String category) {
  final compact = category.trim().replaceAll(RegExp(r'\s+'), '');
  // Rows whose category is the source name itself （站名） carry no
  // category: old restricted-source caches stored 7MMTV/123AV/…
  // there and it became a duplicate chip beside 全部.
  String compactId(String value) =>
      value.toLowerCase().replaceAll(RegExp(r'[\s\-_]'), '');
  if (compactId(compact) == compactId(source)) return '';
  // Restricted audit 2026-12-22 group A: Chinese station names
  // stored as row categories normalize away the same way.
  const stationNames = {
    'huangju': {'劇果', '剧果'},
    'yeguo': {'野果'},
    'jinguo': {'禁果', '禁果短劇', '禁果短剧'},
    'huangguo-video': {'黃果影片', '黄果影片'},
    'huangguoai': {'黃果AI', '黄果AI'},
    'dsd': {'帝果'},
  };
  if (stationNames[source]?.contains(compact) ?? false) return '';
  if (source == '123av') {
    // Chen 2026-12-20: 趨勢 (今天/本週/本月) deleted, 最近添加
    // renamed 最近加入, and 業餘/無碼 subcategories merge into
    // their big category — old cached rows normalize accordingly
    // and never resurrect the removed chips.
    if (const {'趨勢', '今天', '本週', '本月', '最新', '新發布'}.contains(compact)) {
      // 新發布 deleted 2026-12-21 (Chen); old rows normalize to
      // 全部 and never resurrect the chip.
      return '';
    }
    if (compact == '最近添加') return '最近加入';
    const amateurSubs = {
      'SIRO',
      'LUXU',
      '200GANA',
      'GANA',
      'PRESTIGE',
      'ORECO',
      'S-CUTE',
      'ARA',
      '390JAC',
    };
    if (amateurSubs.contains(compact.toUpperCase())) return '業餘';
    const uncensoredSubs = {
      'FC2',
      'HEYZO',
      '1PONDO',
      'CARIBBEANCOM',
      '10MUSUME',
      'PACOPACOMAMA',
      'TOKYOHOT',
      'TOKYO-HOT',
      'XXX-AV',
    };
    if (uncensoredSubs.contains(compact.toUpperCase())) return '無碼';
  }
  // XMOREX (Chen 2026-12-21): top level is only 最近更新/無碼/素人.
  // 日本AV/全部 rows normalize to 最近更新, the deleted 無碼流出
  // top chip and 無碼 subcategory rows to 無碼, and 素人
  // subcategory rows to 素人 — subcategories live in 排序與篩選
  // and must never become chips or work cards.
  if (source == 'xmorex') {
    if (const {'日本AV', '全部', '最近更新'}.contains(compact)) {
      return '最近更新';
    }
    if (const {
      '無碼流出',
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
    }.contains(compact)) {
      return '無碼';
    }
    if (const {
      'SIRO',
      'LUXU',
      'GANA',
      'PRESTIGEPREMIUM',
      'S-CUTE',
    }.contains(compact.toUpperCase())) {
      return '素人';
    }
  }
  // sex8zy subcategory rows normalize to their zone (Chen
  // 2026-12-21: subcategories live in 排序與篩選, never chips);
  // 小說專區 is not offered and normalizes away.
  if (source == 'sex8zy') {
    const sex8zyZones = {
      '日韓無碼': '視頻一區',
      '國產主播': '視頻一區',
      '日韓精品': '視頻一區',
      '歐美勁爆': '視頻一區',
      '自拍偷拍': '視頻一區',
      '倫理影片': '視頻一區',
      '成人黃劇': '視頻一區',
      '巨乳尤物': '視頻二區',
      '顏射系列': '視頻二區',
      '口交視頻': '視頻二區',
      '自慰系列': '視頻二區',
      '教師學生': '視頻二區',
      '群P換妻': '視頻二區',
      'AI換臉': '視頻二區',
      '中文字幕': '視頻三區',
      '人妻系列': '視頻三區',
      '制服誘惑': '視頻三區',
      '強姦亂倫': '視頻三區',
      'AV明星': '視頻三區',
      'SM重味': '視頻三區',
      'AV解說': '視頻三區',
      '吃瓜黑料': '視頻四區',
      '酒店探花': '視頻四區',
      '直播裸聊': '視頻四區',
      '反差母狗': '視頻四區',
      '顏值正義': '視頻四區',
      '熟女少婦': '視頻四區',
      '國產傳媒': '視頻四區',
      '野戰車震': '視頻五區',
      'SM調教': '視頻五區',
      '家庭亂倫': '視頻五區',
      '百合女同': '視頻五區',
      '學生空姐': '視頻五區',
      '擼管必看': '視頻五區',
      '偷情少婦': '視頻五區',
      '小說專區': '',
    };
    final zone = sex8zyZones[compact];
    if (zone != null) return zone;
  }
  // GetAV/5lxtv/javrate junk chips from old caches normalize away
  // (Chen 2026-12-20); 4K4K is GetAV's duplicated 4K label.
  if (source == 'getav' && compact.toUpperCase() == '4K4K') return '4K';
  const verificationJunkChips = {
    // GetAV (Chen 2026-12-21): only 有碼/無碼/AI去碼/字幕/4K are
    // categories; AI去碼 is real now, 熱門/中文字幕/英文字幕/新作/
    // 最新更新 and index/footer junk normalize away.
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
      '熱門',
      '中文字幕',
      '英文字幕',
      '新作',
      '最新更新',
    },
    // 5lxtv (Chen 2026-12-21): 最新 chip deleted; 短劇 rows map to
    // 成人短劇 below (same /ai-drama listing).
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
      // Sort tabs live in 排序與篩選 (audit C), never chips.
      '最新上架',
      '最多觀看',
    },
    'javrate': {'AV女優', 'A片廠商', '分類找片', '最多人看', '官方電報群', '成人直播', '標籤找A片'},
  };
  // xo (Chen 2026-12-23): the only statically known chip is
  // 最新上傳 （按主題 categories chip from the site harvest,
  // names unknown statically); the eight text-heading
  // groups and subcategory rows from old caches normalize
  // away, never resurrecting as chips.
  if (source == 'xo') {
    return compact == '最新上傳' ? compact : '';
  }
  if (source == '5lxtv' && compact == '短劇') return '成人短劇';
  if (verificationJunkChips[source]?.contains(compact) ?? false) {
    return '';
  }
  // Retired hsck/hsck123/SA影視/123Kubo/黃豆 rows carry no live
  // category; old cached rows must not resurrect a chip
  // (Chen 2026-12-21/22/24).
  if (source == 'hsck' ||
      source == 'hsck123' ||
      source == 'sa' ||
      source == 'juchangtv' ||
      source == 'huangdou' ||
      source == '123kubo') {
    return '';
  }
  // javrate (Chen 2026-12-21): only the six nav categories;
  // nav/tag labels stored by the junk-card build （AV女優/
  // 分類找片/最多人看/最新A片/中文字幕A片…) normalize away.
  if (source == 'javrate') {
    const javrateCategories = {
      '最新更新',
      '無碼A片',
      '日本A片',
      '國產AV',
      '中文字幕',
      '無碼破解',
      '',
    };
    return javrateCategories.contains(compact) ? compact : '';
  }
  // huaduys (Chen 2026-12-20): only 中文字幕/無字幕/國產/動漫/歐美；
  // simplified site names normalize to the traditional chip and
  // anything else from old caches disappears.
  if (source == 'huaduys') {
    const huaduysCategories = {
      '中文字幕': '中文字幕',
      '无字幕': '無字幕',
      '無字幕': '無字幕',
      '国产': '國產',
      '國產': '國產',
      '动漫': '動漫',
      '動漫': '動漫',
      '欧美': '歐美',
      '歐美': '歐美',
      '': '',
    };
    return huaduysCategories[compact] ?? '';
  }
  if (const {
        'duoduo',
        'kkys',
        'fourkvm',
        'jisuzhuiju',
        'xykk',
        'nunuyy',
      }.contains(source) &&
      const {'影視', '影视', '未分類', '未分类'}.contains(compact)) {
    return '';
  }
  if (compact == '影集' && source == 'kkys') return '連續劇';
  if (compact == '影集' && source == 'ikanbot') return '電視劇';
  if (const {
        'duoduo',
        'kkys',
        'fourkvm',
        'jisuzhuiju',
        'xykk',
        'nunuyy',
        'ikanbot',
        'ppnix',
        'gimyai',
        'maple',
      }.contains(source) &&
      const {'動畫', '动画', '動畫連載', '动画连载', '動漫連載', '动漫连载'}.contains(compact)) {
    return '動漫';
  }
  // maple subtype rows （陸劇/劇情片/日韓綜藝…) normalize to their
  // chip category; 倫理片 never chips on this general source.
  if (source == 'maple') {
    const mapleSubtypes = {
      '陸劇': '電視劇',
      '韓劇': '電視劇',
      '美劇': '電視劇',
      '台劇': '電視劇',
      '日劇': '電視劇',
      '港劇': '電視劇',
      '泰劇': '電視劇',
      '海外劇': '電視劇',
      '劇情片': '電影',
      '動作片': '電影',
      '科幻片': '電影',
      '喜劇片': '電影',
      '愛情片': '電影',
      '戰爭片': '電影',
      '恐怖片': '電影',
      '動畫片': '電影',
      '動漫片': '電影',
      '紀錄片': '電影',
      '日韓綜藝': '綜藝',
      '大陸綜藝': '綜藝',
      '歐美綜藝': '綜藝',
      '台港綜藝': '綜藝',
      '日韓動漫': '動漫',
      '國產動漫': '動漫',
      '歐美動漫': '動漫',
    };
    final parent = mapleSubtypes[compact];
    if (parent != null) return parent;
  }
  // gimyai subtype rows （陸劇/AI短劇/劇情片…) normalize to their
  // chip category; 動畫電影 is a 類型 name and stays a filter
  // option, never a chip (Chen 2026-12-21).
  if (source == 'gimyai') {
    const gimySubtypes = {
      '陸劇': '電視劇',
      '韓劇': '電視劇',
      '美劇': '電視劇',
      '日劇': '電視劇',
      '台劇': '電視劇',
      '港劇': '電視劇',
      '海外劇': '電視劇',
      '紀錄片': '電視劇',
      'AI短劇': '漫劇',
      'AI漫劇': '漫劇',
      '劇情片': '電影',
      '動作片': '電影',
      '科幻片': '電影',
      '喜劇片': '電影',
      '恐怖片': '電影',
      '愛情片': '電影',
      '戰爭片': '電影',
      '動畫電影': '電影',
    };
    final parent = gimySubtypes[compact];
    if (parent != null) return parent;
  }
  // Fixed native menus: only the site's main categories chip.
  const generalNewMenus = {
    'ppnix': {'電影', '電視劇', ''},
    'gimyai': {'電視劇', '短劇', '電影', '動漫', '綜藝', '漫劇', ''},
    'maple': {'電視劇', '電影', '綜藝', '動漫', ''},
  };
  final generalNewMenu = generalNewMenus[source];
  if (generalNewMenu != null && !generalNewMenu.contains(compact)) {
    return '';
  }
  return category;
}

/// A poster-badge label harvested as a title: a bare year, a year
/// fused with an episode fraction (ppnix 電視劇 cards showed
/// 「20268 / 30」 = 2026 + 8/30, Chen 2026-12-21), an episode
/// fraction/count alone, a year+score badge, or a bare numeric id.
/// Never a work title on ppnix, whose poster anchor carries only
/// these badges while the real title sits in the card heading.
bool isYearEpisodeBadgeTitle(String title) {
  final value = title.trim().replaceAll(RegExp(r'\s+'), ' ');
  if (value.isEmpty) return false;
  return RegExp(r'^(19|20)\d{2}$').hasMatch(value) ||
      RegExp(r'^(19|20)\d{2}\s*\d{1,4}\s*/\s*\d{1,4}$').hasMatch(value) ||
      RegExp(r'^\d{1,4}\s*/\s*\d{1,4}$').hasMatch(value) ||
      RegExp(r'^(19|20)\d{2}\s*(更新至|第)?\d{1,4}\s*集$').hasMatch(value) ||
      RegExp(r'^\d{1,4}\s*集$').hasMatch(value) ||
      RegExp(r'^(19|20)\d{2}\s*\d\.\d$').hasMatch(value) ||
      RegExp(r'^\d+$').hasMatch(value);
}

/// Cached-title normalization: ppnix rows saved by the badge-title
/// build carry 「20268 / 30」-style titles in favorites/history/
/// catalog cache. Clear a badge-only title (a fresh catalog row
/// with the real title then wins the merge) and strip a fused
/// year+episode prefix when a real title follows it. Other
/// sources keep their titles verbatim (a real work may be titled
/// with a year elsewhere).
/// Known wrong/alias site titles with a cited canonical name
/// (mirrors Go title_correction.go; evidence there). Exact
/// match only — a title merely containing an alias never
/// rewrites, and 訊號 alone corrects only in a TV category
/// (it is otherwise a disambiguation term).
const _knownTitleAliases = <String, List<String>>{
  '飢餓遊戲：黎明收割': [
    '飢餓遊戲收穫日出',
    '飢餓遊戲：收穫日出',
    '饥饿游戏：收获日出',
    '飢餓遊戲前傳：黎明反擊',
  ],
  '信號2': [
    '訊號2',
    '讯号2',
    '第二個訊號',
    '第二个讯号',
    '第二個信號',
    '第二个信号',
    '第二次訊號',
    '第二次信号',
    '信號第二季',
    '訊號第二季',
    '信号第二季',
    '讯号第二季',
  ],
};
const _knownTvTitleAliases = <String, List<String>>{
  '信號': ['訊號', 'Signal 訊號', 'Signal 讯号'],
};

/// Whether two titles name the same work through the known
/// alias table (canonical vs site alias, alias vs alias):
/// 《信號2》 card vs 《第二個訊號》 detail page is one work,
/// and identity checks must not reject it (Chen 2027-01-01:
/// gimyai 信號2 detail identity-mismatch). Exact names only.
bool knownTitleSameWork(String a, String b) {
  String norm(String v) => v.trim().replaceAll(RegExp(r'\s+'), ' ');
  final left = norm(a);
  final right = norm(b);
  if (left.isEmpty || right.isEmpty) return false;
  for (final entry in _knownTitleAliases.entries) {
    final names = {entry.key, ...entry.value};
    if (names.contains(left) && names.contains(right)) return true;
  }
  return false;
}

bool _titleCategoryIsTv(String category) => RegExp(
  r'電視劇|电视剧|連續劇|连续剧|影集|劇集|剧集|韓劇|韩剧|日劇|日剧|'
  r'陸劇|陆剧|台劇|台剧|港劇|港剧|美劇|美剧|英劇|英剧|中國劇|中国剧',
).hasMatch(category);

/// Canonical display title for an exact known alias, or ''
/// when the title needs no correction.
String knownTitleCorrection(String title, {String category = ''}) {
  final value = title.trim().replaceAll(RegExp(r'\s+'), ' ');
  for (final entry in _knownTitleAliases.entries) {
    if (entry.value.contains(value)) return entry.key;
  }
  if (_titleCategoryIsTv(category)) {
    for (final entry in _knownTvTitleAliases.entries) {
      if (entry.value.contains(value)) return entry.key;
    }
  }
  return '';
}

String normalizedDramaTitle(
  String source,
  String title, {
  String category = '',
}) {
  final value = title.trim().replaceAll(RegExp(r'\s+'), ' ');
  final corrected = knownTitleCorrection(value, category: category);
  if (corrected.isNotEmpty) return corrected;
  if (source != 'ppnix') return title;
  if (isYearEpisodeBadgeTitle(value)) return '';
  return value
      .replaceFirst(
        RegExp(r'^(19|20)\d{2}\s*\d{1,4}\s*/\s*\d{1,4}\s*(?=\D)'),
        '',
      )
      .trim();
}

String _originalTitleOf(Map<String, dynamic> json) {
  final stored = (json['originalTitle'] as String? ?? '').trim();
  if (stored.isNotEmpty) return stored;
  final raw = (json['title'] as String? ?? '').trim();
  final corrected = knownTitleCorrection(
    raw,
    category: json['category'] as String? ?? '',
  );
  return corrected.isNotEmpty && corrected != raw ? raw : '';
}

class Drama {
  const Drama({
    required this.id,
    required this.source,
    required this.title,
    this.originalTitle = '',
    this.sourceId = '',
    this.seriesGroupId = '',
    this.seriesSeasonNumber = 0,
    this.seriesSeasonUnit = '',
    this.description = '',
    this.cover = '',
    this.coverCandidates = const [],
    this.coverData = '',
    this.episodes = 0,
    this.episodesVerified = false,
    this.category = '',
    this.doubanId = '',
    this.imdbId = '',
    bool? vip,
    this.heat = '',
    this.views = '',
    this.score = '',
    this.onlineDate = '',
    this.tags = const [],
    this.releaseStatus = '',
    this.badge = '',
    this.durationSec = 0,
  }) : vipStatus = vip;
  final String id;
  final String source;
  final String sourceId;

  /// Stable provider identity shared by every season of a series.
  final String seriesGroupId;
  final int seriesSeasonNumber;
  final String seriesSeasonUnit;

  /// Stable identity for catalog items whose legacy JSON only has source + ID.
  String get stableId => id.isNotEmpty
      ? id
      : source.isNotEmpty && sourceId.isNotEmpty
      ? '$source:$sourceId'
      : '';
  final String title;

  /// Site-side name kept when [title] was corrected to the
  /// canonical work name; '' when no correction happened.
  final String originalTitle;
  final String description;
  final String cover;
  final List<String> coverCandidates;

  /// Poster bytes captured inside the verified WebView
  /// (base64 JPEG, GetAV site-hosted covers): the image the
  /// site itself rendered for this card, carried because a
  /// native re-download of the same address is challenged
  /// outside the WebView session/fingerprint (Chen iOS
  /// 2026-12-23 無碼海報依舊看不到）. Session-scoped only —
  /// never serialized to favorites/history/catalog cache.
  final String coverData;

  /// Cheap in-memory identity for [coverData] so a corrected
  /// capture never paints the previous capture's file.
  String get coverDataKey =>
      coverData.isEmpty ? '' : '${coverData.length}:${coverData.hashCode}';
  final int episodes;
  final bool episodesVerified;
  bool get canShowEpisodeCount =>
      episodes > 0 && (source != 'hongguo' || episodesVerified);

  /// Poster badge text: a status badge (4K/完結) must never mask a
  /// known episode count (Chen 2026-12-26: 4K影視只顯示4K). Duration
  /// badges on single-work sources stay duration-only.
  String get displayBadge {
    final value = badge.trim();
    if (!canShowEpisodeCount) return value;
    if (value.isEmpty) return '共 $episodes 集';
    if (RegExp(r'^[0-9]{1,3}:[0-9]{2}(:[0-9]{2})?$').hasMatch(value)) {
      return value;
    }
    if (value.contains('集') || value.contains('話') || value.contains('话')) {
      // A count badge naming a different total is stale.
      final stated = RegExp(r'([0-9]{1,4})\s*[集話话]').firstMatch(value);
      if (stated != null && int.parse(stated.group(1)!) != episodes) {
        return '共 $episodes 集';
      }
      return value;
    }
    if (value.toUpperCase() == 'VIP') return '共 $episodes 集';
    return '共 $episodes 集 · $value';
  }

  final String category;
  final String doubanId;
  final String imdbId;
  final bool? vipStatus;
  bool get vip => vipStatus == true;
  final String heat;
  final String views;
  final String score;

  /// Returns the playback count only when it contains a non-zero value.
  /// Older cache files may store this field as either a number or a string;
  /// [Drama.fromJson] normalizes both forms to text before this check.
  String get displayViews => _isZeroMetric(views) ? '' : views;

  final String onlineDate;
  final List<String> tags;
  final String releaseStatus;
  final String badge;

  /// Site-reported duration in seconds （劇果 durationSec);
  /// 0 when the source does not report one.
  final int durationSec;
  String get releaseLabel => switch (releaseStatus) {
    'finished' || 'completed' => '已完結',
    'ongoing' => '連載中',
    _ => '狀態未知',
  };

  factory Drama.fromJson(Map<String, dynamic> json) {
    var originalId = json['id'] as String? ?? '';
    var originalSource = json['source'] as String? ?? 'hongguo';
    // Stage-2 installs briefly stored the JS module under a separate
    // hongguo-js identity; it is the Hongguo source now, so saved
    // favorites/history migrate onto the hongguo identity.
    if (originalSource == 'hongguo-js') {
      originalSource = 'hongguo';
      if (originalId.startsWith('hongguo-js:')) {
        originalId = 'hongguo:${originalId.substring('hongguo-js:'.length)}';
      }
    }
    final originalSourceId = json['sourceId'] as String? ?? '';
    return Drama(
      id: originalId,
      source: originalSource,
      sourceId: originalSourceId,
      seriesGroupId: json['seriesGroupId'] as String? ?? '',
      seriesSeasonNumber: intValue(json['seriesSeasonNumber']),
      seriesSeasonUnit: json['seriesSeasonUnit'] as String? ?? '',
      title: normalizedDramaTitle(
        originalSource,
        json['title'] as String? ?? '短劇',
        category: json['category'] as String? ?? '',
      ),
      originalTitle: _originalTitleOf(json),
      description: json['description'] as String? ?? '',
      cover: isPlaceholderCoverUrl(json['cover'] as String? ?? '')
          ? ''
          : json['cover'] as String? ?? '',
      coverCandidates: (json['coverCandidates'] as List? ?? const [])
          .whereType<String>()
          .map((value) => value.trim())
          .where((value) => value.isNotEmpty && !isPlaceholderCoverUrl(value))
          .toSet()
          .toList(growable: false),
      episodes: intValue(json['episodes']),
      episodesVerified: json['episodesVerified'] == true,
      category: normalizedDramaCategory(
        originalSource,
        json['category'] as String? ?? '',
      ),
      doubanId: json['doubanId'] as String? ?? '',
      imdbId: json['imdbId'] as String? ?? '',
      vip: json['vip'] == true
          ? true
          : json['vip'] == false
          ? false
          : null,
      heat: json['heat']?.toString() ?? '',
      views: json['views']?.toString() ?? '',
      score: json['score']?.toString() ?? '',
      onlineDate: json['onlineDate'] as String? ?? '',
      tags: (json['tags'] as List? ?? const []).whereType<String>().toList(),
      releaseStatus: json['releaseStatus'] as String? ?? '',
      badge: json['badge'] as String? ?? '',
      durationSec: intValue(json['durationSec']),
    );
  }
  Map<String, dynamic> toJson() => {
    'metadataSchema': 1,
    'id': id,
    'source': source,
    'sourceId': sourceId,
    if (seriesGroupId.isNotEmpty) 'seriesGroupId': seriesGroupId,
    if (seriesSeasonNumber > 0) 'seriesSeasonNumber': seriesSeasonNumber,
    if (seriesSeasonUnit.isNotEmpty) 'seriesSeasonUnit': seriesSeasonUnit,
    'title': title,
    if (originalTitle.isNotEmpty) 'originalTitle': originalTitle,
    'description': description,
    'cover': cover,
    if (coverCandidates.isNotEmpty) 'coverCandidates': coverCandidates,
    'episodes': episodes,
    'episodesVerified': episodesVerified,
    'category': category,
    'doubanId': doubanId,
    if (imdbId.isNotEmpty) 'imdbId': imdbId,
    'vip': vipStatus,
    'heat': heat,
    'views': views,
    'score': score,
    'onlineDate': onlineDate,
    'tags': tags,
    'releaseStatus': releaseStatus,
    'badge': badge,
    if (durationSec > 0) 'durationSec': durationSec,
  };

  Drama withSeriesGroupId(String value) => Drama(
    id: id,
    source: source,
    sourceId: sourceId,
    seriesGroupId: value,
    seriesSeasonNumber: seriesSeasonNumber,
    seriesSeasonUnit: seriesSeasonUnit,
    title: title,
    originalTitle: originalTitle,
    description: description,
    cover: cover,
    coverCandidates: coverCandidates,
    coverData: coverData,
    episodes: episodes,
    episodesVerified: episodesVerified,
    category: category,
    doubanId: doubanId,
    imdbId: imdbId,
    vip: vipStatus,
    heat: heat,
    views: views,
    score: score,
    onlineDate: onlineDate,
    tags: tags,
    releaseStatus: releaseStatus,
    badge: badge,
    durationSec: durationSec,
  );

  Drama withSeriesIdentity({
    required String groupId,
    required int seasonNumber,
    required String seasonUnit,
    String? displayTitle,
  }) => Drama(
    id: id,
    source: source,
    sourceId: sourceId,
    seriesGroupId: groupId,
    seriesSeasonNumber: seasonNumber,
    seriesSeasonUnit: seasonUnit,
    title: displayTitle ?? title,
    originalTitle: originalTitle,
    description: description,
    cover: cover,
    coverCandidates: coverCandidates,
    coverData: coverData,
    episodes: episodes,
    episodesVerified: episodesVerified,
    category: category,
    doubanId: doubanId,
    imdbId: imdbId,
    vip: vipStatus,
    heat: heat,
    views: views,
    score: score,
    onlineDate: onlineDate,
    tags: tags,
    releaseStatus: releaseStatus,
    badge: badge,
    durationSec: durationSec,
  );

  /// Same drama with an authoritative episode count. A detail load
  /// that answered with zero playable episodes must clear a stale
  /// catalog count instead of showing a fake 共1集 (Chen,
  /// 2026-12-20: 網盤-only detail 左側共1集）.
  /// Same drama with a replacement cover. Detail enrichment
  /// that answers without a poster must not clear the catalog
  /// card's bound poster (empty detail cover is missing
  /// metadata, not a poster-binding drop).
  Drama withCover(String value) => Drama(
    id: id,
    source: source,
    sourceId: sourceId,
    seriesGroupId: seriesGroupId,
    seriesSeasonNumber: seriesSeasonNumber,
    seriesSeasonUnit: seriesSeasonUnit,
    title: title,
    originalTitle: originalTitle,
    description: description,
    cover: value,
    coverCandidates: coverCandidates,
    coverData: coverData,
    episodes: episodes,
    episodesVerified: episodesVerified,
    category: category,
    doubanId: doubanId,
    imdbId: imdbId,
    vip: vipStatus,
    heat: heat,
    views: views,
    score: score,
    onlineDate: onlineDate,
    tags: tags,
    releaseStatus: releaseStatus,
    badge: badge,
    durationSec: durationSec,
  );

  Drama withEpisodes(int value) => Drama(
    id: id,
    source: source,
    sourceId: sourceId,
    seriesGroupId: seriesGroupId,
    seriesSeasonNumber: seriesSeasonNumber,
    seriesSeasonUnit: seriesSeasonUnit,
    title: title,
    originalTitle: originalTitle,
    description: description,
    cover: cover,
    coverCandidates: coverCandidates,
    coverData: coverData,
    episodes: value,
    episodesVerified: episodesVerified,
    category: category,
    doubanId: doubanId,
    imdbId: imdbId,
    vip: vipStatus,
    heat: heat,
    views: views,
    score: score,
    onlineDate: onlineDate,
    tags: tags,
    releaseStatus: releaseStatus,
    badge: badge,
    durationSec: durationSec,
  );

  Drama merge(Drama fresh) {
    // An empty identity is not an identity: two identity-less
    // rows must never merge into one card (cross-work poster/
    // title splice).
    if (stableId.isEmpty ||
        fresh.stableId.isEmpty ||
        stableId != fresh.stableId) {
      return fresh;
    }
    const genericCategories = {
      '短劇',
      '真人劇',
      '漫劇',
      'AI劇',
      'AI 劇',
      'AI短劇',
      'AI 短劇',
      'AI漫劇',
      'AI 漫劇',
    };
    final currentCategory = normalizedDramaCategory(source, category);
    final freshCategory = normalizedDramaCategory(
      fresh.source.isEmpty ? source : fresh.source,
      fresh.category,
    );
    // Adult poster-bound sources (XMOREX/GetAV/5lxtv rule
    // generalized 2026-12-22): fresh cover is authoritative;
    // the previous cover/candidates never resurrect. An empty
    // fresh cover is poster binding dropping unprovable/
    // shared artwork — refilling from the persisted cache
    // undid the bind (#2985), for GetAV it served the
    // previous category's poster until a manual refresh
    // (#2986), and for 5lxtv it resurrected ranking-rail
    // posters onto the card (Chen #2993, 一卡一圖）.
    final xmorexAuthoritative =
        posterBoundSources.contains(
          fresh.source.isEmpty ? source : fresh.source,
        ) ||
        posterBoundSources.contains(source);
    final mergedCoverCandidates = <String>[];
    final seenCoverCandidates = <String>{};
    for (final candidate in [
      ...fresh.coverCandidates,
      if (!xmorexAuthoritative &&
          fresh.cover.isNotEmpty &&
          cover.isNotEmpty &&
          cover != fresh.cover)
        cover,
      if (!xmorexAuthoritative) ...coverCandidates,
    ]) {
      final normalized = candidate.trim();
      if (normalized.isNotEmpty &&
          !isPlaceholderCoverUrl(normalized) &&
          seenCoverCandidates.add(normalized)) {
        mergedCoverCandidates.add(normalized);
      }
    }
    // 楓林網： a multi-episode work is not a movie (Chen
    // 2026-12-22 《來自遠方》分類電影卻多集）. The catalog chip it
    // was opened from （電影） or a 劇情片 subtype must not label a
    // series as 電影 beside its episode list; single-episode
    // movies keep 電影.
    final mapleMultiEpisode =
        (fresh.source.isEmpty ? source : fresh.source) == 'maple' &&
        (fresh.episodes > 1 || (fresh.episodes == 0 && episodes > 1));
    final mergedCategory =
        freshCategory.isEmpty ||
            genericCategories.contains(freshCategory) &&
                currentCategory.isNotEmpty &&
                !genericCategories.contains(currentCategory)
        ? currentCategory
        : freshCategory;
    final freshIsIkanbotMovie =
        fresh.source == 'ikanbot' &&
        const {
          '電影',
          '电影',
          'movie',
          'film',
        }.contains(fresh.category.trim().toLowerCase());
    return Drama(
      id: id.isEmpty ? fresh.id : id,
      source: fresh.source.isEmpty ? source : fresh.source,
      sourceId: fresh.sourceId.isEmpty ? sourceId : fresh.sourceId,
      seriesGroupId: fresh.seriesGroupId.isEmpty
          ? seriesGroupId
          : fresh.seriesGroupId,
      seriesSeasonNumber: fresh.seriesSeasonNumber > 0
          ? fresh.seriesSeasonNumber
          : seriesSeasonNumber,
      seriesSeasonUnit: fresh.seriesSeasonUnit.isEmpty
          ? seriesSeasonUnit
          : fresh.seriesSeasonUnit,
      // A ppnix badge title (either side) never beats a real one:
      // the stale cache clears to empty and the fresh row wins.
      title:
          normalizedDramaTitle(
                fresh.source.isEmpty ? source : fresh.source,
                fresh.title,
              ).isEmpty ||
              fresh.title == '短劇'
          ? normalizedDramaTitle(source, title)
          : normalizedDramaTitle(
              fresh.source.isEmpty ? source : fresh.source,
              fresh.title,
            ),
      originalTitle: fresh.originalTitle.isNotEmpty
          ? fresh.originalTitle
          : originalTitle,
      description: fresh.description.isEmpty ? description : fresh.description,
      // A placeholder/logo copy (stale 全部 cache) must never
      // overwrite the real poster fetched under another category.
      // Authoritative fresh cover, except a placeholder/logo
      // copy is parser junk, not a binding drop: the same
      // work's real poster survives it (123AV logo). An empty
      // fresh cover still clears (binding drop) — except
      // sex8zy, whose catalog poster binds by the work id in
      // the thumb anchor, so a posterless detail answer is
      // missing metadata and the catalog poster survives
      // (Chen 2026-12-23: 目錄海報正常，進詳情頁海報消失；
      // mirrors mergeNativeDrama in the Go core).
      cover: xmorexAuthoritative
          ? (isPlaceholderCoverUrl(fresh.cover) ||
                    (fresh.cover.isEmpty &&
                        (fresh.source == 'sex8zy' ||
                            source == 'sex8zy' ||
                            fresh.source == 'madou' ||
                            source == 'madou'))
                ? (isPlaceholderCoverUrl(cover) ? '' : cover)
                : fresh.cover)
          : fresh.cover.isEmpty || isPlaceholderCoverUrl(fresh.cover)
          ? (isPlaceholderCoverUrl(cover) ? '' : cover)
          : fresh.cover,
      coverCandidates: mergedCoverCandidates,
      // WebView-captured poster bytes follow the same
      // authority rule as the cover address: a fresh bound
      // row's capture wins for poster-bound sources, never a
      // previous category's capture. A detail answer naming
      // the same bound cover but carrying no capture is
      // missing metadata, not a binding drop — the catalog
      // capture of that same poster survives it.
      coverData: fresh.coverData.isNotEmpty
          ? fresh.coverData
          : xmorexAuthoritative && fresh.cover.trim() != cover.trim()
          ? ''
          : coverData,
      // Older cached Ikanbot movie records may contain the number of
      // selectable tracks as an episode count. Clear that stale TV metadata.
      episodes: freshIsIkanbotMovie
          ? 1
          : fresh.episodes > 0
          ? fresh.episodes
          : episodes,
      episodesVerified: freshIsIkanbotMovie
          ? true
          : episodesVerified ||
                fresh.episodesVerified ||
                (fresh.episodes > 0 && fresh.source != 'hongguo'),
      category: mapleMultiEpisode && mergedCategory == '電影'
          ? '電視劇'
          : mergedCategory,
      doubanId: fresh.doubanId.isEmpty ? doubanId : fresh.doubanId,
      imdbId: fresh.imdbId.isEmpty ? imdbId : fresh.imdbId,
      vip: fresh.vipStatus ?? vipStatus,
      heat: fresh.heat.isEmpty ? heat : fresh.heat,
      views: fresh.views.isEmpty ? views : fresh.views,
      score: fresh.score.isEmpty ? score : fresh.score,
      onlineDate: fresh.onlineDate.isEmpty ? onlineDate : fresh.onlineDate,
      tags: fresh.tags.isEmpty ? tags : fresh.tags,
      releaseStatus:
          fresh.releaseStatus.isEmpty || fresh.releaseStatus == 'unknown'
          ? releaseStatus
          : fresh.releaseStatus,
      badge: fresh.badge.isEmpty ? badge : fresh.badge,
      durationSec: fresh.durationSec > 0 ? fresh.durationSec : durationSec,
    );
  }
}

class Episode {
  Episode(this.raw, int fallback)
    : id = raw['id'] as String? ?? '',
      title = raw['title'] as String? ?? '第$fallback集',
      number = intValue(raw['currentEpisode']) > 0
          ? intValue(raw['currentEpisode'])
          : fallback,
      vip = raw['vip'] == true,
      vertical = raw['vertical'] as bool?,
      playLine = raw['playLine'] as String? ?? '';
  final Map<String, dynamic> raw;
  final String id;
  final String title;
  final int number;
  final bool vip;
  final bool? vertical;
  final String playLine;
}

class DramaSeason {
  const DramaSeason({
    required this.drama,
    this.number = 0,
    this.label = '',
    this.subtitle = '',
    this.upcoming = false,
    this.playable = true,
  });

  final Drama drama;
  final int number;
  final String label;
  final String subtitle;
  final bool upcoming;
  final bool playable;

  factory DramaSeason.fromJson(Map<String, dynamic> json) => DramaSeason(
    drama: Drama.fromJson(Map<String, dynamic>.from(json['drama'] as Map)),
    number: intValue(json['number']),
    label: json['label'] as String? ?? '',
    subtitle: json['subtitle'] as String? ?? '',
    upcoming: json['upcoming'] == true,
    playable: json['playable'] == true,
  );
}

class DramaDetail {
  DramaDetail(this.drama, this.episodes, {this.warning = ''});
  final Drama drama;
  final List<Episode> episodes;
  final String warning;
  factory DramaDetail.fromJson(Map<String, dynamic> json) {
    final rows = json['chapters'] as List? ?? const [];
    return DramaDetail(
      Drama.fromJson(Map<String, dynamic>.from(json['drama'] as Map)),
      [
        for (var i = 0; i < rows.length; i++)
          Episode(Map<String, dynamic>.from(rows[i] as Map), i + 1),
      ],
      warning: json['warning'] as String? ?? '',
    );
  }
}

class CatalogPage {
  CatalogPage(
    this.items, {
    this.hasMore = false,
    this.warning = '',
    this.page = 1,
    this.fresh = false,
  });
  final List<Drama> items;
  final bool hasMore;
  final String warning;
  final int page;
  final bool fresh;
  factory CatalogPage.fromJson(Map<String, dynamic> json) => CatalogPage(
    [
      for (final row in json['items'] as List? ?? const [])
        Drama.fromJson(Map<String, dynamic>.from(row as Map)),
    ],
    hasMore: json['hasMore'] == true,
    warning: json['warning'] as String? ?? '',
    page: intValue(json['page']) > 0 ? intValue(json['page']) : 1,
    fresh: json['fresh'] == true,
  );
}

/// Sanitize native playback headers without granting new transport credentials.
/// Null and non-string values must not become literal HTTP header values.
Map<String, String> playbackMediaHeaders(Object? raw) {
  if (raw is! Map) return <String, String>{};
  final result = <String, String>{};
  final seen = <String>{};
  final validName = RegExp(r"^[!#$%&'*+.^_`|~0-9A-Za-z-]+$");
  final control = RegExp(r'[\x00-\x1f\x7f]');
  for (final entry in raw.entries) {
    final name = entry.key;
    final value = entry.value;
    if (name is! String || value is! String) continue;
    if (name.isEmpty || !validName.hasMatch(name) || control.hasMatch(name)) {
      continue;
    }
    if (value.trim().isEmpty || control.hasMatch(value)) continue;
    if (!seen.add(name.toLowerCase())) continue;
    result[name] = value;
  }
  return result;
}

/// Rebuild the complete demuxer option list for every native playback plan.
/// Only an existing native-provided hexadecimal key may enter this option;
/// plugin results are not a source of media authorization.
String playbackDemuxerOptions(PlaybackPlan plan) {
  final key = plan.decryptionKey;
  if (key.isNotEmpty &&
      (key.length > 128 ||
          key.length.isOdd ||
          !RegExp(r'^[0-9a-fA-F]+$').hasMatch(key) ||
          RegExp(r'[^0-9a-fA-F]').hasMatch(key))) {
    throw const FormatException('原生播放金鑰格式無效');
  }
  return [
    'seg_max_retry=3',
    'strict=experimental',
    'allowed_extensions=ALL',
    // Segment files disguised as .jpg (5lxtv) fail the HLS
    // extension check without this (verified 2026-12-20).
    'extension_picky=0',
    plan.local
        ? 'protocol_whitelist=[file,crypto,data]'
        : 'protocol_whitelist=[http,https,tcp,tls,crypto,data,file]',
    if (key.isNotEmpty) 'decryption_key=$key',
  ].join(',');
}

/// Fast first frame (Chen 2026-12-30: black screen for
/// seconds after pressing play): never hold the first frame
/// for a cache threshold, resume after an underrun without
/// the default 1s pause-wait, and bound lavf probing (the
/// default probesize/analyzeduration can chew through
/// several HLS segments before showing anything; 128KiB/1s
/// still identifies the usual AAC/H.264/H.265 shapes).
const playbackFastStartProperties = <String, String>{
  'cache-pause-initial': 'no',
  'cache-pause-wait': '0',
  'demuxer-lavf-probesize': '131072',
  'demuxer-lavf-analyzeduration': '1',
};

class PlaybackPlan {
  const PlaybackPlan({
    required this.url,
    this.headers = const {},
    this.decryptionKey = '',
    this.quality = 0,
    this.qualities = const [],
    this.session = '',
    this.prefetchedBytes = 0,
    this.expiresAt = 0,
    this.routeIndex = 0,
    this.routeCount = 1,
    this.routeLabel = '',
    this.local = false,
    this.fullEpisodeUnverified = false,
  });
  final String url;
  final Map<String, String> headers;
  final String decryptionKey;
  final int quality;
  final List<int> qualities;
  final String session;
  final int prefetchedBytes;
  final int expiresAt;
  final int routeIndex;
  final int routeCount;

  /// Site line name for the current route, when the source provides one.
  final String routeLabel;
  final bool local;
  final bool fullEpisodeUnverified;
  bool get hasAlternative => session.isNotEmpty && routeIndex + 1 < routeCount;
  factory PlaybackPlan.fromJson(Map<String, dynamic> json) => PlaybackPlan(
    url: json['url'] as String? ?? '',
    local: json['local'] == true,
    fullEpisodeUnverified: json['fullEpisodeUnverified'] == true,
    headers: playbackMediaHeaders(json['headers']),
    decryptionKey: json['decryptionKey'] as String? ?? '',
    quality: intValue(json['quality']),
    qualities: (json['qualities'] as List? ?? []).map(intValue).toSet().toList()
      ..sort((a, b) => b.compareTo(a)),
    session: json['session'] as String? ?? '',
    prefetchedBytes: intValue(json['prefetchedBytes']),
    expiresAt: intValue(json['expiresAt']),
    routeIndex: intValue(json['routeIndex']),
    routeCount: intValue(json['routeCount']) > 0
        ? intValue(json['routeCount'])
        : 1,
    routeLabel: json['routeLabel'] as String? ?? '',
  );
}

class WatchEntry {
  WatchEntry({
    required this.drama,
    required this.episode,
    required this.position,
    required this.duration,
    required this.updatedAt,
  });
  final Drama drama;
  final int episode;
  final double position;
  final double duration;
  final DateTime updatedAt;
  bool get finished => duration > 1 && position >= duration - 1;
  Map<String, dynamic> toJson() => {
    'drama': drama.toJson(),
    'episode': episode,
    'position': position,
    'duration': duration,
    'updatedAt': updatedAt.toIso8601String(),
  };
  factory WatchEntry.fromJson(Map<String, dynamic> json) => WatchEntry(
    drama: Drama.fromJson(Map<String, dynamic>.from(json['drama'] as Map)),
    episode: intValue(json['episode']),
    position: (json['position'] as num?)?.toDouble() ?? 0,
    duration: (json['duration'] as num?)?.toDouble() ?? 0,
    updatedAt:
        DateTime.tryParse(json['updatedAt'].toString()) ?? DateTime(2000),
  );
}

class DownloadJob {
  const DownloadJob({
    required this.id,
    required this.drama,
    required this.episode,
    required this.state,
    this.bytes = 0,
    this.total = 0,
    this.progress = 0,
    this.quality = 0,
    this.actualQuality = 0,
    this.error = '',
    this.created = 0,
    this.revision = 0,
    this.archived = false,
  });
  final int created;
  final int revision;
  final bool archived;
  final String id;
  final Drama drama;
  final Episode episode;
  final String state;
  final int bytes;
  final int total;
  final double progress;
  final int quality;
  final int actualQuality;
  final String error;
  bool get completed => state == 'completed';
  bool get active => state == 'queued' || state == 'downloading';
  bool get resumable => state == 'paused' || state == 'failed';
  String get stateLabel => switch (state) {
    'queued' => '等待下載',
    'downloading' => '正在下載',
    'paused' => '已暫停',
    'failed' => '下載失敗',
    'completed' => '已下載',
    'removing' => '正在取消',
    _ => '等待更新',
  };
  factory DownloadJob.fromJson(Map<String, dynamic> value) => DownloadJob(
    id: value['id'] as String? ?? '',
    drama: Drama.fromJson(Map<String, dynamic>.from(value['drama'] as Map)),
    episode: Episode(
      Map<String, dynamic>.from(value['chapter'] as Map),
      intValue(value['index']),
    ),
    state: value['state'] as String? ?? 'failed',
    bytes: intValue(value['bytes']),
    total: intValue(value['total']),
    progress: ((value['progress'] as num?)?.toDouble() ?? 0).clamp(0, 1),
    quality: intValue(value['quality']),
    actualQuality: intValue(value['actualQuality']),
    error: value['error'] as String? ?? '',
    created: intValue(value['created']),
    revision: intValue(value['revision']),
    archived: value['archived'] == true,
  );
}

List<Map<String, dynamic>> readJsonList(String? value) {
  try {
    return (jsonDecode(value ?? '[]') as List)
        .whereType<Map>()
        .map((row) => Map<String, dynamic>.from(row))
        .toList();
  } catch (_) {
    return [];
  }
}
