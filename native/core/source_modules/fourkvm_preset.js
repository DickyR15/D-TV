var SITE = "https://www.4kvm.net";
var SIGN_SECRET = "__DTV_FOURKVM_SIGN_SECRET__";
var DEFAULT_USERLINK = "0";

// 綜藝 (classify 4) removed 2026-12-18 at the user's direction; it is no
// longer a valid category and must not be requested or aggregated.
var CATEGORIES = [
  { id: "home", name: "首頁" },
  { id: "1", name: "電影" },
  { id: "2", name: "電視劇" },
  { id: "3", name: "動漫" }
];

function categoryNameOf(category) {
  for (var i = 0; i < CATEGORIES.length; i++) {
    if (CATEGORIES[i].id === category) {
      return CATEGORIES[i].name;
    }
  }
  return "";
}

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

function fetchHtml(path) {
  var url = path.indexOf("http") === 0 ? path : SITE + path;
  var res = host.fetch({
    url: url,
    headers: { "Referer": SITE + "/", "User-Agent": "Mozilla/5.0" },
    timeoutMs: 25000,
    limit: 6 * 1024 * 1024,
    acceptStatus: [400, 403, 404, 500]
  });
  return String(res.body || "");
}

function attr(tag, name) {
  var match = new RegExp(name + "=[\"']([^\"']*)[\"']").exec(tag);
  return match ? decodeHtml(match[1]) : "";
}

function extract(pattern, text, index) {
  var match = new RegExp(pattern).exec(text);
  return match ? decodeHtml(match[index || 1]) : "";
}

function cardFromBlock(block, categoryName) {
  var href = extract("href=\"/play/([^\"?]+)", block);
  if (!href) {
    return null;
  }
  var title = extract("alt=\"([^\"]+)\"", block) || extract("<h3[^>]*>([\\s\\S]*?)</h3>", block);
  var cover = "";
  var covers = new RegExp("data-src=\"(https?:[^\"]+)\"", "g");
  var found;
  while ((found = covers.exec(block)) !== null) {
    var candidate = decodeHtml(found[1]);
    if (candidate.indexOf("placeholder") < 0) {
      cover = candidate;
      break;
    }
  }
  if (!cover) {
    cover = extract("content=\"(https?:[^\"]+)\"", block);
  }
  var year = extract(">((?:19|20)\\d{2})<", block);
  var score = extract("text-primary-400[^>]*>[\\s\\S]*?([0-9]\\.[0-9])<", block) ||
    extract("([0-9]\\.[0-9])</span>", block);
  var intro = extract("<p class=\"text-gray-400 text-xs[^\"]*\"[^>]*>([\\s\\S]*?)</p>", block);
  var source = href.replace(/^ch/, "");
  // Card status text states the count （更新至206集/全22集/35集全）;
  // 正片 is a single work. Unknown stays 0, never fabricated.
  var statusText = block.replace(/<[^>]*>/g, " ");
  var countMatch = /(?:更新至|更新到|已完結|已完结|連載至|全|共)\s*第?\s*(\d{1,4})\s*[集話话期]/.exec(statusText) ||
    /(\d{1,4})\s*[集話话期]\s*(?:完結|完结|全)/.exec(statusText) ||
    /第\s*(\d{1,4})\s*[集話话期]/.exec(statusText);
  var totalEpisode = countMatch ? parseInt(countMatch[1], 10) || 0
    : (statusText.indexOf("正片") >= 0 ? 1 : 0);
  return {
    id: host.dramaId(href),
    source: host.source,
    sourceId: href,
    title: title || href,
    name: title || href,
    cover: cover,
    intro: intro,
    score: score,
    onlineDate: year,
    totalEpisode: totalEpisode,
    badge: source ? "4k" : "",
    categoryName: categoryName || (statusText.indexOf("電影") >= 0 || statusText.indexOf("电影") >= 0 ? "電影" : ""),
    // The site marks VIP titles with a badge span on the card (verified
    // 2026-12-18: 4 of 30 on classify=1 page 1). Marking only: locked
    // quality lines stay excluded in resolveMedia, never bypassed.
    vip: block.indexOf(">VIP</span>") >= 0
  };
}

