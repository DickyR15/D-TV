import 'dart:async';

import 'package:flutter/services.dart';

import 'package:flutter/material.dart';

import 'app_layout.dart';
import 'local_store.dart';
import 'models.dart';
import 'profiles_screen.dart';
import 'ui_localization.dart';

String sourceManagementErrorMessage(Object error) => uiTraditional(
  error.toString().replaceFirst(
    RegExp(r'^(?:Bad state:\s*)+', caseSensitive: false),
    '',
  ),
);

class SourceManagementScreen extends StatefulWidget {
  const SourceManagementScreen({
    super.key,
    required this.store,
    this.updateSourceEnabled,
  });

  final LocalStore store;
  final Future<void> Function(String sourceId, bool enabled)?
  updateSourceEnabled;

  @override
  State<SourceManagementScreen> createState() => _SourceManagementScreenState();
}

class _SourceManagementScreenState extends State<SourceManagementScreen> {
  final _password = TextEditingController();
  final _firstGeneralFocus = FocusNode(
    debugLabel: 'source-management-first-general-source',
  );
  final _setupPasswordFocus = FocusNode(
    debugLabel: 'source-management-setup-password',
  );
  final _passwordFocus = FocusNode(debugLabel: 'source-management-password');
  final _unlockButtonFocus = FocusNode(
    debugLabel: 'source-management-unlock-button',
  );
  final Map<String, FocusNode> _generalFocusNodes = <String, FocusNode>{};
  final Map<String, FocusNode> _advancedFocusNodes = <String, FocusNode>{};
  // Batch-action and lock buttons own explicit nodes so the TV
  // focus chain below can route through them by identity instead
  // of geometric traversal, which skipped rows/buttons whose
  // targets sat outside the built viewport (Chen 2027-01-01).
  final _generalEnableAllFocus = FocusNode(
    debugLabel: 'source-general-enable-all',
  );
  final _generalDisableAllFocus = FocusNode(
    debugLabel: 'source-general-disable-all',
  );
  final _generalRestoreFocus = FocusNode(
    debugLabel: 'source-general-restore-order',
  );
  final _advancedEnableAllFocus = FocusNode(
    debugLabel: 'source-advanced-enable-all',
  );
  final _advancedDisableAllFocus = FocusNode(
    debugLabel: 'source-advanced-disable-all',
  );
  final _advancedRestoreFocus = FocusNode(
    debugLabel: 'source-advanced-restore-order',
  );
  final _lockFocus = FocusNode(debugLabel: 'source-lock-advanced');
  Timer? _tvReorderHoldTimer;
  String? _tvPendingReorderSourceId;
  String? _tvSelectedReorderSourceId;
  bool _unlocked = false;
  bool _busy = false;
  bool _ordering = false;
  List<String>? _pendingAdvancedOrder;
  List<String>? _pendingGeneralOrder;
  bool _initialFocusScheduled = false;
  final Set<String> _busySourceIds = <String>{};
  // Optimistic switch values: the thumb reacts on tap while the
  // serialized store commit (snapshot write) runs in the background.
  // A per-source sequence keeps a stale completion from clearing a
  // newer pending value when toggled rapidly.
  final Map<String, bool> _pendingSwitchValues = <String, bool>{};
  final Map<String, int> _switchSequences = <String, int>{};

  bool _switchValue(SourceSite source) =>
      _pendingSwitchValues[source.id] ?? widget.store.sourceEnabled(source.id);
  String? _error;

  void _onFocusChanged() {
    if (mounted) setState(() {});
  }

  @override
  void initState() {
    super.initState();
    _firstGeneralFocus.addListener(_onFocusChanged);
    _setupPasswordFocus.addListener(_onFocusChanged);
    _passwordFocus.addListener(_onFocusChanged);
    _unlockButtonFocus.addListener(_onFocusChanged);
  }

