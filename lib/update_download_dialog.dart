import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import 'app_update_service.dart';

/// Shared download-progress dialog for the Windows ZIP, Android APK and
/// macOS DMG update flows.
///
/// While downloading it contains no focusable widgets and progress updates
/// only rebuild this dialog's content through [ValueListenableBuilder], so
/// TV remote focus is never stolen or moved by a progress tick. Only the
/// terminal failed state adds buttons (autofocusing 關閉 so a remote can
/// dismiss it); the dialog cannot be dismissed mid-download.
class UpdateDownloadProgressDialog extends StatelessWidget {
  const UpdateDownloadProgressDialog({
    super.key,
    required this.assetName,
    required this.progress,
    this.onOpenReleasePage,
  });

  final String assetName;
  final ValueListenable<AppUpdateDownloadProgress> progress;
  final VoidCallback? onOpenReleasePage;

  @override
  Widget build(BuildContext context) {
    return ValueListenableBuilder<AppUpdateDownloadProgress>(
      valueListenable: progress,
      builder: (context, value, _) {
        final failed = value.status == AppUpdateDownloadStatus.failed;
        final completed = value.status == AppUpdateDownloadStatus.completed;
        final theme = Theme.of(context);
        return PopScope<void>(
          canPop: failed,
          child: AlertDialog(
            title: Text(
              failed
                  ? '下載 D TV 更新失敗'
                  : completed
                  ? 'D TV 更新下載完成'
                  : '正在下載 D TV 更新',
            ),
            content: ConstrainedBox(
              constraints: const BoxConstraints(minWidth: 280, maxWidth: 420),
              // Progress content is display-only: keep it out of focus
              // traversal so D-pad focus stays put while downloading.
              child: ExcludeFocus(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(assetName),
                    const SizedBox(height: 16),
                    LinearProgressIndicator(
                      key: const ValueKey('update-download-progress-bar'),
                      // Null value = indeterminate when the total size is
                      // unknown; never fabricate a percentage.
                      value: value.fraction,
                      minHeight: 6,
                      color: failed ? theme.colorScheme.error : null,
                      semanticsLabel: '更新下載進度',
                      // Progress-bar semantics values must be numeric.
                      semanticsValue: value.percent?.toString(),
                    ),
                    const SizedBox(height: 10),
                    Text(
                      value.label,
                      key: const ValueKey('update-download-progress-label'),
                      style: theme.textTheme.titleMedium,
                    ),
                    if (failed &&
                        (value.errorMessage?.isNotEmpty ?? false)) ...[
                      const SizedBox(height: 10),
                      Text(
                        value.errorMessage!,
                        key: const ValueKey('update-download-error'),
                        style: TextStyle(color: theme.colorScheme.error),
                      ),
                    ],
                  ],
                ),
              ),
            ),
            actions: failed
                ? [
                    if (onOpenReleasePage != null)
                      TextButton(
                        onPressed: onOpenReleasePage,
                        child: const Text('開啟更新頁'),
                      ),
                    FilledButton(
                      autofocus: true,
                      onPressed: () => Navigator.of(context).pop(),
                      child: const Text('關閉'),
                    ),
                  ]
                : null,
          ),
        );
      },
    );
  }
}
