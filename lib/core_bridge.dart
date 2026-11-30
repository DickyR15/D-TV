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
import 'background_downloads.dart';
import 'local_store.dart';
import 'app_build.dart';
import 'source_status.dart';
import 'source_module_import.dart';
import 'hongguo_bundled_module.dart';
import 'hongguo_imported_playback.dart';
import 'hongguo_imported_home.dart';
import 'hongguo_home_session.dart';
import 'ranking_models.dart';
import 'cover_decoder.dart';
import 'catalog_updates.dart';
import 'download_collections.dart';
import 'resource_settings.dart';
import 'diary_service.dart';
import 'ranking_search_cache.dart';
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
    source == 'hongguo' || source == 'duoduo';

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
  Future<void> clearSourceCache() async =>
      throw AppFailure('目前環境不支援清除片源快取');
  final catalogUpdates = CatalogUpdates();
  Future<void> cancelPreload() async {}
  /// Null means the current repository can attempt foreground preloading.
  String? preloadUnavailableReason(Drama drama) => null;
  Future<PlaybackPlan?> preload(
    Drama drama,
    Episode episode, {
    int quality = 0,
    bool online = false,
  }) async => null;
  Future<void> cancelCatalog() async {}
  Future<void> cancelSuggestions() async {}
  Future<void> cancelRecommendations() async {}
  Future<bool> hongguoDevices({bool register = false}) async => true;
  Future<Drama?> supplementMetadata(Drama drama) async => null;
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
  }) async => throw AppFailure('目前環境不支援片源管理');
  Future<SourceStatus> startAutomaticSourceCheck(String source) async =>
      startSourceJob(source, automaticSourceCheckOperation(source));
  Future<SourceStatus> cancelSourceJob(String source) async =>
      throw AppFailure('目前環境不支援片源管理');
  Future<List<String>> suggestions(String query) async => const [];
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
  }) => catalog(
    source,
    page: page,
    query: query,
    category: category,
    force: force,
  );
  Future<CatalogPage> cached(String source, {String category = ''});
  /// Fast first-screen snapshot. Implementations without a bounded native
  /// cache read may return null and keep using [cached].
  Future<CatalogPage?> cachedPreview(String source, {String category = ''}) async => null;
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
  NativeRepository({this.background = false});
  final bool background;
  LocalStore? access;
  final _readOwner = DateTime.now().microsecondsSinceEpoch.toString();
  int _readSequence = 0;
  final _activeReads = <String, int>{};
  final _detailCache = <String, _DramaDetailCacheEntry>{};
  final _hongguoHomeSession = HongguoHomeSession();
  final _seriesSeasonsCache = <String, _SeriesSeasonsCacheEntry>{};
  final _seriesSeasonsInFlight = <String, Future<List<DramaSeason>>>{};
  int _seriesCacheGeneration = 0;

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
  }) => _call({
    'action': 'cast',
    'command': command,
    if (device.isNotEmpty) 'device': device,
    if (drama != null) 'drama': drama.toJson(),
    if (episode != null) 'chapter': episode.raw,
    if (episode != null) 'index': episode.number,
    'quality': quality,
    'startMs': startMs,
  });

  @override
  Future<PlaybackPlan?> prepareHandoff(
    Drama drama,
    Episode episode, {
    int quality = 0,
  }) async {
    if (_usesImportedHongguoPlayback(drama)) return null;
    final data = await _read('handoff', {
      'action': 'prepareHandoff',
      'drama': drama.toJson(),
      'chapter': episode.raw,
      'index': episode.number,
      'quality': quality,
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
  Future<void> clearSourceCache() async {
    _adminPermission();
    await _coverDecoder.prepareForCacheClear();
    await _call({'action': 'clearSourceCache'});
    _coverPaths.clear();
    _detailCache.clear();
    _hongguoHomeSession.clear();
    _seriesCacheGeneration++;
    _seriesSeasonsCache.clear();
    _seriesSeasonsInFlight.clear();
    RankingSearchCache.clear();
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
        'session': '$_readOwner:$scope',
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
            'session': '$_readOwner:${entry.key}',
            'sequence': entry.value,
          });
        } catch (_) {}
      }),
    );
  }

  @override
  Future<void> cancelPreload() => _cancelReads('preload');

  @override
  String? preloadUnavailableReason(Drama drama) =>
      _usesImportedHongguoPlayback(drama) ? 'hongguo_js_foreground_only' : null;

  @override
  Future<PlaybackPlan?> preload(
    Drama drama,
    Episode episode, {
    int quality = 0,
    bool online = false,
  }) async {
    if (_usesImportedHongguoPlayback(drama)) return null;
    return PlaybackPlan.fromJson(
      await _read('preload', {
        'action': 'preload',
        'drama': drama.toJson(),
        'chapter': episode.raw,
        'index': episode.number,
        'quality': quality,
        'force': online || access?.canDownload == false,
      }),
    );
  }

  @override
  Future<void> cancelCatalog() => _cancelReads('catalog-');
  @override
  Future<void> cancelSuggestions() => _cancelReads('suggestions');
  @override
  Future<void> cancelRecommendations() => _cancelReads('recommendations-');

  @override
  Future<bool> hongguoDevices({bool register = false}) async {
    final result = await _call({
      'action': 'hongguoDevices',
      'force': register,
    });
    return result['ready'] == true;
  }

  @override
  Future<CatalogPage> recommendations(
    String genre, {
    bool more = false,
    bool force = false,
  }) async {
    _authorize('hongguo');
    return CatalogPage.fromJson(
      await _read('recommendations-$genre', {
        'action': 'recommendations',
        'category': genre,
        'command': more ? 'more' : '',
        'force': force,
      }),
    );
  }

  @override
  Future<Drama?> supplementMetadata(Drama drama) async {
    if (!(drama.source == 'hongguo' && drama.onlineDate.isEmpty ||
        drama.source == 'huangdou' &&
            (drama.heat.isEmpty || drama.vipStatus == null))) {
      return null;
    }
    final result = await _read('metadata', {
      'action': 'metadata',
      'drama': drama.toJson(),
    });
    return Drama.fromJson(Map<String, dynamic>.from(result['drama'] as Map));
  }

  @override
  Future<Drama> followCheck(Drama drama) async {
    _authorize(drama.source);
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
  }) async => RankingPage.fromJson(
    await _call({
      'action': 'rankings',
      'board': board,
      'page': page,
      'force': force,
    }),
  );

  @override
  Future<RankingPage?> cachedRankingTop100(String board) async =>
      RankingPage.fromJson(
        await _call({
          'action': 'rankings',
          'board': board,
          'page': 0,
          'cacheOnly': true,
        }),
      );

  @override
  Future<SourceStatus> sourceStatus(String source) async =>
      SourceStatus.fromJson(
        await _call({'action': 'sourceStatus', 'source': source}),
      );

  @override
  Future<SourceStatus> startSourceJob(
    String source,
    String operation, {
    Drama? drama,
  }) async {
    _authorize(source);
    if (drama != null && drama.source != source) throw AppFailure('片源與劇集不相符');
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
  Future<SourceStatus> cancelSourceJob(String source) async =>
      SourceStatus.fromJson(
        await _call({'action': 'cancelSourceJob', 'source': source}),
      );

  void _authorize(String source, {bool download = false}) {
    if (!SourceSite.isAvailable(source)) {
      throw AppFailure('目前版本不包含此片源');
    }
    if (access == null) return;
    if (access!.locked ||
        !access!.allowsSource(source) ||
        download && !access!.canDownload) {
      throw AppFailure('目前使用者沒有執行此操作的權限');
    }
  }

  void _downloadPermission() {
    if (access != null && (access!.locked || !access!.canDownload)) {
      throw AppFailure('目前使用者僅能線上觀看');
    }
  }

  @override
  Future<List<String>> suggestions(String query) async {
    _authorize('hongguo');
    final result = await _read('suggestions', {
      'action': 'suggestions',
      'query': query,
    });
    return (result['items'] as List? ?? []).whereType<String>().toList();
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

  Future<Map<String, dynamic>> hongguoCandidateReview({bool refresh = true}) {
    if (access == null) throw AppFailure('需要已登入的管理員權限');
    _adminPermission();
    return _call({'action': 'hongguoCandidateReview', 'command': refresh ? 'refresh' : 'cached'});
  }

  Future<Map<String, dynamic>> customSourcePreview(String script) {
    if (access == null) throw AppFailure('需要已登入的管理員權限');
    _adminPermission();
    return _call({'action': 'customSourcePreview', 'customScript': script});
  }

  /// Execute only the pinned module's offline home(false). No API transport
  /// or session credentials are passed to the isolated worker.
  Future<HongguoImportedHome> verifyHongguoOfflineHome() async {
    _authorize('hongguo');
    _adminPermission();
    final store = access!;
    final epoch = store.profileEpoch;
    bool valid() => identical(access, store) && !store.locked &&
        store.profile.admin && store.profileEpoch == epoch &&
        store.allowsSource('hongguo');
    final module = await readPreferredHongguo();
    if (!valid() || module == null) {
      throw AppFailure('指定免登入紅果模組尚未安裝或無效');
    }
    final item = ImportedSourceModule.inspect(module.bytes);
    if (!isPreferredHongguoModule(item)) {
      throw AppFailure('紅果模組識別無效');
    }
    final result = await customSourceInvoke(utf8.decode(module.bytes), 'home', [false]);
    if (!valid()) throw AppFailure('使用者已切換，請重新操作');
    final raw = result['json'];
    if (raw is! String) throw AppFailure('紅果 JS 首頁資料無效');
    final home = HongguoImportedHome.fromHome(item.digest, item.version, raw);
    DiaryService.add('[HongguoJS] stage=offline_home_verified source=${module.bundled ? 'bundled' : 'local'} categories=${home.categories.length}');
    return home;
  }

  /// Separately exercise the installed module's play contract in a worker
  /// with no network and synthetic IDs. This is not a playback resolver.
  Future<String> verifyHongguoOfflinePlay() async {
    _authorize('hongguo');
    _adminPermission();
    final store = access!;
    final epoch = store.profileEpoch;
    bool valid() => identical(access, store) && !store.locked &&
        store.profile.admin && store.profileEpoch == epoch &&
        store.allowsSource('hongguo');
    final module = await readPreferredHongguo();
    if (!valid() || module == null) {
      throw AppFailure('指定免登入紅果模組尚未安裝或無效');
    }
    DiaryService.add('[HongguoJS] stage=offline_play_probe_start network=false synthetic=true');
    final result = await customSourceInvoke(utf8.decode(module.bytes), 'play', [
      '官方直鏈',
      'https://hongguoduanju.com/player/$hongguoOfflineProbeSeries/$hongguoOfflineProbeVideo',
      [{'seriesId': hongguoOfflineProbeSeries}],
    ]);
    if (!valid()) throw AppFailure('使用者已切換，請重新操作');
    final raw = result['json'];
    if (raw is! String) throw AppFailure('紅果 JS 離線播放測試結果無效');
    final code = hongguoOfflinePlayProbeResult(raw);
    DiaryService.add('[HongguoJS] stage=offline_play_probe_returned network=false synthetic=true result=$code');
    return code;
  }

  static bool _mobileJSWorkerBusy = false;

  Future<Map<String, dynamic>> customSourceInvoke(String script, String method,
      List<dynamic> args, {String allowedHost = '', Map<String, String> publicPages = const {}}) async {
    if (access == null) throw AppFailure('需要已登入的管理員權限');
    _adminPermission();
    final epoch = access!.profileEpoch;
    if (Platform.isAndroid || Platform.isIOS) {
      if (_mobileJSWorkerBusy) throw AppFailure('JS 工作程序忙碌');
      if (allowedHost.isNotEmpty && publicPages.isNotEmpty) throw AppFailure('JS 網路模式不相容');
      const channel = MethodChannel('duanju/js-worker');
      final request = jsonEncode({'script': script, 'method': method, 'args': args,
        if (allowedHost.isNotEmpty) 'allowedHost': allowedHost,
        if (publicPages.isNotEmpty) 'publicPages': publicPages});
      if (utf8.encode(request).length > 1024 * 1024) throw AppFailure('JS 工作輸入過大');
      var calls = 0;
      var total = 0;
      var active = true;
      bool valid() => active && access != null && !access!.locked &&
          access!.profile.admin && access!.profileEpoch == epoch;
      _mobileJSWorkerBusy = true;
      try {
        channel.setMethodCallHandler((call) async {
          final raw = call.arguments;
          if (call.method != 'httpFetch' || !valid() || allowedHost.isEmpty ||
              raw is! String || utf8.encode(raw).length > 16 * 1024 || ++calls > 8) {
            throw PlatformException(code: 'JS_HTTP_DENIED');
          }
          final data = await _call({'action': 'customSourceHTTP',
            'customHost': allowedHost, 'customHTTP': raw});
          if (!valid()) throw PlatformException(code: 'JS_HTTP_CANCELLED');
          final reply = jsonEncode(data);
          final size = utf8.encode(reply).length;
          total += size;
          if (size > 512 * 1024 || total > 768 * 1024) {
            throw PlatformException(code: 'JS_HTTP_SIZE');
          }
          return reply;
        });
        final raw = await channel.invokeMethod<String>('evaluate', request)
            .timeout(const Duration(seconds: 38));
        if (!valid()) throw AppFailure('使用者已切換，請重新操作');
        if (raw == null || utf8.encode(raw).length > 256 * 1024) {
          throw AppFailure('JS 工作結果無效');
        }
        jsonDecode(raw);
        return {'json': raw, 'isolation': Platform.isAndroid ? 'android-isolated-service' : 'webkit-content-process',
          'network': allowedHost.isNotEmpty};
      } finally {
        active = false;
        channel.setMethodCallHandler(null);
        _mobileJSWorkerBusy = false;
      }
    }
    return _call({'action': 'customSourceInvoke', 'customScript': script,
      'customMethod': method, 'customArgs': args, 'customHost': allowedHost,
      if (publicPages.isNotEmpty) 'customPublicPages': publicPages});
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
      if (!unrestricted && access?.locked == true) throw AppFailure('請先解鎖目前使用者');
      if (action == 'clearSourceCache' || action == 'catPawRuntimeProbe' ||
          action == 'customSourcePreview' || action == 'customSourceInvoke' || action == 'customSourceHTTP' ||
          action == 'hongguoCandidateReview' || action == 'hongguoPublicPage') _adminPermission();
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
        'resolve',
        'preload',
        'prepareHandoff',
        'hongguoPublicPage',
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
          }.contains(input['action'])) {
        unawaited(
          _call({
            'action': 'cancelRead',
            'session': input['session'],
            'sequence': input['sequence'],
          }).catchError((Object _) => <String, dynamic>{}),
        );
      }
      throw AppFailure('片源回應逾時，請重試');
    } catch (_) {
      throw AppFailure('本機核心載入失敗，請使用完整安裝包重新安裝');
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
    if (build['allSources'] != allSourcesEnabled) {
      throw AppFailure('應用程式與原生核心的片源版本不一致，請使用完整安裝包重新安裝');
    }
    if (!background) await BackgroundDownloads.prepare();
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
    final result = await _read('categories-$source', {
      'action': 'categories',
      'source': source,
      'force': force,
    });
    final native = [
      for (final row in result['items'] as List? ?? const [])
        CatalogCategory.fromJson(Map<String, dynamic>.from(row as Map)),
    ];
    if (source == 'hongguo') {
      final store = access;
      if (store == null) return native;
      final epoch = store.profileEpoch;
      final explicit = store.hongguoImportedHome;
      if (explicit != null) return explicit.apply(native);
      if (background || !store.hongguoAutomaticHome) return native;
      final home = await _hongguoHomeSession.load(
        epoch: epoch,
        digest: preferredHongguoModuleDigest,
        force: force,
        valid: () => identical(access, store) &&
            store.profileEpoch == epoch && store.hongguoAutomaticHome,
        fetch: verifyHongguoOfflineHome,
      );
      _authorize(source);
      if (!identical(access, store) || store.profileEpoch != epoch) {
        throw AppFailure('使用者已切換，請重新操作');
      }
      return (store.hongguoImportedHome ??
          (store.hongguoAutomaticHome ? home : null))?.apply(native) ?? native;
    }
    return native;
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
  }) async => CatalogPage.fromJson(
    await _read('catalog-$source', {
      'action': 'catalog',
      'source': source,
      'page': page,
      'query': query,
      'category': category,
      'sort': sort,
      'force': force,
    }),
  );
  @override
  Future<CatalogPage> cached(String source, {String category = ''}) async =>
      CatalogPage.fromJson(
        await _read('cached-$source-$category', {
          'action': 'cached',
          'source': source,
          'category': category,
        }),
      );

  @override
  Future<CatalogPage?> cachedPreview(
    String source, {
    String category = '',
  }) async => CatalogPage.fromJson(
    await _read('cachedPreview-$source-$category', {
      'action': 'cachedPreview',
      'source': source,
      'category': category,
    }),
  );

  String _coverCacheKey(Drama drama) =>
      '${drama.stableId}\u0000${drama.cover}\u0000${drama.coverCandidates.join('\u0001')}';

  @override
  bool coverCached(Drama drama) => _coverPaths.containsKey(_coverCacheKey(drama));

  @override
  Future<String> cover(Drama drama, {bool force = false}) async {
    final key = _coverCacheKey(drama);
    final known = force ? null : _coverPaths[key];
    if (known != null) {
      _authorize(drama.source);
      if (await File(known).exists()) return known;
      _coverPaths.remove(key);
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
      return _rememberCover(key, file);
    }
    final converted = await _coverDecoder.convert(
      file,
      () => _call({'action': 'prepareCover', 'drama': drama.toJson()}),
      force: force,
    );
    _authorize(drama.source);
    if (epoch != access?.profileEpoch) throw AppFailure('使用者已切換，請重新操作');
    return _rememberCover(key, converted);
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
    _seriesSeasonsCache.removeWhere((_, entry) => !now.isBefore(entry.expiresAt));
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
    final result = await _read('seasons-${drama.id}', {
      'action': 'seasons',
      'drama': drama.toJson(),
    });
    _authorize(drama.source);
    if (epoch != access?.profileEpoch) {
      throw AppFailure('使用者已切換，請重新操作');
    }
    final items = List<DramaSeason>.unmodifiable([
      for (final row in result['items'] as List? ?? const [])
        DramaSeason.fromJson(Map<String, dynamic>.from(row as Map)),
    ]);
    // Do not cache a temporary native fallback or incomplete relationship.
    if (generation == _seriesCacheGeneration &&
        (result['warning']?.toString().trim().isEmpty ?? true) &&
        items.any((season) => season.drama.id == drama.id) &&
        items.every((season) => season.drama.source == drama.source)) {
      final entry = _SeriesSeasonsCacheEntry(items);
      _seriesSeasonsCache[_seriesCacheKey(epoch, drama.source, drama.id)] = entry;
      // Redfruit's verified sibling list is shared by the official season IDs.
      if (drama.source == SourceSite.hongguo.id) {
        for (final season in items) {
          _seriesSeasonsCache[_seriesCacheKey(epoch, drama.source, season.drama.id)] = entry;
        }
      }
      while (_seriesSeasonsCache.length > 128) {
        _seriesSeasonsCache.remove(_seriesSeasonsCache.keys.first);
      }
    }
    return items;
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
        final value = DramaDetail.fromJson(
          await _call({'action': 'detail', 'drama': drama.toJson()}),
        );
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
          key != keepKey &&
          entry.completed &&
          !now.isBefore(entry.expiresAt),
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
  bool _usesImportedHongguoPlayback(Drama drama) =>
      drama.source == 'hongguo' && (access?.hongguoImportedPlaybackDigest.isNotEmpty ?? false);

  Future<PlaybackPlan> _resolveImportedHongguo(Drama drama, Episode episode,
      {required bool online, required int quality}) async {
    _authorize(drama.source);
    _adminPermission();
    final store = access!;
    final epoch = store.profileEpoch;
    final digest = store.hongguoImportedPlaybackDigest;
    final sequence = ++_playbackSequence;
    void check() {
      if (store.locked || !store.profile.admin || store.profileEpoch != epoch ||
          store.hongguoImportedPlaybackDigest != digest || _playbackSequence != sequence) {
        throw AppFailure('紅果 JS 播放已取消或設定變更');
      }
    }
    if (!online && store.canDownload) {
      final local = await localPlayback(drama, episode);
      check();
      if (local != null) return local;
    }
    if (episode.vip) throw AppFailure('此分集需要平台授權');
    final ids = hongguoImportedEpisodeIds(drama, episode);
    if (ids == null) throw AppFailure('紅果分集識別無效，請重新整理詳情');
    DiaryService.add('[HongguoJS] stage=module_lookup sequence=$sequence');
    final module = await readPreferredHongguo(onStatus: (status) {
      DiaryService.add('[HongguoJS] stage=module_status result=$status sequence=$sequence');
    });
    check();
    if (module == null || digest != preferredHongguoModuleDigest) {
      throw AppFailure('指定紅果 JS 未封裝或本機檔案無效，請檢查紅果模組設定');
    }
    final bytes = module.bytes;
    DiaryService.add('[HongguoJS] stage=module_verified source=${module.bundled ? 'bundled' : 'local'} sequence=$sequence');
    try {
      return await resolveHongguoVerifiedPublicPlayback(
        seriesId: ids.$1, videoId: ids.$2, quality: quality,
        ensureCurrent: check,
        verifyPublicEpisode: () => _call({
          'action': 'hongguoPublicPage', 'drama': drama.toJson(),
          'chapter': episode.raw,
        }),
        invoke: (args, pages) => customSourceInvoke(
          utf8.decode(bytes), 'play', args, publicPages: pages),
        approve: (selected) async => PlaybackPlan.fromJson(await _call({
          'action': 'resolve',
          'command': 'importedHongguoPublic',
          'importedHongguoURL': selected,
          'drama': drama.toJson(), 'chapter': episode.raw, 'index': episode.number,
          'quality': quality, 'force': true, 'sequence': sequence,
        })),
        release: release,
        report: (stage) => DiaryService.add('[HongguoJS] stage=$stage sequence=$sequence'),
      );
    } on FormatException catch (error) {
      throw AppFailure(error.message);
    }
  }

  @override
  Future<PlaybackPlan> resolve(
    Drama drama,
    Episode episode, {
    int quality = 0,
  }) async {
    if (drama.source == 'hongguo') {
      DiaryService.add('[HongguoJS] stage=resolver_selection mode=${access?.hongguoPlaybackMode ?? 'no_store'} online=false');
    }
    if (_usesImportedHongguoPlayback(drama)) {
      return _resolveImportedHongguo(drama, episode, online: false, quality: quality);
    }
    return PlaybackPlan.fromJson(await _call({
      'action': 'resolve',
      'drama': drama.toJson(),
      'chapter': episode.raw,
      'index': episode.number,
      'quality': quality,
      'sequence': ++_playbackSequence,
    }));
  }
  @override
  Future<PlaybackPlan> fallback(PlaybackPlan current) async =>
      PlaybackPlan.fromJson(
        await _call({
          'action': 'fallback',
          'session': current.session,
          'sequence': ++_playbackSequence,
        }),
      );
  @override
  Future<void> cancelPlayback() async {
    await _call({'action': 'cancelPlayback', 'sequence': ++_playbackSequence});
  }

  @override
  bool get supportsDownloads => access?.canDownload ?? true;

  @override
  Future<List<DownloadJob>> downloads() async {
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
    if (drama.source == 'hongguo') {
      DiaryService.add('[HongguoJS] stage=resolver_selection mode=${access?.hongguoPlaybackMode ?? 'no_store'} online=true');
    }
    if (_usesImportedHongguoPlayback(drama)) {
      return _resolveImportedHongguo(drama, episode, online: true, quality: quality);
    }
    return PlaybackPlan.fromJson(await _call({
      'action': 'resolve',
      'drama': drama.toJson(),
      'chapter': episode.raw,
      'index': episode.number,
      'quality': quality,
      'force': true,
      'sequence': ++_playbackSequence,
    }));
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