function cardsFromHtml(html, byAnchor, categoryName) {
  var items = [];
  var seen = {};
  var marker = byAnchor ? "href=\"/play/" : "data-vod-id=\"";
  var position = 0;
  while (true) {
    var start = html.indexOf(marker, position);
    if (start < 0) {
      break;
    }
    var next = html.indexOf(marker, start + marker.length);
    if (next < 0) {
      next = html.length;
    }
    var block = html.slice(start, next);
    position = next;
    var card = cardFromBlock(block, categoryName);
    if (card && !seen[card.sourceId]) {
      seen[card.sourceId] = true;
      items.push(card);
    }
  }
  return items;
}

function validCategory(category) {
  for (var i = 0; i < CATEGORIES.length; i++) {
    if (CATEGORIES[i].id === category) {
      return true;
    }
  }
  return category === "";
}

function categories() {
  return CATEGORIES;
}

function maxPageOf(html) {
  // Pagination hrefs in the page are entity-encoded (?classify=1&amp;page=122),
  // so &amp; must be decoded before scanning or no page number is ever found
  // and every listing looks like a single page.
  var plain = String(html || "").replace(/&amp;/g, "&");
  var pages = new RegExp("[?&]page=(\\d+)", "g");
  var maxPage = 1;
  var found;
  while ((found = pages.exec(plain)) !== null) {
    var number = parseInt(found[1], 10);
    if (number > maxPage) {
      maxPage = number;
    }
  }
  return maxPage;
}

// Filter framework: the app asks filters(category) for the groups a module
// offers and passes the user's picks back as catalogPage's third argument,
// an object mapping group id -> chosen option id ("" or missing = default).
// Older app versions call catalogPage with two arguments; the module then
// behaves exactly as unfiltered.
var FILTER_GROUPS = [
  { id: "areas", name: "地区", allName: "全部地区" },
  { id: "types", name: "类型", allName: "全部类型" },
  { id: "years", name: "年份", allName: "全部年份" },
  { id: "tags", name: "标签", allName: "全部标签" },
  { id: "sort", name: "排序", allName: "默认" }
];

var SORT_OPTIONS = [
  { id: "", name: "默认" },
  { id: "update_time", name: "最新上映" },
  { id: "hits", name: "最受欢迎" },
  { id: "score", name: "评分最高" }
];

function scrapeFilterGroups(classify) {
  var html = fetchHtml("/filter?classify=" + encodeURIComponent(classify));
  var byParam = { areas: [], types: [], years: [], tags: [] };
  var seen = { areas: {}, types: {}, years: {}, tags: {} };
  var anchors = new RegExp("href=\"\\?classify=\\d+&amp;([a-z_]+)=(\\d+)\"[^>]*>\\s*([^<]+?)\\s*</a>", "g");
  var match;
  while ((match = anchors.exec(html)) !== null) {
    var param = match[1];
    var value = match[2];
    var label = decodeHtml(match[3]);
    if (!byParam[param] || seen[param][value] || !label) {
      continue;
    }
    seen[param][value] = true;
    byParam[param].push({ id: value, name: label === "unknown" ? "未知" : label });
  }
  var groups = [];
  for (var i = 0; i < FILTER_GROUPS.length; i++) {
    var def = FILTER_GROUPS[i];
    if (def.id === "sort") {
      groups.push({ id: "sort", name: def.name, options: SORT_OPTIONS.slice() });
      continue;
    }
    var options = [{ id: "", name: def.allName }];
    for (var j = 0; j < byParam[def.id].length; j++) {
      options.push(byParam[def.id][j]);
    }
    if (options.length > 1) {
      groups.push({ id: def.id, name: def.name, options: options });
    }
  }
  return groups;
}

function filters(category) {
  if (!category || category === "home" || !validCategory(category)) {
    return [];
  }
  var cacheKey = "fourkvm-filters-" + category;
  var cached = host.cacheGet(cacheKey);
  if (cached) {
    try {
      return JSON.parse(cached);
    } catch (error) {
      // Rebuild below.
    }
  }
  var groups;
  try {
    groups = scrapeFilterGroups(category);
  } catch (error) {
    groups = [{ id: "sort", name: "排序", options: SORT_OPTIONS.slice() }];
  }
  // Never cache the sort-only degradation: it means the filter page
  // fetch failed transiently, and caching it hid 地區/類型/年份/標籤
  // for a full hour. The next filters() call retries the scrape.
  if (groups.length > 1) {
    try {
      host.cacheSet(cacheKey, JSON.stringify(groups), 60 * 60 * 1000);
    } catch (error) {
      // Caching is best-effort only.
    }
  }
  return groups;
}

