import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:media_kit/media_kit.dart';

import 'models.dart';
import 'playback_preferences.dart';
import 'video_enhancement.dart';
import 'video_enhancement_preferences.dart';
import 'video_enhancement_settings.dart';
import 'episode_browser.dart';
import 'remote_widgets.dart';
import 'widgets.dart';
import 'diary_service.dart';
import 'television_playback_info.dart';
import 'contained_slider.dart';
import 'playback_controls_visibility.dart';
import 'playback_buffering_indicator.dart';
import 'player_interactions.dart';

class TelevisionControls extends StatefulWidget {
  const TelevisionControls({
    super.key,
    required this.player,
    required this.interactions,
    required this.title,
    required this.enabled,
    required this.showOnPlaybackReady,
    required this.onTogglePlayback,
    required this.onSeek,
    required this.onPrevious,
    required this.onNext,
    required this.onEpisodes,
    required this.onSettings,
    required this.onBack,
    this.onPush,
    this.pushBlocked = false,
    this.enhancement,
    this.playbackGeneration = 0,
    this.showClock = true,
  });
  final Player player;
  final PlayerInteractions interactions;
  final String title;
  final bool enabled;
  final bool showOnPlaybackReady;
  final VoidCallback onTogglePlayback;
  final Future<void> Function(Duration) onSeek;
  final VoidCallback? onPrevious;
  final VoidCallback? onNext;
  final Future<void> Function() onEpisodes;
  final Future<void> Function() onSettings;
  final VoidCallback onBack;

  /// Cast entry (remote-focusable). For encrypted titles it is
  /// labelled 不可投屏 and tapping explains why; otherwise it opens
  /// the same device picker as the touch controls.
  final Future<void> Function()? onPush;
  final bool pushBlocked;
  final VideoEnhancementController? enhancement;
  final int playbackGeneration;
  final bool showClock;

  @override
  State<TelevisionControls> createState() => TelevisionControlsState();
}

class TelevisionControlsState extends State<TelevisionControls> {
  final _surface = FocusNode(debugLabel: 'tv-player-surface');
  final _exit = FocusNode(debugLabel: 'tv-player-exit');
  final _play = FocusNode(debugLabel: 'tv-player-play');
  final _episodes = FocusNode(debugLabel: 'tv-player-episodes');
  final _diary = FocusNode(debugLabel: 'tv-player-diary');
  final _settings = FocusNode(debugLabel: 'tv-player-settings');
  final _push = FocusNode(debugLabel: 'tv-player-push');
  final _progress = FocusNode(debugLabel: 'tv-player-progress');
  final _subscriptions = <StreamSubscription<dynamic>>[];
  Timer? _hideTimer;
  Timer? _seekTimer;
  Timer? _infoTimer;
  DateTime _clockNow = DateTime.now();
  bool _visible = true;
  bool _panelOpen = false;
  bool _seekHint = false;
  double? _seekPreview;
  final PlaybackControlsVisibility _controlsVisibility = PlaybackControlsVisibility();

  @override
  void initState() {
    super.initState();
    widget.interactions.addListener(_interactionChanged);
    _visible = widget.showOnPlaybackReady;
    _controlsVisibility.synchronize(
      generation: widget.playbackGeneration,
      showOnPlaybackReady: widget.showOnPlaybackReady,
    );
    void refreshProgressIfVisible() {
      if (!mounted) return;
      final allowed = playbackProgressRefreshAllowed(
        controlsVisible: _visible,
        buffering: widget.player.state.buffering,
        transientSeekHint: _seekHint,
      );
      if (allowed) setState(() {});
    }

    _subscriptions.add(widget.player.stream.position.listen((_) {
      refreshProgressIfVisible();
    }));
    _subscriptions.add(widget.player.stream.duration.listen((_) {
      refreshProgressIfVisible();
    }));
    _subscriptions.add(widget.player.stream.buffer.listen((_) {
      refreshProgressIfVisible();
    }));
    _subscriptions.add(widget.player.stream.buffering.listen((_) {
      refreshProgressIfVisible();
    }));
    _subscriptions.add(
      widget.player.stream.playing.listen((playing) {
        if (!mounted || !widget.enabled || _panelOpen) return;
        if (playing) {
          // Do not treat a brief "playing" event as proof that a replacement
          // route has stabilized; broken URLs can fail immediately afterward.
          _scheduleHide();
        } else if (!_controlsVisibility.suppressAutomaticReveal) {
          _show();
        }
      }),
    );
    if (widget.enabled) {
      if (widget.showOnPlaybackReady) {
        _show();
      } else {
        _visible = false;
        _focus(_surface);
      }
    }
    _syncInfoTimer();
  }

