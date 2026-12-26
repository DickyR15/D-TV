import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'local_store.dart';
import 'playback_preferences.dart';
import 'player_shortcuts.dart';
import 'ui_effects.dart';
import 'widgets.dart';

/// 設定 > 控制: customisable desktop player keyboard shortcuts.
///
/// Replaces the old read-only shortcut list that used to sit in the
/// playback settings. Each action has two key slots; tapping a row
/// opens a recording dialog. Bindings persist inside
/// [PlaybackPreferences] and are read live by the player, while Escape,
/// the media keys and television remote operation stay fixed.
class ControlSettingsScreen extends StatelessWidget {
  const ControlSettingsScreen({super.key, required this.store});

  final LocalStore store;

  Future<void> _save(
    BuildContext context, {
    bool? enabled,
    PlayerShortcutBindings? bindings,
  }) => saveUserChange(
    context,
    () => store.setPlaybackPreferences(
      store.playbackPreferences.copyWith(
        keyboardShortcutsEnabled: enabled,
        shortcutBindings: bindings,
      ),
    ),
  );

  Future<void> _editAction(
    BuildContext context,
    PlayerShortcutAction action,
    PlayerShortcutBindings bindings,
  ) async {
    final edited = await showDialog<PlayerShortcutBindings>(
      context: context,
      builder: (_) =>
          _ShortcutBindingDialog(action: action, bindings: bindings),
    );
    if (edited == null || !context.mounted) return;
    await _save(context, bindings: edited);
  }

  Future<void> _restoreAll(BuildContext context) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => GlassSurface(
        child: AlertDialog(
          title: const Text('恢復預設鍵位？'),
          content: const Text('所有播放快捷鍵將回到預設鍵位，自定義的綁定會被移除。'),
          actions: [
            TextButton(
              onPressed: () => Navigator.of(dialogContext).pop(false),
              child: const Text('取消'),
            ),
            FilledButton(
              key: const ValueKey('control-restore-all-confirm'),
              onPressed: () => Navigator.of(dialogContext).pop(true),
              child: const Text('恢復預設'),
            ),
          ],
        ),
      ),
    );
    if (confirmed != true || !context.mounted) return;
    await _save(context, bindings: PlayerShortcutBindings.defaults);
  }

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: store,
    builder: (context, _) {
      final preferences = store.playbackPreferences;
      final bindings = preferences.effectiveShortcutBindings;
      return Scaffold(
        appBar: AppBar(title: const Text('控制')),
        body: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 760),
            child: ListView(
              padding: const EdgeInsets.all(20),
              children: [
                SwitchListTile(
                  key: const ValueKey('control-shortcuts-enabled'),
                  contentPadding: EdgeInsets.zero,
                  title: const Text('鍵盤快捷鍵'),
                  subtitle: const Text(
                    '播放中可用鍵盤控制播放；關閉後不響應下列快捷鍵。電視遙控器操作不受影響。',
                  ),
                  value: preferences.keyboardShortcutsEnabled,
                  onChanged: (value) =>
                      unawaited(_save(context, enabled: value)),
                ),
                const Divider(height: 24),
                for (final action in PlayerShortcutAction.values)
                  ListTile(
                    key: ValueKey('control-action-${action.name}'),
                    contentPadding: EdgeInsets.zero,
                    title: Text(playerShortcutActionLabel(action)),
                    subtitle: action == PlayerShortcutAction.seekForward
                        ? const Text('按住暫時 2 倍速，鬆開恢復')
                        : null,
                    trailing: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Text(
                          _bindingsLabel(bindings, action),
                          style: Theme.of(context).textTheme.bodyMedium
                              ?.copyWith(
                                color: Theme.of(
                                  context,
                                ).colorScheme.onSurfaceVariant,
                              ),
                        ),
                        const SizedBox(width: 4),
                        const Icon(Icons.chevron_right_rounded),
                      ],
                    ),
                    onTap: () =>
                        unawaited(_editAction(context, action, bindings)),
                  ),
                const SizedBox(height: 16),
                const Text(
                  'Esc 固定用於關閉選單、退出全螢幕或返回，媒體鍵固定用於系統播放控制，'
                  '兩者都無法改綁；電視遙控器操作不受此設定影響。',
                ),
                const SizedBox(height: 16),
                Align(
                  alignment: Alignment.centerLeft,
                  child: OutlinedButton.icon(
                    key: const ValueKey('control-restore-all'),
                    onPressed: bindings.isDefault
                        ? null
                        : () => unawaited(_restoreAll(context)),
                    icon: const Icon(Icons.restart_alt_rounded),
                    label: const Text('恢復預設鍵位'),
                  ),
                ),
              ],
            ),
          ),
        ),
      );
    },
  );

  static String _bindingsLabel(
    PlayerShortcutBindings bindings,
    PlayerShortcutAction action,
  ) {
    final labels = [
      for (final binding in bindings.slotsFor(action))
        if (binding != null) binding.label,
    ];
    return labels.isEmpty ? '未綁定' : labels.join('、');
  }
}

