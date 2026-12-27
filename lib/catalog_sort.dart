import 'models.dart';
import 'ui_localization.dart';

enum CatalogSort {
  source('預設排序'),
  name('片名'),
  season('季數'),
  date('年份（由新到舊）'),
  heat('熱門程度'),
  views('播放次數'),
  popular('熱門'),
  latest('最新'),
  score('評分'),
  year('年份');

  const CatalogSort(this.label);
  final String label;
}

class CatalogView {
  const CatalogView({
    this.sort = CatalogSort.date,
    this.duoduoSort = CatalogSort.popular,
    this.release = '',
    this.allSources = false,
    this.remoteFilters = const {},
  });
  final CatalogSort sort;

  /// Duoduo's website ordering is independent from every other provider.
  /// Keep it separate so choosing 最新／評分／年份 never changes another
  /// source's own default sort.
  final CatalogSort duoduoSort;
  final String release;
  final bool allSources;

  /// Remote sort/filter selections for manifest preset sources, keyed
  /// 'source:groupId' -> site option id ('' or missing = default). Values
  /// are the site's own ids, validated host-side before forwarding.
  final Map<String, String> remoteFilters;

  Map<String, String> filtersFor(String source) => {
    for (final entry in remoteFilters.entries)
      if (entry.key.startsWith('$source:') && entry.value.isNotEmpty)
        entry.key.substring(source.length + 1): entry.value,
  };

  CatalogView withRemoteFilter(String source, String groupId, String value) {
    final next = {...remoteFilters};
    if (value.isEmpty) {
      next.remove('$source:$groupId');
    } else {
      next['$source:$groupId'] = value;
    }
    return copyWith(remoteFilters: next);
  }

  CatalogView withoutRemoteFilters(String source) => copyWith(
    remoteFilters: {
      for (final entry in remoteFilters.entries)
        if (!entry.key.startsWith('$source:')) entry.key: entry.value,
    },
  );

  /// Number of non-default 排序與篩選 conditions currently in
  /// effect for one catalog context (item 9 marker): a changed
  /// sort, a 連載狀態 pick, and each stored filter for
  /// [filterSource]. Other sources' stored filters never count —
  /// they do not affect the listing on screen. Duoduo's website
  /// sort defaults to 熱門； every other catalog defaults to
  /// 年份（由新到舊） (the stored CatalogView default).
  int activeConditionCount({
    String filterSource = '',
    bool duoduoCatalog = false,
  }) {
    var count = 0;
    if (duoduoCatalog
        ? duoduoSort != CatalogSort.popular
        : sort != CatalogSort.date) {
      count++;
    }
    if (!duoduoCatalog && release.isNotEmpty) count++;
    if (filterSource.isNotEmpty) count += filtersFor(filterSource).length;
    return count;
  }

  /// 「清除全部篩選」: back to the default sort, no 連載狀態，
  /// and no stored filters for [filterSource]. Other sources'
  /// filters and the 全部站源 selection are preserved.
  CatalogView clearedConditions({
    String filterSource = '',
    bool duoduoCatalog = false,
  }) {
    final next = filterSource.isEmpty
        ? this
        : withoutRemoteFilters(filterSource);
    // Duoduo panel views carry the website sort in [sort] too
    // (home copies duoduoSort into it), so reset both.
    return duoduoCatalog
        ? next.copyWith(
            sort: CatalogSort.popular,
            duoduoSort: CatalogSort.popular,
            release: '',
          )
        : next.copyWith(sort: CatalogSort.date, release: '');
  }

