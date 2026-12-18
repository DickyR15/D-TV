import 'dart:async';

import 'package:flutter/material.dart';

import 'app_layout.dart';
import 'remote_widgets.dart';
import 'catalog_browser.dart';
import 'core_bridge.dart';
import 'local_store.dart';
import 'resource_settings.dart';
import 'widgets.dart';
import 'ui_localization.dart';
import 'ui_effects.dart';

class ResourceSettingsScreen extends StatefulWidget {
  const ResourceSettingsScreen({
    super.key,
    required this.repository,
    required this.store,
  });
  final AppRepository repository;
  final LocalStore store;
  @override
  State<ResourceSettingsScreen> createState() => _ResourceSettingsScreenState();
}

class _ResourceSettingsScreenState extends State<ResourceSettingsScreen> {
  final _proxy = TextEditingController();
  final FocusNode _connectionModeFocus =
      FocusNode(debugLabel: 'resource-connection-mode');
  bool _initialFocusScheduled = false;
  late final int _epoch = widget.store.profileEpoch;
  ResourceSettings? _settings;
  String _mode = 'auto';
  bool _busy = false;
  bool _savePending = false;
  Timer? _saveDebounce;
  bool _showProxy = false;
  bool _testingConnection = false;
  bool _clearingCache = false;
  bool? _connectionTestSucceeded;
  String? _connectionTestMessage;
  int _interval = 250;

