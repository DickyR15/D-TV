import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/back_safe_dialog.dart';
import 'package:hgtv/diary_service.dart';
import 'package:hgtv/playback_failure_panel.dart';

List<PlaybackFailureAction> actions(
  List<String> ids,
  void Function(String) onPressed,
) => [
  for (final id in ids)
    PlaybackFailureAction(
      id: id,
      label: id,
      icon: Icons.check,
      onPressed: () => onPressed(id),
    ),
];

String? get focused => FocusManager.instance.primaryFocus?.debugLabel;

Future<void> key(WidgetTester tester, LogicalKeyboardKey value) async {
  // Flutter's simulator cannot infer a physical keyboard code for Android
  // TV KEYCODE_BACK. Supply a physical code while exercising logical GoBack.
  await tester.sendKeyEvent(
    value,
    physicalKey: value == LogicalKeyboardKey.goBack ? PhysicalKeyboardKey.escape : null,
  );
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('all visible TV error actions are reachable and OK activates once', (tester) async {
    final invoked = <String>[];
    const ids = [
      'retry', 'decoder', 'quality', 'restart', 'compatible-render',
      'online', 'diary', 'official', 'back',
    ];
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(body: PlaybackFailurePanel(
        television: true, title: 'error', actions: actions(ids, invoked.add),
      )),
    ));
    await tester.pumpAndSettle();
    expect(focused, 'playback-failure-retry');
    await key(tester, LogicalKeyboardKey.arrowDown);
    expect(focused, 'playback-failure-quality');
    await key(tester, LogicalKeyboardKey.arrowUp);
    expect(focused, 'playback-failure-retry');
    for (var i = 0; i < ids.length; i++) {
      expect(focused, 'playback-failure-${ids[i]}');
      await key(tester, LogicalKeyboardKey.select);
      if (i + 1 < ids.length) await key(tester, LogicalKeyboardKey.arrowRight);
    }
    expect(invoked, ids);
    await key(tester, LogicalKeyboardKey.arrowLeft);
    expect(focused, 'playback-failure-official');
  });

  testWidgets('failure without retry has initial focus and scrollable Back', (tester) async {
    await tester.binding.setSurfaceSize(const Size(400, 260));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    final invoked = <String>[];
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(body: PlaybackFailurePanel(
        television: true,
        title: 'source unavailable',
        message: List.filled(15, 'diagnostic message').join(' '),
        actions: actions(['diary', 'official', 'back'], invoked.add),
      )),
    ));
    await tester.pumpAndSettle();
    expect(focused, 'playback-failure-diary');
    await key(tester, LogicalKeyboardKey.arrowDown);
    await key(tester, LogicalKeyboardKey.arrowDown);
    expect(focused, 'playback-failure-back');
    final button = find.byKey(const ValueKey('failure-action-back'));
    expect(tester.getRect(button).bottom, lessThanOrEqualTo(261));
    await key(tester, LogicalKeyboardKey.enter);
    expect(invoked, ['back']);
  });

  testWidgets('decoder choice dialog opens without selecting until another OK', (tester) async {
    String? picked;
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(body: Builder(builder: (context) {
        return PlaybackFailurePanel(
          television: true,
          title: 'error',
          actions: [
            PlaybackFailureAction(
              id: 'decoder',
              label: 'decoder',
              icon: Icons.memory,
              onPressed: () async {
                picked = await showDialog<String>(
                  context: context,
                  builder: (dialogContext) => BackSafeDialog(
                    autofocus: false,
                    child: Dialog(
                      child: PlaybackFailurePanel(
                        television: true,
                        title: 'decoder options',
                        actions: [
                          for (final id in ['automatic', 'hardware', 'software', 'cancel'])
                            PlaybackFailureAction(
                              id: id,
                              label: id,
                              icon: Icons.check,
                              selected: id == 'automatic',
                              onPressed: () => Navigator.of(dialogContext).pop(
                                id == 'cancel' ? null : id,
                              ),
                            ),
                        ],
                      ),
                    ),
                  ),
                );
              },
            ),
          ],
        );
      })),
    ));
    await tester.pumpAndSettle();
    await key(tester, LogicalKeyboardKey.select);
    expect(find.text('decoder options'), findsOneWidget);
    expect(picked, isNull);
    expect(focused, 'playback-failure-automatic');
    await key(tester, LogicalKeyboardKey.arrowRight);
    await key(tester, LogicalKeyboardKey.arrowRight);
    await key(tester, LogicalKeyboardKey.select);
    expect(picked, 'software');
    expect(find.text('decoder options'), findsNothing);
    expect(focused, 'playback-failure-decoder');
    await key(tester, LogicalKeyboardKey.select);
    await key(tester, LogicalKeyboardKey.goBack);
    expect(picked, isNull);
    expect(focused, 'playback-failure-decoder');
  });

  testWidgets('quality choice exposes every requested target and cancel by D-pad', (tester) async {
    final picked = <String>[];
    final ids = [
      for (final quality in playbackFailureQualities([], 0)) 'quality-$quality',
      'cancel',
    ];
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(body: PlaybackFailurePanel(
        television: true, title: '切換畫質',
        actions: actions(ids, picked.add),
      )),
    ));
    await tester.pumpAndSettle();
    expect(focused, 'playback-failure-quality-0');
    for (var i = 0; i < ids.length; i++) {
      expect(focused, 'playback-failure-${ids[i]}');
      await key(tester, LogicalKeyboardKey.select);
      if (i + 1 < ids.length) await key(tester, LogicalKeyboardKey.arrowRight);
    }
    expect(picked, ids);
  });

  testWidgets('diagnostic dialog exposes filter and action focus to D-pad', (tester) async {
    await tester.binding.setSurfaceSize(const Size(1280, 720));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    final previousPath = DiaryService.nativeLogPath;
    DiaryService.nativeLogPath = null;
    addTearDown(() => DiaryService.nativeLogPath = previousPath);
    await DiaryService.clear();
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(body: Builder(builder: (context) => TextButton(
        onPressed: () => DiaryService.showDiaryDialog(context),
        child: const Text('show logs'),
      ))),
    ));
    await tester.tap(find.text('show logs'));
    await tester.pumpAndSettle();
    expect(focused, 'playback-log-close');
    await key(tester, LogicalKeyboardKey.arrowUp);
    expect(focused, 'playback-debug-log-list');
    await key(tester, LogicalKeyboardKey.arrowUp);
    expect(focused, 'playback-log-filter-all');
    await key(tester, LogicalKeyboardKey.arrowRight);
    expect(focused, 'playback-log-filter-playback');
    await key(tester, LogicalKeyboardKey.arrowRight);
    expect(focused, 'playback-log-filter-network');
    await key(tester, LogicalKeyboardKey.select);
    expect(tester.widget<ChoiceChip>(find.widgetWithText(ChoiceChip, '網路')).selected, isTrue);
    await key(tester, LogicalKeyboardKey.arrowRight);
    expect(focused, 'playback-log-filter-errors');
    await key(tester, LogicalKeyboardKey.arrowUp);
    expect(focused, 'playback-log-clear');
    await key(tester, LogicalKeyboardKey.arrowLeft);
    expect(focused, 'playback-log-refresh');
    await key(tester, LogicalKeyboardKey.arrowDown);
    await key(tester, LogicalKeyboardKey.arrowDown);
    await key(tester, LogicalKeyboardKey.arrowRight);
    expect(focused, 'playback-log-export');
    await key(tester, LogicalKeyboardKey.arrowRight);
    expect(focused, 'playback-log-copy');
    await key(tester, LogicalKeyboardKey.arrowRight);
    expect(focused, 'playback-log-close');
    await key(tester, LogicalKeyboardKey.goBack);
    expect(find.text('播放除錯紀錄'), findsNothing);
  });

  test('quality targets remain useful when a resolver did not return a plan', () {
    expect(playbackFailureQualities([], 0), [0, 360, 480, 720, 1080]);
    expect(playbackFailureQualities([1080, 720, 720, 0], 480), [0, 480, 720, 1080]);
    expect(playbackFailureQualities([720], 0), [0, 720]);
  });
}
