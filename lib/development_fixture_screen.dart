import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';

import 'core_bridge.dart';
import 'local_store.dart';
import 'models.dart';
import 'player_screen.dart';
import 'source_module_import.dart';

// Independent, original development fixture. It never imports a provider
// module, sends provider requests, or changes the existing playback bridge.
const _source = 'custom-direct';
const _drama = Drama(
  id: 'custom-direct:dtv-fixture',
  source: _source,
  sourceId: 'demo',
  title: 'D-TV 播放測試短劇',
  description: '兩段自製無聲測試影片，僅供驗證播放及選集。',
  episodes: 2,
  episodesVerified: true,
);
const _script = r'''
const row = {vod_id:"demo",vod_name:"D-TV 播放測試短劇"};
module.exports = {
  home: () => ({class:[{type_id:"fixture",type_name:"測試分類"}]}),
  homeVod: () => ({list:[row]}),
  category: id => ({list:id === "fixture" ? [row] : []}),
  search: key => ({list:/demo|D-TV|測試|短劇/i.test(String(key)) ? [row] : []}),
  detail: id => ({list:id === "demo" ? [{
    ...row, episodes:[{id:"ep1",title:"第 1 集（藍色）"},
                       {id:"ep2",title:"第 2 集（綠色）"}]
  }] : []}),
  play: (flag,id) => ({parse:0,url:id === "ep1" ? "fixture:ep1" :
    id === "ep2" ? "fixture:ep2" : ""})
};
''';

