import 'models.dart';
import 'ranking_models.dart';
import 'source_status.dart';

/// Pure Map-to-model adapter for the bundled pure_core JS module, which
/// is the Hongguo source itself (`hongguo`, 紅果). It never fabricates
/// data, never grants playback permission by itself, and never forwards a
/// module decryption key: playback uses only the native verified
/// `playbackPlan` produced by the Go core.
class PureCoreAdapter {
  static const sourceId = 'hongguo';
  static const feedCategoryId = '__feed';
  static const moduleId = 'hongguo';
  static const displayName = '紅果';

  static final _seriesId = RegExp(r'^[1-9][0-9]{9,29}$');
  static final _videoId = RegExp(r'^[1-9][0-9]{0,29}$');

  static bool isPureSource(String source) => source == sourceId;

  /// Extracts the series id from a Hongguo drama identity, or '' when the
  /// drama does not belong to this source. Legacy hongguo-js identities
  /// from stage-2 installs are accepted and treated as Hongguo.
  static String seriesIdOf(Drama drama) {
    if (drama.source != sourceId && drama.source != 'hongguo-js') return '';
    final candidate = drama.sourceId.isNotEmpty
        ? drama.sourceId
        : drama.id.startsWith('$sourceId:')
        ? drama.id.substring(sourceId.length + 1)
        : drama.id.startsWith('hongguo-js:')
        ? drama.id.substring('hongguo-js:'.length)
        : '';
    return _seriesId.hasMatch(candidate) ? candidate : '';
  }

  static String _text(Object? value, [int limit = 200]) {
    if (value is! String) return '';
    final clean = value.replaceAll(RegExp(r'[\x00-\x1f\x7f]'), ' ').trim();
    return clean.length <= limit ? clean : clean.substring(0, limit);
  }

  static int _number(Object? value, int max) {
    final parsed = value is num
        ? value.toInt()
        : int.tryParse(value?.toString() ?? '') ?? 0;
    return parsed >= 0 && parsed <= max ? parsed : 0;
  }

  static String _cover(Object? value) {
    final raw = _text(value, 2048);
    final uri = Uri.tryParse(raw);
    return uri != null &&
            uri.scheme == 'https' &&
            uri.host.isNotEmpty &&
            uri.userInfo.isEmpty &&
            !uri.hasFragment
        ? raw
        : '';
  }

  static List<Map> _rows(Map<String, dynamic> root, String key) {
    final list = root[key];
    if (list is! List || list.length > 500) {
      throw const FormatException('紅果目錄清單格式無效');
    }
    return list.whereType<Map>().toList(growable: false);
  }

  static Drama? _drama(Map row, {bool episodesVerified = false}) {
    final id = row['vod_id'];
    final title = _text(row['vod_name']);
    if (id is! String || !_seriesId.hasMatch(id) || title.isEmpty) return null;
    final status = _text(row['vod_release_status'], 24);
    final remarks = _text(row['vod_remarks'], 200);
    return Drama(
      id: '$sourceId:$id',
      source: sourceId,
      sourceId: id,
      title: title,
      description: _text(row['vod_content'], 4000),
      cover: _cover(row['vod_pic']),
      episodes: _number(row['vod_episodes'], 10000),
      // A catalog count is not a verified episode list; only detail sets it.
      episodesVerified: episodesVerified,
      category: _text(row['vod_category'], 80),
      // accessible_count is hard-coded 0 by the module and carries no VIP
      // information, so vip stays unknown rather than claiming free access.
      heat: _text(row['vod_heat'], 80).isNotEmpty
          ? _text(row['vod_heat'], 80)
          : remarks,
      views: _text(row['vod_views'], 80),
      onlineDate: _text(row['vod_year'], 32),
      tags: _text(row['vod_tag'], 500)
          .split(RegExp(r'[,，]'))
          .map((tag) => tag.trim())
          .where((tag) => tag.isNotEmpty)
          .take(20)
          .toList(growable: false),
      releaseStatus:
          const [
            'upcoming',
            'ongoing',
            'finished',
            'completed',
          ].contains(status)
          ? status
          : '',
    );
  }

