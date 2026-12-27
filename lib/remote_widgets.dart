import 'dart:async';
import 'package:flutter/material.dart';

import 'package:flutter/services.dart';

import 'app_layout.dart';
import 'ui_localization.dart';

class RemoteTextInput extends StatefulWidget {
  const RemoteTextInput({super.key, required this.child});
  final Widget child;

  @override
  State<RemoteTextInput> createState() => _RemoteTextInputState();
}

class _RemoteTextInputState extends State<RemoteTextInput> {
  final FocusNode _scopeFocus = FocusNode(
    debugLabel: 'remote-text-input-scope',
  );
  FocusNode? _lastEditableFocus;

  EditableTextState? _editableState(FocusNode? focus) =>
      focus?.context?.findAncestorStateOfType<EditableTextState>();

  bool _belongsToScope(FocusNode? focus) {
    var current = focus;
    while (current != null) {
      if (identical(current, _scopeFocus)) return true;
      current = current.parent;
    }
    return false;
  }

  void _rememberEditableFocus() {
    final focus = FocusManager.instance.primaryFocus;
    if (_editableState(focus) != null) _lastEditableFocus = focus;
  }

  @override
  void initState() {
    super.initState();
    FocusManager.instance.addListener(_rememberEditableFocus);
  }

  @override
  void dispose() {
    FocusManager.instance.removeListener(_rememberEditableFocus);
    _scopeFocus.dispose();
    super.dispose();
  }

  KeyEventResult _key(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }

    final primary = FocusManager.instance.primaryFocus;
    final editable = _editableState(primary);
    if (editable != null) _lastEditableFocus = primary;

    // Do not steal D-pad navigation from buttons/checkboxes in the editor.
    // When Android closes its IME and leaves focus on this scope, restore the
    // last text field so the user can still move to another field or reopen it.
    if (primary != null &&
        !_belongsToScope(primary)) {
      return KeyEventResult.ignored;
    }
    if (primary != null &&
        primary != _scopeFocus &&
        editable == null) {
      return KeyEventResult.ignored;
    }

    final focus = editable != null ? primary : _lastEditableFocus;
    if (focus == null) return KeyEventResult.ignored;

    final key = event.logicalKey;
    if (key == LogicalKeyboardKey.arrowUp ||
        key == LogicalKeyboardKey.arrowDown) {
      final direction = key == LogicalKeyboardKey.arrowUp
          ? TraversalDirection.up
          : TraversalDirection.down;
      if (focus.hasFocus) {
        focus.focusInDirection(direction);
      } else {
        focus.requestFocus();
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted && focus.context != null) {
            focus.focusInDirection(direction);
          }
        });
      }
    } else if (key == LogicalKeyboardKey.escape ||
        key == LogicalKeyboardKey.goBack) {
      if (event is KeyDownEvent &&
          !focus.focusInDirection(TraversalDirection.down) &&
          !focus.focusInDirection(TraversalDirection.up)) {
        return KeyEventResult.ignored;
      }
    } else if (event is KeyDownEvent &&
        [
          LogicalKeyboardKey.select,
          LogicalKeyboardKey.enter,
          LogicalKeyboardKey.numpadEnter,
        ].contains(key)) {
      if (editable != null) {
        editable.requestKeyboard();
      } else {
        focus.requestFocus();
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted) _editableState(focus)?.requestKeyboard();
        });
      }
    } else {
      return KeyEventResult.ignored;
    }
    return KeyEventResult.handled;
  }

  @override
  Widget build(BuildContext context) => AppLayout.isTelevision(context)
      ? Focus(
          focusNode: _scopeFocus,
          canRequestFocus: false,
          skipTraversal: true,
          onKeyEvent: _key,
          child: widget.child,
        )
      : widget.child;
}

/// Prevents the key that opened a TV long-press menu from activating
/// the newly focused menu item before the user releases the physical key.
class RemoteActivationKeyGuard {
  static LogicalKeyboardKey? _blockedKey;
  static VoidCallback? _onReleased;

  static bool get isBlocking => _blockedKey != null;

  static void blockUntilKeyUp(
    LogicalKeyboardKey key, {
    VoidCallback? onReleased,
  }) {
    _blockedKey = key;
    _onReleased = onReleased;
  }

  static bool handle(KeyEvent event) {
    final blockedKey = _blockedKey;
    if (blockedKey == null || event.logicalKey != blockedKey) return false;
    if (event is KeyUpEvent) {
      final callback = _onReleased;
      _blockedKey = null;
      _onReleased = null;
      callback?.call();
    }
    return true;
  }
}

class RemoteTarget extends StatefulWidget {
  const RemoteTarget({
    super.key,
    required this.child,
    required this.onPressed,
    this.focusNode,
    this.onFocus,
    this.onLongPress,
    this.autofocus = false,
    this.selected = false,
    this.label,
    this.radius = 14,
    this.padding = const EdgeInsets.all(4),
    this.borderWidth = 3,
    this.outlined = false,
    this.scrollAlignment = 0,
    this.scrollAlignmentPolicy,
    this.ensureVisibleOnFocus = true,
    this.directActivation = false,
  });
  final Widget child;
  final VoidCallback? onPressed;
  final FocusNode? focusNode;
  final VoidCallback? onFocus;
  final VoidCallback? onLongPress;
  final bool autofocus;
  final bool selected;
  final String? label;
  final double radius;
  final EdgeInsetsGeometry padding;
  final double borderWidth;
  final bool outlined;
  final double scrollAlignment;
  final ScrollPositionAlignmentPolicy? scrollAlignmentPolicy;

  /// Disable automatic visibility scrolling when the parent grid already
  /// coordinates focus scrolling for every D-pad movement.
  final bool ensureVisibleOnFocus;
  /// Plain TV buttons can consume hardware OK directly instead of depending
  /// on shortcuts inherited from the parent Navigator route.
  final bool directActivation;

