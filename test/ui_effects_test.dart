import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/app_theme.dart';
import 'package:hgtv/home_screen.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/local_store.dart';
import 'package:hgtv/source_switcher_sheet.dart';
import 'package:hgtv/ui_effects.dart';

import 'fixtures.dart';

class _NoCoverRepository extends FixtureRepository {
  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';
}

Widget _host(Widget child, {bool television = false}) => MaterialApp(
  theme: AppTheme.dark,
  home: AppLayout(
    television: television,
    formFactor: television ? FormFactor.television : FormFactor.phone,
    child: Scaffold(body: Center(child: child)),
  ),
);

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('dialog and sheet themes are translucent', () {
    for (final theme in [AppTheme.light, AppTheme.dark]) {
      expect(theme.dialogTheme.backgroundColor!.a, lessThan(1));
      expect(theme.bottomSheetTheme.backgroundColor!.a, lessThan(1));
    }
  });

  testWidgets('glass blurs on phone but not on TV', (tester) async {
    await tester.pumpWidget(
      _host(const GlassSurface(child: SizedBox(width: 80, height: 40))),
    );
    expect(find.byType(BackdropFilter), findsOneWidget);

    await tester.pumpWidget(
      _host(
        const GlassSurface(child: SizedBox(width: 80, height: 40)),
        television: true,
      ),
    );
    // TV degradation: translucent solid, no blur pass.
    expect(find.byType(BackdropFilter), findsNothing);
  });

  testWidgets('press scale shrinks on pointer down, grows on focus', (
    tester,
  ) async {
    await tester.pumpWidget(
      _host(
        const PressScale(
          focused: true,
          child: SizedBox(width: 80, height: 40),
        ),
      ),
    );
    AnimatedScale scale() =>
        tester.widget<AnimatedScale>(find.byType(AnimatedScale));
    expect(scale().scale, 1.04);

    final gesture = await tester.startGesture(
      tester.getCenter(find.byType(PressScale)),
    );
    await tester.pump();
    expect(scale().scale, 0.96);
    await gesture.up();
    await tester.pump();
    expect(scale().scale, 1.04);
  });

  testWidgets('startup logo animates in and tap skips to settled', (
    tester,
  ) async {
    await tester.pumpWidget(_host(const StartupLogo()));
    expect(find.text('D TV'), findsOneWidget);
    double opacity() => tester
        .widget<Opacity>(
          find.ancestor(of: find.text('D TV'), matching: find.byType(Opacity)),
        )
        .opacity;
    expect(opacity(), lessThan(1));
    await tester.tap(find.byType(StartupLogo));
    await tester.pump();
    expect(opacity(), 1);
    // Settles within about a second without any artificial delay.
    await tester.pump(StartupLogo.duration);
    expect(opacity(), 1);
  });

  testWidgets('source switcher presents from the top and handle dismisses', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    Object? result = 'unset';
    await tester.binding.setSurfaceSize(const Size(1280, 800));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    await tester.pumpWidget(
      MaterialApp(
        theme: AppTheme.dark,
        home: AppLayout(
          television: false,
          formFactor: FormFactor.phone,
          child: Builder(
            builder: (context) => Scaffold(
              body: TextButton(
                onPressed: () async {
                  result = await showSourceSwitcherSheet(
                    context,
                    store: store,
                    selectedId: 'kkys',
                    canManage: false,
                  );
                },
                child: const Text('open'),
              ),
            ),
          ),
        ),
      ),
    );
    await tester.tap(find.text('open'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 350));

    // Anchored to the top edge, not the bottom.
    final titleTop = tester.getTopLeft(find.text('切換站源')).dy;
    expect(titleTop, lessThan(80));
    // Compact width (Hope-like), no search box.
    expect(find.byKey(const ValueKey('source-switcher-search')), findsNothing);
    expect(tester.getSize(find.byType(GlassSurface)).width, lessThanOrEqualTo(560));
    final handle = find.byKey(const ValueKey('source-switcher-top-handle'));
    expect(handle, findsOneWidget);

    await tester.tap(handle);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 350));
    expect(find.text('切換站源'), findsNothing);
    expect(result, isNull);
  });

  testWidgets('top-right theme toggle flips and persists', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final preferences = await SharedPreferences.getInstance();
    final store = testStore(preferences);
    addTearDown(store.dispose);
    await store.setThemeMode('dark');
    await tester.pumpWidget(
      AnimatedBuilder(
        animation: store,
        builder: (context, _) => MaterialApp(
          theme: AppTheme.light,
          darkTheme: AppTheme.dark,
          themeMode: AppTheme.mode(store.themeMode),
          home: AppLayout(
            television: false,
            formFactor: FormFactor.phone,
            child: HomeScreen(repository: _NoCoverRepository(), store: store),
          ),
        ),
      ),
    );
    await tester.pump(const Duration(milliseconds: 350));
    final toggle = find.byKey(const ValueKey('home-theme-toggle'));
    expect(toggle, findsOneWidget);
    // Dark theme shows the sun (tap to go light).
    expect(find.byIcon(Icons.light_mode_rounded), findsOneWidget);

    await tester.tap(toggle);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 350));
    expect(store.themeMode, 'light');
    expect(find.byIcon(Icons.dark_mode_rounded), findsOneWidget);
    // Persisted locally: a fresh store over the same preferences
    // (simulated restart) reads the choice back.
    expect(LocalStore(preferences).themeMode, 'light');

    await tester.tap(toggle);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 350));
    expect(store.themeMode, 'dark');
    expect(LocalStore(preferences).themeMode, 'dark');
  });
}