  @override
  void didUpdateWidget(covariant TelevisionControls oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.interactions != oldWidget.interactions) {
      oldWidget.interactions.removeListener(_interactionChanged);
      widget.interactions.addListener(_interactionChanged);
    }
    final playbackChanged =
        widget.playbackGeneration != oldWidget.playbackGeneration;
    final readinessChanged =
        widget.showOnPlaybackReady != oldWidget.showOnPlaybackReady;
    _controlsVisibility.synchronize(
      generation: widget.playbackGeneration,
      showOnPlaybackReady: widget.showOnPlaybackReady,
    );
    if (playbackChanged || readinessChanged) {
      if (_controlsVisibility.suppressAutomaticReveal) {
        _visible = false;
        _hideTimer?.cancel();
      } else if (widget.enabled) {
        _show();
      }
    }
    if (widget.enabled && !oldWidget.enabled) {
      if (_controlsVisibility.suppressAutomaticReveal) {
        _visible = false;
        _hideTimer?.cancel();
        _focus(_surface);
      } else {
        _show();
      }
    } else if (!widget.enabled) {
      _hideTimer?.cancel();
      if (_visible) _visible = false;
    }
    if (widget.showClock != oldWidget.showClock) {
      _syncInfoTimer();
      if (_visible) _refreshPlaybackClock();
    }
  }

  void _interactionChanged() {
    if (mounted) setState(() {});
  }

  void _syncInfoTimer() {
    if (!widget.showClock) {
      _infoTimer?.cancel();
      _infoTimer = null;
      return;
    }
    if (_infoTimer != null) return;
    _refreshPlaybackClock();
    _infoTimer = Timer.periodic(
      const Duration(seconds: 1),
      (_) => _refreshPlaybackClock(),
    );
  }

  void _refreshPlaybackClock() {
    if (!mounted || !widget.enabled || !_visible) return;
    setState(() => _clockNow = DateTime.now());
  }

  Widget _infoPill(String label) => DecoratedBox(
    decoration: BoxDecoration(
      color: Colors.black.withValues(alpha: .62),
      borderRadius: BorderRadius.circular(8),
      border: Border.all(color: Colors.white.withValues(alpha: .14)),
    ),
    child: Padding(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
      child: Text(
        label,
        style: const TextStyle(
          color: Colors.white,
          fontSize: 14,
          fontWeight: FontWeight.w600,
          fontFeatures: [],
        ),
      ),
    ),
  );

  void _focus(FocusNode node) {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted &&
          widget.enabled &&
          !_panelOpen &&
          node.context != null &&
          (ModalRoute.of(context)?.isCurrent ?? true)) {
        node.requestFocus();
      }
    });
  }

  void _show() {
    _controlsVisibility.revealFromUser();
    final needsFocus =
        !_visible || !_surface.hasFocus || _surface.hasPrimaryFocus;
    if (!_visible) setState(() => _visible = true);
    if (needsFocus) _focus(_play);
    if (widget.showClock) _refreshPlaybackClock();
    _scheduleHide();
  }

  /// Hidden controls: Back exits playback. Visible controls: Back hides them.
  void handleBack() {
    if (_panelOpen) return;
    final action = playbackControlsBackAction(
      controlsVisible: _visible,
      enabled: widget.enabled,
    );
    if (action == PlaybackControlsBackAction.hideControls) {
      setState(() => _visible = false);
      _hideTimer?.cancel();
      _focus(_surface);
    } else {
      widget.onBack();
    }
  }

  void _scheduleHide() {
    _hideTimer?.cancel();
    if (!widget.enabled || _panelOpen) return;
    _hideTimer = Timer(const Duration(seconds: 3), () {
      if (mounted &&
          widget.enabled &&
          !_panelOpen &&
          widget.player.state.playing) {
        setState(() => _visible = false);
        if (_surface.hasFocus) _focus(_surface);
      }
    });
  }

  void _seek(int seconds) {
    final current =
        _seekPreview ?? widget.player.state.position.inMilliseconds / 1000;
    _seekToSeconds(current + seconds);
  }

  void _seekToSeconds(double seconds) {
    final duration = widget.player.state.duration.inMilliseconds / 1000;
    if (duration <= 0) return;
    final target = seconds.clamp(0.0, duration).toDouble();
    setState(() {
      _seekPreview = target;
      _seekHint = true;
    });
    unawaited(widget.onSeek(Duration(milliseconds: (target * 1000).round())));
    _seekTimer?.cancel();
    _seekTimer = Timer(const Duration(seconds: 2), () {
      if (mounted) {
        setState(() {
          _seekHint = false;
          _seekPreview = null;
        });
      }
    });
    _scheduleHide();
  }

  Future<void> _openPanel(
    Future<void> Function() action,
    FocusNode returnFocus,
  ) async {
    if (_panelOpen) return;
    _panelOpen = true;
    _hideTimer?.cancel();
    try {
      await action();
    } finally {
      if (mounted) {
        _panelOpen = false;
        _controlsVisibility.revealFromUser();
        if (widget.enabled) {
          setState(() => _visible = true);
          _focus(returnFocus);
          _scheduleHide();
        }
      }
    }
  }

  KeyEventResult _key(FocusNode node, KeyEvent event) {
    if (!widget.enabled ||
        _panelOpen ||
        (event is! KeyDownEvent && event is! KeyRepeatEvent)) {
      return KeyEventResult.ignored;
    }
    final key = event.logicalKey;
    _scheduleHide();
    // Keep the progress row reachable with a remote: bottom controls ↕
    // progress ↕ exit. Left/right on the focused progress row performs a
    // ten-second seek.
    if (_visible && key == LogicalKeyboardKey.arrowUp) {
      _focus(_progress.hasFocus ? _exit : _progress);
      return KeyEventResult.handled;
    }
    if (_visible && key == LogicalKeyboardKey.arrowDown) {
      if (_exit.hasFocus) {
        _focus(_progress);
        return KeyEventResult.handled;
      }
      if (_progress.hasFocus) {
        _focus(_play);
        return KeyEventResult.handled;
      }
    }
    if (key == LogicalKeyboardKey.escape || key == LogicalKeyboardKey.goBack) {
      if (event is KeyDownEvent) {
        handleBack();
      }
    } else if (key == LogicalKeyboardKey.mediaPlayPause ||
        key == LogicalKeyboardKey.space) {
      if (event is KeyDownEvent) {
        widget.onTogglePlayback();
        _show();
      }
    } else if (key == LogicalKeyboardKey.mediaPlay ||
        key == LogicalKeyboardKey.mediaPause) {
      if (event is KeyDownEvent &&
          widget.player.state.playing !=
              (key == LogicalKeyboardKey.mediaPlay)) {
        widget.onTogglePlayback();
        _show();
      }
    } else if (key == LogicalKeyboardKey.mediaTrackNext) {
      if (event is KeyDownEvent) widget.onNext?.call();
    } else if (key == LogicalKeyboardKey.mediaTrackPrevious) {
      if (event is KeyDownEvent) widget.onPrevious?.call();
    } else if ((!_visible || _progress.hasFocus) &&
        key == LogicalKeyboardKey.arrowLeft) {
      _seek(-widget.interactions.seekStepSeconds);
    } else if ((!_visible || _progress.hasFocus) &&
        key == LogicalKeyboardKey.arrowRight) {
      _seek(widget.interactions.seekStepSeconds);
    } else if ((!_visible || _surface.hasPrimaryFocus) &&
        [
          LogicalKeyboardKey.arrowUp,
          LogicalKeyboardKey.arrowDown,
          LogicalKeyboardKey.select,
          LogicalKeyboardKey.enter,
          LogicalKeyboardKey.numpadEnter,
          LogicalKeyboardKey.gameButtonA,
        ].contains(key)) {
      _show();
    } else {
      return KeyEventResult.ignored;
    }
    return KeyEventResult.handled;
  }

  @override
  void dispose() {
    widget.interactions.removeListener(_interactionChanged);
    _hideTimer?.cancel();
    _seekTimer?.cancel();
    _infoTimer?.cancel();
    for (final subscription in _subscriptions) {
      subscription.cancel();
    }
    for (final node in [
      _surface,
      _exit,
      _play,
      _episodes,
      _diary,
      _settings,
      _push,
      _progress,
    ]) {
      node.dispose();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final state = widget.player.state;
    final duration = state.duration.inMilliseconds / 1000;
    final currentPosition = state.position.inMilliseconds / 1000;
    final position = (_seekPreview ?? currentPosition)
        .clamp(0.0, duration > 0 ? duration : 1.0)
        .toDouble();
    final buffered = (state.buffer.inMilliseconds / 1000)
        .clamp(0.0, duration > 0 ? duration : 1.0)
        .toDouble();
    return ExcludeFocus(
      excluding: !widget.enabled,
      child: Focus(
        focusNode: _surface,
        onKeyEvent: _key,
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTap: widget.enabled ? _show : null,
          child: Stack(
            fit: StackFit.expand,
            children: [
              Positioned.fill(
                child: GestureDetector(
                  behavior: HitTestBehavior.opaque,
                  onLongPressStart: widget.enabled
                      ? (details) {
                          final direction =
                              details.localPosition.dx <
                                  MediaQuery.sizeOf(context).width / 2
                              ? -1
                              : 1;
                          widget.interactions.beginSeekHold(direction);
                          _show();
                        }
                      : null,
                  onLongPressEnd: widget.enabled
                      ? (_) => widget.interactions.endSeekHold()
                      : null,
                  onLongPressCancel: widget.enabled
                      ? () => widget.interactions.endSeekHold(silent: true)
                      : null,
                  child: const SizedBox.expand(),
                ),
              ),
              PlaybackBufferingIndicator(
                player: widget.player,
                enabled: widget.enabled,
              ),
              if (widget.interactions.feedback.isNotEmpty)
                IgnorePointer(
                  child: Center(
                    child: DecoratedBox(
                      decoration: BoxDecoration(
                        color: Colors.black.withValues(alpha: .82),
                        borderRadius: BorderRadius.circular(12),
                        border: Border.all(color: Colors.white24),
                      ),
                      child: Padding(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 24,
                          vertical: 14,
                        ),
                        child: Text(
                          widget.interactions.feedback,
                          style: const TextStyle(
                            color: Colors.white,
                            fontSize: 24,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                      ),
                    ),
                  ),
                ),
              if (_seekHint && !_visible)
                Center(
                  child: DecoratedBox(
                    decoration: BoxDecoration(
                      color: Colors.black87,
                      borderRadius: BorderRadius.circular(12),
                    ),
                    child: Padding(
                      padding: const EdgeInsets.all(20),
                      child: Text(
                        '${formatPosition(position)} / ${formatPosition(duration)}',
                        style: const TextStyle(fontSize: 26),
                      ),
                    ),
                  ),
                ),
              if (_visible && widget.enabled) ...[
                const DecoratedBox(
                  decoration: BoxDecoration(
                    gradient: LinearGradient(
                      begin: Alignment.topCenter,
                      end: Alignment.bottomCenter,
                      colors: [
                        Color(0xCC000000),
                        Colors.transparent,
                        Color(0xEE000000),
                      ],
                      stops: [0, .4, 1],
                    ),
                  ),
                ),
                Positioned(
                  top: 12,
                  left: 24,
                  right: 24,
                  child: Row(
                    children: [
                      RemoteButton(
                        key: const ValueKey('tv-player-back'),
                        label: '退出播放',
                        icon: Icons.arrow_back_rounded,
                        focusNode: _exit,
                        onPressed: widget.onBack,
                      ),
                      const SizedBox(width: 16),
                      Expanded(
                        child: Text(
                          widget.title,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(
                            fontSize: 22,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                      if (widget.showClock) ...[
                        const SizedBox(width: 10),
                        _infoPill(televisionClockLabel(_clockNow)),
                      ],
                    ],
                  ),
                ),
                Positioned(
                  left: 28,
                  right: 28,
                  bottom: 18,
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      RemoteTarget(
                        key: const ValueKey('tv-progress'),
                        label: '播放進度，左右鍵快進或後退 ${widget.interactions.seekStepSeconds} 秒',
                        focusNode: _progress,
                        onPressed: widget.onTogglePlayback,
                        child: Column(
                          children: [
                            SliderTheme(
                              data: SliderTheme.of(context).copyWith(
                                trackHeight: 5,
                                thumbShape: const RoundSliderThumbShape(
                                  enabledThumbRadius: 8,
                                ),
                                overlayShape: const RoundSliderOverlayShape(
                                  overlayRadius: 18,
                                ),
                                secondaryActiveTrackColor: Colors.white38,
                              ),
                              child: ContainedSlider(
                  slider: Slider(
                                key: const ValueKey('tv-player-seek-slider'),
                                value: position,
                                max: duration > 0 ? duration : 1,
                                secondaryTrackValue: buffered,
                                semanticFormatterCallback: formatPosition,
                                onChangeStart: widget.enabled && duration > 0
                                    ? (_) => _hideTimer?.cancel()
                                    : null,
                                onChanged: widget.enabled && duration > 0
                                    ? (value) {
                                        setState(() => _seekPreview = value);
                                      }
                                    : null,
                                onChangeEnd: widget.enabled && duration > 0
                                    ? _seekToSeconds
                                    : null,
                              )),
                            ),
                            Row(
                              children: [
                                Text(
                                  '${formatPosition(position)} / ${widget.interactions.timeDisplayLabel()}',
                                  style: const TextStyle(fontSize: 16),
                                ),
                                const Spacer(),
                                const Text(
                                  '左右快進 · 確認暫停',
                                  style: TextStyle(
                                    fontSize: 14,
                                    color: Colors.white70,
                                  ),
                                ),
                              ],
                            ),
                          ],
                        ),
                      ),
                      const SizedBox(height: 8),
                      SingleChildScrollView(
                        scrollDirection: Axis.horizontal,
                        child: Row(
                          children: [
                            RemoteButton(
                              key: const ValueKey('tv-previous'),
                              label: '上一集',
                              icon: Icons.skip_previous_rounded,
                              onPressed: widget.onPrevious,
                            ),
                            RemoteButton(
                              key: const ValueKey('tv-play-pause'),
                              label: state.playing ? '暫停' : '播放',
                              icon: state.playing
                                  ? Icons.pause_rounded
                                  : Icons.play_arrow_rounded,
                              focusNode: _play,
                              onPressed: () {
                                widget.onTogglePlayback();
                                _scheduleHide();
                              },
                            ),
                            RemoteButton(
                              key: const ValueKey('tv-next'),
                              label: '下一集',
                              icon: Icons.skip_next_rounded,
                              onPressed: widget.onNext,
                            ),
                            RemoteButton(
                              key: const ValueKey('tv-episodes'),
                              label: '選集',
                              icon: Icons.grid_view_rounded,
                              focusNode: _episodes,
                              onPressed: () =>
                                  _openPanel(widget.onEpisodes, _episodes),
                            ),
                            RemoteButton(
                              key: const ValueKey('tv-diary'),
                              label: '播放紀錄',
                              icon: Icons.receipt_long_rounded,
                              focusNode: _diary,
                              onPressed: () async {
                                _hideTimer?.cancel();
                                setState(() => _panelOpen = true);
                                await DiaryService.showDiaryDialog(context);
                                if (mounted) {
                                  setState(() => _panelOpen = false);
                                  _focus(_diary);
                                  _scheduleHide();
                                }
                              },
                            ),
                            if (widget.enhancement != null)
                              AnimatedBuilder(
                                animation: widget.enhancement!,
                                builder: (_, _) {
                                  final enhancement = widget.enhancement!;
                                  if (!enhancement.canCompare) {
                                    return const SizedBox.shrink();
                                  }
                                  return RemoteButton(
                                    key: const ValueKey(
                                      'tv-enhancement-compare',
                                    ),
                                    label: enhancement.comparing
                                        ? '恢復增強'
                                        : '原畫對比',
                                    icon: Icons.compare_rounded,
                                    onPressed: () {
                                      unawaited(enhancement.toggleCompare());
                                      _focus(_play);
                                      _scheduleHide();
                                    },
                                  );
                                },
                              ),
                            if (widget.onPush != null)
                              RemoteButton(
                                key: const ValueKey('tv-push'),
                                label: widget.pushBlocked ? '不可投屏' : '投屏',
                                icon: widget.pushBlocked
                                    ? Icons.cast_connected_rounded
                                    : Icons.cast_rounded,
                                focusNode: _push,
                                onPressed: widget.enabled
                                    ? () =>
                                          _openPanel(widget.onPush!, _push)
                                    : null,
                              ),
                            RemoteButton(
                              key: const ValueKey('tv-settings'),
                              label: '播放設定',
                              icon: Icons.tune_rounded,
                              focusNode: _settings,
                              onPressed: () =>
                                  _openPanel(widget.onSettings, _settings),
                            ),
                          ],
                        ),
                      ),
                      const SizedBox(height: 6),
                      const Text(
                        '控制項隱藏時按返回退出播放；顯示時按返回收起控制項。上下鍵可移動焦點，確認鍵可選取；控制項隱藏時按上下或確認可重新顯示',
                        style: TextStyle(fontSize: 13, color: Colors.white70),
                      ),
                    ],
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}

class TelevisionEpisodeDialog extends StatefulWidget {
  const TelevisionEpisodeDialog({
    super.key,
    required this.episodes,
    required this.currentIndex,
  });
  final List<Episode> episodes;
  final int currentIndex;

  @override
  State<TelevisionEpisodeDialog> createState() => _TelevisionEpisodeDialogState();
}

class _TelevisionEpisodeDialogState extends State<TelevisionEpisodeDialog> {
  final _returnFocus = FocusNode(debugLabel: 'tv-episode-return');

  @override
  void dispose() {
    _returnFocus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    // Same list-level labels as the detail page （多集純數字/語種/日期）.
    final labels = episodeButtonLabels(widget.episodes);
    return AlertDialog(
      title: Text(
        episodesAreVersionOptions(widget.episodes)
            ? '片源 · 共 ${widget.episodes.length} 個選項'
            : '選集 · 共 ${widget.episodes.length} 集',
      ),
    content: SizedBox(
      width: 700,
      height: MediaQuery.sizeOf(context).height * .55,
      child: LayoutBuilder(
        builder: (context, constraints) => RemoteGrid(
          itemKeys: widget.episodes.map((episode) => '${episode.number}').toList(),
          columns: ((constraints.maxWidth - 12) / 96).floor().clamp(1, 8),
          itemExtent: 64,
          initialIndex: widget.currentIndex,
          autofocus: true,
          onExitDown: _returnFocus.requestFocus,
          padding: const EdgeInsets.all(6),
          itemBuilder: (_, index, node, onFocus) => RemoteEpisodeButton(
            key: ValueKey('tv-select-episode-${widget.episodes[index].number}'),
            number: widget.episodes[index].number,
            displayLabel: labels[index],
            fullLabel: episodeFullLabel(widget.episodes[index]),
            vip: widget.episodes[index].vip,
            current: index == widget.currentIndex,
            focusNode: node,
            onFocus: onFocus,
            onPressed: () => Navigator.pop(context, index),
          ),
        ),
      ),
    ),
    actions: [
      RemoteButton(
        key: const ValueKey('tv-episode-return'),
        label: '返回播放',
        focusNode: _returnFocus,
        autofocus: widget.episodes.isEmpty,
        onPressed: () => Navigator.pop(context),
      ),
      ],
    );
  }
}

class TelevisionPlaybackSetting {
  const TelevisionPlaybackSetting({
    this.speed,
    this.quality,
    this.autoAdvance,
    this.preload,
    this.enhancement,
    this.decoder,
    this.compatibleRendering,
    this.nativeSurfaceTest,
    this.showActualPlaybackInfo = false,
  });
  final double? speed;
  final int? quality;
  final bool? autoAdvance;
  final bool? preload;
  final VideoEnhancementPreferences? enhancement;
  final TelevisionDecoder? decoder;
  final bool? compatibleRendering;
  final bool? nativeSurfaceTest;
  final bool showActualPlaybackInfo;
}

/// Read-only playback diagnostics, accessible with a television remote.
class TelevisionPlaybackInfoDialog extends StatefulWidget {
  const TelevisionPlaybackInfoDialog({
    super.key,
    required this.info,
    required this.onRefresh,
  });

  final String info;
  final VoidCallback onRefresh;

  @override
  State<TelevisionPlaybackInfoDialog> createState() =>
      _TelevisionPlaybackInfoDialogState();
}

class _TelevisionPlaybackInfoDialogState extends State<TelevisionPlaybackInfoDialog> {
  final _refresh = FocusNode(debugLabel: 'tv-playback-info-refresh');
  final _close = FocusNode(debugLabel: 'tv-playback-info-close');
  LogicalKeyboardKey? _heldKey;
  FocusNode? _heldTarget;
  bool _closing = false;

  @override
  void initState() {
    super.initState();
    _ensureButtonFocus();
  }

  @override
  void didUpdateWidget(covariant TelevisionPlaybackInfoDialog oldWidget) {
    super.didUpdateWidget(oldWidget);
    _ensureButtonFocus();
  }

  void _ensureButtonFocus() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || _closing ||
          !(ModalRoute.of(context)?.isCurrent ?? true)) return;
      if (!_refresh.hasFocus && !_close.hasFocus) _refresh.requestFocus();
    });
  }

  void _returnToPlayback() {
    if (_closing) return;
    _closing = true;
    Navigator.of(context).pop();
  }

  KeyEventResult _key(FocusNode node, KeyEvent event) {
    final key = event.logicalKey;
    final target = _close.hasFocus ? _close : _refresh;
    final activation = key == LogicalKeyboardKey.select ||
        key == LogicalKeyboardKey.enter ||
        key == LogicalKeyboardKey.numpadEnter ||
        key == LogicalKeyboardKey.space ||
        key == LogicalKeyboardKey.gameButtonA;
    if (activation) {
      if (event is KeyDownEvent && _heldKey == null) {
        _heldKey = key;
        _heldTarget = target;
      } else if (event is KeyUpEvent && _heldKey == key) {
        final pressed = _heldTarget;
        _heldKey = null;
        _heldTarget = null;
        if (identical(pressed, target) && !_closing) {
          if (identical(target, _refresh)) {
            widget.onRefresh();
          } else {
            _returnToPlayback();
          }
        }
      }
      return KeyEventResult.handled;
    }
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    final next = switch (key) {
      LogicalKeyboardKey.arrowLeft || LogicalKeyboardKey.arrowUp => _refresh,
      LogicalKeyboardKey.arrowRight || LogicalKeyboardKey.arrowDown => _close,
      _ => null,
    };
    if (next == null) return KeyEventResult.ignored;
    _heldKey = null;
    _heldTarget = null;
    next.requestFocus();
    return KeyEventResult.handled;
  }

  @override
  void dispose() {
    _refresh.dispose();
    _close.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Focus(
    canRequestFocus: false,
    skipTraversal: true,
    onKeyEvent: _key,
    child: AlertDialog(
      title: const Text('實際播放資訊'),
      content: SizedBox(
        width: 640,
        child: SingleChildScrollView(
          child: Text(widget.info, style: const TextStyle(fontSize: 16, height: 1.5)),
        ),
      ),
      actions: [
        RemoteButton(
          key: const ValueKey('tv-playback-info-refresh'),
          label: '重新整理',
          focusNode: _refresh,
          onPressed: widget.onRefresh,
        ),
        RemoteButton(
          key: const ValueKey('tv-playback-info-close'),
          label: '返回播放',
          focusNode: _close,
          onPressed: _returnToPlayback,
        ),
      ],
    ),
  );
}

class TelevisionSettingsDialog extends StatelessWidget {
  const TelevisionSettingsDialog({
    super.key,
    required this.speed,
    required this.quality,
    required this.qualities,
    required this.favorite,
    required this.onFavorite,
    this.autoAdvance = true,
    this.preload = true,
    this.preloadStatus = '',
    this.enhancement,
    this.onCompareEnhancement,
    this.decoder,
    this.compatibleRendering,
    this.nativeSurfaceTest,
  });
  final double speed;
  final int quality;
  final List<int> qualities;
  final bool favorite;
  final VoidCallback onFavorite;
  final bool autoAdvance;
  final bool preload;
  final String preloadStatus;
  final VideoEnhancementController? enhancement;
  final VoidCallback? onCompareEnhancement;
  final TelevisionDecoder? decoder;
  final bool? compatibleRendering;
  final bool? nativeSurfaceTest;

  @override
  Widget build(BuildContext context) => FocusTraversalGroup(
    policy: WidgetOrderTraversalPolicy(),
    child: Focus(
      canRequestFocus: false,
      skipTraversal: true,
      onKeyEvent: (node, event) {
        if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
          return KeyEventResult.ignored;
        }
        final direction = switch (event.logicalKey) {
          LogicalKeyboardKey.arrowUp => TraversalDirection.up,
          LogicalKeyboardKey.arrowDown => TraversalDirection.down,
          LogicalKeyboardKey.arrowLeft => TraversalDirection.left,
          LogicalKeyboardKey.arrowRight => TraversalDirection.right,
          _ => null,
        };
        final focused = FocusManager.instance.primaryFocus;
        if (direction == null || focused == null || !node.hasFocus) {
          return KeyEventResult.ignored;
        }
        // Only navigate enabled action buttons inside this dialog. Flutter's
        // geometric traversal can otherwise choose a scroll container or
        // leave the visible group when a Wrap crosses the viewport boundary.
        RemoteButton? buttonFor(FocusNode target) => target.context
            ?.findAncestorWidgetOfExactType<RemoteButton>();
        final buttons = node.traversalDescendants.where(
          (target) => buttonFor(target)?.onPressed != null,
        ).toList();
        if (buttons.isEmpty) return KeyEventResult.handled;

        String groupFor(FocusNode target) {
          final key = buttonFor(target)?.key;
          final id = key is ValueKey<String> ? key.value : '';
          for (final prefix in const [
            'tv-speed-',
            'tv-quality-',
            'tv-decoder-',
            'enhancement-mode-',
            'enhancement-content-',
          ]) {
            if (id.startsWith(prefix)) return prefix;
          }
          return id;
        }

        final index = buttons.indexOf(focused);
        var next = index;
        if (index < 0) {
          next = 0;
        } else if (direction == TraversalDirection.right) {
          next = (index + 1).clamp(0, buttons.length - 1);
        } else if (direction == TraversalDirection.left) {
          next = (index - 1).clamp(0, buttons.length - 1);
        } else {
          // Vertical movement goes to the adjacent logical section, while
          // horizontal movement can reach every option in a wrapped section.
          final group = groupFor(focused);
          final step = direction == TraversalDirection.down ? 1 : -1;
          for (var i = index + step; i >= 0 && i < buttons.length; i += step) {
            if (groupFor(buttons[i]) != group) {
              next = i;
              // Enter each section at its first option in visual order.
              while (next > 0 &&
                  groupFor(buttons[next - 1]) == groupFor(buttons[next])) {
                next--;
              }
              break;
            }
          }
        }
        if (next != index) {
          final target = buttons[next];
          target.requestFocus();
          final targetContext = target.context;
          if (targetContext != null) {
            Scrollable.ensureVisible(targetContext, alignment: 0.5);
          }
        }
        return KeyEventResult.handled;
      },
      child: AlertDialog(
    title: const Text('播放設定'),
    content: SizedBox(
      width: 640,
      child: SingleChildScrollView(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            RemoteButton(
              key: const ValueKey('tv-actual-playback-info'),
              label: '實際播放資訊',
              icon: Icons.info_outline_rounded,
              onPressed: () => Navigator.pop(
                context,
                const TelevisionPlaybackSetting(showActualPlaybackInfo: true),
              ),
            ),
            const SizedBox(height: 20),
            const Text('倍速', style: TextStyle(fontSize: 18)),
            const SizedBox(height: 8),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final value in playbackSpeeds)
                  RemoteButton(
                    key: ValueKey('tv-speed-$value'),
                    label: '${value}x',
                    autofocus: value == speed,
                    selected: value == speed,
                    onPressed: () => Navigator.pop(
                      context,
                      TelevisionPlaybackSetting(speed: value),
                    ),
                  ),
              ],
            ),
            const SizedBox(height: 20),
            const Text('畫質', style: TextStyle(fontSize: 18)),
            const SizedBox(height: 8),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final value in [
                  0,
                  ...qualities.where((value) => value > 0).toSet(),
                ])
                  RemoteButton(
                    key: ValueKey('tv-quality-$value'),
                    label: value == 0 ? '自動（優先高畫質）' : '${value}P',
                    selected: value == quality,
                    onPressed: () => Navigator.pop(
                      context,
                      TelevisionPlaybackSetting(quality: value),
                    ),
                  ),
              ],
            ),
            const SizedBox(height: 20),
            if (decoder != null) ...[
              const Text('解碼方式', style: TextStyle(fontSize: 18)),
              const SizedBox(height: 8),
              Wrap(
                spacing: 8,
                runSpacing: 8,
                children: [
                  for (final (value, label) in [
                    (TelevisionDecoder.automatic, '自動（硬解優先）'),
                    (TelevisionDecoder.hardware, '硬體解碼'),
                    (TelevisionDecoder.software, '軟體解碼'),
                  ])
                    RemoteButton(
                      key: ValueKey('tv-decoder-${value.name}'),
                      label: label,
                      selected: value == decoder,
                      onPressed: () => Navigator.pop(
                        context,
                        TelevisionPlaybackSetting(decoder: value),
                      ),
                    ),
                ],
              ),
              const SizedBox(height: 8),
              const Text('黑畫面、花屏或播放卡頓時，可切換解碼方式排查', style: TextStyle(fontSize: 14)),
              const SizedBox(height: 20),
            ],
            if (nativeSurfaceTest != null) ...[
              RemoteButton(
                key: const ValueKey('tv-native-surface-test'),
                label: nativeSurfaceTest!
                    ? '結束 SurfaceView 硬解測試'
                    : 'SurfaceView 硬解測試（本次播放）',
                selected: nativeSurfaceTest!,
                onPressed: () => Navigator.pop(
                  context,
                  TelevisionPlaybackSetting(nativeSurfaceTest: !nativeSurfaceTest!),
                ),
              ),
              const SizedBox(height: 8),
              const Text('候選版實驗功能；異常時自動回退，不儲存解碼偏好。',
                  style: TextStyle(fontSize: 14)),
              const SizedBox(height: 20),
            ],
            if (compatibleRendering != null) ...[
              RemoteButton(
                key: const ValueKey('tv-compatible-rendering'),
                label: compatibleRendering! ? '相容渲染模式：開' : '相容渲染模式：關',
                onPressed: () => Navigator.pop(
                  context,
                  TelevisionPlaybackSetting(
                    compatibleRendering: !compatibleRendering!,
                  ),
                ),
              ),
              const SizedBox(height: 8),
              const Text(
                '偏色、黑畫面或花屏時可嘗試，需重啟應用生效',
                style: TextStyle(fontSize: 14),
              ),
              const SizedBox(height: 20),
            ],
            if (enhancement != null)
              VideoEnhancementSettings(
                controller: enhancement!,
                television: true,
                onChanged: (value) => Navigator.pop(
                  context,
                  TelevisionPlaybackSetting(enhancement: value),
                ),
                onCompare: onCompareEnhancement ?? () {},
              ),
            RemoteButton(
              key: const ValueKey('tv-auto-advance'),
              label: autoAdvance ? '自動連播：開' : '自動連播：關',
              onPressed: () => Navigator.pop(
                context,
                TelevisionPlaybackSetting(autoAdvance: !autoAdvance),
              ),
            ),
            const SizedBox(height: 16),
            RemoteButton(
              key: const ValueKey('tv-preload-enabled'),
              label: preload ? '下一集預載入：開' : '下一集預載入：關',
              onPressed: () => Navigator.pop(
                context,
                TelevisionPlaybackSetting(preload: !preload),
              ),
            ),
            const SizedBox(height: 8),
            Text(preloadStatus, style: const TextStyle(fontSize: 14)),
            const SizedBox(height: 20),
            RemoteButton(
              key: const ValueKey('tv-settings-favorite'),
              label: favorite ? '取消收藏' : '加入收藏',
              icon: favorite
                  ? Icons.bookmark_rounded
                  : Icons.bookmark_border_rounded,
              onPressed: () {
                onFavorite();
                Navigator.pop(context);
              },
            ),
          ],
        ),
      ),
    ),
    actions: [
      RemoteButton(
        key: const ValueKey('tv-settings-return'),
        label: '返回播放',
        onPressed: () => Navigator.pop(context),
      ),
    ],
      ),
    ),
  );
}
