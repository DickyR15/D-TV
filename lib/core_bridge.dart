import 'dart:async';
import 'dart:convert';
import 'dart:ffi';
import 'dart:io';
import 'dart:isolate';

import 'package:ffi/ffi.dart';
import 'package:flutter/services.dart';
import 'package:path/path.dart' as path;
import 'package:path_provider/path_provider.dart';

import 'models.dart';
import 'playback_sustained_buffering.dart';
import 'background_downloads.dart';
import 'local_store.dart';
import 'app_build.dart';
import 'source_status.dart';
import 'ranking_models.dart';
import 'hongguo_manifest_module.dart';
import 'cover_decoder.dart';
import 'catalog_updates.dart';
import 'download_collections.dart';
import 'resource_settings.dart';
import 'diary_service.dart';
import 'ranking_search_cache.dart';
import 'private_module_credentials.dart';
import 'pure_core_adapter.dart';
import 'tmdb_cast.dart';
import 'ui_localization.dart';

typedef _NativeRequest = Pointer<Utf8> Function(Pointer<Utf8>);
typedef _DartRequest = Pointer<Utf8> Function(Pointer<Utf8>);
typedef _NativeFree = Void Function(Pointer<Utf8>);
typedef _DartFree = void Function(Pointer<Utf8>);

String _nativeRequest(String body) {
  final DynamicLibrary library;
  if (Platform.isAndroid) {
    library = DynamicLibrary.open('libduanju_core.so');
  } else if (Platform.isWindows) {
    library = DynamicLibrary.open(
      path.join(path.dirname(Platform.resolvedExecutable), 'duanju_core.dll'),
    );
  } else if (Platform.isIOS) {
    library = DynamicLibrary.process();
  } else if (Platform.isMacOS) {
    final frameworkLibrary = path.normalize(
      path.join(
        path.dirname(Platform.resolvedExecutable),
        '..',
        'Frameworks',
        'libduanju_core.dylib',
      ),
    );
    library = DynamicLibrary.open(frameworkLibrary);
  } else {
    throw UnsupportedError('目前平台尚未載入本機共用核心');
  }
  final request = library.lookupFunction<_NativeRequest, _DartRequest>(
    'DuanjuRequest',
  );
  final free = library.lookupFunction<_NativeFree, _DartFree>('DuanjuFree');
  final input = body.toNativeUtf8();
  Pointer<Utf8> output = nullptr;
  try {
    output = request(input);
    if (output == nullptr) {
      throw StateError('本機核心沒有傳回結果');
    }
    return output.toDartString();
  } finally {
    malloc.free(input);
    if (output != nullptr) {
      free(output);
    }
  }
}

// Background diagnostics must not consume Red Fruit playback requests.
String automaticSourceCheckOperation(String source) =>
    source == 'hongguo' ? 'checkCatalog' : 'check';

bool supportsNativeSeriesSeasons(String source) =>
    source == 'hongguo' ||
    source == 'duoduo' ||
    source == 'hanxiaoquan' ||
    source == 'ikanbot' ||
    source == 'fourkvm' ||
    source == 'kkys' ||
    source == 'xykk' ||
    source == 'nunuyy' ||
    source == 'ppnix' ||
    source == 'gimyai' ||
    source == 'maple';

class AppFailure implements Exception {
  AppFailure(String message, {this.code = ''})
    : message = uiTraditional(message);
  final String message;
  final String code;
  @override
  String toString() => message;
}

abstract class AppRepository {
  Future<Map<String, dynamic>> lan(
    String command,
    Map<String, dynamic> payload,
  ) async => throw AppFailure('目前環境不支援裝置互聯');
  Future<Map<String, dynamic>> cast(
    String command, {
    String device = '',
    Drama? drama,
    Episode? episode,
    int quality = 0,
    int startMs = 0,
  }) async => throw AppFailure('目前環境不支援 DLNA 投屏');
  Future<PlaybackPlan?> prepareHandoff(
    Drama drama,
    Episode episode, {
    int quality = 0,
  }) => preload(drama, episode, quality: quality);
  Future<void> cancelHandoff() async {}
  Future<ResourceSettings> resourceSettings() async => const ResourceSettings();
  Future<ResourceSettings> saveResourceSettings(
    ResourceSettings settings,
  ) async => throw AppFailure('目前環境不支援資源設定');
  Future<Map<String, dynamic>> testResourceConnection() async =>
      throw AppFailure('目前環境不支援連線測試');
  Future<Map<String, dynamic>> setVerificationSession({
    required String source,
    required String cookieHeader,
    required String userAgent,
  }) async => throw AppFailure('目前環境不支援人工驗證 session');
  Future<Map<String, dynamic>> verificationProbe(String source) async =>
      throw AppFailure('目前環境不支援人工驗證測試');
  Future<Map<String, dynamic>> verificationStatus(String source) async =>
      throw AppFailure('目前環境不支援人工驗證狀態');
  Future<Map<String, dynamic>> clearVerificationSession(String source) async =>
      throw AppFailure('目前環境不支援清除人工驗證 session');
  Future<void> clearSourceCache() async => throw AppFailure('目前環境不支援清除站源快取');
  Future<void> deleteAllData() async => throw AppFailure('目前環境不支援刪除全部資料');
  final catalogUpdates = CatalogUpdates();
  Future<void> cancelPreload() async {}

  /// Null means the current repository can attempt foreground preloading.
  /// Verification-walled sources resolve playback inside the in-app
  /// WebView only; a core preload would fail against the verification
  /// wall (Chen 2026-12-20 log) and must not be attempted.
  String? preloadUnavailableReason(Drama drama) =>
      const {
        'jable',
        'ppnix',
        'gimyai',
        'huangguo-video',
        'getav',
        '5lxtv',
        'javrate',
        'huaduys',
        'xo',
      }.contains(drama.source)
      ? '人工驗證站源在內置瀏覽器解析，不預載'
      : null;
  Future<PlaybackPlan?> preload(
    Drama drama,
    Episode episode, {
    int quality = 0,
    bool online = false,
  }) async => null;
  Future<void> cancelCatalog() async {}

  /// Flush coalesced catalog-cache writes (important
  /// transitions: round complete, app backgrounded).
  Future<void> flushCatalogCache() async {}
  Future<void> cancelSuggestions() async {}
  Future<void> cancelRecommendations() async {}
  Future<bool> hongguoDevices({bool register = false}) async => true;
  Future<Drama?> supplementMetadata(Drama drama) async => null;

  /// TMDB main cast for the detail page. Empty means "no cast row":
  /// unconfigured credential, no match, or an ineligible source. The
  /// API credential stays in the native core; Dart only sees display
  /// data. Failures must never block detail or playback.
  Future<CastResult> tmdbCast(Drama drama) async => CastResult.empty;

  /// Episode counts proven from detail for catalog cards whose
  /// site row states none (ppnix WebView catalog first paint:
  /// TV cards are mostly year-only). Keys are core source ids
  /// (tv/…); unknown counts are absent, never fabricated.
  /// Empty by default so fixtures and older cores simply keep
  /// the card's own badge.
  Future<Map<String, int>> catalogEpisodeCounts(
    String source,
    List<String> sourceIds,
  ) async => const {};
  Future<Drama> followCheck(Drama drama) async => (await detail(drama)).drama;
  Future<CatalogPage> recommendations(
    String genre, {
    bool more = false,
    bool force = false,
  }) async => throw AppFailure('目前環境不支援紅果推薦');
  Future<List<RankingBoard>> rankingBoards() async => const [];
  Future<RankingPage> rankings(
    String board, {
    int page = 1,
    bool force = false,
  }) async => throw AppFailure('目前環境不支援榜單');
  Future<RankingPage?> cachedRankingTop100(String board) async => null;
  Future<List<CatalogCategory>> categories(
    String source, {
    bool force = false,
  }) async => const [CatalogCategory.all];
  bool get supportsSourceManagement => false;
  Future<SourceStatus> sourceStatus(String source) async =>
      SourceStatus.fromJson({'source': source});
  Future<SourceStatus> startSourceJob(
    String source,
    String operation, {
    Drama? drama,
  }) async => throw AppFailure('目前環境不支援站源管理');
  Future<SourceStatus> startAutomaticSourceCheck(String source) async =>
      startSourceJob(source, automaticSourceCheckOperation(source));
  Future<SourceStatus> cancelSourceJob(String source) async =>
      throw AppFailure('目前環境不支援站源管理');
  Future<List<String>> suggestions(String query, {String? source}) async =>
      const [];
  Future<Map<String, dynamic>> storage() async => {};
  Future<String> downloadDirectory() async =>
      (await storage())['directory'] as String? ?? '';
  Future<void> moveDownloads(String directory) async =>
      throw AppFailure('目前環境不支援遷移');
  Future<int> workLease(String id, String command) async => 0;
  bool get supportsDownloads => false;
  Future<List<DownloadJob>> downloads() async => [];
  Future<int> enqueueDownloads(
    DramaDetail detail,
    List<Episode> episodes, {
    int quality = 0,
  }) async => throw AppFailure('目前環境不支援下載');
  Future<void> controlDownloads(String command, {String id = ''}) async {}
  Future<DownloadBatchResult> controlDownloadBatch(
    String command,
    List<String> ids, {
    Map<String, String> expectedVersions = const {},
  }) async {
    if (expectedVersions.isNotEmpty) throw AppFailure('目前環境不支援校驗後清理原分集');
    final completed = <String>[], failures = <String, String>{};
    for (final id in ids.toSet()) {
      try {
        await controlDownloads(command, id: id);
        completed.add(id);
      } catch (error) {
        failures[id] = error.toString();
      }
    }
    return DownloadBatchResult(completed: completed, failures: failures);
  }

  Future<int> updateDownloadCollection(
    DramaDetail detail,
    List<Episode> episodes, {
    int quality = 0,
  }) => enqueueDownloads(detail, episodes, quality: quality);
  Future<PlaybackPlan?> localPlayback(Drama drama, Episode episode) async =>
      null;
  Future<PlaybackPlan> resolveOnline(
    Drama drama,
    Episode episode, {
    int quality = 0,
  }) => resolve(drama, episode, quality: quality);
  Future<void> initialize();
  Future<CatalogPage> catalog(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
  });
  Future<CatalogPage> catalogWithSort(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
    String sort = '',
    Map<String, String> filters = const {},
  }) => catalog(
    source,
    page: page,
    query: query,
    category: category,
    force: force,
  );

  /// Remote sort/filter groups a source actually offers (manifest preset
  /// sources). Native sources sort locally and return no groups.
  Future<List<CatalogFilterGroup>> catalogFilters(
    String source, {
    String category = '',
  }) async => const [];
  Future<CatalogPage> cached(String source, {String category = ''});

  /// Fast first-screen snapshot. Implementations without a bounded native
  /// cache read may return null and keep using [cached].
  Future<CatalogPage?> cachedPreview(
    String source, {
    String category = '',
  }) async => null;
  Future<String> cover(Drama drama, {bool force = false});
  bool coverCached(Drama drama) => false;
  Future<DramaDetail> detail(Drama drama);
  Future<List<DramaSeason>> seasons(Drama drama) async => const [];
  Future<PlaybackPlan> resolve(Drama drama, Episode episode, {int quality = 0});
  Future<PlaybackPlan> fallback(PlaybackPlan current);
  Future<void> cancelPlayback();
  Future<void> release(String session);
}

