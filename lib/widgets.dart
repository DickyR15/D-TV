import 'dart:async';
import 'dart:collection';
import 'dart:io';
import 'dart:ui' show ImageFilter;

import 'package:flutter/material.dart';

import 'ui_localization.dart';

import 'package:flutter/services.dart';

import 'core_bridge.dart';
import 'app_layout.dart';
import 'local_store.dart';
import 'models.dart';
import 'remote_widgets.dart';

/// Covers crop centred, except chaoliu: its posters are
/// landscape DVD-cover scans (back cover / studio mascot on
/// the left half, front cover on the right half), so a centre
/// crop into the portrait card lands on the mascot/seam and
/// same-series works look like duplicated posters (770RABI
/// pink rabbit, Chen 2027-01-01). Bias to the front-cover
/// half; portrait front-only covers crop vertically, where
/// the horizontal alignment has no effect.
Alignment coverAlignmentForSource(String source) =>
    source == 'chaoliu' ? const Alignment(0.9, 0) : Alignment.center;

Future<void> saveUserChange(
  BuildContext context,
  Future<void> Function() action,
) async {
  try {
    await action();
  } catch (_) {
    if (context.mounted) {
      ScaffoldMessenger.of(context)
          .showSnackBar(const SnackBar(content: Text('無法儲存，請檢查儲存空間與權限後再試一次。')));
    }
  }
}

/// 模糊封面開關狀態，掛在 app 根部讓所有 DramaCover
/// （目錄、收藏／歷史、詳情、驗證站源目錄）一致套用；
/// 只模糊限制級／限制級短劇海報，一般影視不模糊。
class CoverBlurScope extends InheritedWidget {
  const CoverBlurScope({
    super.key,
    required this.enabled,
    required super.child,
  });
  final bool enabled;

  static bool of(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<CoverBlurScope>()?.enabled ??
      false;

  @override
  bool updateShouldNotify(CoverBlurScope oldWidget) =>
      enabled != oldWidget.enabled;
}

/// 搜尋框左邊的眼睛開關（Chen 範例小果影視）：未模糊時
/// 眼睛開啟、提示「模糊封面」；模糊中眼睛關閉、提示
/// 「顯示封面」。狀態存 LocalStore，每位使用者各自記住。
/// TV 用 RemoteTarget，遙控器方向鍵可聚焦、OK 切換。
class CoverBlurToggle extends StatelessWidget {
  const CoverBlurToggle({super.key, required this.store, this.size = 48});
  final LocalStore store;

  /// Outer diameter. The phone app bar passes a smaller size so the
  /// toggle fits left of the search icon alongside the other
  /// compact app-bar buttons; wide/TV layouts keep 48.
  final double size;

  @override
  Widget build(BuildContext context) {
    final blurred = store.blurRestrictedCovers;
    final label = blurred ? '顯示封面' : '模糊封面';
    final icon = Icon(
      blurred ? Icons.visibility_off_rounded : Icons.visibility_rounded,
    );
    void toggle() =>
        saveUserChange(context, () => store.setBlurRestrictedCovers(!blurred));
    if (AppLayout.isTelevision(context)) {
      return RemoteTarget(
        key: const ValueKey('toggle-cover-blur'),
        label: label,
        selected: blurred,
        onPressed: toggle,
        padding: EdgeInsets.zero,
        radius: 24,
        borderWidth: 2,
        child: Container(
          width: size,
          height: size,
          decoration: BoxDecoration(
            color: Theme.of(context).colorScheme.surfaceContainerHigh,
            shape: BoxShape.circle,
          ),
          child: icon,
        ),
      );
    }
    return IconButton(
      key: const ValueKey('toggle-cover-blur'),
      tooltip: label,
      onPressed: toggle,
      icon: icon,
      padding: EdgeInsets.zero,
      constraints: BoxConstraints.tightFor(width: size, height: size),
      style: IconButton.styleFrom(
        backgroundColor: Theme.of(context).colorScheme.surfaceContainerHigh,
        fixedSize: Size(size, size),
        shape: const CircleBorder(),
      ),
    );
  }
}

class RefreshAction extends StatefulWidget {
  const RefreshAction({
    super.key,
    required this.loading,
    required this.tooltip,
    required this.onPressed,
  });
  final bool loading;
  final String tooltip;
  final VoidCallback? onPressed;

  @override
  State<RefreshAction> createState() => _RefreshActionState();
}

class _RefreshActionState extends State<RefreshAction>
    with SingleTickerProviderStateMixin {
  late final AnimationController _rotation;

  @override
  void initState() {
    super.initState();
    _rotation = AnimationController(
      vsync: this,
      duration: const Duration(seconds: 1),
    );
    if (widget.loading) _rotation.repeat();
  }

  @override
  void didUpdateWidget(covariant RefreshAction oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.loading == oldWidget.loading) return;
    if (widget.loading) {
      _rotation.repeat();
    } else {
      _rotation.reset();
    }
  }

  @override
  void dispose() {
    _rotation.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Semantics(
    liveRegion: true,
    value: widget.loading ? '正在更新' : null,
    child: IconButton(
      tooltip: widget.loading ? '正在更新' : widget.tooltip,
      onPressed: widget.loading ? null : widget.onPressed,
      disabledColor: widget.loading
          ? Theme.of(context).colorScheme.primary
          : null,
      icon: RotationTransition(
        turns: _rotation,
        child: const Icon(Icons.refresh_rounded),
      ),
    ),
  );
}

class DramaCover extends StatelessWidget {
  const DramaCover({
    super.key,
    required this.drama,
    required this.repository,
    this.radius = 14,
    this.showGradient = true,
    this.showEpisodeBadge = true,
    this.coverPriority = false,
  });
  final Drama drama;
  final AppRepository repository;
  final double radius;
  final bool showGradient;
  final bool showEpisodeBadge;
  final bool coverPriority;
  static const imagesDisabled = bool.fromEnvironment('DISABLE_REMOTE_IMAGES');

