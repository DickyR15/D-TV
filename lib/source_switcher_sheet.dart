import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'app_layout.dart';
import 'local_store.dart';
import 'models.dart';
import 'ui_effects.dart';
import 'ui_localization.dart';

/// Result sentinel: the administrator asked for source management.
const sourceSwitcherManage = '__manage_sources__';

/// Source switcher sheet: 全部站源 fixed under the search box, then
/// 短劇 / 影視 / 限制級短劇 / 限制級 groups of name-only chips, three per row.
/// Restricted sources appear only when enabled and authorized for the
/// current profile (they come from [LocalStore.sources], which
/// already enforces both) and are never merged into 影視. Long-press
/// drag reorders within a group. On TV a short OK switches, a long OK
/// opens the move/manage menu, and move mode uses the direction keys
/// (left/right ∓1, up/down ∓3 for the three-chip rows) with one save
/// on confirm.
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
  // Top-anchored sheet: slides down from the top edge (Chen asked for
  // source switching up top, not a bottom sheet). Barrier tap, Back
  // and Escape dismiss it exactly like the old modal sheet; TV focus
  // still lands on the current source, never the search box.
  return showGeneralDialog<Object?>(
    context: context,
    barrierDismissible: true,
    barrierLabel: '切換站源',
    barrierColor: Colors.black54,
    transitionDuration: const Duration(milliseconds: 280),
    pageBuilder: (sheetContext, animation, secondaryAnimation) {
      final media = MediaQuery.of(sheetContext);
      return Align(
        alignment: Alignment.topCenter,
        child: Padding(
          padding: EdgeInsets.only(bottom: media.viewInsets.bottom),
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 720),
            child: Material(
              type: MaterialType.transparency,
              child: GlassSurface(
                borderRadius: const BorderRadius.vertical(
                  bottom: Radius.circular(24),
                ),
                fillAlpha: 0.78,
                child: SafeArea(
                  bottom: false,
                  child: _SourceSwitcherSheet(
                    store: store,
                    selectedId: selectedId,
                    canManage: canManage,
                  ),
                ),
              ),
            ),
          ),
        ),
      );
    },
    transitionBuilder: (context, animation, secondaryAnimation, child) {
      final curved = CurvedAnimation(
        parent: animation,
        curve: Curves.easeOutCubic,
        reverseCurve: Curves.easeInCubic,
      );
      return SlideTransition(
        position: Tween<Offset>(
          begin: const Offset(0, -1),
          end: Offset.zero,
        ).animate(curved),
        child: FadeTransition(opacity: curved, child: child),
      );
    },
  );
}

const _groupOrder = [
  (SourceContentKind.shortDrama, '短劇'),
  (SourceContentKind.normal, '影視'),
  (SourceContentKind.restrictedShortDrama, '限制級短劇'),
  (SourceContentKind.restricted, '限制級'),
];

