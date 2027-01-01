// KKYS （可可影視， kkys20.com) module for Hopeapp.
// MacCMS-style HTML scraping (api.php provide API is 403-disabled).
// Playback: the play page embeds `playSource = { src: "<signed m3u8>",
// type: "application/x-mpegURL" }` in an inline script; the site signs
// the URL server-side per page load (sign + timestamp query), so
// resolveMedia just extracts it at play time — no key material here.
// kkys24.com fronts datacenter IPs with a "cdndefend" JS PoW challenge
// (HTTP 850); kkys20.com serves plain HTML. If a challenge page is ever
// returned, fetchHtml throws CF_CHALLENGE so the app's browserFetch
// self-heal can offer in-app verification.
var SITE = "https://www.kkys25.com";
var COVER_HOST = "https://vres.crw279.com";
var USER_AGENT = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36";

var CATEGORIES = [
  { id: "1", name: "電影" },
  { id: "2", name: "連續劇" },
  { id: "3", name: "動漫" },
  { id: "4", name: "綜藝紀錄" },
  { id: "6", name: "短劇" }
];

// Site-wide source id for the APP-only 4K line: its web play page shows
// "当前线路仅供APP端观看" and carries no usable playSource, so it is
// deprioritised when picking chapters / fallbacks.
var APP_ONLY_SID = "35";

