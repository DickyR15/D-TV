import 'dart:math';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'app_layout.dart';
import 'back_safe_dialog.dart';
import 'horizontal_drag_scroll.dart';
import 'models.dart';
import 'remote_widgets.dart';
import 'ui_localization.dart';

/// Episodes per segment chip (1-30, 31-60, …). The grid below the
/// chips only ever shows the selected segment's episodes.
const episodePageSize = 30;

/// Number of segment chips needed for [episodeCount] episodes.
/// 30 or fewer episodes need no segment row at all.
int episodeSegmentCount(int episodeCount) => episodeCount <= 0
    ? 0
    : (episodeCount + episodePageSize - 1) ~/ episodePageSize;

/// Segment index containing the episode at [index] in the list.
int episodeSegmentForIndex(int index) =>
    index <= 0 ? 0 : index ~/ episodePageSize;

/// Episodes in display order: 正序 keeps the source order, 倒序
/// shows the latest episode first. Playback order is untouched —
/// callers map a tapped display index back with
/// [episodeOriginalIndex] before playing. Date-named episodes
/// reverse the same way, so the newest date leads.
List<Episode> orderedEpisodes(
  List<Episode> episodes, {
  required bool reversed,
}) => reversed ? episodes.reversed.toList() : episodes;

/// Index into the original (playback-order) list for the episode
/// shown at [displayIndex] in a list of [length] episodes.
int episodeOriginalIndex(
  int displayIndex, {
  required int length,
  required bool reversed,
}) => reversed ? length - 1 - displayIndex : displayIndex;

/// Display index of the episode at [originalIndex] in a list of
/// [length] episodes; the inverse of [episodeOriginalIndex].
int episodeDisplayIndex(
  int originalIndex, {
  required int length,
  required bool reversed,
}) => episodeOriginalIndex(originalIndex, length: length, reversed: reversed);

/// Chip label for one segment, using the actual episode numbers so a
/// partial last segment reads e.g. "181-204", not "181-210".
String episodeSegmentLabel(List<Episode> episodes, int segment) {
  final start = segment * episodePageSize;
  final end = min(start + episodePageSize, episodes.length) - 1;
  if (start < 0 || end < start) return '';
  final first = episodes[start].number;
  final last = episodes[end].number;
  return first == last ? '$first' : '$first-$last';
}

/// Language/version keywords marking an episode title as a version
/// option （英語版 / 國語版 / 中字版 …) rather than an episode number.
const _episodeVersionKeywords = [
  '英語', '英语', '英文', '英配',
  '國語', '国语', '普通話', '普通话', '國配', '国配',
  '粵語', '粤语', '日語', '日语', '韓語', '韩语', '台語', '台语',
  '雙語', '双语', '原聲', '原声', '中字', '字幕', '配音', '版',
];

/// Display label for a language/version episode option, or null when
/// [episode]'s title is a plain episode marker （第N集 / pure number /
/// 正片 / 全集） that should keep rendering as its number. Movie
/// entries on some sources carry one option per language/version
/// instead of episodes; those labels must reach the buttons instead
/// of a synthetic 第1集/第2集.
String? episodeVersionLabel(Episode episode) {
  final title = episode.title.trim();
  if (title.isEmpty) return null;
  if (RegExp(r'^\d+$').hasMatch(title)) return null;
  if (RegExp(r'^第\s*\d+\s*[集話话期回]$').hasMatch(title)) return null;
  // 國語第1集 is a language route of an episode, not a version
  // option: it renders as a number (language-prefixed only when
  // merged routes repeat the number, see [episodeButtonLabels]).
  if (RegExp(r'第\s*\d+\s*[集話话期回]').hasMatch(title)) return null;
  if (title == '正片' || title == '全集') return null;
  if (!_episodeVersionKeywords.any(title.contains)) return null;
  return uiTraditional(title);
}