  @override
  Widget build(BuildContext context) {
    final placeholder = DramaCoverPlaceholder(drama: drama);
    // 模糊封面只套限制級／限制級短劇的實際海報圖層；
    // 漸層、集數徽章、VIP 標示都在模糊層之上保持可讀，
    // 標題在卡片下方本來就不受影響。無海報的標題備援圖
    // 與重試按鈕不模糊（不是站方海報）。
    final blurCover =
        CoverBlurScope.of(context) && SourceSite.coverBlurApplies(drama.source);
    // Known no-poster works (Chen 2026-12-27: 努努影院 three
    // unreleased titles with only the site placeholder) paint
    // the title artwork on the first frame: no CachedCoverImage
    // is mounted at all, so there is no loading surface, no
    // cover fetch/repair, no flash and no retry button. This
    // covers catalog, detail, favorites/history and every
    // other DramaCover surface at once.
    final knownNoPoster = CachedCoverImage.isKnownNoPosterWork(drama);
    return ClipRRect(
      borderRadius: BorderRadius.circular(radius),
      child: Stack(
        fit: StackFit.expand,
        children: [
          // Loading never shows the title artwork (Chen
          // 2026-12-28): neutral surface underneath, title
          // card only for proven no-poster works or a final
          // failure painted by CachedCoverImage above.
          if (knownNoPoster)
            placeholder
          else
            const ColoredBox(
              key: ValueKey<String>('drama-cover-loading'),
              color: Color(0xFF1B2430),
            ),
          if (!imagesDisabled && !knownNoPoster && drama.stableId.isNotEmpty)
            CachedCoverImage(
              key: ValueKey('${drama.stableId}\u0000${drama.cover}'),
              drama: drama,
              repository: repository,
              placeholder: placeholder,
              priority: coverPriority,
              blur: blurCover,
            ),
          if (showGradient)
            Positioned.fill(
              child: IgnorePointer(
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    gradient: LinearGradient(
                      begin: Alignment.center,
                      end: Alignment.bottomCenter,
                      colors: [
                        Colors.transparent,
                        Colors.black.withValues(alpha: .78),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          if (showEpisodeBadge && drama.displayBadge.isNotEmpty)
            Positioned(
              left: 9,
              bottom: 9,
              child: Text(
                uiTraditional(drama.displayBadge),
                style: const TextStyle(color: Colors.white, fontSize: 12),
              ),
            ),
          if (drama.vip)
            Positioned(
              left: 8,
              top: 8,
              child: Container(
                padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
                decoration: BoxDecoration(
                  color: const Color(0xFFF6C86B),
                  borderRadius: BorderRadius.circular(6),
                ),
                child: const Text(
                  'VIP',
                  style: TextStyle(
                    color: Color(0xFF40300D),
                    fontSize: 11,
                    fontWeight: FontWeight.w800,
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }
}

/// Title-artwork fallback shown while a real poster loads and when no
/// verified poster exists (e.g. the provider only serves a placeholder
/// image and every external catalogue misses). The gradient is derived
/// deterministically from the title so the same work always looks the
/// same, and the title is set large like poster artwork instead of a
/// blank grey box. This is pure UI: it is never cached as a poster
/// image and never replaces a real cover.
class DramaCoverPlaceholder extends StatelessWidget {
  const DramaCoverPlaceholder({super.key, required this.drama});
  final Drama drama;

  static const _palettes = <List<Color>>[
    [Color(0xFF1D3557), Color(0xFF457B9D)],
    [Color(0xFF3A1C71), Color(0xFFD76D77)],
    [Color(0xFF134E5E), Color(0xFF71B280)],
    [Color(0xFF42275A), Color(0xFF734B6D)],
    [Color(0xFF8E2DE2), Color(0xFF4A00E0)],
    [Color(0xFF232526), Color(0xFF414345)],
    [Color(0xFF603813), Color(0xFFB29F94)],
    [Color(0xFF0F2027), Color(0xFF2C5364)],
    [Color(0xFF56100F), Color(0xFFB23A48)],
    [Color(0xFF1A2A6C), Color(0xFFB21F1F)],
    [Color(0xFF093028), Color(0xFF237A57)],
    [Color(0xFF2B1055), Color(0xFF7597DE)],
  ];

  /// Stable FNV-1a hash of the title (String.hashCode is not
  /// guaranteed stable across runs, so it cannot pick the gradient).
  static int titleHash(String title) {
    var hash = 0x811c9dc5;
    for (final unit in title.trim().codeUnits) {
      hash ^= unit;
      hash = (hash * 0x01000193) & 0xffffffff;
    }
    return hash;
  }

  static List<Color> paletteFor(String title) =>
      _palettes[titleHash(title) % _palettes.length];

  /// Plausible release year for the small print, or '' when the
  /// source date has none or is implausibly future (a 2030-style
  /// placeholder year for an unreleased title must not print).
  static String displayYear(String onlineDate) {
    final match = RegExp(r'(?:19|20)\d\d').firstMatch(onlineDate);
    if (match == null) return '';
    final year = int.parse(match.group(0)!);
    if (year > DateTime.now().year + 1) return '';
    return '$year';
  }

  @override
  Widget build(BuildContext context) {
    final title = uiTraditional(drama.title.trim());
    var category = uiDramaCategory(drama.source, drama.category).trim();
    // Verification-source cards carry the source's own name in
    // the category field (verificationCardDrama), so printing it
    // as poster small print would just repeat the tile subtitle
    // (e.g. "xo" twice on the placeholder, once below it). Only
    // a real category （電影/電視劇/…) belongs in the small print.
    final sourceName = SourceSite.isKnown(drama.source)
        ? SourceSite.byId(drama.source).name
        : '';
    if (category.toLowerCase() == drama.source.toLowerCase() ||
        (sourceName.isNotEmpty &&
            category.toLowerCase() == sourceName.toLowerCase())) {
      category = '';
    }
    final year = displayYear(drama.onlineDate);
    final smallPrint = [
      if (category.isNotEmpty) category,
      if (year.isNotEmpty) year,
    ].join(' · ');
    return LayoutBuilder(
      builder: (context, constraints) {
        final width = constraints.maxWidth.isFinite
            ? constraints.maxWidth
            : 120.0;
        final titleSize = (width * 0.17).clamp(12.0, 30.0);
        return Container(
          key: const ValueKey<String>('drama-cover-placeholder'),
          decoration: BoxDecoration(
            gradient: LinearGradient(
              begin: Alignment.topLeft,
              end: Alignment.bottomRight,
              colors: paletteFor(title),
            ),
          ),
          child: Padding(
            padding: EdgeInsets.all((width * 0.09).clamp(6.0, 18.0)),
            child: Column(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                Icon(
                  Icons.movie_creation_outlined,
                  size: (width * 0.2).clamp(16.0, 36.0),
                  color: Colors.white.withValues(alpha: .75),
                ),
                if (title.isNotEmpty) ...[
                  SizedBox(height: (width * 0.05).clamp(4.0, 10.0)),
                  Text(
                    title,
                    maxLines: 4,
                    overflow: TextOverflow.ellipsis,
                    textAlign: TextAlign.center,
                    style: TextStyle(
                      color: Colors.white,
                      fontSize: titleSize,
                      height: 1.25,
                      fontWeight: FontWeight.w800,
                      shadows: const [
                        Shadow(color: Colors.black45, blurRadius: 6),
                      ],
                    ),
                  ),
                ],
                if (smallPrint.isNotEmpty) ...[
                  SizedBox(height: (width * 0.04).clamp(3.0, 8.0)),
                  Text(
                    smallPrint,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    textAlign: TextAlign.center,
                    style: TextStyle(
                      color: Colors.white.withValues(alpha: .82),
                      fontSize: (width * 0.085).clamp(9.0, 14.0),
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                ],
              ],
            ),
          ),
        );
      },
    );
  }
}

class CachedCoverImage extends StatefulWidget {
  const CachedCoverImage({
    super.key,
    required this.drama,
    required this.repository,
    required this.placeholder,
    this.priority = false,
    this.blur = false,
  });
  final Drama drama;
  final AppRepository repository;
  final Widget placeholder;
  final bool priority;

  /// 模糊封面：只模糊已載入的海報圖片本身；載入中底色、
  /// 無海報標題備援圖與重試按鈕維持清晰可操作。
  final bool blur;

  /// Confirmed no-poster verdicts, matched on the error strings
  /// the native core and the display-layer placeholder backstop
  /// actually produce. The repair chain has already run by the
  /// time one of these surfaces (provider detail plus external
  /// catalogues all missed), so an automatic retry would only
  /// re-run that whole chain and flash the title card between
  /// attempts: settle on the title artwork immediately, with no
  /// retry button. Generic repair-miss strings
  /// （沒有找到可驗證的備用海報 and friends) are deliberately
  /// absent: they ride along in the joined error even when the
  /// primary poster failed transiently (CDN timeout/5xx/
  /// cooldown), and classifying on them would turn a recoverable
  /// poster into a permanent title card. The primary-poster
  /// markers below are what distinguish the two.
  /// Works proven to have no poster anywhere, known before any
  /// fetch (Chen 2026-12-27): 努努影院《戀愛方程式》《諸神之戰3》
  /// 《讓我來告訴你》are unreleased (site year 2030), the site
  /// serves only its 806B placeholder icon, and detail plus
  /// every external catalogue already missed — Chen directed
  /// skipping the official image entirely and presenting the
  /// title poster directly on load, cold start included.
  ///
  /// Identification is source + exact normalized title because
  /// nothing else can identify them before a fetch: their
  /// cover URLs are ordinary per-work numeric paths
  /// (`/nnimg2/<id>.jpg`, detail `/nnimg/<id>.jpg`) with no
  /// placeholder marker — the placeholder is only recognizable
  /// from its bytes, and fetching those bytes (then running
  /// the repair chain) is exactly the slow path being skipped.
  /// A generic placeholder-URL rule must NOT skip the fetch:
  /// for other works a placeholder/logo catalog URL is what
  /// the detail/external repair chain exists to replace with a
  /// real poster. The generic fast paths remain the session
  /// verdict set below and the native persisted 18h verdict;
  /// this registry is only for works already proven posterless
  /// end to end. Mirrors nativeKnownNoPosterWork in the Go
  /// core, which answers the same works with the no-poster
  /// sentinel before any network/repair work. If a real poster
  /// ever appears, removing the title here (and in Go) is the
  /// way back; there is deliberately no retry button.
  static bool isKnownNoPosterWork(Drama drama) {
    if (drama.source != 'nunuyy') return false;
    return _knownNoPosterTitles.contains(_normalizeKnownTitle(drama.title)) ||
        _knownNoPosterTitles.contains(
          _normalizeKnownTitle(drama.originalTitle),
        );
  }

  static const _knownNoPosterTitles = {'戀愛方程式', '諸神之戰3', '讓我來告訴你'};

  /// Exact-title normalization for the registry above: the site
  /// serves simplified titles （诸神之战3) while the app displays
  /// traditional, and spacing/punctuation/fullwidth digits vary
  /// by surface. Only the characters in the registered titles
  /// are folded; anything else must match exactly, so a sequel
  /// or spinoff （戀愛方程式外傳） never matches.
  static String _normalizeKnownTitle(String value) {
    const fold = {
      '恋': '戀',
      '爱': '愛',
      '诸': '諸',
      '战': '戰',
      '让': '讓',
      '来': '來',
      '诉': '訴',
      '３': '3',
    };
    final buffer = StringBuffer();
    for (final character in uiTraditional(value).split('')) {
      final folded = fold[character] ?? character;
      if (RegExp(r'[\s.。．…·・\-—_]').hasMatch(folded)) continue;
      buffer.write(folded);
    }
    return buffer.toString();
  }

  static bool isNoPosterCoverError(Object? error) {
    if (error == null) return false;
    final message = error.toString();
    final lower = message.toLowerCase();
    return message.contains('佔位圖') ||
        lower.contains('placeholder') ||
        message.contains('HTTP 404') ||
        message.contains('HTTP 410') ||
        // Go core still phrases this with 片源； accept both so a
        // future 站源 rename there cannot break poster fallback.
        message.contains('片源尚未提供原始海報網址') ||
        message.contains('站源尚未提供原始海報網址') ||
        message.contains('站源未返回有效海報') ||
        message.contains('海報網址無效') ||
        message.contains('海報資料無效') ||
        message.contains('暫無可用海報');
  }

  @override
  State<CachedCoverImage> createState() => _CachedCoverImageState();
}

/// Coordinates poster downloads so background grids do not compete with
/// detail-page navigation and playback. Priority covers may still load while
/// background requests are paused.
typedef _CoverRequest = ({VoidCallback start, bool priority});

class CoverRequestScheduler {
  // Match the official app's six-way poster loading so the first visible
  // screen is not unnecessarily serialized on slower Android TV hardware.
  static const _limit = 12;
  static final Queue<_CoverRequest> _waiting = Queue<_CoverRequest>();
  static var _running = 0;
  static var _backgroundPauseCount = 0;

  static bool get backgroundPaused => _backgroundPauseCount > 0;

  static void pauseBackground() {
    _backgroundPauseCount++;
  }

  static void resumeBackground() {
    if (_backgroundPauseCount > 0) _backgroundPauseCount--;
    _drain();
  }

  static void add(VoidCallback start, {bool priority = false}) {
    _waiting.addLast((start: start, priority: priority));
    _drain();
  }

  static void remove(VoidCallback start) {
    if (_waiting.isEmpty) return;
    final retained = _waiting.where((entry) => entry.start != start).toList();
    _waiting
      ..clear()
      ..addAll(retained);
  }

  static bool _eligible(_CoverRequest entry) {
    // While playback/detail is active, only priority requests run;
    // ordinary background work stays queued until playback ends.
    if (_backgroundPauseCount > 0 && !entry.priority) return false;
    return _running < _limit;
  }

  static Future<String> run(Future<String> Function() request) async {
    try {
      return await request();
    } finally {
      _running--;
      _drain();
    }
  }

  static void _drain() {
    while (_waiting.isNotEmpty) {
      // FIFO among eligible entries.
      _CoverRequest? next;
      for (final entry in _waiting) {
        if (_eligible(entry)) {
          next = entry;
          break;
        }
      }
      if (next == null) return;
      _waiting.remove(next);
      _running++;
      next.start();
    }
  }
}

class _CachedCoverImageState extends State<CachedCoverImage> {
  // Last resolved poster path per drama, kept across widget remounts
  // (scrolling a grid back into view). The cover future always
  // resolves asynchronously, so without this every remount painted
  // the placeholder for at least a frame even for disk-cached
  // posters. A stale path whose file was cleared falls back to the
  // placeholder via errorBuilder while the fresh future resolves.
  static final Map<String, String> _lastCoverPaths = {};

  // Confirmed no-poster verdicts for this session, keyed by
  // drama id + cover URL. A remount (scroll back into view,
  // category/source switch) paints the title artwork at once
  // instead of re-entering the scheduler and re-running the
  // native repair chain for a poster already proven absent.
  // A changed cover URL is a different key and loads normally;
  // a manual retry or a metadata-driven retry clears the entry.
  static final Set<String> _noPosterKeys = {};

  String get _negativeKey =>
      '${widget.drama.stableId}\u0000${widget.drama.cover.trim()}';

  void _rememberNoPoster() {
    _noPosterKeys.remove(_negativeKey);
    _noPosterKeys.add(_negativeKey);
    if (_noPosterKeys.length > 512) {
      _noPosterKeys.remove(_noPosterKeys.first);
    }
  }

  // Keyed by work id (shared across categories) so switching
  // category keeps the already-resolved poster path instead of
  // repainting the placeholder. The audited restricted /
  // browser-imported sources key by work id + cover URL
  // instead (#2986/#2993, generalized 2026-12-22): the
  // previous poster's file must never paint while the
  // corrected/new-category poster loads. Jable keeps the
  // id-only key (device-verified normal).
  String get _lastCoverKey {
    final base = coverUrlKeyedSources.contains(widget.drama.source)
        ? '${widget.drama.stableId}\u0000${widget.drama.cover.trim()}'
        : widget.drama.stableId;
    return widget.drama.coverData.isEmpty
        ? base
        : '$base\u0000data:${widget.drama.coverDataKey}';
  }

  Future<String>? _file;
  Timer? _delay;
  int _coverRevision = 0;
  bool _coverFailed = false;
  bool _noPoster = false;
  bool _retryOnFailure = false;
  bool _retryQueued = false;
  String? _failedPath;
  int _autoRetries = 0;
  Timer? _autoRetryTimer;

  String get _dramaId => widget.drama.stableId;

  @override
  void initState() {
    super.initState();
    _coverRevision = widget.repository.catalogUpdates.coverRevision(_dramaId);
    widget.repository.catalogUpdates.addListener(_metadataChanged);
    _request();
  }

  void _request() {
    _cancelRequest();
    if (CachedCoverImage.isKnownNoPosterWork(widget.drama)) {
      // Proven posterless before any fetch (see
      // isKnownNoPosterWork): title artwork on the first
      // frame, no scheduler slot, no repository call, no
      // retry button. DramaCover normally does not mount this
      // widget at all for such works; this keeps a direct
      // CachedCoverImage mount equally fetch-free.
      _coverFailed = true;
      _noPoster = true;
      _file = null;
      return;
    }
    if (_noPosterKeys.contains(_negativeKey)) {
      // Proven no poster for this exact id + cover URL earlier
      // this session: title artwork immediately, no scheduler
      // slot and no repository call.
      _coverFailed = true;
      _noPoster = true;
      _file = null;
      return;
    }
    if (widget.repository.coverCached(widget.drama)) {
      // ignore(): a fast failure (e.g. the native no-poster
      // sentinel) can complete before FutureBuilder subscribes
      // on the next frame; without a handler attached now it
      // surfaces as an unhandled async error. FutureBuilder
      // still receives the error.
      _file = widget.repository.cover(widget.drama)..ignore();
      return;
    }
    _file = null;
    // Schedule uncached posters immediately. The request scheduler already
    // limits concurrent network/decode work, so a per-poster timer only adds
    // latency to the first visible row. The placeholder (icon +
    // title) paints first; the poster swaps in when it lands.
    _delay = Timer(
      Duration.zero,
      () => CoverRequestScheduler.add(_start, priority: widget.priority),
    );
  }

  void _start() {
    final drama = widget.drama;
    final file = CoverRequestScheduler.run(() => widget.repository.cover(drama))
      ..ignore();
    setState(() {
      _file = file;
    });
  }

  void _cancelRequest() {
    _delay?.cancel();
    _delay = null;
    CoverRequestScheduler.remove(_start);
  }

  @override
  void didUpdateWidget(covariant CachedCoverImage oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.repository != widget.repository) {
      oldWidget.repository.catalogUpdates.removeListener(_metadataChanged);
      widget.repository.catalogUpdates.addListener(_metadataChanged);
    }
    if (oldWidget.repository != widget.repository ||
        oldWidget.drama.stableId != widget.drama.stableId ||
        oldWidget.drama.cover != widget.drama.cover ||
        oldWidget.drama.coverDataKey != widget.drama.coverDataKey ||
        oldWidget.drama.source != widget.drama.source ||
        // A title correction flipping known-no-poster status
        // must settle/fetch accordingly even when id and cover
        // URL are unchanged.
        CachedCoverImage.isKnownNoPosterWork(oldWidget.drama) !=
            CachedCoverImage.isKnownNoPosterWork(widget.drama)) {
      _coverFailed = _noPoster = _retryOnFailure = false;
      _failedPath = null;
      _autoRetries = 0;
      _autoRetryTimer?.cancel();
      _autoRetryTimer = null;
      _coverRevision = widget.repository.catalogUpdates.coverRevision(_dramaId);
      _request();
    }
  }

  void _metadataChanged() {
    final revision = widget.repository.catalogUpdates.coverRevision(_dramaId);
    if (revision == _coverRevision) return;
    _coverRevision = revision;
    // A metadata update must not resurrect a fetch for a
    // known no-poster work; its title artwork is final.
    if (CachedCoverImage.isKnownNoPosterWork(widget.drama)) return;
    _retryOnFailure = true;
    if (_coverFailed) _queueRetry();
  }

  void _queueRetry() {
    if (_retryQueued || !_retryOnFailure) return;
    _retryQueued = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      _retryQueued = false;
      if (!mounted || !_retryOnFailure) return;
      _retryOnFailure = false;
      _retry(_failedPath, metadata: true);
    });
    WidgetsBinding.instance.ensureVisualUpdate();
  }

  @override
  void dispose() {
    _cancelRequest();
    _autoRetryTimer?.cancel();
    widget.repository.catalogUpdates.removeListener(_metadataChanged);
    super.dispose();
  }

  // Only the manual button forces: force bypasses every native
  // negative cache (failure cooldowns and the repair verdict),
  // so an automatic retry must never use it — that is what
  // re-ran the full repair chain three times for one absent
  // poster. Automatic and metadata-driven retries go through
  // the ordinary cached/cooldown path. A manual or
  // metadata-driven retry also clears the session no-poster
  // verdict for this id + cover URL; _coverFailed stays set
  // until a poster actually lands, so the title artwork holds
  // steady instead of flashing to the loading surface.
  Future<void> _retry(
    String? path, {
    bool manual = false,
    bool metadata = false,
  }) async {
    // Known no-poster works never fetch, not even on a manual
    // or metadata-driven retry (no button is offered for them;
    // this is the belt-and-braces guard).
    if (CachedCoverImage.isKnownNoPosterWork(widget.drama)) return;
    if (manual) {
      _autoRetries = 0;
      _noPoster = false;
    }
    if (manual || metadata) _noPosterKeys.remove(_negativeKey);
    _autoRetryTimer?.cancel();
    _autoRetryTimer = null;
    if (path != null) {
      await ResizeImage.resizeIfNeeded(
        440,
        null,
        FileImage(File(path)),
      ).evict();
    }
    if (mounted) {
      _cancelRequest();
      setState(() {
        _retryOnFailure = false;
        _failedPath = null;
        _file = widget.repository.cover(
          widget.repository.catalogUpdates.current(widget.drama),
          force: manual,
        )..ignore();
      });
    }
  }

  // A confirmed no-poster verdict never auto-retries (see
  // isNoPosterCoverError), and a native cooldown answer cannot
  // succeed on an immediate automatic retry either; only
  // transient failures auto-retry, and only the manual button
  // (force) can cut through a cooldown.
  bool _autoRetryable(Object? error) {
    if (CachedCoverImage.isNoPosterCoverError(error)) return false;
    final message = error?.toString() ?? '';
    return !message.contains('冷卻');
  }

  Widget _failed(String? path, [Object? error]) {
    _coverFailed = true;
    _failedPath = path;
    // A failed cover (e.g. rejected as a site placeholder) must
    // not keep painting its remembered file while a retry loads:
    // the confirmed-failure state is the title artwork below
    // (Chen 2026-12-26 white 努努影院 cards), held steady
    // across retries instead of flashing to the loading surface.
    _lastCoverPaths.remove(_lastCoverKey);
    final noPoster = CachedCoverImage.isNoPosterCoverError(error);
    if (noPoster) {
      // The whole repair chain already missed: settle on the
      // title artwork now, remember the verdict for remounts,
      // and offer no retry button — there is no poster to retry.
      _noPoster = true;
      _rememberNoPoster();
      _autoRetryTimer?.cancel();
      _autoRetryTimer = null;
    } else if (error != null) {
      _noPoster = false;
    }
    if (_retryOnFailure) _queueRetry();
    // Transient CDN failures recover on their own: retry twice
    // automatically (2s, then 5s) before leaving the manual button.
    if (!noPoster &&
        _autoRetryable(error) &&
        _autoRetries < 2 &&
        _autoRetryTimer == null) {
      final delay = _autoRetries == 0
          ? const Duration(seconds: 2)
          : const Duration(seconds: 5);
      _autoRetryTimer = Timer(delay, () {
        _autoRetryTimer = null;
        if (!mounted || !_coverFailed) return;
        _autoRetries++;
        unawaited(_retry(_failedPath));
      });
    }
    // The manual button appears only once automatic recovery is
    // done trying: never for a confirmed no-poster verdict,
    // never while an automatic/metadata retry is pending or
    // running, and for a cooldown answer (which automatic retry
    // cannot cut through) straight away.
    final showRetryButton =
        !noPoster &&
        !_noPoster &&
        !_retryOnFailure &&
        _autoRetryTimer == null &&
        (_autoRetries >= 2 || !_autoRetryable(error));
    final colors = Theme.of(context).colorScheme;
    // While an automatic/metadata retry is still pending the
    // poster is still loading: neutral surface, no title
    // artwork (Chen 2026-12-28). Title card is the final
    // state only (confirmed no-poster, or retries exhausted
    // with the manual retry button).
    final settled = noPoster || _noPoster || showRetryButton;
    return Stack(
      fit: StackFit.expand,
      children: [
        if (settled)
          widget.placeholder
        else
          const ColoredBox(
            key: ValueKey<String>('drama-cover-loading'),
            color: Color(0xFF1B2430),
          ),
        if (showRetryButton)
          Positioned(
            right: 4,
            top: 4,
            // Pointer/touch only: on TV the D-pad must move
            // between cards, never land on this small button.
            child: Focus(
              canRequestFocus: false,
              skipTraversal: true,
              descendantsAreFocusable: false,
              child: IconButton(
                tooltip: '重試海報',
                onPressed: () => _retry(path, manual: true),
                iconSize: 18,
                padding: const EdgeInsets.all(6),
                constraints: const BoxConstraints(minWidth: 32, minHeight: 32),
                style: IconButton.styleFrom(
                  backgroundColor: colors.surface.withValues(alpha: .72),
                ),
                icon: Icon(
                  Icons.refresh_rounded,
                  color: colors.onSurfaceVariant,
                ),
              ),
            ),
          ),
      ],
    );
  }

  /// Strong poster blur matching the reference toggle. The
  /// slight scale-up crops the filter's faded edges so the
  /// placeholder title art underneath never shows through.
  Widget _maybeBlur(Widget image) {
    if (!widget.blur) return image;
    return LayoutBuilder(
      builder: (context, constraints) {
        final width = constraints.maxWidth.isFinite
            ? constraints.maxWidth
            : 200.0;
        final sigma = (width * 0.085).clamp(12.0, 30.0);
        return ImageFiltered(
          key: const ValueKey<String>('drama-cover-blur'),
          imageFilter: ImageFilter.blur(sigmaX: sigma, sigmaY: sigma),
          child: Transform.scale(scale: 1.18, child: image),
        );
      },
    );
  }

  /// Decode at the displayed size (1.0.15 item 7): bucketed
  /// to 80px steps so similar card sizes share one decoded
  /// thumbnail in the image cache instead of every card
  /// decoding the fixed 440px (or original) bitmap.
  Widget _posterImage(
    String path, {
    required Widget Function(BuildContext, Object, StackTrace?) errorBuilder,
  }) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final displayWidth = constraints.maxWidth.isFinite
            ? constraints.maxWidth
            : 220.0;
        final dpr = MediaQuery.devicePixelRatioOf(context);
        final target = (displayWidth * dpr).clamp(160.0, 720.0);
        final bucket = (target / 80).ceil() * 80;
        return Image.file(
          File(path),
          fit: BoxFit.cover,
          alignment: coverAlignmentForSource(widget.drama.source),
          cacheWidth: bucket,
          gaplessPlayback: true,
          excludeFromSemantics: true,
          errorBuilder: errorBuilder,
        );
      },
    );
  }

  Widget _lastCoverOrPlaceholder() {
    final last = _lastCoverPaths[_lastCoverKey];
    if (last == null) {
      // Loading state is a neutral surface, not the big title
      // artwork: every card flashing its title then swapping to
      // the poster read as flicker (Chen 2026-12-26). Title art
      // is the confirmed-failure / no-poster state only.
      return const ColoredBox(
        key: ValueKey<String>('drama-cover-loading'),
        color: Color(0xFF1B2430),
      );
    }
    return _maybeBlur(
      _posterImage(
        last,
        errorBuilder: (_, error, stack) => const ColoredBox(
          key: ValueKey<String>('drama-cover-loading'),
          color: Color(0xFF1B2430),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) => _file == null
      // A session no-poster verdict (see _request) paints the
      // title artwork immediately; a first load still paints
      // the neutral surface so normal posters never flash it.
      ? (_noPoster ? widget.placeholder : _lastCoverOrPlaceholder())
      : FutureBuilder<String>(
          future: _file,
          builder: (context, snapshot) {
            if (snapshot.connectionState != ConnectionState.done) {
              // A retry is still loading: neutral surface,
              // never the title artwork (Chen 2026-12-28).
              return _noPoster ? widget.placeholder : _lastCoverOrPlaceholder();
            }
            if (snapshot.hasError || !snapshot.hasData) {
              return _failed(null, snapshot.error);
            }
            final path = snapshot.data!;
            // A landed poster clears every failure state,
            // including a session no-poster verdict for this
            // id + cover URL.
            _coverFailed = false;
            _noPoster = false;
            _autoRetries = 0;
            _autoRetryTimer?.cancel();
            _autoRetryTimer = null;
            _noPosterKeys.remove(_negativeKey);
            _lastCoverPaths.remove(_lastCoverKey);
            _lastCoverPaths[_lastCoverKey] = path;
            if (_lastCoverPaths.length > 512) {
              _lastCoverPaths.remove(_lastCoverPaths.keys.first);
            }
            return _maybeBlur(
              _posterImage(
                path,
                errorBuilder: (_, error, stack) => _failed(path),
              ),
            );
          },
        );
}

class DramaTile extends StatelessWidget {
  const DramaTile({
    super.key,
    required this.drama,
    required this.repository,
    required this.onTap,
    this.subtitle,
    this.focusNode,
    this.onFocus,
    this.actions,
    this.badge,
    this.statusBadge,
    this.selected,
    this.onMore,
    this.onLongPress,
    this.remotePadding = const EdgeInsets.all(4),
  });
  final Drama drama;
  final AppRepository repository;
  final VoidCallback onTap;
  final String? subtitle;
  final FocusNode? focusNode;
  final VoidCallback? onFocus;
  final Widget? actions;
  final String? badge;
  final String? statusBadge;
  final bool? selected;
  final VoidCallback? onMore;
  final VoidCallback? onLongPress;

  /// Padding around a TV focus target; can match custom poster grids.
  final EdgeInsets remotePadding;

  static double titleHeight(BuildContext context) =>
      MediaQuery.textScalerOf(context)
          .scale(AppLayout.isTelevision(context) ? 17 : 14) *
      2.6;

  static double subtitleHeight(BuildContext context) =>
      MediaQuery.textScalerOf(context)
          .scale(AppLayout.isTelevision(context) ? 14 : 12) *
      1.3;

  static double extentFor(BuildContext context, double width) =>
      (width * 1.5 + 13 + titleHeight(context) + subtitleHeight(context))
          .ceilToDouble();

  @override
  Widget build(BuildContext context) {
    final television = AppLayout.isTelevision(context);
    final content = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        AspectRatio(
          aspectRatio: 2 / 3,
          child: Stack(
            fit: StackFit.expand,
            children: [
              DramaCover(drama: drama, repository: repository),
              if (badge != null && badge!.isNotEmpty)
                Positioned(
                  left: 6,
                  right: 6,
                  bottom: drama.episodes > 0
                      ? 13 + MediaQuery.textScalerOf(context).scale(12) * 1.4
                      : 6,
                  child: DecoratedBox(
                    decoration: BoxDecoration(
                      color: Colors.black.withValues(alpha: .72),
                      borderRadius: BorderRadius.circular(6),
                    ),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 6,
                        vertical: 4,
                      ),
                      child: Text(
                        badge!,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          color: Colors.white,
                          fontSize: 12,
                        ),
                      ),
                    ),
                  ),
                ),
              if (statusBadge != null && statusBadge!.isNotEmpty)
                Positioned(
                  right: 6,
                  bottom: 6,
                  child: DecoratedBox(
                    decoration: BoxDecoration(
                      color: const Color(0xE61A1118),
                      borderRadius: BorderRadius.circular(7),
                      border: Border.all(color: const Color(0x66FFFFFF)),
                    ),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 8,
                        vertical: 5,
                      ),
                      child: Text(
                        statusBadge!,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          color: Colors.white,
                          fontSize: 11,
                          fontWeight: FontWeight.w700,
                          shadows: [
                            Shadow(color: Colors.black54, blurRadius: 4),
                          ],
                        ),
                      ),
                    ),
                  ),
                ),
              if (actions != null && selected == null)
                Positioned(top: 2, right: 2, child: actions!),
              if (selected != null)
                Positioned(
                  top: 6,
                  right: 6,
                  child: CircleAvatar(
                    radius: 16,
                    backgroundColor: selected!
                        ? Theme.of(context).colorScheme.primary
                        : Colors.black.withValues(alpha: .64),
                    child: Icon(
                      selected! ? Icons.check_rounded : Icons.circle_outlined,
                      size: 22,
                      color: selected!
                          ? Theme.of(context).colorScheme.onPrimary
                          : Colors.white,
                    ),
                  ),
                ),
            ],
          ),
        ),
        const SizedBox(height: 9),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 2),
          child: SizedBox(
            height: titleHeight(context),
            child: Text(
              uiTraditional(drama.title),
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                fontWeight: FontWeight.w600,
                height: 1.3,
                fontSize: television ? 17 : 14,
              ),
            ),
          ),
        ),
        const SizedBox(height: 4),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 2),
          child: SizedBox(
            height: subtitleHeight(context),
            child: Text(
              subtitle != null
                  ? uiTraditional(subtitle!)
                  : uiDramaCategory(drama.source, drama.category),
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                fontSize: television ? 14 : 12,
                height: 1.3,
                color: Theme.of(context).colorScheme.onSurfaceVariant,
              ),
            ),
          ),
        ),
      ],
    );
    if (television) {
      return CallbackShortcuts(
        bindings: {
          if (onMore != null)
            const SingleActivator(LogicalKeyboardKey.contextMenu): onMore!,
        },
        child: RemoteTarget(
          focusNode: focusNode,
          onFocus: onFocus,
          // RemoteGrid already computes visibility and scroll offsets on D-pad
          // movement; avoid a competing ensureVisible animation per focus hop.
          ensureVisibleOnFocus: focusNode == null,
          onPressed: onTap,
          onLongPress: onLongPress ?? onMore,
          selected: selected ?? false,
          label:
              '${uiTraditional(drama.title)}，${drama.episodes}集${badge == null ? '' : '，$badge'}',
          padding: remotePadding,
          child: content,
        ),
      );
    }
    return Semantics(
      button: true,
      selected: selected,
      label: '${uiTraditional(drama.title)}，${drama.episodes}集',
      child: InkWell(
        onTap: onTap,
        onLongPress: onLongPress ?? onMore,
        onSecondaryTap: onMore,
        borderRadius: BorderRadius.circular(14),
        child: content,
      ),
    );
  }
}

