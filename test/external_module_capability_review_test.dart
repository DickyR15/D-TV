import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/external_module_capability_review.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  final first = List.filled(64, 'a').join();
  final second = List.filled(64, 'b').join();

  test('review requests persist per digest and can be revoked', () async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final reviews = ExternalModuleCapabilityReviews(prefs);
    expect(reviews.read(first), isEmpty);
    await reviews.save(first, {'network', 'media', 'playback'});
    expect(ExternalModuleCapabilityReviews(prefs).read(first),
        {'network', 'media', 'playback'});
    expect(reviews.read(second), isEmpty);
    await reviews.save(first, {'network'});
    expect(reviews.read(first), {'network'});
    await reviews.clear(first);
    expect(reviews.read(first), isEmpty);
  });

  test('unknown capabilities and malformed or forged review records fail closed', () async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final reviews = ExternalModuleCapabilityReviews(prefs);
    await expectLater(reviews.save(first, {'unknown'}), throwsFormatException);
    expect(() => reviews.read('invalid'), throwsFormatException);
    final key = 'externalModuleCapabilityReview.v1.$first';
    for (final value in [
      {'version': 1, 'digest': second, 'requested': ['network']},
      {'version': 1, 'digest': first, 'requested': ['network', 'network']},
      {'version': 1, 'digest': first, 'requested': ['unknown']},
      {'version': 1, 'digest': first, 'requested': ['network'], 'approved': true},
    ]) {
      await prefs.setString(key, jsonEncode(value));
      expect(reviews.read(first), isEmpty);
    }
  });
}