/// Full raw episode label: the version label when present, otherwise a
/// meaningful raw title (variety parts such as 第1期上/第1期加更 or
/// date-named specials) so same-期 parts stay distinguishable. Plain
/// episode markers keep rendering as numbers. Used for semantics,
/// tooltips and player titles where the complete name fits; the
/// episode buttons themselves follow [episodeButtonLabels] (pure
/// numbers for a multi-episode list, Chen 2026-12-24), so the raw
/// episode name survives only here and in playback titles/history.
String? episodeFullLabel(Episode episode) {
  final version = episodeVersionLabel(episode);
  if (version != null) return version;
  final title = episode.title.trim();
  if (title.isEmpty) return null;
  if (RegExp(r'^\d+$').hasMatch(title)) {
    // A bare date title (20250101) is a date-named episode, not a number.
    final date = RegExp(r'^(?:19|20)\d{2}(\d{2})(\d{2})$').firstMatch(title);
    if (date == null) return null;
    final month = int.parse(date.group(1)!);
    final day = int.parse(date.group(2)!);
    if (month < 1 || month > 12 || day < 1 || day > 31) return null;
    return title;
  }
  if (RegExp(r'^第\s*\d+\s*[集話话期回]$').hasMatch(title)) return null;
  // A single-feature 正片/全集 keeps its name instead of a synthetic
  // 第1集 in semantics, tooltips and the player title.
  if (title == '正片' || title == '全集') return title;
  if (RegExp(
    r'^(?:標清|标清|高清|超清|超高清|藍光|蓝光|sd|hd|fhd|uhd)?'
    r'(?:4320|2160|1440|1080|720|576|540|480|360|240|180|144)p?$',
    caseSensitive: false,
  ).hasMatch(title.replaceAll(' ', ''))) {
    return null;
  }
  return uiTraditional(title);
}

/// Short label for one episode button in a single-episode context.
/// List surfaces must use [episodeButtonLabels] instead: whether a
/// name may show depends on the whole list （多集純數字）, not on one
/// episode alone. The full name remains via [episodeFullLabel].
String? episodeDisplayLabel(Episode episode) =>
    episodeButtonLabels([episode]).first;

/// Identifiable date label for a date-named variety episode, or null
/// when the title is not date-led. Date episodes keep their date
/// (compressed to MM/DD plus the distinguishing part) instead of a
/// bare position number, because the date is the episode identity:
/// 第20261010期上 -> 10/10 上， 260905回顧特輯 -> 09/05 回顧特輯，
/// 2026-09-05加更 -> 09/05 加更.
String? episodeDateLabel(Episode episode) {
  final title = episode.title.trim();
  if (title.isEmpty) return null;
  final traditional = uiTraditional(title);
  final shortened = shortenEpisodeDateLabel(traditional);
  // shortenEpisodeDateLabel returns the input unchanged when no valid
  // date prefix is present; only a real compression counts as a date.
  if (shortened == traditional) return null;
  return shortened;
}

