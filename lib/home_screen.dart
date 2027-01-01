import 'dart:async';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import 'app_layout.dart';
import 'app_update_service.dart';
import 'update_prompt_dialog.dart';
import 'update_download_dialog.dart';
import 'playback_failure_panel.dart';
import 'television_action_dialog.dart';
import 'app_bottom_navigation.dart';
import 'core_bridge.dart';
import 'catalog_filters.dart';
import 'catalog_browser.dart';
import 'catalog_sort.dart';
import 'catalog_sort_sheet.dart';
import 'recommendations_screen.dart';
import 'rankings_screen.dart';
import 'playback_launch_screen.dart';
import 'detail_screen.dart';
import 'local_store.dart';
import 'lan_screen.dart';
import 'models.dart';
import 'remote_widgets.dart';
import 'widgets.dart';
import 'vip_icon.dart';
import 'settings_screen.dart';
import 'player_shortcuts.dart';
import 'profiles_screen.dart';
import 'source_management_screen.dart';
import 'source_switcher_sheet.dart';
import 'human_verification.dart';
import 'human_verification_browse.dart';
import 'search_input.dart';
import 'drama_actions.dart';
import 'diary_service.dart';
import 'follow_updater.dart';
import 'library_updater.dart';
import 'saved_library.dart';
import 'ui_localization.dart';
import 'phone_search_dialog.dart';
import 'app_navigation.dart';
import 'ui_effects.dart';

const _androidPlayerEngine = String.fromEnvironment(
  'DTV_ANDROID_PLAYER',
  defaultValue: 'mpv_embed',
);

/// Search title/label naming the sources actually being searched
/// (e.g. 搜尋4K影視 on that source, 搜尋紅果 on Hongguo). The search
/// field itself shows no hint text; this only names the TV search
/// dialog title and the trigger's semantics label.
String searchPlaceholderForSources(List<SourceSite> sources) {
  final online = sources.where((source) => source.onlineSearch).toList();
  if (online.isEmpty) return '篩選本機已更新劇庫';
  // Naming every source overflowed the fixed-width TV search field
  // (搜尋紅果、韓小圈、愛看機器人…及本機劇庫); one or two sources keep
  // their names, larger groups collapse to 全部站源.
  final names = online.length > 2
      ? '全部站源'
      : online.map((source) => uiTraditional(source.name)).join('、');
  return online.length == sources.length ? '搜尋$names' : '搜尋$names及本機劇庫';
}

/// Whether a catalogue failure looks transient (connect refused/reset,
/// dial/DNS/TLS hiccup, timeout, upstream 502/503/504) and is worth a
/// bounded automatic retry instead of immediately showing the offline
/// panel. Chen 2026-12-19: 瀏覽偶爾出現含 connect 的離線畫面，切來切去
/// 又正常 — a one-off connect failure after the first successful load
/// had no retry, so it surfaced until switching tabs reloaded.
/// Cancellation, verification walls, login/VIP and sign-rotation
/// answers (403/458) are not transient here; retrying them in place
/// would not help and must keep their formal error. Go context
/// errors are the exception: the load catch already returns without
/// surfacing anything when the user switched away (generation
/// guard), so a "context canceled/deadline exceeded" that still
/// reaches classification is an internal timeout or a native
/// same-session cancellation of a load the user is still waiting
/// for (Chen 2026-12-19 recalled the offline text as "contxt off
/// 啥的") — retry it instead of showing the raw English error.
bool _isTransientCatalogError(String message) {
  final text = message.toLowerCase();
  if (text.contains('context canceled') ||
      text.contains('context cancelled') ||
      text.contains('context deadline')) {
    return true;
  }
  const excluded = [
    '已取消',
    'cancel',
    '403',
    '458',
    '驗證',
    'verification',
    '登入',
    'login',
    'vip',
    '付費',
  ];
  if (excluded.any(text.contains)) return false;
  const transient = [
    'connect',
    'dial',
    'timeout',
    'timed out',
    'deadline',
    'dns',
    'network',
    'eof',
    'reset by peer',
    'broken pipe',
    'temporarily',
    '連線失敗',
    '連接失敗',
    '連線逾時',
    '逾時',
    '超時',
    '暫時無法',
    'http 502',
    'http 503',
    'http 504',
    // 紅果 intermittent empty/cooldown answers when
    // switching back (Chen 2027-01-01: 切回紅果目錄載入
    // 失敗，點重試才正常）: bounded auto-retry instead of
    // surfacing the failure for a manual tap.
    'empty_response',
    'empty response',
    'http 444',
    'http 429',
    'http_444',
    'http_429',
    '502',
    '503',
    '504',
  ];
  return transient.any(text.contains);
}

/// User-facing catalogue error: raw Go dial/connect strings are not
/// shown verbatim; transient failures get a plain explanation (the
/// raw error still goes to the diagnostic log).
String _catalogErrorMessage(String message) {
  if (_isTransientCatalogError(message)) {
    return '連線暫時中斷，請稍後重試';
  }
  return message;
}

class HomeScreen extends StatefulWidget {
  const HomeScreen({super.key, required this.repository, required this.store});
  final AppRepository repository;
  final LocalStore store;
  @override
  State<HomeScreen> createState() => _HomeScreenState();
}

class _HomeScreenState extends State<HomeScreen> with WidgetsBindingObserver {
  static const _recommendationCategory = 'app:recommendations';
  static const _revealBatch = 60;
  final _search = TextEditingController();
  final FocusNode _desktopSearchFocus = FocusNode(debugLabel: 'desktop-search');
  final _scroll = ScrollController();
  final Map<int, FocusNode> _navigationFocusNodes = {};
  final RemoteGridFocusController _savedGridFocus = RemoteGridFocusController();
  Timer? _debounce;
  Timer? _localFilterDebounce;
  // Item 14 TV focus dwell detail preload: one speculative
  // detail at a time, latest focused card only.
  Timer? _detailPreloadTimer;
  String? _detailPreloadKey;
  bool _detailPreloadInFlight = false;
  Drama? _detailPreloadPending;
  final _detailPreloadFailedAt = <String, DateTime>{};
  // Last emptiness of the search box the page chrome was built for.
  // Typing only rebuilds the page when this flips (recent-search row
  // visibility); see _searchChanged.
  bool _searchEmpty = true;
  late SourceSite _source;
  bool _allSources = false;

  /// Verification sources already named by the 全部站源 reminder
  /// this app session: one dialog lists every enabled unverified
  /// source at once, and a listed source is never re-prompted in
  /// the same session (Chen 2026-12-24).
  final _verificationPrompted = <String>{};

  /// Sequential verification walk started from that dialog, or
  /// null when no walk is running. In-memory only, never
  /// persisted; [_verificationQueueReturnSource] is the
  /// 全部站源 representative to restore when the walk finishes
  /// or is cancelled from its queue bar.
  VerificationQueue? _verificationQueue;
  SourceSite? _verificationQueueReturnSource;

  /// Guards the reminder against stacking: re-selecting
  /// 全部站源 while a prompt check/dialog is already in flight
  /// must not open a second dialog.
  bool _verificationPromptOpen = false;
  List<Drama> _items = [];
  final Set<String> _ikanbotCountRequested = {};
  bool _loading = true;
  bool _loadingMore = false;
  bool _hasMore = true;
  String? _error;
  int _generation = 0;
  int _tab = 0;
  bool _initialTabResolved = false;
  bool _portraitBlurDefaultMigrationRequested = false;
  FormFactor? _lastFormFactor;
  String _submittedQuery = '';
  final _categorySelections = <String, String>{};
  late final CatalogBrowser _browser;
  final _verificationController = HumanVerificationCatalogController();
  bool _searchVisible = false;
  bool _categoriesLoading = false;
  // Last successfully fetched remote sort/filter groups per
  // source|category. A transient fetch failure must not make the
  // site's filter sections vanish from the sort sheet.
  final _lastFilterGroups = <String, List<CatalogFilterGroup>>{};
  String? _categoriesError;
  int _categoryGeneration = 0;
  late LibraryUpdater _updater;
  late FollowUpdater _followUpdater;
  late int _observedProfileEpoch;
  final _changedSources = <String>{};
  Timer? _cacheRefreshTimer;
  Timer? _watcherStartTimer;
  Timer? _catalogWarmupTimer;
  bool _catalogInitialized = false;
  // True once any catalogue load has produced items. Until then (first
  // install: no cache, device registration and the first signed
  // catalogue request all happen cold) a transient connection failure
  // is retried automatically instead of surfacing as an error the user
  // has to clear by switching tabs away and back.
  bool _catalogEverLoaded = false;
  bool _sourceWatcherStarted = false;
  bool _refreshingUpdatedCache = false;
  bool _showRecommendations = false;
  // Search results opened from a ranking should not change the selected board.
  bool _searchResultsOnCurrentTab = false;
  bool _catalogNeedsReload = false;
  bool _categoriesNeedsReload = false;
  String _sourceSignature = '';
  bool _catalogLoadScheduled = false;
  int _revealed = _revealBatch;
  int? _revealKey;
  bool _hiddenItems = false;
  List<Drama>? _visibleCacheItems;
  int? _visibleCacheKey;
  List<Drama> _visibleCache = const [];
  List<Drama>? _sortTooltipItems;
  int? _sortTooltipKey;
  String _sortTooltipCache = '';
  DateTime? _lastBackAt;
  DateTime? _lastHandledBackEventAt;
  DateTime? _ignoreExitPromptUntil;
  bool _playbackRouteActive = false;
  bool _exitConfirmationShowing = false;
  bool _homePopupOpen = false;
  bool _hasChildRoute = false;
  final FocusNode _homePopupUsersFocus = FocusNode(
    debugLabel: 'home-more-users',
  );
  final FocusNode _desktopShortcutFocus = FocusNode(
    debugLabel: 'desktop-shortcuts',
  );
  Timer? _startupFocusRetry;
  Timer? _appUpdateCheckTimer;
  bool _updateDialogOpen = false;
  DateTime? _lastAppUpdateCheckAt;
  bool _retryAppUpdateWhenResumed = false;
  PhoneSearchServer? _phoneSearchServer;
  StreamSubscription<String>? _phoneSearchSubscription;
  Future<PhoneSearchServer>? _phoneSearchServerStarting;

  bool get _isCatalogTab => _tab == 0 || _tab == 8;
  bool get _isRankingTab => _tab >= 4 && _tab <= 7;
  String? get _rankingBoardId => switch (_tab) {
    4 => 'hongguo-hot',
    5 => 'hongguo-real',
    6 => 'hongguo-ai',
    7 => 'hongguo-comic',
    _ => null,
  };

  List<SourceGroup> get _sourceGroups {
    final sources = widget.store.sources;
    final groups = SourceGroup.fromSources(sources);
    return [
      if (groups.length > 1) SourceGroup('all', '全部站源', sources),
      ...groups,
    ];
  }

  SourceGroup get _group =>
      _sourceGroups
          .where((group) => group.id == (_allSources ? 'all' : _source.groupId))
          .firstOrNull ??
      SourceGroup(_source.groupId, _source.groupName, [_source]);

  /// Single verification-walled source selected: its catalog is the
  /// embedded WebView view on this 瀏覽 page (Chen 2026-12-20), not
  /// the native catalog. Null for every other group, including
  /// 全部站源 aggregation.
  String? get _verificationSourceId =>
      !_allSources &&
          _group.sources.length == 1 &&
          sourceCatalogInWebView(_group.sources.single.id)
      ? _group.sources.single.id
      : null;
  bool get _onlineSearch => _group.sources.any((source) => source.onlineSearch);
  bool get _searchSuggestions =>
      _group.sources.any((source) => source.searchSuggestions);

  /// Suggestions follow the single selected source; a multi-source group
  /// keeps Hongguo (JS module) suggestions.
  Future<List<String>> Function(String)? get _suggestionsClosure {
    if (!_searchSuggestions) return null;
    final sources = _group.sources;
    if (sources.length == 1) {
      final source = sources.single.id;
      return (query) => widget.repository.suggestions(query, source: source);
    }
    return widget.repository.suggestions;
  }

  String get _searchHint => searchPlaceholderForSources(_group.sources);

  String get _category {
    var stored = _categorySelections[_group.id] ?? '';
    // Renamed chips (chaoliu H動畫→H動漫, ppp 中國成人影片→
    // 中國AV, Chen #2993): a stored selection follows the rename
    // so it still matches a chip instead of resetting to the
    // default section.
    if (stored.startsWith('category:') && _group.sources.length == 1) {
      final renamed =
          renamedCategorySelections[_group.sources.single.id]?[stored.substring(
            'category:'.length,
          )];
      if (renamed != null) stored = 'category:$renamed';
      // Retired MissAV chips （今日/本週/本月熱門/無碼流出， Chen
      // 2026-12-22) land on 最近更新 so the chip highlight and
      // the loaded catalog agree.
      if (_group.sources.single.id == 'missav') {
        final legacy =
            missAVLegacyChipSelections[stored.substring('category:'.length)];
        if (legacy != null) stored = 'category:$legacy';
      }
    }
    // Sources whose 全部 duplicated their default section have no
    // 全部 chip (XMOREX Chen 2026-12-21; chaoliu/ppp/MissAV
    // restricted audit 2026-12-22): an empty/legacy selection
    // lands on the default section instead of an unlabelled
    // 全部 catalog.
    if (stored.isEmpty && _group.sources.length == 1) {
      final fallback = switch (_group.sources.single.id) {
        'xmorex' => 'category:最近更新',
        'chaoliu' => 'category:中文字幕',
        'ppp' => 'category:最新上架',
        'missav' => 'category:最近更新',
        'jinguo' => 'category:推薦',
        _ => '',
      };
      if (fallback.isNotEmpty) return fallback;
    }
    return stored;
  }

  bool get _noAllChip =>
      _group.sources.length == 1 &&
      const {
        'xmorex',
        'chaoliu',
        'ppp',
        'missav',
        // 禁果 chips are 推薦/熱度 plus the site sections; 全部
        // would duplicate 推薦.
        'jinguo',
      }.contains(_group.sources.single.id);

  bool get _isDuoduoCatalog =>
      _group.sources.length == 1 && _group.sources.single.id == 'duoduo';

  /// Single-source manifest preset catalog (kkys/fourkvm) with remote
  /// sort/filter groups; '' for every other group.
  String get _manifestFilterSource =>
      _group.sources.length == 1 &&
          const {
            'kkys',
            'fourkvm',
            'xykk',
            'nunuyy',
          }.contains(_group.sources.single.id)
      ? _group.sources.single.id
      : '';

  /// Single-source catalog whose filters are remote (manifest presets,
  /// Duoduo's verified year/area/class, gimyai 類型/地區/年份
  /// — Chen 2026-12-21 — XMOREX 素人/無碼 plus sex8zy zone
  /// subcategories — Chen 2026-12-21 — and 123AV 業餘/無碼
  /// subcategories plus rou site sort, audit B 2026-12-22):
  /// selections are sent to the host and changing them reloads
  /// the catalog.
  String get _remoteFilterSource => _manifestFilterSource.isNotEmpty
      ? _manifestFilterSource
      : _isDuoduoCatalog
      ? 'duoduo'
      : _group.sources.length == 1 &&
            const {
              'gimyai',
              'maple',
              'xmorex',
              'sex8zy',
              // Restricted audit 2026-12-22: panel selections
              // reload the catalog from the host.
              'missav',
              'ppp',
              'madou',
              'dsd',
              'yeguo',
              'huangju',
              'jinguo',
              // 黃果 AI remote sort （熱門/最新） and 黃果影片
              // harvested Sort/Tags reload from the host
              // (audit 2026-12-24).
              'huangguoai',
              'huangguo-video',
              '123av',
              'rou',
              'shise',
            }.contains(_group.sources.single.id)
      ? _group.sources.single.id
      : '';

  /// Single-source native catalog with local filter groups derived
  /// from loaded metadata (hongguo/hanxiaoquan/ikanbot): selections
  /// apply locally in sortCatalog and never reach the host.
  String get _localFilterSource =>
      _group.sources.length == 1 &&
          const {
            'hongguo',
            'hanxiaoquan',
            'ikanbot',
            // 黃果 AI moved to remote sort 2026-12-24: no
            // local panel groups for it.
          }.contains(_group.sources.single.id)
      ? _group.sources.single.id
      : '';
  String get _duoduoCategoryId => _isDuoduoCatalog
      ? _browser.sourceCategoryId(_group, _category, 'duoduo')
      : '';

  String get _duoduoSort {
    if (!_isDuoduoCatalog) return '';
    return switch (widget.store.catalogView.duoduoSort) {
      CatalogSort.latest => 'time',
      CatalogSort.score => 'score',
      // The supplied site URLs use year only for Movies. Series, Anime and
      // Variety intentionally use the site's score endpoint for this option.
      CatalogSort.year => _duoduoCategoryId == '1' ? 'year' : 'score',
      CatalogSort.popular ||
      CatalogSort.source ||
      CatalogSort.date ||
      CatalogSort.name ||
      CatalogSort.season ||
      CatalogSort.heat ||
      CatalogSort.views => 'hits',
    };
  }

  List<CatalogCategory> get _categories => _browser.categories(_group);
  String get _displayCategory =>
      _showRecommendations ? _recommendationCategory : _category;
  List<CatalogCategory> get _displayCategories => [
    // XMOREX top level is only 最近更新/無碼/素人 (Chen
    // 2026-12-21): no 全部 chip duplicating 最近更新.
    if (!_noAllChip) CatalogCategory.all,
    if (_group.id == 'hongguo')
      const CatalogCategory(_recommendationCategory, '推薦'),
    ..._categories.where((entry) => entry.id.isNotEmpty),
  ];

  Future<void> _loadCategories({
    bool force = false,
    bool cacheOnly = false,
  }) async {
    _categoriesNeedsReload = false;
    if (_verificationSourceId != null) return;
    final generation = ++_categoryGeneration;
    final group = _group;
    setState(() {
      _categoriesLoading = true;
      _categoriesError = null;
    });
    final error = await _browser.loadCategories(
      group,
      force: force,
      cacheOnly: cacheOnly,
      onCacheLoaded: () {
        if (!mounted ||
            generation != _categoryGeneration ||
            group.id != _group.id) {
          return;
        }
        // Show local category names after the menu paints, without waiting for
        // the native bridge to decode the full cached catalog.
        setState(() {});
      },
    );
    if (!mounted ||
        generation != _categoryGeneration ||
        group.id != _group.id) {
      return;
    }
    setState(() {
      _categoriesLoading = false;
      _categoriesError = error;
    });
    if (!_showRecommendations &&
        _category.isNotEmpty &&
        !_categories.any((entry) => entry.id == _category)) {
      _changeCategory('');
    }
  }

  void _updateChanged() {
    if (mounted) setState(() {});
  }

  void _resetProfileScopedUpdaters() {
    _updater.removeListener(_updateChanged);
    _updater.dispose();
    _followUpdater.dispose();
    _updater = LibraryUpdater(
      widget.repository,
      widget.store,
      onCatalogChanged: _catalogUpdated,
    )..addListener(_updateChanged);
    _followUpdater = FollowUpdater(widget.repository, widget.store)..start();
    if (_sourceWatcherStarted) _updater.startWatching();
  }