class _ShortcutBindingDialog extends StatefulWidget {
  const _ShortcutBindingDialog({required this.action, required this.bindings});

  final PlayerShortcutAction action;
  final PlayerShortcutBindings bindings;

  @override
  State<_ShortcutBindingDialog> createState() => _ShortcutBindingDialogState();
}

class _ShortcutBindingDialogState extends State<_ShortcutBindingDialog> {
  late PlayerShortcutBindings _bindings = widget.bindings;
  late int _slot = _firstEmptySlot(widget.bindings);
  String? _message;
  bool _messageIsError = false;
  ({PlayerKeyBinding binding, PlayerShortcutAction owner})? _conflict;
  String _heldModifiers = '';

  int _firstEmptySlot(PlayerShortcutBindings bindings) {
    final slots = bindings.slotsFor(widget.action);
    for (var i = 0; i < slots.length; i++) {
      if (slots[i] == null) return i;
    }
    return 0;
  }

  bool get _dirty => _bindings != widget.bindings;

  @override
  void initState() {
    super.initState();
    HardwareKeyboard.instance.addHandler(_recordKey);
  }

  @override
  void dispose() {
    HardwareKeyboard.instance.removeHandler(_recordKey);
    super.dispose();
  }

  /// Recording consumes every key while the dialog is open so a press
  /// can never activate a button behind it. Escape cancels, Enter saves.
  bool _recordKey(KeyEvent event) {
    if (!mounted) return false;
    final hardware = HardwareKeyboard.instance;
    final modifiers = [
      if (hardware.isControlPressed) 'Ctrl',
      if (hardware.isAltPressed) 'Alt',
      if (hardware.isShiftPressed) 'Shift',
      if (hardware.isMetaPressed) 'Meta',
    ].join(' + ');
    if (modifiers != _heldModifiers) {
      setState(() => _heldModifiers = modifiers);
    }
    if (event is! KeyDownEvent) return true;
    final key = event.logicalKey;
    if (key == LogicalKeyboardKey.escape) {
      Navigator.of(context).pop();
      return true;
    }
    if (key == LogicalKeyboardKey.enter ||
        key == LogicalKeyboardKey.numpadEnter) {
      if (_dirty && _conflict == null) Navigator.of(context).pop(_bindings);
      return true;
    }
    if (playerKeyIsModifier(key)) return true;
    final binding = PlayerKeyBinding.of(
      key,
      control: hardware.isControlPressed,
      alt: hardware.isAltPressed,
      shift: hardware.isShiftPressed,
      meta: hardware.isMetaPressed,
    );
    final reserved = playerShortcutReservedReason(binding);
    if (reserved != null) {
      setState(() {
        _conflict = null;
        _message = reserved;
        _messageIsError = true;
      });
      return true;
    }
    final owner = _bindings.ownerOf(binding);
    if (owner != null && owner.action == widget.action) {
      setState(() {
        _conflict = null;
        _message = owner.slot == _slot
            ? '「${binding.label}」已是目前鍵位。'
            : '「${binding.label}」已綁定於本動作的鍵位 ${owner.slot + 1}。';
        _messageIsError = true;
      });
      return true;
    }
    if (owner != null) {
      setState(() {
        _conflict = (binding: binding, owner: owner.action);
        _message = null;
      });
      return true;
    }
    _apply(binding);
    return true;
  }

  void _apply(PlayerKeyBinding binding) {
    setState(() {
      _bindings = _bindings.assign(widget.action, _slot, binding);
      _conflict = null;
      _message = '已錄入「${binding.label}」，按「儲存」後套用。';
      _messageIsError = false;
    });
  }

  void _clearSlot(int slot) {
    setState(() {
      _slot = slot;
      _bindings = _bindings.assign(widget.action, slot, null);
      _conflict = null;
      _message = '已清除鍵位 ${slot + 1}，按「儲存」後套用。';
      _messageIsError = false;
    });
  }

