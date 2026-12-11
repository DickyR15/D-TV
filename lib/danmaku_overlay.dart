import 'dart:async';

import 'package:flutter/material.dart';

import 'core_bridge.dart';
import 'models.dart';
import 'pure_core_adapter.dart';

/// Danmaku overlay for the Hongguo JS module. Pages are fetched through
/// the module's danmaku() interface by nextMs as playback advances;
/// failures simply leave the overlay empty (playback is never blocked
/// and no comments are fabricated).
class DanmakuOverlay extends StatefulWidget {
  const DanmakuOverlay({
    super.key,
    required this.repository,
    required this.drama,
    required this.episode,
    required this.position,
    required this.enabled,
  });

  final NativeRepository repository;
  final Drama drama;
  final Episode episode;
  final Stream<Duration> position;
  final bool enabled;

  @override
  State<DanmakuOverlay> createState() => _DanmakuOverlayState();
}

class _DanmakuOverlayState extends State<DanmakuOverlay> {
  final _items = <DanmakuItem>[];
  StreamSubscription<Duration>? _subscription;
  int _positionMs = 0;
  int _nextFetchMs = 0;
  bool _fetching = false;
  bool _exhausted = false;

  @override
  void initState() {
    super.initState();
    _subscription = widget.position.listen((value) {
      _positionMs = value.inMilliseconds;
      if (widget.enabled) {
        unawaited(_ensureWindow());
        if (mounted) setState(() {});
      }
    });
  }

  @override
  void didUpdateWidget(DanmakuOverlay old) {
    super.didUpdateWidget(old);
    if (old.episode.id != widget.episode.id ||
        old.drama.id != widget.drama.id) {
      _items.clear();
      _nextFetchMs = 0;
      _exhausted = false;
    }
    if (widget.enabled && !old.enabled) unawaited(_ensureWindow());
  }

  @override
  void dispose() {
    unawaited(_subscription?.cancel());
    super.dispose();
  }

  Future<void> _ensureWindow() async {
    if (_fetching || _exhausted) return;
    if (_nextFetchMs > _positionMs + 30000) return;
    _fetching = true;
    try {
      final start = _nextFetchMs;
      final page = await widget.repository.hongguoDanmaku(
        widget.drama,
        widget.episode,
        startMs: start,
        durationMs: 60000,
      );
      if (!mounted) return;
      _items.addAll(page.items);
      _items.removeWhere((item) => item.timeMs < _positionMs - 30000);
      if (page.nextMs <= start) {
        _exhausted = true;
      } else {
        _nextFetchMs = page.nextMs;
      }
      setState(() {});
    } catch (_) {
      // Formal absence: module disabled/unconfigured or upstream refusal
      // leaves the overlay empty instead of inventing comments.
      _exhausted = true;
    } finally {
      _fetching = false;
    }
  }

  @override
  Widget build(BuildContext context) {
    if (!widget.enabled) return const SizedBox.shrink();
    final visible = _items
        .where(
          (item) =>
              item.timeMs <= _positionMs && item.timeMs >= _positionMs - 8000,
        )
        .take(24)
        .toList();
    if (visible.isEmpty) return const SizedBox.shrink();
    return IgnorePointer(
      child: LayoutBuilder(
        builder: (context, constraints) {
          final width = constraints.maxWidth;
          return Stack(
            children: [
              for (var i = 0; i < visible.length; i++)
                Positioned(
                  top: 12.0 + (i % 6) * 26,
                  left:
                      width *
                      (1 - (_positionMs - visible[i].timeMs) / 8000).clamp(
                        0.0,
                        1.0,
                      ),
                  child: Text(
                    visible[i].text,
                    maxLines: 1,
                    style: TextStyle(
                      color: visible[i].color == 0
                          ? Colors.white
                          : Color(0xFF000000 | visible[i].color),
                      fontSize: 15,
                      fontWeight: FontWeight.w600,
                      shadows: const [
                        Shadow(color: Colors.black87, blurRadius: 3),
                      ],
                    ),
                  ),
                ),
            ],
          );
        },
      ),
    );
  }
}