  @override
  State<RemoteTarget> createState() => _RemoteTargetState();
}

class _RemoteTargetState extends State<RemoteTarget> {
  bool _focused = false;
  bool _pressed = false;
  bool _activateHeld = false;
  bool _longPressFired = false;
  Timer? _longPressTimer;
  LogicalKeyboardKey? _directHeldKey;

  KeyEventResult _handleActivationKey(FocusNode node, KeyEvent event) {
    // If the long-press callback opened a dialog and moved focus into it,
    // that dialog's ancestor Focus will consume repeats and the matching key-up.
    if (RemoteActivationKeyGuard.handle(event)) return KeyEventResult.handled;
    final key = event.logicalKey;
    if (![
      LogicalKeyboardKey.select,
      LogicalKeyboardKey.enter,
      LogicalKeyboardKey.numpadEnter,
      LogicalKeyboardKey.space,
      LogicalKeyboardKey.gameButtonA,
    ].contains(key)) {
      return KeyEventResult.ignored;
    }
    if (widget.onLongPress == null) {
      if (!widget.directActivation || widget.onPressed == null) {
        return KeyEventResult.ignored;
      }
      if (event is KeyDownEvent && _directHeldKey == null) {
        _directHeldKey = key;
      } else if (event is KeyUpEvent && _directHeldKey == key) {
        _directHeldKey = null;
        if (_focused) widget.onPressed?.call();
      }
      return KeyEventResult.handled;
    }
    if (event is KeyDownEvent) {
      if (!_activateHeld) {
        _activateHeld = true;
        _longPressFired = false;
        _longPressTimer?.cancel();
        _longPressTimer = Timer(const Duration(milliseconds: 650), () {
          // Open the menu as soon as the hold threshold is reached. Once the
          // dialog takes focus, swallow repeats and the matching key-up there
          // so this same physical confirmation cannot activate a menu item
          // or fall through and play the poster.
          if (!mounted || !_activateHeld || widget.onLongPress == null) return;
          _longPressFired = true;
          RemoteActivationKeyGuard.blockUntilKeyUp(
            key,
            onReleased: () {
              _activateHeld = false;
              _longPressFired = false;
            },
          );
          widget.onLongPress?.call();
        });
      }
      // Consume initial and repeated KeyDownEvents while the same key is held.
      // Some vendor remotes report repeats as KeyDownEvent rather than
      // KeyRepeatEvent; allowing them to bubble activates ActivateIntent.
      return KeyEventResult.handled;
    }
    if (event is KeyRepeatEvent) {
      return _activateHeld ? KeyEventResult.handled : KeyEventResult.ignored;
    }
    if (event is KeyUpEvent && _activateHeld) {
      _longPressTimer?.cancel();
      final wasLongPress = _longPressFired;
      _activateHeld = false;
      _longPressFired = false;
      if (!wasLongPress) {
        // Long-press already opened its menu when the hold threshold fired.
        widget.onPressed?.call();
      }
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  @override
  Widget build(BuildContext context) => Focus(
    canRequestFocus: false,
    skipTraversal: true,
    onKeyEvent: _handleActivationKey,
    child: FocusableActionDetector(
    focusNode: widget.focusNode,
    autofocus: widget.autofocus,
    enabled: widget.onPressed != null,
    actions: {
      ActivateIntent: CallbackAction<ActivateIntent>(
        onInvoke: (_) {
          widget.onPressed?.call();
          return null;
        },
      ),
    },
    onFocusChange: (focused) {
      if (!focused) {
        _directHeldKey = null;
        _longPressTimer?.cancel();
        // Keep the held-key state after opening a menu: focus moves into the
        // dialog before the physical key is released. The key guard clears it
        // when that matching key-up is received by the dialog.
        if (!_longPressFired) {
          _activateHeld = false;
        }
      }
      if (mounted) {
        setState(() => _focused = focused);
      }
      if (focused) {
        widget.onFocus?.call();
        if (widget.ensureVisibleOnFocus) {
          WidgetsBinding.instance.addPostFrameCallback((_) {
            if (mounted && _focused) {
              Scrollable.ensureVisible(
                context,
                alignment: widget.scrollAlignment,
                alignmentPolicy:
                    widget.scrollAlignmentPolicy ??
                    ScrollPositionAlignmentPolicy.keepVisibleAtEnd,
              );
            }
          });
        }
      }
    },
    child: Semantics(
      button: true,
      enabled: widget.onPressed != null,
      focused: _focused,
      label: widget.label,
      child: MouseRegion(
        cursor: widget.onPressed == null
            ? SystemMouseCursors.basic
            : SystemMouseCursors.click,
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTap: widget.onPressed,
          onLongPress: widget.onLongPress,
          onTapDown: (_) {
            if (mounted && !_pressed) setState(() => _pressed = true);
          },
          onTapUp: (_) {
            if (mounted && _pressed) setState(() => _pressed = false);
          },
          onTapCancel: () {
            if (mounted && _pressed) setState(() => _pressed = false);
          },
          child: AnimatedScale(
            // TV focus grows slightly, press shrinks; transform only,
            // layout and focus traversal are untouched.
            scale: MediaQuery.disableAnimationsOf(context)
                ? 1.0
                : _pressed
                ? 0.98
                : _focused
                ? 1.025
                : 1.0,
            duration: const Duration(milliseconds: 140),
            curve: Curves.easeOutCubic,
            child: AnimatedContainer(
            duration: const Duration(milliseconds: 120),
            padding: widget.padding,
            decoration: BoxDecoration(
              // Selection uses a restrained brand-tinted fill; keyboard focus uses a vivid
              // brand-red outline. They remain distinct even when both are active.
              color: widget.selected
                  ? Theme.of(context).colorScheme.secondaryContainer
                  : _focused
                  ? Theme.of(context).colorScheme.surfaceContainerHighest
                  : Colors.transparent,
              borderRadius: BorderRadius.circular(widget.radius),
              border: Border.all(
                color: _focused
                    ? Theme.of(context).colorScheme.primary
                    : widget.selected
                    ? Theme.of(context).colorScheme.secondary
                    : widget.outlined
                    ? Theme.of(context).colorScheme.outlineVariant
                    : Colors.transparent,
                width: widget.borderWidth,
              ),
            ),
            child: DefaultTextStyle.merge(
              style: TextStyle(
                color: widget.selected
                    ? Theme.of(context).colorScheme.onSecondaryContainer
                    : Theme.of(context).colorScheme.onSurface,
              ),
              child: IconTheme.merge(
                data: IconThemeData(
                  color: widget.selected
                      ? Theme.of(context).colorScheme.onSecondaryContainer
                      : Theme.of(context).colorScheme.onSurface,
                ),
                child: ExcludeFocus(child: widget.child),
              ),
            ),
          ),
            ),
        ),
      ),
    ),
  ),
  );

  @override
  void dispose() {
    _longPressTimer?.cancel();
    super.dispose();
  }
}

class RemoteButton extends StatelessWidget {
  const RemoteButton({
    super.key,
    required this.label,
    required this.onPressed,
    this.icon,
    this.selected = false,
    this.autofocus = false,
    this.focusNode,
  });
  final String label;
  final VoidCallback? onPressed;
  final IconData? icon;
  final bool selected;
  final bool autofocus;
  final FocusNode? focusNode;

