import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/cover_decoder.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/widgets.dart';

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
}
