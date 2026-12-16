import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/playback_diary_journal.dart';

void main() {
  test('checkpoint survives process recreation and redacts signed URLs', () {
    final dir = Directory.systemTemp.createTempSync('dtv-journal-test');
    addTearDown(() => dir.deleteSync(recursive: true));
    final file = File('${dir.path}/diary.log');
    final journal = PlaybackDiaryJournal(file);
    journal.append('[Video] pending setup');
    journal.append('[MPV] url=https://example.com/path?token=secret authorization=private',
        checkpoint: true);
    final restored = PlaybackDiaryJournal(file).readRecent();
    expect(restored.first, '[Video] pending setup');
    expect(restored.last, contains('url=[URL]'));
    expect(restored.last, contains('authorization=[redacted]'));
    expect(restored.last, isNot(contains('private')));
    journal.close();
  });

  test('journal rotates, limits file size and clears both sessions', () {
    final dir = Directory.systemTemp.createTempSync('dtv-journal-rotate');
    addTearDown(() => dir.deleteSync(recursive: true));
    final file = File('${dir.path}/diary.log');
    final journal = PlaybackDiaryJournal(file, maxBytes: 80);
    for (var i = 0; i < 10; i++) {
      journal.append('event $i ${List.filled(20, 'x').join()}', checkpoint: true);
    }
    expect(file.lengthSync(), lessThanOrEqualTo(80));
    expect(journal.previous.lengthSync(), lessThanOrEqualTo(80));
    expect(journal.readRecent().last, startsWith('event 9'));
    journal.clear();
    expect(journal.readRecent(), isEmpty);
  });

  test('incomplete crash tail does not corrupt prior complete records', () {
    final dir = Directory.systemTemp.createTempSync('dtv-journal-partial');
    addTearDown(() => dir.deleteSync(recursive: true));
    final file = File('${dir.path}/diary.log');
    file.writeAsStringSync('first\npartial');
    expect(PlaybackDiaryJournal(file).readRecent(), ['first']);
  });
}
