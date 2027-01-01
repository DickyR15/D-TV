import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'horizontal_drag_scroll.dart';
import 'remote_widgets.dart';
import 'ui_localization.dart';

/// One TMDB cast member shown on the detail page of general sources.
/// The TMDB API credential never reaches Dart: the native core performs
/// the search/credits lookup and returns only display data.
class TmdbCastMember {
  const TmdbCastMember({
    required this.name,
    this.character = '',
    this.profileUrl = '',
  });

  final String name;
  final String character;

  /// Avatar on the TMDB image CDN, or empty when TMDB has no profile
  /// photo (the UI then shows a surname-initial circle instead).
  final String profileUrl;

  factory TmdbCastMember.fromJson(Map<String, dynamic> json) => TmdbCastMember(
    name: cleanCastName(json['name'] as String? ?? ''),
    character: cleanCastName(json['character'] as String? ?? ''),
    profileUrl: tmdbAvatarUrl(json['profileUrl'] as String? ?? ''),
  );
}

/// Sources that get the TMDB cast row: the general primary sources.
/// Hongguo keeps its existing detail page untouched and restricted
/// sources never query TMDB. The native core enforces the same list.
bool tmdbCastEligibleSource(String source) => const {
  'hanxiaoquan',
  'duoduo',
  'ikanbot',
  'fourkvm',
  'kkys',
  'xykk',
  'nunuyy',
  'ppnix',
  'gimyai',
  'maple',
}.contains(source);

/// Allowlist for avatar URLs: only the TMDB image CDN and Douban's
/// photo CDN over HTTPS. Anything else is dropped so the UI falls
/// back to the initial avatar instead of loading an arbitrary host
/// from metadata.
String tmdbAvatarUrl(String value) {
  final uri = Uri.tryParse(value.trim());
  if (uri == null || uri.scheme != 'https') return '';
  final tmdb = uri.host == 'image.tmdb.org' && uri.path.startsWith('/t/p/');
  final douban =
      RegExp(r'^img\d+\.doubanio\.com$').hasMatch(uri.host) &&
      uri.path.startsWith('/view/');
  if (!tmdb && !douban) return '';
  return uri.toString();
}

/// Cast lookup result with its data source for attribution:
/// 'tmdb' or 'douban' (fallback when TMDB coverage is thin).
class CastResult {
  const CastResult(this.items, this.source);
  final List<TmdbCastMember> items;
  final String source;
  static const empty = CastResult([], '');
}

/// Strips label punctuation and whitespace clinging to the edges of a
/// cast name (Chen 2026-12-21: 楓林網 site cast showed ": 郭麒麟"
/// because the 主演 tag's colon rode into the first name). Interior
/// characters (hyphens, apostrophes, middle dots in transliterated
/// names) are untouched. Applied on every cast path: TMDB/Douban
/// JSON, site tags, and the retained cast cache.
String cleanCastName(String value) => value
    .trim()
    .replaceAll(RegExp(r'^[\s:：;；,，、/／|·•\-—_~～]+'), '')
    .replaceAll(RegExp(r'[\s:：;；,，、/／|·•\-—_~～]+$'), '')
    .trim();

/// Surname-initial shown in the circular placeholder avatar: the first
/// character of the name (姓氏首字 for Chinese names), upper-cased for
/// Latin names. Empty names show a neutral placeholder.
String castInitial(String name) {
  final trimmed = cleanCastName(name);
  if (trimmed.isEmpty) return '?';
  final first = String.fromCharCode(trimmed.runes.first);
  return first.toUpperCase();
}

/// Official TMDB attribution notice (TMDB API terms). Shown in small
/// text under the cast row, where the TMDB data appears.
const tmdbAttributionNotice =
    '演員資料來源：TMDB。This product uses the TMDB API but is not '
    'endorsed or certified by TMDB.';
const doubanAttributionNotice = '演員資料來源：豆瓣。';
const siteAttributionNotice = '演員資料來源：站方。';

/// Horizontal main-cast row for the detail page, modelled on the Hope
/// detail layout: circular avatar (photo or surname initial), actor
/// name, and character underneath. Items are focusable so a TV remote
/// can scroll the row; activating one searches the actor across
/// all sources when [onActorTap] is wired (item 2).
class TmdbCastRow extends StatefulWidget {
  const TmdbCastRow({
    super.key,
    required this.cast,
    this.source = 'tmdb',
    this.onActorTap,
    this.onExitLeft,
  });

  final List<TmdbCastMember> cast;
  final String source;
  final ValueChanged<String>? onActorTap;