function decodeHtml(text) {
  if (!text) {
    return "";
  }
  var value = String(text);
  value = value.replace(/&amp;/g, "&").replace(/&lt;/g, "<").replace(/&gt;/g, ">");
  value = value.replace(/&quot;/g, "\"").replace(/&#39;/g, "'").replace(/&#43;/g, "+");
  value = value.replace(/&nbsp;/g, " ");
  return value.trim();
}

function stripTags(text) {
  return decodeHtml(String(text || "").replace(/<[^>]+>/g, " ")).replace(/\s+/g, " ").trim();
}

function isChallenge(status, body) {
  if (status === 850) {
    return true;
  }
  var head = String(body || "").slice(0, 16384);
  return head.indexOf("cdndefend") >= 0 || head.indexOf("Protected by cdndefend") >= 0;
}

// Multi-domain real-time failover (Chen 2026-12-30): the site
// answers on several approved domains; when one is busy
// (transport failure, timeout, 5xx, or a challenge page) the same
// path is retried at once on the next domain instead of failing
// the whole catalog/detail/play resolve. kkys24 fronts some
// networks with cdndefend, so it goes last; if every domain
// challenges, the formal CF_CHALLENGE error still surfaces for
// in-app human verification. The domain that last answered is
// remembered for 10 minutes and tried first.
// Order by measured page latency (2026-12-30: kkys25/kkys01
// ~1.2s, kkys20 ~8s for the identical catalog page): a slow
// domain that eventually answers never triggered failover, so
// starting on the slowest domain made every catalog/detail
// wait. kkys01 serves byte-identical catalog pages.
var SITE_DOMAINS = [
  "https://www.kkys25.com",
  "https://www.kkys01.com",
  "https://www.kkys20.com",
  "https://www.kkys26.com",
  "https://www.kkys24.com"
];

function siteDomainOf(url) {
  for (var i = 0; i < SITE_DOMAINS.length; i++) {
    if (String(url).indexOf(SITE_DOMAINS[i]) === 0) return SITE_DOMAINS[i];
  }
  return "";
}

function fetchHtmlOnce(url, referer, timeoutMs) {
  var res = host.fetch({
    url: url,
    headers: { Referer: referer || SITE + "/", "User-Agent": USER_AGENT },
    timeoutMs: timeoutMs || 25000,
    limit: 6 * 1024 * 1024,
    acceptStatus: [400, 403, 404, 500, 850]
  });
  var body = String(res.body || "");
  if (isChallenge(res.status, body)) {
    throw new Error("可可影視 CF_CHALLENGE：站點要求人機驗證，請完成人機驗證後重試");
  }
  // An error page must never be parsed as content: a 403/404 body has
  // no cards or playSource, and silently returning it turned a dead
  // line into a confusing empty result instead of a line failure the
  // host fallback can route around.
  if (res.status >= 400) {
    var failure = new Error("可可影視請求失敗：HTTP " + res.status);
    failure.status = res.status;
    throw failure;
  }
  return body;
}

function fetchHtml(url, referer, timeoutMs) {
  var domain = siteDomainOf(url);
  if (!domain) return fetchHtmlOnce(url, referer, timeoutMs);
  var path = String(url).slice(domain.length);
  var order = SITE_DOMAINS.slice();
  try {
    var preferred = host.cacheGet("kkys:site-domain");
    var at = order.indexOf(preferred);
    if (at > 0) order = [preferred].concat(order.slice(0, at), order.slice(at + 1));
  } catch (ignored) {}
  var lastError = null;
  var sawChallenge = false;
  for (var i = 0; i < order.length; i++) {
    var candidate = order[i] + path;
    var candidateReferer = referer;
    var refererDomain = referer ? siteDomainOf(referer) : "";
    if (refererDomain) candidateReferer = order[i] + String(referer).slice(refererDomain.length);
    try {
      // Bounded per-domain wait so a busy domain fails over in
      // real time instead of holding the page for 25s.
      var budget = Math.min(timeoutMs || 25000, i === 0 ? 8000 : 6000);
      var startedAt = Date.now();
      var body = fetchHtmlOnce(candidate, candidateReferer, budget);
      // Remember only a domain that answered promptly; a slow
      // success must not pin the next pages to the slow domain.
      if (Date.now() - startedAt < 4000) {
        try { host.cacheSet("kkys:site-domain", order[i], 10 * 60 * 1000); } catch (ignored) {}
      }
      return body;
    } catch (error) {
      lastError = error;
      var message = String((error && error.message) || error || "");
      if (message.indexOf("CF_CHALLENGE") >= 0) {
        sawChallenge = true;
        continue;
      }
      // A definitive client answer (404 etc.) is the same on
      // every domain; only busy/transport/5xx failures switch.
      if (error && error.status >= 400 && error.status < 500) throw error;
    }
  }
  if (sawChallenge && lastError &&
      String(lastError.message || "").indexOf("CF_CHALLENGE") < 0) {
    throw new Error("可可影視 CF_CHALLENGE：站點要求人機驗證，請完成人機驗證後重試");
  }
  throw lastError;
}

function extract(pattern, text, index) {
  var match = new RegExp(pattern).exec(text);
  return match ? decodeHtml(match[index || 1]) : "";
}

function validCategory(category) {
  for (var i = 0; i < CATEGORIES.length; i++) {
    if (CATEGORIES[i].id === String(category)) {
      return true;
    }
  }
  return false;
}

function categoryName(category) {
  for (var i = 0; i < CATEGORIES.length; i++) {
    if (CATEGORIES[i].id === String(category)) {
      return CATEGORIES[i].name;
    }
  }
  return "";
}

function categories() {
  return CATEGORIES.slice();
}

function absCover(raw) {
  var value = decodeHtml(raw || "");
  if (!value) {
    return "";
  }
  if (/^https?:\/\//.test(value)) {
    return value;
  }
  if (value.charAt(0) === "/") {
    return COVER_HOST + value;
  }
  return value;
}

// List/search cards: <a class="v-item" href="/detail/{id}.html"> with a
// lazyload cover (real cover is the /vod1/... data-original, the other
// img is a placeholder), visible .v-item-title (hidden decoys carry
// display:none), remark in .v-item-bottom.
function cardsFromHtml(html, category) {
  var items = [];
  var seen = {};
  var pattern = /<a href="\/detail\/(\d+)\.html" class="v-item">([\s\S]*?)<\/a>/g;
  var match;
  while ((match = pattern.exec(html)) !== null) {
    var sourceId = match[1];
    if (seen[sourceId]) {
      continue;
    }
    seen[sourceId] = true;
    var inner = match[2];
    var cover = "";
    var imgPattern = /data-original="([^"]+)"/g;
    var imgMatch;
    while ((imgMatch = imgPattern.exec(inner)) !== null) {
      if (imgMatch[1].indexOf("/vod1/") >= 0) {
        cover = absCover(imgMatch[1]);
        break;
      }
    }
    var title = "";
    var titlePattern = /<div class="v-item-title"([^>]*)>([^<]+)<\/div>/g;
    var titleMatch;
    while ((titleMatch = titlePattern.exec(inner)) !== null) {
      if (titleMatch[1].indexOf("display: none") >= 0 || titleMatch[1].indexOf("display:none") >= 0) {
        continue;
      }
      title = decodeHtml(titleMatch[2]);
      break;
    }
    if (!title) {
      continue;
    }
    var remark = extract("<div class=\"v-item-bottom\">[\\s\\S]{0,200}?<span>\\s*([^<]+?)\\s*</span>", inner);
    items.push({
      id: host.dramaId(sourceId),
      source: host.source,
      sourceId: sourceId,
      title: title,
      name: title,
      cover: cover,
      remark: remark,
      categoryName: categoryName(category)
    });
  }
  // Search results use a different card: a.search-result-item with the
  // title in the cover img's alt attribute.
  var searchPattern = /<a href="\/detail\/(\d+)\.html" class="search-result-item">([\s\S]*?)<\/a>/g;
  while ((match = searchPattern.exec(html)) !== null) {
    var sId = match[1];
    if (seen[sId]) {
      continue;
    }
    seen[sId] = true;
    var sInner = match[2];
    var sTitle = extract("<img[^>]*alt=\"([^\"]+)\"", sInner);
    if (!sTitle) {
      continue;
    }
    var sCover = "";
    var sImgPattern = /data-original="([^"]+)"/g;
    var sImgMatch;
    while ((sImgMatch = sImgPattern.exec(sInner)) !== null) {
      if (sImgMatch[1].indexOf("/vod1/") >= 0) {
        sCover = absCover(sImgMatch[1]);
        break;
      }
    }
    var sRemark = extract("search-result-item-header\">\\s*<div>([^<]+)</div>", sInner);
    items.push({
      id: host.dramaId(sId),
      source: host.source,
      sourceId: sId,
      title: sTitle,
      name: sTitle,
      cover: sCover,
      remark: sRemark,
      categoryName: categoryName(category)
    });
  }
  return items;
}