/// Chips per row; also the TV move-mode vertical step.
const _chipsPerRow = 3;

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
            _sources.any((site) => site.id == id && site.contentKind == kind))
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

  void _applyGroupOrder(SourceContentKind kind, List<SourceSite> reordered) {
    final merged = _mergedOrder(kind, reordered);
    final byId = {for (final site in _sources) site.id: site};
    _sources = [
      for (final id in merged)
        if (byId.containsKey(id)) byId[id]!,
    ];
  }

  /// Drag reorder: dropping on a chip takes that chip's slot within
  /// the group. [newIndex] is the target chip's index before removal.
  void _reorderGroup(
    SourceContentKind kind,
    List<SourceSite> items,
    int oldIndex,
    int newIndex,
  ) {
    if (_searching || _busy || oldIndex == newIndex) return;
    if (oldIndex < 0 || oldIndex >= items.length) return;
    if (newIndex < 0 || newIndex >= items.length) return;
    final reordered = List<SourceSite>.of(items);
    final moved = reordered.removeAt(oldIndex);
    reordered.insert(newIndex, moved);
    setState(() => _applyGroupOrder(kind, reordered));
    unawaited(_persistGroupOrder(kind, reordered));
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
      final delta = switch (key) {
        LogicalKeyboardKey.arrowLeft => -1,
        LogicalKeyboardKey.arrowRight => 1,
        LogicalKeyboardKey.arrowUp => -_chipsPerRow,
        LogicalKeyboardKey.arrowDown => _chipsPerRow,
        _ => 0,
      };
      if (delta != 0 && (event is KeyDownEvent || event is KeyRepeatEvent)) {
        _moveWithinGroup(moveId, delta);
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
    final reordered = List<SourceSite>.of(items);
    reordered.removeAt(index);
    reordered.insert(target, site);
    setState(() => _applyGroupOrder(site.contentKind, reordered));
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
    final action = await showDialog<String>(
      context: context,
      builder: (dialogContext) => GlassSurface(child: AlertDialog(
        title: Text(uiTraditional(site.name)),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              autofocus: true,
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
      )),
    );
    if (!mounted || action == null) return;
    switch (action) {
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

  Widget _chipFace(
    SourceSite site, {
    required double width,
    required bool selected,
    required bool focused,
    required bool moving,
    bool dimmed = false,
  }) {
    final colors = Theme.of(context).colorScheme;
    final borderColor = moving || (_television && focused)
        ? colors.primary
        : selected
        ? colors.primary
        : colors.outlineVariant;
    return AnimatedContainer(
      duration: const Duration(milliseconds: 140),
      width: width,
      height: 46,
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(12),
        border: Border.all(
          color: borderColor,
          width: moving
              ? 2.5
              : (_television && focused) || selected
              ? 1.8
              : 1,
        ),
        color: selected
            ? colors.primaryContainer
            : _television && focused
            ? colors.primary.withValues(alpha: 0.08)
            : colors.surfaceContainerLow,
      ),
      child: Opacity(
        opacity: dimmed ? 0.35 : 1,
        child: Stack(
          alignment: Alignment.center,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 22),
              child: Text(
                uiTraditional(site.name),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                textAlign: TextAlign.center,
                style: TextStyle(
                  fontWeight: selected ? FontWeight.w700 : FontWeight.w500,
                  color: selected
                      ? colors.onPrimaryContainer
                      : colors.onSurface,
                ),
              ),
            ),
            if (selected)
              Positioned(
                right: 6,
                child: Icon(
                  Icons.check_rounded,
                  size: 16,
                  color: colors.primary,
                ),
              ),
          ],
        ),
      ),
    );
  }

  Widget _chip(
    SourceSite site, {
    required SourceContentKind kind,
    required List<SourceSite> items,
    required int index,
    required double width,
  }) {
    final selected = widget.selectedId == site.id;
    final moving = _moveSourceId == site.id;
    final dragEnabled = !_television && !_searching && !_busy;
    final chip = Focus(
      focusNode: _television ? _focusFor(site.id) : null,
      onKeyEvent: (node, event) => _tileKey(site, event),
      child: Builder(
        builder: (chipContext) {
          final hasFocus = Focus.of(chipContext).hasFocus;
          return Semantics(
            button: true,
            selected: selected,
            label: uiTraditional(site.name),
            child: GestureDetector(
              key: ValueKey('home-source-choice-${site.id}'),
              behavior: HitTestBehavior.opaque,
              onTap: _television
                  ? null
                  : () => _select(SourceGroup(site.id, site.name, [site])),
              child: PressScale(
                focused: _television && hasFocus,
                child: _chipFace(
                  site,
                  width: width,
                  selected: selected,
                  focused: hasFocus,
                  moving: moving,
                ),
              ),
            ),
          );
        },
      ),
    );
    if (!dragEnabled) return chip;
    return DragTarget<SourceSite>(
      onWillAcceptWithDetails: (details) =>
          details.data.id != site.id && details.data.contentKind == kind,
      onAcceptWithDetails: (details) {
        final oldIndex = items.indexWhere(
          (entry) => entry.id == details.data.id,
        );
        _reorderGroup(kind, items, oldIndex, index);
      },
      builder: (context, candidate, rejected) => LongPressDraggable<SourceSite>(
        data: site,
        feedback: Material(
          color: Colors.transparent,
          child: _chipFace(
            site,
            width: width,
            selected: selected,
            focused: false,
            moving: true,
          ),
        ),
        childWhenDragging: _chipFace(
          site,
          width: width,
          selected: selected,
          focused: false,
          moving: false,
          dimmed: true,
        ),
        child: chip,
      ),
    );
  }

  Widget _allSourcesRow() {
    final colors = Theme.of(context).colorScheme;
    final selected = widget.selectedId == 'all';
    return Padding(
      padding: const EdgeInsets.fromLTRB(20, 0, 20, 4),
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
          builder: (rowContext) {
            final hasFocus = Focus.of(rowContext).hasFocus;
            return GestureDetector(
              key: const ValueKey('home-source-choice-all'),
              behavior: HitTestBehavior.opaque,
              onTap: _television
                  ? null
                  : () => _select(SourceGroup('all', '所有片源', _sources)),
              child: PressScale(
                focused: _television && hasFocus,
                focusedScale: 1.02,
                child: AnimatedContainer(
                duration: const Duration(milliseconds: 140),
                height: 46,
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(12),
                  border: Border.all(
                    color: (_television && hasFocus) || selected
                        ? colors.primary
                        : colors.outlineVariant,
                    width: (_television && hasFocus) || selected ? 1.8 : 1,
                  ),
                  color: selected
                      ? colors.primaryContainer
                      : _television && hasFocus
                      ? colors.primary.withValues(alpha: 0.08)
                      : colors.surfaceContainerLow,
                ),
                child: Stack(
                  alignment: Alignment.center,
                  children: [
                    Row(
                      mainAxisAlignment: MainAxisAlignment.center,
                      children: [
                        const Icon(Icons.apps_rounded, size: 18),
                        const SizedBox(width: 8),
                        Text(
                          '全部站源',
                          style: TextStyle(
                            fontWeight: selected
                                ? FontWeight.w700
                                : FontWeight.w500,
                            color: selected
                                ? colors.onPrimaryContainer
                                : colors.onSurface,
                          ),
                        ),
                      ],
                    ),
                    if (selected)
                      Positioned(
                        right: 10,
                        child: Icon(
                          Icons.check_rounded,
                          size: 16,
                          color: colors.primary,
                        ),
                      ),
                  ],
                ),
                ),
              ),
            );
          },
        ),
      ),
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
                    Text('切換站源', style: Theme.of(context).textTheme.titleLarge),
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
              if (_sources.length > 1 && !_searching) _allSourcesRow(),
              if (_moveSourceId != null)
                Padding(
                  padding: const EdgeInsets.fromLTRB(20, 4, 20, 0),
                  child: Text(
                    '移動排序中：方向鍵移動，確認存檔，返回取消',
                    style: Theme.of(
                      context,
                    ).textTheme.bodySmall?.copyWith(color: colors.primary),
                  ),
                ),
              Flexible(
                child: SingleChildScrollView(
                  padding: const EdgeInsets.fromLTRB(20, 4, 20, 16),
                  child: LayoutBuilder(
                    builder: (context, constraints) {
                      final chipWidth =
                          (constraints.maxWidth - 16) / _chipsPerRow;
                      return Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          for (final (kind, label) in _groupOrder)
                            if (_groupItems(kind).isNotEmpty) ...[
                              Padding(
                                padding: const EdgeInsets.fromLTRB(0, 12, 0, 8),
                                child: Text(
                                  label,
                                  style: Theme.of(context).textTheme.titleSmall
                                      ?.copyWith(
                                        color: colors.onSurfaceVariant,
                                      ),
                                ),
                              ),
                              Wrap(
                                spacing: 8,
                                runSpacing: 8,
                                children: [
                                  for (
                                    var i = 0;
                                    i < _groupItems(kind).length;
                                    i++
                                  )
                                    _chip(
                                      _groupItems(kind)[i],
                                      kind: kind,
                                      items: _groupItems(kind),
                                      index: i,
                                      width: chipWidth,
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
                              child: Text(
                                '找不到符合的站源',
                                textAlign: TextAlign.center,
                              ),
                            ),
                        ],
                      );
                    },
                  ),
                ),
              ),
              // Bottom handle: swipe up (or tap) to dismiss the
              // top-anchored sheet.
              GestureDetector(
                key: const ValueKey('source-switcher-top-handle'),
                behavior: HitTestBehavior.opaque,
                onTap: () => Navigator.of(context).maybePop(),
                onVerticalDragEnd: (details) {
                  if ((details.primaryVelocity ?? 0) < -250) {
                    Navigator.of(context).maybePop();
                  }
                },
                child: Padding(
                  padding: const EdgeInsets.fromLTRB(0, 2, 0, 10),
                  child: Center(
                    child: Container(
                      width: 44,
                      height: 5,
                      decoration: BoxDecoration(
                        color: colors.onSurfaceVariant.withValues(alpha: 0.45),
                        borderRadius: BorderRadius.circular(3),
                      ),
                    ),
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
