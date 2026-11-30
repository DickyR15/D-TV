import 'dart:convert';

import 'models.dart';
import 'ranking_models.dart';

/// Converts only metadata from the CatPaw/CatVod contract. It never grants
/// playback permission or maps unverified media URLs into native chapters.
class HongguoJsCatalog {
  static final _id = RegExp(r'^[1-9][0-9]{9,29}$');
  static final _board = RegExp(r'^hongguo-app:(all|human|comic_series_rank|ai_playlet):[a-z0-9_]{1,80}$');

  static Map<String, dynamic> _object(String raw) {
    if (utf8.encode(raw).length > 256 * 1024) {
      throw const FormatException('紅果目錄回應超過上限');
    }
    final value = jsonDecode(raw);
    if (value is! Map<String, dynamic>) {
      throw const FormatException('紅果目錄資料格式無效');
    }
    return value;
  }

  static String _text(Object? value, [int limit = 200]) {
    if (value is! String) return '';
    final clean = value.replaceAll(RegExp(r'[\x00-\x1f\x7f]'), ' ').trim();
    return clean.length <= limit ? clean : clean.substring(0, limit);
  }

  static int _number(Object? value, int max) {
    final n = int.tryParse(value?.toString() ?? '') ?? 0;
    return n >= 0 && n <= max ? n : 0;
  }

  static String _cover(Object? value) {
    final raw = _text(value, 2048);
    final uri = Uri.tryParse(raw);
    return uri != null && uri.scheme == 'https' && uri.host.isNotEmpty &&
        uri.userInfo.isEmpty && !uri.hasFragment ? raw : '';
  }

  static Drama? _drama(Map row) {
    final id = row['vod_id'];
    final title = _text(row['vod_name']);
    if (id is! String || !_id.hasMatch(id) || title.isEmpty) return null;
    final status = _text(row['vod_release_status'], 24);
    return Drama(
      id: 'hongguo:$id', source: 'hongguo', sourceId: id, title: title,
      description: _text(row['vod_content'], 4000),
      cover: _cover(row['vod_pic']),
      episodes: _number(row['vod_episodes'], 10000),
      // A catalog count is not an independently verified episode list.
      episodesVerified: false,
      category: _text(row['vod_category'], 80),
      heat: _text(row['vod_heat'], 80),
      tags: _text(row['vod_tag'], 500).split(',').map((s) => s.trim())
          .where((s) => s.isNotEmpty).take(20).toList(growable: false),
      releaseStatus: const ['upcoming', 'ongoing', 'finished', 'completed'].contains(status) ? status : '',
    );
  }

  static List<Map> _rows(Map root, String key) {
    final list = root[key];
    if (list is! List || list.length > 500) {
      throw const FormatException('紅果目錄清單格式無效');
    }
    return list.whereType<Map>().toList(growable: false);
  }

  static bool _more(Map root, int page, bool hasRows) =>
      hasRows && (root['hasMore'] == true ||
          (root['hasMore'] == null && _number(root['pagecount'], 100000) > page));

  static CatalogPage catalog(String raw, int page) {
    final root = _object(raw);
    final seen = <String>{};
    final items = <Drama>[];
    for (final row in _rows(root, 'list')) {
      final drama = _drama(row);
      if (drama != null && seen.add(drama.id)) items.add(drama);
    }
    return CatalogPage(items, page: page, hasMore: _more(root, page, items.isNotEmpty));
  }

  static List<String> suggestions(String raw) {
    final root = _object(raw);
    final values = root['items'];
    if (values is! List || values.length > 100) {
      throw const FormatException('紅果搜尋建議格式無效');
    }
    return values.map((v) => _text(v, 100)).where((v) => v.isNotEmpty)
        .toSet().take(10).toList(growable: false);
  }

  static List<RankingBoard> boards(String raw) {
    final root = _object(raw);
    final seen = <String>{};
    final result = <RankingBoard>[];
    for (final row in _rows(root, 'items')) {
      final id = row['id'];
      final name = _text(row['name'], 80);
      if (id is String && _board.hasMatch(id) && row['source'] == 'hongguo' &&
          name.isNotEmpty && seen.add(id)) {
        result.add(RankingBoard(id: id, source: 'hongguo', name: name,
            description: _text(row['description'], 200)));
      }
    }
    return result;
  }

  static RankingPage rankings(String raw, int page) {
    final root = _object(raw);
    final seen = <String>{};
    final items = <RankingItem>[];
    for (final row in _rows(root, 'list')) {
      final drama = _drama(row);
      final rank = _number(row['vod_rank'], 100000);
      if (drama != null && rank > 0 && seen.add(drama.id)) {
        items.add(RankingItem(rank, drama, metric: _text(row['vod_metric'], 80)));
      }
    }
    return RankingPage(items: items, page: page,
        hasMore: _more(root, page, items.isNotEmpty),
        updatedText: _text(root['updatedText'], 100));
  }

  static List<DramaSeason> seasons(String raw) {
    final root = _object(raw);
    final seen = <String>{};
    final result = <DramaSeason>[];
    for (final row in _rows(root, 'list')) {
      final drama = _drama(row);
      final number = _number(row['season'], 200);
      if (drama == null || number == 0 || !seen.add(drama.id)) continue;
      final upcoming = drama.releaseStatus == 'upcoming';
      result.add(DramaSeason(drama: drama, number: number,
          label: '第$number季', subtitle: _text(row['status'], 80),
          upcoming: upcoming, playable: row['playable'] == true && !upcoming));
    }
    result.sort((a, b) => a.number.compareTo(b.number));
    return result;
  }

  /// Metadata only: do not adopt the JS vod_play_url or infer access from
  /// accessible_count. Native verified chapter IDs and VIP flags stay intact.
  static DramaDetail detailMetadata(String raw, DramaDetail verified) {
    final root = _object(raw);
    for (final row in _rows(root, 'list')) {
      final metadata = _drama(row);
      if (metadata == null || metadata.id != verified.drama.id ||
          verified.drama.source != 'hongguo') continue;
      final data = verified.drama.toJson();
      if (metadata.title.isNotEmpty) data['title'] = metadata.title;
      if (metadata.description.isNotEmpty) data['description'] = metadata.description;
      if (metadata.cover.isNotEmpty) data['cover'] = metadata.cover;
      return DramaDetail(Drama.fromJson(data), verified.episodes,
          warning: verified.warning);
    }
    return verified;
  }
}