  @override
  Widget build(BuildContext context) => RemoteTarget(
    directActivation: true,
    onPressed: onPressed,
    selected: selected,
    autofocus: autofocus,
    focusNode: focusNode,
    label: label,
    child: Padding(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (icon != null) ...[Icon(icon, size: 22), const SizedBox(width: 8)],
          Text(
            label,
            style: TextStyle(
              fontSize: 17,
              color: onPressed == null
                  ? Theme.of(context).disabledColor
                  : selected
                  ? Theme.of(context).colorScheme.onSecondaryContainer
                  : Theme.of(context).colorScheme.onSurface,
            ),
          ),
          if (selected) ...[
            const SizedBox(width: 8),
            const Icon(Icons.check_circle_rounded, size: 18),
          ],
        ],
      ),
    ),
  );
}

/// Explicit entry point for the first poster in a TV grid.
class RemoteGridFocusController {
  Object? _owner;
  VoidCallback? _focusFirst;
  VoidCallback? _focusFallback;
  bool get hasItems => _focusFirst != null;
  bool get hasTarget => _focusFirst != null || _focusFallback != null;
  void focusFirst() => (_focusFirst ?? _focusFallback)?.call();
  void setFallback(VoidCallback? callback) => _focusFallback = callback;
  void clear() { _owner = null; _focusFirst = null; }
  void _bind(Object owner, VoidCallback? callback) { _owner = owner; _focusFirst = callback; }
  void _unbind(Object owner) { if (identical(_owner, owner)) { _owner = null; _focusFirst = null; } }
}

class RemoteGrid extends StatefulWidget {
  const RemoteGrid({
    super.key,
    required this.itemKeys,
    required this.columns,
    required this.itemExtent,
    required this.itemBuilder,
    this.controller,
    this.spacing = 14,
    this.padding = const EdgeInsets.all(18),
    this.footer,
    this.initialIndex = 0,
    this.autofocus = false,
    this.focusController,
    this.onExitLeft,
    this.onExitUp,
    this.onExitDown,
  });
  final List<String> itemKeys;
  final int columns;
  final double itemExtent;
  final double spacing;
  final EdgeInsets padding;
  final ScrollController? controller;
  final Widget? footer;
  final int initialIndex;
  final bool autofocus;
  final RemoteGridFocusController? focusController;
  final VoidCallback? onExitLeft;
  final VoidCallback? onExitUp;
  final VoidCallback? onExitDown;
  final Widget Function(BuildContext, int, FocusNode, VoidCallback) itemBuilder;

  @override
  State<RemoteGrid> createState() => _RemoteGridState();
}

class _RemoteGridState extends State<RemoteGrid> {
  final _ownScroll = ScrollController();
  final _nodes = <String, FocusNode>{};
  final _itemIndices = <String, int>{};
  final Object _focusControllerOwner = Object();
  String? _focused;
  String? _target;
  int _generation = 0;
  ScrollController get _scroll => widget.controller ?? _ownScroll;

  void _syncItemIndices() {
    _itemIndices
      ..clear();
    for (var index = 0; index < widget.itemKeys.length; index++) {
      _itemIndices[widget.itemKeys[index]] = index;
    }
  }

  void _syncFocusController() {
    widget.focusController?._bind(
      _focusControllerOwner,
      widget.itemKeys.isEmpty ? null : () {
        if (mounted && widget.itemKeys.isNotEmpty) _focusAt(0);
      },
    );
  }

  FocusNode _node(int index) => _nodes.putIfAbsent(
    widget.itemKeys[index],
    () => FocusNode(debugLabel: 'remote-${widget.itemKeys[index]}'),
  );