/// Compresses a leading date in [label] to MM/DD. Returns [label]
/// unchanged when no valid date prefix is present.
String shortenEpisodeDateLabel(String label) {
  String? build(String month, String day, String rest) {
    final m = int.tryParse(month) ?? 0;
    final d = int.tryParse(day) ?? 0;
    if (m < 1 || m > 12 || d < 1 || d > 31) return null;
    rest = rest.trim();
    return rest.isEmpty ? '$month/$day' : '$month/$day $rest';
  }

  // 第20260905期回顧特輯 / 第20261010期上
  var match = RegExp(
    r'^第\s*(?:19|20)\d{2}(\d{2})(\d{2})\s*期\s*(.*)$',
  ).firstMatch(label);
  if (match != null) {
    return build(match.group(1)!, match.group(2)!, match.group(3)!) ?? label;
  }
  // 20261010第1期上 / 20260905回顧特輯 / 20260905
  match = RegExp(r'^(?:19|20)\d{2}(\d{2})(\d{2})(.*)$').firstMatch(label);
  if (match != null && !RegExp(r'^\d').hasMatch(match.group(3)!)) {
    return build(match.group(1)!, match.group(2)!, match.group(3)!) ?? label;
  }
  // 260905回顧特輯 / 261030直播回放 (YYMMDD)
  match = RegExp(r'^\d{2}(\d{2})(\d{2})([^\d].*)$').firstMatch(label);
  if (match != null) {
    return build(match.group(1)!, match.group(2)!, match.group(3)!) ?? label;
  }
  // 2026-09-05加更 / 2026/9/5 上 / 第2026年9月5日期下
  match = RegExp(
    r'^第?\s*(?:19|20)\d{2}\s*[-/年]\s*(\d{1,2})\s*[-/月]\s*(\d{1,2})\s*日?\s*期?\s*(.*)$',
  ).firstMatch(label);
  if (match != null) {
    final month = match.group(1)!.padLeft(2, '0');
    final day = match.group(2)!.padLeft(2, '0');
    return build(month, day, match.group(3)!) ?? label;
  }
  return label;
}

/// Suffix for player/detail titles: the full label when present,
/// otherwise the plain 第N集 marker.
String episodeOptionLabel(Episode episode) =>
    episodeFullLabel(episode) ?? '第 ${episode.number} 集';

/// True when every episode is a language/version option （國語版/
/// 粵語版/中字…, optionally beside a plain 正片/全集）, so the list
/// reads as 片源 options (like an ikanbot movie) not episodes.
bool episodesAreVersionOptions(List<Episode> episodes) =>
    episodes.isNotEmpty &&
    episodes.any((episode) => episodeVersionLabel(episode) != null) &&
    episodes.every(
      (episode) =>
          episodeVersionLabel(episode) != null ||
          episode.title.trim() == '正片' ||
          episode.title.trim() == '全集',
    );

/// Language keywords specific enough to name a language-split route.
/// Generic 版/字幕/配音 are excluded: they do not say which language.
const _episodeLanguageKeywords = [
  '英語', '英语', '英文', '英配',
  '國語', '国语', '普通話', '普通话', '國配', '国配',
  '粵語', '粤语', '日語', '日语', '韓語', '韩语', '台語', '台语',
  '雙語', '双语', '原聲', '原声', '中字',
];

String? _episodeLanguageKeyword(String text) {
  for (final keyword in _episodeLanguageKeywords) {
    if (text.contains(keyword)) return uiTraditional(keyword);
  }
  return null;
}

/// Button label per episode, aligned with [episodes]; null renders
/// the pure episode number. Chen 2026-12-24, all sources:
///
/// - Multi-episode lists show pure numbers (1, 2, 3…), never episode
///   names — 黃果AI 第1集顯示 1、其餘顯示集名 was the reported defect.
/// - A list split by language/version （國語版/粵語版/中字…) shows the
///   language/version name; when language routes are merged into one
///   list and episode numbers repeat, the language from the title or
///   the play-line label prefixes the number （國語1/粵語1).
/// - A single episode needs no number: 正片/全集， a language name, a
///   date, or its own episode/feature name shows instead. A plain
///   第1集/quality marker still renders as the number.
/// - Date-named variety episodes keep an identifiable MM/DD label
///   (plus 上/下/加更…) in multi-episode lists too: the date is the
///   identity, a position number would not tell two 期 apart.
/// - [movieOptions] （片源 choices, e.g. an ikanbot movie) keeps the
///   source's own option name when it is not a language label.
///
/// Raw titles are untouched, so playback titles, tooltips/semantics
/// ([episodeFullLabel]) and watch history keep the full name.
List<String?> episodeButtonLabels(
  List<Episode> episodes, {
  bool movieOptions = false,
}) {
  if (episodes.isEmpty) return const [];
  if (movieOptions || episodesAreVersionOptions(episodes)) {
    return [
      for (final episode in episodes)
        episodeVersionLabel(episode) ??
            (episode.title.trim().isEmpty
                ? null
                : uiTraditional(episode.title.trim())),
    ];
  }
  if (episodes.length == 1) {
    final episode = episodes.single;
    final full = episodeFullLabel(episode);
    if (full == null) return const [null];
    return [episodeDateLabel(episode) ?? full];
  }
  final numberCounts = <int, int>{};
  for (final episode in episodes) {
    numberCounts[episode.number] = (numberCounts[episode.number] ?? 0) + 1;
  }
  return [
    for (final episode in episodes)
      if ((numberCounts[episode.number] ?? 0) > 1)
        switch (_episodeLanguageKeyword(episode.title) ??
            _episodeLanguageKeyword(episode.playLine)) {
          final keyword? => '$keyword${episode.number}',
          null => episodeDateLabel(episode),
        }
      else
        episodeDateLabel(episode),
  ];
}