  /// TV: pressing left on the first cast member leaves the row
  /// (detail page routes it to the 收藏 button in the left
  /// column). Null lets default directional traversal decide.
  final VoidCallback? onExitLeft;

  @override
  State<TmdbCastRow> createState() => _TmdbCastRowState();
}

class _TmdbCastRowState extends State<TmdbCastRow> {
  final _controller = ScrollController();

  /// One focus node per cast slot, grown on demand and kept for
  /// the row's lifetime: the site-cast row is replaced by the
  /// TMDB/Douban row in place, and reusing nodes by index keeps
  /// a TV remote's place instead of dropping focus mid-navigation
  /// (Chen 2027-01-01: 主演陣容 Android TV 遙控器也要左右選).
  final _focusNodes = <FocusNode>[];

  /// Last actor that held focus, tracked through onFocus. The
  /// key handler falls back to it when the primary-focus lookup
  /// misses (cast data replaced under the remote, focus node
  /// momentarily detached), so a left press can never fall
  /// through to geometric traversal and jump out of the row
  /// before the first actor (Chen 2027-01-01 Android TV).
  int? _focusedIndex;

  void _ensureFocusNodes(int count) {
    while (_focusNodes.length < count) {
      _focusNodes.add(FocusNode(debugLabel: 'tmdb-cast-${_focusNodes.length}'));
    }
  }

  @override
  void initState() {
    super.initState();
    _ensureFocusNodes(widget.cast.length);
  }

  @override
  void didUpdateWidget(TmdbCastRow oldWidget) {
    super.didUpdateWidget(oldWidget);
    _ensureFocusNodes(widget.cast.length);
    // Cast replaced by a shorter list while the remote sits past
    // its end: pull focus back to the new last actor instead of
    // leaving it on a slot that no longer exists, where the next
    // left press would escape the row.
    final focused = _focusNodes.indexWhere((n) => n.hasPrimaryFocus);
    if (focused >= widget.cast.length && widget.cast.isNotEmpty) {
      _focusedIndex = widget.cast.length - 1;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && widget.cast.isNotEmpty) {
          _focusNodes[widget.cast.length - 1].requestFocus();
        }
      });
    } else if (_focusedIndex != null && _focusedIndex! >= widget.cast.length) {
      _focusedIndex = widget.cast.isEmpty ? null : widget.cast.length - 1;
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    for (final node in _focusNodes) {
      node.dispose();
    }
    super.dispose();
  }

  /// Explicit left/right movement inside the row. Default
  /// directional traversal alone cannot be trusted here: the
  /// next member may sit outside the viewport, and geometry
  /// could jump to the refresh button or the episode grid
  /// instead of the neighbouring actor. Up/down stay with
  /// default traversal so the row can be entered and left
  /// vertically; left on the first member exits via
  /// [TmdbCastRow.onExitLeft] (or default traversal), and
  /// right on the last member stays put.
  KeyEventResult _handleKey(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    final key = event.logicalKey;
    if (key != LogicalKeyboardKey.arrowLeft &&
        key != LogicalKeyboardKey.arrowRight) {
      return KeyEventResult.ignored;
    }
    var current = _focusNodes.indexWhere(
      (candidate) => candidate.hasPrimaryFocus,
    );
    if (current < 0 || current >= widget.cast.length) {
      final tracked = _focusedIndex;
      if (tracked == null || widget.cast.isEmpty) {
        return KeyEventResult.ignored;
      }
      current = tracked.clamp(0, widget.cast.length - 1).toInt();
    }
    if (key == LogicalKeyboardKey.arrowLeft) {
      if (current == 0) {
        if (widget.onExitLeft == null) return KeyEventResult.ignored;
        widget.onExitLeft!();
        return KeyEventResult.handled;
      }
      _focusedIndex = current - 1;
      _focusNodes[current - 1].requestFocus();
      return KeyEventResult.handled;
    }
    if (current >= widget.cast.length - 1) {
      return KeyEventResult.handled;
    }
    _focusedIndex = current + 1;
    _focusNodes[current + 1].requestFocus();
    return KeyEventResult.handled;
  }

  @override
  Widget build(BuildContext context) {
    final cast = widget.cast;
    final source = widget.source;
    final onActorTap = widget.onActorTap;
    if (cast.isEmpty) return const SizedBox.shrink();
    final colors = Theme.of(context).colorScheme;
    return Padding(
      padding: const EdgeInsets.fromLTRB(20, 12, 20, 4),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.baseline,
            textBaseline: TextBaseline.alphabetic,
            children: [
              Text(
                '主演陣容',
                style: Theme.of(
                  context,
                ).textTheme.titleMedium?.copyWith(fontWeight: FontWeight.w700),
              ),
              const SizedBox(width: 8),
              Text(
                '${cast.length} 位',
                style: TextStyle(color: colors.onSurfaceVariant),
              ),
            ],
          ),
          const SizedBox(height: 10),
          SizedBox(
            height: 100,
            // Many cast members overflow the row: mouse drag and
            // wheel scroll it sideways like the episode chips
            // (Chen 2027-01-01: 主演陣容太多人要可以左右選), and
            // a TV remote moves focus member to member with
            // left/right (Chen 2027-01-01). Every member is built
            // up front in a plain Row instead of a lazy ListView:
            // an off-screen member that does not exist yet cannot
            // receive remote focus, so traversal would stall or
            // jump out of the row at the last visible actor.
            // Cast rows are short (a dozen or so), so building
            // them all costs nothing measurable.
            child: Focus(
              canRequestFocus: false,
              skipTraversal: true,
              onKeyEvent: _handleKey,
              child: HorizontalDragScroll(
                controller: _controller,
                child: SingleChildScrollView(
                  controller: _controller,
                  scrollDirection: Axis.horizontal,
                  child: Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      for (var index = 0; index < cast.length; index++) ...[
                        if (index > 0) const SizedBox(width: 4),
                        _CastItem(
                          member: cast[index],
                          focusNode: _focusNodes[index],
                          onActorTap: onActorTap,
                          onFocus: () => _focusedIndex = index,
                        ),
                      ],
                    ],
                  ),
                ),
              ),
            ),
          ),
          const SizedBox(height: 2),
          Text(
            source == 'douban'
                ? doubanAttributionNotice
                : source == 'site'
                ? siteAttributionNotice
                : tmdbAttributionNotice,
            style: TextStyle(color: colors.onSurfaceVariant, fontSize: 11),
          ),
        ],
      ),
    );
  }
}