class _DramaDetailCacheEntry {
  _DramaDetailCacheEntry(this.future);
  final Future<DramaDetail> future;
  bool completed = false;
  DateTime expiresAt = DateTime.fromMillisecondsSinceEpoch(0);
}

class _SeriesSeasonsCacheEntry {
  _SeriesSeasonsCacheEntry(this.items)
    : expiresAt = DateTime.now().add(const Duration(minutes: 2));

  final List<DramaSeason> items;
  final DateTime expiresAt;
}

class NativeRepository extends AppRepository {
  static final _coverDecoder = CoverDecoder();
  static final _coverPaths = <String, String>{};
  // In-flight poster downloads by cache key: the same cover is
  // routinely requested twice at once (grid tile + detail page,
  // remounted tiles), and each duplicate used to pay a second
  // native download of the same slow poster.
  static final _coverInFlight = <String, Future<String>>{};
  // Cover files already cleared by the bright-gray placeholder
  // check (coverFileIsSitePlaceholder), so remounted tiles do not
  // re-decode the same tiny poster. A placeholder file is never
  // added: every request re-checks and fails to the title-artwork
  // fallback instead of painting white (Chen 2026-12-26).
  static final _placeholderClearedPaths = <String>{};
  NativeRepository({this.background = false, this.testCallOverride});
  final bool background;

  /// Test-only fake bridge. Production code never sets this; when present it
  /// replaces the FFI round trip after the same authorization checks, so
  /// routing and preflight behavior can be verified without a native core.
  final Future<Map<String, dynamic>> Function(Map<String, dynamic> input)?
  testCallOverride;
  LocalStore? access;

  bool get _stripAds => access?.playbackPreferences.stripAds ?? true;
  final _readOwner = DateTime.now().microsecondsSinceEpoch.toString();
  int _readSequence = 0;
  int _preloadGeneration = 0;
  final _activeReads = <String, int>{};
  final _detailCache = <String, _DramaDetailCacheEntry>{};
  final _seriesSeasonsCache = <String, _SeriesSeasonsCacheEntry>{};
  final _seriesSeasonsInFlight = <String, Future<List<DramaSeason>>>{};
  int _seriesCacheGeneration = 0;
  Map<String, dynamic>? _pureSourcesReply;
  DateTime? _pureStatusAt;
  Future<Map<String, dynamic>>? _pureStatusInFlight;
  static const _pureStatusTtl = Duration(minutes: 5);

  @override
  Future<Map<String, dynamic>> lan(
    String command,
    Map<String, dynamic> payload,
  ) => _call({'action': 'lan', 'command': command, 'lan': payload});

  @override
  Future<Map<String, dynamic>> cast(
    String command, {
    String device = '',
    Drama? drama,
    Episode? episode,
    int quality = 0,
    int startMs = 0,
  }) {
    if (drama != null && PureCoreAdapter.isPureSource(drama.source)) {
      throw AppFailure('紅果不支援投屏');
    }
    return _call({
      'action': 'cast',
      'command': command,
      if (device.isNotEmpty) 'device': device,
      if (drama != null) 'drama': drama.toJson(),
      if (episode != null) 'chapter': episode.raw,
      if (episode != null) 'index': episode.number,
      'quality': quality,
      'stripAds': _stripAds,
      'startMs': startMs,
    });
  }

  @override
  Future<PlaybackPlan?> prepareHandoff(
    Drama drama,
    Episode episode, {
    int quality = 0,
  }) async {
    _authorize(drama.source);
    if (PureCoreAdapter.isPureSource(drama.source)) {
      return _purePlay(drama, episode, quality: quality, readScope: 'handoff');
    }
    final data = await _read('handoff', {
      'action': 'prepareHandoff',
      'drama': drama.toJson(),
      'chapter': episode.raw,
      'index': episode.number,
      'quality': quality,
      'stripAds': _stripAds,
      'force': access != null && !access!.canDownload,
    });
    return PlaybackPlan.fromJson(data);
  }

  @override
  Future<void> cancelHandoff() => _cancelReads('handoff');

  void _adminPermission() {
    if (access != null && (access!.locked || !access!.profile.admin)) {
      throw AppFailure('僅管理員可修改本機資源設定');
    }
  }

  @override
  Future<ResourceSettings> resourceSettings() async {
    _adminPermission();
    return ResourceSettings.fromJson(
      await _call({'action': 'resourceSettings'}),
    );
  }

  @override
  Future<ResourceSettings> saveResourceSettings(
    ResourceSettings settings,
  ) async {
    _adminPermission();
    return ResourceSettings.fromJson(
      await _call({
        'action': 'saveResourceSettings',
        'settings': settings.toJson(),
      }),
    );
  }

  @override
  Future<Map<String, dynamic>> testResourceConnection() async {
    _adminPermission();
    return _call({'action': 'testResourceConnection'});
  }

  @override
  Future<Map<String, dynamic>> setVerificationSession({
    required String source,
    required String cookieHeader,
    required String userAgent,
  }) {
    _adminPermission();
    return _call({
      'action': 'setVerificationSession',
      'source': source,
      'verificationCookie': cookieHeader,
      'verificationUserAgent': userAgent,
    });
  }

  @override
  Future<Map<String, dynamic>> verificationProbe(String source) {
    _adminPermission();
    return _call({'action': 'verificationProbe', 'source': source});
  }

  @override
  Future<Map<String, dynamic>> verificationStatus(String source) {
    _adminPermission();
    return _call({'action': 'verificationStatus', 'source': source});
  }

  @override
  Future<Map<String, dynamic>> clearVerificationSession(String source) {
    _adminPermission();
    return _call({'action': 'clearVerificationSession', 'source': source});
  }

  @override
  Future<void> clearSourceCache() async {
    _adminPermission();
    await _coverDecoder.prepareForCacheClear();
    await _call({'action': 'clearSourceCache'});
    _coverPaths.clear();
    _coverInFlight.clear();
    _invalidatePureStatus();
    _detailCache.clear();
    _seriesCacheGeneration++;
    _seriesSeasonsCache.clear();
    _seriesSeasonsInFlight.clear();
    RankingSearchCache.clear();
  }

  @override
  Future<void> deleteAllData() async {
    _adminPermission();
    await _coverDecoder.prepareForCacheClear();
    await _call({'action': 'deleteAllData'});
    _coverPaths.clear();
    _coverInFlight.clear();
    _invalidatePureStatus();
    _detailCache.clear();
    _seriesCacheGeneration++;
    _seriesSeasonsCache.clear();
    _seriesSeasonsInFlight.clear();
    RankingSearchCache.clear();
  }

  /// The core only accepts read sessions of [A-Za-z0-9\-_:.] up to 128
  /// chars, but scopes embed drama ids and category paths that can
  /// contain '/' — those reads failed with 請求標記無效 before reaching
  /// the provider. Map the scope to a safe, bounded,
  /// collision-resistant session: the
  /// sanitized prefix stays readable, an FNV-1a hash of the full
  /// scope keeps distinct scopes distinct.
  String _readSession(String scope) {
    var hash = 0x811c9dc5;
    for (final unit in scope.codeUnits) {
      hash = ((hash ^ unit) * 0x01000193) & 0xffffffff;
    }
    final safe = scope.replaceAll(RegExp(r'[^A-Za-z0-9\-_:.]'), '_');
    final prefix = safe.length > 80 ? safe.substring(0, 80) : safe;
    return '$_readOwner:$prefix-${hash.toRadixString(16)}';
  }

  Future<Map<String, dynamic>> _read(
    String scope,
    Map<String, dynamic> input,
  ) async {
    final sequence = ++_readSequence;
    _activeReads[scope] = sequence;
    try {
      return await _call({
        ...input,
        'session': _readSession(scope),
        'sequence': sequence,
      });
    } finally {
      if (_activeReads[scope] == sequence) _activeReads.remove(scope);
    }
  }

  Future<void> _cancelReads(String prefix) async {
    final reads = _activeReads.entries
        .where((entry) => entry.key.startsWith(prefix))
        .toList();
    await Future.wait(
      reads.map((entry) async {
        try {
          await _call({
            'action': 'cancelRead',
            'session': _readSession(entry.key),
            'sequence': entry.value,
          });
        } catch (_) {}
      }),
    );
  }

  @override
  Future<void> cancelPreload() {
    ++_preloadGeneration;
    return _cancelReads('preload');
  }

  @override
  Future<PlaybackPlan?> preload(
    Drama drama,
    Episode episode, {
    int quality = 0,
    bool online = false,
  }) async {
    _authorize(drama.source);
    final generation = ++_preloadGeneration;
    if (generation != _preloadGeneration) return null;
    if (PureCoreAdapter.isPureSource(drama.source)) {
      final plan = await _purePlay(
        drama,
        episode,
        quality: quality,
        readScope: 'preload',
      );
      if (generation != _preloadGeneration) {
        // A cancelled speculative resolve may complete with a live proxy
        // session. The preloader receives null, so release it here.
        await release(plan.session);
        return null;
      }
      return plan;
    }
    final plan = PlaybackPlan.fromJson(
      await _read('preload', {
        'action': 'preload',
        'drama': drama.toJson(),
        'chapter': episode.raw,
        'index': episode.number,
        'quality': quality,
        'stripAds': _stripAds,
        'force': online || access?.canDownload == false,
      }),
    );
    if (generation != _preloadGeneration) {
      await release(plan.session);
      return null;
    }
    return plan;
  }

  @override
  Future<void> cancelCatalog() => _cancelReads('catalog-');
  @override
  Future<void> flushCatalogCache() async {
    await _call({'action': 'flushCatalogCache'});
  }
  @override
  Future<void> cancelSuggestions() => _cancelReads('suggestions');
  @override
  Future<void> cancelRecommendations() => _cancelReads('recommendations-');