function filterPick(filters, id) {
  if (!filters) {
    return "";
  }
  var value = filters[id];
  if (value === undefined || value === null) {
    return "";
  }
  return String(value).trim();
}

// /show/{tid}-{type}-{area}-{lang}-{year}-{sort}-{page}.html
function showUrl(category, page, filters) {
  var segments = [
    String(category),
    filterPick(filters, "type"),
    filterPick(filters, "area"),
    filterPick(filters, "lang"),
    filterPick(filters, "year"),
    filterPick(filters, "sort"),
    String(page)
  ];
  var encoded = segments.map(function (segment) {
    return segment ? encodeURIComponent(segment) : "";
  });
  return SITE + "/show/" + encoded.join("-") + ".html";
}

function filters(category) {
  var groups = [
    {
      id: "sort",
      name: "排序",
      options: [
        { id: "", name: "預設" },
        { id: "1", name: "綜合" },
        { id: "2", name: "最新" },
        { id: "3", name: "最熱" },
        { id: "4", name: "評分" }
      ]
    }
  ];
  if (!validCategory(category)) {
    return groups;
  }
  var html = "";
  try {
    html = fetchHtml(showUrl(category, 1, null));
  } catch (error) {
    return groups;
  }
  if (!html) {
    return groups;
  }
  var rowPattern = /<strong>([^：:<]+)[:：]<\/strong>([\s\S]*?)<\/div>\s*<\/div>/g;
  var rowMatch;
  while ((rowMatch = rowPattern.exec(html)) !== null) {
    var label = stripTags(rowMatch[1]);
    var body = rowMatch[2];
    var groupId = "";
    var segmentIndex = -1;
    if (label === "類型" || label === "类型") {
      groupId = "type";
      segmentIndex = 1;
    } else if (label === "地區" || label === "地区") {
      groupId = "area";
      segmentIndex = 2;
    } else if (label === "語言" || label === "语言") {
      groupId = "lang";
      segmentIndex = 3;
    } else if (label === "年份") {
      groupId = "year";
      segmentIndex = 4;
    } else {
      continue;
    }
    var options = [{ id: "", name: "全部" }];
    var seen = { "": true };
    var linkPattern = /<a href="\/show\/([^"]+)\.html"[^>]*>([^<]+)<\/a>/g;
    var linkMatch;
    while ((linkMatch = linkPattern.exec(body)) !== null) {
      var segments = linkMatch[1].split("-");
      var value = "";
      try {
        value = decodeURIComponent(segments[segmentIndex] || "");
      } catch (error) {
        value = segments[segmentIndex] || "";
      }
      var name = decodeHtml(linkMatch[2]);
      if (!value || seen[value] || name === "全部") {
        continue;
      }
      seen[value] = true;
      options.push({ id: value, name: name });
    }
    if (options.length > 1) {
      groups.push({ id: groupId, name: label, options: options });
    }
  }
  return groups;
}

function catalogPage(page, category, filters) {
  if (!validCategory(category)) {
    throw new Error("可可影視分類無效，請重新整理分類");
  }
  var current = page > 0 ? page : 1;
  var html = fetchHtml(showUrl(category, current, filters));
  var items = cardsFromHtml(html, category);
  var hasMore = items.length > 0 && html.indexOf("下一页") >= 0;
  return { items: items, hasMore: hasMore };
}