  FocusNode _generalSourceFocus(String sourceId) {
    // The first visible general source (user order) owns the
    // initial-focus node, not the registry's first entry.
    if (sourceId == _visibleGeneralSources.firstOrNull?.id)
      return _firstGeneralFocus;
    return _generalFocusNodes.putIfAbsent(sourceId, () {
      final node = FocusNode(debugLabel: 'source-general-$sourceId');
      node.addListener(_onFocusChanged);
      return node;
    });
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_initialFocusScheduled || !AppLayout.isTelevision(context)) return;
    _initialFocusScheduled = true;
    if (widget.store.locked || !widget.store.profile.admin) return;
    // Android TV default focus is the topmost first source
    // (Chen 2026-12-28), never the password gate below the
    // general list; the gate is reached by scrolling down.
    final target = _visibleGeneralSources.isNotEmpty
        ? _firstGeneralFocus
        : widget.store.administratorPasswordConfigured
        ? _passwordFocus
        : _setupPasswordFocus;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && target.context != null && target.canRequestFocus) {
        target.requestFocus();
      }
    });
  }

  @override
  void dispose() {
    widget.store.lockAdvancedSources();
    _password.dispose();
    _firstGeneralFocus.dispose();
    _setupPasswordFocus.dispose();
    _passwordFocus.dispose();
    _unlockButtonFocus.dispose();
    for (final node in _generalFocusNodes.values) {
      node.dispose();
    }
    _tvReorderHoldTimer?.cancel();
    for (final node in _advancedFocusNodes.values) {
      node.dispose();
    }
    _generalEnableAllFocus.dispose();
    _generalDisableAllFocus.dispose();
    _generalRestoreFocus.dispose();
    _advancedEnableAllFocus.dispose();
    _advancedDisableAllFocus.dispose();
    _advancedRestoreFocus.dispose();
    _lockFocus.dispose();
    super.dispose();
  }

  Future<void> _unlock() async {
    if (_busy) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await widget.store.unlockAdvancedSources(_password.text);
      if (!mounted) return;
      setState(() {
        _unlocked = true;
        _password.clear();
      });
      final firstAdvanced = _visibleAdvancedSourceIds.firstOrNull;
      if (firstAdvanced != null) {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          final node = _advancedSourceFocus(firstAdvanced);
          if (mounted && node.context != null && node.canRequestFocus) {
            node.requestFocus();
          }
        });
      }
    } catch (error) {
      if (mounted) setState(() => _error = sourceManagementErrorMessage(error));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _setupPassword() async {
    final admin = widget.store.profiles.firstWhere((profile) => profile.admin);
    await Navigator.push<void>(
      context,
      MaterialPageRoute<void>(
        builder: (_) => ProfileEditor(store: widget.store, profile: admin),
      ),
    );
    if (mounted) {
      setState(() => _error = null);
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted &&
            _passwordFocus.context != null &&
            _passwordFocus.canRequestFocus) {
          _passwordFocus.requestFocus();
        }
      });
    }
  }

  Future<void> _toggle(SourceSite source, bool enabled) async {
    if (_busy) return;
    final sequence = (_switchSequences[source.id] ?? 0) + 1;
    _switchSequences[source.id] = sequence;
    // React immediately; persistence happens in the background.
    setState(() {
      _pendingSwitchValues[source.id] = enabled;
      _busySourceIds.add(source.id);
      _error = null;
    });
    try {
      final update =
          widget.updateSourceEnabled ?? widget.store.setSourceEnabled;
      await update(source.id, enabled);
    } catch (error) {
      if (mounted && _switchSequences[source.id] == sequence) {
        setState(() {
          _pendingSwitchValues.remove(source.id);
          _error = sourceManagementErrorMessage(error);
        });
      }
    } finally {
      if (mounted && _switchSequences[source.id] == sequence) {
        setState(() {
          _pendingSwitchValues.remove(source.id);
          _busySourceIds.remove(source.id);
        });
      }
    }
  }

  /// Item 4 batch toggle over the whole section list,
  /// one store commit; optimistic thumbs like [_toggle].
  Future<void> _batchToggle(List<SourceSite> sources, bool enabled) async {
    if (_busy || sources.isEmpty) return;
    setState(() {
      for (final source in sources) {
        _pendingSwitchValues[source.id] = enabled;
        _busySourceIds.add(source.id);
      }
      _error = null;
    });
    try {
      await widget.store.setSourcesEnabled({
        for (final source in sources) source.id: enabled,
      });
    } catch (error) {
      if (mounted) {
        setState(() => _error = sourceManagementErrorMessage(error));
      }
    } finally {
      if (mounted) {
        setState(() {
          for (final source in sources) {
            _pendingSwitchValues.remove(source.id);
            _busySourceIds.remove(source.id);
          }
        });
      }
    }
  }

  Future<void> _restoreDefaultOrder({required bool advanced}) async {
    final accepted = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('恢復預設排序？'),
        content: Text(
          advanced
              ? '進階站源會回到預設排序（數字→小寫英文→大寫英文→繁中），開關狀態不變。'
              : '一般站源會回到預設排序（數字→小寫英文→大寫英文→繁中），開關狀態不變。',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('取消'),
          ),
          FilledButton(
            autofocus: AppLayout.isTelevision(context),
            onPressed: () => Navigator.pop(context, true),
            child: const Text('恢復'),
          ),
        ],
      ),
    );
    if (accepted != true || !mounted) return;
    if (advanced) {
      final available = SourceSite.restrictedValues.where(
        (site) => SourceSite.isAvailable(site.id),
      );
      await _saveAdvancedOrder([
        for (final site in sortedByDefaultSourceOrder(available)) site.id,
      ]);
    } else {
      final available = SourceSite.primaryValues.where(
        (site) => SourceSite.isAvailable(site.id),
      );
      await _saveGeneralOrder([
        for (final site in sortedByDefaultSourceOrder(available)) site.id,
      ]);
    }
  }

  Widget _sectionActions(List<SourceSite> sources, {required bool advanced}) {
    return Wrap(
      spacing: 8,
      runSpacing: 4,
      children: [
        TextButton.icon(
          key: ValueKey(
            advanced ? 'advanced-enable-all' : 'general-enable-all',
          ),
          focusNode: advanced
              ? _advancedEnableAllFocus
              : _generalEnableAllFocus,
          onPressed: _busy || sources.isEmpty
              ? null
              : () => _batchToggle(sources, true),
          icon: const Icon(Icons.done_all_rounded),
          label: const Text('全部開啟'),
        ),
        TextButton.icon(
          key: ValueKey(
            advanced ? 'advanced-disable-all' : 'general-disable-all',
          ),
          focusNode: advanced
              ? _advancedDisableAllFocus
              : _generalDisableAllFocus,
          onPressed: _busy || sources.isEmpty
              ? null
              : () => _batchToggle(sources, false),
          icon: const Icon(Icons.block_rounded),
          label: const Text('全部關閉'),
        ),
        TextButton.icon(
          key: ValueKey(
            advanced ? 'advanced-restore-order' : 'general-restore-order',
          ),
          focusNode: advanced ? _advancedRestoreFocus : _generalRestoreFocus,
          onPressed: _busy || _ordering
              ? null
              : () => _restoreDefaultOrder(advanced: advanced),
          icon: const Icon(Icons.restart_alt_rounded),
          label: const Text('恢復預設排序'),
        ),
      ],
    );
  }

  List<String> get _visibleAdvancedSourceIds =>
      (_pendingAdvancedOrder ?? widget.store.advancedSourceOrder)
          .where(SourceSite.isAvailable)
          .toList();

  Future<void> _saveAdvancedOrder(List<String> order) async {
    if (_busy || _ordering || !widget.store.advancedSourcesUnlocked) return;
    setState(() {
      _ordering = true;
      _pendingAdvancedOrder = List<String>.of(order);
      _error = null;
    });
    try {
      await widget.store.setAdvancedSourceOrder(order);
    } catch (error) {
      if (mounted) setState(() => _error = sourceManagementErrorMessage(error));
    } finally {
      if (mounted) {
        setState(() {
          _ordering = false;
          _pendingAdvancedOrder = null;
        });
      }
    }
  }

  void _reorderAdvanced(int oldIndex, int newIndex) {
    if (_ordering || oldIndex == newIndex) return;
    final order = _visibleAdvancedSourceIds;
    if (oldIndex < 0 || oldIndex >= order.length) return;
    if (newIndex > oldIndex) newIndex--;
    final target = newIndex.clamp(0, order.length - 1).toInt();
    if (target == oldIndex) return;
    final moved = order.removeAt(oldIndex);
    order.insert(target, moved);
    _saveAdvancedOrder(order);
  }

  void _moveAdvancedSource(int index, int delta) {
    if (_ordering) return;
    final order = _visibleAdvancedSourceIds;
    final target = index + delta;
    if (index < 0 ||
        index >= order.length ||
        target < 0 ||
        target >= order.length) {
      return;
    }
    final moved = order.removeAt(index);
    order.insert(target, moved);
    _saveAdvancedOrder(order);
  }

  /// General sources follow the per-profile switcher-sheet order so
  /// reordering here and in the sheet stay consistent.
  List<SourceSite> get _visibleGeneralSources {
    final pending = _pendingGeneralOrder;
    if (pending != null) {
      return [for (final id in pending) SourceSite.byId(id)];
    }
    final generalIds = SourceSite.primaryValues
        .where((site) => SourceSite.isAvailable(site.id))
        .map((site) => site.id)
        .toSet();
    return [
      for (final id in widget.store.sourceOrder)
        if (generalIds.contains(id)) SourceSite.byId(id),
    ];
  }

  Future<void> _saveGeneralOrder(List<String> generalOrder) async {
    setState(() {
      _pendingGeneralOrder = List<String>.of(generalOrder);
      _error = null;
    });
    // Merge back into the full per-profile order, keeping advanced
    // sources in their existing slots.
    final generalIds = generalOrder.toSet();
    var next = 0;
    final merged = [
      for (final id in widget.store.sourceOrder)
        if (generalIds.contains(id)) generalOrder[next++] else id,
    ];
    try {
      await widget.store.setSourceOrder(merged);
    } catch (error) {
      if (mounted) {
        setState(() => _error = sourceManagementErrorMessage(error));
      }
    } finally {
      if (mounted) setState(() => _pendingGeneralOrder = null);
    }
  }

  void _reorderGeneral(int oldIndex, int newIndex) {
    final order = _visibleGeneralSources.map((site) => site.id).toList();
    if (oldIndex < 0 || oldIndex >= order.length) return;
    if (newIndex > oldIndex) newIndex--;
    final target = newIndex.clamp(0, order.length - 1).toInt();
    if (target == oldIndex) return;
    final moved = order.removeAt(oldIndex);
    order.insert(target, moved);
    unawaited(_saveGeneralOrder(order));
  }

  void _moveGeneralSource(int index, int delta) {
    final order = _visibleGeneralSources.map((site) => site.id).toList();
    final target = index + delta;
    if (index < 0 ||
        index >= order.length ||
        target < 0 ||
        target >= order.length) {
      return;
    }
    final moved = order.removeAt(index);
    order.insert(target, moved);
    unawaited(_saveGeneralOrder(order));
  }

  FocusNode _advancedSourceFocus(String sourceId) =>
      _advancedFocusNodes.putIfAbsent(sourceId, () {
        final node = FocusNode(debugLabel: 'source-management-$sourceId');
        node.addListener(_onFocusChanged);
        return node;
      });

  bool _isTvConfirmKey(LogicalKeyboardKey key) => {
    LogicalKeyboardKey.select,
    LogicalKeyboardKey.enter,
    LogicalKeyboardKey.numpadEnter,
    LogicalKeyboardKey.gameButtonA,
  }.contains(key);

  KeyEventResult _advancedSourceKey(
    SourceSite source,
    int index,
    KeyEvent event,
  ) {
    if (!AppLayout.isTelevision(context)) return KeyEventResult.ignored;
    final key = event.logicalKey;
    final selectedId = _tvSelectedReorderSourceId;
    if (selectedId != null) {
      if ((key == LogicalKeyboardKey.escape ||
              key == LogicalKeyboardKey.goBack) &&
          event is KeyDownEvent) {
        setState(() => _tvSelectedReorderSourceId = null);
        return KeyEventResult.handled;
      }
      if (_isTvConfirmKey(key) && event is KeyDownEvent) {
        setState(() => _tvSelectedReorderSourceId = null);
        return KeyEventResult.handled;
      }
      if ((key == LogicalKeyboardKey.arrowUp ||
              key == LogicalKeyboardKey.arrowDown) &&
          (event is KeyDownEvent || event is KeyRepeatEvent)) {
        if (selectedId == source.id) {
          _moveAdvancedSource(
            index,
            key == LogicalKeyboardKey.arrowUp ? -1 : 1,
          );
        }
        return KeyEventResult.handled;
      }
      if (_isTvConfirmKey(key) && event is KeyRepeatEvent) {
        return KeyEventResult.handled;
      }
      return KeyEventResult.ignored;
    }

    // Up/down routing between sections is owned by the explicit
    // focus chain (_chainKey); no per-row bridges here.
    if (!_isTvConfirmKey(key)) return KeyEventResult.ignored;
    if (event is KeyDownEvent) {
      if (_busy || _ordering) {
        return KeyEventResult.handled;
      }
      _tvReorderHoldTimer?.cancel();
      _tvPendingReorderSourceId = source.id;
      _tvReorderHoldTimer = Timer(const Duration(milliseconds: 500), () {
        if (!mounted || _tvPendingReorderSourceId != source.id) return;
        _tvPendingReorderSourceId = null;
        setState(() => _tvSelectedReorderSourceId = source.id);
      });
      return KeyEventResult.handled;
    }
    if (event is KeyRepeatEvent) return KeyEventResult.handled;
    if (event is KeyUpEvent) {
      final wasShortPress = _tvPendingReorderSourceId == source.id;
      _tvPendingReorderSourceId = null;
      _tvReorderHoldTimer?.cancel();
      if (wasShortPress && _advancedSourceFocus(source.id).hasFocus) {
        unawaited(_toggle(source, !_switchValue(source)));
      }
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  KeyEventResult _generalSourceKey(
    SourceSite source,
    int index,
    KeyEvent event,
  ) {
    if (!AppLayout.isTelevision(context)) return KeyEventResult.ignored;
    final key = event.logicalKey;
    final selectedId = _tvSelectedReorderSourceId;
    if (selectedId != null) {
      if ((key == LogicalKeyboardKey.escape ||
              key == LogicalKeyboardKey.goBack) &&
          event is KeyDownEvent) {
        setState(() => _tvSelectedReorderSourceId = null);
        return KeyEventResult.handled;
      }
      if (_isTvConfirmKey(key) && event is KeyDownEvent) {
        setState(() => _tvSelectedReorderSourceId = null);
        return KeyEventResult.handled;
      }
      if ((key == LogicalKeyboardKey.arrowUp ||
              key == LogicalKeyboardKey.arrowDown) &&
          (event is KeyDownEvent || event is KeyRepeatEvent)) {
        if (selectedId == source.id) {
          _moveGeneralSource(index, key == LogicalKeyboardKey.arrowUp ? -1 : 1);
        }
        return KeyEventResult.handled;
      }
      return KeyEventResult.ignored;
    }
    if (!_isTvConfirmKey(key)) return KeyEventResult.ignored;
    if (event is KeyDownEvent) {
      _tvReorderHoldTimer?.cancel();
      _tvPendingReorderSourceId = source.id;
      _tvReorderHoldTimer = Timer(const Duration(milliseconds: 500), () {
        if (!mounted || _tvPendingReorderSourceId != source.id) return;
        _tvPendingReorderSourceId = null;
        setState(() => _tvSelectedReorderSourceId = source.id);
      });
      return KeyEventResult.handled;
    }
    if (event is KeyRepeatEvent) return KeyEventResult.handled;
    if (event is KeyUpEvent) {
      final wasShortPress = _tvPendingReorderSourceId == source.id;
      _tvPendingReorderSourceId = null;
      _tvReorderHoldTimer?.cancel();
      if (wasShortPress) {
        unawaited(_toggle(source, !_switchValue(source)));
      }
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  Widget _advancedSourceTile(SourceSite source, {required int index}) {
    final isTelevision = AppLayout.isTelevision(context);
    final selectedForReorder = _tvSelectedReorderSourceId == source.id;
    final rowFocus = isTelevision ? _advancedSourceFocus(source.id) : null;
    final hasFocus = isTelevision && rowFocus!.hasFocus;
    final colors = Theme.of(context).colorScheme;
    final enabled = _switchValue(source);
    final subtitle = selectedForReorder
        ? '已選取排序：使用遙控器方向鍵移動，按確認完成'
        : hasFocus
        ? '目前焦點：${uiTraditional(source.name)}｜按確認切換，長按可排序'
        : _sourceDescription(source);
    return ReorderableDelayedDragStartListener(
      key: ValueKey('reorderable-source-${source.id}'),
      index: index,
      child: Focus(
        key: ValueKey('source-row-focus-${source.id}'),
        focusNode: rowFocus,
        onKeyEvent: (node, event) => _advancedSourceKey(source, index, event),
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 140),
          decoration: BoxDecoration(
            border: selectedForReorder
                ? Border.all(color: colors.primary, width: 2.5)
                : hasFocus
                ? Border.all(color: colors.primary, width: 1.8)
                : null,
            color: hasFocus ? colors.primary.withValues(alpha: 0.08) : null,
            borderRadius: BorderRadius.circular(12),
          ),
          child: Material(
            type: MaterialType.transparency,
            child: ListTile(
            contentPadding: const EdgeInsets.symmetric(horizontal: 8),
            title: Text(uiTraditional(source.name)),
            subtitle: Wrap(
              spacing: 8,
              runSpacing: 4,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                Container(
                  key: ValueKey('restricted-badge-${source.id}'),
                  padding: const EdgeInsets.symmetric(
                    horizontal: 7,
                    vertical: 3,
                  ),
                  decoration: BoxDecoration(
                    color: Colors.red.shade700,
                    borderRadius: BorderRadius.circular(6),
                  ),
                  child: Text(
                    source.contentKind == SourceContentKind.restrictedShortDrama
                        ? '限制級短劇'
                        : '限制級',
                    style: Theme.of(context).textTheme.labelSmall?.copyWith(
                      color: Colors.white,
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                ),
                Text(subtitle),
              ],
            ),
            // One remote stop per row: the row itself. The switch
            // is excluded from traversal on TV so up/down moves
            // row to row instead of alternating row/switch stops.
            trailing: isTelevision
                ? ExcludeFocus(
                    child: Switch(
                      key: ValueKey('source-switch-${source.id}'),
                      value: enabled,
                      onChanged: _busy || _ordering
                          ? null
                          : (value) => _toggle(source, value),
                    ),
                  )
                : Switch(
                    key: ValueKey('source-switch-${source.id}'),
                    value: enabled,
                    onChanged: _busy || _ordering
                        ? null
                        : (value) => _toggle(source, value),
                  ),
            ),
          ),
        ),
      ),
    );
  }

  void _lock() {
    widget.store.lockAdvancedSources();
    _password.clear();
    setState(() {
      _unlocked = false;
      _error = null;
    });
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted &&
          _passwordFocus.context != null &&
          _passwordFocus.canRequestFocus) {
        _passwordFocus.requestFocus();
      }
    });
  }

  Widget _sourceTile(
    SourceSite source, {
    required int index,
    FocusNode? focusNode,
  }) {
    final selectedForReorder = _tvSelectedReorderSourceId == source.id;
    return ReorderableDelayedDragStartListener(
      key: ValueKey('reorderable-general-source-${source.id}'),
      index: index,
      child: Focus(
        canRequestFocus: false,
        onKeyEvent: (node, event) => _generalSourceKey(source, index, event),
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 140),
          margin: const EdgeInsets.symmetric(vertical: 2),
          padding: const EdgeInsets.symmetric(horizontal: 6),
          decoration: BoxDecoration(
            color: focusNode?.hasFocus == true
                ? Theme.of(context).colorScheme.primary.withValues(alpha: 0.08)
                : null,
            border: focusNode?.hasFocus == true
                ? Border.all(
                    color: Theme.of(context).colorScheme.primary,
                    width: 1.8,
                  )
                : null,
            borderRadius: BorderRadius.circular(10),
          ),
          child: Material(
            type: MaterialType.transparency,
            child: SwitchListTile(
            key: ValueKey('source-switch-${source.id}'),
            focusNode: focusNode,
            contentPadding: EdgeInsets.zero,
            title: Text(uiTraditional(source.name)),
            value: _switchValue(source),
            onChanged: _busy ? null : (value) => _toggle(source, value),
            subtitle: selectedForReorder
                ? const Text('已選取排序：使用遙控器方向鍵移動，按確認完成')
                : Text(_sourceDescription(source)),
            ),
          ),
        ),
      ),
    );
  }

  // Bundled general sources already carry Traditional descriptions whose
  // 動漫 wording must not be converted back to 動畫.
  String _sourceDescription(SourceSite source) {
    const raw = {
      'duoduo',
      'kkys',
      'fourkvm',
      'xykk',
      'nunuyy',
      'ppnix',
      'gimyai',
      'maple',
    };
    return raw.contains(source.id)
        ? source.description
        : uiTraditional(source.description);
  }

  Widget _passwordGate() {
    if (!widget.store.administratorPasswordConfigured) {
      return Card(
        child: Padding(
          padding: const EdgeInsets.all(16),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              const Text('尚未設定管理員密碼'),
              const SizedBox(height: 6),
              const Text('請先設定管理員密碼，才能繼續管理站源。'),
              const SizedBox(height: 12),
              OutlinedButton.icon(
                key: const ValueKey('configure-admin-source-password'),
                focusNode: _setupPasswordFocus,
                onPressed: _busy ? null : _setupPassword,
                icon: const Icon(Icons.admin_panel_settings_outlined),
                label: const Text('設定管理員密碼'),
              ),
            ],
          ),
        ),
      );
    }
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: FocusTraversalGroup(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              const Text('管理功能已上鎖'),
              const SizedBox(height: 6),
              const Text('請輸入管理員密碼以繼續。'),
              const SizedBox(height: 12),
              FocusTraversalOrder(
                order: const NumericFocusOrder(1),
                child: Shortcuts(
                  shortcuts: <ShortcutActivator, Intent>{
                    SingleActivator(LogicalKeyboardKey.arrowDown):
                        const NextFocusIntent(),
                    SingleActivator(LogicalKeyboardKey.arrowUp):
                        const PreviousFocusIntent(),
                  },
                  child: TextField(
                    key: const ValueKey('advanced-source-password'),
                    controller: _password,
                    focusNode: _passwordFocus,
                    enabled: !_busy,
                    obscureText: true,
                    textInputAction: TextInputAction.done,
                    onSubmitted: (_) => _unlock(),
                    decoration: const InputDecoration(
                      labelText: '管理員密碼',
                      border: OutlineInputBorder(),
                    ),
                  ),
                ),
              ),
              const SizedBox(height: 12),
              FocusTraversalOrder(
                order: const NumericFocusOrder(2),
                child: FilledButton.icon(
                  key: const ValueKey('unlock-advanced-sources'),
                  focusNode: _unlockButtonFocus,
                  onPressed: _busy ? null : _unlock,
                  icon: const Icon(Icons.lock_open_rounded),
                  label: Text(_busy ? '正在驗證…' : '解鎖'),
                ),
              ),
              const SizedBox(height: 8),
            ],
          ),
        ),
      ),
    );
  }


  /// Explicit TV focus chain for the whole page, as row groups:
  /// general batch buttons -> general rows -> advanced batch
  /// buttons (or the password gate while locked) -> advanced
  /// rows -> lock. Geometric traversal alone skipped general
  /// rows going down and could not climb back to the advanced
  /// batch buttons from the advanced rows, because targets
  /// outside the built viewport do not exist for traversal
  /// (Chen 2027-01-01). Up/down moves between groups (entering
  /// a batch group lands on its first button; left/right moves
  /// inside the batch row); reorder-selected mode keeps its
  /// own up/down handling in the row key handlers.
  List<List<FocusNode>> _focusGroups() {
    final general = _visibleGeneralSources;
    final groups = <List<FocusNode>>[
      [_generalEnableAllFocus, _generalDisableAllFocus, _generalRestoreFocus],
      // Each source row is its own group so up/down walks row by
      // row; only the batch-button rows group sideways stops.
      for (final source in general) [_generalSourceFocus(source.id)],
    ];
    final unlocked = _unlocked && widget.store.advancedSourcesUnlocked;
    if (unlocked) {
      groups.add([
        _advancedEnableAllFocus,
        _advancedDisableAllFocus,
        _advancedRestoreFocus,
      ]);
      for (final id in _visibleAdvancedSourceIds) {
        groups.add([_advancedSourceFocus(id)]);
      }
      groups.add([_lockFocus]);
    } else if (widget.store.administratorPasswordConfigured) {
      groups.add([_passwordFocus]);
      groups.add([_unlockButtonFocus]);
    } else {
      groups.add([_setupPasswordFocus]);
    }
    return groups.where((group) => group.isNotEmpty).toList();
  }

  void _requestChainFocus(FocusNode node) {
    node.requestFocus();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      final context = node.context;
      if (mounted && context != null && node.hasPrimaryFocus) {
        Scrollable.ensureVisible(
          context,
          alignment: 0.5,
          alignmentPolicy: ScrollPositionAlignmentPolicy.explicit,
        );
      }
    });
  }

  KeyEventResult _chainKey(FocusNode node, KeyEvent event) {
    if (!AppLayout.isTelevision(context)) return KeyEventResult.ignored;
    if (_tvSelectedReorderSourceId != null) return KeyEventResult.ignored;
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    final key = event.logicalKey;
    if (key != LogicalKeyboardKey.arrowUp &&
        key != LogicalKeyboardKey.arrowDown &&
        key != LogicalKeyboardKey.arrowLeft &&
        key != LogicalKeyboardKey.arrowRight) {
      return KeyEventResult.ignored;
    }
    final groups = _focusGroups();
    var groupIndex = -1;
    var nodeIndex = -1;
    for (var g = 0; g < groups.length; g++) {
      final n = groups[g].indexWhere((candidate) => candidate.hasPrimaryFocus);
      if (n >= 0) {
        groupIndex = g;
        nodeIndex = n;
        break;
      }
    }
    if (groupIndex < 0) return KeyEventResult.ignored;
    if (key == LogicalKeyboardKey.arrowLeft ||
        key == LogicalKeyboardKey.arrowRight) {
      // Only batch-button rows move sideways; source rows keep
      // default traversal (left can leave to navigation).
      final group = groups[groupIndex];
      if (group.length < 2) return KeyEventResult.ignored;
      final next = nodeIndex + (key == LogicalKeyboardKey.arrowLeft ? -1 : 1);
      if (next < 0 || next >= group.length) return KeyEventResult.handled;
      _requestChainFocus(group[next]);
      return KeyEventResult.handled;
    }
    final nextGroup =
        groupIndex + (key == LogicalKeyboardKey.arrowUp ? -1 : 1);
    if (nextGroup < 0 || nextGroup >= groups.length) {
      return KeyEventResult.ignored;
    }
    _requestChainFocus(groups[nextGroup].first);
    return KeyEventResult.handled;
  }

  @override
  Widget build(BuildContext context) {
    final general = _visibleGeneralSources;
    return AnimatedBuilder(
      animation: widget.store,
      builder: (context, _) {
        final unlocked = _unlocked && widget.store.advancedSourcesUnlocked;
        final advancedOrder = unlocked ? _visibleAdvancedSourceIds : <String>[];
        final advanced = [for (final id in advancedOrder) SourceSite.byId(id)];
        final generalEnabled = general.where(_switchValue).length;
        final advancedEnabled = advanced.where(_switchValue).length;
        final hasAdvancedSources = SourceSite.restrictedValues.any(
          (source) => SourceSite.isAvailable(source.id),
        );
        final mainContent = <Widget>[
          if (widget.store.locked || !widget.store.profile.admin) ...[
            const Icon(Icons.lock_outline_rounded, size: 40),
            const SizedBox(height: 12),
            const Text('只有已登入的管理員可以管理站源。'),
          ] else ...[
            Text('一般站源', style: Theme.of(context).textTheme.titleLarge),
            const SizedBox(height: 4),
            Text('已啟用 $generalEnabled/${general.length} 個一般站源'),
            const SizedBox(height: 8),
            _sectionActions(general, advanced: false),
            const SizedBox(height: 4),
            const Text('關閉站源只會將其隱藏，不會刪除收藏及觀看紀錄。'),
            const SizedBox(height: 8),
            Text(
              AppLayout.isTelevision(context)
                  ? '長按整個站源列選取，再使用遙控器方向鍵移動；短按確認可切換開關。'
                  : '長按整個站源列即可拖曳移動；短按右側開關可切換站源。',
              style: Theme.of(context).textTheme.bodySmall,
            ),
            const SizedBox(height: 8),
            ReorderableListView.builder(
              shrinkWrap: true,
              physics: const NeverScrollableScrollPhysics(),
              buildDefaultDragHandles: false,
              itemCount: general.length,
              onReorder: _reorderGeneral,
              itemBuilder: (context, index) => _sourceTile(
                general[index],
                index: index,
                focusNode: AppLayout.isTelevision(context)
                    ? _generalSourceFocus(general[index].id)
                    : null,
              ),
            ),
            if (hasAdvancedSources) ...[
              const Divider(height: 28),
              if (unlocked) ...[
                Text('進階站源', style: Theme.of(context).textTheme.titleLarge),
                const SizedBox(height: 4),
                Text('已啟用 $advancedEnabled/${advanced.length} 個進階站源'),
                _sectionActions(advanced, advanced: true),
                const SizedBox(height: 4),
                Text(
                  AppLayout.isTelevision(context)
                      ? '長按整個站源列選取，再使用遙控器方向鍵移動；短按確認可切換開關。'
                      : '長按整個站源列即可拖曳移動；短按右側開關可切換站源。',
                  style: Theme.of(context).textTheme.bodySmall,
                ),
                const SizedBox(height: 8),
              ] else ...[
                _passwordGate(),
                if (_error != null) ...[
                  const SizedBox(height: 12),
                  Text(
                    uiTraditional(_error!),
                    style: TextStyle(
                      color: Theme.of(context).colorScheme.error,
                    ),
                  ),
                ],
              ],
            ],
          ],
        ];
        final isAdmin = !widget.store.locked && widget.store.profile.admin;
        return Scaffold(
          appBar: AppBar(title: const Text('站源管理')),
          body: Focus(
            canRequestFocus: false,
            skipTraversal: true,
            onKeyEvent: _chainKey,
            child: Center(
            child: ConstrainedBox(
              constraints: BoxConstraints(
              maxWidth: AppLayout.contentMaxWidth(
                MediaQuery.sizeOf(context).width,
                AppLayout.formFactorOf(context),
              ),
            ),
              child: CustomScrollView(
                // Keep the password gate and first advanced tiles built so
                // TV focus targets exist below the general source list.
                cacheExtent: 10000,
                slivers: [
                  // Build the general list and password gate eagerly: TV
                  // initial focus targets the gate below the general
                  // sources, which a lazy sliver may not have built.
                  SliverPadding(
                    padding: const EdgeInsets.all(20),
                    sliver: SliverToBoxAdapter(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: mainContent,
                      ),
                    ),
                  ),
                  if (isAdmin && unlocked && advanced.isNotEmpty)
                    SliverPadding(
                      padding: const EdgeInsets.symmetric(horizontal: 20),
                      sliver: SliverReorderableList(
                        itemCount: advanced.length,
                        onReorder: _ordering ? (_, __) {} : _reorderAdvanced,
                        proxyDecorator: (child, index, animation) =>
                            AnimatedBuilder(
                              animation: animation,
                              builder: (context, _) => Material(
                                type: MaterialType.transparency,
                                color: Colors.transparent,
                                elevation: 0,
                                child: DecoratedBox(
                                  decoration: BoxDecoration(
                                    border: Border.all(
                                      color: Theme.of(context)
                                          .colorScheme
                                          .primary
                                          .withValues(alpha: 0.8),
                                    ),
                                    borderRadius: BorderRadius.circular(12),
                                  ),
                                  child: child,
                                ),
                              ),
                            ),
                        itemBuilder: (context, index) => _advancedSourceTile(advanced[index], index: index),
                      ),
                    ),
                  if (isAdmin && unlocked)
                    SliverPadding(
                      padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
                      sliver: SliverToBoxAdapter(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            if (_ordering)
                              const Padding(
                                padding: EdgeInsets.symmetric(vertical: 8),
                                child: LinearProgressIndicator(),
                              ),
                            Align(
                              alignment: Alignment.centerLeft,
                              child: TextButton.icon(
                                key: const ValueKey('lock-advanced-sources'),
                                focusNode: _lockFocus,
                                onPressed: _ordering ? null : _lock,
                                icon: const Icon(Icons.lock_outline_rounded),
                                label: const Text('立即上鎖'),
                              ),
                            ),
                            if (_error != null) ...[
                              const SizedBox(height: 12),
                              Text(
                                uiTraditional(_error!),
                                style: TextStyle(
                                  color: Theme.of(context).colorScheme.error,
                                ),
                              ),
                            ],
                          ],
                        ),
                      ),
                    ),
                ],
              ),
            ),
            ),
          ),
        );
      },
    );
  }
}
