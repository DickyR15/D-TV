import 'package:flutter/foundation.dart';

import 'models.dart';

class CatalogUpdates extends ChangeNotifier {
  final _items = <String, Drama>{};
  final _coverRetries = <String, int>{};
  Drama? latest;

  Drama current(Drama drama) {
    final key = drama.stableId;
    if (key.isEmpty) return drama;
    return _items[key] == null ? drama : drama.merge(_items[key]!);
  }

  int coverRevision(String id) => _coverRetries[id] ?? 0;

  void publish(Drama drama, {bool retryCover = false}) {
    final key = drama.stableId;
    // An empty identity must not become a shared slot that
    // splices one work's poster/title onto another.
    if (key.isEmpty) {
      latest = drama;
      notifyListeners();
      return;
    }
    final previous = _items[key];
    // A detail/player update without a poster is missing
    // metadata, not a binding drop: never clear the bound
    // catalog poster through publish.
    final incoming =
        drama.cover.isEmpty && (previous?.cover.isNotEmpty ?? false)
        ? drama.withCover(previous!.cover)
        : drama;
    latest = previous?.merge(incoming) ?? incoming;
    _items[key] = latest!;
    if (retryCover) _coverRetries[key] = coverRevision(key) + 1;
    notifyListeners();
  }
}