class StatusPanel extends StatelessWidget {
  const StatusPanel({
    super.key,
    required this.title,
    this.message = '',
    this.onRetry,
    this.icon = Icons.movie_filter_outlined,
    this.action = '重試',
    this.secondaryAction,
  });
  final String title;
  final String message;
  final VoidCallback? onRetry;
  final IconData icon;
  final String action;
  final Widget? secondaryAction;
  @override
  Widget build(BuildContext context) => Center(
    child: SingleChildScrollView(
      padding: const EdgeInsets.all(28),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(icon, size: 56, color: Theme.of(context).colorScheme.primary),
          const SizedBox(height: 20),
          Text(
            uiTraditional(title),
            textAlign: TextAlign.center,
            style: Theme.of(context).textTheme.titleLarge,
          ),
          if (message.isNotEmpty) ...[
            const SizedBox(height: 12),
            Text(
              uiTraditional(message),
              textAlign: TextAlign.center,
              style: TextStyle(
                color: Theme.of(context).colorScheme.onSurfaceVariant,
              ),
            ),
          ],
          if (onRetry != null) ...[
            const SizedBox(height: 24),
            FilledButton.icon(
              autofocus: AppLayout.isTelevision(context),
              onPressed: onRetry,
              icon: const Icon(Icons.refresh_rounded),
              label: Text(uiTraditional(action)),
            ),
          ],
          if (secondaryAction != null) ...[
            const SizedBox(height: 8),
            secondaryAction!,
          ],
        ],
      ),
    ),
  );
}