class EpisodeRangeBar extends StatefulWidget {
  const EpisodeRangeBar({
    super.key,
    required this.episodes,
    required this.page,
    required this.onLocate,
    this.onSelectSegment,
    this.currentNumber,
    this.title = '選集',
    this.note = '',
    this.movieOptions = false,
    this.reversedOrder = false,
    this.onToggleOrder,
  });

  /// Episodes already in display order (see [orderedEpisodes]);
  /// segment labels, jump and locate all work in that order.
  final List<Episode> episodes;
  final int page;

  /// Jump/locate: switch segment and move focus/scroll to the episode.
  final ValueChanged<int> onLocate;

  /// Segment chip selection: switch segment only, keeping focus on the
  /// chip so a TV remote can keep browsing segments, then move down
  /// into the episode grid. Falls back to [onLocate] when unset.
  final ValueChanged<int>? onSelectSegment;
  final int? currentNumber;
  final String title;
  final String note;
  final bool movieOptions;

  /// Whether [episodes] is currently shown 倒序 (latest first).
  final bool reversedOrder;

  /// 正序／倒序 toggle. Null hides the toggle (player episode panel,
  /// download picker, movie 片源 options).
  final VoidCallback? onToggleOrder;

  @override
  State<EpisodeRangeBar> createState() => _EpisodeRangeBarState();
}

class _EpisodeRangeBarState extends State<EpisodeRangeBar> {
  // Explicit focus nodes per segment chip, like the season chips, so
  // TV D-pad traversal lands deterministically on the chip row.
  final Map<int, FocusNode> _segmentFocusNodes = {};
  final _segmentScroll = ScrollController();

  FocusNode _segmentFocusNode(int segment) => _segmentFocusNodes.putIfAbsent(
    segment,
    () => FocusNode(debugLabel: 'episode-segment-$segment'),
  );

  @override
  void dispose() {
    _segmentScroll.dispose();
    for (final node in _segmentFocusNodes.values) {
      node.dispose();
    }
    _segmentFocusNodes.clear();
    super.dispose();
  }

