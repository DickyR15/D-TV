import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/app_layout.dart';
import 'package:hgtv/app_theme.dart';
import 'package:hgtv/ui_effects.dart';
import 'package:hgtv/catalog_sort.dart';
import 'package:hgtv/catalog_sort_sheet.dart';
import 'package:hgtv/playback_failure_panel.dart';
import 'package:hgtv/television_action_dialog.dart';
import 'package:hgtv/remote_widgets.dart';

String? get focused => FocusManager.instance.primaryFocus?.debugLabel;
Future<void> press(WidgetTester tester, LogicalKeyboardKey k) async {
  await tester.sendKeyEvent(k, physicalKey:
      k == LogicalKeyboardKey.goBack ? PhysicalKeyboardKey.escape : null);
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('TV catalog filter reaches sorting, release filter and cancel', (tester) async {
    tester.view.physicalSize = const Size(960, 540);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    CatalogView? result;
    await tester.pumpWidget(AppLayout(television: true, child: MaterialApp(
      home: Scaffold(body: Builder(builder: (context) => TextButton(
        onPressed: () async {
          result = await chooseCatalogView(context, const CatalogView(sort: CatalogSort.source),
              availableSorts: {CatalogSort.source, CatalogSort.heat});
        },
        child: const Text('open'),
      ))),
    )));
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    expect(focused, 'playback-failure-sort-source');
    await press(tester, LogicalKeyboardKey.arrowRight);
    expect(focused, 'playback-failure-sort-heat');
    await press(tester, LogicalKeyboardKey.select);
    expect(result?.sort, CatalogSort.heat);
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    for (var i = 0; i < 4; i++) {
      await press(tester, LogicalKeyboardKey.arrowRight);
    }
    expect(focused, 'playback-failure-release-finished');
    await press(tester, LogicalKeyboardKey.select);
    expect(result?.release, 'finished');
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    await press(tester, LogicalKeyboardKey.goBack);
    expect(result, isNull);
    expect(find.byType(TelevisionActionDialog), findsNothing);
  });

  testWidgets('TV menu initial focus and release activation preserve the requested action', (tester) async {
    final invoked = <String>[];
    await tester.pumpWidget(MaterialApp(home: Scaffold(body: Builder(
      builder: (context) => TextButton(
        onPressed: () => showDialog<void>(context: context, builder: (dialogContext) =>
          TelevisionActionDialog(title: 'actions', initialActionId: 'favorite', actions: [
            for (final id in ['details', 'favorite', 'close'])
              PlaybackFailureAction(id: id, label: id, icon: Icons.check,
                onPressed: () { invoked.add(id); Navigator.pop(dialogContext); }),
          ])),
        child: const Text('open'),
      ),
    ))));
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    expect(focused, 'playback-failure-favorite');
    await press(tester, LogicalKeyboardKey.arrowLeft);
    expect(focused, 'playback-failure-details');
    await tester.sendKeyDownEvent(LogicalKeyboardKey.select);
    await tester.pump();
    expect(invoked, isEmpty);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(invoked, ['details']);
    expect(find.byType(TelevisionActionDialog), findsNothing);
  });


  testWidgets('TV about dialog stays a small centered window', (tester) async {
    // Chen 2027-01-01 Android TV photo: 關於 D TV became a near
    // full-screen panel. The dialog (and its glass tint) must stay
    // within a 480x360 small-window cap, centered, while
    // 設定與備份 keeps the tablet-wide content column.
    tester.view.physicalSize = const Size(960, 540);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(AppLayout(television: true, child: MaterialApp(
      theme: AppTheme.dark,
      home: Scaffold(body: Builder(builder: (context) => TextButton(
        onPressed: () => showDialog<void>(context: context, builder: (dialogContext) =>
          TelevisionActionDialog(
            compact: true,
            title: '關於 D TV',
            icon: Icons.info_outline_rounded,
            message: '目前版本：1.0.17\n作者：DickyR15',
            initialActionId: 'check-update',
            actions: [
              PlaybackFailureAction(id: 'startup-check', label: '啟動時檢查更新：開',
                  icon: Icons.settings_rounded, onPressed: () {}),
              PlaybackFailureAction(id: 'check-update', label: '立即檢查更新',
                  icon: Icons.system_update_alt_rounded, onPressed: () {}),
              PlaybackFailureAction(id: 'close', label: '關閉',
                  icon: Icons.close_rounded, onPressed: () {}),
            ],
          )),
        child: const Text('open'),
      ))),
    )));
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    final glass = tester.getRect(find.byType(GlassSurface));
    expect(glass.width, lessThanOrEqualTo(480), reason: 'glass $glass');
    expect(glass.height, lessThanOrEqualTo(360), reason: 'glass $glass');
    expect(glass.center.dx, closeTo(480, 1));
    expect(glass.center.dy, closeTo(270, 1));
    // Buttons are normal width, not half-screen.
    final check = tester.getRect(
        find.byKey(const ValueKey('failure-action-check-update')));
    expect(check.width, lessThanOrEqualTo(440), reason: 'check $check');
    // Remote focus still lands on the initial action and moves.
    expect(focused, 'playback-failure-check-update');
    await press(tester, LogicalKeyboardKey.arrowDown);
    expect(focused, 'playback-failure-close');
    await press(tester, LogicalKeyboardKey.arrowUp);
    expect(focused, 'playback-failure-check-update');
    // 設定與備份 TV width stays tablet-wide (+1743), untouched.
    expect(AppLayout.contentMaxWidth(1920, FormFactor.television), 1120);
  });

  testWidgets('TV fixed forms allow focus to reach the final offscreen control', (tester) async {
    tester.view.physicalSize = const Size(640, 360);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    final nodes = List.generate(18, (i) => FocusNode(debugLabel: 'setting-$i'));
    addTearDown(() { for (final node in nodes) { node.dispose(); } });
    await tester.pumpWidget(AppLayout(television: true, child: MaterialApp(
      home: Scaffold(body: TvFixedList(padding: const EdgeInsets.all(12), children: [
        for (var i = 0; i < nodes.length; i++)
          SizedBox(height: 56, child: TextButton(
            focusNode: nodes[i], autofocus: i == 0, onPressed: () {}, child: Text('setting $i'),
          )),
      ])),
    )));
    await tester.pumpAndSettle();
    expect(focused, 'setting-0');
    for (var i = 1; i < nodes.length; i++) {
      await press(tester, LogicalKeyboardKey.arrowDown);
      expect(focused, 'setting-$i');
    }
    expect(tester.getBottomLeft(find.text('setting 17')).dy, lessThanOrEqualTo(360));
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
  });
}
