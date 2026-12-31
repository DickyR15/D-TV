import 'package:flutter_test/flutter_test.dart';

import 'package:hgtv/human_verification.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/ui_localization.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUpAll(() async {
    await initializeUiLocalization();
  });
  group('known title correction', () {
    test('exact alias corrects, containing title does not', () {
      expect(knownTitleCorrection('訊號2', category: '電視劇'), '信號2');
      expect(knownTitleCorrection('第二個訊號', category: '韓劇'), '信號2');
      expect(knownTitleCorrection('訊號2外傳', category: '電視劇'), '');
      expect(knownTitleCorrection('信號2', category: '電視劇'), '');
      expect(knownTitleCorrection('飢餓遊戲收穫日出', category: '電影'),
          '飢餓遊戲：黎明收割');
    });

    test('訊號 alone only corrects in a TV category', () {
      expect(knownTitleCorrection('訊號', category: '電視劇'), '信號');
      expect(knownTitleCorrection('訊號', category: '電影'), '');
      expect(knownTitleCorrection('訊號'), '');
    });

    test('fromJson corrects and keeps the site name', () {
      final drama = Drama.fromJson({
        'id': 'ikanbot:9',
        'source': 'ikanbot',
        'sourceId': '9',
        'title': '第二個訊號',
        'category': '電視劇',
      });
      expect(drama.title, '信號2');
      expect(drama.originalTitle, '第二個訊號');
      expect(drama.toJson()['originalTitle'], '第二個訊號');
    });

    test('verification card displays canonical title', () {
      final drama = verificationCardDrama(
        humanVerificationConfigs['ppnix']!,
        const VerificationCard(
          '訊號2',
          'https://www.ppnix.com/tw/tv/9417.html',
          'https://img.example.com/poster.webp',
          duration: '共8集',
        ),
      );
      expect(drama.title, '信號2');
      expect(drama.originalTitle, '訊號2');
      expect(drama.episodes, 8);
    });

    test('display conversion keeps canonical 信號2, site 訊號2 intact',
        () {
      // Corrected card/detail title must not be turned back into
      // the site's wrong name by the Taiwan phrase pass.
      expect(uiTraditional('信號2'), '信號2');
      expect(uiTraditional('信號'), '信號');
      // 站方名稱 keeps the site spelling for traceability.
      expect(uiTraditional('訊號2'), '訊號2');
      expect(uiTraditional('站方名稱：訊號2'), '站方名稱：訊號2');
    });
  });
}
