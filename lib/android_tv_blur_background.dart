import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

/// Copy-mode background: reuse the native texture without mounting another
/// media_kit Video widget. Keep the inexpensive blur in a smaller logical
/// canvas; actual raster resolution is controlled by Flutter's compositor.
class AndroidTvBlurBackground extends StatelessWidget {
  const AndroidTvBlurBackground({
    super.key,
    required this.textureId,
    required this.aspectRatio,
  });

  final ValueListenable<int?> textureId;
  final double aspectRatio;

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
          final canvasWidth = math.min(320.0, width);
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
                      sigmaX: 5,
                      sigmaY: 5,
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
                            filterQuality: FilterQuality.low,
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
