import 'package:flutter/material.dart';

import 'app_layout.dart';
import 'catalog_browser.dart';
import 'core_bridge.dart';
import 'delete_all_data.dart';
import 'diary_service.dart';
import 'local_store.dart';
import 'remote_widgets.dart';
import 'ui_effects.dart';
import 'ui_localization.dart';

/// 「資料」sub-page under 設定與備份: source-cache clearing, playback debug
/// log, settings backup export/restore, and delete-all-data. Everything
/// except the debug log is admin-only, matching where these entries lived
/// before they moved here.
class DataSettingsScreen extends StatefulWidget {
  const DataSettingsScreen({
    super.key,
    required this.repository,
    required this.store,
    required this.onBackup,
    this.deleteAllDataAndExit,
  });

  final AppRepository repository;
  final LocalStore store;

  /// Export (false) or restore (true) the settings backup; owned by the
  /// settings screen so the flow and wording stay identical.
  final Future<void> Function(bool restore) onBackup;

  /// Injectable for tests; defaults to the real wipe-and-exit.
  final Future<void> Function()? deleteAllDataAndExit;

  @override
  State<DataSettingsScreen> createState() => _DataSettingsScreenState();
}

class _DataSettingsScreenState extends State<DataSettingsScreen> {
  bool _busy = false;
  String? _message;

  bool get _admin => widget.store.profile.admin;

