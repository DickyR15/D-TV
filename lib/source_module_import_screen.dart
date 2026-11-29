import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'local_store.dart';
import 'core_bridge.dart';
import 'source_module_import.dart';
import 'hongguo_imported_home.dart';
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

  Future<void> _importOnlineHongguoCandidate() async {
    if (!_allowed || _busy || widget.activeDigest != null) return;
    setState(() { _busy = true; _message = null; });
    try {
      final repo = NativeRepository()..access = widget.store;
      final result = await repo.hongguoCandidateReview();
      if (!_allowed) return;
      if (result['purpose'] != 'review-only' || result['scriptBase64'] is! String) {
        throw const FormatException('紅果候選更新用途或格式無效');
      }
      final bytes = base64Decode(result['scriptBase64'] as String);
      final item = ImportedSourceModule.inspect(bytes);
      if (!item.targetsBuiltInHongguo || item.digest != result['sha256'] ||
          item.version != result['version']) {
        throw const FormatException('紅果候選版本或 SHA-256 不符');
      }
      await _saveBytes(bytes);
      if (_allowed) {
        final warning = result['updateWarning'] as String? ?? '';
        setState(() => _message = '已匯入完整原始 JS ${item.version}，未改寫任何內容。'
          '${isPreferredHongguoModule(item) ? "已採用指定原始 JS 作為內建紅果播放解析。" : "未自動啟用播放。"}'
          '${warning.isEmpty ? "" : "\\n線上檢查：$warning"}');
      }
    } on AppFailure catch (error) {
      if (_allowed) setState(() => _message = error.message);
    } on FormatException catch (error) {
      if (_allowed) setState(() => _message = error.message);
    } catch (_) {
      if (_allowed) setState(() => _message = '完整候選更新匯入失敗，保留原有版本');
    } finally {
      if (_allowed) await _load();
      else if (mounted) setState(() => _busy = false);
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
      await _saveBytes(bytes);
    } on FormatException catch (error) {
      if (_allowed) setState(() => _message = error.message);
    } catch (_) {
      if (_allowed) setState(() => _message = '匯入失敗，請確認檔案存取權限');
    } finally {
      if (_allowed) await _load();
      else if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _saveBytes(Uint8List bytes) async {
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
        if (_allowed && isPreferredHongguoModule(item)) {
          await widget.store.setHongguoImportedPlayback(item.digest);
          if (_allowed) setState(() => _message = '已採用指定原始 JS 作為內建紅果播放解析（本機），不提供紅果帳號登入。');
        } else if (_allowed) setState(() => _message = item.targetsBuiltInHongguo
            ? '此紅果替換候選已匯入；內建紅果尚未被取代'
            : '此版本已匯入');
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
      if (_allowed && isPreferredHongguoModule(item)) {
        await widget.store.setHongguoImportedPlayback(item.digest);
        if (_allowed) setState(() => _message = '已採用指定原始 JS 作為內建紅果播放解析（本機），不提供紅果帳號登入。');
        return;
      }
      if (_allowed) {
        DirectSourceManifest? parsed;
        try { parsed = DirectSourceManifest.parse(bytes); } on FormatException { /* Inert review file. */ }
        setState(() => _message = parsed == null
            ? (item.targetsBuiltInHongguo
                ? '紅果替換候選已匯入；尚未通過完整動態解析，內建紅果保持不變'
                : '已儲存原始 JS；可手動進行離線相容性測試')
            : '直接串流清單已匯入，請啟用或替換舊版本');
      }
  }

  Future<void> _paste() async {
    if (!_allowed || _busy) return;
    var input = '';
    final script = await showDialog<String>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('貼上 JS 片源原始碼'),
        content: SizedBox(
          width: 520,
          child: TextField(
            onChanged: (value) => input = value,
            maxLines: 8,
            autocorrect: false,
            enableSuggestions: false,
            decoration: const InputDecoration(hintText: 'module.exports = ...'),
          ),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context), child: const Text('取消')),
          FilledButton(onPressed: () => Navigator.pop(context, input), child: const Text('匯入')),
        ],
      ),
    );
    if (script == null || !_allowed) return;
    setState(() { _busy = true; _message = null; });
    try {
      await _saveBytes(Uint8List.fromList(utf8.encode(script)));
    } on FormatException catch (error) {
      if (_allowed) setState(() => _message = error.message);
    } catch (_) {
      if (_allowed) setState(() => _message = '匯入失敗');
    } finally {
      if (_allowed) await _load();
      else if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _previewScript(ImportedSourceModule item) async {
    if (!_allowed || _busy) return;
    var method = 'home';
    var argsText = '[]';
    var host = '';
    final desktop = Platform.isWindows || Platform.isMacOS;
    final accepted = await showDialog<bool>(
      context: context,
      builder: (context) => StatefulBuilder(builder: (context, update) => AlertDialog(
        title: const Text('JS 片源函式測試'),
        content: SingleChildScrollView(child: Column(mainAxisSize: MainAxisSize.min, children: [
          const Text('僅測試你信任且有權使用的腳本。不提供帳密、裝置簽章、解密或本機檔案介面。'),
          DropdownButton<String>(
            value: method,
            isExpanded: true,
            items: [for (final name in ['home','category','detail','search','play'])
              DropdownMenuItem(value: name, child: Text(name))],
            onChanged: (value) { if (value != null) update(() => method = value); },
          ),
          TextField(onChanged: (value) => argsText = value,
            decoration: const InputDecoration(labelText: '函式參數 JSON 陣列', hintText: '[]')),
          if (desktop) TextField(onChanged: (value) => host = value.trim().toLowerCase(),
            autocorrect: false, decoration: const InputDecoration(labelText: '核准公開 HTTPS 主機（選填）', hintText: 'example.com')),
          Text(desktop ? '留空即離線。核准主機只允許 GET，不傳入標頭、Cookie 或帳密，不跟隨重新導向。'
            : '行動平台目前使用獨立程序離線執行。'),
        ])),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context, false), child: const Text('取消')),
          FilledButton(onPressed: () => Navigator.pop(context, true), child: const Text('執行測試')),
        ],
      )),
    );
    if (accepted != true || !_allowed) return;
    setState(() { _busy = true; _message = null; });
    try {
      final dir = await _directory();
      final file = File(p.join(dir.path, '${item.digest}.js'));
      if (!_allowed || await FileSystemEntity.type(file.path, followLinks: false) != FileSystemEntityType.file ||
          await file.length() > sourceModuleImportLimit) {
        throw const FormatException('片源檔不存在或大小不符');
      }
      final bytes = await file.readAsBytes();
      if (!_allowed || ImportedSourceModule.inspect(bytes).digest != item.digest) {
        throw const FormatException('片源檔完整性不符');
      }
      final repo = NativeRepository()..access = widget.store;
      final args = jsonDecode(argsText.isEmpty ? '[]' : argsText);
      if (args is! List || args.length > 4) throw const FormatException('參數必須是最多四項的 JSON 陣列');
      final result = await repo.customSourceInvoke(utf8.decode(bytes), method,
          List<dynamic>.from(args), allowedHost: desktop ? host : '');
      if (!_allowed) return;
      final raw = result['json'];
      if (raw is! String) throw const FormatException('JS 回傳格式無效');
      final converted = Uint8List.fromList(utf8.encode('module.exports = $raw;'));
      DirectSourceManifest? manifest;
      try { manifest = DirectSourceManifest.parse(converted); } on FormatException { /* Not a direct manifest. */ }
      if (manifest != null) {
        await _saveBytes(converted);
        if (_allowed && _message == '直接串流清單已匯入，請啟用或替換舊版本') {
          setState(() => _message = 'JS 離線執行成功；已產生直接串流清單，請手動啟用。');
        }
      } else {
        final summary = raw.length > 1200 ? '${raw.substring(0, 1200)}…' : raw;
        if (_allowed) setState(() => _message = '$method() 執行成功。此輸出不是 D-TV 直接串流清單，尚未替換內建解析器。\n$summary');
      }
    } on FormatException catch (error) {
      if (_allowed) setState(() => _message = error.message);
    } catch (_) {
      if (_allowed) setState(() => _message = 'JS 執行失敗：請確認函式、參數、回傳 JSON 與宿主介面是否相容。');
    } finally {
      if (_allowed) await _load();
      else if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _selectHongguoPlayback(ImportedSourceModule item) async {
    if (!_allowed || _busy || !item.targetsBuiltInHongguo) return;
    final selected = widget.store.hongguoImportedPlaybackDigest == item.digest;
    if (!selected) {
      final accepted = await showDialog<bool>(
        context: context,
        builder: (context) => AlertDialog(
          title: const Text('改用匯入 JS 播放（實驗）？'),
          content: Text('版本：${item.version}。原始 JS 將優先處理內建紅果的線上播放。'
            '目前公開資料橋接尚未完整相容 App API，實際取流可能失敗；不提供紅果 QR Code 或帳號登入入口。'
            '失敗時不自動切回原生解析，可在此手動還原。'),
          actions: [
            TextButton(onPressed: () => Navigator.pop(context, false), child: const Text('取消')),
            FilledButton(onPressed: () => Navigator.pop(context, true), child: const Text('切換')),
          ],
        ),
      );
      if (accepted != true || !_allowed || _busy) return;
    }
    setState(() { _busy = true; _message = null; });
    try {
      if (!selected) {
        final dir = await _directory();
        final file = File(p.join(dir.path, '${item.digest}.js'));
        if (await FileSystemEntity.type(file.path, followLinks: false) != FileSystemEntityType.file ||
            await file.length() > sourceModuleImportLimit ||
            ImportedSourceModule.inspect(await file.readAsBytes()).digest != item.digest) {
          throw const FormatException('紅果原始檔完整性不符');
        }
      }
      if (!_allowed) return;
      await widget.store.setHongguoImportedPlayback(selected ? '' : item.digest);
      if (_allowed) setState(() => _message = selected
          ? '已還原內建紅果原生播放解析'
          : '已切換內建紅果 JS 播放解析，原始檔未改寫。請重新開啟播放頁面測試。');
    } on FormatException catch (error) {
      if (_allowed) setState(() => _message = error.message);
    } catch (_) {
      if (_allowed) setState(() => _message = '紅果播放模組切換失敗');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _selectHongguoHome(ImportedSourceModule item) async {
    if (!_allowed || _busy || !item.targetsBuiltInHongguo) return;
    final selected = widget.store.hongguoImportedHome?.digest == item.digest;
    setState(() { _busy = true; _message = null; });
    try {
      if (selected) {
        await widget.store.setHongguoImportedHome(null);
        if (_allowed) setState(() => _message = '已還原內建紅果首頁分類');
        return;
      }
      final dir = await _directory();
      final file = File(p.join(dir.path, '${item.digest}.js'));
      if (!_allowed || await FileSystemEntity.type(file.path, followLinks: false) != FileSystemEntityType.file ||
          await file.length() > sourceModuleImportLimit) {
        throw const FormatException('片源檔不存在或大小不符');
      }
      final bytes = await file.readAsBytes();
      if (!_allowed || ImportedSourceModule.inspect(bytes).digest != item.digest) {
        throw const FormatException('片源檔完整性不符');
      }
      final repo = NativeRepository()..access = widget.store;
      // No network; source is unchanged. Explicitly select home(false).
      final result = await repo.customSourceInvoke(utf8.decode(bytes), 'home', [false]);
      if (!_allowed) return;
      final raw = result['json'];
      if (raw is! String) throw const FormatException('紅果首頁結果無效');
      final home = HongguoImportedHome.fromHome(item.digest, item.version, raw);
      await widget.store.setHongguoImportedHome(home);
      if (_allowed) setState(() => _message = '已採用原始 JS 首頁分類；重新進入紅果即可查看。目錄、詳情及播放仍使用原有解析器。');
    } on FormatException catch (error) {
      if (_allowed) setState(() => _message = error.message);
    } catch (_) {
      if (_allowed) setState(() => _message = '紅果首頁相容性檢測失敗，未變更原有設定');
    } finally {
      if (mounted) setState(() => _busy = false);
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
      if (widget.store.hongguoImportedPlaybackDigest == item.digest) {
        await widget.store.setHongguoImportedPlayback('');
      }
      if (widget.store.hongguoImportedHome?.digest == item.digest) {
        await widget.store.setHongguoImportedHome(null);
      }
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
                const Text('匯入 .js 檔案或貼上原始碼（最多 512 KiB）。紅果 JS（id: hongguo）是內建紅果的替換候選，不會新增重複紅果入口；完整動態解析尚未相容前保留內建紅果。直接串流清單可手動啟用。'),
                const SizedBox(height: 12),
                FilledButton.icon(
                  onPressed: _busy ? null : _import,
                  icon: const Icon(Icons.file_open_outlined),
                  label: const Text('選取 .js 檔案'),
                ),
                OutlinedButton.icon(
                  onPressed: _busy ? null : _importOnlineHongguoCandidate,
                  icon: const Icon(Icons.cloud_download_outlined),
                  label: const Text('檢查並匯入紅果完整 JS 候選更新'),
                ),
                OutlinedButton.icon(
                  onPressed: _busy ? null : _paste,
                  icon: const Icon(Icons.content_paste),
                  label: const Text('貼上 JS 原始碼'),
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
                        ? (item.targetsBuiltInHongguo
                            ? '紅果（替換候選） / ${item.version}'
                            : '${item.sourceId} / ${item.version}')
                        : '${_direct[item.digest]!.id} / ${_direct[item.digest]!.version}'),
                    subtitle: SelectableText(
                      '${item.interface}\n${item.size} bytes\nSHA-256: ${item.digest}\n'
                      '${widget.store.hongguoImportedPlaybackDigest == item.digest ? "已選用 JS 優先播放（實驗）\\n" : ""}'
                      '靜態依賴提示：${item.hostHints.isEmpty ? '未辨識' : item.hostHints.join('、')}\n'
                      '${_direct[item.digest] == null ? (item.targetsBuiltInHongguo ? (widget.store.hongguoImportedHome?.digest == item.digest ? '已採用 JS 首頁分類' : '可採用離線首頁分類') : '可手動離線測試・未啟用') : widget.store.activeDirectSources[_direct[item.digest]!.id] == item.digest ? '直接串流清單・已啟用' : '直接串流清單・已停用'}',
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
                        if (widget.activeDigest == null && item.targetsBuiltInHongguo && !_direct.containsKey(item.digest))
                          IconButton(
                            tooltip: widget.store.hongguoImportedPlaybackDigest == item.digest ? '還原原生播放解析' : '使用此 JS 播放（實驗）',
                            onPressed: _busy ? null : () => _selectHongguoPlayback(item),
                            icon: Icon(widget.store.hongguoImportedPlaybackDigest == item.digest ? Icons.play_circle_filled : Icons.play_circle_outline),
                          ),
                        if (widget.activeDigest == null && item.targetsBuiltInHongguo && !_direct.containsKey(item.digest))
                          IconButton(
                            tooltip: widget.store.hongguoImportedHome?.digest == item.digest ? '還原內建首頁分類' : '採用此 JS 首頁分類（離線）',
                            onPressed: _busy ? null : () => _selectHongguoHome(item),
                            icon: Icon(widget.store.hongguoImportedHome?.digest == item.digest ? Icons.check_circle : Icons.swap_horiz),
                          ),
                        if (widget.activeDigest == null && !_direct.containsKey(item.digest))
                          IconButton(
                            tooltip: '測試 JS 片源函式',
                            onPressed: _busy ? null : () => _previewScript(item),
                            icon: const Icon(Icons.science_outlined),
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