// Two short, original solid-color H.264 MP4s generated with FFmpeg.
// No network fetch or user media is involved.
const _first = 'AAAAIGZ0eXBpc29tAAACAGlzb21pc28yYXZjMW1wNDEAAAOLbW9vdgAAAGxtdmhkAAAAAAAAAAAAAAAAAAAD6AAAD6AAAQAAAQAAAAAAAAAAAAAAAAEAAAAAAAAAAAAAAAAAAAABAAAAAAAAAAAAAAAAAABAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAgAAArZ0cmFrAAAAXHRraGQAAAADAAAAAAAAAAAAAAABAAAAAAAAD6AAAAAAAAAAAAAAAAAAAAAAAAEAAAAAAAAAAAAAAAAAAAABAAAAAAAAAAAAAAAAAABAAAAAAEAAAABAAAAAAAAkZWR0cwAAABxlbHN0AAAAAAAAAAEAAA+gAABAAAABAAAAAAIubWRpYQAAACBtZGhkAAAAAAAAAAAAAAAAAABAAAABAABVxAAAAAAALWhkbHIAAAAAAAAAAHZpZGUAAAAAAAAAAAAAAABWaWRlb0hhbmRsZXIAAAAB2W1pbmYAAAAUdm1oZAAAAAEAAAAAAAAAAAAAACRkaW5mAAAAHGRyZWYAAAAAAAAAAQAAAAx1cmwgAAAAAQAAAZlzdGJsAAAAvXN0c2QAAAAAAAAAAQAAAK1hdmMxAAAAAAAAAAEAAAAAAAAAAAAAAAAAAAAAAEAAQABIAAAASAAAAAAAAAABFUxhdmM2MS4xOS4xMDEgbGlieDI2NAAAAAAAAAAAAAAAGP//AAAAM2F2Y0MBZAAK/+EAGGdkAAqs2UQmwEQAAAMABAAAAwAQPEiWWAEABGjvj8v9+PgAAAAAEHBhc3AAAAABAAAAAQAAABRidHJ0AAAAAAAABrIAAAFaAAAAGHN0dHMAAAAAAAAAAQAAAAgAACAAAAAAGHN0c3MAAAAAAAAAAgAAAAEAAAAFAAAAQGN0dHMAAAAAAAAABgAAAAEAAEAAAAAAAQAAgAAAAAACAAAgAAAAAAEAAEAAAAAAAQAAgAAAAAACAAAgAAAAABxzdHNjAAAAAAAAAAEAAAABAAAACAAAAAEAAAA0c3RzegAAAAAAAAAAAAAACAAAADAAAAAOAAAADAAAAAwAAAAxAAAADgAAAAwAAAAMAAAAFHN0Y28AAAAAAAAAAQAAA7sAAABhdWR0YQAAAFltZXRhAAAAAAAAACFoZGxyAAAAAAAAAABtZGlyYXBwbAAAAAAAAAAAAAAAACxpbHN0AAAAJKl0b28AAAAcZGF0YQAAAAEAAAAATGF2ZjYxLjcuMTAzAAAACGZyZWUAAAC1bWRhdAAAACxliIQAFf/q/8JVPnXTcBfD8IjuSdxI7Pe+5XW7mWJX0RIYVocrpykw/8k17QAAAApBmiMYgl/+tSvvAAAACEGeQUIJfwF7AAAACAGeYkQS/wF7AAAALWWIggAF/+z/wlX/Ao8CqB/9UUx/O2H2ne/LnreXLE1eA2Kco+uTv0HWAhNewQAAAApBmiMYgl/+tSvvAAAACEGeQUIJ/wExAAAACAGeYkQS/wF7';
const _second = 'AAAAIGZ0eXBpc29tAAACAGlzb21pc28yYXZjMW1wNDEAAAO3bW9vdgAAAGxtdmhkAAAAAAAAAAAAAAAAAAAD6AAAF3AAAQAAAQAAAAAAAAAAAAAAAAEAAAAAAAAAAAAAAAAAAAABAAAAAAAAAAAAAAAAAABAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAgAAAuJ0cmFrAAAAXHRraGQAAAADAAAAAAAAAAAAAAABAAAAAAAAF3AAAAAAAAAAAAAAAAAAAAAAAAEAAAAAAAAAAAAAAAAAAAABAAAAAAAAAAAAAAAAAABAAAAAAEAAAABAAAAAAAAkZWR0cwAAABxlbHN0AAAAAAAAAAEAABdwAABAAAABAAAAAAJabWRpYQAAACBtZGhkAAAAAAAAAAAAAAAAAABAAAABgABVxAAAAAAALWhkbHIAAAAAAAAAAHZpZGUAAAAAAAAAAAAAAABWaWRlb0hhbmRsZXIAAAACBW1pbmYAAAAUdm1oZAAAAAEAAAAAAAAAAAAAACRkaW5mAAAAHGRyZWYAAAAAAAAAAQAAAAx1cmwgAAAAAQAAAcVzdGJsAAAAvXN0c2QAAAAAAAAAAQAAAK1hdmMxAAAAAAAAAAEAAAAAAAAAAAAAAAAAAAAAAEAAQABIAAAASAAAAAAAAAABFUxhdmM2MS4xOS4xMDEgbGlieDI2NAAAAAAAAAAAAAAAGP//AAAAM2F2Y0MBZAAK/+EAGGdkAAqs2UQmwEQAAAMABAAAAwAQPEiWWAEABGjvj8v9+PgAAAAAEHBhc3AAAAABAAAAAQAAABRidHJ0AAAAAAAABOgAAAFYAAAAGHN0dHMAAAAAAAAAAQAAAAwAACAAAAAAHHN0c3MAAAAAAAAAAwAAAAEAAAAFAAAACQAAAFhjdHRzAAAAAAAAAAkAAAABAABAAAAAAAEAAIAAAAAAAgAAIAAAAAABAABAAAAAAAEAAIAAAAAAAgAAIAAAAAABAABAAAAAAAEAAIAAAAAAAgAAIAAAAAAcc3RzYwAAAAAAAAABAAAAAQAAAAwAAAABAAAARHN0c3oAAAAAAAAAAAAAAAwAAAAwAAAADgAAAAwAAAAMAAAAMAAAAA4AAAAMAAAADAAAADAAAAAOAAAADAAAAAwAAAAUc3RjbwAAAAAAAAABAAAD5wAAAGF1ZHRhAAAAWW1ldGEAAAAAAAAAIWhkbHIAAAAAAAAAAG1kaXJhcHBsAAAAAAAAAAAAAAAALGlsc3QAAAAkqXRvbwAAABxkYXRhAAAAAQAAAABMYXZmNjEuNy4xMDMAAAAIZnJlZQAAAQptZGF0AAAALGWIhAAV/+r/wlU+ddNpIF/CIw/cFAB/++5XW7mWJX0RIYVocrpykw/8k17BAAAACkGaIxiCX/61K+8AAAAIQZ5BQgl/AXsAAAAIAZ5iRBL/AXsAAAAsZYiCAAX/7P/CVf8Cjv2of/VFFago0tzXvy563lyxNXgNinKPrk79B1gITXsAAAAKQZojGIJf/rUr7wAAAAhBnkFCCX8BewAAAAgBnmJEEv8BewAAACxliIQAF//s/8JV/wKO/ah/9UUVqCjS3Ne/LnreXLE1eA2Kco+uTv0HWAhNewAAAApBmiMYgl/+tSvvAAAACEGeQUIJ/wExAAAACAGeYkQS/wF7';

