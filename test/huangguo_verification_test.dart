import 'package:flutter_test/flutter_test.dart';

import 'package:hgtv/human_verification.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/models.dart';

// 黃果影片 (Chen 2026-12-24 screenshot): native detail answered
// 「huangguo.video HTTP 403：片源要求瀏覽器驗證，請在 50 秒後
// 重試」. It joins the in-app human-verification path like
// gimyai: direct selection verifies then auto-loads the
// catalog, 全部站源 prompts only for enabled sources, and
// catalog/detail/playback parse inside the verified WebView.
// The site is 403-walled from the build network, so every
// shape here mirrors the native provider's evidenced spec
// and stays device-pending.
void main() {
  final config = humanVerificationConfigs['huangguo-video']!;

  test('registry: WebView catalog, /videos landing, detail shapes', () {
    expect(sourceNeedsHumanVerification('huangguo-video'), isTrue);
    expect(sourceCatalogInWebView('huangguo-video'), isTrue);
    expect(config.name, '黃果影片');
    expect(config.url, 'https://huangguo.video/videos');
    expect(config.categories.map((c) => c.name), ['全部']);
    // Saved identities rebuild verbatim; bare codes are series.
    expect(
      config.detailUrl('series/abc123'),
      'https://huangguo.video/series/abc123',
    );
    expect(
      config.detailUrl('video/xyz9'),
      'https://huangguo.video/video/xyz9',
    );
    expect(config.detailUrl('abc123'), 'https://huangguo.video/series/abc123');
    expect(config.hostAllowed('huangguo.video'), isTrue);
    expect(config.hostAllowed('evil.example'), isFalse);
  });

  test('全部站源 reminder: only enabled 黃果影片 prompts', () {
    // Chen 2026-12-23 clarification, restated: advanced source
    // not enabled -> never listed; enabled + unverified ->
    // listed (and walked by the sequential queue).
    expect(
      verificationPromptEligible(['huangguo-video'], {'gimyai', 'ppnix'}),
      isEmpty,
    );
    expect(
      verificationPromptEligible(
        ['huangguo-video', 'gimyai'],
        {'huangguo-video'},
      ),
      ['huangguo-video'],
    );
    final queue = VerificationQueue(['huangguo-video', 'gimyai']);
    expect(queue.currentId, 'huangguo-video');
    expect(queue.advance(), 'gimyai');
    expect(queue.advance(), isNull);
  });

  test('chips: 全部 plus harvested category ids, filters never chip', () {
    final rows = [
      {'name': '全部', 'url': 'https://huangguo.video/videos'},
      {'name': '都市', 'url': 'https://huangguo.video/videos?category=3'},
      {
        'name': '古裝',
        'url': 'https://huangguo.video/videos?category=5&sort=hot&page=1',
      },
      {'name': '熱門', 'url': 'https://huangguo.video/videos?sort=hot'},
      {'name': '甜寵', 'url': 'https://huangguo.video/videos?tag=tianchong'},
      {'name': '下一頁', 'url': 'https://huangguo.video/videos?page=2'},
      {'name': '外站', 'url': 'https://evil.example/videos?category=9'},
      {'name': '黃果影片', 'url': 'https://huangguo.video/videos?category=1'},
      // Language switcher (Chen 2026-12-30): 簡/繁/EN are
      // mistaken categories, never chips.
      {'name': '簡', 'url': 'https://huangguo.video/videos?category=91'},
      {'name': '繁', 'url': 'https://huangguo.video/videos?category=92'},
      {'name': 'EN', 'url': 'https://huangguo.video/videos?category=93'},
    ];
    final categories = verificationSiteCategories(config, rows);
    expect(categories.map((c) => c.name), ['全部', '都市', '古裝']);
    expect(categories[1].url, 'https://huangguo.video/videos?category=3');
    // Chip identity is the category alone; a riding default
    // sort/page is stripped.
    expect(categories[2].url, 'https://huangguo.video/videos?category=5');
    expect(
      verificationIsCategoryUrl(
        config,
        'https://huangguo.video/videos?tag=x',
      ),
      isFalse,
    );
    // Empty harvest keeps the 全部 seed (no adoption).
    expect(verificationSiteCategories(config, const []), isEmpty);
  });

  test('排序與篩選: harvested sort/tag inside the selected category', () {
    final rows = [
      {'name': '熱門', 'url': 'https://huangguo.video/videos?sort=hot'},
      {'name': '最新', 'url': 'https://huangguo.video/videos?order=new'},
      {'name': '都市', 'url': 'https://huangguo.video/videos?tag=dushi'},
      {'name': '都市重複', 'url': 'https://huangguo.video/videos?tags=dushi'},
      {'name': '分類', 'url': 'https://huangguo.video/videos?category=3'},
      {'name': '外站', 'url': 'https://evil.example/videos?sort=hot'},
      {'name': '壞值', 'url': 'https://huangguo.video/videos?sort=../x'},
    ];
    final groups = verificationHuangguoFilterGroups(
      config,
      rows,
      selectedCategoryUrl: 'https://huangguo.video/videos?category=3',
    );
    expect(groups.map((g) => g.$1), ['排序', '標籤']);
    expect(groups[0].$2.map((o) => o.name), ['全部', '熱門', '最新']);
    expect(
      groups[0].$2[1].url,
      'https://huangguo.video/videos?category=3&sort=hot',
    );
    expect(groups[0].$2[0].url, 'https://huangguo.video/videos?category=3');
    expect(groups[1].$2.map((o) => o.name), ['全部', '都市']);
    expect(
      groups[1].$2[1].url,
      'https://huangguo.video/videos?category=3&tag=dushi',
    );
    expect(verificationHuangguoFilterGroups(config, const []), isEmpty);
  });

  test('catalog cards: series/video works only, count not fabricated', () {
    expect(
      isVerificationCatalogCard(
        '妖孽小村醫',
        'https://huangguo.video/series/abc123/',
      ),
      isTrue,
    );
    expect(
      isVerificationCatalogCard('單集', 'https://huangguo.video/video/xyz9'),
      isTrue,
    );
    expect(
      isVerificationCatalogCard('都市', 'https://huangguo.video/videos?category=3'),
      isFalse,
    );
    expect(
      isVerificationCatalogCard('熱門', 'https://huangguo.video/videos?sort=hot'),
      isFalse,
    );
    final drama = verificationCardDrama(
      config,
      const VerificationCard(
        '妖孽小村醫',
        'https://huangguo.video/series/abc123/',
        'https://img.example/abc.jpg',
        duration: '更新至 12 集',
      ),
    );
    expect(drama.id, 'huangguo-video:series/abc123');
    expect(drama.episodes, 12);
    final unknown = verificationCardDrama(
      config,
      const VerificationCard(
        '妖孽小村醫',
        'https://huangguo.video/series/abc123',
        '',
      ),
    );
    expect(unknown.episodes, 0);
  });

  test('native 403 detail routes to WebView, other failures do not', () {
    expect(
      verificationDetailNeedsWebView(
        'huangguo-video',
        'huangguo.video HTTP 403：片源要求瀏覽器驗證，目前的要求無法通過，請在 50 秒後重試',
      ),
      isTrue,
    );
    expect(
      verificationDetailNeedsWebView('huangguo-video', '連線逾時，請稍後重試'),
      isFalse,
    );
    // Jable/shise keep their exact previous behavior.
    expect(verificationDetailNeedsWebView('jable', 'HTTP 403 瀏覽器驗證'), isFalse);
    expect(verificationDetailNeedsWebView('shise', 'HTTP 403 瀏覽器驗證'), isFalse);
  });

  const fallback = Drama(
    id: 'huangguo-video:series/abc123',
    source: 'huangguo-video',
    sourceId: 'series/abc123',
    title: '妖孽小村醫',
    cover: 'https://img.example/card.jpg',
    episodes: 12,
    category: '黃果影片',
  );

  Map<String, dynamic> extraction({
    bool challenge = false,
    String url = 'https://huangguo.video/series/abc123/',
    String canonical = 'https://huangguo.video/series/abc123',
    List<dynamic>? episodes,
    String dataHls = '',
  }) => {
    'url': url,
    'challenge': challenge,
    'title': '妖孽小村醫 - 黃果影片',
    'covers': ['https://img.example/detail.jpg'],
    'description': '簡介',
    'canonical': canonical,
    'episodes':
        episodes ??
        [
          {
            'label': '第2集',
            'url': 'https://huangguo.video/video/ep2/',
            'vip': true,
          },
          {'label': '第1集', 'url': 'https://huangguo.video/video/ep1/'},
          // Related-work anchor without a number drops when
          // numbered episodes exist (native rule).
          {'label': '相關推薦', 'url': 'https://huangguo.video/video/other9/'},
          {'label': '第3集', 'url': 'https://evil.example/video/ep3/'},
        ],
    'dataHls': dataHls,
    'tags': ['都市', '甜寵'],
  };

  test('WebView detail: bound episodes, order, VIP, poster', () {
    final parsed = verificationHuangguoWebDetail(extraction(), fallback)!;
    expect(parsed.detail.drama.title, '妖孽小村醫');
    expect(parsed.detail.drama.cover, 'https://img.example/detail.jpg');
    expect(parsed.detail.drama.sourceId, 'series/abc123');
    expect(parsed.detail.episodes.map((e) => e.number), [1, 2]);
    expect(parsed.detail.episodes[0].raw['pageUrl'],
        'https://huangguo.video/video/ep1');
    expect(parsed.detail.episodes[1].vip, isTrue);
    expect(parsed.detail.episodes[0].vip, isFalse);
  });

  test('WebView detail: challenge / wrong work / shell keep waiting', () {
    expect(
      verificationHuangguoWebDetail(extraction(challenge: true), fallback),
      isNull,
    );
    expect(
      verificationHuangguoWebDetail(
        extraction(url: 'https://huangguo.video/series/other9/'),
        fallback,
      ),
      isNull,
    );
    // series and video codes are different works.
    expect(
      verificationHuangguoWebDetail(
        extraction(url: 'https://huangguo.video/video/abc123/'),
        fallback,
      ),
      isNull,
    );
    expect(
      verificationHuangguoWebDetail(
        extraction(canonical: 'https://huangguo.video/series/other9'),
        fallback,
      ),
      isNull,
    );
    // Series shell: no anchors, no data-hls yet.
    expect(
      verificationHuangguoWebDetail(extraction(episodes: const []), fallback),
      isNull,
    );
    // Series page carrying only data-hls is one episode.
    final single = verificationHuangguoWebDetail(
      extraction(episodes: const [], dataHls: 'https://cdn.example/x.m3u8'),
      fallback,
    )!;
    expect(single.detail.episodes.length, 1);
    expect(single.detail.episodes.single.raw['pageUrl'],
        'https://huangguo.video/series/abc123');
  });

  test('WebView detail: single video work', () {
    const videoFallback = Drama(
      id: 'huangguo-video:video/xyz9',
      source: 'huangguo-video',
      sourceId: 'video/xyz9',
      title: '單集作品',
      category: '黃果影片',
    );
    final parsed = verificationHuangguoWebDetail(
      extraction(
        url: 'https://huangguo.video/video/xyz9/',
        canonical: 'https://huangguo.video/video/xyz9',
        episodes: const [],
        dataHls: 'https://cdn.example/x.m3u8',
      ),
      videoFallback,
    )!;
    expect(parsed.detail.episodes.length, 1);
    expect(parsed.detail.episodes.single.raw['pageUrl'],
        'https://huangguo.video/video/xyz9');
  });

  test('playback opens the selected episode page, never episode 1', () {
    expect(
      verificationEpisodePageUrl(
        'huangguo-video',
        'https://huangguo.video/video/ep2',
      ),
      'https://huangguo.video/video/ep2',
    );
    expect(
      verificationEpisodePageUrl(
        'huangguo-video',
        'https://huangguo.video/series/abc123',
      ),
      '',
    );
    expect(
      verificationEpisodePageUrl('huangguo-video', 'https://evil.example/video/ep2'),
      '',
    );
    // 5lxtv shape unchanged.
    expect(
      verificationEpisodePageUrl('5lxtv', 'https://5lxtv.com/videos/abc'),
      'https://5lxtv.com/videos/abc',
    );
  });

  test('catalog card opens the real detail, not a local single episode', () {
    // Chen 2026-12-24 device: 黃果影片 解析失敗 無法播放. The
    // catalog card opened DetailScreen through the local
    // single-episode repository, so the WebView detail parse
    // was unreachable from the catalog and play opened the
    // streamless /series/ page. Like gimyai, the card must
    // go through the real repository: native detail first,
    // a 403 wall into the WebView detail parse.
    expect(verificationDetailUsesRealRepository('huangguo-video'), isTrue);
    expect(verificationDetailUsesRealRepository('gimyai'), isTrue);
    // Verified local-detail paths stay untouched.
    expect(verificationDetailUsesRealRepository('jable'), isFalse);
    expect(verificationDetailUsesRealRepository('ppnix'), isFalse);
    expect(
      verificationDetailNeedsWebView(
        'huangguo-video',
        'huangguo.video HTTP 403：片源要求瀏覽器驗證，請在 50 秒後重試',
      ),
      isTrue,
    );
    expect(
      verificationDetailNeedsWebView('huangguo-video', '連線逾時'),
      isFalse,
    );
  });

  test('search listing and pagination keep listing identity', () {
    expect(
      verificationIsSearchListingUrl(
        config,
        'https://huangguo.video/videos?q=妖孽',
      ),
      isTrue,
    );
    expect(
      verificationIsSearchListingUrl(
        config,
        'https://huangguo.video/videos?category=3',
      ),
      isFalse,
    );
    // Filtered listing pages within itself, never into the
    // unfiltered catalog.
    expect(
      verificationSameListing(
        'https://huangguo.video/videos?category=3&sort=hot&page=2',
        'https://huangguo.video/videos?category=3&sort=hot',
      ),
      isTrue,
    );
    expect(
      verificationSameListing(
        'https://huangguo.video/videos?category=3&page=2',
        'https://huangguo.video/videos?category=3&sort=hot',
      ),
      isFalse,
    );
    expect(
      verificationNextPageUrl(
        config,
        'https://huangguo.video/videos?category=3&sort=hot',
        2,
      ),
      'https://huangguo.video/videos?category=3&sort=hot&page=2',
    );
    // A stale unfiltered page must not satisfy a filter switch.
    expect(
      verificationExtractionMatchesTarget(
        config,
        {'url': 'https://huangguo.video/videos?category=3'},
        'https://huangguo.video/videos?category=3&sort=hot',
        1,
      ),
      isFalse,
    );
  });
}