  @override
  void initState() {
    super.initState();
    _syncItemIndices();
    _syncFocusController();
    if (widget.autofocus) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && widget.itemKeys.isNotEmpty) {
          _focusAt(widget.initialIndex.clamp(0, widget.itemKeys.length - 1));
        }
      });
    }
  }

  void _focusAt(int index) {
    if (!mounted || !(ModalRoute.of(context)?.isCurrent ?? true)) return;
    final generation = ++_generation;
    _target = widget.itemKeys[index];
    final node = _node(index);

    if (_scroll.hasClients) {
      final row = index ~/ widget.columns;
      final itemTop =
          widget.padding.top + row * (widget.itemExtent + widget.spacing);
      final itemBottom = itemTop + widget.itemExtent;
      final currentOffset = _scroll.offset;
      final viewportHeight = _scroll.position.viewportDimension;

      double? targetOffset;
      if (row == 0) {
        if (currentOffset > 0.0) {
          targetOffset = 0.0;
        }
      } else if (itemTop < currentOffset + widget.padding.top) {
        targetOffset = itemTop - widget.padding.top;
      } else if (itemBottom >
          currentOffset + viewportHeight - widget.padding.bottom) {
        targetOffset = itemBottom - viewportHeight + widget.padding.bottom;
      }

      if (targetOffset != null) {
        final clamped = targetOffset.clamp(
          0.0,
          _scroll.position.maxScrollExtent,
        );
        if ((clamped - currentOffset).abs() > 1.0) {
          if (node.context == null) {
            // An unmounted lazy-grid item cannot receive focus during a
            // long animation. Mount its row first, then request focus.
            _scroll.jumpTo(clamped);
          } else {
            _scroll.animateTo(clamped,
              duration: const Duration(milliseconds: 180),
              curve: Curves.easeOutCubic,
            );
          }
        }
      }
    }

    if (node.context != null) {
      node.requestFocus();
      _target = null;
    } else {
      void attachFocus(int remaining) {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (!mounted || generation != _generation) return;
          if (!(ModalRoute.of(context)?.isCurrent ?? true)) {
            _target = null;
            return;
          }
          if (node.context != null) {
            node.requestFocus();
            _target = null;
          } else if (remaining > 0) {
            attachFocus(remaining - 1);
            WidgetsBinding.instance.scheduleFrame();
          } else {
            _target = null;
          }
        });
        WidgetsBinding.instance.scheduleFrame();
      }
      attachFocus(4);
    }
  }

  KeyEventResult _key(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    if (_focused == null || !(_nodes[_focused]?.hasFocus ?? false)) {
      return KeyEventResult.ignored;
    }
    final index = _itemIndices[_target ?? _focused!] ?? -1;
    if (index < 0) return KeyEventResult.ignored;
    final key = event.logicalKey;
    final int next;
    if (key == LogicalKeyboardKey.arrowDown) {
      final lastRow = (widget.itemKeys.length - 1) ~/ widget.columns;
      if (index ~/ widget.columns == lastRow) {
        final exitDown = widget.onExitDown;
        if (exitDown != null) {
          exitDown();
          return KeyEventResult.handled;
        }
        if (_scroll.hasClients &&
            _scroll.offset < _scroll.position.maxScrollExtent - 1.0) {
          _scroll.animateTo(
            _scroll.position.maxScrollExtent,
            duration: const Duration(milliseconds: 150),
            curve: Curves.easeOutCubic,
          );
          return KeyEventResult.handled;
        }
        return KeyEventResult.ignored;
      }
      next = (index + widget.columns).clamp(0, widget.itemKeys.length - 1);
    } else if (key == LogicalKeyboardKey.arrowUp) {
      if (index < widget.columns) {
        if (_scroll.hasClients && _scroll.offset > 1.0) {
          _scroll.animateTo(
            0.0,
            duration: const Duration(milliseconds: 150),
            curve: Curves.easeOutCubic,
          );
          return KeyEventResult.handled;
        }
        final exitUp = widget.onExitUp;
        if (exitUp != null) {
          exitUp();
          return KeyEventResult.handled;
        }
        FocusScope.of(context).focusInDirection(TraversalDirection.up);
        return KeyEventResult.handled;
      }
      next = index - widget.columns;
    } else if (key == LogicalKeyboardKey.arrowRight) {
      if (index % widget.columns == widget.columns - 1 ||
          index == widget.itemKeys.length - 1) {
        return KeyEventResult.handled;
      }
      next = index + 1;
    } else if (key == LogicalKeyboardKey.arrowLeft) {
      if (index % widget.columns == 0) {
        final exitLeft = widget.onExitLeft;
        if (exitLeft == null) return KeyEventResult.ignored;
        exitLeft();
        return KeyEventResult.handled;
      }
      next = index - 1;
    } else {
      return KeyEventResult.ignored;
    }
    if (next < 0 || next >= widget.itemKeys.length) {
      return KeyEventResult.ignored;
    }
    _focusAt(next);
    return KeyEventResult.handled;
  }

  @override
  void didUpdateWidget(covariant RemoteGrid oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.focusController != widget.focusController) {
      oldWidget.focusController?._unbind(_focusControllerOwner);
    }
    _syncItemIndices();
    _syncFocusController();
    if (widget.itemKeys.isEmpty) widget.focusController?.clear();
    final activeKeys = widget.itemKeys.toSet();
    final removed = _nodes.keys
        .where((key) => !activeKeys.contains(key))
        .toList();
    final restore = removed.any((key) => _nodes[key]!.hasFocus);
    final index = oldWidget.itemKeys.indexOf(_focused ?? '');
    for (final key in removed) {
      _nodes.remove(key)?.dispose();
    }
    if (_focused != null && !activeKeys.contains(_focused)) {
      _focused = null;
      _target = null;
      _generation++;
    }
    if (restore && widget.itemKeys.isNotEmpty) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && widget.itemKeys.isNotEmpty) {
          _focusAt(index.clamp(0, widget.itemKeys.length - 1));
        }
      });
    }
  }

  @override
  void dispose() {
    _generation++;
    widget.focusController?._unbind(_focusControllerOwner);
    for (final node in _nodes.values) {
      node.dispose();
    }
    _ownScroll.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Focus(
    canRequestFocus: false,
    skipTraversal: true,
    onKeyEvent: _key,
    child: CustomScrollView(
      controller: _scroll,
      slivers: [
        SliverPadding(
          padding: widget.padding,
          sliver: SliverGrid(
            gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
              crossAxisCount: widget.columns,
              mainAxisExtent: widget.itemExtent,
              crossAxisSpacing: widget.spacing,
              mainAxisSpacing: widget.spacing,
            ),
            delegate: SliverChildBuilderDelegate(
              (context, index) =>
                  widget.itemBuilder(context, index, _node(index), () {
                    _focused = widget.itemKeys[index];
                  }),
              childCount: widget.itemKeys.length,
            ),
          ),
        ),
        if (widget.footer != null) SliverToBoxAdapter(child: widget.footer),
      ],
    ),
  );
}

