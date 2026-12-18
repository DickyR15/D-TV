import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:hgtv/cast_screen.dart';

void main() {
  testWidgets('encrypted cast dialog explains reason and 裝置互聯 alternative, '
      'remote-focusable', (tester) async {
    await tester.pumpWidget(
      MaterialApp(
        shortcuts: {
          ...WidgetsApp.defaultShortcuts,
          const SingleActivator(LogicalKeyboardKey.select):
              const ActivateIntent(),
        },
        home: Builder(
          builder: (context) => Scaffold(
            body: TextButton(
              autofocus: true,
              onPressed: () => showEncryptedCastBlockedDialog(context),
              child: const Text('投屏入口'),
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();

    expect(find.text(encryptedCastBlockedTitle), findsOneWidget);
    expect(find.textContaining('加密內容'), findsOneWidget);
    expect(find.textContaining('裝置互聯'), findsOneWidget);
    // The confirm button is autofocused for TV remote use.
    final confirm = find.byKey(const ValueKey('cast-blocked-confirm'));
    expect(confirm, findsOneWidget);
    expect(
      FocusManager.instance.primaryFocus?.context
          ?.findAncestorWidgetOfExactType<FilledButton>()
          ?.key,
      const ValueKey('cast-blocked-confirm'),
    );
    await tester.sendKeyEvent(LogicalKeyboardKey.select);
    await tester.pumpAndSettle();
    expect(find.text(encryptedCastBlockedTitle), findsNothing);
    expect(tester.takeException(), isNull);
  });
}
