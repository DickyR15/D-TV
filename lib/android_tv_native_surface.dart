import 'dart:async';
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show PlatformViewHitTestBehavior;
import 'package:flutter/services.dart';
import 'package:media_kit/media_kit.dart';

const bool androidTvNativeSurfaceTestBuild =
    bool.fromEnvironment('DTV_NATIVE_SURFACE_TEST', defaultValue: false);

class DtvNativeSurfaceException implements Exception {
  const DtvNativeSurfaceException(this.stage);
  final String stage;
  @override
  String toString() => 'Native SurfaceView: $stage';
}

/// A session-local MPV SurfaceView. It never constructs a media_kit
/// VideoController, so the stock Texture cannot overwrite the native wid.
class DtvNativeSurface {
  DtvNativeSurface({required this.onLost, this.onCheckpoint});
  final VoidCallback onLost;
  final void Function(String stage)? onCheckpoint;
  final _created = Completer<MethodChannel>();
  MethodChannel? _channel;
  bool _attached = false;
  bool _closing = false;
  bool _lost = false;
  bool _acquired = false;

  void created(int id) {
    if (_closing || _created.isCompleted) return;
    final channel = MethodChannel('duanju/mpv-surface/$id');
    _channel = channel;
    channel.setMethodCallHandler((call) async {
      if (call.method == 'surfaceLost') {
        _lost = true;
        if (!_closing && _attached) onLost();
      }
    });
    _created.complete(channel);
  }

  Future<void> attach(NativePlayer player) async {
    if (_closing || _lost) throw const DtvNativeSurfaceException('surface_lost');
    try {
      onCheckpoint?.call('wait_surface');
      final channel = await _created.future.timeout(const Duration(seconds: 6));
      Map<Object?, Object?>? surface;
      final deadline = Stopwatch()..start();
      while (deadline.elapsed < const Duration(seconds: 6) &&
          !_closing && !_lost) {
        surface = await channel.invokeMapMethod<Object?, Object?>('acquire')
            .timeout(const Duration(seconds: 1));
        if (surface != null) break;
        await Future<void>.delayed(const Duration(milliseconds: 100));
      }
      final wid = surface?['wid'];
      final width = surface?['width'];
      final height = surface?['height'];
      if (wid is! int || wid == 0 || width is! int || height is! int) {
        throw const DtvNativeSurfaceException('surface_not_ready');
      }
      _acquired = true;
      onCheckpoint?.call('surface_reference_acquired');
      if (_closing || _lost) throw const DtvNativeSurfaceException('surface_lost');
      // Set wid only while vo is null, before opening the video. Never pass an
      // ANativeWindow pointer: mpv requires a JNI global android.view.Surface.
      await player.setProperty('vo', 'null');
      await player.setProperty('android-surface-size', '${width}x$height');
      onCheckpoint?.call('set_wid');
      await player.setProperty('wid', '$wid');
      onCheckpoint?.call('set_hwdec');
      await player.setProperty('hwdec', 'mediacodec');
      await player.setProperty('force-window', 'yes');
      onCheckpoint?.call('set_vo');
      await player.setProperty('vo', 'mediacodec_embed');
      onCheckpoint?.call('enable_video');
      await player.setProperty('vid', 'auto');
      final actualWid = await player.getProperty('wid');
      final actualVo = await player.getProperty('vo');
      if (actualWid != '$wid' || actualVo != 'mediacodec_embed' ||
          _closing || _lost) {
        throw const DtvNativeSurfaceException('surface_binding_failed');
      }
      _attached = true;
    } on DtvNativeSurfaceException {
      rethrow;
    } catch (_) {
      throw const DtvNativeSurfaceException('surface_binding_failed');
    }
  }

  Future<Uint8List?> snapshot() async {
    if (!_attached || _closing || _lost) return null;
    try {
      return await _channel?.invokeMethod<Uint8List>('snapshot')
          .timeout(const Duration(seconds: 2));
    } catch (_) {
      return null;
    }
  }

  void beginClose() {
    _closing = true;
  }

