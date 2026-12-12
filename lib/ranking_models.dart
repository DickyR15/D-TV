import 'models.dart';

class RankingBoard {
  const RankingBoard({
    required this.id,
    required this.source,
    required this.name,
    this.description = '',
  });
  final String id;
  final String source;
  final String name;
  final String description;
  String get groupId => SourceSite.byId(source).groupId;
  static String sourceForID(String id) => id.startsWith('hongguo-app:')
      ? 'hongguo'
      : switch (id) {
          'hongguo-hot' ||
          'hongguo-real' ||
          'hongguo-comic' ||
          'hongguo-ai' => 'hongguo',
          'huangdou-all' ||
          'huangdou-mogai' ||
          'huangdou-search' ||
          'huangdou-favorite' ||
          'huangdou-finish' => 'huangdou',
          'huangguo-hot' ||
          'huangguo-recommend' ||
          'huangguo-potential' => 'huangguoai',
          'huangju-hot' || 'huangju-new' => 'huangju',
          'yeguo-recommend' => 'yeguo',
          'dsd-catalog' => 'dsd',
          _ => '',
        };

  /// Legacy native Hongguo board ids (home tabs / deep links) and the JS
  /// module board group each maps onto. Shared by the rankings UI and the
  /// core bridge so a legacy id is never sent to the JS module as-is.
  static const legacyHongguoGroups = <String, String>{
    'hongguo-hot': 'all',
    'hongguo-real': 'human',
    'hongguo-ai': 'ai_playlet',
    'hongguo-comic': 'comic_series_rank',
  };

  static bool isLegacyHongguoBoard(String id) =>
      legacyHongguoGroups.containsKey(id);

  /// Resolves a legacy Hongguo board id to the JS module board for its
  /// group. The legacy entries are the official 熱播榜 (1.0.7 native
  /// hot-drama boards), whose JS slugs contain `hot_play`
  /// (ranklist_hot_play_sc / human_hot_play / ai_playlet_hot_play /
  /// comic_series_hot_play). The similarly named `*_hot_sc` boards are
  /// the official 推薦榜 and must not be selected here. Falls back to a
  /// `*_hot_sc` slug, then the first board of the group.
  static RankingBoard? resolveLegacyHongguoBoard(
    String legacyId,
    Iterable<RankingBoard> boards,
  ) {
    final group = legacyHongguoGroups[legacyId];
    if (group == null) return null;
    final prefix = 'hongguo-app:$group:';
    final candidates = boards
        .where((board) => board.id.startsWith(prefix))
        .toList(growable: false);
    if (candidates.isEmpty) return null;
    String slug(RankingBoard board) => board.id.substring(prefix.length);
    for (final board in candidates) {
      if (slug(board).contains('hot_play')) return board;
    }
    for (final board in candidates) {
      if (slug(board).endsWith('_hot_sc')) return board;
    }
    return candidates.first;
  }

  factory RankingBoard.fromJson(Map<String, dynamic> json) => RankingBoard(
    id: json['id'] as String? ?? '',
    source:
        json['source'] as String? ?? sourceForID(json['id'] as String? ?? ''),
    name: json['name'] as String? ?? '',
    description: json['description'] as String? ?? '',
  );
}

class RankingItem {
  const RankingItem(this.rank, this.drama, {this.metric = ''});
  final int rank;
  final Drama drama;
  final String metric;
  factory RankingItem.fromJson(Map<String, dynamic> json) => RankingItem(
    intValue(json['rank']),
    Drama.fromJson(Map<String, dynamic>.from(json['drama'] as Map)),
    metric: json['metric'] as String? ?? '',
  );
}

class RankingPage {
  const RankingPage({
    required this.items,
    this.page = 1,
    this.hasMore = false,
    this.warning = '',
    this.updatedText = '',
    this.stale = false,
  });
  final List<RankingItem> items;
  final int page;
  final bool hasMore;
  final String warning;
  final String updatedText;
  final bool stale;
  factory RankingPage.fromJson(Map<String, dynamic> json) => RankingPage(
    items: [
      for (final row in json['items'] as List? ?? [])
        RankingItem.fromJson(Map<String, dynamic>.from(row as Map)),
    ],
    page: intValue(json['page']),
    hasMore: json['hasMore'] == true,
    warning: json['warning'] as String? ?? '',
    updatedText: json['updatedText'] as String? ?? '',
    stale: json['stale'] == true,
  );
}
