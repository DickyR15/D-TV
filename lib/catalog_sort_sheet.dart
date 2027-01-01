import 'package:flutter/material.dart';

import 'app_layout.dart';
import 'catalog_filters.dart';
import 'catalog_sort.dart';
import 'filter_collapse.dart';
import 'models.dart';
import 'playback_failure_panel.dart';
import 'television_action_dialog.dart';
import 'ui_localization.dart';
import 'ui_effects.dart';

String _formatLoadedCount(int count) => count.toString().replaceAllMapped(
  RegExp(r'\B(?=(\d{3})+(?!\d))'),
  (_) => ',',
);

/// Sort + release + remote filter picker. Selecting any option applies it
/// immediately and closes (existing behaviour); remote filter groups from
/// manifest sources (kkys/fourkvm) appear as extra sections, and on TV each
/// group opens its own option dialog so long option lists (years, areas)
/// stay remote-navigable.
Future<CatalogView?> chooseCatalogView(
  BuildContext context,
  CatalogView current, {
  Set<CatalogSort>? availableSorts,
  bool showReleaseFilter = true,
  int? loadedCount,
  List<CatalogFilterGroup> filterGroups = const [],
  String filterSource = '',
  bool duoduoCatalog = false,
}) async {
  if (AppLayout.isTelevision(context)) {
    var view = current;
    while (true) {
      final sorts = availableSorts ?? CatalogSort.values.toSet();
      final selected = await showDialog<Object?>(
        context: context,
        builder: (dialogContext) => TelevisionActionDialog(
          title: '排序與篩選',
          message: [
            if (loadedCount != null)
              '目前已載入 ${_formatLoadedCount(loadedCount)} 部',
            ...catalogActiveFilterLabels(
              view,
              filterSource: filterSource,
              filterGroups: filterGroups,
              duoduoCatalog: duoduoCatalog,
              showReleaseFilter: showReleaseFilter,
            ).map((label) => '已選：$label'),
          ].join('\n'),
          initialActionId: 'sort-${view.sort.name}',
          actions: [
            for (final sort in CatalogSort.values.where(sorts.contains))
              PlaybackFailureAction(
                id: 'sort-${sort.name}',
                label: '排序：${sort.label}',
                icon: Icons.sort_rounded,
                selected: view.sort == sort,
                onPressed: () =>
                    Navigator.pop(dialogContext, view.copyWith(sort: sort)),
              ),
            if (showReleaseFilter)
              for (final entry in const {
                '': '全部',
                'ongoing': '連載中',
                'finished': '已完結',
                'unknown': '未知',
              }.entries)
                PlaybackFailureAction(
                  id: 'release-${entry.key}',
                  label: '連載狀態：${entry.value}',
                  icon: Icons.filter_list_rounded,
                  selected: view.release == entry.key,
                  onPressed: () => Navigator.pop(
                    dialogContext,
                    view.copyWith(release: entry.key),
                  ),
                ),
            for (final group in filterGroups)
              PlaybackFailureAction(
                id: 'filter-group-${group.id}',
                label:
                    '${uiTraditional(group.name)}：${_selectedOptionName(view, filterSource, group)}',
                icon: Icons.tune_rounded,
                selected:
                    (view.remoteFilters['$filterSource:${group.id}'] ?? '')
                        .isNotEmpty,
                onPressed: () => Navigator.pop(dialogContext, group),
              ),
            if (view.activeConditionCount(
                  filterSource: filterSource,
                  duoduoCatalog: duoduoCatalog,
                ) >
                0)
              PlaybackFailureAction(
                id: 'filter-clear',
                label: '清除全部篩選',
                icon: Icons.filter_alt_off_rounded,
                onPressed: () => Navigator.pop(
                  dialogContext,
                  view.clearedConditions(
                    filterSource: filterSource,
                    duoduoCatalog: duoduoCatalog,
                  ),
                ),
              ),
            PlaybackFailureAction(
              id: 'cancel',
              label: '取消',
              icon: Icons.arrow_back_rounded,
              onPressed: () => Navigator.pop(dialogContext),
            ),
          ],
        ),
      );
      if (!context.mounted) return null;
      if (selected is CatalogView) return selected;
      if (selected is! CatalogFilterGroup) return null;
      final group = selected;
      final currentValue =
          view.remoteFilters['$filterSource:${group.id}'] ?? '';
      // Long groups （地區/年份） start converged like 可可影視's
      // short rows; 展開全部 reveals every site option in place.
      var expanded = false;
      CatalogFilterOption? option;
      while (true) {
        final visible = collapsedFilterOptions(
          group.options,
          expanded: expanded,
          selectedIndex: group.options.indexWhere(
            (entry) => entry.id == currentValue,
          ),
        );
        final picked = await showDialog<Object?>(
          context: context,
          builder: (dialogContext) => TelevisionActionDialog(
            title: uiTraditional(group.name),
            initialActionId: 'filter-${group.id}-$currentValue',
            actions: [
              for (final entry in visible)
                PlaybackFailureAction(
                  id: 'filter-${group.id}-${entry.id}',
                  label: uiTraditional(entry.name),
                  icon: Icons.filter_list_rounded,
                  selected: currentValue == entry.id,
                  onPressed: () => Navigator.pop(dialogContext, entry),
                ),
              if (filterOptionsNeedCollapse(group.options.length))
                PlaybackFailureAction(
                  id: 'filter-expand-${group.id}',
                  label: expanded
                      ? '收起'
                      : '展開全部（共 ${group.options.length} 項）',
                  icon: expanded
                      ? Icons.expand_less_rounded
                      : Icons.expand_more_rounded,
                  onPressed: () => Navigator.pop(dialogContext, 'expand'),
                ),
              PlaybackFailureAction(
                id: 'cancel',
                label: '返回',
                icon: Icons.arrow_back_rounded,
                onPressed: () => Navigator.pop(dialogContext),
              ),
            ],
          ),
        );
        if (!context.mounted) return null;
        if (picked == 'expand') {
          expanded = !expanded;
          continue;
        }
        option = picked as CatalogFilterOption?;
        break;
      }
      if (option == null) continue;
      view = view.withPanelFilter(filterSource, group.id, option.id);
      return view;
    }
  }
  return showModalBottomSheet<CatalogView>(
    context: context,
    showDragHandle: true,
    isScrollControlled: true,
    useSafeArea: true,
    builder: (context) {
      final sorts = availableSorts ?? CatalogSort.values.toSet();
      var selected = current;
      final expandedGroups = <String>{};
      return GlassSurface(
        borderRadius: const BorderRadius.vertical(top: Radius.circular(24)),
        child: StatefulBuilder(
        builder: (context, update) => SingleChildScrollView(
          padding: EdgeInsets.fromLTRB(
            20,
            0,
            20,
            20 + MediaQuery.viewInsetsOf(context).bottom,
          ),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('排序與篩選', style: Theme.of(context).textTheme.titleLarge),
              if (loadedCount != null) ...[
                const SizedBox(height: 4),
                Text(
                  '目前已載入 ${_formatLoadedCount(loadedCount)} 部',
                  style: Theme.of(context).textTheme.bodySmall,
                ),
              ],
              ActiveFilterSummary(
                labels: catalogActiveFilterLabels(
                  selected,
                  filterSource: filterSource,
                  filterGroups: filterGroups,
                  duoduoCatalog: duoduoCatalog,
                  showReleaseFilter: showReleaseFilter,
                ),
              ),
              const SizedBox(height: 16),
              const Text('排序'),
              const SizedBox(height: 8),
              Wrap(
                spacing: 8,
                runSpacing: 8,
                children: [
                  for (final sort in CatalogSort.values.where(sorts.contains))
                    PressScale(child: ChoiceChip(
                      label: Text(sort.label),
                      showCheckmark: true,
                      selected: selected.sort == sort,
                      onSelected: (_) => Navigator.pop(
                        context,
                        selected.copyWith(sort: sort),
                      ),
                    )),
                ],
              ),
              if (showReleaseFilter) ...[
                const SizedBox(height: 24),
                const Text('連載狀態'),
                const SizedBox(height: 8),
                Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  children: [
                    for (final entry in const {
                      '': '全部',
                      'ongoing': '連載中',
                      'finished': '已完結',
                      'unknown': '未知',
                    }.entries)
                      PressScale(child: ChoiceChip(
                        label: Text(entry.value),
                        showCheckmark: true,
                        selected: selected.release == entry.key,
                        onSelected: (_) => Navigator.pop(
                          context,
                          selected.copyWith(release: entry.key),
                        ),
                      )),
                  ],
                ),
              ],
              for (final group in filterGroups) ...[
                const SizedBox(height: 24),
                Text('${uiTraditional(group.name)}（已選：${_selectedOptionName(selected, filterSource, group)}）'),
                const SizedBox(height: 8),
                Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  children: [
                    for (final option in collapsedFilterOptions(
                      group.options,
                      expanded: expandedGroups.contains(group.id),
                      selectedIndex: group.options.indexWhere(
                        (entry) =>
                            entry.id ==
                            (selected.remoteFilters[
                                    '$filterSource:${group.id}'] ??
                                ''),
                      ),
                    ))
                      PressScale(child: ChoiceChip(
                        label: Text(uiTraditional(option.name)),
                        showCheckmark: true,
                        selected:
                            (selected.remoteFilters[
                                      '$filterSource:${group.id}'] ??
                                    '') ==
                                option.id,
                        onSelected: (_) => Navigator.pop(
                          context,
                          selected.withPanelFilter(
                            filterSource,
                            group.id,
                            option.id,
                          ),
                        ),
                      )),
                    if (filterOptionsNeedCollapse(group.options.length))
                      PressScale(child: ActionChip(
                        avatar: Icon(
                          expandedGroups.contains(group.id)
                              ? Icons.expand_less_rounded
                              : Icons.expand_more_rounded,
                          size: 18,
                        ),
                        label: Text(
                          expandedGroups.contains(group.id)
                              ? '收起'
                              : '展開全部（共 ${group.options.length} 項）',
                        ),
                        onPressed: () => update(() {
                          if (!expandedGroups.remove(group.id)) {
                            expandedGroups.add(group.id);
                          }
                        }),
                      )),
                  ],
                ),
              ],
              if (selected.activeConditionCount(
                    filterSource: filterSource,
                    duoduoCatalog: duoduoCatalog,
                  ) >
                  0) ...[
                const SizedBox(height: 16),
                TextButton.icon(
                  key: const ValueKey('catalog-clear-all-filters'),
                  onPressed: () => Navigator.pop(
                    context,
                    selected.clearedConditions(
                      filterSource: filterSource,
                      duoduoCatalog: duoduoCatalog,
                    ),
                  ),
                  icon: const Icon(Icons.filter_alt_off_rounded),
                  label: const Text('清除全部篩選'),
                ),
              ],
              const SizedBox(height: 16),
              Text(
                '選取排序或篩選後會立即套用並關閉選單；沒有對應資料的選項不會顯示。',
                style: Theme.of(context).textTheme.bodySmall,
              ),
              const SizedBox(height: 12),
            ],
          ),
        ),
        ),
      );
    },
  );
}

