import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'app_layout.dart';
import 'local_store.dart';
import 'models.dart';
import 'ui_localization.dart';

/// Result sentinel: the administrator asked for source management.
const sourceSwitcherManage = '__manage_sources__';

/// Source switcher sheet replacing the old popup menu: 全部站源 fixed
/// at the top, a search box over enabled+authorized sources only, and
/// 正常影視 / 短劇 / 限制級 groups. Restricted sources appear only
/// when enabled and authorized for the current profile (they come
/// from [LocalStore.sources], which already enforces both) and are
/// never merged into 正常影視. Long-press drag reorders within a
/// group; pinning keeps a source at its group's top. On TV a short OK
/// switches, a long OK opens the pin/move/manage menu, and move mode
/// uses the direction keys with one save on confirm.
///
/// Returns a [SourceGroup] to switch to, [sourceSwitcherManage], or
/// null when dismissed. Wording inside the sheet uses 站源； the rest
/// of the app keeps 片源.
Future<Object?> showSourceSwitcherSheet(
  BuildContext context, {
  required LocalStore store,
  required String selectedId,
  required bool canManage,
}) {
  return showModalBottomSheet<Object?>(
    context: context,
    isScrollControlled: true,
    showDragHandle: true,
    builder: (sheetContext) => _SourceSwitcherSheet(
      store: store,
      selectedId: selectedId,
      canManage: canManage,
    ),
  );
}

const _groupOrder = [
  (SourceContentKind.normal, '正常影視'),
  (SourceContentKind.shortDrama, '短劇'),
  (SourceContentKind.restricted, '限制級'),
];

class _SourceSwitcherSheet extends StatefulWidget {
  const _SourceSwitcherSheet({
    required this.store,
    required this.selectedId,
    required this.canManage,
  });
  final LocalStore store;
  final String selectedId;
  final bool canManage;

  @override
  State<_SourceSwitcherSheet> createState() => _SourceSwitcherSheetState();
}

class _SourceSwitcherSheetState extends State<_SourceSwitcherSheet> {
  late List<SourceSite> _sources;
  late Set<String> _pinned;
  final _search = TextEditingController();
  final _searchFocus = FocusNode(debugLabel: 'source-switcher-search');
  final _tileFocus = <String, FocusNode>{};
  String _query = '';
  String? _moveSourceId;
  List<SourceSite>? _moveSnapshot;
  String? _holdSourceId;
  Timer? _holdTimer;
  bool _busy = false;

  bool get _television => AppLayout.isTelevision(context);
  bool get _searching => _query.trim().isNotEmpty;

