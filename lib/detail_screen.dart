import 'dart:async';
import 'dart:io';
import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';

import 'app_layout.dart';
import 'core_bridge.dart';
import 'local_store.dart';
import 'models.dart';
import 'follow_state.dart';
import 'player_screen.dart';
import 'remote_widgets.dart';
import 'widgets.dart';
import 'ui_localization.dart';
import 'pure_core_adapter.dart';
import 'episode_browser.dart';
import 'playback_preloader.dart';
import 'tmdb_cast.dart';
import 'cast_cache.dart';
import 'human_verification_browse.dart';
import 'human_verification.dart';

/// Backoff before each automatic season-lookup retry. The native
/// core caps concurrent reads (16) and answers 「正在处理的请求较多，
/// 请稍后重试」 when the background season lookup loses that race
/// against detail/cast/catalog requests (Chen 2026-12-24: 系列季別
/// 暫時無法載入）. That is transient congestion, not a failure to
/// show the user: retry within bounds and only surface the error
/// (with its manual 重試） after the last attempt.
const seasonLookupRetryDelays = <Duration>[
  Duration(seconds: 2),
  Duration(seconds: 5),
  Duration(seconds: 10),
  Duration(seconds: 20),
];

/// True when a season-lookup error is rate limiting / concurrency
/// congestion worth an automatic backoff retry: the native core's
/// request-cap message, an HTTP 429, or a site's too-frequent reply.
/// Other failures (verification walls, invalid data, timeouts after
/// their long budget) keep failing formally at once.
bool isSeasonLookupRateLimited(Object error) {
  final message = error.toString();
  const phrases = [
    '请求较多',
    '請求較多',
    '请求过多',
    '請求過多',
    '请求频繁',
    '請求頻繁',
    '操作频繁',
    '操作頻繁',
    '访问频繁',
    '訪問頻繁',
    '过于频繁',
    '過於頻繁',
  ];
  if (phrases.any(message.contains)) return true;
  return RegExp(
    r'\b429\b|too many requests|rate[\s_-]?limit',
    caseSensitive: false,
  ).hasMatch(message);
}

class DetailScreen extends StatefulWidget {
  const DetailScreen({
    super.key,
    required this.drama,
    required this.repository,
    required this.store,
    this.resumeOnOpen = false,
    this.onSearchActor,
  });
  final Drama drama;
  final AppRepository repository;
  final LocalStore store;
  final bool resumeOnOpen;

  /// Item 2: tapping a cast member leaves detail and searches
  /// the actor name across all sources on the home catalog.
  final ValueChanged<String>? onSearchActor;
  @override
  State<DetailScreen> createState() => _DetailScreenState();
}

class _DetailScreenState extends State<DetailScreen> {
  void _searchActor(String name) {
    final callback = widget.onSearchActor;
    if (callback == null) return;
    Navigator.of(context).pop();
    callback(name);
  }

  DramaDetail? _detail;
  late Drama _activeDrama;
  late final PlaybackPreloader _detailPreloader;
  List<DramaSeason> _seriesSeasons = const [];
  // Season candidates harvested from the WebView detail page
  // when the native detail was verification-walled (gimyai
  // #2986); used only if the native season lookup is also
  // walled/empty, so 系列季 chips survive the 403.
  List<Drama> _webSeasonCandidates = const [];
  String? _seriesSeasonsError;
  bool _seriesSeasonsLoading = false;
  // In-flight season lookup identity (generation + drama), so the
  // several _load paths cannot stack duplicate lookups — and their
  // retries — for the same work on top of each other.
  String? _seriesSeasonsLoadKey;
  String? _error;
  bool _loading = true;
  List<TmdbCastMember> _cast = const [];
  String _castSource = '';
  bool _castLoading = false;
  int _generation = 0;
  int _episodePage = 0;
  String _selectedPlayLine = '';
  final _episodeAnchor = GlobalKey();
  final _detailScroll = ScrollController();
  final _overviewScroll = ScrollController();
  final _overviewFocus = FocusNode(debugLabel: 'tv-detail-synopsis');
  final _startPlayFocus = FocusNode(debugLabel: 'detail-start-play');
  final _favoriteFocus = FocusNode(debugLabel: 'detail-favorite-toggle');
  final Map<String, FocusNode> _seasonFocusNodes = {};
  bool _initialActionHandled = false;
  bool _checkingHongguoModule = false;
  bool _openingPlayer = false;
  late final int _profileEpoch;
  bool _supportsSeriesSeasons(String source) =>
      supportsNativeSeriesSeasons(source);

  /// Search-based season lookup (2026-12-20 general batch) walks
  /// the source's catalog fallback matrix; starting it concurrently
  /// with the detail request makes the two compete. Those sources
  /// load seasons in the background after the detail is shown;
  /// official season relations （紅果 etc.) stay concurrent.
  bool _seasonsAfterDetail(String source) =>
      source == 'ppnix' ||
      source == 'gimyai' ||
      source == 'maple' ||
      // 劇兔： seasons classify from the WebView detail's own
      // rail candidates; a parallel native season search only
      // competes with the detail load (Chen 2026-12-30).
      source == 'xykk';

  /// Whether a season-lookup failure is worth showing. A movie or
  /// single-episode work without a season marker has no seasons to
  /// load, so its lookup failing (or finding nothing) must stay
  /// silent. Multi-episode works and explicit 第N季/部 titles
  /// still surface the error with its retry.
  bool _seasonErrorWorthShowing(Drama drama) {
    if (drama.seriesSeasonNumber > 0) return true;
    if (RegExp(r'第\s*[0-9一二三四五六七八九十]+\s*[季部]').hasMatch(drama.title)) {
      return true;
    }
    final episodeCount = _detail?.drama.id == drama.id
        ? _detail!.episodes.length
        : drama.episodes;
    return episodeCount > 1;
  }

  bool _isIkanbotMovie(Drama drama) {
    if (drama.source != SourceSite.ikanbot.id) return false;
    final category = drama.category.trim().toLowerCase();
    return category.contains('電影') ||
        category.contains('电影') ||
        category.contains('movie') ||
        category.contains('film');
  }

  /// 正序／倒序 for the detail episode list, remembered in playback
  /// preferences across works and restarts. Movie 片源 options are
  /// not episodes and always keep their source order.
  bool get _episodeReversed =>
      widget.store.playbackPreferences.episodeReverseOrder;

  bool _reversedFor({required bool movieOptions}) =>
      _episodeReversed && !movieOptions;

  List<Episode> _displayEpisodes(
    List<Episode> episodes, {
    required bool movieOptions,
  }) => orderedEpisodes(
    episodes,
    reversed: _reversedFor(movieOptions: movieOptions),
  );

  /// Segment page (phone layout) containing the resume episode in
  /// display order, so toggling or reopening never loses it.
  int _displayEpisodePage(
    List<Episode> episodes,
    int resumeIndex, {
    required bool movieOptions,
  }) {
    if (episodes.isEmpty || resumeIndex < 0) return 0;
    return episodeDisplayIndex(
          resumeIndex.clamp(0, episodes.length - 1),
          length: episodes.length,
          reversed: _reversedFor(movieOptions: movieOptions),
        ) ~/
        episodePageSize;
  }

  Future<void> _toggleEpisodeOrder() async {
    final current = widget.store.playbackPreferences;
    final reversed = !current.episodeReverseOrder;
    await saveUserChange(
      context,
      () => widget.store.setPlaybackPreferences(
        current.copyWith(episodeReverseOrder: reversed),
      ),
    );
    if (!mounted) return;
    // Follow the stored value in case saving failed.
    final storedReversed = widget.store.playbackPreferences.episodeReverseOrder;
    final detail = _detail;
    if (detail == null) return;
    final episodes = _episodesForLine(
      detail.episodes,
      source: detail.drama.source,
    );
    final movieOptions =
        _isIkanbotMovie(detail.drama) || episodesAreVersionOptions(episodes);
    final resumeIndex = resumeEpisodeIndex(
      episodes,
      widget.store.watched(detail.drama.id),
    );
    setState(() {
      _episodePage = episodes.isEmpty
          ? 0
          : episodeDisplayIndex(
                  resumeIndex.clamp(0, episodes.length - 1),
                  length: episodes.length,
                  reversed: storedReversed && !movieOptions,
                ) ~/
                episodePageSize;
    });
  }

