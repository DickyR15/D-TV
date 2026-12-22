import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/core_bridge.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

void main() {
  group('supjav stale episode identity recovery', () {
    final supjav = humanVerificationConfigs['supjav']!;

    test('catalog card identities canonicalize every language shape', () {
      expect(
        verificationCardSourceId(supjav, 'https://supjav.com/zh/video/abc-123'),
        'video/abc-123',
      );
      expect(
        verificationCardSourceId(
          supjav,
          'https://supjav.com/en/video/abc-123/',
        ),
        'video/abc-123',
      );
      expect(
        verificationCardSourceId(supjav, 'https://supjav.com/ja/479962.html'),
        '479962.html',
      );
      expect(
        verificationCardSourceId(supjav, 'https://supjav.com/zh/479962.html'),
        '479962.html',
      );
    });

    test('detailUrl rebuilds stored language-prefixed identities', () {
      expect(
        supjav.detailUrl('en/video/abc-123'),
        'https://supjav.com/zh/video/abc-123',
      );
      expect(
        supjav.detailUrl('ja/479962.html'),
        'https://supjav.com/zh/479962.html',
      );
      expect(
        supjav.detailUrl('479962.html'),
        'https://supjav.com/zh/479962.html',
      );
    });

    test('only identity-invalid detail errors auto-refresh', () {
      expect(isSupjavStaleDetailError('supjav', '進階片源分集資訊無效，請重新整理'), isTrue);
      expect(isSupjavStaleDetailError('supjav', '作品識別碼無效'), isTrue);
      expect(isSupjavStaleDetailError('supjav', 'HTTP 429 限流'), isFalse);
      expect(isSupjavStaleDetailError('supjav', '需要人工驗證'), isFalse);
      expect(isSupjavStaleDetailError('jable', '進階片源分集資訊無效，請重新整理'), isFalse);
    });
  });
}