// Search needs the rotating `t` token that the site embeds in its own
// search links (hot-search anchors on every page). Scrape + cache it.
function searchToken() {
  try {
    var cached = host.cacheGet("kkys:search-t");
    if (typeof cached === "string" && cached) {
      return cached;
    }
  } catch (error) {}
  var html = fetchHtml(SITE + "/");
  var match = /\/search\?k=[^"]*?t=([^"&]+)/.exec(html);
  var token = match ? match[1] : "";
  if (token) {
    try {
      host.cacheSet("kkys:search-t", token, 5 * 60 * 1000);
    } catch (error) {}
  }
  return token;
}

function search(page, query, filters) {
  var keyword = String(query || "").trim();
  if (!keyword) {
    return { items: [], hasMore: false };
  }
  var current = page > 0 ? page : 1;
  var token = searchToken();
  var url = SITE + "/search?k=" + encodeURIComponent(keyword);
  if (current > 1) {
    url += "&page=" + current;
  }
  if (token) {
    url += "&t=" + token;
  }
  var html = fetchHtml(url);
  var items = cardsFromHtml(html, "");
  var hasMore = items.length > 0 && html.indexOf("page-item-next") >= 0;
  return { items: items, hasMore: hasMore };
}

// Detail page sources: source-item labels in order, one .episode-list
// block per source in the same order; each block's links share one sid.
function sourceBlocks(html) {
  var labels = [];
  var labelPattern = /source-item-label">([^<]+)<\/span>/g;
  var labelMatch;
  while ((labelMatch = labelPattern.exec(html)) !== null) {
    labels.push(decodeHtml(labelMatch[1]));
  }
  var blocks = [];
  var parts = html.split("class=\"episode-list\"");
  for (var i = 1; i < parts.length; i++) {
    var links = [];
    var linkPattern = /<a[^>]*href="\/play\/(\d+)-(\d+)-(\d+)\.html"[^>]*class="episode-item"[^>]*>\s*<span>([^<]+)<\/span>/g;
    var linkMatch;
    while ((linkMatch = linkPattern.exec(parts[i])) !== null) {
      links.push({
        detailId: linkMatch[1],
        sid: linkMatch[2],
        nid: linkMatch[3],
        label: decodeHtml(linkMatch[4])
      });
    }
    if (!links.length) {
      // Fallback: any play link in the block (markup drift).
      var anyPattern = /href="\/play\/(\d+)-(\d+)-(\d+)\.html"/g;
      var anyMatch;
      while ((anyMatch = anyPattern.exec(parts[i])) !== null) {
        links.push({ detailId: anyMatch[1], sid: anyMatch[2], nid: anyMatch[3], label: "" });
      }
    }
    if (links.length) {
      blocks.push({ name: labels[blocks.length] || ("線路" + (blocks.length + 1)), links: links });
    }
  }
  return blocks;
}

// Extract an episode number from a site label, or null. Resolution
// tokens (1080P etc.) are not episode numbers.
function episodeNumberOf(label) {
  var text = String(label || "").trim();
  if (!text) {
    return null;
  }
  // Date-named variety episodes ("第20260905期 回顾特辑",
  // "20260905回顾特辑") are not episodes 20260905: digit runs over
  // four digits are dates, and a bare year is a year. Quality tokens
  // (1080P, 4K) are not episode numbers either.
  var match = /第\s*(\d+)\s*[集話话期回]/.exec(text);
  if (match && match[1].length <= 4) {
    return parseInt(match[1], 10);
  }
  match = /(?:EP|E)\s*(\d+)/i.exec(text);
  if (match && match[1].length <= 4) {
    return parseInt(match[1], 10);
  }
  if (/^\d+$/.test(text)) {
    if (text.length > 4) return null;
    var pure = parseInt(text, 10);
    return pure >= 1900 && pure <= 2099 ? null : pure;
  }
  match = /(\d+)/.exec(text);
  if (match && match[1].length <= 4) {
    var value = parseInt(match[1], 10);
    if ([480, 720, 1080, 1440, 2160].indexOf(value) < 0 &&
        !(value >= 1900 && value <= 2099) &&
        !/^[48]k$/i.test(text.replace(/\s+/g, ""))) {
      return value;
    }
  }
  return null;
}

