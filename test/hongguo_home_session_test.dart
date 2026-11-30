import 'dart:async';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/hongguo_home_session.dart';
import 'package:hgtv/hongguo_imported_home.dart';

void main() {
  const digest = 'b6d0f5fa3fc20a6dd0df66fb3ff86b870a0bfff0ff64378533701db7193dc2cd';
  const result = HongguoImportedHome(digest, '1.1.0-dev.23', []);
  test('concurrent reads share one offline call and force reload refreshes', () async {
    final cache = HongguoHomeSession();
    var calls = 0;
    Future<HongguoImportedHome> fetch() async { calls++; return result; }
    Future<HongguoImportedHome?> load({bool force = false}) =>
      cache.load(epoch: 1, digest: digest, valid: () => true, fetch: fetch, force: force);
    expect(await Future.wait([load(), load()]), [result, result]);
    expect(await load(), result);
    expect(calls, 1);
    expect(await load(force: true), result);
    expect(calls, 2);
  });
  test('profile changes and cache clears discard pending results', () async {
    final cache = HongguoHomeSession();
    final pending = Completer<HongguoImportedHome>();
    final first = cache.load(epoch: 1, digest: digest, valid: () => true, fetch: () => pending.future);
    final second = await cache.load(epoch: 2, digest: digest, valid: () => true, fetch: () async => result);
    pending.complete(result);
    expect(await first, isNull);
    expect(second, result);
    cache.clear();
    expect(await cache.load(epoch: 2, digest: digest, valid: () => false,
      fetch: () async => throw StateError('must not call')), isNull);
  });
  test('failures are not cached and selection changes reject late results', () async {
    final cache = HongguoHomeSession();
    expect(await cache.load(epoch: 1, digest: digest, valid: () => true,
      fetch: () async => throw StateError('offline')), isNull);
    var selected = true;
    final pending = Completer<HongguoImportedHome>();
    final future = cache.load(epoch: 1, digest: digest, valid: () => selected, fetch: () => pending.future);
    selected = false;
    pending.complete(result);
    expect(await future, isNull);
    expect(await cache.load(epoch: 1, digest: digest, valid: () => true, fetch: () async => result), result);
  });
}
