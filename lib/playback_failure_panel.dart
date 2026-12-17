import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'remote_widgets.dart';

class PlaybackFailureAction {
  const PlaybackFailureAction({
    required this.id,
    required this.label,
    required this.icon,
    required this.onPressed,
    this.selected = false,
  });

  final String id;
  final String label;
  final IconData icon;
  final VoidCallback onPressed;
  final bool selected;
}

/// Stable, explicitly navigable actions for both the error overlay and its
/// choice dialogs. Unlike a Wrap of ordinary buttons, every enabled item has
/// its own focus, including when Retry is absent.
class PlaybackFailurePanel extends StatefulWidget {
  const PlaybackFailurePanel({
    super.key,
    required this.television,
    required this.title,
    required this.actions,
    this.message = '',
    this.icon = Icons.play_disabled_rounded,
    this.initialActionId,
    this.actionKeyPrefix = 'failure-action-',
  });

  final bool television;
  final String title;
  final String message;
  final IconData icon;
  final List<PlaybackFailureAction> actions;
  final String? initialActionId;
  final String actionKeyPrefix;

  @override
  State<PlaybackFailurePanel> createState() => _PlaybackFailurePanelState();
}

class _PlaybackFailurePanelState extends State<PlaybackFailurePanel> {
  final _nodes = <String, FocusNode>{};
  LogicalKeyboardKey? _activationKey;
  String? _activationId;

  FocusNode _node(String id) => _nodes.putIfAbsent(
    id,
    () => FocusNode(debugLabel: 'playback-failure-$id'),
  );

  @override
  void initState() {
    super.initState();
    _scheduleFocus();
  }

  @override
  void didUpdateWidget(covariant PlaybackFailurePanel oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.television &&
        !widget.actions.any((action) => _node(action.id).hasFocus)) {
      _scheduleFocus();
    }
  }

  void _scheduleFocus() {
    if (!widget.television) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || widget.actions.isEmpty ||
          !(ModalRoute.of(context)?.isCurrent ?? true)) return;
      if (widget.actions.any((action) => _node(action.id).hasFocus)) return;
      final selected = widget.actions.where((action) => action.selected);
      final initial = widget.initialActionId;
      _node(initial != null && widget.actions.any((a) => a.id == initial)
              ? initial
              : selected.isEmpty ? widget.actions.first.id : selected.first.id)
          .requestFocus();
    });
  }

  KeyEventResult _handleKey(FocusNode node, KeyEvent event, int columns) {
    final actions = widget.actions;
    if (actions.isEmpty) return KeyEventResult.ignored;
    final index = actions.indexWhere((action) => _node(action.id).hasFocus);
    final key = event.logicalKey;
    if (key == LogicalKeyboardKey.enter ||
        key == LogicalKeyboardKey.numpadEnter ||
        key == LogicalKeyboardKey.select ||
        key == LogicalKeyboardKey.space ||
        key == LogicalKeyboardKey.gameButtonA) {
      // Activate once on release. A held OK cannot select an option in the
      // child dialog that it just opened.
      if (event is KeyDownEvent && _activationKey == null && index >= 0) {
        _activationKey = key;
        _activationId = actions[index].id;
      } else if (event is KeyUpEvent && _activationKey == key) {
        final target = _activationId;
        _activationKey = null;
        _activationId = null;
        if (index >= 0 && actions[index].id == target) {
          actions[index].onPressed();
        }
      }
      return KeyEventResult.handled;
    }
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    final delta = switch (key) {
      LogicalKeyboardKey.arrowUp => -columns,
      LogicalKeyboardKey.arrowDown => columns,
      LogicalKeyboardKey.arrowLeft => -1,
      LogicalKeyboardKey.arrowRight => 1,
      _ => 0,
    };
    if (delta == 0) return KeyEventResult.ignored;
    _activationKey = null;
    _activationId = null;
    final next = index < 0 ? 0 : (index + delta).clamp(0, actions.length - 1).toInt();
    _node(actions[next].id).requestFocus();
    return KeyEventResult.handled;
  }

  @override
  void dispose() {
    for (final node in _nodes.values) {
      node.dispose();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Center(
    child: SingleChildScrollView(
      padding: EdgeInsets.all(widget.television ? 20 : 16),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 680),
        child: LayoutBuilder(
          builder: (context, constraints) {
            final columns = widget.television && constraints.maxWidth >= 520 ? 2 : 1;
            final width = (constraints.maxWidth - 10 * (columns - 1)) / columns;
            return Focus(
              canRequestFocus: false,
              skipTraversal: true,
              onKeyEvent: widget.television
                  ? (node, event) => _handleKey(node, event, columns)
                  : null,
              child: FocusTraversalGroup(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Icon(widget.icon, size: widget.television ? 44 : 38,
                        color: Theme.of(context).colorScheme.primary),
                    const SizedBox(height: 8),
                    Text(widget.title, textAlign: TextAlign.center,
                        style: Theme.of(context).textTheme.titleLarge),
                    if (widget.message.isNotEmpty) ...[
                      const SizedBox(height: 8),
                      Text(widget.message, textAlign: TextAlign.center,
                          style: Theme.of(context).textTheme.bodyMedium),
                    ],
                    const SizedBox(height: 16),
                    Wrap(
                      spacing: 10,
                      runSpacing: 8,
                      children: [
                        for (final action in widget.actions)
                          SizedBox(
                            width: width,
                            child: widget.television
                                ? RemoteTarget(
                                    key: ValueKey('${widget.actionKeyPrefix}${action.id}'),
                                    focusNode: _node(action.id),
                                    selected: action.selected,
                                    outlined: true,
                                    label: action.label,
                                    scrollAlignment: .5,
                                    scrollAlignmentPolicy: ScrollPositionAlignmentPolicy.explicit,
                                    onPressed: action.onPressed,
                                    child: Padding(
                                      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                                      child: Row(
                                        children: [
                                          Icon(action.icon, size: 22),
                                          const SizedBox(width: 8),
                                          Expanded(child: Text(action.label, style: const TextStyle(fontSize: 17))),
                                          if (action.selected) const Icon(Icons.check_circle_rounded, size: 20),
                                        ],
                                      ),
                                    ),
                                  )
                                : FilledButton.tonalIcon(
                                    key: ValueKey('${widget.actionKeyPrefix}${action.id}'),
                                    onPressed: action.onPressed,
                                    icon: Icon(action.icon),
                                    label: Text(action.label),
                                  ),
                          ),
                      ],
                    ),
                  ],
                ),
              ),
            );
          },
        ),
      ),
    ),
  );
}

/// If the resolver never produced a plan, expose requested targets, not
/// asserted source qualities. A source may still choose its available quality.
List<int> playbackFailureQualities(List<int> available, int requested) {
  final offered = available.where((value) => value > 0).toSet();
  final values = <int>{
    if (offered.isEmpty) ...[360, 480, 720, 1080] else ...offered,
    if (requested > 0) requested,
  }.toList()..sort();
  return [0, ...values];
}
