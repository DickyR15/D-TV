import 'dart:async';

import 'package:flutter/material.dart';

import 'catalog_filters.dart';
import 'app_layout.dart';
import 'remote_widgets.dart';
import 'core_bridge.dart';
import 'detail_screen.dart';
import 'local_store.dart';
import 'models.dart';
import 'widgets.dart';
import 'ui_localization.dart';

class RecommendationsScreen extends StatefulWidget {
  const RecommendationsScreen({
    super.key,
    required this.repository,
    required this.store,
    this.embedded = false,
  });
  final AppRepository repository;
  final LocalStore store;
  final bool embedded;

  @override
  State<RecommendationsScreen> createState() => _RecommendationsScreenState();
}

class _RecommendationsScreenState extends State<RecommendationsScreen> {
  bool _detailRouteActive = false;

  void _openDramaDetails(Drama drama) {
    if (!mounted || _detailRouteActive) return;
    _detailRouteActive = true;
    CoverRequestScheduler.pauseBackground();
    unawaited(
      Navigator.of(context)
          .push<void>(
            MaterialPageRoute<void>(
              builder: (_) => DetailScreen(
                drama: drama,
                repository: widget.repository,
                store: widget.store,
              ),
            ),
          )
          .whenComplete(() {
            _detailRouteActive = false;
            CoverRequestScheduler.resumeBackground();
          }),
    );
  }

  static const _genres = [
    CatalogCategory('short_play', '真人劇'),
    CatalogCategory('comic_series', '漫劇'),
    CatalogCategory('ai_series', 'AI 劇'),
  ];
  final _scroll = ScrollController();
  String _genre = 'short_play';
  List<Drama> _items = [];
  bool _loading = false;
  bool _more = false;
  bool _hasMore = true;
  bool _failedMore = false;
  String? _error;
  int _generation = 0;

  @override
  void initState() {
    super.initState();
    widget.repository.catalogUpdates.addListener(_metadataChanged);
    _load();
  }

  @override
  void dispose() {
    _generation++;
    widget.repository.catalogUpdates.removeListener(_metadataChanged);
    unawaited(widget.repository.cancelRecommendations());
    _scroll.dispose();
    super.dispose();
  }

  void _metadataChanged() {
    final drama = widget.repository.catalogUpdates.latest;
    if (!mounted || drama == null) return;
    setState(() {
      _items = [
        for (final item in _items)
          item.id == drama.id ? item.merge(drama) : item,
      ];
    });
  }

  Future<void> _load({bool more = false, bool force = false}) async {
    if (more && (_loading || _more || !_hasMore)) return;
    final generation = ++_generation;
    final genre = _genre;
    setState(() {
      _loading = !more;
      _more = more;
      _error = null;
      _failedMore = more;
    });
    try {
      await widget.repository.cancelRecommendations();
      if (!mounted || generation != _generation) return;
      final page = await widget.repository.recommendations(
        genre,
        more: more,
        force: force,
      );
      if (!mounted || generation != _generation) return;
      setState(() {
        _items = page.items;
        _hasMore = page.hasMore;
        _error = page.warning.isEmpty ? null : page.warning;
        _loading = _more = false;
      });
    } catch (error) {
      if (!mounted || generation != _generation) return;
      setState(() {
        _loading = _more = false;
        _error = error.toString();
      });
    }
  }

  void _select(String genre) {
    if (_genre == genre) return;
    setState(() {
      _genre = genre;
      _items = [];
      _hasMore = true;
    });
    if (_scroll.hasClients) _scroll.jumpTo(0);
    _load();
  }

  Widget _recommendationsFooter() => Padding(
    padding: const EdgeInsets.fromLTRB(16, 0, 16, 24),
    child: Center(
      child: _more
          ? const CircularProgressIndicator()
          : _hasMore
          ? OutlinedButton.icon(onPressed: () => _load(more: true),
              icon: const Icon(Icons.auto_awesome_rounded), label: const Text('繼續推薦'))
          : TextButton(onPressed: () => _load(force: true),
              child: const Text('本輪推薦已看完，重新整理以取得新推薦')),
    ),
  );