  Future<void> _jump(BuildContext context) async {
    final controller = TextEditingController();
    final television = AppLayout.isTelevision(context);
    String? error;
    final index = await showDialog<int>(
      context: context,
      builder: (context) => StatefulBuilder(
        builder: (context, setState) {
          void submit() {
            final number = int.tryParse(controller.text.trim());
            final found = widget.episodes.indexWhere(
              (episode) => episode.number == number,
            );
            if (found < 0) {
              setState(
                () => error = widget.movieOptions
                    ? '沒有找到這個片源選項'
                    : '沒有找到這一集，請輸入已有集數',
              );
            } else {
              Navigator.pop(context, found);
            }
          }

          final dialog = AlertDialog(
            title: Text(widget.movieOptions ? '跳轉到指定片源' : '跳轉到指定集數'),
            content: TextField(
              controller: controller,
              autofocus: true,
              keyboardType: TextInputType.number,
              inputFormatters: [FilteringTextInputFormatter.digitsOnly],
              decoration: InputDecoration(
                labelText: widget.movieOptions ? '片源順序' : '集數',
                errorText: error,
              ),
              onSubmitted: (_) => submit(),
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(context),
                child: const Text('取消'),
              ),
              FilledButton(
                onPressed: submit,
                child: Text(widget.movieOptions ? '跳至該片源' : '跳至該集'),
              ),
            ],
          );
          return television
              ? BackSafeDialog(
                  autofocus: false,
                  child: RemoteTextInput(child: dialog),
                )
              : dialog;
        },
      ),
    );
    controller.dispose();
    if (index != null && context.mounted) widget.onLocate(index);
  }

  @override
  Widget build(BuildContext context) {
    final count = episodeSegmentCount(widget.episodes.length);
    final selected = count == 0 ? 0 : widget.page.clamp(0, count - 1);
    final current = widget.episodes.indexWhere(
      (episode) => episode.number == widget.currentNumber,
    );
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 6),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  [
                    widget.title,
                    widget.movieOptions
                        ? '${widget.episodes.length} 個選項'
                        : '${widget.episodes.length} 集',
                    if (widget.note.isNotEmpty) widget.note,
                  ].join(' · '),
                  style: Theme.of(context).textTheme.titleMedium,
                ),
              ),
              if (widget.onToggleOrder != null &&
                  !widget.movieOptions &&
                  widget.episodes.length > 1)
                Semantics(
                  button: true,
                  label:
                      '集數排序：${widget.reversedOrder ? '倒序' : '正序'}，'
                      '點按切換為${widget.reversedOrder ? '正序' : '倒序'}',
                  child: TextButton.icon(
                    key: const ValueKey('episode-order-toggle'),
                    onPressed: widget.onToggleOrder,
                    icon: const Icon(Icons.swap_vert_rounded, size: 18),
                    label: Text(widget.reversedOrder ? '倒序' : '正序'),
                  ),
                ),
              if (current >= 0)
                TextButton(
                  onPressed: () => widget.onLocate(current),
                  child: Text(widget.movieOptions ? '回到目前片源' : '回到目前集數'),
                ),
              IconButton(
                tooltip: widget.movieOptions ? '跳至指定片源' : '跳至指定集數',
                onPressed: widget.episodes.isEmpty
                    ? null
                    : () => _jump(context),
                icon: const Icon(Icons.pin_outlined),
              ),
            ],
          ),
          // Segment chips only when there is more than one segment:
          // a short series shows its episodes directly, no chip row.
          if (count > 1)
            Padding(
              padding: const EdgeInsets.only(top: 6, bottom: 2),
              // Many segments overflow the row: mouse drag + wheel +
              // touch all scroll it sideways (1.0.14); TV focus on
              // the chips is unchanged.
              child: HorizontalDragScroll(
                controller: _segmentScroll,
                child: SingleChildScrollView(
                  controller: _segmentScroll,
                  scrollDirection: Axis.horizontal,
                  child: Row(
                  children: [
                    for (var segment = 0; segment < count; segment++)
                      Padding(
                        padding: EdgeInsets.only(
                          right: segment == count - 1 ? 0 : 8,
                        ),
                        child: _segmentChip(context, segment, selected),
                      ),
                    ],
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }

  Widget _segmentChip(BuildContext context, int segment, int selected) {
    final label = episodeSegmentLabel(widget.episodes, segment);
    final isSelected = segment == selected;
    final colors = Theme.of(context).colorScheme;
    return RemoteTarget(
      key: ValueKey('episode-segment-$segment'),
      focusNode: _segmentFocusNode(segment),
      label: widget.movieOptions ? '片源 $label' : '第 $label 集',
      selected: isSelected,
      outlined: true,
      radius: 10,
      borderWidth: 2,
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
      onPressed: () {
        final select = widget.onSelectSegment;
        if (select != null) {
          select(segment);
        } else {
          widget.onLocate(segment * episodePageSize);
        }
      },
      child: Text(
        label,
        style: TextStyle(
          fontSize: 15,
          fontWeight: isSelected ? FontWeight.w700 : FontWeight.w500,
          color: isSelected ? colors.onSecondaryContainer : colors.onSurface,
        ),
      ),
    );
  }
}

class EpisodeBrowser extends StatefulWidget {
  const EpisodeBrowser({
    super.key,
    required this.episodes,
    required this.onSelected,
    this.currentNumber,
    this.selectedNumbers,
    this.keyPrefix = 'episode',
    this.title = '選集',
    this.note = '',
    this.movieOptions = false,
    this.compact = false,
    this.onExitLeft,
    this.reversedOrder = false,
    this.onToggleOrder,
  });

  /// Episodes already in display order (see [orderedEpisodes]);
  /// [onSelected] reports the display index.
  final List<Episode> episodes;
  final ValueChanged<int> onSelected;
  final int? currentNumber;
  final Set<int>? selectedNumbers;
  final String keyPrefix;
  final String title;
  final String note;
  final bool movieOptions;
  final bool compact;
  final VoidCallback? onExitLeft;

  /// Whether [episodes] is currently shown 倒序 (latest first).
  final bool reversedOrder;

  /// 正序／倒序 toggle shown in the range bar; null hides it.
  final VoidCallback? onToggleOrder;
  @override
  State<EpisodeBrowser> createState() => _EpisodeBrowserState();
}

class _EpisodeBrowserState extends State<EpisodeBrowser> {
  final _scroll = ScrollController();
  final _compactRangeScroll = ScrollController();
  String _layout = '';
  int get _pageSize => episodePageSize;
  late int _page =
      max(
        0,
        widget.episodes.indexWhere((e) => e.number == widget.currentNumber),
      ) ~/
      _pageSize;
  int? _located;

  @override
  void didUpdateWidget(EpisodeBrowser oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.currentNumber != widget.currentNumber ||
        oldWidget.reversedOrder != widget.reversedOrder) {
      // Toggling 正序／倒序 keeps the current episode on screen:
      // jump to the segment that contains it in the new order
      // instead of staying on the same segment number.
      _page =
          max(
            0,
            widget.episodes.indexWhere(
              (episode) => episode.number == widget.currentNumber,
            ),
          ) ~/
          _pageSize;
      _located = null;
    }
    _page = _page.clamp(0, max(0, (widget.episodes.length - 1) ~/ _pageSize));
  }

  @override
  void dispose() {
    _scroll.dispose();
    _compactRangeScroll.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (widget.compact) return _continuousGrid(context);
    final pageSize = _pageSize;
    _page = _page.clamp(0, max(0, (widget.episodes.length - 1) ~/ pageSize));
    final start = _page * pageSize;
    final visible = widget.episodes.skip(start).take(pageSize).toList();
    // Labels are decided on the whole list （多集純數字/語種/日期）,
    // never on the visible segment alone.
    final labels = episodeButtonLabels(
      widget.episodes,
      movieOptions: widget.movieOptions,
    );
    final formFactor = AppLayout.formFactorOf(context);
    final television = formFactor == FormFactor.television;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        EpisodeRangeBar(
          episodes: widget.episodes,
          page: _page,
          title: widget.title,
          note: widget.note,
          currentNumber: widget.currentNumber,
          movieOptions: widget.movieOptions,
          reversedOrder: widget.reversedOrder,
          onToggleOrder: widget.onToggleOrder,
          onLocate: (index) => setState(() {
            _page = episodeSegmentForIndex(index);
            _located = widget.episodes[index].number;
          }),
          // Chip selection keeps focus on the chip (no autofocus steal
          // into the grid); D-pad down then enters the segment's grid.
          onSelectSegment: (segment) => setState(() {
            _page = segment;
            _located = null;
          }),
        ),
        Expanded(
          child: LayoutBuilder(
            builder: (context, constraints) {
              final digits = visible.fold<int>(
                widget.movieOptions ? 7 : 1,
                (value, episode) =>
                    max(value, episode.number.toString().length),
              );
              final scale = MediaQuery.textScalerOf(context);
              final maxColumns = switch (formFactor) {
                FormFactor.phone => 6,
                FormFactor.pad => 12,
                FormFactor.window => 24,
                FormFactor.television => 12,
              };
              final columns =
                  ((constraints.maxWidth - (widget.compact ? 8 : 36)) /
                          max(
                            widget.compact
                                ? 64
                                : television
                                ? 100
                                : 82,
                            scale.scale(widget.compact ? 18 : 20) *
                                    digits *
                                    .65 +
                                (widget.compact ? 28 : 40),
                          ))
                      .floor()
                      .clamp(
                        widget.compact ? 4 : 1,
                        widget.compact && formFactor == FormFactor.phone
                            ? 6
                            : maxColumns,
                      );
              final extent = max(
                widget.compact ? 46.0 : 56.0,
                scale.scale(widget.compact ? 18 : 20) +
                    (widget.compact ? 24 : 30),
              );
              final target = max(
                0,
                visible.indexWhere(
                  (episode) =>
                      episode.number == (_located ?? widget.currentNumber),
                ),
              );
              final layout =
                  '$_page:$_located:${widget.currentNumber}:${widget.reversedOrder}:$columns:$extent:${constraints.maxHeight}';
              if (layout != _layout) {
                _layout = layout;
                WidgetsBinding.instance.addPostFrameCallback((_) {
                  if (!mounted || !_scroll.hasClients || _layout != layout) {
                    return;
                  }
                  _scroll.jumpTo(
                    (18 +
                            target ~/ columns * (extent + 8) -
                            constraints.maxHeight / 2 +
                            extent / 2)
                        .clamp(0.0, _scroll.position.maxScrollExtent),
                  );
                });
              }
              return RemoteGrid(
                key: ValueKey(
                  'episode-page-$_page-$_located-${widget.reversedOrder}',
                ),
                controller: _scroll,
                autofocus: television && _located != null,

                onExitLeft: widget.onExitLeft,
                initialIndex: target,
                itemKeys: visible
                    .map((episode) => '${episode.number}')
                    .toList(),
                columns: columns,
                itemExtent: extent,
                spacing: widget.compact ? 6 : 8,
                padding: widget.compact
                    ? const EdgeInsets.fromLTRB(4, 4, 4, 12)
                    : const EdgeInsets.fromLTRB(18, 2, 18, 18),
                itemBuilder: (_, index, node, onFocus) {
                  final episode = visible[index];
                  return RemoteEpisodeButton(
                    key: ValueKey('${widget.keyPrefix}-${episode.number}'),
                    number: episode.number,
                    displayLabel: labels[start + index],
                    fullLabel: episodeFullLabel(episode),
                    vip: episode.vip,
                    compact: widget.compact,
                    current:
                        widget.selectedNumbers?.contains(episode.number) ??
                        episode.number == widget.currentNumber,
                    focusNode: node,
                    onFocus: onFocus,
                    onPressed: () => widget.onSelected(start + index),
                  );
                },
              );
            },
          ),
        ),
      ],
    );
  }

  Widget _compactRangeSelector({required int target, required int pageCount}) {
    if (pageCount <= 1) return const SizedBox.shrink();
    final colors = Theme.of(context).colorScheme;
    final selectedPage = (target ~/ episodePageSize).clamp(0, pageCount - 1);
    return SizedBox(
      height: 34,
      child: HorizontalDragScroll(
        controller: _compactRangeScroll,
        child: ListView.separated(
        controller: _compactRangeScroll,
        padding: const EdgeInsets.fromLTRB(4, 2, 4, 3),
        scrollDirection: Axis.horizontal,
        itemCount: pageCount,
        separatorBuilder: (_, _) => const SizedBox(width: 6),
        itemBuilder: (context, page) {
          final start = page * episodePageSize;
          final selected = page == selectedPage;
          return OutlinedButton(
            style: OutlinedButton.styleFrom(
              minimumSize: const Size(0, 28),
              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
              padding: const EdgeInsets.symmetric(horizontal: 10),
              foregroundColor: selected ? colors.onPrimary : colors.onSurface,
              backgroundColor: selected ? colors.primary : Colors.transparent,
              side: BorderSide(
                color: selected ? colors.primary : colors.outlineVariant,
              ),
              textStyle: const TextStyle(fontSize: 12),
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(7),
              ),
            ),
            onPressed: () {
              setState(() {
                _located = widget.episodes[start].number;
              });
            },
            child: Text(episodeSegmentLabel(widget.episodes, page)),
          );
        },
        ),
      ),
    );
  }

  Widget _continuousGrid(BuildContext context) => LayoutBuilder(
    builder: (context, constraints) {
      final labels = episodeButtonLabels(
        widget.episodes,
        movieOptions: widget.movieOptions,
      );
      final formFactor = AppLayout.formFactorOf(context);
      final television = formFactor == FormFactor.television;
      final scale = MediaQuery.textScalerOf(context);
      final digits = widget.episodes.fold<int>(
        widget.movieOptions ? 7 : 1,
        (value, episode) => max(value, episode.number.toString().length),
      );
      final minimum = max(40.0, scale.scale(14) * digits * .62 + 22);
      final maxColumns = switch (formFactor) {
        FormFactor.phone => 6,
        FormFactor.pad => 12,
        FormFactor.window => 24,
        FormFactor.television => 12,
      };
      final columns = ((constraints.maxWidth - 12) / minimum).floor().clamp(
        formFactor == FormFactor.phone ? 3 : 5,
        maxColumns,
      );
      final extent = max(34.0, scale.scale(14) + 18);
      final target = max(
        0,
        widget.episodes.indexWhere(
          (episode) => episode.number == (_located ?? widget.currentNumber),
        ),
      );
      final pageCount = episodeSegmentCount(widget.episodes.length);
      final layout =
          'compact:${widget.episodes.length}:$_located:${widget.currentNumber}:${widget.reversedOrder}:$columns:$extent:${constraints.maxHeight}';
      if (layout != _layout) {
        _layout = layout;
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (!mounted || !_scroll.hasClients || _layout != layout) return;
          _scroll.jumpTo(
            (target ~/ columns * (extent + 6) -
                    constraints.maxHeight / 2 +
                    extent / 2)
                .clamp(0.0, _scroll.position.maxScrollExtent),
          );
        });
      }
      return Column(
        children: [
          _compactRangeSelector(target: target, pageCount: pageCount),
          Expanded(
            child: RemoteGrid(
              key: ValueKey(
                'episode-continuous-$_located-${widget.reversedOrder}',
              ),
              controller: _scroll,
              autofocus: television && _located != null,

              onExitLeft: widget.onExitLeft,
              initialIndex: target,
              itemKeys: widget.episodes
                  .map((episode) => '${episode.number}')
                  .toList(),
              columns: columns,
              itemExtent: extent,
              spacing: 5,
              padding: const EdgeInsets.fromLTRB(4, 6, 4, 4),
              itemBuilder: (_, index, node, onFocus) {
                final episode = widget.episodes[index];
                return RemoteEpisodeButton(
                  key: ValueKey('${widget.keyPrefix}-${episode.number}'),
                  number: episode.number,
                  displayLabel: labels[index],
                  fullLabel: episodeFullLabel(episode),
                  vip: episode.vip,
                  compact: true,
                  current:
                      widget.selectedNumbers?.contains(episode.number) ??
                      episode.number == widget.currentNumber,
                  focusNode: node,
                  onFocus: onFocus,
                  onPressed: () => widget.onSelected(index),
                );
              },
            ),
          ),
        ],
      );
    },
  );
}
