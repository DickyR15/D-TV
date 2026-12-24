import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/app_update_service.dart';
import 'package:hgtv/update_download_dialog.dart';

const _mb = 1024 * 1024;

Future<ValueNotifier<AppUpdateDownloadProgress>> _openDialog(
  WidgetTester tester, {
  required AppUpdateDownloadProgress initial,
  VoidCallback? onOpenReleasePage,
}) async {
  final progress = ValueNotifier<AppUpdateDownloadProgress>(initial);
  addTearDown(progress.dispose);
  await tester.pumpWidget(
    MaterialApp(
      home: Scaffold(
        body: Builder(
          builder: (context) => Center(
            child: FilledButton(
              autofocus: true,
              onPressed: () => showDialog<void>(
                context: context,
                barrierDismissible: false,
                builder: (_) => UpdateDownloadProgressDialog(
                  assetName: 'DTV-1.0.12-Windows-Portable.zip',
                  progress: progress,
                  onOpenReleasePage: onOpenReleasePage,
                ),
              ),
              child: const Text('開啟下載'),
            ),
          ),
        ),
      ),
    ),
  );
  await tester.tap(find.text('開啟下載'));
  await tester.pump(const Duration(milliseconds: 350));
  return progress;
}

LinearProgressIndicator _bar(WidgetTester tester) =>
    tester.widget<LinearProgressIndicator>(
      find.byKey(const ValueKey('update-download-progress-bar')),
    );

void main() {
  testWidgets('known total shows percent, sizes and a determinate bar', (
    tester,
  ) async {
    final progress = await _openDialog(
      tester,
      initial: const AppUpdateDownloadProgress(
        receivedBytes: 90 * _mb,
        totalBytes: 200 * _mb,
      ),
    );
    expect(find.text('正在下載 D TV 更新'), findsOneWidget);
    expect(find.text('45%・90 MB / 200 MB'), findsOneWidget);
    expect(_bar(tester).value, closeTo(0.45, 0.0001));

    progress.value = const AppUpdateDownloadProgress(
      receivedBytes: 150 * _mb,
      totalBytes: 200 * _mb,
    );
    await tester.pump();
    expect(find.text('75%・150 MB / 200 MB'), findsOneWidget);
    expect(_bar(tester).value, closeTo(0.75, 0.0001));
  });

  testWidgets(
    'unknown total shows downloaded MB, no percent, indeterminate bar',
    (tester) async {
      await _openDialog(
        tester,
        initial: const AppUpdateDownloadProgress(
          receivedBytes: 68 * _mb,
          totalBytes: 0,
        ),
      );
      expect(find.text('已下載 68 MB'), findsOneWidget);
      expect(find.textContaining('%'), findsNothing);
      expect(_bar(tester).value, isNull);
    },
  );

  testWidgets('completed state shows 100% and a full bar', (tester) async {
    final progress = await _openDialog(
      tester,
      initial: const AppUpdateDownloadProgress(
        receivedBytes: 199 * _mb,
        totalBytes: 200 * _mb,
      ),
    );
    progress.value = const AppUpdateDownloadProgress(
      receivedBytes: 200 * _mb,
      totalBytes: 200 * _mb,
      status: AppUpdateDownloadStatus.completed,
    );
    await tester.pump();
    expect(find.text('D TV 更新下載完成'), findsOneWidget);
    expect(find.text('100%・200 MB / 200 MB'), findsOneWidget);
    expect(_bar(tester).value, 1);
  });

  testWidgets('failed state shows the error and autofocuses 關閉', (
    tester,
  ) async {
    var openedReleasePage = false;
    final progress = await _openDialog(
      tester,
      initial: const AppUpdateDownloadProgress(
        receivedBytes: 90 * _mb,
        totalBytes: 200 * _mb,
      ),
      onOpenReleasePage: () => openedReleasePage = true,
    );
    // No buttons while downloading, so progress ticks cannot move focus.
    expect(find.byType(FilledButton), findsOneWidget); // the page button only
    expect(find.text('關閉'), findsNothing);

    progress.value = const AppUpdateDownloadProgress(
      receivedBytes: 90 * _mb,
      totalBytes: 200 * _mb,
      status: AppUpdateDownloadStatus.failed,
      errorMessage: '下載更新檔失敗（已嘗試 3/3 次）',
    );
    await tester.pump(const Duration(milliseconds: 350));
    expect(find.text('下載 D TV 更新失敗'), findsOneWidget);
    expect(find.text('下載更新檔失敗（已嘗試 3/3 次）'), findsOneWidget);
    expect(find.text('45%・90 MB / 200 MB'), findsOneWidget);

    final closeButton = tester.widget<FilledButton>(
      find.ancestor(of: find.text('關閉'), matching: find.byType(FilledButton)),
    );
    expect(closeButton.autofocus, isTrue);
    expect(
      FocusManager.instance.primaryFocus?.context
          ?.findAncestorWidgetOfExactType<FilledButton>(),
      isNotNull,
    );

    await tester.tap(find.text('開啟更新頁'));
    expect(openedReleasePage, isTrue);

    await tester.tap(find.text('關閉'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 600));
    expect(find.byType(UpdateDownloadProgressDialog), findsNothing);
  });

  testWidgets(
    'progress ticks do not steal focus; page focus returns after close',
    (tester) async {
      final progress = await _openDialog(
        tester,
        initial: const AppUpdateDownloadProgress(
          receivedBytes: 0,
          totalBytes: 200 * _mb,
        ),
      );
      for (final received in [20, 60, 120, 199]) {
        progress.value = AppUpdateDownloadProgress(
          receivedBytes: received * _mb,
          totalBytes: 200 * _mb,
        );
        await tester.pump();
        // Nothing inside the downloading dialog is focusable.
        final focused = FocusManager.instance.primaryFocus;
        expect(
          focused?.context
              ?.findAncestorWidgetOfExactType<UpdateDownloadProgressDialog>(),
          isNull,
        );
      }

      progress.value = const AppUpdateDownloadProgress(
        receivedBytes: 90 * _mb,
        totalBytes: 200 * _mb,
        status: AppUpdateDownloadStatus.failed,
        errorMessage: '失敗',
      );
      await tester.pump(const Duration(milliseconds: 350));
      await tester.tap(find.text('關閉'));
      await tester.pump(const Duration(milliseconds: 350));
      // Focus returns to the page button that opened the dialog.
      expect(find.text('開啟下載'), findsOneWidget);
      final focused = FocusManager.instance.primaryFocus;
      expect(
        focused?.context?.findAncestorWidgetOfExactType<FilledButton>(),
        isNotNull,
      );
    },
  );
}
