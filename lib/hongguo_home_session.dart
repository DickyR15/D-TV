import 'hongguo_imported_home.dart';

/// Repository-scoped cache of a non-sensitive offline home result only.
/// No JS VM, API cursors, credentials or playback URLs are retained.
class HongguoHomeSession {
  (int, String)? _key;
  HongguoImportedHome? _home;
  Future<HongguoImportedHome?>? _pending;
  int _generation = 0;

  void clear() {
    _generation++;
    _key = null;
    _home = null;
    _pending = null;
  }

  Future<HongguoImportedHome?> load({
    required int epoch,
    required String digest,
    required bool Function() valid,
    required Future<HongguoImportedHome> Function() fetch,
    bool force = false,
  }) async {
    if (!valid()) return null;
    final key = (epoch, digest);
    if (_key != key || force) {
      clear();
      _key = key;
    }
    if (_home != null) return _home;
    final generation = _generation;
    final pending = _pending ??= _read(fetch);
    try {
      final home = await pending;
      if (!valid() || generation != _generation || _key != key) return null;
      if (home?.digest != digest) return null;
      return _home = home;
    } finally {
      if (identical(_pending, pending) && generation == _generation) {
        _pending = null;
      }
    }
  }

  static Future<HongguoImportedHome?> _read(
      Future<HongguoImportedHome> Function() fetch) async {
    try {
      return await fetch();
    } catch (_) {
      return null;
    }
  }
}