  @override
  Future<bool> hongguoDevices({bool register = false}) async {
    // The JS module is the Hongguo source and manages its own session;
    // the former native device-registration gate no longer blocks the app.
    // A missing signing injection surfaces as a formal source error.
    return true;
  }

  final _recommendationPages = <String, int>{};

  @override
  Future<CatalogPage> recommendations(
    String genre, {
    bool more = false,
    bool force = false,
  }) async {
    _authorize('hongguo');
    if (force) await pureCoreStatus(force: true);
    final page = more ? (_recommendationPages[genre] ?? 1) + 1 : 1;
    try {
      final reply = await _pureInvoke('recommendations', [
        genre,
        page,
      ], readScope: 'recommendations-$genre');
      final result = PureCoreAdapter.catalog(reply, page);
      _recommendationPages[genre] = page;
      return result;
    } on FormatException catch (error) {
      throw AppFailure(error.message);
    }
  }

  final _feedOffsets = <int, int>{1: 0};

  // Hongguo categories use the 1.0.7 native App landpage path (one batch
  // is ~150 rows with a persisted cursor and accumulating disk cache);
  // search/detail/playback/recommendations/feed stay on the JS module.
  // The native batch still takes seconds, so the next batch is prefetched
  // in the background while the user browses the current one. A prefetched
  // batch must be consumed by the foreground load: the native cursor has
  // already advanced past it.
  final _categoryPrefetch = <String, Future<CatalogPage>>{};
  final _categoryPrefetchAt = <String, DateTime>{};

  /// Maps a Hongguo category id to the native landpage genre key. The
  /// JS module's discover ids are accepted for saved selections; anything
  /// else is invalid and must fail formally instead of silently falling
  /// back to the JS category path.
  static String? _nativeHongguoCategoryId(String category) =>
      switch (category) {
        '' => '',
        'short_play' || 'comic_series' || 'ai_series' => category,
        'app:discover:playlet' => 'short_play',
        'app:discover:motion_comic' => 'comic_series',
        'app:discover:ai_playlet' => 'ai_series',
        _ => null,
      };

  Future<CatalogPage> _nativeHongguoCategory(
    String nativeCategory,
    int page, {
    bool force = false,
    bool prefetch = false,
  }) async {
    return CatalogPage.fromJson(
      await _read(
        prefetch
            ? 'catalog-prefetch-${PureCoreAdapter.sourceId}'
            : 'catalog-${PureCoreAdapter.sourceId}',
        {
          'action': 'catalog',
          'source': PureCoreAdapter.sourceId,
          'page': page,
          'query': '',
          'category': nativeCategory,
          'sort': '',
          'force': force,
        },
      ),
    );
  }

  void _prefetchCategory(String nativeCategory, int page, int? epoch) {
    final key = '$nativeCategory|$page';
    if (_categoryPrefetch.containsKey(key)) return;
    final future = _nativeHongguoCategory(nativeCategory, page, prefetch: true);
    _categoryPrefetch[key] = future;
    _categoryPrefetchAt[key] = DateTime.now();
    unawaited(
      future.then<void>(
        (result) {
          if (access?.profileEpoch != epoch) {
            _categoryPrefetch.remove(key);
            _categoryPrefetchAt.remove(key);
          }
        },
        onError: (_) {
          // A failed prefetch must not poison the foreground load; the
          // foreground retry surfaces the formal error.
          if (identical(_categoryPrefetch[key], future)) {
            _categoryPrefetch.remove(key);
            _categoryPrefetchAt.remove(key);
          }
        },
      ),
    );
  }

  /// JS feed() as the 推薦流 category. Each invoke is a fresh Goja VM, so
  /// pagination uses the module's scope-offset form feed(1, 'feed_<offset>')
  /// instead of its in-VM cursor; offsets are tracked per page here.
  Future<CatalogPage> _pureFeed(int page) async {
    final offset = page <= 1 ? 0 : (_feedOffsets[page] ?? -1);
    if (offset < 0) return CatalogPage(const [], page: page);
    try {
      final reply = await _pureInvoke('feed', [
        1,
        offset == 0 ? '' : 'feed_$offset',
      ], readScope: 'catalog-hongguo');
      final result = PureCoreAdapter.catalog(reply, page);
      if (result.hasMore && result.items.isNotEmpty) {
        _feedOffsets[page + 1] = offset + result.items.length;
      }
      return result;
    } on FormatException catch (error) {
      throw AppFailure(error.message);
    }
  }

  @override
  Future<Drama?> supplementMetadata(Drama drama) async {
    if (PureCoreAdapter.isPureSource(drama.source)) return null;
    if (!(drama.source == 'hongguo' && drama.onlineDate.isEmpty)) {
      return null;
    }
    final result = await _read('metadata', {
      'action': 'metadata',
      'drama': drama.toJson(),
    });
    return Drama.fromJson(Map<String, dynamic>.from(result['drama'] as Map));
  }

  @override
  Future<CastResult> tmdbCast(Drama drama) async {
    if (!tmdbCastEligibleSource(drama.source)) return CastResult.empty;
    try {
      final result = await _call({
        'action': 'tmdbCast',
        'drama': drama.toJson(),
      });
      final rows = result['items'] as List? ?? const [];
      final items = [
        for (final row in rows)
          if (row is Map)
            TmdbCastMember.fromJson(Map<String, dynamic>.from(row)),
      ].where((member) => member.name.isNotEmpty).toList(growable: false);
      return CastResult(items, result['source'] as String? ?? '');
    } catch (_) {
      // Cast is decorative metadata: any failure (including an older
      // native core without the action) hides the row, nothing else.
      return CastResult.empty;
    }
  }

  @override
  Future<Map<String, int>> catalogEpisodeCounts(
    String source,
    List<String> sourceIds,
  ) async {
    if ((source != 'ppnix' && source != 'ikanbot') || sourceIds.isEmpty) return const {};
    try {
      final result = await _call({
        'action': 'catalogEpisodeCounts',
        'source': source,
        'episodeCountIds': sourceIds,
      });
      final raw = result['counts'];
      if (raw is! Map) return const {};
      return {
        for (final entry in raw.entries)
          if (entry.key is String &&
              entry.value is num &&
              (entry.value as num) > 0)
            entry.key as String: (entry.value as num).toInt(),
      };
    } catch (_) {
      // Badge backfill is decorative metadata: any failure
      // (including an older native core without the action)
      // keeps the cards' own badges, nothing else.
      return const {};
    }
  }

  @override
  Future<Drama> followCheck(Drama drama) async {
    _authorize(drama.source);
    if (PureCoreAdapter.isPureSource(drama.source)) {
      return (await detail(drama)).drama;
    }
    final result = await _call({
      'action': 'followCheck',
      'drama': drama.toJson(),
    });
    return Drama.fromJson(Map<String, dynamic>.from(result['drama'] as Map));
  }

  @override
  bool get supportsSourceManagement => true;

  @override
  Future<List<RankingBoard>> rankingBoards() async {
    final result = await _call({'action': 'rankingBoards'});
    // The four legacy Hongguo hot boards come from the native official
    // website ranking (exactly 100 rows). The JS App API boards drop
    // rows and re-rank, so they are not listed here; the JS rankings
    // invoke itself is retained for hongguo-app board ids.
    return [
          for (final row in result['items'] as List? ?? [])
            RankingBoard.fromJson(Map<String, dynamic>.from(row as Map)),
        ]
        .where(
          (board) =>
              SourceSite.isAvailable(board.source) &&
              (access?.allowsSource(board.source) ?? true),
        )
        .toList();
  }

  @override
  Future<RankingPage> rankings(
    String board, {
    int page = 1,
    bool force = false,
  }) async {
    final source = RankingBoard.sourceForID(board);
    _authorize(source);
    final store = access;
    final epoch = store?.profileEpoch;
    if (!identical(store, access) || store?.profileEpoch != epoch) {
      throw AppFailure('使用者已切換，請重新整理');
    }
    if (source == 'hongguo' && !RankingBoard.isLegacyHongguoBoard(board)) {
      // Non-legacy JS boards (hongguo-app:*) still go through the
      // module. The four legacy hot boards fall through to the native
      // official website ranking below.
      if (force) await pureCoreStatus(force: true);
      try {
        final reply = await _pureInvoke('rankings', [
          board,
          page,
        ], readScope: 'rankings-$board');
        return PureCoreAdapter.rankings(reply, page);
      } on FormatException catch (error) {
        throw AppFailure(error.message);
      }
    }
    return RankingPage.fromJson(
      await _call({
        'action': 'rankings',
        'board': board,
        'page': page,
        'force': force,
      }),
    );
  }

  @override
  Future<RankingPage?> cachedRankingTop100(String board) async {
    // JS boards have no native cached board to paint first; the four
    // legacy hot boards use the native rankings.json cache.
    if (RankingBoard.sourceForID(board) == 'hongguo' &&
        !RankingBoard.isLegacyHongguoBoard(board)) {
      return null;
    }
    return RankingPage.fromJson(
      await _call({
        'action': 'rankings',
        'board': board,
        'page': 0,
        'cacheOnly': true,
      }),
    );
  }

  @override
  Future<SourceStatus> sourceStatus(String source) async {
    if (PureCoreAdapter.isPureSource(source)) {
      _authorize(source);
      final status = await pureCoreStatus();
      return PureCoreAdapter.status(status.raw);
    }
    return SourceStatus.fromJson(
      await _call({'action': 'sourceStatus', 'source': source}),
    );
  }

  @override
  Future<SourceStatus> startSourceJob(
    String source,
    String operation, {
    Drama? drama,
  }) async {
    _authorize(source);
    if (drama != null && drama.source != source) throw AppFailure('站源與劇集不相符');
    if (PureCoreAdapter.isPureSource(source)) {
      return _pureSourceJob(operation);
    }
    final epoch = access?.profileEpoch;
    await BackgroundDownloads.ensureStarted();
    if (epoch != access?.profileEpoch) throw AppFailure('使用者已切換，請重新操作');
    return SourceStatus.fromJson(
      await _call({
        'action': 'sourceJob',
        'source': source,
        'command': operation,
        if (drama != null) 'drama': drama.toJson(),
      }),
    );
  }

  @override
  Future<SourceStatus> startAutomaticSourceCheck(String source) async {
    _authorize(source);
    if (PureCoreAdapter.isPureSource(source)) {
      return _pureSourceJob('checkCatalog');
    }
    // Do not start the foreground download service just to run a lightweight
    // health probe; the native source task is already asynchronous.
    return SourceStatus.fromJson(
      await _call({
        'action': 'sourceJob',
        'source': source,
        'command': automaticSourceCheckOperation(source),
      }),
    );
  }