function filterParam(filters, id) {
  if (!filters || typeof filters !== "object") {
    return "";
  }
  var value = filters[id];
  if (value === undefined || value === null) {
    return "";
  }
  var text = String(value);
  return /^[A-Za-z0-9_]+$/.test(text) ? text : "";
}

function catalogPage(page, category, filters) {
  if (!validCategory(category)) {
    throw new Error("4K影視分類無效，請重新整理分類");
  }
  var current = page > 0 ? page : 1;
  if (!category || category === "home") {
    var featured = cardsFromHtml(fetchHtml("/"), false);
    return { items: current === 1 ? featured.slice(0, 60) : [], hasMore: false };
  }
  var path = "/filter?classify=" + encodeURIComponent(category);
  var areas = filterParam(filters, "areas");
  if (areas) {
    path += "&areas=" + areas;
  }
  var types = filterParam(filters, "types");
  if (types) {
    path += "&types=" + types;
  }
  var years = filterParam(filters, "years");
  if (years) {
    path += "&years=" + years;
  }
  var tags = filterParam(filters, "tags");
  if (tags) {
    path += "&tags=" + tags;
  }
  var sort = filterParam(filters, "sort");
  if (sort) {
    path += "&sort_by=" + sort + "&order=desc";
  }
  path += "&page=" + current;
  var html = fetchHtml(path);
  var items = cardsFromHtml(html, false, categoryNameOf(category));
  return { items: items, hasMore: current < maxPageOf(html) && items.length > 0 };
}

function search(page, query) {
  var keyword = String(query || "").trim();
  if (!keyword) {
    return { items: [], hasMore: false };
  }
  var current = page > 0 ? page : 1;
  var path = "/search?q=" + encodeURIComponent(keyword) + (current > 1 ? "&page=" + current : "");
  var html = fetchHtml(path);
  var items = cardsFromHtml(html, true);
  return { items: items, hasMore: false };
}

function detail(sourceId) {
  var html = fetchHtml("/play/" + sourceId);
  if (!html) {
    throw new Error("4K影視找不到這部影片");
  }
  var title = extract("<h1[^>]*>([\\s\\S]*?)</h1>", html);
  var intro = extract("剧情简介[\\s\\S]*?<p class=\"text-xs text-gray-300 leading-relaxed\">([\\s\\S]*?)</p>", html);
  var cover = extract("data-poster=\"([^\"]+)\"", html) || extract("property=\"og:image\" content=\"([^\"]+)\"", html);
  var score = extract("text-xl font-bold text-primary-500 mb-1\">([0-9.]+)</div>", html) || extract("([0-9]\\.[0-9])</span>", html);
  var heat = extract("text-xl font-bold text-orange-500 mb-1\">([^<]+)</div>", html);
  var views = extract("text-xl font-bold text-green-500 mb-1\">([^<]+)</div>", html);
  var keywords = extract("name=\"keywords\" content=\"([^\"]+)\"", html);
  var tags = [];
  if (keywords) {
    var parts = keywords.split(",");
    for (var i = 0; i < parts.length; i++) {
      if (parts[i] && parts[i] !== title) {
        tags.push(parts[i]);
      }
    }
  }
  var drama = {
    id: host.dramaId(sourceId),
    source: host.source,
    sourceId: sourceId,
    title: title || sourceId,
    name: title || sourceId,
    intro: intro,
    cover: cover,
    score: score,
    heat: heat,
    views: views,
    tags: tags,
    totalEpisode: 0
  };
  // 主演陣容（detail 合約可選欄 cast）：資訊格「主演」列純文字名單
  // （「 / 」分隔，無頭像／角色），同 extraMetadata 共用
  // infoField/splitNames 拆名入 cast。
  var castNames = splitNames(infoField(html, "主演"));
  if (castNames.length > 0) {
    drama.cast = castNames.slice(0, 30).map(function (name) {
      return { name: name };
    });
  }
  var offline = extract("全(\\d+)集", html);
  if (offline) {
    drama.totalEpisode = parseInt(offline, 10) || 0;
  }

  var entries = [];
  var seen = {};
  var anchors = new RegExp("<a[^>]*href=\"\\/play\\/([^\"]+)\"[^>]*data-episode=\"(\\d+)\"[^>]*dataid=\"(\\d+)\"", "g");
  var anchor;
  while ((anchor = anchors.exec(html)) !== null) {
    var secretKey = anchor[1];
    var dataid = anchor[3];
    if (!dataid || !secretKey || seen[dataid]) {
      continue;
    }
    seen[dataid] = true;
    entries.push({ dataid: dataid, secretKey: secretKey });
  }
  // The site's data-episode values are unreliable (one series labels its
  // 13th/14th episodes 14/23); its own UI numbers episodes by position in
  // the list, so number by position here too. The dataid/secretKey pairing
  // is untouched, so playback resolution is unaffected.
  var chapters = entries.map(function (entry, index) {
    var number = index + 1;
    return {
      id: host.chapterId(sourceId, entry.dataid + "_" + entry.secretKey),
      source: host.source,
      // Display titles are plain episode numbers only (user convention
      // 2026-12-03): 第 1 集 / 正片 -> "1". Ids/URLs are untouched.
      title: String(number),
      currentEpisode: number,
      pageUrl: SITE + "/play/" + entry.secretKey,
      referer: SITE + "/",
      vip: false
    };
  });
  if (!drama.totalEpisode && chapters.length) {
    drama.totalEpisode = chapters.length;
  }
  return { drama: drama, chapters: chapters };
}