// Language/version option labels （英語版 / 國語版 / 英語4K版 …) name a
// version choice, not an episode: keep the raw label as the title
// even when it contains digits, with the ordinal as the number.
// Plain episode forms （第N集 / EPn / pure number) never qualify.
function isVersionLabel(label) {
  var text = String(label || "").trim();
  if (!text || /^\d+$/.test(text)) {
    return false;
  }
  if (/第\s*\d+\s*[集話话期回]/.test(text) || /(?:EP|E)\s*\d+/i.test(text)) {
    return false;
  }
  if (text === "正片" || text === "全集") {
    return false;
  }
  return /英語|英语|英文|英配|國語|国语|普通話|普通话|國配|国配|粵語|粤语|日語|日语|韓語|韩语|台語|台语|雙語|双语|原聲|原声|中字|字幕|配音|版/.test(text);
}

function metaField(html, label) {
  var pattern = new RegExp("detail-info-row-side\">" + label + "[:：]</div>\\s*<div class=\"detail-info-row-main\">([\\s\\S]*?)</div>");
  var match = pattern.exec(html);
  return match ? stripTags(match[1]) : "";
}

function detail(sourceId) {
  // Detail identity is the numeric sourceId alone; the title
  // (canonical or site alias) never participates, so a
  // translation difference cannot make a work "not found"
  // (Chen 2027-01-01 Cliff Booth). A 200 page without an
  // episode-list is a shape problem, not proof of absence:
  // try the other approved domains for the same id first, then
  // distinguish a real detail page with no play lines yet
  // from a page that is not this work at all.
  var html = "";
  var sawDetailPage = false;
  var sawAppOnlyPage = false;
  var lastError = null;
  for (var di = 0; di < SITE_DOMAINS.length; di++) {
    try {
      var candidate = fetchHtmlOnce(
        SITE_DOMAINS[di] + "/detail/" + sourceId + ".html",
        SITE_DOMAINS[di] + "/", di === 0 ? 8000 : 6000);
    } catch (error) {
      lastError = error;
      if (error && error.status >= 400 && error.status < 500) break;
      continue;
    }
    if (candidate.indexOf("episode-list") >= 0) {
      html = candidate;
      break;
    }
    // Some works are officially app-only: the detail URL serves a
    // download-the-mobile-app redirect notice instead of a detail
    // page (Chen 2027-01-01, kkys01 detail screenshot). Keep trying
    // the other approved domains for a playable page first; only
    // when none has play lines report the official restriction,
    // never 找不到這部影片 and never bypass it.
    if (/下载安装手机\s*APP\s*观看|下載安裝手機\s*APP\s*觀看|请下载.*APP.*观看|請下載.*APP.*觀看/i.test(candidate)) {
      sawAppOnlyPage = true;
    }
    if (candidate.indexOf("detail-desc") >= 0 ||
        candidate.indexOf("detail-info-row") >= 0 ||
        candidate.indexOf("/vod1/") >= 0) {
      sawDetailPage = true;
    }
  }
  if (!html) {
    if (sawAppOnlyPage) {
      throw new Error("可可影視官方僅供手機 APP 觀看，網頁無播放線路");
    }
    if (sawDetailPage) {
      throw new Error("可可影視此作品尚無播放線路");
    }
    if (lastError && !(lastError.status >= 400 && lastError.status < 500)) {
      throw lastError;
    }
    throw new Error("可可影視找不到這部影片");
  }
  var title = extract("<title>([^<]+)</title>", html);
  title = title.replace(/[-－].*$/, "").trim() || sourceId;
  var cover = "";
  var coverPattern = /data-original="([^"]*\/vod1\/[^"]+)"/g;
  var coverMatch = coverPattern.exec(html);
  if (coverMatch) {
    cover = absCover(coverMatch[1]);
  }
  var desc = stripTags(extract("<div class=\"detail-desc\">([\\s\\S]*?)</div>", html));
  var typeText = metaField(html, "類型") || metaField(html, "类型");
  var yearText = metaField(html, "年份");
  var actorsText = metaField(html, "演員") || metaField(html, "演员");
  var directorText = metaField(html, "導演") || metaField(html, "导演");
  var tags = [];
  if (typeText) {
    var parts = typeText.split(/[,，、\s]+/);
    for (var i = 0; i < parts.length; i++) {
      var tag = parts[i].trim();
      if (tag && tags.indexOf(tag) < 0) {
        tags.push(tag);
      }
    }
  }
  var intro = desc;
  var castLines = [];
  if (actorsText) {
    castLines.push("主演：" + actorsText);
  }
  if (directorText) {
    castLines.push("导演：" + directorText);
  }
  if (castLines.length && intro) {
    intro = castLines.join("\n") + "\n\n" + intro;
  } else if (castLines.length) {
    intro = castLines.join("\n");
  }
  var drama = {
    id: host.dramaId(sourceId),
    source: host.source,
    sourceId: sourceId,
    title: title,
    name: title,
    intro: intro,
    cover: cover,
    tags: tags,
    categoryName: tags.length && tags[0] !== "影視" && tags[0] !== "影视" ? tags[0] : "",
    onlineDate: (/^\d{4}/.exec(yearText) || [""])[0],
    totalEpisode: 0
  };
  // 主演陣容（detail 合約可選欄 cast）：詳情頁「演員」列純文字名單
  // （站方以「 / 」分隔，名字是搜尋連結，無頭像／角色），拆名入 cast。
  var cast = [];
  if (actorsText) {
    var actorNames = actorsText.split(/[,，、\/]+/);
    for (var a = 0; a < actorNames.length && cast.length < 30; a++) {
      var actorName = actorNames[a].trim();
      if (actorName) {
        cast.push({ name: actorName });
      }
    }
  }
  if (cast.length > 0) {
    drama.cast = cast;
  }
  var blocks = sourceBlocks(html);
  var best = null;
  for (var b = 0; b < blocks.length; b++) {
    if (blocks[b].links[0].sid === APP_ONLY_SID) {
      continue;
    }
    if (!best || blocks[b].links.length > best.links.length) {
      best = blocks[b];
    }
  }
  if (!best && blocks.length) {
    best = blocks[0];
  }
  if (!best) {
    throw new Error("可可影視這部影片暫無可播放線路");
  }
  // Movie/version folding: a film block may list several
  // version/line entries （正片/HD/4K/語言版） with no episode
  // numbers; those are lines of one film, not episodes 1..N
  // (Chen 2027-01-01: 飢餓遊戲電影顯示共2集）. Keep the first
  // as the single chapter; resolveMedia enumerates other
  // source blocks as fallback lines. Real numbered episodes
  // and date/variety labels keep every entry.
  var bestLinks = best.links;
  if (bestLinks.length > 1) {
    var numbered = 0;
    for (var v = 0; v < bestLinks.length; v++) {
      var vLabel = String(bestLinks[v].label || "").trim();
      if (!isVersionLabel(vLabel) && episodeNumberOf(vLabel) !== null) numbered++;
    }
    var movieLike = /電影|电影/.test(typeText) || tags.indexOf("電影") >= 0;
    if (numbered === 0 && (movieLike || bestLinks.length <= 4)) {
      bestLinks = [bestLinks[0]];
    }
  }
  var chapters = [];
  for (var c = 0; c < bestLinks.length; c++) {
    var link = bestLinks[c];
    var rawLabel = String(link.label || "").trim();
    var versionLabel = isVersionLabel(rawLabel);
    var extracted = versionLabel ? null : episodeNumberOf(rawLabel);
    var number = extracted !== null ? extracted : (c + 1);
    // Display titles are plain episode numbers only (user convention
    // 2026-12-03): 第01集 -> "1"; a single-item title （正片 / 1080P
    // movie) -> "1". No extractable number in a multi-episode list
    // falls back to the trimmed site text. Ids/URLs are untouched.
    var episodeTitle;
    if (versionLabel) {
      episodeTitle = rawLabel;
    } else if (bestLinks.length === 1) {
      episodeTitle = "1";
    } else if (extracted !== null) {
      episodeTitle = String(extracted);
    } else if (rawLabel) {
      episodeTitle = rawLabel;
    } else {
      episodeTitle = String(number);
    }
    chapters.push({
      id: host.chapterId(sourceId, link.sid + "-" + link.nid),
      source: host.source,
      title: episodeTitle,
      currentEpisode: number,
      pageUrl: SITE + "/play/" + link.detailId + "-" + link.sid + "-" + link.nid + ".html",
      referer: SITE + "/",
      vip: false
    });
  }
  // Variety parts share a 期 number （第1期上/下/加更） and date-named
  // specials have no number: when extracted numbers repeat or are
  // missing, number sequentially in site order so display numbers,
  // segments and playback correspondence stay exact. Plain series
  // with unique numbers keep them.
  if (chapters.length > 1) {
    var seenNumbers = {};
    var renumber = false;
    for (var r = 0; r < chapters.length; r++) {
      if (seenNumbers[chapters[r].currentEpisode]) renumber = true;
      seenNumbers[chapters[r].currentEpisode] = true;
    }
    if (renumber) {
      for (var n = 0; n < chapters.length; n++) {
        chapters[n].currentEpisode = n + 1;
      }
    }
  }
  drama.totalEpisode = chapters.length;
  return { drama: drama, chapters: chapters };
}

