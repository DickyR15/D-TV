import 'package:flutter/material.dart';

import 'catalog_sort.dart';
import 'app_layout.dart';
import 'playback_failure_panel.dart';
import 'television_action_dialog.dart';

String _formatLoadedCount(int count) => count.toString().replaceAllMapped(
  RegExp(r'\B(?=(\d{3})+(?!\d))'),
  (_) => ',',
);

Future<CatalogView?> chooseCatalogView(
  BuildContext context,
  CatalogView current, {
  Set<CatalogSort>? availableSorts,
  bool showReleaseFilter = true,
  int? loadedCount,
}) {
  if (AppLayout.isTelevision(context)) {
    final sorts = availableSorts ?? CatalogSort.values.toSet();
    return showDialog<CatalogView>(
      context: context,
      builder: (dialogContext) => TelevisionActionDialog(
        title: '排序與篩選',
        message: loadedCount == null ? '' : '目前已載入 ${_formatLoadedCount(loadedCount)} 部',
        initialActionId: 'sort-${current.sort.name}',
        actions: [
          for (final sort in CatalogSort.values.where(sorts.contains))
            PlaybackFailureAction(
              id: 'sort-${sort.name}', label: '排序：${sort.label}',
              icon: Icons.sort_rounded, selected: current.sort == sort,
              onPressed: () => Navigator.pop(dialogContext, current.copyWith(sort: sort)),
            ),
          if (showReleaseFilter)
            for (final entry in const {'': '全部', 'ongoing': '連載中', 'finished': '已完結', 'unknown': '未知'}.entries)
              PlaybackFailureAction(
                id: 'release-${entry.key}', label: '連載狀態：${entry.value}',
                icon: Icons.filter_list_rounded, selected: current.release == entry.key,
                onPressed: () => Navigator.pop(dialogContext, current.copyWith(release: entry.key)),
              ),
          PlaybackFailureAction(id: 'cancel', label: '取消', icon: Icons.arrow_back_rounded,
              onPressed: () => Navigator.pop(dialogContext)),
        ],
      ),
    );
  }
  return showModalBottomSheet<CatalogView>(
  context: context,
  showDragHandle: true,
  isScrollControlled: true,
  useSafeArea: true,
  builder: (context) {
    final sorts = availableSorts ?? CatalogSort.values.toSet();
    var selected = current;
    return StatefulBuilder(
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
            const SizedBox(height: 16),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final sort in CatalogSort.values.where(sorts.contains))
                  ChoiceChip(
                    label: Text(sort.label),
                    selected: selected.sort == sort,
                    onSelected: (_) => Navigator.pop(
                      context,
                      selected.copyWith(sort: sort),
                    ),
                  ),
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
                  ChoiceChip(
                    label: Text(entry.value),
                    selected: selected.release == entry.key,
                    onSelected: (_) => Navigator.pop(
                      context,
                      selected.copyWith(release: entry.key),
                    ),
                  ),
                ],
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
    );
  },
);
}
