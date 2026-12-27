import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';

/// Scroll behavior that also lets a mouse drag-scroll, like the
/// catalog category chips already do. Flutter's default excludes the
/// mouse, which left long horizontal rows (episode segment chips on
/// a series with many episodes) impossible to drag on Windows.
class HorizontalDragScrollBehavior extends MaterialScrollBehavior {
  const HorizontalDragScrollBehavior();

  @override
  Set<PointerDeviceKind> get dragDevices => {
    ...super.dragDevices,
    PointerDeviceKind.mouse,
  };
}

/// Wraps a horizontal scrollable so it can be moved three ways
/// (Chen 2026-12-26, 1.0.14): touch swipe (already worked), mouse
/// drag, and the mouse wheel while hovering the row. The wheel is
/// claimed through [PointerSignalResolver] only when the row can
/// actually scroll horizontally, so a short row never steals wheel
/// events from the page behind it. Focus traversal is untouched:
/// this only adds pointer scrolling around the existing children.
class HorizontalDragScroll extends StatelessWidget {
  const HorizontalDragScroll({
    super.key,
    required this.controller,
    required this.child,
  });

  final ScrollController controller;
  final Widget child;

  void _handlePointerSignal(PointerSignalEvent event) {
    if (event is! PointerScrollEvent) return;
    if (!controller.hasClients) return;
    final position = controller.position;
    if (position.maxScrollExtent <= 0) return;
    // A vertical wheel over the row scrolls it sideways; a horizontal
    // wheel/trackpad delta is left to the scrollable itself.
    final delta = event.scrollDelta.dy;
    if (delta == 0) return;
    GestureBinding.instance.pointerSignalResolver.register(event, (event) {
      final scroll = event as PointerScrollEvent;
      if (!controller.hasClients) return;
      final target = (controller.offset + scroll.scrollDelta.dy).clamp(
        0.0,
        controller.position.maxScrollExtent,
      );
      controller.jumpTo(target);
    });
  }

  @override
  Widget build(BuildContext context) => Listener(
    onPointerSignal: _handlePointerSignal,
    child: ScrollConfiguration(
      behavior: const HorizontalDragScrollBehavior(),
      child: child,
    ),
  );
}