class RemoteEpisodeButton extends StatelessWidget {
  const RemoteEpisodeButton({
    super.key,
    required this.number,
    required this.onPressed,
    this.vip = false,
    this.current = false,
    this.compact = false,
    this.displayLabel,
    this.fullLabel,
    this.focusNode,
    this.onFocus,
  });
  final int number;
  final String? displayLabel;

  /// Complete episode name when [displayLabel] is shortened; used for
  /// semantics and the hover tooltip so no information is lost.
  final String? fullLabel;
  final bool vip;
  final bool current;
  final bool compact;
  final VoidCallback onPressed;
  final FocusNode? focusNode;
  final VoidCallback? onFocus;

  @override
  Widget build(BuildContext context) {
    final button = RemoteTarget(
      directActivation: true,
    focusNode: focusNode,
    onFocus: onFocus,
    selected: current,
    radius: compact ? 8 : 14,
    padding: compact ? const EdgeInsets.all(2) : const EdgeInsets.all(4),
    borderWidth: compact ? 1.2 : 2,
    outlined: true,
    onPressed: onPressed,
    label: (fullLabel ?? displayLabel)?.trim().isNotEmpty == true
        ? '選擇 ${(fullLabel ?? displayLabel)!.trim()}${vip ? '，VIP 試看' : ''}'
        : '第 $number 集${vip ? '，VIP 試看' : ''}',
    child: Center(
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Flexible(
            child: Text(
              displayLabel?.trim().isNotEmpty == true
                  ? displayLabel!.trim()
                  : '$number',
              maxLines: displayLabel?.trim().isNotEmpty == true ? 2 : 1,
              textAlign: TextAlign.center,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                fontSize: displayLabel?.trim().isNotEmpty == true
                    ? (compact ? 11 : 14)
                    : (compact ? 14 : 20),
                fontWeight: current ? FontWeight.w700 : FontWeight.w500,
              ),
            ),
          ),
          if (vip) ...[
            SizedBox(width: compact ? 2 : 4),
            Icon(
              Icons.workspace_premium_rounded,
              color: Theme.of(context).colorScheme.tertiary,
              size: compact ? 15 : 18,
            ),
          ],
        ],
      ),
    ),
    );
    final full = fullLabel?.trim() ?? '';
    if (full.isEmpty || full == displayLabel?.trim()) return button;
    return Tooltip(message: full, child: button);
  }
}

/// Search no-result actions (item 8): 「改搜全部站源」 re-runs
/// the same keyword across every enabled source (hidden when
/// already searching all of them) and 「清除搜尋」 leaves the
/// search. Plain Material buttons, so phone tap and TV D-pad
/// focus both work; [autofocusFirst] puts TV focus on the
/// first action when nothing else on the panel has it.
class SearchNoResultActions extends StatelessWidget {
  const SearchNoResultActions({
    super.key,
    this.onSearchAllSources,
    required this.onClearSearch,
    this.autofocusFirst = false,
  });

  final VoidCallback? onSearchAllSources;
  final VoidCallback onClearSearch;
  final bool autofocusFirst;

  @override
  Widget build(BuildContext context) => Wrap(
    spacing: 12,
    runSpacing: 8,
    alignment: WrapAlignment.center,
    children: [
      if (onSearchAllSources != null)
        FilledButton.icon(
          key: const ValueKey('search-no-result-all-sources'),
          autofocus: autofocusFirst,
          onPressed: onSearchAllSources,
          icon: const Icon(Icons.travel_explore_rounded),
          label: const Text('改搜全部站源'),
        ),
      OutlinedButton.icon(
        key: const ValueKey('search-no-result-clear'),
        autofocus: autofocusFirst && onSearchAllSources == null,
        onPressed: onClearSearch,
        icon: const Icon(Icons.close_rounded),
        label: const Text('清除搜尋'),
      ),
    ],
  );
}

class TelevisionSearchDialog extends StatefulWidget {
  const TelevisionSearchDialog({
    super.key,
    required this.initialValue,
    required this.title,
    this.suggestions,
    this.recentSearches = const [],
    this.onCancel,
    this.onPhoneSearch,
    this.onClearRecentSearches,
    this.onDeleteRecentSearch,
  });
  final Future<List<String>> Function(String)? suggestions;
  final List<String> recentSearches;
  final VoidCallback? onCancel;
  final VoidCallback? onPhoneSearch;
  final VoidCallback? onClearRecentSearches;

  /// Delete one recent search (item 8); the clear-all action
  /// above stays for wiping the whole list.
  final ValueChanged<String>? onDeleteRecentSearch;
  final String initialValue;
  final String title;

  @override
  State<TelevisionSearchDialog> createState() => _TelevisionSearchDialogState();
}

