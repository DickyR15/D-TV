import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:hgtv/core_bridge.dart';
import 'package:hgtv/settings_screen.dart';

import 'fixtures.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('automatic Hongguo health checks use catalog only', () {
    expect(automaticSourceCheckOperation('hongguo'), 'checkCatalog');
    expect(automaticSourceCheckOperation('duoduo'), 'check');
    expect(automaticSourceCheckOperation('ikanbot'), 'check');
  });

  testWidgets('Settings has no module management or diagnostics entry', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);

    await tester.pumpWidget(
      MaterialApp(
        home: SettingsScreen(
          repository: FixtureRepository(),
          store: store,
        ),
      ),
    );
    await tester.pumpAndSettle();

    // Module management (JS import / external modules / auto-update
    // status) and source diagnostics are removed entirely; Hongguo is
    // built in and always on.
    expect(
      find.byKey(const ValueKey('module-management-setting')),
      findsNothing,
    );
    expect(
      find.byKey(const ValueKey('source-diagnostics-setting')),
      findsNothing,
    );
    expect(find.text('模組管理'), findsNothing);
    expect(find.text('片源診斷'), findsNothing);
    expect(find.textContaining('匯入'), findsNothing);
  });
}
