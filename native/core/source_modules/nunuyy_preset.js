var BASES = [
  "https://nnyy.in",
  "https://www.nnyy.in"
];
var UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36";
var activeBase = BASES[0];

var CATEGORIES = [
  { id: "dianying", name: "電影" },
  { id: "dianshiju", name: "電視劇" },
  { id: "zongyi", name: "綜藝" },
  { id: "dongman", name: "動漫" }
];

var CAT_MAP = {};
for (var ci = 0; ci < CATEGORIES.length; ci++) {
  CAT_MAP[CATEGORIES[ci].id] = CATEGORIES[ci];
}

// 站方篩選（2026-12-08 以真站分類頁核實）：
// genre / country / year / ob（click 按人氣、rating 按評分）
var GENRES = {
  dianying: [["ju-qing", "剧情"], ["xi-ju", "喜剧"], ["ai-qing", "爱情"], ["dong-zuo", "动作"], ["jing-song", "惊悚"], ["fan-zui", "犯罪"], ["xuan-yi", "悬疑"], ["kong-bu", "恐怖"], ["ke-huan", "科幻"], ["qi-huan", "奇幻"], ["chuan-ji", "传记"], ["zhan-zheng", "战争"], ["jia-ting", "家庭"], ["mao-xian", "冒险"], ["ren-xing", "人性"], ["qing-chun", "青春"], ["li-shi", "历史"], ["wen-yi", "文艺"], ["wen-qing", "温情"], ["gao-xiao", "搞笑"]],
  dianshiju: [["ju-qing", "剧情"], ["ai-qing", "爱情"], ["xi-ju", "喜剧"], ["xuan-yi", "悬疑"], ["fan-zui", "犯罪"], ["gu-zhuang", "古装"], ["qi-huan", "奇幻"], ["jing-song", "惊悚"], ["ke-huan", "科幻"], ["jia-ting", "家庭"], ["dong-zuo", "动作"], ["li-shi", "历史"], ["qing-chun", "青春"], ["gao-xiao", "搞笑"], ["tui-li", "推理"], ["zhan-zheng", "战争"], ["ren-xing", "人性"], ["nv-xing", "女性"], ["tong-xing", "同性"], ["wu-xia", "武侠"]],
  zongyi: [["zhen-ren-xiu", "真人秀"], ["tuo-kou-xiu", "脱口秀"], ["yin-le", "音乐"], ["gao-xiao", "搞笑"], ["xi-ju", "喜剧"], ["mei-shi", "美食"], ["wen-qing", "温情"], ["wen-hua", "文化"], ["ge-wu", "歌舞"], ["qing-chun", "青春"], ["ai-qing", "爱情"], ["jia-ting", "家庭"], ["xuan-xiu", "选秀"]],
  dongman: [["xi-ju", "喜剧"], ["qi-huan", "奇幻"], ["mao-xian", "冒险"], ["ju-qing", "剧情"], ["ke-huan", "科幻"], ["dong-zuo", "动作"], ["gao-xiao", "搞笑"], ["ai-qing", "爱情"], ["jia-ting", "家庭"], ["er-tong", "儿童"], ["duan-pian", "短片"], ["wen-qing", "温情"], ["xuan-yi", "悬疑"], ["qing-chun", "青春"], ["re-xue", "热血"], ["cheng-zhang", "成长"], ["tong-nian", "童年"], ["zhi-yu", "治愈"], ["jing-dian", "经典"], ["fan-zui", "犯罪"]]
};
var COUNTRIES = {
  dianying: [["cn", "大陆"], ["us", "美国"], ["hk", "香港"], ["tw", "台湾"], ["jp", "日本"], ["kr", "韩国"], ["gb", "英国"], ["fr", "法国"], ["de", "德国"], ["it", "意大利"], ["es", "西班牙"], ["in", "印度"], ["th", "泰国"], ["ru", "俄罗斯"]],
  dianshiju: [["cn", "大陆"], ["us", "美国"], ["hk", "香港"], ["tw", "台湾"], ["jp", "日本"], ["kr", "韩国"], ["gb", "英国"], ["fr", "法国"], ["de", "德国"], ["it", "意大利"], ["es", "西班牙"], ["in", "印度"], ["th", "泰国"], ["ru", "俄罗斯"]],
  zongyi: [["cn", "大陆"], ["us", "美国"], ["hk", "香港"], ["tw", "台湾"], ["jp", "日本"], ["kr", "韩国"], ["gb", "英国"]],
  dongman: [["cn", "大陆"], ["us", "美国"], ["hk", "香港"], ["tw", "台湾"], ["jp", "日本"], ["kr", "韩国"], ["gb", "英国"], ["fr", "法国"]]
};
var YEARS = [];
(function () {
  for (var y = 2026; y >= 2010; y--) YEARS.push([String(y), String(y)]);
  YEARS.push(["lt__2010", "2010以前"]);
})();

