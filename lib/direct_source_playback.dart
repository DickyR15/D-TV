import 'core_bridge.dart';
import 'direct_source_manifest.dart';
import 'local_store.dart';
import 'models.dart';

/// An isolated direct-media repository; it never invokes provider API code.
class DirectSourcePlaybackRepository extends AppRepository {
  DirectSourcePlaybackRepository(this.store, this.drama, this.entry, this.sourceId, this.digest)
      : epoch = store.profileEpoch;
  final LocalStore store;
  final Drama drama;
  final DirectSourceEntry entry;
  final String sourceId;
  final String digest;
  final int epoch;

  void _check() {
    if (store.locked || !store.profile.admin || store.profileEpoch != epoch ||
        store.activeDirectSources[sourceId] != digest) {
      throw AppFailure('需要已登入的管理員權限');
    }
  }

  @override
  Future<void> initialize() async => _check();
  @override
  Future<CatalogPage> catalog(String source, {int page = 1, String query = '',
      String category = '', bool force = false}) async => CatalogPage([]);
  @override
  Future<CatalogPage> cached(String source, {String category = ''}) async =>
      CatalogPage([]);
  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';
  @override
  Future<DramaDetail> detail(Drama drama) async {
    _check();
    throw AppFailure('直接串流清單不提供線上劇集詳情');
  }
  @override
  Future<PlaybackPlan> resolve(Drama drama, Episode episode,
      {int quality = 0}) async {
    _check();
    if (drama.id != this.drama.id || episode.id != '1') {
      throw AppFailure('直接串流項目不符');
    }
    return PlaybackPlan(url: entry.url.toString());
  }
  @override
  Future<PlaybackPlan> fallback(PlaybackPlan current) async {
    _check();
    throw AppFailure('此直接串流沒有其他備援網址');
  }
  @override
  Future<void> cancelPlayback() async {}
  @override
  Future<void> release(String session) async {}
}
