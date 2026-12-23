import 'package:flutter_test/flutter_test.dart';

import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/models.dart';

// supjav (Chen 2026-12-23 screenshot): the detail layer
// answered「SupJav 作品詳情讀取失敗：supjav.com HTTP 403：
// 片源要求瀏覽器驗證，目前的要求無法通過，請在 46 秒後重試」
// and dead-ended at 暫時無法播放. Like gimyai's catalog/detail
// verification, the detail must open the in-app WebView, let
// the user pass verification personally, then auto-continue —
// never a retry-seconds message. Jable stays untouched.
void main() {
  const fallback = Drama(
    id: 'supjav:479962.html',
    source: 'supjav',
    sourceId: '479962.html',
    title: 'DLDSS-600 人妻被鄰居爸爸們盯上了',
    cover: 'https://img.example/card.jpg',
    episodes: 1,
  );

  Map<String, dynamic> extraction({
    bool challenge = false,
    String url = 'https://supjav.com/zh/479962.html',
    String ogTitle = 'DLDSS-600 人妻被鄰居爸爸們盯上了 - SupJav',
    int serverCount = 3,
  }) => {
    'url': url,
    'challenge': challenge,
    'ogTitle': ogTitle,
    'h1Title': '',
    'documentTitle': ogTitle,
    'covers': [
      'https://supjav.com/static/placeholder.jpg',
      'https://img.example/detail-poster.jpg',
    ],
    'description': '作品簡介',
    'serverCount': serverCount,
  };

  test('native 403 verification detail routes to WebView, others do not', () {
    expect(
      verificationDetailNeedsWebView(
        'supjav',
        'SupJav 作品詳情讀取失敗：supjav.com HTTP 403：'
            '片源要求瀏覽器驗證，目前的要求無法通過，請在 46 秒後重試',
      ),
      isTrue,
    );
    expect(
      verificationDetailNeedsWebView('supjav', 'supjav.com HTTP 403'),
      isTrue,
    );
    expect(verificationDetailNeedsWebView('supjav', '連線逾時，請稍後重試'), isFalse);
    expect(verificationDetailNeedsWebView('supjav', '作品識別碼無效'), isFalse);
    // Jable is device-verified as-is and never reroutes.
    expect(verificationDetailNeedsWebView('jable', 'HTTP 403 瀏覽器驗證'), isFalse);
    expect(verificationDetailNeedsWebView('maple', 'HTTP 403 瀏覽器驗證'), isFalse);
  });

  test('canonical identity covers every evidenced supjav shape', () {
    expect(verificationSupjavCanonicalId('479962.html'), '479962.html');
    expect(verificationSupjavCanonicalId('/zh/479962.html'), '479962.html');
    expect(
      verificationSupjavCanonicalId('https://supjav.com/ja/479962.html'),
      '479962.html',
    );
    expect(verificationSupjavCanonicalId('video/abc-123'), 'video/abc-123');
    expect(verificationSupjavCanonicalId('en/video/abc-123/'), 'video/abc-123');
    expect(verificationSupjavCanonicalId('abc-123'), 'video/abc-123');
    expect(
      verificationSupjavCanonicalId('video.php?slug=abc-123'),
      'video.php?slug=abc-123',
    );
    expect(
      verificationSupjavCanonicalId(
        'https://supjav.com/zh/video.php?slug=abc-123',
      ),
      'video.php?slug=abc-123',
    );
    // Catalog/category/search paths are not works.
    expect(verificationSupjavCanonicalId('zh/'), '');
    expect(verificationSupjavCanonicalId('zh/popular'), '');
    expect(verificationSupjavCanonicalId('zh/category/amateur'), '');
    expect(verificationSupjavCanonicalId(''), '');
  });

  test('web detail binds to the requested work and auto-loads', () {
    final parsed = verificationSupjavWebDetail(extraction(), fallback)!;
    expect(parsed.detail.drama.id, 'supjav:479962.html');
    expect(parsed.detail.drama.sourceId, '479962.html');
    expect(parsed.detail.drama.title, 'DLDSS-600 人妻被鄰居爸爸們盯上了');
    expect(parsed.detail.drama.cover, 'https://img.example/detail-poster.jpg');
    expect(parsed.detail.episodes.length, 1);
    expect(parsed.detail.episodes.single.title, '正片');
    expect(
      parsed.detail.episodes.single.raw['pageUrl'],
      'https://supjav.com/zh/479962.html',
    );
    expect(parsed.seasonCandidates, isEmpty);
  });

  test('web detail waits through challenge and shell, rejects other works', () {
    // Challenge page shares the detail address: keep waiting
    // with the WebView uncovered, never parse it as a detail.
    expect(
      verificationSupjavWebDetail(extraction(challenge: true), fallback),
      isNull,
    );
    // Shell still rendering: no title, no SERVER controls yet.
    expect(
      verificationSupjavWebDetail(
        extraction(ogTitle: '', serverCount: 0),
        fallback,
      ),
      isNull,
    );
    // Another work's page / a catalog redirect never binds here.
    expect(
      verificationSupjavWebDetail(
        extraction(url: 'https://supjav.com/zh/123456.html'),
        fallback,
      ),
      isNull,
    );
    expect(
      verificationSupjavWebDetail(
        extraction(url: 'https://supjav.com/zh/popular'),
        fallback,
      ),
      isNull,
    );
    expect(
      verificationSupjavWebDetail(
        extraction(url: 'https://evil.example/zh/479962.html'),
        fallback,
      ),
      isNull,
    );
  });

  test('video slug shape parses and keeps the card identity', () {
    const slugFallback = Drama(
      id: 'supjav:video/abc-123',
      source: 'supjav',
      sourceId: 'video/abc-123',
      title: 'ABC-123 作品',
      episodes: 1,
    );
    final parsed = verificationSupjavWebDetail(
      extraction(url: 'https://supjav.com/zh/video/abc-123'),
      slugFallback,
    )!;
    expect(parsed.detail.drama.id, 'supjav:video/abc-123');
    expect(
      parsed.detail.episodes.single.raw['pageUrl'],
      'https://supjav.com/zh/video/abc-123',
    );
  });

  test('direct play url only for canonical supjav works', () {
    expect(
      verificationSupjavDirectPlayUrl(fallback),
      'https://supjav.com/zh/479962.html',
    );
    expect(
      verificationSupjavDirectPlayUrl(
        const Drama(
          id: 'supjav:/zh/479962.html',
          source: 'supjav',
          sourceId: '/zh/479962.html',
          title: 'x',
        ),
      ),
      'https://supjav.com/zh/479962.html',
    );
    // Jable and identity-less records keep their native path.
    expect(
      verificationSupjavDirectPlayUrl(
        const Drama(
          id: 'jable:abc',
          source: 'jable',
          sourceId: 'abc',
          title: 'x',
        ),
      ),
      '',
    );
    expect(
      verificationSupjavDirectPlayUrl(
        const Drama(id: 'supjav:', source: 'supjav', title: 'x'),
      ),
      '',
    );
    expect(
      verificationSupjavDirectPlayUrl(
        const Drama(
          id: 'gimyai:12345',
          source: 'gimyai',
          sourceId: '12345',
          title: 'x',
        ),
      ),
      '',
    );
  });

  test('extract script proves the work page, not a turnstile widget', () {
    // A loaded detail page embedding a turnstile widget is not
    // a challenge once SERVER controls render; DOWNLOAD-zone
    // shadow controls never count as servers.
    expect(
      verificationSupjavDetailExtractScript,
      contains('serverCount === 0'),
    );
    expect(verificationSupjavDetailExtractScript, contains('download'));
    expect(
      verificationSupjavDetailExtractScript,
      contains('.btn-server[data-link]'),
    );
  });
}