/// Named active conditions for the panel header: sort, release
/// and every selected filter group, so the user can see exactly
/// what is selected without hunting chip colours (Chen
/// 2027-01-01, all sources).
List<String> catalogActiveFilterLabels(
  CatalogView view, {
  required String filterSource,
  required List<CatalogFilterGroup> filterGroups,
  bool duoduoCatalog = false,
  bool showReleaseFilter = true,
}) {
  final labels = <String>[];
  final sort = duoduoCatalog ? view.duoduoSort : view.sort;
  final defaultSort = duoduoCatalog ? CatalogSort.popular : CatalogSort.date;
  if (sort != defaultSort) labels.add('排序：${sort.label}');
  if (showReleaseFilter && !duoduoCatalog && view.release.isNotEmpty) {
    labels.add(
      '連載狀態：${const {'ongoing': '連載中', 'finished': '已完結', 'unknown': '未知'}[view.release] ?? view.release}',
    );
  }
  for (final group in filterGroups) {
    final value = view.remoteFilters['$filterSource:${group.id}'] ?? '';
    if (value.isEmpty) continue;
    var name = value;
    for (final option in group.options) {
      if (option.id == value) name = uiTraditional(option.name);
    }
    labels.add('${uiTraditional(group.name)}：$name');
  }
  return labels;
}

String _selectedOptionName(
  CatalogView view,
  String source,
  CatalogFilterGroup group,
) {
  final value = view.remoteFilters['$source:${group.id}'] ?? '';
  for (final option in group.options) {
    if (option.id == value) return uiTraditional(option.name);
  }
  return group.options.isEmpty ? '全部' : uiTraditional(group.options.first.name);
}