function concatBytes(a, b) {
  var result = new Uint8Array(a.length + b.length);
  for (var i = 0; i < a.length; i++) {
    result[i] = a[i];
  }
  for (var j = 0; j < b.length; j++) {
    result[a.length + j] = b[j];
  }
  return result;
}

function hmacSha256(key, message) {
  var blockSize = 64;
  var shortened = key.length > blockSize ? host.sha256(key) : key;
  var innerKey = new Uint8Array(blockSize);
  var outerKey = new Uint8Array(blockSize);
  for (var i = 0; i < blockSize; i++) {
    var byte = i < shortened.length ? shortened[i] : 0;
    innerKey[i] = byte ^ 0x36;
    outerKey[i] = byte ^ 0x5c;
  }
  return host.sha256(concatBytes(outerKey, host.sha256(concatBytes(innerKey, message))));
}

function base64UrlEncode(bytes) {
  var alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";
  var result = "";
  for (var i = 0; i < bytes.length; i += 3) {
    var b0 = bytes[i];
    var b1 = i + 1 < bytes.length ? bytes[i + 1] : 0;
    var b2 = i + 2 < bytes.length ? bytes[i + 2] : 0;
    result += alphabet.charAt(b0 >> 2);
    result += alphabet.charAt(((b0 & 3) << 4) | (b1 >> 4));
    result += i + 1 < bytes.length ? alphabet.charAt(((b1 & 15) << 2) | (b2 >> 6)) : "=";
    result += i + 2 < bytes.length ? alphabet.charAt(b2 & 63) : "=";
  }
  return result;
}

function chapterKey(chapter) {
  var id = chapter && chapter.id ? String(chapter.id) : "";
  var pos = id.lastIndexOf(":");
  return pos >= 0 ? id.slice(pos + 1) : id;
}

// The play token (userlink) is only issued on /play/ pages: the
// homepage and filter pages carry userlink:'0', and caching that
// placeholder poisoned every playback for an hour with the site's
// plain-text 401 token rejection (Chen 2026-12-21: every title
// failed with 播放介面回傳異常內容）. Only a real token is cached,
// and resolveMedia force-refreshes it once on a token rejection.
function validUserLink(link) {
  return !!link && link !== DEFAULT_USERLINK && link.length >= 8;
}

function userLink(pageUrl, forceRefresh) {
  if (!forceRefresh) {
    var cached = host.cacheGet("fourkvm-userlink");
    if (validUserLink(cached)) {
      return cached;
    }
  }
  var html = fetchHtml(pageUrl);
  var link = extract("userlink:['\"]([^'\"]+)['\"]", html);
  if (!validUserLink(link)) {
    return "";
  }
  host.cacheSet("fourkvm-userlink", link, 60 * 60 * 1000);
  return link;
}

