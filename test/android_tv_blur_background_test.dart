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
