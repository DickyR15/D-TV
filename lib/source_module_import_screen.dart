import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'local_store.dart';
import 'hongguo_manifest_module.dart';
import 'core_bridge.dart';
import 'models.dart';
import 'ui_localization.dart';

class HongguoModuleScreen extends StatefulWidget {
  const HongguoModuleScreen({super.key, required this.store});
  final LocalStore store;
  @override
  State<HongguoModuleScreen> createState() => _HongguoModuleScreenState();
}

class _HongguoModuleScreenState extends State<HongguoModuleScreen> {
  late final int _epoch = widget.store.profileEpoch;
  bool _busy = false;
  HongguoManifestModule? _module;
  String? _directory;
  String? _status;
  String? _probeMessage;
  List<CatalogCategory>? _categories;

  bool get _allowed => mounted && !widget.store.locked &&
      widget.store.profile.admin && widget.store.profileEpoch == _epoch;

  @override
  void initState() {
    super.initState();
    _load();
  }
  Future<void> _load() async {
    if (!_allowed || _busy) return;
    setState(() {
      _busy = true; _module = null; _status = null;
      _categories = null; _probeMessage = null;
    });
    try {
      final directory = await hongguoManifestDirectory();
      final module = await readHongguoManifestModule(onStatus: (status) {
        if (_allowed) setState(() => _status = status);
      });
      if (_allowed) setState(() { _directory = directory; _module = module; });
    } catch (_) {
      if (_allowed) setState(() => _status = 'read_failed');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }
  Future<void> _probe() async {
    final module = _module;
    if (!_allowed || _busy || module == null) return;
    setState(() { _busy = true; _probeMessage = null; _categories = null; });
    try {
      final repo = NativeRepository()..access = widget.store;
      final rows = await repo.verifyHongguoManifestCategories(module);
      if (_allowed) setState(() {
        _categories = rows;
        _probeMessage = 'CommonJS categories(false) 已執行；僅取得離線基本分類，尚未驗證線上分類。';
      });
    } catch (_) {
      if (_allowed) setState(() => _probeMessage = '新版離線分類介面驗證未通過。');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: widget.store,
    builder: (context, _) => Scaffold(
      appBar: AppBar(title: const Text('紅果模組')),
      body: !_allowed ? const Center(child: Text('需要已登入的管理員權限')) : ListView(
        padding: const EdgeInsets.all(20),
        children: [
          Text('紅果 1.0.9（manifest API 1）',
              style: Theme.of(context).textTheme.titleMedium),
          const SizedBox(height: 8),
          Text(_module != null
              ? '雙檔驗證通過：${_module!.bundled ? '安裝檔資源' : '本機檔案'}'
              : _status == 'invalid' ? '雙檔不完整或 SHA-256 不符'
              : _status == 'read_failed' ? '無法讀取模組'
              : '模組尚未安裝'),
          if (_directory != null) ...[
            SelectableText(_directory!),
            const Text('放置 main.js 與 manifest.json，保留原始檔名。'),
            OutlinedButton.icon(onPressed: _busy ? null : () async {
              if (_allowed) await Clipboard.setData(ClipboardData(text: _directory!));
            }, icon: const Icon(Icons.copy), label: const Text('複製模組資料夾')),
          ],
          if (_module != null) ...[
            Text('功能：${_module!.capabilities.length} 項'),
            Text('排行榜：${_module!.boards.map((b) => b.name).join('、')}'),
          ],
          OutlinedButton.icon(onPressed: _busy ? null : _load,
            icon: const Icon(Icons.refresh), label: const Text('重新驗證模組')),
          OutlinedButton.icon(onPressed: _busy || _module == null ? null : _probe,
            icon: const Icon(Icons.code), label: const Text('驗證新版離線分類')),
          if (_busy) const LinearProgressIndicator(),
          if (_probeMessage != null) Text(_probeMessage!),
          if (_categories != null)
            Text(_categories!.map((c) => uiTraditional(c.name)).join('、')),
          const SizedBox(height: 12),
          const Text('目前線上功能：原生解析；新版線上宿主尚未接通。'),
        ],
      ),
    ),
  );
}
