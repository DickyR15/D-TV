import 'dart:async';
import 'dart:io';

import 'package:flutter/material.dart';

import 'app_layout.dart';
import 'local_store.dart';
import 'playback_preferences.dart';
import 'player_interactions.dart';
import 'portrait_blur_policy.dart';
import 'widgets.dart';
import 'ui_effects.dart';

const _androidPlayerEngine = String.fromEnvironment(
  'DTV_ANDROID_PLAYER',
  defaultValue: 'mpv_embed',
);

class PlaybackSettingsScreen extends StatefulWidget {
  const PlaybackSettingsScreen({
    super.key,
    required this.store,
    this.portraitBlurSupported,
    this.pictureInPictureSupported,
  });

  final LocalStore store;
  final bool? portraitBlurSupported;
  final bool? pictureInPictureSupported;

  @override
  State<PlaybackSettingsScreen> createState() => _PlaybackSettingsScreenState();
}

class _PlaybackSettingsScreenState extends State<PlaybackSettingsScreen> {
  late double _speed = widget.store.playbackPreferences.speed;
  late int _quality = widget.store.playbackPreferences.quality;
  late PlaybackAspectRatio _aspectRatio = widget.store.playbackPreferences.aspectRatio;
  late TelevisionDecoder _decoder =
      widget.store.playbackPreferences.televisionDecoder;
  late bool _portraitBlurBackground =
      widget.store.playbackPreferences.portraitBlurBackground;
  bool get _portraitBlurSupported =>
      widget.portraitBlurSupported ??
      supportsPortraitBlurBackground(
        android: Platform.isAndroid,
        windows: Platform.isWindows,
        androidMpvConfigured:
            _androidPlayerEngine != 'exo' || !AppLayout.isTelevisionDevice(context),
      );
  late bool _preloadEnabled;
  late bool _autoAdvance;
  late bool _autoFullscreen = widget.store.playbackPreferences.autoFullscreen;
  late bool _autoPictureInPicture;
  late bool _pictureInPictureEnabled =
      widget.store.playbackPreferences.pictureInPictureEnabled;
  late bool _desktopAlwaysOnTop =
      widget.store.playbackPreferences.desktopAlwaysOnTop;
  late bool _showTelevisionClock =
      widget.store.playbackPreferences.showTelevisionClock;
  late bool _stripAds = widget.store.playbackPreferences.stripAds;
  late bool _keyboardShortcutsEnabled =
      widget.store.playbackPreferences.keyboardShortcutsEnabled;
  bool _pictureInPictureSupported = false;
  bool _playbackValuesInitialized = false;
  bool? _compatibleRendering;
  final FocusNode _speedFocus = FocusNode(debugLabel: 'playback-default-speed');

