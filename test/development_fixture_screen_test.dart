import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/development_fixture_screen.dart';

void main() {
  Map<String, dynamic> reply(String token, {bool network = false, int parse = 0}) =>
      {'network': network, 'json': jsonEncode({'parse': parse, 'url': token})};

  test('fixture accepts only the matching local media token', () {
    expect(fixtureMediaKey(reply('fixture:ep1'), 'ep1'), 'ep1');
    expect(fixtureMediaKey(reply('fixture:ep2'), 'ep2'), 'ep2');
  });

  test('fixture rejects URL, path, mismatched episode and network mode', () {
    for (final value in [
      reply('https://example.invalid/video.mp4'),
      reply('file:///tmp/unrelated.mp4'),
      reply('fixture:ep2'),
      reply('fixture:ep1', network: true),
      reply('fixture:ep1', parse: 1),
    ]) {
      expect(() => fixtureMediaKey(value, 'ep1'), throwsFormatException);
    }
    expect(() => fixtureMediaKey(reply('fixture:ep3'), 'ep3'), throwsFormatException);
  });
}
