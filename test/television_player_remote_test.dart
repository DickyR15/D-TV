import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/playback_preferences.dart';
import 'package:hgtv/remote_widgets.dart';
import 'package:hgtv/television_controls.dart';

Key? focusedRemoteButton() => FocusManager.instance.primaryFocus?.context
    ?.findAncestorWidgetOfExactType<RemoteButton>()?.key;

void main() {
  testWidgets('TV playback dialog reaches decoder by D-pad and saves by OK', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(960, 540);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    TelevisionPlaybackSetting? result;
    await tester.pumpWidget(MaterialApp(
      shortcuts: {
        ...WidgetsApp.defaultShortcuts,
        const SingleActivator(LogicalKeyboardKey.select): const ActivateIntent(),
      },
      home: Builder(builder: (context) => Scaffold(
        body: TextButton(
          autofocus: true,
          onPressed: () async {
            result = await showDialog<TelevisionPlaybackSetting>(
              context: context,
              builder: (_) => TelevisionSettingsDialog(
                speed: 1.0,
                quality: 0,
                qualities: const [720, 1080],
                favorite: false,
                onFavorite: () {},
                decoder: TelevisionDecoder.automatic,
              ),
            );
          },
          child: const Text('播放設定'),
        ),
      )),
    ));
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();

    // Enter the decoder group using only arrows, even below the viewport.
    for (var i = 0; i < 10 &&
        !(focusedRemoteButton().toString().contains('tv-decoder-')); i++) {
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
      await tester.pumpAndSettle();
    }
    expect(focusedRemoteButton().toString(), contains('tv-decoder-'));
    for (var i = 0; i < 3 &&
        focusedRemoteButton() != const ValueKey('tv-decoder-software'); i++) {
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
      await tester.pumpAndSettle();
    }
    expect(focusedRemoteButton(), const ValueKey('tv-decoder-software'));
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(result?.decoder, TelevisionDecoder.software);
  });

  testWidgets('native SurfaceView opt-in is hidden by default and selectable',
      (tester) async {
    tester.view.physicalSize = const Size(960, 540);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    TelevisionPlaybackSetting? selected;
    Future<void> show({required bool? enabled}) async {
      await tester.pumpWidget(MaterialApp(
        home: Builder(builder: (context) => Scaffold(
          body: TextButton(
            key: const ValueKey('open-native-test-settings'),
            onPressed: () async {
              selected = await showDialog<TelevisionPlaybackSetting>(
                context: context,
                builder: (_) => TelevisionSettingsDialog(
                  speed: 1, quality: 0, qualities: const [1080],
                  favorite: false, onFavorite: () {},
                  decoder: TelevisionDecoder.automatic,
                  nativeSurfaceTest: enabled,
                ),
              );
            },
            child: const Text('設定'),
          ),
        )),
      ));
      await tester.tap(find.byKey(const ValueKey('open-native-test-settings')));
      await tester.pumpAndSettle();
    }
    const key = ValueKey('tv-native-surface-test');
    await show(enabled: null);
    expect(find.byKey(key), findsNothing);
    Navigator.of(tester.element(find.byType(TelevisionSettingsDialog))).pop();
    await tester.pumpAndSettle();
    await show(enabled: false);
    final button = find.byKey(key);
    expect(button, findsOneWidget);
    await tester.ensureVisible(button);
    await tester.pumpAndSettle();
    await tester.tap(button);
    await tester.pumpAndSettle();
    expect(selected?.nativeSurfaceTest, isTrue);
    expect(selected?.decoder, isNull);
  });

  testWidgets('long TV episode grid restores current focus and selects next', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(960, 540);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    int? result;
    await tester.pumpWidget(MaterialApp(
      shortcuts: {
        ...WidgetsApp.defaultShortcuts,
        const SingleActivator(LogicalKeyboardKey.select): const ActivateIntent(),
      },
      home: Builder(builder: (context) => Scaffold(
        body: TextButton(
          autofocus: true,
          onPressed: () async {
            result = await showDialog<int>(
              context: context,
              builder: (_) => TelevisionEpisodeDialog(
                episodes: List.generate(100, (i) => Episode({'id': '$i'}, i + 1)),
                currentIndex: 30,
              ),
            );
          },
          child: const Text('選集'),
        ),
      )),
    ));
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    // Use the current episode to move vertically within the offscreen grid.
    final grid = tester.widget<RemoteGrid>(find.byType(RemoteGrid));
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(result, 30 + grid.columns);
  });
}
