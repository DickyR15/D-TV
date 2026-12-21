// Cast cache persistence.
import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

import 'models.dart';
import 'tmdb_cast.dart';

/// Persistent, device-local cache for detail-page cast rows.
///
/// Keyed by normalized title + year so the same work reached through
/// different general sources shares one entry. Stores only display
/// data (actor name, character, allowlisted avatar URL, and the data
/// source for attribution) — never any credential. The preference key
/// is deliberately outside [LocalSnapshot] ownership, so entries are
/// not part of account/profile sync and never leave the device.
///
/// Entries expire after [ttl] and the cache keeps at most
/// [maxEntries] works, evicting least-recently-used first. Any
/// corrupted payload fails closed: it is dropped and the caller
/// re-queries, exactly as on a cache miss.
class CastPersistentCache {
  CastPersistentCache(
    this._preferences, {
    DateTime Function()? now,
    this.maxEntries = 200,
    this.ttl = const Duration(days: 30),
  }) : _now = now ?? DateTime.now;

  static const storageKey = 'castCache.v1';
  static const _maxMembers = 24;
  static const _sources = {'tmdb', 'douban', 'site'};

  final SharedPreferences _preferences;
  final DateTime Function() _now;
  final int maxEntries;
  final Duration ttl;

  /// Cache identity for a drama: normalized title plus release year
  /// (from the online date, else a short year tag), mirroring the
  /// native lookup's year extraction.
  static String keyForDrama(Drama drama) =>
      keyFor(title: drama.title, year: yearForDrama(drama));

  static String keyFor({required String title, required String year}) =>
      '${_normalizeTitle(title)}|$year';

  static String yearForDrama(Drama drama) {
    final fromDate = _yearIn(drama.onlineDate);
    if (fromDate.isNotEmpty) return fromDate;
    for (final tag in drama.tags) {
      if (tag.trim().length <= 6) {
        final year = _yearIn(tag);
        if (year.isNotEmpty) return year;
      }
    }
    return '';
  }

  static String _yearIn(String value) =>
      RegExp(r'(?:19|20)\d{2}').firstMatch(value)?.group(0) ?? '';

  static String _normalizeTitle(String title) => title
      .trim()
      .toLowerCase()
      .replaceAll(RegExp(r'[\s\p{P}\p{S}]+', unicode: true), '');

  /// Returns the cached cast for [drama], or null on a miss, expiry,
  /// or corruption. A hit refreshes the entry's LRU position.
  Future<CastResult?> read(Drama drama) async {
    final key = keyForDrama(drama);
    if (key.startsWith('|')) return null;
    final entries = await _load();
    final index = entries.indexWhere((entry) => entry.key == key);
    if (index < 0) return null;
    final entry = entries.removeAt(index);
    if (_expired(entry)) {
      await _save(entries);
      return null;
    }
    entries.add(entry);
    await _save(entries);
    return CastResult(entry.items, entry.source);
  }

  /// Stores a non-empty lookup result. Empty results are not cached,
  /// so a transient failure or a title that gains coverage later is
  /// re-queried on the next visit.
  Future<void> write(Drama drama, CastResult result) async {
    if (result.items.isEmpty || !_sources.contains(result.source)) return;
    final key = keyForDrama(drama);
    if (key.startsWith('|')) return;
    final seen = <String>{};
    final items = [
      for (final member in result.items.take(_maxMembers))
        if (cleanCastName(member.name).isNotEmpty &&
            seen.add(cleanCastName(member.name)))
          TmdbCastMember(
            name: cleanCastName(member.name),
            character: cleanCastName(member.character),
            // Re-run the allowlist so only TMDB/Douban CDN avatars
            // are ever persisted.
            profileUrl: tmdbAvatarUrl(member.profileUrl),
          ),
    ];
    if (items.isEmpty) return;
    final entries = await _load()
      ..removeWhere((entry) => entry.key == key || _expired(entry));
    entries.add(
      _CastCacheEntry(
        key: key,
        savedAt: _now(),
        source: result.source,
        items: items,
      ),
    );
    while (entries.length > maxEntries) {
      entries.removeAt(0);
    }
    await _save(entries);
  }

  bool _expired(_CastCacheEntry entry) =>
      _now().difference(entry.savedAt) > ttl ||
      entry.savedAt.isAfter(_now().add(const Duration(days: 1)));

  Future<List<_CastCacheEntry>> _load() async {
    final raw = _preferences.getString(storageKey);
    if (raw == null || raw.isEmpty) return [];
    try {
      final decoded = jsonDecode(raw);
      if (decoded is! Map || decoded['v'] != 1) {
        throw const FormatException('cast cache shape');
      }
      final rows = decoded['entries'];
      if (rows is! List) throw const FormatException('cast cache entries');
      final entries = <_CastCacheEntry>[];
      for (final row in rows) {
        final entry = _CastCacheEntry.tryParse(row);
        // A single damaged entry is dropped; the rest stay usable.
        if (entry != null) entries.add(entry);
      }
      return entries;
    } catch (_) {
      // Fail closed: discard the damaged payload so the next lookup
      // re-queries and rewrites a clean cache.
      await _preferences.remove(storageKey);
      return [];
    }
  }

  Future<void> _save(List<_CastCacheEntry> entries) async {
    try {
      if (entries.isEmpty) {
        await _preferences.remove(storageKey);
        return;
      }
      await _preferences.setString(
        storageKey,
        jsonEncode({
          'v': 1,
          'entries': [for (final entry in entries) entry.toJson()],
        }),
      );
    } catch (_) {
      // The cache is decorative metadata; a storage failure must
      // never affect the detail page.
    }
  }
}

class _CastCacheEntry {
  const _CastCacheEntry({
    required this.key,
    required this.savedAt,
    required this.source,
    required this.items,
  });

  final String key;
  final DateTime savedAt;
  final String source;
  final List<TmdbCastMember> items;

  Map<String, dynamic> toJson() => {
    'k': key,
    'at': savedAt.millisecondsSinceEpoch,
    'source': source,
    'items': [
      for (final member in items)
        {
          'name': member.name,
          'character': member.character,
          'profileUrl': member.profileUrl,
        },
    ],
  };

  static _CastCacheEntry? tryParse(Object? row) {
    try {
      if (row is! Map) return null;
      final key = row['k'];
      final at = row['at'];
      final source = row['source'];
      final items = row['items'];
      if (key is! String ||
          key.isEmpty ||
          at is! int ||
          source is! String ||
          !CastPersistentCache._sources.contains(source) ||
          items is! List) {
        return null;
      }
      // fromJson cleans edge punctuation, so a retained entry written
      // before the cleaning (": 郭麒麟") reads back clean; dedupe by
      // the cleaned name.
      final seen = <String>{};
      final members =
          <TmdbCastMember>[
                for (final item in items.take(CastPersistentCache._maxMembers))
                  if (item is Map)
                    TmdbCastMember.fromJson(Map<String, dynamic>.from(item)),
              ]
              .where(
                (member) => member.name.isNotEmpty && seen.add(member.name),
              )
              .toList(growable: false);
      if (members.isEmpty) return null;
      return _CastCacheEntry(
        key: key,
        savedAt: DateTime.fromMillisecondsSinceEpoch(at),
        source: source,
        items: members,
      );
    } catch (_) {
      return null;
    }
  }
}
