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
    return SizedBox(
      height: television
          ? 64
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
                      padding: const EdgeInsets.only(right: 6),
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
