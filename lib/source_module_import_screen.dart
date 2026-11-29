import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'core_bridge.dart';
import 'local_store.dart';
import 'source_module_import.dart';
import 'hongguo_imported_home.dart';

/// Only the requested built-in Hongguo module is managed here.
/// No general-purpose JS import, paste, arbitrary invocation or direct sources.
class HongguoModuleScreen extends StatefulWidget {
  const HongguoModuleScreen({super.key, required this.store});
  final LocalStore store;

  @override
  State<HongguoModuleScreen> createState() => _HongguoModuleScreenState();
}

class _HongguoModuleScreenState extends State<HongguoModuleScreen> {
  late final int _epoch = widget.store.profileEpoch;
  bool _busy = false;
  ImportedSourceModule? _item;
  String? _message;

  bool get _allowed => mounted && !widget.store.locked &&
      widget.store.profile.admin && widget.store.profileEpoch == _epoch;

  Future<File> _moduleFile() async {
    final root = await getApplicationSupportDirectory();
    return File(p.join(root.path, 'D TV', 'imported-module-review',
        '$preferredHongguoModuleDigest.js'));
  }

  Future<Uint8List> _verifiedBytes() async {
    final file = await _moduleFile();
    if (!_allowed ||
        await FileSystemEntity.type(file.path, followLinks: false) != FileSystemEntityType.file ||
        await file.length() > sourceModuleImportLimit) {
      throw const FormatException('指定紅果原始模組尚未安裝');
    }
    final bytes = await file.readAsBytes();
    if (!isPreferredHongguoModule(ImportedSourceModule.inspect(bytes))) {
      throw const FormatException('指定紅果模組 SHA-256 不符');
    }
    return bytes;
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
      final bytes = await _verifiedBytes();
      if (_allowed) setState(() => _item = ImportedSourceModule.inspect(bytes));
    } catch (_) {
      if (_allowed) setState(() => _item = null);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _select(bool native) async {
    if (!_allowed || _busy) return;
    setState(() { _busy = true; _message = null; });
    try {
      if (!native) await _verifiedBytes();
      if (!_allowed) return;
      await widget.store.setHongguoImportedPlayback(native ? '' : preferredHongguoModuleDigest);
      if (_allowed) setState(() => _message = native
          ? '已還原內建紅果原生播放解析'
          : '已採用指定紅果 JS；原始檔未修改');
    } catch (_) {
      if (_allowed) setState(() => _message = '紅果模組切換失敗，請檢查本機模組');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _home(bool native) async {
    if (!_allowed || _busy) return;
    setState(() { _busy = true; _message = null; });
    try {
      if (native) {
        await widget.store.setHongguoImportedHome(null);
      } else {
        final bytes = await _verifiedBytes();
        final item = ImportedSourceModule.inspect(bytes);
        if (!_allowed) return;
        final repo = NativeRepository()..access = widget.store;
        final result = await repo.customSourceInvoke(utf8.decode(bytes), 'home', [false]);
        if (!_allowed) return;
        final raw = result['json'];
        if (raw is! String) throw const FormatException('紅果首頁結果無效');
        await widget.store.setHongguoImportedHome(
            HongguoImportedHome.fromHome(item.digest, item.version, raw));
      }
      if (_allowed) setState(() => _message = native ? '已還原紅果首頁分類' : '已採用紅果 JS 首頁分類');
    } catch (_) {
      if (_allowed) setState(() => _message = '紅果首頁分類設定失敗');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  // The existing signed candidate channel is retained, but only the exact
  // configured Hongguo source can be installed; never arbitrary JavaScript.
  Future<void> _checkUpdate() async {
    if (!_allowed || _busy) return;
    setState(() { _busy = true; _message = null; });
    try {
      final repo = NativeRepository()..access = widget.store;
      final result = await repo.hongguoCandidateReview();
      if (!_allowed) return;
      if (result['purpose'] != 'review-only' || result['scriptBase64'] is! String) {
        throw const FormatException('紅果專用候選更新格式無效');
      }
      final bytes = base64Decode(result['scriptBase64'] as String);
      final item = ImportedSourceModule.inspect(bytes);
      if (!isPreferredHongguoModule(item) || item.digest != result['sha256'] ||
          item.version != result['version']) {
        throw const FormatException('更新不是目前指定的紅果原始模組');
      }
      final target = await _moduleFile();
      if (!_allowed) return;
      await target.parent.create(recursive: true);
      final type = await FileSystemEntity.type(target.path, followLinks: false);
      if (type == FileSystemEntityType.notFound) {
        final temp = await target.parent.createTemp('hongguo-pending-');
        try {
          final file = File(p.join(temp.path, 'module'));
          await file.writeAsBytes(bytes, flush: true);
          if (!_allowed) return;
          await file.rename(target.path);
        } finally {
          await temp.delete(recursive: true);
        }
      } else {
        await _verifiedBytes();
      }
      if (!_allowed) return;
      setState(() { _item = item; _message = '指定紅果模組已驗證；原始檔未改寫'; });
    } on AppFailure catch (error) {
      if (_allowed) setState(() => _message = error.message);
    } on FormatException catch (error) {
      if (_allowed) setState(() => _message = error.message);
    } catch (_) {
      if (_allowed) setState(() => _message = '紅果模組更新檢查失敗，保留本機版本');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: widget.store,
    builder: (context, _) {
      final selected = widget.store.hongguoImportedPlaybackDigest == preferredHongguoModuleDigest;
      final home = widget.store.hongguoImportedHome?.digest == preferredHongguoModuleDigest;
      return Scaffold(
        appBar: AppBar(title: const Text('紅果 JS 模組')),
        body: !_allowed ? const Center(child: Text('需要已登入的管理員權限')) : ListView(
          padding: const EdgeInsets.all(20),
          children: [
            const Text('僅保留內建紅果專用 JS 規格，不支援一般 JS 匯入或紅果帳號登入。其他片源使用原有解析。'),
            const SizedBox(height: 12),
            Text(_item == null ? '指定原始模組尚未安裝' : '模組版本：${_item!.version}'),
            Text(selected ? '目前：紅果專用 JS 播放（相容性驗證中）' : '目前：原生播放解析'),
            const SizedBox(height: 12),
            FilledButton(onPressed: _busy || _item == null || selected ? null : () => _select(false),
              child: const Text('使用指定紅果 JS')),
            OutlinedButton(onPressed: _busy || !selected ? null : () => _select(true),
              child: const Text('還原原生播放解析')),
            OutlinedButton(onPressed: _busy || (_item == null && !home) ? null : () => _home(home),
              child: Text(home ? '還原紅果首頁分類' : '採用紅果 JS 首頁分類')),
            OutlinedButton.icon(onPressed: _busy ? null : _checkUpdate,
              icon: const Icon(Icons.refresh), label: const Text('檢查紅果專用模組更新')),
            if (_busy) const LinearProgressIndicator(),
            if (_message != null) Padding(padding: const EdgeInsets.only(top: 12), child: Text(_message!)),
          ],
        ),
      );
    },
  );
}
