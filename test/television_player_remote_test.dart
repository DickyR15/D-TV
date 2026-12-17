import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/back_safe_dialog.dart';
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
              builder: (_) => BackSafeDialog(
                autofocus: false,
                child: TelevisionSettingsDialog(
                speed: 1.0,
                quality: 0,
                qualities: const [720, 1080],
                favorite: false,
                onFavorite: () {},
                decoder: TelevisionDecoder.automatic,
                ),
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
      expect(focusedRemoteButton().toString(), contains('tv-decoder-'));
    }
    expect(focusedRemoteButton(), const ValueKey('tv-decoder-software'));
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(result?.decoder, TelevisionDecoder.software);
  });

  testWidgets('TV remote opens read-only actual playback information', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(960, 540);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    const diagnostics = '播放引擎：MPV\n實際解碼：軟體解碼\n影音同步差：0.01 秒';
    TelevisionPlaybackSetting? selected;
    var refreshCount = 0;
    final liveInfo = ValueNotifier<String>(diagnostics);
    addTearDown(liveInfo.dispose);
    var dismissed = 0;
    await tester.pumpWidget(MaterialApp(
      shortcuts: {
        ...WidgetsApp.defaultShortcuts,
        const SingleActivator(LogicalKeyboardKey.select): const ActivateIntent(),
      },
      home: Builder(builder: (context) => Scaffold(
        body: TextButton(
          autofocus: true,
          onPressed: () async {
            selected = await showDialog<TelevisionPlaybackSetting>(
              context: context,
              builder: (_) => BackSafeDialog(
                autofocus: false,
                child: TelevisionSettingsDialog(
                  speed: 1, quality: 0, qualities: const [1080],
                  favorite: false, onFavorite: () {},
                ),
              ),
            );
            if (selected?.showActualPlaybackInfo == true && context.mounted) {
              await showDialog<void>(
                context: context,
                builder: (_) => BackSafeDialog(
                  autofocus: false,
                  onDismissed: () => dismissed++,
                  child: ValueListenableBuilder<String>(
                    valueListenable: liveInfo,
                    builder: (_, value, _) => TelevisionPlaybackInfoDialog(
                      info: value,
                      onRefresh: () {
                        refreshCount++;
                        liveInfo.value = '$diagnostics\n刷新次數：$refreshCount';
                      },
                    ),
                  ),
                ),
              );
            }
          },
          child: const Text('播放設定'),
        ),
      )),
    ));
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
    await tester.pumpAndSettle();
    expect(focusedRemoteButton(), const ValueKey('tv-actual-playback-info'));
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(selected?.showActualPlaybackInfo, isTrue);
    expect(selected?.decoder, isNull);
    expect(find.text(diagnostics), findsOneWidget);
    expect(focusedRemoteButton(), const ValueKey('tv-playback-info-refresh'));
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(refreshCount, 1);
    expect(find.textContaining('刷新次數：1'), findsOneWidget);
    expect(focusedRemoteButton(), const ValueKey('tv-playback-info-refresh'));
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
    await tester.pumpAndSettle();
    expect(focusedRemoteButton(), const ValueKey('tv-playback-info-close'));
    // A live diagnostic update must not steal focus from Return.
    liveInfo.value = '$diagnostics\nSecond sample';
    await tester.pumpAndSettle();
    expect(focusedRemoteButton(), const ValueKey('tv-playback-info-close'));
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
    await tester.pumpAndSettle();
    expect(focusedRemoteButton(), const ValueKey('tv-playback-info-refresh'));
    await tester.sendKeyDownEvent(LogicalKeyboardKey.select);
    await tester.pump();
    expect(refreshCount, 1);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(refreshCount, 2);
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pumpAndSettle();
    expect(focusedRemoteButton(), const ValueKey('tv-playback-info-close'));
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(find.byType(TelevisionPlaybackInfoDialog), findsNothing);
    expect(dismissed, 1);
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
              builder: (_) => BackSafeDialog(
                autofocus: false,
                child: TelevisionEpisodeDialog(
                  episodes: List.generate(100, (i) => Episode({'id': '$i'}, i + 1)),
                  currentIndex: 30,
                ),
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

  testWidgets('TV episode dialog mounts distant current row and exits using D-pad',
      (tester) async {
    tester.view.physicalSize = const Size(960, 540);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    var returned = false;
    await tester.pumpWidget(MaterialApp(home: Scaffold(body: Builder(
      builder: (context) => TextButton(
        onPressed: () async {
          await showDialog<int>(
            context: context,
            builder: (_) => BackSafeDialog(
              autofocus: false,
              child: TelevisionEpisodeDialog(
                episodes: List.generate(200, (i) => Episode({'id': '$i'}, i + 1)),
                currentIndex: 199,
              ),
            ),
          );
          returned = true;
        },
        child: const Text('open'),
      ),
    ))));
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    expect(FocusManager.instance.primaryFocus?.debugLabel, 'remote-200');
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pumpAndSettle();
    expect(focusedRemoteButton(), const ValueKey('tv-episode-return'));
    // No custom Select shortcut installed: direct hardware activation.
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(returned, isTrue);
    expect(find.byType(TelevisionEpisodeDialog), findsNothing);
  });

  testWidgets('plain remote buttons accept hardware confirmation without global shortcuts',
      (tester) async {
    var activated = 0;
    await tester.pumpWidget(MaterialApp(home: Scaffold(
      body: RemoteButton(
        label: '確認',
        autofocus: true,
        onPressed: () => activated++,
      ),
    )));
    await tester.pumpAndSettle();
    await tester.sendKeyDownEvent(LogicalKeyboardKey.select);
    await tester.pump();
    expect(activated, 0);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(activated, 1);
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(activated, 2);
  });


  testWidgets('TV settings lower controls and Return stay reachable with a remote',
      (tester) async {
    tester.view.physicalSize = const Size(960, 540);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    var favorites = 0;
    await tester.pumpWidget(MaterialApp(home: Scaffold(body: Builder(
      builder: (context) => TextButton(
        onPressed: () => showDialog<TelevisionPlaybackSetting>(
          context: context,
          builder: (_) => BackSafeDialog(
            autofocus: false,
            child: TelevisionSettingsDialog(
              speed: 1, quality: 0, qualities: const [720, 1080],
              favorite: false, onFavorite: () => favorites++,
              decoder: TelevisionDecoder.automatic,
              compatibleRendering: false,
            ),
          ),
        ),
        child: const Text('open'),
      ),
    ))));

    Future<void> open() async {
      await tester.tap(find.text('open'));
      await tester.pumpAndSettle();
    }

    Future<void> moveDownTo(Key key) async {
      for (var i = 0; i < 24 && focusedRemoteButton() != key; i++) {
        await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
        await tester.pumpAndSettle();
      }
      expect(focusedRemoteButton(), key);
    }

    await open();
    await moveDownTo(const ValueKey('tv-settings-favorite'));
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(favorites, 1);
    expect(find.byType(TelevisionSettingsDialog), findsNothing);

    await open();
    await moveDownTo(const ValueKey('tv-settings-return'));
    // Verify the full reverse path, not just the visible bottom controls.
    for (var i = 0; i < 24 &&
        focusedRemoteButton() != const ValueKey('tv-actual-playback-info'); i++) {
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
      await tester.pumpAndSettle();
      expect(focusedRemoteButton(), isNotNull);
    }
    expect(focusedRemoteButton(), const ValueKey('tv-actual-playback-info'));
    await moveDownTo(const ValueKey('tv-settings-return'));
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(favorites, 1);
    expect(find.byType(TelevisionSettingsDialog), findsNothing);
  });

}