  /// home() -> {class: [{type_id, type_name}], filters: {}}
  static List<CatalogCategory> categories(Map<String, dynamic> reply) {
    final rows = reply['class'];
    if (rows is! List || rows.length > 200) {
      throw const FormatException('紅果分類格式無效');
    }
    final present = <String>{
      for (final row in rows.whereType<Map>()) _text(row['type_id'], 200),
    };
    // 1.0.7 visible categories: 全部 / 真人劇 / 漫劇 / AI 劇, in that
    // order. The JS home class list also carries its own 全部 entry
    // (which duplicated the chip) and 新劇預約; neither is shown, and
    // no synthetic 推薦流 chip is inserted (home already has 推薦).
    const canonical = [
      CatalogCategory('app:discover:playlet', '真人劇'),
      CatalogCategory('app:discover:motion_comic', '漫劇'),
      CatalogCategory('app:discover:ai_playlet', 'AI 劇'),
    ];
    final result = <CatalogCategory>[
      CatalogCategory.all,
      for (final category in canonical)
        if (present.contains(category.id)) category,
    ];
    if (result.length == 1) {
      // Module class list changed shape: keep its entries (minus the
      // duplicated all/subscribe entries) instead of showing nothing.
      final seen = <String>{};
      for (final row in rows.whereType<Map>()) {
        final id = _text(row['type_id'], 200);
        final name = _text(row['type_name'], 80);
        if (id.isEmpty ||
            name.isEmpty ||
            id == 'app:discover:all' ||
            id == 'app:discover:subscribe' ||
            !seen.add(id)) {
          continue;
        }
        result.add(CatalogCategory(id, name));
      }
    }
    return result;
  }

  static CatalogPage catalog(Map<String, dynamic> reply, int page) {
    final seen = <String>{};
    final items = <Drama>[];
    for (final row in _rows(reply, 'list')) {
      final drama = _drama(row);
      if (drama != null && seen.add(drama.id)) items.add(drama);
    }
    final pageCount = _number(reply['pagecount'], 100000);
    final hasMore =
        items.isNotEmpty &&
        (reply['hasMore'] == true ||
            (reply['hasMore'] == null && pageCount > page));
    return CatalogPage(items, page: page, hasMore: hasMore);
  }

  static List<String> suggestions(Map<String, dynamic> reply) {
    final values = reply['items'];
    if (values is! List || values.length > 100) {
      throw const FormatException('紅果搜尋建議格式無效');
    }
    return values
        .map((value) => _text(value, 100))
        .where((value) => value.isNotEmpty)
        .toSet()
        .take(10)
        .toList(growable: false);
  }

  /// Strictly parses vod_play_url: `#` separates episodes, `$` separates the
  /// title from a player URL whose host/path/series/video ids must all match.
  /// Non-conforming episodes are dropped; nothing is invented for upcoming
  /// titles whose play URL is empty.
  static List<Episode> _episodes(Map row, String seriesId, String playLine) {
    final raw = row['vod_play_url'];
    if (raw is! String || raw.trim().isEmpty || raw.length > 262144) {
      return const [];
    }
    final episodes = <Episode>[];
    final seenVideos = <String>{};
    for (final part in raw.split('#')) {
      final separator = part.indexOf(r'$');
      if (separator <= 0) continue;
      final title = _text(part.substring(0, separator), 80);
      final url = part.substring(separator + 1).trim();
      final uri = Uri.tryParse(url);
      if (title.isEmpty ||
          uri == null ||
          uri.scheme != 'https' ||
          uri.host != 'hongguoduanju.com' ||
          uri.userInfo.isNotEmpty) {
        continue;
      }
      final segments = uri.pathSegments;
      if (segments.length != 3 ||
          segments[0] != 'player' ||
          segments[1] != seriesId ||
          !_videoId.hasMatch(segments[2]) ||
          !seenVideos.add(segments[2])) {
        continue;
      }
      final number = episodes.length + 1;
      episodes.add(
        Episode({
          'id': segments[2],
          'title': title,
          'currentEpisode': number,
          'playLine': playLine,
        }, number),
      );
      if (episodes.length >= 10000) break;
    }
    return episodes;
  }

