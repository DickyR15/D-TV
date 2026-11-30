import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/hongguo_imported_playback.dart';
import 'package:hgtv/local_snapshot.dart';

void main() {
  test('known source failures are shown without exposing arbitrary strings', () {
    expect(() => hongguoImportedPublicResult('{"parse":0,"error":"MISSING_MODEL"}','123'),
      throwsA(isA<FormatException>().having((e) => e.message, 'message', contains('MISSING_MODEL'))));
    expect(() => hongguoImportedPublicResult('{"parse":0,"error":"private fixture"}','123'),
      throwsA(isA<FormatException>().having((e) => e.message, 'message', '紅果 JS 回報未知播放錯誤')));
  });
  test('imported play proposes only an unprotected matching URL', () {
    const raw = '{"parse":0,"url":"https://example.test/movie.mp4","episodeId":"123"}';
    expect(hongguoImportedPublicResult(raw,'123'),'https://example.test/movie.mp4');
    expect(()=>hongguoImportedPublicResult(raw,'456'),throwsFormatException);
    expect(()=>hongguoImportedPublicResult('{"parse":0,"url":"https://example.test/a.mp4"}','123'),throwsFormatException);
    expect(()=>hongguoImportedPublicResult('{"parse":0,"url":"https://example.test/a.mp4","episodeId":"123","expiresAt":1}','123'),throwsFormatException);
    expect(()=>hongguoImportedPublicResult('{"parse":0,"url":"https://example.test/a.mp4","episodeId":"123","expiresAt":"invalid"}','123'),throwsFormatException);
    expect(()=>hongguoImportedPublicResult('{"parse":0,"url":"https://example.test/a.mp4","decryptionKey":"fixture"}','123'),throwsFormatException);
    expect(LocalSnapshot.owns('hongguoImportedPlayback'),isTrue);
    expect(LocalSnapshot.owns('profile.admin.hongguoImportedPlayback'),isTrue);
  });
}
