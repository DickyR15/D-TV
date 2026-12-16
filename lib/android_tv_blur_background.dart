import 'dart:io';
import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

/// Reuse the native texture without mounting another media_kit Video widget.
/// Light mode uses a narrower logical canvas, a lower blur radius, and cheaper
/// sampling; actual raster resolution is controlled by Flutter's compositor.
class AndroidTvBlurBackground extends StatelessWidget {
  const AndroidTvBlurBackground({
    super.key,
    required this.textureId,
    required this.aspectRatio,
    this.lightweight = false,
  });

  final ValueListenable<int?> textureId;
  final double aspectRatio;
  final bool lightweight;

  @override
  Widget build(BuildContext context) => ValueListenableBuilder<int?>(
    valueListenable: textureId,
    builder: (context, id, _) {
      if (id == null || !aspectRatio.isFinite || aspectRatio <= 0) {
        return const ColoredBox(color: Colors.black);
      }
      return LayoutBuilder(
        builder: (context, constraints) {
          final width = constraints.maxWidth;
          final height = constraints.maxHeight;
          if (!width.isFinite || !height.isFinite || width <= 0 || height <= 0) {
            return const ColoredBox(color: Colors.black);
          }
          final canvasWidth = math.min(lightweight ? 160.0 : 320.0, width);
          final canvasHeight = canvasWidth * height / width;
          return ClipRect(
            child: FittedBox(
              fit: BoxFit.fill,
              child: SizedBox(
                key: const ValueKey('android-tv-blur-canvas'),
                width: canvasWidth,
                height: canvasHeight,
                child: ClipRect(
                  child: ImageFiltered(
                    imageFilter: ui.ImageFilter.blur(
                      sigmaX: lightweight ? 2.5 : 5,
                      sigmaY: lightweight ? 2.5 : 5,
                      tileMode: ui.TileMode.clamp,
                    ),
                    child: Transform.scale(
                      scale: 1.08,
                      child: FittedBox(
                        fit: BoxFit.cover,
                        child: SizedBox(
                          width: 180 * aspectRatio,
                          height: 180,
                          child: Texture(
                            textureId: id,
                            filterQuality: lightweight
                                ? FilterQuality.none
                                : FilterQuality.low,
                          ),
                        ),
                      ),
                    ),
                  ),
                ),
              ),
            ),
          );
        },
      );
    },
  );
}

/// Low-memory fallback: a static cached poster, never a second MPV Texture
/// or a screenshot/readback from the decoder. No network fetch is started
/// by this widget and the main video remains the only live texture.
class AndroidTvPosterBlurBackground extends StatefulWidget {
  const AndroidTvPosterBlurBackground({super.key, required this.cachedPoster});
  final Future<String?> Function() cachedPoster;

  @override
  State<AndroidTvPosterBlurBackground> createState() => _AndroidTvPosterBlurBackgroundState();
}

class _AndroidTvPosterBlurBackgroundState extends State<AndroidTvPosterBlurBackground> {
  late final Future<String?> _path = widget.cachedPoster();

  @override
  Widget build(BuildContext context) {
    const placeholder = DecoratedBox(
      decoration: BoxDecoration(
        gradient: LinearGradient(
          colors: [Color(0xFF24232B), Color(0xFF101017), Color(0xFF25222D)],
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
        ),
      ),
    );
    return RepaintBoundary(
      child: FutureBuilder<String?>(
        future: _path,
        builder: (context, snapshot) {
          final path = snapshot.data;
          if (path == null || path.isEmpty) return placeholder;
          return ClipRect(
            child: ImageFiltered(
              imageFilter: ui.ImageFilter.blur(sigmaX: 24, sigmaY: 24),
              child: Image.file(
                File(path),
                fit: BoxFit.cover,
                cacheWidth: 160,
                gaplessPlayback: true,
                filterQuality: FilterQuality.low,
                errorBuilder: (_, _, _) => placeholder,
              ),
            ),
          );
        },
      ),
    );
  }
}