/// Only fixed fixture tokens can cross into the existing playback contract.
/// Even a script that returns a URL or a file path cannot change the target.
String fixtureMediaKey(Map<String, dynamic> reply, String episodeId) {
  if (!const {'ep1', 'ep2'}.contains(episodeId) ||
      reply['network'] != false || reply['json'] is! String) {
    throw const FormatException('測試播放回應無效');
  }
  final data = jsonDecode(reply['json'] as String);
  if (data is! Map || data['parse'] != 0 ||
      data['url'] != 'fixture:$episodeId') {
    throw const FormatException('測試播放識別不符');
  }
  return episodeId;
}

class _FixtureRepository extends AppRepository {
  _FixtureRepository(this.native, this.store) : epoch = store.profileEpoch;
  final NativeRepository native;
  final LocalStore store;
  final int epoch;
  Directory? _temp;

  void check() {
    if (store.locked || !store.profile.admin || store.profileEpoch != epoch) {
      throw AppFailure('需要已登入的管理員權限');
    }
  }

  Future<Map<String, dynamic>> _invoke(String method, List<dynamic> args) async {
    check();
    final reply = await native.customSourceInvoke(_script, method, args);
    check();
    return reply;
  }

  @override
  Future<void> initialize() async => check();

  @override
  Future<List<CatalogCategory>> categories(String source, {bool force = false}) async {
    final reply = await _invoke('home', const []);
    return [CatalogCategory.all,
      for (final item in externalModulePreviewItems(reply, 'home'))
        CatalogCategory(item.id, item.name)];
  }

  @override
  Future<CatalogPage> catalog(String source, {int page = 1, String query = '',
      String category = '', bool force = false}) async {
    check();
    if (page != 1) return CatalogPage([]);
    final method = query.isNotEmpty ? 'search' :
        category.isNotEmpty ? 'category' : 'homeVod';
    final reply = await _invoke(method,
      externalModulePreviewArgs(method, query.isNotEmpty ? query : category));
    final items = externalModulePreviewItems(reply, method);
    return CatalogPage([for (final item in items) if (item.id == 'demo') _drama]);
  }

  @override
  Future<CatalogPage> cached(String source, {String category = ''}) =>
      catalog(source, category: category);

  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';

  @override
  Future<DramaDetail> detail(Drama drama) async {
    if (drama.id != _drama.id || drama.source != _source) {
      throw AppFailure('測試劇集識別不符');
    }
    final reply = await _invoke('detail', ['demo']);
    final items = externalModulePreviewItems(reply, 'detail');
    if (items.length != 1 || items.single.id != 'demo') {
      throw AppFailure('測試詳情無效');
    }
    final data = jsonDecode(reply['json'] as String) as Map;
    final rows = (data['list'] as List).single['episodes'];
    if (rows is! List || rows.length != 2) {
      throw AppFailure('測試選集無效');
    }
    final episodes = <Episode>[];
    for (var i = 0; i < rows.length; i++) {
      final row = rows[i];
      if (row is! Map || row['id'] != 'ep${i + 1}' || row['title'] is! String) {
        throw AppFailure('測試選集識別不符');
      }
      episodes.add(Episode({'id': row['id'], 'title': row['title']}, i + 1));
    }
    return DramaDetail(_drama, episodes);
  }

  @override
  Future<PlaybackPlan> resolve(Drama drama, Episode episode, {int quality = 0}) async {
    check();
    if (drama.id != _drama.id || drama.source != _source ||
        !const {'ep1', 'ep2'}.contains(episode.id)) {
      throw AppFailure('測試播放項目不符');
    }
    final reply = await _invoke('play', ['fixture', episode.id, <String>[]]);
    final key = fixtureMediaKey(reply, episode.id);
    final temp = _temp;
    if (temp == null) throw AppFailure('測試暫存已關閉');
    final file = File('${temp.path}/$key.mp4');
    check();
    return PlaybackPlan(url: file.uri.toString(), local: true);
  }

  @override
  Future<PlaybackPlan?> localPlayback(Drama drama, Episode episode) =>
      resolve(drama, episode);

  Future<void> prepareMedia() async {
    check();
    if (_temp != null) throw AppFailure('測試播放仍在使用中');
    final dir = await Directory.systemTemp.createTemp('dtv-fixture-');
    _temp = dir;
    try {
      await File('${dir.path}/ep1.mp4').writeAsBytes(base64Decode(_first), flush: true);
      await File('${dir.path}/ep2.mp4').writeAsBytes(base64Decode(_second), flush: true);
      check();
    } catch (_) {
      await clearMedia();
      rethrow;
    }
  }

  Future<void> clearMedia() async {
    final dir = _temp;
    _temp = null;
    if (dir != null) await dir.delete(recursive: true);
  }

  @override
  Future<PlaybackPlan> fallback(PlaybackPlan current) async =>
      throw AppFailure('測試片源沒有其他播放線路');

