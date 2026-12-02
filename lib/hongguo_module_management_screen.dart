import 'dart:io';
import 'dart:typed_data';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'core_bridge.dart';
import 'hongguo_manifest_module.dart';
import 'local_store.dart';

class HongguoModuleManagementScreen extends StatefulWidget {
  const HongguoModuleManagementScreen({super.key, required this.store, required this.repository});
  final LocalStore store;
  final AppRepository repository;

  @override
  State<HongguoModuleManagementScreen> createState() => _HongguoModuleManagementScreenState();
}

class _HongguoModuleManagementScreenState extends State<HongguoModuleManagementScreen> {
  late final int _epoch;
  bool _busy = false;
  String _status = '尚未檢查';
  String _notice = '';
  String? _path;
  HongguoManifestModule? _module;
  Map<String, dynamic>? _compatibility;
  bool get _allowed => mounted && !widget.store.locked &&
      widget.store.profile.admin && widget.store.profileEpoch == _epoch &&
      widget.store.allowsSource('hongguo');

  @override
  void initState() {
    super.initState();
    _epoch = widget.store.profileEpoch;
    _run(_refresh);
  }

  Future<void> _run(Future<void> Function() action) async {
    if (!_allowed || _busy) return;
    setState(() { _busy = true; _notice = ''; });
    try {
      await action();
    } on FormatException catch (error) {
      if (_allowed) setState(() => _notice = error.message);
    } catch (_) {
      if (_allowed) setState(() => _notice = '操作未完成，請確認檔案及裝置權限後重試');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _refresh() async {
    final path = await hongguoManifestDirectory();
    if (!_allowed) return;
    var status = 'missing';
    final module = await readHongguoManifestModule(onStatus: (value) => status = value);
    if (!_allowed) return;
    setState(() {
      _path = path;
      _module = module;
      _compatibility = null;
      _status = switch (status) {
        'verified' => module?.bundled == true ? '已驗證（內建）' : '已驗證（本機）',
        'invalid' => '雙檔不完整或驗證失敗',
        'read_failed' => '讀取失敗',
        _ => '尚未安裝',
      };
    });
  }

  Future<Uint8List?> _pick(String name, String extension, int limit) async {
    final file = await FilePicker.pickFile(
      dialogTitle: '選取授權的 $name', type: FileType.custom,
      allowedExtensions: [extension],
    );
    if (file == null || !_allowed) return null;
    final size = await file.length();
    if (size == null || size <= 0 || size > limit) {
      throw const FormatException('檔案為空或超過大小上限');
    }
    final bytes = await file.readAsBytes();
    if (bytes.length != size) throw const FormatException('檔案讀取不完整');
    return bytes;
  }

  Future<void> _importPair() async {
    final manifest = await _pick('manifest.json', 'json', 16 * 1024);
    if (manifest == null || !_allowed) return;
    final script = await _pick('main.js', 'js', 512 * 1024);
    if (script == null || !_allowed) return;
    final path = await hongguoManifestDirectory();
    if (!_allowed) return;
    installHongguoManifestLocalPair(Directory(path), manifest, script);
    await _refresh();
    if (_allowed) setState(() => _notice = '本機雙檔已安裝並通過固定 SHA-256 驗證；尚未驗證播放');
  }

  Future<void> _openFolder() async {
    final path = await hongguoManifestDirectory();
    if (!_allowed) return;
    final type = FileSystemEntity.typeSync(path, followLinks: false);
    if (type != FileSystemEntityType.notFound && type != FileSystemEntityType.directory) {
      throw const FormatException('模組資料夾不是一般目錄');
    }
    Directory(path).createSync(recursive: true);
    if (Platform.isWindows) {
      await Process.start('explorer.exe', [path], mode: ProcessStartMode.detached);
    } else if (Platform.isMacOS) {
      await Process.start('/usr/bin/open', [path], mode: ProcessStartMode.detached);
    }
  }

  Future<void> _probe() async {
    await _refresh();
    if (!_allowed) return;
    final module = _module;
    final repository = widget.repository;
    if (module == null || repository is! NativeRepository) {
      throw const FormatException('需要已驗證模組與原生核心');
    }
    Map<String, dynamic>? report;
    final categories = await repository.verifyHongguoManifestCategories(module,
      onCompatibility: (value) => report = value);
    if (_allowed) setState(() {
      _compatibility = report;
      _notice = '離線分類介面通過（${categories.length} 項）；完整 Host 與實際播放尚未驗證';
    });
  }

  String _members(String key) {
    final value = _compatibility?[key];
    return value is List ? value.whereType<String>().join('、') : '未取得';
  }

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: widget.store,
    builder: (context, _) => Scaffold(
      appBar: AppBar(title: const Text('紅果模組管理')),
      body: !_allowed
          ? const Center(child: Text('需要管理員與紅果片源使用權限'))
          : ListView(
              padding: const EdgeInsets.all(16),
              children: [
                const ListTile(title: Text('模組版本'), trailing: Text(hongguoManifestVersion)),
                const ListTile(title: Text('JavaScript 引擎'), trailing: Text('Goja')),
                const ListTile(title: Text('Manifest API'), trailing: Text('1')),
                ListTile(title: const Text('模組狀態'), subtitle: Text(_status)),
                ListTile(title: const Text('SHA-256'), subtitle: Text(_module == null ? '尚未通過驗證' : '固定雙檔驗證通過')),
                if (_path != null) SelectableText(_path!),
                const SizedBox(height: 12),
                const Text('僅接受經授權且符合固定雜湊的原始雙檔；不接受任意 JS，不變更媒體存取權限。'),
                const SizedBox(height: 12),
                if (Platform.isWindows || Platform.isMacOS)
                  OutlinedButton.icon(onPressed: _busy ? null : () => _run(_openFolder),
                    icon: const Icon(Icons.folder_open), label: const Text('開啟模組資料夾')),
                if (_path != null)
                  OutlinedButton.icon(onPressed: _busy ? null : () => _run(() async {
                    if (_allowed) await Clipboard.setData(ClipboardData(text: _path!));
                    if (_allowed) setState(() => _notice = '已複製模組資料夾路徑');
                  }), icon: const Icon(Icons.copy), label: const Text('複製資料夾路徑')),
                FilledButton.icon(onPressed: _busy ? null : () => _run(_importPair),
                  icon: const Icon(Icons.file_upload_outlined), label: const Text('匯入授權紅果模組')),
                OutlinedButton.icon(onPressed: _busy ? null : () => _run(_refresh),
                  icon: const Icon(Icons.refresh), label: const Text('重新檢查模組')),
                OutlinedButton.icon(onPressed: _busy || _module == null ? null : () => _run(_probe),
                  icon: const Icon(Icons.verified_outlined), label: const Text('驗證離線分類相容性')),
                if (_compatibility != null) ...[
                  const Divider(),
                  const Text('離線 Host 介面清單（僅檢查成員是否存在）'),
                  ListTile(title: const Text('已宣告匯出'), subtitle: Text(_members('exportsPresent'))),
                  ListTile(title: const Text('未宣告匯出'), subtitle: Text(_members('exportsMissing'))),
                  ListTile(title: const Text('離線可用 Host'), subtitle: Text(_members('hostAvailable'))),
                  ListTile(title: const Text('離線未提供 Host'), subtitle: Text(_members('hostUnavailable'))),
                  if (_compatibility?['progress'] case final Map progress)
                    ListTile(title: const Text('離線進度回報（僅計數）'), subtitle: Text('回報次數：${progress['reports']}，最高項目數：${progress['peak']}')),
                  const Text('離線未提供不代表所有操作均不支援；網路、快取及媒體能力由原生呼叫分別授予。'),
                ],
                if (_busy) const LinearProgressIndicator(),
                if (_notice.isNotEmpty) Padding(padding: const EdgeInsets.only(top: 12), child: Text(_notice)),
              ],
            ),
    ),
  );
}
