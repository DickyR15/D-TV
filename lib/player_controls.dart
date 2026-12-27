import 'dart:async';

import 'package:flutter/material.dart';
import 'package:media_kit/media_kit.dart';

import 'player_interactions.dart';
import 'playback_controls_visibility.dart';
import 'playback_buffering_indicator.dart';
import 'widgets.dart';
import 'contained_slider.dart';
import 'video_enhancement.dart';

class PlayerControls extends StatefulWidget {
  const PlayerControls({
    super.key,
    required this.player,
    required this.interactions,
    required this.enabled,
    required this.fullscreen,
    required this.showOnPlaybackReady,
    required this.onFullscreen,
    required this.onBack,
    required this.onPrevious,
    required this.onNext,
    required this.title,
    required this.onTogglePlayback,
    required this.onEpisodes,
    required this.onSpeed,
    required this.onQuality,
    required this.speed,
    required this.qualityLabel,
    required this.onFocusSurface,
    this.swipeEnabled = false,
    this.panelOpen = false,
    this.onSeek,
    this.onPush,
    this.pushBlocked = false,
    this.onPictureInPicture,
    this.onSettings,
    this.onAspectRatio,
    this.onSleepTimer,
    this.onCinemaMode,
    this.aspectRatioLabel = '自動',
    this.sleepTimerLabel = '關閉',
    this.cinemaMode = false,
    this.pictureInPictureTooltip = '畫中畫',
    this.enhancement,
    this.playbackGeneration = 0,
    this.onVolumeChanged,
    this.hideOnAutoAdvanceComplete = false,
  });

  final Player player;
  final PlayerInteractions interactions;
  final bool enabled;
  final bool fullscreen;
  final bool showOnPlaybackReady;
  final VoidCallback onFullscreen;
  final VoidCallback onBack;
  final VoidCallback? onPrevious;
  final VoidCallback? onNext;
  final String title;
  final VoidCallback onTogglePlayback;
  final Future<void> Function() onEpisodes;
  final Future<void> Function(Rect anchorRect) onSpeed;
  final Future<void> Function(Rect anchorRect) onQuality;
  final double speed;
  final String qualityLabel;
  final VoidCallback onFocusSurface;
  final bool swipeEnabled;
  final bool panelOpen;
  final Future<void> Function(Duration)? onSeek;
  final Future<void> Function()? onPush;

  /// Encrypted title: the cast entry stays visible and tappable but
  /// is marked unavailable; tapping explains why instead of opening
  /// device discovery.
  final bool pushBlocked;
  final Future<void> Function()? onPictureInPicture;
  final Future<void> Function()? onSettings;
  final Future<void> Function(Rect anchorRect)? onAspectRatio;
  final Future<void> Function(Rect anchorRect)? onSleepTimer;
  final VoidCallback? onCinemaMode;
  final String aspectRatioLabel;
  final String sleepTimerLabel;
  final bool cinemaMode;
  final String pictureInPictureTooltip;
  final VideoEnhancementController? enhancement;
  final int playbackGeneration;
  final ValueChanged<double>? onVolumeChanged;
  /// Suppresses the old episode's control overlay while Windows auto-advance
  /// replaces a completed episode with the next one.
  final bool hideOnAutoAdvanceComplete;

  @override
  State<PlayerControls> createState() => _PlayerControlsState();
}

class _PlayerControlsState extends State<PlayerControls> {
  final List<StreamSubscription<dynamic>> _subscriptions = [];
  Timer? _hideTimer;
  Timer? _autoAdvancePauseTimer;
  bool _visible = true;
  final PlaybackControlsVisibility _controlsVisibility = PlaybackControlsVisibility();
  final PlaybackAutoAdvanceVisibility _autoAdvanceVisibility =
      PlaybackAutoAdvanceVisibility();
  bool _lastPlaying = false;
  double? _seekValue;
  final GlobalKey _speedAnchorKey = GlobalKey(debugLabel: 'player-speed-anchor');
  final GlobalKey _qualityAnchorKey = GlobalKey(debugLabel: 'player-quality-anchor');
  final GlobalKey _aspectRatioAnchorKey = GlobalKey(debugLabel: 'player-aspect-anchor');
  final GlobalKey _sleepTimerAnchorKey = GlobalKey(debugLabel: 'player-sleep-anchor');

  bool get _hideForCompletedAutoAdvance =>
      _autoAdvanceVisibility.suppressOverlay;

  void _deferAutomaticPauseReveal() {
    _autoAdvancePauseTimer?.cancel();
    _autoAdvanceVisibility.onPlayingChanged(false);
    _hideTimer?.cancel();
    setState(() => _visible = false);
    _autoAdvancePauseTimer = Timer(const Duration(milliseconds: 220), () {
      _autoAdvancePauseTimer = null;
      _autoAdvanceVisibility.resolvePauseTransition();
      if (!mounted || !widget.enabled) return;
      final state = widget.player.state;
      if (!state.playing &&
          !state.buffering &&
          !_controlsVisibility.suppressAutomaticReveal) {
        _show();
      } else {
        setState(() {});
      }
    });
  }

