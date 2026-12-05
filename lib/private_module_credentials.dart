import 'package:flutter_secure_storage/flutter_secure_storage.dart';

/// Device-local repository credential, never stored in preferences.
/// This grants only source-cache downloads, not JS execution or media rights.
class PrivateModuleCredentials {
  static const _storage = FlutterSecureStorage();
  static const _key = 'dtv.private_source.github.read_only.v1';

  static bool valid(String value) => value.isNotEmpty &&
      value.length <= 1024 &&
      value.codeUnits.every((c) => c > 32 && c < 127);

  static bool acceptsRefresh(Object? status) =>
      status == 'signed_release_verified' || status == 'pinned_downloaded';

  static Future<String?> read() async {
    final value = await _storage.read(key: _key);
    return value != null && valid(value) ? value : null;
  }

  static Future<void> save(String value) async {
    if (!valid(value)) throw const FormatException('唯讀憑據格式無效');
    await _storage.write(key: _key, value: value);
  }

  static Future<void> clear() => _storage.delete(key: _key);
}
