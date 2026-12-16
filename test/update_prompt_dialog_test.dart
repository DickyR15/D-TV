import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/update_prompt_dialog.dart';

String? get focused => FocusManager.instance.primaryFocus?.debugLabel;

Future<void> key(WidgetTester tester, LogicalKeyboardKey value) async {
  await tester.sendKeyEvent(value, physicalKey:
      value == LogicalKeyboardKey.goBack ? PhysicalKeyboardKey.escape : null);
  await tester.pumpAndSettle();
}

void main() {
  for (final size in [const Size(960, 540), const Size(480, 360)]) {
    testWidgets('TV update prompt reaches all four actions at ${size.width}', (tester) async {
      tester.view.physicalSize = size;
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);
      UpdatePromptAction? result;
      await tester.pumpWidget(MaterialApp(home: Scaffold(body: Builder(
        builder: (context) => TextButton(
          key: const ValueKey('open-update'),
          child: const Text('open'),
          onPressed: () async {
            result = await showDialog<UpdatePromptAction>(
              context: context,
              builder: (_) => UpdatePromptDialog(
                television: true, version: '1.0.9',
                notes: List.generate(35, (i) => '更新內容 ${i + 1}').join('\n'),
              ),
            );
          },
        ),
      ))));
      const actions = [
        UpdatePromptAction.download, UpdatePromptAction.remindLater,
        UpdatePromptAction.ignoreVersion, UpdatePromptAction.disableStartupChecks,
      ];
      for (var i = 0; i < actions.length; i++) {
        await tester.tap(find.byKey(const ValueKey('open-update')));
        await tester.pumpAndSettle();
        expect(focused, 'update-action-download');
        for (var step = 0; step < i; step++) {
          await key(tester, LogicalKeyboardKey.arrowLeft);
        }
        expect(focused, 'update-action-${actions[i].name}');
        await key(tester, LogicalKeyboardKey.select);
        expect(result, actions[i]);
        expect(find.byType(UpdatePromptDialog), findsNothing);
      }

      await tester.tap(find.byKey(const ValueKey('open-update')));
      await tester.pumpAndSettle();
      // Up from the first row enters the scrollable notes. Right returns
      // immediately to the action row regardless of notes length.
      await key(tester, LogicalKeyboardKey.arrowLeft);
      await key(tester, LogicalKeyboardKey.arrowLeft);
      await key(tester, LogicalKeyboardKey.arrowLeft);
      await key(tester, LogicalKeyboardKey.arrowUp);
      expect(focused, 'update-release-notes');
      await key(tester, LogicalKeyboardKey.arrowDown);
      final scrollable = tester.state<ScrollableState>(find.descendant(
        of: find.byKey(const ValueKey('update-release-notes-scroll')),
        matching: find.byType(Scrollable),
      ));
      expect(scrollable.position.pixels, greaterThan(0));
      await key(tester, LogicalKeyboardKey.arrowRight);
      expect(focused, 'update-action-disableStartupChecks');
      await key(tester, LogicalKeyboardKey.goBack);
      expect(result, isNull);
      expect(find.byType(UpdatePromptDialog), findsNothing);
    });
  }
}
