import 'dart:async';

import 'package:flutter/foundation.dart';

import 'core_bridge.dart';
import 'diary_service.dart';
import 'models.dart';

class PlaybackPreloader extends ChangeNotifier {
  PlaybackPreloader(
    this.repository, {
    DateTime Function()? now,
    this.prepareDelay = const Duration(milliseconds: 600),
  }) : _now = now ?? DateTime.now;

  // Schedule within the useful lifetime of signed media URLs. Only use spare
  // bandwidth after the current episode has begun and has enough buffer.
  // Phase 12 measurement: a preload resolve takes roughly 1.5-4.3s, so the
  // final 30 seconds (was 20) also covers a manual next-episode tap shortly
  // before the end; the buffer gate below still protects current playback,
  // and the prepared plan is capped at two minutes / its own expiry.
  static bool shouldPrepareNext({
    required Duration duration,
    required Duration position,
    required Duration bufferedUntil,
    double rate = 1,
  }) {
    if (duration <= Duration.zero ||
        position < const Duration(milliseconds: 500) ||
        position >= duration)
      return false;
    final remainingMs = (duration - position).inMilliseconds;
    final speed = rate.isFinite && rate > 0 ? rate.clamp(0.25, 4.0) : 1.0;
    if (remainingMs / speed > 30000) return false;
    final bufferedMs = (bufferedUntil - position).inMilliseconds;
    // Near the end of a fully buffered episode, an eight-second fixed
    // threshold is impossible. Allow the final half-second rounding margin.
    final requiredMs = (remainingMs - 500).clamp(0, (8000 * speed).round());
    return bufferedMs >= requiredMs;
  }

  final AppRepository repository;
  final Duration prepareDelay;
  final DateTime Function() _now;
  PlaybackPlan? _ready;
  String? _identity;
  Timer? _delay;
  Future<void>? _inFlight;
  // Arguments of the scheduled (delay-pending) prepare, so a play tap can
  // promote it to an immediate resolve and join it instead of cancelling
  // it and starting a competing foreground resolve.
  (Drama, Episode, int, bool)? _pending;
  DateTime? _loadStartedAt;
  DateTime _expires = DateTime(2000), _retryAt = DateTime(2000);
  int _readyResolveMs = 0;
  int _lastTakeResolveMs = 0;
  int get lastTakeResolveMs => _lastTakeResolveMs;
  int _generation = 0;
  bool _closed = false, loading = false;
  String error = '';
  String? _unavailableReason;
  void _release(PlaybackPlan plan) {
    if (plan.session.isEmpty) return;
    unawaited(repository.release(plan.session).catchError((Object _) {}));
  }

  String get status {
    if (_ready != null && _now().isBefore(_expires)) {
      final bytes = _ready!.prefetchedBytes;
      return _ready!.local
          ? '下一集已下載'
          : bytes > 0
          ? '下一集已準備 · 預取 ${(bytes / 1024).ceil()} KB'
          : '下一集播放網址已準備';
    }
    if (loading || _delay != null) return '正在準備下一集';
    return error.isNotEmpty ? '下一集預載入暫不可用，切換集數時會重新取得' : '播放後段會提前準備下一集';
  }

  String _key(Drama drama, Episode episode, int quality, bool online) =>
      '${drama.id}\u0000${episode.number}\u0000$quality\u0000$online';

  void prepare(
    Drama drama,
    Episode episode, {
    int quality = 0,
    bool online = false,
  }) {
    if (_closed) return;
    final identity = _key(drama, episode, quality, online);
    // Phase 12: Hongguo detail-page warming is enabled like every other
    // source. Its play resolve measured 2.2-4.2s locally, the prepared plan
    // keeps the same two-minute/expiry cap and release-on-clear lifetime as
    // next-episode warming, and a failed speculative resolve only records
    // the retry backoff below; foreground playback resolves as before.
    final unavailable = repository.preloadUnavailableReason(drama);
    if (unavailable != null) {
      if (_identity != identity || _unavailableReason != unavailable) {
        clear();
        _identity = identity;
        _unavailableReason = unavailable;
        DiaryService.add(
          '[NextEpisodePreload] skipped source=${drama.source} dramaId=${drama.id} episode=${episode.number} reason=$unavailable',
        );
        notifyListeners();
      }
      return;
    }
    if (_unavailableReason != null) clear();
    if (_identity != identity) {
      clear();
      _identity = identity;
    }
    if (_ready != null && !_now().isBefore(_expires)) {
      final expired = _ready!;
      _ready = null;
      _release(expired);
    }
    if (_ready != null ||
        loading ||
        _delay != null ||
        _now().isBefore(_retryAt)) {
      return;
    }
    final ticket = _generation;
    DiaryService.add(
      '[NextEpisodePreload] scheduled source=${drama.source} dramaId=${drama.id} episode=${episode.number} quality=$quality online=$online delayMs=${prepareDelay.inMilliseconds}',
    );
    _pending = (drama, episode, quality, online);
    _delay = Timer(prepareDelay, () {
      _delay = null;
      _pending = null;
      _inFlight = _run(drama, episode, quality, online, ticket);
    });
    notifyListeners();
  }

