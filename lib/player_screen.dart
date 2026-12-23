import 'dart:async';
import 'dart:io';
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:media_kit/media_kit.dart';
import 'package:media_kit_video/media_kit_video.dart';
import 'package:window_manager/window_manager.dart';

import 'app_layout.dart';
import 'app_orientation.dart';
import 'player_fullscreen_layout_policy.dart';
import 'app_theme.dart';
import 'back_safe_dialog.dart';
import 'core_bridge.dart';
import 'cast_screen.dart';
import 'google_cast.dart';
import 'desktop_mini_window_policy.dart';
import 'diary_service.dart';
import 'playback_diagnostics.dart';
import 'hongguo_official_link.dart';
import 'local_store.dart';
import 'models.dart';
import 'playback_loader.dart';
import 'playback_preloader.dart';
import 'playback_recovery.dart';
import 'playback_sustained_buffering.dart';
import 'playback_failure_panel.dart';
import 'android_tv_video_recovery.dart';
import 'android_tv_memory.dart';
import 'android_tv_blur_background.dart';
import 'android_tv_native_surface.dart';
import 'windows_egl_recovery.dart';
import 'playback_controls_visibility.dart';
import 'playback_preferences.dart';
import 'playback_startup_visibility.dart';
import 'playback_startup_sync.dart';
import 'playback_lifecycle_policy.dart';
import 'portrait_blur_policy.dart';
import 'luna_exo_player.dart';
import 'player_controls.dart';
import 'player_interactions.dart';
import 'player_gesture_policy.dart';
import 'player_menu.dart';
import 'episode_browser.dart';
import 'human_verification_browse.dart';
import 'television_controls.dart';
import 'widgets.dart';
import 'ui_localization.dart';
import 'lan_controller.dart';
import 'video_enhancement.dart';
import 'video_enhancement_preferences.dart';
import 'video_output_size.dart';

const _iosSampleBufferPipChannel = MethodChannel('duanju/mediakit_pip');

const _androidPlayerEngine = String.fromEnvironment(
  'DTV_ANDROID_PLAYER',
  // Keep the previously validated Android TV backend: MPV Embed + MediaCodec.
  // ExoPlayer remains available for controlled A/B testing.
  defaultValue: 'mpv_embed',
);

// Never leave the loading overlay spinning indefinitely if MPV does not
// complete the file-open future for an unavailable or stalled upstream stream.
const _playbackOpenTimeout = Duration(seconds: 10);
// Explicit candidate-build experiment; other artifacts retain the old start.
const _androidTvStartupSyncTrial = bool.fromEnvironment('DTV_TV_STARTUP_SYNC');
const _playbackCleanupTimeout = Duration(seconds: 5);
const _playbackStopTimeout = Duration(seconds: 4);
const _playbackReleaseTimeout = Duration(seconds: 3);
const _playbackPropertyTimeout = Duration(seconds: 3);
const _playbackSpeedTimeout = Duration(seconds: 3);

class PlayerScreen extends StatefulWidget {
  const PlayerScreen({
    super.key,
    required this.detail,
    required this.initialIndex,
    required this.repository,
    required this.store,
    this.initialPosition = 0,
    this.preparedPlan,
    this.localOnly = false,
    this.allowOnlineFallback = true,
    this.mediaId,
    this.playerFactory,
    this.videoBuilder,
    this.handoff,
    this.recoveryRestarted = false,
    this.windowsSoftwareRenderingOverride = false,
    this.androidTvVideoPathOverride,
    this.androidTvNativeSurfaceReturnPath,
    this.previousAndroidPlayerDisposed,
    this.initialPlayWhenReady = true,
    this.initialForceOnline = false,
    this.desktopMiniPlayer = false,
    this.onBackOverride,
    this.onProgress,
    this.onPlaybackDisposed,
  });
  final DramaDetail detail;
  final int initialIndex;
  final double initialPosition;

  /// A detail-page pre-resolved plan transferred to the playback screen.
  final PlaybackPlan? preparedPlan;
  final bool localOnly;
  final bool allowOnlineFallback;
  final String? mediaId;
  final AppRepository repository;
  final LocalStore store;
  final LanIncomingPlayback? handoff;

  /// True when this screen is hosted in the independent desktop mini-player.
  final bool desktopMiniPlayer;

  /// Allows the mini-player host to restore the paused main window.
  final VoidCallback? onBackOverride;

  /// Reports the current episode and playback position to the paired window.
  final void Function(int index, double position)? onProgress;

  /// Called only after this screen's native player has been fully disposed.
  /// Desktop PiP uses it to avoid starting the main MPV instance too early.
  final VoidCallback? onPlaybackDisposed;

  /// True after the one automatic clean-player restart has already been used.
  final bool recoveryRestarted;
  // A one-session fallback; do not permanently change the user's decoder setting.
  final bool windowsSoftwareRenderingOverride;
  // Session-only fallback, never a persisted decoder preference.
  final AndroidTvVideoPath? androidTvVideoPathOverride;
  final AndroidTvVideoPath? androidTvNativeSurfaceReturnPath;
  final Future<bool>? previousAndroidPlayerDisposed;
  final bool initialPlayWhenReady;
  final bool initialForceOnline;
  @visibleForTesting
  final Player Function()? playerFactory;
  @visibleForTesting
  final Widget Function(Widget controls)? videoBuilder;
  @override
  State<PlayerScreen> createState() => _PlayerScreenState();
}