SliverGridDelegate dramaGridDelegate(
  BuildContext context,
  double width, {
  double? columnWidth,
}) {
  final formFactor = AppLayout.formFactorOf(context);
  // Columns come from the shared all-source rule
  // (posterColumnsForWidth); only spacing varies by form factor.
  // [columnWidth] is the catalog area width before grid padding:
  // the home catalog counts columns from that full width, while
  // verification/recommendation/saved grids hand over the padded
  // grid width, which dropped them one column at the Windows
  // default window size (Chen 2027-01-01: verification sources
  // 4 across, other sources 5). Count from the same basis
  // everywhere; [width] still sizes the tiles.
  final columns = posterColumnsForWidth(formFactor, columnWidth ?? width);
  final (spacing, mainSpacing) = switch (formFactor) {
    FormFactor.phone => (10.0, 22.0),
    FormFactor.pad => (18.0, 22.0),
    FormFactor.window => (18.0, 24.0),
    FormFactor.television => (20.0, 24.0),
  };
  final tileWidth = (width - (columns - 1) * spacing) / columns;
  return SliverGridDelegateWithFixedCrossAxisCount(
    crossAxisCount: columns,
    mainAxisSpacing: mainSpacing,
    crossAxisSpacing: spacing,
    mainAxisExtent: DramaTile.extentFor(context, tileWidth),
  );
}

