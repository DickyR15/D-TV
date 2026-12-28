import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/cover_decoder.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/widgets.dart';

import 'fixtures.dart';

Widget _host(Drama drama) => MaterialApp(
  home: Scaffold(
    body: Center(
      child: SizedBox(
        width: 160,
        height: 240,
        child: DramaCoverPlaceholder(drama: drama),
      ),
    ),
  ),
);

/// Records every cover request (and its force flag) and fails
/// with the queued error messages, repeating the last one.
class _CoverRepository extends FixtureRepository {
  _CoverRepository(this.errors);
  final List<String> errors;
  final forces = <bool>[];
  var coverCachedCalls = 0;

  @override
  bool coverCached(Drama drama) {
    coverCachedCalls++;
    return false;
  }

  @override
  Future<String> cover(Drama drama, {bool force = false}) async {
    forces.add(force);
    final index = forces.length - 1;
    throw Exception(errors[index < errors.length ? index : errors.length - 1]);
  }
}

Widget _coverHost(Drama drama, _CoverRepository repository) => MaterialApp(
  home: Scaffold(
    body: Center(
      child: SizedBox(
        width: 160,
        height: 240,
        child: DramaCover(drama: drama, repository: repository),
      ),
    ),
  ),
);

/// Lets the zero-delay scheduler timer fire and the failed
/// cover future land in the failure state.
Future<void> _settleCover(WidgetTester tester) async {
  await tester.pump(Duration.zero);
  await tester.pump();
  await tester.pump();
}