  /// Applies one panel pick. Subcategory groups of one source
  /// are mutually exclusive listings, not combinable dimensions:
  /// XMOREX 素人/無碼， 123AV 業餘/無碼， MissAV 無碼影片/亞洲AV/素人/類型， the sex8zy zone
  /// groups and the shise main-category groups each load a
  /// single subcategory catalog, so picking
  /// in one group clears the sibling groups — otherwise the
  /// earlier stored pick kept winning host-side precedence and
  /// the new pick silently changed nothing (audit B
  /// 2026-12-22). Combinable dimensions （類型/地區/年份/排序）
  /// are untouched.
  CatalogView withPanelFilter(String source, String groupId, String value) {
    const exclusiveGroups = {
      'xmorex': {'amateur-sub', 'uncensored-sub'},
      '123av': {'amateur-sub', 'uncensored-sub'},
      // MissAV 無碼影片/亞洲AV/素人 subcategories and 類型 each
      // load one listing (Chen 2026-12-22).
      'missav': {'uncensored-sub', 'asian-sub', 'amateur-sub', 'genre'},
    };
    final exclusive = exclusiveGroups[source];
    // sex8zy zones and shise main categories (Chen iOS
    // 2026-12-23) each own a sub-<n> group; shise's legacy
    // generic 'sub' pick is still cleared alongside them.
    final isSubcategoryGroup =
        (source == 'sex8zy' && groupId.startsWith('sub-')) ||
        (source == 'shise' &&
            (groupId == 'sub' || groupId.startsWith('sub-')));
    if ((exclusive == null || !exclusive.contains(groupId)) &&
        !isSubcategoryGroup) {
      return withRemoteFilter(source, groupId, value);
    }
    var next = this;
    for (final key in remoteFilters.keys.toList()) {
      if (!key.startsWith('$source:')) continue;
      final other = key.substring(source.length + 1);
      if (other == groupId) continue;
      if (isSubcategoryGroup
          ? other == 'sub' || other.startsWith('sub-')
          : exclusive!.contains(other)) {
        next = next.withRemoteFilter(source, other, '');
      }
    }
    return next.withRemoteFilter(source, groupId, value);
  }

  CatalogView copyWith({
    CatalogSort? sort,
    CatalogSort? duoduoSort,
    String? release,
    bool? allSources,
    Map<String, String>? remoteFilters,
  }) => CatalogView(
    sort: sort ?? this.sort,
    duoduoSort: duoduoSort ?? this.duoduoSort,
    release: release ?? this.release,
    allSources: allSources ?? this.allSources,
    remoteFilters: remoteFilters ?? this.remoteFilters,
  );

  Map<String, dynamic> toJson() => {
    'sort': sort.name,
    'duoduoSort': duoduoSort.name,
    'release': release,
    'allSources': allSources,
    if (remoteFilters.isNotEmpty) 'remoteFilters': remoteFilters,
  };

  factory CatalogView.fromJson(Map<String, dynamic> value) {
    final savedSort =
        CatalogSort.values
            .where((sort) => sort.name == value['sort'])
            .firstOrNull ??
        CatalogSort.date;
    const duoduoSorts = {
      CatalogSort.popular,
      CatalogSort.latest,
      CatalogSort.score,
      CatalogSort.year,
    };
    final hasSeparateDuoduoSort = value.containsKey('duoduoSort');
    final duoduoSort = switch (value['duoduoSort']) {
      'latest' => CatalogSort.latest,
      'score' => CatalogSort.score,
      'year' => CatalogSort.year,
      'popular' => CatalogSort.popular,
      _ => hasSeparateDuoduoSort || !duoduoSorts.contains(savedSort)
          ? CatalogSort.popular
          : savedSort,
    };
    final savedFilters = value['remoteFilters'];
    return CatalogView(
      // Migrate the previous global Duoduo sort out of the shared provider
      // preference. Other sources return to the normal year/source setting.
      sort: !hasSeparateDuoduoSort && duoduoSorts.contains(savedSort)
          ? CatalogSort.date
          : savedSort,
      duoduoSort: duoduoSort,
      release:
          {'', 'finished', 'ongoing', 'unknown'}.contains(value['release'])
          ? value['release'] as String
          : '',
      allSources: value['allSources'] == true,
      remoteFilters: savedFilters is Map
          ? {
              for (final entry in savedFilters.entries)
                if (entry.key is String &&
                    entry.value is String &&
                    (entry.value as String).isNotEmpty &&
                    (entry.key as String).length <= 80 &&
                    (entry.value as String).length <= 64)
                  entry.key as String: entry.value as String,
            }
          : const {},
    );
  }
}

String normalizedSearchText(String text) {
  final value = String.fromCharCodes(
    text.runes.map(
      (rune) => rune >= 0xff01 && rune <= 0xff5e ? rune - 0xfee0 : rune,
    ),
  );
  return value.toLowerCase().replaceAll(
    RegExp(r'[\s\u3000，。！？、：；·「」『』（）【】《》“”‘’.,!?:;\-_/()\[\]{}]+'),
    '',
  );
}

