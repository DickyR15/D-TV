import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'core_bridge.dart';
import 'local_store.dart';
import 'source_module_import.dart';
import 'hongguo_bundled_module.dart';
import 'hongguo_manifest_module.dart';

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
  bool? _bundled;
  String? _message;
  String? _localPath;
  String? _moduleStatus;
  HongguoManifestModule? _manifestModule;
  String? _manifestPath;
  String? _manifestStatus;

  bool get _allowed => mounted && !widget.store.locked &&
      widget.store.profile.admin && widget.store.profileEpoch == _epoch;

  Future<File> _moduleFile() async {
    final root = await getApplicationSupportDirectory();
    return File(p.join(root.path, 'D TV', 'imported-module-review',
        '$preferredHongguoModuleDigest.js'));
  }

  Future<Uint8List> _verifiedBytes() async {
    final module = await readPreferredHongguo();
    if (!_allowed || module == null) {
      throw const FormatException('指定紅果原始模組未封裝或無效');
    }
    return module.bytes;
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
      final manifestPath = await hongguoManifestDirectory();
      final manifestModule = await readHongguoManifestModule(onStatus: (status) {
        if (_allowed) setState(() => _manifestStatus = status);
      });
      if (!_allowed) return;
      setState(() {
        _manifestPath = manifestPath;
        _manifestModule = manifestModule;
      });
      final localPath = await preferredHongguoLocalPath();
      if (_allowed) setState(() => _localPath = localPath);
      final module = await readPreferredHongguo(onStatus: (status) {
        if (_allowed) setState(() => _moduleStatus = status);
      });
      if (module == null) throw const FormatException('模組尚未安裝');
      final item = ImportedSourceModule.inspect(module.bytes);
      if (!_allowed) return;
      await widget.store.refreshHongguoDefaultSelection();
      if (_allowed) setState(() { _item = item; _bundled = module.bundled; });
    } catch (_) {
      if (_allowed) setState(() { _item = null; _bundled = null; });
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _copyLocalPath() async {
    if (!_allowed || _busy || _localPath == null) return;
    await Clipboard.setData(ClipboardData(text: _localPath!));
    if (_allowed) setState(() => _message = '已複製本機指定模組完整路徑');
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
          : '已採用指定紅果 JS 公開播放驗證模式；原始檔未修改');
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
        final repo = NativeRepository()..access = widget.store;
        final home = await repo.verifyHongguoOfflineHome();
        if (!_allowed) return;
        await widget.store.setHongguoImportedHome(home);
      }
      if (_allowed) setState(() => _message = native ? '已還原紅果首頁分類' : '已採用紅果 JS 首頁分類');
    } catch (_) {
      if (_allowed) setState(() => _message = '紅果首頁分類設定失敗');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _verifyOffline() async {
    if (!_allowed || _busy) return;
    setState(() { _busy = true; _message = null; });
    try {
      final repo = NativeRepository()..access = widget.store;
      final home = await repo.verifyHongguoOfflineHome();
      if (_allowed) setState(() => _message =
          '模組載入及離線首頁驗證通過（${home.categories.length} 個分類）；未測試線上 API 或影片播放。');
    } catch (_) {
      if (_allowed) setState(() => _message =
          '離線驗證失敗，請確認指定模組已安裝；原生片源未變更。');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _verifyOfflinePlay() async {
    if (!_allowed || _busy) return;
    setState(() { _busy = true; _message = null; });
    try {
      final repo = NativeRepository()..access = widget.store;
      final code = await repo.verifyHongguoOfflinePlay();
      if (_allowed) setState(() => _message =
          'JS play() 已回傳符合介面的離線結果（$code）。此測試禁止網路且使用合成識別，不會取得或播放影片。');
    } catch (_) {
      if (_allowed) setState(() => _message =
          '離線 play() 介面驗證未通過；請檢視播放紀錄。未執行線上 API。');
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
      final installed = await readPreferredHongguo();
      if (!_allowed) return;
      setState(() { _item = item; _bundled = installed?.bundled; _message = '指定紅果模組已驗證；原始檔未改寫'; });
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
      final savedHome = widget.store.hongguoImportedHome?.digest == preferredHongguoModuleDigest;
      final autoHome = _item != null && widget.store.hongguoAutomaticHome;
      final home = savedHome || autoHome;
      return Scaffold(
        appBar: AppBar(title: const Text('紅果 JS 模組')),
        body: !_allowed ? const Center(child: Text('需要已登入的管理員權限')) : ListView(
          padding: const EdgeInsets.all(20),
          children: [
            const Text('僅保留內建紅果專用 JS 規格，不支援一般 JS 匯入或紅果帳號登入。其他片源使用原有解析。'),
            const SizedBox(height: 12),
            Text('新版紅果 1.0.9（manifest API 1）', style: Theme.of(context).textTheme.titleMedium),
            Text(_manifestModule != null
                ? '雙檔驗證通過：${_manifestModule!.bundled ? '安裝檔資源' : '本機檔案'}'
                : _manifestStatus == 'invalid' ? '雙檔不完整或 SHA-256 不符'
                : _manifestStatus == 'read_failed' ? '無法讀取新版模組'
                : '新版模組尚未安裝'),
            if (_manifestPath != null) ...[
              SelectableText(_manifestPath!),
              const Text('放置 main.js 與 manifest.json（保留原始檔名）。'),
              OutlinedButton.icon(onPressed: _busy ? null : () async {
                await Clipboard.setData(ClipboardData(text: _manifestPath!));
              }, icon: const Icon(Icons.copy), label: const Text('複製新版模組資料夾')),
            ],
            if (_manifestModule != null) ...[
              Text('manifest 功能：${_manifestModule!.capabilities.length} 項'),
              Text('排行榜：${_manifestModule!.boards.map((b) => b.name).join('、')}'),
            ],
            OutlinedButton.icon(onPressed: _busy ? null : _load,
              icon: const Icon(Icons.refresh), label: const Text('重新驗證新版雙檔')),
            const Text('目前僅驗證新版雙檔與 manifest 資料；尚未執行新版同步 host.* 或切換正式解析器。'),
            const Divider(),
            Text('舊版 CatPaw 模組', style: Theme.of(context).textTheme.titleMedium),
            Text(_item == null ? '指定免登入紅果模組尚未安裝' : '模組版本：${_item!.version}（免登入）'),
            if (_item != null) Text(_bundled == true ? '來源：安裝檔內建資源' : '來源：本機已驗證模組'),
            if (_localPath != null) ...[
              const SizedBox(height: 8),
              const Text('本機指定模組路徑（僅接受目前指定 SHA-256）：'),
              SelectableText(_localPath!),
              OutlinedButton.icon(onPressed: _busy ? null : _copyLocalPath,
                icon: const Icon(Icons.copy), label: const Text('複製 JS 放置路徑')),
              OutlinedButton.icon(onPressed: _busy ? null : _load,
                icon: const Icon(Icons.refresh), label: const Text('重新偵測本機模組')),
              const Text('放置已授權原始檔後重新啟動；若先前明確選擇原生，請手動選用指定模組。'),
            ],
            if (_moduleStatus != null) Text('模組檢查：${const {
              'verified_bundled': '內建檔案驗證通過',
              'verified_local': '本機檔案驗證通過',
              'file_missing': '找不到指定 JS 檔案',
              'identity_or_digest_mismatch': 'JS 版本或 SHA-256 不符',
              'size_invalid': 'JS 檔案超過大小限制',
              'format_invalid': 'JS 檔案格式無效',
              'not_regular_file': 'JS 路徑不是一般檔案',
              'read_failed': '無法讀取 JS 檔案',
              'storage_unavailable': '無法取得本機資料夾',
            }[_moduleStatus] ?? '尚未確認'}'),
            Text(selected ? '目前：紅果 JS 公開網頁播放驗證模式' : '目前：原生播放解析'),
            if (widget.store.hongguoPlaybackMode == 'native_explicit')
              const Text('先前已手動選擇原生模式；請按「使用指定紅果 JS」切換。'),
            const Text('App API 取流尚未接通；離線驗證通過不代表線上播放成功。'),
            Text(savedHome ? '首頁：已採用離線 JS 分類' : autoHome ? '首頁：自動驗證離線 JS 分類，失敗保留原生' : '首頁：原生分類'),
            const Text('線上分類、搜尋、詳情、推薦及系列劇：目前仍由原生片源處理。'),
            OutlinedButton.icon(onPressed: _busy || _item == null ? null : _verifyOffline,
              icon: const Icon(Icons.check_circle_outline), label: const Text('驗證模組及離線首頁')),
            OutlinedButton.icon(onPressed: _busy || _item == null ? null : _verifyOfflinePlay,
              icon: const Icon(Icons.code), label: const Text('驗證 JS 播放函式（離線）')),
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