  @override
  Future<void> cancelPlayback() async {}

  @override
  Future<void> release(String session) async {}
}

class DevelopmentFixtureScreen extends StatefulWidget {
  const DevelopmentFixtureScreen({super.key, required this.repository, required this.store});
  final NativeRepository repository;
  final LocalStore store;

  @override
  State<DevelopmentFixtureScreen> createState() => _DevelopmentFixtureScreenState();
}

class _DevelopmentFixtureScreenState extends State<DevelopmentFixtureScreen> {
  late final _FixtureRepository _repo;
  final _query = TextEditingController();
  List<CatalogCategory> _categories = const [];
  List<Drama> _items = const [];
  String _category = '';
  String _status = '';
  bool _busy = false;
  bool get _allowed => mounted && !widget.store.locked &&
      widget.store.profile.admin && widget.store.profileEpoch == _repo.epoch;

  @override
  void initState() {
    super.initState();
    _repo = _FixtureRepository(widget.repository, widget.store);
    _run(() async {
      final categories = await _repo.categories(_source);
      if (_allowed) setState(() => _categories = categories);
      await _refresh();
    });
  }

  @override
  void dispose() {
    _query.dispose();
    super.dispose();
  }

  Future<void> _run(Future<void> Function() action) async {
    if (!_allowed || _busy) return;
    setState(() { _busy = true; _status = ''; });
    try {
      await action();
    } catch (error) {
      if (_allowed) setState(() => _status = '測試失敗：$error');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _refresh() async {
    final page = await _repo.catalog(_source, query: _query.text.trim(), category: _category);
    if (_allowed) setState(() => _items = page.items);
  }

  Future<void> _open(Drama drama) async {
    final detail = await _repo.detail(drama);
    if (!_allowed) return;
    final index = await showDialog<int>(
      context: context,
      builder: (context) => SimpleDialog(
        title: Text(detail.drama.title),
        children: [
          Padding(padding: const EdgeInsets.all(16), child: Text(detail.drama.description)),
          for (var i = 0; i < detail.episodes.length; i++)
            SimpleDialogOption(
              onPressed: () => Navigator.pop(context, i),
              child: Text(detail.episodes[i].title),
            ),
        ],
      ),
    );
    if (!_allowed || index == null) return;
    await _repo.prepareMedia();
    final disposed = Completer<void>();
    var opened = false;
    try {
      if (!_allowed) return;
      // No preparedPlan bypass: the existing PlayerScreen/PlaybackLoader
      // requests localPlayback and invokes the existing MPV backend.
      opened = true;
      await Navigator.of(context).push(MaterialPageRoute<void>(
        builder: (_) => PlayerScreen(
          detail: detail, initialIndex: index, repository: _repo,
          store: widget.store, localOnly: true, allowOnlineFallback: false,
          onPlaybackDisposed: () {
            if (!disposed.isCompleted) disposed.complete();
          },
        ),
      ));
    } finally {
      // Windows can still hold the fixture open after the route pops.
      // Wait for the existing native-dispose signal before deleting.
      if (opened) {
        await disposed.future.timeout(const Duration(seconds: 8), onTimeout: () {});
      }
      await _repo.clearMedia();
    }
  }

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: widget.store,
    builder: (context, _) => Scaffold(
      appBar: AppBar(title: const Text('開發測試片源')),
      body: !_allowed ? const Center(child: Text('需要管理員權限')) :
        ListView(padding: const EdgeInsets.all(16), children: [
          const Text('獨立自製測試片源，不連線、不使用紅果、不下載影片。'),
          if (_busy) const LinearProgressIndicator(),
          if (_status.isNotEmpty) Text(_status),
          Wrap(spacing: 8, children: [
            for (final category in _categories)
              ChoiceChip(label: Text(category.name),
                selected: _category == category.id,
                onSelected: _busy ? null : (_) => _run(() async {
                  setState(() { _category = category.id; _query.clear(); });
                  await _refresh();
                })),
          ]),
          TextField(controller: _query, enabled: !_busy,
            decoration: InputDecoration(labelText: '搜尋（例如 demo）',
              suffixIcon: IconButton(icon: const Icon(Icons.search),
                onPressed: _busy ? null : () => _run(_refresh))),
            onSubmitted: (_) => _run(_refresh)),
          if (!_busy && _items.isEmpty) const ListTile(title: Text('沒有符合的劇集')),
          for (final item in _items)
            ListTile(leading: const Icon(Icons.movie_outlined),
              title: Text(item.title), subtitle: const Text('2 集 · 本機自製影片'),
              onTap: _busy ? null : () => _run(() => _open(item))),
        ]),
    ),
  );
}