class _TelevisionSearchDialogState extends State<TelevisionSearchDialog> {
  late final TextEditingController _controller = TextEditingController(
    text: widget.initialValue,
  );
  final FocusNode _queryFocus = FocusNode(debugLabel: 'tv-drama-search-input');
  final FocusNode _phoneSearchFocus = FocusNode(
    debugLabel: 'tv-drama-search-phone-qr',
  );
  final FocusNode _cancelFocus = FocusNode(debugLabel: 'tv-drama-search-cancel');
  final FocusNode _submitFocus = FocusNode(debugLabel: 'tv-drama-search-submit');
  final FocusNode _clearRecentFocus = FocusNode(
    debugLabel: 'tv-drama-search-clear-recent',
  );
  final List<FocusNode> _recentSearchFocusNodes = [];
  final List<FocusNode> _recentSearchDeleteFocusNodes = [];
  late List<String> _recentSearches;
  Timer? _debounce;
  int _generation = 0;
  List<String> _results = [];
  bool _searching = false;
  // Whether the last built frame had a non-empty query; typing only
  // rebuilds this dialog when that flips or the spinner changes.
  bool _hadQuery = false;

  String get _query => _controller.text;

  @override
  void initState() {
    super.initState();
    _recentSearches = List<String>.of(widget.recentSearches);
    _syncRecentSearchFocusNodes();
    _hadQuery = _query.trim().isNotEmpty;
    if (_query.trim().isNotEmpty) {
      _fetchSuggestions(_query.trim());
    }
  }

  void _syncRecentSearchFocusNodes() {
    while (_recentSearchFocusNodes.length < _recentSearches.length) {
      final index = _recentSearchFocusNodes.length;
      _recentSearchFocusNodes.add(
        FocusNode(debugLabel: 'tv-drama-search-recent-$index'),
      );
    }
    while (_recentSearchFocusNodes.length > _recentSearches.length) {
      _recentSearchFocusNodes.removeLast().dispose();
    }
    while (_recentSearchDeleteFocusNodes.length < _recentSearches.length) {
      final index = _recentSearchDeleteFocusNodes.length;
      _recentSearchDeleteFocusNodes.add(
        FocusNode(debugLabel: 'tv-drama-search-recent-delete-$index'),
      );
    }
    while (_recentSearchDeleteFocusNodes.length > _recentSearches.length) {
      _recentSearchDeleteFocusNodes.removeLast().dispose();
    }
  }