  String? _error;
  bool get _allowed =>
      widget.store.profileEpoch == _epoch &&
      !widget.store.locked &&
      widget.store.profile.admin;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _saveDebounce?.cancel();
    _proxy.dispose();
    _connectionModeFocus.dispose();
    super.dispose();
  }

  void _scheduleConnectionModeFocus() {
    if (_initialFocusScheduled || !AppLayout.isTelevision(context)) return;
    _initialFocusScheduled = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && _connectionModeFocus.canRequestFocus) {
        _connectionModeFocus.requestFocus();
      }
    });
  }

  Future<void> _load() async {
    try {
      final settings = await widget.repository.resourceSettings();
      if (!mounted || !_allowed) return;
      setState(() {
        _settings = settings;
        _mode = settings.proxyMode;
        _proxy.text = settings.proxyUrl;
        _interval = settings.catalogIntervalMs;
        _error = null;
      });
      _scheduleConnectionModeFocus();
    } catch (error) {
      if (mounted) setState(() => _error = error.toString());
    }
  }

  void _scheduleSave({Duration delay = const Duration(milliseconds: 450)}) {
    if (!_allowed || _settings == null) return;
    _saveDebounce?.cancel();
    _saveDebounce = Timer(delay, () {
      _saveDebounce = null;
      _save();
    });
  }

  Future<void> _save() async {
    if (!_allowed || _settings == null) return;
    if (_busy) {
      _savePending = true;
      return;
    }
    _savePending = false;
    final requested = ResourceSettings(
      proxyMode: _mode,
      proxyUrl: _proxy.text.trim(),
      // Keep the engine's existing/default value; this is not a user-facing setting.
      catalogConcurrency: _settings!.catalogConcurrency,
      catalogIntervalMs: _interval,
    );
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final settings = await widget.repository.saveResourceSettings(requested);
      if (!mounted || !_allowed) return;
      setState(() => _settings = settings);
    } catch (error) {
      if (mounted) setState(() => _error = error.toString());
    } finally {
      if (mounted) {
        setState(() => _busy = false);
        if (_savePending) {
          _savePending = false;
          _scheduleSave(delay: Duration.zero);
        }
      }
    }
  }

  Future<void> _testConnection() async {
    if (!_allowed || _busy || _testingConnection || _clearingCache || _settings == null) return;
    _saveDebounce?.cancel();
    _saveDebounce = null;
    await _save();
    if (!mounted || !_allowed) return;
    if (_error != null) {
      setState(() {
        _connectionTestSucceeded = false;
        _connectionTestMessage = '設定儲存失敗，未執行連線測試。';
      });
      return;
    }
    setState(() {
      _testingConnection = true;
      _connectionTestSucceeded = null;
      _connectionTestMessage = null;
    });
    try {
      final result = await widget.repository.testResourceConnection();
      if (!mounted || !_allowed) return;
      final status = result['statusCode'] ?? result['status'];
      final elapsed = result['elapsedMs'];
      setState(() {
        _connectionTestSucceeded = true;
        _connectionTestMessage =
            '連線成功 · HTTP $status · ${elapsed ?? '-'} ms';
      });
    } catch (error) {
      if (!mounted || !_allowed) return;
      setState(() {
        _connectionTestSucceeded = false;
        _connectionTestMessage = '連線失敗：${uiTraditional(error.toString())}';
      });
    } finally {
      if (mounted) setState(() => _testingConnection = false);
    }
  }

  Future<void> _clearSourceCache() async {
    if (!_allowed || _busy || _testingConnection || _clearingCache || _settings == null) {
      return;
    }
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => GlassSurface(child: AlertDialog(
        title: const Text('清除片源快取？'),
        content: const Text(
          '這會清除片源目錄、分類、排行榜及海報圖片快取，下次進入時會重新載入。'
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
    if (confirmed != true || !mounted || !_allowed) return;

    _saveDebounce?.cancel();
    _saveDebounce = null;
    await _save();
    if (!mounted || !_allowed || _error != null) return;

    setState(() {
      _clearingCache = true;
      _error = null;
    });
    try {
      await widget.repository.clearSourceCache();
      CatalogBrowser.shared(widget.repository).clearMemoryCache();
      if (mounted && _allowed) {
        Navigator.of(context).pop(true);
      }
    } catch (error) {
      if (mounted) {
        setState(() => _error = '清除快取失敗：${uiTraditional(error.toString())}');
      }
    } finally {
      if (mounted) setState(() => _clearingCache = false);
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('網路與資源')),
    body: !_allowed
        ? const StatusPanel(title: '需要管理員權限', message: '請返回並切換至管理員帳號。')
        : _settings == null
        ? _error == null
              ? const Center(child: CircularProgressIndicator())
              : StatusPanel(title: '無法讀取設定', message: _error!, onRetry: _load)
        : Center(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 720),
              child: TvFixedList(
                padding: const EdgeInsets.all(20),
                children: [
                  if (_busy || _testingConnection || _clearingCache)
                    const LinearProgressIndicator(),
                  if (_settings!.warning.isNotEmpty)
                    Padding(
                      padding: const EdgeInsets.only(bottom: 16),
                      child: Text(uiTraditional(_settings!.warning)),
                    ),
                  DropdownButtonFormField<String>(
                    focusNode: _connectionModeFocus,
                    autofocus: AppLayout.isTelevision(context),
                    initialValue: _mode,
                    decoration: const InputDecoration(labelText: '連線方式'),
                    items: const [
                      DropdownMenuItem(value: 'auto', child: Text('自動')),
                      DropdownMenuItem(value: 'direct', child: Text('直連')),
                      DropdownMenuItem(value: 'manual', child: Text('手動代理')),
                    ],
                    onChanged: _busy
                        ? null
                        : (value) {
                            setState(() => _mode = value ?? 'auto');
                            _scheduleSave();
                          },
                  ),
                  if (_mode == 'auto')
                    Padding(
                      padding: const EdgeInsets.symmetric(vertical: 12),
                      child: Text(
                        _settings!.systemProxyStatus.isEmpty
                            ? '使用系統靜態代理；未設定時使用環境變數或直連。'
                            : uiTraditional(_settings!.systemProxyStatus),
                      ),
                    ),
                  if (_mode == 'manual')
                    Padding(
                      padding: const EdgeInsets.only(top: 16),
                      child: TextField(
                        controller: _proxy,
                        obscureText: !_showProxy,
                        enableSuggestions: false,
                        autocorrect: false,
                        onChanged: (_) => _scheduleSave(),
                        onEditingComplete: () => _scheduleSave(delay: Duration.zero),
                        decoration: InputDecoration(
                          labelText: '代理伺服器位址',
                          hintText: 'http://127.0.0.1:7890',
                          helperText: '支援 HTTP、HTTPS、SOCKS5；僅儲存在本機，不會納入設定備份。',
                          helperMaxLines: 3,
                          suffixIcon: IconButton(
                            tooltip: _showProxy ? '隱藏代理伺服器位址' : '顯示代理伺服器位址',
                            onPressed: () =>
                                setState(() => _showProxy = !_showProxy),
                            icon: Icon(
                              _showProxy
                                  ? Icons.visibility_off_outlined
                                  : Icons.visibility_outlined,
                            ),
                          ),
                        ),
                      ),
                    ),
                  const SizedBox(height: 18),
                  Align(
                    alignment: Alignment.centerLeft,
                    child: OutlinedButton.icon(
                      key: const ValueKey('resource-test-connection'),
                      onPressed: _busy || _testingConnection
                          ? null
                          : _testConnection,
                      icon: _testingConnection
                          ? const SizedBox(
                              width: 16,
                              height: 16,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : const Icon(Icons.network_check_rounded),
                      label: Text(_testingConnection ? '測試中…' : '測試連線'),
                    ),
                  ),
                  if (_connectionTestMessage != null)
                    Padding(
                      padding: const EdgeInsets.only(top: 10),
                      child: Text(
                        _connectionTestMessage!,
                        style: TextStyle(
                          color: _connectionTestSucceeded == true
                              ? Colors.green
                              : Theme.of(context).colorScheme.error,
                        ),
                      ),
                    ),
                  const Divider(height: 32),
                  Text(
                    '片源快取管理',
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                  const SizedBox(height: 8),
                  const Text(
                    '清除本機暫存的片源目錄、分類、排行榜與海報圖片。'
                    '不會刪除收藏、最近觀看、追劇清單、播放進度、使用者或設定。',
                  ),
                  const SizedBox(height: 12),
                  Align(
                    alignment: Alignment.centerLeft,
                    child: OutlinedButton.icon(
                      key: const ValueKey('resource-clear-source-cache'),
                      onPressed: _busy || _testingConnection || _clearingCache
                          ? null
                          : _clearSourceCache,
                      icon: _clearingCache
                          ? const SizedBox(
                              width: 16,
                              height: 16,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : const Icon(Icons.delete_sweep_outlined),
                      label: Text(_clearingCache ? '清除中…' : '清除片源快取'),
                    ),
                  ),
                  const SizedBox(height: 28),
                  Text('目錄請求間隔 · $_interval 毫秒'),
                  Slider(
                    value: _interval.toDouble(),
                    min: 0,
                    max: 5000,
                    divisions: 100,
                    label: '$_interval 毫秒',
                    onChanged: _busy
                        ? null
                        : (value) {
                            setState(() => _interval = value.round());
                            _scheduleSave();
                          },
                  ),
                  const SizedBox(height: 16),
                  if (_error != null)
                    Padding(
                      padding: const EdgeInsets.symmetric(vertical: 12),
                      child: Text(
                        uiTraditional(_error!),
                        style: TextStyle(
                          color: Theme.of(context).colorScheme.error,
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ),
  );
}