function str(v) {
  return v === null || v === undefined ? "" : String(v);
}

function decodeHtml(text) {
  return str(text)
    .replace(/&amp;/g, "&")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&quot;/g, "\"")
    .replace(/&#0?39;/g, "'")
    .replace(/&nbsp;/g, " ")
    .trim();
}

function stripTags(text) {
  return decodeHtml(str(text).replace(/<[^>]+>/g, " ")).replace(/\s+/g, " ").trim();
}

function absUrl(url, base) {
  var u = decodeHtml(url);
  if (!u || u.indexOf("data:image") === 0) return "";
  if (/^https?:\/\//i.test(u)) return u;
  if (u.indexOf("//") === 0) return "https:" + u;
  var b = base || activeBase;
  if (u.charAt(0) === "/") return b + u;
  return b + "/" + u;
}

function pageOf(page) {
  var n = Number(page);
  return Number.isFinite(n) && n > 0 ? Math.floor(n) : 1;
}

function fetchPath(path, referer) {
  var lastErr = null;
  for (var i = 0; i < BASES.length; i++) {
    var base = i === 0 ? activeBase : BASES[i];
    if (i > 0 && base === activeBase) continue;
    try {
      var res = host.fetch({
        url: base + path,
        headers: {
          "User-Agent": UA,
          "Accept": "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8",
          "Accept-Language": "zh-CN,zh;q=0.9,zh-TW;q=0.8",
          "Referer": referer || (base + "/")
        },
        timeoutMs: 20000,
        limit: 8 * 1024 * 1024,
        acceptStatus: [400, 403, 404, 500]
      });
      var st = (res && res.status) || 200;
      var body = str(res && res.body);
      if (st >= 200 && st < 300 && body.length > 20) {
        activeBase = base;
        return body;
      }
      lastErr = new Error("努努影院請求失敗（HTTP " + st + "）");
    } catch (e) {
      lastErr = e;
    }
  }
  throw lastErr || new Error("努努影院無法連線");
}

function parseCards(html, categoryName) {
  var items = [];
  var seen = {};
  var blocks = str(html).split(/<li(?:\s[^>]*)?>/i);
  for (var i = 1; i < blocks.length; i++) {
    var chunk = blocks[i].slice(0, 1800);
    var idM = /href="\/(dianying|dianshiju|zongyi|dongman)\/(\d+)\.html"/i.exec(chunk);
    if (!idM) continue;
    var cat = idM[1].toLowerCase();
    var numId = idM[2];
    var sid = cat + "-" + numId;
    if (seen[sid]) continue;
    seen[sid] = true;

    var titleM = /<h2>\s*<a[^>]*>([\s\S]*?)<\/a>\s*<\/h2>/i.exec(chunk) ||
      /alt="([^"]+)"/i.exec(chunk);
    var title = titleM ? stripTags(titleM[1]) : ("影視 " + numId);

    // 站方卡片用懶載入 data-src，冇 src 屬性；先取 data-src 再取 src
    var imgM = /<img[^>]*data-src="([^"]+)"/i.exec(chunk) ||
      /<img[^>]*src="(?!data:image)([^"]+)"/i.exec(chunk);
    var cover = imgM ? absUrl(imgM[1]) : "";

    // 年份＋地區（<div class="countrie"><span>2027</span><span>大陆</span></div>）
    var meta = [];
    var counM = /<div class="countrie"[^>]*>([\s\S]*?)<\/div>/i.exec(chunk);
    if (counM) {
      var sRe = /<span[^>]*>([^<]+)<\/span>/gi;
      var sm;
      while ((sm = sRe.exec(counM[1])) !== null) {
        var t = stripTags(sm[1]);
        if (t && meta.indexOf(t) < 0) meta.push(t);
      }
    }
    var remark = meta.join(" · ");
    // 年份徽章已移除：countrie 第一個 span 係年份，但站方數據成日係未來年份
    //（2026-12-09 真站核實：2030／2028／2027），顯示出嚟係錯；remark
    //「年份 · 地區」保留，詳情頁照見。
    var badges = [];

    var item = {
      id: host.dramaId(sid),
      source: host.source,
      sourceId: sid,
      title: title,
      name: title,
      remark: remark,
      desc: remark,
      intro: "",
      cover: cover,
      coverUrl: cover,
      badges: badges,
      categoryName: categoryName || (CAT_MAP[cat] ? CAT_MAP[cat].name : ""),
    };
    // 電影得 1 條片；電視劇／綜藝／動漫集數未知（列表頁完全無集數資訊），唔填，
    // 等 Go 側 episodes 歸 0、app 唔顯示「共 X 集」；入詳情頁先有真實集數
    if (cat === "dianying") {
      item.totalEpisode = 1;
      item.episodeCount = 1;
    }
    items.push(item);
  }
  return items;
}

