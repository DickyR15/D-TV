import 'dart:convert';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/hongguo_imported_playback.dart';

void main() {
  Map<String, dynamic> fixture() => {
    'parse': 0, 'episodeId': hongguoOfflineProbeVideo,
    'url': '', 'error': 'MODEL_FAILED',
  };

  test('offline probe accepts only a recognized failure envelope', () {
    expect(hongguoOfflinePlayProbeResult(jsonEncode(fixture())), 'MODEL_FAILED');
  });

  test('offline probe never returns URLs, keys or unknown error strings', () {
    for (final bad in [
      {...fixture(), 'url': 'https://example.test/a.mp4'},
      {...fixture(), 'decryptionKey': 'fixture'},
      {...fixture(), 'episodeId': hongguoOfflineProbeSeries},
      {...fixture(), 'error': 'unknown fixture'},
      {...fixture(), 'parse': 1},
    ]) {
      expect(() => hongguoOfflinePlayProbeResult(jsonEncode(bad)),
        throwsFormatException);
    }
  });
}