  @override
  void initState() {
    super.initState();
    _loadCompatibleRendering();
    _loadPictureInPictureSupport();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && AppLayout.isTelevision(context)) {
        _speedFocus.requestFocus();
      }
    });
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final size = MediaQuery.maybeOf(context)?.size ?? Size.zero;
    final landscape = size.width > size.height;
    if (landscape &&
        _portraitBlurSupported &&
        widget.store.needsPortraitBlurLandscapeDefaultMigration) {
      _portraitBlurBackground = true;
      unawaited(widget.store.migratePortraitBlurLandscapeDefault());
    }
    if (_playbackValuesInitialized) return;
    final preferences = widget.store.playbackPreferences;
    _preloadEnabled = preferences.preloads(
      television: AppLayout.isTelevision(context),
    );
    _autoAdvance = preferences.autoAdvance;
    _autoPictureInPicture = preferences.autoPictureInPicture;
    _playbackValuesInitialized = true;
  }

  @override
  void dispose() {
    _speedFocus.dispose();
    super.dispose();
  }

  Future<void> _loadPictureInPictureSupport() async {
    if (widget.pictureInPictureSupported != null) {
      _pictureInPictureSupported = widget.pictureInPictureSupported!;
      return;
    }
    if (!Platform.isAndroid && !Platform.isIOS) return;
    try {
      final status = await AppDevice.channel.invokeMapMethod<String, dynamic>(
        'pictureInPictureStatus',
      );
      if (mounted) {
        setState(() => _pictureInPictureSupported = status?['supported'] == true);
      }
    } catch (_) {
      if (mounted) setState(() => _pictureInPictureSupported = false);
    }
  }

  Future<void> _loadCompatibleRendering() async {
    if (!Platform.isAndroid) {
      if (mounted) setState(() => _compatibleRendering = false);
      return;
    }
    final value = await AppDevice.compatibleRendering();
    if (mounted) setState(() => _compatibleRendering = value);
  }

  Future<void> _persistPreferences({VoidCallback? onSaved}) async {
    try {
      final current = widget.store.playbackPreferences;
      await widget.store.setPlaybackPreferences(
        current.copyWith(
          speed: _speed,
          quality: _quality,
          televisionDecoder: _decoder,
          aspectRatio: _aspectRatio,
          portraitBlurBackground: _portraitBlurBackground,
          preload: _preloadEnabled,
          autoAdvance: _autoAdvance,
          autoPictureInPicture: _autoPictureInPicture,
          pictureInPictureEnabled: _pictureInPictureEnabled,
          desktopAlwaysOnTop: _desktopAlwaysOnTop,
          showTelevisionClock: _showTelevisionClock,
          autoFullscreen: _autoFullscreen,
          stripAds: _stripAds,
          keyboardShortcutsEnabled: _keyboardShortcutsEnabled,
        ),
      );
      if (mounted) onSaved?.call();
    } catch (error) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('設定自動儲存失敗：$error')),
        );
      }
    }
  }

  void _updateAspectRatio(PlaybackAspectRatio value) {
    setState(() => _aspectRatio = value);
    unawaited(_persistPreferences());
  }

  void _updateSpeed(double value) {
    setState(() => _speed = value);
    unawaited(_persistPreferences());
  }

  void _updateQuality(int value) {
    setState(() => _quality = value);
    unawaited(_persistPreferences());
  }

  void _updateDecoder(TelevisionDecoder value) {
    setState(() => _decoder = value);
    unawaited(
      _persistPreferences(
        onSaved: () {
          showDtvToast(
            context,
            '解碼方式已儲存；重新進入播放頁面即可套用，無須重啟 D TV。',
          );
        },
      ),
    );
  }

  void _updatePortraitBlurBackground(bool value) {
    setState(() => _portraitBlurBackground = value);
    unawaited(_persistPreferences());
  }

  void _updatePreload(bool value) {
    setState(() => _preloadEnabled = value);
    unawaited(_persistPreferences());
  }

  void _updateAutoFullscreen(bool value) {
    setState(() => _autoFullscreen = value);
    unawaited(_persistPreferences());
  }

  void _updateAutoAdvance(bool value) {
    setState(() => _autoAdvance = value);
    unawaited(_persistPreferences());
  }

  void _updateAutoPictureInPicture(bool value) {
    setState(() => _autoPictureInPicture = value);
    unawaited(_persistPreferences());
  }

  void _updatePictureInPictureEnabled(bool value) {
    setState(() => _pictureInPictureEnabled = value);
    unawaited(_persistPreferences());
  }

  void _updateDesktopAlwaysOnTop(bool value) {
    setState(() => _desktopAlwaysOnTop = value);
    unawaited(_persistPreferences());
  }

  void _updateStripAds(bool value) {
    setState(() => _stripAds = value);
    unawaited(_persistPreferences());
  }

  void _updateKeyboardShortcutsEnabled(bool value) {
    setState(() => _keyboardShortcutsEnabled = value);
    unawaited(_persistPreferences());
  }

  void _updateTelevisionClock(bool value) {
    setState(() => _showTelevisionClock = value);
    unawaited(_persistPreferences());
  }

  Future<void> _setCompatibleRendering(bool enabled) async {
    final accepted = await showDialog<bool>(
      context: context,
      builder: (_) => CompatibleRenderingRestartDialog(enabled: enabled),
    );
    if (accepted != true || !mounted) return;
    final saved = await AppDevice.setCompatibleRendering(enabled);
    if (!saved && mounted) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('相容渲染設定儲存失敗，請重試')),
      );
    }
  }

  List<int> get _qualityOptions {
    final values = <int>{0, 360, 480, 720, 1080, 1440, 2160, 4320, _quality};
    final sorted = values.toList()..sort();
    return sorted;
  }

  String _qualityLabel(int value) => switch (value) {
    0 => '自動（優先高畫質）',
    _ => '${value}P',
  };

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      title: const Text('播放'),
    ),
    body: Center(
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 760),
        // All fixed settings remain mounted so a TV D-pad can traverse
        // beyond the initial viewport without touch scrolling.
        child: SingleChildScrollView(
          padding: const EdgeInsets.all(20),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
            DropdownButtonFormField<double>(
              key: const ValueKey('playback-default-speed'),
              focusNode: _speedFocus,
              autofocus: AppLayout.isTelevision(context),
              initialValue: _speed,
              decoration: const InputDecoration(
                labelText: '預設倍速',
                helperText: '開啟影片時套用，可在播放中再調整',
              ),
              items: [
                for (final speed in playbackSpeeds)
                  DropdownMenuItem(
                    value: speed,
                    child: Text('${speed.toStringAsFixed(speed == 1 ? 1 : 2)}x'),
                  ),
              ],
              onChanged: (value) {
                if (value != null) _updateSpeed(value);
              },
            ),
            const SizedBox(height: 20),
            DropdownButtonFormField<int>(
              key: const ValueKey('playback-default-quality'),
              initialValue: _quality,
              decoration: const InputDecoration(
                labelText: '預設畫質',
                helperText: '自動模式會依片源可用畫質選擇',
              ),
              items: [
                for (final quality in _qualityOptions)
                  DropdownMenuItem(
                    value: quality,
                    child: Text(_qualityLabel(quality)),
                  ),
              ],
              onChanged: (value) {
                if (value != null) _updateQuality(value);
              },
            ),
            const SizedBox(height: 20),
            DropdownButtonFormField<PlaybackAspectRatio>(
              key: const ValueKey('playback-aspect-ratio'),
              initialValue: _aspectRatio,
              decoration: const InputDecoration(
                labelText: '畫面比例',
                helperText: '決定影片在播放區域的顯示方式，不會改變片源畫質',
              ),
              items: [
                for (final value in PlaybackAspectRatio.values)
                  DropdownMenuItem(
                    value: value,
                    child: Text(playbackAspectRatioLabel(value)),
                  ),
              ],
              onChanged: (value) {
                if (value != null) _updateAspectRatio(value);
              },
            ),
            const SizedBox(height: 12),
            SwitchListTile(
              key: const ValueKey('playback-auto-fullscreen'),
              contentPadding: EdgeInsets.zero,
              title: const Text('播放時自動全螢幕'),
              subtitle: const Text(
                '開啟後進入影片時自動全螢幕；關閉後以一般視窗或目前方向開啟，仍可在播放器手動切換。電視版播放介面維持全螢幕。',
              ),
              value: _autoFullscreen,
              onChanged: _updateAutoFullscreen,
            ),
            const SizedBox(height: 8),
            if (AppLayout.isTelevision(context)) ...[
              SwitchListTile(
                key: const ValueKey('playback-tv-clock'),
                contentPadding: EdgeInsets.zero,
                title: const Text('顯示時間'),
                subtitle: const Text('在播放控制列右上角顯示裝置本機時間。'),
                value: _showTelevisionClock,
                onChanged: _updateTelevisionClock,
              ),
              const SizedBox(height: 8),
            ],
            if (Platform.isWindows || Platform.isMacOS)
              SwitchListTile(
                key: const ValueKey('playback-desktop-always-on-top'),
                contentPadding: EdgeInsets.zero,
                title: const Text('播放視窗置頂'),
                subtitle: const Text('播放期間讓 D TV 視窗保持在其他視窗上方；離開播放時自動還原。'),
                value: _desktopAlwaysOnTop,
                onChanged: _updateDesktopAlwaysOnTop,
              ),
            if (Platform.isWindows || Platform.isMacOS)
              const SizedBox(height: 8),
            DropdownButtonFormField<TelevisionDecoder>(
              key: const ValueKey('playback-decoder'),
              initialValue: _decoder,
              decoration: const InputDecoration(
                labelText: '解碼方式',
                helperText: '自動依裝置選擇解碼方式；也可手動指定硬體解碼或軟體解碼。變更後重新進入播放頁面生效，無須重啟 D TV。',
              ),
              items: const [
                DropdownMenuItem(
                  value: TelevisionDecoder.automatic,
                  child: Text('自動'),
                ),
                DropdownMenuItem(
                  value: TelevisionDecoder.hardware,
                  child: Text('硬體解碼'),
                ),
                DropdownMenuItem(
                  value: TelevisionDecoder.software,
                  child: Text('軟體解碼'),
                ),
              ],
              onChanged: Platform.isAndroid &&
                      AppLayout.isTelevisionDevice(context) &&
                      _androidPlayerEngine == 'exo'
                  ? null
                  : (value) {
                      if (value != null) _updateDecoder(value);
                    },
            ),
            if (Platform.isAndroid &&
                AppLayout.isTelevisionDevice(context) &&
                _androidPlayerEngine == 'exo')
              const Padding(
                padding: EdgeInsets.only(top: 8),
                child: Text('目前使用 ExoPlayer，解碼方式由 Android 管理，無法手動切換。'),
              ),
            const SizedBox(height: 8),
            SwitchListTile(
              key: const ValueKey('playback-portrait-blur-background'),
              contentPadding: EdgeInsets.zero,
              title: const Text('直式影片模糊背景'),
              subtitle: Text(
                _portraitBlurSupported
                    ? '橫式畫面播放直式影片時，以同一個播放器影格合成左右模糊背景與清晰前景，不另開解碼器。'
                    : 'Android 需使用 MPV 播放引擎；目前平台或 ExoPlayer 不支援。',
              ),
              value: _portraitBlurSupported && _portraitBlurBackground,
              onChanged: _portraitBlurSupported
                  ? _updatePortraitBlurBackground
                  : null,
            ),
            SwitchListTile(
              key: const ValueKey('playback-preopen-next-episode'),
              contentPadding: EdgeInsets.zero,
              title: const Text('下一集預載入'),
              subtitle: const Text('提前取得下一集的播放資料與網址，不會下載整集影片'),
              value: _preloadEnabled,
              onChanged: _updatePreload,
            ),
            SwitchListTile(
              key: const ValueKey('playback-strip-ads'),
              contentPadding: EdgeInsets.zero,
              title: const Text('移除插播廣告'),
              subtitle: const Text('自動略過影片中途插播的短廣告；判斷不確定時照常播放，不會影響正片'),
              value: _stripAds,
              onChanged: _updateStripAds,
            ),
            if (AppLayout.isDesktopPlatform &&
                !AppLayout.isTelevision(context)) ...[
              SwitchListTile(
                key: const ValueKey('playback-keyboard-shortcuts-enabled'),
                contentPadding: EdgeInsets.zero,
                title: const Text('鍵盤快捷鍵'),
                subtitle: const Text(
                  '播放中可用鍵盤控制播放；關閉後不響應下列快捷鍵。電視遙控器操作不受影響。',
                ),
                value: _keyboardShortcutsEnabled,
                onChanged: _updateKeyboardShortcutsEnabled,
              ),
              Padding(
                padding: const EdgeInsets.only(left: 4, bottom: 8),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    for (final (shortcut, action)
                        in playerKeyboardShortcuts)
                      Padding(
                        padding: const EdgeInsets.symmetric(vertical: 3),
                        child: Row(
                          children: [
                            SizedBox(
                              width: 170,
                              child: Text(
                                shortcut,
                                style: const TextStyle(
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                            ),
                            Expanded(child: Text(action)),
                          ],
                        ),
                      ),
                  ],
                ),
              ),
            ],
            SwitchListTile(
              key: const ValueKey('playback-auto-advance'),
              contentPadding: EdgeInsets.zero,
              title: const Text('自動連播'),
              subtitle: const Text('播放結束後自動播放下一集'),
              value: _autoAdvance,
              onChanged: _updateAutoAdvance,
            ),
            if (_pictureInPictureSupported &&
                !AppLayout.isTelevisionDevice(context))
              SwitchListTile(
                key: const ValueKey('playback-picture-in-picture-enabled'),
                contentPadding: EdgeInsets.zero,
                title: const Text('啟用子母畫面'),
                subtitle: const Text('允許播放畫面使用系統子母畫面；關閉後隱藏子母畫面入口。'),
                value: _pictureInPictureEnabled,
                onChanged: _updatePictureInPictureEnabled,
              ),
            if (supportsPictureInPicture(
              android: Platform.isAndroid,
              ios: Platform.isIOS,
              systemSupported: _pictureInPictureSupported,
              television: AppLayout.isTelevisionDevice(context),
            ))
              SwitchListTile(
                key: const ValueKey('playback-auto-picture-in-picture'),
                contentPadding: EdgeInsets.zero,
                title: const Text('離開應用程式時自動進入子母畫面'),
                subtitle: const Text('播放中離開應用程式或切換其他應用時進入系統子母畫面；也可在播放控制列手動開啟'),
                value: _autoPictureInPicture,
                onChanged: _updateAutoPictureInPicture,
              ),
            const SizedBox(height: 20),
            if (Platform.isAndroid && AppLayout.isTelevision(context)) ...[
              const SizedBox(height: 20),
              if (_compatibleRendering != null)
                SwitchListTile(
                  key: const ValueKey('playback-compatible-rendering'),
                  contentPadding: EdgeInsets.zero,
                  title: const Text('相容渲染模式'),
                  subtitle: const Text(
                    '使用 Skia 渲染，適合檢查電視盒有聲音但沒有畫面或 GPU 相容性問題',
                  ),
                  value: _compatibleRendering!,
                  onChanged: _setCompatibleRendering,
                )
              else
                const ListTile(
                  title: Text('相容渲染模式'),
                  subtitle: Text('正在讀取裝置渲染設定…'),
                ),
            ],
            const SizedBox(height: 16),
            const Text(
              '自動全螢幕、倍速、畫質、畫面比例、解碼方式、直式影片模糊背景、下一集預載入、自動連播、子母畫面、時鐘顯示，以及電腦播放視窗置頂都會在變更時自動儲存；模糊背景使用同一個即時影格，不會啟動第二個解碼器。',
            ),
            ],
          ),
        ),
      ),
    ),
  );
}