class _CastItem extends StatelessWidget {
  const _CastItem({
    required this.member,
    this.focusNode,
    this.onActorTap,
    this.onFocus,
  });

  final TmdbCastMember member;
  final FocusNode? focusNode;
  final ValueChanged<String>? onActorTap;
  final VoidCallback? onFocus;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final name = uiTraditional(member.name);
    final character = uiTraditional(member.character);
    return RemoteTarget(
      key: ValueKey('tmdb-cast-${member.name}'),
      focusNode: focusNode,
      onFocus: onFocus,
      // Centre the focused actor in the row viewport. The
      // default keepVisibleAtEnd only keeps the actor's right
      // edge visible, so walking left the focused actor slid
      // off the left edge and the first actor was never seen
      // before focus exited the row (Chen 2027-01-01).
      scrollAlignment: 0.5,
      scrollAlignmentPolicy: ScrollPositionAlignmentPolicy.explicit,
      label: character.isEmpty ? name : '$name，飾 $character',
      radius: 16,
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 4),
      // Search with the original (site-side) name, not the
      // Traditional display form.
      onPressed: onActorTap == null ? () {} : () => onActorTap!(member.name),
      child: SizedBox(
        width: 64,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            _CastAvatar(member: member),
            const SizedBox(height: 6),
            Text(
              name,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              textAlign: TextAlign.center,
              style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
            ),
            if (character.isNotEmpty)
              Text(
                character,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                textAlign: TextAlign.center,
                style: TextStyle(fontSize: 11, color: colors.onSurfaceVariant),
              ),
          ],
        ),
      ),
    );
  }
}

class _CastAvatar extends StatelessWidget {
  const _CastAvatar({required this.member});

  final TmdbCastMember member;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final initial = CircleAvatar(
      radius: 22,
      backgroundColor: colors.secondaryContainer,
      child: Text(
        castInitial(uiTraditional(member.name)),
        style: TextStyle(
          fontSize: 18,
          fontWeight: FontWeight.w700,
          color: colors.onSecondaryContainer,
        ),
      ),
    );
    if (member.profileUrl.isEmpty) return initial;
    return ClipOval(
      child: Image.network(
        member.profileUrl,
        width: 44,
        height: 44,
        cacheWidth: 132,
        cacheHeight: 132,
        fit: BoxFit.cover,
        // Profile photos are portrait with the face in the upper
        // third; a centre crop cuts foreheads/chins, so bias the
        // crop upward to keep the face centred (Chen 2026-12-31).
        alignment: const Alignment(0, -0.35),
        // A failed avatar download degrades to the initial circle; it
        // must never break the detail page.
        errorBuilder: (_, _, _) => initial,
        loadingBuilder: (context, child, progress) =>
            progress == null ? child : initial,
      ),
    );
  }
}