  @override
  void didUpdateWidget(covariant TelevisionSearchDialog oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.recentSearches != widget.recentSearches) {
      _recentSearches = List<String>.of(widget.recentSearches);
      _syncRecentSearchFocusNodes();
    }
  }

  @override
  void dispose() {
    _generation++;
    _debounce?.cancel();
    _controller.dispose();
    _queryFocus.dispose();
    _phoneSearchFocus.dispose();
    _cancelFocus.dispose();
    _submitFocus.dispose();
    _clearRecentFocus.dispose();
    for (final node in _recentSearchFocusNodes) {
      node.dispose();
    }
    _recentSearchFocusNodes.clear();
    for (final node in _recentSearchDeleteFocusNodes) {
      node.dispose();
    }
    _recentSearchDeleteFocusNodes.clear();
    widget.onCancel?.call();
    super.dispose();
  }

  KeyEventResult _searchInputKey(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowDown) {
      _queryFocus.unfocus();
      SystemChannels.textInput.invokeMethod<void>('TextInput.hide');
      if (_recentSearches.isNotEmpty) {
        final target = _recentSearchFocusNodes.first;
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted) target.requestFocus();
        });
      } else {
        (widget.onPhoneSearch != null ? _phoneSearchFocus : _cancelFocus)
            .requestFocus();
      }
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  KeyEventResult _searchActionKey(
    FocusNode node,
    KeyEvent event, {
    required FocusNode left,
    required FocusNode right,
  }) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowUp) {
      _queryFocus.requestFocus();
      return KeyEventResult.handled;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowLeft) {
      left.requestFocus();
      return KeyEventResult.handled;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowRight) {
      right.requestFocus();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  void _queryChanged(String value) {
    _debounce?.cancel();
    final query = value.trim();
    final generation = ++_generation;
    if (query.isEmpty || widget.suggestions == null) {
      if (_hadQuery != query.isNotEmpty ||
          _results.isNotEmpty ||
          _searching) {
        setState(() {
          _results = [];
          _searching = false;
        });
      }
      _hadQuery = query.isNotEmpty;
      widget.onCancel?.call();
      return;
    }
    final firstCharacter = !_hadQuery;
    _hadQuery = true;
    if (firstCharacter || !_searching) {
      setState(() => _searching = true);
    }
    _debounce = Timer(const Duration(milliseconds: 250), () {
      if (generation == _generation) {
        _fetchSuggestions(query, generation: generation);
      }
    });
  }

  Future<void> _fetchSuggestions(String query, {int? generation}) async {
    final fetchGeneration = generation ?? ++_generation;
    if (widget.suggestions == null || query.trim().isEmpty) return;
    setState(() => _searching = true);
    try {
      final values = await widget.suggestions!(query.trim());
      if (!mounted || fetchGeneration != _generation) return;
      setState(() {
        _results = values
            .where((value) => value.trim().isNotEmpty)
            .toSet()
            .take(12)
            .toList();
        _searching = false;
      });
    } catch (_) {
      if (!mounted || fetchGeneration != _generation) return;
      setState(() {
        _results = [];
        _searching = false;
      });
    }
  }

  void _submit(String value) {
    final query = value.trim();
    if (query.isEmpty) return;
    // 只提交使用者輸入或選取的原始劇名，不改動來源搜尋關鍵字。
    Navigator.of(context).pop(query);
  }

  void _clearRecentSearches() {
    widget.onClearRecentSearches?.call();
    setState(() {
      _recentSearches = [];
      _syncRecentSearchFocusNodes();
    });
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _queryFocus.requestFocus();
    });
  }

  void _deleteRecentSearch(int index) {
    if (index < 0 || index >= _recentSearches.length) return;
    final query = _recentSearches[index];
    widget.onDeleteRecentSearch?.call(query);
    setState(() {
      _recentSearches.removeAt(index);
      _syncRecentSearchFocusNodes();
    });
    // Keep D-pad focus in the list: the entry that slid into
    // this slot, else the new last entry, else back to input.
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      if (_recentSearchFocusNodes.isEmpty) {
        _queryFocus.requestFocus();
      } else {
        _recentSearchFocusNodes[index.clamp(
          0,
          _recentSearchFocusNodes.length - 1,
        )].requestFocus();
      }
    });
  }

  KeyEventResult _recentSearchDeleteKey(int index, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowLeft) {
      _recentSearchFocusNodes[index].requestFocus();
      return KeyEventResult.handled;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowUp) {
      _queryFocus.requestFocus();
      return KeyEventResult.handled;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowDown &&
        index == _recentSearches.length - 1 &&
        widget.onClearRecentSearches != null) {
      _clearRecentFocus.requestFocus();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  KeyEventResult _recentSearchKey(int index, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowRight &&
        widget.onDeleteRecentSearch != null) {
      _recentSearchDeleteFocusNodes[index].requestFocus();
      return KeyEventResult.handled;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowUp) {
      _queryFocus.requestFocus();
      return KeyEventResult.handled;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowDown &&
        index == _recentSearches.length - 1 &&
        widget.onClearRecentSearches != null) {
      _clearRecentFocus.requestFocus();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  KeyEventResult _clearRecentKey(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowUp &&
        _recentSearchFocusNodes.isNotEmpty) {
      _recentSearchFocusNodes.last.requestFocus();
      return KeyEventResult.handled;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowUp) {
      _queryFocus.requestFocus();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  void _usePhoneSearch() {
    final callback = widget.onPhoneSearch;
    if (callback == null) return;
    Navigator.of(context).pop();
    WidgetsBinding.instance.addPostFrameCallback((_) => callback());
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final query = _query.trim();
    final keyboardInset = MediaQuery.viewInsetsOf(context).bottom;
    final keyboardVisible = keyboardInset > 0;
    final contentHeight = (MediaQuery.sizeOf(context).height -
            keyboardInset -
            190)
        .clamp(140.0, 430.0)
        .toDouble();
    final hasRecent = query.isEmpty && _recentSearches.isNotEmpty;
    final showRecent = hasRecent && !keyboardVisible;
    return AlertDialog(
      titlePadding: const EdgeInsets.fromLTRB(24, 20, 24, 12),
      contentPadding: const EdgeInsets.fromLTRB(24, 0, 24, 12),
      title: Row(
        children: [
          Icon(Icons.search_rounded, color: theme.colorScheme.primary),
          const SizedBox(width: 10),
          Expanded(
            child: Text(
              uiTraditional(widget.title),
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(fontSize: 20),
            ),
          ),
        ],
      ),
      content: SizedBox(
        width: 660,
        height: contentHeight,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Focus(
              canRequestFocus: false,
              skipTraversal: true,
              onKeyEvent: _searchInputKey,
              child: TextField(
              key: const ValueKey('tv-drama-search-input'),
              focusNode: _queryFocus,
              controller: _controller,
              autofocus: true,
              textInputAction: TextInputAction.search,
              onChanged: _queryChanged,
              onSubmitted: _submit,
              decoration: InputDecoration(
                labelText: '劇名／演員',
                prefixIcon: const Icon(Icons.search_rounded),
                suffixIcon: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    if (_query.isNotEmpty)
                      IconButton(
                        tooltip: '清除',
                        onPressed: () {
                          _controller.clear();
                          _queryChanged('');
                        },
                        icon: const Icon(Icons.close_rounded),
                      ),
                    IconButton(
                      tooltip: '搜尋',
                      onPressed: () => _submit(_query),
                      icon: const Icon(Icons.arrow_forward_rounded),
                    ),
                  ],
                ),
              ),
              ),
            ),
            const SizedBox(height: 18),
            Row(
              children: [
                Expanded(
                  child: Text(
                    hasRecent
                        ? '最近搜尋'
                        : query.isEmpty
                        ? '輸入劇名或演員名字即可搜尋'
                        : '搜尋建議',
                    style: TextStyle(
                      fontSize: 16,
                      fontWeight: FontWeight.bold,
                      color: theme.colorScheme.primary,
                    ),
                  ),
                ),
                if (_searching)
                  const SizedBox(
                    width: 18,
                    height: 18,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  ),
              ],
            ),
            const SizedBox(height: 8),
            Expanded(
              child: hasRecent
                  ? Visibility(
                      visible: showRecent,
                      maintainState: true,
                      child: FocusTraversalGroup(
                        policy: OrderedTraversalPolicy(),
                        child: SingleChildScrollView(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Wrap(
                                spacing: 8,
                                runSpacing: 8,
                                children: [
                                  for (var index = 0;
                                      index < _recentSearches.length;
                                      index++)
                                    FocusTraversalOrder(
                                      order: NumericFocusOrder(index + 1),
                                      child: Row(
                                        mainAxisSize: MainAxisSize.min,
                                        children: [
                                          Focus(
                                            canRequestFocus: false,
                                            skipTraversal: true,
                                            onKeyEvent: (node, event) =>
                                                _recentSearchKey(index, event),
                                            child: RemoteButton(
                                              key: ValueKey(
                                                'recent-search-${_recentSearches[index]}',
                                              ),
                                              focusNode:
                                                  _recentSearchFocusNodes[index],
                                              label: uiTraditional(
                                                _recentSearches[index],
                                              ),
                                              onPressed: () => _submit(
                                                _recentSearches[index],
                                              ),
                                            ),
                                          ),
                                          if (widget.onDeleteRecentSearch !=
                                              null)
                                            Focus(
                                              canRequestFocus: false,
                                              skipTraversal: true,
                                              onKeyEvent: (node, event) =>
                                                  _recentSearchDeleteKey(
                                                    index,
                                                    event,
                                                  ),
                                              child: IconButton(
                                                key: ValueKey(
                                                  'recent-search-delete-${_recentSearches[index]}',
                                                ),
                                                focusNode:
                                                    _recentSearchDeleteFocusNodes[index],
                                                tooltip:
                                                    '刪除「${uiTraditional(_recentSearches[index])}」',
                                                visualDensity:
                                                    VisualDensity.compact,
                                                onPressed: () =>
                                                    _deleteRecentSearch(index),
                                                icon: const Icon(
                                                  Icons.close_rounded,
                                                  size: 18,
                                                ),
                                              ),
                                            ),
                                        ],
                                      ),
                                    ),
                                ],
                              ),
                              if (widget.onClearRecentSearches != null)
                                Padding(
                                  padding: const EdgeInsets.only(top: 10),
                                  child: FocusTraversalOrder(
                                    order: NumericFocusOrder(
                                      _recentSearches.length + 1,
                                    ),
                                    child: Focus(
                                      canRequestFocus: false,
                                      skipTraversal: true,
                                      onKeyEvent: _clearRecentKey,
                                      child: RemoteButton(
                                        key: const ValueKey(
                                          'tv-drama-search-clear-recent',
                                        ),
                                        focusNode: _clearRecentFocus,
                                        label: '清除搜尋紀錄',
                                        icon: Icons.delete_outline_rounded,
                                        onPressed: _clearRecentSearches,
                                      ),
                                    ),
                                  ),
                                ),
                            ],
                          ),
                        ),
                      ),
                    )
                  : query.isEmpty
                  ? Align(
                      // Keep the reminder visible and lift it toward the upper
                      // half of the panel above the on-screen TV keyboard.
                      alignment: const Alignment(0, -0.35),
                      child: Text(
                        '可輸入劇名或演員名字，也可用手機掃描 QR Code 搜尋。',
                        textAlign: TextAlign.center,
                        style: TextStyle(color: theme.hintColor),
                      ),
                    )
                  : _results.isEmpty && !_searching
                  ? Center(
                      child: Text(
                        '沒有搜尋建議；仍可直接搜尋完整劇名。',
                        textAlign: TextAlign.center,
                        style: TextStyle(color: theme.hintColor),
                      ),
                    )
                  : ListView.separated(
                      itemCount: _results.length,
                      separatorBuilder: (_, _) => const SizedBox(height: 6),
                      itemBuilder: (context, index) {
                        final item = _results[index];
                        return RemoteButton(
                          key: ValueKey('tv-search-suggestion-$index'),
                          label: uiTraditional(item),
                          icon: Icons.movie_outlined,
                          onPressed: () => _submit(item),
                        );
                      },
                    ),
            ),
          ],
        ),
      ),
      actions: [
        if (widget.onPhoneSearch != null)
          Focus(
            onKeyEvent: (node, event) => _searchActionKey(
              node,
              event,
              left: _submitFocus,
              right: _cancelFocus,
            ),
            child: TextButton.icon(
              key: const ValueKey('tv-drama-search-phone-qr'),
              focusNode: _phoneSearchFocus,
              onPressed: _usePhoneSearch,
              icon: const Icon(Icons.qr_code_2_rounded),
              label: const Text('手機掃描 QR Code'),
            ),
          ),
        Focus(
          onKeyEvent: (node, event) => _searchActionKey(
            node,
            event,
            left: widget.onPhoneSearch != null
                ? _phoneSearchFocus
                : _submitFocus,
            right: _submitFocus,
          ),
          child: TextButton(
            key: const ValueKey('tv-drama-search-cancel'),
            focusNode: _cancelFocus,
            onPressed: () {
              _queryFocus.unfocus();
              SystemChannels.textInput.invokeMethod<void>('TextInput.hide');
              Navigator.of(context).pop();
            },
            child: const Text('取消'),
          ),
        ),
        Focus(
          onKeyEvent: (node, event) => _searchActionKey(
            node,
            event,
            left: _cancelFocus,
            right: widget.onPhoneSearch != null
                ? _phoneSearchFocus
                : _cancelFocus,
          ),
          child: FilledButton.icon(
            key: const ValueKey('tv-drama-search-submit'),
            focusNode: _submitFocus,
            onPressed: () {
              // Read the live text, not the build-time query: typing
              // no longer rebuilds this dialog per keystroke.
              if (_query.trim().isEmpty) {
                _queryFocus.requestFocus();
                return;
              }
              _queryFocus.unfocus();
              SystemChannels.textInput.invokeMethod<void>('TextInput.hide');
              _submit(_query);
            },
            icon: const Icon(Icons.search_rounded),
            label: const Text('搜尋'),
          ),
        ),
      ],
    );
  }
}


/// Small fixed settings forms keep every control mounted on TV so focus can
/// travel beyond the viewport. Other layouts retain their original ListView.
class TvFixedList extends StatelessWidget {
  const TvFixedList({super.key, required this.children, required this.padding});
  final List<Widget> children;
  final EdgeInsetsGeometry padding;

  @override
  Widget build(BuildContext context) => AppLayout.isTelevision(context)
      ? SingleChildScrollView(
          padding: padding,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: children,
          ),
        )
      : ListView(padding: padding, children: children);
}