  Widget _televisionGrid(BuildContext context, double width) {
    final columns = posterColumnsForWidth(FormFactor.television, width);
    final tileWidth = ((width - 36 - (columns - 1) * 14) / columns).clamp(24.0, double.infinity).toDouble();
    return RemoteGrid(
      key: const ValueKey('tv-recommendations-grid'),
      itemKeys: _items.map((drama) => drama.id).toList(),
      columns: columns,
      itemExtent: DramaTile.extentFor(context, (tileWidth - 14).clamp(16.0, double.infinity).toDouble()) + 14,
      controller: _scroll,
      footer: _recommendationsFooter(),
      padding: const EdgeInsets.fromLTRB(18, 2, 18, 18),
      itemBuilder: (_, index, node, onFocus) {
        final drama = _items[index];
        return DramaTile(
          key: ValueKey(drama.id), drama: drama, repository: widget.repository,
          focusNode: node, onFocus: onFocus, onTap: () => _openDramaDetails(drama),
        );
      },
    );
  }

  @override
  Widget build(BuildContext context) {
    final refresh = RefreshAction(
      loading: _loading || _more,
      tooltip: '重新整理推薦',
      onPressed: () => _load(force: true),
    );
    final content = Column(
      children: [
        CatalogFilters(
          categories: _genres,
          category: _genre,
          onCategory: _select,
          onRetry: () => _load(force: true),
          trailing: widget.embedded ? refresh : null,
        ),
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 0, 16, 12),
          child: Align(
            alignment: Alignment.centerLeft,
            child: Text(
              '公開推薦 · 已載入 ${_items.length} 部',
              style: Theme.of(context).textTheme.bodySmall,
            ),
          ),
        ),
        if (_loading && _items.isNotEmpty)
          const LinearProgressIndicator(minHeight: 2),
        if (_error != null && _items.isNotEmpty)
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 16),
            child: Row(
              children: [
                Expanded(
                  child: Text(
                    uiTraditional(_error!),
                    style: TextStyle(
                      color: Theme.of(context).colorScheme.error,
                    ),
                  ),
                ),
                TextButton(
                  onPressed: _loading || _more
                      ? null
                      : () => _load(more: _failedMore, force: !_failedMore),
                  child: const Text('重試'),
                ),
              ],
            ),
          ),
        Expanded(
          child: !widget.store.allowsSource('hongguo')
              ? const StatusPanel(title: '目前使用者無法使用紅果站源', message: '可在使用者管理中調整站源權限。')
              : _loading && _items.isEmpty
              ? const Center(child: CircularProgressIndicator())
              : _items.isEmpty
              ? StatusPanel(
                  title: _error == null ? '暫無推薦' : '推薦暫時無法載入',
                  message: uiTraditional(_error ?? '稍後重新整理即可取得新的推薦。'),
                  onRetry: () => _load(force: true),
                )
              : LayoutBuilder(
                  builder: (context, constraints) => AppLayout.isTelevision(context)
                      ? _televisionGrid(context, constraints.maxWidth)
                      : RefreshIndicator(
                    onRefresh: () => _load(force: true),
                    child: CustomScrollView(
                      controller: _scroll,
                      physics: const AlwaysScrollableScrollPhysics(),
                      slivers: [
                        SliverPadding(
                          padding: const EdgeInsets.all(16),
                          sliver: SliverGrid(
                            gridDelegate: dramaGridDelegate(
                              context,
                              constraints.maxWidth - 32,
                              columnWidth: constraints.maxWidth,
                            ),
                            delegate: SliverChildBuilderDelegate((
                              context,
                              index,
                            ) {
                              final drama = _items[index];
                              return DramaTile(
                                key: ValueKey(drama.id),
                                drama: drama,
                                repository: widget.repository,
                                onTap: () => _openDramaDetails(drama),
                              );
                            }, childCount: _items.length),
                          ),
                        ),
                        SliverToBoxAdapter(child: _recommendationsFooter()),
                      ],
                    ),
                  ),
                ),
        ),
      ],
    );
    if (widget.embedded) return content;
    return Scaffold(
      appBar: AppBar(title: const Text('紅果推薦'), actions: [refresh]),
      body: SafeArea(top: false, child: content),
    );
  }
}
