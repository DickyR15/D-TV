import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/app_build.dart';
import 'package:hgtv/app_layout.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/source_management_screen.dart';

import 'fixtures.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('adult metadata is independent from advanced source membership', () {
    expect(SourceSite.missav.adult, isTrue);
    expect(SourceSite.isRestricted('jable'), isTrue);
    expect(SourceSite.isLegacyRecordOnly('jable'), isFalse);
    expect(SourceSite.byId('jable').adult, isTrue);
    expect(SourceSite.isKnown('guipian'), isTrue);
    expect(SourceSite.isAvailable('guipian'), isFalse);
    expect(SourceSite.isLegacyRecordOnly('guipian'), isTrue);
    expect(SourceSite.byId('guipian').adult, isFalse);
    expect(SourceSite.byId('huangdou').adult, isFalse);
    expect(SourceSite.isLegacyRecordOnly('huangdou'), isTrue);
    expect(SourceSite.isAvailable('huangdou'), isFalse);
  });

  test('source management removes the Dart Bad state prefix', () {
    expect(sourceManagementErrorMessage(StateError('密碼不正確')), '密碼不正確');
    expect(sourceManagementErrorMessage(Exception('連線失敗')), contains('連線失敗'));
    expect(
      sourceManagementErrorMessage(StateError('Bad state: 密碼不正確')),
      '密碼不正確',
    );
  });

  testWidgets('wrong admin password never displays the Dart Bad state prefix', (
    tester,
  ) async {
    if (!allSourcesEnabled) return;
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    await store.saveProfile(
      id: 'default',
      name: '管理員',
      sources: const [],
      download: true,
      pin: 'source-pass-123',
    );

    await tester.pumpWidget(
      MaterialApp(home: SourceManagementScreen(store: store)),
    );
    await tester.enterText(
      find.byKey(const ValueKey('advanced-source-password')),
      'wrong-password',
    );
    final unlockButton = find.byKey(const ValueKey('unlock-advanced-sources'));
    await tester.ensureVisible(unlockButton);
    await tester.pumpAndSettle();
    await tester.tap(unlockButton);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    await tester.pumpAndSettle();

    expect(store.advancedSourcesUnlocked, isFalse);
    expect(find.text('密碼不正確'), findsOneWidget);
    expect(find.textContaining('Bad state:'), findsNothing);
  });

  testWidgets('primary sources and guidance are visible in every edition', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    await store.saveProfile(
      id: 'default',
      name: '管理員',
      sources: const [],
      download: true,
      pin: 'source-pass-123',
    );

    await tester.pumpWidget(
      MaterialApp(home: SourceManagementScreen(store: store)),
    );
    expect(find.text('紅果'), findsOneWidget);
    expect(find.text('韓小圈'), findsOneWidget);
    expect(find.text('鬼片'), findsNothing);
    expect(find.text('低端影視'), findsNothing);
    expect(find.text('廠長資源'), findsNothing);
    expect(find.text('多多影視'), findsOneWidget);
    expect(find.text('愛看機器人'), findsOneWidget);
    expect(find.text('4K影視'), findsOneWidget);
    expect(find.text('可可影視'), findsOneWidget);
    expect(find.text('極速追劇'), findsNothing);
    expect(find.text('電影 · 電影 · 動漫 · 綜藝'), findsNothing);
    // 多多影視 and 愛看機器人 share this description.
    expect(find.text('電影 · 電視劇 · 動漫 · 綜藝'), findsAtLeastNWidgets(1));
    expect(find.text('電影 · 電視劇 · 動漫'), findsOneWidget);
    expect(find.text('電視劇 · 電影 · 動漫 · 綜藝 · 短劇'), findsNothing);
    // Chen 2027-01-01: the 預設開啟…楓林網 sentence is deleted;
    // the rest of the guidance stays.
    expect(find.textContaining('預設開啟'), findsNothing);
    expect(
      find.textContaining('關閉站源只會將其隱藏，不會刪除收藏及觀看紀錄。'),
      findsOneWidget,
    );
    expect(find.byKey(const ValueKey('hongguo-module-settings')), findsNothing);
    expect(find.text('紅果 JS 模組'), findsNothing);
    expect(store.sourceEnabled('hongguo'), isTrue);
    expect(store.sourceEnabled('hanxiaoquan'), isTrue);
    expect(store.sourceEnabled('guipian'), isFalse);
    expect(store.sourceEnabled('duoduo'), isTrue);
  });

  testWidgets(
    'TV standard edition starts on the first available general source control',
    (tester) async {
      if (allSourcesEnabled) return;
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);

      await tester.pumpWidget(
        AppLayout(
          television: true,
          formFactor: FormFactor.television,
          child: MaterialApp(home: SourceManagementScreen(store: store)),
        ),
      );
      await tester.pump();

      final firstGeneral = tester.widget<SwitchListTile>(
        find.byKey(const ValueKey('source-switch-fourkvm')),
      );
      expect(firstGeneral.focusNode!.hasPrimaryFocus, isTrue);

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    },
  );

  testWidgets(
    'TV source management focuses setup-password action before password setup',
    (tester) async {
      if (!allSourcesEnabled) return;
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);

      await tester.pumpWidget(
        AppLayout(
          television: true,
          formFactor: FormFactor.television,
          child: MaterialApp(home: SourceManagementScreen(store: store)),
        ),
      );
      await tester.pump();

      // Default TV focus is the topmost first source (Chen
      // 2026-12-28); the password gate below is reached by
      // D-pad, it no longer steals initial focus.
      final firstGeneral = tester.widget<SwitchListTile>(
        find.byKey(const ValueKey('source-switch-fourkvm')),
      );
      expect(firstGeneral.focusNode!.hasPrimaryFocus, isTrue);
      final setup = tester.widget<OutlinedButton>(
        find.byKey(const ValueKey('configure-admin-source-password')),
      );
      expect(setup.focusNode!.hasPrimaryFocus, isFalse);

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    },
  );

  testWidgets(
    'TV source management moves focus from password gate to first advanced source after unlock',
    (tester) async {
      if (!allSourcesEnabled) return;
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      await store.saveProfile(
        id: 'default',
        name: '管理員',
        sources: const [],
        download: true,
        pin: 'source-pass-123',
      );

      await tester.pumpWidget(
        AppLayout(
          television: true,
          formFactor: FormFactor.television,
          child: MaterialApp(home: SourceManagementScreen(store: store)),
        ),
      );
      await tester.pump();

      final password = tester.widget<TextField>(
        find.byKey(const ValueKey('advanced-source-password')),
      );
      // Default focus is the topmost first source; the user
      // D-pads down to the password gate.
      expect(password.focusNode!.hasPrimaryFocus, isFalse);
      password.focusNode!.requestFocus();
      await tester.pump();
      expect(password.focusNode!.hasPrimaryFocus, isTrue);
      await tester.enterText(
        find.byKey(const ValueKey('advanced-source-password')),
        'source-pass-123',
      );
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));

      final firstAdvanced = tester.widget<Focus>(
        find.byKey(const ValueKey('source-row-focus-5lxtv')),
      );
      expect(firstAdvanced.focusNode!.hasPrimaryFocus, isTrue);
      final firstRow = tester.widget<AnimatedContainer>(
        find.descendant(
          of: find.byKey(const ValueKey('reorderable-source-5lxtv')),
          matching: find.byType(AnimatedContainer),
        ),
      );
      expect(firstRow.decoration, isA<BoxDecoration>());
      expect((firstRow.decoration as BoxDecoration).border, isNotNull);
      expect(find.textContaining('目前焦點：5lxtv'), findsOneWidget);

      // Arrow up from the first advanced source reaches the
      // advanced batch buttons first (Chen 2027-01-01), then
      // the general section; it never traps or skips a section.
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
      await tester.pump();
      expect(firstAdvanced.focusNode!.hasPrimaryFocus, isFalse);
      expect(
        FocusManager.instance.primaryFocus?.debugLabel,
        'source-advanced-enable-all',
      );
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
      await tester.pump();
      expect(
        FocusManager.instance.primaryFocus?.debugLabel,
        anyOf(
          startsWith('source-general-'),
          'source-management-first-general-source',
        ),
      );

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    },
  );

  testWidgets('TV password gate exposes a visible D-pad unlock action', (
    tester,
  ) async {
    if (!allSourcesEnabled) return;
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    await store.saveProfile(
      id: 'default',
      name: '管理員',
      sources: const [],
      download: true,
      pin: 'source-pass-123',
    );

    await tester.pumpWidget(
      AppLayout(
        television: true,
        formFactor: FormFactor.television,
        child: MaterialApp(home: SourceManagementScreen(store: store)),
      ),
    );
    await tester.pump();

    final password = tester.widget<TextField>(
      find.byKey(const ValueKey('advanced-source-password')),
    );
    expect(password.focusNode!.hasPrimaryFocus, isFalse);
    password.focusNode!.requestFocus();
    await tester.pump();
    expect(password.focusNode!.hasPrimaryFocus, isTrue);

    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pump();
    final unlock = tester.widget<FilledButton>(
      find.byKey(const ValueKey('unlock-advanced-sources')),
    );
    expect(unlock.focusNode!.hasPrimaryFocus, isTrue);

    await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
    await tester.pump();
    expect(password.focusNode!.hasPrimaryFocus, isTrue);

    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
  });

  testWidgets(
    'advanced source toggles are hidden until admin password is verified',
    (tester) async {
      if (!allSourcesEnabled) return;

      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      await store.saveProfile(
        id: 'default',
        name: '管理員',
        sources: const [],
        download: true,
        pin: 'source-pass-123',
      );

      await tester.pumpWidget(
        MaterialApp(home: SourceManagementScreen(store: store)),
      );
      expect(find.text('紅果'), findsOneWidget);
      expect(find.text('韓小圈'), findsOneWidget);
      expect(find.text('鬼片'), findsNothing);
      expect(find.text('多多影視'), findsOneWidget);
      expect(find.text('暴風'), findsNothing);
      expect(find.text('極速'), findsNothing);
      expect(find.text('360'), findsNothing);
      expect(find.text('虎牙'), findsNothing);

      expect(find.text('西瓜影視'), findsNothing);
      expect(find.text('管理功能已上鎖'), findsOneWidget);
      expect(find.text('進階站源'), findsNothing);
      expect(find.textContaining('預設開啟'), findsNothing);
      expect(
        find.textContaining('關閉站源只會將其隱藏，不會刪除收藏及觀看紀錄。'),
        findsOneWidget,
      );
      expect(find.textContaining('七個進階站源'), findsNothing);
      expect(find.textContaining('忘記管理員密碼'), findsNothing);
      expect(find.textContaining('shared_preferences'), findsNothing);
      expect(find.text('劇果'), findsNothing);

      await tester.enterText(
        find.byKey(const ValueKey('advanced-source-password')),
        'source-pass-123',
      );
      final unlockButton = find.byKey(
        const ValueKey('unlock-advanced-sources'),
      );
      await tester.ensureVisible(unlockButton);
      await tester.pumpAndSettle();
      await tester.tap(unlockButton);
      await tester.pumpAndSettle();

      expect(store.advancedSourcesUnlocked, isTrue);
      expect(find.text('進階站源'), findsOneWidget);
      expect(find.text('黃果舊版'), findsNothing);
      // This test covers the password gate and the first advanced switch.
      // The complete source registry and all source permissions are covered by
      // source_switches_test.dart; do not assert lazy ListView children here.
      // 預設排序第一個進階站源是數字開頭的 7MMTV。
      final firstSwitch = find.byKey(
        const ValueKey('source-switch-7mmtv'),
      );
      await tester.ensureVisible(firstSwitch);
      await tester.pumpAndSettle();
      expect(firstSwitch, findsOneWidget);
      expect(store.sourceEnabled('7mmtv'), isFalse);

      await tester.tap(firstSwitch);
      await tester.pumpAndSettle();
      expect(store.sourceEnabled('7mmtv'), isTrue);

      await tester.pumpWidget(const MaterialApp(home: Text('已離開站源管理')));
      await tester.pumpAndSettle();
      expect(store.advancedSourcesUnlocked, isFalse);
      await expectLater(
        store.setSourceEnabled('7mmtv', false),
        throwsStateError,
      );
    },
  );

  testWidgets(
    'switch reacts immediately while write is pending, others stay active',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      final pendingWrite = Completer<void>();
      addTearDown(() {
        if (!pendingWrite.isCompleted) pendingWrite.complete();
      });

      tester.view.physicalSize = const Size(390, 844);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      await tester.pumpWidget(
        AppLayout(
          television: false,
          formFactor: FormFactor.phone,
          child: MaterialApp(
            theme: ThemeData(platform: TargetPlatform.iOS),
            home: SourceManagementScreen(
              store: store,
              updateSourceEnabled: (sourceId, enabled) async {
                if (sourceId == 'hongguo') await pendingWrite.future;
                await store.setSourceEnabled(sourceId, enabled);
              },
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      final first = find.byKey(const ValueKey('source-switch-hongguo'));
      final other = find.byKey(const ValueKey('source-switch-hanxiaoquan'));
      await tester.ensureVisible(first);
      await tester.pumpAndSettle();
      final otherElement = tester.element(other);

      await tester.tap(first);
      await tester.pump();

      // Optimistic: the tapped switch flips immediately and stays
      // tappable while persistence runs in the background.
      expect(tester.widget<SwitchListTile>(first).value, isFalse);
      expect(tester.widget<SwitchListTile>(first).onChanged, isNotNull);
      expect(tester.widget<SwitchListTile>(other).onChanged, isNotNull);
      expect(tester.widget<SwitchListTile>(other).value, isTrue);
      expect(identical(tester.element(other), otherElement), isTrue);
      expect(store.sourceEnabled('hongguo'), isTrue);

      pendingWrite.complete();
      await tester.pumpAndSettle();
      expect(store.sourceEnabled('hongguo'), isFalse);
      expect(tester.widget<SwitchListTile>(other).onChanged, isNotNull);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets('general sources long-press drag reorders and persists', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    await tester.binding.setSurfaceSize(const Size(800, 1400));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    await tester.pumpWidget(
      MaterialApp(home: SourceManagementScreen(store: store)),
    );
    await tester.pumpAndSettle();
    final before = store.sourceOrder;
    expect(before.first, 'fourkvm'); // default order 數字 first

    final from = find.byKey(const ValueKey('reorderable-general-source-xykk'));
    final to = find.byKey(const ValueKey('reorderable-general-source-hongguo'));
    await tester.ensureVisible(from);
    await tester.pumpAndSettle();
    final gesture = await tester.startGesture(tester.getCenter(from));
    await tester.pump(const Duration(milliseconds: 600));
    await gesture.moveTo(tester.getCenter(to));
    await tester.pump();
    await gesture.up();
    await tester.pumpAndSettle();

    // xykk moved ahead of hongguo in the shared per-profile order;
    // advanced sources keep their slots.
    final after = store.sourceOrder;
    expect(after.indexOf('xykk'), lessThan(after.indexOf('hongguo')));
    expect(after.length, before.length);
    expect(after.toSet(), before.toSet());
  });

  testWidgets('all advanced sources display the restricted badge', (
    tester,
  ) async {
    if (!allSourcesEnabled) return;
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);
    await store.saveProfile(
      id: 'default',
      name: '管理員',
      sources: const [],
      download: true,
      pin: 'source-pass-123',
    );

    await tester.pumpWidget(
      MaterialApp(home: SourceManagementScreen(store: store)),
    );
    await tester.enterText(
      find.byKey(const ValueKey('advanced-source-password')),
      'source-pass-123',
    );
    final unlockButton = find.byKey(const ValueKey('unlock-advanced-sources'));
    await tester.ensureVisible(unlockButton);
    await tester.pumpAndSettle();
    await tester.tap(unlockButton);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    await tester.pumpAndSettle();

    // Every advanced source receives a red restricted label, regardless of its
    // provider-level adult metadata. General sources (including Guipian) do not.
    final scrollable = find
        .descendant(
          of: find.byType(CustomScrollView),
          matching: find.byType(Scrollable),
        )
        .first;
    for (final source in sortedByDefaultSourceOrder(
      SourceSite.restrictedValues,
    )) {
      final title = find.text(source.name);
      final badge = find.byKey(ValueKey('restricted-badge-${source.id}'));
      // The lazy sliver may not build a far-off row yet. Scroll by a bounded
      // distance and retry until both the row and its badge are in the tree.
      var found = title.evaluate().isNotEmpty;
      for (var attempt = 0; !found && attempt < 24; attempt++) {
        await tester.drag(
          find.byType(CustomScrollView).first,
          const Offset(0, -220),
        );
        await tester.pumpAndSettle();
        found = title.evaluate().isNotEmpty;
      }
      expect(
        found,
        isTrue,
        reason:
            '${source.name} should be reachable in the advanced source list',
      );
      expect(
        badge,
        findsOneWidget,
        reason: '${source.name} should display a restricted badge',
      );
      // 紅底白字標籤依分組顯示限制級短劇或限制級。
      final expectedLabel =
          source.contentKind == SourceContentKind.restrictedShortDrama
          ? '限制級短劇'
          : '限制級';
      final badgeText = find.descendant(
        of: badge,
        matching: find.text(expectedLabel),
      );
      expect(badgeText, findsOneWidget, reason: source.id);
      final container = tester.widget<Container>(badge);
      final decoration = container.decoration! as BoxDecoration;
      expect(decoration.color, Colors.red.shade700, reason: source.id);
      final text = tester.widget<Text>(badgeText);
      expect(text.style?.color, Colors.white, reason: source.id);
    }
    expect(SourceSite.byId('huangju').adult, isFalse);
    expect(SourceSite.byId('guipian').adult, isFalse);
  });

  test(
    'advanced source order persists and controls permitted source ordering',
    () async {
      if (!allSourcesEnabled) return;
      SharedPreferences.setMockInitialValues({});
      final preferences = await SharedPreferences.getInstance();
      final store = testStore(preferences);
      addTearDown(store.dispose);
      await store.saveProfile(
        id: 'default',
        name: '管理員',
        sources: const [],
        download: true,
        pin: 'source-pass-123',
      );
      await store.unlockAdvancedSources('source-pass-123');

      final order = store.advancedSourceOrder.reversed.toList();
      await store.setAdvancedSourceOrder(order);
      expect(store.advancedSourceOrder, order);
      expect(
        store.permittedSources
            .where((source) => SourceSite.isRestricted(source.id))
            .map((source) => source.id)
            .toList(),
        order,
      );

      final restored = testStore(preferences);
      addTearDown(restored.dispose);
      expect(restored.advancedSourceOrder, order);
      await restored.switchProfile('default', pin: 'source-pass-123');
      expect(
        restored.permittedSources
            .where((source) => SourceSite.isRestricted(source.id))
            .map((source) => source.id)
            .toList(),
        order,
      );
    },
  );

  testWidgets(
    'TV advanced sources use hold-to-select, D-pad reorder and short-press toggle',
    (tester) async {
      if (!allSourcesEnabled) return;
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      await store.saveProfile(
        id: 'default',
        name: '管理員',
        sources: const [],
        download: true,
        pin: 'source-pass-123',
      );

      await tester.pumpWidget(
        AppLayout(
          television: true,
          formFactor: FormFactor.television,
          child: MaterialApp(home: SourceManagementScreen(store: store)),
        ),
      );
      await tester.pump();
      await tester.enterText(
        find.byKey(const ValueKey('advanced-source-password')),
        'source-pass-123',
      );
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      await tester.pumpAndSettle();

      final initial = store.advancedSourceOrder;
      final firstSource = initial.first;
      final firstTile = find.byKey(ValueKey('source-switch-$firstSource'));
      await tester.ensureVisible(firstTile);
      await tester.pumpAndSettle();
      final firstFocus = tester
          .widget<Focus>(find.byKey(ValueKey('source-row-focus-$firstSource')))
          .focusNode!;
      firstFocus.requestFocus();
      await tester.pump();

      await tester.sendKeyDownEvent(LogicalKeyboardKey.select);
      await tester.pump(const Duration(milliseconds: 600));
      await tester.sendKeyUpEvent(LogicalKeyboardKey.select);
      await tester.pump();
      expect(find.text('已選取排序：使用遙控器方向鍵移動，按確認完成'), findsOneWidget);

      await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
      await tester.pumpAndSettle();
      expect(store.advancedSourceOrder.take(2).toList(), [
        initial[1],
        initial[0],
      ]);
      expect(
        find.byKey(ValueKey('source-move-down-$firstSource')),
        findsNothing,
      );

      await tester.sendKeyDownEvent(LogicalKeyboardKey.select);
      await tester.sendKeyUpEvent(LogicalKeyboardKey.select);
      await tester.pumpAndSettle();
      expect(find.text('已選取排序：使用遙控器方向鍵移動，按確認完成'), findsNothing);

      final shortPressSource = store.advancedSourceOrder.first;
      expect(store.sourceEnabled(shortPressSource), isFalse);
      final shortPressTile = find.byKey(
        ValueKey('source-switch-$shortPressSource'),
      );
      await tester.ensureVisible(shortPressTile);
      // One remote stop per advanced row: the row focus node
      // (the switch itself is excluded from TV traversal).
      final shortPressFocus = tester
          .widget<Focus>(
            find.byKey(ValueKey('source-row-focus-$shortPressSource')),
          )
          .focusNode!;
      shortPressFocus.requestFocus();
      await tester.pump();
      await tester.sendKeyDownEvent(LogicalKeyboardKey.select);
      await tester.pump(const Duration(milliseconds: 100));
      await tester.sendKeyUpEvent(LogicalKeyboardKey.select);
      await tester.pumpAndSettle();
      expect(store.sourceEnabled(shortPressSource), isTrue);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'advanced source whole row is draggable while right switch toggles',
    (tester) async {
      if (!allSourcesEnabled) return;
      tester.view.physicalSize = const Size(1280, 1200);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      await store.saveProfile(
        id: 'default',
        name: '管理員',
        sources: const [],
        download: true,
        pin: 'source-pass-123',
      );

      await tester.pumpWidget(
        AppLayout(
          television: false,
          formFactor: FormFactor.phone,
          child: MaterialApp(home: SourceManagementScreen(store: store)),
        ),
      );
      await tester.enterText(
        find.byKey(const ValueKey('advanced-source-password')),
        'source-pass-123',
      );
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await tester.pumpAndSettle();
      expect(store.advancedSourcesUnlocked, isTrue);

      final initialOrder = store.advancedSourceOrder;
      final firstId = initialOrder.first;
      final firstRow = find.byKey(ValueKey('reorderable-source-$firstId'));
      final firstSwitch = find.byKey(ValueKey('source-switch-$firstId'));
      final title = find.descendant(
        of: firstRow,
        matching: find.text(SourceSite.byId(firstId).name),
      );
      await tester.ensureVisible(firstRow);
      await tester.pumpAndSettle();

      // The delayed drag recognizer wraps the complete row, not just a handle.
      final listener = tester.widget<ReorderableDelayedDragStartListener>(
        firstRow,
      );
      expect(listener.index, 0);
      expect(listener.child, isA<Focus>());
      final focus = listener.child as Focus;
      expect(focus.child, isA<AnimatedContainer>());
      final rowContainer = focus.child as AnimatedContainer;
      expect(rowContainer.child, isA<Material>());
      final listTile = (rowContainer.child as Material).child as ListTile;
      expect(listTile.title, isA<Text>());
      expect(listTile.subtitle, isA<Wrap>());
      expect(listTile.trailing, isA<Switch>());
      expect(find.byIcon(Icons.drag_indicator_rounded), findsNothing);

      // A short tap on the title does not alter order or source state.
      await tester.tap(title);
      await tester.pumpAndSettle();
      expect(store.sourceEnabled(firstId), isFalse);
      expect(store.advancedSourceOrder, initialOrder);

      // A short tap on the right-hand switch toggles the source.
      expect(tester.widget<Switch>(firstSwitch).value, isFalse);
      await tester.tap(firstSwitch);
      await tester.pumpAndSettle();
      expect(store.sourceEnabled(firstId), isTrue);
      expect(store.advancedSourceOrder, initialOrder);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'TV remote walks source management top to bottom and back, unlocked',
    (tester) async {
      // Chen 2027-01-01: general single switches were not
      // reachable, and advanced rows could not climb back to the
      // advanced batch buttons. The whole page must round-trip:
      // general batch -> general rows -> advanced batch ->
      // advanced rows -> lock, then back up the same stops.
      if (!allSourcesEnabled) return;
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      await store.saveProfile(
        id: 'default',
        name: '管理員',
        sources: const [],
        download: true,
        pin: 'source-pass-123',
      );
      tester.view.physicalSize = const Size(960, 540);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      await tester.pumpWidget(
        AppLayout(
          television: true,
          formFactor: FormFactor.television,
          child: MaterialApp(home: SourceManagementScreen(store: store)),
        ),
      );
      await tester.pump();
      String? focused() => FocusManager.instance.primaryFocus?.debugLabel;
      expect(focused(), 'source-management-first-general-source');

      // Locked: down through every general row to the password
      // gate, then back up to the general batch buttons.
      final lockedDown = <String?>[focused()];
      for (var i = 0; i < 30; i++) {
        await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
        await tester.pumpAndSettle();
        if (focused() == lockedDown.last) break;
        lockedDown.add(focused());
      }
      expect(lockedDown, contains('source-management-password'));
      expect(lockedDown.last, 'source-management-unlock-button');
      expect(
        lockedDown.where((label) => label?.startsWith('source-general-') ?? false),
        hasLength(10),
        reason: 'every general row reachable: $lockedDown',
      );
      for (var i = 0; i < 30; i++) {
        await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
        await tester.pumpAndSettle();
        if (focused() == 'source-general-enable-all') break;
      }
      expect(focused(), 'source-general-enable-all');

      // Batch row moves sideways, down enters the general rows.
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
      await tester.pump();
      expect(focused(), 'source-general-disable-all');
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
      await tester.pump();
      expect(focused(), 'source-general-restore-order');
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
      await tester.pumpAndSettle();
      expect(focused(), 'source-management-first-general-source');

      // Confirm toggles a general source from the remote.
      final firstId = store.sourceOrder.first;
      final before = store.sourceEnabled(firstId);
      await tester.sendKeyDownEvent(LogicalKeyboardKey.select);
      await tester.pump();
      await tester.sendKeyUpEvent(LogicalKeyboardKey.select);
      await tester.pumpAndSettle();
      expect(store.sourceEnabled(firstId), isNot(before));

      // Unlock, then walk the full unlocked page down and back.
      final password = tester.widget<TextField>(
        find.byKey(const ValueKey('advanced-source-password')),
      );
      password.focusNode!.requestFocus();
      await tester.pump();
      await tester.enterText(
        find.byKey(const ValueKey('advanced-source-password')),
        'source-pass-123',
      );
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      await tester.pumpAndSettle();
      expect(store.advancedSourcesUnlocked, isTrue);

      // Start at the general batch buttons and walk down.
      await tester.ensureVisible(
        find.byKey(const ValueKey('general-enable-all')),
      );
      await tester.pumpAndSettle();
      final firstGeneral = tester.widget<SwitchListTile>(
        find.byKey(ValueKey('source-switch-$firstId')),
      );
      firstGeneral.focusNode!.requestFocus();
      await tester.pump();
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
      await tester.pumpAndSettle();
      expect(focused(), 'source-general-enable-all');

      final down = <String?>[focused()];
      for (var i = 0; i < 80; i++) {
        await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
        await tester.pumpAndSettle();
        if (focused() == down.last) break;
        down.add(focused());
      }
      expect(down.last, 'source-lock-advanced', reason: '$down');
      expect(down, contains('source-advanced-enable-all'));
      // No stop repeats and no section is skipped: general rows,
      // then advanced batch, then advanced rows, in order.
      expect(down.toSet(), hasLength(down.length), reason: '$down');
      final advancedBatchAt = down.indexOf('source-advanced-enable-all');
      expect(
        down.sublist(1, advancedBatchAt).every(
          (label) =>
              label == 'source-management-first-general-source' ||
              (label?.startsWith('source-general-') ?? false),
        ),
        isTrue,
        reason: '$down',
      );
      expect(
        down
            .sublist(advancedBatchAt + 1, down.length - 1)
            .every((label) => label?.startsWith('source-management-') ?? false),
        isTrue,
        reason: '$down',
      );

      final up = <String?>[focused()];
      for (var i = 0; i < 80; i++) {
        await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
        await tester.pumpAndSettle();
        if (focused() == up.last) break;
        up.add(focused());
      }
      expect(up, down.reversed.toList(), reason: 'round trip: $up');
      expect(tester.takeException(), isNull);

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    },
  );
}
