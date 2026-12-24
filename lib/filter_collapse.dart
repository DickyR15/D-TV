/// Presentation convergence for long sort/filter option groups
/// (Chen 2026-12-21: 4K影視/ppnix 地區/年份清單太長，參考可可影視）.
///
/// 可可影視's own site rows stay short （地區約 22 項、年份為近十年
/// 加年代桶）, so its panel is scannable at a glance. 4K影視 (地區
/// 54、年份 79) and ppnix （國家/年年代數十項） list every value the
/// site offers; deleting options would make some site listings
/// unreachable, so long groups instead show the first
/// [filterOptionCollapseLimit] options (site order: common areas /
/// recent years first) plus the current selection, with an
/// 展開全部 toggle revealing the rest in place. Every site option
/// stays reachable; only the initial presentation is converged.
const filterOptionCollapseLimit = 24;

bool filterOptionsNeedCollapse(int count) => count > filterOptionCollapseLimit;

/// The options to render for one group. When [expanded] is false
/// and the group is long, only the first
/// [filterOptionCollapseLimit] options are returned, plus the
/// selected option (at [selectedIndex]) when it sits beyond the
/// cut, so the current pick is never hidden.
List<T> collapsedFilterOptions<T>(
  List<T> options, {
  required bool expanded,
  int selectedIndex = -1,
}) {
  if (expanded || !filterOptionsNeedCollapse(options.length)) {
    return options;
  }
  final visible = options.take(filterOptionCollapseLimit).toList();
  if (selectedIndex >= filterOptionCollapseLimit &&
      selectedIndex < options.length) {
    visible.add(options[selectedIndex]);
  }
  return visible;
}