  Future<void> _run(
    Drama drama,
    Episode episode,
    int quality,
    bool online,
    int ticket,
  ) async {
    loading = true;
    _loadStartedAt = _now();
    notifyListeners();
    final preloadClock = Stopwatch()..start();
    DiaryService.add(
      '[NextEpisodePreload] start source=${drama.source} dramaId=${drama.id} episode=${episode.number} quality=$quality online=$online',
    );
    try {
      final plan = await repository.preload(
        drama,
        episode,
        quality: quality,
        online: online,
      );
      if (_closed || ticket != _generation) {
        DiaryService.add(
          '[NextEpisodePreload] cancelled source=${drama.source} dramaId=${drama.id} episode=${episode.number} elapsedMs=${preloadClock.elapsedMilliseconds}',
        );
        if (plan != null) _release(plan);
        return;
      }
      if (plan == null || plan.url.trim().isEmpty) {
        if (plan != null) _release(plan);
        throw AppFailure('未取得預載入結果');
      }
      if (plan.fullEpisodeUnverified) {
        _release(plan);
        throw AppFailure('公開影片尚未確認為完整正片，不進行預載');
      }
      var expires = _now().add(const Duration(minutes: 2));
      if (plan.expiresAt > 0) {
        final authorizationExpiry = DateTime.fromMillisecondsSinceEpoch(
          plan.expiresAt,
        ).subtract(const Duration(seconds: 5));
        if (authorizationExpiry.isBefore(expires)) {
          expires = authorizationExpiry;
        }
      }
      if (!expires.isAfter(_now())) {
        _release(plan);
        throw AppFailure('下一集播放憑證即將過期');
      }
      _ready = plan;
      _readyResolveMs = preloadClock.elapsedMilliseconds;
      _expires = expires;
      error = '';
      DiaryService.add(
        '[NextEpisodePreload] complete source=${drama.source} dramaId=${drama.id} episode=${episode.number} elapsedMs=$_readyResolveMs bytes=${plan.prefetchedBytes} local=${plan.local} expiresInMs=${expires.difference(_now()).inMilliseconds}',
      );
    } catch (failure) {
      if (_closed || ticket != _generation) return;
      error = failure.toString();
      _retryAt = _now().add(const Duration(seconds: 30));
      DiaryService.add(
        '[NextEpisodePreload] failed source=${drama.source} dramaId=${drama.id} episode=${episode.number} elapsedMs=${preloadClock.elapsedMilliseconds} errorType=${failure.runtimeType} retryAfterSeconds=30',
      );
    } finally {
      if (ticket == _generation) {
        _inFlight = null;
        _loadStartedAt = null;
      }
      if (!_closed && ticket == _generation) {
        loading = false;
        notifyListeners();
      }
    }
  }

