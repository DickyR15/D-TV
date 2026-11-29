import 'dart:io';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'local_store.dart';
import 'core_bridge.dart';
import 'source_module_import.dart';
import 'direct_source_manifest.dart';
import 'direct_source_playback.dart';
import 'models.dart';
import 'player_screen.dart';

class SourceModuleImportScreen extends StatefulWidget {
  const SourceModuleImportScreen({super.key, required this.store, this.activeDigest});
  final LocalStore store;
  /// Home source menu opens only the selected active direct-media list.
  final String? activeDigest;

  @override
  State<SourceModuleImportScreen> createState() => _SourceModuleImportScreenState();
}

class _SourceModuleImportScreenState extends State<SourceModuleImportScreen> {
  late final int _epoch = widget.store.profileEpoch;
  bool _busy = false;
  String? _message;
  List<ImportedSourceModule> _items = [];
  Map<String, DirectSourceManifest> _direct = {};

  bool get _allowed => mounted && !widget.store.locked &&
      widget.store.profile.admin && widget.store.profileEpoch == _epoch;

  Future<Directory> _directory() async {
    final root = await getApplicationSupportDirectory();
    return Directory(p.join(root.path, 'D TV', 'imported-module-review'));
  }

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    if (!_allowed) return;
    setState(() => _busy = true);
    try {
      final dir = await _directory();
      final items = <ImportedSourceModule>[];
      final direct = <String, DirectSourceManifest>{};
      if (await dir.exists()) {
        await for (final entry in dir.list(followLinks: false)) {
          if (items.length >= 16) break;
          if (entry is! File ||
              !RegExp(r'^[a-f0-9]{64}\.js$').hasMatch(p.basename(entry.path))) continue;
          try {
            if (await entry.length() > sourceModuleImportLimit) continue;
            final bytes = await entry.readAsBytes();
            final item = ImportedSourceModule.inspect(bytes);
            if (p.basename(entry.path) == '${item.digest}.js') {
              items.add(item);
              try {
                direct[item.digest] = DirectSourceManifest.parse(bytes);
              } on FormatException {
                // Other JavaScript remains an inert review file.
              }
            }
          } catch (_) {
            // Invalid saved files are never executed or presented as compatible.
          }
        }
      }
      if (_allowed) setState(() { _items = items; _direct = direct; });
    } catch (_) {
      if (_allowed) setState(() => _message = '無法讀取本機匯入清單');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _import() async {
    if (!_allowed || _busy) return;
    setState(() { _busy = true; _message = null; });
    try {
      final file = await FilePicker.pickFile(
        dialogTitle: '選取 JavaScript 片源檔',
        type: FileType.custom,
        allowedExtensions: ['js'],
      );
      if (file == null || !_allowed) return;
      if (!file.name.toLowerCase().endsWith('.js')) {
        throw const FormatException('請選取 .js 檔');
      }
      final size = await file.length();
      if (size == null || size <= 0 || size > sourceModuleImportLimit) {
        throw const FormatException('片源檔為空、大小不明或超過 512 KiB');
      }
      if (!_allowed) return;
      // Use the picker bridge, including macOS security-scoped access.
      // Do not reopen the selected file path using dart:io.
      final bytes = await file.readAsBytes();
      if (bytes.length != size) {
        throw const FormatException('片源檔讀取不完整，未匯入');
      }
      final item = ImportedSourceModule.inspect(bytes);
      if (!_allowed) return;
      final dir = await _directory();
      if (!_allowed) return;
      await dir.create(recursive: true);
      final target = File(p.join(dir.path, '${item.digest}.js'));
      final entityType = await FileSystemEntity.type(target.path, followLinks: false);
      if (!_allowed) return;
      if (entityType != FileSystemEntityType.notFound) {
        if (entityType != FileSystemEntityType.file ||
            await target.length() > sourceModuleImportLimit ||
            ImportedSourceModule.inspect(await target.readAsBytes()).digest != item.digest) {
          throw const FormatException('本機片源檔完整性不符');
        }
        if (_allowed) setState(() => _message = '此版本已匯入');
        return;
      }
      int count = 0;
      await for (final entry in dir.list(followLinks: false)) {
        if (RegExp(r'^[a-f0-9]{64}\.js$').hasMatch(p.basename(entry.path))) count++;
        if (count >= 16) throw const FormatException('最多保存 16 份片源檔，請先刪除不需要的版本');
      }
      if (!_allowed) return;
      final tempDir = await dir.createTemp('pending-');
      try {
        final tmp = File(p.join(tempDir.path, 'module'));
        await tmp.writeAsBytes(bytes, flush: true);
        if (!_allowed) return;
        await tmp.rename(target.path);
      } finally {
        await tempDir.delete(recursive: true);
      }
      if (_allowed) {
        DirectSourceManifest? parsed;
        try { parsed = DirectSourceManifest.parse(bytes); } on FormatException { /* Inert review file. */ }
        setState(() => _message = parsed == null
            ? '已儲存原始 JS；不支援執行，無法啟用'
            : '直接串流清單已匯入，請啟用或替換舊版本');
      }
    } on FormatException catch (error) {
      if (_allowed) setState(() => _message = error.message);
    } catch (_) {
      if (_allowed) setState(() => _message = '匯入失敗，請確認檔案存取權限');
    } finally {
      if (_allowed) await _load();
      else if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _toggleDirect(ImportedSourceModule item, bool enabled) async {
    if (!_allowed || _busy || widget.activeDigest != null) return;
    final manifest = _direct[item.digest];
    if (manifest == null) return;
    final old = widget.store.activeDirectSources[manifest.id];
    if (enabled && old != null && old != item.digest) {
      final accepted = await showDialog<bool>(
        context: context,
        builder: (context) => AlertDialog(
          title: const Text('切換片源版本？'),
          content: Text('啟用 ${manifest.id} ${manifest.version} 並停用舊版本，保留舊檔供日後切換。'),
          actions: [
            TextButton(onPressed: () => Navigator.pop(context, false), child: const Text('取消')),
            FilledButton(onPressed: () => Navigator.pop(context, true), child: const Text('替換')),
          ],
        ),
      );
      if (accepted != true || !_allowed) return;
    }
    setState(() => _busy = true);
    try {
      await widget.store.setDirectSourceEnabled(manifest.id, item.digest, enabled);
      if (_allowed) setState(() => _message = enabled ? '已啟用，首頁片源選單可開啟' : '已停用');
    } catch (_) {
      if (_allowed) setState(() => _message = '更新片源狀態失敗');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _openDirect(ImportedSourceModule item) async {
    if (!_allowed || _busy) return;
    final manifest = _direct[item.digest];
    if (manifest == null || widget.store.activeDirectSources[manifest.id] != item.digest) return;
    final index = await showDialog<int>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text('${manifest.id} / ${manifest.version}'),
        content: SizedBox(
          width: 480,
          child: ListView(
            shrinkWrap: true,
            children: [
              const Text('僅播放你有權觀看的直接串流。選取項目後，播放器會連線至顯示的主機。'),
              for (var i = 0; i < manifest.entries.length; i++)
                ListTile(
                  title: Text(manifest.entries[i].title),
                  subtitle: Text(manifest.entries[i].url.host),
                  leading: const Icon(Icons.play_arrow),
                  onTap: () => Navigator.pop(context, i),
                ),
            ],
          ),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context), child: const Text('取消')),
        ],
      ),
    );
    if (index == null || !_allowed || index < 0 || index >= manifest.entries.length ||
        widget.store.activeDirectSources[manifest.id] != item.digest) return;
    final entry = manifest.entries[index];
    final drama = Drama(
      id: 'custom-direct:${item.digest}:$index',
      source: 'custom-direct',
      title: entry.title,
      episodes: 1,
    );
    final episode = Episode({'id': '1', 'title': entry.title}, 1);
    await Navigator.of(context).push<void>(MaterialPageRoute(
      builder: (_) => PlayerScreen(
        detail: DramaDetail(drama, [episode]),
        initialIndex: 0,
        repository: DirectSourcePlaybackRepository(widget.store, drama, entry, manifest.id, item.digest),
        store: widget.store,
      ),
    ));
  }

  Future<void> _probe() async {
    if (!_allowed || _busy) return;
    setState(() { _busy = true; _message = null; });
    try {
      final repo = NativeRepository()..access = widget.store;
      final result = await repo.catPawRuntimeProbe();
      if (!_allowed) return;
      final methods = result['methods'];
      if (methods is! List || methods.length != 5) {
        throw const FormatException('共用 JS 介面未完整通過');
      }
      setState(() => _message = '內建 Goja 離線檢測通過：'
          '${methods.join('、')}。未執行匯入檔或實際播放。');
    } catch (_) {
      if (_allowed) setState(() => _message = '共用 JS 介面檢測失敗');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _remove(ImportedSourceModule item) async {
    if (!_allowed || _busy) return;
    final accepted = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('刪除匯入的片源檔？'),
        content: Text('${item.sourceId} ${item.version}'),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context, false), child: const Text('取消')),
          FilledButton(onPressed: () => Navigator.pop(context, true), child: const Text('刪除')),
        ],
      ),
    );
    if (accepted != true || !_allowed) return;
    setState(() => _busy = true);
    try {
      final dir = await _directory();
      if (!_allowed) return;
      final manifest = _direct[item.digest];
      if (manifest != null && widget.store.activeDirectSources[manifest.id] == item.digest) {
        await widget.store.setDirectSourceEnabled(manifest.id, item.digest, false);
      }
      if (!_allowed) return;
      final file = File(p.join(dir.path, '${item.digest}.js'));
      if (await FileSystemEntity.type(file.path, followLinks: false) == FileSystemEntityType.file) {
        await file.delete();
      }
      if (_allowed) setState(() => _message = '已刪除匯入檔，內建片源未變更');
    } catch (_) {
      if (_allowed) setState(() => _message = '刪除失敗');
    } finally {
      if (_allowed) await _load();
      else if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: widget.store,
    builder: (context, _) => Scaffold(
      appBar: AppBar(title: Text(widget.activeDigest == null ? 'JavaScript 片源管理' : '自訂直接串流')),
      body: !_allowed
          ? const Center(child: Text('需要已登入的管理員權限'))
          : ListView(
              padding: const EdgeInsets.all(20),
              children: [
                if (widget.activeDigest == null) ...[
                const Text('匯入 .js 檔案（最多 512 KiB）。只有 D-TV 直接串流清單可啟用及加入首頁；其他 JS 僅保存原始檔，不執行外部程式碼。'),
                const SizedBox(height: 12),
                FilledButton.icon(
                  onPressed: _busy ? null : _import,
                  icon: const Icon(Icons.file_open_outlined),
                  label: const Text('選取 .js 檔案'),
                ),
                OutlinedButton.icon(
                  onPressed: _busy ? null : _probe,
                  icon: const Icon(Icons.science_outlined),
                  label: const Text('共用 JS 介面離線自我檢測'),
                ),
                ],
                if (_busy) const LinearProgressIndicator(),
                if (_message != null) Padding(
                  padding: const EdgeInsets.symmetric(vertical: 12),
                  child: Text(_message!),
                ),
                if (!_busy && widget.activeDigest == null && _items.isEmpty) const Text('尚未匯入片源檔'),
                if (!_busy && widget.activeDigest != null &&
                    !_items.any((item) => item.digest == widget.activeDigest &&
                        _direct.containsKey(item.digest) &&
                        widget.store.activeDirectSources[_direct[item.digest]!.id] == item.digest))
                  const Text('片源已停用或本機檔案不存在，請至片源管理重新匯入。'),
                for (final item in _items)
                  if (widget.activeDigest == null ||
                      (item.digest == widget.activeDigest && _direct.containsKey(item.digest) &&
                       widget.store.activeDirectSources[_direct[item.digest]!.id] == item.digest))
                  Card(child: ListTile(
                    title: Text(_direct[item.digest] == null
                        ? '${item.sourceId} / ${item.version}'
                        : '${_direct[item.digest]!.id} / ${_direct[item.digest]!.version}'),
                    subtitle: SelectableText(
                      '${item.interface}\n${item.size} bytes\nSHA-256: ${item.digest}\n'
                      '靜態依賴提示：${item.hostHints.isEmpty ? '未辨識' : item.hostHints.join('、')}\n'
                      '${_direct[item.digest] == null ? '僅保存・不支援執行' : widget.store.activeDirectSources[_direct[item.digest]!.id] == item.digest ? '直接串流清單・已啟用' : '直接串流清單・已停用'}',
                    ),
                    trailing: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        if (_direct.containsKey(item.digest) && widget.activeDigest == null)
                          Switch(
                            value: widget.store.activeDirectSources[_direct[item.digest]!.id] == item.digest,
                            onChanged: _busy ? null : (value) => _toggleDirect(item, value),
                          ),
                        if (_direct.containsKey(item.digest) &&
                            widget.store.activeDirectSources[_direct[item.digest]!.id] == item.digest)
                          IconButton(
                            tooltip: '開啟直接串流清單',
                            onPressed: _busy ? null : () => _openDirect(item),
                            icon: const Icon(Icons.play_circle_outline),
                          ),
                        if (widget.activeDigest == null) IconButton(
                          tooltip: '刪除匯入檔',
                          onPressed: _busy ? null : () => _remove(item),
                          icon: const Icon(Icons.delete_outline),
                        ),
                      ],
                    ),
                  )),
              ],
            ),
    ),
  );
}