/// Normalized query terms for local filtering, computed once per
/// filter pass instead of once per row.
List<String> dramaQueryTerms(String query) => uiTraditional(query)
    .trim()
    .split(RegExp(r'\s+'))
    .map(normalizedSearchText)
    .where((word) => word.isNotEmpty)
    .toList(growable: false);

// Normalized title/description/tags per row identity. Local search
// filtering runs over every loaded row, and re-running the OpenCC
// conversion plus normalization per row per keystroke was a major
// typing-lag contributor; rows are immutable, so identity caching
// is exact (a merged row is a new object and recomputes).
final _dramaSearchFields = Expando<String>('dramaSearchFields');

String _searchFieldsOf(Drama drama) =>
    _dramaSearchFields[drama] ??= normalizedSearchText(
      '${uiTraditional(drama.title)} ${uiTraditional(drama.description)} '
      '${drama.tags.map(uiTraditional).join(' ')}',
    );

bool matchesDramaQuery(Drama drama, String query, {List<String>? terms}) {
  final fields = _searchFieldsOf(drama);
  return (terms ?? dramaQueryTerms(query)).every(fields.contains);
}

int? catalogYear(String value) {
  final match = RegExp(
    r'(?:^|[^\d])((?:19|20)\d{2})(?!\d)',
  ).firstMatch(value.trim());
  if (match == null) return null;
  final year = int.tryParse(match[1]!);
  if (year == null || year < 1900 || year > 2099) return null;
  return year;
}

double? catalogMetric(String text) {
  final cleaned = text.toLowerCase().replaceAll(RegExp(r'[,，\s]'), '');
  final match = RegExp(
    r'^(\d+(?:\.\d+)?)([億萬千wkmb]?)(?:\+)?(?:次播放|次觀看|人看過|熱度|播放|觀看|次)?\+?$',
  ).firstMatch(cleaned);
  if (match == null) return null;
  final number = double.tryParse(match[1]!);
  if (number == null || !number.isFinite) return null;
  return number *
      switch (match[2]) {
        '億' => 100000000,
        '萬' || 'w' => 10000,
        '千' || 'k' => 1000,
        'm' => 1000000,
        'b' => 1000000000,
        _ => 1,
      };
}

int _seasonNumber(String label) {
  final numeric = int.tryParse(label);
  if (numeric != null) return numeric;
  const digits = {
    '零': 0,
    '〇': 0,
    '一': 1,
    '二': 2,
    '兩': 2,
    '\u4e24': 2,
    '三': 3,
    '四': 4,
    '五': 5,
    '六': 6,
    '七': 7,
    '八': 8,
    '九': 9,
  };
  var number = 0;
  var digit = 0;
  for (final rune in label.runes) {
    final character = String.fromCharCode(rune);
    if (digits.containsKey(character)) {
      digit = digit * 10 + digits[character]!;
    } else {
      final multiplier = character == '百' ? 100 : 10;
      number += (digit == 0 ? 1 : digit) * multiplier;
      digit = 0;
    }
  }
  return number + digit;
}

String _naturalTitle(String title) =>
    normalizedSearchText(uiTraditional(title)).replaceAllMapped(
      RegExp(r'第([0-9零〇一二兩三四五六七八九十百]+)([季部])'),
      (match) => '第${_seasonNumber(match[1]!)}${match[2]}',
    );

List<String> _naturalTitleChunks(String title) => RegExp(r'\d+|\D+')
    .allMatches(_naturalTitle(title))
    .map((match) => match[0]!)
    .toList(growable: false);

int _naturalChunksCompare(List<String> a, List<String> b) {
  for (var index = 0; index < a.length && index < b.length; index++) {
    final numberA = int.tryParse(a[index]);
    final numberB = int.tryParse(b[index]);
    final comparison = numberA != null && numberB != null
        ? numberA.compareTo(numberB)
        : a[index].compareTo(b[index]);
    if (comparison != 0) return comparison;
  }
  return a.length.compareTo(b.length);
}

