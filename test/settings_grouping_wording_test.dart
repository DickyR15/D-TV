import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:hgtv/app_layout.dart';
import 'package:hgtv/settings_screen.dart';
import 'package:hgtv/ui_localization.dart';

import 'fixtures.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUpAll(() async {
    await initializeUiLocalization();
  });

  test('站源 wording is kept, never rewritten to 片源', () {
    expect(uiTraditional('全部站源'), '全部站源');
    expect(uiTraditional('切換站源'), '切換站源');
    expect(uiTraditional('站源管理'), '站源管理');
    expect(uiTraditional('所有片源'), '全部站源');
    expect(uiTraditional('片源管理'), '站源管理');
    expect(uiTraditional('一般片源、進階片源'), '一般站源、進階站源');
    expect(uiTraditional('站點存取權限'), '站源存取權限');
    // A bare 片源 (site text / episode-option label) is untouched.
    expect(uiTraditional('片源 2（來源乙）'), '片源 2（來源乙）');
  });

  test('Taiwan wording: 自訂、前景、背景、紀錄 (noun)', () {
    expect(uiTraditional('自定義快捷鍵'), '自訂快捷鍵');
    expect(uiTraditional('保持應用在前臺'), '保持應用在前景');
    expect(uiTraditional('後臺下載'), '背景下載');
    expect(uiTraditional('觀看記錄、下載記錄'), '觀看紀錄、下載紀錄');
    expect(uiTraditional('視頻'), '影片');
  });

  testWidgets('settings rows sit under group headers in order', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = testStore(await SharedPreferences.getInstance());
    addTearDown(store.dispose);

    tester.view.physicalSize = const Size(800, 2400);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    await tester.pumpWidget(
      MaterialApp(
        home: AppLayout(
          television: false,
          formFactor: FormFactor.phone,
          child: SettingsScreen(repository: FixtureRepository(), store: store),
        ),
      ),
    );
    await tester.pumpAndSettle();

    for (final header in ['連線與同步', '外觀與介面', '關於']) {
      expect(
        find.byKey(ValueKey('settings-group-$header')),
        findsOneWidget,
        reason: header,
      );
    }
    // 播放與控制 on desktop (control row shown), plain 播放 elsewhere.
    expect(
      tester.any(find.byKey(const ValueKey('settings-group-播放與控制'))) ||
          tester.any(find.byKey(const ValueKey('settings-group-播放'))),
      isTrue,
    );
    expect(
      tester.any(find.byKey(const ValueKey('settings-group-站源與使用者'))) ||
          tester.any(find.byKey(const ValueKey('settings-group-使用者'))),
      isTrue,
    );
    expect(
      tester.any(find.byKey(const ValueKey('settings-group-資料與網路'))) ||
          tester.any(find.byKey(const ValueKey('settings-group-資料'))),
      isTrue,
    );

    // Headers precede their first row and follow the previous group.
    double dy(String text) => tester.getTopLeft(find.text(text).first).dy;
    expect(dy('連線與同步'), lessThan(dy('裝置互聯')));
    expect(dy('裝置互聯'), lessThan(dy('外觀與介面')));
    expect(dy('外觀與介面'), lessThan(dy('外觀主題')));
    expect(dy('介面模式'), lessThan(dy('播放')));
    expect(find.text('片源管理'), findsNothing);
    expect(find.text('自定義播放快捷鍵'), findsNothing);
  });
}
