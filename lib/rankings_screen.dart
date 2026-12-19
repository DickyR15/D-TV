import 'dart:async';

import 'package:flutter/material.dart';

import 'app_layout.dart';

import 'catalog_filters.dart';
import 'core_bridge.dart';
import 'detail_screen.dart';
import 'playback_launch_screen.dart';
import 'drama_actions.dart';
import 'local_store.dart';
import 'models.dart';
import 'diary_service.dart';
import 'ranking_models.dart';
import 'ranking_search_cache.dart';
import 'remote_widgets.dart';
import 'widgets.dart';
import 'ui_localization.dart';

class RankingsScreen extends StatefulWidget {
  const RankingsScreen({
    super.key,
    required this.repository,
    required this.store,
    required this.initialGroup,
    this.initialBoardId,
    this.embedded = false,
    this.onExitLeft,
  });
  final AppRepository repository;
  final LocalStore store;
  final String initialGroup;
  final String? initialBoardId;
  final bool embedded;
  final VoidCallback? onExitLeft;

  @override
  State<RankingsScreen> createState() => _RankingsScreenState();
}

class _RankingSnapshot {
  _RankingSnapshot({
    required this.items,
    required this.page,
    required this.hasMore,
    required this.updatedText,
    required this.checkedAt,
  });

  final List<RankingItem> items;
  final int page;
  final bool hasMore;
  final String updatedText;
  final DateTime checkedAt;

  bool get isFresh {
    final age = DateTime.now().difference(checkedAt);
    // Leave a small margin under the native ranking cache's five-minute TTL.
    return !age.isNegative && age < const Duration(minutes: 4);
  }
}

class _RankingPageSnapshot {
  const _RankingPageSnapshot({required this.page, required this.checkedAt});

  final RankingPage page;
  final DateTime checkedAt;

  bool get isFresh {
    final age = DateTime.now().difference(checkedAt);
    return !page.stale &&
        page.warning.isEmpty &&
        !age.isNegative &&
        age < const Duration(minutes: 4);
  }
}

class _RankingMemory {
  List<RankingBoard>? boards;
  Future<List<RankingBoard>>? boardsFuture;
  final pages = <String, _RankingSnapshot>{};
  // The four Red Fruit hot boards are preloaded to 100 items (five 20-item
  // pages each) in a serialized background queue.
  final prefetchedPages = <String, _RankingPageSnapshot>{};
  final prefetchingPages = <String, Future<RankingPage>>{};
  final boardRefreshVersions = <String, int>{};
  DateTime? top100LastRefreshAt;
  Future<void>? top100RefreshFuture;
  bool top100ForceRefreshRequested = false;
  bool top100PrefetchStarted = false;
  bool top100PreloadIncomplete = false;
  int top100AutomaticRetryCount = 0;
}

final Expando<_RankingMemory> _rankingMemoryByRepository =
    Expando<_RankingMemory>('D-TV ranking memory');