  static DramaDetail detail(Map<String, dynamic> reply, Drama requested) {
    final seriesId = seriesIdOf(requested);
    for (final row in _rows(reply, 'list')) {
      final drama = _drama(row, episodesVerified: true);
      if (drama == null || drama.sourceId != seriesId) continue;
      final playLine = _text(row['vod_play_from'], 80);
      final episodes = _episodes(row, seriesId, playLine);
      final verified = Drama(
        id: drama.id,
        source: drama.source,
        sourceId: drama.sourceId,
        title: drama.title,
        description: drama.description.isEmpty
            ? requested.description
            : drama.description,
        cover: drama.cover.isEmpty ? requested.cover : drama.cover,
        episodes: episodes.isNotEmpty ? episodes.length : drama.episodes,
        // Only an actually parsed episode list verifies the count.
        episodesVerified: episodes.isNotEmpty,
        category: drama.category.isEmpty ? requested.category : drama.category,
        heat: drama.heat,
        views: drama.views,
        onlineDate: drama.onlineDate,
        tags: drama.tags.isEmpty ? requested.tags : drama.tags,
        releaseStatus: drama.releaseStatus,
      );
      return DramaDetail(verified, episodes);
    }
    throw const FormatException('紅果查無此作品');
  }

  /// Maps a native detail reply (drama/chapters) into the same
  /// DramaDetail shape the JS detail produces. Used only when the JS
  /// detail stage answers EMPTY_RESPONSE and the native stages
  /// (V5-signed App detail, SDK, official web) supplied the episodes.
  /// Episode identity is the bare numeric video id the JS play path
  /// requires, recovered from the native chapter's hongguo-cenc://
  /// URL or its hongguo series/video id; anything else is dropped,
  /// and a reply for another series or with no usable episode fails
  /// formally instead of showing a wrong or empty detail.
  static DramaDetail nativeDetail(Map<String, dynamic> reply, Drama requested) {
    final seriesId = seriesIdOf(requested);
    final dramaRow = reply['drama'];
    final chapterRows = reply['chapters'];
    if (seriesId.isEmpty || dramaRow is! Map || chapterRows is! List) {
      throw const FormatException('紅果原生詳情格式無效');
    }
    final native = Drama.fromJson(Map<String, dynamic>.from(dramaRow));
    if (native.source != sourceId ||
        (native.sourceId.isNotEmpty && native.sourceId != seriesId) ||
        (native.id.isNotEmpty && native.id != '$sourceId:$seriesId')) {
      throw const FormatException('紅果原生詳情作品不一致');
    }
    final episodes = <Episode>[];
    final seen = <String>{};
    for (final row in chapterRows.whereType<Map>()) {
      final videoUrl = _text(row['videoUrl'], 256);
      var videoId = videoUrl.startsWith('hongguo-cenc://')
          ? videoUrl.substring('hongguo-cenc://'.length)
          : '';
      if (!_videoId.hasMatch(videoId)) {
        final chapterId = _text(row['id'], 128);
        final prefix = '$sourceId:$seriesId:';
        videoId = chapterId.startsWith(prefix)
            ? chapterId.substring(prefix.length)
            : '';
      }
      if (!_videoId.hasMatch(videoId) || !seen.add(videoId)) continue;
      final number = _number(row['currentEpisode'], 10000);
      episodes.add(
        Episode({
          'id': videoId,
          'title': _text(row['title'], 80).isEmpty
              ? '第${number > 0 ? number : episodes.length + 1}集'
              : _text(row['title'], 80),
          'currentEpisode': number > 0 ? number : episodes.length + 1,
          'playLine': '官方直链',
          if (row['vertical'] is bool) 'vertical': row['vertical'],
        }, episodes.length + 1),
      );
      if (episodes.length >= 10000) break;
    }
    if (episodes.isEmpty) {
      throw const FormatException('紅果原生詳情未回傳分集');
    }
    episodes.sort((a, b) => a.number.compareTo(b.number));
    final drama = Drama(
      id: requested.id,
      source: sourceId,
      sourceId: seriesId,
      title: native.title.isEmpty ? requested.title : native.title,
      description: native.description.isEmpty
          ? requested.description
          : native.description,
      cover: native.cover.isEmpty ? requested.cover : native.cover,
      episodes: episodes.length,
      episodesVerified: true,
      category: native.category.isEmpty ? requested.category : native.category,
      heat: native.heat,
      views: native.views,
      onlineDate: native.onlineDate,
      tags: native.tags.isEmpty ? requested.tags : native.tags,
      releaseStatus: native.releaseStatus,
    );
    return DramaDetail(drama, episodes);
  }