  @override
  Future<SourceStatus> cancelSourceJob(String source) async {
    if (PureCoreAdapter.isPureSource(source)) {
      _authorize(source);
      final status = await pureCoreStatus();
      return PureCoreAdapter.status(status.raw);
    }
    return SourceStatus.fromJson(
      await _call({'action': 'cancelSourceJob', 'source': source}),
    );
  }

  /// Pure module source jobs map to module state; update/check operations
  /// probe home() once. Failures are reported as status, never by falling
  /// back to a native provider or spamming background errors.
  Future<SourceStatus> _pureSourceJob(String operation) async {
    if (!const {'update', 'check', 'checkCatalog'}.contains(operation)) {
      final status = await pureCoreStatus();
      return PureCoreAdapter.status(status.raw, operation: operation);
    }
    try {
      final reply = await _pureInvoke(
        'home',
        const [],
        readScope: 'catalog-${PureCoreAdapter.sourceId}',
      );
      PureCoreAdapter.categories(reply);
      final status = await pureCoreStatus();
      return PureCoreAdapter.status(status.raw, operation: operation);
    } on AppFailure catch (error) {
      final status = await pureCoreStatus();
      return PureCoreAdapter.status(
        status.raw,
        operation: operation,
        error: error.message,
      );
    } on FormatException catch (error) {
      final status = await pureCoreStatus();
      return PureCoreAdapter.status(
        status.raw,
        operation: operation,
        error: error.message,
      );
    }
  }

  void _authorize(String source, {bool download = false}) {
    if (!SourceSite.isAvailable(source)) {
      throw AppFailure('目前版本不包含此站源');
    }
    if (access == null) return;
    if (access!.locked ||
        !access!.allowsSource(source) ||
        download && !access!.canDownload) {
      throw AppFailure('目前使用者沒有執行此操作的權限');
    }
  }

  void _downloadPermission() {
    if (streamingOnly) throw AppFailure('D-TV 僅支援線上播放');
    if (access != null && (access!.locked || !access!.canDownload)) {
      throw AppFailure('目前使用者僅能線上觀看');
    }
  }

  @override
  Future<List<String>> suggestions(String query, {String? source}) async {
    if (source != null && PureCoreAdapter.isPureSource(source)) {
      _authorize(source);
      try {
        final reply = await _pureInvoke('suggestions', [
          query,
        ], readScope: 'suggestions');
        return PureCoreAdapter.suggestions(reply);
      } on FormatException catch (error) {
        throw AppFailure(error.message);
      }
    }
    if (source != null && source != 'hongguo') return const [];
    // Multi-source suggestions are Hongguo suggestions, served by the JS
    // module like the single-source path above.
    _authorize('hongguo');
    try {
      final reply = await _pureInvoke('suggestions', [
        query,
      ], readScope: 'suggestions');
      return PureCoreAdapter.suggestions(reply);
    } on FormatException catch (error) {
      throw AppFailure(error.message);
    }
  }

  @override
  Future<String> downloadDirectory() async {
    _downloadPermission();
    return (await _call({'action': 'downloadDirectory'}))['directory']
            as String? ??
        '';
  }

  @override
  Future<Map<String, dynamic>> storage() async {
    _downloadPermission();
    return _call({'action': 'storage'});
  }

  @override
  Future<void> moveDownloads(String directory) async {
    _downloadPermission();
    if (access != null && !access!.profile.admin) {
      throw AppFailure('只有管理員可以變更下載資料夾');
    }
    await BackgroundDownloads.ensureStarted();
    await workLease('storage', 'start');
    try {
      await _call({'action': 'moveDownloads', 'directory': directory});
    } finally {
      await workLease('storage', 'end');
    }
  }

  @override
  Future<int> workLease(String id, String command) async => intValue(
    (await _call({
      'action': 'workLease',
      'jobId': id,
      'command': command,
    }))['count'],
  );
  int _playbackSequence = DateTime.now().microsecondsSinceEpoch;

  Future<Map<String, dynamic>> catPawRuntimeProbe() =>
      _call({'action': 'catPawRuntimeProbe'});

  Future<Map<String, dynamic>> hongguoUpdateStatus() {
    _authorize('hongguo');
    return _call({'action': 'hongguoUpdateStatus'});
  }

  Future<Map<String, dynamic>> customSourcePreview(String script) {
    if (access == null) throw AppFailure('需要已登入的管理員權限');
    _adminPermission();
    return _call({'action': 'customSourcePreview', 'customScript': script});
  }

  /// Validate the exact manifest module through the offline native host.
  Future<List<CatalogCategory>> verifyHongguoManifestCategories(
    HongguoManifestModule module, {
    void Function(Map<String, dynamic>)? onCompatibility,
  }) async {
    _authorize('hongguo');
    if (access == null) throw AppFailure('需要已登入的管理員權限');
    _adminPermission();
    final script = module.offlineScript;
    if (script == null) throw AppFailure('紅果模組未通過雙檔驗證');
    final data = await _call({
      'action': 'hongguoManifestCategories',
      'customScript': script,
    });
    final rows = data['items'];
    if (rows is! List || data['incomplete'] != true) {
      throw AppFailure('紅果離線分類介面不相容');
    }
    final categories = <CatalogCategory>[
      for (final row in rows)
        CatalogCategory.fromJson(Map<String, dynamic>.from(row as Map)),
    ];
    final compatibility = data['compatibility'];
    if (compatibility is Map) {
      onCompatibility?.call(Map<String, dynamic>.from(compatibility));
    }
    DiaryService.add(
      '[HongguoManifest] stage=offline_categories_verified count=${categories.length} incomplete=true',
    );
    return categories;
  }

  /// Native verification of an installed digest-addressed module.
  /// Review requests are not granted capabilities.
  Future<Map<String, dynamic>> customSourceVerifiedPreview(
    String digest,
    String method,
    List<dynamic> args,
    Set<String> requested, {
    bool confirmed = false,
    List<String> requestedDomains = const [],
    bool mediaAuthConfirmed = false,
  }) async {
    if (access == null) throw AppFailure('需要已登入的管理員權限');
    _adminPermission();
    return _call({
      'action': 'customSourceVerifiedPreview',
      'customModuleDigest': digest,
      'customMethod': method,
      'customArgs': args,
      'customRequestedCapabilities': requested.toList()..sort(),
      'customReviewConfirmed': confirmed,
      'customRequestedDomains': requestedDomains,
      'customMediaAuthConfirmed': mediaAuthConfirmed,
    });
  }

  Future<Map<String, dynamic>> authorizedSourceFeedStatus() =>
      _call({'action': 'authorizedSourceFeedStatus'});

  /// Bundled preset JS modules imported into pure_core/sources on first
  /// launch and enabled by default (see docs/pure-core-sources.md).
  ///
  /// The native action re-runs the import (rewriting files), so Dart caches
  /// the snapshot: seeded by initialize, reused within a short TTL, and
  /// invalidated after setEnabled. It is never called before every invoke.
  Future<Map<String, dynamic>> pureCoreSources({bool force = false}) async {
    final cached = _pureSourcesReply;
    final cachedAt = _pureStatusAt;
    if (!force &&
        cached != null &&
        cachedAt != null &&
        DateTime.now().difference(cachedAt) < _pureStatusTtl) {
      return cached;
    }
    final pending = _pureStatusInFlight;
    if (!force && pending != null) return pending;
    final request = _call({'action': 'pureCoreSources'}).then((reply) {
      _pureSourcesReply = reply;
      _pureStatusAt = DateTime.now();
      return reply;
    });
    _pureStatusInFlight = request;
    try {
      return await request;
    } finally {
      if (identical(_pureStatusInFlight, request)) {
        _pureStatusInFlight = null;
      }
    }
  }

  Future<PureCoreModuleStatus> pureCoreStatus({bool force = false}) async =>
      PureCoreModuleStatus.fromSourcesReply(
        await pureCoreSources(force: force),
      );

  void _invalidatePureStatus() {
    _pureSourcesReply = null;
    _pureStatusAt = null;
  }

  /// JS error codes are swallowed at the Goja boundary, so conflict /
  /// not-ready states are preflighted from module status and surfaced as
  /// formal failures. Signing is supplied by the host out of the box and
  /// Hongguo is always enabled, so neither gates execution. No JS runs on
  /// failure and nothing falls back to a native provider or an offline
  /// preview.
  Future<PureCoreModuleStatus> _purePreflight() async {
    final status = await pureCoreStatus();
    if (status.conflict) {
      throw AppFailure('紅果模組版本衝突，請稍後重試', code: 'pure_core_conflict');
    }
    if (!status.present || !status.enabled) {
      throw AppFailure('紅果站源暫時無法使用，請稍後重試', code: 'pure_core_disabled');
    }
    if (status.error.isNotEmpty) {
      throw AppFailure('紅果模組狀態異常，請稍後重試', code: 'pure_core_conflict');
    }
    return status;
  }

  Future<Map<String, dynamic>> _pureInvoke(
    String method,
    List<dynamic> args, {
    String? readScope,
    bool preflight = true,
  }) async {
    _authorize(PureCoreAdapter.sourceId);
    if (preflight) await _purePreflight();
    final input = {
      'action': 'pureCoreInvoke',
      'source': PureCoreAdapter.moduleId,
      'customMethod': method,
      'customArgs': args,
    };
    return readScope == null ? _call(input) : _read(readScope, input);
  }

