import 'dart:convert';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/hongguo_imported_playback.dart';
import 'package:hgtv/models.dart';

void main() {
  const series = '7711774188112972825';
  const video = '7711774188112972826';
  const address = 'https://hongguoduanju.com/player/$series/$video';
  const approvedUrl = 'https://example.test/approved.mp4';
  final projection = <String, dynamic>{'url': address, 'body': 'public fixture'};
  final raw = jsonEncode({'parse': 0, 'url': approvedUrl,
    'episodeId': video, 'quality': 720, 'qualities': [720, 1080],
    'header': {'User-Agent': 'untrusted fixture'}});
  late List<String> stages;
  late List<String> releases;
  setUp(() { stages = []; releases = []; });
  Future<PlaybackPlan> run({
    void Function()? check,
    Future<Map<String, dynamic>> Function()? verify,
    Future<Map<String, dynamic>> Function(List<dynamic>, Map<String, String>)? worker,
    Future<PlaybackPlan> Function(String)? approve,
  }) => resolveHongguoVerifiedPublicPlayback(
    seriesId: series, videoId: video, quality: 1080,
    ensureCurrent: check ?? () {},
    verifyPublicEpisode: verify ?? () async => projection,
    invoke: worker ?? (args, pages) async {
      expect(args, ['官方直鏈', address, [
        {'seriesId': series}, {'quality': 1080},
      ]]);
      expect(pages, {address: 'public fixture'});
      return {'json': raw};
    },
    approve: approve ?? (url) async {
      expect(url, approvedUrl);
      return const PlaybackPlan(url: approvedUrl, session: 'verified',
        quality: 1080, headers: {'User-Agent': 'native fixture'});
    },
    release: (session) async { releases.add(session); },
    report: stages.add,
  );

  test('production bridge carries only native approved plan to the player', () async {
    final plan = await run();
    expect(plan.url, approvedUrl);
    expect(plan.quality, 1080);
    expect(plan.headers['User-Agent'], 'native fixture');
    expect(stages, ['public_episode_verify', 'invoke_play transport=public_projection',
      'result_received', 'native_candidate_verify', 'public_plan_verified quality=1080']);
    expect(releases, isEmpty);
  });
  test('public rejection prevents any JS execution', () async {
    await expectLater(run(verify: () async => throw StateError('denied'),
      worker: (_, __) async { fail('worker must not run'); }),
      throwsStateError);
    expect(stages, ['public_episode_verify', 'public_episode_rejected js_executed=false']);
  });
  test('JS failure never submits a candidate', () async {
    await expectLater(run(worker: (_, __) async => {'json':
      '{"parse":0,"error":"MODEL_FAILED","episodeId":"$video"}'},
      approve: (_) async { fail('native approval must not run'); }),
      throwsFormatException);
    expect(stages, isNot(contains('native_candidate_verify')));
  });
  test('wrong episode and protected output are rejected before approval', () async {
    for (final bad in [
      {'parse': 0, 'url': approvedUrl, 'episodeId': series},
      {'parse': 0, 'url': approvedUrl, 'episodeId': video, 'decryptionKey': 'fixture'},
    ]) {
      await expectLater(run(worker: (_, __) async => {'json': jsonEncode(bad)},
        approve: (_) async { fail('native approval must not run'); }),
        throwsFormatException);
    }
  });
  test('native rejection remains authoritative', () async {
    await expectLater(run(approve: (_) async => throw StateError('not approved')),
      throwsStateError);
    expect(stages, isNot(contains('public_plan_verified quality=1080')));
  });
  test('late native result is released instead of returned', () async {
    var current = true;
    await expectLater(run(check: () { if (!current) throw StateError('cancelled'); },
      approve: (_) async {
        current = false;
        return const PlaybackPlan(url: approvedUrl, session: 'late');
      }), throwsStateError);
    expect(releases, ['late']);
  });
  test('invalid approved plan releases allocated session', () async {
    await expectLater(run(approve: (_) async =>
      const PlaybackPlan(url: '', session: 'empty')), throwsFormatException);
    expect(releases, ['empty']);
  });
}