  @override
  void initState() {
    super.initState();
    _refreshFromStore();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || !_television) return;
      // Initial TV focus lands on the current source (or 全部站源）,
      // never in the search box.
      final target = _tileFocus[widget.selectedId] ?? _tileFocus['all'];
      target?.requestFocus();
    });
  }

  @override
  void dispose() {
    _holdTimer?.cancel();
    _search.dispose();
    _searchFocus.dispose();
    for (final node in _tileFocus.values) {
      node.dispose();
    }
    super.dispose();
  }

  void _refreshFromStore() {
    _sources = widget.store.sources;
    _pinned = widget.store.pinnedSources.toSet();
  }

  FocusNode _focusFor(String id) => _tileFocus.putIfAbsent(id, () {
    final node = FocusNode(debugLabel: 'source-switcher-$id');
    node.addListener(() {
      if (mounted) setState(() {});
    });
    return node;
  });

  List<SourceSite> _groupItems(SourceContentKind kind) {
    final query = _query.trim().toLowerCase();
    return [
      for (final site in _sources)
        if (site.contentKind == kind &&
            (query.isEmpty ||
                site.name.toLowerCase().contains(query) ||
                uiTraditional(site.name).toLowerCase().contains(query) ||
                site.id.contains(query)))
          site,
    ];
  }

  /// Merges a reordered group back into the full per-profile order
  /// (which also contains disabled/unauthorized sources not shown).
  List<String> _mergedOrder(
    SourceContentKind kind,
    List<SourceSite> groupItems,
  ) {
    final full = widget.store.sourceOrder;
    final groupIds = groupItems.map((site) => site.id).toList();
    var next = 0;
    return [
      for (final id in full)
        if (groupIds.contains(id) ||
            _sources.any(
              (site) => site.id == id && site.contentKind == kind,
            ))
          groupIds[next++]
        else
          id,
    ];
  }

  Future<void> _persistGroupOrder(
    SourceContentKind kind,
    List<SourceSite> groupItems,
  ) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await widget.store.setSourceOrder(_mergedOrder(kind, groupItems));
    } catch (_) {
      if (mounted) setState(_refreshFromStore);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  void _reorderGroup(
    SourceContentKind kind,
    List<SourceSite> items,
    int oldIndex,
    int newIndex,
  ) {
    // onReorderItem already adjusts newIndex for the removed item.
    if (_searching || _busy || oldIndex == newIndex) return;
    // Pinned sources stay in the pinned segment at the group top.
    final pinnedCount = items.where((site) => _pinned.contains(site.id)).length;
    final moved = items[oldIndex];
    if (_pinned.contains(moved.id)) {
      newIndex = newIndex.clamp(0, pinnedCount - 1);
    } else if (pinnedCount > 0) {
      newIndex = newIndex.clamp(pinnedCount, items.length - 1);
    }
    if (newIndex == oldIndex) return;
    final reordered = List<SourceSite>.of(items);
    reordered.removeAt(oldIndex);
    reordered.insert(newIndex, moved);
    setState(() {
      final others = _sources
          .where((site) => site.contentKind != kind)
          .toList();
      // Keep cross-group relative positions: rebuild from full order.
      final merged = _mergedOrder(kind, reordered);
      final byId = {for (final site in _sources) site.id: site};
      _sources = [
        for (final id in merged)
          if (byId.containsKey(id)) byId[id]!,
        ...others.where((site) => !merged.contains(site.id)),
      ];
    });
    unawaited(_persistGroupOrder(kind, reordered));
  }

  Future<void> _togglePin(SourceSite site) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await widget.store.setSourcePinned(
        site.id,
        !_pinned.contains(site.id),
      );
      if (mounted) setState(_refreshFromStore);
    } catch (_) {
      if (mounted) setState(_refreshFromStore);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  void _select(SourceGroup group) {
    if (_moveSourceId != null) return;
    Navigator.of(context).pop(group);
  }

  bool _isConfirmKey(LogicalKeyboardKey key) => {
    LogicalKeyboardKey.select,
    LogicalKeyboardKey.enter,
    LogicalKeyboardKey.numpadEnter,
    LogicalKeyboardKey.gameButtonA,
  }.contains(key);

  KeyEventResult _tileKey(SourceSite? site, KeyEvent event) {
    if (!_television) return KeyEventResult.ignored;
    final key = event.logicalKey;
    final moveId = _moveSourceId;
    if (moveId != null) {
      if (event is KeyDownEvent &&
          (key == LogicalKeyboardKey.escape ||
              key == LogicalKeyboardKey.goBack)) {
        setState(() {
          _sources = _moveSnapshot ?? _sources;
          _moveSourceId = null;
          _moveSnapshot = null;
        });
        return KeyEventResult.handled;
      }
      if (_isConfirmKey(key)) {
        if (event is KeyDownEvent) _finishMove(save: true);
        return KeyEventResult.handled;
      }
      if ((key == LogicalKeyboardKey.arrowUp ||
              key == LogicalKeyboardKey.arrowDown) &&
          (event is KeyDownEvent || event is KeyRepeatEvent)) {
        _moveWithinGroup(moveId, key == LogicalKeyboardKey.arrowUp ? -1 : 1);
        return KeyEventResult.handled;
      }
      return KeyEventResult.ignored;
    }
    if (site == null) return KeyEventResult.ignored;
    if (!_isConfirmKey(key) || _searching) return KeyEventResult.ignored;
    if (event is KeyDownEvent) {
      _holdTimer?.cancel();
      _holdSourceId = site.id;
      _holdTimer = Timer(const Duration(milliseconds: 500), () {
        if (!mounted || _holdSourceId != site.id) return;
        _holdSourceId = null;
        unawaited(_showTileMenu(site));
      });
      return KeyEventResult.handled;
    }
    if (event is KeyRepeatEvent) return KeyEventResult.handled;
    if (event is KeyUpEvent) {
      final wasShortPress = _holdSourceId == site.id;
      _holdSourceId = null;
      _holdTimer?.cancel();
      if (wasShortPress) {
        _select(SourceGroup(site.id, site.name, [site]));
      }
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  void _moveWithinGroup(String sourceId, int delta) {
    final site = _sources.where((entry) => entry.id == sourceId).firstOrNull;
    if (site == null) return;
    final items = _groupItems(site.contentKind);
    final index = items.indexWhere((entry) => entry.id == sourceId);
    final target = index + delta;
    if (index < 0 || target < 0 || target >= items.length) return;
    final pinnedCount = items.where((entry) => _pinned.contains(entry.id)).length;
    if (_pinned.contains(sourceId) && target >= pinnedCount) return;
    if (!_pinned.contains(sourceId) && target < pinnedCount) return;
    final reordered = List<SourceSite>.of(items);
    reordered.removeAt(index);
    reordered.insert(target, site);
    setState(() {
      final merged = _mergedOrder(site.contentKind, reordered);
      final byId = {for (final entry in _sources) entry.id: entry};
      _sources = [
        for (final id in merged)
          if (byId.containsKey(id)) byId[id]!,
      ];
    });
    _focusFor(sourceId).requestFocus();
  }

  void _finishMove({required bool save}) {
    final moveId = _moveSourceId;
    if (moveId == null) return;
    final site = _sources.where((entry) => entry.id == moveId).firstOrNull;
    setState(() {
      _moveSourceId = null;
      _moveSnapshot = null;
    });
    if (save && site != null) {
      unawaited(
        _persistGroupOrder(site.contentKind, _groupItems(site.contentKind)),
      );
    }
  }

  Future<void> _showTileMenu(SourceSite site) async {
    final pinned = _pinned.contains(site.id);
    final action = await showDialog<String>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: Text(uiTraditional(site.name)),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              autofocus: true,
              leading: Icon(
                pinned ? Icons.push_pin : Icons.push_pin_outlined,
              ),
              title: Text(pinned ? '取消置頂' : '置頂'),
              onTap: () => Navigator.pop(dialogContext, 'pin'),
            ),
            ListTile(
              leading: const Icon(Icons.swap_vert_rounded),
              title: const Text('移動排序'),
              subtitle: const Text('方向鍵移動，確認存檔'),
              onTap: () => Navigator.pop(dialogContext, 'move'),
            ),
            if (widget.canManage)
              ListTile(
                leading: const Icon(Icons.tune_rounded),
                title: const Text('管理站源'),
                onTap: () => Navigator.pop(dialogContext, 'manage'),
              ),
          ],
        ),
      ),
    );
    if (!mounted || action == null) return;
    switch (action) {
      case 'pin':
        await _togglePin(site);
        if (mounted) _focusFor(site.id).requestFocus();
      case 'move':
        setState(() {
          _moveSourceId = site.id;
          _moveSnapshot = List<SourceSite>.of(_sources);
        });
        _focusFor(site.id).requestFocus();
      case 'manage':
        Navigator.of(context).pop(sourceSwitcherManage);
    }
  }

  Widget _tile(SourceSite site, {required int index, required bool dragEnabled}) {
    final colors = Theme.of(context).colorScheme;
    final selected = widget.selectedId == site.id;
    final pinned = _pinned.contains(site.id);
    final moving = _moveSourceId == site.id;
    final tile = Focus(
      focusNode: _television ? _focusFor(site.id) : null,
      onKeyEvent: (node, event) => _tileKey(site, event),
      child: Builder(
        builder: (tileContext) {
          final hasFocus = Focus.of(tileContext).hasFocus;
          return AnimatedContainer(
            duration: const Duration(milliseconds: 140),
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(12),
              border: moving || (_television && hasFocus)
                  ? Border.all(color: colors.primary, width: moving ? 2.5 : 1.8)
                  : null,
              color: _television && hasFocus
                  ? colors.primary.withValues(alpha: 0.08)
                  : null,
            ),
            child: ListTile(
              key: ValueKey('home-source-choice-${site.id}'),
              leading: pinned
                  ? Icon(Icons.push_pin, size: 18, color: colors.primary)
                  : const Icon(Icons.public_rounded, size: 20),
              title: Text(uiTraditional(site.name)),
              subtitle: Text(
                moving
                    ? '移動排序中：方向鍵移動，確認存檔，返回取消'
                    : site.description,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
              trailing: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  if (selected)
                    Icon(Icons.check_rounded, color: colors.primary),
                  if (!_television)
                    IconButton(
                      tooltip: pinned ? '取消置頂' : '置頂',
                      icon: Icon(
                        pinned
                            ? Icons.push_pin
                            : Icons.push_pin_outlined,
                        size: 20,
                      ),
                      onPressed: _busy ? null : () => _togglePin(site),
                    ),
                  if (dragEnabled)
                    const Icon(Icons.drag_handle_rounded, size: 20),
                ],
              ),
              onTap: _television
                  ? null
                  : () => _select(SourceGroup(site.id, site.name, [site])),
            ),
          );
        },
      ),
    );
    if (!dragEnabled) return tile;
    return ReorderableDelayedDragStartListener(
      key: ValueKey('source-switcher-drag-${site.id}'),
      index: index,
      child: tile,
    );
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final maxHeight = MediaQuery.sizeOf(context).height * 0.85;
    return SafeArea(
      child: Center(
        heightFactor: 1,
        child: ConstrainedBox(
          constraints: BoxConstraints(maxWidth: 640, maxHeight: maxHeight),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Padding(
                padding: const EdgeInsets.fromLTRB(20, 4, 20, 8),
                child: Row(
                  children: [
                    Text(
                      '切換站源',
                      style: Theme.of(context).textTheme.titleLarge,
                    ),
                    const Spacer(),
                    if (widget.canManage)
                      TextButton.icon(
                        onPressed: () =>
                            Navigator.of(context).pop(sourceSwitcherManage),
                        icon: const Icon(Icons.tune_rounded, size: 18),
                        label: const Text('管理站源'),
                      ),
                  ],
                ),
              ),
              Padding(
                padding: const EdgeInsets.fromLTRB(20, 0, 20, 8),
                child: TextField(
                  key: const ValueKey('source-switcher-search'),
                  controller: _search,
                  focusNode: _searchFocus,
                  decoration: const InputDecoration(
                    hintText: '搜尋站源',
                    prefixIcon: Icon(Icons.search_rounded),
                    border: OutlineInputBorder(),
                    isDense: true,
                  ),
                  onChanged: (value) => setState(() => _query = value),
                ),
              ),
              if (_sources.length > 1 && !_searching)
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 12),
                  child: Focus(
                    focusNode: _television ? _focusFor('all') : null,
                    onKeyEvent: (node, event) {
                      if (!_television || !_isConfirmKey(event.logicalKey)) {
                        return KeyEventResult.ignored;
                      }
                      if (event is KeyDownEvent) {
                        _select(SourceGroup('all', '所有片源', _sources));
                      }
                      return KeyEventResult.handled;
                    },
                    child: Builder(
                      builder: (tileContext) {
                        final hasFocus = Focus.of(tileContext).hasFocus;
                        return AnimatedContainer(
                          duration: const Duration(milliseconds: 140),
                          decoration: BoxDecoration(
                            borderRadius: BorderRadius.circular(12),
                            border: _television && hasFocus
                                ? Border.all(color: colors.primary, width: 1.8)
                                : null,
                            color: _television && hasFocus
                                ? colors.primary.withValues(alpha: 0.08)
                                : null,
                          ),
                          child: ListTile(
                            key: const ValueKey('home-source-choice-all'),
                            leading: const Icon(Icons.apps_rounded, size: 20),
                            title: const Text('全部站源'),
                            trailing: widget.selectedId == 'all'
                                ? Icon(
                                    Icons.check_rounded,
                                    color: colors.primary,
                                  )
                                : null,
                            onTap: _television
                                ? null
                                : () => _select(
                                    SourceGroup('all', '所有片源', _sources),
                                  ),
                          ),
                        );
                      },
                    ),
                  ),
                ),
              Flexible(
                child: SingleChildScrollView(
                  padding: const EdgeInsets.fromLTRB(12, 4, 12, 16),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      for (final (kind, label) in _groupOrder)
                        if (_groupItems(kind).isNotEmpty) ...[
                          Padding(
                            padding: const EdgeInsets.fromLTRB(8, 12, 8, 4),
                            child: Text(
                              label,
                              style: Theme.of(context).textTheme.titleSmall
                                  ?.copyWith(color: colors.onSurfaceVariant),
                            ),
                          ),
                          if (_searching || _television)
                            for (var i = 0; i < _groupItems(kind).length; i++)
                              _tile(
                                _groupItems(kind)[i],
                                index: i,
                                dragEnabled: false,
                              )
                          else
                            ReorderableListView(
                              shrinkWrap: true,
                              physics: const NeverScrollableScrollPhysics(),
                              buildDefaultDragHandles: false,
                              onReorderItem: (oldIndex, newIndex) => _reorderGroup(
                                kind,
                                _groupItems(kind),
                                oldIndex,
                                newIndex,
                              ),
                              children: [
                                for (
                                  var i = 0;
                                  i < _groupItems(kind).length;
                                  i++
                                )
                                  _tile(
                                    _groupItems(kind)[i],
                                    index: i,
                                    dragEnabled: true,
                                  ),
                              ],
                            ),
                        ],
                      if (_searching &&
                          _groupOrder.every(
                            (group) => _groupItems(group.$1).isEmpty,
                          ))
                        const Padding(
                          padding: EdgeInsets.all(24),
                          child: Text('找不到符合的站源', textAlign: TextAlign.center),
                        ),
                    ],
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