  Future<PlaybackPlan> _purePlay(
    Drama drama,
    Episode episode, {
    int quality = 0,
    String? readScope,
  }) async {
    final seriesId = PureCoreAdapter.seriesIdOf(drama);
    if (seriesId.isEmpty ||
        !RegExp(r'^[1-9][0-9]{0,29}$').hasMatch(episode.id)) {
      throw AppFailure('紅果分集資訊無效，請重新整理詳情');
    }
    // Backup-route selection: the module returns one URL from its
    // main/backup candidates. If that CDN host recently starved this
    // device, re-resolve a bounded number of times hoping for a backup
    // host; if every resolve lands on the starved host, keep the last
    // plan (existing refresh/lower-quality recovery still applies).
    PlaybackPlan? lastPlan;
    for (var attempt = 0; attempt < 3; attempt++) {
      final Map<String, dynamic> reply;
      try {
        reply = await _pureInvoke('play', [
          episode.playLine.isEmpty ? '官方直链' : episode.playLine,
          '${seriesId}_${episode.id}',
          [
            {'seriesId': seriesId, 'quality': quality},
          ],
        ], readScope: readScope);
      } on AppFailure catch (error) {
        // JS play rejected like JS detail (EMPTY_RESPONSE, header
        // rejection, HTTP_444 at prepare; Chen 2026-12-25 detail
        // episodes loaded via native SDK while play failed HTTP_444,
        // and episode 1 surfaced a bare 播放解析失敗 with the JS error
        // code swallowed). Any JS play failure except cancellation
        // switches stage once to native resolve (SDK/native provider
        // chain) instead of repeating the JS request; the signing
        // header allowlist stays fail-closed.
        if (error.message.contains('CANCELLED') ||
            error.code.contains('CANCELLED')) {
          rethrow;
        }
        try {
          return PlaybackPlan.fromJson(
            await _call({
              'action': 'resolve',
              'drama': drama.toJson(),
              'chapter': {
                'id': '${drama.source}:$seriesId:${episode.id}',
                'source': drama.source,
                'title': episode.title,
                'videoUrl': 'hongguo-cenc://${episode.id}',
                'currentEpisode': episode.number,
              },
              'index': episode.number,
              'quality': quality,
              'stripAds': _stripAds,
              'force': true,
              'sequence': ++_playbackSequence,
            }),
          );
        } on AppFailure catch (nativeError) {
          throw AppFailure('${error.message}；原生播放階段失敗：${nativeError.message}');
        }
      }
      try {
        lastPlan = PureCoreAdapter.playbackPlan(reply);
      } on FormatException catch (error) {
        throw AppFailure(error.message);
      }
      if (!HongguoStarvedHosts.shared.isStarved(lastPlan.url)) {
        return lastPlan;
      }
    }
    return lastPlan!;
  }

  Future<Map<String, dynamic>> pureCoreInvoke(
    String moduleId,
    String method,
    List<dynamic> args,
  ) async {
    if (moduleId != PureCoreAdapter.moduleId) {
      throw AppFailure('未知模組');
    }
    // Authorize the Hongguo source the module serves. Account methods are
    // gated natively on the trusted bundled hash; secondary-verification/
    // challenge states surface as formal errors from the native bridge.
    if (method == 'accountRequest' || method == 'accountParse') {
      final status = await pureCoreStatus();
      if (!status.present || !status.enabled || status.conflict) {
        throw AppFailure('紅果站源暫時無法使用，請稍後重試', code: 'pure_core_disabled');
      }
      if (!status.accountSupported) {
        throw AppFailure(
          '目前模組版本不支援帳號介面',
          code: 'pure_core_account_unsupported',
        );
      }
      return _pureInvoke(method, args, preflight: false);
    }
    return _pureInvoke(method, args, preflight: method != 'meta');
  }

  Future<Map<String, dynamic>> pureCoreSetEnabled(
    String moduleId,
    bool enabled,
  ) async {
    if (access == null) throw AppFailure('需要已登入的管理員權限');
    _adminPermission();
    final result = await _call({
      'action': 'pureCoreSetEnabled',
      'source': moduleId,
      'command': enabled ? 'enable' : 'disable',
    });
    _invalidatePureStatus();
    _detailCache.clear();
    _seriesCacheGeneration++;
    _seriesSeasonsCache.clear();
    _seriesSeasonsInFlight.clear();
    return result;
  }

  Future<Map<String, dynamic>> privateSourceCache({
    String? token,
    bool refresh = false,
    bool remember = false,
  }) async {
    if (access == null) throw AppFailure('需要已登入的管理員權限');
    _adminPermission();
    final epoch = access!.profileEpoch;
    String? credential = token;
    if (refresh && (credential == null || credential.isEmpty)) {
      credential = await PrivateModuleCredentials.read();
    }
    _adminPermission();
    if (access?.profileEpoch != epoch) throw AppFailure('使用者已切換，請重新操作');
    final result = await _call({
      'action': 'privateSourceCache',
      'command': refresh ? 'refresh' : 'status',
      if (refresh && credential != null) 'privateSourceToken': credential,
    });
    if (refresh &&
        remember &&
        token != null &&
        token.isNotEmpty &&
        PrivateModuleCredentials.acceptsRefresh(result['status'])) {
      _adminPermission();
      if (access?.profileEpoch != epoch) throw AppFailure('使用者已切換，請重新操作');
      try {
        await PrivateModuleCredentials.save(token);
        result['credentialSaved'] = true;
      } catch (_) {
        result['credentialSaved'] = false;
      }
    }
    return result;
  }

  Future<void> forgetPrivateSourceCredential() async {
    if (access == null) throw AppFailure('需要已登入的管理員權限');
    _adminPermission();
    await PrivateModuleCredentials.clear();
  }

  Future<void> _refreshSavedPrivateSource() async {
    final store = access;
    if (background ||
        store == null ||
        store.locked ||
        !store.profile.admin ||
        (Platform.environment['DTV_PRIVATE_MODULE_TOKEN'] ?? '').isNotEmpty)
      return;
    final epoch = store.profileEpoch;
    try {
      final token = await PrivateModuleCredentials.read();
      if (token == null ||
          token.isEmpty ||
          access != store ||
          store.locked ||
          !store.profile.admin ||
          store.profileEpoch != epoch)
        return;
      final result = await privateSourceCache(token: token, refresh: true);
      // The native status is a fixed code; never log input credentials.
      DiaryService.add(
        '[PrivateSource] startup_refresh status=${result['status']} active=false',
      );
    } catch (_) {
      DiaryService.add(
        '[PrivateSource] startup_refresh unavailable active=false',
      );
    }
  }

  static bool _mobileJSWorkerBusy = false;

  Future<Map<String, dynamic>> customSourceInvoke(
    String script,
    String method,
    List<dynamic> args, {
    String allowedHost = '',
    Map<String, String> publicPages = const {},
  }) async {
    if (access == null) throw AppFailure('需要已登入的管理員權限');
    _adminPermission();
    final epoch = access!.profileEpoch;
    if (Platform.isAndroid || Platform.isIOS) {
      if (_mobileJSWorkerBusy) throw AppFailure('JS 工作程序忙碌');
      if (allowedHost.isNotEmpty && publicPages.isNotEmpty)
        throw AppFailure('JS 網路模式不相容');
      const channel = MethodChannel('duanju/js-worker');
      final request = jsonEncode({
        'script': script,
        'method': method,
        'args': args,
        if (allowedHost.isNotEmpty) 'allowedHost': allowedHost,
        if (publicPages.isNotEmpty) 'publicPages': publicPages,
      });
      if (utf8.encode(request).length > 1024 * 1024)
        throw AppFailure('JS 工作輸入過大');
      var calls = 0;
      var total = 0;
      var active = true;
      bool valid() =>
          active &&
          access != null &&
          !access!.locked &&
          access!.profile.admin &&
          access!.profileEpoch == epoch;
      _mobileJSWorkerBusy = true;
      try {
        channel.setMethodCallHandler((call) async {
          final raw = call.arguments;
          if (call.method != 'httpFetch' ||
              !valid() ||
              allowedHost.isEmpty ||
              raw is! String ||
              utf8.encode(raw).length > 16 * 1024 ||
              ++calls > 8) {
            throw PlatformException(code: 'JS_HTTP_DENIED');
          }
          final data = await _call({
            'action': 'customSourceHTTP',
            'customHost': allowedHost,
            'customHTTP': raw,
          });
          if (!valid()) throw PlatformException(code: 'JS_HTTP_CANCELLED');
          final reply = jsonEncode(data);
          final size = utf8.encode(reply).length;
          total += size;
          if (size > 512 * 1024 || total > 768 * 1024) {
            throw PlatformException(code: 'JS_HTTP_SIZE');
          }
          return reply;
        });
        final raw = await channel
            .invokeMethod<String>('evaluate', request)
            .timeout(const Duration(seconds: 38));
        if (!valid()) throw AppFailure('使用者已切換，請重新操作');
        if (raw == null || utf8.encode(raw).length > 256 * 1024) {
          throw AppFailure('JS 工作結果無效');
        }
        jsonDecode(raw);
        return {
          'json': raw,
          'isolation': Platform.isAndroid
              ? 'android-isolated-service'
              : 'webkit-content-process',
          'network': allowedHost.isNotEmpty,
        };
      } finally {
        active = false;
        channel.setMethodCallHandler(null);
        _mobileJSWorkerBusy = false;
      }
    }
    return _call({
      'action': 'customSourceInvoke',
      'customScript': script,
      'customMethod': method,
      'customArgs': args,
      'customHost': allowedHost,
      if (publicPages.isNotEmpty) 'customPublicPages': publicPages,
    });
  }

  Future<Map<String, dynamic>> _call(Map<String, dynamic> input) async {
    try {
      final action = input['action'] as String;
      final unrestricted =
          {
            'initialize',
            'release',
            'cancelPlayback',
            'cancelRead',
            'updateSystemProxy',
          }.contains(action) ||
          action == 'workLease' && input['command'] == 'end' ||
          action == 'lan' &&
              {
                'stop',
                'respond',
                'cancel',
                'disconnect',
              }.contains(input['command']);
      final epoch = access?.profileEpoch;
      if (!unrestricted && access?.locked == true)
        throw AppFailure('請先解鎖目前使用者');
      if (action == 'clearSourceCache' ||
          action == 'deleteAllData' ||
          action == 'catPawRuntimeProbe' ||
          action == 'customSourcePreview' ||
          action == 'customSourceVerifiedPreview' ||
          action == 'customSourceInvoke' ||
          action == 'customSourceHTTP' ||
          action == 'hongguoManifestCategories' ||
          action == 'privateSourceCache' ||
          action == 'pureCoreSetEnabled') {
        _adminPermission();
      }
      if (action == 'hongguoUpdateStatus') _authorize('hongguo');
      if (action == 'pureCoreInvoke') {
        // The wire source is the module id, which is the Hongguo source.
        _authorize(PureCoreAdapter.sourceId);
      }
      if (action == 'rankings') {
        _authorize(RankingBoard.sourceForID(input['board'] as String));
      }
      if (action == 'recommendations' ||
          action == 'cachedRecommendations' ||
          action == 'suggestions') {
        _authorize('hongguo');
      }
      if ({
        'catalog',
        'catalogEpisodeCounts',
        'cached',
        'cachedPreview',
        'categories',
        'sourceStatus',
        'sourceJob',
        'cancelSourceJob',
      }.contains(action)) {
        _authorize(input['source'] as String);
      }
      if ({
        'cover',
        'prepareCover',
        'detail',
        'seasons',
        'metadata',
        'tmdbCast',
        'resolve',
        'preload',
        'prepareHandoff',
        'enqueueDownloads',
        'localPlayback',
      }.contains(action)) {
        _authorize(
          (input['drama'] as Map)['source'] as String,
          download: action == 'enqueueDownloads' || action == 'localPlayback',
        );
      }
      if (!unrestricted &&
          {
            'downloads',
            'controlDownloads',
            'controlDownloadBatch',
            'storage',
            'downloadDirectory',
            'moveDownloads',
            'workLease',
          }.contains(action)) {
        _downloadPermission();
      }
      if (action == 'resolve' && access != null && !access!.canDownload) {
        input['force'] = true;
      }
      final override = testCallOverride;
      if (override != null) {
        final result = await override(Map<String, dynamic>.from(input));
        if (!unrestricted && epoch != access?.profileEpoch) {
          throw AppFailure('使用者已切換，請重新操作');
        }
        return result;
      }
      final body = jsonEncode(input);
      final response =
          await Isolate.run(
            () => jsonDecode(_nativeRequest(body)) as Map<String, dynamic>,
          ).timeout(
            Duration(
              seconds: action == 'moveDownloads'
                  ? 620
                  : action == 'preload'
                  ? 20
                  : 70,
            ),
          );
      if (response['ok'] != true) {
        throw AppFailure(
          response['error'] as String? ?? '讀取失敗，請重試',
          code: response['code'] as String? ?? '',
        );
      }
      final data = response['data'];
      if (!unrestricted && epoch != access?.profileEpoch) {
        if (data is Map && data['session'] is String) {
          await release(data['session'] as String);
        }
        if (action == 'workLease' && input['command'] == 'start') {
          await workLease(input['jobId'] as String, 'end');
        }
        throw AppFailure('使用者已切換，請重新操作');
      }
      return data is Map ? Map<String, dynamic>.from(data) : {};
    } on AppFailure {
      rethrow;
    } on TimeoutException {
      if (input['session'] is String &&
          input['sequence'] is int &&
          {
            'catalog',
            'categories',
            'suggestions',
            'recommendations',
            'metadata',
            'preload',
            'prepareHandoff',
            'pureCoreInvoke',
          }.contains(input['action'])) {
        unawaited(
          _call({
            'action': 'cancelRead',
            'session': input['session'],
            'sequence': input['sequence'],
          }).catchError((Object _) => <String, dynamic>{}),
        );
      }
      throw AppFailure('站源回應逾時，請重試');
    } catch (_) {
      throw AppFailure('本機核心載入失敗，請使用完整安裝檔重新安裝');
    }
  }