  void _restoreAction() {
    setState(() {
      _bindings = _bindings.restoreAction(widget.action);
      _conflict = null;
      _message = '已恢復本動作的預設鍵位，按「儲存」後套用。';
      _messageIsError = false;
    });
  }

  Widget _slotCard(int slot) {
    final binding = _bindings.bindingFor(widget.action, slot);
    final selected = slot == _slot;
    final colors = Theme.of(context).colorScheme;
    return Expanded(
      child: InkWell(
        key: ValueKey('control-slot-$slot'),
        borderRadius: BorderRadius.circular(12),
        onTap: () => setState(() {
          _slot = slot;
          _conflict = null;
          _message = null;
        }),
        child: Container(
          padding: const EdgeInsets.fromLTRB(14, 10, 6, 12),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(12),
            border: Border.all(
              color: selected ? colors.primary : colors.outlineVariant,
              width: selected ? 2 : 1,
            ),
            color: selected
                ? colors.primaryContainer.withValues(alpha: 0.35)
                : null,
          ),
          child: Row(
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      '鍵位 ${slot + 1}',
                      style: Theme.of(context).textTheme.bodySmall,
                    ),
                    const SizedBox(height: 2),
                    Text(
                      binding?.label ?? '未綁定',
                      style: Theme.of(context).textTheme.titleMedium,
                    ),
                  ],
                ),
              ),
              if (binding != null)
                IconButton(
                  key: ValueKey('control-slot-$slot-clear'),
                  tooltip: '清除鍵位 ${slot + 1}',
                  icon: const Icon(Icons.close_rounded, size: 18),
                  onPressed: () => _clearSlot(slot),
                ),
            ],
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final label = playerShortcutActionLabel(widget.action);
    final colors = Theme.of(context).colorScheme;
    final conflict = _conflict;
    return GlassSurface(
      child: AlertDialog(
        title: Text('設定$label'),
        content: SizedBox(
          width: 520,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              const Text(
                '選擇鍵位後，在下方錄入區域按下按鍵，支援 Ctrl／Alt／Shift／Meta 組合鍵。',
              ),
              const SizedBox(height: 16),
              Row(
                children: [
                  _slotCard(0),
                  const SizedBox(width: 12),
                  _slotCard(1),
                ],
              ),
              const SizedBox(height: 12),
              Container(
                padding: const EdgeInsets.symmetric(
                  horizontal: 14,
                  vertical: 16,
                ),
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(12),
                  border: Border.all(color: colors.outlineVariant),
                ),
                child: Text(
                  _heldModifiers.isEmpty
                      ? '正在錄入鍵位 ${_slot + 1}：請按下按鍵…（Esc 取消）'
                      : '正在錄入鍵位 ${_slot + 1}：$_heldModifiers + …',
                ),
              ),
              if (conflict != null) ...[
                const SizedBox(height: 12),
                Text(
                  '「${conflict.binding.label}」已用於'
                  '「${playerShortcutActionLabel(conflict.owner)}」，'
                  '要改綁到「$label」嗎？改綁後原動作將移除此鍵位。',
                  key: const ValueKey('control-conflict-message'),
                  style: TextStyle(color: colors.error),
                ),
                const SizedBox(height: 8),
                Row(
                  mainAxisAlignment: MainAxisAlignment.end,
                  children: [
                    TextButton(
                      onPressed: () => setState(() => _conflict = null),
                      child: const Text('取消'),
                    ),
                    FilledButton(
                      key: const ValueKey('control-conflict-rebind'),
                      onPressed: () => _apply(conflict.binding),
                      child: const Text('改綁'),
                    ),
                  ],
                ),
              ] else if (_message != null) ...[
                const SizedBox(height: 12),
                Text(
                  _message!,
                  key: const ValueKey('control-binding-message'),
                  style: TextStyle(
                    color: _messageIsError ? colors.error : null,
                  ),
                ),
              ],
            ],
          ),
        ),
        actions: [
          TextButton(
            key: const ValueKey('control-restore-action'),
            onPressed: _restoreAction,
            child: const Text('恢復預設'),
          ),
          TextButton(
            onPressed: () => Navigator.of(context).pop(),
            child: const Text('取消'),
          ),
          FilledButton(
            key: const ValueKey('control-save'),
            onPressed: _dirty && _conflict == null
                ? () => Navigator.of(context).pop(_bindings)
                : null,
            child: const Text('儲存'),
          ),
        ],
      ),
    );
  }
}