  static List<DramaSeason> seasons(Map<String, dynamic> reply) {
    final seen = <String>{};
    final rows = <(Drama, int, Map)>[];
    for (final row in _rows(reply, 'list')) {
      final drama = _drama(row);
      final number = _number(row['season'], 200);
      if (drama == null || number == 0 || !seen.add(drama.id)) continue;
      rows.add((drama, number, row));
    }
    rows.sort((a, b) => a.$2.compareTo(b.$2));
    // Shared series identity so season favorites/history merge exactly
    // like the former built-in provider's records.
    final groupId = rows.isEmpty ? '' : rows.first.$1.sourceId;
    final result = <DramaSeason>[];
    for (final (base, number, row) in rows) {
      final drama = Drama(
        id: base.id,
        source: base.source,
        sourceId: base.sourceId,
        seriesGroupId: groupId,
        seriesSeasonNumber: number,
        title: base.title,
        description: base.description,
        cover: base.cover,
        episodes: base.episodes,
        episodesVerified: base.episodesVerified,
        category: base.category,
        heat: base.heat,
        views: base.views,
        onlineDate: base.onlineDate,
        tags: base.tags,
        releaseStatus: base.releaseStatus,
      );
      final upcoming = drama.releaseStatus == 'upcoming';
      result.add(
        DramaSeason(
          drama: drama,
          number: number,
          label: '第$number季',
          subtitle: _text(row['status'], 80),
          upcoming: upcoming,
          playable: row['playable'] == true && !upcoming,
        ),
      );
    }
    return result;
  }

  /// Playback comes only from the native verified plan. Top-level module
  /// url/header/decryptionKey fields are ignored even if present. The
  /// Hongguo stream is CENC-encrypted MP4: the verified plan's validated
  /// decryption key is kept inside the plan for the player demuxer
  /// (same internal channel as native plans), never displayed or logged.
  static PlaybackPlan playbackPlan(Map<String, dynamic> reply) {
    final plan = reply['playbackPlan'];
    if (plan is! Map) {
      throw const FormatException('紅果未回傳已驗證的播放計畫');
    }
    final parsed = PlaybackPlan.fromJson(Map<String, dynamic>.from(plan));
    if (parsed.url.trim().isEmpty) {
      throw const FormatException('紅果未回傳已驗證的播放計畫');
    }
    final key = parsed.decryptionKey.trim().toLowerCase();
    if (key.isNotEmpty && !RegExp(r'^[0-9a-f]{32}$').hasMatch(key)) {
      throw const FormatException('紅果播放解密金鑰格式無效');
    }
    return PlaybackPlan(
      url: parsed.url,
      headers: parsed.headers,
      decryptionKey: key,
      quality: parsed.quality,
      qualities: parsed.qualities,
      expiresAt: parsed.expiresAt,
    );
  }

  static final _boardId = RegExp(
    r'^hongguo-app:(all|human|comic_series_rank|ai_playlet):[a-z0-9_]{1,80}$',
  );

  /// rankingBoards() -> {items: [{id, name, description, source}]}
  static List<RankingBoard> rankingBoards(Map<String, dynamic> reply) {
    final seen = <String>{};
    final result = <RankingBoard>[];
    for (final row in _rows(reply, 'items')) {
      final id = row['id'];
      final name = _text(row['name'], 80);
      if (id is String &&
          _boardId.hasMatch(id) &&
          row['source'] == sourceId &&
          name.isNotEmpty &&
          seen.add(id)) {
        result.add(
          RankingBoard(
            id: id,
            source: sourceId,
            name: name,
            description: _text(row['description'], 200),
          ),
        );
      }
    }
    if (result.isEmpty) {
      // Every row was dropped (or none arrived): that is a formal module
      // failure, never a silent "no boards" empty state.
      throw const FormatException('紅果榜單清單格式無效');
    }
    return result;
  }

