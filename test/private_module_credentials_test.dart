import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/private_module_credentials.dart';

void main() {
  test('private source credential rejects malformed values', () {
    expect(PrivateModuleCredentials.valid('fixture-token'), isTrue);
    for (final token in ['', 'a b', 'a\nb', '中文', List.filled(1025, 'a').join()]) {
      expect(PrivateModuleCredentials.valid(token), isFalse);
    }
  });
  test('credential persistence requires an authenticated verified download', () {
    for (final status in ['signed_release_verified', 'pinned_downloaded']) {
      expect(PrivateModuleCredentials.acceptsRefresh(status), isTrue);
    }
    for (final status in ['not_cached', 'credentials_not_configured', 'http_rejected http_status=401', 'signed_release_rejected', 'pinned_cache_verified', 'signed_cache_verified']) {
      expect(PrivateModuleCredentials.acceptsRefresh(status), isFalse);
    }
  });
}
