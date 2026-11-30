import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/hongguo_bundled_module.dart';

void main() {
  test('named local drop location does not accept an arbitrary source', () async {
    final root = await Directory.systemTemp.createTemp('dtv-hongguo-test-');
    try {
      final file = File(hongguoLocalModulePath(root));
      expect(file.path, endsWith('hongguo_no_login.js'));
      String? status;
      expect(await readLocalHongguo(root, onStatus: (s) => status = s), isNull);
      expect(status, 'file_missing');
      await file.parent.create(recursive: true);
      await file.writeAsString('var meta={id:"hongguo",version:"1.1.0-dev.23"};');
      expect(await readLocalHongguo(root, onStatus: (s) => status = s), isNull);
      expect(status, 'identity_or_digest_mismatch');
    } finally {
      await root.delete(recursive: true);
    }
  });
}