  /// Refresh profile-scoped UI and background services whenever the active
  /// account epoch changes, even if its allowed source list is unchanged.
  void _sourcesChanged() {
    if (!mounted) return;
    final visible = widget.store.sources;
    final signature = visible.map((site) => site.id).join(',');
    final epoch = widget.store.profileEpoch;
    final profileChanged = epoch != _observedProfileEpoch;
    if (!profileChanged && signature == _sourceSignature) return;
    final wasEmpty = _sourceSignature.isEmpty;
    _sourceSignature = signature;

    if (profileChanged) {
      _observedProfileEpoch = epoch;
      _resetProfileScopedUpdaters();

      // Search/category preferences and source selection belong to the active
      // profile. Invalidate any in-flight load from the previous account.
      _source = SourceSite.byId(widget.store.source);
      _allSources = widget.store.catalogView.allSources;
      _search.clear();
      _submittedQuery = '';
      _searchVisible = false;
      _categorySelections.clear();
      _showRecommendations = false;
      _searchResultsOnCurrentTab = false;
      _catalogNeedsReload = false;
      _categoriesNeedsReload = false;
      _categoriesLoading = false;
      _categoriesError = null;
      _generation++;
      _categoryGeneration++;
      _catalogInitialized = false;
      _catalogEverLoaded = false;
      _changedSources.clear();
      _cacheRefreshTimer?.cancel();
      _cacheRefreshTimer = null;
      _visibleCacheItems = null;
      _visibleCacheKey = null;
      _visibleCache = const [];
      _revealed = _revealBatch;
      _revealKey = null;
      _hiddenItems = false;
    }

    if (visible.isEmpty) {
      setState(() {
        _items = [];
        _hasMore = false;
        _loading = false;
        _loadingMore = false;
        _error = null;
      });
      return;
    }

    if (profileChanged) {
      setState(() {
        _items = [];
        _hasMore = true;
        _loading = true;
        _loadingMore = false;
        _error = null;
      });
      if (_isCatalogTab) {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted && _isCatalogTab) _ensureCatalogInitialized();
        });
      }
      return;
    }

    final allowed = visible.map((site) => site.id).toSet();
    if (!wasEmpty &&
        allowed.contains(_source.id) &&
        _source.id == widget.store.source) {
      // The active source can stay the same while the available source list
      // changes. Invalidate the aggregate catalog's filtered cache as well.
      setState(() {
        _visibleCacheItems = null;
        _visibleCacheKey = null;
        _visibleCache = const [];
      });
      return;
    }
    _changeSource(SourceSite.byId(widget.store.source));
  }

  void _catalogUpdated(String source) {
    if (!mounted) return;
    _changedSources.add(source);
    _cacheRefreshTimer?.cancel();
    _cacheRefreshTimer = Timer(const Duration(milliseconds: 100), () {
      unawaited(_reloadUpdatedCache());
    });
  }

  Future<void> _reloadUpdatedCache() async {
    if (_refreshingUpdatedCache) return;
    _refreshingUpdatedCache = true;
    final epoch = widget.store.profileEpoch;
    try {
      while (mounted &&
          _changedSources.isNotEmpty &&
          epoch == widget.store.profileEpoch) {
        final sources = Set.of(_changedSources);
        _changedSources.clear();
        final updates = <String, Drama>{};
        for (final source in sources) {
          if (!widget.store.allowsSource(source)) continue;
          try {
            final cached = await _browser.cached(source);
            for (final drama in cached.items) {
              if (widget.store.allowsSource(drama.source)) {
                updates[drama.id] = drama;
              }
            }
          } catch (error) {
            // Advisory background refresh: a cache read hiccup must not
            // replace the browse page with an offline panel (it did
            // whenever the visible list happened to be empty).
            DiaryService.add(
              '[Catalog] updated_cache_read_failed source=$source '
              'error=$error',
            );
          }
        }
        if (!mounted || epoch != widget.store.profileEpoch) return;
        // A background cache read can temporarily return no rows while a source
        // refresh is writing its catalog. Never replace visible data with that
        // empty snapshot; only merge and persist when there is actual data.
        if (updates.isNotEmpty) {
          _browser.updateDramas(updates.values);
          setState(() {
            _items = [
              for (final item in _items)
                updates[item.id] == null ? item : item.merge(updates[item.id]!),
            ];
          });
          await saveUserChange(
            context,
            () => widget.store.refreshDramas(updates.values),
          );
        }
        if (!mounted || epoch != widget.store.profileEpoch) return;
        if (_group.sources.any((source) => sources.contains(source.id))) {
          await Future.wait([
            _loadCategories(cacheOnly: true),
            if (updates.isNotEmpty &&
                !_loading &&
                !_loadingMore &&
                (!_onlineSearch || _search.text.trim().isEmpty))
              _load(cacheOnly: true),
          ]);
        }
      }
    } finally {
      _refreshingUpdatedCache = false;
    }
  }

  void _changeGroup(SourceGroup group) {
    final changed = _group.id != group.id;
    if (changed) {
      // A manual source switch during a sequential verification
      // walk is the user taking over: end the walk silently and
      // go where they picked (Chen 2026-12-24). Queue-internal
      // switches call _changeSource directly, never this.
      _cancelVerificationQueue(reason: 'manual', returnToAllSources: false);
      _changeSource(group.sources.first, allSources: group.id == 'all');
    }
    // Chen 2026-12-20: selecting a verification-walled source shows
    // its catalog on this 瀏覽 page (embedded WebView view; human
    // verification appears in place only when the site demands it,
    // then the catalog loads automatically). Selecting 全部站源
    // prompts for enabled sources that still need verification —
    // including re-selecting 全部站源 while already on it (the app
    // restores into 全部站源， so a changed-only gate meant the
    // reminder never fired for never-opened sources, Chen
    // 2026-12-23). One dialog lists every enabled unverified
    // source and starting walks them sequentially (Chen
    // 2026-12-24); the per-session prompted set keeps listed
    // sources from prompting again. No settings entry, no
    // separate verification page.
    if (group.id == 'all') {
      unawaited(_promptPendingVerification());
    }
  }

  Future<void> _promptPendingVerification() async {
    if (_verificationPromptOpen || (_verificationQueue?.isActive ?? false)) {
      return;
    }
    _verificationPromptOpen = true;
    try {
      // Only enabled sources may prompt (Chen 2026-12-23
      // clarification): a verification/advanced source the user
      // has not switched on never prompts from 全部站源 and never
      // appears in the reminder. store.sources is already the
      // enabled list; the explicit sourceEnabled filter keeps
      // that guarantee independent of list construction.
      final enabledIds = {
        for (final source in widget.store.sources)
          if (widget.store.sourceEnabled(source.id)) source.id,
      };
      final pendingAll = <SourceSite>[];
      for (final source in widget.store.sources) {
        if (await humanVerificationPending(source.id)) pendingAll.add(source);
      }
      final eligibleIds = verificationPromptEligible([
        for (final source in pendingAll) source.id,
      ], enabledIds).toSet();
      // One dialog lists every enabled unverified source not yet
      // named this session (Chen 2026-12-24); listed sources are
      // recorded at once so re-entering 全部站源 never re-prompts
      // them, whichever button the user picks.
      final pending = [
        for (final source in pendingAll)
          if (eligibleIds.contains(source.id) &&
              !_verificationPrompted.contains(source.id))
            source,
      ];
      if (!mounted || !_allSources) return;
      DiaryService.add(
        '[VerifyPrompt] pending=${pending.length} '
        'prompted=${_verificationPrompted.length} '
        'listed=${pending.map((source) => source.id).join(',')}',
      );
      if (pending.isEmpty) return;
      _verificationPrompted.addAll(pending.map((source) => source.id));
      final names = [
        for (final source in pending)
          uiTraditional(
            humanVerificationConfigs[source.id]?.name ?? source.name,
          ),
      ];
      final go = await showDialog<bool>(
        context: context,
        builder: (dialogContext) => AlertDialog(
          key: const ValueKey('verification-prompt-dialog'),
          title: const Text('需要人工驗證'),
          content: ConstrainedBox(
            constraints: BoxConstraints(
              maxHeight: MediaQuery.sizeOf(dialogContext).height * 0.6,
            ),
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text(
                    '以下站源尚未完成人工驗證。開始後會逐站開啟驗證頁，'
                    '每站完成後自動前往下一站，全部完成後回到全部站源目錄；'
                    '中途可跳過此站或取消。',
                  ),
                  const SizedBox(height: 12),
                  for (final name in names) Text('・$name'),
                ],
              ),
            ),
          ),
          actions: [
            TextButton(
              key: const ValueKey('verification-prompt-later'),
              onPressed: () => Navigator.of(dialogContext).pop(false),
              child: const Text('稍後'),
            ),
            FilledButton(
              key: const ValueKey('verification-prompt-start'),
              autofocus: AppLayout.isTelevision(dialogContext),
              onPressed: () => Navigator.of(dialogContext).pop(true),
              child: Text('開始驗證（${pending.length}站）'),
            ),
          ],
        ),
      );
      if (!mounted || go != true || !_allSources) return;
      _startVerificationQueue(pending);
    } finally {
      _verificationPromptOpen = false;
    }
  }

  void _startVerificationQueue(List<SourceSite> pending) {
    if (pending.isEmpty || (_verificationQueue?.isActive ?? false)) return;
    final queue = VerificationQueue([for (final source in pending) source.id]);
    _verificationQueue = queue;
    _verificationQueueReturnSource = _source;
    DiaryService.add(
      '[VerifyQueue] start total=${queue.total} '
      'ids=${queue.sourceIds.join(',')}',
    );
    // First source: its 瀏覽 catalog view starts verification in
    // place; entering that catalog advances the queue.
    _changeSource(pending.first);
  }

  /// Catalog of the queue's current source was entered (its
  /// verification passed): switch to the next source after this
  /// frame, or finish back on 全部站源. A cancel/skip/manual
  /// switch landing in the same frame wins over the advance.
  void _verificationQueueCatalogEntered(String sourceId) {
    if (_verificationQueue?.currentId != sourceId ||
        _source.id != sourceId ||
        _allSources) {
      return;
    }
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted ||
          _verificationQueue?.currentId != sourceId ||
          _source.id != sourceId ||
          _allSources) {
        return;
      }
      _advanceVerificationQueue(skipped: false);
    });
  }

  void _advanceVerificationQueue({required bool skipped}) {
    final queue = _verificationQueue;
    if (queue == null || !queue.isActive) return;
    final fromId = queue.currentId;
    final position = queue.position;
    final nextId = skipped ? queue.skip() : queue.advance();
    if (skipped) {
      DiaryService.add(
        '[VerifyQueue] skip from=$fromId to=${nextId ?? '-'} '
        'index=$position/${queue.total}',
      );
    }
    if (nextId != null) {
      if (!skipped) {
        DiaryService.add(
          '[VerifyQueue] advance from=$fromId to=$nextId '
          'index=$position/${queue.total}',
        );
      }
      final next =
          widget.store.sources
              .where((source) => source.id == nextId)
              .firstOrNull ??
          SourceSite.byId(nextId);
      _changeSource(next);
      return;
    }
    final total = queue.total;
    final returnSource = _verificationQueueReturnSite();
    _verificationQueue = null;
    _verificationQueueReturnSource = null;
    DiaryService.add('[VerifyQueue] finish total=$total from=$fromId');
    // Direct _changeSource (not _changeGroup): returning to
    // 全部站源 after the walk must not re-open the reminder.
    _changeSource(returnSource, allSources: true);
  }

  void _cancelVerificationQueue({
    required String reason,
    required bool returnToAllSources,
  }) {
    final queue = _verificationQueue;
    if (queue == null || !queue.isActive) {
      _verificationQueue = null;
      _verificationQueueReturnSource = null;
      return;
    }
    DiaryService.add(
      '[VerifyQueue] cancel at=${queue.currentId} '
      'index=${queue.position}/${queue.total} reason=$reason',
    );
    queue.cancel();
    final returnSource = _verificationQueueReturnSite();
    _verificationQueue = null;
    _verificationQueueReturnSource = null;
    if (returnToAllSources) {
      _changeSource(returnSource, allSources: true);
    }
  }

  /// 全部站源 representative captured at walk start, unless it
  /// was disabled meanwhile — then the first enabled source.
  SourceSite _verificationQueueReturnSite() {
    final captured = _verificationQueueReturnSource;
    if (captured != null &&
        widget.store.sources.any((source) => source.id == captured.id)) {
      return captured;
    }
    return widget.store.sources.firstOrNull ?? _source;
  }

  /// 連續驗證 i/N bar above the current queue source's catalog:
  /// skip this source, or cancel the whole walk back to
  /// 全部站源. A failed verification simply stays here, so the
  /// source's own retry and this skip/cancel remain available.
  Widget _verificationQueueBar(String sourceId) {
    final queue = _verificationQueue!;
    final name = uiTraditional(
      humanVerificationConfigs[sourceId]?.name ??
          SourceSite.byId(sourceId).name,
    );
    return Padding(
      key: const ValueKey('verification-queue-bar'),
      padding: const EdgeInsets.fromLTRB(16, 8, 8, 0),
      child: Row(
        children: [
          Expanded(
            child: Text(
              '連續驗證 ${queue.position}/${queue.total}・$name',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: Theme.of(context).textTheme.titleSmall,
            ),
          ),
          TextButton(
            key: const ValueKey('verification-queue-skip'),
            onPressed: () => _advanceVerificationQueue(skipped: true),
            child: const Text('跳過此站'),
          ),
          TextButton(
            key: const ValueKey('verification-queue-cancel'),
            onPressed: () => _cancelVerificationQueue(
              reason: 'button',
              returnToAllSources: true,
            ),
            child: const Text('取消'),
          ),
        ],
      ),
    );
  }

  void _changeCategory(String category) {
    final wasSearchResults = _searchResultsOnCurrentTab;
    if (wasSearchResults) {
      setState(() {
        _searchResultsOnCurrentTab = false;
        _catalogNeedsReload = false;
        _tab = AppLayout.isTelevision(context) ? 8 : 0;
        _search.clear();
        _searchVisible = false;
        _submittedQuery = '';
        _items = [];
        _hasMore = true;
        _error = null;
      });
    }
    if (category == _recommendationCategory && _group.id == 'hongguo') {
      if (_showRecommendations) return;
      _pauseCatalog();
      setState(() {
        _showRecommendations = true;
        _search.clear();
        _searchVisible = false;
        _submittedQuery = '';
      });
      return;
    }
    if (_category == category && !_showRecommendations) {
      if (wasSearchResults) _load(useCache: true);
      return;
    }
    _debounce?.cancel();
    setState(() {
      _showRecommendations = false;
      _categorySelections[_group.id] = category;
      if (_onlineSearch) {
        _search.clear();
        _submittedQuery = '';
      }
      _items = [];
      _hasMore = true;
      _error = null;
    });
    if (_scroll.hasClients) _scroll.jumpTo(0);
    _load(useCache: true);
  }

  void _swipeCategory(DragEndDetails details) {
    final velocity = details.primaryVelocity ?? 0;
    if (velocity.abs() < 240) return;
    final categories = _displayCategories;
    final index = categories.indexWhere(
      (entry) => entry.id == _displayCategory,
    );
    final next = index + (velocity < 0 ? 1 : -1);
    if (next >= 0 && next < categories.length) {
      _changeCategory(categories[next].id);
    }
  }

  void _toggleSearch() {
    if (AppLayout.isTelevision(context)) {
      _televisionSearch();
      return;
    }
    if (_showRecommendations) _changeCategory('');
    final hadQuery = _search.text.isNotEmpty;
    setState(() {
      _searchVisible = !_searchVisible;
      if (!_searchVisible) _search.clear();
    });
    if (!_searchVisible && hadQuery) _searchChanged('');
  }

  void _desktopNavigate(int tab) {
    if (!AppLayout.isDesktopPlatform || AppLayout.isTelevision(context)) return;
    _selectNavigationDestination(tab);
  }

  void _focusDesktopSearch() {
    if (!AppLayout.isDesktopPlatform ||
        AppLayout.isTelevision(context) ||
        widget.store.sources.isEmpty) {
      return;
    }
    if (!_isCatalogTab && !_isRankingTab) _selectCatalogTab(0);
    if (_showRecommendations) _changeCategory('');
    setState(() => _searchVisible = true);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && _searchVisible && _desktopSearchFocus.canRequestFocus) {
        _desktopSearchFocus.requestFocus();
      }
    });
  }

  Future<void> _showDesktopShortcutHelp() async {
    if (!mounted || !AppLayout.isDesktopPlatform) return;
    Widget shortcutRow(String shortcut, String action) => Padding(
      padding: const EdgeInsets.symmetric(vertical: 5),
      child: Row(
        children: [
          SizedBox(
            width: 148,
            child: Text(
              shortcut,
              style: const TextStyle(fontWeight: FontWeight.w600),
            ),
          ),
          Expanded(child: Text(action)),
        ],
      ),
    );
    await showDialog<void>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: const Text('桌面快捷鍵'),
        content: SizedBox(
          width: 480,
          child: SingleChildScrollView(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                Text('導覽', style: Theme.of(context).textTheme.titleSmall),
                shortcutRow('Ctrl + 1', '瀏覽'),
                shortcutRow('Ctrl + 2', '收藏'),
                shortcutRow('Ctrl + 3', '最近觀看'),
                shortcutRow('Ctrl + 4', '紅果熱播榜'),
                shortcutRow('Ctrl + 5', '真人劇熱播榜'),
                shortcutRow('Ctrl + 6', 'AI 劇熱播榜'),
                shortcutRow('Ctrl + 7', '漫劇熱播榜'),
                shortcutRow('Ctrl + F／Ctrl + K', '搜尋'),
                const Divider(height: 20),
                Text(
                  '播放中（設定 → 控制可自訂）',
                  style: Theme.of(context).textTheme.titleSmall,
                ),
                for (final action in PlayerShortcutAction.values)
                  shortcutRow(
                    widget.store.playbackPreferences.effectiveShortcutBindings
                        .slotsFor(action)
                        .whereType<PlayerKeyBinding>()
                        .map((binding) => binding.label)
                        .join('／'),
                    playerShortcutActionLabel(action),
                  ),
                shortcutRow('Esc', '關閉選單／退出全螢幕／返回'),
              ],
            ),
          ),
        ),
        actions: [
          FilledButton(
            autofocus: true,
            onPressed: () => Navigator.pop(dialogContext),
            child: const Text('關閉'),
          ),
        ],
      ),
    );
  }

  Future<PhoneSearchServer> _ensurePhoneSearchServer() {
    final existing = _phoneSearchServer;
    if (existing != null) return Future.value(existing);
    final starting = _phoneSearchServerStarting;
    if (starting != null) return starting;

    final future = PhoneSearchServer.start()
        .then((server) {
          if (!mounted) {
            unawaited(server.close());
            throw StateError('D TV 已關閉');
          }
          _phoneSearchServer = server;
          _phoneSearchSubscription = server.queries.listen(_onPhoneSearchQuery);
          return server;
        })
        .whenComplete(() {
          _phoneSearchServerStarting = null;
        });
    _phoneSearchServerStarting = future;
    return future;
  }

  void _onPhoneSearchQuery(String query) {
    final normalized = query.trim();
    if (!mounted || normalized.isEmpty) return;
    _submitHeaderSearch(normalized);
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)?.showSnackBar(
      SnackBar(
        content: Text('已收到手機搜尋：${uiTraditional(normalized)}'),
        duration: const Duration(seconds: 1),
      ),
    );
  }

  Future<void> _openPhoneSearch() async {
    _resetBackConfirmation();
    late final PhoneSearchServer server;
    try {
      server = await _ensurePhoneSearchServer();
    } catch (error) {
      if (!mounted) return;
      await showDialog<void>(
        context: context,
        builder: (dialogContext) => AlertDialog(
          title: const Text('無法開啟手機搜尋'),
          content: Text(
            '請確認電視已連上 Wi-Fi 或有線網路，並讓手機連到同一個區域網路。\n\n${uiTraditional(error.toString())}',
          ),
          actions: [
            TextButton(
              autofocus: AppLayout.isTelevision(context),
              onPressed: () => Navigator.of(dialogContext).pop(),
              child: const Text('知道了'),
            ),
          ],
        ),
      );
      _resetBackConfirmation(ignoreTrailingBack: true);
      return;
    }
    if (!mounted) return;
    await showPhoneSearchDialog(context, server: server);
    _resetBackConfirmation(ignoreTrailingBack: true);
  }

  void _openRankings() {
    _resetBackConfirmation();
    _pauseCatalog();
    Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) => RankingsScreen(
          repository: widget.repository,
          store: widget.store,
          initialGroup: _group.id == 'all'
              ? (_group.sources
                        .where((source) => source.hasRankings)
                        .firstOrNull
                        ?.groupId ??
                    _group.id)
              : _group.id,
        ),
      ),
    ).whenComplete(() => _resetBackConfirmation(ignoreTrailingBack: true));
  }

  void _openSourceManagement() {
    if (!widget.store.profile.admin || widget.store.locked) return;
    _resetBackConfirmation();
    Navigator.of(context)
        .push<void>(
          MaterialPageRoute<void>(
            builder: (_) => SourceManagementScreen(store: widget.store),
          ),
        )
        .whenComplete(() {
          if (!mounted) return;
          _sourcesChanged();
          setState(() {});
          _resetBackConfirmation(ignoreTrailingBack: true);
        });
  }

  /// Top-right moon/sun quick theme toggle: flips between explicit
  /// dark and light (from the effective brightness, so it also works
  /// when the preference is 跟隨系統）, applies immediately through
  /// the store listener in main, and persists locally via
  /// [LocalStore.setThemeMode]. Settings keeps the three-way choice.
  Widget _themeToggleButton({bool compact = false}) {
    final dark = Theme.of(context).brightness == Brightness.dark;
    return PressScale(
      child: IconButton(
        key: const ValueKey('home-theme-toggle'),
        tooltip: dark ? '切換淺色主題' : '切換深色主題',
        constraints: compact
            ? const BoxConstraints.tightFor(width: 38, height: 38)
            : AppLayout.isPad(context)
            ? const BoxConstraints.tightFor(width: 52, height: 52)
            : null,
        onPressed: () {
          _resetBackConfirmation();
          unawaited(
            saveUserChange(
              context,
              () => widget.store.setThemeMode(dark ? 'light' : 'dark'),
            ),
          );
        },
        icon: AnimatedSwitcher(
          duration: const Duration(milliseconds: 260),
          transitionBuilder: (child, animation) => RotationTransition(
            turns: Tween<double>(begin: 0.6, end: 1).animate(animation),
            child: FadeTransition(opacity: animation, child: child),
          ),
          child: Icon(
            dark ? Icons.light_mode_rounded : Icons.dark_mode_rounded,
            key: ValueKey(dark ? 'theme-sun' : 'theme-moon'),
          ),
        ),
      ),
    );
  }

  Future<void> _chooseDisplayMode() async {
    final selection = await AppLayout.chooseDisplayMode(
      context,
      currentMode: widget.store.displayMode,
    );
    if (selection != null && mounted) {
      await saveUserChange(
        context,
        () => widget.store.setDisplayMode(selection),
      );
    }
  }

  void _submitHeaderSearch(String value) {
    final query = value.trim();
    if (query.isEmpty) return;
    if (_isRankingTab) {
      setState(() {
        _searchResultsOnCurrentTab = true;
        _catalogNeedsReload = false;
        _showRecommendations = false;
        _categorySelections[_group.id] = '';
        _search.clear();
        _searchVisible = false;
        _submittedQuery = '';
        _error = null;
      });
    }
    _submitSearch(query);
  }

  void _leaveSearchResults() {
    if (!_searchResultsOnCurrentTab) return;
    _pauseCatalog();
    setState(() {
      _searchResultsOnCurrentTab = false;
      _catalogNeedsReload = true;
      _search.clear();
      _searchVisible = false;
      _submittedQuery = '';
      _items = [];
      _hasMore = true;
      _error = null;
    });
  }

  /// Item 8: re-run the same keyword across 全部站源 from a
  /// no-result panel. The verification reminder rule is the
  /// same as picking 全部站源 in the source switcher: only
  /// enabled unverified sources prompt, once per session.
  void _searchAllSources([String? value, bool promptVerification = true]) {
    final query = (value ?? _search.text).trim();
    if (query.isEmpty) return;
    final all = _sourceGroups.where((group) => group.id == 'all').firstOrNull;
    if (all == null || all.sources.isEmpty) return;
    final wasRankingResults = _searchResultsOnCurrentTab;
    final wasSearchVisible = _searchVisible;
    _cancelVerificationQueue(reason: 'manual', returnToAllSources: false);
    // Already on 全部站源 (the common actor-search case): keep the
    // group and just run the query instead of returning silently.
    // The search load below is the only catalog load: letting
    // _changeSource start its own empty-query load first made
    // the two cancel each other (actor search, Chen 2026-12-28).
    if (!_allSources) {
      _changeSource(all.sources.first, allSources: true, loadCatalog: false);
    }
    if (wasRankingResults) {
      setState(() {
        _searchResultsOnCurrentTab = true;
        _catalogNeedsReload = false;
      });
    }
    _searchVisible = wasSearchVisible;
    _submitSearch(query);
    // Actor search must not pop the verification reminder over
    // the running search: starting the queue switches source
    // and cancels the search into a catalog failure.
    if (promptVerification) unawaited(_promptPendingVerification());
  }

  /// Item 2: cast tap on detail -> search the actor across all
  /// sources, landing on the catalog tab even when detail was
  /// opened from favorites/history/rankings.
  void _searchActor(String name) {
    if (!_isCatalogTab) {
      setState(() {
        _tab = AppLayout.isTelevision(context) ? 8 : 0;
        _searchResultsOnCurrentTab = false;
        _showRecommendations = false;
      });
      // Mark initialized without the empty-query load
      // _ensureCatalogInitialized would start: the actor
      // search load replaces it.
      _catalogInitialized = true;
      _scheduleSourceWatcher();
    }
    _searchAllSources(name, false);
  }

  /// Item 8: leave the search from a no-result panel, back to
  /// the current source's catalog (or the ranking it came from).
  void _clearSearch() {
    if (_searchResultsOnCurrentTab) {
      _leaveSearchResults();
      return;
    }
    _debounce?.cancel();
    _localFilterDebounce?.cancel();
    _search.clear();
    if (_verificationSourceId != null) {
      _verificationController.search('');
      setState(() {});
    } else if (_onlineSearch) {
      unawaited(_load());
    } else {
      setState(() {});
    }
  }

  /// Non-default 排序與篩選 conditions for the catalog on
  /// screen (item 9 marker); other sources' stored filters
  /// never count.
  int get _activeFilterCount => widget.store.catalogView.activeConditionCount(
    filterSource: _remoteFilterSource.isNotEmpty
        ? _remoteFilterSource
        : _localFilterSource,
    duoduoCatalog: _isDuoduoCatalog,
  );

  /// Named active conditions under the category row (Chen
  /// 2027-01-01): the badge count alone never said which
  /// filters were selected.
  List<String> get _activeFilterLabels {
    final source = _remoteFilterSource.isNotEmpty
        ? _remoteFilterSource
        : _localFilterSource;
    var groups = const <CatalogFilterGroup>[];
    for (final entry in _lastFilterGroups.entries) {
      if (entry.key.startsWith('$source|')) groups = entry.value;
    }
    final labels = catalogActiveFilterLabels(
      widget.store.catalogView,
      filterSource: source,
      filterGroups: groups,
      duoduoCatalog: _isDuoduoCatalog,
    );
    // Remote picks whose group names are not cached yet still
    // show by value rather than disappearing.
    if (labels.length < _activeFilterCount && source.isNotEmpty) {
      for (final entry in widget.store.catalogView.filtersFor(source).entries) {
        if (!labels.any((label) => label.endsWith('：${entry.value}'))) {
          labels.add('篩選：${entry.value}');
        }
      }
    }
    return labels;
  }

  /// 「清除全部篩選」 from an empty catalog: same reset the
  /// panel applies, reloading only when a remote selection
  /// actually changed.
  Future<void> _clearCatalogConditions() async {
    final savedView = widget.store.catalogView;
    final filterSource = _remoteFilterSource.isNotEmpty
        ? _remoteFilterSource
        : _localFilterSource;
    final cleared = savedView.clearedConditions(
      filterSource: filterSource,
      duoduoCatalog: _isDuoduoCatalog,
    );
    final remoteChanged =
        (_remoteFilterSource.isNotEmpty &&
            cleared.filtersFor(filterSource).toString() !=
                savedView.filtersFor(filterSource).toString()) ||
        (_isDuoduoCatalog && cleared.duoduoSort != savedView.duoduoSort);
    await saveUserChange(context, () => widget.store.setCatalogView(cleared));
    if (!mounted) return;
    setState(() {
      _visibleCacheItems = null;
      _visibleCacheKey = null;
      if (remoteChanged) _items = [];
    });
    if (_scroll.hasClients) _scroll.jumpTo(0);
    if (remoteChanged) await _load(force: true);
  }

  Future<void> _televisionSearch() async {
    _resetBackConfirmation();
    final query = await showDialog<String>(
      context: context,
      builder: (_) => TelevisionSearchDialog(
        initialValue: _search.text,
        title: _group.id == 'all'
            ? '搜尋可用片源'
            : _onlineSearch
            ? _searchHint
            : '篩選目前已載入的影片',
        recentSearches: widget.store.recentSearches,
        onCancel: () => unawaited(widget.repository.cancelSuggestions()),
        onPhoneSearch: () => unawaited(_openPhoneSearch()),
        onClearRecentSearches: () =>
            unawaited(widget.store.clearRecentSearches()),
        onDeleteRecentSearch: (query) =>
            unawaited(widget.store.removeRecentSearch(query)),
        suggestions: _suggestionsClosure,
      ),
    );
    _resetBackConfirmation(ignoreTrailingBack: true);
    if (query != null && mounted) {
      _submitHeaderSearch(query);
    }
  }

  void _onAppNavigationChanged() {
    if (!mounted) return;
    final change = appNavigationObserver.changes.value;
    if (_retryAppUpdateWhenResumed &&
        change != null &&
        (change.event == AppNavigationEvent.pop ||
            change.event == AppNavigationEvent.remove ||
            change.event == AppNavigationEvent.replace) &&
        ModalRoute.of(context)?.isCurrent != false) {
      _retryAppUpdateWhenResumed = false;
      _appUpdateCheckTimer?.cancel();
      _appUpdateCheckTimer = Timer(
        const Duration(seconds: 3),
        () => unawaited(_checkForAppUpdate()),
      );
    }
    if (!AppLayout.isTelevision(context)) return;
    final hasChildRoute = appNavigationObserver.hasChildRoute;
    if (_hasChildRoute != hasChildRoute) {
      setState(() => _hasChildRoute = hasChildRoute);
    }
    if (change == null) return;
    switch (change.event) {
      case AppNavigationEvent.pop:
      case AppNavigationEvent.remove:
      case AppNavigationEvent.replace:
        // Only a pop of the top route belongs to the current screen. A menu
        // route can finish popping after its selection callback pushed Settings;
        // that late, non-top pop must not consume the user's next Back press.
        _resetBackConfirmation(
          ignoreTrailingBack: change.topRoute,
          trailingBackWindow: const Duration(milliseconds: 900),
        );
        break;
      case AppNavigationEvent.push:
        _resetBackConfirmation();
        break;
    }
  }

  void _resetBackConfirmation({
    bool ignoreTrailingBack = false,
    Duration trailingBackWindow = const Duration(milliseconds: 300),
  }) {
    _lastBackAt = null;
    _ignoreExitPromptUntil = ignoreTrailingBack
        ? DateTime.now().add(trailingBackWindow)
        : null;
    if (mounted) {
      ScaffoldMessenger.of(context).hideCurrentSnackBar();
    }
  }

  void _homePopupOpened({bool focusUsers = true}) {
    _homePopupOpen = true;
    _resetBackConfirmation();
    if (!focusUsers || !AppLayout.isTelevision(context)) return;
    // PopupMenuButton opens a route but the remote can remain on the anchor.
    // Explicitly land on the first useful action so TV users do not need to
    // press Select again and step down through the menu.
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && _homePopupOpen && _homePopupUsersFocus.context != null) {
        _homePopupUsersFocus.requestFocus();
      }
    });
  }

  void _homePopupSelected() {
    _homePopupOpen = false;
    _resetBackConfirmation();
  }

  void _homePopupCanceled() {
    _homePopupOpen = false;
    // PopupMenuRoute can consume Back before the home PopScope receives the
    // same physical key. Suppress that trailing event so it cannot look like
    // the first press of the app-exit confirmation.
    _resetBackConfirmation(ignoreTrailingBack: true);
  }

  @override
  Future<bool> didPopRoute() async {
    if (!mounted || !AppLayout.isTelevision(context)) return false;
    // PopScope can block a Navigator route pop while the home route is below
    // Settings or another child route. Handle platform Back at the home shell
    // and close only the currently visible top route.
    _televisionBack();
    return true;
  }

  void _televisionBack() {
    final now = DateTime.now();
    final navigator = Navigator.of(context);
    final routeIsCurrent = ModalRoute.of(context)?.isCurrent ?? true;

    // Always dismiss the top route/dialog first. Settings is also a home tab,
    // so relying only on the home ModalRoute's current flag can mistakenly
    // interpret a chooser's Back as a request to leave the Settings tab.
    if (appNavigationObserver.hasChildRoute ||
        navigator.canPop() ||
        !routeIsCurrent) {
      // A tracked child route/dialog is authoritative even if PopScope makes
      // Navigator.canPop false for the underlying home route.
      // When a chooser dialog is popped, the home route is still not current
      // if Settings itself was pushed from the More menu. Suppress the
      // trailing event before attempting another Navigator.pop, or one
      // physical Back press can close both the dialog and Settings.
      final ignoreChildBackUntil = _ignoreExitPromptUntil;
      if (ignoreChildBackUntil != null && now.isBefore(ignoreChildBackUntil)) {
        _lastBackAt = null;
        ScaffoldMessenger.of(context).hideCurrentSnackBar();
        return;
      }
      _lastHandledBackEventAt = now;
      _lastBackAt = null;
      _ignoreExitPromptUntil = now.add(const Duration(milliseconds: 900));
      ScaffoldMessenger.of(context).hideCurrentSnackBar();
      // PopScope on the home route can make canPop report false even though
      // a dialog or settings page is visibly above it. A non-player child
      // route must still close. During playback, however, respect the player's
      // own PopScope so its first Back can hide controls instead of exiting.
      if (!_playbackRouteActive || navigator.canPop()) {
        navigator.pop();
      }
      return;
    }

    // Android TV can report the same physical Back press through both the
    // platform pop callback and keyboard shortcuts. De-duplicate only on home.
    final lastHandled = _lastHandledBackEventAt;
    if (lastHandled != null &&
        now.difference(lastHandled) < const Duration(milliseconds: 250)) {
      return;
    }
    _lastHandledBackEventAt = now;

    // Menus are routes too. A Back press here belongs to the open menu, not
    // to the home screen's double-Back-to-exit behavior.
    if (_homePopupOpen) {
      _resetBackConfirmation(ignoreTrailingBack: true);
      if (!routeIsCurrent && Navigator.of(context).canPop()) {
        Navigator.of(context).pop();
      }
      return;
    }

    final ignoreUntil = _ignoreExitPromptUntil;
    if (_playbackRouteActive ||
        (ignoreUntil != null && now.isBefore(ignoreUntil))) {
      // A Back key that belongs to a nested route must not trigger the
      // home screen's "press again to exit" prompt.
      _lastBackAt = null;
      ScaffoldMessenger.of(context).hideCurrentSnackBar();
      // Some TV remotes deliver Back as a keyboard shortcut while focus
      // remains on the home route. Close the top playback route in that case.
      if (_playbackRouteActive &&
          !routeIsCurrent &&
          Navigator.of(context).canPop()) {
        Navigator.of(context).pop();
      }
      return;
    }

    // Settings, source management, dialogs and popup routes must close first.
    // Never show the app-exit prompt while the home route is not on top.
    _ignoreExitPromptUntil = null;
    if (_searchResultsOnCurrentTab) {
      _leaveSearchResults();
      _lastBackAt = null;
      return;
    }
    if (_search.text.isNotEmpty) {
      _search.clear();
      _searchChanged('');
      _lastBackAt = null;
      return;
    }

    final previous = _lastBackAt;
    if (previous != null &&
        now.difference(previous) <= const Duration(seconds: 3)) {
      _lastBackAt = null;
      ScaffoldMessenger.of(context).hideCurrentSnackBar();
      unawaited(SystemNavigator.pop());
      return;
    }

    // First Back press returns to Redfruit Hot and shows a SmartTube-style toast.
    if (_tab != 4) {
      _selectNavigationDestination(4);
      _navigationFocusNodes[4]?.requestFocus();
    }
    _lastBackAt = now;
    showDtvToast(
      context,
      '再按一次返回鍵退出 D TV',
      duration: const Duration(seconds: 3),
    );
  }

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    appNavigationObserver.changes.addListener(_onAppNavigationChanged);
    _scroll.addListener(_onCatalogScroll);
    _source = SourceSite.byId(widget.store.source);
    _allSources = widget.store.catalogView.allSources;
    _sourceSignature = widget.store.sources.map((site) => site.id).join(',');
    _observedProfileEpoch = widget.store.profileEpoch;
    _browser = CatalogBrowser.shared(widget.repository);
    _updater = LibraryUpdater(
      widget.repository,
      widget.store,
      onCatalogChanged: _catalogUpdated,
    )..addListener(_updateChanged);
    // Source-status polling is deferred until the catalog area is actually
    // opened; rankings should not compete with hidden source-status requests.
    _followUpdater = FollowUpdater(widget.repository, widget.store)..start();
    widget.store.addListener(_sourcesChanged);
    widget.repository.catalogUpdates.addListener(_metadataChanged);
    if (widget.store.sources.isNotEmpty) {
      // A wide-screen device opens on Hot Rankings. Don't fetch/merge the
      // hidden catalog and categories concurrently with that first ranking.
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted) return;
        if (_isCatalogTab) {
          _ensureCatalogInitialized();
        } else {
          _scheduleCatalogCacheWarmup();
        }
      });
    } else {
      _loading = false;
    }
    // Check after the first frame so Home is visible immediately, without
    // making users wait six seconds for the startup update check.
    if (kReleaseMode &&
        (Platform.isAndroid ||
            Platform.isWindows ||
            Platform.isMacOS ||
            Platform.isIOS) &&
        widget.store.checkForUpdatesOnStartup) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) unawaited(_checkForAppUpdate());
      });
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.paused ||
        state == AppLifecycleState.inactive ||
        state == AppLifecycleState.detached) {
      unawaited(widget.repository.flushCatalogCache());
    }
    if (state != AppLifecycleState.resumed ||
        !kReleaseMode ||
        !widget.store.checkForUpdatesOnStartup) {
      return;
    }
    final lastCheck = _lastAppUpdateCheckAt;
    if (!_retryAppUpdateWhenResumed &&
        lastCheck != null &&
        DateTime.now().difference(lastCheck) < const Duration(minutes: 10)) {
      return;
    }
    _retryAppUpdateWhenResumed = false;
    // Some TV launchers keep the splash/login route active during the initial
    // startup delay. Retry once the app returns to the foreground so an
    // update prompt is not silently lost behind another route.
    _appUpdateCheckTimer?.cancel();
    _appUpdateCheckTimer = Timer(
      const Duration(seconds: 3),
      () => unawaited(_checkForAppUpdate()),
    );
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final formFactor = AppLayout.formFactorOf(context);
    final screenSize = MediaQuery.maybeOf(context)?.size ?? Size.zero;
    if (Platform.isAndroid &&
        _androidPlayerEngine != 'exo' &&
        screenSize.width > screenSize.height &&
        !_portraitBlurDefaultMigrationRequested &&
        widget.store.needsPortraitBlurLandscapeDefaultMigration) {
      _portraitBlurDefaultMigrationRequested = true;
      unawaited(widget.store.migratePortraitBlurLandscapeDefault());
    }
    if (!_initialTabResolved) {
      _initialTabResolved = true;
      _lastFormFactor = formFactor;
      if (formFactor == FormFactor.television || Platform.isWindows) {
        // Windows desktop also starts on the Red Fruit Hot ranking.
        _tab = 4;
        _requestDefaultTelevisionFocus();
      }
      DiaryService.add(
        '[Focus] home startup formFactor=${formFactor.name} '
        'displayMode=${widget.store.displayMode} '
        'screen=${screenSize.width.toStringAsFixed(0)}x'
        '${screenSize.height.toStringAsFixed(0)} tab=$_tab',
      );
      return;
    }
    if (_lastFormFactor == formFactor) return;

    final wasTelevision = _lastFormFactor == FormFactor.television;
    _lastFormFactor = formFactor;
    // The TV-only rankings tab is outside the phone bottom-navigation range.
    // Reset to the catalog when leaving TV mode; entering TV mode starts at
    // the default hot ranking as it does on a fresh launch.
    if (formFactor == FormFactor.television) {
      _tab = 4;
      _requestDefaultTelevisionFocus();
    } else if (wasTelevision || _tab >= 3) {
      _tab = 0;
    }
  }

  void _requestDefaultTelevisionFocus() {
    // Startup is shown through an AnimatedSwitcher splash. A focus request
    // during the first frame can be overwritten while the splash route fades
    // out, so keep one guarded retry after that transition has completed.
    _startupFocusRetry?.cancel();
    final node = _navigationFocusNodes.putIfAbsent(
      4,
      () => FocusNode(debugLabel: 'D TV navigation 4'),
    );
    void requestDefaultFocus() {
      if (!mounted ||
          // Never steal focus from the update dialog (or any route covering
          // Home): on fast networks the dialog opens inside the 750ms retry
          // window and the retry would move D-pad focus behind it.
          _updateDialogOpen ||
          ModalRoute.of(context)?.isCurrent == false ||
          (!AppLayout.isTelevision(context) && !Platform.isWindows) ||
          _tab != 4 ||
          !node.canRequestFocus) {
        return;
      }
      node.requestFocus();
      DiaryService.add(
        '[Focus] requested Red Fruit Hot; '
        'primary=${FocusManager.instance.primaryFocus?.debugLabel ?? 'unlabelled'}',
      );
    }

    WidgetsBinding.instance.addPostFrameCallback((_) {
      requestDefaultFocus();
    });
    _startupFocusRetry = Timer(const Duration(milliseconds: 750), () {
      _startupFocusRetry = null;
      // Do not steal focus after the user has started navigating. A changed
      // tab, key event, or pointer action cancels this one-time startup retry.
      if (!mounted || _tab != 4 || !AppLayout.isTelevision(context)) return;
      if (!node.hasPrimaryFocus) {
        DiaryService.add(
          '[Focus] startup retry; previous='
          '${FocusManager.instance.primaryFocus?.debugLabel ?? 'unlabelled'}',
        );
        requestDefaultFocus();
      }
    });
  }

  void _cancelStartupFocusRetry() {
    _startupFocusRetry?.cancel();
    _startupFocusRetry = null;
  }

  KeyEventResult _handleStartupFocusKey(FocusNode node, KeyEvent event) {
    if (event is KeyDownEvent || event is KeyRepeatEvent) {
      _cancelStartupFocusRetry();
    }
    return KeyEventResult.ignored;
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    appNavigationObserver.changes.removeListener(_onAppNavigationChanged);
    _cancelStartupFocusRetry();
    _appUpdateCheckTimer?.cancel();
    _homePopupUsersFocus.dispose();
    _desktopShortcutFocus.dispose();
    _updater.removeListener(_updateChanged);
    _updater.dispose();
    _followUpdater.dispose();
    _cacheRefreshTimer?.cancel();
    _watcherStartTimer?.cancel();
    _catalogWarmupTimer?.cancel();
    widget.store.removeListener(_sourcesChanged);
    widget.repository.catalogUpdates.removeListener(_metadataChanged);
    _generation++;
    _categoryGeneration++;
    unawaited(_browser.cancel());
    unawaited(widget.repository.cancelSuggestions());
    _debounce?.cancel();
    _localFilterDebounce?.cancel();
    _detailPreloadTimer?.cancel();
    unawaited(_phoneSearchSubscription?.cancel());
    _phoneSearchSubscription = null;
    final phoneSearchServer = _phoneSearchServer;
    _phoneSearchServer = null;
    if (phoneSearchServer != null) unawaited(phoneSearchServer.close());
    _search.dispose();
    _desktopSearchFocus.dispose();
    _scroll.removeListener(_onCatalogScroll);
    _scroll.dispose();
    for (final node in _navigationFocusNodes.values) {
      node.dispose();
    }
    _navigationFocusNodes.clear();
    super.dispose();
  }

  bool get _canLoadMore => _hasMore && !_loading && !_loadingMore;

  void _onCatalogScroll() {
    if (!mounted ||
        _showRecommendations ||
        !(_hiddenItems || _canLoadMore) ||
        !_scroll.hasClients) {
      return;
    }
    final position = _scroll.position;
    // Hongguo category chunks take a few seconds to aggregate; start
    // the next chunk well before the user reaches the end (phase 15:
    // earlier trigger, prefetched chunks usually make this instant).
    final threshold = (position.viewportDimension * 4).clamp(900.0, 2600.0);
    if (position.extentAfter > threshold || _catalogLoadScheduled) return;
    _catalogLoadScheduled = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      _catalogLoadScheduled = false;
      if (!mounted || _showRecommendations || !_scroll.hasClients) return;
      if (_hiddenItems || _canLoadMore) _showMore();
    });
  }

  void _showMore() {
    if (_hiddenItems) {
      setState(() => _revealed += _revealBatch);
    } else {
      unawaited(_load(more: true));
    }
  }

  List<Drama> _reveal(List<Drama> items) {
    final view = widget.store.catalogView;
    final key = Object.hash(
      _group.id,
      _category,
      _submittedQuery,
      // Same reasoning as _visible: live text must not reset the
      // revealed batch mid-typing for online search.
      _onlineSearch ? '' : _search.text.trim(),
      view.sort,
      view.release,
      _hideVip,
    );
    if (key != _revealKey) {
      _revealKey = key;
      _revealed = _revealBatch;
    }
    _hiddenItems = items.length > _revealed;
    return _hiddenItems ? items.sublist(0, _revealed) : items;
  }

  void _metadataChanged() {
    final drama = widget.repository.catalogUpdates.latest;
    if (!mounted || drama == null || !widget.store.allowsSource(drama.source)) {
      return;
    }
    _browser.updateDrama(drama);
    setState(() {
      _items = [
        for (final item in _items)
          item.id == drama.id ? item.merge(drama) : item,
      ];
    });
    unawaited(saveUserChange(context, () => widget.store.refreshDrama(drama)));
  }

  /// 愛看機器人 cards state no episode count; the native enrich
  /// is zero-wait so category switches never stall, but proven
  /// counts previously only healed on a later re-read, leaving
  /// some posters badgeless on screen (Chen 2027-01-01). After
  /// the grid paints, prove unknown counts bounded in the
  /// background and publish each so badges repaint in place.
  void _scheduleIkanbotEpisodeCounts(List<Drama> items) {
    final pending = <String, Drama>{};
    for (final item in items) {
      if (item.source != 'ikanbot' ||
          item.episodes > 0 ||
          item.sourceId.isEmpty ||
          _ikanbotCountRequested.contains(item.sourceId)) {
        continue;
      }
      pending[item.sourceId] = item;
    }
    if (pending.isEmpty) return;
    _ikanbotCountRequested.addAll(pending.keys);
    unawaited(() async {
      Map<String, int> counts;
      try {
        counts = await widget.repository.catalogEpisodeCounts(
          'ikanbot',
          pending.keys.toList(),
        );
      } catch (_) {
        return;
      }
      for (final entry in counts.entries) {
        final item = pending[entry.key];
        if (item == null || entry.value <= 0) continue;
        widget.repository.catalogUpdates.publish(
          Drama(
            id: item.id,
            source: item.source,
            sourceId: item.sourceId,
            title: item.title,
            cover: item.cover,
            episodes: entry.value,
            badge: '共${entry.value}集',
          ),
        );
      }
    }());
  }

  Future<void> _load({
    bool more = false,
    bool useCache = false,
    bool force = false,
    bool cacheOnly = false,
  }) async {
    if (_showRecommendations) return;
    // Verification-walled single source: catalog comes from the
    // embedded WebView view, never the native catalog (its client
    // is fingerprint-blocked). 全部站源 aggregation is unaffected.
    if (_verificationSourceId != null) return;
    if (more && (_loading || _loadingMore || !_hasMore)) return;
    final generation = ++_generation;
    final group = _group;
    final query = _onlineSearch ? _search.text.trim() : '';
    setState(() {
      _error = null;
      if (query.isNotEmpty) _categorySelections[group.id] = '';
      if (more) {
        _loadingMore = true;
      } else {
        _loading = true;
        _loadingMore = false;
        // Background cache-only refreshes must not clear the visible list
        // just because the query differs from the last completed request.
        if (!cacheOnly && query != _submittedQuery) _items = [];
      }
    });
    CatalogPage? refreshed;
    void accept(
      CatalogPage result, {
      bool cached = false,
      bool partial = false,
    }) {
      if (!mounted || generation != _generation) return;
      if (result.items.isNotEmpty) _catalogEverLoaded = true;
      final preserveVisibleCatalog =
          cacheOnly && result.items.isEmpty && _items.isNotEmpty;
      setState(() {
        if (!preserveVisibleCatalog) _items = result.items;
        if (!preserveVisibleCatalog &&
            more &&
            result.items.length > _revealed) {
          _revealed = result.items.length;
        }
        if (!preserveVisibleCatalog) {
          _hasMore = result.hasMore;
          _submittedQuery = query;
        }
        // Progressive partial rows paint while the round is
        // still running: keep the loading affordance (and
        // load-more gate) until the final result lands.
        _loading = partial
            ? !more
            : preserveVisibleCatalog || (cached && result.items.isNotEmpty)
            ? false
            : cached && !result.fresh;
        _loadingMore = partial && more;
        _error = preserveVisibleCatalog
            ? null
            : result.warning.isEmpty
            ? null
            : _catalogErrorMessage(result.warning);
      });
      if (identical(result, refreshed)) return;
      refreshed = result;
      // A cache-only refresh is advisory. An empty result means "no usable
      // cached snapshot right now", not "the user's catalog is empty".
      if (partial) return; // final round refreshes the library once
      _scheduleIkanbotEpisodeCounts(result.items);
      if (cacheOnly && result.items.isEmpty) return;
      if (!cached) unawaited(widget.repository.flushCatalogCache());
      unawaited(
        saveUserChange(context, () => widget.store.refreshDramas(result.items)),
      );
    }

    // First-install cold start: the first catalogue load also performs
    // device registration and the first signed request with no cache to
    // paint, so a transient connection failure used to surface as an
    // error panel that only cleared after switching tabs away and
    // back. The same applied mid-session: switching source/category
    // clears the items, and one transient connect failure then showed
    // the offline panel with no retry (Chen 2026-12-19, intermittent).
    // Retry a couple of times with backoff while the loading state
    // stays up — any failure on the very first load, and transient
    // connect/timeout failures on later empty loads; a genuine
    // failure still reports formally after the bounded retries.
    final firstLoadRetry =
        !_catalogEverLoaded &&
        !more &&
        !cacheOnly &&
        query.isEmpty &&
        _items.isEmpty;
    bool transientRetry(Object error) =>
        !more &&
        !cacheOnly &&
        _items.isEmpty &&
        _isTransientCatalogError(error.toString());
    for (var attempt = 0; ; attempt++) {
      try {
        final result = await _browser.load(
          group,
          category: _category,
          query: query,
          more: more,
          useCache: useCache,
          force: force,
          cacheOnly: cacheOnly,
          sort: query.isEmpty && _isDuoduoCatalog ? _duoduoSort : '',
          filters: query.isEmpty && _remoteFilterSource.isNotEmpty
              ? widget.store.catalogView.filtersFor(_remoteFilterSource)
              : const {},
          onCached: (result) => accept(result, cached: true),
          onProgress: (result) => accept(result, partial: true),
        );
        if (result.items.isNotEmpty) _catalogEverLoaded = true;
        // Empty catalog carrying a warning (紅果切回時暫時性
        // 空回應）: retry boundedly behind the loading state
        // instead of painting 目錄載入失敗/重試 for a manual
        // tap that then succeeds (Chen 2027-01-01).
        if (result.items.isEmpty &&
            result.warning.isNotEmpty &&
            !more &&
            !cacheOnly &&
            _items.isEmpty &&
            attempt < 2) {
          DiaryService.add(
            '[Catalog] load_retry attempt=${attempt + 1} '
            'empty-warning group=${group.id}',
          );
          await Future<void>.delayed(
            Duration(milliseconds: attempt == 0 ? 1500 : 3000),
          );
          if (!mounted || generation != _generation) return;
          continue;
        }
        accept(result);
        return;
      } catch (error) {
        if (!mounted || generation != _generation) return;
        if (attempt >= 2 ||
            _items.isNotEmpty ||
            (!firstLoadRetry && !transientRetry(error))) {
          setState(() {
            _loading = false;
            _loadingMore = false;
            _error = _catalogErrorMessage(error.toString());
          });
          return;
        }
        DiaryService.add(
          '[Catalog] load_retry attempt=${attempt + 1} '
          'first=$firstLoadRetry error=${error.toString()}',
        );
        await Future<void>.delayed(
          Duration(milliseconds: attempt == 0 ? 1500 : 3000),
        );
        if (!mounted || generation != _generation) return;
      }
    }
  }

  void _changeSource(
    SourceSite source, {
    bool allSources = false,
    bool loadCatalog = true,
  }) {
    if (_source.id == source.id && _allSources == allSources) {
      return;
    }
    _debounce?.cancel();
    _search.clear();
    setState(() {
      _showRecommendations = false;
      _searchResultsOnCurrentTab = false;
      _catalogNeedsReload = false;
      _source = source;
      _allSources = allSources;
      _items = [];
      _hasMore = true;
      _submittedQuery = '';
      _error = null;
    });
    unawaited(
      saveUserChange(
        context,
        () => widget.store.setCatalogSource(source.id, allSources: allSources),
      ),
    );
    if (_scroll.hasClients) {
      _scroll.jumpTo(0);
    }
    if (_isCatalogTab) {
      if (loadCatalog) _load(useCache: true);
      _loadCategories();
    } else {
      // Switching source (e.g. to 所有站源) from a ranking/other tab
      // must not fetch the hidden catalogue behind that tab: entering
      // 瀏覽 right after started a second aggregate load that
      // cancelled the first, surfacing as a connection failure that
      // only cleared after switching away and back. Defer to the
      // first catalogue entry, which loads exactly once.
      _generation++;
      _categoryGeneration++;
      unawaited(_browser.cancel());
      _catalogInitialized = false;
      _catalogNeedsReload = true;
      _categoriesNeedsReload = true;
      _loading = false;
      _loadingMore = false;
      _categoriesLoading = false;
    }
  }

  void _searchChanged(String query) {
    _debounce?.cancel();
    _localFilterDebounce?.cancel();
    if (_onlineSearch && (_loading || _loadingMore)) {
      _generation++;
      unawaited(_browser.cancel());
      _loading = _loadingMore = false;
    }
    final normalized = query.trim();
    // Typing must not rebuild the whole home screen per keystroke:
    // on Windows a physical keyboard with a Chinese IME fires
    // onChanged for every composition update, and rebuilding the
    // AppBar, filter chips and poster grid (plus the _visible
    // filter/sort recompute) made input visibly lag. The only page
    // chrome that depends on the live text is the recent-search row,
    // which cares about empty vs non-empty, so rebuild only when
    // that flips. Local-only groups filter the loaded rows live;
    // apply that after a short typing pause instead of per key.
    final empty = normalized.isEmpty;
    if (empty != _searchEmpty) {
      _searchEmpty = empty;
      setState(() {});
    } else if (!_onlineSearch && !empty) {
      _localFilterDebounce = Timer(const Duration(milliseconds: 250), () {
        if (mounted) setState(() {});
      });
    }
    if (normalized.isEmpty) {
      if (_verificationSourceId != null) {
        // Clearing the header search returns the embedded
        // verification catalog to its selected category listing.
        _debounce = Timer(
          const Duration(milliseconds: 300),
          () => _submitSearch(''),
        );
      } else if (_onlineSearch) {
        _debounce = Timer(const Duration(milliseconds: 300), () => _load());
      }
      return;
    }
    if (normalized.length > 100) return;
    _debounce = Timer(const Duration(milliseconds: 500), () {
      if (!mounted ||
          _search.text.trim() != normalized ||
          !_search.value.composing.isCollapsed ||
          (normalized == _submittedQuery && !_loading && !_loadingMore)) {
        return;
      }
      _submitHeaderSearch(normalized);
    });
  }

  void _submitSearch(String query) {
    if (_verificationSourceId != null) {
      _search.text = query.trim();
      _debounce?.cancel();
      if (_search.text.isNotEmpty) {
        unawaited(
          saveUserChange(
            context,
            () => widget.store.rememberSearch(_search.text),
          ),
        );
      }
      // Empty query = leave search results, back to the category
      // listing inside the verification catalog.
      _verificationController.search(_search.text);
      return;
    }
    if (_showRecommendations) {
      _showRecommendations = false;
      _categorySelections[_group.id] = '';
    }
    _search.text = query.trim();
    _debounce?.cancel();
    if (_search.text.isNotEmpty) {
      unawaited(
        saveUserChange(
          context,
          () => widget.store.rememberSearch(_search.text),
        ),
      );
    }
    if (_onlineSearch) {
      _load();
    } else {
      setState(() {});
    }
  }

  void _openDrama(Drama drama, {bool resume = false}) {
    // Poster selection follows the original app flow: open the work details
    // first, then let the user press Play / Continue from the details page.
    if (resume) {
      _playDramaDirectly(drama);
      return;
    }
    _openDramaDetails(drama);
  }

  void _playDramaDirectly(Drama drama) {
    // The explicit Continue action may still launch playback directly.
    if (_playbackRouteActive) {
      DiaryService.add(
        '[Playback] ignored_duplicate_direct_continue drama=${drama.id}',
      );
      return;
    }
    _pauseCatalog();
    CoverRequestScheduler.pauseBackground();
    _playbackRouteActive = true;
    _lastBackAt = null;
    _ignoreExitPromptUntil = null;
    ScaffoldMessenger.of(context).hideCurrentSnackBar();
    unawaited(
      openPlaybackDirectly(
        context,
        drama: drama,
        repository: widget.repository,
        store: widget.store,
      ).whenComplete(() {
        _playbackRouteActive = false;
        _lastBackAt = null;
        _ignoreExitPromptUntil = DateTime.now().add(
          const Duration(milliseconds: 500),
        );
        if (mounted) {
          ScaffoldMessenger.of(context).hideCurrentSnackBar();
        }
        CoverRequestScheduler.resumeBackground();
      }),
    );
  }

  void _scheduleSourceWatcher() {
    if (_sourceWatcherStarted ||
        _watcherStartTimer != null ||
        !widget.repository.supportsSourceManagement) {
      return;
    }
    // Let the catalog's first cache paint and category request settle first.
    _watcherStartTimer = Timer(const Duration(seconds: 12), () {
      _watcherStartTimer = null;
      if (!mounted || !_isCatalogTab) return;
      _sourceWatcherStarted = true;
      _updater.startWatching();
    });
  }

  void _scheduleCatalogCacheWarmup() {
    if (!mounted ||
        _catalogInitialized ||
        widget.store.sources.isEmpty ||
        _isCatalogTab) {
      return;
    }
    _catalogWarmupTimer?.cancel();
    _catalogWarmupTimer = Timer(const Duration(milliseconds: 1200), () {
      _catalogWarmupTimer = null;
      unawaited(_warmCatalogCache());
    });
  }

  Future<void> _warmCatalogCache() async {
    if (!mounted ||
        _catalogInitialized ||
        _isCatalogTab ||
        widget.store.sources.isEmpty) {
      return;
    }
    final group = _group;
    try {
      // Cache-only work never calls the source's remote catalog/category APIs.
      // It seeds CatalogBrowser's memory snapshot so entering 分類 can paint
      // previously seen posters before any stale-cache network refresh finishes.
      // Loading the base catalog already records local category names. Running
      // loadCategories(cacheOnly: true) would walk the same 20k+ rows again.
      await _browser.load(group, useCache: true, cacheOnly: true);
    } catch (_) {
      // This is a best-effort startup optimization; the visible catalog load
      // owns user-facing errors and can still fetch fresh content when opened.
    }
  }

  void _ensureCatalogInitialized() {
    if (!mounted || widget.store.sources.isEmpty) return;
    _scheduleSourceWatcher();
    if (_catalogInitialized) return;
    _catalogInitialized = true;
    unawaited(_load(useCache: true));
    unawaited(_loadCategories());
  }

  Future<void> _checkForAppUpdate({bool manual = false}) async {
    if (!mounted || _updateDialogOpen) return;
    if (!manual && !widget.store.checkForUpdatesOnStartup) return;
    _updateDialogOpen = true;
    _lastAppUpdateCheckAt = DateTime.now();
    try {
      final update = await const AppUpdateService().checkForUpdate();
      if (!mounted) return;
      if (update == null) {
        if (manual && mounted) {
          ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(
              content: Text('目前已是最新版本（' + AppLayout.versionOf(context) + '）'),
            ),
          );
        }
        return;
      }
      if (!manual &&
          !AppUpdateService.shouldNotify(
            update,
            ignoredVersion: widget.store.ignoredUpdateVersion,
          )) {
        return;
      }
      if (ModalRoute.of(context)?.isCurrent == false) {
        // The check can finish while a startup/login route is still covering
        // HomeScreen. Retry after HomeScreen returns to the foreground.
        _retryAppUpdateWhenResumed = true;
        return;
      }

      final asset = update.assetForPlatform(Platform.operatingSystem);
      final platformNote = switch (Platform.operatingSystem) {
        'android' => '將下載 APK，接著由 Android 系統安裝程式確認更新。',
        'windows' =>
          '將下載更新 ZIP，使用獨立 DTV-Updater.exe 完成檔案替換；新版啟動驗證成功才會清除備份，失敗會自動還原。',
        'macos' => '將下載 DMG 並開啟安裝映像檔，請將新版 D TV 拖曳至「應用程式」替換。',
        'ios' =>
          '將開啟該版本 GitHub Releases 頁面；查看更新內容與 SHA-256 校驗碼後，再自行下載 IPA 側載安裝。',
        _ => '將依目前裝置提供可用的更新檔案。',
      };
      final contentText = [
        '目前版本：' + AppLayout.versionOf(context),
        '新版本：' + update.version,
        '',
        update.notes.trim().isEmpty ? '有新版本可供下載。' : update.notes.trim(),
        '',
        asset == null ? '目前尚未找到此平台的安裝檔，將開啟版本頁面供手動下載。' : platformNote,
      ].join('\n');

      final action = await showDialog<UpdatePromptAction>(
        context: context,
        builder: (_) => UpdatePromptDialog(
          television: AppLayout.isTelevision(context),
          version: update.version,
          notes: contentText,
        ),
      );

      if (!mounted) return;
      if (action == UpdatePromptAction.ignoreVersion) {
        await widget.store.ignoreUpdateVersion(update.version);
        if (mounted) {
          ScaffoldMessenger.of(
            context,
          ).showSnackBar(SnackBar(content: Text('已忽略版本 ' + update.version)));
        }
        DiaryService.add('[Update] ignored_version=' + update.version);
      } else if (action == UpdatePromptAction.disableStartupChecks) {
        await widget.store.setCheckForUpdatesOnStartup(false);
        if (mounted) {
          ScaffoldMessenger.of(
            context,
          ).showSnackBar(const SnackBar(content: Text('已關閉啟動時自動檢查更新；仍可手動檢查。')));
        }
        DiaryService.add('[Update] startup_check_disabled');
      } else if (action == UpdatePromptAction.download) {
        await _downloadAndInstallUpdate(update);
      }
    } catch (error) {
      DiaryService.add('[Update] check_failed=' + error.toString());
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text(
              manual
                  ? '檢查更新失敗：${uiTraditional(error.toString())}'
                  : '無法連線檢查 D TV 更新，請稍後至「關於 D TV」手動檢查。',
            ),
          ),
        );
      }
    } finally {
      _updateDialogOpen = false;
    }
  }

  Future<void> _downloadAndInstallUpdate(AppUpdateInfo update) async {
    final service = const AppUpdateService();
    final asset = update.assetForPlatform(Platform.operatingSystem);
    if (Platform.isIOS) {
      // Match the upstream update flow: show the version notes and checksums
      // on the release page; iOS IPA files must be signed and sideloaded.
      try {
        await AppDevice.openExternalUrl(update.releaseUrl);
        DiaryService.add(
          '[Update] opened_release_page=iOS version=${update.version}',
        );
      } catch (error) {
        await Clipboard.setData(ClipboardData(text: update.releaseUrl));
        DiaryService.add(
          '[Update] release_page_copied=iOS error=${error.toString()}',
        );
        if (mounted) {
          ScaffoldMessenger.of(
            context,
          ).showSnackBar(const SnackBar(content: Text('無法開啟版本頁，已複製更新頁網址。')));
        }
      }
      return;
    }
    if (asset == null) {
      await AppDevice.openExternalUrl(update.releaseUrl);
      return;
    }

    if (Platform.isWindows && asset.sha256 == null) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(
            content: Text('此 Windows Release 沒有提供 ZIP SHA-256，已停止自動更新以保護現有程式。'),
          ),
        );
      }
      return;
    }

    // One progress dialog for the Windows ZIP / Android APK / macOS DMG
    // flows. Progress ticks only update this notifier; the dialog rebuilds
    // its content without touching focus (see UpdateDownloadProgressDialog).
    final progress = ValueNotifier<AppUpdateDownloadProgress>(
      AppUpdateDownloadProgress(receivedBytes: 0, totalBytes: asset.size),
    );
    var progressDialogOpen = true;
    final progressDialog = showDialog<void>(
      context: context,
      barrierDismissible: false,
      builder: (_) => UpdateDownloadProgressDialog(
        assetName: asset.name,
        progress: progress,
        onOpenReleasePage: () {
          unawaited(
            AppDevice.openExternalUrl(update.releaseUrl).catchError((
              Object openError,
            ) {
              DiaryService.add(
                '[Update] fallback_release_page_failed=' + openError.toString(),
              );
            }),
          );
        },
      ),
    );
    unawaited(
      progressDialog.whenComplete(() {
        progressDialogOpen = false;
        progress.dispose();
      }),
    );

    final File file;
    try {
      await Future<void>.delayed(Duration.zero);
      file = await service.downloadAsset(
        asset,
        onProgress: (value) {
          if (progressDialogOpen) progress.value = value;
        },
      );
    } catch (error) {
      DiaryService.add('[Update] download_failed=' + error.toString());
      if (mounted && progressDialogOpen) {
        // Keep the failure in the dialog so it is readable and dismissible
        // with a TV remote, instead of a transient SnackBar.
        progress.value = progress.value.copyWith(
          status: AppUpdateDownloadStatus.failed,
          errorMessage: uiTraditional(error.toString()),
        );
        await progressDialog;
      }
      return;
    }
    if (!mounted) return;
    // Let the completed (100%) state be seen briefly before installing.
    await Future<void>.delayed(const Duration(milliseconds: 350));
    if (progressDialogOpen && mounted) {
      Navigator.of(context, rootNavigator: true).pop();
      await progressDialog;
    }
    if (!mounted) return;

    try {
      if (Platform.isAndroid) {
        await AppDevice.installApk(file.path);
        if (mounted) {
          ScaffoldMessenger.of(context).showSnackBar(
            const SnackBar(
              content: Text('更新檔已下載；如系統要求權限，請允許 D TV 安裝應用程式，返回後會接續開啟安裝畫面。'),
            ),
          );
        }
      } else if (Platform.isWindows) {
        await service.launchWindowsUpdater(
          file,
          expectedArchiveSha256: asset.sha256!,
          expectedVersion: update.version,
          releaseUrl: update.releaseUrl,
        );
        exit(0);
      } else if (Platform.isMacOS) {
        await service.openMacDmg(file);
        if (mounted) {
          ScaffoldMessenger.of(context).showSnackBar(
            const SnackBar(
              content: Text('DMG 已下載並開啟，請將新版 D TV 拖曳至「應用程式」完成更新。'),
            ),
          );
        }
      } else {
        await AppDevice.openExternalUrl(update.releaseUrl);
      }
    } catch (error) {
      DiaryService.add('[Update] install_failed=' + error.toString());
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text('啟動更新失敗：${uiTraditional(error.toString())}'),
            action: SnackBarAction(
              label: '開啟更新頁',
              onPressed: () {
                unawaited(
                  AppDevice.openExternalUrl(update.releaseUrl).catchError((
                    Object openError,
                  ) {
                    DiaryService.add(
                      '[Update] fallback_release_page_failed=' +
                          openError.toString(),
                    );
                  }),
                );
              },
            ),
          ),
        );
      }
    }
  }

  Future<void> _showAboutDtv() async {
    var checkOnStartup = widget.store.checkForUpdatesOnStartup;
    final television = AppLayout.isTelevision(context);
    final checkNow = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => StatefulBuilder(
        builder: (dialogContext, setDialogState) => television
            ? TelevisionActionDialog(
                compact: true,
                title: '關於 D TV',
                icon: Icons.info_outline_rounded,
                message: '目前版本：${AppLayout.versionOf(context)}\n作者：$appAuthor',
                initialActionId: 'check-update',
                actions: [
                  PlaybackFailureAction(
                    id: 'startup-check',
                    label: '啟動時檢查更新：${checkOnStartup ? '開' : '關'}',
                    icon: Icons.settings_rounded,
                    onPressed: () async {
                      final previous = checkOnStartup;
                      setDialogState(() => checkOnStartup = !previous);
                      try {
                        await widget.store.setCheckForUpdatesOnStartup(
                          !previous,
                        );
                      } catch (_) {
                        if (dialogContext.mounted)
                          setDialogState(() => checkOnStartup = previous);
                      }
                    },
                  ),
                  PlaybackFailureAction(
                    id: 'check-update',
                    label: '立即檢查更新',
                    icon: Icons.system_update_alt_rounded,
                    onPressed: () => Navigator.pop(dialogContext, true),
                  ),
                  PlaybackFailureAction(
                    id: 'close',
                    label: '關閉',
                    icon: Icons.close_rounded,
                    onPressed: () => Navigator.pop(dialogContext, false),
                  ),
                ],
              )
            : AlertDialog(
                title: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    const DtvBrandMark(size: 42),
                    const SizedBox(width: 12),
                    const Text('關於 D TV'),
                  ],
                ),
                content: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 440),
                  child: SingleChildScrollView(
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        ListTile(
                          contentPadding: EdgeInsets.zero,
                          leading: const Icon(Icons.info_outline_rounded),
                          title: const Text('目前版本'),
                          subtitle: Text(AppLayout.versionOf(context)),
                        ),
                        ListTile(
                          contentPadding: EdgeInsets.zero,
                          leading: const Icon(Icons.person_outline_rounded),
                          title: const Text('作者'),
                          subtitle: const Text(appAuthor),
                        ),
                        SwitchListTile(
                          contentPadding: EdgeInsets.zero,
                          value: checkOnStartup,
                          title: const Text('啟動時檢查更新'),
                          subtitle: const Text('關閉後仍可在這裡手動檢查更新。'),
                          onChanged: (value) async {
                            final previous = checkOnStartup;
                            setDialogState(() => checkOnStartup = value);
                            try {
                              await widget.store.setCheckForUpdatesOnStartup(
                                value,
                              );
                            } catch (_) {
                              if (dialogContext.mounted) {
                                setDialogState(() => checkOnStartup = previous);
                              }
                            }
                          },
                        ),
                      ],
                    ),
                  ),
                ),
                actions: [
                  TextButton(
                    onPressed: () => Navigator.pop(dialogContext, false),
                    child: const Text('關閉'),
                  ),
                  FilledButton.icon(
                    onPressed: () => Navigator.pop(dialogContext, true),
                    icon: const Icon(Icons.system_update_alt_rounded),
                    label: const Text('立即檢查更新'),
                  ),
                ],
              ),
      ),
    );
    if (checkNow == true && mounted) {
      await _checkForAppUpdate(manual: true);
    }
  }

  void _changeTab(int tab) {
    setState(() {
      _tab = tab;
      _searchResultsOnCurrentTab = false;
      _catalogNeedsReload = false;
    });
    if (_isCatalogTab) _ensureCatalogInitialized();
  }

  void _dramaActions(Drama drama) => showDramaActions(
    context,
    drama: drama,
    store: widget.store,
    onContinue: () => _openDrama(drama, resume: true),
    onDetails: () => _openDramaDetails(drama),
  );

  void _openDramaDetails(Drama drama) {
    if (_playbackRouteActive) return;
    _pauseCatalog();
    CoverRequestScheduler.pauseBackground();
    _playbackRouteActive = true;
    _lastBackAt = null;
    _ignoreExitPromptUntil = null;
    ScaffoldMessenger.of(context).hideCurrentSnackBar();
    unawaited(
      Navigator.of(context)
          .push<void>(
            MaterialPageRoute<void>(
              builder: (_) => DetailScreen(
                drama: drama,
                repository: widget.repository,
                store: widget.store,
                onSearchActor: _searchActor,
              ),
            ),
          )
          .whenComplete(() {
            _playbackRouteActive = false;
            _lastBackAt = null;
            _ignoreExitPromptUntil = DateTime.now().add(
              const Duration(milliseconds: 500),
            );
            if (mounted) {
              ScaffoldMessenger.of(context).hideCurrentSnackBar();
            }
            CoverRequestScheduler.resumeBackground();
          }),
    );
  }

  Widget _catalogTile(
    Drama drama, {
    FocusNode? focusNode,
    VoidCallback? onFocus,
  }) {
    final following = widget.store.following(drama.id);
    return DramaTile(
      key: ValueKey(drama.id),
      drama: drama,
      repository: widget.repository,
      focusNode: focusNode,
      onFocus: onFocus,
      actions: AppLayout.isDesktopPlatform
          ? DramaActionButton(
              drama: drama,
              onPressed: () => _dramaActions(drama),
            )
          : null,
      onTap: () => _openDrama(drama),
      onMore: () => _dramaActions(drama),
      badge: following != null && following.hasUpdates
          ? following.updateLabel
          : null,
      statusBadge: following?.posterLabel,
    );
  }

  /// Item 14: after the TV focus rests on a poster for 500ms,
  /// preload its detail so OK opens instantly (repository
  /// detail cache joins the in-flight/20s-cached result).
  /// Single-flight + latest-only + 30s failure cooldown keep
  /// D-pad scanning from storming a source; verification-walled
  /// sources are never speculatively fetched natively.
  void _scheduleDetailPreload(Drama drama) {
    _detailPreloadTimer?.cancel();
    final key = '${drama.source}\u0000${drama.id}';
    _detailPreloadKey = key;
    if (!widget.store.allowsSource(drama.source) ||
        sourceNeedsHumanVerification(drama.source) ||
        !widget.store.playbackPreferences.preloads(television: true)) {
      return;
    }
    final failedAt = _detailPreloadFailedAt[key];
    if (failedAt != null &&
        DateTime.now().difference(failedAt) < const Duration(seconds: 30)) {
      return;
    }
    _detailPreloadTimer = Timer(const Duration(milliseconds: 500), () {
      if (!mounted || _detailPreloadKey != key || _loading) return;
      if (_detailPreloadInFlight) {
        _detailPreloadPending = drama;
        return;
      }
      _startDetailPreload(drama, key);
    });
  }

  void _startDetailPreload(Drama drama, String key) {
    _detailPreloadInFlight = true;
    Future<DramaDetail> future;
    try {
      future = widget.repository.detail(drama);
    } catch (_) {
      _detailPreloadInFlight = false;
      _detailPreloadFailedAt[key] = DateTime.now();
      return;
    }
    unawaited(
      future
          .then(
            (_) {},
            onError: (Object _) {
              _detailPreloadFailedAt[key] = DateTime.now();
            },
          )
          .whenComplete(() {
            _detailPreloadInFlight = false;
            final pending = _detailPreloadPending;
            _detailPreloadPending = null;
            if (pending != null &&
                mounted &&
                _detailPreloadKey == '${pending.source}\u0000${pending.id}') {
              _scheduleDetailPreload(pending);
            }
          }),
    );
  }

  void _pauseCatalog() {
    _debounce?.cancel();
    _detailPreloadTimer?.cancel();
    _detailPreloadPending = null;
    final interruptedCatalogLoad = _loading || _loadingMore;
    _generation++;
    unawaited(_browser.cancel());
    unawaited(widget.repository.cancelSuggestions());
    setState(() {
      if (interruptedCatalogLoad) _catalogNeedsReload = true;
      _loading = false;
      _loadingMore = false;
    });
  }

  Future<void> _chooseCatalogView() async {
    final items = _items
        .where((drama) => widget.store.allowsSource(drama.source))
        .toList();
    const duoduoSorts = {
      CatalogSort.popular,
      CatalogSort.latest,
      CatalogSort.score,
      CatalogSort.year,
    };
    final isDuoduo = _isDuoduoCatalog;
    final savedView = widget.store.catalogView;
    final current = isDuoduo
        ? savedView.copyWith(sort: savedView.duoduoSort, release: '')
        : effectiveCatalogView(savedView, items, duoduoCatalog: false);
    // Remote sources offer the site's own sort/filter groups; a
    // failed group fetch keeps the local sort sheet usable. Native
    // sources without remote filters get local groups derived from
    // the loaded rows' metadata.
    final filterSource = _remoteFilterSource.isNotEmpty
        ? _remoteFilterSource
        : _localFilterSource;
    var filterGroups = _localFilterSource.isNotEmpty
        ? localFilterGroups(items)
        : const <CatalogFilterGroup>[];
    if (_remoteFilterSource.isNotEmpty) {
      final filterCategory = _browser.sourceCategoryId(
        _group,
        _category,
        filterSource,
      );
      final cacheKey = '$filterSource|$filterCategory';
      try {
        filterGroups = await widget.repository.catalogFilters(
          filterSource,
          category: filterCategory,
        );
        if (filterGroups.length > 1) {
          _lastFilterGroups[cacheKey] = filterGroups;
        } else if ((_lastFilterGroups[cacheKey]?.length ?? 0) >
            filterGroups.length) {
          // Sort-only reply after a transient site failure: keep the
          // fuller groups from the last successful fetch.
          filterGroups = _lastFilterGroups[cacheKey]!;
        }
      } catch (_) {
        filterGroups = _lastFilterGroups[cacheKey] ?? const [];
      }
      if (!mounted) return;
    }
    final selected = await chooseCatalogView(
      context,
      current,
      availableSorts: isDuoduo
          ? duoduoSorts
          : availableCatalogSorts(items, duoduoCatalog: false),
      showReleaseFilter: !isDuoduo && hasCatalogReleaseStatus(items),
      loadedCount: items.length,
      filterGroups: filterGroups,
      filterSource: filterSource,
      duoduoCatalog: isDuoduo,
    );
    if (!mounted || selected == null) return;
    final remoteSortChanged = isDuoduo && selected.sort != savedView.duoduoSort;
    final filtersChanged =
        filterSource.isNotEmpty &&
        selected.filtersFor(filterSource).toString() !=
            savedView.filtersFor(filterSource).toString();
    // Only remote selections reload the catalog; local selections
    // re-filter the loaded rows in place.
    final remoteFiltersChanged =
        filtersChanged && _remoteFilterSource.isNotEmpty;
    final unchanged = isDuoduo
        ? !remoteSortChanged && !filtersChanged
        : selected.sort == savedView.sort &&
              selected.release == savedView.release &&
              selected.allSources == savedView.allSources &&
              !filtersChanged;
    if (unchanged) return;
    final nextView = isDuoduo
        ? savedView.copyWith(
            duoduoSort: selected.sort,
            remoteFilters: selected.remoteFilters,
          )
        : selected;
    await saveUserChange(context, () => widget.store.setCatalogView(nextView));
    if (!mounted) return;
    setState(() {
      _visibleCacheItems = null;
      _visibleCacheKey = null;
      if (remoteSortChanged || remoteFiltersChanged) _items = [];
    });
    if (_scroll.hasClients) _scroll.jumpTo(0);
    if (remoteSortChanged || remoteFiltersChanged) await _load(force: true);
  }

  /// The sort tooltip derives from scanning every loaded row's
  /// metadata (availableCatalogSorts); memoize it so a page rebuild
  /// does not rescan the whole catalog.
  String _sortTooltip() {
    final view = widget.store.catalogView;
    final key = Object.hash(
      view.sort,
      view.duoduoSort,
      view.release,
      view.allSources,
      _isDuoduoCatalog,
    );
    if (identical(_sortTooltipItems, _items) && _sortTooltipKey == key) {
      return _sortTooltipCache;
    }
    _sortTooltipItems = _items;
    _sortTooltipKey = key;
    return _sortTooltipCache = catalogSortButtonTooltip(
      view,
      _items,
      duoduoCatalog: _isDuoduoCatalog,
    );
  }

  bool get _supportsVipFilter =>
      _group.sources.any((source) => source.id == 'fourkvm');
  bool get _hideVip => _supportsVipFilter && widget.store.hideVip;

  List<Drama> get _visible {
    final query = _search.text.trim().toLowerCase();
    final category = _category;
    final hideVip = _hideVip;
    final onlineSearch = _onlineSearch;
    final groupSources = _group.sources.map((source) => source.id).join(',');
    final cacheKey = Object.hash(
      _group.id,
      groupSources,
      _sourceSignature,
      category,
      // Online search results do not depend on the live text (the
      // debounced request replaces _items), so keying on it only
      // forced a full filter/sort recompute on every keystroke.
      onlineSearch ? '' : query,
      hideVip,
      onlineSearch,
      widget.store.catalogView.sort,
      widget.store.catalogView.duoduoSort,
      widget.store.catalogView.release,
      widget.store.catalogView.allSources,
      widget.store.catalogView.remoteFilters.toString(),
      widget.store.profileEpoch,
    );
    if (identical(_visibleCacheItems, _items) && _visibleCacheKey == cacheKey) {
      return _visibleCache;
    }

    final localTerms = onlineSearch || query.isEmpty
        ? const <String>[]
        : dramaQueryTerms(query);
    final candidates = _items.where((drama) {
      if (!widget.store.allowsSource(drama.source)) return false;
      if (category.startsWith('local:') &&
          categoryName(drama.category, source: drama.source) !=
              category.substring(6)) {
        return false;
      }
      if (hideVip && drama.source == 'fourkvm' && drama.vip) {
        return false;
      }
      return onlineSearch ||
          query.isEmpty ||
          matchesDramaQuery(drama, query, terms: localTerms);
    }).toList();
    final storedView = widget.store.catalogView;
    final view = _isDuoduoCatalog
        ? effectiveCatalogView(
            storedView.copyWith(sort: storedView.duoduoSort, release: ''),
            candidates,
            fallbackSort: storedView.duoduoSort,
            duoduoCatalog: true,
          )
        : effectiveCatalogView(storedView, candidates, duoduoCatalog: false);
    final result = sortCatalog(candidates, view);
    _visibleCacheItems = _items;
    _visibleCacheKey = cacheKey;
    _visibleCache = result;
    return result;
  }

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: widget.store,
    builder: (context, _) => LayoutBuilder(
      builder: (context, constraints) {
        // Keep the typing-flip tracker in sync when the box is
        // cleared programmatically (tab/source switches) so the next
        // first keystroke still rebuilds the recent-search row.
        _searchEmpty = _search.text.trim().isEmpty;
        final formFactor = AppLayout.formFactorOf(context);
        final television = formFactor == FormFactor.television;
        final desktop =
            formFactor == FormFactor.pad || formFactor == FormFactor.window;
        final compactBrandBar = television || (Platform.isAndroid && desktop);
        final wide = television || desktop;
        final wideControls = wide && constraints.maxWidth >= 840;
        // Phone portrait (iOS included): the app bar carries the
        // source switcher plus rankings / cover-blur / search /
        // refresh / more / theme. At the default 48-wide buttons
        // the branded title already overflowed a 390-wide phone,
        // so the whole row compacts to 38 and the title logo
        // shrinks to fit (see _sourceSwitcher). Landscape phones
        // and every wide/TV layout keep the original sizes.
        final compactPhoneBar =
            formFactor == FormFactor.phone && constraints.maxWidth < 600;
        final appBarButtonConstraints = compactPhoneBar
            ? const BoxConstraints.tightFor(width: 38, height: 38)
            : null;
        final compactTelevisionHeader =
            television && constraints.maxWidth < 700;
        final brandHeaderWidth =
            (constraints.maxWidth -
                    (compactTelevisionHeader
                        ? 128.0
                        : desktop && constraints.maxWidth < 840
                        ? 360.0
                        : 220.0))
                .clamp(compactTelevisionHeader ? 150.0 : 260.0, 460.0)
                .toDouble();
        final bannerHeight = _brandBannerHeight(constraints.maxWidth);
        final fullWidthBrandBar = wide && !compactBrandBar;
        final searchFieldWidth = constraints.maxWidth >= 1450 ? 340.0 : 260.0;
        // The brand banner is the AppBar flexibleSpace, so it is drawn
        // underneath the action row. Reserve the actions' width so the
        // banner slogan can shrink or hide instead of sliding under the
        // source / cover-blur / search controls on a narrowed window.
        final bannerActionsWidth = _bannerActionsWidth(
          desktop: desktop,
          television: television,
          wideControls: wideControls,
          searchFieldWidth: searchFieldWidth,
          width: constraints.maxWidth,
        );
        final scaffold = Scaffold(
          appBar: AppBar(
            // The full-width brand banner is dark artwork in both
            // themes; keep action icons readable over it.
            foregroundColor: fullWidthBrandBar ? Colors.white : null,
            toolbarHeight: compactBrandBar
                ? (formFactor == FormFactor.pad ? 68 : 56)
                : wide
                ? _brandBannerHeight(constraints.maxWidth) + 12
                : null,
            titleSpacing: 12,
            flexibleSpace: fullWidthBrandBar
                ? _homeBrandBanner(
                    width: constraints.maxWidth,
                    height: bannerHeight,
                    actionsWidth: bannerActionsWidth,
                  )
                : null,
            title: compactBrandBar
                ? _compactBrandHeader(width: brandHeaderWidth)
                : fullWidthBrandBar
                ? const SizedBox.shrink()
                : widget.store.sources.isNotEmpty
                ? _sourceSwitcher(
                    keyName: 'home-source-switch-mobile',
                    branded: true,
                  )
                : _brandTitle(),
            actions: [
              // Desktop source selection belongs in the AppBar action row,
              // not floating in the middle of the brand banner.
              if ((desktop || television) && widget.store.sources.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.only(right: 8),
                  child: _sourceSwitcher(
                    keyName: television
                        ? 'home-source-switch-tv'
                        : 'home-source-switch-desktop',
                    compact: desktop,
                    iconOnly:
                        desktop && !compactBrandBar ||
                        (television && constraints.maxWidth < 700),
                  ),
                ),
              if (wideControls && (_isCatalogTab || _isRankingTab)) ...[
                // 模糊封面開關在搜尋框左邊（Chen 範例小果影視）；
                // TV 版為 RemoteTarget，遙控器可聚焦切換。
                CoverBlurToggle(store: widget.store),
                const SizedBox(width: 8),
                SizedBox(
                  width: searchFieldWidth,
                  height: formFactor == FormFactor.pad ? 52 : 48,
                  child: television
                      ? RemoteTarget(
                          key: const ValueKey('tv-search-trigger'),
                          label: _searchHint,
                          onPressed: _televisionSearch,
                          padding: EdgeInsets.zero,
                          radius: 14,
                          borderWidth: 2,
                          outlined: true,
                          child: Container(
                            height: 48,
                            padding: const EdgeInsets.symmetric(horizontal: 14),
                            decoration: BoxDecoration(
                              color: Theme.of(
                                context,
                              ).colorScheme.surfaceContainerHigh,
                              borderRadius: BorderRadius.circular(14),
                            ),
                            // No visible hint text in the search field
                            // (Chen: 搜尋欄不需要提示文字); the
                            // RemoteTarget label above keeps the
                            // semantics/accessibility name.
                            child: const Row(
                              children: [Icon(Icons.search_rounded)],
                            ),
                          ),
                        )
                      : TextField(
                          controller: _search,
                          textInputAction: TextInputAction.search,
                          onChanged: _searchChanged,
                          onSubmitted: _submitHeaderSearch,
                          decoration: InputDecoration(
                            prefixIcon: const Icon(Icons.search_rounded),
                            isDense: true,
                            filled: true,
                            fillColor: Theme.of(
                              context,
                            ).colorScheme.surfaceContainerHigh,
                            contentPadding: const EdgeInsets.symmetric(
                              horizontal: 14,
                              vertical: 12,
                            ),
                            border: OutlineInputBorder(
                              borderRadius: BorderRadius.circular(14),
                              borderSide: BorderSide.none,
                            ),
                            enabledBorder: OutlineInputBorder(
                              borderRadius: BorderRadius.circular(14),
                              borderSide: BorderSide.none,
                            ),
                            focusedBorder: OutlineInputBorder(
                              borderRadius: BorderRadius.circular(14),
                              borderSide: BorderSide(
                                color: Theme.of(context).colorScheme.primary,
                                width: 1.5,
                              ),
                            ),
                          ),
                        ),
                ),
                const SizedBox(width: 8),
                SizedBox(
                  height: 48,
                  child: FilledButton.tonalIcon(
                    onPressed: _openPhoneSearch,
                    icon: const Icon(Icons.qr_code_2_rounded),
                    label: const Text('手機掃碼'),
                    style: FilledButton.styleFrom(
                      minimumSize: const Size(0, 48),
                      padding: const EdgeInsets.symmetric(horizontal: 16),
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(14),
                      ),
                    ),
                  ),
                ),
                const SizedBox(width: 8),
              ],
              if (_tab == 1)
                IconButton(
                  key: const ValueKey('follow-lan-sync'),
                  tooltip: '收藏同步',
                  onPressed: () {
                    _resetBackConfirmation();
                    openLanSync(
                      context,
                      onReturn: () =>
                          _resetBackConfirmation(ignoreTrailingBack: true),
                    );
                  },
                  icon: const Icon(Icons.sync_rounded),
                ),
              // Narrow ranking tabs have no search field to sit
              // left of; the toggle still belongs in the app bar
              // (wide layouts show it left of the search field).
              if (!wideControls && _isRankingTab)
                CoverBlurToggle(
                  store: widget.store,
                  size: compactPhoneBar ? 38 : 48,
                ),
              if (_isCatalogTab) ...[
                if (!television &&
                    (!desktop || constraints.maxWidth < 840) &&
                    _group.sources.any((source) => source.hasRankings))
                  IconButton(
                    key: const ValueKey('open-rankings'),
                    tooltip: '熱播榜單',
                    onPressed: _openRankings,
                    constraints: appBarButtonConstraints,
                    icon: const Icon(Icons.leaderboard_outlined),
                  ),
                // 模糊封面快捷開關在搜尋圖示左邊，常駐顯示：
                // 窄版面（iOS 手機含）不必先展開搜尋框才找得到。
                // 展開後的搜尋列不再重複放一顆。
                if (!wideControls)
                  CoverBlurToggle(
                    store: widget.store,
                    size: compactPhoneBar ? 38 : 48,
                  ),
                if (!wideControls)
                  IconButton(
                    key: const ValueKey('toggle-search'),
                    tooltip: _searchVisible ? '收起搜尋' : '搜尋',
                    constraints: appBarButtonConstraints,
                    icon: Icon(
                      _searchVisible
                          ? Icons.search_off_rounded
                          : Icons.search_rounded,
                    ),
                    onPressed: widget.store.sources.isEmpty
                        ? null
                        : _toggleSearch,
                  ),
                if (television && !wideControls)
                  IconButton(
                    key: const ValueKey('phone-qr-search'),
                    tooltip: '手機掃描 QR Code',
                    icon: const Icon(Icons.qr_code_2_rounded),
                    onPressed: widget.store.sources.isEmpty
                        ? null
                        : _openPhoneSearch,
                  ),
              ],
              if (_isCatalogTab && !_showRecommendations)
                IconButton(
                  key: const ValueKey('home-refresh'),
                  tooltip: '重新整理',
                  constraints: appBarButtonConstraints,
                  onPressed: () {
                    DiaryService.add(
                      '[Catalog] manual_refresh group=${_group.id} '
                      'category=$_category',
                    );
                    if (_verificationSourceId != null) {
                      _verificationController.refresh();
                      return;
                    }
                    unawaited(_load(force: true));
                    unawaited(_loadCategories(force: true));
                  },
                  icon: const Icon(Icons.refresh_rounded),
                ),
              // PopupMenuButton.constraints sizes the menu, not
              // the button, so compact phone bars wrap it instead.
              SizedBox(
                width: compactPhoneBar ? 38 : null,
                height: compactPhoneBar ? 38 : null,
                child: PopupMenuButton<String>(
                  key: const ValueKey('home-more-menu'),
                  tooltip: '更多',
                  padding: compactPhoneBar
                      ? const EdgeInsets.all(7)
                      : const EdgeInsets.all(8),
                  // Explicitly focus the user-management entry on first open.
                  initialValue: 'users',
                  requestFocus: true,
                  onOpened: _homePopupOpened,
                  onCanceled: _homePopupCanceled,
                  onSelected: (value) {
                    _homePopupSelected();
                    if (value == 'settings') {
                      Navigator.push<bool>(
                            context,
                            MaterialPageRoute<bool>(
                              builder: (_) => SettingsScreen(
                                repository: widget.repository,
                                store: widget.store,
                              ),
                            ),
                          )
                          .then<void>((cacheCleared) {
                            if (cacheCleared == true &&
                                mounted &&
                                _isCatalogTab &&
                                !_showRecommendations) {
                              unawaited(_load(force: true));
                              unawaited(_loadCategories(force: true));
                            }
                          })
                          .whenComplete(
                            () => _resetBackConfirmation(
                              ignoreTrailingBack: true,
                            ),
                          );
                    } else if (value == 'users') {
                      Navigator.push<void>(
                        context,
                        MaterialPageRoute<void>(
                          builder: (_) => ProfilesScreen(store: widget.store),
                        ),
                      ).whenComplete(
                        () => _resetBackConfirmation(ignoreTrailingBack: true),
                      );
                    } else if (value == 'display') {
                      _chooseDisplayMode();
                    } else if (value == 'about') {
                      unawaited(_showAboutDtv());
                    }
                  },
                  itemBuilder: (_) => [
                    PopupMenuItem(
                      height: formFactor == FormFactor.pad ? 60 : 48,
                      value: 'users',
                      child: Focus(
                        key: const ValueKey('home-more-users-focus'),
                        focusNode: _homePopupUsersFocus,
                        onKeyEvent: (node, event) {
                          final key = event.logicalKey;
                          if (event is KeyDownEvent &&
                              (key == LogicalKeyboardKey.select ||
                                  key == LogicalKeyboardKey.enter ||
                                  key == LogicalKeyboardKey.numpadEnter ||
                                  key == LogicalKeyboardKey.space)) {
                            Navigator.of(context).pop('users');
                            return KeyEventResult.handled;
                          }
                          return KeyEventResult.ignored;
                        },
                        child: const Text('使用者管理'),
                      ),
                    ),
                    PopupMenuItem(
                      height: formFactor == FormFactor.pad ? 60 : 48,
                      value: 'settings',
                      child: Text('設定與備份'),
                    ),
                    PopupMenuItem(
                      height: formFactor == FormFactor.pad ? 60 : 48,
                      value: 'display',
                      child: Text('介面模式'),
                    ),
                    PopupMenuItem(
                      height: formFactor == FormFactor.pad ? 60 : 48,
                      value: 'about',
                      child: Text('關於$appName'),
                    ),
                  ],
                ),
              ),
              _themeToggleButton(compact: compactPhoneBar),
              const SizedBox(width: 8),
            ],
          ),
          body: SafeArea(
            top: false,
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                if (desktop || television) ...[
                  _sideNavigation(),
                  const VerticalDivider(width: 1, thickness: 1),
                ],
                Expanded(
                  child: (_isCatalogTab || _searchResultsOnCurrentTab)
                      ? widget.store.sources.isEmpty
                            ? const StatusPanel(
                                title: '暫無可用片源',
                                message: '目前沒有可用片源，請確認目前使用者的片源權限。',
                              )
                            : _catalog()
                      : _isRankingTab
                      ? RankingsScreen(
                          key: ValueKey('tv-ranking-$_tab'),
                          repository: widget.repository,
                          store: widget.store,
                          initialGroup: 'hongguo',
                          initialBoardId: _rankingBoardId,
                          embedded: true,
                          onExitLeft: _focusCurrentNavigation,
                        )
                      : SavedLibrary(
                          key: ValueKey('saved-tab-$_tab'),
                          repository: widget.repository,
                          store: widget.store,
                          history: _tab == 2,
                          onOpen: _openDrama,
                          onContinue: (drama) =>
                              _openDrama(drama, resume: true),
                          gridFocusController: _savedGridFocus,
                          onExitLeft: _focusCurrentNavigation,
                        ),
                ),
              ],
            ),
          ),
          bottomNavigationBar: desktop || television
              ? null
              : AppBottomNavigation(
                  selectedIndex: _tab,
                  onDestinationSelected: _changeTab,
                  destinations: [
                    NavigationDestination(
                      icon: Icon(Icons.explore_outlined),
                      selectedIcon: Icon(Icons.explore),
                      label: '瀏覽',
                    ),
                    NavigationDestination(
                      icon: Icon(Icons.bookmark_border_rounded),
                      selectedIcon: Icon(Icons.bookmark_rounded),
                      label: '收藏',
                    ),
                    NavigationDestination(
                      icon: Icon(Icons.history_rounded),
                      label: '最近觀看',
                    ),
                  ],
                ),
        );
        if (!television) {
          if (!AppLayout.isDesktopPlatform) return scaffold;
          return CallbackShortcuts(
            bindings: {
              const SingleActivator(
                LogicalKeyboardKey.digit1,
                control: true,
              ): () =>
                  _desktopNavigate(0),
              const SingleActivator(
                LogicalKeyboardKey.digit2,
                control: true,
              ): () =>
                  _desktopNavigate(1),
              const SingleActivator(
                LogicalKeyboardKey.digit3,
                control: true,
              ): () =>
                  _desktopNavigate(2),
              const SingleActivator(
                LogicalKeyboardKey.digit4,
                control: true,
              ): () =>
                  _desktopNavigate(4),
              const SingleActivator(
                LogicalKeyboardKey.digit5,
                control: true,
              ): () =>
                  _desktopNavigate(5),
              const SingleActivator(
                LogicalKeyboardKey.digit6,
                control: true,
              ): () =>
                  _desktopNavigate(6),
              const SingleActivator(
                LogicalKeyboardKey.digit7,
                control: true,
              ): () =>
                  _desktopNavigate(7),
              const SingleActivator(LogicalKeyboardKey.keyF, control: true):
                  _focusDesktopSearch,
              const SingleActivator(LogicalKeyboardKey.keyK, control: true):
                  _focusDesktopSearch,
              const SingleActivator(LogicalKeyboardKey.f1):
                  _showDesktopShortcutHelp,
            },
            child: Focus(
              focusNode: _desktopShortcutFocus,
              autofocus: true,
              child: scaffold,
            ),
          );
        }
        return Listener(
          onPointerDown: (_) => _cancelStartupFocusRetry(),
          child: Focus(
            canRequestFocus: false,
            skipTraversal: true,
            onKeyEvent: _handleStartupFocusKey,
            child: PopScope(
              // Child routes (settings, subpages, dialogs and menus) must be
              // allowed to pop normally. Only the root TV home route blocks
              // Back so it can apply the two-press exit behavior.
              canPop: !television || _hasChildRoute,
              onPopInvokedWithResult: (didPop, result) {
                if (!didPop) _televisionBack();
              },
              child: CallbackShortcuts(
                bindings: {
                  const SingleActivator(LogicalKeyboardKey.escape):
                      _televisionBack,
                  const SingleActivator(LogicalKeyboardKey.goBack):
                      _televisionBack,
                },
                child: scaffold,
              ),
            ),
          ),
        );
      },
    ),
  );

  /// Home-level source selector with a direct administrator shortcut.
  /// Changing the selected group never opens the separate management screen.
  Widget _sourceSwitcher({
    required String keyName,
    bool branded = false,
    bool compact = false,
    bool iconOnly = false,
  }) {
    final canSwitch = _sourceGroups.length > 1;
    final canManage = widget.store.profile.admin && !widget.store.locked;
    final currentName = uiTraditional(_group.name);
    return Tooltip(
      message: canSwitch || canManage ? '切換片源／片源管理' : '目前片源：$currentName',
      child: RemoteTarget(
        key: ValueKey(keyName),
        label: canSwitch || canManage ? '切換片源／片源管理' : '目前片源：$currentName',
        directActivation: true,
        autofocus: AppLayout.isTelevision(context),
        padding: EdgeInsets.zero,
        ensureVisibleOnFocus: false,
        onPressed: canSwitch || canManage ? _openSourceSwitcher : null,
        child: branded
            // Phone title: the logo shrinks to whatever the app
            // bar leaves after its action buttons (which now
            // include the cover-blur toggle), reserving room for
            // the source name and expand icon, instead of
            // overflowing on narrow phones.
            ? SizedBox(
                height: 48,
                child: LayoutBuilder(
                  builder: (context, constraints) {
                    final available = constraints.maxWidth;
                    final showName = available >= 110;
                    final logoWidth = showName
                        ? (available - 52).clamp(56.0, 96.0).toDouble()
                        : available.clamp(0.0, 96.0).toDouble();
                    return Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        _brandLogo(
                          width: logoWidth,
                          height: (logoWidth * 46 / 126)
                              .clamp(20.0, 35.0)
                              .toDouble(),
                        ),
                        if (showName) ...[
                          const SizedBox(width: 4),
                          Flexible(
                            child: Text(
                              currentName,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: const TextStyle(
                                fontSize: 13,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                          ),
                          if (canSwitch || canManage)
                            const Icon(Icons.expand_more_rounded, size: 20),
                        ],
                      ],
                    );
                  },
                ),
              )
            : iconOnly
            ? SizedBox(
                width: AppLayout.isPad(context) ? 52 : 40,
                height: AppLayout.isPad(context) ? 52 : 40,
                child: Icon(
                  Icons.public_rounded,
                  size: 21,
                  color: Theme.of(context).colorScheme.onSurfaceVariant,
                ),
              )
            : Container(
                height: AppLayout.isPad(context) ? 52 : 42,
                padding: const EdgeInsets.symmetric(horizontal: 12),
                decoration: BoxDecoration(
                  color: Theme.of(context).colorScheme.surfaceContainerHigh,
                  borderRadius: BorderRadius.circular(12),
                  border: Border.all(
                    color: Theme.of(context).colorScheme.outlineVariant,
                  ),
                ),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Icon(
                      Icons.source_outlined,
                      size: compact ? 17 : 19,
                      color: Theme.of(context).colorScheme.onSurfaceVariant,
                    ),
                    const SizedBox(width: 6),
                    ConstrainedBox(
                      constraints: BoxConstraints(
                        maxWidth: compact ? 112 : 160,
                      ),
                      child: Text(
                        currentName,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          fontSize: compact ? 12 : 13,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ),
                    if (canSwitch || canManage) ...[
                      const SizedBox(width: 3),
                      const Icon(Icons.expand_more_rounded, size: 18),
                    ],
                  ],
                ),
              ),
      ),
    );
  }

  Future<void> _openSourceSwitcher() async {
    _homePopupOpened(focusUsers: false);
    final canManage = widget.store.profile.admin && !widget.store.locked;
    DiaryService.add(
      '[Sources] home_sheet '
      'groups=${_sourceGroups.map((group) => group.id).join(',')}',
    );
    final selection = await showSourceSwitcherSheet(
      context,
      store: widget.store,
      selectedId: _allSources ? 'all' : _source.groupId,
      canManage: canManage,
    );
    if (!mounted) return;
    if (selection == null) {
      _homePopupCanceled();
      return;
    }
    _homePopupSelected();
    if (selection == sourceSwitcherManage) {
      _openSourceManagement();
    } else if (selection is SourceGroup) {
      // A sheet may outlive a source-permission or enablement change.
      final current = _sourceGroups
          .where((group) => group.id == selection.id)
          .firstOrNull;
      if (current != null) _changeGroup(current);
    }
    setState(() {});
  }

  Widget _brandLogo({required double width, required double height}) {
    final theme = Theme.of(context);
    return SizedBox(
      width: width,
      height: height,
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          DtvBrandMark(size: height * 0.92),
          const SizedBox(width: 8),
          Flexible(
            child: Text(
              'D TV',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: theme.colorScheme.onSurface,
                fontSize: height * .52,
                fontWeight: FontWeight.w800,
                letterSpacing: 1.0,
                shadows: const [
                  Shadow(color: Color(0x5533BFFF), blurRadius: 10),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _brandTitle() => _brandLogo(width: 104, height: 38);

  /// Larger, balanced brand treatment for Android TV and the Android emulator.
  /// Uses the full title area without obscuring the first row of posters.
  Widget _compactBrandHeader({required double width}) {
    final theme = Theme.of(context);
    final pad = AppLayout.isPad(context);
    return SizedBox(
      width: width.clamp(150.0, 360.0).toDouble(),
      height: pad ? 62 : 48,
      child: Row(
        children: [
          DtvBrandMark(size: pad ? 38 : 32),
          const SizedBox(width: 10),
          Expanded(
            child: FittedBox(
              fit: BoxFit.scaleDown,
              alignment: Alignment.centerLeft,
              child: Column(
                mainAxisAlignment: MainAxisAlignment.center,
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [
                  Text(
                    'D TV',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: theme.colorScheme.onSurface,
                      fontSize: 19,
                      height: 1,
                      fontWeight: FontWeight.w800,
                      letterSpacing: 1.1,
                      shadows: const [
                        Shadow(color: Color(0x5533BFFF), blurRadius: 10),
                      ],
                    ),
                  ),
                  const SizedBox(height: 2),
                  Text(
                    '短劇・漫劇・AI 劇',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: theme.colorScheme.onSurfaceVariant,
                      fontSize: 10,
                      fontWeight: FontWeight.w600,
                      letterSpacing: 0.5,
                    ),
                  ),
                  const SizedBox(height: 1),
                  const Text(
                    '熱門榜單・收藏追劇・隨選即播',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: Color(0xFF70CFFF),
                      fontSize: 8.5,
                      fontWeight: FontWeight.w600,
                      letterSpacing: 0.2,
                    ),
                  ),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }

  /// Persistent brand header shared by the TV / desktop views.
  /// The slogan is redrawn larger over the original banner so it remains
  /// readable at living-room viewing distance.
  double _brandBannerHeight(double width) {
    final bannerWidth = (width - (width >= 1450 ? 600.0 : 530.0))
        .clamp(300.0, 980.0)
        .toDouble();
    return (bannerWidth / (960 / 180)).clamp(56.0, 84.0).toDouble();
  }

  /// Width the AppBar action row occupies over the brand banner.
  ///
  /// Mirrors the actions built in [build] (48-wide icon buttons unless
  /// noted) so the banner can keep its slogan clear of them. The phone
  /// scan button is estimated from its icon + label + padding; the
  /// slogan box keeps extra slack, so a few pixels of estimate error
  /// cannot push the text under a control.
  double _bannerActionsWidth({
    required bool desktop,
    required bool television,
    required bool wideControls,
    required double searchFieldWidth,
    required double width,
  }) {
    var actionsWidth = 48.0 + 48.0 + 8.0; // more menu, theme, trailing gap
    if ((desktop || television) && widget.store.sources.isNotEmpty) {
      actionsWidth += 40.0 + 8.0; // source switcher icon + its right padding
    }
    if (wideControls && (_isCatalogTab || _isRankingTab)) {
      // Cover-blur toggle, search field and phone-scan button, each
      // followed by an 8-wide gap.
      actionsWidth += 48.0 + 8.0 + searchFieldWidth + 8.0 + 120.0 + 8.0;
    }
    if (!wideControls && (_isCatalogTab || _isRankingTab)) {
      actionsWidth += 48.0; // cover-blur toggle left of search
    }
    if (_tab == 1) actionsWidth += 48.0; //收藏同步
    if (_isCatalogTab) {
      if (!television &&
          (!desktop || width < 840) &&
          _group.sources.any((source) => source.hasRankings)) {
        actionsWidth += 48.0; // 熱播榜單
      }
      if (!wideControls) actionsWidth += 48.0; // search toggle
      if (television && !wideControls) actionsWidth += 48.0; // phone QR
      if (!_showRecommendations) actionsWidth += 48.0; // refresh
    }
    return actionsWidth;
  }

  /// Desktop-only brand banner. Android TV uses a compact top bar so posters
  /// remain visible without a large hero panel.
  ///
  /// [actionsWidth] is reserved on the right for the AppBar controls
  /// drawn over this banner. On a wide window the original layout is
  /// untouched; as the window narrows the (mostly empty) logo box
  /// shrinks first so the slogan stays fully left of the controls, and
  /// when even a minimum logo plus the slogan no longer fits, the
  /// slogan is hidden rather than covered by the search/eye controls.
  Widget _homeBrandBanner({
    required double width,
    required double height,
    required double actionsWidth,
  }) {
    final left = width * .035;
    final originalContentWidth = (width * .72).clamp(340.0, 920.0).toDouble();
    // Never let the banner content run under the action row, but also
    // never widen it past the original wide-window layout.
    final contentWidth = (width - left - actionsWidth - 12.0)
        .clamp(0.0, originalContentWidth)
        .toDouble();
    final originalLogoWidth = (width * .46).clamp(160.0, 440.0).toDouble();
    // The drawn logo (mark + "D TV") is about 1.76x the banner height
    // wide; below this the logo text itself would start to ellipsize.
    final minimumLogoWidth = height * 1.85 + 8.0;
    const sloganWidth = 190.0;
    const sloganGap = 18.0;
    final showSlogan =
        contentWidth >= minimumLogoWidth + sloganGap + sloganWidth;
    final logoWidth = showSlogan
        ? (contentWidth - sloganGap - sloganWidth > originalLogoWidth
              ? originalLogoWidth
              : contentWidth - sloganGap - sloganWidth)
        : contentWidth.clamp(0.0, originalLogoWidth).toDouble();
    return Container(
      width: width,
      height: height,
      padding: const EdgeInsets.all(1),
      decoration: BoxDecoration(
        color: const Color(0xFF050B14),
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: const Color(0x5538C7FF), width: 1),
        boxShadow: const [
          BoxShadow(color: Color(0x222E9BFF), blurRadius: 20, spreadRadius: 1),
        ],
      ),
      child: ClipRRect(
        borderRadius: BorderRadius.circular(11),
        child: Stack(
          fit: StackFit.expand,
          children: [
            const CustomPaint(painter: _DtvBannerBackdropPainter()),
            Positioned(
              left: left,
              top: height * .08,
              bottom: height * .08,
              width: contentWidth,
              child: Row(
                children: [
                  SizedBox(
                    width: logoWidth,
                    child: _brandLogo(width: logoWidth, height: height * .78),
                  ),
                  if (showSlogan) ...[
                    const SizedBox(width: sloganGap),
                    Expanded(
                      child: Column(
                        key: const ValueKey('home-brand-slogan'),
                        mainAxisAlignment: MainAxisAlignment.center,
                        crossAxisAlignment: CrossAxisAlignment.start,
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Text(
                            '短劇・漫劇・AI 劇',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              color: const Color(0xFFD7EAF4),
                              fontSize: (height * .09)
                                  .clamp(12.0, 17.0)
                                  .toDouble(),
                              fontWeight: FontWeight.w700,
                              letterSpacing: 0.5,
                            ),
                          ),
                          const SizedBox(height: 7),
                          Text(
                            '熱門榜單・收藏追劇・隨選即播',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              color: const Color(0xFF70CFFF),
                              fontSize: (height * .072)
                                  .clamp(10.0, 13.5)
                                  .toDouble(),
                              fontWeight: FontWeight.w600,
                              letterSpacing: 0.2,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ],
                ],
              ),
            ),
            Positioned(
              right: width * .035,
              bottom: height * .12,
              child: Container(
                width: width * .18,
                height: 2,
                decoration: const BoxDecoration(
                  gradient: LinearGradient(
                    colors: [
                      Color(0x0039D8FF),
                      Color(0xCC39D8FF),
                      Color(0x0039D8FF),
                    ],
                  ),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  void _selectCatalogTab(int tab) {
    final wasSearchResults = _searchResultsOnCurrentTab;
    final shouldReload =
        _catalogNeedsReload ||
        _items.isEmpty ||
        wasSearchResults ||
        _category.isNotEmpty ||
        _showRecommendations ||
        _search.text.trim().isNotEmpty ||
        _submittedQuery.isNotEmpty;
    final shouldReloadCategories =
        _categoriesNeedsReload ||
        _categoriesError != null ||
        _categories.length <= 1;
    final wasInitialized = _catalogInitialized;
    _debounce?.cancel();
    setState(() {
      _tab = tab;
      if (_catalogNeedsReload || wasSearchResults) {
        _items = [];
        _hasMore = true;
      }
      _searchResultsOnCurrentTab = false;
      _catalogNeedsReload = false;
      _showRecommendations = false;
      _search.clear();
      _searchVisible = false;
      _submittedQuery = '';
      _categorySelections[_group.id] = '';
      _error = null;
    });
    if (_scroll.hasClients) _scroll.jumpTo(0);
    if (!wasInitialized) {
      _ensureCatalogInitialized();
    } else {
      if (shouldReload) _load(useCache: true);
      if (shouldReloadCategories && !_categoriesLoading) {
        _loadCategories();
      }
    }
  }

  void _focusCurrentNavigation() {
    _navigationFocusNodes[_tab]?.requestFocus();
  }

  void _selectNavigationDestination(int tab) {
    if (tab == 0 || tab == 8) {
      _selectCatalogTab(tab);
      return;
    }
    _pauseCatalog();
    setState(() {
      if (_searchResultsOnCurrentTab) {
        _searchResultsOnCurrentTab = false;
        _catalogNeedsReload = true;
        _search.clear();
        _searchVisible = false;
        _submittedQuery = '';
        _items = [];
        _hasMore = true;
        _error = null;
      }
      _tab = tab;
    });
  }

  Widget _sideNavigation() {
    const tvEntries = <({int tab, IconData icon, String label})>[
      (tab: 2, icon: Icons.history_rounded, label: '最近觀看'),
      (tab: 1, icon: Icons.bookmark_border_rounded, label: '我的收藏'),
      (tab: 4, icon: Icons.local_fire_department_rounded, label: '紅果熱播榜'),
      (tab: 5, icon: Icons.people_alt_rounded, label: '真人熱播榜'),
      (tab: 6, icon: Icons.smart_toy_rounded, label: 'AI熱播榜'),
      (tab: 7, icon: Icons.auto_stories_rounded, label: '漫劇熱播榜'),
      (tab: 8, icon: Icons.category_rounded, label: '瀏覽'),
    ];
    const desktopEntries = <({int tab, IconData icon, String label})>[
      (tab: 2, icon: Icons.history_rounded, label: '最近觀看'),
      (tab: 1, icon: Icons.bookmark_border_rounded, label: '我的收藏'),
      (tab: 4, icon: Icons.local_fire_department_rounded, label: '紅果熱播榜'),
      (tab: 5, icon: Icons.people_alt_rounded, label: '真人熱播榜'),
      (tab: 6, icon: Icons.smart_toy_rounded, label: 'AI熱播榜'),
      (tab: 7, icon: Icons.auto_stories_rounded, label: '漫劇熱播榜'),
      (tab: 0, icon: Icons.category_rounded, label: '瀏覽'),
    ];
    final television = AppLayout.isTelevision(context);
    final entries = television ? tvEntries : desktopEntries;
    final theme = Theme.of(context);

    KeyEventResult handleNavigationKey(FocusNode node, KeyEvent event) {
      if (!television || (event is! KeyDownEvent && event is! KeyRepeatEvent)) {
        return KeyEventResult.ignored;
      }
      final activeIndex = entries.indexWhere(
        (entry) => _navigationFocusNodes[entry.tab]?.hasPrimaryFocus ?? false,
      );
      if (activeIndex < 0) return KeyEventResult.ignored;
      final key = event.logicalKey;
      if (event is KeyDownEvent || event is KeyRepeatEvent) {
        _cancelStartupFocusRetry();
      }
      if (key == LogicalKeyboardKey.arrowUp ||
          key == LogicalKeyboardKey.arrowDown) {
        final step = key == LogicalKeyboardKey.arrowDown ? 1 : -1;
        final nextIndex = (activeIndex + step).clamp(0, entries.length - 1);
        if (nextIndex != activeIndex) {
          final nextEntry = entries[nextIndex];
          _navigationFocusNodes[nextEntry.tab]?.requestFocus();
          _selectNavigationDestination(nextEntry.tab);
        }
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.arrowRight) {
        if (_tab == 1 || _tab == 2) {
          if (_savedGridFocus.hasTarget) _savedGridFocus.focusFirst();
          return KeyEventResult.handled;
        }
        FocusScope.of(context).focusInDirection(TraversalDirection.right);
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.arrowLeft) return KeyEventResult.handled;
      return KeyEventResult.ignored;
    }

    final screenSize = MediaQuery.sizeOf(context);
    final screenHeight = screenSize.height;
    final scale = (screenHeight / 820.0).clamp(0.84, 1.08).toDouble();
    final formFactor = AppLayout.formFactorOf(context);
    final pad = formFactor == FormFactor.pad;
    // Desktop window keeps a compact fixed rail; pad/car width scales
    // with the screen so labels stay whole and touch targets grow.
    final sideWidth = AppLayout.sideNavigationWidth(
      screenSize.width,
      formFactor,
    );
    final sideButtonWidth = sideWidth - (pad ? 24.0 : 14.0);

    Widget buildEntry(
      ({int tab, IconData icon, String label}) entry, {
      required double itemHeight,
      required double iconSize,
      required double labelSize,
      required double verticalPadding,
    }) {
      final selected = _tab == entry.tab;
      return SizedBox(
        width: sideButtonWidth,
        child: RemoteTarget(
          key: ValueKey('side-nav-${entry.tab}'),
          focusNode: _navigationFocusNodes.putIfAbsent(
            entry.tab,
            () => FocusNode(debugLabel: 'D TV navigation ${entry.tab}'),
          ),
          autofocus: television && selected,
          selected: selected,
          scrollAlignment: television ? 0.32 : 0,
          scrollAlignmentPolicy: television
              ? ScrollPositionAlignmentPolicy.explicit
              : null,
          onFocus: () {},
          onPressed: () {
            _navigationFocusNodes[entry.tab]?.requestFocus();
            _selectNavigationDestination(entry.tab);
          },
          label: entry.label,
          padding: EdgeInsets.symmetric(
            horizontal: television ? 7 : (pad ? 14 : 10),
            vertical: verticalPadding,
          ),
          radius: 11,
          borderWidth: 2,
          // Desktop uses a clean, borderless list with a filled active item.
          // TV retains outlined controls for remote-focus visibility.
          outlined: television,
          child: SizedBox(
            height: itemHeight,
            child: television
                ? Column(
                    mainAxisAlignment: MainAxisAlignment.center,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Icon(
                        entry.icon,
                        size: iconSize,
                        color: selected
                            ? theme.colorScheme.primary
                            : theme.colorScheme.onSurfaceVariant,
                      ),
                      const SizedBox(height: 3),
                      Text(
                        entry.label,
                        textAlign: TextAlign.center,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          fontSize: labelSize,
                          height: 1.12,
                          fontWeight: selected
                              ? FontWeight.w800
                              : FontWeight.w500,
                          color: selected
                              ? theme.colorScheme.onPrimaryContainer
                              : theme.colorScheme.onSurface,
                        ),
                      ),
                    ],
                  )
                : Row(
                    children: [
                      const SizedBox(width: 2),
                      Icon(
                        entry.icon,
                        size: iconSize,
                        color: selected
                            ? theme.colorScheme.primary
                            : theme.colorScheme.onSurfaceVariant,
                      ),
                      const SizedBox(width: 10),
                      Expanded(
                        child: Text(
                          entry.label,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          textAlign: TextAlign.left,
                          style: TextStyle(
                            fontSize: labelSize,
                            height: 1.1,
                            fontWeight: selected
                                ? FontWeight.w700
                                : FontWeight.w500,
                            color: selected
                                ? theme.colorScheme.onPrimaryContainer
                                : theme.colorScheme.onSurface,
                          ),
                        ),
                      ),
                    ],
                  ),
          ),
        ),
      );
    }

    return LayoutBuilder(
      builder: (context, constraints) {
        // Chen 2026-12-31: spacing grew but left text stayed
        // small on Windows/macOS/Android. Label and icon grow
        // with the widened rail on every non-TV form factor.
        final itemHeight = television
            ? 62.0
            : pad
            ? 56.0
            : (46.0 * scale).clamp(42.0, 50.0).toDouble();
        final iconSize = television
            ? 24.0
            : pad
            ? 25.0
            : (21.0 * scale).clamp(19.0, 22.0).toDouble();
        final labelSize = television
            ? 16.0
            : pad
            ? 17.5
            : (15.5 * scale).clamp(14.5, 16.5).toDouble();
        final verticalPadding = television ? 7.0 : (pad ? 6.0 : 1.0);

        return Focus(
          canRequestFocus: false,
          skipTraversal: true,
          onKeyEvent: handleNavigationKey,
          child: SizedBox(
            width: sideWidth,
            child: Padding(
              padding: EdgeInsets.symmetric(
                horizontal: pad ? 12 : 7,
                vertical: pad ? 10 : 6,
              ),
              child: television
                  ? SingleChildScrollView(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          for (final entry in entries)
                            Padding(
                              padding: EdgeInsets.only(bottom: pad ? 10 : 5),
                              child: buildEntry(
                                entry,
                                itemHeight: itemHeight,
                                iconSize: iconSize,
                                labelSize: labelSize,
                                verticalPadding: verticalPadding,
                              ),
                            ),
                        ],
                      ),
                    )
                  : SingleChildScrollView(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          for (final entry in entries)
                            Padding(
                              padding: EdgeInsets.only(bottom: pad ? 10 : 5),
                              child: buildEntry(
                                entry,
                                itemHeight: itemHeight,
                                iconSize: iconSize,
                                labelSize: labelSize,
                                verticalPadding: verticalPadding,
                              ),
                            ),
                        ],
                      ),
                    ),
            ),
          ),
        );
      },
    );
  }

  Widget _catalog() {
    final verificationSourceId = _verificationSourceId;
    if (verificationSourceId != null && !_searchResultsOnCurrentTab) {
      // 瀏覽 page catalog for a verification-walled source: category
      // chips and poster grid from the WebView, with the WebView
      // hidden but alive underneath (Chen 2026-12-20). Search is
      // this page's own header search — the wide app-bar field, or
      // the toggled SearchInput below on narrow layouts — routed
      // into the embedded catalog via _verificationController; the
      // catalog itself carries no second search field.
      final television =
          AppLayout.formFactorOf(context) == FormFactor.television;
      return Column(
        children: [
          // Sequential verification walk: progress + skip/cancel
          // above the current source's catalog (Chen 2026-12-24).
          if (_verificationQueue?.currentId == verificationSourceId)
            _verificationQueueBar(verificationSourceId),
          // 模糊封面開關常駐頂欄搜尋圖示左邊，搜尋列不重複放。
          if (_searchVisible && !television)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 4, 16, 4),
              child: SearchInput(
                key: ValueKey('search-${_group.id}'),
                controller: _search,
                focusNode: _desktopSearchFocus,
                autofocus: true,
                suggestions: _suggestionsClosure,
                onChanged: _searchChanged,
                onCancel: () =>
                    unawaited(widget.repository.cancelSuggestions()),
                onSearch: _submitSearch,
              ),
            ),
          Expanded(
            child: HumanVerificationCatalogView(
              key: ValueKey('verification-catalog-$verificationSourceId'),
              repository: widget.repository,
              store: widget.store,
              sourceId: verificationSourceId,
              controller: _verificationController,
              // Only the queue's current source auto-advances;
              // a plain single-source selection (Jable included)
              // passes no callback and behaves as before.
              onCatalogEntered:
                  _verificationQueue?.currentId == verificationSourceId
                  ? () => _verificationQueueCatalogEntered(verificationSourceId)
                  : null,
              // Item 8 no-result actions; 改搜全部站源 is
              // offered only when an all-sources group exists.
              onSearchAllSources:
                  _sourceGroups.any((group) => group.id == 'all')
                  ? _searchAllSources
                  : null,
              onClearSearch: _clearSearch,
            ),
          ),
        ],
      );
    }
    final items = _reveal(_visible);
    final formFactor = AppLayout.formFactorOf(context);
    final television = formFactor == FormFactor.television;
    final desktopWide =
        formFactor == FormFactor.pad || formFactor == FormFactor.window;
    return Column(
      children: [
        // 模糊封面開關常駐頂欄搜尋圖示左邊，搜尋列不重複放。
        if (_searchVisible && !television)
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 4, 16, 4),
            child: SearchInput(
              key: ValueKey('search-${_group.id}'),
              controller: _search,
              focusNode: _desktopSearchFocus,
              autofocus: true,
              suggestions: _suggestionsClosure,
              onChanged: _searchChanged,
              onCancel: () => unawaited(widget.repository.cancelSuggestions()),
              onSearch: _submitSearch,
            ),
          ),
        if (television && _searchResultsOnCurrentTab)
          Padding(
            key: const ValueKey('search-results-context'),
            padding: const EdgeInsets.fromLTRB(18, 4, 18, 8),
            child: Row(
              children: [
                const Icon(Icons.search_rounded, size: 20),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    '搜尋結果：${uiTraditional(_search.text.trim())}',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                TextButton.icon(
                  key: const ValueKey('search-results-return-to-ranking'),
                  onPressed: _leaveSearchResults,
                  icon: const Icon(Icons.arrow_back_rounded),
                  label: const Text('返回榜單'),
                ),
              ],
            ),
          ),
        if (_searchVisible &&
            _search.text.trim().isEmpty &&
            widget.store.recentSearches.isNotEmpty)
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 8),
            child: Row(
              children: [
                Expanded(
                  child: SingleChildScrollView(
                    scrollDirection: Axis.horizontal,
                    child: Row(
                      children: [
                        for (final query in widget.store.recentSearches)
                          Padding(
                            padding: const EdgeInsets.only(right: 8),
                            // Item 8: each recent search can be
                            // deleted on its own (the × on the
                            // chip), not only via clear-all.
                            child: InputChip(
                              key: ValueKey('recent-search-$query'),
                              avatar: const Icon(
                                Icons.history_rounded,
                                size: 16,
                              ),
                              label: Text(uiTraditional(query)),
                              deleteIcon: const Icon(
                                Icons.close_rounded,
                                size: 16,
                              ),
                              deleteButtonTooltipMessage:
                                  '刪除「${uiTraditional(query)}」',
                              onPressed: () => _submitSearch(query),
                              onDeleted: () => saveUserChange(
                                context,
                                () => widget.store.removeRecentSearch(query),
                              ),
                            ),
                          ),
                      ],
                    ),
                  ),
                ),
                IconButton(
                  tooltip: '清空最近搜尋',
                  onPressed: () =>
                      saveUserChange(context, widget.store.clearRecentSearches),
                  icon: const Icon(Icons.delete_outline_rounded, size: 20),
                ),
              ],
            ),
          ),
        if (!television || _tab == 8 || _searchResultsOnCurrentTab)
          CatalogFilters(
            key: ValueKey('filters-${_group.id}'),
            categories: _displayCategories,
            category: _displayCategory,
            error: _categoriesError == null
                ? null
                : uiTraditional(_categoriesError!),
            onCategory: _changeCategory,
            onRetry: () => _loadCategories(force: true),
            trailing: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                CatalogSortFilterButton(
                  key: const ValueKey('catalog-sort-button'),
                  activeCount: _activeFilterCount,
                  tooltip: _sortTooltip(),
                  onPressed: _chooseCatalogView,
                ),
                if (_supportsVipFilter)
                  IconButton(
                    tooltip: widget.store.hideVip ? 'VIP：隱藏' : 'VIP：顯示',
                    onPressed: () => saveUserChange(
                      context,
                      () => widget.store.setHideVip(!widget.store.hideVip),
                    ),
                    icon: VipIcon(hidden: widget.store.hideVip),
                  ),
              ],
            ),
          ),
        if ((!television || _tab == 8 || _searchResultsOnCurrentTab) &&
            !_showRecommendations)
          ActiveFilterSummary(labels: _activeFilterLabels),
        if (_showRecommendations)
          Expanded(
            child: GestureDetector(
              onHorizontalDragEnd: television ? null : _swipeCategory,
              child: RecommendationsScreen(
                repository: widget.repository,
                store: widget.store,
                embedded: true,
              ),
            ),
          )
        else ...[
          if (_loading && _items.isNotEmpty)
            const LinearProgressIndicator(minHeight: 2),
          // Stale cache paints first. A failed background refresh
          // over a visible cached catalog is a low-key notice, not
          // a red error banner: the catalog below is usable and the
          // full WAF error text only alarms (Chen, 2026-12-20:
          // 第一次海報慢、會出現錯誤紅 banner 但下方有快取目錄）.
          // The empty-catalog error panel below keeps the formal
          // message.
          if (!_loading && _items.isNotEmpty && _error != null)
            Container(
              key: const ValueKey('catalog-warning-banner'),
              width: double.infinity,
              color: Theme.of(context).colorScheme.surfaceContainerHigh,
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 2),
              child: Row(
                children: [
                  Icon(
                    Icons.info_outline_rounded,
                    size: 16,
                    color: Theme.of(context).colorScheme.onSurfaceVariant,
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      '目錄更新失敗，顯示上次內容',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        fontSize: 13,
                        color: Theme.of(context).colorScheme.onSurfaceVariant,
                      ),
                    ),
                  ),
                  TextButton(
                    onPressed: () => _load(force: true),
                    child: const Text('重試'),
                  ),
                ],
              ),
            ),
          Expanded(
            child: GestureDetector(
              onHorizontalDragEnd: television ? null : _swipeCategory,
              child: _loading && _items.isEmpty
                  ? const Center(
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          CircularProgressIndicator(),
                          SizedBox(height: 18),
                          Text('正在載入劇集'),
                        ],
                      ),
                    )
                  : _items.isEmpty && _error != null
                  ? StatusPanel(
                      title: '暫時無法載入',
                      message: uiTraditional(_error!),
                      onRetry: () => _load(force: true),
                      icon: Icons.wifi_off_rounded,
                    )
                  : items.isEmpty
                  ? _emptyCatalogPanel(television: television)
                  : LayoutBuilder(
                      builder: (context, constraints) {
                        if (television) {
                          return _televisionGrid(
                            items,
                            constraints.maxWidth,
                            key:
                                'catalog-${_group.id}-$_category-$_submittedQuery',
                            controller: _scroll,
                            footer: Padding(
                              padding: const EdgeInsets.fromLTRB(18, 0, 18, 24),
                              child: Center(
                                child: _loadingMore
                                    ? const CircularProgressIndicator()
                                    : _hiddenItems || _hasMore
                                    ? RemoteButton(
                                        label: '載入更多',
                                        icon: Icons.expand_more,
                                        onPressed: _showMore,
                                      )
                                    : const Text('已經看到這裡的全部劇集'),
                              ),
                            ),
                          );
                        }
                        final padding = constraints.maxWidth < 600
                            ? 16.0
                            : 24.0;
                        final gridWidth = constraints.maxWidth - 2 * padding;
                        final gridColumns = _posterColumns(
                          constraints.maxWidth,
                        );
                        const gridSpacing = 14.0;
                        final tileWidth =
                            (gridWidth - (gridColumns - 1) * gridSpacing) /
                            gridColumns;
                        return CustomScrollView(
                          controller: _scroll,
                          physics: const AlwaysScrollableScrollPhysics(),
                          slivers: [
                            SliverPadding(
                              padding: EdgeInsets.fromLTRB(
                                padding,
                                0,
                                padding,
                                16,
                              ),
                              sliver: SliverGrid(
                                gridDelegate: desktopWide
                                    ? SliverGridDelegateWithFixedCrossAxisCount(
                                        crossAxisCount: gridColumns,
                                        mainAxisExtent: DramaTile.extentFor(
                                          context,
                                          tileWidth,
                                        ),
                                        crossAxisSpacing: gridSpacing,
                                        mainAxisSpacing: gridSpacing,
                                      )
                                    : dramaGridDelegate(
                                        context,
                                        gridWidth,
                                        columnWidth: constraints.maxWidth,
                                      ),
                                delegate: SliverChildBuilderDelegate(
                                  (_, index) => _catalogTile(items[index]),
                                  childCount: items.length,
                                ),
                              ),
                            ),
                            SliverToBoxAdapter(
                              child: Padding(
                                padding: const EdgeInsets.only(bottom: 24),
                                child: Center(
                                  child: _loadingMore
                                      ? const CircularProgressIndicator()
                                      : _hiddenItems || _hasMore
                                      ? OutlinedButton.icon(
                                          onPressed: _showMore,
                                          icon: const Icon(
                                            Icons.expand_more_rounded,
                                          ),
                                          label: const Text('載入更多'),
                                        )
                                      : Text(
                                          '已經看到這裡的全部劇集',
                                          style: TextStyle(
                                            color: Theme.of(
                                              context,
                                            ).colorScheme.onSurfaceVariant,
                                            fontSize: 12,
                                          ),
                                        ),
                                ),
                              ),
                            ),
                          ],
                        );
                      },
                    ),
            ),
          ),
        ],
      ],
    );
  }

  /// Empty catalog panel. A search with no result offers
  /// 「改搜全部站源／清除搜尋」 (item 8; the all-sources action
  /// hides when already searching all of them), and an empty
  /// catalog caused by active conditions offers
  /// 「清除全部篩選」 (item 9). 載入更多 stays when paging can
  /// still surface results.
  Widget _emptyCatalogPanel({required bool television}) {
    final query = _search.text.trim();
    final canLoadMore =
        _hasMore &&
        !_loadingMore &&
        (!_onlineSearch ||
            _search.text.isEmpty ||
            _group.sources.any((source) => source.pagedSearch));
    final showSearchActions = query.isNotEmpty;
    final showClearFilters = !showSearchActions && _activeFilterCount > 0;
    return StatusPanel(
      title: '沒有找到符合的影片',
      message: showSearchActions
          ? _allSources
                ? '「${uiTraditional(query)}」在全部站源都沒有結果，可以換個關鍵字。'
                : '「${uiTraditional(query)}」在目前站源沒有結果，可以改搜全部站源。'
          : showClearFilters
          ? '目前的排序與篩選條件下沒有影片，可以清除全部篩選。'
          : _hideVip
          ? '可以換個搜尋詞，或顯示 VIP 內容。'
          : widget.store.sources.length > 1
          ? '可以換個搜尋詞，或改用其他片源。'
          : '可以換個搜尋詞，或重新整理後重試。',
      onRetry: canLoadMore ? () => _load(more: true) : null,
      action: '載入更多',
      secondaryAction: showSearchActions
          ? SearchNoResultActions(
              onSearchAllSources:
                  !_allSources &&
                      _sourceGroups.any((group) => group.id == 'all')
                  ? () => _searchAllSources(query)
                  : null,
              onClearSearch: _clearSearch,
              autofocusFirst: television && !canLoadMore,
            )
          : showClearFilters
          ? OutlinedButton.icon(
              key: const ValueKey('catalog-empty-clear-filters'),
              autofocus: television && !canLoadMore,
              onPressed: () => unawaited(_clearCatalogConditions()),
              icon: const Icon(Icons.filter_alt_off_rounded),
              label: const Text('清除全部篩選'),
            )
          : null,
    );
  }

  /// Poster density follows the selected form factor, not only viewport width.
  int _posterColumns(double width) =>
      posterColumnsForWidth(AppLayout.formFactorOf(context), width);

  Widget _televisionGrid(
    List<Drama> items,
    double width, {
    required String key,
    ScrollController? controller,
    Widget? footer,
  }) {
    final columns = _posterColumns(width);
    final tileWidth = (width - 36 - (columns - 1) * 14) / columns;
    return RemoteGrid(
      key: ValueKey('tv-grid-$key'),
      itemKeys: items.map((item) => item.id).toList(),
      columns: columns,
      itemExtent: DramaTile.extentFor(context, tileWidth - 14) + 14,
      controller: controller,
      footer: footer,
      onExitLeft: _focusCurrentNavigation,
      padding: const EdgeInsets.fromLTRB(18, 2, 18, 18),
      itemBuilder: (_, index, node, onFocus) => _catalogTile(
        items[index],
        focusNode: node,
        onFocus: () {
          onFocus();
          _scheduleDetailPreload(items[index]);
        },
      ),
    );
  }
}