String formatPosition(double seconds) {
  final value = seconds.isFinite ? seconds.toInt().clamp(0, 999999) : 0;
  return '${value ~/ 60}:${(value % 60).toString().padLeft(2, '0')}';
}

/// Bottom-centred D-TV branded message used by the TV exit prompt and settings.
void showDtvToast(
  BuildContext context,
  String message, {
  Duration duration = const Duration(seconds: 2),
}) {
  final messenger = ScaffoldMessenger.maybeOf(context);
  if (messenger == null) return;
  final width = ((MediaQuery.maybeOf(context)?.size.width ?? 320).toDouble())
      .clamp(260.0, 320.0)
      .toDouble();
  messenger
    ..hideCurrentSnackBar()
    ..showSnackBar(
      SnackBar(
        key: const ValueKey<String>('dtv-brand-toast'),
        behavior: SnackBarBehavior.floating,
        width: width,
        duration: duration,
        backgroundColor: const Color(0xEE171920),
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(14),
          side: const BorderSide(color: Color(0x44FFFFFF)),
        ),
        content: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            const DtvBrandMark(
              key: ValueKey<String>('dtv-brand-mark'),
              size: 22,
            ),
            const SizedBox(width: 10),
            Flexible(
              child: Text(
                message,
                maxLines: 1,
                softWrap: false,
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(
                  color: Colors.white,
                  fontSize: 15,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ),
          ],
        ),
      ),
    );
}