function chapterKey(chapter) {
  var id = chapter && chapter.id ? String(chapter.id) : "";
  var pos = id.lastIndexOf(":");
  return pos >= 0 ? id.slice(pos + 1) : id;
}

// Extract playSource.src from a play page. Tolerates quote style,
// field order and \/ escaping; returns "" when absent (e.g. the
// APP-only line's web page).
function extractPlaySource(html) {
  var match = /playSource\s*=\s*\{[\s\S]{0,400}?src\s*:\s*["']([^"']+)["']/.exec(html);
  if (!match) {
    match = /src\s*:\s*["'](https?:[^"']+\.m3u8[^"']*)["']/.exec(html);
  }
  if (!match) {
    return "";
  }
  var url = match[1].replace(/\\\//g, "/");
  // Never decodeURIComponent the signed URL: the site signs the exact
  // encoded bytes (sign + timestamp query), and decoding %2F/%3D style
  // escapes inside the signature breaks verification on the CDN.
  return decodeHtml(url);
}

function resolvePlayUrl(playUrl, timeoutMs) {
  var html = fetchHtml(playUrl, null, timeoutMs);
  var url = extractPlaySource(html);
  if (!/^https?:\/\//.test(url) || !/\.(m3u8|mp4)(\?|$)/i.test(url)) {
    throw new Error("可可影視播放頁未回傳播放位址");
  }
  return { url: url, referer: playUrl };
}

// Every line reports quality 0 on purpose: the site line names do
// not reliably state resolution, and a claimed 2160 on an unverified
// line used to outrank the verified primary. Equal quality puts all
// lines in one tier for the host route probe, which validates
// playlist + first segment, drops dead lines and records host health.

// Soft budget for resolving extra lines: the host gives resolveMedia
// 60s, and each line costs one play-page fetch. The chapter's own line
// is always resolved first, so hitting the budget only trims the tail
// of the picker.
var RESOLVE_BUDGET_MS = 40000;

function resolveMedia(task) {
  var chapter = (task && task.chapter) || {};
  var playUrl = chapter.pageUrl || "";
  var key = chapterKey(chapter);
  if (!playUrl && key) {
    var idParts = String(chapter.id || "").split(":");
    if (idParts.length >= 3) {
      playUrl = SITE + "/play/" + idParts[1] + "-" + key + ".html";
    }
  }
  if (!playUrl) {
    throw new Error("可可影視這一集缺少播放頁位址");
  }
  var startedAt = Date.now();
  var playMatch = /\/play\/(\d+)-(\d+)-(\d+)\.html/.exec(playUrl);

  // ikanbot-style selectable lines: enumerate every source block on the
  // detail page, resolve the same episode (by index; nids are
  // per-source) on each, and return them as media.variants so the
  // player offers a line picker.
  var blocks = [];
  var epIndex = -1;
  var ownBlock = -1;
  if (playMatch) {
    try {
      blocks = sourceBlocks(fetchHtml(SITE + "/detail/" + playMatch[1] + ".html"));
    } catch (error) {
      blocks = [];
    }
    for (var b = 0; b < blocks.length; b++) {
      for (var i = 0; i < blocks[b].links.length; i++) {
        if (blocks[b].links[i].sid === playMatch[2] && blocks[b].links[i].nid === playMatch[3]) {
          epIndex = i;
          ownBlock = b;
          break;
        }
      }
      if (epIndex >= 0) {
        break;
      }
    }
  }

  var options = [];
  var seen = {};
  var lastError = null;
  function addOption(block, link, timeoutMs) {
    var url = SITE + "/play/" + link.detailId + "-" + link.sid + "-" + link.nid + ".html";
    try {
      var resolved = resolvePlayUrl(url, timeoutMs);
      if (seen[resolved.url]) {
        return;
      }
      seen[resolved.url] = true;
      options.push({
        url: resolved.url,
        referer: resolved.referer,
        quality: 0,
        label: block.name
      });
    } catch (error) {
      lastError = error;
    }
  }

  if (epIndex >= 0) {
    // Own source first (the line detail() picked), then the rest by
    // episode count. The APP-only line goes last; its web play page
    // has no playSource, so it fails to resolve and drops out of the
    // picker gracefully.
    var rest = [];
    for (var b2 = 0; b2 < blocks.length; b2++) {
      if (b2 !== ownBlock) {
        rest.push(b2);
      }
    }
    rest.sort(function (x, y) {
      var ax = blocks[x].links[0].sid === APP_ONLY_SID ? 1 : 0;
      var ay = blocks[y].links[0].sid === APP_ONLY_SID ? 1 : 0;
      if (ax !== ay) {
        return ax - ay;
      }
      return blocks[y].links.length - blocks[x].links.length;
    });
    var order = [ownBlock].concat(rest);
    for (var o = 0; o < order.length; o++) {
      var link = blocks[order[o]].links[epIndex];
      if (!link) {
        continue;
      }
      // The budget counts failed attempts too: a run of dead lines
      // must not stretch resolve past the host budget just because
      // nothing has succeeded yet. Extra lines get a short 8s fetch
      // timeout; only the chapter's own line keeps the full timeout.
      if (o > 0 && Date.now() - startedAt > RESOLVE_BUDGET_MS) {
        break;
      }
      addOption(blocks[order[o]], link, o === 0 ? 0 : 8000);
    }
  }

  if (options.length === 0) {
    // Detail enumeration unavailable: resolve the chapter's own play
    // page directly (pre-1.0.130 behaviour).
    try {
      var single = resolvePlayUrl(playUrl);
      options.push({ url: single.url, referer: single.referer, quality: 0, label: "" });
    } catch (error) {
      lastError = error;
    }
  }
  if (options.length === 0) {
    throw lastError || new Error("可可影視播放頁未回傳播放位址");
  }
  // Fresh root object (never hang variants off options[0] itself, or
  // media.variants[0] === media and host serialization fails).
  var primary = options[0];
  var media = { url: primary.url, referer: primary.referer, quality: primary.quality, label: primary.label };
  media.variants = options.slice();
  return media;
}

module.exports = {
  validCategory: validCategory,
  categories: categories,
  filters: filters,
  catalogPage: catalogPage,
  search: search,
  detail: detail,
  resolveMedia: resolveMedia
};

// —— Extended API: cover / metadata (same shapes as libvio). ——

function extStr(value) {
  return value === undefined || value === null ? "" : String(value);
}

function extIsRecord(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function extSourceIdOf(drama, id) {
  var sid = extStr(id);
  if (!sid && extIsRecord(drama)) {
    sid = extStr(drama.sourceId);
  }
  if (!sid && extIsRecord(drama)) {
    var full = extStr(drama.id);
    var prefix = host.source + ":";
    if (full.indexOf(prefix) === 0) {
      sid = full.slice(prefix.length);
    }
  }
  return sid;
}

function coverAddress(drama, id) {
  if (extIsRecord(drama) && extStr(drama.cover)) {
    return extStr(drama.cover);
  }
  var sid = extSourceIdOf(drama, id);
  if (!/^\d+$/.test(sid)) {
    throw new Error("可可影視條目 ID 無效");
  }
  var html = fetchHtml(SITE + "/detail/" + sid + ".html");
  var match = /data-original="([^"]*\/vod1\/[^"]+)"/.exec(html);
  return match ? absCover(match[1]) : "";
}

function needsExtraMetadata(drama) {
  if (!extIsRecord(drama)) {
    return false;
  }
  var hasTags = Array.isArray(drama.tags) && drama.tags.length > 0;
  var desc = extStr(drama.description) || extStr(drama.intro) || extStr(drama.desc);
  return !hasTags || !desc;
}

function extraMetadata(drama, id) {
  try {
    var sid = extSourceIdOf(drama, id);
    if (!/^\d+$/.test(sid)) {
      return null;
    }
    var d = detail(sid).drama;
    var patch = { id: host.dramaId(sid), sourceId: sid, source: host.source };
    if (d.title) {
      patch.title = d.title;
      patch.name = d.title;
    }
    if (d.intro) {
      patch.desc = d.intro;
      patch.intro = d.intro;
    }
    if (d.cover) {
      patch.cover = d.cover;
      patch.coverUrl = d.cover;
    }
    if (Array.isArray(d.tags) && d.tags.length > 0) {
      patch.tags = d.tags.slice(0, 24);
    }
    if (d.categoryName) {
      patch.categoryName = d.categoryName;
    }
    if (d.onlineDate) {
      patch.onlineDate = d.onlineDate;
    }
    if (d.totalEpisode) {
      patch.totalEpisode = d.totalEpisode;
    }
    return patch;
  } catch (error) {
    return null;
  }
}

module.exports.coverAddress = coverAddress;
module.exports.needsExtraMetadata = needsExtraMetadata;
module.exports.extraMetadata = extraMetadata;