function validCategory(category) {
  return !!CAT_MAP[str(category)];
}

function categories() {
  return CATEGORIES.map(function (c) { return { id: c.id, name: c.name }; });
}

function optionsOf(pairs) {
  var out = [{ id: "", name: "全部" }];
  for (var i = 0; i < pairs.length; i++) {
    out.push({ id: pairs[i][0], name: pairs[i][1] });
  }
  return out;
}

function filters(category) {
  var cat = CAT_MAP[str(category)] || CATEGORIES[0];
  return [
    { id: "sort", name: "排序", options: [{ id: "", name: "默认" }, { id: "click", name: "按人气" }, { id: "rating", name: "按评分" }] },
    { id: "genre", name: "类型", options: optionsOf(GENRES[cat.id] || []) },
    { id: "country", name: "地区", options: optionsOf(COUNTRIES[cat.id] || []) },
    { id: "year", name: "年代", options: optionsOf(YEARS) }
  ];
}

function catalogPage(page, category, opts) {
  var current = pageOf(page);
  var cat = CAT_MAP[str(category)] || CATEGORIES[0];
  var o = opts || {};
  var qs = [];
  if (o.genre) qs.push("genre=" + encodeURIComponent(str(o.genre)));
  if (o.country) qs.push("country=" + encodeURIComponent(str(o.country)));
  if (o.year) qs.push("year=" + encodeURIComponent(str(o.year)));
  if (o.sort) qs.push("ob=" + encodeURIComponent(str(o.sort)));
  if (current > 1) qs.push("page=" + current);
  var path = "/" + cat.id + "/" + (qs.length ? ("?" + qs.join("&")) : "");
  var html = fetchPath(path);
  var items = parseCards(html, cat.name);
  // 站方分類頁冇分頁連結；每頁固定 24 項，滿頁即視為有下一頁
  return { items: items, hasMore: items.length >= 24 };
}

function search(page, query) {
  var kw = stripTags(query);
  if (!kw) return { items: [], hasMore: false };
  var current = pageOf(page);
  var path = "/so?q=" + encodeURIComponent(kw) + (current > 1 ? ("&page=" + current) : "");
  var html = fetchPath(path);
  var items = parseCards(html, "");
  return { items: items, hasMore: items.length >= 24 };
}

function splitSid(sourceId) {
  var sid = str(sourceId).trim();
  var pre = host.source + ":";
  if (sid.indexOf(pre) === 0) sid = sid.slice(pre.length);
  var m = /^(dianying|dianshiju|zongyi|dongman)-(\d+)$/i.exec(sid);
  if (m) return { sid: m[1].toLowerCase() + "-" + m[2], cat: m[1].toLowerCase(), numId: m[2] };
  var num = sid.replace(/[^\d]/g, "");
  return { sid: "dianying-" + num, cat: "dianying", numId: num };
}

function extractNames(blockHtml) {
  var names = [];
  var re = /<a[^>]*>([^<]+)<\/a>/gi;
  var m;
  while ((m = re.exec(blockHtml)) !== null) {
    var t = stripTags(m[1]);
    if (t && names.indexOf(t) < 0) names.push(t);
  }
  return names;
}

// Episode number from a label, rejecting date-named variety labels
// (20260905, 第20261010期上, 260905回顧特輯), years and quality tags
// (4K/1080P) so they never become fake episode numbers. Returns null
// when the label carries no real episode number.
function episodeNumberOf(label) {
  var s = str(label).trim();
  if (!s) return null;
  if (/\d{4}[-\/]?\d{2}[-\/]?\d{2}/.test(s)) return null;
  if (/^\d{6}(?!\d)/.test(s)) return null;
  var m = /第\s*(\d{1,4})\s*[集期话話]/.exec(s) ||
    /^(?:EP|E)\s*(\d{1,4})$/i.exec(s) ||
    /^(\d{1,4})$/.exec(s) ||
    /^(\d{1,4})\s*[-_]/.exec(s);
  if (!m) return null;
  var n = parseInt(m[1], 10);
  if (!(n > 0) || n >= 10000) return null;
  if (n >= 1900 && n <= 2099 && /^\d{4}$/.test(s)) return null;
  return n;
}

