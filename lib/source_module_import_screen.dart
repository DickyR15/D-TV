import 'dart:io';
import 'dart:typed_data';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'local_store.dart';
import 'source_module_import.dart';

class SourceModuleImportScreen extends StatefulWidget {
  const SourceModuleImportScreen({super.key, required this.store});
  final LocalStore store;

  @override
  State<SourceModuleImportScreen> createState() => _SourceModuleImportScreenState();
}

class _SourceModuleImportScreenState extends State<SourceModuleImportScreen> {
  late final int _epoch = widget.store.profileEpoch;
  bool _busy = false;
  String? _message;
  List<ImportedSourceModule> _items = [];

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
      if (await dir.exists()) {
        await for (final entry in dir.list(followLinks: false)) {
          if (items.length >= 16) break;
          if (entry is! File ||
              !RegExp(r'^[a-f0-9]{64}\.js$').hasMatch(p.basename(entry.path))) continue;
          try {
            if (await entry.length() > sourceModuleImportLimit) continue;
            final item = ImportedSourceModule.inspect(await entry.readAsBytes());
            if (p.basename(entry.path) == '${item.digest}.js') items.add(item);
          } catch (_) {
            // Invalid saved files are never executed or presented as compatible.
          }
        }
      }
      if (_allowed) setState(() => _items = items);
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
      if (!file.name.toLowerCase().endsWith('.js') ||
          file.size <= 0 || file.size > sourceModuleImportLimit) {
        throw const FormatException('請選取不超過 512 KiB 的 .js 檔');
      }
      final Uint8List bytes;
      if (file.bytes != null) {
        bytes = file.bytes!;
      } else if (file.path != null) {
        final input = File(file.path!);
        final length = await input.length();
        if (length <= 0 || length > sourceModuleImportLimit) {
          throw const FormatException('片源檔案大小無效');
        }
        bytes = await input.readAsBytes();
      } else {
        throw const FormatException('無法讀取所選檔案');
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
      if (_allowed) setState(() => _message = '已匯入，待相容性審查；未啟用播放');
    } on FormatException catch (error) {
      if (_allowed) setState(() => _message = error.message);
    } catch (_) {
      if (_allowed) setState(() => _message = '匯入失敗，請確認檔案存取權限');
    } finally {
      if (_allowed) await _load();
      else if (mounted) setState(() => _busy = false);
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
      appBar: AppBar(title: const Text('JavaScript 片源匯入')),
      body: !_allowed
          ? const Center(child: Text('需要已登入的管理員權限'))
          : ListView(
              padding: const EdgeInsets.all(20),
              children: [
                const Text('匯入 .js 檔案（最多 512 KiB）。僅保存原始檔及檢視版本資訊，不執行外部程式碼，也不取代現有片源。'),
                const SizedBox(height: 12),
                FilledButton.icon(
                  onPressed: _busy ? null : _import,
                  icon: const Icon(Icons.file_open_outlined),
                  label: const Text('選取 .js 檔案'),
                ),
                if (_busy) const LinearProgressIndicator(),
                if (_message != null) Padding(
                  padding: const EdgeInsets.symmetric(vertical: 12),
                  child: Text(_message!),
                ),
                if (_items.isEmpty) const Text('尚未匯入片源檔'),
                for (final item in _items)
                  Card(child: ListTile(
                    title: Text('${item.sourceId} / ${item.version}'),
                    subtitle: SelectableText(
                      '${item.interface}\n${item.size} bytes\nSHA-256: ${item.digest}\n待相容性審查・未啟用',
                    ),
                    trailing: IconButton(
                      tooltip: '刪除匯入檔',
                      onPressed: _busy ? null : () => _remove(item),
                      icon: const Icon(Icons.delete_outline),
                    ),
                  )),
              ],
            ),
    ),
  );
}
