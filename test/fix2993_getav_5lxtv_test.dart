import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/human_verification.dart';

// Chen #2993 Windows: (7) GetAV 有碼數量不完整、多部無海報；
// (8) 5lxtv 疑排行影片誤入變集數多張海報. Generic shapes only.
void main() {
  group('getav quantity (hasMore / page cap)', () {
    final getav = humanVerificationConfigs['getav']!;
    final lx = humanVerificationConfigs['5lxtv']!;

    test('small page with no harvested next link still offers load-more', () {
      // Button-style pager: no next href harvested, page under
      // the old 20-card threshold ended the catalog outright.
      expect(verificationHasMore(getav, 12, ''), isTrue);
      expect(verificationHasMore(getav, 1, ''), isTrue);
      expect(verificationHasMore(getav, 0, ''), isFalse);
      expect(verificationHasMore(lx, 12, ''), isTrue);
      expect(verificationHasMore(lx, 0, ''), isFalse);
      // Jable sparse page still offers load-more (2027-01-01).
      expect(
        verificationHasMore(humanVerificationConfigs['jable']!, 12, ''),
        isTrue,
      );
    });

    test('page cap does not truncate a large catalog', () {
      expect(verificationCatalogPageCap(getav), greaterThan(200));
      expect(verificationCatalogPageCap(lx), greaterThan(200));
      expect(
        verificationCatalogPageCap(humanVerificationConfigs['jable']!),
        200,
      );
    });

    test('next page derivation keeps sort and advances page', () {
      final candidates = verificationNextPageCandidates(
        getav,
        'https://getav.net/zh-TW/censored?sort=latest&page=1',
        2,
      );
      expect(
        candidates.first,
        'https://getav.net/zh-TW/censored?sort=latest&page=2',
      );
    });
  });

  group('getav settled page acceptance', () {
    test('stable wait is getav-only and bounded', () {
      expect(
        verificationGetavStableWait(
          sourceId: 'getav',
          stablePolls: 1,
          attempt: 0,
          maxAttempt: 20,
        ),
        isTrue,
      );
      expect(
        verificationGetavStableWait(
          sourceId: 'getav',
          stablePolls: 2,
          attempt: 0,
          maxAttempt: 20,
        ),
        isFalse,
      );
      expect(
        verificationGetavStableWait(
          sourceId: 'getav',
          stablePolls: 1,
          attempt: 20,
          maxAttempt: 20,
        ),
        isFalse,
      );
      expect(
        verificationGetavStableWait(
          sourceId: 'jable',
          stablePolls: 1,
          attempt: 0,
          maxAttempt: 20,
        ),
        isFalse,
      );
    });

    test('signature changes while cards or posters stream in', () {
      VerificationCard card(String slug, String cover) => VerificationCard(
        'Work $slug',
        'https://getav.net/zh-TW/videos/$slug',
        cover,
      );
      final partial = [card('abc-123', ''), card('def-456', '')];
      final moreCards = [...partial, card('ghi-789', '')];
      final postersLanded = [
        card('abc-123', 'https://img.example/abc-123.jpg'),
        card('def-456', ''),
      ];
      expect(
        verificationCatalogSignature(partial),
        isNot(verificationCatalogSignature(moreCards)),
      );
      expect(
        verificationCatalogSignature(partial),
        isNot(verificationCatalogSignature(postersLanded)),
      );
      expect(
        verificationCatalogSignature(partial),
        verificationCatalogSignature([...partial]),
      );
    });
  });

  group('extraction script shapes', () {
    final script = verificationExtractCardsScript;

    test('getav/5lxtv duplicate anchors merge before the item cap', () {
      expect(script, contains('dedupeHost'));
      expect(script, contains('cardsOut.slice(0, dedupeHost ? 480 : 240)'));
      expect(script, isNot(contains('items: out.slice')));
    });

    test('getav localImg pairs structurally, ambiguous pairs nothing', () {
      expect(script, contains('structPaired'));
      expect(script, contains('found.all.size === 1'));
      expect(script, contains('found.all.size > 1'));
      expect(script, contains('struct: structPaired.size'));
      // Bounded nearest-id fallback remains for nested chunks,
      // never overwriting a structural binding.
      expect(script, contains('!structPaired.has(best.slug)'));
    });

    test('5lxtv ranking rail never becomes catalog cards', () {
      expect(script, contains('inRankingRail'));
      expect(script, contains('isRailSection'));
      expect(script, contains('railHeading'));
      expect(script, contains("tag === 'aside'"));
      // Rail exclusion is scoped to the 5lxtv host.
      expect(script, contains('if (!lxHost) return false;'));
    });

    test('5lxtv one card one poster', () {
      expect(script, contains('boxImgs.length === 1'));
      expect(script, contains('link.href === a.href'));
      expect(script, contains('ownImg ? coverRaws(ownImg) : coverRaws(a)'));
    });
  });

  group('5lxtv strict poster identity', () {
    test('fresh empty cover never resurrects a ranking poster', () {
      const previous = Drama(
        id: '5lxtv:videos/abc123',
        source: '5lxtv',
        sourceId: 'videos/abc123',
        title: 'Work',
        cover: 'https://img.example/ranking-poster.jpg',
        coverCandidates: ['https://img.example/ranking-other.jpg'],
        episodes: 1,
      );
      const fresh = Drama(
        id: '5lxtv:videos/abc123',
        source: '5lxtv',
        sourceId: 'videos/abc123',
        title: 'Work',
        episodes: 1,
      );
      final merged = previous.merge(fresh);
      expect(merged.cover, isEmpty);
      expect(merged.coverCandidates, isEmpty);
      // A fresh bound poster wins and carries no old candidates.
      const bound = Drama(
        id: '5lxtv:videos/abc123',
        source: '5lxtv',
        sourceId: 'videos/abc123',
        title: 'Work',
        cover: 'https://img.example/own-poster.jpg',
        episodes: 1,
      );
      final rebound = previous.merge(bound);
      expect(rebound.cover, 'https://img.example/own-poster.jpg');
      expect(rebound.coverCandidates, isEmpty);
    });
  });
}