/// Left-column detail tags with a cast list that duplicates
/// the 主演 tag removed (Chen 2026-12-23 愛看機器人： the
/// actor list chip repeated the 主演： chip below it).
/// Cross-source: any non-主演 tag whose separator-split names
/// mostly overlap the 主演 names is the same list again.
/// When the 主演陣容 row is actually present
/// ([castRowVisible], Chen 2026-12-31) the 主演 tag itself is
/// hidden too, since the row already shows the cast; when the
/// row is absent (still loading, or TMDB/豆瓣/站方 all have no
/// cast) the tag stays, so the names never vanish entirely.
List<String> detailVisibleTags(
  List<String> tags, {
  bool castRowVisible = false,
}) {
  bool isCastTag(String tag) {
    final trimmed = tag.trim();
    return trimmed.startsWith('主演') ||
        trimmed.startsWith('演员') ||
        trimmed.startsWith('演員') ||
        trimmed.startsWith('明星') ||
        trimmed.startsWith('卡司');
  }

  final castNames = siteActorsFromTags(tags).map((m) => m.name).toSet();
  if (castNames.length < 2) {
    return castRowVisible
        ? [
            for (final tag in tags)
              if (!isCastTag(tag)) tag,
          ]
        : tags;
  }
  return [
    for (final tag in tags)
      if ((isCastTag(tag) && !castRowVisible) ||
          (!isCastTag(tag) && !_tagDuplicatesCast(tag, castNames)))
        tag,
  ];
}

bool _tagDuplicatesCast(String tag, Set<String> castNames) {
  final parts = tag
      .split(RegExp(r'[/／,，、;；|]'))
      .map(cleanCastName)
      .where((part) => part.isNotEmpty)
      .toList();
  if (parts.length < 2) return false;
  final overlap = parts.where(castNames.contains).length;
  return overlap >= 2 && overlap * 2 >= parts.length;
}

/// Immediate site-supplied 主演 names parsed from drama tags, shown
/// with initial avatars while TMDB/Douban lookup is still running.
List<TmdbCastMember> siteActorsFromTags(List<String> tags) {
  final items = <TmdbCastMember>[];
  final seen = <String>{};
  for (final tag in tags) {
    final trimmed = tag.trim();
    String? rest;
    for (final prefix in const ['主演', '演员', '演員', '明星', '卡司']) {
      if (trimmed.startsWith(prefix)) {
        rest = trimmed.substring(prefix.length).trim();
      }
    }
    if (rest == null) continue;
    // Punctuation-separated lists keep spaces inside a name
    // (ppnix foreign casts "James Stewart / Kim Novak");
    // whitespace splitting shredded them. Only a separator-free
    // list （韓小圈 legacy) splits on whitespace. Mirrors
    // splitSiteCastNames in the native core.
    final chunk = cleanCastName(rest);
    var parts = chunk.split(RegExp(r'[/／,，、;；|]'));
    if (parts.length <= 1) parts = chunk.split(RegExp(r'\s+'));
    for (final part in parts) {
      final value = cleanCastName(part);
      if (value.isEmpty ||
          seen.contains(value) ||
          value.runes.length > 40 ||
          const {'未知', '內詳', '内详', '暫無', '暂无'}.contains(value)) {
        continue;
      }
      seen.add(value);
      items.add(TmdbCastMember(name: value));
      if (items.length >= 12) return items;
    }
  }
  return items;
}

/// Placeholder row while cast lookup runs, so the detail page does
/// not jump when actors arrive.
class TmdbCastSkeleton extends StatelessWidget {
  const TmdbCastSkeleton({super.key});

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    return Padding(
      padding: const EdgeInsets.fromLTRB(20, 12, 20, 4),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            '主演陣容',
            style: Theme.of(
              context,
            ).textTheme.titleMedium?.copyWith(fontWeight: FontWeight.w700),
          ),
          const SizedBox(height: 10),
          SizedBox(
            height: 100,
            child: Row(
              children: [
                for (var i = 0; i < 5; i++) ...[
                  CircleAvatar(
                    radius: 22,
                    backgroundColor: colors.surfaceContainerHighest,
                  ),
                  const SizedBox(width: 20),
                ],
              ],
            ),
          ),
        ],
      ),
    );
  }
}