  Future<void> _clearSourceCache() async {
    if (_busy) return;
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => GlassSurface(child: AlertDialog(
        title: const Text('清除站源快取？'),
        content: const Text(
          '這會清除站源目錄、分類、排行榜及海報圖片快取，下次進入時會重新載入。'
          '收藏、追劇清單、最近觀看、播放進度、使用者帳號及其他設定都會保留。',
        ),
        actions: [
          TextButton(
            autofocus: AppLayout.isTelevision(context),
            onPressed: () => Navigator.of(dialogContext).pop(false),
            child: const Text('取消'),
          ),
          FilledButton(
            key: const ValueKey('resource-confirm-clear-cache'),
            onPressed: () => Navigator.of(dialogContext).pop(true),
            child: const Text('清除快取'),
          ),
        ],
      )),
    );
    if (confirmed != true || !mounted) return;
    setState(() {
      _busy = true;
      _message = null;
    });
    try {
      await widget.repository.clearSourceCache();
      CatalogBrowser.shared(widget.repository).clearMemoryCache();
      if (mounted) Navigator.of(context).pop(true);
    } catch (error) {
      if (mounted) {
        setState(() => _message = '清除快取失敗：${uiTraditional(error.toString())}');
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _backup(bool restore) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await widget.onBackup(restore);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _deleteAllData() async {
    if (_busy) return;
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => GlassSurface(child: AlertDialog(
        title: const Text('刪除全部資料？'),
        content: const Text(
          '清空所有資料後退出程式。\n\n'
          '這會刪除本機全部資料：使用者與授權、收藏清單、觀看紀錄、搜尋歷史、'
          '站源排序與開關、全部設定、站源與海報快取、演員快取、播放除錯紀錄，'
          '且無法復原。已匯出到下載資料夾的備份檔不會被刪除。\n\n'
          '下次開啟會像全新安裝一樣，需要重新設定。',
        ),
        actions: [
          TextButton(
            key: const ValueKey('data-delete-all-cancel'),
            // Default focus stays on cancel so a stray TV remote OK press
            // cannot wipe everything.
            autofocus: true,
            onPressed: () => Navigator.of(dialogContext).pop(false),
            child: const Text('取消'),
          ),
          FilledButton(
            key: const ValueKey('data-delete-all-confirm'),
            style: FilledButton.styleFrom(
              backgroundColor: Theme.of(dialogContext).colorScheme.error,
              foregroundColor: Theme.of(dialogContext).colorScheme.onError,
            ),
            onPressed: () => Navigator.of(dialogContext).pop(true),
            child: const Text('刪除全部資料'),
          ),
        ],
      )),
    );
    if (confirmed != true || !mounted) return;
    setState(() {
      _busy = true;
      _message = null;
    });
    try {
      final wipe = widget.deleteAllDataAndExit ??
          () => deleteAllAppDataAndExit(
                store: widget.store,
                repository: widget.repository,
              );
      await wipe();
      // The real wipe exits the process; reaching here means an injected
      // test double returned instead.
      if (mounted) setState(() => _busy = false);
    } catch (error) {
      if (!mounted) return;
      setState(() => _busy = false);
      await showDialog<void>(
        context: context,
        builder: (dialogContext) => GlassSurface(child: AlertDialog(
          title: const Text('刪除全部資料失敗'),
          content: SelectableText(
            '資料未完整刪除，程式不會退出。\n${uiTraditional(error.toString())}',
          ),
          actions: [
            FilledButton(
              autofocus: true,
              onPressed: () => Navigator.of(dialogContext).pop(),
              child: const Text('確定'),
            ),
          ],
        )),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final television = AppLayout.isTelevision(context);
    return Scaffold(
      appBar: AppBar(title: const Text('資料')),
      body: Center(
        child: ConstrainedBox(
          constraints: BoxConstraints(
              maxWidth: AppLayout.contentMaxWidth(
                MediaQuery.sizeOf(context).width,
                AppLayout.formFactorOf(context),
              ),
            ),
          child: TvFixedList(
            padding: const EdgeInsets.all(16),
            children: [
              if (_busy) const LinearProgressIndicator(),
              if (_admin)
                ListTile(
                  key: const ValueKey('resource-clear-source-cache'),
                  autofocus: television,
                  leading: const Icon(Icons.delete_sweep_outlined),
                  title: const Text('清除站源快取'),
                  subtitle: const Text(
                    '清除本機暫存的站源目錄、分類、排行榜與海報圖片。'
                    '不會刪除收藏、最近觀看、追劇清單、播放進度、使用者或設定。',
                  ),
                  onTap: _busy ? null : _clearSourceCache,
                ),
              ListTile(
                key: const ValueKey('diary-setting'),
                autofocus: television && !_admin,
                leading: const Icon(Icons.receipt_long_rounded),
                title: const Text('播放除錯紀錄'),
                subtitle: const Text('檢視並複製應用程式執行與播放器的詳細事件紀錄'),
                trailing: const Icon(Icons.chevron_right_rounded),
                onTap: () => DiaryService.showDiaryDialog(context),
              ),
              if (_admin) ...[
                ListTile(
                  key: const ValueKey('export-settings-backup'),
                  leading: const Icon(Icons.backup_outlined),
                  title: const Text('匯出設定備份'),
                  subtitle: const Text('包含本機使用者、收藏清單、觀看紀錄與設定；備份附完整性檢查'),
                  onTap: _busy ? null : () => _backup(false),
                ),
                ListTile(
                  key: const ValueKey('restore-settings-backup'),
                  leading: const Icon(Icons.restore),
                  title: const Text('還原設定備份'),
                  subtitle: const Text(
                    '還原前會檢查備份完整性，並取代本機使用者、收藏清單、觀看紀錄與偏好設定',
                  ),
                  onTap: _busy ? null : () => _backup(true),
                ),
                const Divider(height: 32),
                ListTile(
                  key: const ValueKey('data-delete-all'),
                  leading: Icon(
                    Icons.delete_forever_outlined,
                    color: Theme.of(context).colorScheme.error,
                  ),
                  title: Text(
                    '刪除全部資料',
                    style: TextStyle(
                      color: Theme.of(context).colorScheme.error,
                    ),
                  ),
                  subtitle: const Text('清空所有資料後退出程式'),
                  onTap: _busy ? null : _deleteAllData,
                ),
              ],
              if (_message != null)
                Padding(
                  padding: const EdgeInsets.all(16),
                  child: SelectableText(uiTraditional(_message!)),
                ),
            ],
          ),
        ),
      ),
    );
  }
}
