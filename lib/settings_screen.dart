import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'core_bridge.dart';
import 'app_theme.dart';
import 'app_navigation.dart';
import 'app_layout.dart';
import 'remote_widgets.dart';
import 'local_store.dart';
import 'profiles_screen.dart';
import 'source_management_screen.dart';
import 'app_build.dart';
import 'ui_localization.dart';
import 'widgets.dart';
import 'resource_settings_screen.dart';
import 'data_settings_screen.dart';
import 'lan_screen.dart';
import 'control_settings_screen.dart';
import 'playback_settings_screen.dart';
import 'ui_effects.dart';

class SettingsScreen extends StatefulWidget {
  const SettingsScreen({
    super.key,
    required this.repository,
    required this.store,
    this.embedded = false,
  });
  final AppRepository repository;
  final LocalStore store;
  final bool embedded;
  @override
  State<SettingsScreen> createState() => _SettingsScreenState();
}

class _SettingsScreenState extends State<SettingsScreen> {
  bool _busy = false;
  String? _message;
  final FocusNode _deviceInterconnectFocus = FocusNode(
    debugLabel: 'settings-device-interconnect',
  );
  bool _initialFocusScheduled = false;
  @override
  void initState() {
    super.initState();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_initialFocusScheduled || !AppLayout.isTelevision(context)) return;
    _initialFocusScheduled = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && _deviceInterconnectFocus.canRequestFocus) {
        _deviceInterconnectFocus.requestFocus();
      }
    });
  }

  @override
  void dispose() {
    _deviceInterconnectFocus.dispose();
    super.dispose();
  }

  Future<void> _chooseDisplayMode() async {
    final selection = await AppLayout.chooseDisplayMode(
      context,
      currentMode: widget.store.displayMode,
    );
    if (selection == null || !mounted) return;
    await saveUserChange(context, () => widget.store.setDisplayMode(selection));
    if (mounted) setState(() => _message = null);
  }

  Future<void> _chooseTheme() async {
    final current = widget.store.themeMode;
    final selected = await showDialog<String>(
      context: context,
      builder: (dialogContext) => DialogRouteBackHandler(
        onBack: () => Navigator.of(dialogContext).pop(),
        child: GlassSurface(
          child: SimpleDialog(
            title: const Text('外觀主題'),
            children: [
              for (final mode in ['light', 'dark', 'system'])
                ListTile(
                  autofocus: mode == current && AppLayout.isTelevision(context),
                  selected: mode == current,
                  leading: Icon(
                    mode == current
                        ? Icons.radio_button_checked_rounded
                        : Icons.radio_button_off_rounded,
                  ),
                  title: Text(AppTheme.label(mode)),
                  subtitle: mode == 'system'
                      ? const Text('隨裝置的深色模式自動切換')
                      : null,
                  onTap: () => Navigator.of(dialogContext).pop(mode),
                ),
            ],
          ),
        ),
      ),
    );
    if (selected == null || !mounted || selected == widget.store.themeMode) {
      return;
    }
    try {
      await widget.store.setThemeMode(selected);
      if (mounted) setState(() => _message = null);
    } catch (error) {
      if (mounted)
        setState(
          () => _message = '外觀主題切換失敗：${uiTraditional(error.toString())}',
        );
    }
  }

  Future<void> _choosePureBlackTheme() async {
    final selected = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => DialogRouteBackHandler(
        onBack: () => Navigator.of(dialogContext).pop(),
        child: GlassSurface(
          child: SimpleDialog(
            title: const Text('純黑深色模式'),
            children: [
              ListTile(
                autofocus:
                    widget.store.pureBlackTheme &&
                    AppLayout.isTelevision(context),
                selected: widget.store.pureBlackTheme,
                leading: Icon(
                  widget.store.pureBlackTheme
                      ? Icons.check_circle
                      : Icons.circle_outlined,
                ),
                title: const Text('開啟純黑背景'),
                subtitle: const Text('適合 OLED 螢幕；僅在深色主題時生效'),
                onTap: () => Navigator.of(dialogContext).pop(true),
              ),
              ListTile(
                autofocus:
                    !widget.store.pureBlackTheme &&
                    AppLayout.isTelevision(context),
                selected: !widget.store.pureBlackTheme,
                leading: Icon(
                  !widget.store.pureBlackTheme
                      ? Icons.check_circle
                      : Icons.circle_outlined,
                ),
                title: const Text('關閉（預設）'),
                onTap: () => Navigator.of(dialogContext).pop(false),
              ),
            ],
          ),
        ),
      ),
    );
    if (selected == null || !mounted || selected == widget.store.pureBlackTheme)
      return;
    try {
      await widget.store.setPureBlackTheme(selected);
      if (mounted) setState(() => _message = null);
    } catch (error) {
      if (mounted)
        setState(
          () => _message = '純黑深色模式設定失敗：${uiTraditional(error.toString())}',
        );
    }
  }

  Future<void> _chooseThemeAccent() async {
    final selected = await showDialog<String>(
      context: context,
      builder: (dialogContext) => DialogRouteBackHandler(
        onBack: () => Navigator.of(dialogContext).pop(),
        child: GlassSurface(
          child: SimpleDialog(
            title: const Text('介面配色'),
            children: [
              for (final tone in AppTheme.accentOptions)
                ListTile(
                  autofocus:
                      tone == widget.store.themeAccent &&
                      AppLayout.isTelevision(context),
                  selected: tone == widget.store.themeAccent,
                  leading: CircleAvatar(
                    radius: 13,
                    backgroundColor: AppTheme.accentPreview(tone),
                    child: tone == widget.store.themeAccent
                        ? const Icon(
                            Icons.check_rounded,
                            size: 16,
                            color: Colors.white,
                          )
                        : null,
                  ),
                  title: Text(AppTheme.accentLabel(tone)),
                  subtitle: tone == 'system'
                      ? Text(
                          AppTheme.systemAccentDescription(),
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                        )
                      : null,
                  onTap: () => Navigator.of(dialogContext).pop(tone),
                ),
            ],
          ),
        ),
      ),
    );
    if (selected == null || !mounted || selected == widget.store.themeAccent) {
      return;
    }
    try {
      await widget.store.setThemeAccent(selected);
      if (mounted) setState(() => _message = null);
    } catch (error) {
      if (mounted)
        setState(
          () => _message = '介面配色切換失敗：${uiTraditional(error.toString())}',
        );
    }
  }

  Future<void> _reloadLocalData() async {
    setState(() {
      _busy = true;
      _message = null;
    });
    try {
      await widget.store.reload();
      if (!mounted) return;
      setState(() {
        _message = widget.store.hasUnavailableLocalDataFiles
            ? '部分本機資料仍無法讀取；原始檔案已保留，請檢查儲存空間與權限後再試。'
            : '本機資料已重新讀取。';
      });
    } catch (error) {
      if (mounted) {
        setState(() => _message = '重新讀取失敗：${uiTraditional(error.toString())}');
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Object _filePickerAccessFailure(Object error, {required String action}) {
    if (Platform.isMacOS &&
        (error is FileSystemException || error is PlatformException)) {
      return StateError(
        'macOS 無法$action。請重新選取檔案，並在「系統設定 > 隱私權與安全性 > 檔案與資料夾」'
        '確認已允許 D TV 存取；本機原始資料未被修改。',
      );
    }
    return error;
  }

  Future<String> _readBackupFile(PlatformFile file) async {
    try {
      final size = await file.length();
      if (size == null) {
        throw FileSystemException('無法取得所選備份檔案大小', file.path);
      }
      if (size <= 0 || size > 8 * 1024 * 1024) {
        throw const FormatException('備份檔案為空或超過 8 MiB 上限');
      }
      // PlatformFile.readAsBytes() uses the platform picker bridge so macOS
      // security-scoped file access is honoured; do not reopen its path with
      // dart:io after the native picker has returned.
      final bytes = await file.readAsBytes();
      if (bytes.length != size) {
        throw const FormatException('備份檔案讀取不完整，原始資料未變更');
      }
      return utf8.decode(bytes);
    } on FileSystemException catch (error) {
      throw _filePickerAccessFailure(error, action: '讀取所選備份檔');
    } on PlatformException catch (error) {
      throw _filePickerAccessFailure(error, action: '讀取所選備份檔');
    }
  }

  Future<void> _backup(bool restore) async {
    setState(() {
      _busy = true;
      _message = null;
    });
    try {
      if (!restore) {
        final content = await widget.store.exportBackup();
        if (Platform.isAndroid) {
          // Android TV images may not include a document-picker activity.
          // Save directly to Download/D TV through the native MediaStore API.
          final saved = await const MethodChannel('duanju/device')
              .invokeMapMethod<String, dynamic>(
                'exportSettingsBackup',
                <String, dynamic>{'content': content},
              );
          if (mounted) {
            final path = saved?['path'] as String? ?? 'Download/D TV';
            setState(() => _message = '備份已儲存：$path');
            await showDialog<void>(
              context: context,
              builder: (dialogContext) => GlassSurface(
                child: AlertDialog(
                  title: const Text('設定備份匯出成功'),
                  content: SelectableText(
                    '已儲存設定備份：\n$path\n\n'
                    '請從檔案管理器開啟 Download/D TV 資料夾，'
                    '將 JSON 備份檔複製到電腦儲存。',
                  ),
                  actions: [
                    TextButton(
                      onPressed: () {
                        Clipboard.setData(ClipboardData(text: path));
                        Navigator.of(dialogContext).pop();
                      },
                      child: const Text('複製檔案位置'),
                    ),
                    FilledButton(
                      autofocus: true,
                      onPressed: () => Navigator.of(dialogContext).pop(),
                      child: const Text('完成'),
                    ),
                  ],
                ),
              ),
            );
          }
        } else {
          final Uri? saved;
          try {
            saved = await FilePicker.saveFile(
              dialogTitle: '儲存 D TV 設定備份',
              fileName:
                  '$appSlug-backup-${DateTime.now().toIso8601String().substring(0, 10)}.json',
              bytes: Uint8List.fromList(utf8.encode(content)),
              mimeType: 'application/json',
            );
          } on FileSystemException catch (error) {
            throw _filePickerAccessFailure(error, action: '儲存設定備份檔');
          } on PlatformException catch (error) {
            throw _filePickerAccessFailure(error, action: '儲存設定備份檔');
          }
          if (saved != null && mounted) setState(() => _message = '備份已儲存');
        }
      } else {
        final PlatformFile? file;
        try {
          file = await FilePicker.pickFile(
            dialogTitle: '選取 D TV 設定備份',
            type: FileType.custom,
            allowedExtensions: ['json'],
          );
        } on FileSystemException catch (error) {
          throw _filePickerAccessFailure(error, action: '開啟備份檔案選取器');
        } on PlatformException catch (error) {
          throw _filePickerAccessFailure(error, action: '開啟備份檔案選取器');
        }
        if (file == null || !mounted) return;
        final content = await _readBackupFile(file);
        final data = widget.store.validateBackup(content);
        if (!mounted) return;
        final accepted = await showDialog<bool>(
          context: context,
          builder: (context) => GlassSurface(
            child: AlertDialog(
              title: const Text('還原備份？'),
              content: Text(
                '包含 ${(data['profiles'] as List).length} 個使用者。還原會取代本機使用者、收藏清單、觀看紀錄與偏好設定。完成後請使用備份內的管理員密碼登入。',
              ),
              actions: [
                TextButton(
                  autofocus: AppLayout.isTelevision(context),
                  onPressed: () => Navigator.pop(context, false),
                  child: const Text('取消'),
                ),
                FilledButton(
                  onPressed: () => Navigator.pop(context, true),
                  child: const Text('還原'),
                ),
              ],
            ),
          ),
        );
        if (accepted != true || !mounted) return;
        await widget.store.importBackup(content);
        if (mounted) Navigator.of(context).popUntil((route) => route.isFirst);
      }
    } catch (error) {
      if (mounted) {
        setState(() => _message = uiTraditional(error.toString()));
        await showDialog<void>(
          context: context,
          builder: (dialogContext) => GlassSurface(
            child: AlertDialog(
              title: Text(restore ? '還原設定備份失敗' : '匯出設定備份失敗'),
              content: SelectableText(uiTraditional(error.toString())),
              actions: [
                FilledButton(
                  autofocus: true,
                  onPressed: () => Navigator.of(dialogContext).pop(),
                  child: const Text('確定'),
                ),
              ],
            ),
          ),
        );
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    // Pin the author row to the bottom in TV mode even when SettingsScreen is
    // embedded inside the home shell. In the embedded TV route, an inert row
    // at the end of ListView cannot reliably receive D-pad focus to scroll into
    // view, so it must not depend on list navigation.
    final pinAuthor = AppLayout.isTelevision(context);
    final settings = AnimatedBuilder(
      animation: widget.store,
      builder: (_, _) => Scaffold(
        appBar: widget.embedded ? null : AppBar(title: const Text('設定與備份')),
        bottomNavigationBar: pinAuthor
            ? SafeArea(
                top: false,
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 16),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      const Divider(height: 1),
                      ListTile(
                        key: const ValueKey('app-author'),
                        dense: true,
                        visualDensity: VisualDensity.compact,
                        leading: const Icon(Icons.person_outline_rounded),
                        title: const Text('作者'),
                        subtitle: Text(appAuthor),
                      ),
                    ],
                  ),
                ),
              )
            : null,
        body: Align(
          alignment: Platform.isWindows ? Alignment.topLeft : Alignment.center,
          child: ConstrainedBox(
            constraints: BoxConstraints(
              maxWidth: Platform.isWindows
                    ? double.infinity
                    : AppLayout.contentMaxWidth(
                        MediaQuery.sizeOf(context).width,
                        AppLayout.formFactorOf(context),
                      ),
            ),
            child: TvFixedList(
              padding: const EdgeInsets.all(16),
              children: [
                const _SettingsGroupHeader('連線與同步', first: true),
                ListTile(
                  key: const ValueKey('lan-settings'),
                  focusNode: _deviceInterconnectFocus,
                  leading: const Icon(Icons.devices_rounded),
                  title: const Text('裝置互聯'),
                  subtitle: const Text('透過區域網路同步收藏'),
                  trailing: const Icon(Icons.chevron_right_rounded),
                  onTap: () => openLanSync(context),
                ),
                const _SettingsGroupHeader('外觀與介面'),
                ListTile(
                  key: const ValueKey('theme-setting'),
                  leading: const Icon(Icons.palette_outlined),
                  title: const Text('外觀主題'),
                  subtitle: Text(AppTheme.label(widget.store.themeMode)),
                  trailing: const Icon(Icons.chevron_right_rounded),
                  onTap: _chooseTheme,
                ),
                ListTile(
                  key: const ValueKey('pure-black-theme-setting'),
                  leading: const Icon(Icons.brightness_2_outlined),
                  title: const Text('純黑深色模式'),
                  subtitle: Text(
                    widget.store.pureBlackTheme ? '已開啟（OLED）' : '關閉',
                  ),
                  trailing: const Icon(Icons.chevron_right_rounded),
                  onTap: _choosePureBlackTheme,
                ),
                ListTile(
                  key: const ValueKey('theme-accent-setting'),
                  leading: const Icon(Icons.color_lens_outlined),
                  title: const Text('介面配色'),
                  subtitle: Text(
                    AppTheme.accentLabel(widget.store.themeAccent),
                  ),
                  trailing: const Icon(Icons.chevron_right_rounded),
                  onTap: _chooseThemeAccent,
                ),
                ListTile(
                  key: const ValueKey('display-mode-setting'),
                  leading: const Icon(Icons.devices_rounded),
                  title: const Text('介面模式'),
                  subtitle: Text(
                    AppLayout.displayModeLabel(
                      widget.store.displayMode,
                      currentFactor: AppLayout.formFactorOf(context),
                    ),
                  ),
                  trailing: const Icon(Icons.chevron_right_rounded),
                  onTap: _chooseDisplayMode,
                ),
                _SettingsGroupHeader(
                  AppLayout.isDesktopPlatform &&
                          !AppLayout.isTelevision(context)
                      ? '播放與控制'
                      : '播放',
                ),
                ListTile(
                  key: const ValueKey('playback-setting'),
                  leading: const Icon(Icons.tune_rounded),
                  title: const Text('播放'),
                  subtitle: const Text('預設播放速度、畫質、解碼方式與相容性設定'),
                  trailing: const Icon(Icons.chevron_right_rounded),
                  onTap: () => Navigator.push(
                    context,
                    MaterialPageRoute<void>(
                      builder: (_) =>
                          PlaybackSettingsScreen(store: widget.store),
                    ),
                  ),
                ),
                if (AppLayout.isDesktopPlatform &&
                    !AppLayout.isTelevision(context))
                  ListTile(
                    key: const ValueKey('control-setting'),
                    leading: const Icon(Icons.keyboard_outlined),
                    title: const Text('控制'),
                    subtitle: const Text('自訂播放快捷鍵'),
                    trailing: const Icon(Icons.chevron_right_rounded),
                    onTap: () => Navigator.push(
                      context,
                      MaterialPageRoute<void>(
                        builder: (_) =>
                            ControlSettingsScreen(store: widget.store),
                      ),
                    ),
                  ),
                _SettingsGroupHeader(
                  widget.store.profile.admin ? '站源與使用者' : '使用者',
                ),
                if (widget.store.profile.admin)
                  ListTile(
                    key: const ValueKey('source-management-setting'),
                    leading: const Icon(Icons.source_outlined),
                    title: const Text('站源管理'),
                    subtitle: const Text('管理可用站源及其顯示狀態'),
                    trailing: const Icon(Icons.chevron_right_rounded),
                    onTap: () => Navigator.push(
                      context,
                      MaterialPageRoute<void>(
                        builder: (_) =>
                            SourceManagementScreen(store: widget.store),
                      ),
                    ),
                  ),
                ListTile(
                  leading: const Icon(Icons.people_outline),
                  title: const Text('使用者管理'),
                  subtitle: Text(
                    '目前：${uiTraditional(widget.store.profile.name)}',
                  ),
                  onTap: () => Navigator.push(
                    context,
                    MaterialPageRoute<void>(
                      builder: (_) => ProfilesScreen(store: widget.store),
                    ),
                  ),
                ),
                _SettingsGroupHeader(
                  widget.store.profile.admin ? '資料與網路' : '資料',
                ),
                ListTile(
                  key: const ValueKey('data-setting'),
                  leading: const Icon(Icons.storage_outlined),
                  title: const Text('資料'),
                  subtitle: const Text('清除站源快取、播放除錯紀錄、設定備份與刪除全部資料'),
                  trailing: const Icon(Icons.chevron_right_rounded),
                  onTap: () async {
                    final cleared = await Navigator.push<bool>(
                      context,
                      MaterialPageRoute<bool>(
                        builder: (_) => DataSettingsScreen(
                          repository: widget.repository,
                          store: widget.store,
                          onBackup: _backup,
                        ),
                      ),
                    );
                    if (cleared == true && mounted && !widget.embedded) {
                      Navigator.of(context).pop(true);
                    }
                  },
                ),
                if (widget.store.profile.admin) ...[
                  if (widget.store.hasUnavailableLocalDataFiles)
                    ListTile(
                      key: const ValueKey('reload-unavailable-local-data'),
                      leading: const Icon(Icons.sync_rounded),
                      title: const Text('重新讀取本機資料'),
                      subtitle: const Text('有資料暫時無法存取；原始檔案已保留，並暫停覆寫該資料。'),
                      onTap: _busy ? null : _reloadLocalData,
                    ),
                  ListTile(
                    leading: const Icon(Icons.settings_ethernet_rounded),
                    title: const Text('網路與資源'),
                    subtitle: const Text('代理、目錄請求間隔與站源目錄'),
                    trailing: const Icon(Icons.chevron_right_rounded),
                    onTap: () async {
                      final cleared = await Navigator.push<bool>(
                        context,
                        MaterialPageRoute<bool>(
                          builder: (_) => ResourceSettingsScreen(
                            repository: widget.repository,
                            store: widget.store,
                          ),
                        ),
                      );
                      if (cleared == true && mounted && !widget.embedded) {
                        Navigator.of(context).pop(true);
                      }
                    },
                  ),
                ],
                if (_busy) const LinearProgressIndicator(),
                if (_message != null)
                  Padding(
                    padding: const EdgeInsets.all(16),
                    child: SelectableText(uiTraditional(_message!)),
                  ),
                if (!pinAuthor) ...[
                  const _SettingsGroupHeader('關於'),
                  ListTile(
                    key: const ValueKey('app-author'),
                    leading: const Icon(Icons.person_outline_rounded),
                    title: const Text('作者'),
                    subtitle: Text(appAuthor),
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
    if (widget.embedded || !AppLayout.isTelevision(context)) {
      return settings;
    }
    return settings;
  }
}

/// Non-focusable group label above a run of related settings rows.
/// Plain text (not a ListTile) so TV D-pad traversal skips it and the
/// initial focus stays on 裝置互聯.
class _SettingsGroupHeader extends StatelessWidget {
  const _SettingsGroupHeader(this.label, {this.first = false});

  final String label;
  final bool first;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Semantics(
      header: true,
      child: Padding(
        key: ValueKey('settings-group-$label'),
        padding: EdgeInsets.fromLTRB(16, first ? 4 : 24, 16, 4),
        child: Text(
          label,
          style: theme.textTheme.titleSmall?.copyWith(
            color: theme.colorScheme.primary,
            fontWeight: FontWeight.w700,
          ),
        ),
      ),
    );
  }
}