class _RankingsScreenState extends State<RankingsScreen>
    with WidgetsBindingObserver {
  final _scroll = ScrollController();
  List<RankingBoard> _boards = [];
  RankingBoard? _board;
  List<RankingItem> _items = [];
  bool _loading = true;
  bool _foregroundRequestInProgress = false;
  bool _more = false;
  bool _hasMore = false;
  bool _failedMore = false;
  int _page = 1;
  int _generation = 0;
  int _automaticRetries = 0;
  static const _maxHongguoRetries = 3;
  Timer? _retryTimer;
  String? _error;
  String _updated = '';

  _RankingMemory get _memory =>
      _rankingMemoryByRepository[widget.repository] ??= _RankingMemory();

  bool get _isHotBoardPreloading =>
      _board != null &&
      _isRedFruitHotBoard(_board!) &&
      _memory.top100RefreshFuture != null;

  /// The four legacy hot boards, served by the native official
  /// website ranking.
  bool _isRedFruitHotBoard(RankingBoard board) =>
      _redFruitHotBoardIds.contains(board.id);

  List<RankingBoard> _redFruitHotBoards(List<RankingBoard> boards) => [
    for (final legacyId in _redFruitHotBoardIds)
      ...boards.where((board) => board.id == legacyId),
  ];

  String _userFacingError(Object error) {
    final message = error.toString();
    if (message.contains('context deadline exceeded') ||
        message.contains('deadline exceeded') ||
        message.contains('i/o timeout')) {
      return '榜單請求逾時，請重試或稍後再試。';
    }
    return message;
  }

  static const _redFruitHotBoardIds = <String>{
    'hongguo-hot',
    'hongguo-real',
    'hongguo-ai',
    'hongguo-comic',
  };
  // Official website boards are five 20-row pages; the native layer
  // returns all of them in the page-1 reply.
  static const _redFruitPreloadPageCount = 5;
  static const _top100RefreshInterval = Duration(minutes: 15);

  Timer? _top100RefreshTimer;
  Timer? _top100RetryTimer;

  String _rankingPageKey(String boardId, int page) => '$boardId:$page';

  Future<RankingPage> _loadRankingPage(
    RankingBoard board,
    int page, {
    required bool preferPrefetch,
  }) async {
    final key = _rankingPageKey(board.id, page);
    if (preferPrefetch) {
      final cached = _memory.prefetchedPages.remove(key);
      if (cached != null && cached.isFresh) return cached.page;

      final pending = _memory.prefetchingPages[key];
      if (pending != null) {
        try {
          final result = await pending;
          // A queued background page can finish while this load is waiting.
          _memory.prefetchedPages.remove(key);
          return result;
        } catch (_) {
          // Background prefetch errors are silent; retry on the user path.
        }
      }
    }
    return widget.repository.rankings(board.id, page: page);
  }

  Future<bool> _waitForPlaybackPriority() async {
    // Stop issuing new background ranking requests while playback has priority.
    while (mounted && CoverRequestScheduler.backgroundPaused) {
      await Future<void>.delayed(const Duration(milliseconds: 200));
    }
    return mounted;
  }

  Future<RankingPage> _requestAndCacheRankingPage(
    RankingBoard board,
    int page,
  ) async {
    final key = _rankingPageKey(board.id, page);
    final boardRefreshVersion = _memory.boardRefreshVersions[board.id] ?? 0;
    if (page == 1) {
      final cached = _memory.pages[board.id];
      if (cached != null &&
          cached.isFresh &&
          cached.page == 1 &&
          cached.items.isNotEmpty) {
        return RankingPage(
          items: cached.items,
          page: 1,
          hasMore: cached.hasMore,
          updatedText: cached.updatedText,
        );
      }
    } else {
      final cached = _memory.prefetchedPages[key];
      if (cached != null && cached.isFresh) return cached.page;
    }

    final pendingRequest = _memory.prefetchingPages[key];
    if (pendingRequest != null) return pendingRequest;

    late final Future<RankingPage> pending;
    pending = widget.repository
        .rankings(board.id, page: page)
        .then((result) {
          final versionIsCurrent =
              (_memory.boardRefreshVersions[board.id] ?? 0) ==
              boardRefreshVersion;
          if (versionIsCurrent &&
              result.items.isNotEmpty &&
              !result.stale &&
              result.warning.isEmpty) {
            if (board.source == 'hongguo') {
              RankingSearchCache.remember(
                result.items.map((item) => item.drama),
              );
            }
            if (page == 1) {
              final previous = _memory.pages[board.id];
              if (previous == null || !previous.isFresh) {
                _memory.pages[board.id] = _RankingSnapshot(
                  items: List<RankingItem>.unmodifiable(result.items),
                  page: 1,
                  hasMore: result.hasMore,
                  updatedText: result.displayUpdated,
                  checkedAt: DateTime.now(),
                );
              }
            } else {
              _memory.prefetchedPages[key] = _RankingPageSnapshot(
                page: result,
                checkedAt: DateTime.now(),
              );
            }
          }
          return result;
        })
        .whenComplete(() {
          if (identical(_memory.prefetchingPages[key], pending)) {
            _memory.prefetchingPages.remove(key);
          }
        });
    _memory.prefetchingPages[key] = pending;
    return pending;
  }

  void _prefetchNextPage(RankingBoard board, RankingPage current) {
    if (!_isRedFruitHotBoard(board) ||
        board.source != 'hongguo' ||
        current.page != 1 ||
        current.items.isEmpty ||
        !current.hasMore ||
        current.stale ||
        current.warning.isNotEmpty ||
        _memory.top100PrefetchStarted) {
      return;
    }
    _memory.top100PrefetchStarted = true;
    unawaited(
      _scheduleTop100Refresh(
        force: false,
        activeBoard: board,
        activeFirstPage: current,
      ),
    );
  }

  Future<void> _scheduleTop100Refresh({
    required bool force,
    RankingBoard? activeBoard,
    RankingPage? activeFirstPage,
  }) async {
    final running = _memory.top100RefreshFuture;
    if (running != null) {
      if (!force) {
        await running;
        return;
      }
      _memory.top100ForceRefreshRequested = true;
      await running;
      if (!mounted) return;
      if (_memory.top100ForceRefreshRequested) {
        _memory.top100ForceRefreshRequested = false;
        await _runTop100Refresh(force: true);
      } else {
        final queued = _memory.top100RefreshFuture;
        if (queued != null) await queued;
      }
      return;
    }
    await _runTop100Refresh(
      force: force,
      activeBoard: activeBoard,
      activeFirstPage: activeFirstPage,
    );
  }

  Future<void> _runTop100Refresh({
    required bool force,
    RankingBoard? activeBoard,
    RankingPage? activeFirstPage,
  }) {
    late final Future<void> pending;
    pending =
        _refreshTop100ForAllHotBoards(
          force: force,
          activeBoard: activeBoard,
          activeFirstPage: activeFirstPage,
        ).whenComplete(() {
          if (mounted) {
            _memory.top100LastRefreshAt = DateTime.now();
            if (_memory.top100PreloadIncomplete) {
              _memory.top100PrefetchStarted = false;
              if (_memory.top100AutomaticRetryCount == 0) {
                _memory.top100AutomaticRetryCount = 1;
                _top100RetryTimer?.cancel();
                _top100RetryTimer = Timer(const Duration(seconds: 3), () {
                  if (mounted) unawaited(_scheduleTop100Refresh(force: false));
                });
              }
            } else {
              _memory.top100AutomaticRetryCount = 0;
            }
          }
          if (identical(_memory.top100RefreshFuture, pending)) {
            _memory.top100RefreshFuture = null;
          }
          if (mounted) setState(() {});
        });
    _memory.top100RefreshFuture = pending;
    return pending;
  }

  Future<void> _refreshTop100ForAllHotBoards({
    required bool force,
    RankingBoard? activeBoard,
    RankingPage? activeFirstPage,
  }) async {
    _memory.top100PreloadIncomplete = false;
    List<RankingBoard> boards;
    try {
      boards = _redFruitHotBoards(
        await _loadBoardsCached(),
      ).where((board) => widget.store.allowsSource(board.source)).toList();
    } catch (_) {
      _memory.top100PreloadIncomplete = true;
      return;
    }

    // Refresh boards concurrently. Each board still requests its own pages in
    // order, but four independent boards no longer wait for one another.
    await Future.wait([
      for (final board in boards)
        _refreshTop100ForBoard(
          board,
          force: force,
          activeBoard: activeBoard,
          activeFirstPage: activeFirstPage,
        ),
    ]);
  }

  Future<void> _refreshTop100ForBoard(
    RankingBoard board, {
    required bool force,
    RankingBoard? activeBoard,
    RankingPage? activeFirstPage,
  }) async {
    if (!mounted) return;
    RankingPage firstPage;
    // The active board may already have been loaded in the foreground to
    // the full top-100 (page > 1, hasMore == false); accept it as supplied
    // so the background refresh only fills the other hot boards.
    final suppliedFirstPage =
        board.id == activeBoard?.id &&
        activeFirstPage != null &&
        (activeFirstPage.page == 1 ||
            activeFirstPage.items.length >= 100 ||
            !activeFirstPage.hasMore);
    if (suppliedFirstPage) {
      firstPage = activeFirstPage;
    } else {
      try {
        if (!await _waitForPlaybackPriority()) return;
        firstPage = force
            ? await widget.repository.rankings(board.id, page: 1, force: true)
            : await _requestAndCacheRankingPage(board, 1);
      } catch (_) {
        // A failed board must not block the other hot boards from preloading.
        _memory.top100PreloadIncomplete = true;
        return;
      }
    }
    if (firstPage.items.isEmpty ||
        firstPage.stale ||
        firstPage.warning.isNotEmpty) {
      _memory.top100PreloadIncomplete = true;
      return;
    }

    if (force) {
      _memory.boardRefreshVersions[board.id] =
          (_memory.boardRefreshVersions[board.id] ?? 0) + 1;
      final prefix = '${board.id}:';
      _memory.prefetchedPages.removeWhere((key, _) => key.startsWith(prefix));
      _memory.prefetchingPages.removeWhere((key, _) => key.startsWith(prefix));
    }

    // Keep an already-rendered cached top-100 on screen while refreshing.
    // Replace one rank range at a time as the fresh upstream pages arrive.
    final previousSnapshot = _memory.pages[board.id];
    final preserveCachedRows =
        previousSnapshot != null &&
        previousSnapshot.items.length > firstPage.items.length &&
        firstPage.hasMore;
    // A ranking is a list of rank positions, not a set of unique drama IDs.
    // Some upstream pages can overlap/repeat IDs; keying by ID silently drops
    // those ranked rows and turns a 100-entry board into e.g. 85 visible items.
    final rows = <int, RankingItem>{
      if (preserveCachedRows)
        for (final item in previousSnapshot.items) item.rank: item,
    };

    void mergePage(RankingPage incoming) {
      // Never assume a fixed page size when merging by rank.
      for (final item in incoming.items) {
        rows[item.rank] = item;
      }
      if (!incoming.hasMore && incoming.items.isNotEmpty) {
        final maxRank = incoming.items
            .map((item) => item.rank)
            .reduce((a, b) => a > b ? a : b);
        rows.removeWhere((rank, _) => rank > maxRank);
      }
    }

    mergePage(firstPage);
    var items = rows.values.toList()..sort((a, b) => a.rank.compareTo(b.rank));
    if (items.length > 100) items = items.take(100).toList();
    if (board.source == 'hongguo' && _isRedFruitHotBoard(board)) {
      RankingSearchCache.remember(items.map((item) => item.drama));
    }
    var page = firstPage.page;
    var hasMore = firstPage.hasMore;
    var updatedText = firstPage.displayUpdated;

    int displayPage() {
      if (items.length >= 100) return _redFruitPreloadPageCount;
      if (preserveCachedRows && hasMore && previousSnapshot.page > page) {
        return previousSnapshot.page;
      }
      return page;
    }

    bool displayHasMore() => items.length >= 100 ? false : hasMore;

    void publishSnapshot() {
      final refreshStillUsesOldPages =
          preserveCachedRows && hasMore && page < _redFruitPreloadPageCount;
      final snapshotPage = displayPage();
      final snapshotHasMore = displayHasMore();
      _memory.pages[board.id] = _RankingSnapshot(
        items: List<RankingItem>.unmodifiable(items),
        page: snapshotPage,
        hasMore: snapshotHasMore,
        updatedText: updatedText,
        checkedAt: refreshStillUsesOldPages
            ? DateTime.now().subtract(const Duration(minutes: 5))
            : DateTime.now(),
      );
      if (mounted && _board?.id == board.id) {
        setState(() {
          _items = List<RankingItem>.of(items);
          _page = snapshotPage;
          _hasMore = snapshotHasMore;
          _updated = updatedText;
          _loading = false;
          _error = null;
          _failedMore = false;
          _more = false;
        });
      }
    }

    // The cached list is already visible. Publish only if there is no richer
    // snapshot to preserve, then refresh each 20-item range in the background.
    if (force) publishSnapshot();

    for (
      var nextPage = 2;
      nextPage <= _redFruitPreloadPageCount && hasMore;
      nextPage++
    ) {
      RankingPage result;
      try {
        if (!await _waitForPlaybackPriority()) return;
        result = force
            ? await widget.repository.rankings(
                board.id,
                page: nextPage,
                force: true,
              )
            : await _requestAndCacheRankingPage(board, nextPage);
      } catch (_) {
        // Keep the pages obtained so far; the visible list can retry the next page.
        _memory.top100PreloadIncomplete = true;
        break;
      }
      if (result.page != nextPage ||
          result.items.isEmpty ||
          result.stale ||
          result.warning.isNotEmpty) {
        _memory.top100PreloadIncomplete = true;
        break;
      }

      if (force) {
        _memory.prefetchedPages[_rankingPageKey(board.id, nextPage)] =
            _RankingPageSnapshot(page: result, checkedAt: DateTime.now());
      }
      mergePage(result);
      items = rows.values.toList()..sort((a, b) => a.rank.compareTo(b.rank));
      if (items.length > 100) items = items.take(100).toList();
      if (board.source == 'hongguo' && _isRedFruitHotBoard(board)) {
        RankingSearchCache.remember(items.map((item) => item.drama));
      }
      page = result.page;
      hasMore = result.hasMore;
      if (result.displayUpdated.isNotEmpty) updatedText = result.displayUpdated;

      // Show progress page-by-page without ever collapsing a cached 100-item
      // list back to 20 while the remaining cached ranges are being refreshed.
      publishSnapshot();
    }

    if (force) publishSnapshot();
  }

  Future<List<RankingBoard>> _loadBoardsCached({bool force = false}) {
    final memory = _memory;
    if (force) {
      // A retry must really refetch, not serve the cached board list.
      memory.boards = null;
      memory.boardsFuture = null;
    }
    final boards = memory.boards;
    if (boards != null) return Future.value(boards);
    final pending = memory.boardsFuture;
    if (pending != null) return pending;

    late final Future<List<RankingBoard>> future;
    future = widget.repository
        .rankingBoards()
        .then((result) {
          memory.boards = List<RankingBoard>.unmodifiable(result);
          return memory.boards!;
        })
        .whenComplete(() {
          if (identical(memory.boardsFuture, future)) {
            memory.boardsFuture = null;
          }
        });
    memory.boardsFuture = future;
    return future;
  }

  Future<void> _restoreCachedHotBoards(List<RankingBoard> boards) async {
    final hotBoards = _redFruitHotBoards(boards);
    await Future.wait([
      for (final board in hotBoards)
        () async {
          try {
            final result = await widget.repository.cachedRankingTop100(
              board.id,
            );
            if (!mounted || result == null || result.items.isEmpty) return;
            final current = _memory.pages[board.id];
            if (current != null &&
                current.isFresh &&
                current.items.length >= result.items.length) {
              return;
            }
            _memory.pages[board.id] = _RankingSnapshot(
              items: List<RankingItem>.unmodifiable(result.items),
              page: result.page,
              hasMore: result.hasMore,
              updatedText: result.displayUpdated,
              checkedAt: result.stale || result.warning.isNotEmpty
                  ? DateTime.now().subtract(const Duration(minutes: 5))
                  : DateTime.now(),
            );
            RankingSearchCache.remember(result.items.map((item) => item.drama));
          } catch (_) {
            // Cache restoration is opportunistic. A missing snapshot falls
            // back to the normal first-page load and background prefetch.
          }
        }(),
    ]);
  }

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _scroll.addListener(_onScroll);
    widget.repository.catalogUpdates.addListener(_metadataChanged);
    unawaited(
      _initialize().then((_) {
        final lastRefresh = _memory.top100LastRefreshAt;
        if (mounted &&
            lastRefresh != null &&
            DateTime.now().difference(lastRefresh) >= _top100RefreshInterval) {
          unawaited(_scheduleTop100Refresh(force: true));
        }
      }),
    );
    _top100RefreshTimer = Timer.periodic(_top100RefreshInterval, (_) {
      if (mounted) unawaited(_scheduleTop100Refresh(force: true));
    });
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    widget.repository.catalogUpdates.removeListener(_metadataChanged);
    _generation++;
    _retryTimer?.cancel();
    _top100RefreshTimer?.cancel();
    _top100RetryTimer?.cancel();
    _scroll.removeListener(_onScroll);
    _scroll.dispose();
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed ||
        !mounted ||
        _board?.source != 'hongguo' ||
        _loading ||
        _foregroundRequestInProgress ||
        _more ||
        _error == null ||
        _retryTimer?.isActive == true ||
        !(ModalRoute.of(context)?.isCurrent ?? true)) {
      return;
    }
    // Resume after standby with a fresh foreground attempt, not a cached
    // failed response. Do not start another load while one is pending.
    unawaited(_load(force: true, quiet: _items.isNotEmpty));
  }

  void _scheduleRankingRetry(
    RankingBoard board,
    int generation, {
    required bool more,
  }) {
    final hongguo = board.source == 'hongguo';
    if (more ||
        (!hongguo && _items.isNotEmpty) ||
        _automaticRetries >= (hongguo ? _maxHongguoRetries : 1)) {
      return;
    }
    final attempt = ++_automaticRetries;
    _retryTimer?.cancel();
    final delay = Duration(milliseconds: 800 * (1 << (attempt - 1)));
    DiaryService.add(
      '[Ranking] retry board=${board.id} attempt=$attempt delayMs=${delay.inMilliseconds}',
    );
    _retryTimer = Timer(delay, () {
      if (!mounted || generation != _generation || _board?.id != board.id) {
        return;
      }
      unawaited(_load(
        force: hongguo,
        quiet: _items.isNotEmpty,
        automatic: true,
      ));
    });
  }

  void _onScroll() {
    if (!mounted ||
        !_hasMore ||
        _loading ||
        _more ||
        _isHotBoardPreloading ||
        !_scroll.hasClients) {
      return;
    }
    final position = _scroll.position;
    final threshold = (position.viewportDimension * 1.2).clamp(260.0, 720.0);
    if (position.extentAfter <= threshold) {
      _load(more: true);
    }
  }

  void _metadataChanged() {
    if (mounted) setState(() {});
  }

  Future<void> _initialize({bool force = false}) async {
    final generation = ++_generation;
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final boards = (await _loadBoardsCached(
        force: force,
      )).where((board) => widget.store.allowsSource(board.source)).toList();
      if (!mounted || generation != _generation) return;

      // Pull cached 100-item snapshots from the native disk cache before
      // asking the provider for new HTML. The cache-only call never waits on
      // the network, so previously seen boards can paint all posters at once.
      await _restoreCachedHotBoards(boards);
      if (!mounted || generation != _generation) return;

      // Never fall back to an unrelated provider's first board. A source
      // without a registered ranking board should show the empty-state message.
      final selectedBoard =
          boards
              .where((board) => board.id == widget.initialBoardId)
              .firstOrNull ??
          boards
              .where((board) => board.groupId == widget.initialGroup)
              .firstOrNull;
      final cached = selectedBoard == null
          ? null
          : _memory.pages[selectedBoard.id];
      setState(() {
        _boards = boards;
        _board = selectedBoard;
        if (cached != null && cached.items.isNotEmpty) {
          _items = List<RankingItem>.of(cached.items);
          _page = cached.page;
          _hasMore = cached.hasMore;
          _updated = cached.updatedText;
        }
        _loading =
            selectedBoard != null && (cached == null || cached.items.isEmpty);
      });
      if (_board != null) {
        if (cached == null || cached.items.isEmpty) {
          await _load();
        } else if (_board!.source == 'hongguo' &&
            cached.items.length < 100 &&
            cached.hasMore) {
          // A partial Hongguo ranking must be completed in one refresh,
          // not left for the user to scroll page by page.
          await _load();
        } else if (_isRedFruitHotBoard(_board!)) {
          if (!cached.isFresh) {
            // Keep every cached poster visible while all four boards refresh.
            unawaited(_scheduleTop100Refresh(force: true));
          }
        } else if (!cached.isFresh) {
          await _load();
        }
      }
    } catch (error) {
      if (mounted && generation == _generation) {
        setState(() {
          _loading = false;
          _error = _userFacingError(error);
        });
      }
    }
  }

  /// Hongguo rankings load the full board in one foreground refresh:
  /// the native official board returns all five pages in the page-1
  /// reply (JS boards page sequentially until 100 rows or
  /// hasMore == false), then it is presented once. The user never has
  /// to scroll to accumulate the ranking. A failure propagates as the
  /// formal error state with retry.
  Future<RankingPage> _loadHongguoTop100(
    RankingBoard board, {
    required bool force,
  }) async {
    final rows = <int, RankingItem>{};
    var updatedText = '';
    var lastPage = 1;
    var hasMore = false;
    var warning = '';
    var stale = false;
    // 20 pages bounds pathological JS boards while still reaching 100
    // rows for any sane page size.
    for (var page = 1; page <= 20; page++) {
      final result = await widget.repository.rankings(
        board.id,
        page: page,
        force: force,
      );
      if (result.warning.isNotEmpty || result.stale ||
          (page == 1 && result.items.isEmpty)) {
        warning = result.warning.isNotEmpty
            ? result.warning
            : '紅果榜單資料尚未完整回傳，請稍後重試';
        stale = true;
        if (page == 1) {
          for (final item in result.items) {
            rows[item.rank] = item;
          }
          lastPage = result.page;
          updatedText = result.displayUpdated;
        }
        hasMore = true;
        break;
      }
      if (result.items.isEmpty) {
        hasMore = false;
        break;
      }
      for (final item in result.items) {
        rows[item.rank] = item;
      }
      lastPage = result.page;
      hasMore = result.hasMore;
      if (result.displayUpdated.isNotEmpty) updatedText = result.displayUpdated;
      if (rows.length >= 100 || !hasMore) break;
    }
    var items = rows.values.toList()..sort((a, b) => a.rank.compareTo(b.rank));
    if (items.length > 100) items = items.take(100).toList();
    return RankingPage(
      items: items,
      page: lastPage,
      hasMore: items.length >= 100 ? false : hasMore,
      updatedText: updatedText,
      warning: warning,
      stale: stale,
    );
  }

  Future<void> _load({
    bool more = false,
    bool force = false,
    bool quiet = false,
    bool automatic = false,
  }) async {
    final board = _board;
    if (board == null ||
        more &&
            (_loading ||
                _foregroundRequestInProgress ||
                _more ||
                !_hasMore ||
                (_isHotBoardPreloading && _isRedFruitHotBoard(board)))) {
      return;
    }
    _retryTimer?.cancel();
    if (!automatic) _automaticRetries = 0;
    _foregroundRequestInProgress = true;
    final generation = ++_generation;
    setState(() {
      _loading = !more && !quiet;
      _more = more;
      if (!quiet) {
        _error = null;
        _failedMore = false;
      }
    });
    try {
      final requestedPage = more ? _page + 1 : 1;
      final result = !more && board.source == 'hongguo'
          ? await _loadHongguoTop100(board, force: force)
          : more && !force
          ? await _loadRankingPage(board, requestedPage, preferPrefetch: true)
          : await widget.repository.rankings(
              board.id,
              page: requestedPage,
              force: force,
            );
      if (!mounted || generation != _generation) return;
      final incomplete = result.stale || result.warning.isNotEmpty;
      final preserveCachedTop100 =
          !more &&
          (_isRedFruitHotBoard(board) ||
              (board.source == 'hongguo' && incomplete)) &&
          _items.length > result.items.length;
      final rows = <int, RankingItem>{
        if (more || preserveCachedTop100)
          for (final item in _items) item.rank: item,
        for (final item in result.items) item.rank: item,
      };
      final mergedItems = rows.values.toList()
        ..sort((a, b) => a.rank.compareTo(b.rank));
      final displayedPage = preserveCachedTop100 && _page > result.page
          ? _page
          : result.page;
      final displayedHasMore = preserveCachedTop100 ? _hasMore : result.hasMore;
      final displayedUpdated = result.displayUpdated.isEmpty && incomplete
          ? _updated
          : result.displayUpdated;
      setState(() {
        _items = mergedItems;
        _page = displayedPage;
        _hasMore = displayedHasMore;
        _updated = displayedUpdated;
        // A failed background refresh must not put an error banner over a
        // complete board that is already on screen; the bounded retry
        // below still runs quietly.
        _error = result.warning.isEmpty || mergedItems.length >= 100
            ? null
            : result.warning;
        _loading = false;
        _more = false;
      });
      if (mergedItems.isNotEmpty) {
        _memory.pages[board.id] = _RankingSnapshot(
          items: List<RankingItem>.unmodifiable(mergedItems),
          page: displayedPage,
          hasMore: displayedHasMore,
          updatedText: displayedUpdated,
          // Warnings must never make a failed/partial snapshot fresh.
          checkedAt: incomplete || preserveCachedTop100
              ? DateTime.now().subtract(const Duration(minutes: 5))
              : DateTime.now(),
        );
      } else {
        _memory.pages.remove(board.id);
      }
      if (result.warning.isEmpty &&
          !result.stale &&
          board.source == 'hongguo') {
        RankingSearchCache.remember(mergedItems.map((item) => item.drama));
      }
      if (result.warning.isEmpty &&
          !more &&
          !result.stale &&
          _isRedFruitHotBoard(board)) {
        // The visible board is already complete; background-fill the
        // other hot boards without refetching this one.
        unawaited(
          _scheduleTop100Refresh(
            force: force,
            activeBoard: board,
            activeFirstPage: result,
          ),
        );
      } else if (result.warning.isEmpty) {
        _prefetchNextPage(board, result);
      }
      if (incomplete && board.source == 'hongguo') {
        DiaryService.add(
          '[Ranking] incomplete board=${board.id} page=${result.page} rows=${result.items.length} stale=${result.stale}',
        );
        // A warning is a successful transport response, not an exception.
        // Force the next attempt so a cached failure cannot trap this screen.
        _scheduleRankingRetry(board, generation, more: more);
      } else {
        _retryTimer?.cancel();
        _automaticRetries = 0;
        if (result.stale && !more && !force) {
          _retryTimer = Timer(const Duration(milliseconds: 250), () {
            if (!mounted || generation != _generation || _board?.id != board.id) {
              return;
            }
            unawaited(_load(force: true, quiet: true));
          });
        }
      }
    } catch (error) {
      if (mounted && generation == _generation) {
        setState(() {
          _error = _userFacingError(error);
          _failedMore = more;
          _loading = false;
          _more = false;
        });
        _scheduleRankingRetry(board, generation, more: more);
      }
    } finally {
      if (generation == _generation) _foregroundRequestInProgress = false;
    }
  }

  void _select(RankingBoard board) {
    if (_board?.id == board.id) return;
    // Even switching to a fresh cached board invalidates an older foreground
    // request; its delayed result must not overwrite the newly selected board.
    _generation++;
    _foregroundRequestInProgress = false;
    final cached = _memory.pages[board.id];
    _retryTimer?.cancel();
    _automaticRetries = 0;
    setState(() {
      _board = board;
      _items = cached == null ? [] : List<RankingItem>.of(cached.items);
      _updated = cached?.updatedText ?? '';
      _page = cached?.page ?? 1;
      _hasMore = cached?.hasMore ?? false;
      _error = null;
      _failedMore = false;
      _more = false;
      _loading =
          cached == null ||
          !cached.isFresh ||
          (board.source == 'hongguo' &&
              cached.items.length < 100 &&
              cached.hasMore);
    });
    if (_scroll.hasClients) _scroll.jumpTo(0);
    if (cached == null ||
        !cached.isFresh ||
        (board.source == 'hongguo' &&
            cached.items.length < 100 &&
            cached.hasMore)) {
      // Keep old rows onscreen instead of clearing the grid while fetching.
      _load();
    }
  }

  String _boardTitle(RankingBoard? board) {
    if (board == null) return '榜單';
    const titles = {
      'hongguo-hot': '紅果熱播榜',
      'hongguo-real': '真人熱播榜',
      'hongguo-ai': 'AI熱播榜',
      'hongguo-comic': '漫劇熱播榜',
    };
    return titles[board.id] ?? uiTraditional(board.name);
  }

  bool _detailRouteActive = false;

  void _openDrama(RankingItem item) {
    if (_detailRouteActive || !mounted) return;
    _detailRouteActive = true;
    CoverRequestScheduler.pauseBackground();
    unawaited(
      Navigator.of(context)
          .push<void>(
            MaterialPageRoute<void>(
              builder: (_) => DetailScreen(
                drama: item.drama,
                repository: widget.repository,
                store: widget.store,
              ),
            ),
          )
          .whenComplete(() {
            _detailRouteActive = false;
            CoverRequestScheduler.resumeBackground();
          }),
    );
  }

  void _continueDrama(RankingItem item) {
    CoverRequestScheduler.pauseBackground();
    unawaited(
      openPlaybackDirectly(
        context,
        drama: item.drama,
        repository: widget.repository,
        store: widget.store,
      ).whenComplete(CoverRequestScheduler.resumeBackground),
    );
  }

  Widget _loadMoreFooter() => Center(
    child: _isHotBoardPreloading
        ? const Padding(padding: EdgeInsets.all(16), child: Text('正在準備完整榜單…'))
        : _more
        ? const Padding(
            padding: EdgeInsets.all(16),
            child: CircularProgressIndicator(),
          )
        : _hasMore
        ? OutlinedButton.icon(
            onPressed: () => _load(more: true),
            icon: const Icon(Icons.expand_more_rounded),
            label: const Text('載入更多'),
          )
        : const Padding(padding: EdgeInsets.all(16), child: Text('已顯示全部榜單')),
  );

  Future<void> _refreshRankingList() {
    // One pull-to-refresh reloads the full Hongguo top-100 in the
    // foreground; the indicator ends when the complete ranking is shown.
    return _load(force: true);
  }

  Widget _rankingList(List<RankingItem> items) => RefreshIndicator(
    onRefresh: _refreshRankingList,
    child: ListView.builder(
      key: ValueKey('ranking-${_board!.id}'),
      controller: _scroll,
      physics: const AlwaysScrollableScrollPhysics(),
      padding: const EdgeInsets.fromLTRB(12, 0, 12, 24),
      itemCount: items.length + 1,
      itemBuilder: (context, index) {
        if (index == items.length) return _loadMoreFooter();
        final item = items[index];
        return Card(
          child: InkWell(
            key: ValueKey('rank-${item.rank}-${item.drama.id}'),
            borderRadius: BorderRadius.circular(12),
            onTap: () => _openDrama(item),
            child: Padding(
              padding: const EdgeInsets.all(12),
              child: Row(
                children: [
                  SizedBox(
                    width: 36,
                    child: Text(
                      '${item.rank}',
                      style: TextStyle(
                        fontSize: 24,
                        fontWeight: FontWeight.w800,
                        color: item.rank <= 3
                            ? Theme.of(context).colorScheme.primary
                            : Theme.of(context).colorScheme.onSurfaceVariant,
                      ),
                    ),
                  ),
                  SizedBox(
                    width: 72,
                    height: 108,
                    child: DramaCover(
                      drama: item.drama,
                      repository: widget.repository,
                      radius: 8,
                    ),
                  ),
                  const SizedBox(width: 14),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          uiTraditional(item.drama.title),
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: Theme.of(context).textTheme.titleMedium,
                        ),
                        if (item.drama.category.isNotEmpty)
                          Text(
                            uiTraditional(item.drama.category),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                        if (item.metric.isNotEmpty)
                          Padding(
                            padding: const EdgeInsets.only(top: 8),
                            child: Text(
                              item.metric,
                              style: TextStyle(
                                color: Theme.of(context).colorScheme.primary,
                              ),
                            ),
                          ),
                      ],
                    ),
                  ),
                  const Icon(Icons.chevron_right_rounded),
                ],
              ),
            ),
          ),
        );
      },
    ),
  );

  Widget _rankingTile(
    RankingItem item, {
    required double posterWidth,
    required bool remote,
    FocusNode? focusNode,
    VoidCallback? onFocus,
  }) {
    final theme = Theme.of(context);
    final following = widget.store.following(item.drama.id);
    final badgeBackground = switch (item.rank) {
      1 => const Color(0xFFFFD166),
      2 => const Color(0xFFE0E5EB),
      3 => const Color(0xFFCD9365),
      _ => const Color(0xB8202328),
    };
    final badgeForeground = item.rank <= 2
        ? const Color(0xFF252328)
        : Colors.white;
    final card = Container(
      decoration: BoxDecoration(
        color: theme.colorScheme.surfaceContainer,
        borderRadius: BorderRadius.circular(14),
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SizedBox(
            height: posterWidth * 1.5,
            child: Stack(
              fit: StackFit.expand,
              children: [
                DramaCover(
                  drama: item.drama,
                  repository: widget.repository,
                  radius: 0,
                  showGradient: false,
                ),
                Positioned(
                  top: 8,
                  left: 8,
                  child: Container(
                    constraints: const BoxConstraints(
                      minWidth: 28,
                      minHeight: 28,
                    ),
                    alignment: Alignment.center,
                    padding: const EdgeInsets.symmetric(
                      horizontal: 7,
                      vertical: 3,
                    ),
                    decoration: BoxDecoration(
                      color: badgeBackground,
                      borderRadius: BorderRadius.circular(7),
                    ),
                    child: Text(
                      '${item.rank}',
                      style: TextStyle(
                        color: badgeForeground,
                        fontSize: 14,
                        fontWeight: FontWeight.w800,
                      ),
                    ),
                  ),
                ),
                if (following != null)
                  Positioned(
                    right: 8,
                    bottom: 8,
                    child: Align(
                      alignment: Alignment.bottomRight,
                      child: Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 9,
                          vertical: 6,
                        ),
                        decoration: BoxDecoration(
                          color: const Color(0xE61A1118),
                          borderRadius: BorderRadius.circular(8),
                          border: Border.all(color: const Color(0x66FFFFFF)),
                        ),
                        child: Text(
                          '${following.posterLabel}${following.hasUpdates ? ' · ${following.updateLabel}' : ''}',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(
                            color: Colors.white,
                            fontSize: 12,
                            fontWeight: FontWeight.w700,
                            shadows: [
                              Shadow(color: Colors.black54, blurRadius: 4),
                            ],
                          ),
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          ),
          Expanded(
            child: Padding(
              padding: const EdgeInsets.fromLTRB(9, 8, 9, 7),
              child: Text(
                uiTraditional(item.drama.title),
                key: ValueKey('rank-title-${item.rank}-${item.drama.id}'),
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(
                  fontSize: 14.5,
                  height: 1.25,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ),
          ),
        ],
      ),
    );
    if (remote) {
      return RemoteTarget(
        key: ValueKey('rank-${item.rank}-${item.drama.id}'),
        focusNode: focusNode,
        onFocus: onFocus,
        onPressed: () => _openDrama(item),
        onLongPress: () => showDramaActions(
          context,
          drama: item.drama,
          store: widget.store,
          onContinue: () => _continueDrama(item),
        ),
        label: '第 ${item.rank} 名，${uiTraditional(item.drama.title)}，長按開啟標記選單',
        padding: const EdgeInsets.all(2),
        radius: 15,
        borderWidth: 2,
        outlined: true,
        child: card,
      );
    }
    return Material(
      color: Colors.transparent,
      child: InkWell(
        key: ValueKey('rank-${item.rank}-${item.drama.id}'),
        onTap: () => _openDrama(item),
        onLongPress: () => showDramaActions(
          context,
          drama: item.drama,
          store: widget.store,
          onContinue: () => _continueDrama(item),
        ),
        borderRadius: BorderRadius.circular(14),
        child: card,
      ),
    );
  }

  /// Keep ranking poster density in sync with the wide category grid.
  int _posterColumns(double width) {
    switch (AppLayout.formFactorOf(context)) {
      case FormFactor.phone:
        return 3;
      case FormFactor.pad:
        return (width / 180).floor().clamp(4, 9).toInt();
      case FormFactor.window:
        final columns = ((width + 18) / 178).floor();
        return columns < 2 ? 2 : columns;
      case FormFactor.television:
        return width >= 620
            ? 5
            : width >= 420
            ? 3
            : 2;
    }
  }

  Widget _rankingGrid(List<RankingItem> items, double width) {
    final television = AppLayout.isTelevision(context);
    final columns = _posterColumns(width);
    const spacing = 14.0;
    const horizontalPadding = 18.0;
    final posterWidth =
        (width - horizontalPadding * 2 - spacing * (columns - 1)) / columns;
    final itemExtent = posterWidth * 1.5 + 66;
    final footer = Padding(
      padding: const EdgeInsets.only(top: 10, bottom: 18),
      child: _loadMoreFooter(),
    );
    if (television) {
      return RemoteGrid(
        key: ValueKey('ranking-grid-${_board!.id}'),
        // Rank is part of the key because upstream pagination may repeat a
        // drama ID; each rank slot must still have independent focus state.
        itemKeys: items.map((item) => '${item.rank}:${item.drama.id}').toList(),
        columns: columns,
        itemExtent: itemExtent,
        spacing: spacing,
        padding: const EdgeInsets.fromLTRB(
          horizontalPadding,
          0,
          horizontalPadding,
          12,
        ),
        controller: _scroll,
        // Return left-edge focus to the active ranking in the side navigation.
        autofocus: false,
        onExitLeft: widget.onExitLeft,
        itemBuilder: (context, index, focusNode, onFocus) => _rankingTile(
          items[index],
          posterWidth: posterWidth - 4,
          remote: true,
          focusNode: focusNode,
          onFocus: onFocus,
        ),
        footer: footer,
      );
    }
    return RefreshIndicator(
      onRefresh: _refreshRankingList,
      child: CustomScrollView(
        key: ValueKey('ranking-grid-${_board!.id}'),
        controller: _scroll,
        physics: const AlwaysScrollableScrollPhysics(),
        slivers: [
          SliverPadding(
            padding: const EdgeInsets.fromLTRB(
              horizontalPadding,
              0,
              horizontalPadding,
              8,
            ),
            sliver: SliverGrid(
              gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
                crossAxisCount: columns,
                mainAxisExtent: itemExtent,
                crossAxisSpacing: spacing,
                mainAxisSpacing: spacing,
              ),
              delegate: SliverChildBuilderDelegate(
                (context, index) => _rankingTile(
                  items[index],
                  posterWidth: posterWidth,
                  remote: false,
                ),
                childCount: items.length,
              ),
            ),
          ),
          SliverToBoxAdapter(child: footer),
        ],
      ),
    );
  }

  Widget _wideFooter(int count) {
    final theme = Theme.of(context);
    final status = _isHotBoardPreloading
        ? '正在準備完整榜單…'
        : _more
        ? '正在載入更多…'
        : _hasMore
        ? '上滑載入更多'
        : '已顯示全部短劇';
    return SafeArea(
      top: false,
      child: Container(
        height: 64,
        padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 6),
        decoration: BoxDecoration(
          color: theme.colorScheme.surface,
          border: Border(
            top: BorderSide(color: theme.colorScheme.outlineVariant),
          ),
        ),
        child: Center(
          child: Text(
            '已載入 $count 部短劇 · $status',
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            textAlign: TextAlign.center,
            style: theme.textTheme.bodyMedium?.copyWith(
              color: theme.colorScheme.onSurfaceVariant,
            ),
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final wide = AppLayout.formFactorOf(context) != FormFactor.phone;
    final groups = SourceGroup.fromSources(
      _boards.map((board) => SourceSite.byId(board.source)).toSet(),
    );
    final boards = _boards
        .where((board) => board.groupId == _board?.groupId)
        .toList();
    final items = _items
        .map(
          (item) => RankingItem(
            item.rank,
            widget.repository.catalogUpdates.current(item.drama),
            metric: uiTraditional(item.metric),
          ),
        )
        .where(
          (item) =>
              widget.store.allowsSource(item.drama.source) &&
              !(item.drama.source == 'huangdou' &&
                  widget.store.hideVip &&
                  item.drama.vip),
        )
        .toList();
    return Scaffold(
      appBar: widget.embedded
          ? null
          : AppBar(
              title: PopupMenuButton<SourceGroup>(
                tooltip: '切換榜單片源',
                enabled: groups.length > 1,
                onSelected: (group) => _select(
                  _boards.firstWhere((board) => board.groupId == group.id),
                ),
                itemBuilder: (_) => [
                  for (final group in groups)
                    PopupMenuItem(
                      value: group,
                      child: Text(uiTraditional(group.name)),
                    ),
                ],
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(
                      _board == null
                          ? '榜單'
                          : '${uiTraditional(SourceSite.byId(_board!.source).groupName)}榜單',
                    ),
                    if (groups.length > 1)
                      const Icon(Icons.expand_more_rounded),
                  ],
                ),
              ),
              actions: [
                RefreshAction(
                  loading: _loading || _more,
                  tooltip: '更新榜單',
                  onPressed: _board == null
                      ? () => _initialize(force: true)
                      : () => _load(force: true),
                ),
              ],
            ),
      bottomNavigationBar: wide ? _wideFooter(items.length) : null,
      body: SafeArea(
        top: false,
        child: Column(
          children: [
            if (widget.embedded)
              Padding(
                padding: EdgeInsets.fromLTRB(18, wide ? 14 : 8, 18, 8),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.center,
                  children: [
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            _boardTitle(_board),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: Theme.of(context).textTheme.headlineSmall
                                ?.copyWith(fontWeight: FontWeight.w700),
                          ),
                          const SizedBox(height: 4),
                          Text(
                            '已載入 ${items.length} 部短劇',
                            style: Theme.of(context).textTheme.bodyMedium
                                ?.copyWith(
                                  color: Theme.of(
                                    context,
                                  ).colorScheme.onSurfaceVariant,
                                ),
                          ),
                        ],
                      ),
                    ),
                    if (!wide)
                      RefreshAction(
                        loading: _loading || _more,
                        tooltip: '更新榜單',
                        onPressed: _board == null
                            ? () => _initialize(force: true)
                            : () => _load(force: true),
                      ),
                  ],
                ),
              ),
            if (!widget.embedded && boards.isNotEmpty)
              CatalogFilters(
                key: ValueKey('ranking-boards-${_board!.groupId}'),
                categories: [
                  for (final board in boards)
                    CatalogCategory(board.id, uiTraditional(board.name)),
                ],
                category: _board!.id,
                onCategory: (id) =>
                    _select(boards.firstWhere((board) => board.id == id)),
                onRetry: () => _load(force: true),
              ),
            if (_board != null && !widget.embedded)
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 0, 16, 8),
                child: Align(
                  alignment: Alignment.centerLeft,
                  child: Text(
                    [
                      uiTraditional(_board!.description),
                      if (_updated.isNotEmpty) uiTraditional(_updated),
                    ].join(' '),
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                ),
              ),
            if (_loading && items.isNotEmpty)
              const LinearProgressIndicator(minHeight: 2),
            if (_error != null && items.isNotEmpty)
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 16),
                child: Row(
                  children: [
                    Expanded(
                      child: Text(
                        uiTraditional(_error!),
                        style: TextStyle(
                          color: Theme.of(context).colorScheme.error,
                        ),
                      ),
                    ),
                    TextButton(
                      onPressed: _loading || _more
                          ? null
                          : () => _load(more: _failedMore, force: true),
                      child: const Text('重試'),
                    ),
                  ],
                ),
              ),
            Expanded(
              child: _loading && items.isEmpty
                  ? Center(
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          const CircularProgressIndicator(),
                          if (_board?.source == 'hongguo') ...[
                            const SizedBox(height: 16),
                            const Text('正在取得榜單，資料未完整返回時會自動重試'),
                          ],
                        ],
                      ),
                    )
                  : items.isEmpty
                  ? StatusPanel(
                      // A board-load failure is a formal error state with
                      // retry; "no independent board" is only for sources
                      // that genuinely have none.
                      title: _error != null
                          ? '榜單暫時無法載入'
                          : _board == null
                          ? '此片源沒有獨立榜單'
                          : '暫無榜單內容',
                      message: uiTraditional(
                        _error ??
                            (_board == null
                                ? '目前片源沒有獨立熱門榜單，請切換至有提供榜單的片源。'
                                : '目前片源沒有可顯示的排行榜。'),
                      ),
                      onRetry: _board == null
                          ? (_error == null
                                ? null
                                : () => _initialize(force: true))
                          : () => _load(force: true),
                    )
                  : LayoutBuilder(
                      builder: (context, constraints) {
                        if (wide) {
                          return _rankingGrid(items, constraints.maxWidth);
                        }
                        return _rankingList(items);
                      },
                    ),
            ),
          ],
        ),
      ),
    );
  }
}