class DtvBrandMark extends StatelessWidget {
  const DtvBrandMark({super.key, this.size = 48});

  final double size;

  @override
  Widget build(BuildContext context) => SizedBox(
    width: size,
    height: size,
    child: CustomPaint(painter: const _DtvBrandMarkPainter()),
  );
}

class _DtvBrandMarkPainter extends CustomPainter {
  const _DtvBrandMarkPainter();

  @override
  void paint(Canvas canvas, Size size) {
    final side = size.width < size.height ? size.width : size.height;
    final dx = (size.width - side) / 2;
    final dy = (size.height - side) / 2;
    canvas.save();
    canvas.translate(dx, dy);
    final rect = Offset.zero & Size(side, side);

    final outer = Path()
      ..moveTo(side * .18, side * .10)
      ..lineTo(side * .50, side * .10)
      ..cubicTo(
        side * .81,
        side * .10,
        side * .92,
        side * .30,
        side * .92,
        side * .50,
      )
      ..cubicTo(
        side * .92,
        side * .70,
        side * .81,
        side * .90,
        side * .50,
        side * .90,
      )
      ..lineTo(side * .18, side * .90)
      ..cubicTo(
        side * .14,
        side * .90,
        side * .12,
        side * .87,
        side * .12,
        side * .82,
      )
      ..lineTo(side * .12, side * .18)
      ..cubicTo(
        side * .12,
        side * .13,
        side * .14,
        side * .10,
        side * .18,
        side * .10,
      )
      ..close();

    canvas.saveLayer(rect, Paint());
    canvas.drawPath(
      outer,
      Paint()
        ..color = const Color(0xAA127BC9)
        ..maskFilter = MaskFilter.blur(BlurStyle.normal, side * .035),
    );
    canvas.drawPath(
      outer,
      Paint()
        ..shader = const LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [
            Color(0xFFFFFFFF),
            Color(0xFFE0EAF2),
            Color(0xFF718CA4),
            Color(0xFFB5CDE0),
            Color(0xFFF8FBFF),
          ],
          stops: [0.0, .22, .52, .76, 1.0],
        ).createShader(rect),
    );