  @override
  void initState() {
    super.initState();
    _visible = widget.showOnPlaybackReady;
    _controlsVisibility.synchronize(
      generation: widget.playbackGeneration,
      showOnPlaybackReady: widget.showOnPlaybackReady,
    );
    _autoAdvanceVisibility.synchronize(
      generation: widget.playbackGeneration,
      enabled: widget.hideOnAutoAdvanceComplete,
    );
    _lastPlaying = widget.player.state.playing;
    void refreshProgressIfVisible() {
      if (!mounted) return;
      final allowed = playbackProgressRefreshAllowed(
        controlsVisible: _visible && !_autoAdvanceVisibility.suppressOverlay,
        buffering: widget.player.state.buffering &&
            !_autoAdvanceVisibility.suppressOverlay,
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
    _subscriptions.add(widget.player.stream.volume.listen((_) {
      if (mounted && _visible) setState(() {});
    }));
    _subscriptions.add(widget.player.stream.buffering.listen((_) {
      refreshProgressIfVisible();
    }));
    _subscriptions.add(
      widget.player.stream.completed.listen((completed) {
        if (!mounted || !widget.enabled) return;
        _autoAdvanceVisibility.onCompletedChanged(completed);
        if (!_autoAdvanceVisibility.suppressOverlay) return;
        _autoAdvancePauseTimer?.cancel();
        _autoAdvancePauseTimer = null;
        _hideTimer?.cancel();
        setState(() => _visible = false);
      }),
    );
    _subscriptions.add(
      widget.player.stream.playing.listen((playing) {
        final wasPlaying = _lastPlaying;
        _lastPlaying = playing;
        if (!mounted || !widget.enabled) return;
        _autoAdvanceVisibility.onPlayingChanged(playing);

        if (_autoAdvanceVisibility.completionObserved) {
          _autoAdvancePauseTimer?.cancel();
          _autoAdvancePauseTimer = null;
          _hideTimer?.cancel();
          setState(() => _visible = false);
          return;
        }

        if (!playing) {
          if (widget.hideOnAutoAdvanceComplete) {
            // MPV can publish playing=false before completed=true. Hide now
            // and reveal only when the grace period expires without completion.
            _deferAutomaticPauseReveal();
          } else if (!_controlsVisibility.suppressAutomaticReveal) {
            _show();
          }
        } else if (!wasPlaying) {
          if (_autoAdvanceVisibility.pauseTransitionPending) {
            // A transient resume does not resolve the pending transition.
            _hideTimer?.cancel();
            if (_visible) setState(() => _visible = false);
          } else if (_controlsVisibility.suppressAutomaticReveal) {
            _scheduleHide();
          } else {
            _show();
          }
        }
      }),
    );
    widget.interactions.addListener(_interactionChanged);
    _scheduleHide();
  }

  @override
  void didUpdateWidget(PlayerControls oldWidget) {
    super.didUpdateWidget(oldWidget);
    final playbackChanged =
        widget.playbackGeneration != oldWidget.playbackGeneration;
    final readinessChanged =
        widget.showOnPlaybackReady != oldWidget.showOnPlaybackReady;
    _controlsVisibility.synchronize(
      generation: widget.playbackGeneration,
      showOnPlaybackReady: widget.showOnPlaybackReady,
    );
    _autoAdvanceVisibility.synchronize(
      generation: widget.playbackGeneration,
      enabled: widget.hideOnAutoAdvanceComplete,
    );
    if (widget.playbackGeneration != oldWidget.playbackGeneration ||
        widget.hideOnAutoAdvanceComplete != oldWidget.hideOnAutoAdvanceComplete) {
      _autoAdvancePauseTimer?.cancel();
      _autoAdvancePauseTimer = null;
      _lastPlaying = widget.player.state.playing;
    }
    if (widget.enabled != oldWidget.enabled ||
        widget.panelOpen != oldWidget.panelOpen ||
        widget.fullscreen != oldWidget.fullscreen ||
        widget.hideOnAutoAdvanceComplete !=
            oldWidget.hideOnAutoAdvanceComplete ||
        readinessChanged ||
        playbackChanged) {
      _seekValue = null;
      if (widget.panelOpen != oldWidget.panelOpen ||
          widget.fullscreen != oldWidget.fullscreen) {
        _visible = true;
      }
      if (playbackChanged || readinessChanged) {
        _visible = !_controlsVisibility.suppressAutomaticReveal;
      }
      if (!widget.enabled && oldWidget.enabled) {
        _visible = false;
      } else if (widget.enabled && !oldWidget.enabled) {
        _visible = !_controlsVisibility.suppressAutomaticReveal;
      }
      _scheduleHide();
    }
  }

  void _interactionChanged() {
    if (mounted && widget.interactions.feedback.isNotEmpty) _show();
  }

  void _scheduleHide() {
    _hideTimer?.cancel();
    if (!widget.enabled ||
        widget.panelOpen ||
        _hideForCompletedAutoAdvance ||
        !widget.player.state.playing ||
        _seekValue != null) {
      return;
    }
    _hideTimer = Timer(const Duration(seconds: 3), () {
      if (mounted &&
          widget.enabled &&
          !widget.panelOpen &&
          widget.player.state.playing &&
          !widget.player.state.buffering &&
          !widget.interactions.boosting &&
          _seekValue == null) {
        setState(() => _visible = false);
      }
    });
  }

  void _show() {
    if (!mounted || _autoAdvanceVisibility.completionObserved) return;
    _autoAdvancePauseTimer?.cancel();
    _autoAdvancePauseTimer = null;
    _autoAdvanceVisibility.revealFromUser();
    _controlsVisibility.revealFromUser();
    if (!_visible) setState(() => _visible = true);
    _scheduleHide();
  }

  void _tap() {
    if (_autoAdvanceVisibility.completionObserved ||
        widget.interactions.suppressTap) {
      return;
    }
    _autoAdvancePauseTimer?.cancel();
    _autoAdvancePauseTimer = null;
    _autoAdvanceVisibility.revealFromUser();
    _controlsVisibility.revealFromUser();
    widget.onFocusSurface();
    setState(() => _visible = !_visible);
    _scheduleHide();
  }

  Rect? _anchorRect(GlobalKey key) {
    final renderObject = key.currentContext?.findRenderObject();
    if (renderObject is! RenderBox || !renderObject.hasSize) return null;
    final topLeft = renderObject.localToGlobal(Offset.zero);
    return topLeft & renderObject.size;
  }

  Future<void> _anchoredPanel(
    GlobalKey anchorKey,
    Future<void> Function(Rect anchorRect) open,
  ) async {
    _hideTimer?.cancel();
    widget.interactions.cancel();
    final anchor = _anchorRect(anchorKey);
    if (anchor == null) return;
    await open(anchor);
    _show();
  }

  Future<void> _panel(Future<void> Function() open) async {
    _hideTimer?.cancel();
    widget.interactions.cancel();
    await open();
    _show();
  }

  @override
  void dispose() {
    _hideTimer?.cancel();
    _autoAdvancePauseTimer?.cancel();
    widget.interactions.removeListener(_interactionChanged);
    for (final subscription in _subscriptions) {
      subscription.cancel();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final state = widget.player.state;
    final duration = state.duration.inMilliseconds / 1000;
    final position = state.position.inMilliseconds / 1000;
    final buffered = state.buffer.inMilliseconds / 1000;
    final visible = playbackControlsOverlayVisible(
      requested: _visible,
      playing: state.playing,
      buffering: state.buffering,
      automaticRevealSuppressed: _controlsVisibility.suppressAutomaticReveal,
      panelOpen: widget.panelOpen,
      autoAdvanceSuppressed: _autoAdvanceVisibility.suppressOverlay,
    );
    return MouseRegion(
      onHover: (_) => _show(),
      cursor: visible ? SystemMouseCursors.basic : SystemMouseCursors.none,
      child: LayoutBuilder(
        builder: (context, constraints) => Stack(
          fit: StackFit.expand,
          children: [
            Listener(
              key: const ValueKey('player-gesture-surface'),
              behavior: HitTestBehavior.opaque,
              onPointerDown: (event) {
                widget.onFocusSurface();
                widget.interactions.pointerDown(
                  event,
                  swipeEnabled: widget.swipeEnabled,
                  width: constraints.maxWidth,
                  height: constraints.maxHeight,
                  bottomEdgeExclusion: widget.swipeEnabled
                      ? MediaQuery.viewPaddingOf(context).bottom + 12
                      : 0,
                );
              },
              onPointerMove: widget.interactions.pointerMove,
              onPointerUp: widget.interactions.pointerUp,
              onPointerCancel: widget.interactions.pointerCancel,
              child: GestureDetector(
                behavior: HitTestBehavior.opaque,
                onTap: _tap,
                onDoubleTap: () {
                  if (!widget.enabled || widget.interactions.suppressTap) {
                    return;
                  }
                  widget.onTogglePlayback();
                  _show();
                },
                onLongPressStart: widget.enabled
                    ? (details) {
                        final direction =
                            details.localPosition.dx < constraints.maxWidth / 2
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
              ),
            ),
            PlaybackBufferingIndicator(
              player: widget.player,
              enabled: widget.enabled,
            ),
            IgnorePointer(
              ignoring: !visible,
              child: ExcludeFocus(
                excluding: !visible,
                child: AnimatedOpacity(
                  opacity: visible ? 1 : 0,
                  duration: const Duration(milliseconds: 180),
                  child: Stack(
                    fit: StackFit.expand,
                    children: [
                      if (widget.fullscreen || widget.swipeEnabled)
                        _edgeShade(
                          alignment: Alignment.topCenter,
                          color: const Color(0xAA000000),
                          height: _topChromeInset() + 56,
                        ),
                      _edgeShade(
                        alignment: Alignment.bottomCenter,
                        color: const Color(0xE6000000),
                        height: _bottomChromeInset() + 96,
                      ),
                      Padding(
                        padding: EdgeInsets.fromLTRB(
                          8,
                          _topChromeInset(),
                          8,
                          _bottomChromeInset(),
                        ),
                        child: Stack(
                          children: [
                            if (widget.fullscreen || widget.swipeEnabled)
                              _topBar(),
                            _bottomControls(
                              constraints: constraints,
                              volume: state.volume,
                              duration: duration,
                              position: position,
                              buffered: buffered,
                            ),
                          ],
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
            _gestureFeedback(),
          ],
        ),
      ),
    );
  }

  Widget _topBar() {
    final compact = widget.swipeEnabled && !widget.fullscreen;
    return Align(
      alignment: Alignment.topCenter,
      child: Padding(
        padding: EdgeInsets.only(top: compact ? 8 : 0),
        child: Row(
          children: [
            _overlayIconButton(
              tooltip: widget.fullscreen ? '退出全螢幕' : '返回',
              onPressed: widget.fullscreen
                  ? widget.onFullscreen
                  : widget.onBack,
              icon: widget.fullscreen
                  ? Icons.arrow_back_rounded
                  : Icons.arrow_back_ios_new_rounded,
            ),
            if (!compact)
              Expanded(
                child: Text(
                  widget.title,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
              )
            else
              const Spacer(),
            if (widget.onSettings != null)
              _overlayIconButton(
                tooltip: '播放設定',
                onPressed: () => unawaited(widget.onSettings!.call()),
                icon: Icons.tune_rounded,
              ),
            if (compact)
              _overlayIconButton(
                tooltip: '全螢幕',
                onPressed: widget.onFullscreen,
                icon: Icons.screen_rotation_alt_rounded,
              ),
          ],
        ),
      ),
    );
  }

  Widget _overlayIconButton({
    required String tooltip,
    required VoidCallback? onPressed,
    required IconData icon,
  }) => Padding(
    padding: const EdgeInsets.symmetric(horizontal: 2),
    child: DecoratedBox(
      decoration: BoxDecoration(
        color: Colors.black.withValues(alpha: .36),
        borderRadius: BorderRadius.circular(22),
      ),
      child: IconButton(
        tooltip: tooltip,
        constraints: const BoxConstraints.tightFor(width: 42, height: 42),
        padding: EdgeInsets.zero,
        onPressed: onPressed,
        icon: Icon(icon),
      ),
    ),
  );

  Widget _edgeShade({
    required Alignment alignment,
    required Color color,
    required double height,
  }) => IgnorePointer(
    child: Align(
      alignment: alignment,
      child: SizedBox(
        width: double.infinity,
        height: height,
        child: DecoratedBox(
          decoration: BoxDecoration(
            gradient: LinearGradient(
              begin: alignment,
              end: -alignment,
              colors: [color, Colors.transparent],
            ),
          ),
        ),
      ),
    ),
  );

  Widget _playbackGroup() {
    final playing = widget.player.state.playing;
    return _toolGroup([
      _toolIcon(
        key: const ValueKey('player-toggle-playback'),
        tooltip: playing ? '暫停播放' : '開始播放',
        icon: playing ? Icons.pause_rounded : Icons.play_arrow_rounded,
        onPressed: widget.enabled
            ? () {
                widget.onTogglePlayback();
                _show();
              }
            : null,
      ),
      _toolIcon(
        key: const ValueKey('player-rewind'),
        tooltip: '快退 ${widget.interactions.seekStepSeconds} 秒',
        icon: Icons.replay_rounded,
        onPressed: widget.enabled
            ? () {
                widget.interactions.seekBySetting(-1);
                _show();
              }
            : null,
      ),
      _toolIcon(
        key: const ValueKey('player-fast-forward'),
        tooltip: '快進 ${widget.interactions.seekStepSeconds} 秒',
        icon: Icons.forward_rounded,
        onPressed: widget.enabled
            ? () {
                widget.interactions.seekBySetting(1);
                _show();
              }
            : null,
      ),
      _toolIcon(
        key: const ValueKey('player-previous'),
        tooltip: '上一集',
        icon: Icons.skip_previous_rounded,
        onPressed: widget.onPrevious,
      ),
      _toolIcon(
        key: const ValueKey('player-next'),
        tooltip: '下一集',
        icon: Icons.skip_next_rounded,
        onPressed: widget.onNext,
      ),
    ]);
  }

  Widget _bottomControls({
    required BoxConstraints constraints,
    required double volume,
    required double duration,
    required double position,
    required double buffered,
  }) {
    final width = constraints.maxWidth;
    final fullscreen = widget.fullscreen;
    final mobile = widget.swipeEnabled;
    final showEpisodes = fullscreen;
    final showSpeedQuality =
        mobile || fullscreen && width >= 720 || !fullscreen && width >= 560;
    final showPush =
        widget.onPush != null &&
        (mobile || fullscreen && width >= 860 || !fullscreen && width >= 680);
    final showCompare = fullscreen && width >= 820;
    final showVolume = !widget.swipeEnabled && width >= 360;
    return Align(
      alignment: Alignment.bottomCenter,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (mobile)
            _mobileControlRow(fullscreen: fullscreen)
          else
            _desktopControlRow(
              fullscreen: fullscreen,
              showEpisodes: showEpisodes,
              showSpeedQuality: showSpeedQuality,
              showPush: showPush,
              showCompare: showCompare,
              showVolume: showVolume,
              volume: volume,
            ),
          _progressRow(
            duration: duration,
            position: position,
            buffered: buffered,
          ),
        ],
      ),
    );
  }

  double _topChromeInset() {
    if (widget.fullscreen) {
      final top = MediaQuery.paddingOf(context).top;
      if (top <= 0) return 16;
      return (top + 16).clamp(40.0, 80.0);
    }
    if (widget.swipeEnabled) {
      return 10;
    }
    return 0;
  }

  double _bottomChromeInset() {
    if (widget.fullscreen) {
      return (MediaQuery.viewPaddingOf(context).bottom + 24).clamp(64.0, 104.0);
    }
    return 0;
  }

  Widget _progressRow({
    required double duration,
    required double position,
    required double buffered,
  }) {
    final timeStyle = TextStyle(
      fontSize: 12,
      color: Colors.white.withValues(alpha: .82),
      fontFeatures: const [FontFeature.tabularFigures()],
    );
    return Padding(
      padding: const EdgeInsets.fromLTRB(8, 0, 8, 2),
      child: SizedBox(
        height: 28,
        child: Row(
          children: [
            SizedBox(
              width: 43,
              child: Text(
                formatPosition(_seekValue ?? position),
                style: timeStyle,
                textAlign: TextAlign.end,
              ),
            ),
            Expanded(
              child: SliderTheme(
                data: SliderTheme.of(context).copyWith(
                  trackHeight: 3,
                  secondaryActiveTrackColor: Colors.white38,
                  thumbShape: const RoundSliderThumbShape(
                    enabledThumbRadius: 6,
                  ),
                  overlayShape: const RoundSliderOverlayShape(
                    overlayRadius: 14,
                  ),
                ),
                child: ContainedSlider(
                  slider: Slider(
                  key: const ValueKey('player-progress'),
                  value: (_seekValue ?? position).clamp(
                    0,
                    duration > 0 ? duration : 1,
                  ),
                  max: duration > 0 ? duration : 1,
                  secondaryTrackValue: buffered.clamp(
                    0,
                    duration > 0 ? duration : 1,
                  ),
                  semanticFormatterCallback: formatPosition,
                  onChangeStart: widget.enabled && duration > 0
                      ? (_) {
                          widget.interactions.cancel();
                          _hideTimer?.cancel();
                        }
                      : null,
                  onChanged: !widget.enabled || duration <= 0
                      ? null
                      : (value) {
                          _hideTimer?.cancel();
                          setState(() => _seekValue = value);
                        },
                  onChangeEnd: (value) {
                    if (widget.enabled && duration > 0) {
                      (widget.onSeek ?? widget.player.seek)(
                        Duration(milliseconds: (value * 1000).round()),
                      );
                    }
                    setState(() => _seekValue = null);
                    _show();
                  },
                )),
              ),
            ),
            AnimatedBuilder(
              animation: widget.interactions,
              builder: (context, _) => GestureDetector(
                key: const ValueKey('player-time-display'),
                behavior: HitTestBehavior.opaque,
                onTap: widget.interactions.cycleTimeDisplayMode,
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 4),
                  child: Text(
                    widget.interactions.timeDisplayLabel(),
                    style: timeStyle,
                  ),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _toolIcon({
    required Key key,
    required String tooltip,
    required IconData icon,
    required VoidCallback? onPressed,
    bool selected = false,
    GlobalKey? anchorKey,
  }) => _toolButton(
    key: key,
    tooltip: tooltip,
    onPressed: onPressed,
    selected: selected,
    anchorKey: anchorKey,
    child: Icon(icon, size: 22),
  );

  Widget _toolText({
    required Key key,
    required String tooltip,
    required String label,
    required VoidCallback? onPressed,
    double width = 52,
    GlobalKey? anchorKey,
  }) => _toolButton(
    key: key,
    tooltip: tooltip,
    onPressed: onPressed,
    anchorKey: anchorKey,
    visualWidth: width,
    child: Text(
      label,
      maxLines: 1,
      overflow: TextOverflow.ellipsis,
      textAlign: TextAlign.center,
    ),
  );

  Widget _toolButton({
    required Key key,
    required String tooltip,
    required Widget child,
    required VoidCallback? onPressed,
    bool selected = false,
    double visualWidth = 36,
    GlobalKey? anchorKey,
  }) {
    final scheme = Theme.of(context).colorScheme;
    final enabled = onPressed != null;
    final foreground = selected
        ? scheme.primary
        : Colors.white.withValues(alpha: enabled ? .92 : .36);
    final background = selected
        ? scheme.primary.withValues(alpha: .20)
        : Colors.black.withValues(alpha: .22);
    final border = selected
        ? scheme.primary.withValues(alpha: .62)
        : Colors.white.withValues(alpha: .08);
    final targetWidth = visualWidth < 40 ? 48.0 : visualWidth + 8;
    return Tooltip(
      key: anchorKey,
      message: tooltip,
      child: Semantics(
        button: true,
        enabled: enabled,
        label: tooltip,
        child: GestureDetector(
          key: key,
          behavior: HitTestBehavior.opaque,
          onTap: onPressed,
          child: SizedBox(
            width: targetWidth,
            height: 48,
            child: Center(
              child: AnimatedContainer(
                duration: const Duration(milliseconds: 120),
                width: visualWidth,
                height: 36,
                alignment: Alignment.center,
                decoration: BoxDecoration(
                  color: background,
                  borderRadius: BorderRadius.circular(18),
                  border: Border.all(color: border),
                ),
                child: IconTheme.merge(
                  data: IconThemeData(color: foreground, size: 22),
                  child: DefaultTextStyle.merge(
                    style: TextStyle(
                      color: foreground,
                      fontSize: 13.5,
                      height: 1,
                      fontWeight: FontWeight.w700,
                    ),
                    child: child,
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _toolGroup(List<Widget> children) =>
      Row(mainAxisSize: MainAxisSize.min, children: children);

  Widget _castTool(Key key) => _toolButton(
    key: key,
    tooltip: widget.pushBlocked ? '不可投屏（加密內容）' : '傳送播放（DLNA）',
    onPressed: widget.enabled && widget.onPush != null
        ? () => _panel(widget.onPush!)
        : null,
    child: widget.pushBlocked
        ? const Stack(
            clipBehavior: Clip.none,
            children: [
              Icon(Icons.cast_rounded, size: 22),
              Positioned(
                right: -5,
                bottom: -4,
                child: Icon(Icons.block_rounded, size: 13),
              ),
            ],
          )
        : const Icon(Icons.cast_rounded, size: 22),
  );

  Widget _clusteredToolRow(List<Widget> tools) => Row(
    children: [
      _playbackGroup(),
      const SizedBox(width: 8),
      Expanded(
        child: Align(
          alignment: Alignment.centerRight,
          child: FittedBox(fit: BoxFit.scaleDown, child: _toolGroup(tools)),
        ),
      ),
    ],
  );

  Widget _desktopControlRow({
    required bool fullscreen,
    required bool showEpisodes,
    required bool showSpeedQuality,
    required bool showPush,
    required bool showCompare,
    required bool showVolume,
    required double volume,
  }) {
    final tools = [
      if (showSpeedQuality) ...[
        _toolText(
          key: const ValueKey('player-speed'),
          anchorKey: _speedAnchorKey,
          tooltip: '倍速',
          label: '${widget.speed}x',
          onPressed: widget.enabled ? () => _anchoredPanel(_speedAnchorKey, widget.onSpeed) : null,
          width: 50,
        ),
        _toolText(
          key: const ValueKey('player-quality'),
          anchorKey: _qualityAnchorKey,
          tooltip: '畫質',
          label: widget.qualityLabel,
          onPressed: widget.enabled ? () => _anchoredPanel(_qualityAnchorKey, widget.onQuality) : null,
          width: 52,
        ),
      ],
      if (showPush) _castTool(const ValueKey('fullscreen-lan-push')),
      if (widget.onAspectRatio != null)
        _toolIcon(
          key: const ValueKey('player-aspect-ratio'),
          anchorKey: _aspectRatioAnchorKey,
          tooltip: '畫面比例：${widget.aspectRatioLabel}',
          icon: Icons.aspect_ratio_rounded,
          onPressed: widget.enabled
              ? () => _anchoredPanel(_aspectRatioAnchorKey, widget.onAspectRatio!)
              : null,
        ),
      if (widget.onSleepTimer != null)
        _toolIcon(
          key: const ValueKey('player-sleep-timer'),
          anchorKey: _sleepTimerAnchorKey,
          tooltip: '睡眠計時：${widget.sleepTimerLabel}',
          icon: Icons.bedtime_rounded,
          onPressed: widget.enabled
              ? () => _anchoredPanel(_sleepTimerAnchorKey, widget.onSleepTimer!)
              : null,
        ),
      if (widget.onCinemaMode != null)
        _toolIcon(
          key: const ValueKey('player-cinema-mode'),
          tooltip: widget.cinemaMode ? '退出電影模式' : '電影模式',
          icon: Icons.width_wide_rounded,
          selected: widget.cinemaMode,
          onPressed: widget.enabled ? widget.onCinemaMode : null,
        ),
      if (showEpisodes)
        _toolIcon(
          key: const ValueKey('player-episodes'),
          tooltip: '選集',
          icon: Icons.grid_view_rounded,
          onPressed: widget.enabled ? () => _panel(widget.onEpisodes) : null,
        ),
      if (showCompare) _enhancementCompareButton(),
      if (showVolume)
        _toolIcon(
          key: const ValueKey('player-volume'),
          tooltip: '音量',
          icon: volume == 0
              ? Icons.volume_off_rounded
              : Icons.volume_up_rounded,
          onPressed: widget.enabled
              ? () => _panel(() => _openVolume(volume))
              : null,
        ),
      if (widget.onPictureInPicture != null)
        _toolIcon(
          key: const ValueKey('player-picture-in-picture'),
          tooltip: widget.pictureInPictureTooltip,
          icon: Icons.picture_in_picture_alt_rounded,
          onPressed: widget.enabled
              ? () => _panel(widget.onPictureInPicture!)
              : null,
        ),
      _toolIcon(
        key: const ValueKey('player-fullscreen'),
        tooltip: fullscreen ? '退出全螢幕' : '全螢幕',
        icon: fullscreen
            ? Icons.fullscreen_exit_rounded
            : Icons.fullscreen_rounded,
        onPressed: widget.onFullscreen,
      ),
    ];
    return Padding(
      padding: const EdgeInsets.fromLTRB(8, 0, 8, 0),
      child: _clusteredToolRow(tools),
    );
  }

  Widget _mobileControlRow({required bool fullscreen}) {
    final tools = [
      _toolText(
        key: const ValueKey('player-speed'),
          anchorKey: _speedAnchorKey,
        tooltip: '倍速',
        label: '${widget.speed}x',
        onPressed: widget.enabled ? () => _anchoredPanel(_speedAnchorKey, widget.onSpeed) : null,
        width: 50,
      ),
      _toolText(
        key: const ValueKey('player-quality'),
          anchorKey: _qualityAnchorKey,
        tooltip: '畫質',
        label: widget.qualityLabel,
        onPressed: widget.enabled ? () => _anchoredPanel(_qualityAnchorKey, widget.onQuality) : null,
        width: 52,
      ),
      if (widget.onPush != null)
        _castTool(const ValueKey('fullscreen-lan-push')),
      if (widget.onAspectRatio != null)
        _toolIcon(
          key: const ValueKey('player-aspect-ratio'),
          anchorKey: _aspectRatioAnchorKey,
          tooltip: '畫面比例：${widget.aspectRatioLabel}',
          icon: Icons.aspect_ratio_rounded,
          onPressed: widget.enabled
              ? () => _anchoredPanel(_aspectRatioAnchorKey, widget.onAspectRatio!)
              : null,
        ),
      if (widget.onSleepTimer != null)
        _toolIcon(
          key: const ValueKey('player-sleep-timer'),
          anchorKey: _sleepTimerAnchorKey,
          tooltip: '睡眠計時：${widget.sleepTimerLabel}',
          icon: Icons.bedtime_rounded,
          onPressed: widget.enabled
              ? () => _anchoredPanel(_sleepTimerAnchorKey, widget.onSleepTimer!)
              : null,
        ),
      if (fullscreen)
        _toolIcon(
          key: const ValueKey('player-episodes'),
          tooltip: '選集',
          icon: Icons.grid_view_rounded,
          onPressed: widget.enabled ? () => _panel(widget.onEpisodes) : null,
        ),
      if (widget.onPictureInPicture != null)
        _toolIcon(
          key: const ValueKey('player-picture-in-picture'),
          tooltip: widget.pictureInPictureTooltip,
          icon: Icons.picture_in_picture_alt_rounded,
          onPressed: widget.enabled
              ? () => _panel(widget.onPictureInPicture!)
              : null,
        ),
    ];
    return Padding(
      padding: const EdgeInsets.fromLTRB(2, 0, 2, 0),
      child: _clusteredToolRow(tools),
    );
  }

  Future<void> _openVolume(double initialVolume) async {
    var volume = initialVolume.clamp(0.0, 100.0);
    await showGeneralDialog<void>(
      context: context,
      barrierDismissible: true,
      barrierLabel: MaterialLocalizations.of(context).modalBarrierDismissLabel,
      barrierColor: Colors.transparent,
      transitionDuration: const Duration(milliseconds: 140),
      pageBuilder: (dialogContext, animation, secondaryAnimation) =>
          StatefulBuilder(
            builder: (context, setState) => SafeArea(
              child: Align(
                alignment: Alignment.bottomRight,
                child: Padding(
                  padding: EdgeInsets.only(
                    right: widget.swipeEnabled ? 12 : 20,
                    bottom: widget.fullscreen ? 88 : 74,
                  ),
                  child: Material(
                    color: Colors.black.withValues(alpha: .88),
                    borderRadius: BorderRadius.circular(18),
                    child: SizedBox(
                      width: 62,
                      height: 192,
                      child: Column(
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          IconButton(
                            tooltip: volume == 0 ? '恢復音量' : '靜音',
                            constraints: const BoxConstraints.tightFor(
                              width: 44,
                              height: 40,
                            ),
                            padding: EdgeInsets.zero,
                            onPressed: () {
                              final next = volume == 0 ? 100.0 : 0.0;
                              setState(() => volume = next);
                              unawaited(widget.player.setVolume(next));
                              widget.onVolumeChanged?.call(next);
                            },
                            icon: Icon(
                              volume == 0
                                  ? Icons.volume_off_rounded
                                  : Icons.volume_up_rounded,
                              size: 22,
                              color: Colors.white,
                            ),
                          ),
                          SizedBox(
                            width: 44,
                            height: 112,
                            child: RotatedBox(
                              quarterTurns: -1,
                              child: SliderTheme(
                                data: SliderTheme.of(context).copyWith(
                                  trackHeight: 3,
                                  thumbShape: const RoundSliderThumbShape(
                                    enabledThumbRadius: 6,
                                  ),
                                  overlayShape: const RoundSliderOverlayShape(
                                    overlayRadius: 14,
                                  ),
                                ),
                                child: ContainedSlider(
                  slider: Slider(
                                  value: volume,
                                  max: 100,
                                  divisions: 20,
                                  onChanged: (value) {
                                    setState(() => volume = value);
                                    unawaited(widget.player.setVolume(value));
                                    widget.onVolumeChanged?.call(value);
                                  },
                                )),
                              ),
                            ),
                          ),
                          SizedBox(
                            height: 28,
                            child: Center(
                              child: Text(
                                '${volume.round()}%',
                                style: const TextStyle(
                                  color: Colors.white,
                                  fontSize: 12,
                                  fontFeatures: [FontFeature.tabularFigures()],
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
      transitionBuilder: (context, animation, secondaryAnimation, child) =>
          FadeTransition(
            opacity: animation,
            child: SlideTransition(
              position:
                  Tween<Offset>(
                    begin: const Offset(.04, .08),
                    end: Offset.zero,
                  ).animate(
                    CurvedAnimation(parent: animation, curve: Curves.easeOut),
                  ),
              child: child,
            ),
          ),
    );
  }

  Widget _enhancementCompareButton() {
    final enhancement = widget.enhancement;
    if (enhancement == null) return const SizedBox.shrink();
    return AnimatedBuilder(
      animation: enhancement,
      builder: (_, _) {
        if (!enhancement.canCompare) return const SizedBox.shrink();
        return _toolIcon(
          key: const ValueKey('player-enhancement-compare'),
          tooltip: enhancement.comparing ? '原畫對比中，點選恢復增強' : '原畫對比',
          icon: Icons.compare_rounded,
          onPressed: widget.enabled
              ? () {
                  widget.interactions.cancel();
                  unawaited(enhancement.toggleCompare());
                  _show();
                }
              : null,
          selected: enhancement.comparing,
        );
      },
    );
  }

  Widget _gestureFeedback() => AnimatedBuilder(
    animation: widget.interactions,
    builder: (context, _) {
      final hud = widget.interactions.hudState;
      final feedback = widget.interactions.feedback;
      if (hud.type == SwipeAction.brightness ||
          hud.type == SwipeAction.volume) {
        final isBrightness = hud.type == SwipeAction.brightness;
        final value = hud.value.clamp(0.0, 1.0);
        final percent = (value * 100).round();
        final icon = isBrightness
            ? value < 0.33
                ? Icons.brightness_low_rounded
                : value < 0.66
                    ? Icons.brightness_medium_rounded
                    : Icons.brightness_high_rounded
            : value <= 0
                ? Icons.volume_off_rounded
                : value < 0.5
                    ? Icons.volume_down_rounded
                    : Icons.volume_up_rounded;
        return IgnorePointer(
          child: Center(
            child: Container(
              width: 132,
              padding: const EdgeInsets.symmetric(vertical: 18, horizontal: 16),
              decoration: BoxDecoration(
                color: Colors.black.withValues(alpha: .75),
                borderRadius: BorderRadius.circular(16),
                border: Border.all(
                  color: Colors.white.withValues(alpha: .15),
                  width: 1,
                ),
                boxShadow: [
                  BoxShadow(
                    color: Colors.black.withValues(alpha: .4),
                    blurRadius: 18,
                    spreadRadius: 2,
                  ),
                ],
              ),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Icon(icon, color: Colors.white, size: 36),
                  const SizedBox(height: 14),
                  SizedBox(
                    width: 82,
                    height: 6,
                    child: ClipRRect(
                      borderRadius: BorderRadius.circular(3),
                      child: LinearProgressIndicator(
                        value: value,
                        backgroundColor: Colors.white24,
                        valueColor: const AlwaysStoppedAnimation<Color>(
                          Colors.white,
                        ),
                      ),
                    ),
                  ),
                  const SizedBox(height: 12),
                  Text(
                    (isBrightness ? '亮度 ' : '音量 ') + percent.toString() + '%',
                    style: const TextStyle(
                      color: Colors.white,
                      fontSize: 14,
                      fontWeight: FontWeight.bold,
                      letterSpacing: 0.5,
                    ),
                  ),
                ],
              ),
            ),
          ),
        );
      }
      if (hud.type == SwipeAction.zoom) {
        final percent = playerZoomPercentage(hud.value);
        return IgnorePointer(
          child: Center(
            child: Container(
              key: const ValueKey('player-zoom-percentage'),
              padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 16),
              decoration: BoxDecoration(
                color: Colors.black.withValues(alpha: .78),
                borderRadius: BorderRadius.circular(14),
                border: Border.all(color: Colors.white.withValues(alpha: .15)),
              ),
              child: Text(
                '${percent}%',
                textAlign: TextAlign.center,
                style: const TextStyle(
                  color: Colors.white,
                  fontSize: 22,
                  fontWeight: FontWeight.bold,
                  fontFeatures: [FontFeature.tabularFigures()],
                ),
              ),
            ),
          ),
        );
      }
      if (feedback.isEmpty) return const SizedBox.shrink();
      return IgnorePointer(
        child: Align(
          alignment: const Alignment(0, -.5),
          child: Container(
            margin: const EdgeInsets.all(16),
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 10),
            decoration: BoxDecoration(
              color: Colors.black87,
              borderRadius: BorderRadius.circular(12),
              border: Border.all(color: Colors.white12),
            ),
            child: Text(
              feedback,
              textAlign: TextAlign.center,
              style: const TextStyle(fontSize: 14, fontWeight: FontWeight.w500),
            ),
          ),
        ),
      );
    },
  );
}