  @override
  Future<void> initialize() async {
    final directory = await getApplicationSupportDirectory();
    if (!background) {
      DiaryService.nativeLogPath = path.join(directory.path, 'logs', 'app.log');
    }
    final build = await _call({
      'action': 'initialize',
      'directory': directory.path,
    });
    final pureSnapshot = build['pureCoreSources'];
    if (pureSnapshot is Map) {
      _pureSourcesReply = Map<String, dynamic>.from(pureSnapshot);
      _pureStatusAt = DateTime.now();
    }
    if (build['allSources'] != allSourcesEnabled) {
      throw AppFailure('應用程式與原生核心的站源版本不一致，請使用完整安裝檔重新安裝');
    }
    if (!background && developerPrivateSourceAccess)
      unawaited(_refreshSavedPrivateSource());
    if (!background && !streamingOnly) await BackgroundDownloads.prepare();
    if (!background) {
      SystemProxyMonitor.start((value) async {
        await _call({'action': 'updateSystemProxy', 'systemProxy': value});
      });
    }
  }

  @override
  Future<List<CatalogCategory>> categories(
    String source, {
    bool force = false,
  }) async {
    // Hongguo categories are the native 1.0.7 menu (全部/真人劇/漫劇/
    // AI 劇 with short_play/comic_series/ai_series ids); there is no
    // 推薦 category chip — recommendations are the home JS feed.
    if (PureCoreAdapter.isPureSource(source)) _authorize(source);
    final result = await _read('categories-$source', {
      'action': 'categories',
      'source': source,
      'force': force,
    });
    final native = [
      for (final row in result['items'] as List? ?? const [])
        CatalogCategory.fromJson(Map<String, dynamic>.from(row as Map)),
    ];
    return native;
  }

  @override
  Future<List<CatalogFilterGroup>> catalogFilters(
    String source, {
    String category = '',
  }) async {
    _authorize(source);
    final result = await _read('catalog-filters-$source', {
      'action': 'catalogFilters',
      'source': source,
      'category': category,
    });
    return [
      for (final row in result['items'] as List? ?? const [])
        CatalogFilterGroup.fromJson(Map<String, dynamic>.from(row as Map)),
    ];
  }

