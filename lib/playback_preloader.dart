import 'dart:async';

import 'package:flutter/foundation.dart';

import 'core_bridge.dart';
import 'diary_service.dart';
import 'models.dart';

class PlaybackPreloader extends ChangeNotifier {
  PlaybackPreloader(
    this.repository, {
    DateTime Function()? now,
    this.detailPage = false,
    this.prepareDelay = const Duration(milliseconds: 600),
  }) : _now = now ?? DateTime.now;

  // Schedule within the useful lifetime of signed media URLs. Only use spare
  // bandwidth after the current episode has begun and has enough buffer.
  static bool shouldPrepareNext({
    required Duration duration,
    required Duration position,
    required Duration bufferedUntil,
    double rate = 1,
  }) {
    if (duration <= Duration.zero ||
        position < const Duration(milliseconds: 500) ||
        position >= duration) return false;
    final remainingMs = (duration - position).inMilliseconds;
    final speed = rate.isFinite && rate > 0 ? rate.clamp(0.25, 4.0) : 1.0;
    if (remainingMs / speed > 20000) return false;
    final bufferedMs = (bufferedUntil - position).inMilliseconds;
    // Near the end of a fully buffered episode, an eight-second fixed
    // threshold is impossible. Allow the final half-second rounding margin.
    final requiredMs = (remainingMs - 500).clamp(0, (8000 * speed).round());
    return bufferedMs >= requiredMs;
  }

  final AppRepository repository;
  // Detail-page warming is speculative; next-episode warming after verified
  // playback is a separate policy.
  final bool detailPage;
  final Duration prepareDelay;
  final DateTime Function() _now;
  PlaybackPlan? _ready;
  String? _identity;
  Timer? _delay;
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
    final unavailable =
        detailPage &&
            (drama.source == 'hongguo' || drama.source == 'hongguo-js')
        ? 'foreground_playback_required'
        : repository.preloadUnavailableReason(drama);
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
    _delay = Timer(prepareDelay, () async {
      _delay = null;
      loading = true;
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
        if (!_closed && ticket == _generation) {
          loading = false;
          notifyListeners();
        }
      }
    });
    notifyListeners();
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
    final identityMatches =
        _identity == _key(drama, episode, quality, online);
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
