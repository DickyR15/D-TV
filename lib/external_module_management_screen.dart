import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'core_bridge.dart';
import 'app_build.dart';
import 'external_module_capability_review.dart';
import 'local_store.dart';
import 'source_module_import.dart';

class ExternalModuleManagementScreen extends StatefulWidget {
  const ExternalModuleManagementScreen({
    super.key,
    required this.store,
    this.repository,
  });
  final LocalStore store;
  final AppRepository? repository;

  @override
  State<ExternalModuleManagementScreen> createState() =>
      _ExternalModuleManagementScreenState();
}

class _ExternalModuleManagementScreenState
    extends State<ExternalModuleManagementScreen> {
  late final int _epoch;
  bool _busy = false;
  String _message = '';
  List<ImportedSourceModule> _items = [];
  ExternalModuleCapabilityReviews get _reviews =>
      ExternalModuleCapabilityReviews(widget.store.preferences);

  bool get _allowed => mounted && !widget.store.locked &&
      widget.store.profile.admin && widget.store.profileEpoch == _epoch;

  @override
  void initState() {
    super.initState();
    _epoch = widget.store.profileEpoch;
    _run(_refresh);
  }

  Future<Directory> _directory() async {
    final root = await getApplicationSupportDirectory();
    final directory = Directory(p.join(root.path, 'D TV', 'modules', 'external'));
    final kind = FileSystemEntity.typeSync(directory.path, followLinks: false);
    if (kind != FileSystemEntityType.notFound && kind != FileSystemEntityType.directory) {
      throw const FormatException('外部模組目錄無效');
    }
    return directory;
  }

  Future<void> _run(Future<void> Function() action) async {
    if (!_allowed || _busy) return;
    setState(() { _busy = true; _message = ''; });
    try {
      await action();
    } on FormatException catch (error) {
      if (_allowed) setState(() => _message = error.message);
    } catch (_) {
      if (_allowed) setState(() => _message = '操作失敗，請確認檔案及裝置權限');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _refresh() async {
    final dir = await _directory();
    if (!_allowed) return;
    final items = <ImportedSourceModule>[];
    if (await dir.exists()) {
      await for (final entity in dir.list(followLinks: false)) {
        if (!_allowed) return;
        if (entity is! File || !RegExp(r'^[0-9a-f]{64}\.js$').hasMatch(p.basename(entity.path))) continue;
        try {
          if (await entity.length() > sourceModuleImportLimit) continue;
          final item = ImportedSourceModule.inspect(await entity.readAsBytes());
          if (!item.targetsBuiltInHongguo && p.basename(entity.path) == '${item.digest}.js') {
            items.add(item);
          }
        } catch (_) {
          // Invalid or modified files are not displayed as valid imports.
        }
      }
    }
    items.sort((a, b) => a.sourceId.compareTo(b.sourceId));
    if (_allowed) setState(() => _items = items);
  }

  Future<void> _import({ImportedSourceModule? replacing}) async {
    final selected = await FilePicker.pickFile(
      dialogTitle: replacing == null ? '匯入外部 JS 模組' : '選擇模組更新檔',
      type: FileType.custom, allowedExtensions: ['js'],
    );
    if (selected == null || !_allowed) return;
    final size = await selected.length();
    if (size == null || size <= 0 || size > sourceModuleImportLimit) {
      throw const FormatException('片源檔案大小無效');
    }
    final bytes = await selected.readAsBytes();
    if (!_allowed) return;
    if (bytes.length != size) throw const FormatException('檔案讀取不完整');
    await _saveImport(bytes, replacing: replacing);
  }

  Future<void> _saveImport(Uint8List bytes, {ImportedSourceModule? replacing}) async {
    if (!_allowed) return;
    final item = ImportedSourceModule.inspect(bytes);
    if (item.targetsBuiltInHongguo) {
      throw const FormatException('內建紅果由 D-TV 自動更新，不接受手動替換');
    }
    if (replacing != null) {
      validateExternalModuleUpdate(replacing, item);
      final confirmed = await showDialog<bool>(
        context: context,
        builder: (context) => AlertDialog(
          title: const Text('更新外部模組'),
          content: Text('${item.sourceId}：${replacing.version} → ${item.version}\\n'
              '更新後仍未啟用，需重新進行離線測試。'),
          actions: [
            TextButton(onPressed: () => Navigator.pop(context, false), child: const Text('取消')),
            TextButton(onPressed: () => Navigator.pop(context, true), child: const Text('更新')),
          ],
        ),
      );
      if (confirmed != true || !_allowed) return;
    }
    final dir = await _directory();
    if (!_allowed) return;
    dir.createSync(recursive: true);
    final target = File(p.join(dir.path, '${item.digest}.js'));
    final previous = replacing == null ? null : File(p.join(dir.path, '${replacing.digest}.js'));
    if (previous != null) {
      if (FileSystemEntity.typeSync(previous.path, followLinks: false) != FileSystemEntityType.file ||
          previous.lengthSync() > sourceModuleImportLimit ||
          ImportedSourceModule.inspect(previous.readAsBytesSync()).digest != replacing!.digest) {
        throw const FormatException('原模組已變更，請重新整理後再更新');
      }
    }
    if (FileSystemEntity.typeSync(target.path, followLinks: false) != FileSystemEntityType.notFound) {
      throw const FormatException('此模組已存在，未覆寫');
    }
    // A new import must not recover an orphaned review from an older install.
    await _reviews.clear(item.digest);
    if (!_allowed) return;
    if (replacing != null) {
      await _reviews.clear(replacing.digest);
      if (!_allowed) return;
    }
    target.createSync(exclusive: true);
    try {
      target.writeAsBytesSync(bytes, flush: true);
      if (ImportedSourceModule.inspect(target.readAsBytesSync()).digest != item.digest) {
        throw const FormatException('模組寫入驗證失敗');
      }
    } catch (_) {
      try { target.deleteSync(); } catch (_) {}
      rethrow;
    }
    var previousRetained = false;
    if (previous != null) {
      try { previous.deleteSync(); } catch (_) { previousRetained = true; }
    }
    await _refresh();
    if (_allowed) setState(() => _message = previousRetained
        ? '新模組已保存，原模組未能刪除，兩者均未啟用'
        : replacing == null ? '已匯入外部模組，尚未啟用或執行'
        : '已更新外部模組，尚未啟用，請重新離線測試');
  }

  // Original synthetic catalog, bundled with the app. No provider code,
  // remote URL, credentials, or playback tokens are present.
  static const _fixtureScript = r'''
module.exports = {
  home: () => ({class: [{type_id:"fixture",type_name:"測試分類"}]}),
  homeVod: () => ({list:[{vod_id:"demo",vod_name:"D-TV 測試短劇"}]}),
  category: (id) => ({list:id === "fixture" ?
    [{vod_id:"demo",vod_name:"D-TV 測試短劇"}] : []}),
  search: (key) => ({list:String(key).toLowerCase().includes("demo") ?
    [{vod_id:"demo",vod_name:"D-TV 測試短劇"}] : []}),
  detail: (id) => ({list:id === "demo" ?
    [{vod_id:"demo",vod_name:"D-TV 測試短劇"}] : []})
};
''';

  Future<void> _browseFixture() async {
    final repository = widget.repository;
    if (!_allowed || repository is! NativeRepository) return;
    // The existing repository routes to the platform-specific isolated
    // worker. Never pass a network host or a media authorization grant.
    final results = <String, List<ExternalModulePreviewItem>>{};
    final stages = <String, String>{
      'home': '首頁分類',
      'homeVod': '首頁推薦',
      'category': '分類清單',
      'search': '搜尋',
      'detail': '詳情',
    };
    for (final method in stages.keys) {
      if (!_allowed) return;
      final input = method == 'category' ? 'fixture' :
          (method == 'search' || method == 'detail') ? 'demo' : '';
      final reply = await repository.customSourceInvoke(
        _fixtureScript, method, externalModulePreviewArgs(method, input),
      );
      if (!_allowed) return;
      final items = externalModulePreviewItems(reply, method);
      final expectedId = method == 'home' ? 'fixture' : 'demo';
      if (items.length != 1 || items.single.id != expectedId) {
        throw FormatException('${stages[method]}測試結果不符');
      }
      results[method] = items;
    }
    if (!_allowed) return;
    setState(() => _message = '內建測試片源：5 項離線介接驗證通過');
    await showDialog<void>(
      context: context,
      builder: (context) => AnimatedBuilder(
        animation: widget.store,
        builder: (context, _) => AlertDialog(
          title: const Text('內建測試片源'),
          content: !_allowed ? const Text('使用者已切換') :
            SizedBox(width: 420, child: SingleChildScrollView(child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                const Text('使用自製離線資料及現有隔離工作程序；未連線、未啟用主首頁或播放。'),
                for (final entry in stages.entries)
                  ListTile(
                    leading: const Icon(Icons.check_circle_outline),
                    title: Text(entry.value),
                    subtitle: Text(results[entry.key]!.single.name),
                  ),
              ],
            ))),
          actions: [
            TextButton(onPressed: () => Navigator.pop(context), child: const Text('關閉')),
          ],
        ),
      ),
    );
  }

  Future<void> _testOffline(ImportedSourceModule item) async {
    final repository = widget.repository;
    if (repository is! NativeRepository) {
      throw const FormatException('目前環境不支援隔離 JS 工作程序');
    }
    var method = 'home';
    var input = '';
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => StatefulBuilder(
        builder: (context, setDialogState) => AlertDialog(
          title: const Text('離線測試外部模組'),
          content: SingleChildScrollView(child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              const Text('在隔離工作程序測試信任的腳本，不核准網路、不開啟影片。'),
              DropdownButton<String>(
                value: method,
                isExpanded: true,
                items: const [
                  DropdownMenuItem(value: 'home', child: Text('首頁分類')),
                  DropdownMenuItem(value: 'homeVod', child: Text('首頁推薦')),
                  DropdownMenuItem(value: 'category', child: Text('分類清單（第 1 頁）')),
                  DropdownMenuItem(value: 'search', child: Text('搜尋（第 1 頁）')),
                  DropdownMenuItem(value: 'detail', child: Text('影片詳情')),
                ],
                onChanged: (value) {
                  if (value != null) setDialogState(() { method = value; input = ''; });
                },
              ),
              if (method != 'home' && method != 'homeVod')
                TextField(
                  key: ValueKey(method),
                  maxLength: 256,
                  decoration: InputDecoration(labelText: method == 'search' ? '關鍵字' :
                      method == 'category' ? '分類識別' : '影片識別'),
                  onChanged: (value) => input = value,
                ),
            ],
          )),
          actions: [
            TextButton(onPressed: () => Navigator.pop(context, false), child: const Text('取消')),
            TextButton(onPressed: () => Navigator.pop(context, true), child: const Text('測試')),
          ],
        ),
      ),
    );
    if (confirmed != true || !_allowed) return;
    final args = externalModulePreviewArgs(method, input);
    final dir = await _directory();
    if (!_allowed) return;
    final file = File(p.join(dir.path, '${item.digest}.js'));
    if (FileSystemEntity.typeSync(file.path, followLinks: false) != FileSystemEntityType.file ||
        await file.length() > sourceModuleImportLimit) {
      throw const FormatException('模組檔案不存在或格式無效');
    }
    final bytes = await file.readAsBytes();
    final checked = ImportedSourceModule.inspect(bytes);
    if (!_allowed) return;
    if (checked.digest != item.digest || checked.targetsBuiltInHongguo) {
      throw const FormatException('模組內容已變更或不支援');
    }
    // Desktop native core reads and verifies the installed file itself,
    // rather than trusting script bytes supplied by Dart. Mobile keeps its
    // existing isolated offline worker until its native path is integrated.
    final review = _reviews.state(item.digest);
    final reply = Platform.isAndroid || Platform.isIOS
        ? await repository.customSourceInvoke(utf8.decode(bytes), method, args)
        : await repository.customSourceVerifiedPreview(
            item.digest, method, args, review.requested,
            confirmed: review.confirmed,
            requestedDomains: review.requestedDomains,
            mediaAuthConfirmed: review.mediaAuthConfirmed,
          );
    if (!_allowed) return;
    if (!Platform.isAndroid && !Platform.isIOS) {
      final granted = reply['grantedCapabilities'];
      if (reply['digest'] != item.digest ||
          reply['capabilityStatus'] != 'review_only' ||
          granted is! List || granted.isNotEmpty) {
        throw const FormatException('原生離線預覽驗證狀態不符');
      }
    }
    final items = externalModulePreviewItems(reply, method);
    setState(() => _message = '離線測試通過：${items.length} 筆，尚未啟用片源');
    await showDialog<void>(
      context: context,
      builder: (context) => AnimatedBuilder(
        animation: widget.store,
        builder: (context, _) => AlertDialog(
          title: const Text('離線預覽結果'),
          content: !_allowed ? const Text('使用者已切換') : SizedBox(
            width: 420,
            height: 320,
            child: items.isEmpty ? const Center(child: Text('沒有回傳資料')) : ListView.builder(
              itemCount: items.length,
              itemBuilder: (context, index) => ListTile(
                title: Text(items[index].name),
                subtitle: SelectableText(items[index].id),
              ),
            ),
          ),
          actions: [TextButton(onPressed: () => Navigator.pop(context), child: const Text('關閉'))],
        ),
      ),
    );
  }

  Future<void> _editCapabilityReview(ImportedSourceModule item) async {
    final requested = _reviews.read(item.digest).toSet();
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => StatefulBuilder(
        builder: (context, setDialogState) => AlertDialog(
          title: const Text('外部模組權限申請'),
          content: SingleChildScrollView(child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              const Text('僅記錄待審查的權限，不會授予網路、媒體或播放能力。'
                  '每個腳本版本需獨立審查。'),
              SelectableText(item.digest),
              for (final capability in ExternalModuleCapabilityReviews.capabilities)
                CheckboxListTile(
                  title: Text(switch (capability) {
                    'network' => '網路存取（network）',
                    'media' => '媒體來源（media）',
                    _ => '播放（playback）',
                  }),
                  value: requested.contains(capability),
                  onChanged: (checked) => setDialogState(() {
                    if (checked == true) {
                      requested.add(capability);
                    } else {
                      requested.remove(capability);
                    }
                  }),
                ),
            ],
          )),
          actions: [
            TextButton(onPressed: () => Navigator.pop(context, false),
                child: const Text('取消')),
            TextButton(onPressed: () => Navigator.pop(context, true),
                child: const Text('儲存申請')),
          ],
        ),
      ),
    );
    if (confirmed != true || !_allowed) return;
    final dir = await _directory();
    if (!_allowed) return;
    final file = File(p.join(dir.path, '${item.digest}.js'));
    if (FileSystemEntity.typeSync(file.path, followLinks: false) != FileSystemEntityType.file ||
        file.lengthSync() > sourceModuleImportLimit ||
        ImportedSourceModule.inspect(file.readAsBytesSync()).digest != item.digest) {
      throw const FormatException('模組內容已變更，請重新整理');
    }
    if (!_allowed) return;
    await _reviews.save(item.digest, requested);
    if (!_allowed) return;
    setState(() => _message = requested.isEmpty
        ? '已撤銷權限申請；仍為離線預覽'
        : '已儲存待審查權限；尚未啟用');
    if (requested.isEmpty) return;
    var domainInput = '';
    var mediaAuthConfirmed = false;
    final accepted = await showDialog<bool>(
      context: context,
      builder: (context) => StatefulBuilder(
        builder: (context, setDialogState) => AlertDialog(
        title: const Text('確認本機插件權限申請'),
        content: SingleChildScrollView(child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text('僅確認你信任此版本並願意提出下列權限申請。'
                '此確認不會授予網路或媒體存取權，也不會開啟播放。'),
            Text(requested.join('、')),
            SelectableText(item.digest),
            TextField(
              maxLength: 4096,
              decoration: const InputDecoration(
                labelText: '申請連線網域（逗號分隔）',
                hintText: 'example.com, media.example.org',
              ),
              onChanged: (value) => setDialogState(() => domainInput = value),
            ),
            CheckboxListTile(
              contentPadding: EdgeInsets.zero,
              title: const Text('本人已確認此外部模組的片源具備合法存取權限，並自行承擔使用責任。'),
              value: mediaAuthConfirmed,
              onChanged: (value) => setDialogState(() => mediaAuthConfirmed = value == true),
            ),
          ],
        )),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context, false),
              child: const Text('保留待審查')),
          TextButton(
              onPressed: domainInput.trim().isEmpty || !mediaAuthConfirmed
                  ? null : () => Navigator.pop(context, true),
              child: const Text('確認申請')),
        ],
      )),
    );
    if (accepted != true || !_allowed) return;
    if (FileSystemEntity.typeSync(file.path, followLinks: false) != FileSystemEntityType.file ||
        file.lengthSync() > sourceModuleImportLimit ||
        ImportedSourceModule.inspect(file.readAsBytesSync()).digest != item.digest) {
      await _reviews.clear(item.digest);
      throw const FormatException('模組內容已變更，已撤銷權限申請');
    }
    if (!_allowed) return;
    await _reviews.confirmReview(item.digest, requested,
        domains: domainInput, mediaAuthConfirmed: mediaAuthConfirmed);
    if (_allowed) setState(() => _message = '已確認本機權限申請；尚未核發執行權限');
  }

  Future<void> _privateCache({bool refresh = false}) async {
    final repository = widget.repository;
    if (repository is! NativeRepository || !_allowed) return;
    String? token;
    var remember = false;
    if (refresh) {
      final controller = TextEditingController();
      try {
        final accepted = await showDialog<bool>(
          context: context,
          builder: (context) => StatefulBuilder(
            builder: (context, setDialogState) => AlertDialog(
              title: const Text('私有模組更新'),
              content: SingleChildScrollView(child: Column(mainAxisSize: MainAxisSize.min, children: [
                const Text('僅供下載已授權的 JS 原始碼快取，不會啟用播放。'
                    '請使用僅限 hongguo-private、Contents 唯讀的 GitHub 憑據。'
                    '留空優先使用已儲存憑據，否則使用啟動環境的憑據。'),
                TextField(controller: controller, obscureText: true,
                  autocorrect: false, enableSuggestions: false, maxLength: 1024,
                  decoration: const InputDecoration(labelText: '本次使用的唯讀憑據')),
                CheckboxListTile(
                  contentPadding: EdgeInsets.zero,
                  title: const Text('成功驗證後儲存至系統安全憑據區'),
                  value: remember,
                  onChanged: (value) => setDialogState(() => remember = value == true),
                ),
              ])),
              actions: [
                TextButton(onPressed: () => Navigator.pop(context,false),child: const Text('取消')),
                TextButton(onPressed: () => Navigator.pop(context,true),child: const Text('檢查更新')),
              ],
            ),
          ),
        );
        if (accepted != true || !_allowed) return;
        token = controller.text;
        controller.clear();
      } finally {
        controller.dispose();
      }
    }
    if (!_allowed) return;
    final result = await repository.privateSourceCache(token: token, refresh: refresh, remember: remember);
    if (!_allowed) return;
    setState(() => _message = '私有模組快取：${result['status']}\n'
        '版本：${result['version'] ?? "無"} · SHA-256：${result['sha256'] ?? "無"}\n'
        '僅快取，未啟用播放。'
        '${result['credentialSaved'] == true ? "\n已儲存安全憑據" : result['credentialSaved'] == false ? "\n安全憑據儲存失敗；請確認系統權限" : ""}');
  }

  Future<void> _forgetPrivateCredential() async {
    final repository = widget.repository;
    if (repository is! NativeRepository || !_allowed) return;
    await repository.forgetPrivateSourceCredential();
    if (_allowed) setState(() => _message = '已清除本機安全憑據；不影響快取或環境變數。');
  }

  Future<void> _delete(ImportedSourceModule item) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('刪除外部模組'),
        content: Text('確定刪除 ${item.sourceId}？'),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context, false), child: const Text('取消')),
          TextButton(onPressed: () => Navigator.pop(context, true), child: const Text('刪除')),
        ],
      ),
    );
    if (confirmed != true || !_allowed) return;
    final dir = await _directory();
    if (!_allowed) return;
    final file = File(p.join(dir.path, '${item.digest}.js'));
    if (FileSystemEntity.typeSync(file.path, followLinks: false) != FileSystemEntityType.file) {
      throw const FormatException('模組檔案不存在或格式無效');
    }
    await _reviews.clear(item.digest);
    if (!_allowed) return;
    await file.delete();
    await _refresh();
  }

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: widget.store,
    builder: (context, _) => Scaffold(
      appBar: AppBar(title: const Text('模組管理')),
      body: !_allowed ? const Center(child: Text('需要管理員權限')) :
        ListView(padding: const EdgeInsets.all(16), children: [
          const Text('啟動時檢查已設定的授權發布端點；不需輸入 GitHub 憑據。快取驗證與播放啟用是不同狀態。'),
          ListTile(
            leading: const Icon(Icons.verified_outlined),
            title: const Text('自動更新狀態'),
            onTap: _busy || widget.repository is! NativeRepository ? null : () => _run(() async {
              final repository = widget.repository as NativeRepository;
              final result = await repository.authorizedSourceFeedStatus();
              if (!_allowed) return;
              final configuration = switch (result['configuration']) {
                'configured' => '已設定',
                'feed_not_configured' => '尚未設定正式 HTTPS 發布端點',
                'feed_config_invalid' => 'HTTPS 發布端點格式無效',
                _ => '未取得設定狀態',
              };
              final cache = switch (result['cacheStatus']) {
                'verified_cache' => '已驗證本機快取',
                'latest_cache_damaged' => '最新版快取損毀',
                'cache_invalid' => '快取無效',
                _ => '尚無已驗證快取',
              };
              var provider = '目前使用者無紅果片源權限';
              if (widget.store.allowsSource('hongguo')) {
                try {
                  final status = await repository.hongguoUpdateStatus();
                  if (!_allowed) return;
                  final probe = switch (status['probe']) {
                    'verified' => '通過（非正式模組）',
                    'checking' => '檢查中',
                    'failed' => '失敗',
                    _ => '尚未檢查',
                  };
                  final review = switch (status['review']) {
                    'review_verified' => '審查原始碼已下載並驗證',
                    'review_cache_verified' => '使用已驗證審查快取',
                    'checking' => '檢查中',
                    'unavailable_or_rejected' => '未發布、無法取得或驗證失敗',
                    _ => '尚未檢查',
                  };
                  final reason = status['reason']?.toString() ?? '';
                  provider = '紅果診斷：$probe\n紅果原始碼審查：$review'
                      '${reason.isEmpty ? "" : "\n原因：$reason"}\n'
                      '紅果播放模組：${status['active'] == true ? "已啟用" : "未啟用"}';
                } catch (_) {
                  provider = '無法取得紅果更新診斷';
                }
              }
              if (_allowed) setState(() => _message =
                  '發布端點：$configuration\n快取：$cache\n'
                  '版本：${result['version'] ?? "無"}\n'
                  '發布套件：${result['active'] == true ? "已啟用" : "未啟用"}\n$provider');
            }),
          ),
          ListTile(
            leading: const Icon(Icons.science_outlined),
            title: const Text('內建測試片源'),
            subtitle: const Text('驗證隔離 JS 首頁、分類、搜尋及詳情'),
            onTap: _busy || widget.repository is! NativeRepository
                ? null : () => _run(_browseFixture),
          ),
          if (developerPrivateSourceAccess) ...[
          ListTile(
            leading: const Icon(Icons.verified_user_outlined),
            title: const Text('私有模組快取狀態'),
            subtitle: const Text('檢查已驗證版本與 SHA-256'),
            onTap: _busy || widget.repository is! NativeRepository ? null : () => _run(() => _privateCache()),
          ),
          ListTile(
            leading: const Icon(Icons.update),
            title: const Text('檢查私有模組更新'),
            subtitle: const Text('使用唯讀憑據，可選擇安全儲存'),
            onTap: _busy || widget.repository is! NativeRepository ? null : () => _run(() => _privateCache(refresh: true)),
          ),
          ListTile(
            leading: const Icon(Icons.key_off_outlined),
            title: const Text('清除已儲存的私有模組憑據'),
            onTap: _busy || widget.repository is! NativeRepository ? null : () => _run(_forgetPrivateCredential),
          ),
          ],
          const SizedBox(height: 8),
          const Text('僅支援本機 JS 檔案匯入／更新、離線分類／搜尋／詳情預覽及刪除；尚未接入主首頁及播放。'),
          const SizedBox(height: 12),
          FilledButton.icon(onPressed: _busy ? null : () => _run(_import),
            icon: const Icon(Icons.file_upload_outlined), label: const Text('匯入 JS 模組')),
          if (_busy) const LinearProgressIndicator(),
          if (_items.isEmpty) const ListTile(title: Text('尚未匯入外部模組')),
          for (final item in _items)
            ListTile(
              title: Text(item.sourceId),
              subtitle: Text('${item.version} · ${item.interface}\n未啟用'
                  '${_reviews.read(item.digest).isEmpty ? "" : "\n${_reviews.state(item.digest).confirmed ? "已確認申請" : "待審查"}：${_reviews.read(item.digest).join(", ")}"}'),
              trailing: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  IconButton(
                    tooltip: '權限申請（尚未核准）',
                    icon: const Icon(Icons.security),
                    onPressed: _busy ? null : () => _run(() => _editCapabilityReview(item)),
                  ),
                  IconButton(
                    tooltip: '離線測試模組',
                    icon: const Icon(Icons.science_outlined),
                    onPressed: _busy || widget.repository is! NativeRepository
                        ? null : () => _run(() => _testOffline(item)),
                  ),
                  IconButton(
                    tooltip: '更新模組（本機檔案）',
                    icon: const Icon(Icons.update),
                    onPressed: _busy || item.sourceId == '未知'
                        ? null : () => _run(() => _import(replacing: item)),
                  ),
                  IconButton(tooltip: '刪除模組', icon: const Icon(Icons.delete_outline),
                    onPressed: _busy ? null : () => _run(() => _delete(item))),
                ],
              ),
            ),
          if (_message.isNotEmpty) Text(_message),
        ]),
    ),
  );
}
