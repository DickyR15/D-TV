import 'dart:ui' show ImageFilter;

import 'package:flutter/material.dart';

import 'app_layout.dart';
import 'widgets.dart' show DtvBrandMark;

/// Shared UI polish: frosted-glass surfaces, press/focus scaling and
/// the startup logo animation.
///
/// Performance contract: a real [BackdropFilter] blur is only used on
/// non-television form factors. TV boxes (TCL / GT-King Pro class) get
/// a translucent solid surface instead — no blur pass over the page,
/// and nothing here is ever placed over the playing video.

/// Whether a real backdrop blur is affordable on this form factor.
bool glassBlurEnabled(BuildContext context) =>
    !AppLayout.isTelevision(context) &&
    !MediaQuery.disableAnimationsOf(context);

/// Frosted-glass wrapper for settings dialogs and sheets.
///
/// On phone/pad/window this blurs whatever is behind [child]; on TV it
/// degrades to a translucent solid tint (the dialog/sheet theme colour
/// already carries alpha, so the surface stays see-through without a
/// blur pass). [fillAlpha] adds an extra tint layer — used by the
/// top-anchored source sheet, whose content has no surface of its own.
class GlassSurface extends StatelessWidget {
  const GlassSurface({
    super.key,
    required this.child,
    this.borderRadius = const BorderRadius.all(Radius.circular(24)),
    this.fillAlpha = 0.16,
  });

  final Widget child;
  final BorderRadius borderRadius;

  /// Extra tint opacity painted behind [child] (0 = blur/border only).
  final double fillAlpha;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final blur = glassBlurEnabled(context);
    final tint = colors.surfaceContainerHigh.withValues(
      alpha: blur ? fillAlpha : (fillAlpha + 0.10).clamp(0.0, 1.0),
    );
    final surface = DecoratedBox(
      decoration: BoxDecoration(
        color: tint,
        borderRadius: borderRadius,
        border: Border.all(
          color: colors.outlineVariant.withValues(alpha: 0.55),
        ),
      ),
      child: child,
    );
    if (!blur) {
      return ClipRRect(borderRadius: borderRadius, child: surface);
    }
    return ClipRRect(
      borderRadius: borderRadius,
      child: BackdropFilter(
        filter: ImageFilter.blur(sigmaX: 18, sigmaY: 18),
        child: surface,
      ),
    );
  }
}

/// Press/focus scale feedback for buttons and chips.
///
/// Pointer down shrinks slightly; keyboard/TV focus grows slightly.
/// Implemented with a passive [Listener] plus a non-traversable
/// [Focus] observer, so it never consumes taps, keys or traversal —
/// the wrapped control keeps its exact existing behaviour. Honours
/// the platform "disable animations" setting.
class PressScale extends StatefulWidget {
  const PressScale({
    super.key,
    required this.child,
    this.pressedScale = 0.96,
    this.focusedScale = 1.04,
    this.focused,
  });

  final Widget child;
  final double pressedScale;
  final double focusedScale;

  /// Explicit focus state for controls whose [FocusNode] sits above
  /// this widget (e.g. source-switcher chips). When null, focus is
  /// observed from descendants instead.
  final bool? focused;

  @override
  State<PressScale> createState() => _PressScaleState();
}

class _PressScaleState extends State<PressScale> {
  bool _pressed = false;
  bool _focused = false;

  @override
  Widget build(BuildContext context) {
    final animate = !MediaQuery.disableAnimationsOf(context);
    final scale = !animate
        ? 1.0
        : _pressed
        ? widget.pressedScale
        : (widget.focused ?? _focused)
        ? widget.focusedScale
        : 1.0;
    return Focus(
      canRequestFocus: false,
      skipTraversal: true,
      onFocusChange: (focused) {
        if (mounted && focused != _focused) {
          setState(() => _focused = focused);
        }
      },
      child: Listener(
        behavior: HitTestBehavior.translucent,
        onPointerDown: (_) {
          if (mounted && !_pressed) setState(() => _pressed = true);
        },
        onPointerUp: (_) {
          if (mounted && _pressed) setState(() => _pressed = false);
        },
        onPointerCancel: (_) {
          if (mounted && _pressed) setState(() => _pressed = false);
        },
        child: AnimatedScale(
          scale: scale,
          duration: const Duration(milliseconds: 130),
          curve: Curves.easeOutCubic,
          child: widget.child,
        ),
      ),
    );
  }
}

/// Cold-start logo animation shown while the app bootstraps.
///
/// One short (~850 ms) fade/scale-in of the existing D TV brand mark,
/// then it holds still with a small progress indicator. It never
/// delays startup: the home screen replaces it as soon as bootstrap
/// finishes, whenever that is. Tapping (or any remote key) skips
/// straight to the settled state.
class StartupLogo extends StatefulWidget {
  const StartupLogo({super.key});

  static const duration = Duration(milliseconds: 850);

  @override
  State<StartupLogo> createState() => _StartupLogoState();
}

class _StartupLogoState extends State<StartupLogo>
    with SingleTickerProviderStateMixin {
  late final AnimationController _controller = AnimationController(
    vsync: this,
    duration: StartupLogo.duration,
  );
  bool _started = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_started) return;
    _started = true;
    if (MediaQuery.disableAnimationsOf(context)) {
      _controller.value = 1;
    } else {
      _controller.forward();
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  void _skip() {
    if (_controller.value < 1) _controller.value = 1;
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final curved = CurvedAnimation(
      parent: _controller,
      curve: Curves.easeOutCubic,
    );
    return Semantics(
      label: 'D TV',
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: _skip,
        child: Focus(
          autofocus: true,
          onKeyEvent: (node, event) {
            _skip();
            return KeyEventResult.ignored;
          },
          child: AnimatedBuilder(
            animation: curved,
            builder: (context, _) {
              final t = curved.value;
              return Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Opacity(
                    opacity: t,
                    child: Transform.translate(
                      offset: Offset(0, 14 * (1 - t)),
                      child: Transform.scale(
                        scale: 0.90 + 0.10 * t,
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            const DtvBrandMark(size: 76),
                            const SizedBox(width: 14),
                            Text(
                              'D TV',
                              style: TextStyle(
                                fontSize: 52,
                                fontWeight: FontWeight.w800,
                                letterSpacing: 1.5,
                                // Bootstrap background is always dark.
                                color: Colors.white,
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                  const SizedBox(height: 18),
                  // Accent line sweeps out under the wordmark.
                  Container(
                    width: 168 * t,
                    height: 3,
                    decoration: BoxDecoration(
                      color: colors.primary,
                      borderRadius: BorderRadius.circular(2),
                    ),
                  ),
                  const SizedBox(height: 28),
                  Opacity(
                    opacity: ((t - 0.7) / 0.3).clamp(0.0, 1.0),
                    child: const SizedBox(
                      width: 22,
                      height: 22,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    ),
                  ),
                ],
              );
            },
          ),
        ),
      ),
    );
  }
}