  @override
  Future<CatalogPage> catalog(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
  }) => catalogWithSort(
    source,
    page: page,
    query: query,
    category: category,
    force: force,
  );

  @override
  Future<CatalogPage> catalogWithSort(
    String source, {
    int page = 1,
    String query = '',
    String category = '',
    bool force = false,
    String sort = '',
    Map<String, String> filters = const {},
  }) async {
    _authorize(source);
    final store = access;
    final epoch = store?.profileEpoch;
    if (!identical(store, access) || store?.profileEpoch != epoch) {
      throw AppFailure('使用者已切換，請重新操作');
    }
    if (PureCoreAdapter.isPureSource(source)) {
      // Search and the feed stay on the JS module; categories use the
      // native landpage path and never silently fall back to JS.
      if (query.trim().isNotEmpty) {
        try {
          final reply = await _pureInvoke('search', [
            query.trim(),
            false,
            page,
          ], readScope: 'catalog-$source');
          final result = PureCoreAdapter.catalog(reply, page);
          if (store?.profileEpoch != epoch) {
            throw AppFailure('使用者已切換，請重新操作');
          }
          return result;
        } on FormatException catch (error) {
          throw AppFailure(error.message);
        }
      }
      if (category == PureCoreAdapter.feedCategoryId) {
        return _pureFeed(page);
      }
      final nativeCategory = _nativeHongguoCategoryId(category);
      if (nativeCategory == null) {
        throw AppFailure('紅果分類無效，請重新整理');
      }
      if (force) {
        _categoryPrefetch.removeWhere(
          (key, _) => key.startsWith('$nativeCategory|'),
        );
        _categoryPrefetchAt.removeWhere(
          (key, _) => key.startsWith('$nativeCategory|'),
        );
      }
      final key = '$nativeCategory|$page';
      final prefetched = force ? null : _categoryPrefetch.remove(key);
      final prefetchedAt = _categoryPrefetchAt.remove(key);
      final CatalogPage result;
      if (prefetched != null &&
          prefetchedAt != null &&
          DateTime.now().difference(prefetchedAt) <
              const Duration(minutes: 5)) {
        result = await prefetched;
      } else {
        result = await _nativeHongguoCategory(
          nativeCategory,
          page,
          force: force,
        );
      }
      if (store?.profileEpoch != epoch) {
        throw AppFailure('使用者已切換，請重新操作');
      }
      if (result.hasMore && result.items.isNotEmpty) {
        _prefetchCategory(nativeCategory, page + 1, epoch);
      }
      return result;
    }
    return CatalogPage.fromJson(
      await _read('catalog-$source', {
        'action': 'catalog',
        'source': source,
        'page': page,
        'query': query,
        'category': category,
        'sort': sort,
        'filters': filters,
        'force': force,
      }),
    );
  }

  @override
  Future<CatalogPage> cached(String source, {String category = ''}) async {
    // Hongguo paints the accumulating native disk cache first (1.0.7
    // behavior), then refreshes through the native catalog action.
    var effectiveCategory = category;
    if (PureCoreAdapter.isPureSource(source)) {
      _authorize(source);
      final mapped = _nativeHongguoCategoryId(category);
      if (mapped == null) return CatalogPage(const []);
      effectiveCategory = mapped;
    }
    return CatalogPage.fromJson(
      await _read('cached-$source-$effectiveCategory', {
        'action': 'cached',
        'source': source,
        'category': effectiveCategory,
      }),
    );
  }

  @override
  Future<CatalogPage?> cachedPreview(
    String source, {
    String category = '',
  }) async {
    var effectiveCategory = category;
    if (PureCoreAdapter.isPureSource(source)) {
      _authorize(source);
      final mapped = _nativeHongguoCategoryId(category);
      if (mapped == null) return CatalogPage(const []);
      effectiveCategory = mapped;
    }
    return CatalogPage.fromJson(
      await _read('cachedPreview-$source-$effectiveCategory', {
        'action': 'cachedPreview',
        'source': source,
        'category': effectiveCategory,
      }),
    );
  }

  // Poster cache is keyed by the work id alone, shared across
  // categories: the same title fetched under 全部 vs 最新 may carry
  // different cover URLs/candidates, and keying on them lost the
  // already-fetched poster (or pinned a logo placeholder) whenever
  // the category switched (Chen 2026-12-20). A forced retry still
  // bypasses and replaces the remembered path.
  //
  // The audited restricted / browser-imported sources are
  // the exception (#2986/#2993, generalized 2026-12-22):
  // their poster URL is the identity binding itself — a
  // corrected/shared-ad poster, a new category's poster or a
  // ranking-rail poster arrives under a different URL for the
  // same work id, and the id-only key kept serving the old
  // image file until a manual force refresh. Keying those
  // sources by work id + cover URL means a new poster is
  // fetched automatically and the old image can never
  // impersonate the new catalog. Jable keeps the id-only key
  // (device-verified normal).
  String _coverCacheKey(Drama drama) {
    final base = coverUrlKeyedSources.contains(drama.source)
        ? '${drama.stableId}\u0000${drama.cover.trim()}'
        : drama.stableId;
    // A WebView-captured poster is a different image source
    // than the cover address: key it separately so neither
    // paints the other's file.
    return drama.coverData.isEmpty
        ? base
        : '$base\u0000data:${drama.coverDataKey}';
  }

  /// Poster bytes captured inside the verified WebView
  /// (GetAV site-hosted covers): write them to a session
  /// file and serve that, instead of re-downloading the
  /// same address natively outside the WebView
  /// session/fingerprint, where the site challenges it and
  /// every 無碼 card stayed blank on iOS (Chen 2026-12-23).
  /// Strict shape only (bounded base64 JPEG); anything else
  /// falls through to the normal cover download.
  Future<String?> _coverDataPath(Drama drama, String key) async {
    final data = drama.coverData.trim();
    if (data.isEmpty || data.length > 240000) return null;
    List<int> bytes;
    try {
      bytes = base64Decode(data);
    } catch (_) {
      return null;
    }
    if (bytes.length < 1024 ||
        bytes.length > 180000 ||
        bytes[0] != 0xFF ||
        bytes[1] != 0xD8) {
      return null;
    }
    final digest = Object.hash(drama.stableId, drama.coverDataKey);
    final dir = Directory(
      path.join(Directory.systemTemp.path, 'dtv-cover-data'),
    );
    await dir.create(recursive: true);
    final file = File(
      path.join(dir.path, '${digest.toUnsigned(32).toRadixString(16)}.jpg'),
    );
    if (!await file.exists() || await file.length() != bytes.length) {
      await file.writeAsBytes(bytes, flush: true);
    }
    return _rememberCover(key, file.path);
  }

  @override
  bool coverCached(Drama drama) =>
      _coverPaths.containsKey(_coverCacheKey(drama));

  @override
  Future<String> cover(Drama drama, {bool force = false}) {
    if (!force) {
      final pending = _coverInFlight[_coverCacheKey(drama)];
      if (pending != null) return pending;
    }
    late final Future<String> request;
    request = _cover(drama, force: force).whenComplete(() {
      if (identical(_coverInFlight[_coverCacheKey(drama)], request)) {
        _coverInFlight.remove(_coverCacheKey(drama));
      }
    });
    if (!force) _coverInFlight[_coverCacheKey(drama)] = request;
    return request;
  }

  Future<String> _cover(Drama drama, {bool force = false}) async {
    final key = _coverCacheKey(drama);
    final known = force ? null : _coverPaths[key];
    if (known != null) {
      _authorize(drama.source);
      if (await File(known).exists()) {
        return _rejectPlaceholderCover(known);
      }
      _coverPaths.remove(key);
    }
    if (drama.coverData.isNotEmpty) {
      _authorize(drama.source);
      final captured = await _coverDataPath(drama, key);
      if (captured != null) return _rejectPlaceholderCover(captured);
    }
    final epoch = access?.profileEpoch;
    final result = await _call({
      'action': 'cover',
      'drama': drama.toJson(),
      'force': force,
    });
    final file = result['path'] as String? ?? '';
    if (file.isEmpty) throw AppFailure('海報暫不可用');
    if (result['heic'] != true && result['avif'] != true) {
      return _rememberCover(key, await _rejectPlaceholderCover(file));
    }
    String converted;
    try {
      converted = await _coverDecoder.convert(
        file,
        () => _call({'action': 'prepareCover', 'drama': drama.toJson()}),
        force: force,
      );
    } catch (error) {
      // Transcode failed on this platform (AVIF without dav1d in
      // the bundled FFmpeg blanks Windows posters whose download
      // succeeded). Walk the format/candidate fallback chain —
      // same-stem .jpg/.webp siblings, then the card's own
      // non-AVIF candidates — instead of leaving the card blank;
      // the original error stands when every fallback fails.
      final fallback = await _coverFormatFallback(drama, epoch);
      if (fallback == null) rethrow;
      return _rememberCover(key, await _rejectPlaceholderCover(fallback));
    }
    _authorize(drama.source);
    if (epoch != access?.profileEpoch) throw AppFailure('使用者已切換，請重新操作');
    return _rememberCover(key, await _rejectPlaceholderCover(converted));
  }

  /// A site no-poster placeholder must never reach the image
  /// widget: failing here lands the card on the title-artwork
  /// fallback (with its retry affordance) instead of a white
  /// card. The native pipeline rejects the same shape at
  /// download/cache; this is the display-layer backstop for any
  /// copy that still arrives (Chen 2026-12-26).
  Future<String> _rejectPlaceholderCover(String filePath) async {
    if (_placeholderClearedPaths.contains(filePath)) return filePath;
    if (await coverFileIsSitePlaceholder(filePath)) {
      throw AppFailure('海報為站方佔位圖');
    }
    _placeholderClearedPaths.add(filePath);
    if (_placeholderClearedPaths.length > 2000) {
      _placeholderClearedPaths.remove(_placeholderClearedPaths.first);
    }
    return filePath;
  }

  /// One bounded pass over [coverFormatFallbackAddresses] after a
  /// transcode failure. Each address is fetched natively with
  /// force (bypassing a cached AVIF copy and failure cooldowns);
  /// only a result that needs no transcoding is accepted.
  Future<String?> _coverFormatFallback(Drama drama, int? epoch) async {
    for (final address in coverFormatFallbackAddresses(
      drama.cover,
      drama.coverCandidates,
    )) {
      try {
        final result = await _call({
          'action': 'cover',
          'drama': {
            ...drama.toJson(),
            'cover': address,
            'coverCandidates': <String>[],
          },
          'force': true,
        });
        final file = result['path'] as String? ?? '';
        if (file.isEmpty || result['heic'] == true || result['avif'] == true) {
          continue;
        }
        _authorize(drama.source);
        if (epoch != access?.profileEpoch) {
          throw AppFailure('使用者已切換，請重新操作');
        }
        return file;
      } on AppFailure catch (error) {
        if (error.message == '使用者已切換，請重新操作') rethrow;
        continue;
      } catch (_) {
        continue;
      }
    }
    return null;
  }

  String _rememberCover(String key, String path) {
    _coverPaths.remove(key);
    _coverPaths[key] = path;
    if (_coverPaths.length > 2000) _coverPaths.remove(_coverPaths.keys.first);
    return path;
  }

  String _seriesCacheKey(int? epoch, String source, String id) =>
      '$epoch\u0000$source\u0000$id';

  @override
  Future<List<DramaSeason>> seasons(Drama drama) async {
    _authorize(drama.source);
    if (!supportsNativeSeriesSeasons(drama.source)) return const [];
    final epoch = access?.profileEpoch;
    final key = _seriesCacheKey(epoch, drama.source, drama.id);
    final now = DateTime.now();
    _seriesSeasonsCache.removeWhere(
      (_, entry) => !now.isBefore(entry.expiresAt),
    );
    final cached = _seriesSeasonsCache[key];
    if (cached != null) return cached.items;
    final pending = _seriesSeasonsInFlight[key];
    if (pending != null) return pending;
    final generation = _seriesCacheGeneration;
    final future = _fetchSeriesSeasons(drama, epoch, generation);
    _seriesSeasonsInFlight[key] = future;
    try {
      return await future;
    } finally {
      if (identical(_seriesSeasonsInFlight[key], future)) {
        _seriesSeasonsInFlight.remove(key);
      }
    }
  }

  Future<List<DramaSeason>> _fetchSeriesSeasons(
    Drama drama,
    int? epoch,
    int generation,
  ) async {
    late List<DramaSeason> items;
    var warning = '';
    if (PureCoreAdapter.isPureSource(drama.source)) {
      final seriesId = PureCoreAdapter.seriesIdOf(drama);
      if (seriesId.isEmpty) throw AppFailure('紅果作品資訊無效');
      try {
        // Bare series id only, never the hongguo: prefixed identity.
        final reply = await _pureInvoke('seriesSeasons', [
          seriesId,
        ], readScope: 'seasons-${drama.id}');
        items = List<DramaSeason>.unmodifiable(PureCoreAdapter.seasons(reply));
      } on FormatException catch (error) {
        throw AppFailure(error.message);
      } on AppFailure catch (error) {
        // The official same-IP series lookup rejects some series
        // (DISCOVERY_REJECTED / SERIES_REJECTED) even though detail and
        // playback work. Like the 1.0.7 native fallback, keep the
        // current season only and never fabricate siblings; the detail
        // page then shows no season selector instead of a red error.
        if (_hongguoStageSwitch(error)) {
          // JS stage cannot run (untrusted installed module in a build
          // without private staging rejects signed headers; empty-body
          // detail stage likewise). Switch to native seasons instead
          // of surfacing the JS error; header allowlist stays closed.
          try {
            final result = await _read('seasons-${drama.id}', {
              'action': 'seasons',
              'drama': drama.toJson(),
            });
            warning = result['warning']?.toString() ?? '';
            items = List<DramaSeason>.unmodifiable([
              for (final row in result['items'] as List? ?? const [])
                DramaSeason.fromJson(Map<String, dynamic>.from(row as Map)),
            ]);
            if (items.isEmpty) throw error;
          } on AppFailure catch (nativeError) {
            if (identical(nativeError, error)) rethrow;
            throw AppFailure(
              '${error.message}；原生季別階段失敗：${nativeError.message}',
            );
          }
        } else if (!error.message.contains('DISCOVERY_REJECTED') &&
            !error.message.contains('SERIES_REJECTED')) {
          rethrow;
        } else {
          items = List<DramaSeason>.unmodifiable([
            DramaSeason(
              drama: drama,
              number: drama.seriesSeasonNumber,
              label: drama.seriesSeasonNumber > 0
                  ? '第${drama.seriesSeasonNumber}季'
                  : '目前作品',
              playable: drama.episodes > 0,
            ),
          ]);
        }
      }
    } else {
      final result = await _read('seasons-${drama.id}', {
        'action': 'seasons',
        'drama': drama.toJson(),
      });
      warning = result['warning']?.toString() ?? '';
      items = List<DramaSeason>.unmodifiable([
        for (final row in result['items'] as List? ?? const [])
          DramaSeason.fromJson(Map<String, dynamic>.from(row as Map)),
      ]);
    }
    _authorize(drama.source);
    if (epoch != access?.profileEpoch) {
      throw AppFailure('使用者已切換，請重新操作');
    }
    // Do not cache a temporary native fallback or incomplete relationship.
    if (generation == _seriesCacheGeneration &&
        warning.trim().isEmpty &&
        items.any((season) => season.drama.id == drama.id) &&
        items.every((season) => season.drama.source == drama.source)) {
      final entry = _SeriesSeasonsCacheEntry(items);
      _seriesSeasonsCache[_seriesCacheKey(epoch, drama.source, drama.id)] =
          entry;
      // Redfruit's verified sibling list is shared by the official season IDs.
      if (drama.source == SourceSite.hongguo.id) {
        for (final season in items) {
          _seriesSeasonsCache[_seriesCacheKey(
                epoch,
                drama.source,
                season.drama.id,
              )] =
              entry;
        }
      }
      while (_seriesSeasonsCache.length > 128) {
        _seriesSeasonsCache.remove(_seriesSeasonsCache.keys.first);
      }
    }
    return items;
  }

  /// JS detail/seasons failures that switch to native stages instead
  /// of surfacing: EMPTY_RESPONSE (detail endpoint rejects legacy
  /// shape with HTTP 200 empty body), DTV_FETCH_HEADER_NOT_APPROVED
  /// (untrusted installed module, signed headers rejected locally),
  /// and HTTP_444 (Chen 2026-12-25 device: edge/risk-control reject
  /// of the JS detail/seasons request shape; same stage-switch
  /// recovery, never same-stage retry or session churn).
  static bool _hongguoStageSwitch(AppFailure error) {
    bool has(String marker) =>
        error.message.contains(marker) || error.code.contains(marker);
    return has('EMPTY_RESPONSE') ||
        has('DTV_FETCH_HEADER_NOT_APPROVED') ||
        has('HTTP_444');
  }

  /// JS detail first; on EMPTY_RESPONSE switch stage to native detail
  /// (V5-signed App detail, then SDK, then official web) instead of
  /// repeating the JS request. Chen 2026-12-24: registration and other
  /// stages succeed while detail alone returns HTTP 200 empty bodies,
  /// through resets and same-stage retries, so the defect is in the
  /// detail request shape/host/signing stage, not network or session.
  Future<DramaDetail> _pureDetail(Drama drama, String seriesId) async {
    try {
      final reply = await _pureInvoke('detail', [seriesId]);
      return PureCoreAdapter.detail(reply, drama);
    } on FormatException catch (error) {
      throw AppFailure(error.message);
    } on AppFailure catch (error) {
      // EMPTY_RESPONSE: detail endpoint rejects legacy shape.
      // DTV_FETCH_HEADER_NOT_APPROVED: installed module is untrusted
      // in this build (e.g. PR build without private staging over a
      // signing-injected formal install), so signed headers are
      // rejected before any request. Both switch stage to native
      // detail; the header allowlist itself stays fail-closed.
      if (!_hongguoStageSwitch(error)) {
        rethrow;
      }
      try {
        final reply = await _call({
          'action': 'detail',
          'drama': drama.toJson(),
        });
        return PureCoreAdapter.nativeDetail(reply, drama);
      } on FormatException catch (nativeError) {
        throw AppFailure('${error.message}；原生詳情階段失敗：${nativeError.message}');
      } on AppFailure catch (nativeError) {
        throw AppFailure('${error.message}；原生詳情階段失敗：${nativeError.message}');
      }
    }
  }

  @override
  Future<DramaDetail> detail(Drama drama) {
    _authorize(drama.source);
    final epoch = access?.profileEpoch ?? -1;
    final key = '$epoch\u0000${drama.source}\u0000${drama.id}';
    final now = DateTime.now();
    final cached = _detailCache[key];
    if (cached != null &&
        (!cached.completed || now.isBefore(cached.expiresAt))) {
      return cached.future;
    }
    _detailCache.remove(key);

    final completer = Completer<DramaDetail>();
    final entry = _DramaDetailCacheEntry(completer.future);
    _detailCache[key] = entry;
    _pruneDetailCache(keepKey: key);
    unawaited(() async {
      try {
        final store = access;
        if (!identical(store, access) || (store?.profileEpoch ?? -1) != epoch) {
          throw AppFailure('使用者已切換，請重新操作');
        }
        final DramaDetail value;
        if (PureCoreAdapter.isPureSource(drama.source)) {
          final seriesId = PureCoreAdapter.seriesIdOf(drama);
          if (seriesId.isEmpty) throw AppFailure('紅果作品資訊無效');
          value = await _pureDetail(drama, seriesId);
        } else {
          value = DramaDetail.fromJson(
            await _call({'action': 'detail', 'drama': drama.toJson()}),
          );
        }
        if ((access?.profileEpoch ?? -1) != epoch) {
          throw AppFailure('使用者已切換，請重新操作');
        }
        entry.completed = true;
        entry.expiresAt = DateTime.now().add(const Duration(seconds: 20));
        completer.complete(value);
      } catch (error, stack) {
        if (identical(_detailCache[key], entry)) _detailCache.remove(key);
        completer.completeError(error, stack);
      }
    }());
    return entry.future;
  }

  void _pruneDetailCache({required String keepKey}) {
    final now = DateTime.now();
    _detailCache.removeWhere(
      (key, entry) =>
          key != keepKey && entry.completed && !now.isBefore(entry.expiresAt),
    );
    while (_detailCache.length > 80) {
      final removable = _detailCache.keys.firstWhere(
        (key) => key != keepKey && (_detailCache[key]?.completed ?? false),
        orElse: () => keepKey,
      );
      if (removable == keepKey) break;
      _detailCache.remove(removable);
    }
  }

  @override
  Future<PlaybackPlan> resolve(
    Drama drama,
    Episode episode, {
    int quality = 0,
  }) async {
    _authorize(drama.source);
    final sequence = ++_playbackSequence;
    if (sequence != _playbackSequence) throw AppFailure('播放要求已取消');
    if (PureCoreAdapter.isPureSource(drama.source)) {
      return _purePlay(drama, episode, quality: quality);
    }
    return PlaybackPlan.fromJson(
      await _call({
        'action': 'resolve',
        'drama': drama.toJson(),
        'chapter': episode.raw,
        'index': episode.number,
        'quality': quality,
        'stripAds': _stripAds,
        'sequence': sequence,
      }),
    );
  }

  @override
  Future<PlaybackPlan> fallback(PlaybackPlan current) async =>
      PlaybackPlan.fromJson(
        await _call({
          'action': 'fallback',
          'stripAds': _stripAds,
          'session': current.session,
          'sequence': ++_playbackSequence,
        }),
      );
  @override
  Future<void> cancelPlayback() async {
    await _call({'action': 'cancelPlayback', 'sequence': ++_playbackSequence});
  }

  @override
  bool get supportsDownloads => !streamingOnly && (access?.canDownload ?? true);

  @override
  Future<List<DownloadJob>> downloads() async {
    if (streamingOnly) return [];
    final result = await _call({'action': 'downloads'});
    return (result['jobs'] as List? ?? [])
        .whereType<Map>()
        .map((value) => DownloadJob.fromJson(Map<String, dynamic>.from(value)))
        .where(
          (job) =>
              SourceSite.isAvailable(job.drama.source) &&
              (access == null || access!.allowsSource(job.drama.source)),
        )
        .toList();
  }

  @override
  Future<int> enqueueDownloads(
    DramaDetail detail,
    List<Episode> episodes, {
    int quality = 0,
  }) async {
    if (PureCoreAdapter.isPureSource(detail.drama.source)) {
      _authorize(detail.drama.source, download: true);
      throw AppFailure('紅果不支援下載，僅供線上播放');
    }
    _authorize(detail.drama.source, download: true);
    final epoch = access?.profileEpoch;
    await BackgroundDownloads.ensureStarted();
    if (epoch != access?.profileEpoch) throw AppFailure('使用者已切換，請重新操作');
    final result = await _call({
      'action': 'enqueueDownloads',
      'drama': detail.drama.toJson(),
      'quality': quality,
      'entries': episodes
          .map((episode) => {'chapter': episode.raw, 'index': episode.number})
          .toList(),
    });
    return intValue(result['added']);
  }

  @override
  Future<int> updateDownloadCollection(
    DramaDetail detail,
    List<Episode> episodes, {
    int quality = 0,
  }) async {
    if (PureCoreAdapter.isPureSource(detail.drama.source)) {
      _authorize(detail.drama.source, download: true);
      throw AppFailure('紅果不支援下載，僅供線上播放');
    }
    _authorize(detail.drama.source, download: true);
    final epoch = access?.profileEpoch;
    await BackgroundDownloads.ensureStarted();
    if (epoch != access?.profileEpoch) throw AppFailure('使用者已切換，請重新操作');
    final result = await _call({
      'action': 'enqueueDownloads',
      'force': true,
      'drama': detail.drama.toJson(),
      'quality': quality,
      'entries': episodes
          .map((episode) => {'chapter': episode.raw, 'index': episode.number})
          .toList(),
    });
    return intValue(result['added']);
  }

  @override
  Future<DownloadBatchResult> controlDownloadBatch(
    String command,
    List<String> ids, {
    Map<String, String> expectedVersions = const {},
  }) async {
    _downloadPermission();
    final epoch = access?.profileEpoch;
    if (ids.isEmpty || ids.length > 500) throw AppFailure('每批請選擇 1 至 500 個任務');
    final visible = (await downloads()).map((job) => job.id).toSet();
    if (ids.any((id) => !visible.contains(id))) {
      throw AppFailure('部分任務已刪除或目前使用者無權操作，請重新整理');
    }
    if (command == 'resume') await BackgroundDownloads.ensureStarted();
    if (epoch != access?.profileEpoch) throw AppFailure('使用者已切換，請重新操作');
    return DownloadBatchResult.fromJson(
      await _call({
        'action': 'controlDownloadBatch',
        'command': command,
        'jobIds': ids,
        if (expectedVersions.isNotEmpty) 'expectedVersions': expectedVersions,
      }),
    );
  }

  @override
  Future<void> controlDownloads(String command, {String id = ''}) async {
    _downloadPermission();
    if (command == 'resume' || command == 'resumeAll') {
      await BackgroundDownloads.ensureStarted();
    }
    if (access != null && !access!.profile.admin) {
      final visible = await downloads();
      if (command == 'pauseAll' || command == 'resumeAll') {
        for (final job in visible.where(
          (job) => command == 'pauseAll' ? job.active : job.resumable,
        )) {
          await _call({
            'action': 'controlDownloads',
            'command': command == 'pauseAll' ? 'pause' : 'resume',
            'jobId': job.id,
          });
        }
        return;
      }
      if (!visible.any((job) => job.id == id)) {
        throw AppFailure('目前使用者沒有此下載任務的權限');
      }
    }
    await _call({
      'action': 'controlDownloads',
      'command': command,
      'jobId': id,
    });
  }

  @override
  Future<PlaybackPlan?> localPlayback(Drama drama, Episode episode) async {
    // Existing downloaded files stay playable locally even though new
    // Hongguo downloads are refused; this never resolves online media.
    final result = await _call({
      'action': 'localPlayback',
      'drama': drama.toJson(),
      'index': episode.number,
    });
    if ((result['url'] as String? ?? '').isEmpty) return null;
    return PlaybackPlan.fromJson(result);
  }

  @override
  Future<PlaybackPlan> resolveOnline(
    Drama drama,
    Episode episode, {
    int quality = 0,
  }) async {
    _authorize(drama.source);
    final sequence = ++_playbackSequence;
    if (sequence != _playbackSequence) throw AppFailure('播放要求已取消');
    if (PureCoreAdapter.isPureSource(drama.source)) {
      return _purePlay(drama, episode, quality: quality);
    }
    return PlaybackPlan.fromJson(
      await _call({
        'action': 'resolve',
        'drama': drama.toJson(),
        'chapter': episode.raw,
        'index': episode.number,
        'quality': quality,
        'stripAds': _stripAds,
        'force': true,
        'sequence': sequence,
      }),
    );
  }

  @override
  Future<void> release(String session) async {
    if (session.isEmpty) {
      return;
    }
    try {
      await _call({'action': 'release', 'session': session});
    } catch (_) {}
  }
}