void main() {
  testWidgets('placeholder shows large title with category and year', (
    tester,
  ) async {
    await tester.pumpWidget(
      _host(
        const Drama(
          id: 'nunuyy:love',
          source: 'nunuyy',
          title: '戀愛方程式',
          category: '電影',
          onlineDate: '2026',
        ),
      ),
    );
    expect(find.text('戀愛方程式'), findsOneWidget);
    expect(find.text('電影 · 2026'), findsOneWidget);
    final title = tester.widget<Text>(find.text('戀愛方程式'));
    expect(title.style!.fontSize, greaterThan(20));
    expect(
      find.byKey(const ValueKey<String>('drama-cover-placeholder')),
      findsOneWidget,
    );
  });

  testWidgets('implausibly future year is not printed', (tester) async {
    final futureYear = DateTime.now().year + 4;
    await tester.pumpWidget(
      _host(
        Drama(
          id: 'nunuyy:gods3',
          source: 'nunuyy',
          title: '諸神之戰3',
          category: '電影',
          onlineDate: '$futureYear',
        ),
      ),
    );
    expect(find.text('諸神之戰3'), findsOneWidget);
    expect(find.text('電影'), findsOneWidget);
    expect(find.textContaining('$futureYear'), findsNothing);
    expect(DramaCoverPlaceholder.displayYear('$futureYear'), '');
    expect(DramaCoverPlaceholder.displayYear('2026-02-14'), '2026');
    expect(DramaCoverPlaceholder.displayYear(''), '');
  });

  testWidgets('missing category and year leave only the title', (tester) async {
    await tester.pumpWidget(
      _host(const Drama(id: 'nunuyy:tell', source: 'nunuyy', title: '讓我來告訴你')),
    );
    expect(find.text('讓我來告訴你'), findsOneWidget);
    expect(find.byType(Text), findsOneWidget);
  });

  testWidgets('source name in the category field is not small print', (
    tester,
  ) async {
    // Verification-source cards carry the source name as their
    // category (verificationCardDrama); the placeholder must not
    // repeat it under the title (CI 51915087533: "xo" appeared
    // three times on one catalog tile).
    await tester.pumpWidget(
      _host(
        const Drama(
          id: 'xo:abc-123',
          source: 'xo',
          title: 'ABC-123 測試作品',
          category: 'xo',
        ),
      ),
    );
    expect(find.text('ABC-123 測試作品'), findsOneWidget);
    expect(find.text('xo'), findsNothing);
    expect(find.byType(Text), findsOneWidget);

    // Case differs between config name and source id (Jable).
    await tester.pumpWidget(
      _host(
        const Drama(
          id: 'jable:abc-123',
          source: 'jable',
          title: 'ABC-123 測試作品',
          category: 'Jable',
        ),
      ),
    );
    expect(find.text('Jable'), findsNothing);
    expect(find.byType(Text), findsOneWidget);
  });

  test('bright-gray site placeholder pixels are rejected', () {
    // 努努影院佔位圖形狀：150x214、背景 242、圖示 224（Chen
    // 2026-12-26 實測 806B 檔案）。顯示層檢查攔下後卡片落到
    // 上面的標題備援圖，不再白圖。
    Uint8List pixels(int width, int height, List<int> Function(int, int) at) {
      final rgba = Uint8List(width * height * 4);
      for (var y = 0; y < height; y++) {
        for (var x = 0; x < width; x++) {
          final offset = (y * width + x) * 4;
          final rgb = at(x, y);
          rgba[offset] = rgb[0];
          rgba[offset + 1] = rgb[1];
          rgba[offset + 2] = rgb[2];
          rgba[offset + 3] = 255;
        }
      }
      return rgba;
    }

    final placeholder = pixels(
      150,
      214,
      (x, y) => x > 50 && x < 100 && y > 80 && y < 140
          ? [224, 224, 224]
          : [242, 242, 242],
    );
    expect(brightGrayPlaceholderPixels(placeholder, 150, 214), isTrue);
    final real = pixels(150, 214, (x, y) => [x, y, 128]);
    expect(brightGrayPlaceholderPixels(real, 150, 214), isFalse);
    final whiteArtwork = pixels(
      150,
      214,
      (x, y) => y > 60 && y < 150 ? [30, 30, 30] : [245, 245, 245],
    );
    expect(brightGrayPlaceholderPixels(whiteArtwork, 150, 214), isFalse);
    // 小尺寸真縮圖不落入形狀。
    final tiny = pixels(16, 24, (x, y) => [242, 242, 242]);
    expect(brightGrayPlaceholderPixels(tiny, 16, 24), isFalse);
  });

  test('gradient palette is deterministic per title', () {
    final first = DramaCoverPlaceholder.paletteFor('戀愛方程式');
    final again = DramaCoverPlaceholder.paletteFor('戀愛方程式');
    expect(again, first);
    expect(
      DramaCoverPlaceholder.titleHash('戀愛方程式'),
      DramaCoverPlaceholder.titleHash('戀愛方程式'),
    );
    // A spread of titles should not all collapse onto one palette.
    final palettes = {
      for (final title in ['戀愛方程式', '諸神之戰3', '讓我來告訴你', '凡人修仙傳', '進擊的巨人'])
        DramaCoverPlaceholder.paletteFor(title).first,
    };
    expect(palettes.length, greaterThan(1));
  });

  test('no-poster classification matches native error strings', () {
    for (final message in [
      '站源未返回有效海報：努努影院海報為站方佔位圖\n沒有找到可驗證的備用海報',
      '海報為站方佔位圖',
      '海報伺服器回應 HTTP 404',
      '海報伺服器回應 HTTP 410',
      '片源尚未提供原始海報網址\n片源詳情沒有可用的備用海報',
      '站源未返回有效海報：海報影像尺寸無效',
      '海報網址無效',
      '暫無可用海報',
    ]) {
      expect(
        CachedCoverImage.isNoPosterCoverError(Exception(message)),
        isTrue,
        reason: message,
      );
    }
    // Transient/cooldown primaries stay recoverable even when
    // the repair chain's generic miss rides along in the
    // joined error.
    for (final message in [
      '海報伺服器回應 HTTP 503\n沒有找到可驗證的備用海報',
      '海報網址暫時冷卻，略過重複請求\n沒有找到可驗證的備用海報',
      '海報伺服器回應 HTTP 403',
      '海報暫不可用',
      '合成劇集沒有遠端海報',
      '沒有找到可驗證的備用海報',
    ]) {
      expect(
        CachedCoverImage.isNoPosterCoverError(Exception(message)),
        isFalse,
        reason: message,
      );
    }
    expect(CachedCoverImage.isNoPosterCoverError(null), isFalse);
  });

  testWidgets('no-poster settles on title card: no button, no retry', (
    tester,
  ) async {
    const drama = Drama(
      id: 'nunuyy:no-poster-1',
      source: 'nunuyy',
      title: '無海報作品一',
      category: '電影',
      cover: 'https://example.invalid/no-poster-1.jpg',
    );
    final repository = _CoverRepository([
      '站源未返回有效海報：努努影院海報為站方佔位圖\n沒有找到可驗證的備用海報',
    ]);
    await tester.pumpWidget(_coverHost(drama, repository));
    await _settleCover(tester);
    expect(find.text('無海報作品一'), findsWidgets);
    expect(
      find.byKey(const ValueKey<String>('drama-cover-placeholder')),
      findsWidgets,
    );
    expect(find.byTooltip('重試海報'), findsNothing);
    expect(find.byType(IconButton), findsNothing);
    expect(repository.forces, [false]);
    // No automatic retry timer is pending: time passing must
    // not re-enter the repository (and the repair chain).
    await tester.pump(const Duration(seconds: 30));
    await _settleCover(tester);
    expect(repository.forces, [false]);
    expect(find.byTooltip('重試海報'), findsNothing);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('negative verdict remount paints title with no repo call', (
    tester,
  ) async {
    const drama = Drama(
      id: 'nunuyy:no-poster-2',
      source: 'nunuyy',
      title: '無海報作品二',
      category: '電影',
      cover: 'https://example.invalid/no-poster-2.jpg',
    );
    final first = _CoverRepository(['海報伺服器回應 HTTP 404']);
    await tester.pumpWidget(_coverHost(drama, first));
    await _settleCover(tester);
    expect(first.forces, [false]);
    expect(find.byTooltip('重試海報'), findsNothing);
    await tester.pumpWidget(const SizedBox());

    // Remount (scroll back / category switch: same id + cover
    // URL, different category) hits the session verdict.
    final second = _CoverRepository(['海報伺服器回應 HTTP 404']);
    await tester.pumpWidget(
      _coverHost(
        const Drama(
          id: 'nunuyy:no-poster-2',
          source: 'nunuyy',
          title: '無海報作品二',
          category: '電視劇',
          cover: 'https://example.invalid/no-poster-2.jpg',
        ),
        second,
      ),
    );
    expect(find.text('無海報作品二'), findsWidgets);
    expect(find.byTooltip('重試海報'), findsNothing);
    await _settleCover(tester);
    await tester.pump(const Duration(seconds: 30));
    expect(second.forces, isEmpty);
    expect(second.coverCachedCalls, 0);
    await tester.pumpWidget(const SizedBox());

    // A changed cover URL is a different verdict key and loads.
    final third = _CoverRepository(['海報伺服器回應 HTTP 503']);
    await tester.pumpWidget(
      _coverHost(
        const Drama(
          id: 'nunuyy:no-poster-2',
          source: 'nunuyy',
          title: '無海報作品二',
          category: '電視劇',
          cover: 'https://example.invalid/no-poster-2-new.jpg',
        ),
        third,
      ),
    );
    await _settleCover(tester);
    expect(third.forces, [false]);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('transient failure hides button during auto retries, '
      'auto never forces, manual forces', (tester) async {
    const drama = Drama(
      id: 'nunuyy:transient-1',
      source: 'nunuyy',
      title: '暫時失敗作品',
      category: '電影',
      cover: 'https://example.invalid/transient-1.jpg',
    );
    final repository = _CoverRepository(['海報伺服器回應 HTTP 503']);
    await tester.pumpWidget(_coverHost(drama, repository));
    await _settleCover(tester);
    // First failure: automatic retry pending, so still
    // loading — neutral surface, no title card, no button.
    expect(find.text('暫時失敗作品'), findsNothing);
    expect(find.byTooltip('重試海報'), findsNothing);
    expect(repository.forces, [false]);

    await tester.pump(const Duration(seconds: 2));
    await _settleCover(tester);
    expect(repository.forces, [false, false]);
    expect(find.byTooltip('重試海報'), findsNothing);

    await tester.pump(const Duration(seconds: 5));
    await _settleCover(tester);
    // Automatic retries exhausted: the manual button appears,
    // excluded from focus traversal so TV D-pad skips it.
    expect(repository.forces, [false, false, false]);
    expect(find.text('暫時失敗作品'), findsWidgets);
    expect(find.byTooltip('重試海報'), findsOneWidget);
    final focusAncestors = tester.widgetList<Focus>(
      find.ancestor(of: find.byType(IconButton), matching: find.byType(Focus)),
    );
    expect(
      focusAncestors.any(
        (focus) =>
            !focus.canRequestFocus &&
            focus.skipTraversal &&
            !focus.descendantsAreFocusable,
      ),
      isTrue,
    );

    await tester.tap(find.byType(IconButton));
    await _settleCover(tester);
    // Only the manual tap forces; its failure re-enters the
    // automatic cycle with the button hidden again.
    expect(repository.forces, [false, false, false, true]);
    expect(find.byTooltip('重試海報'), findsNothing);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('cooldown failure offers manual force button at once', (
    tester,
  ) async {
    const drama = Drama(
      id: 'nunuyy:cooldown-1',
      source: 'nunuyy',
      title: '冷卻作品',
      category: '電影',
      cover: 'https://example.invalid/cooldown-1.jpg',
    );
    final repository = _CoverRepository(['海報網址暫時冷卻，略過重複請求']);
    await tester.pumpWidget(_coverHost(drama, repository));
    await _settleCover(tester);
    expect(repository.forces, [false]);
    expect(find.byTooltip('重試海報'), findsOneWidget);
    await tester.pump(const Duration(seconds: 30));
    await _settleCover(tester);
    // No automatic retry against a cooldown.
    expect(repository.forces, [false]);
    await tester.tap(find.byType(IconButton));
    await _settleCover(tester);
    expect(repository.forces, [false, true]);
    await tester.pumpWidget(const SizedBox());
  });

  test('known no-poster registry is source + exact title', () {
    // Chen 2026-12-27: 努努影院 three unreleased titles have
    // no official poster; skip the image entirely. The site
    // serves simplified titles, the app displays traditional.
    for (final drama in const [
      Drama(id: 'nunuyy:1', source: 'nunuyy', title: '戀愛方程式'),
      Drama(id: 'nunuyy:2', source: 'nunuyy', title: '恋爱方程式'),
      Drama(id: 'nunuyy:3', source: 'nunuyy', title: '諸神之戰3'),
      Drama(id: 'nunuyy:4', source: 'nunuyy', title: '诸神之战3'),
      Drama(id: 'nunuyy:5', source: 'nunuyy', title: '諸神之戰 ３'),
      Drama(id: 'nunuyy:6', source: 'nunuyy', title: '讓我來告訴你'),
      Drama(id: 'nunuyy:7', source: 'nunuyy', title: '让我来告诉你...'),
      Drama(
        id: 'nunuyy:8',
        source: 'nunuyy',
        title: 'Clash of the Titans 3',
        originalTitle: '诸神之战3',
      ),
    ]) {
      expect(
        CachedCoverImage.isKnownNoPosterWork(drama),
        isTrue,
        reason: drama.title,
      );
    }
    for (final drama in const [
      // Same title elsewhere may carry a real poster.
      Drama(id: 'maple:1', source: 'maple', title: '諸神之戰3'),
      Drama(id: 'kkys:1', source: 'kkys', title: '讓我來告訴你'),
      // Exact title only: sequels/spinoffs fetch normally.
      Drama(id: 'nunuyy:9', source: 'nunuyy', title: '戀愛方程式外傳'),
      Drama(id: 'nunuyy:10', source: 'nunuyy', title: '諸神之戰2'),
      Drama(id: 'nunuyy:11', source: 'nunuyy', title: '凡人修仙傳'),
    ]) {
      expect(
        CachedCoverImage.isKnownNoPosterWork(drama),
        isFalse,
        reason: drama.title,
      );
    }
  });

  testWidgets('known no-poster titles: title card first frame, zero fetch', (
    tester,
  ) async {
    // Simplified site titles, per-work numeric cover URLs
    // with candidates — the cold-start catalog shape. The
    // same DramaCover backs the detail page, so this covers
    // detail too.
    const dramas = [
      Drama(
        id: 'nunuyy:dianying-love',
        source: 'nunuyy',
        title: '恋爱方程式',
        category: '電影',
        onlineDate: '2030',
        cover: 'https://www.nnyy.in/nnimg2/101.jpg',
        coverCandidates: ['https://www.nnyy.in/nnimg/101.jpg'],
      ),
      Drama(
        id: 'nunuyy:dianying-gods3',
        source: 'nunuyy',
        title: '诸神之战3',
        category: '電影',
        onlineDate: '2030',
        cover: 'https://www.nnyy.in/nnimg2/102.jpg',
        coverCandidates: ['https://www.nnyy.in/nnimg/102.jpg'],
      ),
      Drama(
        id: 'nunuyy:dianying-tell',
        source: 'nunuyy',
        title: '让我来告诉你',
        category: '電影',
        onlineDate: '2030',
        cover: 'https://www.nnyy.in/nnimg2/103.jpg',
        coverCandidates: ['https://www.nnyy.in/nnimg/103.jpg'],
      ),
    ];
    // Substrings stable with or without OpenCC loaded (the
    // test fallback map leaves 诸 unconverted; the app
    // displays 諸神之戰3).
    const displayTitles = ['方程式', '神之戰3', '我來'];
    for (var index = 0; index < dramas.length; index++) {
      final repository = _CoverRepository(['海報伺服器回應 HTTP 503']);
      await tester.pumpWidget(_coverHost(dramas[index], repository));
      // First frame, before any timer/future settles: the
      // title artwork is already the poster — no loading
      // surface to flash from, no retry button.
      expect(find.textContaining(displayTitles[index]), findsOneWidget);
      expect(
        find.byKey(const ValueKey<String>('drama-cover-placeholder')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey<String>('drama-cover-loading')),
        findsNothing,
      );
      expect(find.byType(CachedCoverImage), findsNothing);
      expect(find.byTooltip('重試海報'), findsNothing);
      expect(find.byType(IconButton), findsNothing);
      expect(repository.forces, isEmpty);
      expect(repository.coverCachedCalls, 0);
      // Time passing never starts a fetch or repair either.
      await tester.pump(const Duration(seconds: 30));
      await _settleCover(tester);
      expect(find.textContaining(displayTitles[index]), findsOneWidget);
      expect(repository.forces, isEmpty);
      expect(repository.coverCachedCalls, 0);
      await tester.pumpWidget(const SizedBox());
    }
  });

  testWidgets('loading and auto-retry never show title artwork', (
    tester,
  ) async {
    const drama = Drama(
      id: 'maple:loading',
      source: 'maple',
      title: '載入中作品',
      cover: 'https://example.invalid/loading.jpg',
    );
    final repository = _CoverRepository(['海報伺服器回應 HTTP 503']);
    await tester.pumpWidget(_coverHost(drama, repository));
    expect(
      find.byKey(const ValueKey<String>('drama-cover-placeholder')),
      findsNothing,
    );
    expect(
      find.byKey(const ValueKey<String>('drama-cover-loading')),
      findsWidgets,
    );
    await _settleCover(tester);
    // First failure schedules an automatic retry: still
    // loading, still no title card.
    expect(
      find.byKey(const ValueKey<String>('drama-cover-placeholder')),
      findsNothing,
    );
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('nunuyy spinoff title still fetches its poster', (tester) async {
    const drama = Drama(
      id: 'nunuyy:dianying-love-spinoff',
      source: 'nunuyy',
      title: '戀愛方程式外傳',
      category: '電影',
      cover: 'https://example.invalid/love-spinoff.jpg',
    );
    final repository = _CoverRepository(['海報伺服器回應 HTTP 503']);
    await tester.pumpWidget(_coverHost(drama, repository));
    await _settleCover(tester);
    expect(repository.forces, [false]);
    await tester.pumpWidget(const SizedBox());
  });
}