function detail(sourceId) {
  var parsed = splitSid(sourceId);
  if (!parsed.numId) throw new Error("努努影院編號無效");
  var sid = parsed.sid;
  var detailPath = "/" + parsed.cat + "/" + parsed.numId + ".html";
  var html = fetchPath(detailPath);

  var titleM = /<h1 class="product-title"[^>]*>([\s\S]*?)(?:<span|<\/h1>)/i.exec(html) ||
    /<title>《?([^《》<]+)》?/i.exec(html);
  var title = titleM ? stripTags(titleM[1]) : ("影視 " + parsed.numId);

  var imgM = /<img[^>]*class="[^"]*detail-img[^"]*"[^>]*src="([^"]+)"/i.exec(html) ||
    /<img[^>]*src="([^"]*\/nnimg\/[^"]+)"/i.exec(html);
  var cover = imgM ? absUrl(imgM[1]) : absUrl("/nnimg/" + parsed.numId + ".jpg");

  var introM = /剧情简介：\s*<span>([\s\S]*?)<\/span>/i.exec(html) ||
    /<meta\s+name="description"\s+content="([^"]*)"/i.exec(html);
  var intro = introM ? stripTags(introM[1]) : "";

  var tags = [];
  var typeM = /类型：\s*<span>([\s\S]*?)<\/span>/i.exec(html);
  if (typeM) {
    var tRe = /<a[^>]*>([\s\S]*?)<\/a>/gi;
    var tm;
    while ((tm = tRe.exec(typeM[1])) !== null && tags.length < 10) {
      var t = stripTags(tm[1]);
      if (t && tags.indexOf(t) < 0) tags.push(t);
    }
  }

  var cast = [];
  var dirM = /导演：\s*<span>([\s\S]*?)<\/span>/i.exec(html);
  if (dirM) {
    extractNames(dirM[1]).forEach(function (n) {
      cast.push({ name: n, role: "导演", actor: n });
    });
  }
  var actM = /主演：\s*<span>([\s\S]*?)<\/span>/i.exec(html);
  if (actM) {
    extractNames(actM[1]).forEach(function (n) {
      cast.push({ name: n, role: "主演", actor: n });
    });
  }

  var chapters = [];
  var epRe = /<li[^>]*class="[^"]*play-btn[^"]*"[^>]*ep_slug="([^"]+)"[^>]*>[\s\S]*?<a[^>]*>([\s\S]*?)<\/a>/gi;
  var em;
  while ((em = epRe.exec(html)) !== null) {
    var slug = str(em[1]).trim();
    var rawLabel = stripTags(em[2]) || slug;
    chapters.push({
      id: host.chapterId(sid, slug),
      source: host.source,
      title: rawLabel,
      name: rawLabel,
      currentEpisode: episodeNumberOf(rawLabel) || 0,
      pageUrl: activeBase + "/_gp/" + parsed.numId + "/" + encodeURIComponent(slug),
      referer: activeBase + detailPath
    });
  }
  // 數字集數按集號升序並顯示純數字；日期命名綜藝（20260905、
  // 第20261010期上）與語言版等非集號標籤保留原始集名與站方順序，
  // currentEpisode 依序編號，避免日期變假集號（D-TV host 標籤規則）。
  var latestLabel = chapters.length ? chapters[0].title : "";
  var numbered = chapters.filter(function (c) { return c.currentEpisode > 0; });
  var mostlyNumbered = chapters.length > 0 && numbered.length >= chapters.length / 2;
  if (mostlyNumbered) {
    // 數字集升序；先導片/預告片等附加集保留原始標籤排在後面。
    var extras = chapters.filter(function (c) { return !(c.currentEpisode > 0); });
    numbered.sort(function (a, b) { return a.currentEpisode - b.currentEpisode; });
    numbered.forEach(function (c) { c.title = String(c.currentEpisode); c.name = c.title; });
    chapters = numbered.concat(extras);
    chapters.forEach(function (c, i) { c.currentEpisode = i + 1; });
  } else {
    // 站方綜藝列表新到舊（日期遞減）；反轉成播出順序。
    var dateKey = function (label) {
      var m = /(\d{4})[-\/]?(\d{2})[-\/]?(\d{2})/.exec(str(label));
      return m ? Number(m[1] + m[2] + m[3]) : 0;
    };
    var dated = chapters.filter(function (c) { return dateKey(c.title) > 0; });
    if (dated.length > 1 && dated.length >= chapters.length / 2 &&
        dateKey(dated[0].title) > dateKey(dated[dated.length - 1].title)) {
      chapters.reverse();
    }
    chapters.forEach(function (c, i) { c.currentEpisode = i + 1; });
  }

  return {
    drama: {
      id: host.dramaId(sid),
      source: host.source,
      sourceId: sid,
      title: title,
      name: title,
      remark: latestLabel,
      desc: intro,
      intro: intro,
      cover: cover,
      coverUrl: cover,
      tags: tags,
      cast: cast,
      categoryName: CAT_MAP[parsed.cat] ? CAT_MAP[parsed.cat].name : "影視",
      totalEpisode: chapters.length,
      episodeCount: chapters.length
    },
    chapters: chapters
  };
}