  /// Like [take], but a play tap for the same episode always joins the
  /// detail/next-episode warming resolve instead of starting a duplicate
  /// foreground resolve that competes with it (Chen 2026-12-25: tapping
  /// play immediately after the poster intermittently failed or spun,
  /// while waiting a moment played fast). A still-scheduled prepare is
  /// promoted to run now; a warming resolve that already failed (or fails
  /// while joined) is retried once automatically before giving up to the
  /// foreground path, so the failure is not shown to the user. The join
  /// wait is capped so a hung preload still falls back.
  Future<PlaybackPlan?> takeWhenReady(
    Drama drama,
    Episode episode, {
    int quality = 0,
    bool online = false,
    Duration maxWait = const Duration(seconds: 12),
  }) async {
    final ready = take(drama, episode, quality: quality, online: online);
    if (ready != null) return ready;
    if (_closed || _identity != _key(drama, episode, quality, online)) {
      return null;
    }
    // One automatic retry: either the warming already failed before the
    // tap, or it fails while joined below.
    var retried = false;
    while (true) {
      if (_delay != null && _pending != null) {
        _delay!.cancel();
        _delay = null;
        final (d, e, q, o) = _pending!;
        _pending = null;
        DiaryService.add(
          '[NextEpisodePreload] promote source=${drama.source} dramaId=${drama.id} episode=${episode.number}',
        );
        _inFlight = _run(d, e, q, o, _generation);
      } else if (_inFlight == null) {
        if (error.isEmpty || retried || error.contains('尚未確認為完整正片')) return null;
        retried = true;
        _retryAt = DateTime(2000);
        DiaryService.add(
          '[NextEpisodePreload] retry source=${drama.source} dramaId=${drama.id} episode=${episode.number} reason=join_failed_warming',
        );
        _inFlight = _run(drama, episode, quality, online, _generation);
      }
      final inFlight = _inFlight!;
      final startedAt = _loadStartedAt ?? _now();
      final elapsed = _now().difference(startedAt);
      DiaryService.add(
        '[NextEpisodePreload] join source=${drama.source} dramaId=${drama.id} episode=${episode.number} elapsedMs=${elapsed.inMilliseconds} maxWaitMs=${maxWait.inMilliseconds}',
      );
      try {
        await inFlight.timeout(maxWait);
      } on TimeoutException {
        DiaryService.add(
          '[NextEpisodePreload] join timeout source=${drama.source} dramaId=${drama.id} episode=${episode.number}',
        );
        return null;
      }
      if (_closed) return null;
      final plan = take(drama, episode, quality: quality, online: online);
      if (plan != null) return plan;
      if (_identity != _key(drama, episode, quality, online)) return null;
      // Joined warming failed: loop retries it once (error branch above).
      if (retried || error.isEmpty || error.contains('尚未確認為完整正片')) return null;
    }
  }

  PlaybackPlan? take(
    Drama drama,
    Episode episode, {
    int quality = 0,
    bool online = false,
  }) {
    final hasIdentity = _identity != null;
    if (!hasIdentity) {
      _lastTakeResolveMs = 0;
      DiaryService.add(
        '[NextEpisodePreload] take hit=false source=${drama.source} dramaId=${drama.id} episode=${episode.number} quality=$quality reason=not_prepared preloadResolveMs=0',
      );
      clear();
      return null;
    }
    final identityMatches = _identity == _key(drama, episode, quality, online);
    if (!identityMatches) {
      _lastTakeResolveMs = 0;
      DiaryService.add(
        '[NextEpisodePreload] take hit=false source=${drama.source} dramaId=${drama.id} episode=${episode.number} quality=$quality reason=identity_mismatch preloadResolveMs=0',
      );
      clear();
      return null;
    }

    // A take can race the 600 ms scheduling delay or the asynchronous
    // resolver. Do not clear the identity or cancel the in-flight preload:
    // playback will call take again when the session is actually needed.
    final ready = _ready;
    if (ready == null) {
      final reason = loading || _delay != null
          ? 'still_loading'
          : error.isNotEmpty
          ? 'preload_failed'
          : 'not_ready';
      _lastTakeResolveMs = 0;
      DiaryService.add(
        '[NextEpisodePreload] take hit=false source=${drama.source} dramaId=${drama.id} episode=${episode.number} quality=$quality reason=$reason preloadResolveMs=0',
      );
      return null;
    }

    if (!_now().isBefore(_expires)) {
      _lastTakeResolveMs = 0;
      _ready = null;
      _readyResolveMs = 0;
      _release(ready);
      DiaryService.add(
        '[NextEpisodePreload] take hit=false source=${drama.source} dramaId=${drama.id} episode=${episode.number} quality=$quality reason=expired preloadResolveMs=0',
      );
      // Keep the same playback identity after releasing an expired session.
      // The playback layer may immediately call take() again for the same
      // episode; that must report not_ready, not a false identity_mismatch.
      return null;
    }

    _ready = null;
    _lastTakeResolveMs = _readyResolveMs;
    DiaryService.add(
      '[NextEpisodePreload] take hit=true source=${drama.source} dramaId=${drama.id} episode=${episode.number} quality=$quality reason=ready preloadResolveMs=$_readyResolveMs',
    );
    clear();
    return ready;
  }

  void pause() {
    final changed = loading || _delay != null;
    _generation++;
    _delay?.cancel();
    _delay = null;
    _pending = null;
    _inFlight = null;
    _loadStartedAt = null;
    if (loading) {
      unawaited(repository.cancelPreload().catchError((Object _) {}));
    }
    loading = false;
    if (changed && !_closed) notifyListeners();
  }

  void clear() {
    pause();
    final old = _ready;
    _ready = null;
    _readyResolveMs = 0;
    _identity = null;
    _unavailableReason = null;
    _retryAt = DateTime(2000);
    error = '';
    if (old != null) _release(old);
    if (!_closed) notifyListeners();
  }

  @override
  void dispose() {
    _closed = true;
    clear();
    super.dispose();
  }
}