int naturalTitleCompare(String left, String right) =>
    _naturalChunksCompare(_naturalTitleChunks(left), _naturalTitleChunks(right));

int _descending(num? a, num? b) => a == null
    ? (b == null ? 0 : 1)
    : b == null
    ? -1
    : b.compareTo(a);


/// Sort options are offered only when the currently loaded source records
/// actually contain the metadata required to make that sort meaningful.
// Test-build trigger: combined-source sorting regression coverage.
Set<CatalogSort> availableCatalogSorts(
  Iterable<Drama> rows, {
  bool duoduoCatalog = false,
}) {
  final items = rows.toList(growable: false);
  // Use remote website sorting only when the selected source group is
  // exclusively Duoduo. Never infer this from the rows: a combined-source
  // category can temporarily contain only Duoduo results.
  if (duoduoCatalog) {
    return const {
      CatalogSort.popular,
      CatalogSort.latest,
      CatalogSort.score,
      CatalogSort.year,
    };
  }
  return {
    CatalogSort.source,
    CatalogSort.name,
    if (items.any(
      (drama) => RegExp(
        r'第[0-9零〇一二兩三四五六七八九十百]+[季部]',
      ).hasMatch(uiTraditional(drama.title)),
    ))
      CatalogSort.season,
    if (items.any((drama) => catalogYear(drama.onlineDate) != null))
      CatalogSort.date,
    if (items.any((drama) => catalogMetric(uiTraditional(drama.heat)) != null))
      CatalogSort.heat,
    if (items.any((drama) => catalogMetric(uiTraditional(drama.views)) != null))
      CatalogSort.views,
    if (items.any((drama) => double.tryParse(drama.score.trim()) != null))
      CatalogSort.score,
  };
}

bool hasCatalogReleaseStatus(Iterable<Drama> rows) => rows.any(
  (drama) => const {'finished', 'completed', 'ongoing', 'unknown'}
      .contains(drama.releaseStatus),
);

/// Avoid stale global filters hiding every item after changing providers.
CatalogView effectiveCatalogView(
  CatalogView requested,
  Iterable<Drama> rows, {
  CatalogSort fallbackSort = CatalogSort.source,
  bool duoduoCatalog = false,
}) {
  final items = rows.toList(growable: false);
  final sorts = availableCatalogSorts(
    items,
    duoduoCatalog: duoduoCatalog,
  );
  return requested.copyWith(
    sort: sorts.contains(requested.sort) ? requested.sort : fallbackSort,
    release: hasCatalogReleaseStatus(items) ? requested.release : '',
  );
}

/// The sort button must reflect the independent website sort selected for
/// Duoduo, not the shared provider sort used by other sources.
String catalogSortButtonTooltip(
  CatalogView requested,
  Iterable<Drama> rows, {
  required bool duoduoCatalog,
}) {
  final selected = duoduoCatalog
      ? requested.duoduoSort
      : effectiveCatalogView(
          requested,
          rows,
          duoduoCatalog: false,
        ).sort;
  return '排序：${selected.label}';
}

/// Local filter groups derived from loaded rows for native sources
/// whose site offers no usable remote filter (hanxiaoquan's sort/year
/// is behind a browser-verification wall, ikanbot has none, hongguo
/// keeps its 1.0.7 native category path; 黃果 AI sorts
/// remotely, so it derives no local groups). Long groups are not truncated:
/// the panel collapses them to the first 24 plus 展開全部. Groups appear only when the
/// loaded metadata actually carries the dimension: 年份 from the
/// online date, 類型 from tags. Selection lives in
/// CatalogView.remoteFilters keyed 'source:localYear'/'source:localTag'
/// and is applied locally in sortCatalog; it is never sent to the host.
List<CatalogFilterGroup> localFilterGroups(Iterable<Drama> input) {
  final rows = input.toList(growable: false);
  final years = <int>{};
  final tags = <String, int>{};
  for (final drama in rows) {
    final year = catalogYear(drama.onlineDate);
    if (year != null) years.add(year);
    for (final tag in drama.tags) {
      final value = tag.trim();
      if (value.isEmpty || value.length > 12 || catalogYear(value) != null) {
        continue;
      }
      tags[value] = (tags[value] ?? 0) + 1;
    }
  }
  final groups = <CatalogFilterGroup>[];
  final rowCount = rows.length;
  final frequentTags =
      tags.entries
          .where((entry) => entry.value >= 2 && entry.value < rowCount)
          .toList()
        ..sort((a, b) => b.value.compareTo(a.value));
  if (frequentTags.isNotEmpty) {
    groups.add(
      CatalogFilterGroup('localTag', '類型', [
        const CatalogFilterOption('', '全部'),
        for (final entry in frequentTags)
          CatalogFilterOption(entry.key, entry.key),
      ]),
    );
  }
  if (years.length >= 2) {
    final sorted = years.toList()..sort((a, b) => b.compareTo(a));
    groups.add(
      CatalogFilterGroup('localYear', '年份', [
        const CatalogFilterOption('', '全部'),
        for (final year in sorted)
          CatalogFilterOption('$year', '$year'),
      ]),
    );
  }
  return groups;
}