function qualityFor(entry) {
  var title = String(entry.title || "");
  var match = /([0-9]+)[pPkK]/.exec(title);
  if (match) {
    var value = parseInt(match[1], 10);
    return title.toLowerCase().indexOf("k") >= 0 ? value * 1000 : value;
  }
  var bitrate = parseInt(entry.bitrate, 10) || 0;
  return bitrate >= 2000000 ? 2160 : bitrate > 0 ? bitrate : 0;
}

function resolveMedia(task) {
  if (!SIGN_SECRET || SIGN_SECRET.indexOf("__DTV_") === 0) {
    // No staged signing material in this build (e.g. a PR test
    // build, where CI private staging does not run): fail formally
    // instead of masking the token with the placeholder and
    // reporting a site verification failure.
    throw new Error("4K影視播放簽名未設定，此版本無法播放，請使用正式版");
  }
  var key = chapterKey(task.chapter);
  var split = key.indexOf("_");
  var dataid = split > 0 ? key.slice(0, split) : key;
  var secretKey = split > 0 ? key.slice(split + 1) : "";
  if (!dataid || !secretKey) {
    throw new Error("4K影視缺少這一集的播放參數");
  }
  var pageUrl = task.chapter && task.chapter.pageUrl ? task.chapter.pageUrl : "";
  if (pageUrl.indexOf(SITE + "/play/") !== 0) {
    // Chapters restored without a pageUrl (history/cache) must
    // still read the token from this episode's play page, never
    // the homepage placeholder.
    pageUrl = SITE + "/play/" + secretKey;
  }
  var data = null;
  for (var attempt = 0; attempt < 2; attempt++) {
    var link = userLink(pageUrl, attempt > 0);
    if (!link) {
      throw new Error("4K影視站方播放驗證未通過，請稍後重試");
    }
    var timestamp = Date.now();

  var message = host.utf8Encode(dataid + ":" + String(timestamp) + ":" + secretKey);
  var digest = hmacSha256(host.utf8Encode(secretKey), message);
  var signature = host.hexEncode(digest).slice(0, 32);

  var linkBytes = host.utf8Encode(link);
  var maskBytes = host.utf8Encode(SIGN_SECRET);
  var masked = new Uint8Array(linkBytes.length);
  for (var i = 0; i < linkBytes.length; i++) {
    masked[i] = linkBytes[i] ^ maskBytes[i % maskBytes.length];
  }
  var encoded = base64UrlEncode(masked);

  var url = SITE + "/video/play?p=" + encodeURIComponent(dataid) +
    "&v=" + encodeURIComponent(secretKey) +
    "&q=1080&s=" + signature +
    "&t=" + String(timestamp) +
    "&k=" + encodeURIComponent(encoded);
  var res = host.fetch({
    url: url,
    headers: { "Referer": pageUrl || SITE + "/", "User-Agent": "Mozilla/5.0" },
    timeoutMs: 25000,
    acceptStatus: [400, 401, 403, 404, 500]
  });
    try {
      data = JSON.parse(String(res.body || ""));
    } catch (error) {
      data = null;
    }
    // A stale/placeholder token is answered with a plain-text
    // 401, not JSON. Refresh the token from the play page and
    // retry exactly once before reporting the failure.
    var tokenRejected = !data || res.status === 401;
    if (!tokenRejected || attempt > 0) {
      break;
    }
  }
  if (!data) {
    throw new Error("4K影視站方播放驗證未通過，請稍後重試");
  }
  if (data.code !== 200 || !data.data) {
    throw new Error(data && data.message ? "4K影視：" + data.message : "4K影視播放位址解析失敗");
  }
  var entries = data.data.quality_urls || [];
  var variants = [];
  var lockedCount = 0;
  for (var j = 0; j < entries.length; j++) {
    var entry = entries[j];
    if (!entry || entry.locked || entry.isvip) {
      // Paywalled quality lines (e.g. VIP 4K) are excluded, never
      // unlocked or worked around.
      if (entry && (entry.locked || entry.isvip)) {
        lockedCount++;
      }
      continue;
    }
    var address = String(entry.url || "");
    if (address.indexOf("http") !== 0) {
      continue;
    }
    variants.push({
      url: address,
      quality: qualityFor(entry),
      referer: SITE + "/",
      title: entry.description || entry.title || ""
    });
  }
  if (!variants.length) {
    if (lockedCount > 0) {
      throw new Error("4K影視此片為 VIP 付費內容，站方未提供免費線路，無法播放");
    }
    throw new Error("4K影視未回傳可播放的清晰度");
  }
  variants.sort(function (a, b) { return b.quality - a.quality; });
  var result = {
    url: variants[0].url,
    referer: variants[0].referer,
    quality: variants[0].quality,
    variants: variants
  };
  return result;
}

