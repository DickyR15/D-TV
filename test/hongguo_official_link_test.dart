import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/hongguo_official_link.dart';
import 'package:hgtv/models.dart';

void main() {
  test('official Hongguo handoff accepts only the matching series identity', () {
    const valid = Drama(id: 'hongguo:7710822671759461438',
      source: 'hongguo', sourceId: '7710822671759461438', title: 'fixture');
    expect(hongguoOfficialDetailUri(valid).toString(),
      'https://hongguoduanju.com/detail?series_id=7710822671759461438');
    for (final drama in [
      const Drama(id: 'hongguo:1', source: 'duoduo', title: 'fixture'),
      const Drama(id: 'hongguo:1', source: 'hongguo', sourceId: '2', title: 'fixture'),
      const Drama(id: 'hongguo:1/2', source: 'hongguo', title: 'fixture'),
      const Drama(id: 'hongguo:0', source: 'hongguo', title: 'fixture'),
    ]) {
      expect(hongguoOfficialDetailUri(drama), isNull);
    }
  });
}
