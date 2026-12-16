import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'back_safe_dialog.dart';
import 'remote_widgets.dart';
import 'update_notes_scroll_view.dart';

enum UpdatePromptAction { remindLater, ignoreVersion, disableStartupChecks, download }

const _actions = [
  (UpdatePromptAction.disableStartupChecks, '不再提醒'),
  (UpdatePromptAction.ignoreVersion, '忽略此版本'),
  (UpdatePromptAction.remindLater, '忽略'),
  (UpdatePromptAction.download, '更新'),
];

class UpdatePromptDialog extends StatefulWidget {
  const UpdatePromptDialog({
    super.key,
    required this.television,
    required this.version,
    required this.notes,
  });

  final bool television;
  final String version;
  final String notes;

  @override
  State<UpdatePromptDialog> createState() => _UpdatePromptDialogState();
}

class _UpdatePromptDialogState extends State<UpdatePromptDialog> {
  final _notes = FocusNode(debugLabel: 'update-release-notes');
  final _buttons = [
    for (final (action, _) in _actions)
      FocusNode(debugLabel: 'update-action-${action.name}'),
  ];
  int _lastAction = _actions.length - 1;
  LogicalKeyboardKey? _heldKey;
  int? _heldIndex;
  bool _closing = false;

  @override
  void dispose() {
    _notes.dispose();
    for (final button in _buttons) {
      button.dispose();
    }
    super.dispose();
  }

  void _choose(UpdatePromptAction action) {
    if (_closing) return;
    _closing = true;
    Navigator.of(context).pop(action);
  }

  KeyEventResult _key(FocusNode node, KeyEvent event, int columns) {
    final index = _buttons.indexWhere((button) => button.hasFocus);
    final key = event.logicalKey;
    final activation = [
      LogicalKeyboardKey.select, LogicalKeyboardKey.enter,
      LogicalKeyboardKey.numpadEnter, LogicalKeyboardKey.space,
      LogicalKeyboardKey.gameButtonA,
    ].contains(key);
    if (activation && index >= 0) {
      if (event is KeyDownEvent && _heldKey == null) {
        _heldKey = key;
        _heldIndex = index;
      } else if (event is KeyUpEvent && _heldKey == key) {
        final target = _heldIndex;
        _heldKey = null;
        _heldIndex = null;
        if (target == index) _choose(_actions[index].$1);
      }
      return KeyEventResult.handled;
    }
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    if (![LogicalKeyboardKey.arrowUp, LogicalKeyboardKey.arrowDown,
      LogicalKeyboardKey.arrowLeft, LogicalKeyboardKey.arrowRight].contains(key)) {
      return KeyEventResult.ignored;
    }
    _heldKey = null;
    _heldIndex = null;
    if (index < 0) {
      // The notes widget consumes Up/Down while it can scroll. At its
      // bottom (or with Left/Right), return directly to the last action.
      if (key != LogicalKeyboardKey.arrowUp) {
        _buttons[_lastAction].requestFocus();
      }
      return KeyEventResult.handled;
    }
    if (key == LogicalKeyboardKey.arrowUp && index < columns) {
      _lastAction = index;
      _notes.requestFocus();
      return KeyEventResult.handled;
    }
    final delta = switch (key) {
      LogicalKeyboardKey.arrowUp => -columns,
      LogicalKeyboardKey.arrowDown => columns,
      LogicalKeyboardKey.arrowLeft => -1,
      _ => 1,
    };
    _buttons[(index + delta).clamp(0, _buttons.length - 1).toInt()].requestFocus();
    return KeyEventResult.handled;
  }

  @override
  Widget build(BuildContext context) {
    final height = MediaQuery.sizeOf(context).height;
    final title = '發現 D TV 新版本 ${widget.version}';
    if (!widget.television) {
      return AlertDialog(
        title: Text(title),
        content: ConstrainedBox(
          constraints: BoxConstraints(maxWidth: 520, maxHeight: height * .56),
          child: UpdateNotesScrollView(text: widget.notes, maxHeight: height * .54),
        ),
        actions: [
          for (final (action, label) in _actions)
            if (action == UpdatePromptAction.download)
              FilledButton(autofocus: true, onPressed: () => _choose(action), child: Text(label))
            else
              TextButton(onPressed: () => _choose(action), child: Text(label)),
        ],
      );
    }

    return BackSafeDialog(
      autofocus: false,
      child: Dialog(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 640),
          child: Padding(
            padding: const EdgeInsets.all(20),
            child: LayoutBuilder(builder: (context, constraints) {
              final columns = constraints.maxWidth >= 520 ? 4 :
                  constraints.maxWidth >= 260 ? 2 : 1;
              final width = (constraints.maxWidth - 8 * (columns - 1)) / columns;
              return Focus(
                canRequestFocus: false,
                skipTraversal: true,
                onKeyEvent: (node, event) => _key(node, event, columns),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Text(title, style: Theme.of(context).textTheme.titleLarge),
                    const SizedBox(height: 12),
                    Flexible(
                      child: AnimatedBuilder(
                        animation: _notes,
                        builder: (_, child) => DecoratedBox(
                          decoration: BoxDecoration(
                            border: Border.all(
                              color: _notes.hasFocus
                                  ? Theme.of(context).colorScheme.primary
                                  : Colors.transparent,
                              width: 2,
                            ),
                            borderRadius: BorderRadius.circular(8),
                          ),
                          child: Padding(padding: const EdgeInsets.all(6), child: child),
                        ),
                        child: UpdateNotesScrollView(
                          text: widget.notes,
                          maxHeight: height * .48,
                          focusNode: _notes,
                        ),
                      ),
                    ),
                    const SizedBox(height: 12),
                    Wrap(
                      spacing: 8,
                      runSpacing: 8,
                      children: [
                        for (var i = 0; i < _actions.length; i++)
                          SizedBox(
                            width: width,
                            child: RemoteTarget(
                              key: ValueKey('update-action-${_actions[i].$1.name}'),
                              focusNode: _buttons[i],
                              autofocus: i == _actions.length - 1,
                              outlined: true,
                              label: _actions[i].$2,
                              onPressed: () => _choose(_actions[i].$1),
                              child: Padding(
                                padding: const EdgeInsets.symmetric(vertical: 10),
                                child: Text(_actions[i].$2, textAlign: TextAlign.center,
                                    style: const TextStyle(fontSize: 17)),
                              ),
                            ),
                          ),
                      ],
                    ),
                  ],
                ),
              );
            }),
          ),
        ),
      ),
    );
  }
}