    final inner = Path()
      ..moveTo(side * .34, side * .27)
      ..lineTo(side * .49, side * .27)
      ..cubicTo(
        side * .65,
        side * .27,
        side * .72,
        side * .38,
        side * .72,
        side * .50,
      )
      ..cubicTo(
        side * .72,
        side * .63,
        side * .65,
        side * .73,
        side * .49,
        side * .73,
      )
      ..lineTo(side * .34, side * .73)
      ..close();
    canvas.drawPath(inner, Paint()..blendMode = BlendMode.clear);

    final bevel = Path()
      ..moveTo(side * .19, side * .13)
      ..lineTo(side * .49, side * .13)
      ..cubicTo(
        side * .68,
        side * .13,
        side * .79,
        side * .20,
        side * .85,
        side * .33,
      );
    canvas.drawPath(
      bevel,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = side * .018
        ..strokeCap = StrokeCap.round
        ..color = Colors.white.withValues(alpha: .68),
    );

    final play = Path()
      ..moveTo(side * .42, side * .38)
      ..lineTo(side * .42, side * .62)
      ..lineTo(side * .62, side * .50)
      ..close();
    canvas.drawPath(
      play,
      Paint()
        ..color = const Color(0xCC087EFF)
        ..maskFilter = MaskFilter.blur(BlurStyle.normal, side * .025),
    );
    canvas.drawPath(
      play,
      Paint()
        ..shader = const LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [Color(0xFF53F3FF), Color(0xFF00CFFF), Color(0xFF2787FF)],
        ).createShader(rect),
    );
    final playHighlight = Path()
      ..moveTo(side * .435, side * .395)
      ..lineTo(side * .435, side * .51)
      ..lineTo(side * .535, side * .45);
    canvas.drawPath(
      playHighlight,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = side * .012
        ..strokeCap = StrokeCap.round
        ..color = Colors.white.withValues(alpha: .62),
    );
    canvas.restore();
    canvas.restore();
  }

  @override
  bool shouldRepaint(covariant _DtvBrandMarkPainter oldDelegate) => false;
}
