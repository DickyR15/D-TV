import 'models.dart';
import 'ui_localization.dart';

/// Multi-source search aggregation: cross-source de-duplication plus
/// relevance/source-health ordering.
///
/// The same series returned by several sources collapses to one row
/// (the healthiest source's copy, enriched with any cover/episode
/// data the duplicates carried). Ordering is exact title first, then
/// prefix, then earliest substring position, then shorter titles;
/// ties break toward earlier (user-ordered) healthy sources.

String normalizeSearchTitle(String value) => uiTraditional(value)
.toLowerCase()
.replaceAll(RegExp(r'[\s\-_·・:：,，.。!！?？《》〈〉「」『』\[\]()（）/\\|]+'), '');

String _yearOf(Drama drama) {
final match = RegExp(r'(19|20)\d{2}').firstMatch(drama.onlineDate);
return match?.group(0)?? '';
}

String _dedupeKey(Drama drama) {
final title = normalizeSearchTitle(drama.title);
if (title.isEmpty) return drama.stableId;
return '$title|${drama.seriesSeasonNumber}|${_yearOf(drama)}';
}

int _relevanceRank(String normalizedTitle, String normalizedQuery) {
if (normalizedQuery.isEmpty) return 3;
if (normalizedTitle == normalizedQuery) return 0;
if (normalizedTitle.startsWith(normalizedQuery)) return 1;
if (normalizedTitle.contains(normalizedQuery)) return 2;
return 3;
}

/// Higher is a better representative copy of a duplicated title.
int _representativeScore(
Drama drama, {
required Map<String, int> sourcePriority,
required Set<String> failedSources,
}) {
var score = 0;
final priority = sourcePriority[drama.source]?? 99;
score += (100 - priority.clamp(0, 99)) * 10;
if (failedSources.contains(drama.source)) score -= 500;
if (drama.cover.isNotEmpty) score += 120;
if (drama.episodes > 0) score += 60 + drama.episodes.clamp(0, 200);
if (drama.vip) score -= 80;
if (drama.score.isNotEmpty) score += 20;
if (drama.description.isNotEmpty) score += 10;
return score;
}

Drama _enrich(Drama best, Drama other) {
// Same normalized title is not same-work identity for adult
// restricted sources: never borrow another source's poster
// onto the representative card (2026-12-22 cache audit).
final borrowCover = best.source == other.source ||
(!adultPosterBoundSources.contains(best.source) &&
!adultPosterBoundSources.contains(other.source));
final cover = best.cover.isNotEmpty
? best.cover
: borrowCover
? other.cover
: '';
final episodes = best.episodes > 0? best.episodes: other.episodes;
if (cover == best.cover && episodes == best.episodes) return best;
return Drama(
id: best.id,
source: best.source,
title: best.title,
sourceId: best.sourceId,
seriesGroupId: best.seriesGroupId,
seriesSeasonNumber: best.seriesSeasonNumber,
seriesSeasonUnit: best.seriesSeasonUnit,
description: best.description.isNotEmpty
? best.description
: other.description,
cover: cover,
coverCandidates: best.coverCandidates.isNotEmpty
? best.coverCandidates
: borrowCover
? other.coverCandidates
: const [],
episodes: episodes,
episodesVerified: best.episodesVerified || other.episodesVerified,
category: best.category,
doubanId: best.doubanId.isNotEmpty? best.doubanId: other.doubanId,
imdbId: best.imdbId.isNotEmpty? best.imdbId: other.imdbId,
vip: best.vipStatus,
heat: best.heat,
views: best.views,
score: best.score.isNotEmpty? best.score: other.score,
onlineDate: best.onlineDate.isNotEmpty
? best.onlineDate
: other.onlineDate,
tags: best.tags,
releaseStatus: best.releaseStatus,
badge: best.badge,
);
}

/// De-duplicates and orders aggregated search [items] for [query].
/// [sourceOrder] is the user's source order (healthier/preferred
/// sources first); [failedSources] are sources that errored in this
/// search round and are demoted as representatives.
List<Drama> aggregateSearchResults(
List<Drama> items, {
required String query,
required List<String> sourceOrder,
Set<String> failedSources = const {},
}) {
final priority = {
for (var i = 0; i < sourceOrder.length; i++) sourceOrder[i]: i,
};
final byKey = <String, Drama>{};
final scores = <String, int>{};
for (final item in items) {
if (item.title.trim().isEmpty) continue;
// Same title but different known years are different works
// (remakes); only collapse when the year does not conflict.
var key = _dedupeKey(item);
final existing = byKey[key];
if (existing!= null &&
_yearOf(existing).isNotEmpty &&
_yearOf(item).isNotEmpty &&
_yearOf(existing)!= _yearOf(item)) {
key = '$key|${item.stableId}';
}
final score = _representativeScore(
item,
sourcePriority: priority,
failedSources: failedSources,
);
final current = byKey[key];
if (current == null) {
byKey[key] = item;
scores[key] = score;
} else if (score > (scores[key]?? -1 << 30)) {
byKey[key] = _enrich(item, current);
scores[key] = score;
} else {
byKey[key] = _enrich(current, item);
}
}
final normalizedQuery = normalizeSearchTitle(query);
final result = byKey.values.toList();
// Normalized titles once per row, not once per comparison.
final normalizedTitles = Map<Drama, String>.identity();
for (final item in result) {
normalizedTitles[item] = normalizeSearchTitle(item.title);
}
result.sort((left, right) {
final leftTitle = normalizedTitles[left]!;
final rightTitle = normalizedTitles[right]!;
final leftRank = _relevanceRank(leftTitle, normalizedQuery);
final rightRank = _relevanceRank(rightTitle, normalizedQuery);
if (leftRank!= rightRank) return leftRank.compareTo(rightRank);
if (leftRank == 2) {
final byPosition = leftTitle
.indexOf(normalizedQuery)
.compareTo(rightTitle.indexOf(normalizedQuery));
if (byPosition!= 0) return byPosition;
}
final byLength = leftTitle.length.compareTo(rightTitle.length);
if (byLength!= 0) return byLength;
final leftPriority = priority[left.source]?? 99;
final rightPriority = priority[right.source]?? 99;
if (leftPriority!= rightPriority) {
return leftPriority.compareTo(rightPriority);
}
return left.title.compareTo(right.title);
});
return result;
}
