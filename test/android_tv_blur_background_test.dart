import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/android_tv_blur_background.dart';
import 'package:media_kit_video/media_kit_video.dart';

void main() {
  testWidgets('Copy background reuses texture and handles ID changes', (tester) async {
    final id = ValueNotifier<int?>(null);
    addTearDown(id.dispose);
    await tester.pumpWidget(
      MaterialApp(
        home: AndroidTvBlurBackground(textureId: id, aspectRatio: 9 / 16),
      ),
    );
    expect(find.byType(Texture), findsNothing);
    id.value = 12;
    await tester.pump();
    expect(tester.widget<Texture>(find.byType(Texture)).textureId, 12);
    expect(find.byType(Video), findsNothing);
    final canvas = tester.widget<SizedBox>(
      find.byKey(const ValueKey('android-tv-blur-canvas')),
    );
    expect(canvas.width, lessThanOrEqualTo(320));
    id.value = 24;
    await tester.pump();
    expect(tester.widget<Texture>(find.byType(Texture)).textureId, 24);
    id.value = null;
    await tester.pump();
    expect(find.byType(Texture), findsNothing);
  });

  testWidgets('static poster fallback never mounts another live texture', (tester) async {
    var loads = 0;
    await tester.pumpWidget(MaterialApp(
      home: AndroidTvPosterBlurBackground(cachedPoster: () async {
        loads++;
        return null;
      }),
    ));
    await tester.pumpAndSettle();
    expect(loads, 1);
    expect(find.byType(Texture), findsNothing);
    expect(find.byType(Video), findsNothing);
    expect(find.byType(DecoratedBox), findsWidgets);
  });

  testWidgets('lightweight mode renders the same texture at lower logical cost',
      (tester) async {
    final id = ValueNotifier<int?>(42);
    addTearDown(id.dispose);
    await tester.pumpWidget(MaterialApp(
      home: AndroidTvBlurBackground(
        textureId: id,
        aspectRatio: 9 / 16,
        lightweight: true,
      ),
    ));
    final canvas = tester.widget<SizedBox>(
      find.byKey(const ValueKey('android-tv-blur-canvas')),
    );
    expect(canvas.width, lessThanOrEqualTo(160));
    final texture = tester.widget<Texture>(find.byType(Texture));
    expect(texture.textureId, 42);
    expect(texture.filterQuality, FilterQuality.none);
    expect(find.byType(ImageFiltered), findsOneWidget);
    expect(find.byType(Video), findsNothing);
  });

  testWidgets('invalid aspect ratio does not draw a texture', (tester) async {
    final id = ValueNotifier<int?>(1);
    addTearDown(id.dispose);
    await tester.pumpWidget(
      MaterialApp(
        home: AndroidTvBlurBackground(textureId: id, aspectRatio: 0),
      ),
    );
    expect(find.byType(Texture), findsNothing);
  });
}