class _PlayerScreenState extends State<PlayerScreen>
    with WidgetsBindingObserver {
  late final Player _player;
  late final VideoController? _video;
  VideoOutputSizeAdapter? _videoOutputSize;
  late final VideoEnhancementController _enhancement;
  late final PlaybackLoader _loader;
  late final PlaybackPreloader _preloader;
  bool _preloadEnabled = true;
  AndroidTvMemory _androidTvMemory = const AndroidTvMemory();
  String _actualPlaybackInfo = '等待播放器回報';
  bool _actualPlaybackInfoBusy = false;
  Future<void>? _activeNormalPlay;
  (int, double, int, bool, bool, bool)? _activeNormalPlayKey;
  int _seekSequence = 0;
  late final PlayerInteractions _interactions;
  final _playerFocus = FocusNode(debugLabel: 'player-surface');
  final _videoPaneKey = GlobalKey();
  final GlobalKey<TelevisionControlsState> _televisionControlsKey =
      GlobalKey<TelevisionControlsState>();
  final _menuRevision = ValueNotifier<int>(0);
  final List<StreamSubscription<dynamic>> _subscriptions = [];
  final _recovery = PlaybackRecovery();
  final _recoveryStability = PlaybackRecoveryStability();
  bool _recoveryBudgetPendingReset = false;
  Object _lanIdentity = Object();
  bool _handoffOwned = true;
  double? _lanFirstPosition;
  String? _savedProgressKey;
  final _health = PlaybackHealth();
  final _sustainedBuffering = PlaybackSustainedBuffering();
  bool _bufferRecoveryActive = false;
  int? _bufferRecoveryQuality;
  Timer? _saveTimer;
  Timer? _healthTimer;
  Timer? _syncDiagnosticTimer;
  Timer? _framePacingDiagnosticTimer;
  bool _framePacingDiagnosticBusy = false;
  final Map<String, int> _framePacingLastCounters = {};
  DateTime? _framePacingLastSampleAt;
  Duration? _framePacingLastPosition;
  bool? _framePacingLastBuffering;
  bool? _lastPlaybackBuffering;
  Timer? _loadingOverlayTimer;
  bool _showLoadingOverlay = false;
  Timer? _errorTimer;
  bool _suppressVolumePersistence = false;
  late final PlaybackVolumeMemory _volumeMemory;
  Future<void> _initialVolumeReady = Future<void>.value();
  Timer? _pictureInPictureExitTimer;
  Timer? _androidPipSurfaceRefreshTimer;
  bool _androidPipSurfaceRestorePending = false;
  Future<void> _operations = Future<void>.value();
  late int _index;
  late final int _profileEpoch;
  int _openedIndex = -1;
  int _generation = 0;
  final _startupSyncGate = PlaybackStartupSyncGate();
  static final _startupSyncSession = PlaybackStartupSyncSession();
  int _requestedQuality = 0;
  bool _loading = true;
  bool _forceOnline = false;
  bool _localFailure = false;
  // iOS opens poster playback directly in the fullscreen video surface.
  // The orientation controller is synchronized once layout dependencies exist.
  bool _fullscreen = true;
  bool _initialFullscreenApplied = false;
  bool _automaticFullscreenSuppressed = false;
  bool _panelOpen = false;
  bool _failureActionBusy = false;
  DateTime? _lastNestedRoutePopAt;
  int _mobileTab = 0;
  bool _autoAdvance = true;
  bool _advancingOfficialSeason = false;
  bool _showTelevisionClock = true;
  Timer? _sleepTimer;
  int _sleepMinutes = 0;
  bool _sleepAtEpisodeEnd = false;
  bool? _systemFullscreen;
  Orientation? _lastOrientation;
  bool _closed = false;
  bool _acceptErrors = false;
  bool _foreground = true;
  bool _playIntent = true;
  bool _showControlsOnPlaybackReady = true;
  bool _pendingError = false;
  bool _pictureInPictureSupported = false;
  bool _pictureInPictureActive = false;
  bool _pictureInPictureRequested = false;
  bool _pictureInPictureHandlerInstalled = false;
  bool _pictureInPictureHandoff = false;
  bool _pictureInPictureResumePlaying = false;
  bool _pictureInPictureRestoreBusy = false;
  bool _iosAutoPictureInPicturePrepared = false;
  bool _iosVideoToolboxSoftwareFallbackApplied = false;
  Future<void> _iosAutomaticPipPreparationQueue = Future<void>.value();
  String? _iosPictureInPicturePreparationSignature;
  int _iosPictureInPicturePreparationEpoch = 0;
  int _pictureInPictureSurfaceRevision = 0;
  int? _pendingPictureInPictureRestorePositionMs;
  double _pictureInPictureResumePosition = 0;
  String? _pictureInPictureStateSignature;
  AppLifecycleState _lifecycleState = AppLifecycleState.resumed;
  String _loadingMessage = '正在準備播放';
  String? _error;
  // supjav verification wall (Chen 2026-12-23): the native
  // resolve re-reads the detail page and can answer HTTP 403
  // demanding browser verification. That routes into the
  // in-app WebView (user verifies, playback auto-continues)
  // instead of the「暫時無法播放…請在 N 秒後重試」dead end;
  // while pending, retry reopens verification, never the
  // native resolve that just walled.
  bool _verificationPending = false;
  bool _verificationRouting = false;
  String _hongguoAuthorizationCode = '';
  String? _lastPlaybackError;
  String? _saveWarning;
  PlaybackPlan? _plan;
  double _speed = 1;
  bool _portraitBlurBackground = false;
  double _aspectRatio = 9 / 16;
  PlaybackAspectRatio _playbackAspectRatio = PlaybackAspectRatio.automatic;
  double _resumePosition = 0;
  bool _rotating = false;
  bool _television = false;
  FormFactor _formFactor = FormFactor.phone;
  TelevisionDecoder _televisionDecoder = TelevisionDecoder.automatic;
  late final bool _useMpvEmbedForThisPlayer;
  AndroidTvVideoPath? _androidTvVideoPath;
  DtvNativeSurface? _nativeTvSurface;
  bool _nativeTvSurfaceTestAvailable = false;
  final _nativeTvSurfaceSyncGuard = AndroidTvFallbackSyncGuard();
  int _nativeTvWrongOutputSamples = 0;
  int? _androidTvVideoFailureGeneration;
  int? _androidTvCopyConfirmationGeneration;
  final _androidTvCopySyncGuard = AndroidTvFallbackSyncGuard();
  final _androidTvSoftwareSyncGuard = AndroidTvFallbackSyncGuard();
  final _androidTvBlurGuard = AndroidTvBlurPerformanceGuard();
  int? _androidTvSoftwareConfirmationGeneration;
  bool _androidTvBlurSuppressed = false;
  int _androidTvFallbackSyncEpoch = 0;
  Completer<bool>? _androidPlayerDisposal;
  bool get _androidTvVideoFailed =>
      _androidTvVideoFailureGeneration == _generation;
  bool get _canRecreateAndroidTvVideo =>
      _androidTvVideoPath != null &&
      widget.handoff == null &&
      !widget.desktopMiniPlayer &&
      widget.playerFactory == null &&
      widget.videoBuilder == null;
  late final bool _windowsSoftwareRendering;
  bool _windowsEglFailure = false;
  bool _windowsEglFailureLogged = false;
  bool _windowsHwdecInteropDisabled = false;
  final _windowsEglRecovery = WindowsEglRecovery();
  static const _windowsSoftwareRenderingKey = 'windowsSoftwareVideoRendering';
  static bool _windowsEglStartupFailedThisRun = false;
  static final _windowsStartupSurfaceFailures = WindowsStartupSurfaceFailures();
  bool _countedStartupSurfaceFailure = false;
  bool _countedSoftwareSuccess = false;
  // The user's saved enhancement choice, kept while software rendering
  // forces GLSL enhancement off for this controller only.
  VideoEnhancementPreferences _savedEnhancementPreferences =
      const VideoEnhancementPreferences();
  bool _tvDecoderPolicyMigrated = false;
  bool _portraitBlurDefaultMigrationRequested = false;
  // Android MPV Embed renders MediaCodec frames into the Flutter Texture
  // Registry surface. Portrait blur can composite that same texture twice
  // without switching to mediacodec-copy or creating another decoder.
  // ExoPlayer does not expose MPV decoder properties.
  bool get _mpvEmbedBackend => _useMpvEmbedForThisPlayer;
  bool get _televisionDecoderApplies =>
      Platform.isAndroid && _television && _player.platform is NativePlayer;
  bool get _televisionRenderingApplies =>
      Platform.isAndroid && _television && _player.platform is NativePlayer;
  bool get _displaySyncDiagnosticsApplies =>
      Platform.isWindows || _televisionDecoderApplies;
  AppOrientationController? _orientationController;
  bool get _pictureInPictureVisible =>
      _pictureInPictureActive ||
      _pictureInPictureRequested ||
      (Platform.isIOS &&
          _iosAutoPictureInPicturePrepared &&
          _lifecycleState != AppLifecycleState.resumed);
  bool get _desktopMiniPlayerSupported => supportsDesktopMiniPlayer(
    isWindows: Platform.isWindows,
    isMacOS: Platform.isMacOS,
    secondaryPlayer: widget.desktopMiniPlayer,
  );
  bool _desktopMiniActive = false;
  bool _desktopMiniHovered = false;
  bool _cinemaMode = false;
  double? _desktopMiniSeekValue;
  Rect? _desktopMiniRestoreBounds;
  bool _desktopMiniWasMaximized = false;
  bool _desktopMiniWasFullscreen = false;
  bool get _canUsePictureInPicture =>
      widget.store.playbackPreferences.pictureInPictureEnabled &&
      supportsPictureInPicture(
        android: defaultTargetPlatform == TargetPlatform.android,
        ios: defaultTargetPlatform == TargetPlatform.iOS,
        systemSupported: _pictureInPictureSupported,
        television: _television,
      );
  bool get _mobile => _formFactor == FormFactor.phone;
  VideoEnhancementController? get _enhancementForUi =>
      _enhancement.supported ? _enhancement : null;
  PlaybackPreferences get _preferences => PlaybackPreferences(
    speed: _speed,
    quality: _requestedQuality,
    autoAdvance: _autoAdvance,
    preload: _preloadEnabled,
    enhancement: _windowsSoftwareRendering
        ? _savedEnhancementPreferences
        : _enhancement.preferences,
    portraitBlurBackground: _portraitBlurBackground,
    televisionDecoder: _televisionDecoder,
    autoPictureInPicture: widget.store.playbackPreferences.autoPictureInPicture,
    aspectRatio: _playbackAspectRatio,
    desktopAlwaysOnTop: widget.store.playbackPreferences.desktopAlwaysOnTop,
    showTelevisionClock: _showTelevisionClock,
    autoFullscreen: widget.store.playbackPreferences.autoFullscreen,
    stripAds: widget.store.playbackPreferences.stripAds,
    keyboardShortcutsEnabled:
        widget.store.playbackPreferences.keyboardShortcutsEnabled,
    pictureInPictureEnabled:
        widget.store.playbackPreferences.pictureInPictureEnabled,
  );
  int get _actualVideoQuality =>
      videoQualityShortEdge(videoDisplaySize(_player.state.videoParams)) ?? 0;

  String get _qualityLabel {
    final plan = _plan;
    final actual = _actualVideoQuality;
    if (plan?.local == true) {
      return actual > 0 ? '本機 ${actual}P' : '本機原畫';
    }
    if (actual > 0) return '${actual}P';
    if ((plan?.quality ?? 0) > 0) return '${plan!.quality}P';
    return _requestedQuality > 0 ? '指定 ${_requestedQuality}P' : '自動';
  }

  String get _session => _plan?.session ?? '';
  double get _currentPosition =>
      _openedIndex == _index && _player.state.position.inMilliseconds > 0
      ? _player.state.position.inMilliseconds / 1000
      : _resumePosition;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _index = widget.initialIndex;
    if (widget.previousAndroidPlayerDisposed != null) {
      _showLoadingOverlay = true;
      _loadingMessage = widget.androidTvVideoPathOverride == AndroidTvVideoPath.nativeSurface
          ? '正在啟動 SurfaceView 硬解測試'
          : '正在切換相容解碼方式';
    }
    _forceOnline = widget.initialForceOnline;
    _profileEpoch = widget.handoff?.profileEpoch ?? widget.store.profileEpoch;
    _volumeMemory = PlaybackVolumeMemory(
      initial: widget.store.playerVolume,
      save: widget.store.setPlayerVolume,
    );
    final preferences = widget.store.playbackPreferences;
    _fullscreen = preferences.autoFullscreen;
    _automaticFullscreenSuppressed = !preferences.autoFullscreen;
    if (Platform.isWindows || Platform.isMacOS) {
      unawaited(
        windowManager
            .setAlwaysOnTop(
              widget.desktopMiniPlayer ? true : preferences.desktopAlwaysOnTop,
            )
            .catchError((Object error) {
              DiaryService.add(
                '[Window] always_on_top_apply_failed error=${playbackDiagnosticError(error)}',
              );
            }),
      );
    }
    _savedEnhancementPreferences = preferences.enhancement;
    _speed = preferences.speed;
    _requestedQuality = preferences.quality;
    _autoAdvance = preferences.autoAdvance;
    _televisionDecoder = preferences.televisionDecoder;
    _playbackAspectRatio = preferences.aspectRatio;
    _showTelevisionClock = preferences.showTelevisionClock;
    // Preserve the previously validated Android TV MPV Embed + MediaCodec path.
    // ExoPlayer remains opt-in through DTV_ANDROID_PLAYER=exo for A/B tests.
    final inheritedLayout = context.getInheritedWidgetOfExactType<AppLayout>();
    final isTelevisionLayout =
        inheritedLayout?.formFactor == FormFactor.television ||
        (inheritedLayout?.formFactor == null &&
            inheritedLayout?.television == true);
    final isAndroidEmulator =
        Platform.isAndroid && inheritedLayout?.detectedEmulator == true;
    final useEmulatorDirectSurface =
        isAndroidEmulator &&
        _androidPlayerEngine != 'exo' &&
        widget.playerFactory == null &&
        widget.videoBuilder == null;
    _preloadEnabled = preferences.preloads(television: isTelevisionLayout);
    // Keep MPV Embed + MediaCodec for Android TV even when blur is enabled.
    // The blur is composed from the same Flutter Texture Registry output;
    // it must never force the mediacodec-copy path that caused TV A/V drift.
    _portraitBlurBackground = preferences.portraitBlurBackground;
    // Scope fallbacks to real Android TV MPV controllers.
    if (Platform.isAndroid &&
        isTelevisionLayout &&
        !isAndroidEmulator &&
        _androidPlayerEngine == 'mpv_embed' &&
        widget.playerFactory == null &&
        widget.videoBuilder == null) {
      _nativeTvSurfaceTestAvailable = androidTvNativeSurfaceAllowed(
        candidateBuild: androidTvNativeSurfaceTestBuild,
        android: Platform.isAndroid,
        television: isTelevisionLayout,
        emulator: isAndroidEmulator,
        mpv: _androidPlayerEngine == 'mpv_embed',
        customPlayer: widget.playerFactory != null || widget.videoBuilder != null ||
            widget.handoff != null || widget.desktopMiniPlayer,
      );
      final override = widget.androidTvVideoPathOverride;
      _androidTvVideoPath = override == AndroidTvVideoPath.nativeSurface &&
              !_nativeTvSurfaceTestAvailable
          ? null
          : override;
      _androidTvVideoPath ??= androidTvInitialVideoPath(
            preferences.televisionDecoder,
            preferCopy: _hasLearnedAndroidTvCopy,
            preferSoftware: _hasLearnedAndroidTvSoftware,
          );
      if (widget.androidTvVideoPathOverride == null &&
          _androidTvVideoPath == AndroidTvVideoPath.copy) {
        DiaryService.add('[VideoOutput] android_tv_copy_preferred learned=true');
      } else if (widget.androidTvVideoPathOverride == null &&
          preferences.televisionDecoder == TelevisionDecoder.automatic &&
          _androidTvVideoPath == AndroidTvVideoPath.software) {
        DiaryService.add('[VideoOutput] android_tv_software_preferred learned=true');
      }
    }
    if (_androidTvVideoPath == AndroidTvVideoPath.nativeSurface) {
      _nativeTvSurface = DtvNativeSurface(
        onLost: () => _nativeSurfaceFailure('surface_lost'),
        onCheckpoint: (stage) => DiaryService.checkpoint(
          '[VideoOutput] native_surface_test_checkpoint stage=$stage',
        ),
      );
    }
    _useMpvEmbedForThisPlayer = _androidTvVideoPath != null
        ? _androidTvVideoPath == AndroidTvVideoPath.embed ||
            _androidTvVideoPath == AndroidTvVideoPath.nativeSurface
        : useEmulatorDirectSurface ||
        shouldUseMpvEmbedForPlayback(
          android: Platform.isAndroid,
          television: isTelevisionLayout,
          mpvEmbedConfigured: _androidPlayerEngine == 'mpv_embed',
          softwareDecoderSelected:
              preferences.televisionDecoder == TelevisionDecoder.software,
          customPlayer:
              widget.playerFactory != null || widget.videoBuilder != null,
        );
    _loader = PlaybackLoader(widget.repository);
    _preloader = PlaybackPreloader(
      widget.repository,
      prepareDelay: const Duration(milliseconds: 50),
    );
    widget.store.addListener(_accessChanged);
    final useMpvEmbed = _mpvEmbedBackend;
    final useExoPlayer = shouldUseExoPlayerForAndroidPlayback(
      android: Platform.isAndroid,
      television: isTelevisionLayout,
      exoConfigured: _androidPlayerEngine == 'exo',
      customPlayer: widget.videoBuilder != null || widget.playerFactory != null,
    );
    _player =
        widget.playerFactory?.call() ??
        (useExoPlayer
            ? LunaExoPlayer()
            : Player(
                configuration: PlayerConfiguration(
                  bufferSize: 32 * 1024 * 1024,
                  logLevel: MPVLogLevel.error,
                  // Windows hwdec is d3d11va-copy (copy-back) or software;
                  // neither needs a hwdec interop backend. Disable interop
                  // probing before VideoController creates the render
                  // context (post-frame), so libmpv does not probe
                  // dxva2-egl and log "Failed to create EGL surface" on
                  // ANGLE/driver combinations where that probe fails
                  // despite normal playback.
                  ready: _disableWindowsHwdecInterop,
                ),
              ));
    _initialVolumeReady = _television
        ? Future<void>.value()
        : _player.setVolume(widget.store.playerVolume);
    if (!_television) {
      _subscriptions.add(_player.stream.volume.listen(_rememberVolume));
    }
    final exoPlayer = _player is LunaExoPlayer;
    DiaryService.add(
      '[Player] backend=${exoPlayer
          ? 'video_player/ExoPlayer'
          : useMpvEmbed
          ? 'media_kit/MPV (mediacodec_embed)'
          : 'media_kit/MPV'} '
      'android-surface-after-video-params=${Platform.isAndroid ? false : 'default'} '
      'emulatorDirectSurface=$useEmulatorDirectSurface '
      'androidTvPath=${_androidTvVideoPath?.name ?? 'n/a'}',
    );
    _windowsSoftwareRendering =
        Platform.isWindows &&
        (widget.windowsSoftwareRenderingOverride ||
            windowsSoftwareRenderingForStartup(
              savedPreference: widget.store.preferences.getBool(
                _windowsSoftwareRenderingKey,
              ),
              previousStartupEglFailure:
                  _windowsEglStartupFailedThisRun ||
                  _windowsStartupSurfaceFailures.preferSoftware,
            ));
    if (Platform.isWindows) {
      DiaryService.add(
        '[VideoOutput] windows_rendering=${_windowsSoftwareRendering ? 'software' : 'hardware'} initial_hwdec=${_windowsSoftwareRendering ? 'no' : 'd3d11va-copy'}',
      );
    }
    // Subscribe before VideoController can initialize its native EGL surface.
    // Keep this Windows-only observation independent of the general log handler.
    if (Platform.isWindows) {
      _subscriptions.add(
        _player.stream.log.listen((log) {
          if (!_closed &&
              windowsEglProbeFailureLog(prefix: log.prefix, text: log.text)) {
            _windowsEglFailure = true;
            // Count only an actual playback failure: a media plan must
            // exist. A resolve failure without a plan (paywall, browser
            // verification, dead source) must not push later, unrelated
            // playback into software rendering.
            if (!_closed &&
                !_windowsSoftwareRendering &&
                _plan != null &&
                _plan!.url.isNotEmpty &&
                !_countedStartupSurfaceFailure &&
                widget.playerFactory == null &&
                widget.videoBuilder == null &&
                !widget.desktopMiniPlayer) {
              _countedStartupSurfaceFailure = true;
              _windowsStartupSurfaceFailures.recordFailure();
              DiaryService.add(
                '[VideoOutput] windows_startup_surface_failure count=${_windowsStartupSurfaceFailures.count} prefer_software=${_windowsStartupSurfaceFailures.preferSoftware}',
              );
            }
            if (!_windowsEglFailureLogged) {
              _windowsEglFailureLogged = true;
              DiaryService.add(
                '[VideoOutput] windows_egl_probe_failure generation=$_generation phase=${_plan == null ? 'before_media' : 'media_prepared'} interop_disabled=$_windowsHwdecInteropDisabled',
              );
            }
          }
        }),
      );
    }
    _video = widget.videoBuilder == null && !exoPlayer && _nativeTvSurface == null
        ? VideoController(
            _player,
            configuration: VideoControllerConfiguration(
              enableHardwareAcceleration:
                  !Platform.isIOS && !_windowsSoftwareRendering,
              vo: _androidTvVideoPath?.vo ??
                  (useMpvEmbed ? 'mediacodec_embed' : null),
              // Set the existing Windows D3D11VA copy policy at controller
              // initialization, not only later when opening media. The
              // stock renderer's EGL surface still needs real-device validation.
              hwdec: _androidTvVideoPath?.hwdec ??
                  (useMpvEmbed
                  ? 'mediacodec'
                  : Platform.isWindows
                  ? (_windowsSoftwareRendering ? 'no' : 'd3d11va-copy')
                  : null),
              // Prevent Android video decoding from racing a late Surface.
              // The real-device log showed the codec start before Surface availability.
              androidAttachSurfaceAfterVideoParameters: Platform.isAndroid
                  ? false
                  : null,
            ),
          )
        : null;
    if (shouldAdjustWindowsVideoOutput(
          isWindows: Platform.isWindows,
          desktopMiniPlayer: widget.desktopMiniPlayer,
        ) &&
        _video != null &&
        _player.platform is NativePlayer) {
      _videoOutputSize = VideoOutputSizeAdapter(
        _video!,
        onFailure: () => DiaryService.add('[MPV] output-size-update=failed'),
      );
      unawaited(
        _videoOutputSize!.initialize().catchError((Object error) {
          DiaryService.add('[MPV] output-size-initialize=failed error=$error');
        }),
      );
    }
    _enhancement = VideoEnhancementController(
      player: _player,
      video: _video,
      // Keep the independently resizable mini-player on native MPV output
      // sizing. Its Flutter texture scales with the window; shader/output-size
      // reconfiguration during WM_SIZE is not needed in this compact surface.
      // Software rendering also forces GLSL enhancement off (striping /
      // CPU cost); the saved choice is preserved in
      // _savedEnhancementPreferences and restored on hardware rendering.
      preferences: widget.desktopMiniPlayer || _windowsSoftwareRendering
          ? const VideoEnhancementPreferences()
          : preferences.enhancement,
      category: widget.detail.drama.category,
      tags: widget.detail.drama.tags,
    );
    _interactions = PlayerInteractions(
      player: _player,
      available: () =>
          !_closed &&
          widget.store.profileEpoch == _profileEpoch &&
          !_loading &&
          _error == null &&
          _foreground &&
          !_panelOpen,
      baseSpeed: () => _speed,
      onTogglePlayback: _togglePlayback,
      onSeek: _seekTo,
      onFullscreen: _rotate,
      onEpisode: (direction) {
        final next = _index + direction;
        if (next < 0) return '已經是第一集';
        if (next >= widget.detail.episodes.length) return '已經是最後一集';
        unawaited(_play(next));
        return episodeOptionLabel(widget.detail.episodes[next]);
      },
    );
    _playerFocus.addListener(() {
      if (!_playerFocus.hasPrimaryFocus && !_closed) _interactions.cancel();
    });
    // Player shortcuts must work on desktop even after the user clicks
    // an episode/control button, which moves primary focus away from
    // the player surface. A hardware-keyboard handler sees keys before
    // focus dispatch; _playerHardwareKey guards television, open
    // panels/dialogs and text input so typing is never hijacked.
    HardwareKeyboard.instance.addHandler(_playerHardwareKey);
    _configurePictureInPicture();
    _subscriptions.add(
      _player.stream.error.listen((error) {
        final safeError = playbackDiagnosticError(error);
        _lastPlaybackError = safeError;
        DiaryService.add(
          '[Recovery] player_error error=$safeError generation=$_generation accepted=$_acceptErrors',
        );
        if (_enhancement.handlePlaybackError(error)) return;
        if (!_closed && _acceptErrors && mounted && error.trim().isNotEmpty) {
          _queueRecovery(reason: 'player_error');
        }
      }),
    );
    _subscriptions.add(
      _player.stream.log.listen((log) {
        if (_closed ||
            !playbackDiagnosticLogRelevant(
              level: log.level,
              prefix: log.prefix,
              text: log.text,
            )) {
          return;
        }
        final text = playbackDiagnosticLogText(log.text);
        if (text.isEmpty) return;
        DiaryService.add(
          '[MPV] level=${log.level} prefix=${playbackDiagnosticLogText(log.prefix)} generation=$_generation text=$text',
        );
        if (_canRecreateAndroidTvVideo &&
            _plan != null &&
            androidTvVideoFailureLog(
              level: log.level,
              prefix: log.prefix,
              text: log.text,
            )) {
          if (!_androidTvVideoFailed) {
            _androidTvVideoFailureGeneration = _generation;
            _lastPlaybackError = text;
            DiaryService.add(
              '[VideoOutput] android_tv_video_failure path=${_androidTvVideoPath!.name} generation=$_generation',
            );
          }
          // Retain failures logged before open() returns; queue after open too.
          _queueRecovery(reason: 'android_tv_video_failure');
        }
        final lowerLog = log.text.toLowerCase();
        if (Platform.isIOS &&
            !_iosVideoToolboxSoftwareFallbackApplied &&
            log.prefix.toLowerCase().contains('ffmpeg/video') &&
            lowerLog.contains('hevc:') &&
            (lowerLog.contains('invalid session') ||
                lowerLog.contains('hardware accelerator failed'))) {
          _iosVideoToolboxSoftwareFallbackApplied = true;
          unawaited(
            _switchIosToSoftwareVideoDecoding(
              reason: playbackDiagnosticLogText(log.text),
            ),
          );
        }
        if (_acceptErrors &&
            mounted &&
            playbackDiagnosticLogRequiresRecovery(
              level: log.level,
              prefix: log.prefix,
              text: log.text,
            )) {
          DiaryService.add(
            '[Recovery] demuxer_open_failure generation=$_generation',
          );
          _queueRecovery(reason: 'demuxer_open_error');
        }
      }),
    );
    _subscriptions.add(
      _player.stream.completed.listen((completed) {
        if (completed &&
            !_loading &&
            !_closed &&
            _acceptErrors &&
            _error == null) {
          final duration = _player.state.duration;
          DiaryService.add(
            '[Play] media_completed generation=$_generation '
            'source=${widget.detail.drama.source} '
            'durationMs=${duration.inMilliseconds} '
            'positionMs=${_player.state.position.inMilliseconds}',
          );
          if (playbackCompletionNeedsRecovery(
            duration: duration,
            position: _player.state.position,
          )) {
            _queueRecovery(reason: 'early_completion');
          } else if (_plan?.fullEpisodeUnverified == true) {
            DiaryService.add(
              '[Play] auto_advance_skipped reason=full_episode_unverified',
            );
            _preloader.clear();
            _playIntent = false;
            _interactions.cancel();
            if (_sleepAtEpisodeEnd) _clearSleepTimer();
            unawaited(_player.pause());
            _menuRevision.value++;
            _notice('公開影片已播完，尚未確認為完整正片');
          } else if (_sleepAtEpisodeEnd) {
            _clearSleepTimer();
            _playIntent = false;
            _interactions.cancel();
            unawaited(_player.pause());
            unawaited(_saveProgress(flush: true));
            _menuRevision.value++;
            _notice('本集已結束，睡眠計時已停止播放');
          } else if (_autoAdvance &&
              _foreground &&
              !_panelOpen &&
              _index + 1 < widget.detail.episodes.length) {
            _play(_index + 1, showControlsOnReady: false);
          } else if (_autoAdvance &&
              _foreground &&
              !_panelOpen &&
              widget.mediaId == null &&
              !widget.desktopMiniPlayer &&
              widget.detail.drama.source == 'hongguo') {
            _playIntent = false;
            _interactions.cancel();
            unawaited(_player.pause());
            unawaited(_advanceOfficialSeason());
          } else {
            _playIntent = false;
            _interactions.cancel();
            unawaited(_player.pause());
            unawaited(_saveProgress(flush: true));
          }
        }
      }),
    );
    _subscriptions.add(
      _player.stream.position.listen((position) {
        if (!_closed &&
            _openedIndex == _index &&
            _plan?.fullEpisodeUnverified != true &&
            position > Duration.zero) {
          _resumePosition = position.inMilliseconds / 1000;
          widget.onProgress?.call(_index, _resumePosition);
        }
        _syncPreload();
        _finishStartupOverlayWhenVideoIsVisible('position');
        _acknowledgeHandoff();
      }),
    );
    for (final stream in [
      _player.stream.duration,
      _player.stream.buffer,
      _player.stream.playing,
      _player.stream.buffering,
      _player.stream.rate,
      _player.stream.completed,
    ]) {
      _subscriptions.add(
        stream.listen((_) {
          final state = _player.state;
          if (!state.playing || state.buffering || state.completed ||
              (state.rate - 1).abs() > 0.01) {
            _resetAndroidTvFallbackSync();
          }
          _syncPreload();
          _finishStartupOverlayWhenVideoIsVisible('player_state');
          _acknowledgeHandoff();
        }),
      );
    }
    _subscriptions.add(
      _player.stream.buffering.listen((buffering) {
        if (_closed ||
            _loading ||
            _openedIndex != _index ||
            _lastPlaybackBuffering == buffering) {
          return;
        }
        _lastPlaybackBuffering = buffering;
        final state = _player.state;
        final bufferedAhead = playbackBufferedAheadMilliseconds(
          position: state.position,
          bufferedEnd: state.buffer > Duration.zero ? state.buffer : null,
        );
        final backend = _player is LunaExoPlayer
            ? 'exo'
            : _mpvEmbedBackend
            ? 'mpv_embed'
            : 'mpv';
        DiaryService.add(
          '[PlaybackBuffer] backend=$backend generation=$_generation '
          'episode=$_index buffering=$buffering playing=${state.playing} '
          'positionMs=${state.position.inMilliseconds} '
          'bufferEndMs=${state.buffer.inMilliseconds} '
          'bufferedAheadMs=${bufferedAhead ?? 'n/a'}',
        );
      }),
    );
    _subscriptions.add(
      _player.stream.videoParams.listen((parameters) {
        final size = videoDisplaySize(parameters);
        if (size != null &&
            size.width > 0 &&
            size.height > 0 &&
            mounted &&
            !_closed) {
          setState(() {
            _aspectRatio = size.width / size.height;
          });
          // Re-lock iOS orientation to match the actual video after metadata
          // arrives (portrait dramas stay portrait; landscape video rotates).
          _syncFullscreenOrientationForVideo();
          _scheduleSystemUi();
          _syncPictureInPicture();
        }
        _finishStartupOverlayWhenVideoIsVisible('video_params');
        unawaited(_logVideoOutput(parameters));
      }),
    );
    _saveTimer = Timer.periodic(
      const Duration(seconds: 5),
      (_) => _saveProgress(),
    );
    _healthTimer = Timer.periodic(const Duration(seconds: 1), (_) {
      if (_closed || !_acceptErrors || _loading || _error != null) {
        _windowsEglRecovery.reset();
        _sustainedBuffering.reset();
        return;
      }
      final state = _player.state;
      if (Platform.isWindows &&
          state.playing &&
          windowsHasCompleteVideoDimensions(state.width, state.height)) {
        if (!_windowsSoftwareRendering) {
          // Hardware trial (or normal hardware) rendered real video.
          _windowsStartupSurfaceFailures.recordHardwareSuccess();
          _windowsEglStartupFailedThisRun = false;
        } else if (!_countedSoftwareSuccess) {
          _countedSoftwareSuccess = true;
          _windowsStartupSurfaceFailures.recordSoftwareSuccess();
          if (_windowsStartupSurfaceFailures.halfOpenTrial) {
            // Enough software successes: next controller trials hardware.
            _windowsEglStartupFailedThisRun = false;
          }
          DiaryService.add(
            '[VideoOutput] windows_software_success successes=${_windowsStartupSurfaceFailures.softwareSuccesses} prefer_software=${_windowsStartupSurfaceFailures.preferSoftware} half_open=${_windowsStartupSurfaceFailures.halfOpenTrial}',
          );
        }
      }
      final now = DateTime.now();
      if (_windowsEglRecovery.observe(
        eligible:
            _canRecoverWindowsEgl &&
            _foreground &&
            _playIntent &&
            state.playing &&
            !state.buffering &&
            !state.completed &&
            _openedIndex == _index &&
            widget.store.profileEpoch == _profileEpoch &&
            !widget.store.locked,
        hasVideoDimensions: windowsHasCompleteVideoDimensions(
          state.width,
          state.height,
        ),
        position: state.position,
        now: now,
      )) {
        DiaryService.add(
          '[VideoOutput] windows_egl_no_video_recovery generation=$_generation',
        );
        unawaited(_recover(reason: 'windows_egl_no_video'));
        return;
      }
      if (_recoveryBudgetPendingReset &&
          _recoveryStability.observe(
            position: state.position,
            playing: state.playing,
            buffering: state.buffering,
            intendedToPlay: _playIntent && !state.completed,
            foreground: _foreground,
            completed: state.completed,
            now: now,
          )) {
        _recovery.reset();
        _recoveryBudgetPendingReset = false;
        _recoveryStability.reset();
        _bufferRecoveryActive = false;
        DiaryService.add(
          '[Recovery] budget_reset_after_stable_playback generation=$_generation stable_seconds=${PlaybackRecoveryStability.stablePlaybackDuration.inSeconds}',
        );
      }
      final plan = _plan;
      // This trial addresses the recorded Android TV Hongguo starvation.
      // Other sources, local files, casting and decoder recovery stay on
      // the existing health policy.
      if (_sustainedBuffering.observe(
        eligible: Platform.isAndroid && _television &&
            widget.detail.drama.source == 'hongguo' &&
            plan != null && !plan.local && !plan.fullEpisodeUnverified &&
            widget.handoff == null &&
            _nativeTvSurface == null &&
            !_androidTvVideoFailed &&
            _openedIndex == _index &&
            widget.store.profileEpoch == _profileEpoch &&
            !widget.store.locked &&
            _foreground && _playIntent && !state.completed &&
            (state.playing || state.buffering),
        now: now,
        position: state.position,
        duration: state.duration,
        buffer: state.buffer,
        buffering: state.buffering,
        rate: state.rate,
      )) {
        _bufferRecoveryActive = true;
        HongguoStarvedHosts.shared.record(plan?.url ?? '');
        DiaryService.add(
          '[Recovery] sustained_buffering generation=$_generation '
          'positionMs=${state.position.inMilliseconds} '
          'bufferEndMs=${state.buffer.inMilliseconds} '
          'starvedHost=${HongguoStarvedHosts.hostOf(plan?.url ?? '')}',
        );
        unawaited(_recover(reason: 'sustained_buffering'));
        return;
      }
      final routeIndex = _plan?.routeIndex ?? 0;
      if (_health.stalled(
        position: state.position,
        duration: state.duration,
        buffer: state.buffer,
        // Use the user's playback intent, not MPV's transient playing /
        // buffering flags. Buffer and duration changes are separately counted
        // as progress. A new route gets a shorter startup window after prior
        // candidates have already failed.
        intendedToPlay: _playIntent && !state.completed,
        foreground: _foreground,
        now: now,
        routeIndex: routeIndex,
        source: widget.detail.drama.source,
      )) {
        final startup =
            state.position == Duration.zero && state.duration == Duration.zero;
        final startupSeconds = PlaybackHealth.startupTimeoutForSource(
          widget.detail.drama.source,
          routeIndex,
        ).inSeconds;
        unawaited(
          _recover(
            reason: startup
                ? 'startup_stalled_${startupSeconds}s'
                : 'position_stalled_${PlaybackHealth.stallTimeoutForSource(widget.detail.drama.source).inSeconds}s',
          ),
        );
      }
    });
    final handoff = widget.handoff;
    if (handoff != null) {
      handoff.consumed = true;
      handoff.stop = () async {
        if (_handoffOwned && !_closed) await _stopForLan();
      };
    }
    if (_profileEpoch != widget.store.profileEpoch ||
        handoff?.cancelled == true) {
      handoff?.fail('接收端使用者已變更，傳送已取消');
      if (handoff != null) {
        unawaited(_releasePlayback(handoff.plan.session, 'handoff_discarded'));
      }
      _loading = false;
      _error = '播放接收已取消';
    } else {
      final initialIndex = _index;
      final initialPosition = widget.initialPosition;
      final initialPlan = handoff?.plan ?? widget.preparedPlan;
      // Wait for the first Flutter UI frame, not a decoded video frame.
      // Cold iOS MPV startup can race an open() from initState; entering the
      // same player again works because its output is already initialized.
      DiaryService.add(
        '[PlayStartup] waiting_ui_frame platform=${Platform.operatingSystem} '
        'preparedPlan=${initialPlan != null}',
      );
      WidgetsBinding.instance.addPostFrameCallback((_) async {
        final previous = widget.previousAndroidPlayerDisposed;
        if (previous != null) {
          final disposed = await previous.timeout(
            const Duration(seconds: 15),
            onTimeout: () => false,
          );
          if (!disposed) {
            if (mounted && !_closed) {
              setState(() {
                _loading = false;
                _error = '舊解碼器尚未釋放，請退出播放後重試。';
              });
            }
            return;
          }
        }
        if (!mounted ||
            _closed ||
            _profileEpoch != widget.store.profileEpoch ||
            handoff?.cancelled == true) {
          if (initialPlan != null) {
            unawaited(
              _releasePlayback(initialPlan.session, 'initial_frame_cancelled'),
            );
          }
          return;
        }
        DiaryService.add(
          '[PlayStartup] ui_frame_ready media_verified=false platform=${Platform.operatingSystem} '
          'preparedPlan=${initialPlan != null}',
        );
        _play(
          initialIndex,
          position: initialPosition,
          handoffPlan: initialPlan,
          playWhenReady: widget.initialPlayWhenReady,
          // A clean-player restart is part of automatic recovery; don't flash
          // the control overlay while the replacement stream begins.
          showControlsOnReady: !widget.recoveryRestarted && previous == null,
        );
      });
    }
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && !_closed) {
        widget.repository.catalogUpdates.publish(
          widget.repository.catalogUpdates.current(widget.detail.drama),
          retryCover: true,
        );
      }
    });
  }

  /// PlayerConfiguration.ready: libmpv context exists, VideoController has
  /// not created the render context yet (it defers to post-frame). Setting
  /// gpu-hwdec-interop=no here stops libmpv probing dxva2-egl/d3d11-egl
  /// interop backends that Windows copy-back/software decoding never uses.
  /// waitForInitialization must be false: the default waits for the video
  /// controller, which is exactly the probing this prevents.
  void _disableWindowsHwdecInterop() {
    if (!Platform.isWindows || _closed) return;
    final platform = _player.platform;
    if (platform is! NativePlayer) return;
    unawaited(
      platform
          .setProperty('gpu-hwdec-interop', 'no', waitForInitialization: false)
          .then((_) {
            _windowsHwdecInteropDisabled = true;
            DiaryService.add('[VideoOutput] windows_hwdec_interop=disabled');
          })
          .catchError((Object error) {
            DiaryService.add(
              '[VideoOutput] windows_hwdec_interop_disable_failed error=${playbackDiagnosticError(error)}',
            );
          }),
    );
  }

  void _accessChanged() {
    final sessionChanged =
        widget.store.profileEpoch != _profileEpoch || widget.store.locked;
    if (sessionChanged && _desktopMiniActive) {
      // Restore the original window before the profile is locked or changed.
      unawaited(_exitDesktopMiniPlayer());
    }
    if (!_closed && mounted) {
      final blurEnabled =
          widget.store.playbackPreferences.portraitBlurBackground;
      if (blurEnabled != _portraitBlurBackground) {
        setState(() => _portraitBlurBackground = blurEnabled);
      }
    }
    if (!_closed &&
        (widget.store.profileEpoch != _profileEpoch || widget.store.locked)) {
      _preloader.clear();
      _enhancement.suspend();
      _handoffOwned = false;
      _playIntent = false;
      widget.handoff?.fail('接收端使用者已變更');
      unawaited(_player.pause());
    }
    if (!_closed &&
        (widget.store.profileEpoch != _profileEpoch ||
            widget.store.locked ||
            !widget.store.allowsSource('hongguo'))) {}
  }

  Future<void> _switchIosToSoftwareVideoDecoding({
    required String reason,
  }) async {
    if (!Platform.isIOS) return;
    final platform = _player.platform;
    if (platform is! NativePlayer) {
      DiaryService.add(
        '[MPV] iOS VideoToolbox fallback skipped: native MPV platform unavailable',
      );
      return;
    }
    try {
      await platform
          .setProperty('hwdec', 'no')
          .timeout(const Duration(seconds: 3));
      DiaryService.add(
        '[MPV] iOS VideoToolbox HEVC session failed; switched to software decoding reason=$reason',
      );
    } catch (error) {
      DiaryService.add(
        '[MPV] iOS software-decoder fallback failed error=$error',
      );
    }
  }

  void _configurePictureInPicture() {
    if (!Platform.isAndroid && !Platform.isIOS) return;
    _pictureInPictureHandlerInstalled = true;
    AppDevice.channel.setMethodCallHandler((call) async {
      if (call.method == 'pictureInPictureChanged') {
        final arguments = call.arguments;
        final active = arguments is Map && arguments['active'] == true;
        final changed = active != _pictureInPictureActive;
        _setPictureInPictureStatus(
          active: active,
          requested: false,
          delayHiddenPause: !active,
        );
        if (changed && Platform.isAndroid && !active) {
          // PiP exit can be reported before the Activity has resumed. Keep the
          // native video Surface attached until the app is visibly foregrounded.
          _androidPipSurfaceRestorePending = true;
          _scheduleAndroidPictureInPictureSurfaceRefresh();
        }
      } else if (call.method == 'pictureInPictureRestored') {
        final arguments = call.arguments;
        final positionMs = arguments is Map
            ? (arguments['positionMs'] as num?)?.toInt()
            : null;
        _pendingPictureInPictureRestorePositionMs = positionMs;
        _setPictureInPictureStatus(active: false, requested: false);
        if (_lifecycleState == AppLifecycleState.resumed) {
          unawaited(_restorePictureInPictureHandoff());
        }
      } else if (call.method == 'pictureInPictureError') {
        final message = call.arguments?.toString();
        _notice(
          message == null || message.isEmpty ? '子母畫面啟動失敗' : '子母畫面啟動失敗：$message',
        );
        _pendingPictureInPictureRestorePositionMs =
            (_pictureInPictureResumePosition * 1000).round();
        _setPictureInPictureStatus(active: false, requested: false);
        if (_lifecycleState == AppLifecycleState.resumed) {
          unawaited(_restorePictureInPictureHandoff());
        }
      } else if (call.method == 'pictureInPictureDiagnostic') {
        final message = call.arguments?.toString();
        if (message != null && message.isNotEmpty) {
          DiaryService.add('[PiP][Native] $message');
        }
      } else if (call.method == 'mpvPictureInPictureError') {
        final message = call.arguments?.toString();
        _setPictureInPictureStatus(active: false, requested: false);
        unawaited(
          _fallbackFromIosSampleBufferPiP(
            message == null || message.isEmpty ? '未知原生影格錯誤' : message,
          ),
        );
      } else if (call.method == 'pictureInPicturePending') {
        _handlePictureInPicturePending();
      } else if (call.method == 'pictureInPictureAction') {
        final arguments = call.arguments;
        final action = arguments is Map ? arguments['action'] : null;
        switch (action) {
          case 'toggle':
            _togglePlayback();
            break;
          case 'setPlaying':
            final playing = arguments is Map && arguments['playing'] == true;
            _playIntent = playing;
            try {
              if (playing) {
                await _player.play();
              } else {
                await _player.pause();
              }
              await _notifyIosSampleBufferPiPPlaybackState(playing: playing);
            } catch (error) {
              DiaryService.add(
                '[PiP] MPV playback command failed error=$error',
              );
            }
            break;
          case 'seekBy':
            final seconds = arguments is Map
                ? (arguments['seconds'] as num?)?.toDouble() ?? 0
                : 0.0;
            if (seconds.isFinite && seconds != 0) {
              final durationSeconds =
                  _player.state.duration.inMilliseconds / 1000;
              final upperBound = durationSeconds > 0
                  ? durationSeconds
                  : double.infinity;
              final target = (_currentPosition + seconds)
                  .clamp(0.0, upperBound)
                  .toDouble();
              await _seekTo(Duration(milliseconds: (target * 1000).round()));
              await _notifyIosSampleBufferPiPPlaybackState(
                completePendingSkip: true,
              );
            }
            break;
          case 'previous':
            if (_index > 0) unawaited(_play(_index - 1));
            break;
          case 'next':
            if (_index + 1 < widget.detail.episodes.length) {
              unawaited(_play(_index + 1));
            }
            break;
        }
      }
    });
    unawaited(_refreshPictureInPictureStatus());
  }

  bool get _canRefreshAndroidPipSurface =>
      playbackShouldRefreshAndroidPipSurface(
        android: Platform.isAndroid,
        pendingRestore: _androidPipSurfaceRestorePending,
        activityResumed: _lifecycleState == AppLifecycleState.resumed,
        pictureInPictureActive: _pictureInPictureActive,
        pictureInPictureRequested: _pictureInPictureRequested,
      );

  Future<void> _refreshAndroidPictureInPictureSurface() async {
    if (!mounted || _closed || !_canRefreshAndroidPipSurface) return;
    _androidPipSurfaceRestorePending = false;
    DiaryService.add(
      '[PiP] reattaching Android video Surface after Activity resumed',
    );
    setState(() => _pictureInPictureSurfaceRevision++);
    await WidgetsBinding.instance.endOfFrame;
    await Future<void>.delayed(const Duration(milliseconds: 120));
  }

  void _scheduleAndroidPictureInPictureSurfaceRefresh() {
    if (!Platform.isAndroid || !_androidPipSurfaceRestorePending) return;
    _androidPipSurfaceRefreshTimer?.cancel();
    _androidPipSurfaceRefreshTimer = Timer(
      const Duration(milliseconds: 320),
      () async {
        _androidPipSurfaceRefreshTimer = null;
        if (!mounted || _closed || !_canRefreshAndroidPipSurface) return;
        await _refreshAndroidPictureInPictureSurface();
      },
    );
  }

  Future<void> _restorePictureInPictureHandoff() async {
    if (!_pictureInPictureHandoff ||
        _pictureInPictureRestoreBusy ||
        _closed ||
        _lifecycleState != AppLifecycleState.resumed) {
      return;
    }
    _pictureInPictureRestoreBusy = true;
    final ticket = _generation;
    bool stillCurrent() =>
        mounted &&
        !_closed &&
        ticket == _generation &&
        widget.store.profileEpoch == _profileEpoch &&
        !widget.store.locked;
    final positionMs =
        _pendingPictureInPictureRestorePositionMs ??
        (_pictureInPictureResumePosition * 1000).round();
    try {
      if (Platform.isIOS) {
        try {
          await AppDevice.channel
              .invokeMethod<Map<dynamic, dynamic>>('finishPictureInPicture')
              .timeout(const Duration(seconds: 3));
        } catch (_) {}
      }
      if (!stillCurrent()) return;
      _playIntent = _pictureInPictureResumePlaying;
      await _player
          .seek(Duration(milliseconds: positionMs.clamp(0, 1 << 31).toInt()))
          .timeout(const Duration(seconds: 5));
      if (!stillCurrent()) return;
      if (_pictureInPictureResumePlaying) {
        await _player.play().timeout(const Duration(seconds: 5));
      } else {
        await _player.pause().timeout(const Duration(seconds: 5));
      }
      DiaryService.add(
        '[PiP] restored platform=${Platform.operatingSystem} positionMs=$positionMs resume=$_pictureInPictureResumePlaying',
      );
    } catch (error) {
      DiaryService.add('[PiP] restore_failed error=$error');
      if (stillCurrent()) {
        _notice('子母畫面已關閉，但主播放器恢復失敗，請重新開啟播放頁');
      }
    } finally {
      _pictureInPictureHandoff = false;
      _pictureInPictureRestoreBusy = false;
      _pendingPictureInPictureRestorePositionMs = null;
      _setPictureInPictureStatus(active: false, requested: false);
    }
  }

  Future<void> _enterIosPictureInPicture() async {
    if (_closed || _loading || _error != null) return;

    final position = _currentPosition;
    final wasPlaying = _playIntent;
    final ratio = _aspectRatio.isFinite && _aspectRatio > 0
        ? _aspectRatio.clamp(1 / 2.39, 2.39).toDouble()
        : 16 / 9;
    final width = ratio >= 1 ? (1000 * ratio).round() : 1000;
    final height = ratio >= 1 ? 1000 : (1000 / ratio).round();

    DiaryService.add(
      '[PiP] iOS Sample Buffer request starting '
      'ratio=${ratio.toStringAsFixed(3)} playing=$wasPlaying '
      'positionMs=${(position * 1000).round()}',
    );
    _pictureInPictureResumePosition = position;
    _pictureInPictureResumePlaying = wasPlaying;
    _pictureInPictureHandoff = false;
    _pendingPictureInPictureRestorePositionMs = null;
    _interactions.cancel();
    _setPictureInPictureStatus(requested: true);

    try {
      final platform = _player.platform;
      if (platform == null) {
        throw PlatformException(
          code: 'PIP_MPV_HANDLE',
          message: '無法取得目前 MPV 播放器識別碼',
        );
      }
      final handle = await platform.handle.timeout(const Duration(seconds: 4));
      DiaryService.add('[PiP] iOS MPV handle acquired handle=$handle');
      DiaryService.add('[PiP] invoking DTVPiP.Start');
      final status = await _iosSampleBufferPipChannel
          .invokeMapMethod<String, dynamic>('DTVPiP.Start', {
            'handle': handle,
            'width': width,
            'height': height,
            'positionMs': (position * 1000).round(),
            'durationMs': _player.state.duration.inMilliseconds,
            'playing': wasPlaying,
            'autoStart': widget.store.playbackPreferences.autoPictureInPicture,
          })
          .timeout(const Duration(seconds: 15));

      DiaryService.add('[PiP] DTVPiP.Start response=$status');
      if (status?['started'] != true) {
        throw PlatformException(
          code: 'PIP_SAMPLE_BUFFER_NOT_STARTED',
          message: 'iOS 沒有確認 MPV 影格子母畫面已啟動',
        );
      }

      _setPictureInPictureStatus(
        supported: true,
        active: true,
        requested: false,
      );
      DiaryService.add(
        '[PiP] iOS MPV Sample Buffer source started '
        'handle=$handle ratio=${ratio.toStringAsFixed(3)}',
      );
    } catch (error) {
      DiaryService.add('[PiP] iOS Sample Buffer attempt failed error=$error');
      _setPictureInPictureStatus(active: false, requested: false);
      await _fallbackFromIosSampleBufferPiP(playbackDiagnosticError(error));
    }
  }

  Future<void> _cancelPendingIosPictureInPicture() async {
    if (!Platform.isIOS ||
        !_pictureInPictureRequested ||
        _pictureInPictureActive) {
      return;
    }
    _pictureInPictureExitTimer?.cancel();
    _setPictureInPictureStatus(active: false, requested: false);
    _pictureInPictureHandoff = false;

    try {
      final handle = await _player.platform?.handle.timeout(
        const Duration(seconds: 2),
      );
      if (handle != null) {
        await _iosSampleBufferPipChannel
            .invokeMethod<void>('DTVPiP.Stop', {'handle': handle})
            .timeout(const Duration(seconds: 2));
      }
    } catch (_) {}
    try {
      await AppDevice.channel
          .invokeMethod<void>('cancelPictureInPicture')
          .timeout(const Duration(seconds: 2));
    } catch (_) {}
  }

  Future<void> _fallbackFromIosSampleBufferPiP(String reason) async {
    if (_closed || !mounted || !Platform.isIOS) return;
    try {
      final handle = await _player.platform?.handle;
      if (handle != null) {
        await _iosSampleBufferPipChannel.invokeMethod<void>('DTVPiP.Stop', {
          'handle': handle,
        });
      }
    } catch (_) {}

    if (_closed || !mounted) return;
    DiaryService.add('[PiP] switching to AVPlayer fallback reason=$reason');
    _setPictureInPictureStatus(active: false, requested: false);
    await _enterIosAVPlayerPictureInPicture();
  }

  Future<void> _enterIosAVPlayerPictureInPicture() async {
    final plan = _plan;
    if (plan == null || _closed || _loading || _error != null) return;
    final uri = Uri.tryParse(plan.url);
    if (uri == null ||
        !const {'http', 'https', 'file'}.contains(uri.scheme.toLowerCase())) {
      _notice('目前片源格式無法使用 iOS 原生子母畫面');
      return;
    }

    final position = _currentPosition;
    final wasPlaying = _playIntent;
    final ratio = _aspectRatio.isFinite && _aspectRatio > 0
        ? _aspectRatio.clamp(1 / 2.39, 2.39).toDouble()
        : 16 / 9;
    final width = ratio >= 1 ? (1000 * ratio).round() : 1000;
    final height = ratio >= 1 ? 1000 : (1000 / ratio).round();
    _pictureInPictureResumePosition = position;
    _pictureInPictureResumePlaying = wasPlaying;
    _pictureInPictureHandoff = true;
    _pendingPictureInPictureRestorePositionMs = null;
    _interactions.cancel();
    _setPictureInPictureStatus(requested: true);
    try {
      await _player.pause().timeout(const Duration(seconds: 3));
      await AppDevice.channel
          .invokeMethod<void>('preparePictureInPicture', {
            'url': plan.url,
            'headers': plan.headers,
            'positionMs': (position * 1000).round(),
            'width': width,
            'height': height,
          })
          .timeout(const Duration(seconds: 13));
      final status = await AppDevice.channel
          .invokeMapMethod<String, dynamic>('enterPictureInPicture')
          .timeout(const Duration(seconds: 3));
      if (status?['requested'] != true) {
        throw PlatformException(
          code: 'PIP_NOT_STARTED',
          message: 'iOS 沒有確認進入子母畫面',
        );
      }
      _setPictureInPictureStatus(
        supported: status?['supported'] == true,
        active: status?['active'] == true,
        requested: status?['active'] != true,
      );
      DiaryService.add('[PiP] iOS native AVPlayer handoff started');
    } catch (error) {
      DiaryService.add('[PiP] iOS handoff failed error=$error');
      try {
        await AppDevice.channel.invokeMethod<void>('cancelPictureInPicture');
      } catch (_) {}
      _pendingPictureInPictureRestorePositionMs = (position * 1000).round();
      _setPictureInPictureStatus(active: false, requested: false);
      if (_lifecycleState == AppLifecycleState.resumed) {
        await _restorePictureInPictureHandoff();
      }
      _notice('iOS 子母畫面無法啟動；已恢復原播放器。');
    }
  }

  void _handlePictureInPicturePending() {
    _setPictureInPictureStatus(requested: true);
    _pictureInPictureExitTimer?.cancel();
    _pictureInPictureExitTimer = Timer(const Duration(seconds: 2), () {
      if (!_closed && _pictureInPictureRequested && !_pictureInPictureActive) {
        _setPictureInPictureStatus(requested: false, delayHiddenPause: true);
      }
    });
  }

  void _syncPictureInPicture() {
    if (Platform.isIOS) {
      _syncIosAutomaticPictureInPicture();
      return;
    }
    if (defaultTargetPlatform != TargetPlatform.android ||
        !_pictureInPictureSupported) {
      return;
    }
    final ratio = _aspectRatio.isFinite && _aspectRatio > 0
        ? _aspectRatio.clamp(1 / 2.39, 2.39).toDouble()
        : 16 / 9;
    final width = ratio >= 1 ? (1000 * ratio).round() : 1000;
    final height = ratio >= 1 ? 1000 : (1000 / ratio).round();
    final playing = !_loading && _error == null && _player.state.playing;
    final hasPrevious = _index > 0;
    final hasNext = _index + 1 < widget.detail.episodes.length;
    final autoEnter = shouldAutoEnterPictureInPicture(
      android: defaultTargetPlatform == TargetPlatform.android,
      systemSupported: _pictureInPictureSupported,
      playing: playing,
      enabled: widget.store.playbackPreferences.autoPictureInPicture,
      television: _television,
    );
    final signature =
        '$width:$height:$playing:$hasPrevious:$hasNext:$autoEnter';
    if (_pictureInPictureStateSignature == signature) return;
    _pictureInPictureStateSignature = signature;
    unawaited(
      AppDevice.channel
          .invokeMethod<void>('updatePictureInPicture', {
            'width': width,
            'height': height,
            'playing': playing,
            'hasPrevious': hasPrevious,
            'hasNext': hasNext,
            'autoEnter': autoEnter,
          })
          .catchError((Object _) {
            _pictureInPictureStateSignature = null;
          }),
    );
  }

  bool get _shouldRetainIosAutomaticPictureInPicture {
    final preferences = widget.store.playbackPreferences;
    return Platform.isIOS &&
        !_closed &&
        !_television &&
        _canUsePictureInPicture &&
        _pictureInPictureSupported &&
        preferences.autoPictureInPicture &&
        !_loading &&
        _error == null &&
        _playIntent;
  }

  bool get _shouldPrepareIosAutomaticPictureInPicture =>
      _shouldRetainIosAutomaticPictureInPicture && _player.state.playing;

  void _syncIosAutomaticPictureInPicture() {
    if (!Platform.isIOS || _closed) return;
    if (!_shouldPrepareIosAutomaticPictureInPicture) {
      // MPV can briefly report playing=false while VideoToolbox recovers from
      // a decoder-session reset. Keep the already-created AVKit controller
      // alive while playback intent and auto-PiP preference remain enabled.
      if (_shouldRetainIosAutomaticPictureInPicture &&
          (_iosAutoPictureInPicturePrepared ||
              _iosPictureInPicturePreparationSignature != null)) {
        DiaryService.add(
          '[PiP] keep automatic controller during transient MPV pause',
        );
        return;
      }
      _iosPictureInPicturePreparationEpoch++;
      _iosPictureInPicturePreparationSignature = null;
      if (!_pictureInPictureActive &&
          !_pictureInPictureRequested &&
          _iosAutoPictureInPicturePrepared) {
        _iosAutoPictureInPicturePrepared = false;
        unawaited(_stopIosAutomaticPictureInPicturePreparation());
      }
      return;
    }

    final ratio = _aspectRatio.isFinite && _aspectRatio > 0
        ? _aspectRatio.clamp(1 / 2.39, 2.39).toDouble()
        : 16 / 9;
    final width = ratio >= 1 ? (1000 * ratio).round() : 1000;
    final height = ratio >= 1 ? 1000 : (1000 / ratio).round();
    final durationMs = _player.state.duration.inMilliseconds;
    final signature = '$_generation:$_index:$width:$height:$durationMs';
    if (_iosPictureInPicturePreparationSignature == signature) return;
    _iosPictureInPicturePreparationSignature = signature;
    final epoch = ++_iosPictureInPicturePreparationEpoch;
    _iosAutomaticPipPreparationQueue = _iosAutomaticPipPreparationQueue
        .then((_) async {
          if (epoch != _iosPictureInPicturePreparationEpoch ||
              !_shouldPrepareIosAutomaticPictureInPicture) {
            DiaryService.add(
              '[PiP] skipped stale queued automatic preparation signature=$signature',
            );
            return;
          }
          await _prepareIosAutomaticPictureInPicture(
            epoch: epoch,
            signature: signature,
            width: width,
            height: height,
          );
        })
        .catchError((Object error) {
          DiaryService.add(
            '[PiP] automatic preparation queue failed error=$error',
          );
        });
  }

  Future<void> _prepareIosAutomaticPictureInPicture({
    required int epoch,
    required String signature,
    required int width,
    required int height,
  }) async {
    try {
      final platform = _player.platform;
      if (platform == null) throw StateError('MPV 播放器平台尚未就緒');
      final handle = await platform.handle.timeout(const Duration(seconds: 4));
      if (epoch != _iosPictureInPicturePreparationEpoch ||
          !_shouldPrepareIosAutomaticPictureInPicture) {
        return;
      }
      final positionMs = (_currentPosition * 1000).round();
      final durationMs = _player.state.duration.inMilliseconds;
      DiaryService.add(
        '[PiP] iOS automatic preparation begin handle=$handle '
        'positionMs=$positionMs durationMs=$durationMs',
      );
      final status = await _iosSampleBufferPipChannel
          .invokeMapMethod<String, dynamic>('DTVPiP.Prepare', {
            'handle': handle,
            'width': width,
            'height': height,
            'positionMs': positionMs,
            'durationMs': durationMs,
            'playing': _player.state.playing,
            'autoStart': true,
          })
          .timeout(const Duration(seconds: 8));
      if (epoch != _iosPictureInPicturePreparationEpoch ||
          !_shouldRetainIosAutomaticPictureInPicture) {
        if (!_pictureInPictureActive && !_pictureInPictureRequested) {
          await _iosSampleBufferPipChannel.invokeMethod<void>('DTVPiP.Stop', {
            'handle': handle,
          });
        }
        return;
      }
      if (status?['prepared'] != true || status?['autoStart'] != true) {
        throw PlatformException(
          code: 'PIP_AUTO_PREPARE_FAILED',
          message: 'iOS 未確認自動子母畫面已完成準備',
        );
      }
      _iosAutoPictureInPicturePrepared = true;
      DiaryService.add(
        '[PiP] iOS automatic preparation ready signature=$signature',
      );
      if (mounted && !_closed) setState(() {});
    } catch (error) {
      if (epoch == _iosPictureInPicturePreparationEpoch) {
        _iosAutoPictureInPicturePrepared = false;
        _iosPictureInPicturePreparationSignature = null;
      }
      DiaryService.add('[PiP] iOS automatic preparation failed error=$error');
    }
  }

  Future<void> _stopIosAutomaticPictureInPicturePreparation() async {
    try {
      final handle = await _player.platform?.handle.timeout(
        const Duration(seconds: 2),
      );
      if (handle != null) {
        await _iosSampleBufferPipChannel
            .invokeMethod<void>('DTVPiP.Stop', {'handle': handle})
            .timeout(const Duration(seconds: 3));
      }
      DiaryService.add('[PiP] iOS automatic preparation stopped');
    } catch (error) {
      DiaryService.add(
        '[PiP] iOS automatic preparation stop failed error=$error',
      );
    }
  }

  Future<void> _refreshPictureInPictureStatus() async {
    if (!Platform.isAndroid && !Platform.isIOS) return;
    try {
      DiaryService.add(
        '[PiP] status query begin channel=${Platform.isIOS ? "duanju/mediakit_pip" : "duanju/device"}',
      );
      final status = Platform.isIOS
          ? await _iosSampleBufferPipChannel
                .invokeMapMethod<String, dynamic>('DTVPiP.Status')
                .timeout(const Duration(seconds: 5))
          : await AppDevice.channel
                .invokeMapMethod<String, dynamic>('pictureInPictureStatus')
                .timeout(const Duration(seconds: 5));
      DiaryService.add(
        '[PiP] status query result supported=${status?["supported"]} active=${status?["active"]}',
      );
      if (!mounted || _closed) return;
      _setPictureInPictureStatus(
        supported: status?['supported'] == true,
        active: status?['active'] == true,
      );
      _syncPictureInPicture();
    } on PlatformException catch (error) {
      DiaryService.add(
        '[PiP] status query PlatformException code=${error.code} message=${error.message}',
      );
      if (mounted && !_closed) {
        _setPictureInPictureStatus(supported: false, active: false);
      }
    } on MissingPluginException catch (error) {
      DiaryService.add(
        '[PiP] status query MissingPluginException error=$error',
      );
      if (mounted && !_closed) {
        _setPictureInPictureStatus(supported: false, active: false);
      }
    } catch (error) {
      DiaryService.add('[PiP] status query failed error=$error');
      if (mounted && !_closed) {
        _setPictureInPictureStatus(supported: false, active: false);
      }
    }
  }

  Future<void> _notifyIosSampleBufferPiPPlaybackState({
    bool? playing,
    bool completePendingSkip = false,
  }) async {
    if (!Platform.isIOS || _closed) return;
    try {
      final handle = await _player.platform?.handle;
      if (handle == null) return;
      await _iosSampleBufferPipChannel
          .invokeMethod<void>('DTVPiP.PlaybackStateChanged', {
            'handle': handle,
            'playing': playing ?? _player.state.playing,
            'positionMs': (_currentPosition * 1000).round(),
          });
      if (completePendingSkip) {
        await _iosSampleBufferPipChannel.invokeMethod<void>(
          'DTVPiP.SeekCompleted',
          {'handle': handle},
        );
      }
    } catch (error) {
      DiaryService.add('[PiP] playback state sync failed error=$error');
    }
  }

  void _setPictureInPictureStatus({
    bool? supported,
    bool? active,
    bool? requested,
    bool delayHiddenPause = false,
  }) {
    // Late native PiP callbacks must not touch disposed playback resources.
    if (_closed || !mounted) return;
    final nextSupported = supported ?? _pictureInPictureSupported;
    final nextActive = active ?? _pictureInPictureActive;
    final nextRequested =
        requested ?? (nextActive ? false : _pictureInPictureRequested);
    void assign() {
      _pictureInPictureSupported = nextSupported;
      _pictureInPictureActive = nextActive;
      _pictureInPictureRequested = nextRequested;
    }

    if (mounted && !_closed) {
      setState(assign);
    } else {
      assign();
    }
    if (_pictureInPictureVisible ||
        _lifecycleState == AppLifecycleState.resumed) {
      _pictureInPictureExitTimer?.cancel();
      _applyLifecycleVisibility(pauseWhenHidden: false);
      return;
    }
    _pictureInPictureExitTimer?.cancel();
    _applyLifecycleVisibility(pauseWhenHidden: !delayHiddenPause);
    if (delayHiddenPause) {
      _pictureInPictureExitTimer = Timer(const Duration(milliseconds: 700), () {
        if (!_closed &&
            !_pictureInPictureVisible &&
            _lifecycleState != AppLifecycleState.resumed) {
          _applyLifecycleVisibility();
        }
      });
    }
  }

  void _applyLifecycleVisibility({bool pauseWhenHidden = true}) {
    final visible =
        playbackLifecycleVisible(_lifecycleState) ||
        _pictureInPictureVisible ||
        _desktopMiniActive;
    _foreground = visible;
    if (!visible) _resetAndroidTvFallbackSync();
    _enhancement.setForeground(_foreground);
    _syncPreload();
    _health.reset();
    _sustainedBuffering.reset();
    _windowsEglRecovery.reset();
    if (!visible) _interactions.cancel();
    if (pauseWhenHidden &&
        !visible &&
        playbackLifecycleShouldPause(_lifecycleState)) {
      _playIntent = false;
      unawaited(_player.pause());
      unawaited(_saveProgress(flush: true));
    }
    if (visible && _pendingError) {
      _queueRecovery(reason: 'foreground_pending_error');
    }
  }

  Future<void> _openDesktopMiniPlayer() async {
    if (!_desktopMiniPlayerSupported ||
        _desktopMiniActive ||
        _closed ||
        _loading ||
        _error != null ||
        _panelOpen ||
        widget.store.locked ||
        widget.detail.episodes.isEmpty) {
      return;
    }

    _interactions.cancel();
    await _saveProgress(flush: true);
    if (!mounted || _closed) return;

    final ratio = clampDesktopMiniAspectRatio(_aspectRatio);
    _desktopMiniSeekValue = null;
    setState(() {
      _desktopMiniActive = true;
      _desktopMiniHovered = false;
    });
    // Render the compact controls before changing the native window frame.
    // The same Flutter engine and MPV Player remain mounted throughout.
    await WidgetsBinding.instance.endOfFrame;

    try {
      if (Platform.isWindows) {
        await AppDevice.channel.invokeMethod<void>('setMiniWindow', {
          'enabled': true,
          'aspect': ratio,
        });
      } else {
        await _enterMacDesktopMiniWindow(ratio);
      }
      DiaryService.add(
        '[MiniPlayer] entered same-window mode platform=${Platform.operatingSystem} '
        'aspect=${ratio.toStringAsFixed(3)} playerIdentity=${identityHashCode(_player)}',
      );
    } catch (error) {
      try {
        if (Platform.isWindows) {
          await AppDevice.channel.invokeMapMethod<String, dynamic>(
            'setMiniWindow',
            {'enabled': false},
          );
        } else {
          await _exitMacDesktopMiniWindow();
        }
      } catch (_) {}
      if (mounted && !_closed) {
        setState(() => _desktopMiniActive = false);
        _notice('無法開啟桌面小窗：$error');
      }
      DiaryService.add(
        '[MiniPlayer] enter_failed error=${playbackDiagnosticError(error)}',
      );
    }
  }

  Future<void> _enterMacDesktopMiniWindow(double ratio) async {
    final fullScreen = await windowManager.isFullScreen();
    if (fullScreen) {
      await windowManager.setFullScreen(false);
      await Future<void>.delayed(const Duration(milliseconds: 800));
    }
    final maximized = await windowManager.isMaximized();
    _desktopMiniRestoreBounds = await windowManager.getBounds();
    _desktopMiniWasMaximized = maximized;
    _desktopMiniWasFullscreen = fullScreen;

    if (maximized) await windowManager.unmaximize();
    await windowManager.setTitleBarStyle(
      TitleBarStyle.hidden,
      windowButtonVisibility: false,
    );
    await windowManager.setMinimumSize(const Size(120, 120));
    await windowManager.setAlwaysOnTop(true);
    await windowManager.setAspectRatio(ratio);
    await windowManager.setSize(desktopMiniWindowSize(ratio, 480));
    await windowManager.setAlignment(Alignment.bottomRight);
  }

  Future<void> _exitMacDesktopMiniWindow() async {
    final restoreBounds = _desktopMiniRestoreBounds;
    await windowManager.setAlwaysOnTop(false);
    await windowManager.setAspectRatio(0);
    await windowManager.setTitleBarStyle(TitleBarStyle.normal);
    await windowManager.setMinimumSize(const Size(900, 560));
    if (restoreBounds != null) {
      await windowManager.setBounds(restoreBounds);
    }
    if (_desktopMiniWasMaximized) await windowManager.maximize();
    if (_desktopMiniWasFullscreen) await windowManager.setFullScreen(true);
    _desktopMiniRestoreBounds = null;
    _desktopMiniWasMaximized = false;
    _desktopMiniWasFullscreen = false;
  }

  Future<void> _exitDesktopMiniPlayer() async {
    if (!_desktopMiniActive) return;
    try {
      if (Platform.isWindows) {
        await AppDevice.channel.invokeMapMethod<String, dynamic>(
          'setMiniWindow',
          {'enabled': false},
        );
      } else if (Platform.isMacOS) {
        await _exitMacDesktopMiniWindow();
      }
      await windowManager.setAlwaysOnTop(
        widget.store.playbackPreferences.desktopAlwaysOnTop,
      );
      if (mounted && !_closed) {
        setState(() {
          _desktopMiniActive = false;
          _desktopMiniHovered = false;
          _desktopMiniSeekValue = null;
        });
      }
      DiaryService.add(
        '[MiniPlayer] restored same-window mode playerIdentity=${identityHashCode(_player)} '
        'positionMs=${_player.state.position.inMilliseconds}',
      );
    } catch (error) {
      _notice('恢復主視窗失敗：$error');
      DiaryService.add(
        '[MiniPlayer] restore_failed error=${playbackDiagnosticError(error)}',
      );
    }
  }

  Future<void> _closeDesktopMiniPlayer() async {
    await _exitDesktopMiniPlayer();
    if (mounted && !_closed && !_desktopMiniActive) {
      Navigator.of(context).maybePop();
    }
  }

  String _desktopMiniClock(Duration value) {
    final seconds = value.inSeconds.clamp(0, 359999).toInt();
    final minutes = seconds ~/ 60;
    final secondText = (seconds % 60).toString().padLeft(2, '0');
    if (minutes >= 60) {
      return '${minutes ~/ 60}:${(minutes % 60).toString().padLeft(2, '0')}:$secondText';
    }
    return '$minutes:$secondText';
  }

  Widget _desktopMiniButton(
    IconData icon,
    String tooltip,
    VoidCallback? onPressed, {
    double size = 38,
    double iconSize = 20,
  }) {
    return Material(
      color: Colors.black.withValues(alpha: .58),
      shape: const CircleBorder(),
      child: IconButton(
        tooltip: tooltip,
        onPressed: onPressed,
        color: Colors.white,
        disabledColor: Colors.white38,
        iconSize: iconSize,
        constraints: BoxConstraints.tightFor(width: size, height: size),
        padding: EdgeInsets.zero,
        icon: Icon(icon),
      ),
    );
  }

  Widget _desktopMiniOverlay() {
    return MouseRegion(
      onEnter: (_) {
        if (mounted && !_desktopMiniHovered) {
          setState(() => _desktopMiniHovered = true);
        }
      },
      onExit: (_) {
        if (mounted && _desktopMiniHovered) {
          setState(() => _desktopMiniHovered = false);
        }
      },
      child: StreamBuilder<bool>(
        stream: _player.stream.playing,
        initialData: _player.state.playing,
        builder: (context, snapshot) {
          final playing = snapshot.data ?? _player.state.playing;
          final visible =
              _desktopMiniHovered || !playing || _loading || _error != null;
          return Stack(
            fit: StackFit.expand,
            children: [
              Positioned.fill(
                child: GestureDetector(
                  behavior: HitTestBehavior.translucent,
                  onPanStart: (_) => unawaited(windowManager.startDragging()),
                  onDoubleTap: () => unawaited(_exitDesktopMiniPlayer()),
                  child: const SizedBox.expand(),
                ),
              ),
              IgnorePointer(
                ignoring: !visible,
                child: AnimatedOpacity(
                  opacity: visible ? 1 : 0,
                  duration: const Duration(milliseconds: 150),
                  child: Stack(
                    fit: StackFit.expand,
                    children: [
                      const IgnorePointer(
                        child: ColoredBox(color: Color(0x52000000)),
                      ),
                      Positioned(
                        top: 5,
                        left: 10,
                        right: 8,
                        child: Row(
                          children: [
                            Expanded(
                              child: Text(
                                uiTraditional(
                                  '${widget.detail.drama.title} · ${episodeOptionLabel(widget.detail.episodes[_index])}',
                                ),
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(
                                  color: Colors.white,
                                  fontWeight: FontWeight.w600,
                                  shadows: [
                                    Shadow(
                                      color: Colors.black87,
                                      blurRadius: 4,
                                    ),
                                  ],
                                ),
                              ),
                            ),
                            _desktopMiniButton(
                              Icons.open_in_full_rounded,
                              '恢復主視窗',
                              () => unawaited(_exitDesktopMiniPlayer()),
                            ),
                            const SizedBox(width: 6),
                            _desktopMiniButton(
                              Icons.close_rounded,
                              '關閉播放',
                              () => unawaited(_closeDesktopMiniPlayer()),
                            ),
                          ],
                        ),
                      ),
                      Center(
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            _desktopMiniButton(
                              Icons.skip_previous_rounded,
                              '上一集',
                              _index > 0
                                  ? () => unawaited(_play(_index - 1))
                                  : null,
                              size: 42,
                              iconSize: 24,
                            ),
                            const SizedBox(width: 12),
                            _desktopMiniButton(
                              playing
                                  ? Icons.pause_rounded
                                  : Icons.play_arrow_rounded,
                              playing ? '暫停' : '播放',
                              _loading || _error != null
                                  ? null
                                  : _togglePlayback,
                              size: 50,
                              iconSize: 30,
                            ),
                            const SizedBox(width: 12),
                            _desktopMiniButton(
                              Icons.skip_next_rounded,
                              '下一集',
                              _index + 1 < widget.detail.episodes.length
                                  ? () => unawaited(_play(_index + 1))
                                  : null,
                              size: 42,
                              iconSize: 24,
                            ),
                          ],
                        ),
                      ),
                      if (_loading)
                        const Positioned(
                          left: 0,
                          right: 0,
                          bottom: 34,
                          child: IgnorePointer(
                            child: Center(
                              child: SizedBox.square(
                                dimension: 22,
                                child: CircularProgressIndicator(
                                  strokeWidth: 2.5,
                                ),
                              ),
                            ),
                          ),
                        ),
                      if (_error != null)
                        Positioned(
                          left: 12,
                          right: 12,
                          bottom: 38,
                          child: Text(
                            uiTraditional(_error!),
                            maxLines: 2,
                            overflow: TextOverflow.ellipsis,
                            textAlign: TextAlign.center,
                            style: const TextStyle(
                              color: Colors.white,
                              shadows: [
                                Shadow(color: Colors.black, blurRadius: 5),
                              ],
                            ),
                          ),
                        ),
                      Positioned(
                        left: 8,
                        right: 8,
                        bottom: 2,
                        child: StreamBuilder<Duration>(
                          stream: _player.stream.position,
                          initialData: _player.state.position,
                          builder: (context, positionSnapshot) {
                            final duration = _player.state.duration;
                            final durationMs = duration.inMilliseconds;
                            final maxValue = durationMs > 0
                                ? durationMs.toDouble()
                                : 1.0;
                            final position =
                                _desktopMiniSeekValue ??
                                (positionSnapshot.data ??
                                        _player.state.position)
                                    .inMilliseconds
                                    .toDouble();
                            final currentValue = position
                                .clamp(0.0, maxValue)
                                .toDouble();
                            return Row(
                              children: [
                                Text(
                                  _desktopMiniClock(
                                    Duration(
                                      milliseconds: currentValue.round(),
                                    ),
                                  ),
                                  style: const TextStyle(
                                    color: Colors.white,
                                    fontSize: 11,
                                  ),
                                ),
                                Expanded(
                                  child: SliderTheme(
                                    data: SliderTheme.of(context).copyWith(
                                      trackHeight: 3,
                                      activeTrackColor: Colors.white,
                                      inactiveTrackColor: Colors.white38,
                                      thumbColor: Colors.white,
                                      overlayShape:
                                          const RoundSliderOverlayShape(
                                            overlayRadius: 8,
                                          ),
                                      thumbShape: const RoundSliderThumbShape(
                                        enabledThumbRadius: 5,
                                      ),
                                    ),
                                    child: Slider(
                                      value: currentValue,
                                      max: maxValue,
                                      onChanged: durationMs <= 0 || _loading
                                          ? null
                                          : (value) => setState(
                                              () =>
                                                  _desktopMiniSeekValue = value,
                                            ),
                                      onChangeEnd: durationMs <= 0
                                          ? null
                                          : (value) {
                                              setState(
                                                () => _desktopMiniSeekValue =
                                                    null,
                                              );
                                              unawaited(
                                                _seekTo(
                                                  Duration(
                                                    milliseconds: value.round(),
                                                  ),
                                                ),
                                              );
                                            },
                                    ),
                                  ),
                                ),
                                Text(
                                  _desktopMiniClock(duration),
                                  style: const TextStyle(
                                    color: Colors.white,
                                    fontSize: 11,
                                  ),
                                ),
                              ],
                            );
                          },
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ],
          );
        },
      ),
    );
  }

  Future<void> _enterPictureInPicture() async {
    DiaryService.add(
      '[PiP] button tapped platform=${Platform.operatingSystem} '
      'supported=$_pictureInPictureSupported active=$_pictureInPictureActive '
      'requested=$_pictureInPictureRequested loading=$_loading '
      'error=${_error != null} panelOpen=$_panelOpen',
    );
    if (_pictureInPictureRequested ||
        _pictureInPictureActive ||
        !_canUsePictureInPicture ||
        _closed ||
        _loading ||
        _error != null ||
        _panelOpen) {
      DiaryService.add(
        '[PiP] button ignored reason='
        '${_pictureInPictureRequested
            ? "already-requested"
            : _pictureInPictureActive
            ? "already-active"
            : !_canUsePictureInPicture
            ? "unsupported"
            : _closed
            ? "closed"
            : _loading
            ? "loading"
            : _error != null
            ? "playback-error"
            : _panelOpen
            ? "panel-open"
            : "unknown"}',
      );
      if (!_canUsePictureInPicture && !_closed && mounted) {
        _notice('iOS 尚未回報子母畫面支援，請重新開啟播放頁後再試');
      }
      return;
    }
    if (Platform.isIOS) {
      await _enterIosPictureInPicture();
      return;
    }
    _interactions.cancel();
    _syncPictureInPicture();
    // Do not remount the video output while Android is moving it into PiP.
    // The Surface is refreshed once after the Activity returns to foreground.
    final rawRatio = _aspectRatio.isFinite && _aspectRatio > 0
        ? _aspectRatio
        : 16 / 9;
    final ratio = rawRatio.clamp(1 / 2.39, 2.39).toDouble();
    final width = ratio >= 1 ? (1000 * ratio).round() : 1000;
    final height = ratio >= 1 ? 1000 : (1000 / ratio).round();
    _setPictureInPictureStatus(requested: true);
    await WidgetsBinding.instance.endOfFrame;
    if (!mounted || _closed) return;
    final sourceRect = _pictureInPictureSourceRect();
    final arguments = <String, int>{'width': width, 'height': height};
    if (sourceRect != null) arguments.addAll(sourceRect);
    try {
      final status = await AppDevice.channel.invokeMapMethod<String, dynamic>(
        'enterPictureInPicture',
        arguments,
      );
      if (!mounted || _closed) return;
      final supported = status?['supported'] == true;
      final active = status?['active'] == true;
      final requested = status?['requested'] == true;
      _setPictureInPictureStatus(
        supported: supported,
        active: active,
        requested: requested && !active,
      );
      if (!supported || (!active && !requested)) {
        _notice('目前裝置不支援子母畫面');
      } else if (requested && !active) {
        _pictureInPictureExitTimer?.cancel();
        _pictureInPictureExitTimer = Timer(const Duration(seconds: 2), () {
          if (!_closed &&
              _pictureInPictureRequested &&
              !_pictureInPictureActive) {
            _setPictureInPictureStatus(requested: false);
          }
        });
      }
    } on PlatformException {
      _setPictureInPictureStatus(requested: false);
      _notice('無法進入子母畫面，請檢查系統權限');
    } on MissingPluginException {
      _setPictureInPictureStatus(supported: false, requested: false);
      _notice('目前平台不支援子母畫面');
    }
  }

  Map<String, int>? _pictureInPictureSourceRect() {
    final paneContext = _videoPaneKey.currentContext;
    final renderObject = paneContext?.findRenderObject();
    if (paneContext == null ||
        renderObject is! RenderBox ||
        !renderObject.hasSize) {
      return null;
    }
    final topLeft = renderObject.localToGlobal(Offset.zero);
    final size = renderObject.size;
    final ratio =
        MediaQuery.maybeOf(paneContext)?.devicePixelRatio ??
        View.of(paneContext).devicePixelRatio;
    final left = (topLeft.dx * ratio).round().clamp(0, 100000);
    final top = (topLeft.dy * ratio).round().clamp(0, 100000);
    final right = ((topLeft.dx + size.width) * ratio).round().clamp(0, 100000);
    final bottom = ((topLeft.dy + size.height) * ratio).round().clamp(
      0,
      100000,
    );
    if (right <= left || bottom <= top) return null;
    return {'left': left, 'top': top, 'right': right, 'bottom': bottom};
  }

  void _attachLanPlayback() {
    LanController.current?.attachPlayback(
      LanPlaybackHost(
        identity: _lanIdentity,
        title:
            '${uiTraditional(widget.detail.drama.title)} · ${episodeOptionLabel(widget.detail.episodes[_index])}',
        stop: _stopForLan,
      ),
    );
  }

  void _acknowledgeHandoff() {
    final handoff = widget.handoff;
    if (!_handoffOwned ||
        handoff == null ||
        handoff.cancelled ||
        handoff.started.isCompleted ||
        _closed ||
        _loading ||
        _error != null ||
        _openedIndex != _index ||
        _index != widget.initialIndex ||
        widget.store.profileEpoch != _profileEpoch) {
      return;
    }
    final currentPlan = _plan;
    if (currentPlan == null) return;
    final planError = lanHandoffPlanError(currentPlan);
    if (planError != null) {
      handoff.fail(planError);
      return;
    }
    final state = _player.state;
    final position = state.position.inMilliseconds / 1000;
    final duration = state.duration.inMilliseconds / 1000;
    if (duration > 0 && handoff.position > duration + 2) {
      handoff.fail('續播位置超過接收端分集時長');
      return;
    }
    if (!state.playing ||
        state.buffering ||
        (state.width ?? 0) <= 0 ||
        position < handoff.position - .5 ||
        position > handoff.position + 20) {
      return;
    }
    _lanFirstPosition ??= position;
    if (position >= _lanFirstPosition! + .15) handoff.acknowledge(position);
  }

  Future<void> _stopForLan() async {
    final generation = _generation;
    await _serialize(() async {
      if (_closed ||
          generation != _generation ||
          widget.store.profileEpoch != _profileEpoch) {
        return;
      }
      _playIntent = false;
      _interactions.cancel();
      _enhancement.suspend();
      _health.reset();
      _sustainedBuffering.reset();
      await _player.pause().timeout(
        _playbackStopTimeout,
        onTimeout: () =>
            throw TimeoutException('暫停播放器逾時（區域播放交接）', _playbackStopTimeout),
      );
      await _saveProgressForPlayback(flush: true, reason: 'lan_handoff');
    });
  }

  /// Encrypted (CENC) playback: Cast/DLNA receivers cannot decrypt,
  /// so the cast entry is marked 不可投屏 up front and tapping it
  /// explains why instead of starting device discovery.
  bool get _castBlocked => _plan?.decryptionKey.isNotEmpty ?? false;

  Future<void> _pushToDevice() async {
    if (_panelOpen ||
        _closed ||
        _loading ||
        _error != null ||
        widget.mediaId != null) {
      return;
    }
    // iOS投屏入口已依需求移除；裝置互聯僅負責收藏與觀看進度同步。
    if (Platform.isIOS) return;
    if (_castBlocked) {
      _interactions.cancel();
      setState(() => _panelOpen = true);
      try {
        await showEncryptedCastBlockedDialog(context);
      } finally {
        if (mounted && !_closed) setState(() => _panelOpen = false);
      }
      return;
    }
    final generation = _generation;
    final index = _index;
    bool current() =>
        mounted &&
        !_closed &&
        generation == _generation &&
        index == _index &&
        widget.store.profileEpoch == _profileEpoch;
    _interactions.cancel();
    setState(() => _panelOpen = true);
    try {
      Future<Map<String, dynamic>> discoverCastDevices() async {
        var multicastLockAcquired = false;
        try {
          if (Platform.isAndroid) {
            await AppDevice.channel.invokeMethod<void>(
              'acquireCastMulticastLock',
            );
            multicastLockAcquired = true;
          }
          List<dynamic> dlnaItems = const [];
          List<Map<String, dynamic>> googleCastItems = const [];
          try {
            final result = await widget.repository.cast('discover');
            dlnaItems = (result['items'] as List? ?? const []).toList();
          } catch (error) {
            DiaryService.add(
              '[Cast] dlna_discovery_failed error=${playbackDiagnosticError(error)}',
            );
          }
          if (Platform.isAndroid || Platform.isWindows) {
            try {
              googleCastItems = await GoogleCastController.instance.discover();
            } catch (error) {
              DiaryService.add(
                '[Cast] google_cast_discovery_failed error=${playbackDiagnosticError(error)}',
              );
            }
          }
          DiaryService.add(
            '[Cast] discovery_summary dlna=${dlnaItems.length} google_cast=${googleCastItems.length}',
          );
          for (final item in dlnaItems.whereType<Map>()) {
            DiaryService.add(
              '[Cast] dlna_receiver name=${item['name'] ?? ''} id=${item['id'] ?? ''}',
            );
          }
          for (final item in googleCastItems) {
            final metadata = item['metadata'] is Map
                ? Map<String, dynamic>.from(item['metadata'] as Map)
                : const <String, dynamic>{};
            DiaryService.add(
              '[Cast] google_cast_receiver name=${item['name'] ?? ''} '
              'id=${item['id'] ?? ''} address=${item['address'] ?? ''} '
              'port=${item['port'] ?? ''} model=${metadata['md'] ?? ''}',
            );
          }
          final items = <dynamic>[...dlnaItems, ...googleCastItems];
          items.sort((a, b) {
            final nameA = a is Map ? (a['name'] ?? '').toString() : '';
            final nameB = b is Map ? (b['name'] ?? '').toString() : '';
            return nameA.toLowerCase().compareTo(nameB.toLowerCase());
          });
          return {'items': items};
        } finally {
          if (multicastLockAcquired) {
            try {
              await AppDevice.channel.invokeMethod<void>(
                'releaseCastMulticastLock',
              );
            } catch (error) {
              DiaryService.add(
                '[Cast] multicast_lock_release_failed error=${playbackDiagnosticError(error)}',
              );
            }
          }
        }
      }

      final device = await showCastDevicePicker(
        context,
        discovery: discoverCastDevices(),
      );
      if (device == null || !current()) return;
      final startMs = (_currentPosition * 1000).round();
      if (device.isGoogleCast) {
        final plan = await widget.repository.prepareHandoff(
          widget.detail.drama,
          widget.detail.episodes[index],
          quality: _requestedQuality,
        );
        if (!current()) return;
        if (plan == null || plan.url.isEmpty) {
          throw StateError('目前片源無法取得可投放的播放網址');
        }
        if (plan.local || plan.decryptionKey.isNotEmpty) {
          throw StateError('此影片為加密內容（如紅果），Google Cast/DLNA 無法解密播放；請改用裝置互聯在另一台裝置的 D-TV 接續播放，或改選非加密片源投屏');
        }
        await GoogleCastController.instance.play(
          deviceJson: device.payload,
          plan: plan,
          title:
              '${uiTraditional(widget.detail.drama.title)} · ${episodeOptionLabel(widget.detail.episodes[index])}',
          startMs: startMs,
        );
      } else {
        await widget.repository.cast(
          'play',
          device: device.id,
          drama: widget.detail.drama,
          episode: widget.detail.episodes[index],
          quality: _requestedQuality,
          startMs: startMs,
        );
      }
      if (!current()) return;
      _playIntent = false;
      await _player.pause().timeout(
        _playbackStopTimeout,
        onTimeout: () => throw TimeoutException('暫停本機播放器逾時'),
      );
      await _saveProgress(flush: true);
      if (!current()) return;
      if (device.isGoogleCast) {
        await showGoogleCastPlaybackControls(context, device: device);
      } else {
        await showCastPlaybackControls(
          context,
          repository: widget.repository,
          device: device,
        );
      }
    } catch (error) {
      if (mounted && !_closed) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text(uiTraditional(error.toString()))),
        );
      }
    } finally {
      if (mounted && !_closed) setState(() => _panelOpen = false);
    }
  }

  void _syncPreload() {
    if (_closed) return;
    _syncPictureInPicture();
    if (!_preloadEnabled ||
        !_foreground ||
        widget.localOnly ||
        _androidTvMemory.suppressSpeculativePreload ||
        _plan?.local == true ||
        _plan?.fullEpisodeUnverified == true ||
        _loading ||
        _error != null ||
        _openedIndex != _index ||
        widget.store.profileEpoch != _profileEpoch ||
        widget.store.locked ||
        _index + 1 >= widget.detail.episodes.length) {
      _preloader.clear();
      return;
    }
    final state = _player.state;
    if (!state.playing || state.buffering || !_playIntent) {
      _preloader.pause();
      return;
    }
    // Use the final 30 seconds of real playback time, adjusting for speed.
    // Retain the buffer safety gate and native bounded media prefetch, so the
    // next episode does not compete with the currently playing episode.
    if (!PlaybackPreloader.shouldPrepareNext(
      duration: state.duration,
      position: state.position,
      bufferedUntil: state.buffer,
      rate: _speed,
    )) {
      return;
    }
    _preloader.prepare(
      widget.detail.drama,
      widget.detail.episodes[_index + 1],
      quality: _requestedQuality,
    );
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final formFactor = AppLayout.formFactorOf(context);
    final television = formFactor == FormFactor.television;
    if (_formFactor != formFactor) {
      // Opening a player is an explicit fullscreen action on every platform.
      // Keep that state when device metrics settle or the layout family changes.
      if (widget.store.playbackPreferences.autoFullscreen) {
        _automaticFullscreenSuppressed = false;
      }
      _interactions.cancel();
    }
    _formFactor = formFactor;
    _television = television;
    if (widget.store.playbackPreferences.preload == null) {
      _preloadEnabled = widget.store.playbackPreferences.preloads(
        television: television,
      );
    }
    // Migrate the aggressive legacy default once on Android TV while preserving
    // an intentional optimized/software choice made after this migration.
    if (Platform.isAndroid &&
        television &&
        !_tvDecoderPolicyMigrated &&
        !_mpvEmbedBackend &&
        widget.store.needsTvDecoderSafePresetMigration) {
      _tvDecoderPolicyMigrated = true;
      if (_televisionDecoder == TelevisionDecoder.optimized) {
        _televisionDecoder = TelevisionDecoder.hardware;
      }
      unawaited(
        widget.store
            .migrateTvDecoderSafePreset()
            .then<void>(
              (_) => DiaryService.add(
                '[Sync] completed legacy TV decoder preset migration',
              ),
            )
            .catchError((Object error) {
              DiaryService.add(
                '[Sync] decoder preset migration failed: ${playbackDiagnosticError(error)}',
              );
            }),
      );
    } else if (television) {
      _tvDecoderPolicyMigrated = true;
    }
    _orientationController = AppOrientationScope.maybeOf(context);
    _syncInitialPlaybackFullscreen();
    final orientation = MediaQuery.orientationOf(context);
    if ((Platform.isWindows ||
            (Platform.isAndroid && _androidPlayerEngine != 'exo')) &&
        orientation == Orientation.landscape &&
        !_portraitBlurDefaultMigrationRequested &&
        widget.store.needsPortraitBlurLandscapeDefaultMigration) {
      _portraitBlurDefaultMigrationRequested = true;
      _portraitBlurBackground = true;
      unawaited(widget.store.migratePortraitBlurLandscapeDefault());
    }
    if (_lastOrientation != null &&
        _lastOrientation != orientation &&
        widget.store.playbackPreferences.autoFullscreen) {
      _automaticFullscreenSuppressed = false;
      _interactions.cancel();
    }
    _lastOrientation = orientation;
    _scheduleSystemUi();
  }

  void _syncInitialPlaybackFullscreen() {
    if (!_fullscreen || _initialFullscreenApplied) return;
    _initialFullscreenApplied = true;
    if (!playbackWindowStartsFullscreen(
      desktopMiniPlayer: widget.desktopMiniPlayer,
    )) {
      // A desktop mini-player is a normal, independently resizable window.
      _fullscreen = false;
      _automaticFullscreenSuppressed = true;
      return;
    }
    if (_television) {
      _scheduleSystemUi();
      return;
    }
    if (Platform.isWindows || Platform.isMacOS) {
      unawaited(
        windowManager.setFullScreen(true).catchError((Object error) {
          DiaryService.add(
            '[Player] initial desktop fullscreen failed: ${playbackDiagnosticError(error)}',
          );
        }),
      );
      return;
    }
    if (_mobile || _formFactor == FormFactor.pad || Platform.isIOS) {
      final future =
          _orientationController?.setPlayback(
            this,
            fullscreen: true,
            aspectRatio: _aspectRatio,
          ) ??
          SystemChrome.setPreferredOrientations(
            AppOrientationController.orientations(
              television: false,
              phone: _mobile,
              fullscreen: true,
              aspectRatio: _aspectRatio,
            ),
          );
      unawaited(
        future.catchError((Object error) {
          DiaryService.add(
            '[Player] initial mobile fullscreen failed: ${playbackDiagnosticError(error)}',
          );
        }),
      );
      _scheduleSystemUi();
    }
  }

  void _syncFullscreenOrientationForVideo() {
    if (!_fullscreen ||
        _television ||
        !(Platform.isIOS || _mobile || _formFactor == FormFactor.pad)) {
      return;
    }
    final future =
        _orientationController?.setPlayback(
          this,
          fullscreen: true,
          aspectRatio: _aspectRatio,
        ) ??
        SystemChrome.setPreferredOrientations(
          AppOrientationController.orientations(
            television: false,
            phone: _mobile,
            fullscreen: true,
            aspectRatio: _aspectRatio,
          ),
        );
    unawaited(
      future.catchError((Object error) {
        DiaryService.add(
          '[Player] fullscreen video orientation sync failed: ${playbackDiagnosticError(error)}',
        );
      }),
    );
  }

  void _scheduleSystemUi() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted ||
          _closed ||
          (!_mobile &&
              !_television &&
              _formFactor != FormFactor.pad &&
              !Platform.isIOS)) {
        return;
      }
      final fullscreen = _showFullscreen;
      if (_systemFullscreen == fullscreen) return;
      _systemFullscreen = fullscreen;
      unawaited(
        SystemChrome.setEnabledSystemUIMode(
          fullscreen ? SystemUiMode.immersiveSticky : SystemUiMode.edgeToEdge,
        ),
      );
    });
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    final previous = _lifecycleState;
    _lifecycleState = state;
    if (state != AppLifecycleState.resumed) _volumeMemory.flush();
    final playerState = _player.state;
    DiaryService.add(
      '[PlaybackLifecycle] from=${previous.name} to=${state.name} '
      'generation=$_generation foreground=$_foreground intended=$_playIntent '
      'playing=${playerState.playing} buffering=${playerState.buffering} '
      'pipActive=$_pictureInPictureActive pipRequested=$_pictureInPictureRequested '
      'positionMs=${playerState.position.inMilliseconds} '
      'route=${_plan?.routeIndex ?? -1}/${_plan?.routeCount ?? 0} '
      'session=${_plan == null ? 'none' : playbackDiagnosticId(_plan!.session)}',
    );
    // Android 12+ auto-enter PiP does not call onUserLeaveHint. The Activity
    // can therefore report paused before onPictureInPictureModeChanged(true).
    // Detect the same state that enabled native auto-enter and mark the PiP
    // transition pending before ordinary background handling can pause MPV.
    final androidAutoPipTransition =
        state == AppLifecycleState.paused &&
        !_pictureInPictureActive &&
        playbackLifecycleShouldRetainAndroidPictureInPicture(
          android: Platform.isAndroid,
          systemSupported: _pictureInPictureSupported,
          playing:
              !_loading && _error == null && _playIntent && playerState.playing,
          enabled: widget.store.playbackPreferences.autoPictureInPicture,
          television: _television,
        );
    if (androidAutoPipTransition && !_pictureInPictureRequested) {
      _pictureInPictureExitTimer?.cancel();
      DiaryService.add(
        '[PiP] Android auto-enter transition detected before native mode callback; retaining playback',
      );
      _setPictureInPictureStatus(requested: true);
    }
    if (Platform.isIOS &&
        state != AppLifecycleState.resumed &&
        _iosAutoPictureInPicturePrepared &&
        !_pictureInPictureActive) {
      _setPictureInPictureStatus(requested: true);
      DiaryService.add(
        '[PiP] iOS background transition with automatic PiP prepared',
      );
    } else if (Platform.isIOS &&
        state == AppLifecycleState.resumed &&
        _pictureInPictureRequested &&
        !_pictureInPictureActive) {
      _setPictureInPictureStatus(requested: false);
    }
    // A preloaded URL can refer to the loopback listener invalidated while
    // iOS was suspended. Release only the standby plan, not active PiP.
    if (Platform.isIOS &&
        state == AppLifecycleState.resumed &&
        previous != AppLifecycleState.resumed) {
      _preloader.clear();
    }
    _applyLifecycleVisibility();
    if (state == AppLifecycleState.resumed &&
        Platform.isAndroid &&
        _androidPipSurfaceRestorePending) {
      _scheduleAndroidPictureInPictureSurfaceRefresh();
    }
    if (state == AppLifecycleState.resumed &&
        _pictureInPictureHandoff &&
        _pendingPictureInPictureRestorePositionMs != null) {
      unawaited(_restorePictureInPictureHandoff());
    }
  }

  Future<void> _releasePlayback(String session, String reason) async {
    DiaryService.add(
      '[Recovery] release reason=$reason generation=$_generation session=${playbackDiagnosticId(session)}',
    );
    try {
      await widget.repository.release(session).timeout(_playbackReleaseTimeout);
    } on TimeoutException {
      // Session cleanup must not block switching/reloading the next episode.
      DiaryService.add(
        '[Recovery] release_timeout reason=$reason generation=$_generation session=${playbackDiagnosticId(session)}',
      );
    } catch (error) {
      DiaryService.add(
        '[Recovery] release_error reason=$reason generation=$_generation error=${playbackDiagnosticError(error)}',
      );
    }
  }

  Future<void> _saveProgressForPlayback({
    required bool flush,
    required String reason,
  }) async {
    try {
      await _saveProgress(flush: flush).timeout(
        _playbackCleanupTimeout,
        onTimeout: () => throw TimeoutException(
          '儲存觀看進度逾時（$reason）',
          _playbackCleanupTimeout,
        ),
      );
    } catch (error) {
      DiaryService.add(
        '[Play] cleanup_failure stage=save_progress reason=$reason error=${playbackDiagnosticError(error)}',
      );
      rethrow;
    }
  }

  Future<void> _beforeMediaForPlayback({required String reason}) async {
    try {
      await _enhancement.beforeMedia().timeout(
        _playbackCleanupTimeout,
        onTimeout: () => throw TimeoutException(
          '清理畫質增強逾時（$reason）',
          _playbackCleanupTimeout,
        ),
      );
    } catch (error) {
      DiaryService.add(
        '[Play] cleanup_failure stage=enhancement reason=$reason error=${playbackDiagnosticError(error)}',
      );
      rethrow;
    }
  }

  Future<void> _stopPlayerForPlayback({required String reason}) async {
    try {
      await _player.stop().timeout(
        _playbackStopTimeout,
        onTimeout: () =>
            throw TimeoutException('停止舊播放器逾時（$reason）', _playbackStopTimeout),
      );
    } catch (error) {
      DiaryService.add(
        '[Play] cleanup_failure stage=player_stop reason=$reason error=${playbackDiagnosticError(error)}',
      );
      rethrow;
    }
  }

  Future<void> _setPlaybackProperty(
    NativePlayer platform,
    String property,
    String value,
  ) async {
    try {
      await platform
          .setProperty(property, value)
          .timeout(
            _playbackPropertyTimeout,
            onTimeout: () => throw TimeoutException(
              '設定播放器參數逾時：$property',
              _playbackPropertyTimeout,
            ),
          );
    } catch (error) {
      // Do not log property values; some properties include signed/decryption
      // data. Only the safe setting name is needed for diagnostics.
      DiaryService.add(
        '[Play] setup_property_failure property=$property error=${playbackDiagnosticError(error)}',
      );
      rethrow;
    }
  }

  void _queueRecovery({required String reason}) {
    if (_closed || !_acceptErrors || _error != null) {
      return;
    }
    _pendingError = true;
    if (!_foreground || (_errorTimer?.isActive ?? false)) {
      return;
    }
    final ticket = _generation;
    final position = _player.state.position;
    DiaryService.add('[Recovery] queued reason=$reason generation=$ticket');
    _errorTimer = Timer(const Duration(milliseconds: 900), () {
      if (_closed || ticket != _generation || !_foreground || !_acceptErrors) {
        return;
      }
      if (_androidTvVideoFailed &&
          !(ModalRoute.of(context)?.isCurrent ?? true)) {
        // Finish the user's remote-controlled dialog before replacing its
        // underlying player route.
        _queueRecovery(reason: 'android_tv_video_failure');
        return;
      }
      _pendingError = false;
      final state = _player.state;
      // Advancing audio and video metadata do not prove that frames render.
      if (!_androidTvVideoFailed &&
          state.playing &&
          !state.buffering &&
          (state.width ?? 0) > 0 &&
          state.position > position + const Duration(milliseconds: 300)) {
        return;
      }
      unawaited(_recover(
        reason: _androidTvVideoFailed ? 'android_tv_video_failure' : reason,
      ));
    });
  }

  // With interop probing disabled the dxva2-egl probe error no longer
  // arrives, so the no-video watchdog must not depend on it: hardware
  // rendering with interop disabled gets the same bounded software
  // recovery if playback advances without ever showing dimensions.
  bool get _windowsRenderRecoveryArmed =>
      _windowsEglFailure || _windowsHwdecInteropDisabled;

  bool get _canRecoverWindowsEgl =>
      Platform.isWindows &&
      _windowsRenderRecoveryArmed &&
      !_windowsSoftwareRendering &&
      !widget.recoveryRestarted &&
      widget.handoff == null &&
      !widget.desktopMiniPlayer &&
      !_desktopMiniActive &&
      widget.playerFactory == null &&
      widget.videoBuilder == null &&
      _plan != null &&
      _plan!.url.isNotEmpty &&
      !_plan!.local;

  Future<void> _recover({required String reason}) async {
    final current = _plan;
    if (_closed ||
        !_acceptErrors ||
        !_foreground ||
        current == null ||
        _error != null) {
      return;
    }
    _acceptErrors = false;
    _errorTimer?.cancel();
    _pendingError = false;
    final position = _currentPosition;
    final androidVideoFailure =
        _canRecreateAndroidTvVideo &&
        (_androidTvVideoFailed || _nativeTvSurface != null);
    if (androidVideoFailure) {
      if (_androidTvVideoPath == AndroidTvVideoPath.copy) {
        await _forgetAndroidTvCopy();
      } else if (_androidTvVideoPath == AndroidTvVideoPath.software) {
        await _forgetAndroidTvSoftware();
      }
      final next = _androidTvVideoPath == AndroidTvVideoPath.nativeSurface
          ? _normalAndroidTvPath()
          : _androidTvVideoPath!.next;
      if (next != null) {
        DiaryService.add(
          '[Recovery] android_tv_decoder_fallback from=${_androidTvVideoPath!.name} to=${next.name} generation=$_generation position_ms=${(position * 1000).round()}',
        );
        await _recreatePlayerForRecovery(
          current,
          position,
          androidTvPath: next,
          playWhenReady: _playIntent,
        );
        return;
      }
      DiaryService.add(
        '[Recovery] android_tv_decoder_exhausted generation=$_generation',
      );
    }
    if (reason == 'windows_egl_no_video' && _canRecoverWindowsEgl) {
      _windowsEglStartupFailedThisRun = true;
      if (!_countedStartupSurfaceFailure) {
        _countedStartupSurfaceFailure = true;
        _windowsStartupSurfaceFailures.recordFailure();
      }
      DiaryService.add(
        '[Recovery] recreate_player reason=windows_egl_no_video software=true generation=$_generation',
      );
      await _recreatePlayerForRecovery(
        current,
        position,
        windowsSoftware: true,
      );
      return;
    }
    final androidRedFruit =
        Platform.isAndroid &&
        const {'hongguo', 'redfruit'}.contains(widget.detail.drama.source);
    final duoduoSource = widget.detail.drama.source == 'duoduo';
    final multiRouteRecovery = duoduoSource;
    final fallbackQuality = _bufferRecoveryActive
        ? lowerBufferRecoveryQuality(current, requestedQuality: _requestedQuality)
        : null;
    final action = androidVideoFailure || current.local
        ? PlaybackRecoveryAction.stop
        : _recovery.next(
            current,
            // Duoduo and Guipian can retain a stale stream session after
            // route changes. Try two alternates, refresh once, then recreate
            // the player once; recoveryRestarted prevents a restart loop.
            allowLowerQuality: fallbackQuality != null,
            allowPlayerRecreate:
                !_bufferRecoveryActive &&
                !androidRedFruit &&
                !widget.recoveryRestarted &&
                widget.handoff == null &&
                widget.playerFactory == null &&
                widget.videoBuilder == null,
            routeDead: reason == 'demuxer_open_error',
            alternativeAttemptLimit: androidRedFruit
                ? 2
                : multiRouteRecovery
                ? 2
                : null,
            recoveryDurationLimit: androidRedFruit
                ? const Duration(seconds: 75)
                : multiRouteRecovery
                ? const Duration(seconds: 60)
                : null,
          );
    DiaryService.add(
      '[Recovery] start reason=$reason action=${action.name} generation=$_generation route=${current.routeIndex}/${current.routeCount} session=${playbackDiagnosticId(current.session)} position=${_player.state.position.inMilliseconds} duration=${_player.state.duration.inMilliseconds} buffering=${_player.state.buffering}',
    );
    if (action == PlaybackRecoveryAction.lowerQuality) {
      _bufferRecoveryQuality = fallbackQuality;
      DiaryService.add(
        '[Recovery] temporary_quality=${fallbackQuality} '
        'generation=$_generation preference=$_requestedQuality',
      );
    }
    if (action == PlaybackRecoveryAction.recreatePlayer) {
      // An EGL initialization warning alone is not sufficient evidence: many
      // streams subsequently decode successfully. Use software only on the
      // existing bounded recovery restart if a valid media plan never showed video.
      final useSoftware =
          Platform.isWindows &&
          _windowsRenderRecoveryArmed &&
          !_windowsSoftwareRendering &&
          !windowsHasCompleteVideoDimensions(
            _player.state.width,
            _player.state.height,
          );
      if (useSoftware && !_countedStartupSurfaceFailure) {
        _countedStartupSurfaceFailure = true;
        _windowsStartupSurfaceFailures.recordFailure();
      }
      await _recreatePlayerForRecovery(
        current,
        position,
        windowsSoftware: useSoftware,
      );
      return;
    }
    if (action == PlaybackRecoveryAction.stop) {
      _resumePosition = position;
      final ticket = _generation;
      try {
        await _serialize(() async {
          if (_closed || ticket != _generation) {
            return;
          }
          try {
            await _saveProgressForPlayback(
              flush: false,
              reason: 'recovery_stop',
            );
            _openedIndex = -1;
            await _stopPlayerForPlayback(reason: 'recovery_stop');
          } finally {
            await _releasePlayback(current.session, 'recovery_stop');
          }
        });
      } catch (_) {}
      if (mounted && !_closed && ticket == _generation) {
        _loadingOverlayTimer?.cancel();
        setState(() {
          _loading = false;
          _showLoadingOverlay = false;
          _localFailure = current.local;
          final summary = androidVideoFailure
              ? '視訊解碼及相容輸出仍無法啟動，請降低畫質或換一集重試。'
              : current.local
              ? widget.allowOnlineFallback
                    ? '本機影片讀取失敗，請重試；也可以手動改為線上播放。'
                    : '本機影片讀取失敗，請重試或改為線上播放。'
              : _bufferRecoveryActive
                  ? '串流速度持續不足，已停止自動重試。請稍後重試或選擇其他畫質／集數。'
                  : '自動恢復未成功，請檢查網路後重試，也可換一集或選擇其他畫質選項。';
          final detail = _lastPlaybackError;
          _error = detail == null || detail.isEmpty
              ? summary
              : '$summary\n播放器回報：$detail';
        });
      }
      return;
    }
    await _play(
      _index,
      position: position,
      recoveryAction: action,
      // Route fallback is automatic: keep the viewing surface unobstructed.
      showControlsOnReady: false,
    );
  }

  AndroidTvVideoPath _normalAndroidTvPath() {
    final previous = widget.androidTvNativeSurfaceReturnPath;
    if (_nativeTvSurface != null && previous != null &&
        previous != AndroidTvVideoPath.nativeSurface) {
      return previous;
    }
    return androidTvInitialVideoPath(
      _televisionDecoder,
      preferCopy: _hasLearnedAndroidTvCopy,
      preferSoftware: _hasLearnedAndroidTvSoftware,
    );
  }

  void _nativeSurfaceFailure(String reason) {
    if (_closed || _nativeTvSurface == null || _androidTvVideoFailed) return;
    _androidTvVideoFailureGeneration = _generation;
    _lastPlaybackError = 'SurfaceView 硬解測試不穩定';
    DiaryService.add('[VideoOutput] native_surface_test_failure reason=$reason generation=$_generation');
    _queueRecovery(reason: 'android_tv_native_surface_failure');
  }

  Future<void> _recreatePlayerForRecovery(
    PlaybackPlan? current,
    double position, {
    bool windowsSoftware = false,
    AndroidTvVideoPath? androidTvPath,
    bool playWhenReady = true,
  }) async {
    final ticket = _generation;
    if (androidTvPath != null && mounted && !_closed) {
      _acceptErrors = false;
      _errorTimer?.cancel();
      _pendingError = false;
      setState(() {
        _loading = true;
        _showLoadingOverlay = true;
        _loadingMessage = androidTvPath == AndroidTvVideoPath.nativeSurface
            ? '正在啟動 SurfaceView 硬解測試'
            : '正在切換相容解碼方式';
        _error = null;
      });
    }
    try {
      await _serialize(() async {
        if (_closed || ticket != _generation) return;
        await _saveProgressForPlayback(flush: true, reason: 'recreate_player');
        await _beforeMediaForPlayback(reason: 'recreate_player');
        if (_closed || ticket != _generation) return;
        _openedIndex = -1;
        await _stopPlayerForPlayback(reason: 'recreate_player');
        if (identical(_plan, current)) _plan = null;
        if (current != null) {
          await _releasePlayback(current.session, 'recovery_recreate_player');
        }
      });
    } catch (error) {
      DiaryService.add(
        '[Recovery] recreate_player_prepare_failed error=${playbackDiagnosticError(error)}',
      );
      if (mounted && !_closed && ticket == _generation) {
        setState(() {
          _loading = false;
          _showLoadingOverlay = false;
          _error = '備用線路已耗盡，重新啟動播放器失敗；請退出播放後重新進入。';
        });
      }
      return;
    }
    if (!mounted || _closed || ticket != _generation) return;
    if (androidTvPath != null &&
        !(ModalRoute.of(context)?.isCurrent ?? true)) {
      // Do not replace a newly opened modal route. User can close it or exit.
      setState(() {
        _loading = false;
        _showLoadingOverlay = false;
        _error = '播放解碼器切換已中斷，請關閉選單後重新播放。';
      });
      return;
    }
    DiaryService.add(
      '[Recovery] recreate_player_screen generation=$ticket position_ms=${(position * 1000).round()} restarted=false',
    );
    // Wait for native disposal before starting another MediaCodec session.
    if (androidTvPath != null) _androidPlayerDisposal = Completer<bool>();
    final route = PageRouteBuilder<void>(
      settings: const RouteSettings(name: 'DTVPlaybackRecoveryRestart'),
      transitionDuration: Duration.zero,
      reverseTransitionDuration: Duration.zero,
      pageBuilder: (context, animation, secondaryAnimation) => PlayerScreen(
        detail: widget.detail,
        initialIndex: _index,
        initialPosition: position,
        localOnly: widget.localOnly,
        allowOnlineFallback: widget.allowOnlineFallback,
        mediaId: widget.mediaId,
        repository: widget.repository,
        store: widget.store,
        recoveryRestarted: androidTvPath == null || widget.recoveryRestarted,
        windowsSoftwareRenderingOverride:
            windowsSoftware || widget.windowsSoftwareRenderingOverride,
        androidTvVideoPathOverride:
            androidTvPath ?? widget.androidTvVideoPathOverride,
        androidTvNativeSurfaceReturnPath:
            androidTvPath == AndroidTvVideoPath.nativeSurface
                ? _androidTvVideoPath
                : null,
        previousAndroidPlayerDisposed: _androidPlayerDisposal?.future,
        initialPlayWhenReady: playWhenReady,
        initialForceOnline: _forceOnline,
      ),
      transitionsBuilder: (context, animation, secondaryAnimation, child) =>
          child,
    );
    unawaited(Navigator.of(context).pushReplacement<void, void>(route));
  }

  void _finishStartupOverlayWhenVideoIsVisible(String signal) {
    if (_closed || !mounted || !_loading || _error != null || _plan == null ||
        _androidTvVideoFailed) {
      return;
    }
    final state = _player.state;
    if (!playbackStartupVideoIsVisible(
      playing: state.playing,
      buffering: state.buffering,
      playIntent: _playIntent,
      foreground: _foreground,
      width: state.width,
      height: state.height,
    )) {
      return;
    }

    _loadingOverlayTimer?.cancel();
    setState(() {
      _loading = false;
      _showLoadingOverlay = false;
    });
    DiaryService.add(
      '[Play] startup_overlay_dismissed generation=$_generation '
      'episode=$_index signal=$signal positionMs=${state.position.inMilliseconds}',
    );
    _acknowledgeHandoff();
    _menuRevision.value++;
  }

  void _togglePlayback() {
    if (_closed || _loading || _error != null) return;
    _handoffOwned = false;
    widget.handoff?.fail('接收端已操作播放');
    _interactions.cancel();
    _playIntent = !_player.state.playing;
    if (_playIntent) _enhancement.mediaReady();
    _health.reset();
    _sustainedBuffering.reset();
    _windowsEglRecovery.reset();
    if (_playIntent && _player.state.completed) {
      unawaited(_play(_index));
      return;
    }
    unawaited(_player.playOrPause());
    if (!_playIntent) unawaited(_saveProgress(flush: true));
  }

  Future<void> _saveProgress({bool flush = false}) async {
    if (_openedIndex < 0 ||
        _plan?.fullEpisodeUnverified == true ||
        widget.store.profileEpoch != _profileEpoch) {
      return;
    }
    final position = _player.state.position.inMilliseconds / 1000;
    final duration = _player.state.duration.inMilliseconds / 1000;
    if (position < .1) {
      return;
    }
    final store = widget.store;
    final progressKey =
        '${widget.mediaId ?? widget.detail.drama.id}:$_openedIndex:$position:$duration';
    if (_savedProgressKey == progressKey && _saveWarning == null) {
      if (flush && widget.mediaId == null) LanController.current?.flush();
      return;
    }
    final entry = WatchEntry(
      drama: widget.repository.catalogUpdates.current(widget.detail.drama),
      episode: widget.detail.episodes[_openedIndex].number,
      position: position,
      duration: duration,
      updatedAt: DateTime.now(),
    );
    try {
      await Future<void>.value();
      if (store.profileEpoch != _profileEpoch) return;
      if (widget.mediaId == null) {
        await store.saveWatch(entry, notify: flush);
        if (flush) LanController.current?.flush();
      } else {
        await store.saveMediaWatch(widget.mediaId!, entry);
      }
      _savedProgressKey = progressKey;
      if (mounted && !_closed && _saveWarning != null) {
        setState(() => _saveWarning = null);
      }
    } catch (_) {
      if (mounted && !_closed && _saveWarning == null) {
        setState(() => _saveWarning = '觀看進度尚未儲存，請檢查儲存空間後重試。');
      }
    }
  }

  Future<void> _serialize(Future<void> Function() operation) {
    final next = _operations.catchError((Object _) {}).then((_) => operation());
    _operations = next;
    return next;
  }

  Future<void> _play(
    int index, {
    double position = 0,
    PlaybackRecoveryAction? recoveryAction,
    bool playWhenReady = true,
    PlaybackPlan? handoffPlan,
    bool showControlsOnReady = true,
  }) {
    // Repeated remote or completion events for the same in-flight request
    // must not restart URL resolution or MPV. A manual quality/route change
    // (or a genuine recovery action) remains independent.
    if (recoveryAction != null || handoffPlan != null) {
      _activeNormalPlay = null;
      _activeNormalPlayKey = null;
      return _playImpl(index, position: position, recoveryAction: recoveryAction,
          playWhenReady: playWhenReady, handoffPlan: handoffPlan,
          showControlsOnReady: showControlsOnReady);
    }
    final key = (index, position, _requestedQuality, _forceOnline,
        playWhenReady, showControlsOnReady);
    final active = _activeNormalPlay;
    if (active != null && _activeNormalPlayKey == key) {
      DiaryService.add('[Play] duplicate_open_coalesced episode=$index');
      return active;
    }
    late final Future<void> operation;
    operation = _playImpl(index, position: position,
        playWhenReady: playWhenReady,
        showControlsOnReady: showControlsOnReady).whenComplete(() {
      if (identical(_activeNormalPlay, operation)) {
        _activeNormalPlay = null;
        _activeNormalPlayKey = null;
      }
    });
    _activeNormalPlayKey = key;
    _activeNormalPlay = operation;
    return operation;
  }

  Future<void> _playImpl(
    int index, {
    double position = 0,
    PlaybackRecoveryAction? recoveryAction,
    bool playWhenReady = true,
    PlaybackPlan? handoffPlan,
    bool showControlsOnReady = true,
  }) async {
    if (_closed ||
        widget.store.profileEpoch != _profileEpoch ||
        index < 0 ||
        index >= widget.detail.episodes.length) {
      return;
    }
    await _initialVolumeReady;
    if (_closed || !mounted || widget.store.profileEpoch != _profileEpoch) {
      if (handoffPlan != null) {
        await _releasePlayback(handoffPlan.session, 'initial_play_cancelled');
      }
      return;
    }
    final volumeBeforeOpen = _television ? null : _volumeMemory.value;
    final playClock = Stopwatch()..start();
    var cleanupMs = 0;
    var resolveMs = 0;
    var setupMs = 0;
    var openMs = 0;
    var playbackStage = 'prepare';
    _interactions.cancel();
    if (widget.handoff != null &&
        handoffPlan == null &&
        recoveryAction == null) {
      _handoffOwned = false;
      widget.handoff?.fail('接收端已更換播放內容');
    }
    if (index != _index) _forceOnline = false;
    final episodeToOpen = widget.detail.episodes[index];
    PlaybackPlan? warmed;
    var preloadBypassReason = '';
    if (handoffPlan != null) {
      // The detail page transfers ownership of an already-resolved session.
      // Consume it directly instead of resolving a second session for the
      // same episode. Ignoring this plan can leave the original proxy session
      // released while the player is still using the newly-resolved one.
      warmed = handoffPlan;
      preloadBypassReason = 'handoff';
    } else if (recoveryAction != null) {
      preloadBypassReason = 'recovery';
    } else if (widget.localOnly) {
      preloadBypassReason = 'local_only';
    } else if (!_preloadEnabled) {
      preloadBypassReason = 'disabled';
    } else {
      warmed = _preloader.take(
        widget.detail.drama,
        episodeToOpen,
        quality: _requestedQuality,
        online: _forceOnline,
      );
    }
    if (warmed == null && preloadBypassReason.isNotEmpty) {
      DiaryService.add(
        '[NextEpisodePreload] take hit=false source=${widget.detail.drama.source} dramaId=${widget.detail.drama.id} episode=${episodeToOpen.number} reason=$preloadBypassReason',
      );
    }
    final preloadResolveMs = warmed == null ? 0 : _preloader.lastTakeResolveMs;
    final playbackSource = handoffPlan != null
        ? 'handoff'
        : recoveryAction != null
        ? 'recovery'
        : warmed != null
        ? 'preloaded'
        : 'api';
    _preloader.clear();
    final ticket = ++_generation;
    _androidTvVideoFailureGeneration = null;
    _resetAndroidTvFallbackSync();
    _windowsEglRecovery.reset();
    if (recoveryAction == null) _lastPlaybackError = null;
    _enhancement.suspend();
    _seekSequence++;
    _acceptErrors = false;
    _syncDiagnosticTimer?.cancel();
    _syncDiagnosticTimer = null;
    _framePacingDiagnosticTimer?.cancel();
    _framePacingDiagnosticTimer = null;
    _framePacingLastCounters.clear();
    _framePacingLastSampleAt = null;
    _framePacingLastPosition = null;
    _framePacingLastBuffering = null;
    _lastPlaybackBuffering = null;
    _pendingError = false;
    _errorTimer?.cancel();
    _loadingOverlayTimer?.cancel();
    final recoveringStartup = recoveryAction != null ||
        (_openedIndex < 0 && widget.previousAndroidPlayerDisposed != null);
    if (!recoveringStartup) _showLoadingOverlay = false;
    _actualPlaybackInfo = '等待播放器回報';
    _health.reset();
    _sustainedBuffering.reset();
    _recoveryStability.reset();
    _recoveryBudgetPendingReset = recoveryAction != null;
    if (recoveryAction == null) {
      _recovery.reset();
      _recoveryBudgetPendingReset = false;
      _bufferRecoveryActive = false;
      _bufferRecoveryQuality = null;
      _playIntent = playWhenReady;
    }
    _resumePosition = position;
    // The independent mini-player must report an episode change immediately,
    // even before the new stream emits its first non-zero position.
    widget.onProgress?.call(index, position);
    _showControlsOnPlaybackReady = showControlsOnReady;
    setState(() {
      _index = index;
      _loading = true;
      _showLoadingOverlay = recoveringStartup;
      _error = null;
      _hongguoAuthorizationCode = '';
      _localFailure = false;
      _loadingMessage = switch (recoveryAction) {
        PlaybackRecoveryAction.alternative => '正在切換備用線路',
        PlaybackRecoveryAction.refresh => '正在重新取得播放網址',
        PlaybackRecoveryAction.lowerQuality => '串流速度不足，正在嘗試較低畫質',
        _ => _nativeTvSurface != null
            ? '正在準備 SurfaceView 硬解測試'
            : recoveringStartup ? '正在切換相容解碼方式' : '正在準備播放',
      };
    });
    // Don't flash a spinner for streams that start quickly.
    _loadingOverlayTimer = Timer(const Duration(milliseconds: 350), () {
      // The native open Future can lag behind MPV's first decoded video frame
      // on a cold app install. Re-check player state before showing a stale
      // startup spinner over a picture that is already playing.
      _finishStartupOverlayWhenVideoIsVisible('overlay_timer');
      if (mounted &&
          !_closed &&
          ticket == _generation &&
          _loading &&
          _error == null) {
        setState(() => _showLoadingOverlay = true);
      }
    });
    LanController.current?.detachPlayback(_lanIdentity);
    _lanIdentity = Object();
    _attachLanPlayback();
    PlaybackPlan? prepared;
    PlaybackPlan? retained;
    var warmedTransferred = false;
    bool installed = false;
    var openTimedOut = false;
    try {
      final cleanupClock = Stopwatch()..start();
      await _serialize(() async {
        if (_closed || ticket != _generation) {
          return;
        }
        final hasPreviousMedia = _openedIndex >= 0 || _plan != null;
        if (hasPreviousMedia) {
          await _saveProgressForPlayback(
            flush: true,
            reason: 'replace_or_refresh',
          );
          await _beforeMediaForPlayback(reason: 'replace_or_refresh');
          if (_closed || ticket != _generation) return;
          _openedIndex = -1;
          await _stopPlayerForPlayback(reason: 'replace_or_refresh');
          final previous = _plan;
          _plan = null;
          if (recoveryAction == PlaybackRecoveryAction.alternative) {
            retained = previous;
          } else if (previous != null) {
            await _releasePlayback(previous.session, 'replace_or_refresh');
          }
        } else {
          // A new PlayerScreen has no old decoder, effects, or media to tear down.
          _openedIndex = -1;
          _plan = null;
        }
      });
      cleanupMs = cleanupClock.elapsedMilliseconds;
      if (_closed || ticket != _generation) {
        return;
      }
      final resolveClock = Stopwatch()..start();
      if (handoffPlan != null) {
        // DetailScreen already resolved this exact episode. Consume the
        // transferred plan instead of resolving it a second time on Android
        // and iOS, where an unnecessary API round-trip can add seconds.
        warmedTransferred = true;
        prepared = await _loader.use(handoffPlan);
      } else if (retained != null) {
        prepared = await _loader.fallback(retained!);
      } else if (warmed != null) {
        warmedTransferred = true;
        prepared = await _loader.use(warmed);
      } else {
        final forceRefresh = recoveryAction == PlaybackRecoveryAction.refresh ||
            recoveryAction == PlaybackRecoveryAction.lowerQuality;
        if (forceRefresh) {
          DiaryService.add(
            '[Recovery] force_refresh_resolve generation=$ticket episode=${widget.detail.episodes[index].number}',
          );
        }
        prepared = await _loader.load(
          widget.detail.drama,
          widget.detail.episodes[index],
          quality: _bufferRecoveryQuality ?? _requestedQuality,
          localOnly: widget.localOnly,
          // A route list exhausted or returned invalid MP4 headers. Resolve
          // this episode again with force=true instead of reusing the old plan.
          online: _forceOnline || forceRefresh,
        );
      }
      resolveMs = resolveClock.elapsedMilliseconds;
      if (prepared == null) {
        // A superseded request should stay silent, but a null result for the
        // current request must not leave the loading overlay spinning forever.
        if (mounted && !_closed && ticket == _generation) {
          DiaryService.add(
            '[Play] empty_plan generation=$ticket resolveMs=$resolveMs',
          );
          _loadingOverlayTimer?.cancel();
          setState(() {
            _loading = false;
            _showLoadingOverlay = false;
            _error = '沒有取得可播放的影片網址，請重試或更換片源。';
          });
        }
        return;
      }
      final plan = prepared;
      playbackStage = 'native_plan_received';
      DiaryService.add(
        '[PlaybackStage] generation=$ticket stage=$playbackStage result=ok session=${playbackDiagnosticId(plan.session)} quality=${plan.quality} fullEpisodeUnverified=${plan.fullEpisodeUnverified}',
      );
      await _serialize(() async {
        if (_closed || ticket != _generation) {
          await _releasePlayback(plan.session, 'stale_generation');
          return;
        }
        // A fallback plan no longer depends on the previous native stream
        // session. Retire it before opening the new URL so late HLS requests
        // and MPV errors from the old playlist cannot be mistaken for errors
        // from the replacement route.
        if (retained != null) {
          final previous = retained!;
          retained = null;
          await _releasePlayback(
            previous.session,
            'fallback_previous_before_open',
          );
          if (_closed || ticket != _generation) {
            await _releasePlayback(plan.session, 'stale_after_route_release');
            return;
          }
        }
        if (plan.url.isEmpty) {
          throw AppFailure('片源未提供播放網址，請重試');
        }
        final setupClock = Stopwatch()..start();
        final platform = _player.platform;
        if (platform is NativePlayer) {
          if (Platform.isWindows || Platform.isIOS) {
            // Windows and iOS traces report MPV file-cache creation failures.
            // Keep streaming cache in RAM on these sandboxes.
            try {
              await _setPlaybackProperty(platform, 'cache-on-disk', 'no');
              DiaryService.add('[MPV] cache_on_disk=no');
            } catch (error) {
              DiaryService.add(
                '[MPV] cache_on_disk_setting_failed=${error.runtimeType}',
              );
            }
          }
          final nativeSurface = _nativeTvSurface;
          if (nativeSurface != null) {
            playbackStage = 'native_surface_attach';
            DiaryService.checkpoint('[VideoOutput] native_surface_test_attach_begin generation=$ticket');
            await nativeSurface.attach(platform);
            DiaryService.checkpoint('[VideoOutput] native_surface_test_attached generation=$ticket');
          }
          final hwdec = _androidTvVideoPath?.hwdec ?? (_windowsSoftwareRendering
              ? 'no'
              : playbackHwdecFor(
                  decoder: _televisionDecoder,
                  android: Platform.isAndroid,
                  ios: Platform.isIOS,
                  macos: Platform.isMacOS,
                  windows: Platform.isWindows,
                  mpvEmbed: _mpvEmbedBackend,
                ));
          if (hwdec != null) {
            await _setPlaybackProperty(platform, 'hwdec', hwdec);
          }
          if (Platform.isWindows && _windowsSoftwareRendering) {
            // Progressive streams must not be deinterlaced or scaled with
            // heavy filters in software rendering (visible striping);
            // GLSL enhancement is forced off for this controller above.
            await _setPlaybackProperty(platform, 'scale', 'bilinear');
            await _setPlaybackProperty(platform, 'cscale', 'bilinear');
            await _setPlaybackProperty(platform, 'dscale', 'bilinear');
            await _setPlaybackProperty(platform, 'deinterlace', 'no');
          }
          if (Platform.isAndroid) {
            if (_television) {
              final optimized =
                  _televisionDecoder == TelevisionDecoder.optimized;
              await _setPlaybackProperty(platform, 'hwdec-codecs', 'all');
              // MPV auto-safe falls back to software when no supported HW
              // decoder can be initialized; its decoder-failure fallback is
              // also enabled by default (hwdec-software-fallback=3).
              if (_mpvEmbedBackend ||
                  _androidTvVideoPath == AndroidTvVideoPath.copy) {
                // Embed and learned Copy can report "Failed to create file
                // cache." Keep demuxer cache in RAM rather than on disk.
                try {
                  await _setPlaybackProperty(platform, 'cache-on-disk', 'no');
                  DiaryService.add('[MPV] cache_on_disk=no');
                } catch (error) {
                  DiaryService.add(
                    '[MPV] cache_on_disk_setting_failed=${error.runtimeType}',
                  );
                }
              }
              if (_mpvEmbedBackend) {
                await _setPlaybackProperty(platform, 'vd-lavc-threads', '4');
              } else {
                await _setPlaybackProperty(
                  platform,
                  'opengl-pbo',
                  optimized ? 'yes' : 'no',
                );
                await _setPlaybackProperty(
                  platform,
                  'video-latency-hacks',
                  optimized ? 'yes' : 'no',
                );
                await _setPlaybackProperty(platform, 'scale', 'bilinear');
                await _setPlaybackProperty(platform, 'cscale', 'bilinear');
                await _setPlaybackProperty(platform, 'dscale', 'bilinear');
                await _setPlaybackProperty(
                  platform,
                  'correct-downscaling',
                  'no',
                );
                await _setPlaybackProperty(
                  platform,
                  'vd-lavc-skiploopfilter',
                  optimized ? 'all' :
                      _androidTvVideoPath == AndroidTvVideoPath.software
                          ? 'nonkey'
                          : 'default',
                );
                await _setPlaybackProperty(
                  platform,
                  'vd-lavc-skipidct',
                  optimized ? 'all' : 'default',
                );
                await _setPlaybackProperty(
                  platform,
                  'vd-lavc-threads',
                  _androidTvVideoPath == AndroidTvVideoPath.software ? '4' : '2',
                );
              }
              // Detect physical memory per episode. Unknown devices retain
              // the previously validated Embed and Copy buffer limits.
              await _sampleAndroidTvMemory(ticket);
              if (_closed || ticket != _generation) return;
              await _setPlaybackProperty(
                platform,
                'demuxer-max-bytes',
                '${_androidTvMemory.demuxerBytes(embed: _mpvEmbedBackend)}',
              );
              await _setPlaybackProperty(
                platform,
                'demuxer-max-back-bytes',
                '${_androidTvMemory.backBytes(embed: _mpvEmbedBackend)}',
              );
              await _setPlaybackProperty(
                platform,
                'demuxer-readahead-secs',
                _mpvEmbedBackend ? '8' : '5',
              );
            } else {
              await _setPlaybackProperty(platform, 'hwdec-codecs', 'all');
              if (!_mpvEmbedBackend) {
                await _setPlaybackProperty(
                  platform,
                  'vd-lavc-skiploopfilter',
                  'nonkey',
                );
              }
              await _setPlaybackProperty(platform, 'vd-lavc-threads', '4');
            }
            await _setPlaybackProperty(platform, 'vd-lavc-fast', 'yes');
            final videoSyncMode = playbackVideoSyncModeFor(
              android: Platform.isAndroid,
            );
            if (videoSyncMode != null) {
              await _setPlaybackProperty(platform, 'video-sync', videoSyncMode);
            }
            final frameDropMode = androidTvFrameDropMode(
              _androidTvVideoPath,
              playbackFrameDropModeFor(
                android: Platform.isAndroid,
                television: _television,
              ),
            );
            if (_androidTvVideoPath == AndroidTvVideoPath.copy) {
              DiaryService.add(
                '[VideoOutput] android_tv_copy_profile framedrop=$frameDropMode video_sync=$videoSyncMode',
              );
            }
            if (frameDropMode != null) {
              await _setPlaybackProperty(platform, 'framedrop', frameDropMode);
            }
          }
          await _setPlaybackProperty(
            platform,
            'demuxer-lavf-o',
            playbackDemuxerOptions(plan),
          );
          await _setPlaybackProperty(platform, 'network-timeout', '20');
        }
        setupMs = setupClock.elapsedMilliseconds;
        // Native setup awaits can finish after a new episode has been selected.
        // Do not open a superseded URL or install its session on the player.
        if (_closed || ticket != _generation) {
          await _releasePlayback(plan.session, 'stale_after_player_setup');
          return;
        }
        final mediaHeaders = playbackMediaHeaders(plan.headers);
        _plan = plan;
        installed = true;
        DiaryService.add(
          '[Play] open generation=$ticket route=${plan.routeIndex}/${plan.routeCount} session=${playbackDiagnosticId(plan.session)} url=${playbackDiagnosticUrl(plan.url)} headers=${mediaHeaders.keys.toList()}',
        );
        playbackStage = 'player_open';
        final openClock = Stopwatch()..start();
        final initialPosition = playbackInitialPosition(plan, position);
        final video = _video;
        final requestedPlay = _foreground && _playIntent;
        final startupSync = _startupSyncGate.take(
          enabled: _androidTvStartupSyncTrial && _startupSyncSession.available,
          androidTvEmbed: Platform.isAndroid &&
              _television &&
              _androidTvVideoPath == AndroidTvVideoPath.embed &&
              platform is NativePlayer &&
              video != null,
          normalStart: recoveryAction == null &&
              widget.previousAndroidPlayerDisposed == null &&
              !widget.recoveryRestarted &&
              widget.handoff == null &&
              !widget.desktopMiniPlayer &&
              widget.playerFactory == null &&
              widget.videoBuilder == null,
          foreground: _foreground,
          playIntent: _playIntent,
        );
        DiaryService.add(
          '[PlayStartup] generation=$ticket episode=$index '
          'initialPositionMs=${(initialPosition * 1000).round()} '
          'requestedPlay=$requestedPlay startupSync=$startupSync',
        );
        _suppressVolumePersistence = !_television;
        try {
          await _player
              .open(
                Media(
                  plan.url,
                  httpHeaders: mediaHeaders,
                  start: initialPosition > 0
                      ? Duration(milliseconds: (initialPosition * 1000).round())
                      : null,
                ),
                play: _foreground && _playIntent && !startupSync,
              )
              .timeout(
                _playbackOpenTimeout,
                onTimeout: () async {
                  openTimedOut = true;
                  // Stop the pending native load before the existing recovery
                  // pipeline switches routes or recreates the player.
                  try {
                    await _player.stop().timeout(const Duration(seconds: 2));
                  } catch (_) {}
                  throw TimeoutException(
                    'MPV 開啟串流超過 ${_playbackOpenTimeout.inSeconds} 秒',
                  );
                },
              );
          if (volumeBeforeOpen != null && !_closed && ticket == _generation) {
            await _player.setVolume(volumeBeforeOpen);
          }
          // Ignore delayed errors from the previous MPV/HLS session until the
          // replacement media has completed its open operation. A genuine
          // startup failure is still covered by the open timeout and health
          // watchdog below.
          if (!_closed && ticket == _generation) {
            _acceptErrors = true;
          }
        } finally {
          _suppressVolumePersistence = false;
        }
        openMs = openClock.elapsedMilliseconds;
        if (_closed || ticket != _generation) {
          return;
        }
        playbackStage = 'player_open_returned';
        DiaryService.add(
          '[PlaybackStage] generation=$ticket stage=$playbackStage result=ok elapsedMs=$openMs firstFrameVerified=false',
        );
        if (startupSync && video != null) {
          playbackStage = 'startup_frame_wait';
          final gateClock = Stopwatch()..start();
          final result = await finishPlaybackStartup(
            waitForFrame: () async {
              // A controller's first-frame hint is only valid on its first
              // open. Give Flutter a composition frame as well; neither
              // dimensions nor this hint prove a physical display scanout.
              await video.waitUntilFirstFrameRendered;
              await WidgetsBinding.instance.endOfFrame;
            },
            canResume: () =>
                mounted &&
                !_closed &&
                ticket == _generation &&
                _foreground &&
                _playIntent &&
                !_androidTvVideoFailed &&
                _acceptErrors &&
                widget.store.profileEpoch == _profileEpoch &&
                !widget.store.locked,
            isPlaying: () => _player.state.playing,
            resume: () async {
              DiaryService.add(
                '[PlayStartup] generation=$ticket resume_same_media '
                'positionMs=${_player.state.position.inMilliseconds}',
              );
              await _player.play().timeout(_playbackPropertyTimeout);
            },
          );
          _startupSyncSession.record(result);
          DiaryService.add(
            '[PlayStartup] generation=$ticket result=${result.name} '
            'elapsedMs=${gateClock.elapsedMilliseconds} '
            'trialAvailable=${_startupSyncSession.available}',
          );
          if (_closed || ticket != _generation) return;
        }
        final effectiveResolverMs = warmed != null
            ? preloadResolveMs
            : resolveMs;
        DiaryService.add(
          '[PlayTiming] generation=$ticket source=$playbackSource cleanupMs=$cleanupMs resolveMs=$resolveMs preloadResolveMs=$preloadResolveMs effectiveResolverMs=$effectiveResolverMs setupMs=$setupMs openMs=$openMs totalMs=${playClock.elapsedMilliseconds} backend=${_mpvEmbedBackend ? 'mpv_embed' : 'standard'}',
        );
        _openedIndex = index;
        if (_androidTvVideoFailed) {
          _queueRecovery(reason: 'android_tv_video_failure');
        }
        _startSyncDiagnostics();
        _enhancement.mediaReady();
        _attachLanPlayback();
        _health.reset();
        _sustainedBuffering.reset();
        try {
          await _interactions.applySpeed().timeout(
            _playbackSpeedTimeout,
            onTimeout: () =>
                throw TimeoutException('套用播放速度逾時', _playbackSpeedTimeout),
          );
        } on TimeoutException {
          // Rate application should not keep the loading overlay on top of a
          // stream that has already opened successfully.
          DiaryService.add('[Play] speed_apply_timeout generation=$ticket');
        }
        if (mounted && !_closed && ticket == _generation) {
          _loadingOverlayTimer?.cancel();
          // open() can return even after MediaCodec reports a definitive
          // output failure. Keep the startup overlay continuous through the
          // bounded fallback rather than dismissing it over a black frame.
          setState(() {
            _loading = _androidTvVideoFailed;
            _showLoadingOverlay = _androidTvVideoFailed;
            if (_androidTvVideoFailed) {
              _loadingMessage = '正在切換相容解碼方式';
            }
          });
          if (!_androidTvVideoFailed) _acknowledgeHandoff();
          _menuRevision.value++;
          unawaited(_refreshActualPlaybackInfo());
        }
      });
    } catch (error) {
      DiaryService.add(
        '[Play] flow_error generation=$ticket stage=$playbackStage error=${playbackDiagnosticError(error)}',
      );
      if (!_closed && mounted && ticket == _generation) {
        if (_nativeTvSurface != null &&
            (error is DtvNativeSurfaceException ||
                (prepared != null && identical(_plan, prepared)))) {
          // A failed experiment must not poison the learned regular route.
          if (prepared != null && !identical(_plan, prepared)) {
            await _releasePlayback(prepared.session, 'native_surface_attach_failed');
          }
          if (!_closed && mounted && ticket == _generation) {
            DiaryService.add('[VideoOutput] native_surface_test_fallback stage=$playbackStage');
            await _recreatePlayerForRecovery(
              _plan,
              position,
              androidTvPath: _normalAndroidTvPath(),
              playWhenReady: _playIntent,
            );
          }
          return;
        }
        if (Platform.isWindows &&
            _windowsEglFailure &&
            !_windowsSoftwareRendering &&
            _plan == null &&
            prepared == null) {
          // Keep the source error separate; never retry or alter its media
          // plan. Without a media plan this resolve failure is not counted
          // toward software rendering.
          DiaryService.add(
            '[VideoOutput] windows_egl_no_media_plan prefer_software=${_windowsStartupSurfaceFailures.preferSoftware}',
          );
        }
        if (prepared != null && identical(_plan, prepared)) {
          _acceptErrors = true;
          if (openTimedOut) {
            DiaryService.add(
              '[Recovery] open_timeout generation=$ticket timeoutMs=${_playbackOpenTimeout.inMilliseconds}',
            );
            // A confirmed open stall should immediately use the existing
            // alternate-route/player-recreation flow.
            unawaited(_recover(reason: 'open_timeout'));
          } else {
            _queueRecovery(reason: 'open_exception');
          }
        } else if (prepared == null &&
            !widget.localOnly &&
            widget.handoff == null &&
            !_desktopMiniActive &&
            verificationDetailNeedsWebView(
              widget.detail.drama.source,
              error,
            ) &&
            verificationSupjavDirectPlayUrl(widget.detail.drama)
                .isNotEmpty) {
          // supjav detail layer walled the native resolve
          // (Chen 2026-12-23 screenshot): open the in-app
          // verification WebView and auto-continue after the
          // user passes it — never the retry-seconds panel.
          // Only supjav routes here (single-episode work; the
          // direct-play address is empty for every other
          // source, Jable included).
          _loadingOverlayTimer?.cancel();
          if (mounted && !_closed && ticket == _generation) {
            setState(() {
              _loading = false;
              _showLoadingOverlay = false;
              _error = null;
              _verificationPending = true;
            });
            unawaited(_routeSupjavVerification(position: position));
          }
        } else {
          if (prepared != null) {
            await _releasePlayback(prepared.session, 'failed_preparation');
          }
          if (mounted && !_closed && ticket == _generation) {
            _loadingOverlayTimer?.cancel();
            setState(() {
              _loading = false;
              _showLoadingOverlay = false;
              _localFailure =
                  (error is AppFailure && error.code == 'local_media') ||
                  (widget.localOnly && !_forceOnline);
              _hongguoAuthorizationCode =
                  widget.detail.drama.source == 'hongguo' &&
                      error is AppFailure &&
                      const {
                        'hongguo_signature_rejected',
                        'hongguo_authentication_required',
                        'hongguo_verification_required',
                        'hongguo_protected_media',
                        'hongguo_access_rejected',
                        'hongguo_full_episode_unverified',
                        'hongguo_full_episode_unavailable',
                      }.contains(error.code)
                  ? error.code
                  : '';
              _error = error is AppFailure
                  ? error.message
                  : error is TimeoutException
                  ? (error.message ?? '播放載入逾時，請重試或更換片源。')
                  : '無法播放這一集：${playbackDiagnosticError(error)}';
              widget.handoff?.fail(_error!);
            });
          }
        }
      } else if (prepared != null && !installed) {
        await _releasePlayback(prepared.session, 'failed_preparation');
      }
    } finally {
      if (warmed != null && !warmedTransferred) {
        await _releasePlayback(warmed.session, 'unused_preload');
      }
      if (retained != null) {
        await _releasePlayback(retained!.session, 'fallback_previous');
      }
    }
  }

  void _startSyncDiagnostics() {
    _syncDiagnosticTimer?.cancel();
    _framePacingDiagnosticTimer?.cancel();
    _framePacingLastCounters.clear();
    _framePacingLastSampleAt = null;
    if (_player is LunaExoPlayer) {
      if (Platform.isAndroid && _television) {
        unawaited(_logExoPlaybackEnvironment());
      }
      return;
    }
    if (!_displaySyncDiagnosticsApplies || _player.platform is! NativePlayer) {
      return;
    }
    unawaited(_logPlaybackSyncHealth());
    unawaited(_logFramePacingDiagnostics());
    _syncDiagnosticTimer = Timer.periodic(const Duration(seconds: 15), (_) {
      if (!_closed && _acceptErrors && _foreground && _player.state.playing) {
        unawaited(_logPlaybackSyncHealth());
      }
    });
    // Sample cumulative frame counters and timing properties frequently enough
    // to expose short stalls that a 15-second health snapshot can miss.
    // Reads MPV properties and detects sustained Android TV Copy A/V drift.
    _framePacingDiagnosticTimer = Timer.periodic(
      playbackFramePacingSampleInterval,
      (_) {
        if (!_closed && _acceptErrors && _foreground && _player.state.playing) {
          unawaited(_logFramePacingDiagnostics());
        }
      },
    );
  }

  Future<void> _sampleAndroidTvMemory(int generation) async {
    if (!Platform.isAndroid || !_television ||
        widget.playerFactory != null || widget.videoBuilder != null) {
      return;
    }
    try {
      final raw = await AppDevice.channel
          .invokeMapMethod<String, dynamic>('playbackMemoryInfo')
          .timeout(const Duration(milliseconds: 750));
      if (raw == null || _closed || generation != _generation) return;
      final previousBlurMode = _androidTvBlurMode;
      _androidTvMemory = AndroidTvMemory.fromPlatform(raw);
      if (mounted && previousBlurMode != _androidTvBlurMode) {
        setState(() {});
        DiaryService.add('[VideoOutput] android_tv_portrait_blur=${_androidTvBlurMode.name}');
      }
      if (_androidTvMemory.constrained || _androidTvMemory.lowMemory) {
        // Bound decoded poster memory without evicting active live images.
        final cache = PaintingBinding.instance.imageCache;
        const budget = 32 * AndroidTvMemory.mib;
        if (cache.maximumSizeBytes > budget) cache.maximumSizeBytes = budget;
        if (cache.maximumSize > 160) cache.maximumSize = 160;
      }
      if (_androidTvMemory.suppressSpeculativePreload) _preloader.clear();
      if (_nativeTvSurface != null && _androidTvMemory.lowMemory &&
          _portraitBlurBackground && _aspectRatio < 1) {
        _nativeSurfaceFailure('portrait_blur_memory_pressure');
      }
      DiaryService.add(
        '[Memory] generation=$generation totalBytes=${_androidTvMemory.totalBytes} '
        'availableBytes=${_androidTvMemory.availableBytes} pssBytes=${_androidTvMemory.pssBytes} '
        'constrained=${_androidTvMemory.constrained} lowMemory=${_androidTvMemory.lowMemory}',
      );
    } catch (_) {
      // Memory diagnostics cannot prevent playback on older hosts.
    }
  }

  Future<void> _refreshActualPlaybackInfo() async {
    if (_closed || _actualPlaybackInfoBusy) return;
    final generation = _generation;
    final platform = _player.platform;
    _actualPlaybackInfoBusy = true;
    try {
      final values = <String, String>{};
      if (platform is NativePlayer) {
        for (final property in const [
          'hwdec-current', 'current-vo', 'video-codec', 'container-fps',
          'frame-drop-count', 'decoder-frame-drop-count', 'avsync',
          'demuxer-cache-duration',
        ]) {
          try {
            final value = await platform.getProperty(property)
                .timeout(const Duration(milliseconds: 750));
            values[property] = value.trim();
          } catch (_) {}
          if (_closed || generation != _generation) return;
        }
      }
      final state = _player.state;
      final hwdec = values['hwdec-current'] ?? '';
      final decoder = hwdec.isEmpty || hwdec == 'auto' || hwdec == 'n/a'
          ? '未知'
          : hwdec == 'no'
          ? ((state.width ?? 0) > 0 ? '軟體解碼' : '尚未確認')
          : hwdec.contains('copy')
          ? 'Copy 硬體解碼 ($hwdec)'
          : '硬體解碼 ($hwdec)';
      String value(String property) {
        final result = values[property];
        return result == null || result.isEmpty ? '未知' : result;
      }
      if (_closed || generation != _generation) return;
      _actualPlaybackInfo = [
        '播放引擎：${platform is NativePlayer ? 'MPV' : '平台播放器'}',
        '實際解碼：$decoder · 輸出：${value('current-vo')}',
        '編碼：${value('video-codec')}',
        '解析度：${(state.width ?? 0) > 0 && (state.height ?? 0) > 0 ? '${state.width} × ${state.height}' : '未知'} · FPS：${value('container-fps')}',
        '輸出掉幀：${value('frame-drop-count')} · 解碼掉幀：${value('decoder-frame-drop-count')}',
        '影音同步差：${value('avsync')} 秒 · 緩衝：${value('demuxer-cache-duration')} 秒',
        if (Platform.isAndroid && _television) _androidTvMemory.summary,
      ].join('\n');
      _menuRevision.value++;
    } finally {
      _actualPlaybackInfoBusy = false;
    }
  }

  Future<void> _logPlaybackSyncHealth() async {
    final platform = _player.platform;
    if (_closed ||
        !_displaySyncDiagnosticsApplies ||
        platform is! NativePlayer) {
      return;
    }
    final generation = _generation;
    const properties = <String>[
      'avsync',
      'total-avsync-change',
      'decoder-frame-drop-count',
      'frame-drop-count',
      'mistimed-frame-count',
      'video-sync',
      'framedrop',
      'hwdec',
      'hwdec-current',
      'current-vo',
      'current-gpu-context',
      'opengl-pbo',
      'video-latency-hacks',
      'demuxer-readahead-secs',
      'container-fps',
      'estimated-vf-fps',
      'display-fps',
      'estimated-display-fps',
      'display-sync-active',
      'vsync-ratio',
      'vo-delayed-frame-count',
      'demuxer-cache-duration',
      'paused-for-cache',
    ];
    final values = <String>[];
    for (final property in properties) {
      try {
        final value = await platform.getProperty(property);
        values.add('$property=$value');
      } catch (_) {
        values.add('$property=n/a');
      }
      if (_closed || generation != _generation) return;
    }
    final displaySummary = await _readAndroidDisplaySummary();
    if (_closed || generation != _generation) return;
    await _sampleAndroidTvMemory(generation);
    if (_closed || generation != _generation) return;
    if (_panelOpen) unawaited(_refreshActualPlaybackInfo());
    DiaryService.add(
      '[Sync] generation=$generation decoder=${_televisionDecoder.name} '
      '${values.join(' ')} $displaySummary',
    );
  }

  Future<void> _logExoPlaybackEnvironment() async {
    final displaySummary = await _readAndroidDisplaySummary();
    if (_closed) return;
    DiaryService.add(
      '[ExoPlayerEnvironment] $displaySummary '
      'frame-drop-counters=not-exposed-by-video_player '
      'decoder=platform-managed buffer-control=plugin-default',
    );
  }

  Future<String> _readAndroidDisplaySummary() async {
    if (!Platform.isAndroid) return 'android-display=n/a';
    try {
      final info = await AppDevice.channel
          .invokeMapMethod<String, dynamic>('displayInfo')
          .timeout(const Duration(milliseconds: 750));
      if (info == null) return 'android-display=n/a';
      final refresh = info['refreshRateHz'] ?? 'n/a';
      final mode = info['modeId'] ?? 'n/a';
      final width = info['width'] ?? 'n/a';
      final height = info['height'] ?? 'n/a';
      return 'android-display-refresh-hz=$refresh '
          'android-display-mode=$mode android-display-size=${width}x$height';
    } catch (_) {
      return 'android-display=n/a';
    }
  }

  Future<void> _logFramePacingDiagnostics() async {
    if (_framePacingDiagnosticBusy ||
        _closed ||
        !_acceptErrors ||
        !_foreground ||
        !_player.state.playing ||
        !_displaySyncDiagnosticsApplies) {
      return;
    }
    final platform = _player.platform;
    if (platform is! NativePlayer) return;

    _framePacingDiagnosticBusy = true;
    final generation = _generation;
    final syncEpoch = _androidTvFallbackSyncEpoch;
    final sampledAt = DateTime.now();
    final previousAt = _framePacingLastSampleAt;
    _framePacingLastSampleAt = sampledAt;
    final intervalMs = previousAt == null
        ? 0
        : sampledAt.difference(previousAt).inMilliseconds;
    final state = _player.state;
    final previousPosition = _framePacingLastPosition;
    final positionDeltaMs = previousPosition == null
        ? 'baseline'
        : (state.position - previousPosition).inMilliseconds.toString();
    final expectedDeltaMs = playbackExpectedPositionDeltaMilliseconds(
      elapsed: Duration(milliseconds: intervalMs),
      rate: state.rate,
    );
    final bufferedAheadMs = playbackBufferedAheadMilliseconds(
      position: state.position,
      bufferedEnd: state.buffer > Duration.zero ? state.buffer : null,
    );
    final bufferingTransition =
        _framePacingLastBuffering != null &&
        _framePacingLastBuffering != state.buffering;
    _framePacingLastPosition = state.position;
    _framePacingLastBuffering = state.buffering;
    final values = <String>[];
    String? sampledHwdec;
    String? sampledVo;
    double? sampledAvsync;
    double? sampledFps;
    int? sampledDroppedFrames;
    bool pausedForCache = false;
    try {
      for (final property in playbackFramePacingProperties) {
        String value;
        try {
          value = await platform.getProperty(property);
        } catch (_) {
          value = 'n/a';
        }
        if (_closed || generation != _generation) return;
        values.add('$property=$value');
        if (property == 'hwdec-current') sampledHwdec = value;
        if (property == 'current-vo') sampledVo = value;
        if (property == 'avsync') sampledAvsync = double.tryParse(value.trim());
        if (property == 'container-fps') sampledFps = double.tryParse(value.trim());
        if (property == 'paused-for-cache') pausedForCache = value == 'yes';
        if (playbackFramePacingCounterProperties.contains(property)) {
          final previous = _framePacingLastCounters[property];
          values.add(
            '$property-delta=${playbackDiagnosticCounterDelta(value, previous)}',
          );
          final current = int.tryParse(value.trim());
          if (current != null) {
            if ((property == 'frame-drop-count' ||
                property == 'decoder-frame-drop-count') &&
                previous != null && current >= previous) {
              final delta = current - previous;
              if (sampledDroppedFrames == null || delta > sampledDroppedFrames) {
                sampledDroppedFrames = delta;
              }
            }
            _framePacingLastCounters[property] = current;
          }
        }
      }
      if (_closed || generation != _generation) return;
      if (_canRecreateAndroidTvVideo &&
          (_androidTvVideoPath == AndroidTvVideoPath.copy ||
              _androidTvVideoPath == AndroidTvVideoPath.software ||
              _androidTvVideoPath == AndroidTvVideoPath.nativeSurface) &&
          !_androidTvVideoFailed &&
          syncEpoch == _androidTvFallbackSyncEpoch) {
        final latest = _player.state;
        final eligible = !_loading &&
            _acceptErrors &&
            _foreground &&
            _playIntent &&
            _openedIndex == _index &&
            !bufferingTransition &&
            !state.buffering &&
            latest.playing &&
            !latest.completed &&
            !latest.buffering &&
            !pausedForCache &&
            (state.rate - 1).abs() <= 0.01 &&
            (latest.rate - 1).abs() <= 0.01 &&
            (_plan?.local == true || (bufferedAheadMs ?? 0) >= 2000);
        final actualCopy = sampledHwdec != null && sampledVo != null &&
            androidTvCopyOutputConfirmed(hwdec: sampledHwdec, vo: sampledVo);
        final actualSoftware = sampledHwdec != null && sampledVo != null &&
            androidTvSoftwareOutputConfirmed(hwdec: sampledHwdec, vo: sampledVo);
        if (_androidTvVideoPath == AndroidTvVideoPath.copy &&
            _androidTvCopySyncGuard.observe(
          eligible: eligible && actualCopy,
          avsync: sampledAvsync,
          positionDeltaMs: int.tryParse(positionDeltaMs),
          expectedDeltaMs: expectedDeltaMs,
        )) {
          _androidTvVideoFailureGeneration = generation;
          _lastPlaybackError = '相容硬體解碼持續影音不同步';
          DiaryService.add(
            '[VideoOutput] android_tv_copy_avsync_drift generation=$generation '
            'avsync=$sampledAvsync positionDeltaMs=$positionDeltaMs '
            'expectedDeltaMs=$expectedDeltaMs',
          );
          _queueRecovery(reason: 'android_tv_copy_avsync_drift');
        } else if (_androidTvVideoPath == AndroidTvVideoPath.copy &&
            _androidTvCopySyncGuard.stable &&
            sampledHwdec != null && sampledVo != null) {
          unawaited(_confirmAndroidTvCopy(generation, sampledHwdec, sampledVo));
        }
        if (_androidTvVideoPath == AndroidTvVideoPath.nativeSurface) {
          final actualNative = sampledHwdec != null && sampledVo != null &&
              androidTvNativeSurfaceOutputConfirmed(hwdec: sampledHwdec, vo: sampledVo);
          final drift = _nativeTvSurfaceSyncGuard.observe(
            eligible: eligible && actualNative,
            avsync: sampledAvsync,
            positionDeltaMs: int.tryParse(positionDeltaMs),
            expectedDeltaMs: expectedDeltaMs,
          );
          if (!eligible || expectedDeltaMs == null || expectedDeltaMs < 2000 ||
              expectedDeltaMs > 8000 || state.position < const Duration(seconds: 2)) {
            _nativeTvWrongOutputSamples = 0;
          } else if (!actualNative) {
            _nativeTvWrongOutputSamples++;
          } else {
            _nativeTvWrongOutputSamples = 0;
          }
          final blurOverload = _androidTvBlurGuard.observe(
            eligible: eligible && actualNative && _portraitBlurBackground &&
                _aspectRatio < 1 && !_androidTvMemory.lowMemory,
            avsync: sampledAvsync,
            positionDeltaMs: int.tryParse(positionDeltaMs),
            expectedDeltaMs: expectedDeltaMs,
            droppedFrames: sampledDroppedFrames,
            fps: sampledFps,
          );
          if (drift || _nativeTvWrongOutputSamples >= 2 || blurOverload) {
            _nativeSurfaceFailure(drift ? 'avsync_drift' :
                blurOverload ? 'portrait_blur_performance' : 'unexpected_output');
          }
        }
        if (_androidTvVideoPath == AndroidTvVideoPath.software) {
          final lightBlurActive = _androidTvBlurMode == AndroidTvBlurMode.light &&
              shouldUsePortraitBlurBackground(
                enabled: _portraitBlurBackground,
                textureRendererAvailable: _video != null,
                loading: _loading,
                hasError: _error != null,
                aspectRatio: _aspectRatio,
              );
          final suppress = _androidTvBlurGuard.observe(
            eligible: eligible && actualSoftware && lightBlurActive,
            avsync: sampledAvsync,
            positionDeltaMs: int.tryParse(positionDeltaMs),
            expectedDeltaMs: expectedDeltaMs,
            droppedFrames: sampledDroppedFrames,
            fps: sampledFps,
          );
          if (suppress && mounted) {
            setState(() => _androidTvBlurSuppressed = true);
            _resetAndroidTvFallbackSync();
            DiaryService.add(
              '[VideoOutput] android_tv_light_blur_suppressed generation=$generation '
              'avsync=$sampledAvsync dropped=$sampledDroppedFrames '
              'positionDeltaMs=$positionDeltaMs expectedDeltaMs=$expectedDeltaMs',
            );
          } else {
            final drift = _androidTvSoftwareSyncGuard.observe(
              eligible: eligible && actualSoftware,
              avsync: sampledAvsync,
              positionDeltaMs: int.tryParse(positionDeltaMs),
              expectedDeltaMs: expectedDeltaMs,
            );
            if (drift && _hasLearnedAndroidTvSoftware) {
              unawaited(_forgetAndroidTvSoftware());
            } else if (_androidTvSoftwareSyncGuard.stable) {
              unawaited(_confirmAndroidTvSoftware(generation));
            }
          }
        }
      }
      final backend = _player is LunaExoPlayer
          ? 'exo'
          : _mpvEmbedBackend
          ? 'mpv_embed'
          : 'mpv';
      DiaryService.add(
        '[FramePacing] backend=$backend generation=$generation '
        'intervalMs=$intervalMs positionMs=${state.position.inMilliseconds} '
        'positionDeltaMs=$positionDeltaMs expectedDeltaMs=${expectedDeltaMs ?? 'n/a'} '
        'bufferEndMs=${state.buffer.inMilliseconds} '
        'bufferedAheadMs=${bufferedAheadMs ?? 'n/a'} '
        'buffering=${state.buffering} bufferingTransition=$bufferingTransition '
        'playing=${state.playing} rate=${state.rate} '
        '${values.join(' ')}',
      );
    } catch (error) {
      if (!_closed && generation == _generation) {
        DiaryService.add(
          '[FramePacing] generation=$generation sample_error=${error.runtimeType}',
        );
      }
    } finally {
      _framePacingDiagnosticBusy = false;
    }
  }

  void _resetAndroidTvFallbackSync() {
    if (_androidTvVideoPath != AndroidTvVideoPath.copy &&
        _androidTvVideoPath != AndroidTvVideoPath.software &&
        _androidTvVideoPath != AndroidTvVideoPath.nativeSurface) return;
    _nativeTvSurfaceSyncGuard.reset();
    _nativeTvWrongOutputSamples = 0;
    _androidTvCopySyncGuard.reset();
    _androidTvSoftwareSyncGuard.reset();
    _androidTvBlurGuard.reset();
    _androidTvFallbackSyncEpoch++;
  }

  bool get _hasLearnedAndroidTvCopy => androidTvCopyPreferenceValid(
    widget.store.preferences.getInt(androidTvCopyPreferenceKey),
    nowMs: DateTime.now().millisecondsSinceEpoch,
  );

  AndroidTvBlurMode get _androidTvBlurMode => androidTvBlurMode(
    _androidTvVideoPath,
    constrained: _androidTvMemory.constrained,
    lowMemory: _androidTvMemory.lowMemory,
    performanceSuppressed: _androidTvBlurSuppressed,
  );

  String get _androidTvSoftwarePreferenceKey =>
      androidTvSoftwarePreferenceKey(widget.detail.drama.source);

  bool get _hasLearnedAndroidTvSoftware => androidTvSoftwarePreferenceValid(
    widget.store.preferences.getInt(_androidTvSoftwarePreferenceKey),
    nowMs: DateTime.now().millisecondsSinceEpoch,
  );

  Future<void> _forgetAndroidTvSoftware() async {
    try {
      await widget.store.preferences.remove(_androidTvSoftwarePreferenceKey);
      DiaryService.add('[VideoOutput] android_tv_software_preference_cleared');
    } catch (_) {
      DiaryService.add('[VideoOutput] android_tv_software_preference_clear_failed');
    }
  }

  Future<void> _confirmAndroidTvSoftware(int generation) async {
    final video = _video;
    if (_closed ||
        generation != _generation ||
        _androidTvVideoFailed ||
        !_androidTvSoftwareSyncGuard.stable ||
        _televisionDecoder != TelevisionDecoder.automatic ||
        _androidTvVideoPath != AndroidTvVideoPath.software ||
        widget.androidTvVideoPathOverride != AndroidTvVideoPath.software ||
        _hasLearnedAndroidTvSoftware ||
        _androidTvSoftwareConfirmationGeneration == generation ||
        video == null) {
      return;
    }
    _androidTvSoftwareConfirmationGeneration = generation;
    final epoch = _androidTvFallbackSyncEpoch;
    try {
      await video.waitUntilFirstFrameRendered.timeout(const Duration(seconds: 5));
      if (_closed ||
          generation != _generation ||
          _androidTvVideoFailed ||
          !_androidTvSoftwareSyncGuard.stable ||
          epoch != _androidTvFallbackSyncEpoch ||
          _televisionDecoder != TelevisionDecoder.automatic ||
          widget.store.profileEpoch != _profileEpoch) return;
      final saved = await widget.store.preferences.setInt(
        _androidTvSoftwarePreferenceKey,
        DateTime.now().millisecondsSinceEpoch,
      );
      DiaryService.add('[VideoOutput] android_tv_software_learned=$saved');
    } catch (_) {
      DiaryService.add('[VideoOutput] android_tv_software_confirmation_unavailable');
    } finally {
      if (_androidTvSoftwareConfirmationGeneration == generation) {
        _androidTvSoftwareConfirmationGeneration = null;
      }
    }
  }

  Future<void> _forgetAndroidTvCopy() async {
    try {
      await widget.store.preferences.remove(androidTvCopyPreferenceKey);
      DiaryService.add('[VideoOutput] android_tv_copy_preference_cleared');
    } catch (_) {
      DiaryService.add('[VideoOutput] android_tv_copy_preference_clear_failed');
    }
  }

  Future<void> _confirmAndroidTvCopy(
    int generation,
    String hwdec,
    String vo,
  ) async {
    // A rendered first frame alone is not a successful decoder: require
    // sustained A/V synchronization and near-real-time playback as well.
    final video = _video;
    if (_closed ||
        _generation != generation ||
        _androidTvVideoFailed ||
        !_androidTvCopySyncGuard.stable ||
        _televisionDecoder != TelevisionDecoder.automatic ||
        _androidTvVideoPath != AndroidTvVideoPath.copy ||
        widget.androidTvVideoPathOverride != AndroidTvVideoPath.copy ||
        _hasLearnedAndroidTvCopy ||
        _androidTvCopyConfirmationGeneration == generation ||
        video == null ||
        !androidTvCopyOutputConfirmed(hwdec: hwdec, vo: vo)) {
      return;
    }
    _androidTvCopyConfirmationGeneration = generation;
    final syncEpoch = _androidTvFallbackSyncEpoch;
    try {
      await video.waitUntilFirstFrameRendered.timeout(const Duration(seconds: 5));
      if (_closed ||
          _generation != generation ||
          _androidTvVideoFailed ||
          !_androidTvCopySyncGuard.stable ||
          syncEpoch != _androidTvFallbackSyncEpoch ||
          _televisionDecoder != TelevisionDecoder.automatic ||
          widget.store.profileEpoch != _profileEpoch) {
        return;
      }
      final saved = await widget.store.preferences.setInt(
        androidTvCopyPreferenceKey,
        DateTime.now().millisecondsSinceEpoch,
      );
      DiaryService.add('[VideoOutput] android_tv_copy_learned=$saved');
    } catch (_) {
      DiaryService.add('[VideoOutput] android_tv_copy_confirmation_unavailable');
    } finally {
      // Allow a later stable window to retry an interrupted confirmation.
      if (_androidTvCopyConfirmationGeneration == generation) {
        _androidTvCopyConfirmationGeneration = null;
      }
    }
  }

  Future<void> _logVideoOutput(VideoParams parameters) async {
    final platform = _player.platform;
    if (_closed ||
        parameters.pixelformat == null ||
        platform is! NativePlayer) {
      return;
    }
    final generation = _generation;
    try {
      final hwdec = await platform.getProperty('hwdec-current');
      final vo = await platform.getProperty('current-vo');
      if (_closed) return;
      DiaryService.add(
        '[Video] generation=$generation television=$_television decoder=${_televisionDecoderApplies ? _televisionDecoder.name : 'n/a'} hwdec=$hwdec vo=$vo format=${parameters.pixelformat} hw_format=${parameters.hwPixelformat} size=${parameters.w}x${parameters.h}',
      );
    } catch (_) {}
  }

  Future<void> _switchOnline() async {
    _forceOnline = true;
    await _retry();
  }

  /// Open the supjav detail page in the verification WebView:
  /// the user passes the challenge personally and playback
  /// auto-continues in the DTV player at [position]. Played
  /// through means this (walled) player route closes too;
  /// backing out keeps a verification panel whose retry
  /// reopens verification instead of the native resolve.
  Future<void> _routeSupjavVerification({required double position}) async {
    if (_verificationRouting || _closed || !mounted) return;
    final playUrl = verificationSupjavDirectPlayUrl(widget.detail.drama);
    if (playUrl.isEmpty) return;
    _verificationRouting = true;
    _verificationPending = true;
    DiaryService.add('[VerifyDetail] source=supjav stage=player-route');
    bool? played;
    try {
      played = await Navigator.of(context).push<bool>(
        MaterialPageRoute<bool>(
          builder: (_) => HumanVerificationBrowseScreen(
            repository: widget.repository,
            store: widget.store,
            sourceId: widget.detail.drama.source,
            initialPlayUrl: playUrl,
            initialPlayTitle: widget.detail.drama.title,
            initialPlayCover: widget.detail.drama.cover,
            initialPlayPosition: position,
          ),
        ),
      );
    } finally {
      _verificationRouting = false;
    }
    if (!mounted || _closed) return;
    if (played == true) {
      _exitPlayback(force: true);
      return;
    }
    setState(() {
      _loading = false;
      _showLoadingOverlay = false;
      _error = '尚未完成瀏覽器驗證，完成驗證後即可播放';
    });
  }

  Future<void> _retry({int? quality, bool fromBeginning = false}) async {
    final position = playbackRetryPosition(
      _currentPosition,
      fromBeginning: fromBeginning,
    );
    if (_verificationPending) {
      await _routeSupjavVerification(position: position);
      return;
    }
    if (fromBeginning) {
      DiaryService.add('[Recovery] manual_restart_from_beginning');
    }
    if (quality != null) {
      _requestedQuality = quality;
    }
    await _play(
      _index,
      position: position,
      playWhenReady: quality == null || _error != null || _player.state.playing,
    );
  }

  bool get _showFullscreen =>
      _television ||
      _fullscreen ||
      (_mobile &&
          !_automaticFullscreenSuppressed &&
          _aspectRatio >= 1 &&
          MediaQuery.orientationOf(context) == Orientation.landscape);

  Future<void> _rotate() async {
    if (_rotating || _television) {
      return;
    }
    final fullscreen = !_showFullscreen;
    final previous = _fullscreen;
    final previousSuppressed = _automaticFullscreenSuppressed;
    _interactions.cancel();
    _rotating = true;
    setState(() {
      _fullscreen = fullscreen;
      _automaticFullscreenSuppressed = !fullscreen;
    });
    try {
      if (Platform.isWindows || Platform.isMacOS) {
        await windowManager.setFullScreen(fullscreen);
      } else if (_mobile || _formFactor == FormFactor.pad) {
        await (_orientationController?.setPlayback(
              this,
              fullscreen: fullscreen,
              aspectRatio: _aspectRatio,
            ) ??
            SystemChrome.setPreferredOrientations(
              AppOrientationController.orientations(
                television: _television,
                phone: _mobile,
                fullscreen: fullscreen,
                aspectRatio: _aspectRatio,
              ),
            ));
      }
    } catch (_) {
      if (mounted && !_closed) {
        setState(() {
          _fullscreen = previous;
          _automaticFullscreenSuppressed = previousSuppressed;
        });
        _notice('無法切換全螢幕，請重試');
      }
    } finally {
      _rotating = false;
      if (mounted && !_closed) _scheduleSystemUi();
    }
  }

  void _notice(String message) {
    if (!mounted || _closed) return;
    ScaffoldMessenger.of(
      context,
    ).showSnackBar(SnackBar(content: Text(uiTraditional(message))));
  }

  String get _sleepTimerLabel => _sleepAtEpisodeEnd
      ? '本集'
      : _sleepMinutes > 0
      ? '${_sleepMinutes}分'
      : '關閉';

  void _toggleCinemaMode() {
    if (!Platform.isWindows && !Platform.isMacOS) return;
    if (_closed || _desktopMiniActive) return;
    setState(() => _cinemaMode = !_cinemaMode);
  }

  void _clearSleepTimer() {
    _sleepTimer?.cancel();
    _sleepTimer = null;
    _sleepMinutes = 0;
    _sleepAtEpisodeEnd = false;
  }

  Future<void> _setSleepTimer(int minutes, bool episodeEnd) async {
    if (_closed) return;
    _sleepTimer?.cancel();
    _sleepTimer = null;
    _sleepMinutes = minutes.clamp(0, 1440).toInt();
    _sleepAtEpisodeEnd = episodeEnd;
    if (!episodeEnd && _sleepMinutes > 0) {
      final selectedMinutes = _sleepMinutes;
      _sleepTimer = Timer(Duration(minutes: selectedMinutes), () {
        _sleepTimer = null;
        _sleepMinutes = 0;
        _sleepAtEpisodeEnd = false;
        if (_closed || !mounted) return;
        _playIntent = false;
        _interactions.cancel();
        unawaited(_player.pause());
        unawaited(_saveProgress(flush: true));
        _menuRevision.value++;
        _notice('睡眠計時已結束，播放已停止');
      });
    }
    _menuRevision.value++;
    if (episodeEnd) {
      _notice('已設定於本集結束後停止播放');
    } else if (_sleepMinutes > 0) {
      _notice('已設定 ${_sleepMinutes} 分鐘後停止播放');
    } else {
      _notice('已關閉睡眠計時');
    }
  }

  Future<void> _setPreferences(
    PlaybackPreferences preferences, {
    bool retryFromFailure = false,
    bool forceDecoder = false,
  }) async {
    if (_closed || widget.store.profileEpoch != _profileEpoch) {
      throw StateError('目前使用者已變更');
    }
    _interactions.cancel();
    final nextPreferences = preferences;
    await widget.store.setPlaybackPreferences(nextPreferences);
    if (Platform.isWindows || Platform.isMacOS) {
      try {
        await windowManager.setAlwaysOnTop(nextPreferences.desktopAlwaysOnTop);
      } catch (error) {
        DiaryService.add(
          '[Window] always_on_top_apply_failed error=${playbackDiagnosticError(error)}',
        );
      }
    }
    if (!mounted || _closed || widget.store.profileEpoch != _profileEpoch) {
      return;
    }
    final qualityChanged = nextPreferences.quality != _requestedQuality;
    final decoderChanged =
        nextPreferences.televisionDecoder != _televisionDecoder;
    _savedEnhancementPreferences = nextPreferences.enhancement;
    _enhancement.setPreferences(
      _windowsSoftwareRendering
          ? const VideoEnhancementPreferences()
          : nextPreferences.enhancement,
    );
    _playbackAspectRatio = nextPreferences.aspectRatio;
    setState(() {
      _speed = nextPreferences.speed;
      _requestedQuality = nextPreferences.quality;
      _autoAdvance = nextPreferences.autoAdvance;
      _preloadEnabled = nextPreferences.preload ?? _preloadEnabled;
      _portraitBlurBackground = nextPreferences.portraitBlurBackground;
      _televisionDecoder = nextPreferences.televisionDecoder;
      _showTelevisionClock = nextPreferences.showTelevisionClock;
    });
    if (qualityChanged) _preloader.clear();
    _syncPreload();
    _menuRevision.value++;
    _syncPictureInPicture();
    // A failed native player may reject setRate. The retry applies the
    // saved speed after opening media, so do not block error recovery on it.
    if (!retryFromFailure) await _interactions.applySpeed();
    if (!mounted || _closed || widget.store.profileEpoch != _profileEpoch) return;
    final current = _plan;
    if ((decoderChanged || forceDecoder) && _canRecreateAndroidTvVideo &&
        (current != null || retryFromFailure)) {
      if (_televisionDecoder == TelevisionDecoder.hardware) {
        await _forgetAndroidTvCopy();
        await _forgetAndroidTvSoftware();
        if (_closed || !mounted || widget.store.profileEpoch != _profileEpoch) {
          return;
        }
      }
      final desired = androidTvInitialVideoPath(
        _televisionDecoder,
        preferCopy: _hasLearnedAndroidTvCopy,
        preferSoftware: _hasLearnedAndroidTvSoftware,
      );
      if (desired != _androidTvVideoPath) {
        await _recreatePlayerForRecovery(
          current,
          _currentPosition,
          androidTvPath: desired,
          playWhenReady: retryFromFailure || _playIntent,
        );
        return;
      }
    }
    if (retryFromFailure) {
      await _retry();
    } else if (qualityChanged && _plan?.local != true) {
      await _retry(quality: nextPreferences.quality);
    } else if (decoderChanged && _televisionDecoderApplies) {
      await _retry();
    }
  }

  Future<void> _toggleFavorite() async {
    try {
      await widget.store.toggleFavorite(widget.detail.drama);
      if (mounted && !_closed) setState(() {});
    } catch (_) {
      _notice('收藏記錄未能儲存，請檢查儲存空間後重試');
    }
  }

  void _recordNestedRoutePop() {
    _lastNestedRoutePopAt = DateTime.now();
  }

  Widget _guardPlayerDialog(Widget child) => BackSafeDialog(
      // The TV child owns focus. Autofocusing this ancestor can leave all
      // remote targets unfocused, especially during a dialog transition.
      autofocus: !_television,
      onDismissed: _recordNestedRoutePop,
      child: child,
    );

  /// Desktop/mobile player shortcuts (Space/K, J/L, arrows, F, M,
  /// PageUp/PageDown on Windows/macOS). Returns true when handled so
  /// the key is not also delivered to a focused button or slider.
  bool _playerHardwareKey(KeyEvent event) {
    if (_closed || !mounted) return false;
    final primary = FocusManager.instance.primaryFocus;
    if (!playerShortcutKeyAllowed(
      enabled: widget.store.playbackPreferences.keyboardShortcutsEnabled,
      television: _television,
      panelOpen: _panelOpen,
      routeCurrent: ModalRoute.of(context)?.isCurrent ?? true,
      editingText:
          primary?.context?.findAncestorWidgetOfExactType<EditableText>() !=
          null,
    )) {
      return false;
    }
    if ((Platform.isWindows || Platform.isMacOS) &&
        event is KeyDownEvent &&
        !HardwareKeyboard.instance.isControlPressed &&
        !HardwareKeyboard.instance.isAltPressed &&
        !HardwareKeyboard.instance.isMetaPressed) {
      if (event.logicalKey == LogicalKeyboardKey.pageUp) {
        if (_index > 0) unawaited(_play(_index - 1));
        return true;
      }
      if (event.logicalKey == LogicalKeyboardKey.pageDown) {
        if (_index + 1 < widget.detail.episodes.length) {
          unawaited(_play(_index + 1));
        }
        return true;
      }
    }
    return _interactions.key(event) == KeyEventResult.handled;
  }

  Widget _buildPlayerMenu(
    BuildContext menuContext,
    PlayerMenuSection section, {
    bool compactPopover = false,
  }) {
    final menuTheme = _showFullscreen ? AppTheme.dark : Theme.of(context);
    return AnimatedBuilder(
      animation: Listenable.merge([_menuRevision, widget.store, _preloader]),
      builder: (_, _) => Theme(
        data: menuTheme,
        child: PlayerMenu(
          section: section,
          compactPopover: compactPopover,
          episodes: widget.detail.episodes,
          currentIndex: _index,
          preferences: _preferences,
          qualities: _plan?.qualities ?? [],
          actualQuality: _actualVideoQuality > 0
              ? _actualVideoQuality
              : (_plan?.quality ?? 0),
          local: _plan?.local == true,
          favorite: widget.store.isFavorite(widget.detail.drama.id),
          mobile: _mobile,
          onEpisode: (index) => Navigator.pop(menuContext, index),
          onPreferences: (preferences) async {
            await _setPreferences(preferences);
            if (compactPopover && menuContext.mounted) {
              Navigator.pop(menuContext);
            }
          },
          sleepMinutes: _sleepMinutes,
          sleepAtEpisodeEnd: _sleepAtEpisodeEnd,
          onSleepTimer: (minutes, episodeEnd) async {
            await _setSleepTimer(minutes, episodeEnd);
            if (compactPopover && menuContext.mounted) {
              Navigator.pop(menuContext);
            }
          },
          preloadStatus: _androidTvMemory.suppressSpeculativePreload
              ? '系統記憶體壓力：暫停預載入'
              : _preloader.status,
          actualPlaybackInfo: _actualPlaybackInfo,
          enhancement: _enhancementForUi,
          onCompareEnhancement: () {
            unawaited(_enhancement.toggleCompare());
            Navigator.pop(menuContext);
          },
          windowsRenderingLabel: Platform.isWindows
              ? (_windowsSoftwareRendering ? '目前：軟體渲染' : '目前：硬體渲染')
              : null,
          onWindowsRendering: Platform.isWindows
              ? _switchWindowsVideoRendering
              : null,
          onFavorite: () => widget.store.toggleFavorite(widget.detail.drama),
        ),
      ),
    );
  }

  Future<void> _openPanel(PlayerMenuSection section) async {
    if (_panelOpen || _closed) return;
    if (section == PlayerMenuSection.settings) {
      unawaited(_refreshActualPlaybackInfo());
    }
    _interactions.cancel();
    setState(() => _panelOpen = true);
    try {
      final index = await showDialog<int>(
        context: context,
        builder: (menuContext) =>
            _guardPlayerDialog(_buildPlayerMenu(menuContext, section)),
      );
      if (mounted && !_closed && index != null && index != _index) {
        await _play(index);
      }
    } finally {
      if (mounted && !_closed) {
        setState(() => _panelOpen = false);
        _playerFocus.requestFocus();
      }
    }
  }

  Future<void> _openPopoverPanel(PlayerMenuSection section, Rect anchor) async {
    if (_panelOpen || _closed || !mounted) return;
    _interactions.cancel();
    setState(() => _panelOpen = true);
    try {
      await showGeneralDialog<void>(
        context: context,
        barrierDismissible: true,
        barrierLabel: '關閉播放選單',
        barrierColor: Colors.transparent,
        transitionDuration: const Duration(milliseconds: 130),
        pageBuilder: (menuContext, _, _) {
          final viewport = MediaQuery.sizeOf(menuContext);
          final requestedHeight = PlayerMenu.compactPopoverHeight(section, [
            ...(_plan?.qualities ?? const <int>[]),
            _preferences.quality,
          ]);
          final rect = playerMenuPopoverRect(
            anchor: anchor,
            viewport: viewport,
            menuSize: Size(154, requestedHeight),
          );
          return Stack(
            fit: StackFit.expand,
            children: [
              Positioned.fromRect(
                rect: rect,
                child: _buildPlayerMenu(
                  menuContext,
                  section,
                  compactPopover: true,
                ),
              ),
            ],
          );
        },
        transitionBuilder: (_, animation, __, child) {
          final curved = CurvedAnimation(
            parent: animation,
            curve: Curves.easeOutCubic,
          );
          return FadeTransition(
            opacity: curved,
            child: ScaleTransition(
              scale: Tween<double>(begin: .96, end: 1).animate(curved),
              alignment: Alignment.bottomCenter,
              child: child,
            ),
          );
        },
      );
    } finally {
      if (mounted && !_closed) {
        setState(() => _panelOpen = false);
        _playerFocus.requestFocus();
      }
    }
  }

  Future<void> _advanceOfficialSeason() async {
    if (_advancingOfficialSeason ||
        _closed ||
        !mounted ||
        widget.store.profileEpoch != _profileEpoch) {
      return;
    }
    _advancingOfficialSeason = true;
    final generation = _generation;
    final current = widget.detail.drama;
    try {
      await _saveProgress(flush: true);
      final seasons = await widget.repository.seasons(current);
      if (_closed ||
          !mounted ||
          generation != _generation ||
          widget.store.profileEpoch != _profileEpoch) {
        return;
      }
      final currentIndex = seasons.indexWhere(
        (season) => season.drama.id == current.id,
      );
      if (currentIndex < 0 || currentIndex + 1 >= seasons.length) {
        DiaryService.add(
          '[Series] no_next_official_season current=${playbackDiagnosticId(current.id)}',
        );
        return;
      }
      final next = seasons[currentIndex + 1];
      if (next.upcoming || !next.playable) {
        _notice(next.upcoming ? '本季已播放完畢，下一季尚未上線。' : '本季已播放完畢，下一季目前無法播放。');
        return;
      }

      final nextDetail = await widget.repository.detail(next.drama);
      if (_closed ||
          !mounted ||
          generation != _generation ||
          widget.store.profileEpoch != _profileEpoch) {
        return;
      }
      if (nextDetail.episodes.isEmpty) {
        _notice('下一季尚未提供可播放的集數。');
        return;
      }
      DiaryService.add(
        '[Series] auto_advance current=${playbackDiagnosticId(current.id)} next=${playbackDiagnosticId(next.drama.id)}',
      );
      final merged = widget.repository.catalogUpdates
          .current(next.drama)
          .merge(nextDetail.drama);
      await Navigator.of(context).pushReplacement<void, void>(
        PageRouteBuilder<void>(
          settings: const RouteSettings(name: 'DTVOfficialSeasonAdvance'),
          transitionDuration: Duration.zero,
          reverseTransitionDuration: Duration.zero,
          pageBuilder: (context, animation, secondaryAnimation) => PlayerScreen(
            detail: DramaDetail(
              merged,
              nextDetail.episodes,
              warning: nextDetail.warning,
            ),
            initialIndex: 0,
            initialPosition: 0,
            repository: widget.repository,
            store: widget.store,
          ),
        ),
      );
    } catch (error) {
      if (!_closed && mounted && generation == _generation) {
        DiaryService.add(
          '[Series] auto_advance_failed error=${playbackDiagnosticError(error)}',
        );
        _notice('下一季資料暫時無法取得，播放已停止。');
      }
    } finally {
      _advancingOfficialSeason = false;
    }
  }

  Future<void> _seekTo(Duration target) async {
    if (_closed || _loading || _error != null) return;
    _handoffOwned = false;
    widget.handoff?.fail('接收端已調整播放位置');
    final ticket = ++_seekSequence;
    final generation = _generation;
    _resetAndroidTvFallbackSync();
    _sustainedBuffering.reset();
    _enhancement.ignorePerformance();
    var succeeded = false;
    try {
      await _player.seek(target);
      succeeded = true;
    } catch (_) {
      _notice('跳轉失敗，請重試');
    } finally {
      if (!_closed && ticket == _seekSequence && generation == _generation) {
        _sustainedBuffering.reset();
      }
    }
  }

  Future<void> _televisionEpisodes(BuildContext context) async {
    if (_panelOpen || _closed) return;
    setState(() => _panelOpen = true);
    int? index;
    try {
      index = await showDialog<int>(
        context: context,
        builder: (_) => _guardPlayerDialog(
          Theme(
            data: televisionTheme(AppTheme.dark),
            child: TelevisionEpisodeDialog(
              episodes: widget.detail.episodes,
              currentIndex: _index,
            ),
          ),
        ),
      );
    } finally {
      if (mounted && !_closed) setState(() => _panelOpen = false);
    }
    if (index != null && mounted && !_closed && index != _index) {
      await _play(index);
    }
  }

  Future<void> _televisionActualPlaybackInfo(BuildContext context) async {
    if (_panelOpen || _closed || !context.mounted) return;
    setState(() => _panelOpen = true);
    unawaited(_refreshActualPlaybackInfo());
    try {
      await showDialog<void>(
        context: context,
        builder: (_) => BackSafeDialog(
          autofocus: false,
          onDismissed: _recordNestedRoutePop,
          child: AnimatedBuilder(
            animation: _menuRevision,
            builder: (_, _) => Theme(
              data: televisionTheme(AppTheme.dark),
              child: TelevisionPlaybackInfoDialog(
                info: _actualPlaybackInfo,
                onRefresh: () => unawaited(_refreshActualPlaybackInfo()),
              ),
            ),
          ),
        ),
      );
    } finally {
      if (mounted && !_closed) setState(() => _panelOpen = false);
    }
  }

  Future<void> _televisionSettings(BuildContext context) async {
    if (_panelOpen || _closed) return;
    setState(() => _panelOpen = true);
    TelevisionPlaybackSetting? selection;
    try {
      final compatibleRendering = _televisionRenderingApplies
          ? await AppDevice.compatibleRendering()
          : null;
      bool? nativeSurfaceTest;
      if (_nativeTvSurfaceTestAvailable && _canRecreateAndroidTvVideo) {
        try {
          final supported = await AppDevice.channel.invokeMethod<bool>(
            'nativeSurfaceExperimentAvailable',
          ).timeout(const Duration(milliseconds: 750));
          if (supported == true) nativeSurfaceTest = _nativeTvSurface != null;
        } catch (_) {}
      }
      if (!context.mounted || _closed) return;
      selection = await showDialog<TelevisionPlaybackSetting>(
        context: context,
        builder: (menuContext) => _guardPlayerDialog(
          AnimatedBuilder(
            animation: _preloader,
            builder: (_, _) => Theme(
              data: televisionTheme(AppTheme.dark),
              child: TelevisionSettingsDialog(
                speed: _speed,
                quality: _requestedQuality,
                qualities: _plan?.qualities ?? [],
                favorite: widget.store.isFavorite(widget.detail.drama.id),
                onFavorite: _toggleFavorite,
                autoAdvance: _autoAdvance,
                preload: _preloadEnabled,
                preloadStatus: _preloader.status,
                enhancement: _enhancementForUi,
                onCompareEnhancement: () {
                  unawaited(_enhancement.toggleCompare());
                  Navigator.pop(menuContext);
                },
                decoder: _televisionDecoderApplies &&
                        (!_mpvEmbedBackend || _canRecreateAndroidTvVideo)
                    ? _televisionDecoder
                    : null,
                compatibleRendering: compatibleRendering,
                nativeSurfaceTest: nativeSurfaceTest,
              ),
            ),
          ),
        ),
      );
    } finally {
      if (mounted && !_closed) setState(() => _panelOpen = false);
    }
    if (selection == null || !mounted || _closed) return;
    if (selection.showActualPlaybackInfo) {
      await _televisionActualPlaybackInfo(context);
      return;
    }
    final nativeSurfaceTest = selection.nativeSurfaceTest;
    if (nativeSurfaceTest != null && _nativeTvSurfaceTestAvailable &&
        _canRecreateAndroidTvVideo && _plan != null) {
      DiaryService.checkpoint('[VideoOutput] native_surface_test_selected enabled=$nativeSurfaceTest');
      await _recreatePlayerForRecovery(
        _plan,
        _currentPosition,
        androidTvPath: nativeSurfaceTest
            ? AndroidTvVideoPath.nativeSurface
            : _normalAndroidTvPath(),
        playWhenReady: _playIntent,
      );
      return;
    }
    final compatibleRendering = selection.compatibleRendering;
    if (compatibleRendering != null) {
      await _switchCompatibleRendering(compatibleRendering);
      return;
    }
    try {
      await _setPreferences(
        _preferences.copyWith(
          speed: selection.speed,
          quality: selection.quality,
          autoAdvance: selection.autoAdvance ?? _autoAdvance,
          preload: selection.preload ?? _preloadEnabled,
          enhancement: selection.enhancement,
          televisionDecoder: selection.decoder,
        ),
      );
      if (selection.decoder != null && mounted && !_closed) {
        showDtvToast(context, '解碼方式已變更，已重新載入影片。');
      }
    } catch (_) {
      _notice('播放偏好未能儲存，請重試');
    }
  }

  Future<void> _switchWindowsVideoRendering() async {
    final enabled = !_windowsSoftwareRendering;
    final accepted = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: Text(enabled ? '改用軟體渲染？' : '恢復硬體渲染？'),
        content: const Text(
          '此設定只影響 Windows 影片播放器，重新進入播放器後生效。軟體渲染可能增加 CPU 使用率，不會改善片源未提供影片網址的問題。',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialogContext, false),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(dialogContext, true),
            child: const Text('套用'),
          ),
        ],
      ),
    );
    if (accepted != true || !mounted || _closed) return;
    try {
      if (!await widget.store.preferences.setBool(
        _windowsSoftwareRenderingKey,
        enabled,
      )) {
        _notice('渲染模式未能儲存，請重試');
        return;
      }
      if (!mounted || _closed) return;
      _notice('渲染模式已儲存，請退出後重新進入播放器');
    } catch (_) {
      if (mounted && !_closed) _notice('渲染模式未能儲存，請重試');
    }
  }

  Future<void> _openCompatibleRenderingRecovery() async {
    final enabled = await AppDevice.compatibleRendering();
    if (!mounted || _closed) return;
    await _switchCompatibleRendering(!enabled);
  }

  Future<void> _switchCompatibleRendering(bool enabled) async {
    final accepted = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => BackSafeDialog(
        autofocus: false,
        onDismissed: _recordNestedRoutePop,
        child: Theme(
          data: televisionTheme(AppTheme.dark),
          child: Dialog(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 640, maxHeight: 480),
              child: PlaybackFailurePanel(
                television: _television,
                title: enabled ? '開啟相容渲染模式？' : '關閉相容渲染模式？',
                message: '偏色、黑畫面或花屏時可嘗試切換；需要重新啟動 App 才會生效，播放會中斷。若無改善，可切回原模式。',
                icon: Icons.display_settings,
                actions: [
                  PlaybackFailureAction(
                    id: 'cancel',
                    label: '取消',
                    icon: Icons.arrow_back_rounded,
                    onPressed: () => Navigator.pop(dialogContext, false),
                  ),
                  PlaybackFailureAction(
                    id: 'confirm',
                    label: '立即重啟',
                    icon: Icons.restart_alt_rounded,
                    onPressed: () => Navigator.pop(dialogContext, true),
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
    if (accepted != true || !mounted || _closed) return;
    if (!await AppDevice.setCompatibleRendering(enabled)) {
      _notice('相容渲染模式未能儲存，請重試');
    }
  }

  bool get _failureCanRetry =>
      _hongguoAuthorizationCode.isEmpty ||
      _hongguoAuthorizationCode == 'hongguo_full_episode_unverified' ||
      _hongguoAuthorizationCode == 'hongguo_full_episode_unavailable';

  Future<T?> _selectFailureOption<T>({
    required String title,
    required String message,
    required List<(T, String)> options,
    required T current,
  }) async {
    if (_panelOpen || _closed || !mounted) return null;
    setState(() => _panelOpen = true);
    try {
      return await showDialog<T>(
        context: context,
        builder: (dialogContext) => BackSafeDialog(
          autofocus: false,
          onDismissed: _recordNestedRoutePop,
          child: Dialog(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 680, maxHeight: 520),
              child: PlaybackFailurePanel(
                television: _television,
                title: title,
                message: message,
                icon: Icons.tune_rounded,
                actions: [
                  for (final (value, label) in options)
                    PlaybackFailureAction(
                      id: 'choice-$value',
                      label: label,
                      icon: Icons.check_circle_outline_rounded,
                      selected: value == current,
                      onPressed: () => Navigator.of(dialogContext).pop(value),
                    ),
                  PlaybackFailureAction(
                    id: 'cancel',
                    label: '取消',
                    icon: Icons.arrow_back_rounded,
                    onPressed: () => Navigator.of(dialogContext).pop(),
                  ),
                ],
              ),
            ),
          ),
        ),
      );
    } finally {
      if (mounted && !_closed) setState(() => _panelOpen = false);
    }
  }

  Future<void> _selectFailureDecoder() async {
    final value = await _selectFailureOption<TelevisionDecoder>(
      title: '切換解碼方式',
      message: '選擇後立即重新播放。硬體優先仍會在解碼失敗時嘗試相容路徑。',
      options: const [
        (TelevisionDecoder.automatic, '自動（硬解優先）'),
        (TelevisionDecoder.hardware, '硬體解碼'),
        (TelevisionDecoder.software, '軟體解碼'),
      ],
      current: _televisionDecoder,
    );
    if (value == null || !mounted || _closed || _error == null) return;
    try {
      DiaryService.add('[Recovery] manual_decoder=${value.name}');
      await _setPreferences(
        _preferences.copyWith(televisionDecoder: value),
        retryFromFailure: true,
        forceDecoder: true,
      );
    } catch (_) {
      if (mounted && !_closed) _notice('解碼方式未能切換，請重試');
    }
  }

  Future<void> _selectFailureQuality() async {
    final available = _plan?.qualities ?? const <int>[];
    final value = await _selectFailureOption<int>(
      title: '切換畫質',
      message: available.any((value) => value > 0)
          ? '選擇後立即重新取得播放來源。'
          : '尚未取得片源畫質清單，可先指定目標畫質；實際畫質由片源決定。',
      options: [
        for (final quality in playbackFailureQualities(available, _requestedQuality))
          (quality, quality == 0 ? '自動（優先高畫質）' : '${quality}P'),
      ],
      current: _requestedQuality,
    );
    if (value == null || !mounted || _closed || _error == null) return;
    try {
      DiaryService.add('[Recovery] manual_quality=$value');
      await _setPreferences(
        _preferences.copyWith(quality: value),
        retryFromFailure: true,
      );
    } catch (_) {
      if (mounted && !_closed) _notice('畫質未能切換，請重試');
    }
  }

  Future<void> _openFailureDiary() async {
    if (_panelOpen || _closed) return;
    setState(() => _panelOpen = true);
    try {
      await DiaryService.showDiaryDialog(
        context,
        onDialogDismissed: _recordNestedRoutePop,
      );
    } finally {
      if (mounted && !_closed) setState(() => _panelOpen = false);
    }
  }

  Future<void> _openFailureOfficialLink() async {
    final uri = hongguoOfficialDetailUri(widget.detail.drama);
    if (uri == null) return;
    try {
      await AppDevice.openExternalUrl(uri.toString());
    } catch (_) {
      if (mounted && !_closed) {
        _notice('無法開啟紅果官網，請確認裝置已安裝瀏覽器');
      }
    }
  }

  Future<void> _runFailureAction(Future<void> Function() action) async {
    if (_failureActionBusy || _closed || _panelOpen ||
        _error == null || !(ModalRoute.of(context)?.isCurrent ?? true)) {
      return;
    }
    _failureActionBusy = true;
    try {
      await action();
    } catch (error) {
      DiaryService.add('[Recovery] failure_menu_action_failed error=${playbackDiagnosticError(error)}');
      if (mounted && !_closed) _notice('操作未能完成，請重試');
    } finally {
      _failureActionBusy = false;
    }
  }

  Widget _playbackFailurePanel() => PlaybackFailurePanel(
    key: const ValueKey('playback-failure-panel'),
    television: _television,
    title: _verificationPending
        ? '需要瀏覽器驗證'
        : switch (_hongguoAuthorizationCode) {
            'hongguo_protected_media' => '需要平台授權播放',
            'hongguo_signature_rejected' => '紅果 API 驗證未通過',
            'hongguo_full_episode_unverified' ||
            'hongguo_full_episode_unavailable' => '目前沒有完整正片來源',
            _ => '暫時無法播放',
          },
    message: uiTraditional(_error!),
    actions: [
      if (_failureCanRetry)
        PlaybackFailureAction(
          id: 'retry',
          label: _localFailure ? '重試本機播放' : '重試播放',
          icon: Icons.refresh_rounded,
          onPressed: () => _runFailureAction(() => _retry()),
        ),
      if (_failureCanRetry && !_verificationPending &&
          _televisionDecoderApplies &&
          (!_mpvEmbedBackend || _canRecreateAndroidTvVideo))
        PlaybackFailureAction(
          id: 'decoder',
          label: '切換解碼方式',
          icon: Icons.memory_rounded,
          onPressed: () => _runFailureAction(_selectFailureDecoder),
        ),
      if (_failureCanRetry && !_verificationPending && !widget.localOnly &&
          !_localFailure && _plan?.local != true)
        PlaybackFailureAction(
          id: 'quality',
          label: '切換畫質',
          icon: Icons.high_quality_rounded,
          onPressed: () => _runFailureAction(_selectFailureQuality),
        ),
      if (_currentPosition > 0 && _hongguoAuthorizationCode.isEmpty)
        PlaybackFailureAction(
          id: 'restart',
          label: '從頭播放',
          icon: Icons.restart_alt_rounded,
          onPressed: () => _runFailureAction(() => _retry(fromBeginning: true)),
        ),
      if (Platform.isWindows &&
          (_windowsEglFailure || _windowsSoftwareRendering))
        PlaybackFailureAction(
          id: 'windows-render',
          label: _windowsSoftwareRendering ? '恢復硬體渲染' : '改用軟體渲染',
          icon: Icons.display_settings,
          onPressed: () => _runFailureAction(_switchWindowsVideoRendering),
        ),
      if (_televisionRenderingApplies)
        PlaybackFailureAction(
          id: 'compatible-render',
          label: '切換相容渲染',
          icon: Icons.display_settings,
          onPressed: () => _runFailureAction(_openCompatibleRenderingRecovery),
        ),
      if (_localFailure && widget.allowOnlineFallback)
        PlaybackFailureAction(
          id: 'online',
          label: '改為線上播放',
          icon: Icons.cloud_outlined,
          onPressed: () => _runFailureAction(_switchOnline),
        ),
      PlaybackFailureAction(
        id: 'diary',
        label: '檢視播放紀錄',
        icon: Icons.receipt_long_rounded,
        onPressed: () => _runFailureAction(_openFailureDiary),
      ),
      if (!widget.localOnly && _hongguoAuthorizationCode.isNotEmpty &&
          hongguoOfficialDetailUri(widget.detail.drama) != null)
        PlaybackFailureAction(
          id: 'official',
          label: '前往紅果官網',
          icon: Icons.open_in_new,
          onPressed: () => _runFailureAction(_openFailureOfficialLink),
        ),
      PlaybackFailureAction(
        id: 'back',
        label: '返回上一頁',
        icon: Icons.arrow_back_rounded,
        onPressed: () => _exitPlayback(force: true),
      ),
    ],
  );

  void _exitPlayback({bool force = false}) {
    if (Platform.isIOS &&
        _pictureInPictureRequested &&
        !_pictureInPictureActive) {
      unawaited(_cancelPendingIosPictureInPicture());
    }
    if (_desktopMiniActive) {
      unawaited(_closeDesktopMiniPlayer());
      return;
    }
    final override = widget.onBackOverride;
    if (override != null) {
      override();
      return;
    }
    if (_panelOpen && force) {
      final navigator = Navigator.of(context);
      // Dismiss an active episode/settings dialog first, then pop the player
      // route on the next frame. If no dialog is present the first pop exits
      // this screen, and the mounted guard prevents a second pop.
      if (navigator.canPop()) navigator.pop();
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted || _closed || !navigator.mounted) return;
        if (_panelOpen) setState(() => _panelOpen = false);
        if (navigator.canPop()) navigator.pop();
      });
      return;
    }
    if (_panelOpen) return;
    Navigator.of(context).pop();
  }

  void _handlePlaybackBack() {
    final lastNestedPop = _lastNestedRoutePopAt;
    if (lastNestedPop != null &&
        DateTime.now().difference(lastNestedPop) < const Duration(milliseconds: 350)) {
      return;
    }
    if (_desktopMiniActive) {
      unawaited(_exitDesktopMiniPlayer());
      return;
    }
    // Loading/recovery disables the playback control row. Back must remain
    // available in this state, otherwise ExoPlayer route retries can trap the
    // viewer on Android TV. Exit the playback route directly.
    if (playbackBackShouldExitImmediately(
      loading: _loading,
      hasError: _error != null,
    )) {
      _exitPlayback(force: _error != null || _loading);
      return;
    }
    if (_television) {
      _televisionControlsKey.currentState?.handleBack();
    } else {
      _back();
    }
  }

  void _back() {
    if (Platform.isIOS &&
        _pictureInPictureRequested &&
        !_pictureInPictureActive) {
      unawaited(_cancelPendingIosPictureInPicture());
      Navigator.of(context).maybePop();
      return;
    }
    if (_desktopMiniActive) {
      unawaited(_exitDesktopMiniPlayer());
      return;
    }
    final override = widget.onBackOverride;
    if (override != null) {
      override();
      return;
    }
    final now = DateTime.now();
    final lastNestedPop = _lastNestedRoutePopAt;
    if (lastNestedPop != null &&
        now.difference(lastNestedPop) < const Duration(milliseconds: 350)) {
      return;
    }

    final routeIsCurrent = ModalRoute.of(context)?.isCurrent ?? true;
    if (!routeIsCurrent) {
      _recordNestedRoutePop();
      Navigator.of(context).maybePop();
      return;
    }
    // A single Back action must remain available while resolving a stream
    // or showing an error; do not turn it into a fullscreen/orientation toggle.
    if (playbackBackShouldExitImmediately(
      loading: _loading,
      hasError: _error != null,
    )) {
      Navigator.of(context).maybePop();
      return;
    }

    // While an asynchronous dialog is opening, don't pop the video route.
    if (_panelOpen) return;

    if (_television) {
      // The visible control-row action is an explicit exit; physical remote
      // Back is handled separately by _handlePlaybackBack().
      Navigator.of(context).pop();
    } else if (_showFullscreen) {
      _rotate();
    } else {
      Navigator.of(context).maybePop();
    }
  }

  void _rememberVolume(double value) {
    if (_television || _closed || _suppressVolumePersistence) return;
    _volumeMemory.remember(value);
  }

  @override
  void dispose() {
    if (_plan?.fullEpisodeUnverified != true) {
      widget.onProgress?.call(_index, _currentPosition);
    }
    _closed = true;
    _nativeTvSurface?.beginClose();
    _volumeMemory.dispose();
    final enhancementClosed = _enhancement.close();
    final outputSizeClosed = _videoOutputSize?.close() ?? Future<void>.value();
    LanController.current?.detachPlayback(_lanIdentity);
    widget.handoff?.fail('接收端已退出播放');
    widget.store.removeListener(_accessChanged);
    _preloader.dispose();
    _generation++;
    WidgetsBinding.instance.removeObserver(this);
    _saveTimer?.cancel();
    _sleepTimer?.cancel();
    _sleepTimer = null;
    _healthTimer?.cancel();
    _loadingOverlayTimer?.cancel();
    _syncDiagnosticTimer?.cancel();
    _framePacingDiagnosticTimer?.cancel();
    _errorTimer?.cancel();
    _pictureInPictureExitTimer?.cancel();
    _androidPipSurfaceRefreshTimer?.cancel();
    if (_pictureInPictureHandlerInstalled) {
      unawaited(
        AppDevice.channel
            .invokeMethod<void>('updatePictureInPicture', null)
            .catchError((Object _) {}),
      );
      AppDevice.channel.setMethodCallHandler(null);
    }
    HardwareKeyboard.instance.removeHandler(_playerHardwareKey);
    _interactions.dispose();
    _playerFocus.dispose();
    _menuRevision.dispose();
    final progressSaved = _saveProgress(flush: true).catchError((Object _) {});
    final subscriptionsClosed = Future.wait<void>(
      _subscriptions.map((subscription) async {
        try {
          await subscription.cancel();
        } catch (_) {}
      }),
    );
    final loaderClosed = _loader.close().catchError((Object _) {});
    unawaited(() async {
      try {
        // Stop pending episode transitions before disposing native MPV.
        await _operations.catchError((Object _) {});
        await _interactions.pendingRates.catchError((Object _) {});
        await _interactions.pendingSeeks.catchError((Object _) {});
        await progressSaved;
        await subscriptionsClosed;
        await enhancementClosed.catchError((Object _) {});
        await outputSizeClosed.catchError((Object _) {});
        await loaderClosed;
        final nativeSurface = _nativeTvSurface;
        var surfaceDetached = false;
        if (nativeSurface != null && _player.platform is NativePlayer) {
          try {
            await _player.stop().timeout(const Duration(seconds: 3));
            surfaceDetached = await nativeSurface.detach(_player.platform as NativePlayer)
                .timeout(const Duration(seconds: 3));
          } catch (_) {}
        }
        await _player.dispose();
        if (nativeSurface != null) {
          // A failed detach intentionally retains the JNI reference rather
          // than risking a dangling pointer in a still-running native thread.
          try {
            await nativeSurface.release(detached: surfaceDetached);
          } catch (_) {}
          DiaryService.add('[VideoOutput] native_surface_test_detached=$surfaceDetached');
        }
        await _releasePlayback(_session, 'screen_dispose');
        _androidPlayerDisposal?.complete(true);
        // The PiP host waits for this signal before telling the main engine
        // to resume playback. It is deliberately after native dispose.
        widget.onPlaybackDisposed?.call();
      } catch (error) {
        DiaryService.add(
          '[Player] dispose_failure error=${playbackDiagnosticError(error)}',
        );
        if (_androidPlayerDisposal?.isCompleted == false) {
          _androidPlayerDisposal!.complete(false);
        }
        // Do not signal a successful handoff when native dispose failed.
        // The PiP host will time out and keep the main player paused.
      }
    }());
    if (Platform.isWindows || Platform.isMacOS) {
      if (!widget.desktopMiniPlayer) {
        unawaited(
          windowManager.setAlwaysOnTop(false).catchError((Object _) {}),
        );
        unawaited(windowManager.setFullScreen(false));
      }
    } else if (_mobile ||
        _formFactor == FormFactor.pad ||
        _television && Platform.isAndroid) {
      unawaited(
        (_orientationController?.releasePlayback(this) ??
                SystemChrome.setPreferredOrientations(
                  AppOrientationController.orientations(
                    television: _television,
                    phone: _mobile,
                  ),
                ))
            .catchError((Object _) {}),
      );
      unawaited(SystemChrome.setEnabledSystemUIMode(SystemUiMode.edgeToEdge));
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final inherited = Theme.of(context);
    final theme = _television ? televisionTheme(inherited) : inherited;
    return Theme(
      data: theme,
      child: Builder(
        builder: (context) {
          final fullscreen = _showFullscreen;
          final overlayBrightness = fullscreen
              ? Brightness.dark
              : Theme.of(context).brightness;
          return AnnotatedRegion<SystemUiOverlayStyle>(
            value: AppTheme.systemBars(overlayBrightness),
            child: _buildPlayer(context),
          );
        },
      ),
    );
  }

  Widget _buildPlayer(BuildContext context) {
    final theme = Theme.of(context);
    final title = uiTraditional(widget.detail.drama.title);
    final fullscreen = _showFullscreen;
    // Keep the full playback page and controls visible while PiP is only
    // requested. Switch to the compact video-only layout after AVKit confirms
    // pictureInPictureControllerDidStartPictureInPicture.
    final pictureInPicture = _pictureInPictureActive;
    final iosPiPPending =
        Platform.isIOS &&
        _pictureInPictureRequested &&
        !_pictureInPictureActive;
    return PopScope(
      // A failed playback must always allow an explicit return to the detail page.
      // An iOS PiP request that has not actually started must never trap the route.
      // Android TV continues to consume remote Back through its playback controls.
      canPop: _error != null
          ? !_television
          : !_television && (!fullscreen || iosPiPPending),
      onPopInvokedWithResult: (didPop, result) {
        if (didPop) {
          if (iosPiPPending) {
            unawaited(_cancelPendingIosPictureInPicture());
          }
          return;
        }
        if (iosPiPPending) {
          unawaited(_cancelPendingIosPictureInPicture());
          return;
        }
        if (_television) {
          _handlePlaybackBack();
        } else if (fullscreen) {
          _rotate();
        }
      },
      child: CallbackShortcuts(
        bindings: {
          const SingleActivator(LogicalKeyboardKey.escape): _handlePlaybackBack,
          const SingleActivator(LogicalKeyboardKey.goBack): _handlePlaybackBack,
        },
        child: Focus(
          focusNode: _playerFocus,
          autofocus: !_television,
          canRequestFocus: !_television,
          skipTraversal: _television,
          child: Scaffold(
            backgroundColor:
                fullscreen ||
                    pictureInPicture ||
                    _desktopMiniActive ||
                    _cinemaMode
                ? Colors.black
                : theme.scaffoldBackgroundColor,
            appBar:
                widget.desktopMiniPlayer ||
                    pictureInPicture ||
                    _desktopMiniActive ||
                    fullscreen ||
                    _mobile ||
                    _cinemaMode
                ? null
                : AppBar(
                    title: Text(
                      title,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                    actions: [
                      IconButton(
                        tooltip: '全螢幕',
                        onPressed: _rotate,
                        icon: const Icon(Icons.screen_rotation_alt_rounded),
                      ),
                    ],
                  ),
            body: pictureInPicture || _desktopMiniActive
                ? _videoPane(context)
                : SafeArea(
                    top: playerTopSafeAreaEnabled(
                      ios: Platform.isIOS,
                      television: _television,
                      fullscreen: fullscreen,
                      mobile: _mobile,
                    ),
                    bottom: !fullscreen,
                    child: LayoutBuilder(
                      builder: (context, constraints) {
                        final desktop =
                            (_formFactor == FormFactor.pad ||
                                _formFactor == FormFactor.window) &&
                            constraints.maxWidth >= 840;
                        if (widget.desktopMiniPlayer ||
                            fullscreen ||
                            _desktopMiniActive ||
                            (_cinemaMode &&
                                (Platform.isWindows || Platform.isMacOS))) {
                          // PiP is a dedicated video surface, not a miniature
                          // copy of the full desktop player with its side panel.
                          return _videoPane(context);
                        }
                        if (desktop ||
                            constraints.maxWidth >
                                constraints.maxHeight * 1.3) {
                          return Row(
                            children: [
                              Expanded(
                                child: Column(
                                  children: [
                                    Expanded(child: _videoPane(context)),
                                  ],
                                ),
                              ),
                              SizedBox(
                                width: desktop ? 312 : 210,
                                child: _episodePanel(),
                              ),
                            ],
                          );
                        }
                        if (_mobile) {
                          final height = (constraints.maxWidth / _aspectRatio)
                              .clamp(0.0, constraints.maxHeight * .56);
                          return Column(
                            children: [
                              SizedBox(
                                height: height,
                                width: double.infinity,
                                child: _videoPane(context),
                              ),
                              Expanded(child: _mobilePlaybackPanel()),
                            ],
                          );
                        }
                        final height = (constraints.maxWidth / _aspectRatio)
                            .clamp(0.0, constraints.maxHeight * .64);
                        return Column(
                          children: [
                            SizedBox(
                              height: height,
                              width: double.infinity,
                              child: _videoPane(context),
                            ),
                            Expanded(child: _episodePanel()),
                          ],
                        );
                      },
                    ),
                  ),
          ),
        ),
      ),
    );
  }

  Widget _zoomVideoSurface(Widget child) => AnimatedBuilder(
    animation: _interactions,
    child: child,
    builder: (context, child) => ClipRect(
      child: Transform.scale(
        scale: _interactions.zoomScale,
        alignment: Alignment.center,
        child: child,
      ),
    ),
  );

  Widget _videoOutput({required BoxFit fit, required Widget controls}) {
    final retainVideoOutputInBackground =
        Platform.isAndroid && _pictureInPictureVisible ||
        Platform.isIOS &&
            (_pictureInPictureVisible || _iosAutoPictureInPicturePrepared);
    if (_player is LunaExoPlayer) {
      return Stack(
        fit: StackFit.expand,
        children: [
          Positioned.fill(
            child: _zoomVideoSurface(
              LunaExoVideoView(
                key: ValueKey(
                  'pip-exo-surface-$_pictureInPictureSurfaceRevision',
                ),
                player: _player as LunaExoPlayer,
                fit: fit,
                controls: (_) => const SizedBox.shrink(),
              ),
            ),
          ),
          Positioned.fill(child: controls),
        ],
      );
    }
    final nativeSurface = _nativeTvSurface;
    if (nativeSurface != null) {
      final portraitBlur = shouldUsePortraitBlurBackground(
        enabled: _portraitBlurBackground && !_androidTvMemory.lowMemory,
        textureRendererAvailable: true,
        loading: _loading,
        hasError: _error != null,
        aspectRatio: _aspectRatio,
      );
      return Stack(
        fit: StackFit.expand,
        children: [
          if (portraitBlur)
            Positioned.fill(
              child: DtvNativeSurfaceBlur(
                surface: nativeSurface,
                onUnavailable: () {
                  if (_foreground && _playIntent && !_player.state.buffering) {
                    _nativeSurfaceFailure('portrait_blur_unavailable');
                  }
                },
              ),
            ),
          if (portraitBlur)
            const Positioned.fill(child: ColoredBox(color: Color(0x3D000000))),
          Center(
            child: AspectRatio(
              aspectRatio: _aspectRatio.isFinite && _aspectRatio > 0
                  ? _aspectRatio
                  : 16 / 9,
              child: DtvNativeSurfaceWidget(
                key: const ValueKey('dtv-native-surface-video'),
                surface: nativeSurface,
              ),
            ),
          ),
          Positioned.fill(child: controls),
        ],
      );
    }
    final textureRendererAvailable =
        (Platform.isWindows ||
            (Platform.isAndroid && _androidPlayerEngine != 'exo')) &&
        _player.platform is NativePlayer;
    final portraitBlurActive = shouldUsePortraitBlurBackground(
      enabled: _portraitBlurBackground &&
          _androidTvBlurMode != AndroidTvBlurMode.disabled,
      textureRendererAvailable: textureRendererAvailable,
      loading: _loading,
      hasError: _error != null,
      aspectRatio: _aspectRatio,
    );
    if (_androidTvVideoPath != null) {
      // Maintain one Video widget across blur, loading and aspect changes.
      // The background samples the same texture without a second Video
      // lifecycle, wake lock, subtitle layer or surface attachment.
      return Stack(
        fit: StackFit.expand,
        children: [
          Positioned.fill(
            child: portraitBlurActive
                ? _androidTvBlurMode == AndroidTvBlurMode.poster
                    ? AndroidTvPosterBlurBackground(
                        key: ValueKey('stable-poster-${widget.detail.drama.stableId}'),
                        cachedPoster: () async {
                          try {
                            final drama = widget.detail.drama;
                            if (!widget.repository.coverCached(drama)) return null;
                            return await widget.repository.cover(drama);
                          } catch (_) {
                            return null;
                          }
                        },
                      )
                    : AndroidTvBlurBackground(
                        textureId: _video!.id,
                        aspectRatio: _aspectRatio,
                        lightweight: _androidTvBlurMode == AndroidTvBlurMode.light,
                      )
                : const SizedBox.shrink(),
          ),
          Positioned.fill(
            child: portraitBlurActive
                ? ColoredBox(color: Colors.black.withValues(alpha: .24))
                : const SizedBox.shrink(),
          ),
          Positioned.fill(
            child: _zoomVideoSurface(
              Video(
                key: ValueKey(
                  'pip-video-surface-$_pictureInPictureSurfaceRevision',
                ),
                controller: _video!,
                fit: fit,
                fill: portraitBlurActive ? Colors.transparent : Colors.black,
                pauseUponEnteringBackgroundMode: !retainVideoOutputInBackground,
                controls: null,
              ),
            ),
          ),
          Positioned.fill(child: controls),
        ],
      );
    }
    if (!portraitBlurActive) {
      // Keep the gesture controls outside the zoom transform. Only the video
      // frame and subtitles scale; the controls stay anchored to the viewport.
      return Stack(
        fit: StackFit.expand,
        children: [
          Positioned.fill(
            child: _zoomVideoSurface(
              Video(
                key: ValueKey(
                  'pip-video-surface-$_pictureInPictureSurfaceRevision',
                ),
                controller: _video!,
                fit: fit,
                fill: Colors.black,
                pauseUponEnteringBackgroundMode: !retainVideoOutputInBackground,
                controls: null,
              ),
            ),
          ),
          Positioned.fill(child: controls),
        ],
      );
    }

    // Both Video widgets subscribe to the same VideoController texture ID.
    // MPV decodes once; Flutter composites that one live texture twice.
    return Stack(
      fit: StackFit.expand,
      children: [
        Positioned.fill(
          child: ClipRect(
            child: ImageFiltered(
              imageFilter: ui.ImageFilter.blur(sigmaX: 26, sigmaY: 26),
              child: Transform.scale(
                scale: 1.08,
                child: Video(
                  key: ValueKey(
                    'pip-video-blur-$_pictureInPictureSurfaceRevision',
                  ),
                  controller: _video!,
                  fit: BoxFit.cover,
                  fill: Colors.black,
                  controls: null,
                  subtitleViewConfiguration: const SubtitleViewConfiguration(
                    visible: false,
                  ),
                  wakelock: false,
                  pauseUponEnteringBackgroundMode: false,
                ),
              ),
            ),
          ),
        ),
        Positioned.fill(
          child: ColoredBox(color: Colors.black.withValues(alpha: .24)),
        ),
        Positioned.fill(
          child: _zoomVideoSurface(
            Video(
              key: ValueKey('pip-video-main-$_pictureInPictureSurfaceRevision'),
              controller: _video!,
              fit: fit,
              fill: Colors.transparent,
              pauseUponEnteringBackgroundMode: !retainVideoOutputInBackground,
              controls: null,
            ),
          ),
        ),
        Positioned.fill(child: controls),
      ],
    );
  }

  Widget _applyAspectRatio(Widget child) {
    final ratio = playbackAspectRatioValue(
      _playbackAspectRatio,
      sourceAspectRatio: _aspectRatio,
    );
    if (ratio == null) return child;
    return Center(
      child: AspectRatio(
        aspectRatio: ratio,
        child: ClipRect(child: child),
      ),
    );
  }

  Widget _videoPane(BuildContext context) {
    final videoTheme = _television
        ? televisionTheme(AppTheme.dark)
        : AppTheme.dark;
    final title = uiTraditional(
      '${uiTraditional(widget.detail.drama.title)} · ${episodeOptionLabel(widget.detail.episodes[_index])}'
      '${_plan?.local == true ? ' · 本機' : ''}'
      '${_castBlocked ? ' · 不可投屏' : ''}'
      '${widget.detail.episodes[_index].vip ? ' · VIP 試看' : ''}',
    );
    final hideOverlayForPictureInPicture =
        _pictureInPictureActive || _desktopMiniActive;
    final Widget controls = hideOverlayForPictureInPicture
        ? const SizedBox.shrink()
        : _television
        ? TelevisionControls(
            key: _televisionControlsKey,
            player: _player,
            interactions: _interactions,
            playbackGeneration: _generation,
            showClock: _showTelevisionClock,
            title: title,
            enabled: !_loading && _error == null,
            // On TV, start with a clean video. The user can reveal controls
            // by pressing OK/Select; loading/playing events must not flash them.
            showOnPlaybackReady: playbackControlsVisibleOnReady(
              television: true,
              requested: _showControlsOnPlaybackReady,
            ),
            enhancement: _enhancementForUi,
            onTogglePlayback: _togglePlayback,
            onSeek: _seekTo,
            onPrevious: _index > 0 ? () => _play(_index - 1) : null,
            onNext: _index + 1 < widget.detail.episodes.length
                ? () => _play(_index + 1)
                : null,
            onEpisodes: () => _televisionEpisodes(context),
            onSettings: () => _televisionSettings(context),
            onBack: _back,
            onPush:
                !Platform.isIOS &&
                    widget.mediaId == null &&
                    !widget.desktopMiniPlayer
                ? _pushToDevice
                : null,
            pushBlocked: _castBlocked,
          )
        : PlayerControls(
            player: _player,
            playbackGeneration: _generation,
            interactions: _interactions,
            enabled: !_loading && _error == null,
            enhancement: _enhancementForUi,
            panelOpen: _panelOpen,
            fullscreen: _showFullscreen,
            showOnPlaybackReady: _showControlsOnPlaybackReady,
            hideOnAutoAdvanceComplete:
                Platform.isWindows &&
                _autoAdvance &&
                _index + 1 < widget.detail.episodes.length,
            title: title,
            onTogglePlayback: _togglePlayback,
            swipeEnabled: supportsPlayerTouchGestures(
              android: Platform.isAndroid,
              ios: Platform.isIOS,
              television: _television,
            ),
            onFullscreen: _rotate,
            onBack: _back,
            onFocusSurface: _playerFocus.requestFocus,
            onSeek: _seekTo,
            onVolumeChanged: Platform.isWindows ? _rememberVolume : null,
            speed: _speed,
            qualityLabel: _qualityLabel,
            onEpisodes: () => _openPanel(PlayerMenuSection.episodes),
            onSpeed: (anchor) =>
                _openPopoverPanel(PlayerMenuSection.speed, anchor),
            onQuality: (anchor) =>
                _openPopoverPanel(PlayerMenuSection.quality, anchor),
            onSettings: () => _openPanel(PlayerMenuSection.settings),
            onAspectRatio: (anchor) =>
                _openPopoverPanel(PlayerMenuSection.aspectRatio, anchor),
            onSleepTimer: (anchor) =>
                _openPopoverPanel(PlayerMenuSection.sleepTimer, anchor),
            onCinemaMode: Platform.isWindows || Platform.isMacOS
                ? _toggleCinemaMode
                : null,
            aspectRatioLabel: playbackAspectRatioLabel(_playbackAspectRatio),
            sleepTimerLabel: _sleepTimerLabel,
            cinemaMode: _cinemaMode,
            onPush:
                !Platform.isIOS &&
                    widget.mediaId == null &&
                    !widget.desktopMiniPlayer
                ? _pushToDevice
                : null,
            pushBlocked: _castBlocked,
            onPictureInPicture: _canUsePictureInPicture
                ? _enterPictureInPicture
                : _desktopMiniPlayerSupported
                ? _openDesktopMiniPlayer
                : null,
            pictureInPictureTooltip: _desktopMiniPlayerSupported ? '小窗' : '畫中畫',
            onPrevious: _index > 0 ? () => _play(_index - 1) : null,
            onNext: _index + 1 < widget.detail.episodes.length
                ? () => _play(_index + 1)
                : null,
          );
    final layeredControls = Stack(
      fit: StackFit.expand,
      children: [if (!hideOverlayForPictureInPicture) controls],
    );
    return Theme(
      data: videoTheme,
      child: LayoutBuilder(
        builder: (context, constraints) {
          final ratio = MediaQuery.devicePixelRatioOf(context);
          final pixels = Size(
            constraints.maxWidth * ratio,
            constraints.maxHeight * ratio,
          );
          WidgetsBinding.instance.addPostFrameCallback((_) {
            if (mounted && !_closed) {
              _enhancement.setViewport(pixels, television: _television);
              if (shouldAdjustWindowsVideoOutput(
                    isWindows: Platform.isWindows,
                    desktopMiniPlayer:
                        widget.desktopMiniPlayer || _desktopMiniActive,
                  ) &&
                  _videoOutputSize != null) {
                final target =
                    pixels.width.isFinite &&
                        pixels.height.isFinite &&
                        pixels.width > 0 &&
                        pixels.height > 0
                    ? pixels
                    : null;
                unawaited(
                  _videoOutputSize!.setTarget(target).catchError((
                    Object error,
                  ) {
                    DiaryService.add(
                      '[MPV] output-size-update=failed error=$error',
                    );
                  }),
                );
              }
            }
          });
          return Stack(
            key: _videoPaneKey,
            fit: StackFit.expand,
            children: [
              if (widget.videoBuilder != null)
                _zoomVideoSurface(widget.videoBuilder!(layeredControls))
              else
                _applyAspectRatio(
                  _videoOutput(
                    fit: _playbackAspectRatio == PlaybackAspectRatio.automatic
                        ? playerVideoFit(
                            ios: Platform.isIOS,
                            fullscreen: _showFullscreen,
                            aspectRatio: _aspectRatio,
                          )
                        : playbackAspectRatioFit(_playbackAspectRatio),
                    controls: layeredControls,
                  ),
                ),
              if (_loading &&
                  _showLoadingOverlay &&
                  !hideOverlayForPictureInPicture)
                ColoredBox(
                  color: Colors.black.withValues(alpha: .78),
                  child: Center(
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        const CircularProgressIndicator(),
                        const SizedBox(height: 16),
                        Text(_loadingMessage),
                      ],
                    ),
                  ),
                ),
              if (_error != null && !hideOverlayForPictureInPicture)
                ColoredBox(
                  color: Colors.black.withValues(alpha: .9),
                  child: _playbackFailurePanel(),
                ),
              if ((_loading || _error != null) &&
                  !hideOverlayForPictureInPicture &&
                  _showFullscreen &&
                  !_television)
                SafeArea(
                  child: Align(
                    alignment: Alignment.topCenter,
                    child: Row(
                      children: [
                        IconButton(
                          tooltip: _error != null ? '返回上一頁' : '退出全螢幕',
                          onPressed: _error != null
                              ? () => _exitPlayback(force: true)
                              : _rotate,
                          style: IconButton.styleFrom(
                            backgroundColor: Colors.white.withValues(
                              alpha: .18,
                            ),
                            foregroundColor: Colors.white,
                            minimumSize: const Size(44, 44),
                          ),
                          icon: const Icon(Icons.arrow_back_rounded),
                        ),
                        const Spacer(),
                        TextButton(
                          onPressed: () =>
                              _openPanel(PlayerMenuSection.episodes),
                          child: const Text('選集'),
                        ),
                      ],
                    ),
                  ),
                ),
              if (_saveWarning != null && !hideOverlayForPictureInPicture)
                Positioned(
                  top: 52,
                  left: 12,
                  right: 12,
                  child: SafeArea(
                    bottom: false,
                    child: Material(
                      color: const Color(0xE6322424),
                      borderRadius: BorderRadius.circular(8),
                      child: Padding(
                        padding: const EdgeInsets.all(8),
                        child: Wrap(
                          crossAxisAlignment: WrapCrossAlignment.center,
                          children: [
                            Text(
                              _saveWarning!,
                              style: const TextStyle(fontSize: 12),
                            ),
                            TextButton(
                              onPressed: _saveProgress,
                              child: const Text('重試儲存'),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                ),
              if (_desktopMiniActive) _desktopMiniOverlay(),
            ],
          );
        },
      ),
    );
  }

  Widget _mobilePlaybackPanel() {
    final colors = Theme.of(context).colorScheme;
    return ColoredBox(
      color: Theme.of(context).scaffoldBackgroundColor,
      child: SafeArea(
        top: false,
        child: Column(
          children: [
            _mobileTabs(colors),
            Expanded(
              child: Padding(
                padding: const EdgeInsets.fromLTRB(8, 6, 8, 8),
                child: ClipRRect(
                  borderRadius: BorderRadius.circular(8),
                  child: _mobileTab == 0
                      ? _episodePanel(compact: true)
                      : _mobileSynopsis(),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _mobileTabs(ColorScheme colors) => Padding(
    padding: const EdgeInsets.fromLTRB(8, 2, 8, 0),
    child: SizedBox(
      height: 42,
      child: Row(
        children: [_mobileTabButton(0, '選集'), _mobileTabButton(1, '簡介')],
      ),
    ),
  );

  Widget _mobileTabButton(int value, String label) {
    final selected = _mobileTab == value;
    final colors = Theme.of(context).colorScheme;
    return Expanded(
      child: InkWell(
        onTap: () => setState(() => _mobileTab = value),
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 120),
          alignment: Alignment.center,
          decoration: BoxDecoration(
            border: Border(
              bottom: BorderSide(
                color: selected ? colors.primary : Colors.transparent,
                width: 2,
              ),
            ),
          ),
          child: Text(
            label,
            style: TextStyle(
              color: selected ? colors.onSurface : colors.onSurfaceVariant,
              fontSize: 13,
              fontWeight: selected ? FontWeight.w700 : FontWeight.w500,
            ),
          ),
        ),
      ),
    );
  }

  Widget _mobileSynopsis() {
    final drama = widget.detail.drama;
    final colors = Theme.of(context).colorScheme;
    final meta = [
      SourceSite.byId(drama.source).name,
      if (drama.episodes > 0) '共 ${drama.episodes} 集',
      if (drama.releaseStatus.isNotEmpty && drama.releaseStatus != 'unknown')
        drama.releaseLabel,
      if (drama.category.isNotEmpty) uiTraditional(drama.category),
    ];
    final body = drama.description.trim().isEmpty
        ? '暫無簡介'
        : uiTraditional(drama.description);
    return ColoredBox(
      color: colors.surface,
      child: ListView(
        padding: const EdgeInsets.all(12),
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              SizedBox(
                width: 82,
                height: 123,
                child: DramaCover(drama: drama, repository: widget.repository),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      uiTraditional(drama.title),
                      style: Theme.of(context).textTheme.titleMedium?.copyWith(
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                    if (meta.isNotEmpty) ...[
                      const SizedBox(height: 6),
                      Text(
                        meta.join(' · '),
                        style: TextStyle(color: colors.onSurfaceVariant),
                      ),
                    ],
                    if (drama.onlineDate.isNotEmpty ||
                        drama.heat.isNotEmpty ||
                        drama.views.isNotEmpty) ...[
                      const SizedBox(height: 8),
                      Text(
                        [
                          if (drama.onlineDate.isNotEmpty)
                            '${drama.onlineDate} 上線',
                          if (drama.heat.isNotEmpty) '熱度 ${drama.heat}',
                          if (drama.views.isNotEmpty) '播放 ${drama.views}',
                        ].join(' · '),
                        style: TextStyle(color: colors.onSurfaceVariant),
                      ),
                    ],
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: 10),
          _mobileFollowControl(drama),
          if (drama.tags.isNotEmpty) ...[
            const SizedBox(height: 10),
            Wrap(
              spacing: 6,
              runSpacing: 6,
              children: [
                for (final tag in drama.tags.take(12))
                  Chip(
                    label: Text(uiTraditional(tag)),
                    visualDensity: VisualDensity.compact,
                  ),
              ],
            ),
          ],
          const SizedBox(height: 12),
          Text(body, style: const TextStyle(height: 1.55)),
          if (widget.detail.warning.isNotEmpty) ...[
            const SizedBox(height: 12),
            Text(
              uiTraditional(widget.detail.warning),
              style: TextStyle(color: colors.error),
            ),
          ],
        ],
      ),
    );
  }

  Widget _mobileFollowControl(Drama drama) {
    final following = widget.store.following(drama.id);
    return FilledButton.tonalIcon(
      key: const ValueKey('player-favorite-toggle'),
      onPressed: () async {
        if (_profileEpoch != widget.store.profileEpoch) return;
        await saveUserChange(context, () => widget.store.toggleFavorite(drama));
        if (mounted && !_closed) setState(() {});
      },
      icon: Icon(
        following == null
            ? Icons.bookmark_add_outlined
            : Icons.bookmark_remove_outlined,
      ),
      label: Text(following == null ? '加入收藏' : '取消收藏'),
    );
  }

  Widget _episodePanel({bool compact = false}) => ColoredBox(
    color: Theme.of(context).colorScheme.surface,
    child: PlayerEpisodeGrid(
      episodes: widget.detail.episodes,
      currentIndex: _index,
      compact: compact,
      title: compact ? '劇集' : '選集',
      note:
          widget.detail.drama.releaseStatus.isNotEmpty &&
              widget.detail.drama.releaseStatus != 'unknown'
          ? widget.detail.drama.releaseLabel
          : '',
      onSelected: (index) => _play(index),
    ),
  );
}