// —— Extended API (1.0.78): suggestions / recommendations / cover /
// metadata. Existing flows above are untouched; these only run when
// the app calls the new functions. No catalogState (stateless site,
// filters already cached via host.cache) and no continuousFeed
// (listings stay paged).

function extStr(value) {
  return value === undefined || value === null ? "" : String(value);
}

function extIsRecord(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function extCacheGet(key) {
  try {
    return host.cacheGet(key);
  } catch (error) {
    return null;
  }
}

function extCacheSet(key, value, ttl) {
  try {
    host.cacheSet(key, value, ttl);
  } catch (error) {}
}

function extCacheGetJson(key) {
  var raw = extCacheGet(key);
  if (typeof raw !== "string" || !raw) {
    return null;
  }
  try {
    return JSON.parse(raw);
  } catch (error) {
    return null;
  }
}

function extCacheSetJson(key, value, ttl) {
  extCacheSet(key, JSON.stringify(value), ttl);
}

function sourceIdOf(drama, id) {
  var sid = extStr(id).trim();
  if (!sid && extIsRecord(drama)) {
    sid = extStr(drama.sourceId).trim();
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

// Suggestions: the search page carries a 相关搜索 block (words related
// to the query) and a 热门搜索 block (global hot words), plus result
// titles. Pages are heavy, so hot words are cached long-term and every
// query result is memoised: keystrokes that match cached hot words
// never fetch, and a novel query fetches at most one search page.
// Fail-soft: any error returns [] and never throws.
var HOTWORDS_KEY = "fourkvm-hotwords";
var HOTWORDS_TTL = 6 * 60 * 60 * 1000;
var SUGGEST_MEMO_TTL = 5 * 60 * 1000;

function searchWordsIn(html, heading, stopHeading) {
  var text = String(html || "");
  var start = text.indexOf(heading);
  if (start < 0) {
    return [];
  }
  var scope = text.slice(start);
  if (stopHeading) {
    var end = scope.indexOf(stopHeading, heading.length);
    if (end >= 0) {
      scope = scope.slice(0, end);
    }
  }
  var words = [];
  var seen = {};
  var links = /href="\/search\?q=([^"]+)"/g;
  var match;
  while ((match = links.exec(scope)) !== null && words.length < 24) {
    var word = "";
    try {
      word = decodeURIComponent(match[1].replace(/\+/g, " "));
    } catch (error) {
      word = match[1];
    }
    word = decodeHtml(word);
    if (word && !seen[word]) {
      seen[word] = true;
      words.push(word);
    }
  }
  return words;
}

function suggestions(query) {
  if (typeof query !== "string" && typeof query !== "number") {
    return [];
  }
  var q = extStr(query).trim();
  if (!q) {
    return [];
  }
  try {
    var memoKey = "fourkvm-suggest-" + q;
    var memo = extCacheGetJson(memoKey);
    if (Array.isArray(memo)) {
      return memo;
    }
    var out = [];
    var seen = {};
    function push(word) {
      var w = extStr(word).trim();
      if (w && w !== q && !seen[w] && out.length < 10) {
        seen[w] = true;
        out.push(w);
      }
    }
    var hot = extCacheGetJson(HOTWORDS_KEY);
    if (Array.isArray(hot)) {
      for (var i = 0; i < hot.length; i++) {
        if (extStr(hot[i]).indexOf(q) >= 0) {
          push(hot[i]);
        }
      }
      if (out.length > 0) {
        extCacheSetJson(memoKey, out, SUGGEST_MEMO_TTL);
        return out;
      }
    }
    var html = fetchHtml("/search?q=" + encodeURIComponent(q));
    var freshHot = searchWordsIn(html, "热门搜索", null);
    if (freshHot.length > 0) {
      extCacheSetJson(HOTWORDS_KEY, freshHot, HOTWORDS_TTL);
    }
    var related = searchWordsIn(html, "相关搜索", "热门搜索");
    for (var r = 0; r < related.length; r++) {
      push(related[r]);
    }
    for (var h = 0; h < freshHot.length; h++) {
      if (extStr(freshHot[h]).indexOf(q) >= 0) {
        push(freshHot[h]);
      }
    }
    if (out.length < 10) {
      var cards = cardsFromHtml(html, true);
      for (var c = 0; c < cards.length && out.length < 10; c++) {
        if (cards[c].title && cards[c].title.indexOf(q) >= 0) {
          push(cards[c].title);
        }
      }
    }
    extCacheSetJson(memoKey, out, SUGGEST_MEMO_TTL);
    return out;
  } catch (error) {
    return [];
  }
}

// Recommendations: genre is a classify id ("1" 電影 / "2" 電視劇 /
// "3" 動漫) served by popularity (sort_by=hits), or
// ""/"home" for the homepage sections. Cursor is the next page
// number. Unknown genres fall back to the movie popularity feed.
function validRecommendation(genre, cursor) {
  return true;
}

function recommendations(genre, cursor, seen) {
  var page = 1;
  if (typeof cursor === "number" && cursor > 0) {
    page = Math.floor(cursor);
  } else if (extIsRecord(cursor) && typeof cursor.page === "number" && cursor.page > 0) {
    page = Math.floor(cursor.page);
  }
  var exclude = {};
  if (Array.isArray(seen)) {
    for (var s = 0; s < seen.length; s++) {
      exclude[extStr(seen[s])] = true;
    }
  } else if (extIsRecord(seen)) {
    for (var key in seen) {
      if (Object.prototype.hasOwnProperty.call(seen, key)) {
        exclude[key] = true;
        if (typeof seen[key] === "string") {
          exclude[seen[key]] = true;
        }
      }
    }
  }
  var g = extStr(genre).trim();
  var result;
  if (!g || g === "home") {
    result = catalogPage(page, "home");
  } else if (validCategory(g)) {
    result = catalogPage(page, g, { sort: "hits" });
  } else {
    result = catalogPage(page, "1", { sort: "hits" });
  }
  var fresh = [];
  for (var i = 0; i < result.items.length; i++) {
    var item = result.items[i];
    if (!exclude[item.id] && !exclude[item.sourceId]) {
      fresh.push(item);
    }
  }
  return { items: fresh, cursor: page + 1, hasMore: !!result.hasMore };
}

function coverAddress(drama, id) {
  try {
    if (extIsRecord(drama) && extStr(drama.cover)) {
      return extStr(drama.cover);
    }
    var sid = sourceIdOf(drama, id);
    if (!sid) {
      return "";
    }
    var html = fetchHtml("/play/" + sid);
    return extract("data-poster=\"([^\"]+)\"", html) || extract("property=\"og:image\" content=\"([^\"]+)\"", html) || "";
  } catch (error) {
    return "";
  }
}

// The app passes LibraryDrama to needsExtraMetadata, whose synopsis
// field is `description` (module Drama `desc`/`intro` are normalised
// into it), so key on `description` + `tags` only — both are fields
// the metadata patch below actually provides. No network here (the
// app gives quick calls 5 s).
function needsExtraMetadata(drama) {
  if (!extIsRecord(drama)) {
    return false;
  }
  var hasTags = Array.isArray(drama.tags) && drama.tags.length > 0;
  return !hasTags || !extStr(drama.description).trim();
}

function infoField(html, label) {
  var raw = extract(label + "</div>\\s*<div class=\"col-span-2 text-gray-300\">([\\s\\S]*?)</div>", html);
  return raw.replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim();
}

function splitNames(value) {
  var names = [];
  var parts = extStr(value).split("/");
  for (var i = 0; i < parts.length; i++) {
    // Strip label punctuation clinging to the edges (": name")
    // and deduplicate, mirroring the host cast cleaning.
    var name = parts[i].trim()
      .replace(/^[\s:：;；,，、|·•\-—_~～]+/, "")
      .replace(/[\s:：;；,，、|·•\-—_~～]+$/, "")
      .trim();
    if (name && names.indexOf(name) < 0) {
      names.push(name);
    }
  }
  return names;
}

// Metadata patch: reuses the detail page but parses it independently
// (detail() output is unchanged). New parsing beyond detail(): the
// info grid's 导演 / 主演 / 类型 / 地区 / 上映 fields, which cards
// lack entirely. Only non-empty fields are included; the app merges
// the patch over the stored drama when patch.id matches.
function extraMetadata(drama, id) {
  try {
    var sid = sourceIdOf(drama, id);
    if (!sid) {
      return null;
    }
    var html = fetchHtml("/play/" + sid);
    if (!html) {
      return null;
    }
    var title = extract("<h1[^>]*>([\\s\\S]*?)</h1>", html);
    var intro = extract("剧情简介[\\s\\S]*?<p class=\"text-xs text-gray-300 leading-relaxed\">([\\s\\S]*?)</p>", html);
    var cover = extract("data-poster=\"([^\"]+)\"", html) || extract("property=\"og:image\" content=\"([^\"]+)\"", html);
    var score = extract("text-xl font-bold text-primary-500 mb-1\">([0-9.]+)</div>", html) || extract("([0-9]\\.[0-9])</span>", html);
    var heat = extract("text-xl font-bold text-orange-500 mb-1\">([^<]+)</div>", html);
    var views = extract("text-xl font-bold text-green-500 mb-1\">([^<]+)</div>", html);
    var keywords = extract("name=\"keywords\" content=\"([^\"]+)\"", html);
    var director = infoField(html, "导演");
    var cast = splitNames(infoField(html, "主演"));
    var types = splitNames(infoField(html, "类型"));
    var areas = splitNames(infoField(html, "地区"));
    var release = infoField(html, "上映");
    var releaseDate = extract("((?:19|20)\\d{2}-\\d{2}-\\d{2})", release) || extract("((?:19|20)\\d{2})", release);
    var tags = [];
    var seenTags = {};
    function pushTag(name) {
      var t = extStr(name).trim();
      if (t && t !== title && !seenTags[t] && tags.length < 24) {
        seenTags[t] = true;
        tags.push(t);
      }
    }
    if (keywords) {
      var parts = keywords.split(",");
      for (var i = 0; i < parts.length; i++) {
        pushTag(parts[i]);
      }
    }
    pushTag(director);
    for (var c = 0; c < cast.length; c++) {
      pushTag(cast[c]);
    }
    for (var t = 0; t < types.length; t++) {
      pushTag(types[t]);
    }
    for (var a = 0; a < areas.length; a++) {
      pushTag(areas[a]);
    }
    if (!title && !intro && !cover && tags.length === 0) {
      return null;
    }
    var patch = { id: host.dramaId(sid), sourceId: sid, source: host.source };
    if (extIsRecord(drama) && extStr(drama.id)) {
      patch.id = extStr(drama.id);
    }
    if (title) {
      patch.title = title;
      patch.name = title;
    }
    if (intro) {
      patch.desc = intro;
      patch.intro = intro;
    }
    if (cover) {
      patch.cover = cover;
      patch.coverUrl = cover;
    }
    if (tags.length > 0) {
      patch.tags = tags;
    }
    if (types.length > 0) {
      patch.categoryName = types.join(" / ");
    }
    if (score) {
      patch.score = score;
    }
    if (heat) {
      patch.heat = heat;
    }
    if (views) {
      patch.views = views;
    }
    if (releaseDate) {
      patch.onlineDate = releaseDate;
    }
    var offline = extract("全(\\d+)集", html);
    if (offline) {
      patch.totalEpisode = parseInt(offline, 10) || 0;
    }
    return patch;
  } catch (error) {
    return null;
  }
}

module.exports = {
  validCategory: validCategory,
  categories: categories,
  filters: filters,
  catalogPage: catalogPage,
  search: search,
  detail: detail,
  resolveMedia: resolveMedia,
  suggestions: suggestions,
  validRecommendation: validRecommendation,
  recommendations: recommendations,
  coverAddress: coverAddress,
  needsExtraMetadata: needsExtraMetadata,
  extraMetadata: extraMetadata
};
