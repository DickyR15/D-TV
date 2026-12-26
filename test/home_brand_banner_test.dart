import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/home_screen.dart';
import 'package:hgtv/models.dart';

import 'fixtures.dart';

class _BrandBannerRepository extends FixtureRepository {
  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('desktop brand slogan never slides under the header controls', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    addTearDown(() => tester.binding.setSurfaceSize(null));

    Future<void> pumpAtWidth(double width) async {
      await tester.binding.setSurfaceSize(Size(width, 800));
      await tester.pumpWidget(
        MaterialApp(
          home: AppLayout(
            television: false,
            formFactor: FormFactor.window,
            child: HomeScreen(
              repository: _BrandBannerRepository(),
              store: store,
            ),
          ),
        ),
      );
      // Catalog initialization can include ongoing animations.
      await tester.pump(const Duration(milliseconds: 350));
      expect(tester.takeException(), isNull, reason: 'width=$width');
    }

    final slogan = find.byKey(const ValueKey('home-brand-slogan'));
    final sourceSwitcher = find.byKey(
      const ValueKey('home-source-switch-desktop'),
    );
    final coverBlurToggle = find.byKey(const ValueKey('toggle-cover-blur'));

    void expectSloganClearOfControls(double width) {
      expect(slogan, findsOneWidget, reason: 'width=$width');
      expect(find.text('短劇・漫劇・AI 劇'), findsOneWidget);
      expect(find.text('熱門榜單・收藏追劇・隨選即播'), findsOneWidget);
      final sloganRect = tester.getRect(slogan);
      // The source switcher is the leftmost header control; the
      // cover-blur (eye) toggle and the search field sit to its
      // right, so clearing it clears all of them.
      expect(
        sloganRect.right,
        lessThanOrEqualTo(tester.getRect(sourceSwitcher).left),
        reason: 'width=$width slogan=$sloganRect',
      );
      expect(
        sloganRect.right,
        lessThanOrEqualTo(tester.getRect(coverBlurToggle).left),
        reason: 'width=$width slogan=$sloganRect',
      );
      expect(
        sloganRect.right,
        lessThanOrEqualTo(tester.getRect(find.byType(TextField).first).left),
        reason: 'width=$width slogan=$sloganRect',
      );
    }

    // Wide window: original banner layout, slogan fully visible.
    await pumpAtWidth(1600);
    expectSloganClearOfControls(1600);

    // Narrowed window from the report (~1280 logical px): the logo
    // box shrinks so the slogan ends before the source/eye/search
    // controls instead of being covered by them.
    await pumpAtWidth(1280);
    expectSloganClearOfControls(1280);

    // Too narrow for a minimum logo plus the slogan next to the
    // search row: the slogan hides, the controls stay usable.
    await pumpAtWidth(1024);
    expect(slogan, findsNothing);
    expect(find.text('短劇・漫劇・AI 劇'), findsNothing);
    expect(find.text('熱門榜單・收藏追劇・隨選即播'), findsNothing);
    expect(sourceSwitcher, findsOneWidget);
    expect(coverBlurToggle, findsOneWidget);
    expect(find.byType(TextField), findsWidgets);

    // Below the wide-controls breakpoint the search row collapses to
    // icons, freeing enough room for the slogan again; it must
    // still clear the leftmost header control.
    await pumpAtWidth(800);
    expect(slogan, findsOneWidget);
    expect(
      tester.getRect(slogan).right,
      lessThanOrEqualTo(tester.getRect(sourceSwitcher).left),
    );
  });
}