function resolveMedia(task) {
  var ch = (task && task.chapter) || {};
  var pageUrl = str(ch.pageUrl || "");
  var path = pageUrl.replace(/^https?:\/\/[^/]+/i, "");
  if (!path) {
    var parts = str(ch.id || "").split(":");
    var did = str(task && task.dramaId || "").split(":")[1] || "";
    var parsed = splitSid(did);
    var slug = parts[parts.length - 1] || "";
    if (parsed.numId && slug) {
      path = "/_gp/" + parsed.numId + "/" + encodeURIComponent(slug);
    }
  }
  if (!path) throw new Error("努努影院播放地址無效");

  var raw = fetchPath(path, ch.referer || activeBase + "/");
  var json;
  try {
    json = JSON.parse(raw);
  } catch (e) {
    throw new Error("努努影院播放數據解析失敗");
  }
  var plays = (json && Array.isArray(json.video_plays)) ? json.video_plays : [];
  var variants = [];
  for (var i = 0; i < plays.length; i++) {
    var p = plays[i] || {};
    var u = str(p.play_data).trim();
    if (!u) continue;
    try { u = decodeURIComponent(u); } catch (e2) {}
    if (!/^https?:\/\//i.test(u)) continue;
    var isHls = /\.m3u8(?:[?#]|$)/i.test(u);
    variants.push({
      url: u,
      referer: activeBase + "/",
      quality: 1080,
      label: (p.src_site ? p.src_site.toUpperCase() + " " : "") + (isHls ? "HLS" : "MP4"),
      credentials: { userAgent: UA, referer: activeBase + "/" }
    });
  }
  if (!variants.length) throw new Error("努努影院暫無可用播放線路");
  var primary = variants[0];
  return {
    url: primary.url,
    referer: primary.referer,
    quality: primary.quality,
    label: primary.label,
    credentials: primary.credentials,
    variants: variants
  };
}

function suggestions(query) {
  try {
    var res = search(1, query);
    var out = [];
    for (var i = 0; i < res.items.length && out.length < 8; i++) {
      var t = res.items[i].title;
      if (t && out.indexOf(t) < 0) out.push(t);
    }
    return out;
  } catch (e) {
    return [];
  }
}

function validRecommendation() { return true; }

function recommendations(genre, cursor, seen) {
  var page = (typeof cursor === "number" && cursor > 0) ? Math.floor(cursor) : 1;
  var exclude = {};
  if (Array.isArray(seen)) {
    seen.forEach(function (v) { exclude[str(v)] = true; });
  }
  var res = catalogPage(page, validCategory(genre) ? genre : "dianying");
  var items = res.items.filter(function (it) { return !exclude[it.id] && !exclude[it.sourceId]; });
  return { items: items, cursor: page + 1, hasMore: res.hasMore };
}

function coverAddress(drama, sourceId) {
  if (drama && (drama.cover || drama.coverUrl)) return drama.cover || drama.coverUrl;
  var sid = str(sourceId || (drama && drama.sourceId)).trim();
  return sid ? detail(sid).drama.cover : "";
}

function needsExtraMetadata(drama) {
  return !drama || (!drama.intro && !drama.desc);
}

function extraMetadata(drama, sourceId) {
  try {
    var sid = str(sourceId || (drama && drama.sourceId)).trim();
    return sid ? detail(sid).drama : null;
  } catch (e) {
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
