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

  test('confirmation is bound to request and digest and editing revokes it', () async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final reviews = ExternalModuleCapabilityReviews(prefs);
    await reviews.save(first, {'network', 'media'});
    expect(reviews.state(first).confirmed, isFalse);
    await expectLater(reviews.confirmReview(first, {'network'}, domains: 'example.com', mediaAuthConfirmed: true), throwsFormatException);
    await reviews.confirmReview(first, {'network', 'media'}, domains: 'example.com', mediaAuthConfirmed: true);
    expect(ExternalModuleCapabilityReviews(prefs).state(first).confirmed, isTrue);
    expect(reviews.state(first).requestedDomains, ['example.com']);
    expect(reviews.state(first).mediaAuthConfirmed, isTrue);
    expect(reviews.state(second).confirmed, isFalse);
    await reviews.save(first, {'network'});
    expect(reviews.state(first).confirmed, isFalse);
    expect(reviews.state(first).requestedDomains, isEmpty);
    expect(reviews.state(first).mediaAuthConfirmed, isFalse);
    await expectLater(reviews.confirmReview(first, {'network', 'media'}, domains: 'example.com', mediaAuthConfirmed: true), throwsFormatException);
    await reviews.clear(first);
    await expectLater(reviews.confirmReview(first, {'network'}, domains: 'example.com', mediaAuthConfirmed: true), throwsFormatException);
    expect(reviews.state(first).confirmed, isFalse);
  });

  test('domain and attestation are mandatory and scope is normalized', () async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    final reviews = ExternalModuleCapabilityReviews(prefs);
    await reviews.save(first, {'network'});
    for (final input in ['', 'localhost', '127.0.0.1', 'https://example.com',
      '*.example.com', 'example.com:443', 'example.com,EXAMPLE.COM', 'service.internal']) {
      await expectLater(reviews.confirmReview(first, {'network'},
          domains: input, mediaAuthConfirmed: true), throwsFormatException);
    }
    await expectLater(reviews.confirmReview(first, {'network'},
        domains: 'example.com', mediaAuthConfirmed: false), throwsFormatException);
    await reviews.confirmReview(first, {'network'},
        domains: ' MEDIA.EXAMPLE.ORG, example.com ', mediaAuthConfirmed: true);
    expect(reviews.state(first).requestedDomains, ['example.com', 'media.example.org']);
    await reviews.clear(first);
    expect(reviews.state(first).requestedDomains, isEmpty);
  });

  test('legacy review never becomes confirmed by migration', () async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString('externalModuleCapabilityReview.v1.$first', jsonEncode({
      'version': 1, 'digest': first, 'requested': ['network'],
    }));
    final reviews = ExternalModuleCapabilityReviews(prefs);
    expect(reviews.read(first), {'network'});
    expect(reviews.state(first).confirmed, isFalse);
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
      {'version': 2, 'digest': first, 'requested': ['network'], 'granted': true},
      {'version': 2, 'digest': first, 'requested': ['network'], 'confirmed': 'true'},
      {'version': 2, 'digest': first, 'requested': ['network'], 'confirmed': true, 'granted': true},
    ]) {
      await prefs.setString(key, jsonEncode(value));
      expect(reviews.read(first), isEmpty);
    }
  });
}