bool _matchesLocalFilters(Drama drama, CatalogView view) {
  final year = view.remoteFilters['${drama.source}:localYear'] ?? '';
  if (year.isNotEmpty && '${catalogYear(drama.onlineDate)}' != year) {
    return false;
  }
  final tag = view.remoteFilters['${drama.source}:localTag'] ?? '';
  if (tag.isNotEmpty && !drama.tags.any((value) => value.trim() == tag)) {
    return false;
  }
  return true;
}

List<Drama> sortCatalog(Iterable<Drama> rows, CatalogView view) {
  final items = rows.where((drama) {
    if (!_matchesLocalFilters(drama, view)) return false;
    if (view.release.isEmpty) return true;
    final release = drama.releaseStatus == 'completed'
        ? 'finished'
        : drama.releaseStatus;
    return view.release == 'unknown'
        ? release.isEmpty || release == 'unknown'
        : release == view.release;
  }).toList();
  if (view.sort == CatalogSort.source ||
      const {
        CatalogSort.popular,
        CatalogSort.latest,
        CatalogSort.year,
      }.contains(view.sort)) {
    // Duoduo returns these rankings from its own API; keep that source order.
    // 評分 sorts locally by score metadata (Duoduo rows carry none, so its
    // remote order is preserved by the stable tiebreak).
    return items;
  }
  final positions = {for (final entry in items.indexed) entry.$2.id: entry.$1};
  final metrics = <String, num?>{
    for (final drama in items)
      drama.id: switch (view.sort) {
        CatalogSort.heat => catalogMetric(uiTraditional(drama.heat)),
        CatalogSort.views => catalogMetric(uiTraditional(drama.views)),
        CatalogSort.score => double.tryParse(drama.score.trim()),
        CatalogSort.date => catalogYear(drama.onlineDate),
        _ => null,
      },
  };
  // Title keys are computed once per row, not once per comparison:
  // the comparator previously re-ran OpenCC conversion and
  // normalization O(n log n) times on every catalog recompute.
  final nameKeys = view.sort == CatalogSort.name
      ? {
          for (final drama in items)
            drama.id: normalizedSearchText(uiTraditional(drama.title)),
        }
      : const <String, String>{};
  final seasonKeys = view.sort == CatalogSort.season
      ? {
          for (final drama in items)
            drama.id: _naturalTitleChunks(drama.title),
        }
      : const <String, List<String>>{};
  items.sort((a, b) {
    final comparison = switch (view.sort) {
      CatalogSort.source => 0,
      CatalogSort.name => nameKeys[a.id]!.compareTo(nameKeys[b.id]!),
      CatalogSort.season => _naturalChunksCompare(
        seasonKeys[a.id]!,
        seasonKeys[b.id]!,
      ),
      _ => _descending(metrics[a.id], metrics[b.id]),
    };
    if (comparison != 0) return comparison;
    if (view.sort == CatalogSort.date) {
      final leftDate = DateTime.tryParse(a.onlineDate)?.millisecondsSinceEpoch;
      final rightDate = DateTime.tryParse(b.onlineDate)?.millisecondsSinceEpoch;
      final dateComparison = _descending(leftDate, rightDate);
      if (dateComparison != 0) return dateComparison;
    }
    return positions[a.id]!.compareTo(positions[b.id]!);
  });
  return items;
}
