import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/external_module_management_screen.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fixtures.dart';

void main() {
  testWidgets(
    'module management shows external modules only, never Hongguo',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = testStore(await SharedPreferences.getInstance());
      addTearDown(store.dispose);
      final support = Directory.systemTemp.createTempSync('dtv-modules-');
      addTearDown(() => support.deleteSync(recursive: true));
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        const MethodChannel('plugins.flutter.io/path_provider'),
        (call) async => support.path,
      );
      addTearDown(
        () => tester.binding.defaultBinaryMessenger
            .setMockMethodCallHandler(
              const MethodChannel('plugins.flutter.io/path_provider'),
              null,
            ),
      );

      await tester.pumpWidget(
        MaterialApp(
          home: ExternalModuleManagementScreen(
            store: store,
            repository: FixtureRepository(),
          ),
        ),
      );
      // The screen refreshes from the real file system on init.
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 300)),
      );
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));

      // Hongguo is always enabled and has no module-management presence:
      // no card, no switch, no signing copy.
      expect(find.text('紅果'), findsNothing);
      expect(find.textContaining('簽章'), findsNothing);
      expect(find.byType(Switch), findsNothing);
      // External module management remains available.
      expect(find.text('模組管理'), findsOneWidget);
      expect(find.text('匯入 JS 模組'), findsOneWidget);
      expect(find.text('尚未匯入外部模組'), findsOneWidget);
      expect(find.text('自動更新狀態'), findsOneWidget);
    },
  );
}