  /// rankings(board, page) -> {list: [vod rows with vod_rank/vod_metric]}
  static RankingPage rankings(Map<String, dynamic> reply, int page) {
    // Rank is the row identity: a repeated drama ID at another rank is
    // a distinct board row and must not shrink the board.
    final seen = <int>{};
    final items = <RankingItem>[];
    for (final row in _rows(reply, 'list')) {
      final drama = _drama(row);
      final rank = _number(row['vod_rank'], 100000);
      if (drama != null && rank > 0 && seen.add(rank)) {
        items.add(
          RankingItem(rank, drama, metric: _text(row['vod_metric'], 80)),
        );
      }
    }
    final pageCount = _number(reply['pagecount'], 100000);
    return RankingPage(
      items: items,
      page: page,
      hasMore:
          items.isNotEmpty &&
          (reply['hasMore'] == true ||
              (reply['hasMore'] == null && pageCount > page)),
      updatedText: _text(reply['updatedText'], 100),
    );
  }

  /// Maps module state to the existing source-status UI shape.
  static SourceStatus status(
    Map<String, dynamic>? module, {
    String operation = '',
    String error = '',
  }) {
    final enabled = module?['enabled'] == true;
    final conflict = module?['conflict'] == true;
    final moduleError = _text(module?['error'], 200);
    // Signing is supplied by the host out of the box and Hongguo is always
    // enabled; neither is a user-actionable state.
    final stage = conflict
        ? '模組版本衝突'
        : !enabled
        ? '模組未就緒'
        : '模組已啟用';
    return SourceStatus.fromJson({
      'source': sourceId,
      'operation': operation,
      'stage': stage,
      'error': error.isNotEmpty
          ? error
          : conflict
          ? '紅果模組版本衝突，請稍後重試'
          : moduleError,
      'health': {
        'state': enabled && !conflict && error.isEmpty ? 'ok' : 'failed',
        'sample': stage,
        'steps': [
          {
            'name': displayName,
            'state': enabled && !conflict ? 'ok' : 'failed',
            'message': stage,
          },
        ],
      },
    });
  }
}

/// Snapshot of the bundled pure module state used for preflight checks.
class PureCoreModuleStatus {
  const PureCoreModuleStatus({
    required this.present,
    required this.enabled,
    required this.signingConfigured,
    required this.conflict,
    this.signingSource = '',
    this.trusted = false,
    this.guestSessionPresent = false,
    this.accountSupported = false,
    this.name = PureCoreAdapter.displayName,
    this.version = '',
    this.error = '',
    this.raw,
  });

  final bool present;
  final bool enabled;
  final bool signingConfigured;

  /// Where the host got the signing configuration: 'builtin' (supplied by
  /// the host) or 'local' (device override). Empty on older replies. The
  /// signing values themselves are never exposed.
  final String signingSource;
  final bool conflict;
  final bool trusted;
  final bool guestSessionPresent;
  final bool accountSupported;
  final String name;
  final String version;
  final String error;
  final Map<String, dynamic>? raw;

  // Signing is host-supplied, so readiness does not gate on it; older
  // replies without signing fields stay compatible.
  bool get ready => present && enabled && !conflict;

  factory PureCoreModuleStatus.fromSourcesReply(Map<String, dynamic> reply) {
    final modules = reply['modules'];
    if (modules is List) {
      for (final row in modules.whereType<Map>()) {
        if (row['id'] != PureCoreAdapter.moduleId) continue;
        final map = Map<String, dynamic>.from(row);
        return PureCoreModuleStatus(
          present: true,
          enabled: map['enabled'] == true,
          signingConfigured: map['signingConfigured'] == true,
          signingSource: switch (map['signingSource']) {
            'builtin' => 'builtin',
            'local' => 'local',
            _ => '',
          },
          conflict: map['conflict'] == true,
          trusted: map['trusted'] == true,
          guestSessionPresent: map['guestSessionPresent'] == true,
          accountSupported: map['accountSupported'] == true,
          name: map['name'] as String? ?? PureCoreAdapter.displayName,
          version: map['version'] as String? ?? '',
          error: map['error'] as String? ?? '',
          raw: map,
        );
      }
    }
    return PureCoreModuleStatus(
      present: false,
      enabled: false,
      signingConfigured: false,
      conflict: false,
      error: reply['error'] as String? ?? '',
    );
  }
}
