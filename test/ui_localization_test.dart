import 'package:flutter_test/flutter_test.dart';

import '../lib/ui_localization.dart';
import '../lib/catalog_sort.dart';
import '../lib/models.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUpAll(() async {
    await initializeUiLocalization();
  });

  test('defaults catalog sorting to online date', () {
    expect(const CatalogView().sort, CatalogSort.date);
    expect(CatalogView.fromJson(<String, dynamic>{}).sort, CatalogSort.date);
  });

  test('converts drama categories to Taiwan Traditional Chinese', () {
    expect(
      uiTraditional('新剧、真人剧、漫剧、AI剧、剧情、反转、古装、总裁、恋爱、悬疑'),
      '新劇、真人劇、漫劇、AI 劇、劇情、反轉、古裝、總裁、戀愛、懸疑',
    );
  });

  test('converts common Mainland wording to Taiwan usage', () {
    expect(
      uiTraditional('软件、用户、鼠标、网络、视频、设置、加载更多、播放历史'),
      '軟體、使用者、滑鼠、網路、影片、設定、載入更多、播放歷史',
    );
  });

  test('normalizes Taiwan push and playback URL terminology', () {
    expect(
      uiTraditional('消息推送、推送通知、推送播放、本機地址、對方的本機地址、播放地址、獲取播放地址、登錄憑證'),
      '訊息推播、推播通知、傳送播放內容、本機位址、對方的本機位址、播放網址、取得播放網址、登入憑證',
    );
    expect(
      uiTraditional('未返回有效播放地址，請刷新章節或確認站點存取權限'),
      '未提供有效的播放網址，請重新整理分集或確認片源存取權限',
    );
  });

  test(
    'uses Taiwan terminology for notifications and device playback handoff',
    () {
    expect(uiTraditional('站點存取權限'), '片源存取權限');
    expect(
      uiTraditional('消息推送、推送通知、推送播放、本機地址、播放地址、獲取播放地址'),
      '訊息推播、推播通知、傳送播放內容、本機位址、播放網址、取得播放網址',
    );
    expect(
      uiTraditional('當前使用者、許可權、網絡、視頻、搜索、缓存、文件夹、默认'),
      '目前使用者、權限、網路、影片、搜尋、快取、資料夾、預設',
    );
    },
  );

  test('removes Dart Bad state prefixes from user-visible messages', () {
    expect(uiTraditional('Bad state: 密碼不正確'), '密碼不正確');
    expect(uiTraditional('Bad state: Bad state: 密碼不正確'), '密碼不正確');
    expect(uiTraditional('更新失敗：Bad state: 連線中斷'), '更新失敗：連線中斷');
  });

  test('normalizes Taiwan terms across settings and system prompts', () {
    expect(
      uiTraditional('默認、用戶、網絡、保存文件、視頻、播放源、文件夾、點擊、搜索、在線'),
      '預設、使用者、網路、儲存檔案、影片、播放來源、資料夾、點選、搜尋、線上',
    );
    expect(uiTraditional('自動識別設備'), '自動偵測裝置');
  });

  test('Traditional input can find a Simplified source title', () {
    const drama = Drama(
      id: 'test-drama',
      source: 'hongguo',
      title: '新剧里的霸总',
      description: '一场相遇改写命运',
      category: '真人剧',
    );

    expect(matchesDramaQuery(drama, '新劇'), isTrue);
    expect(matchesDramaQuery(drama, '霸總'), isTrue);
    expect(matchesDramaQuery(drama, '改寫命運'), isTrue);
  });

  test('sorts Simplified source season titles in natural order', () {
    const rows = [
      Drama(id: 'season-10', source: 'hongguo', title: '第10季'),
      Drama(id: 'season-2', source: 'hongguo', title: '第2季'),
    ];

    final sorted = sortCatalog(
      rows,
      const CatalogView(sort: CatalogSort.season),
    );

    expect(sorted.map((drama) => drama.id), ['season-2', 'season-10']);
  });

  test('sorts heat metrics even when the source uses Simplified units', () {
    const rows = [
      Drama(id: 'heat-2', source: 'hongguo', title: '短劇甲', heat: '2万'),
      Drama(id: 'heat-12', source: 'hongguo', title: '短劇乙', heat: '12万'),
    ];

    final sorted = sortCatalog(rows, const CatalogView(sort: CatalogSort.heat));

    expect(sorted.map((drama) => drama.id), ['heat-12', 'heat-2']);
  });

  test('uses Taiwan wording throughout source management terminology', () {
    expect(
      uiTraditional('番剧、动漫、缓存、文件夹、文件、密码、登录、账号、信息、连接、安装包'),
      '動漫連載、動漫、快取、資料夾、檔案、密碼、登入、帳號、資訊、連線、安裝檔',
    );
    expect(
      uiTraditional('番劇、動漫、緩存、文件夾、登錄、賬號、連接、安裝包'),
      '動漫連載、動漫、快取、資料夾、登入、帳號、連線、安裝檔',
    );
  });

  test('uses Taiwan wording for playback quality labels', () {
    expect(uiTraditional('清晰度、其他清晰度、高清'), '畫質、其他畫質選項、高畫質');
  });

  test('anime category is displayed as 動漫 for every source', () {
    // Chen 2026-12-20: 網站分類動漫必須顯示動漫，不得改成動畫，
    // and the rule covers all sources, not one whitelist.
    for (final source in ['duoduo', 'hongguo', 'huaduys', 'gimyai', 'maple', 'jable']) {
      expect(uiDramaCategory(source, '動畫'), '動漫', reason: source);
      expect(uiDramaCategory(source, '动画'), '動漫', reason: source);
      expect(uiDramaCategory(source, '動漫'), '動漫', reason: source);
      expect(uiDramaCategory(source, '动漫'), '動漫', reason: source);
    }
    // Compound names keep theirs.
    expect(uiDramaCategory('ikanbot', '日本動畫'), '日本動畫');
  });

  test('category chip keeps 動漫 through focus label conversion', () {
    expect(uiTraditional('動漫'), '動漫');
    expect(uiTraditional('动漫'), '動漫');
    expect(uiCatalogCategoryLabel('動漫'), '動漫');
    expect(uiCatalogCategoryLabel('动漫'), '動漫');
    expect(uiCatalogCategoryLabel('動畫'), '動漫');
    expect(uiCatalogCategoryLabel('电影'), '電影');
  });

  test('source names and descriptions use Taiwan Traditional Chinese', () {
    expect(SourceSite.allValues.map((source) => source.name).toList(), [
      '紅果',
      '韓小圈',
      '多多影視',
      '愛看機器人',
      '4K影視',
      '可可影視',
      '小鴨看看',
      '努努影院',
      'ppnix',
      'gimyai劇迷',
      '楓林網',
      '劇果',
      '野果',
      '禁果',
      '帝果',
      '黃果影片',
      '黃果 AI',
      'MissAV',
      'ppp',
      'madou',
      'chaoliu',
      'Jable',
      '7MMTV',
      '123AV',
      'rou',
      'XMOREX',
      'sex8zy',
      'GetAV',
      '5lxtv',
      'javrate',
      'huaduys',
      'xo',
      'shise',
      '黃果舊版',
      '黑桃',
      '鬼片',
      '極速追劇',
      '低端影視',
      '廠長資源',
      'hsck123',
      'hsck',
      '蛋蛋魔法',
      '好片嚴選',
      'SA影視',
      '劇場TV',
      '123Kubo',
      '黃豆',
    ]);
    expect(SourceSite.duoduo.description, '電影 · 電視劇 · 動漫 · 綜藝');
    expect(SourceSite.ikanbot.name, '愛看機器人');
    expect(SourceSite.fourkvm.name, '4K影視');
    expect(SourceSite.kkys.name, '可可影視');
    expect(SourceSite.fourkvm.description, '電影 · 電視劇 · 動漫');
    expect(SourceSite.byId('jisuzhuiju').name, '極速追劇');
    expect(SourceSite.isLegacyRecordOnly('jisuzhuiju'), isTrue);
    expect(SourceSite.byId('huangdou').name, '黃豆');
    expect(SourceSite.isLegacyRecordOnly('huangdou'), isTrue);
    expect(SourceSite.isAvailable('huangdou'), isFalse);
    expect(SourceSite.kkys.description, '電影 · 連續劇 · 動漫 · 綜藝 · 短劇');
    expect(SourceSite.hanxiaoquan.description, '韓劇 · 韓國電影 · 綜藝節目 · 動漫');
  });

  test('uses Taiwan wording for QR code terminology', () {
    expect(uiTraditional('二維碼、掃碼、手機'), 'QR Code、掃描、手機');
  });

  test(
    'converts official season labels and returned metadata to Taiwan Traditional Chinese',
    () {
    final season = DramaSeason.fromJson({
      'drama': {
        'id': 'hongguo:7628202881140657177',
        'source': 'hongguo',
        'sourceId': '7628202881140657177',
        'title': '万妖图录传第二季',
        'description': '即将上线',
        'episodes': 53,
      },
      'number': 2,
      'label': '第2季',
      'subtitle': '即将上线 · 共53集 · 435万热度',
      'upcoming': false,
      'playable': true,
    });

    expect(uiTraditional(season.drama.title), '萬妖圖錄傳第二季');
    expect(uiTraditional(season.drama.description), '即將上線');
      expect(uiTraditional(season.subtitle), '即將上線 · 共53集 · 435萬熱度');
    expect(season.number, 2);
    expect(season.playable, isTrue);
    },
  );

  test('keeps source identifiers and Latin labels untouched', () {
    expect(uiTraditional('hongguo-hot / D TV / AI'), 'hongguo-hot / D TV / AI');
  });

  test('keeps 面人 as face in titles, 麵人 only for dough figurines', () {
    expect(uiTraditional('泥面人'), '泥面人');
    expect(uiTraditional('泥麵人'), '泥面人');
    expect(uiTraditional('捏面人'), '捏麵人');
    expect(uiTraditional('面条'), '麵條');
    expect(uiTraditional('皇后、太后、头发、公里'), '皇后、太后、頭髮、公里');
  });
}
