import 'models.dart';

/// Per-series intro/outro skip lengths, set manually by the user in
/// the player settings. Stored locally per profile (see LocalStore);
/// zero means "do not skip".
class SkipSegments {
  const SkipSegments({this.introSeconds = 0, this.outroSeconds = 0});

  final int introSeconds;
  final int outroSeconds;

  static const maxSeconds = 600;
  static const empty = SkipSegments();

  bool get isEmpty => introSeconds <= 0 && outroSeconds <= 0;

  SkipSegments copyWith({int? introSeconds, int? outroSeconds}) =>
      SkipSegments(
        introSeconds: (introSeconds ?? this.introSeconds).clamp(0, maxSeconds),
        outroSeconds: (outroSeconds ?? this.outroSeconds).clamp(0, maxSeconds),
      );

  Map<String, Object> toJson() => {
    'intro': introSeconds,
    'outro': outroSeconds,
  };

  factory SkipSegments.fromJson(Object? value) {
    if (value is! Map) return empty;
    int read(String key) {
      final raw = value[key];
      final parsed = raw is num ? raw.toInt() : int.tryParse('$raw') ?? 0;
      return parsed.clamp(0, maxSeconds);
    }

    return SkipSegments(introSeconds: read('intro'), outroSeconds: read('outro'));
  }

  @override
  bool operator ==(Object other) =>
      other is SkipSegments &&
      other.introSeconds == introSeconds &&
      other.outroSeconds == outroSeconds;

  @override
  int get hashCode => Object.hash(introSeconds, outroSeconds);
}

/// Stable per-series storage key. Prefer the provider's series group
/// identity so every season/episode of the same series shares one
/// setting; fall back to the drama identity, then the title.
String skipSegmentsKey(Drama drama) {
  final group = drama.seriesGroupId.trim();
  if (group.isNotEmpty) return '${drama.source}:group:$group';
  final stable = drama.stableId.trim();
  if (stable.isNotEmpty) return stable;
  return '${drama.source}:title:${drama.title.trim().toLowerCase()}';
}

/// Whether the intro should be skipped at [position]: only near the
/// start of an episode long enough to contain both segments, and
/// only once per episode (the caller tracks the applied episode, so
/// seeking back into the intro never re-triggers it).
bool shouldSkipIntro({
  required SkipSegments segments,
  required Duration position,
  required Duration duration,
}) {
  if (segments.introSeconds <= 0 || duration <= Duration.zero) return false;
  final intro = Duration(seconds: segments.introSeconds);
  if (duration <= intro + const Duration(seconds: 60)) return false;
  return position < intro;
}

/// Whether playback has reached the outro segment.
bool reachedOutro({
  required SkipSegments segments,
  required Duration position,
  required Duration duration,
}) {
  if (segments.outroSeconds <= 0 || duration <= Duration.zero) return false;
  final outro = Duration(seconds: segments.outroSeconds);
  if (duration <= outro + const Duration(seconds: 60)) return false;
  final remaining = duration - position;
  return remaining > Duration.zero && remaining <= outro;
}