class CompatibleRenderingRestartDialog extends StatefulWidget {
  const CompatibleRenderingRestartDialog({super.key, required this.enabled});

  final bool enabled;

  @override
  State<CompatibleRenderingRestartDialog> createState() =>
      _CompatibleRenderingRestartDialogState();
}

class _CompatibleRenderingRestartDialogState
    extends State<CompatibleRenderingRestartDialog> {
  final FocusNode _cancelFocus =
      FocusNode(debugLabel: 'compatible-rendering-cancel');
  final FocusNode _restartFocus =
      FocusNode(debugLabel: 'compatible-rendering-restart');
  bool _initialFocusRequested = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_initialFocusRequested) return;
    _initialFocusRequested = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _cancelFocus.requestFocus();
    });
  }

  @override
  void dispose() {
    _cancelFocus.dispose();
    _restartFocus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => FocusTraversalGroup(
        policy: OrderedTraversalPolicy(),
        child: GlassSurface(child: AlertDialog(
          title: Text(
            widget.enabled ? '開啟相容渲染模式？' : '關閉相容渲染模式？',
          ),
          content: const Text(
            '需要重新啟動 App 才會生效，播放會中斷。Android TV 預設使用 Skia 相容渲染以避免部分電視盒黑畫面；手機預設使用 Impeller。你也可以手動切換後重啟測試。',
          ),
          actions: [
            FocusTraversalOrder(
              order: const NumericFocusOrder(1),
              child: TextButton(
                key: const ValueKey('compatible-rendering-cancel'),
                focusNode: _cancelFocus,
                autofocus: true,
                onPressed: () => Navigator.of(context).pop(false),
                child: const Text('取消'),
              ),
            ),
            FocusTraversalOrder(
              order: const NumericFocusOrder(2),
              child: FilledButton(
                key: const ValueKey('compatible-rendering-restart'),
                focusNode: _restartFocus,
                onPressed: () => Navigator.of(context).pop(true),
                child: const Text('立即重啟'),
              ),
            ),
          ],
        )),
      );
}
