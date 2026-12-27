import 'dart:math' as math;

/// Responsive subtitle placement for the media_kit [Video] surface.
///
/// The package default is a fixed 32px font with 24px bottom padding,
/// which is fine on a large pane but breaks in a small window: at the
/// Windows minimum size (900x560) the non-fullscreen video pane is
/// only ~320px tall, so a 32px subtitle sitting 24px from the bottom
/// lands inside the bottom control bar (tool row + progress row,
/// ~66px) and is covered by it whenever the controls are shown.
///
/// Policy (Chen 2026-12-26, 1.0.14):
/// - Font scales with pane height, capped at the previous 32px so
///   large panes and fullscreen look exactly as before.
/// - On short panes the subtitle lifts above the control bar
///   (80px bottom padding clears the ~66px bar plus a gap), easing
///   back to the previous 24px as the pane grows, so resizing does
///   not make the subtitle jump.
/// - When no control overlay can appear (desktop mini player / PiP),
///   the subtitle stays near the bottom instead of floating up.
class PlayerSubtitleLayout {
  const PlayerSubtitleLayout({
    required this.fontSize,
    required this.bottomPadding,
  });

  final double fontSize;
  final double bottomPadding;
}

/// Bottom chrome height the lifted subtitle must clear: desktop tool
/// row (36) + progress row (30) + breathing room.
const playerSubtitleControlClearance = 80.0;

/// Pane height at or below which the subtitle is fully lifted.
const _fullyLiftedHeight = 420.0;

/// Pane height at or above which the previous placement (24px) is
/// kept unchanged.
const _defaultPlacementHeight = 760.0;

PlayerSubtitleLayout playerSubtitleLayout({
  required double paneHeight,
  required bool controlsMayShow,
}) {
  final height = paneHeight.isFinite && paneHeight > 0 ? paneHeight : 0.0;
  // 6% of pane height: 320px pane -> ~19px, 533px and up -> 32px cap.
  final fontSize = (height * 0.06).clamp(15.0, 32.0);
  if (!controlsMayShow) {
    return PlayerSubtitleLayout(
      fontSize: fontSize,
      bottomPadding: (height * 0.04).clamp(8.0, 24.0),
    );
  }
  final double bottomPadding;
  if (height <= _fullyLiftedHeight) {
    bottomPadding = playerSubtitleControlClearance;
  } else if (height >= _defaultPlacementHeight) {
    bottomPadding = 24.0;
  } else {
    final t =
        (height - _fullyLiftedHeight) /
        (_defaultPlacementHeight - _fullyLiftedHeight);
    // Smoothstep so the lift eases in/out while the window resizes.
    final eased = t * t * (3 - 2 * t);
    bottomPadding =
        playerSubtitleControlClearance +
        (24.0 - playerSubtitleControlClearance) * eased;
  }
  return PlayerSubtitleLayout(
    fontSize: fontSize,
    // Never lift past a sane fraction of a very short pane.
    bottomPadding: math.min(bottomPadding, math.max(24.0, height * 0.35)),
  );
}