  /// Called while mpv is still alive, after its pending operations stopped.
  /// Do not delete the JNI reference unless mpv confirmed it no longer owns it.
  Future<bool> detach(NativePlayer player) async {
    beginClose();
    if (!_acquired) return true;
    try {
      await player.setProperty('vid', 'no');
      await player.setProperty('vo', 'null');
      await player.setProperty('wid', '0');
      return await player.getProperty('wid') == '0' &&
          await player.getProperty('vo') == 'null';
    } catch (_) {
      return false;
    }
  }

  Future<void> release({required bool detached}) async {
    _channel?.setMethodCallHandler(null);
    if (detached && _channel != null) {
      try {
        await _channel!.invokeMethod<void>('release')
            .timeout(const Duration(seconds: 2));
      } on MissingPluginException {
        // A view that never acquired a reference may already be disposed.
        if (_acquired) rethrow;
      }
    }
  }
}

class DtvNativeSurfaceWidget extends StatelessWidget {
  const DtvNativeSurfaceWidget({super.key, required this.surface});
  final DtvNativeSurface surface;

  @override
  Widget build(BuildContext context) => PlatformViewLink(
    viewType: 'duanju/mpv-surface',
    surfaceFactory: (context, controller) => AndroidViewSurface(
      controller: controller as AndroidViewController,
      gestureRecognizers: const {},
      hitTestBehavior: PlatformViewHitTestBehavior.transparent,
    ),
    onCreatePlatformView: (params) {
      // Explicit hybrid composition: do not route the SurfaceView through
      // SurfaceTexture, ImageReader, or a virtual display.
      final controller = PlatformViewsService.initExpensiveAndroidView(
        id: params.id,
        viewType: 'duanju/mpv-surface',
        layoutDirection: TextDirection.ltr,
        onFocus: () => params.onFocusChanged(true),
      );
      controller.addOnPlatformViewCreatedListener(params.onPlatformViewCreated);
      controller.addOnPlatformViewCreatedListener(surface.created);
      unawaited(controller.create());
      return controller;
    },
  );
}

/// Native SurfaceView cannot be sampled as a Flutter Texture. Use a tiny
/// snapshot once per second and never attach a second video decoder.
class DtvNativeSurfaceBlur extends StatefulWidget {
  const DtvNativeSurfaceBlur({
    super.key, required this.surface, required this.onUnavailable,
  });
  final DtvNativeSurface surface;
  final VoidCallback onUnavailable;

  @override
  State<DtvNativeSurfaceBlur> createState() => _DtvNativeSurfaceBlurState();
}

class _DtvNativeSurfaceBlurState extends State<DtvNativeSurfaceBlur> {
  Timer? _timer;
  ui.Image? _image;
  bool _busy = false;
  int _failures = 0;

  @override
  void initState() {
    super.initState();
    _timer = Timer.periodic(const Duration(seconds: 1), (_) => unawaited(_sample()));
    unawaited(_sample());
  }

  Future<void> _sample() async {
    if (_busy || !mounted) return;
    _busy = true;
    try {
      final bytes = await widget.surface.snapshot();
      if (!mounted) return;
      if (bytes == null) {
        if (++_failures >= 6) widget.onUnavailable();
        return;
      }
      final codec = await ui.instantiateImageCodec(bytes);
      ui.Image? frame;
      try {
        frame = (await codec.getNextFrame()).image;
      } finally {
        codec.dispose();
      }
      if (!mounted) {
        frame?.dispose();
        return;
      }
      final previous = _image;
      setState(() => _image = frame);
      _failures = 0;
      if (previous != null) {
        WidgetsBinding.instance.addPostFrameCallback((_) => previous.dispose());
      }
    } catch (_) {
      if (mounted && ++_failures >= 6) widget.onUnavailable();
    } finally {
      _busy = false;
    }
  }

  @override
  void dispose() {
    _timer?.cancel();
    _image?.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final image = _image;
    if (image == null) return const ColoredBox(color: Colors.black);
    return ClipRect(
      child: ImageFiltered(
        imageFilter: ui.ImageFilter.blur(sigmaX: 8, sigmaY: 8),
        child: RawImage(
          image: image, fit: BoxFit.cover, filterQuality: FilterQuality.low,
        ),
      ),
    );
  }
}
