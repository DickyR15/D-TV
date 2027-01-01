import 'dart:math';

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';

import 'app_layout.dart';
import 'models.dart';
import 'ui_localization.dart';
import 'ui_effects.dart';

class CatalogFilterScrollBehavior extends MaterialScrollBehavior {
  const CatalogFilterScrollBehavior();

  @override
  Set<PointerDeviceKind> get dragDevices => {
    ...super.dragDevices,
    PointerDeviceKind.mouse,
  };
}

class CatalogFilters extends StatefulWidget {
  const CatalogFilters({
    super.key,
    required this.categories,
    required this.category,
    required this.onCategory,
    required this.onRetry,
    this.error,
    this.trailing,
  });

  final List<CatalogCategory> categories;
  final String category;
  final String? error;
  final ValueChanged<String> onCategory;
  final VoidCallback onRetry;
  final Widget? trailing;

  @override
  State<CatalogFilters> createState() => _CatalogFiltersState();
}

class _CatalogFiltersState extends State<CatalogFilters> {
  final _anchors = <String, GlobalKey>{};
  final _scroll = ScrollController();

  @override
  void dispose() {
    _scroll.dispose();
    super.dispose();
  }

  @override
  void didUpdateWidget(covariant CatalogFilters oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.category != widget.category) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted) return;
        // Selecting 全部 (empty id, first chip) must scroll back to the
        // start so it is never left off-screen after browsing genres.
        if (widget.category.isEmpty) {
          if (_scroll.hasClients && _scroll.offset > 0) {
            _scroll.animateTo(
              0,
              duration: const Duration(milliseconds: 180),
              curve: Curves.easeOut,
            );
          }
          return;
        }
        final anchor = _anchors[widget.category]?.currentContext;
        if (anchor != null) {
          Scrollable.ensureVisible(
            anchor,
            alignment: .4,
            duration: const Duration(milliseconds: 180),
          );
        }
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final television = AppLayout.isTelevision(context);
    final pad = AppLayout.isPad(context);
    return SizedBox(
      height: television
          ? 64
          : pad
          ? 68
          : max(52, MediaQuery.textScalerOf(context).scale(14) + 28),
      child: Row(
        children: [
          Expanded(
            child: ScrollConfiguration(
              behavior: const CatalogFilterScrollBehavior(),
              child: SingleChildScrollView(
                key: const ValueKey('catalog-categories'),
                controller: _scroll,
                scrollDirection: Axis.horizontal,
                padding: const EdgeInsets.symmetric(horizontal: 12),
                child: Row(
                  children: [
                  for (final entry in widget.categories)
                    Padding(
                      key: _anchors.putIfAbsent(entry.id, GlobalKey.new),
                      padding: EdgeInsets.only(right: pad ? 10 : 6),
                      child: PressScale(
                        child: ChoiceChip(
                        key: ValueKey('category-${entry.id}'),
                        label: Text(uiCatalogCategoryLabel(entry.name)),
                        selected: entry.id == widget.category,
                        showCheckmark: true,
                        side: television
                            ? WidgetStateBorderSide.resolveWith((states) {
                                final colors = Theme.of(context).colorScheme;
                                if (states.contains(WidgetState.focused)) {
                                  return BorderSide(
                                    color: colors.primary,
                                    width: 3,
                                  );
                                }
                                if (states.contains(WidgetState.selected)) {
                                  return BorderSide(
                                    color: colors.secondary,
                                    width: 2,
                                  );
                                }
                                return BorderSide(
                                  color: colors.outlineVariant,
                                  width: 1,
                                );
                              })
                            : null,
                        onSelected: (_) => widget.onCategory(entry.id),
                        ),
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
          if (widget.error != null)
            IconButton(
              tooltip: uiTraditional(widget.error!),
              onPressed: widget.onRetry,
              icon: Icon(
                Icons.refresh_rounded,
                color: Theme.of(context).colorScheme.error,
              ),
            ),
          if (widget.trailing != null) widget.trailing!,
        ],
      ),
    );
  }
}

/// 排序與篩選 entry icon with a visible active marker (item 9):
/// when [activeCount] conditions are in effect a dot + count
/// badge sits on the icon itself, readable on phone and TV
/// without hovering for the tooltip. The tooltip still names
/// the panel (and the count) for desktop/semantics.
class CatalogSortFilterButton extends StatelessWidget {
  const CatalogSortFilterButton({
    super.key,
    required this.activeCount,
    required this.onPressed,
    this.tooltip = '排序與篩選',
  });

  final int activeCount;
  final VoidCallback onPressed;
  final String tooltip;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    return IconButton(
      tooltip: activeCount > 0 ? '$tooltip（已套用 $activeCount 項）' : tooltip,
      onPressed: onPressed,
      icon: Stack(
        clipBehavior: Clip.none,
        children: [
          const Icon(Icons.sort_rounded),
          if (activeCount > 0)
            Positioned(
              key: const ValueKey('catalog-filter-active-badge'),
              top: -7,
              right: -10,
              child: Container(
                constraints: const BoxConstraints(minWidth: 17, minHeight: 17),
                padding: const EdgeInsets.symmetric(horizontal: 4),
                decoration: BoxDecoration(
                  color: colors.primary,
                  borderRadius: BorderRadius.circular(9),
                  border: Border.all(color: colors.surface, width: 1.5),
                ),
                alignment: Alignment.center,
                child: Text(
                  '$activeCount',
                  style: TextStyle(
                    color: colors.onPrimary,
                    fontSize: 10,
                    fontWeight: FontWeight.w700,
                    height: 1.1,
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }
}

/// Clearly named active 排序與篩選 conditions (Chen 2027-01-01:
/// a count badge alone does not say which filters are selected).
/// Shown under the category row and at the top of filter panels;
/// empty labels render nothing.
class ActiveFilterSummary extends StatelessWidget {
  const ActiveFilterSummary({super.key, required this.labels});

  final List<String> labels;

  @override
  Widget build(BuildContext context) {
    if (labels.isEmpty) return const SizedBox.shrink();
    final colors = Theme.of(context).colorScheme;
    return Padding(
      key: const ValueKey('active-filter-summary'),
      padding: const EdgeInsets.fromLTRB(16, 2, 16, 8),
      child: Wrap(
        spacing: 8,
        runSpacing: 6,
        crossAxisAlignment: WrapCrossAlignment.center,
        children: [
          Icon(Icons.filter_alt_rounded, size: 18, color: colors.primary),
          Text(
            '已選篩選：',
            style: TextStyle(
              color: colors.primary,
              fontWeight: FontWeight.w700,
            ),
          ),
          for (final label in labels)
            Chip(
              visualDensity: VisualDensity.compact,
              avatar: const Icon(Icons.check_rounded, size: 16),
              label: Text(label),
            ),
        ],
      ),
    );
  }
}
