import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/hongguo_imported_playback.dart';
import 'package:hgtv/local_snapshot.dart';

void main() {
  test('imported play proposes only an unprotected matching URL', () {
    const raw = '{"parse":0,"url":"https://example.test/movie.mp4","episodeId":"123"}';
    expect(hongguoImportedPublicResult(raw,'123'),'https://example.test/movie.mp4');
    expect(()=>hongguoImportedPublicResult(raw,'456'),throwsFormatException);
    expect(()=>hongguoImportedPublicResult('{"parse":0,"url":"https://example.test/a.mp4","decryptionKey":"fixture"}','123'),throwsFormatException);
    expect(LocalSnapshot.owns('hongguoImportedPlayback'),isTrue);
    expect(LocalSnapshot.owns('profile.admin.hongguoImportedPlayback'),isTrue);
  });
}