class _DtvBannerBackdropPainter extends CustomPainter {
  const _DtvBannerBackdropPainter();

  @override
  void paint(Canvas canvas, Size size) {
    final rect = Offset.zero & size;
    canvas.drawRect(
      rect,
      Paint()
        ..shader = const LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [Color(0xFF050A12), Color(0xFF0A1A2D), Color(0xFF06101E)],
        ).createShader(rect),
    );
    final upperGlow = Path()
      ..moveTo(size.width * .46, 0)
      ..lineTo(size.width, 0)
      ..lineTo(size.width, size.height * .43)
      ..cubicTo(
        size.width * .80,
        size.height * .28,
        size.width * .64,
        size.height * .21,
        size.width * .46,
        0,
      )
      ..close();
    canvas.drawPath(upperGlow, Paint()..color = const Color(0x1838A9FF));

    final wave = Path()
      ..moveTo(size.width * .30, size.height * 1.06)
      ..cubicTo(
        size.width * .55,
        size.height * .98,
        size.width * .66,
        size.height * .24,
        size.width * 1.06,
        size.height * .12,
      );
    canvas.drawPath(
      wave,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = size.height * .025
        ..strokeCap = StrokeCap.round
        ..color = const Color(0x8834BEFF),
    );

    final thinWave = Path()
      ..moveTo(size.width * .43, size.height * 1.04)
      ..cubicTo(
        size.width * .70,
        size.height * .87,
        size.width * .77,
        size.height * .42,
        size.width * 1.04,
        size.height * .34,
      );
    canvas.drawPath(
      thinWave,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 1
        ..color = const Color(0x6647E5FF),
    );

    final lowerGlow = Path()
      ..moveTo(size.width * .52, size.height)
      ..cubicTo(
        size.width * .72,
        size.height * .88,
        size.width * .80,
        size.height * .62,
        size.width,
        size.height * .58,
      )
      ..lineTo(size.width, size.height)
      ..close();
    canvas.drawPath(
      lowerGlow,
      Paint()
        ..shader = LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [const Color(0x002A9EFF), const Color(0x222A9EFF)],
        ).createShader(rect),
    );
  }

  @override
  bool shouldRepaint(covariant _DtvBannerBackdropPainter oldDelegate) => false;
}
