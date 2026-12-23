import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/diary_service.dart';

// Chen 2026-12-22 23:00 log: resolve stages were evicted from
// the 500-entry diary by a same-second MPV/Recovery flood, so
// the timeout could not be stage-discriminated. Identical
// repeats collapse with a suppressed count.
void main() {
  group('round8 diary repeat collapse', () {
    setUp(() async {
      await DiaryService.clear();
    });

    test('identical flood cannot evict resolve stages', () {
      DiaryService.add('[VerifyResolve] embed-start embed=0');
      for (var i = 0; i < 600; i++) {
        DiaryService.add('[MPV] level=error text=Failed to open');
      }
      DiaryService.add('[VerifyResolve] resolve-failed embeds=9');
      final entries = DiaryService.entries;
      expect(entries.length, lessThan(20));
      expect(entries.any((e) => e.contains('embed-start')), isTrue);
      expect(entries.any((e) => e.contains('resolve-failed')), isTrue);
      expect(entries.any((e) => e.contains('suppressed_repeats=597')), isTrue);
    });

    test('interleaved flood cannot evict resolve stages', () {
      // Chen 2026-12-23 log: four alternating MPV/Recovery
      // lines x121 evaded consecutive-only collapse.
      DiaryService.add('[VerifyCatalog] source=getav covers=1/2');
      const flood = [
        '[MPV] level=error prefix=stream text=Failed to open',
        '[MPV] level=error prefix=curl text=Could not connect',
        '[Recovery] demuxer_open_failure',
        '[Recovery] player_error accepted=true',
      ];
      for (var i = 0; i < 121; i++) {
        for (final line in flood) {
          DiaryService.add(line);
        }
      }
      DiaryService.add('[VerifyResolve] javrate-chain stage=bound');
      final entries = DiaryService.entries;
      expect(entries.length, lessThan(30));
      expect(entries.any((e) => e.contains('source=getav')), isTrue);
      expect(entries.any((e) => e.contains('javrate-chain')), isTrue);
      expect(
        entries.any((e) => e.contains('suppressed_repeats=')),
        isTrue,
      );
    });

    test('distinct messages are never collapsed', () {
      for (var i = 0; i < 10; i++) {
        DiaryService.add('[VerifyResolve] stage=$i');
      }
      expect(DiaryService.entries.length, 10);
    });
  });
}
