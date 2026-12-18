// 極速追劇 (jisuzhuiju.com) module, written for D-TV 2026-12-18 against
// the live site structure:
//   GET /filter?channel={1..5}&type={id}&area={name}&year={yyyy}&sort={hot|time|score}&page={n}
//   GET /search?keyword={q}&field=all&page={n}&sort=hits
//   GET /detail/{id}.html           (source tabs + episode grids)
//   GET /api/play-url?vodId=&playFrom=&index=  -> {code, mode, url}
// No login or VIP wall was observed; playback lines resolve server-side
// to native m3u8/mp4 (mode:"native") or an iframe embed (skipped, never
// worked around). The site rate-limits (HTTP 429); that surfaces as a
// formal retry error.
var SITE = "https://www.jisuzhuiju.com";
var USER_AGENT = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36";

var CATEGORIES = [
  { id: "1", name: "電視劇" },
  { id: "2", name: "電影" },
  { id: "3", name: "動漫" },
  { id: "4", name: "綜藝" },
  { id: "5", name: "短劇" }
];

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

function fetchHtml(url, referer) {
  var res = host.fetch({
    url: url,
    headers: { Referer: referer || SITE + "/", "User-Agent": USER_AGENT },
    timeoutMs: 25000,
    limit: 6 * 1024 * 1024,
    acceptStatus: [400, 403, 404, 429, 500]
  });
  if (res.status === 429) {
    // The host fetch layer already retried with backoff before this
    // surfaces; resolveMedia treats this message as rate-limited and
    // aborts the whole round instead of hitting every line.
    throw new Error("極速追劇請求過於頻繁（HTTP 429），請稍後重試");
  }
  var body = String(res.body || "");
  if (body.indexOf("验证码") >= 0 && body.indexOf("vod-card") < 0) {
    throw new Error("極速追劇站點要求人機驗證，請完成驗證後重試");
  }
  return body;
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

// Cards: <a href="/detail/{id}.html"><div class="vod-card"> cover img,
// vod-badge-episodes （全N集/更新至N集）, vod-title, vod-subtitle genres.
function cardsFromHtml(html, category) {
  var items = [];
  var seen = {};
  var pattern = /<a href="\/detail\/(\d+)\.html"[^>]*>\s*<div class="vod-card">([\s\S]*?)<\/a>/g;
  var match;
  while ((match = pattern.exec(html)) !== null) {
    var sourceId = match[1];
    if (seen[sourceId]) {
      continue;
    }
    var inner = match[2];
    var title = stripTags(extract("<p class=\"vod-title[^\"]*\">([\\s\\S]*?)</p>", inner));
    if (!title) {
      continue;
    }
    seen[sourceId] = true;
    var cover = extract("<img[^>]*src=\"(https?:[^\"]+)\"", inner);
    var badge = stripTags(extract("vod-badge-episodes\">([^<]+)<", inner));
    var subtitle = stripTags(extract("<p class=\"vod-subtitle[^\"]*\">([\\s\\S]*?)</p>", inner));
    var tags = [];
    if (subtitle) {
      var parts = subtitle.split(/[,，、]/);
      for (var i = 0; i < parts.length && tags.length < 8; i++) {
        var tag = parts[i].trim();
        if (tag && tags.indexOf(tag) < 0) {
          tags.push(tag);
        }
      }
    }
    var total = 0;
    var totalMatch = /全(\d+)集/.exec(badge);
    if (totalMatch) {
      total = parseInt(totalMatch[1], 10) || 0;
    }
    items.push({
      id: host.dramaId(sourceId),
      source: host.source,
      sourceId: sourceId,
      title: title,
      name: title,
      cover: cover,
      remark: badge,
      badge: badge,
      tags: tags,
      totalEpisode: total,
      categoryName: categoryName(category),
      releaseStatus: total > 0 ? "finished" : (badge.indexOf("更新") >= 0 ? "ongoing" : "")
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

function catalogPage(page, category, filters) {
  if (!validCategory(category)) {
    throw new Error("極速追劇分類無效，請重新整理分類");
  }
  var current = page > 0 ? page : 1;
  var sort = filterPick(filters, "sort") || "hot";
  if (["hot", "time", "score"].indexOf(sort) < 0) {
    sort = "hot";
  }
  var url = SITE + "/filter?channel=" + encodeURIComponent(category) +
    "&type=" + encodeURIComponent(filterPick(filters, "type")) +
    "&area=" + encodeURIComponent(filterPick(filters, "area")) +
    "&year=" + encodeURIComponent(filterPick(filters, "year")) +
    "&sort=" + sort + "&page=" + current;
  var html = fetchHtml(url);
  var items = cardsFromHtml(html, category);
  var maxPage = current;
  var plain = html.replace(/&amp;/g, "&");
  var pagePattern = /[?&]page=(\d+)/g;
  var pageMatch;
  while ((pageMatch = pagePattern.exec(plain)) !== null) {
    var number = parseInt(pageMatch[1], 10);
    if (number > maxPage) {
      maxPage = number;
    }
  }
  return { items: items, hasMore: items.length > 0 && current < maxPage };
}

// Filter groups are scraped from the channel's own /filter page: type ids,
// area names and years exactly as the site offers them, plus its three
// sort orders （熱度/上映時間/評分）.
function filters(category) {
  var groups = [{
    id: "sort",
    name: "排序",
    options: [
      { id: "hot", name: "熱度排序" },
      { id: "time", name: "上映時間" },
      { id: "score", name: "評分排序" }
    ]
  }];
  if (!validCategory(category)) {
    return groups;
  }
  var html = "";
  try {
    html = fetchHtml(SITE + "/filter?channel=" + encodeURIComponent(category));
  } catch (error) {
    return groups;
  }
  var byGroup = { type: [], area: [], year: [] };
  var seen = { type: { "": true }, area: { "": true }, year: { "": true } };
  var pattern = /<a href="\/filter\?([^"]+)"[^>]*>([^<]{1,24})<\/a>/g;
  var match;
  while ((match = pattern.exec(html)) !== null) {
    var query = match[1].replace(/&amp;/g, "&");
    var label = decodeHtml(match[2]);
    if (!label || label === "全部") {
      continue;
    }
    var params = {};
    var pairs = query.split("&");
    for (var i = 0; i < pairs.length; i++) {
      var eq = pairs[i].indexOf("=");
      if (eq > 0) {
        try {
          params[pairs[i].slice(0, eq)] = decodeURIComponent(pairs[i].slice(eq + 1));
        } catch (error) {
          params[pairs[i].slice(0, eq)] = pairs[i].slice(eq + 1);
        }
      }
    }
    if (params.channel !== String(category)) {
      continue;
    }
    var groupId = "";
    var value = "";
    if (params.type && !params.area && !params.year) {
      groupId = "type";
      value = params.type;
    } else if (params.area && !params.type && !params.year) {
      groupId = "area";
      value = params.area;
    } else if (params.year && !params.type && !params.area) {
      groupId = "year";
      value = params.year;
    } else {
      continue;
    }
    if (!value || seen[groupId][value]) {
      continue;
    }
    seen[groupId][value] = true;
    byGroup[groupId].push({ id: value, name: label });
  }
  var defs = [
    { id: "type", name: "類型" },
    { id: "area", name: "地區" },
    { id: "year", name: "年份" }
  ];
  for (var d = 0; d < defs.length; d++) {
    if (byGroup[defs[d].id].length > 0) {
      groups.push({
        id: defs[d].id,
        name: defs[d].name,
        options: [{ id: "", name: "全部" }].concat(byGroup[defs[d].id])
      });
    }
  }
  return groups;
}

// Search results use a list card: poster anchor, title anchor, type label
// and meta rows （主演/类型 · 年份 · 地区/简介）.
function searchCardsFromHtml(html) {
  var items = [];
  var seen = {};
  var parts = html.split('class="search-item"');
  for (var i = 1; i < parts.length; i++) {
    var block = parts[i];
    var idMatch = /href="\/detail\/(\d+)\.html"/.exec(block);
    if (!idMatch || seen[idMatch[1]]) {
      continue;
    }
    var title = stripTags(extract("search-item-title[^>]*>([\\s\\S]*?)</a>", block));
    if (!title) {
      continue;
    }
    seen[idMatch[1]] = true;
    var cover = extract("<img[^>]*src=\"(https?:[^\"]+)\"", block);
    var typeText = stripTags(extract("search-item-type\">([^<]+)<", block));
    var metaText = stripTags(extract("类型[:：]</span>\\s*<span class=\"search-meta-value\">([\\s\\S]*?)</span>", block));
    var year = (/((?:19|20)\d{2})/.exec(metaText) || ["", ""])[1];
    var intro = stripTags(extract("简介[:：]</span>\\s*<span class=\"search-meta-value\">([\\s\\S]*?)</span>", block));
    items.push({
      id: host.dramaId(idMatch[1]),
      source: host.source,
      sourceId: idMatch[1],
      title: title,
      name: title,
      cover: cover,
      intro: intro,
      onlineDate: year,
      categoryName: typeText === "电视剧" ? "電視劇" : typeText === "电影" ? "電影" :
        typeText === "动漫" ? "動漫" : typeText === "综艺" ? "綜藝" :
        typeText === "短剧" ? "短劇" : ""
    });
  }
  return items;
}

function search(page, query, filters) {
  var keyword = String(query || "").trim();
  if (!keyword) {
    return { items: [], hasMore: false };
  }
  var current = page > 0 ? page : 1;
  var url = SITE + "/search?keyword=" + encodeURIComponent(keyword) +
    "&field=all&sort=hits&page=" + current;
  var html = fetchHtml(url);
  var items = searchCardsFromHtml(html);
  var plain = html.replace(/&amp;/g, "&");
  var hasMore = items.length > 0 &&
    plain.indexOf("page=" + (current + 1)) >= 0;
  return { items: items, hasMore: hasMore };
}

// Detail source tabs + panels: tab names in order, one .source-panel per
// line in the same order, episode anchors /vodplay/{id}-{line}-{index}.html.
function sourceBlocks(html) {
  var labels = [];
  var tabPattern = /<button class="source-tab[^"]*"[^>]*data-target="source-(\d+)"[^>]*>([^<]+)<\/button>/g;
  var tabMatch;
  while ((tabMatch = tabPattern.exec(html)) !== null) {
    labels[parseInt(tabMatch[1], 10)] = decodeHtml(tabMatch[2]);
  }
  var blocks = [];
  var parts = html.split(/id="source-(\d+)"/);
  // parts: [before, index, segment, index, segment, ...]
  for (var i = 1; i + 1 < parts.length; i += 2) {
    var panelIndex = parseInt(parts[i], 10);
    var segment = parts[i + 1];
    var links = [];
    var linkPattern = /<a href="\/vodplay\/(\d+)-([a-zA-Z0-9]+)-(\d+)\.html"[^>]*>([^<]*)<\/a>/g;
    var linkMatch;
    var seenIndex = {};
    while ((linkMatch = linkPattern.exec(segment)) !== null) {
      var key = linkMatch[2] + "-" + linkMatch[3];
      if (seenIndex[key]) {
        continue;
      }
      seenIndex[key] = true;
      links.push({
        detailId: linkMatch[1],
        line: linkMatch[2],
        index: linkMatch[3],
        label: decodeHtml(linkMatch[4])
      });
    }
    if (links.length) {
      blocks.push({
        name: labels[panelIndex] || ("線路" + (blocks.length + 1)),
        line: links[0].line,
        links: links
      });
    }
  }
  return blocks;
}

function metaField(html, label) {
  var pattern = new RegExp("meta-label\">" + label + "[:：]</span>\\s*<span class=\"meta-value\">([\\s\\S]*?)</span>");
  var match = pattern.exec(html);
  return match ? stripTags(match[1]) : "";
}

function episodeNumberOf(label) {
  var text = String(label || "").trim();
  var match = /第\s*(\d+)\s*[集話话期回]/.exec(text);
  if (match) {
    return parseInt(match[1], 10);
  }
  if (/^\d+$/.test(text)) {
    return parseInt(text, 10);
  }
  return null;
}

function lineRank(line) {
  // Direct m3u8 lines first; official-platform lines last (their resolved
  // URLs are the most likely to be iframe embeds or short-lived).
  if (/m3u8/i.test(line)) {
    return 0;
  }
  if (["bilibili", "qiyi", "qq", "youku"].indexOf(line) >= 0) {
    return 2;
  }
  return 1;
}

function detail(sourceId) {
  var html = fetchHtml(SITE + "/detail/" + sourceId + ".html");
  if (!html || html.indexOf("detail-title") < 0) {
    throw new Error("極速追劇找不到這部影片");
  }
  var title = stripTags(extract("<h1 class=\"detail-title\">([\\s\\S]*?)</h1>", html)) || sourceId;
  var cover = extract("detail-poster-wrapper\">[\\s\\S]{0,300}?<img src=\"(https?:[^\"]+)\"", html);
  var tags = [];
  var tagPattern = /<span class="tag-pill">([^<]+)<\/span>/g;
  var tagMatch;
  while ((tagMatch = tagPattern.exec(html)) !== null && tags.length < 12) {
    var tag = decodeHtml(tagMatch[1]);
    if (tag && tags.indexOf(tag) < 0) {
      tags.push(tag);
    }
  }
  var actorsText = metaField(html, "主演");
  var directorText = metaField(html, "导演") || metaField(html, "導演");
  var yearText = metaField(html, "年份");
  var intro = "";
  var introMatch = /简介<\/h2>([\s\S]{0,4000}?)(?:<h2|<div class="source-)/.exec(html);
  if (introMatch) {
    intro = stripTags(introMatch[1]).replace(/^展开全部\s*/, "");
  }
  var castLines = [];
  if (actorsText) {
    castLines.push("主演：" + actorsText);
  }
  if (directorText) {
    castLines.push("導演：" + directorText);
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
    categoryName: "",
    onlineDate: (/^\d{4}/.exec(yearText) || [""])[0],
    totalEpisode: 0
  };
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
    if (!best ||
        blocks[b].links.length > best.links.length ||
        (blocks[b].links.length === best.links.length &&
          lineRank(blocks[b].line) < lineRank(best.line))) {
      best = blocks[b];
    }
  }
  if (!best) {
    throw new Error("極速追劇這部影片暫無可播放線路");
  }
  var chapters = [];
  for (var c = 0; c < best.links.length; c++) {
    var link = best.links[c];
    var extracted = episodeNumberOf(link.label);
    var number = extracted !== null ? extracted : (c + 1);
    chapters.push({
      id: host.chapterId(sourceId, link.line + "-" + link.index),
      source: host.source,
      title: best.links.length === 1 ? "1" : String(number),
      currentEpisode: number,
      pageUrl: SITE + "/vodplay/" + link.detailId + "-" + link.line + "-" + link.index + ".html",
      referer: SITE + "/",
      vip: false
    });
  }
  drama.totalEpisode = chapters.length;
  return { drama: drama, chapters: chapters };
}

function chapterKey(chapter) {
  var id = chapter && chapter.id ? String(chapter.id) : "";
  var pos = id.lastIndexOf(":");
  return pos >= 0 ? id.slice(pos + 1) : id;
}

function playURL(vodId, line, index) {
  var url = SITE + "/api/play-url?vodId=" + encodeURIComponent(vodId) +
    "&playFrom=" + encodeURIComponent(line) +
    "&index=" + encodeURIComponent(index);
  var body = fetchHtml(url, SITE + "/vodplay/" + vodId + "-" + line + "-" + index + ".html");
  var data = null;
  try {
    data = JSON.parse(body);
  } catch (error) {
    throw new Error("極速追劇播放介面回傳異常內容");
  }
  if (!data || data.code !== 200 || !data.url) {
    throw new Error(data && data.message ? "極速追劇：" + data.message : "極速追劇播放位址解析失敗");
  }
  if (data.mode && data.mode !== "native") {
    // Iframe-embed lines cannot play in the native player; skip them
    // instead of trying to extract media from the embed page.
    throw new Error("極速追劇此線路僅提供嵌入播放");
  }
  return String(data.url);
}

var RESOLVE_BUDGET_MS = 40000;

function isRateLimited(error) {
  var text = String((error && error.message) || error || "");
  return text.indexOf("429") >= 0 || text.indexOf("請求過於頻繁") >= 0;
}

function resolveMedia(task) {
  var chapter = (task && task.chapter) || {};
  var key = chapterKey(chapter);
  var split = key.lastIndexOf("-");
  var ownLine = split > 0 ? key.slice(0, split) : "";
  var ownIndex = split > 0 ? key.slice(split + 1) : "";
  var dramaId = String((task && task.dramaId) || "");
  var vodId = dramaId.indexOf(":") >= 0 ? dramaId.slice(dramaId.indexOf(":") + 1) : "";
  if (!vodId && chapter.pageUrl) {
    var pageMatch = /\/vodplay\/(\d+)-([a-zA-Z0-9]+)-(\d+)\.html/.exec(chapter.pageUrl);
    if (pageMatch) {
      vodId = pageMatch[1];
      ownLine = pageMatch[2];
      ownIndex = pageMatch[3];
    }
  }
  if (!vodId || !ownLine || !ownIndex) {
    throw new Error("極速追劇缺少這一集的播放參數");
  }
  var startedAt = Date.now();
  // Enumerate every line on the detail page and resolve the same episode
  // index on each, so the player offers a line picker with fallbacks.
  var blocks = [];
  try {
    blocks = sourceBlocks(fetchHtml(SITE + "/detail/" + vodId + ".html"));
  } catch (error) {
    if (isRateLimited(error)) {
      throw error;
    }
    blocks = [];
  }
  var order = [];
  var seenLine = {};
  function pushLine(line, name) {
    if (line && !seenLine[line]) {
      seenLine[line] = true;
      order.push({ line: line, name: name || line });
    }
  }
  pushLine(ownLine, "");
  var rest = blocks.slice().sort(function (x, y) {
    return lineRank(x.line) - lineRank(y.line);
  });
  for (var i = 0; i < rest.length; i++) {
    pushLine(rest[i].line, rest[i].name);
  }
  var options = [];
  var seenURL = {};
  var lastError = null;
  for (var o = 0; o < order.length; o++) {
    if (options.length > 0 && Date.now() - startedAt > RESOLVE_BUDGET_MS) {
      break;
    }
    try {
      var url = playURL(vodId, order[o].line, ownIndex);
      if (!/^https?:\/\//.test(url) || seenURL[url]) {
        continue;
      }
      seenURL[url] = true;
      options.push({
        url: url,
        referer: SITE + "/",
        quality: 0,
        label: order[o].name || order[o].line
      });
    } catch (error) {
      lastError = error;
      if (isRateLimited(error)) {
        // Rate-limited: stop the round here. Trying the remaining
        // lines would only earn more 429s and extend the cooldown.
        // Lines already resolved stay usable.
        break;
      }
    }
  }
  if (options.length === 0) {
    throw lastError || new Error("極速追劇播放位址解析失敗");
  }
  var primary = options[0];
  var media = { url: primary.url, referer: primary.referer, quality: 0, label: primary.label };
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

// —— Extended API: cover / metadata (same shapes as kkys). ——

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
    throw new Error("極速追劇條目 ID 無效");
  }
  return detail(sid).drama.cover || "";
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