  void _syncSeasonFocusNodes(Iterable<DramaSeason> seasons) {
    final ids = seasons.map((season) => season.drama.id).toSet();
    for (final id in _seasonFocusNodes.keys.toList()) {
      if (!ids.contains(id)) {
        _seasonFocusNodes.remove(id)?.dispose();
      }
    }
    for (final season in seasons) {
      _seasonFocusNodes.putIfAbsent(
        season.drama.id,
        () => FocusNode(debugLabel: 'detail-season-${season.drama.id}'),
      );
    }
  }

  @override
  void initState() {
    super.initState();
    _profileEpoch = widget.store.profileEpoch;
    _activeDrama = widget.drama;
    // Phase 12: start detail warming sooner (was the 600ms default) so a
    // typical read-then-play dwell covers more of the 1.5-4.3s resolve;
    // leaving the page still clears it before any plan is handed out.
    _detailPreloader = PlaybackPreloader(
      widget.repository,
      prepareDelay: const Duration(milliseconds: 200),
    );
    widget.store.addListener(_onStoreChanged);
    _load();
  }

  @override
  void didUpdateWidget(covariant DetailScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.store != widget.store) {
      oldWidget.store.removeListener(_onStoreChanged);
      widget.store.addListener(_onStoreChanged);
    }
    if (oldWidget.drama.id != widget.drama.id) {
      _activeDrama = widget.drama;
      unawaited(_load());
    }
  }

  @override
  void dispose() {
    _detailScroll.dispose();
    _overviewScroll.dispose();
    _overviewFocus.dispose();
    _startPlayFocus.dispose();
    _favoriteFocus.dispose();
    for (final node in _seasonFocusNodes.values) {
      node.dispose();
    }
    _seasonFocusNodes.clear();
    _detailPreloader.dispose();
    widget.store.removeListener(_onStoreChanged);
    _generation++;
    super.dispose();
  }

  void _onStoreChanged() {
    if (mounted) {
      setState(() {});
    }
  }

  Future<void> _load() async {
    final generation = ++_generation;
    final requestedDrama = _activeDrama;
    _detailPreloader.clear();
    final keepSeasons =
        _profileEpoch == widget.store.profileEpoch &&
        _seriesSeasons.any((season) => season.drama.id == requestedDrama.id);
    if (!keepSeasons) _syncSeasonFocusNodes(const []);
    setState(() {
      _loading = true;
      _error = null;
      _cast = const [];
      _castSource = '';
      _castSource = '';
      if (!keepSeasons) _seriesSeasons = const [];
      _seriesSeasonsError = null;
      _seriesSeasonsLoading = false;
    });
    if (!_seasonsAfterDetail(requestedDrama.source)) {
      unawaited(_loadSeriesSeasons(requestedDrama, generation));
    }
    _webSeasonCandidates = const [];
    try {
      DramaDetail detail;
      try {
        if (verificationDetailSkipsNative(requestedDrama.source)) {
          // 劇兔： native detail speaks the old /album/ shape
          // gitube.tv does not serve; trying it first burned
          // the multi-domain budget before the WebView parse
          // started (Chen 2026-12-30: detail slow, sometimes
          // enters). Go straight to the verified session.
          throw StateError('劇兔詳情改走瀏覽器驗證載入');
        }
        detail = await widget.repository.detail(requestedDrama);
      } catch (error) {
        // gimyai #2986: the native detail
        // request itself can answer HTTP 403 demanding browser
        // verification. That must not end at the retry-seconds
        // message: load the detail inside the in-app WebView
        // session (user verifies personally, detail auto-loads,
        // playback resolves in the same session). Backing out
        // of the WebView keeps the original formal error.
        if (!verificationDetailNeedsWebView(requestedDrama.source, error) ||
            !mounted ||
            generation != _generation) {
          rethrow;
        }
        final web = await Navigator.of(context).push<VerificationWebDetail>(
          MaterialPageRoute(
            builder: (_) => HumanVerificationBrowseScreen(
              repository: widget.repository,
              store: widget.store,
              sourceId: requestedDrama.source,
              initialDetailDrama: requestedDrama,
            ),
          ),
        );
        if (web == null) rethrow;
        _webSeasonCandidates = web.seasonCandidates;
        detail = web.detail;
      }
      if (!mounted ||
          generation != _generation ||
          _profileEpoch != widget.store.profileEpoch) {
        return;
      }
      // gimyai identity: a spliced card (one work's title/poster
      // under another work's id) must fail formally for a
      // catalog refresh, never display/persist the wrong work
      // (Chen 《快樂老家第二季》 -> 《東張西望》粵語). The native
      // core checks too; this guards cached/older answers.
      if (requestedDrama.source == 'gimyai' &&
          !verificationGimyaiTitleMatches(
            requestedDrama.title,
            detail.drama.title,
          ) &&
          (requestedDrama.originalTitle.isEmpty ||
              !verificationGimyaiTitleMatches(
                requestedDrama.originalTitle,
                detail.drama.title,
              ))) {
        throw StateError('作品身分不一致，請重新整理目錄後重試');
      }
      final currentDrama = widget.repository.catalogUpdates.current(
        requestedDrama,
      );
      var merged = currentDrama.merge(
        // A detail answer without a poster is missing
        // metadata, not a binding drop: keep the catalog
        // card's bound poster.
        detail.drama.cover.isEmpty && currentDrama.cover.isNotEmpty
            ? detail.drama.withCover(currentDrama.cover)
            : detail.drama,
      );
      if (detail.episodes.isEmpty) {
        // The detail answered with no playable episode (e.g. a
        // netdisk-only work): the catalog count is stale and must
        // not render as 共1集 beside the no-source notice.
        merged = merged.withEpisodes(0);
      } else if (requestedDrama.source == 'maple' ||
          requestedDrama.source == 'gimyai' ||
          requestedDrama.source == 'huangguo-video') {
        // 楓林網/gimyai劇迷/黃果影片： 共N集 must equal the visible episode
        // list, never the catalog remark or a per-line subset
        // (Chen 2026-12-22: 左欄共14集 vs 分組12集； #2993 gimyai
        // 詳情顯示選播放線路）.
        merged = merged.withEpisodes(detail.episodes.length);
      }
      final availableLines = _playLineNames(detail.episodes);
      final selectedLine = availableLines.contains(_selectedPlayLine)
          ? _selectedPlayLine
          : availableLines.isEmpty
          ? ''
          : availableLines.first;
      final visibleEpisodes = _episodesForLine(
        detail.episodes,
        source: requestedDrama.source,
        requestedLine: selectedLine,
      );
      final resumeIndex = resumeEpisodeIndex(
        visibleEpisodes,
        widget.store.watched(merged.id),
      );
      setState(() {
        _selectedPlayLine = selectedLine;
        _detail = DramaDetail(merged, detail.episodes, warning: detail.warning);
        _loading = false;
        _episodePage = _displayEpisodePage(
          visibleEpisodes,
          resumeIndex,
          movieOptions:
              _isIkanbotMovie(merged) ||
              episodesAreVersionOptions(visibleEpisodes),
        );
      });
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted ||
            generation != _generation ||
            widget.resumeOnOpen ||
            _loading ||
            _error != null ||
            (_detail?.episodes.isEmpty ?? true)) {
          return;
        }
        if (_shouldAutofocusPlay(context)) {
          _startPlayFocus.requestFocus();
        }
      });
      widget.repository.catalogUpdates.publish(merged, retryCover: true);
      if (_seasonsAfterDetail(requestedDrama.source)) {
        // Seasons classify from the verified detail title, not
        // the catalog card's (a stale/spliced card title made
        // 系列季 chips vanish or classify the wrong series).
        unawaited(_loadSeriesSeasons(merged, generation));
      }
      _prepareDetailPlayback(merged, visibleEpisodes, resumeIndex);
      unawaited(_supplement(merged, generation));
      unawaited(_loadCast(merged, generation));
      await saveUserChange(context, () => widget.store.refreshDrama(merged));
      if (mounted &&
          generation == _generation &&
          _profileEpoch == widget.store.profileEpoch &&
          !_initialActionHandled &&
          detail.episodes.isNotEmpty) {
        _initialActionHandled = true;
        if (widget.resumeOnOpen) {
          unawaited(
            _play(
              resumeEpisodeIndex(
                visibleEpisodes,
                widget.store.watched(merged.id),
              ),
              resume: true,
            ),
          );
        }
      }
    } catch (error) {
      if (!mounted || generation != _generation) {
        return;
      }
      setState(() {
        _error = error.toString();
        _loading = false;
      });
      widget.repository.catalogUpdates.publish(
        widget.repository.catalogUpdates.current(requestedDrama),
        retryCover: true,
      );
      // Cast is independent metadata: it may still resolve from the
      // catalog title/year even when episode detail failed.
      unawaited(_loadCast(requestedDrama, generation));
      if (_seasonsAfterDetail(requestedDrama.source)) {
        unawaited(_loadSeriesSeasons(requestedDrama, generation));
      }
    }
  }

  /// TMDB main cast for general sources. Decorative only: an
  /// unconfigured credential, no match, or any failure leaves the row
  /// hidden and never affects detail or playback. Hongguo and
  /// restricted sources are not queried at all.
  Future<void> _loadCast(Drama drama, int generation) async {
    if (!tmdbCastEligibleSource(drama.source) ||
        !widget.store.allowsSource(drama.source)) {
      return;
    }
    // Persistent device-local cache (title + year): a hit paints the
    // row instantly with no lookup. Miss/expiry/corruption all fall
    // through to the normal query below.
    final cache = CastPersistentCache(widget.store.preferences);
    final cached = await cache.read(drama);
    if (cached != null) {
      if (mounted &&
          generation == _generation &&
          _profileEpoch == widget.store.profileEpoch &&
          _activeDrama.id == drama.id) {
        setState(() {
          _castLoading = false;
          _cast = cached.items;
          _castSource = cached.source;
        });
      }
      return;
    }
    if (!mounted || generation != _generation) return;
    // Show site-supplied actors immediately; TMDB/Douban replaces
    // them with avatars when it returns.
    final immediate = siteActorsFromTags(drama.tags);
    if (mounted && generation == _generation) {
      setState(() {
        _castLoading = true;
        if (immediate.isNotEmpty) {
          _cast = immediate;
          _castSource = 'site';
        }
      });
    }
    final result = await widget.repository.tmdbCast(drama);
    if (mounted && generation == _generation) {
      setState(() => _castLoading = false);
    }
    final cast = result.items;
    if (!mounted ||
        generation != _generation ||
        _profileEpoch != widget.store.profileEpoch ||
        _activeDrama.id != drama.id ||
        cast.isEmpty) {
      return;
    }
    setState(() {
      _cast = cast;
      _castSource = result.source;
    });
    unawaited(cache.write(drama, result));
  }

  void _prepareDetailPlayback(Drama drama, List<Episode> episodes, int index) {
    _detailPreloader.clear();
    if (widget.resumeOnOpen ||
        episodes.isEmpty ||
        index < 0 ||
        index >= episodes.length ||
        episodes[index].vip ||
        // Verification-walled playback resolves in the WebView
        // and never consumes a native preload; warming one only
        // re-earns the native HTTP 403 / host cooldown (gimyai
        // #2986) for nothing.
        sourceNeedsHumanVerification(drama.source) ||
        !widget.store.allowsSource(drama.source)) {
      return;
    }
    final television = AppLayout.isTelevision(context);
    if (!widget.store.playbackPreferences.preloads(television: television)) {
      return;
    }
    // Prepare only the episode the user is expected to resume. The native
    // resolver may warm a bounded stream cache, but no player or decoder starts.
    _detailPreloader.prepare(
      drama,
      episodes[index],
      quality: widget.store.playbackPreferences.quality,
    );
  }

  bool _seasonLoadCurrent(Drama drama, int generation) =>
      mounted &&
      generation == _generation &&
      _profileEpoch == widget.store.profileEpoch &&
      _activeDrama.id == drama.id;

  Future<void> _loadSeriesSeasons(Drama drama, int generation) async {
    final loadKey = '$generation\u0000${drama.id}';
    if (_seriesSeasonsLoadKey == loadKey) return;
    _seriesSeasonsLoadKey = loadKey;
    try {
      if (mounted && generation == _generation) {
        setState(() => _seriesSeasonsLoading = true);
      }
      if (!_supportsSeriesSeasons(drama.source)) {
        if (mounted && generation == _generation) {
          setState(() {
            _seriesSeasons = const [];
            _seriesSeasonsLoading = false;
            _seriesSeasonsError = null;
          });
        }
        return;
      }
      // Rate-limit/concurrency congestion （正在处理的请求较多） retries
      // with backoff instead of failing to the user at once; the
      // already-loaded seasons stay on screen and no error flashes
      // while a retry is still pending. Bounded by
      // [seasonLookupRetryDelays]; the manual 重試 remains after that.
      for (var attempt = 0; ; attempt++) {
        try {
          // Bounded background lookup: a slow season search must not
          // leave the detail page in a loading state indefinitely.
          // Search-based sources walk a catalog matrix; 25s can cut
          // their season lookup off before it answers and the chips
          // never appear. They get a longer background budget; the
          // detail page itself is already shown.
          // 劇兔： the WebView detail already harvested season
          // candidates from its own rail; the native season
          // search hits the same Cloudflare wall and only
          // delays the chips (Chen 2026-12-30).
          final webFirst = drama.source == 'xykk'
              ? verificationGimyaiWebSeasons(drama, _webSeasonCandidates)
              : const <DramaSeason>[];
          final seasons = webFirst.isNotEmpty
              ? webFirst
              : await widget.repository
                    .seasons(drama)
                    .timeout(
                      Duration(
                        seconds: _seasonsAfterDetail(drama.source) ? 60 : 25,
                      ),
                    );
          if (!_seasonLoadCurrent(drama, generation)) return;
          final webSeasons = verificationGimyaiWebSeasons(
            drama,
            _webSeasonCandidates,
          );
          // A degraded empty answer never erases seasons already on
          // screen for this work; keep the last complete list.
          final effectiveSeasons = seasons.isNotEmpty
              ? seasons
              : webSeasons.isNotEmpty
              ? webSeasons
              : _seriesSeasons.any((season) => season.drama.id == drama.id)
              ? _seriesSeasons
              : const <DramaSeason>[];
          _syncSeasonFocusNodes(effectiveSeasons);
          setState(() {
            _seriesSeasons = effectiveSeasons;
            _seriesSeasonsLoading = false;
            _seriesSeasonsError = null;
          });
          // Render official seasons immediately; local metadata
          // persistence must not delay the season chips or erase a
          // successful network response.
          if (seasons.isNotEmpty) {
            try {
              if (drama.source == SourceSite.hongguo.id) {
                await widget.store.registerHongguoSeriesSeasons(
                  drama,
                  seasons.map((season) => season.drama),
                );
              }
              if (_seasonLoadCurrent(drama, generation)) {
                await widget.store.refreshDramas(
                  seasons.map((season) => season.drama),
                );
              }
            } catch (error) {
              debugPrint('Series metadata persistence failed: $error');
            }
          }
          return;
        } catch (error) {
          if (!_seasonLoadCurrent(drama, generation)) return;
          // Native season lookup walled by the same verification
          // 403: fall back to the WebView detail page's own cards
          // instead of showing a season error with no chips.
          final webSeasons = verificationGimyaiWebSeasons(
            drama,
            _webSeasonCandidates,
          );
          if (webSeasons.isNotEmpty) {
            _syncSeasonFocusNodes(webSeasons);
            setState(() {
              _seriesSeasons = webSeasons;
              _seriesSeasonsLoading = false;
              _seriesSeasonsError = null;
            });
            return;
          }
          if (attempt < seasonLookupRetryDelays.length &&
              isSeasonLookupRateLimited(error)) {
            await Future<void>.delayed(seasonLookupRetryDelays[attempt]);
            if (!_seasonLoadCurrent(drama, generation)) return;
            continue;
          }
          setState(() {
            _seriesSeasonsLoading = false;
            _seriesSeasonsError = error is TimeoutException
                ? '季別載入逾時'
                : uiTraditional(error.toString());
          });
          return;
        }
      }
    } finally {
      if (_seriesSeasonsLoadKey == loadKey) _seriesSeasonsLoadKey = null;
    }
  }

  Future<void> _supplement(Drama drama, int generation) async {
    try {
      final fresh = await widget.repository.supplementMetadata(drama);
      if (!mounted ||
          generation != _generation ||
          fresh == null ||
          _detail == null) {
        return;
      }
      final updated = _detail!.drama.merge(fresh);
      setState(() {
        _detail = DramaDetail(
          updated,
          _detail!.episodes,
          warning: _detail!.warning,
        );
      });
      widget.repository.catalogUpdates.publish(updated);
      // Supplemented title/year metadata can turn a cast miss into a
      // match; retry once while the row is still empty.
      if (_cast.isEmpty &&
          (updated.title != drama.title ||
              updated.onlineDate != drama.onlineDate ||
              updated.tags.join() != drama.tags.join())) {
        unawaited(_loadCast(updated, generation));
      }
      await saveUserChange(context, () => widget.store.refreshDrama(updated));
    } catch (_) {}
  }

  Future<void> _play(int index, {bool resume = false}) async {
    // A second tap while the first is joining a preload / opening the
    // player must not open a second player screen: the two resolves
    // compete, one reports flow_error and the other then plays
    // (Chen, 2026-12-20).
    if (_openingPlayer) return;
    _openingPlayer = true;
    try {
      await _playGuarded(index, resume: resume);
    } finally {
      _openingPlayer = false;
    }
  }

  Future<void> _playGuarded(int index, {bool resume = false}) async {
    final detail = _detail;
    if (detail == null ||
        _profileEpoch != widget.store.profileEpoch ||
        !widget.store.allowsSource(detail.drama.source)) {
      return;
    }
    final episodes = _episodesForLine(
      detail.episodes,
      source: detail.drama.source,
    );
    if (index < 0 || index >= episodes.length) {
      return;
    }
    final playDetail = DramaDetail(
      detail.drama,
      episodes,
      warning: detail.warning,
    );
    // Verification-walled source: the embed zone demands browser
    // verification the native client cannot pass (Chen 2026-12-20
    // HTTP 403). Resolve playback inside the in-app WebView instead,
    // where the user passes that verification personally. One
    // exception: a ppnix core episode whose stream is bound to
    // this work (/info/m3u8/{infoid}/{param}.m3u8) resolves
    // natively, addressing the selected episode directly — the
    // WebView detail page only ever autoplays episode 1 (Chen
    // 2026-12-23 電視劇還是只有一集）.
    if (sourceNeedsHumanVerification(detail.drama.source) &&
        !verificationPpnixBoundStream(detail.drama, episodes[index])) {
      var detailUrl = humanVerificationConfigs[detail.drama.source]!.detailUrl(
        detail.drama.sourceId,
      );
      // gimyai episodes carry their own play-page address: play
      // the selected episode, not always episode 1. Only the
      // source host's play shape counts. The same episode's other
      // lines ride as automatic fallbacks (Chen #2993: 詳情不顯示
      // 選播放線路，失敗自動切下一線，全部失敗才正式錯誤） — the
      // WebView resolve tries them in order, never a picker.
      var playFallbackUrls = const <String>[];
      if (detail.drama.source == 'gimyai' || detail.drama.source == 'xykk') {
        final pageUrl = '${episodes[index].raw['pageUrl'] ?? ''}';
        if (pageUrl.startsWith('https://gimyai.tw/play/') ||
            pageUrl.startsWith('https://gimyai.tw/detail/') ||
            pageUrl.startsWith('https://gitube.tv/watch/') ||
            pageUrl.startsWith('https://gitube.tv/title/')) {
          detailUrl = pageUrl;
        }
        playFallbackUrls = verificationGimyaiPlayLineUrls(
          detailUrl,
          episodes[index].raw['playbackVariants'],
        ).skip(1).toList();
      }
      // 5lxtv grouped work (Chen 2026-12-22): the selected
      // episode is its own /videos/<id> page; play that page,
      // not the work card's lowest episode.
      final episodePageUrl = verificationEpisodePageUrl(
        detail.drama.source,
        episodes[index].raw['pageUrl'],
      );
      if (episodePageUrl.isNotEmpty) detailUrl = episodePageUrl;
      await Navigator.of(context).push<void>(
        MaterialPageRoute(
          builder: (_) => HumanVerificationBrowseScreen(
            repository: widget.repository,
            store: widget.store,
            sourceId: detail.drama.source,
            initialPlayUrl: detailUrl,
            initialPlayFallbackUrls: playFallbackUrls,
            initialPlayTitle: detail.drama.title,
            initialPlayCover: detail.drama.cover,
          ),
        ),
      );
      if (mounted) setState(() {});
      return;
    }
    if (episodes[index].vip && detail.drama.source != SourceSite.dsd.id) {
      final accepted = await showDialog<bool>(
        context: context,
        builder: (context) => AlertDialog(
          title: const Text('這是一集 VIP 內容'),
          content: const Text('片源可能只提供試看或有播放限制。'),
          actions: [
            TextButton(
              autofocus: AppLayout.isTelevision(context),
              onPressed: () => Navigator.pop(context, false),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(context, true),
              child: const Text('嘗試播放'),
            ),
          ],
        ),
      );
      if (accepted != true || !mounted) {
        return;
      }
    }
    final saved = widget.store.watched(detail.drama.id);
    final position =
        resume && saved?.episode == episodes[index].number && !saved!.finished
        ? saved.position
        : 0.0;
    if (!mounted || _profileEpoch != widget.store.profileEpoch) {
      return;
    }
    // Do not create an MPV/VideoController merely to report a known
    // not-ready Hongguo module.
    if (detail.drama.source == 'hongguo' &&
        widget.repository is NativeRepository) {
      if (_checkingHongguoModule) return;
      _checkingHongguoModule = true;
      try {
        PureCoreModuleStatus? module;
        try {
          module = await (widget.repository as NativeRepository)
              .pureCoreStatus();
        } catch (_) {
          // Unavailable status interface: retain normal resolver behavior
          // rather than misreporting module state.
        }
        if (!mounted ||
            _profileEpoch != widget.store.profileEpoch ||
            widget.store.locked ||
            !widget.store.allowsSource('hongguo') ||
            !identical(_detail, detail))
          return;
        if (module != null && !module.ready) {
          await showDialog<void>(
            context: context,
            builder: (dialogContext) => AlertDialog(
              title: const Text('紅果模組尚未就緒'),
              content: Text(
                module!.conflict ? '紅果模組版本衝突，請稍後重試。' : '紅果片源暫時無法使用，請稍後重試。',
              ),
              actions: [
                TextButton(
                  autofocus: AppLayout.isTelevision(context),
                  onPressed: () => Navigator.pop(dialogContext),
                  child: const Text('關閉'),
                ),
              ],
            ),
          );
          return;
        }
      } finally {
        _checkingHongguoModule = false;
      }
    }
    // Join an in-flight detail preload with a meaningful head start
    // instead of starting a duplicate foreground resolve; otherwise stop
    // the speculative preload (every source, not only Hanxiaoquan) so it
    // cannot compete with the foreground player's own requests.
    // Navigate immediately: joining the detail preload can take
    // seconds, and waiting here made play feel unresponsive with
    // no feedback (Chen 2026-12-29). The player screen shows its
    // loading state while the join finishes inside it; a null
    // join result falls back to the foreground resolve there.
    final preparedPlanFuture = _detailPreloader
        .takeWhenReady(
          detail.drama,
          episodes[index],
          quality: widget.store.playbackPreferences.quality,
        )
        .then((plan) {
          if (plan == null) _detailPreloader.clear();
          return plan;
        });
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => PlayerScreen(
          detail: playDetail,
          initialIndex: index,
          initialPosition: position,
          preparedPlanFuture: preparedPlanFuture,
          repository: widget.repository,
          store: widget.store,
        ),
      ),
    );
    if (mounted) {
      setState(() {});
    }
  }

  Future<void> _openSeriesDrama(Drama drama) async {
    final anchor = _detail?.drama ?? _activeDrama;
    if (_profileEpoch != widget.store.profileEpoch ||
        drama.id == anchor.id ||
        !widget.store.allowsSource(drama.source)) {
      return;
    }
    if (anchor.source == SourceSite.hongguo.id &&
        widget.store.following(anchor.id)?.seriesSeasons[drama.id]?.read ==
            false) {
      await saveUserChange(
        context,
        () => widget.store.markSeriesSeasonRead(anchor.id, drama.id),
      );
      if (!mounted ||
          _profileEpoch != widget.store.profileEpoch ||
          drama.id == _activeDrama.id) {
        return;
      }
    }
    setState(() {
      _activeDrama = drama;
      _detail = null;
      _error = null;
      _cast = const [];
      _castSource = '';
      _castSource = '';
      _loading = true;
      _selectedPlayLine = '';
      _episodePage = 0;
      _seriesSeasonsError = null;
      _seriesSeasonsLoading = false;
    });
    // Keep the same details route and reload only the selected season's data.
    // Watch progress and favorites remain keyed by each official season ID.
    unawaited(_load());
  }

  @override
  Widget build(BuildContext context) {
    final drama = _detail?.drama ?? _activeDrama;
    final watched = widget.store.watched(drama.id);
    final allEpisodes = _detail?.episodes ?? <Episode>[];
    final playLines = _playLineNames(allEpisodes);
    final episodes = _episodesForLine(allEpisodes, source: drama.source);
    // Language/version options （英語版/國語版…) read as 片源 choices,
    // like an ikanbot movie, not as synthetic episode numbers.
    final movieOptions =
        _isIkanbotMovie(drama) || episodesAreVersionOptions(episodes);
    // Display order only （正序／倒序）: resume, preload and playback
    // keep using the original episode order and indexes.
    final reversedOrder = _reversedFor(movieOptions: movieOptions);
    final displayEpisodes = _displayEpisodes(
      episodes,
      movieOptions: movieOptions,
    );
    // 新劇預設第 1 集；有觀看記錄時使用續播集數（未看完則停在原進度）。
    final resumeIndex = resumeEpisodeIndex(episodes, watched);
    final resumeEpisodeNumber = episodes.isEmpty
        ? null
        : episodes[resumeIndex].number;
    final formFactor = AppLayout.formFactorOf(context);
    final television = formFactor == FormFactor.television;
    final playAutofocus = _shouldAutofocusPlay(context);
    final allowed =
        widget.store.profileEpoch == _profileEpoch &&
        widget.store.allowsSource(drama.source);
    return CallbackShortcuts(
      bindings: {
        const SingleActivator(LogicalKeyboardKey.escape): () =>
            Navigator.of(context).maybePop(),
        const SingleActivator(LogicalKeyboardKey.goBack): () =>
            Navigator.of(context).maybePop(),
      },
      child: Scaffold(
        appBar: AppBar(
          toolbarHeight: television ? 64 : null,
          title: Text(
            uiTraditional(drama.title),
            overflow: TextOverflow.ellipsis,
          ),
          actions: [
            RefreshAction(
              loading: _loading,
              tooltip: '更新劇集資訊',
              onPressed: allowed ? _load : null,
            ),
          ],
        ),
        body: SafeArea(
          top: false,
          bottom: false,
          child: Center(
            child: ConstrainedBox(
              // Maximized desktop/TV windows must use the width
              // (Chen 2026-12-31: detail sat in the centre only);
              // the cap only stops ultrawide stretch. Episode and
              // cast columns already adapt to the wider pane.
              constraints: const BoxConstraints(maxWidth: 1800),
              child: LayoutBuilder(
                builder: (context, constraints) {
                  if (!allowed) {
                    return const StatusPanel(
                      title: '目前使用者無權存取',
                      message: '請返回劇庫後重新選擇。',
                    );
                  }
                  if (television ||
                      (formFactor != FormFactor.phone &&
                          constraints.maxWidth >= 840)) {
                    return Row(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        SizedBox(
                          width: (constraints.maxWidth * .34).clamp(
                            250.0,
                            360.0,
                          ),
                          child: Focus(
                            key: const ValueKey('tv-detail-synopsis-focus'),
                            focusNode: _overviewFocus,
                            canRequestFocus: true,
                            onKeyEvent: _handleOverviewKey,
                            child: Semantics(
                              label: '劇情簡介，可使用上下方向鍵或翻頁鍵閱讀完整內容',
                              child: Scrollbar(
                                controller: _overviewScroll,
                                thumbVisibility: true,
                                child: SingleChildScrollView(
                                  key: const ValueKey(
                                    'tv-detail-synopsis-scroll',
                                  ),
                                  controller: _overviewScroll,
                                  primary: false,
                                  physics: const ClampingScrollPhysics(),
                                  padding: const EdgeInsets.fromLTRB(
                                    20,
                                    20,
                                    24,
                                    28,
                                  ),
                                  child: _overview(drama),
                                ),
                              ),
                            ),
                          ),
                        ),
                        const VerticalDivider(width: 1),
                        Expanded(
                          child: Column(
                            children: [
                              _cast.isEmpty && _castLoading
                                  ? const TmdbCastSkeleton()
                                  : TmdbCastRow(
                                      cast: _cast,
                                      source: _castSource,
                                      onActorTap: widget.onSearchActor == null
                                          ? null
                                          : _searchActor,
                                      // TV remote: left on the first
                                      // actor exits to 收藏 in the
                                      // left column, mirroring the
                                      // episode grid's exit route.
                                      onExitLeft: television
                                          ? () => _favoriteFocus.requestFocus()
                                          : null,
                                    ),
                              _seriesSelector(drama),
                              if (_loading ||
                                  _error != null ||
                                  episodes.isEmpty)
                                Expanded(child: _episodeStatus())
                              else ...[
                                if (!_autoLineSource(drama.source))
                                  _playLineSelector(playLines),
                                Expanded(
                                  child: EpisodeBrowser(
                                    episodes: displayEpisodes,
                                    currentNumber: resumeEpisodeNumber,
                                    title: movieOptions ? '片源' : '分組',
                                    movieOptions: movieOptions,
                                    reversedOrder: reversedOrder,
                                    onToggleOrder: movieOptions
                                        ? null
                                        : () =>
                                              unawaited(_toggleEpisodeOrder()),
                                    onSelected: (index) => _play(
                                      episodeOriginalIndex(
                                        index,
                                        length: episodes.length,
                                        reversed: reversedOrder,
                                      ),
                                    ),
                                    onExitLeft: television
                                        ? () => _favoriteFocus.requestFocus()
                                        : null,
                                  ),
                                ),
                              ],
                            ],
                          ),
                        ),
                      ],
                    );
                  }
                  final episodePage = displayEpisodes.isEmpty
                      ? 0
                      : _episodePage.clamp(
                          0,
                          (displayEpisodes.length - 1) ~/ episodePageSize,
                        );
                  final start = episodePage * episodePageSize;
                  final visible = displayEpisodes
                      .skip(start)
                      .take(episodePageSize)
                      .toList();
                  // Labels decided on the whole list （多集純數字/
                  // 語種/日期）, never on the visible page alone.
                  final episodeLabels = episodeButtonLabels(
                    displayEpisodes,
                    movieOptions: movieOptions,
                  );
                  return CustomScrollView(
                    controller: _detailScroll,
                    slivers: [
                      SliverToBoxAdapter(
                        child: Padding(
                          padding: const EdgeInsets.fromLTRB(20, 12, 20, 8),
                          child: _overview(drama),
                        ),
                      ),
                      SliverToBoxAdapter(child: _seriesSelector(drama)),
                      SliverToBoxAdapter(
                        child: _cast.isEmpty && _castLoading
                            ? const TmdbCastSkeleton()
                            : TmdbCastRow(
                                cast: _cast,
                                source: _castSource,
                                onActorTap: widget.onSearchActor == null
                                    ? null
                                    : _searchActor,
                              ),
                      ),
                      if (_loading)
                        SliverFillRemaining(
                          hasScrollBody: false,
                          child: _episodeStatus(),
                        )
                      else ...[
                        if (_error != null || episodes.isEmpty)
                          SliverFillRemaining(
                            hasScrollBody: false,
                            child: _episodeStatus(),
                          )
                        else ...[
                          if (!_autoLineSource(drama.source))
                            SliverToBoxAdapter(
                              child: _playLineSelector(playLines),
                            ),
                          SliverToBoxAdapter(
                            child: _episodeSummary(
                              episodes,
                              currentNumber: resumeEpisodeNumber,
                              movieOptions: movieOptions,
                            ),
                          ),
                          SliverToBoxAdapter(
                            child: EpisodeRangeBar(
                              key: _episodeAnchor,
                              episodes: displayEpisodes,
                              page: episodePage,
                              title: movieOptions ? '片源' : '分組',
                              movieOptions: movieOptions,
                              reversedOrder: reversedOrder,
                              onToggleOrder: movieOptions
                                  ? null
                                  : () => unawaited(_toggleEpisodeOrder()),
                              currentNumber: resumeEpisodeNumber,
                              onLocate: _locateEpisode,
                              onSelectSegment: (segment) =>
                                  setState(() => _episodePage = segment),
                            ),
                          ),
                          SliverPadding(
                            padding: const EdgeInsets.fromLTRB(20, 4, 20, 24),
                            sliver: SliverGrid(
                              gridDelegate:
                                  SliverGridDelegateWithFixedCrossAxisCount(
                                    crossAxisCount: _episodeColumns(
                                      constraints.maxWidth,
                                      episodes,
                                      movieOptions: movieOptions,
                                    ),
                                    mainAxisExtent: math.max(
                                      54,
                                      MediaQuery.textScalerOf(
                                            context,
                                          ).scale(20) +
                                          30,
                                    ),
                                    crossAxisSpacing: 10,
                                    mainAxisSpacing: 10,
                                  ),
                              delegate: SliverChildBuilderDelegate((
                                context,
                                index,
                              ) {
                                final episode = visible[index];
                                return RemoteEpisodeButton(
                                  key: ValueKey('episode-${episode.number}'),
                                  number: episode.number,
                                  displayLabel: episodeLabels[start + index],
                                  fullLabel: episodeFullLabel(episode),
                                  vip: episode.vip,
                                  current:
                                      episode.number == resumeEpisodeNumber,
                                  onPressed: () => _play(
                                    episodeOriginalIndex(
                                      start + index,
                                      length: episodes.length,
                                      reversed: reversedOrder,
                                    ),
                                  ),
                                );
                              }, childCount: visible.length),
                            ),
                          ),
                        ],
                      ],
                    ],
                  );
                },
              ),
            ),
          ),
        ),
        bottomNavigationBar: Material(
          color: Theme.of(context).colorScheme.surface,
          child: SafeArea(
            top: false,
            child: Center(
              heightFactor: 1,
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 1000),
                child: Padding(
                  padding: const EdgeInsets.fromLTRB(16, 10, 16, 12),
                  child: Row(
                    children: [
                      Expanded(
                        child: Focus(
                          canRequestFocus: false,
                          skipTraversal: true,
                          onKeyEvent: (node, event) {
                            if (television &&
                                event is KeyDownEvent &&
                                event.logicalKey ==
                                    LogicalKeyboardKey.arrowLeft &&
                                allowed &&
                                !_loading) {
                              _favoriteFocus.requestFocus();
                              return KeyEventResult.handled;
                            }
                            return KeyEventResult.ignored;
                          },
                          child: FilledButton.icon(
                            key: const ValueKey('start-play'),
                            focusNode: playAutofocus ? _startPlayFocus : null,
                            autofocus: playAutofocus,
                            style: FilledButton.styleFrom(
                              minimumSize: const Size(0, 52),
                              padding: const EdgeInsets.symmetric(
                                horizontal: 16,
                                vertical: 12,
                              ),
                            ),
                            onPressed: !allowed || _loading || episodes.isEmpty
                                ? null
                                : () => _play(resumeIndex, resume: true),
                            icon: const Icon(
                              Icons.play_arrow_rounded,
                              size: 26,
                            ),
                            label: Text(
                              watched != null && episodes.isNotEmpty
                                  ? movieOptions
                                        ? '繼續播放 · ${episodeVersionLabel(episodes[resumeIndex]) ?? episodes[resumeIndex].title}'
                                        : '繼續播放 · 第 ${episodes[resumeIndex].number} 集'
                                  : movieOptions
                                  ? '播放電影'
                                  : '播放',
                              textAlign: TextAlign.center,
                            ),
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }

  List<String> _playLineNames(List<Episode> episodes) {
    final seen = <String>{};
    return [
      for (final episode in episodes)
        if (episode.playLine.trim().isNotEmpty &&
            seen.add(episode.playLine.trim()))
          episode.playLine.trim(),
    ];
  }

  /// Sources whose same-episode lines are automatic fallback
  /// routes only: no manual 播放線路 picker, every episode stays
  /// visible, and resolve/open/stall recovery switches lines by
  /// itself. 楓林網 joined iKanBot here (Chen 2026-12-22: 不是
  /// 自動換線嗎 — the picker also hid the episodes only a side
  /// line carried, so 分組 disagreed with 共N集）, and gimyai劇迷
  /// joined them (Chen #2993 Windows: 詳情顯示選播放線路 UI —
  /// its per-episode playLine varies with whichever line first
  /// listed that episode, so the picker appeared and filtering
  /// by the selected line hid the other lines' episodes; the
  /// lines themselves already ride as playbackVariants for
  /// native resolve and now for the WebView resolve too).
  bool _autoLineSource(String source) =>
      source == SourceSite.ikanbot.id ||
      source == 'maple' ||
      source == 'gimyai';

  List<Episode> _episodesForLine(
    List<Episode> episodes, {
    String source = '',
    String? requestedLine,
  }) {
    // iKanBot/楓林網/gimyai episode lists already contain the preferred
    // URL and its alternate routes. Keep every episode visible
    // and let playback recovery switch lines automatically
    // rather than filtering by a user-selected line.
    if (_autoLineSource(source)) return episodes;
    final lines = _playLineNames(episodes);
    if (lines.isEmpty) return episodes;
    final selected = requestedLine ?? _selectedPlayLine;
    final activeLine = lines.contains(selected) ? selected : lines.first;
    return episodes
        .where((episode) => episode.playLine.trim() == activeLine)
        .toList();
  }

  void _selectPlayLine(String? line) {
    if (line == null || line == _selectedPlayLine || _detail == null) return;
    final episodes = _episodesForLine(
      _detail!.episodes,
      source: _detail!.drama.source,
      requestedLine: line,
    );
    final resumeIndex = resumeEpisodeIndex(
      episodes,
      widget.store.watched(_detail!.drama.id),
    );
    setState(() {
      _selectedPlayLine = line;
      _episodePage = _displayEpisodePage(
        episodes,
        resumeIndex,
        movieOptions:
            _isIkanbotMovie(_detail!.drama) ||
            episodesAreVersionOptions(episodes),
      );
    });
    _prepareDetailPlayback(_detail!.drama, episodes, resumeIndex);
  }

  Widget _playLineSelector(List<String> lines) {
    if (lines.length < 2) return const SizedBox.shrink();
    final selected = lines.contains(_selectedPlayLine)
        ? _selectedPlayLine
        : lines.first;
    return Padding(
      padding: const EdgeInsets.fromLTRB(20, 8, 20, 12),
      child: Align(
        alignment: Alignment.centerLeft,
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 360),
          child: InputDecorator(
            decoration: const InputDecoration(
              labelText: '播放線路',
              border: OutlineInputBorder(),
              contentPadding: EdgeInsets.symmetric(horizontal: 12, vertical: 4),
            ),
            child: DropdownButtonHideUnderline(
              child: DropdownButton<String>(
                value: selected,
                isExpanded: true,
                items: [
                  for (final line in lines)
                    DropdownMenuItem<String>(
                      value: line,
                      child: Text(
                        uiTraditional(line),
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                ],
                onChanged: _loading ? null : _selectPlayLine,
              ),
            ),
          ),
        ),
      ),
    );
  }

  bool _shouldAutofocusPlay(BuildContext context) {
    return AppLayout.formFactorOf(context) == FormFactor.television;
  }

  Widget _episodeStatus() {
    if (_loading) {
      return const Center(
        child: Padding(
          padding: EdgeInsets.all(32),
          child: CircularProgressIndicator(),
        ),
      );
    }
    return StatusPanel(
      title: _isIkanbotMovie(_detail?.drama ?? _activeDrama)
          ? (_error != null ? '電影片源暫時不可用' : '暫時沒有可用片源')
          : (_error != null ? '劇集資訊暫時不可用' : '暫時沒有可播放的集數'),
      message: _error == null
          ? (_isIkanbotMovie(_detail?.drama ?? _activeDrama)
                ? '可以更新電影片源後重試。'
                : '可以更新劇集資訊後重試。')
          : uiTraditional(_error!),
      onRetry: _load,
    );
  }

  Widget _episodeSummary(
    List<Episode> episodes, {
    required int? currentNumber,
    bool movieOptions = false,
  }) {
    final colors = Theme.of(context).colorScheme;
    Episode? currentEpisode;
    for (final episode in episodes) {
      if (episode.number == currentNumber) {
        currentEpisode = episode;
        break;
      }
    }
    final current = currentNumber == null
        ? ''
        : movieOptions
        ? '目前片源 · ${currentEpisode == null ? '片源 $currentNumber' : episodeVersionLabel(currentEpisode) ?? currentEpisode.title}'
        : ' · 目前第 $currentNumber 集';
    return Padding(
      padding: const EdgeInsets.fromLTRB(20, 8, 20, 8),
      child: DecoratedBox(
        decoration: BoxDecoration(
          color: colors.surfaceContainer,
          borderRadius: BorderRadius.circular(8),
        ),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
          child: Row(
            children: [
              Icon(Icons.grid_view_rounded, color: colors.onSurfaceVariant),
              const SizedBox(width: 10),
              Expanded(
                child: Text(
                  movieOptions ? current : '選集 · ${episodes.length} 集$current',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: Theme.of(
                    context,
                  ).textTheme.titleSmall?.copyWith(fontWeight: FontWeight.w700),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  /// [index] is a display-order index from EpisodeRangeBar
  /// （正序／倒序 both locate by the visible position).
  void _locateEpisode(int index) {
    final episodes = _detail!.episodes;
    setState(() {
      _episodePage = index ~/ episodePageSize;
    });
    WidgetsBinding.instance.addPostFrameCallback((_) {
      final anchor = _episodeAnchor.currentContext;
      if (!mounted || anchor == null || !_detailScroll.hasClients) return;
      final render = anchor.findRenderObject();
      if (render is! RenderBox || !render.hasSize) return;
      final viewport = RenderAbstractViewport.maybeOf(render);
      if (viewport == null) return;
      final start = viewport.getOffsetToReveal(render, 0).offset;
      final extent = math.max(
        54,
        MediaQuery.textScalerOf(context).scale(20) + 30,
      );
      final columns = _episodeColumns(
        render.size.width,
        episodes,
        movieOptions:
            _isIkanbotMovie(_detail?.drama ?? _activeDrama) ||
            episodesAreVersionOptions(episodes),
      );
      final target =
          start +
          render.size.height +
          (index % episodePageSize ~/ columns) * (extent + 10) -
          _detailScroll.position.viewportDimension * .3;
      _detailScroll.animateTo(
        target.clamp(0.0, _detailScroll.position.maxScrollExtent),
        duration: const Duration(milliseconds: 180),
        curve: Curves.easeOut,
      );
    });
  }

  int _episodeColumns(
    double width,
    List<Episode> episodes, {
    bool movieOptions = false,
  }) {
    final digits = episodes.fold<int>(
      movieOptions ? 7 : 1,
      (value, episode) => math.max(value, episode.number.toString().length),
    );
    final minimum = math.max(
      82,
      MediaQuery.textScalerOf(context).scale(20) * digits * .65 + 40,
    );
    return ((width - 40) / minimum).floor().clamp(1, 12);
  }

  KeyEventResult _handleOverviewKey(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent) return KeyEventResult.ignored;
    final primaryFocus = FocusManager.instance.primaryFocus;
    if (primaryFocus == _favoriteFocus) {
      if (event.logicalKey == LogicalKeyboardKey.arrowUp) {
        _overviewFocus.requestFocus();
        return KeyEventResult.handled;
      }
      return KeyEventResult.ignored;
    }
    // The overview scroll handler must not consume D-pad input while a child
    // action has focus; otherwise the 收藏 button looks focused but cannot be
    // activated or navigated from with a TV remote.
    if (primaryFocus != _overviewFocus || !_overviewScroll.hasClients) {
      return KeyEventResult.ignored;
    }
    final position = _overviewScroll.position;
    if (!position.hasContentDimensions ||
        position.maxScrollExtent <= position.minScrollExtent) {
      return KeyEventResult.ignored;
    }
    final step = math.max(160.0, position.viewportDimension * .72);
    final num? rawTarget = switch (event.logicalKey) {
      LogicalKeyboardKey.arrowDown => position.pixels + step,
      LogicalKeyboardKey.arrowUp => position.pixels - step,
      LogicalKeyboardKey.pageDown =>
        position.pixels + position.viewportDimension * .9,
      LogicalKeyboardKey.pageUp =>
        position.pixels - position.viewportDimension * .9,
      _ => null,
    };
    if (rawTarget == null) return KeyEventResult.ignored;
    final target = rawTarget
        .clamp(position.minScrollExtent, position.maxScrollExtent)
        .toDouble();
    if ((target - position.pixels).abs() < 1) {
      return KeyEventResult.ignored;
    }
    unawaited(
      _overviewScroll.animateTo(
        target,
        duration: const Duration(milliseconds: 180),
        curve: Curves.easeOutCubic,
      ),
    );
    return KeyEventResult.handled;
  }

  Widget _overview(Drama drama) {
    final colors = Theme.of(context).colorScheme;
    // The no-online-source warning renders exactly once (below,
    // from the detail warning). It must not also appear as a tag
    // chip, in the synopsis, or in the 又名 line — stale cached
    // dramas can still carry it in tags/description, so strip it
    // here as well as in the provider (Chen, 2026-12-20:
    // 他鄉的童年 warning 重複出現在標籤與簡介).
    const noOnlineWarning = '目前沒有線上播放來源';
    final visibleTags = detailVisibleTags(
      drama.tags.where((tag) => !tag.contains(noOnlineWarning)).toList(),
      // Film sources only: hide the left 主演 string solely when
      // the 主演陣容 row is really on screen; while it loads or
      // when no cast exists anywhere, keep the tag (Chen
      // 2026-12-31).
      castRowVisible:
          tmdbCastEligibleSource(drama.source) && _cast.isNotEmpty,
    );
    final visibleDescription = drama.description
        .split('\n')
        .map(
          (line) => line
              .replaceAll('$noOnlineWarning（站方可能僅提供網盤資源）', '')
              .replaceAll(noOnlineWarning, '')
              .replaceAll('又名： / ', '又名：')
              .trim(),
        )
        .where((line) => line.isNotEmpty && line != '又名：')
        .join('\n');
    final detailWarning = _detail?.warning.isNotEmpty == true
        ? _detail!.warning
        : drama.tags.any((tag) => tag.contains(noOnlineWarning))
        ? '$noOnlineWarning（站方可能僅提供網盤資源）'
        : '';
    // 楓林網： the left-column count is the loaded episode list
    // itself, so 共N集, the poster badge and 分組 can never
    // disagree even if a stale catalog count rides in.
    final mapleDetailCount =
        drama.source == 'maple' &&
            _detail != null &&
            _detail!.drama.id == drama.id &&
            _detail!.episodes.isNotEmpty
        ? _detail!.episodes.length
        : null;
    final displayEpisodes = mapleDetailCount ?? drama.episodes;
    final displayCategory =
        drama.source == 'maple' &&
            displayEpisodes > 1 &&
            drama.category.trim() == '電影'
        ? '電視劇'
        : drama.category;
    final meta = [
      SourceSite.byId(drama.source).name,
      if (!_isIkanbotMovie(drama) &&
          displayEpisodes > 0 &&
          !(_detail != null && _detail!.episodes.isEmpty))
        '共 $displayEpisodes 集',
      if (drama.releaseStatus.isNotEmpty && drama.releaseStatus != 'unknown')
        uiTraditional(drama.releaseLabel),
    ];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            SizedBox(
              width: 92,
              height: 138,
              child: DramaCover(
                drama: mapleDetailCount == null
                    ? drama
                    : drama.withEpisodes(mapleDetailCount),
                repository: widget.repository,
                coverPriority: true,
              ),
            ),
            const SizedBox(width: 16),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    uiTraditional(drama.title),
                    style: Theme.of(context).textTheme.titleLarge?.copyWith(
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  if (drama.originalTitle.isNotEmpty &&
                      drama.originalTitle != drama.title)
                    Padding(
                      padding: const EdgeInsets.only(top: 4),
                      child: Text(
                        '站方名稱：${uiTraditional(drama.originalTitle)}',
                        style: TextStyle(color: colors.onSurfaceVariant),
                      ),
                    ),
                  const SizedBox(height: 10),
                  Text(
                    meta.join(' · '),
                    style: TextStyle(
                      color: colors.onSurfaceVariant,
                      height: 1.5,
                    ),
                  ),
                  if (displayCategory.isNotEmpty)
                    Padding(
                      padding: const EdgeInsets.only(top: 6),
                      child: Text(
                        uiTraditional(displayCategory),
                        style: TextStyle(color: colors.onSurfaceVariant),
                      ),
                    ),
                ],
              ),
            ),
          ],
        ),
        const SizedBox(height: 12),
        _followingControls(drama),
        if (drama.onlineDate.isNotEmpty ||
            drama.heat.isNotEmpty ||
            drama.durationSec > 0 ||
            drama.displayViews.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(top: 10),
            child: Text(
              [
                if (drama.onlineDate.isNotEmpty)
                  '${uiTraditional(drama.onlineDate)} 上線',
                if (drama.heat.isNotEmpty) '熱度 ${uiTraditional(drama.heat)}',
                if (drama.durationSec > 0)
                  '時長 ${(drama.durationSec / 60).ceil()} 分鐘',
                if (drama.displayViews.isNotEmpty)
                  '播放 ${uiTraditional(drama.displayViews)}',
              ].join(' · '),
              style: TextStyle(color: colors.onSurfaceVariant, fontSize: 12),
            ),
          ),
        if (visibleTags.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(top: 12),
            child: Wrap(
              spacing: 6,
              runSpacing: 6,
              children: [
                for (final tag in visibleTags.take(12))
                  DecoratedBox(
                    decoration: BoxDecoration(
                      color: colors.surfaceContainerHighest,
                      borderRadius: BorderRadius.circular(6),
                    ),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 8,
                        vertical: 5,
                      ),
                      child: Text(
                        uiTraditional(tag),
                        style: Theme.of(context).textTheme.bodySmall,
                      ),
                    ),
                  ),
              ],
            ),
          ),
        if (visibleDescription.trim().isNotEmpty) ...[
          const SizedBox(height: 12),
          Text(
            uiTraditional(visibleDescription),
            style: TextStyle(color: colors.onSurfaceVariant, height: 1.6),
          ),
        ],
        if (detailWarning.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Text(
              uiTraditional(detailWarning),
              style: TextStyle(color: colors.error),
            ),
          ),
      ],
    );
  }

  Widget _seriesSelector(Drama drama) {
    if (!_supportsSeriesSeasons(drama.source)) {
      return const SizedBox.shrink();
    }
    if (_seriesSeasonsLoading && _seriesSeasons.isEmpty) {
      // Background season lookup: no progress bar above the poster;
      // the selector simply appears when seasons arrive.
      return const SizedBox.shrink();
    }
    final seasons = _seriesSeasons;
    if (_seriesSeasonsError != null &&
        seasons.isEmpty &&
        _seasonErrorWorthShowing(drama)) {
      return Padding(
        padding: const EdgeInsets.fromLTRB(20, 10, 20, 8),
        child: Row(
          children: [
            Expanded(
              child: Text(
                '系列季別暫時無法載入：${_seriesSeasonsError!}',
                style: TextStyle(color: Theme.of(context).colorScheme.error),
              ),
            ),
            TextButton.icon(
              onPressed: _seriesSeasonsLoading
                  ? null
                  : () => unawaited(_loadSeriesSeasons(drama, _generation)),
              icon: const Icon(Icons.refresh_rounded),
              label: const Text('重試'),
            ),
          ],
        ),
      );
    }
    final currentSeasonOnly = seasons.length == 1 && seasons.first.number > 1;
    if (seasons.length < 2 && !currentSeasonOnly) {
      return const SizedBox.shrink();
    }
    return Padding(
      padding: const EdgeInsets.fromLTRB(20, 10, 20, 8),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            currentSeasonOnly ? '目前季別' : '系列劇',
            style: Theme.of(context).textTheme.titleMedium,
          ),
          const SizedBox(height: 8),
          if (AppLayout.isTelevision(context))
            FocusTraversalGroup(
              child: SizedBox(
                height: 76,
                child: SingleChildScrollView(
                  scrollDirection: Axis.horizontal,
                  child: Row(
                    children: [
                      for (final season in seasons)
                        Padding(
                          padding: const EdgeInsets.symmetric(horizontal: 4),
                          child: _seasonChip(drama, season),
                        ),
                    ],
                  ),
                ),
              ),
            )
          else
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final season in seasons) _seasonChip(drama, season),
              ],
            ),
          if (_seriesSeasonsLoading)
            const Padding(
              padding: EdgeInsets.only(top: 8),
              child: LinearProgressIndicator(),
            ),
        ],
      ),
    );
  }

  Widget _seasonChip(Drama currentDrama, DramaSeason season) {
    final current = season.drama.id == currentDrama.id;
    final watched = widget.store.watched(season.drama.id);
    final label = season.label.isNotEmpty
        ? uiTraditional(season.label)
        : season.number > 0
        ? '第 ${season.number} 季'
        : current
        ? '目前季別'
        : '其他季別';
    final details = <String>[
      if (season.drama.episodes > 0) '共 ${season.drama.episodes} 集',
      if (season.upcoming) '即將上線',
      if (!season.playable && !season.upcoming) '集數待確認',
      if (watched != null && !current) '有觀看紀錄',
      if (AppLayout.isTelevision(context) && season.subtitle.isNotEmpty)
        uiTraditional(season.subtitle),
    ];
    final text = [label, ...details].join(' · ');
    if (AppLayout.isTelevision(context)) {
      return RemoteButton(
        key: ValueKey('official-season-${season.drama.id}'),
        focusNode: _seasonFocusNodes[season.drama.id],
        autofocus: current,
        label: text,
        icon: current
            ? Icons.check_circle_outline_rounded
            : Icons.movie_outlined,
        selected: current,
        onPressed: current ? () {} : () => _openSeriesDrama(season.drama),
      );
    }
    return Tooltip(
      message: [
        uiTraditional(season.drama.title),
        if (season.subtitle.isNotEmpty) uiTraditional(season.subtitle),
      ].where((value) => value.isNotEmpty).join('\n'),
      child: ChoiceChip(
        key: ValueKey('official-season-${season.drama.id}'),
        label: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 260),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(text, maxLines: 1, overflow: TextOverflow.ellipsis),
              if (season.subtitle.isNotEmpty)
                Text(
                  uiTraditional(season.subtitle),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: Theme.of(context).textTheme.labelSmall,
                ),
            ],
          ),
        ),
        selected: current,
        // Missing catalogue counts do not prove that a season is unavailable.
        // The official season detail + aggregate resolver decides whether it
        // has direct media, just as it does when opened from search results.
        // Upcoming seasons remain selectable so viewers can inspect their
        // details and return to another season; playback still depends on the
        // selected season's available episode data.
        onSelected: current ? null : (_) => _openSeriesDrama(season.drama),
      ),
    );
  }

  Widget _followingControls(Drama drama) {
    final following = widget.store.following(drama.id);
    return Wrap(
      spacing: 8,
      runSpacing: 4,
      crossAxisAlignment: WrapCrossAlignment.center,
      children: [
        FilledButton.tonalIcon(
          key: const ValueKey('favorite-toggle'),
          focusNode: AppLayout.isTelevision(context) ? _favoriteFocus : null,
          onPressed: () async {
            if (_profileEpoch != widget.store.profileEpoch) return;
            await saveUserChange(
              context,
              () => widget.store.toggleFavorite(drama),
            );
          },
          icon: Icon(
            following == null
                ? Icons.bookmark_add_outlined
                : Icons.bookmark_remove_outlined,
          ),
          label: Text(following == null ? '加入收藏' : '取消收藏'),
        ),
        if (following != null && following.hasUpdates)
          ActionChip(
            label: Text('${following.updateLabel} · 標為已讀'),
            onPressed: () => saveUserChange(
              context,
              () => widget.store.markUpdatesRead(drama.id),
            ),
          ),
      ],
    );
  }
}
