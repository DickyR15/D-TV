import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:hgtv/app_layout.dart';
import 'package:hgtv/control_settings_screen.dart';
import 'package:hgtv/local_store.dart';
import 'package:hgtv/player_shortcuts.dart';
import 'package:hgtv/settings_screen.dart';

import 'fixtures.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  Future<LocalStore> pumpControl(WidgetTester tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    tester.view.physicalSize = const Size(1280, 1000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(
      MaterialApp(
        home: AppLayout(
          television: false,
          formFactor: FormFactor.window,
          child: ControlSettingsScreen(store: store),
        ),
      ),
    );
    await tester.pumpAndSettle();
    return store;
  }

  testWidgets('settings shows a 控制 entry on desktop', (tester) async {
    debugDefaultTargetPlatformOverride = TargetPlatform.windows;
    try {
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      tester.view.physicalSize = const Size(1280, 1000);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      await tester.pumpWidget(
        MaterialApp(
          home: AppLayout(
            television: false,
            formFactor: FormFactor.window,
            child: SettingsScreen(
              repository: FixtureRepository(),
              store: store,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      final entry = find.byKey(const ValueKey('control-setting'));
      await tester.scrollUntilVisible(entry, 160);
      await tester.pumpAndSettle();
      expect(entry, findsOneWidget);
      await tester.tap(entry);
      await tester.pumpAndSettle();
      expect(find.text('播放／暫停'), findsOneWidget);
      expect(find.text('空白鍵、K'), findsOneWidget);
      await tester.pumpWidget(const SizedBox.shrink());
    } finally {
      debugDefaultTargetPlatformOverride = null;
    }
  });

  testWidgets('record a second slot, resolve a conflict, restore defaults', (
    tester,
  ) async {
    debugDefaultTargetPlatformOverride = TargetPlatform.windows;
    try {
      final store = await pumpControl(tester);
      PlayerShortcutBindings bindings() =>
          store.playbackPreferences.effectiveShortcutBindings;

      // Defaults are shown and restore-all starts disabled.
      expect(find.text('播放／暫停'), findsOneWidget);
      expect(find.text('Page Down'), findsOneWidget);
      expect(find.text('F、F11'), findsOneWidget);
      expect(
        tester
            .widget<OutlinedButton>(
              find.byKey(const ValueKey('control-restore-all')),
            )
            .onPressed,
        isNull,
      );

      // Record P into mute's empty second slot and save.
      final muteRow = find.byKey(const ValueKey('control-action-mute'));
      await tester.scrollUntilVisible(muteRow, 160);
      await tester.tap(muteRow);
      await tester.pumpAndSettle();
      expect(find.text('設定靜音／取消靜音'), findsOneWidget);
      await tester.sendKeyEvent(LogicalKeyboardKey.keyP);
      await tester.pumpAndSettle();
      expect(find.textContaining('已錄入「P」'), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('control-save')));
      await tester.pumpAndSettle();
      expect(bindings().slotsFor(PlayerShortcutAction.mute), [
        PlayerKeyBinding.of(LogicalKeyboardKey.keyM),
        PlayerKeyBinding.of(LogicalKeyboardKey.keyP),
      ]);

      // Recording Space for mute conflicts with 播放／暫停; confirming the
      // rebind steals it from the original action.
      await tester.tap(muteRow);
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('control-slot-0')));
      await tester.pumpAndSettle();
      await tester.sendKeyEvent(LogicalKeyboardKey.space);
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('control-conflict-message')),
        findsOneWidget,
      );
      expect(find.textContaining('已用於「播放／暫停」'), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('control-conflict-rebind')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('control-save')));
      await tester.pumpAndSettle();
      expect(
        bindings().slotsFor(PlayerShortcutAction.mute).first,
        PlayerKeyBinding.of(LogicalKeyboardKey.space),
      );
      expect(bindings().slotsFor(PlayerShortcutAction.playPause).first, isNull);

      // Reserved keys are refused with an explanation, not recorded.
      final fullscreenRow = find.byKey(
        const ValueKey('control-action-fullscreen'),
      );
      await tester.scrollUntilVisible(fullscreenRow, 160);
      await tester.tap(fullscreenRow);
      await tester.pumpAndSettle();
      await tester.sendKeyEvent(LogicalKeyboardKey.f1);
      await tester.pumpAndSettle();
      expect(find.textContaining('F1 固定用於顯示桌面快捷鍵說明'), findsOneWidget);
      await tester.tap(find.text('取消'));
      await tester.pumpAndSettle();
      expect(
        bindings().slotsFor(PlayerShortcutAction.fullscreen),
        PlayerShortcutBindings.defaults.slotsFor(
          PlayerShortcutAction.fullscreen,
        ),
      );

      // Restore-all returns every action to the shipped defaults.
      final restoreAll = find.byKey(const ValueKey('control-restore-all'));
      await tester.scrollUntilVisible(restoreAll, 160);
      await tester.tap(restoreAll);
      await tester.pumpAndSettle();
      await tester.tap(
        find.byKey(const ValueKey('control-restore-all-confirm')),
      );
      await tester.pumpAndSettle();
      expect(bindings(), PlayerShortcutBindings.defaults);

      // The enable switch persists through the same preference set.
      final toggle = find.byKey(const ValueKey('control-shortcuts-enabled'));
      await tester.scrollUntilVisible(toggle, -160);
      await tester.tap(toggle);
      await tester.pumpAndSettle();
      expect(store.playbackPreferences.keyboardShortcutsEnabled, isFalse);
      await tester.pumpWidget(const SizedBox.shrink());
    } finally {
      debugDefaultTargetPlatformOverride = null;
    }
  });
}
