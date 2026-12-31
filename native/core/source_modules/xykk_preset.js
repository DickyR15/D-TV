// 小鴨看看 (xykk.tv) bundled preset for D-TV, adapted 2026-12-18 from
// the Hopeapp module v1.0.556 (no signing, no login, no VIP wall).
// D-TV adaptations: only the five top-level channels are categories
// (動漫/電影/電視劇/綜藝/短劇； sub-types stay reachable through the
// area/sort/year filters), resolveMedia returns every line as
// media.variants for the host fallback instead of probing CDN
// liveness inside the module (ApprovedDomains therefore only needs
// xykk.tv), and each line reports quality 0 with its site label.
// Original module notes follow.
//
// 小鴨看看 (xykk.tv) — Hopeapp module for the MacCMS video site
// 小鴨看看. Research + live verification 2026-11-27
// (~/workspace/exe-build/module-work/anime-sites-research/RESEARCH.md):
// no Cloudflare challenge, no login wall for playback, no paywall;
// datacenter IPs reach it fine. 1.0.57 shipped the anime channels
// only; 1.0.58 adds every other top-level channel the site has
// （電影 / 電視劇 / 綜藝 / 短劇） plus their sub-types, all verified
// live 2026-11-27 — same templates and playback chain throughout.
//
// Site structure (custom "xiaoya" template on MacCMS):
//   /channel/{type}.html        channel landing + filter panel
//   /list/{type}-{area}-{by}-----{page}---{year}.html
//                               paginated list (12 segments, 40/page)
//   /album/{code}.html          detail: source tabs + per-source ep grids
//   /play/{code}-{sid}-{nid}.html  play page with player_aaaa JSON
//   /search/{kw}----------{page}---.html   search (20/page)
//
// Playback chain: the play page embeds MacCMS player JSON
// (var player_aaaa={...}) with encrypt=0 — "url" is a plaintext
// index.m3u8, no token, no signature, no second hop. Each series has
// several play sources （線路）; some reseller CDNs are dead or block
// datacenter IPs, so resolveMedia verifies the m3u8 answers with a
// playlist and falls back across sources (same episode) when it does
// not. If every check fails the primary source URL is returned anyway
// (the app player may still manage where this check could not).
//
// Covers are portrait posters across all channels (verified anime
// 500x678 / 270x405, movie 940x1346), so no coverAlign is declared. Detail pages carry no tag/genre links
// (only year/area/type), so tags stay empty rather than guessed.
//
// 1.0.556 (health report: detail "暫無可播放線路"): titles listed
// before any play source exists (empty source-tabs, player url:"")
// now return the drama with zero chapters instead of throwing, so
// the app shows its empty-episodes state. Chapters are built from
// the fullest source rather than the first tab, and resolveMedia's
// cross-source fallback matches episodes by label number (nid
// positions can be offset between sources). All verified live
// 2026-12-17; see the notes at primarySourceOf / detail().
//
// 1.0.64 adds the extended module API (capabilities + exports in the
// same publish): suggestions via the native MacCMS typeahead
// (/index.php/ajax/suggest?mid=1&wd=, JSON, needs >= 2 chars),
// recommendations = channel list pages sorted hits_week (genre ->
// category id, cursor -> page), coverAddress + extraMetadata reusing
// the detail-page parse. No catalogState (stateless scraping) and no
// continuousFeed (lists are classic paged).

// Domain move (verified 2026-12-30): xykk.tv now answers every
// path with a 302 to gitube.tv, and the host fetch refuses
// redirects, so every catalog/detail/play fetch failed as a
// generic connection error on device. gitube.tv is the live
// site (same MacCMS paths); xykk.tv stays as a fallback domain
// in case it serves pages again. gitube.tv sits behind
// Cloudflare: a challenge page surfaces as CF_CHALLENGE for
// in-app human verification, never a bypass.
const SITE = "https://gitube.tv";
const SITE_DOMAINS = ["https://gitube.tv", "https://xykk.tv"];
const channel = "劇兔";
const USER_AGENT = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36";

// Top-level channels in site order groups, each followed by its
// sub-types (the 類型 row of the channel filter panel). Parent +
// sub-types are separate categories, same as the original dm group.
const CATS = [
  { id: "dm", name: "動漫" },
  { id: "movies", name: "電影" },
  { id: "tv", name: "電視劇" },
  { id: "tvshow", name: "綜藝" },
  { id: "sc", name: "短劇" },
];

const NETDISK_FROMS = { quark: true, baidu: true, ucpan: true, kuake: true, pikpak: true };

function str(value) {
  return value === undefined || value === null ? "" : String(value);
}

function isRecord(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function truncate(text, max) {
  const s = str(text);
  return s.length > max ? s.slice(0, max) : s;
}

function decodeHtml(text) {
  return str(text)
    .replace(/&#x([0-9a-fA-F]+);/g, (m, hex) => String.fromCodePoint(parseInt(hex, 16)))
    .replace(/&#(\d+);/g, (m, dec) => String.fromCodePoint(parseInt(dec, 10)))
    .replace(/&quot;/g, '"')
    .replace(/&apos;/g, "'")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&amp;/g, "&")
    .replace(/&nbsp;/g, " ")
    .trim();
}

function stripTags(html) {
  return decodeHtml(str(html).replace(/<[^>]+>/g, " ")).replace(/\s+/g, " ").trim();
}

function catEntry(category) {
  const id = str(category);
  for (const entry of CATS) {
    if (entry.id === id) return entry;
  }
  return CATS[0];
}

function validCategory(category) {
  const id = str(category);
  if (id === "") return true;
  for (const entry of CATS) {
    if (entry.id === id) return true;
  }
  return false;
}

function categoryName(category) {
  return catEntry(category).name;
}

function siteDomainOf(url) {
  for (const domain of SITE_DOMAINS) {
    if (str(url).indexOf(domain) === 0) return domain;
  }
  return "";
}

function isChallengePage(status, body) {
  if (status !== 403 && status !== 503) return false;
  const head = str(body).slice(0, 16384);
  return head.indexOf("Attention Required") >= 0 ||
    head.indexOf("cf-chl") >= 0 ||
    head.indexOf("challenge-platform") >= 0 ||
    head.indexOf("Just a moment") >= 0;
}

function fetchPageOnce(url, what, referer, timeoutMs) {
  let response;
  try {
    response = host.fetch({
      url: url,
      method: "GET",
      // Accept must stay text/html: the host default includes
      // application/json, and the site then serves an escaped-JSON
      // page variant whose player_aaaa carries no parseable url.
      headers: {
        Referer: referer || SITE + "/",
        "User-Agent": USER_AGENT,
        Accept: "text/html",
      },
      timeoutMs: timeoutMs || 12000,
      limit: 6 * 1024 * 1024,
    });
  } catch (failure) {
    throw new Error(channel + " 連線失敗（" + what + "）：" + str(failure && failure.message));
  }
  const status = response.status || 0;
  if (isChallengePage(status, response.body)) {
    throw new Error(channel + " CF_CHALLENGE：站點要求人機驗證，請完成人機驗證後重試");
  }
  if (status < 200 || status >= 300) {
    const failure = new Error(channel + " 請求失敗（" + what + "）：HTTP " + status);
    failure.status = status;
    throw failure;
  }
  return str(response.body);
}

// Multi-domain real-time failover: a busy/moved domain (transport
// failure, redirect refusal, 5xx, challenge) retries the same
// path on the next domain at once; a definitive 4xx is the same
// everywhere and surfaces immediately. The domain that last
// answered promptly is remembered for 10 minutes.
function fetchPage(url, what, referer, timeoutMs) {
  const domain = siteDomainOf(url);
  if (!domain) return fetchPageOnce(url, what, referer, timeoutMs);
  const path = str(url).slice(domain.length);
  let order = SITE_DOMAINS.slice();
  try {
    const preferred = host.cacheGet("xykk:site-domain");
    const at = order.indexOf(preferred);
    if (at > 0) order = [preferred].concat(order.slice(0, at), order.slice(at + 1));
  } catch (ignored) {}
  let lastError = null;
  let sawChallenge = false;
  for (let i = 0; i < order.length; i++) {
    let candidateReferer = referer;
    const refererDomain = referer ? siteDomainOf(referer) : "";
    if (refererDomain) candidateReferer = order[i] + str(referer).slice(refererDomain.length);
    try {
      const budget = Math.min(timeoutMs || 12000, i === 0 ? 8000 : 6000);
      const startedAt = Date.now();
      const body = fetchPageOnce(order[i] + path, what, candidateReferer, budget);
      if (Date.now() - startedAt < 4000) {
        try { host.cacheSet("xykk:site-domain", order[i], 10 * 60 * 1000); } catch (ignored) {}
      }
      return body;
    } catch (error) {
      lastError = error;
      const message = str(error && error.message);
      if (message.indexOf("CF_CHALLENGE") >= 0) {
        sawChallenge = true;
        continue;
      }
      if (error && error.status >= 400 && error.status < 500) throw error;
    }
  }
  if (sawChallenge && lastError &&
      str(lastError.message).indexOf("CF_CHALLENGE") < 0) {
    throw new Error(channel + " CF_CHALLENGE：站點要求人機驗證，請完成人機驗證後重試");
  }
  throw lastError;
}

function dramaOf(sourceId, title, cover, catName, remark, onlineDate) {
  return {
    id: host.dramaId(sourceId),
    source: host.source,
    sourceId: sourceId,
    title: truncate(title, 512),
    name: truncate(title, 512),
    cover: cover || "",
    coverUrl: cover || "",
    categoryName: catName || "",
    remark: remark || "",
    onlineDate: onlineDate || "",
  };
}

// List/channel cards:
//   <a class="poster" href="/album/{code}.html">
//     <span class="poster__thumb"><img src="{cover}" alt="{title}">
//       <span class="card__status">{remark}</span></span>
//     <h3 class="poster__title">{title}</h3>
//     <p class="poster__meta">{cast}</p></a>
function cardsFromHtml(html, catName) {
  const items = [];
  const seen = {};
  const pattern = /<a class="poster" href="\/album\/([A-Za-z0-9]+)\.html">([\s\S]*?)<\/a>/g;
  let match;
  while ((match = pattern.exec(str(html))) !== null) {
    const code = match[1];
    if (seen[code]) continue;
    const inner = match[2];
    const titleMatch = /<h3 class="poster__title">([^<]+)<\/h3>/.exec(inner);
    if (!titleMatch) continue;
    const title = decodeHtml(titleMatch[1]);
    if (!title) continue;
    seen[code] = true;
    const imgMatch = /<img src="([^"]+)"/.exec(inner);
    const statusMatch = /<span class="card__status">([^<]*)<\/span>/.exec(inner);
    items.push(dramaOf(
      code,
      title,
      imgMatch ? decodeHtml(imgMatch[1]) : "",
      catName,
      statusMatch ? decodeHtml(statusMatch[1]) : "",
      "",
    ));
  }
  return items;
}

// Search cards:
//   <div class="result">
//     <a class="result__thumb" href="/album/{code}.html"><img src="{cover}"></a>
//     <div class="result__info">
//       <a href="/album/{code}.html"><h2 class="result__title">{title}</h2></a>
//       <div class="result__metaline"><span>{year}</span>…<span>{area}</span>…
//         <span>{type}</span>…<span>{remark}</span></div>
function searchCardsFromHtml(html) {
  const items = [];
  const seen = {};
  const blocks = str(html).split(/<div class="result">/);
  for (let i = 1; i < blocks.length; i++) {
    const block = blocks[i];
    const href = /<a class="result__thumb" href="\/album\/([A-Za-z0-9]+)\.html">/.exec(block);
    if (!href) continue;
    const code = href[1];
    if (seen[code]) continue;
    const titleMatch = /<h2 class="result__title">([^<]+)<\/h2>/.exec(block);
    if (!titleMatch) continue;
    const title = decodeHtml(titleMatch[1]);
    if (!title) continue;
    seen[code] = true;
    const imgMatch = /<img src="([^"]+)"/.exec(block);
    let year = "";
    let typeName = "";
    let remark = "";
    const metaMatch = /<div class="result__metaline">([\s\S]*?)<\/div>/.exec(block);
    if (metaMatch) {
      const spans = [];
      const spanPattern = /<span>([^<]*)<\/span>/g;
      let spanMatch;
      while ((spanMatch = spanPattern.exec(metaMatch[1])) !== null) {
        spans.push(decodeHtml(spanMatch[1]));
      }
      if (spans.length >= 1 && /^\d{4}$/.test(spans[0])) year = spans[0];
      if (spans.length >= 3) typeName = spans[2];
      if (spans.length >= 4) remark = spans[3];
    }
    items.push(dramaOf(
      code,
      title,
      imgMatch ? decodeHtml(imgMatch[1]) : "",
      typeName,
      remark,
      year,
    ));
  }
  return items;
}

// Max page from pager links. kind "list": page is segment 8 of
// /list/{12 segments}.html; kind "search": segment 10 of
// /search/{14 segments}.html.
function maxPageOf(html, kind) {
  let max = 1;
  const pattern = kind === "list" ? /\/list\/([^"]+)\.html/g : /\/search\/([^"]+)\.html/g;
  const segment = kind === "list" ? 8 : 10;
  let match;
  while ((match = pattern.exec(str(html))) !== null) {
    const parts = match[1].split("-");
    if (parts.length > segment) {
      const page = parseInt(parts[segment], 10);
      if (page > max) max = page;
    }
  }
  return max;
}

function filterPick(filters, id) {
  if (!filters) return "";
  const value = filters[id];
  if (value === undefined || value === null) return "";
  return String(value).trim();
}

// Filter panel on /channel/{type}.html: rows 類型 / 地區 / 年份 / 排序.
// 類型 just links to the sibling channels (already our categories),
// so it is skipped. 地區 is list segment 1, 排序 segment 2, 年份
// segment 11. Parsed live so option lists stay current; on failure a
// hardcoded sort group is returned.
function filters(category) {
  const fallback = [{
    id: "sort",
    name: "排序",
    options: [
      { id: "", name: "綜合排序" },
      { id: "time_add", name: "最新上架" },
      { id: "time", name: "最近更新" },
      { id: "hits_week", name: "周人氣" },
      { id: "hits", name: "總人氣" },
    ],
  }];
  if (!validCategory(category)) return fallback;
  let html = "";
  try {
    html = fetchPage(SITE + "/channel/" + catEntry(category).id + ".html", "讀取篩選");
  } catch (error) {
    return fallback;
  }
  if (!html) return fallback;
  const groups = [];
  const rowPattern = /<span class="filter__label">([^<]+)<\/span>([\s\S]*?)<\/div>\s*<\/div>/g;
  let rowMatch;
  while ((rowMatch = rowPattern.exec(html)) !== null) {
    const label = decodeHtml(rowMatch[1]);
    const body = rowMatch[2];
    let groupId = "";
    let segmentIndex = -1;
    if (label === "地區") {
      groupId = "area";
      segmentIndex = 1;
    } else if (label === "排序") {
      groupId = "sort";
      segmentIndex = 2;
    } else if (label === "年份") {
      groupId = "year";
      segmentIndex = 11;
    } else {
      continue;
    }
    const options = [];
    const seen = {};
    const linkPattern = /<a class="filter__opt[^"]*" href="([^"]+)"[^>]*>([^<]+)<\/a>/g;
    let linkMatch;
    while ((linkMatch = linkPattern.exec(body)) !== null) {
      const href = decodeHtml(linkMatch[1]);
      const name = decodeHtml(linkMatch[2]);
      let value = "";
      const listMatch = /\/list\/([^"]+)\.html/.exec(href);
      if (listMatch) {
        const parts = listMatch[1].split("-");
        if (parts.length > segmentIndex) {
          try {
            value = decodeURIComponent(parts[segmentIndex]);
          } catch (error) {
            value = parts[segmentIndex];
          }
        }
      }
      if (seen[value]) continue;
      seen[value] = true;
      options.push({ id: value, name: name });
    }
    if (options.length > 1) {
      groups.push({ id: groupId, name: label, options: options });
    }
  }
  return groups.length ? groups : fallback;
}

function checkSourceId(sourceId) {
  const sid = str(sourceId);
  if (!/^[A-Za-z0-9]+$/.test(sid)) {
    throw new Error(channel + " 條目 ID 無效，請返回列表重新選擇");
  }
  return sid;
}

// Source tabs + episode grids from a detail page:
//   <a class="source-tab[ active]" data-route-switch="{sid}"
//      href="/play/{code}-{sid}-1.html">{線路名}</a>
//   <div class="ep-grid" data-route-sid="{sid}"[ style="display:none"]>
//     <a class="ep-tile" href="/play/{code}-{sid}-{nid}.html">{標籤}</a>…
// Returns [{ sid, name, links: [{ nid, label }] }] in tab order.
function sourcesFromHtml(html, code) {
  const names = {};
  const order = [];
  const tabPattern = /<a class="source-tab[^"]*"[^>]*href="\/play\/[A-Za-z0-9]+-(\d+)-\d+\.html"[^>]*>([^<]+)<\/a>/g;
  let tabMatch;
  while ((tabMatch = tabPattern.exec(str(html))) !== null) {
    const sid = tabMatch[1];
    if (!names[sid]) {
      names[sid] = decodeHtml(tabMatch[2]);
      order.push(sid);
    }
  }
  const grids = {};
  const gridPattern = /<div class="ep-grid" data-route-sid="(\d+)"[^>]*>([\s\S]*?)<\/div>/g;
  let gridMatch;
  while ((gridMatch = gridPattern.exec(str(html))) !== null) {
    const sid = gridMatch[1];
    const links = [];
    const tilePattern = new RegExp('<a class="ep-tile" href="/play/' + code + '-(\\d+)-(\\d+)\\.html">([^<]+)</a>', "g");
    let tileMatch;
    while ((tileMatch = tilePattern.exec(gridMatch[2])) !== null) {
      links.push({ nid: tileMatch[2], label: decodeHtml(tileMatch[3]) });
    }
    if (links.length) grids[sid] = links;
  }
  const sources = [];
  for (const sid of order) {
    if (grids[sid]) {
      sources.push({ sid: sid, name: names[sid], links: grids[sid] });
    }
  }
  // Grids without a matching tab (should not happen) still count.
  for (const sid of Object.keys(grids)) {
    if (!names[sid]) {
      sources.push({ sid: sid, name: "線路" + sid, links: grids[sid] });
    }
  }
  return sources;
}

function episodeNumber(label, nid) {
  const m = /第\s*(\d+)\s*集/.exec(str(label));
  if (m) return parseInt(m[1], 10);
  const n = parseInt(nid, 10);
  return isNaN(n) ? 1 : n;
}

// Episode number stated by the label itself （第01集 / bare digits /
// EP01), or 0 when the label carries none （全集 / 正片 / date labels).
// Unlike episodeNumber this never falls back to nid: nid is only a
// per-source position and sources can be offset (verified live
// 2026-12-17: one source's nid 79 is 第80集 while another's is 第79集),
// so cross-source matching must key on the label when it has a number.
function labelEpisodeNumber(label) {
  const text = str(label).trim();
  const m = /第\s*(\d+)\s*[集話话期]/.exec(text);
  // Date-named variety episodes ("第20220101期") carry no episode
  // number; digit runs over four digits are dates.
  if (m && m[1].length <= 4) return parseInt(m[1], 10);
  if (/^\d{1,4}$/.test(text)) return parseInt(text, 10);
  const ep = /^(?:EP|E)\s*0*(\d+)$/i.exec(text);
  if (ep) return parseInt(ep[1], 10);
  return 0;
}

// The source chapters are built from: the one listing the most
// episodes (first tab wins ties). The first tab is not always the
// fullest — verified live 2026-12-17: a short drama whose first
// source is a single 全集 entry while the second lists all 30
// episodes, and a series whose first source stops at 59 of 80.
function primarySourceOf(sources) {
  let best = null;
  for (const source of sources) {
    if (!best || source.links.length > best.links.length) best = source;
  }
  return best;
}

// Episode titles are plain numbers only ("1", "2", ...): extract the
// episode number from the site label (第01集 / EP01 / bare digits);
// a single-item movie with no number becomes "1"; a multi-episode
// label with no extractable number keeps its trimmed original text.
function episodeTitle(label, nid, total) {
  const text = str(label).trim();
  const m = /第\s*(\d+)\s*[集話话期]/.exec(text);
  if (m && m[1].length <= 4) return String(parseInt(m[1], 10));
  if (/^\d{1,4}$/.test(text)) return String(parseInt(text, 10));
  const ep = /^(?:EP|E)\s*0*(\d+)$/i.exec(text);
  if (ep) return String(parseInt(ep[1], 10));
  if (total === 1) return "1";
  if (text) return text;
  return String(episodeNumber("", nid));
}

// Extract the player_aaaa JSON object from a play page (brace
// matching, string aware: values contain braces inside strings).
function extractPlayerJson(html) {
  const text = str(html);
  const start = text.indexOf("var player_aaaa=");
  if (start < 0) return null;
  const i = text.indexOf("{", start);
  if (i < 0) return null;
  let depth = 0;
  let inString = false;
  let escaped = false;
  for (let j = i; j < text.length; j++) {
    const ch = text[j];
    if (inString) {
      if (escaped) escaped = false;
      else if (ch === "\\") escaped = true;
      else if (ch === '"') inString = false;
    } else if (ch === '"') {
      inString = true;
    } else if (ch === "{") {
      depth++;
    } else if (ch === "}") {
      depth--;
      if (depth === 0) {
        try {
          return JSON.parse(text.slice(i, j + 1));
        } catch (error) {
          return null;
        }
      }
    }
  }
  return null;
}

function decodeDirectUrl(url, encrypt) {
  if (!url) return "";
  if (encrypt === 1) {
    try {
      return unescape(url);
    } catch (error) {
      return url;
    }
  }
  if (encrypt === 2) {
    try {
      return host.utf8Decode(host.base64Decode(url));
    } catch (error) {
      return url;
    }
  }
  if (encrypt === 3) {
    try {
      const ascii = host.utf8Decode(host.hexDecode(url));
      if (/^https?:\/\//.test(ascii)) return ascii;
      try {
        const nested = host.utf8Decode(host.base64Decode(ascii));
        if (/^https?:\/\//.test(nested)) return nested;
      } catch (error) {
        // fall through to the hex-decoded text
      }
      return ascii;
    } catch (error) {
      return url;
    }
  }
  return url;
}

// Resolve one play page to a stream URL. Throws on failure so the
// caller can try the next source.
function streamUrlFromPlayPage(playUrl, timeoutMs) {
  const html = fetchPage(playUrl, "讀取播放頁", null, timeoutMs);
  let player = extractPlayerJson(html);
  if (!player || !player.url) {
    // Some page variants break brace matching (unbalanced quotes in
    // metadata strings); fall back to field extraction from the
    // player_aaaa assignment instead of failing the line.
    const at = html.indexOf("var player_aaaa=");
    const segment = at >= 0 ? html.slice(at, at + 8192) : "";
    const urlMatch = /"url"\s*:\s*"((?:\\.|[^"\\])*)"/.exec(segment);
    if (urlMatch) {
      let rawUrl = urlMatch[1];
      try {
        rawUrl = JSON.parse('"' + rawUrl + '"');
      } catch (error) {
        rawUrl = rawUrl.replace(/\\\//g, "/");
      }
      const fromMatch = /"from"\s*:\s*"([^"]*)"/.exec(segment);
      const encryptMatch = /"encrypt"\s*:\s*(\d+)/.exec(segment);
      player = {
        url: rawUrl,
        from: fromMatch ? fromMatch[1] : "",
        encrypt: encryptMatch ? parseInt(encryptMatch[1], 10) : 0,
      };
    }
  }
  if (!player || !player.url) {
    throw new Error(channel + " 播放頁沒有返回播放地址");
  }
  const from = str(player.from);
  if (NETDISK_FROMS[from]) {
    throw new Error(channel + " 該線路為網盤下載，無法在應用內播放");
  }
  let encrypt = parseInt(player.encrypt, 10);
  if (isNaN(encrypt)) encrypt = 0;
  const url = decodeDirectUrl(str(player.url), encrypt);
  if (!/^https?:\/\//.test(url)) {
    throw new Error(channel + " 播放地址無效");
  }
  return url;
}


// —— 擴充 API：搜尋建議 ——
//
// Native MacCMS typeahead: GET /index.php/ajax/suggest?mid=1&wd={kw}
// returns JSON {code:1, list:[{id,name,en,pic},…]} (limit 20).
// Single-character queries return an empty list (verified live), so
// short input is answered locally without a fetch. Suggestions fire
// while typing: cache-first (per-query memo), short timeout, and
// fail-soft — ANY error returns [] and never throws.
const suggestCache = {};
let suggestCacheSize = 0;

function suggestions(query) {
  try {
    const keyword = str(query).trim();
    if (keyword.length < 2) return [];
    if (Object.prototype.hasOwnProperty.call(suggestCache, keyword)) {
      return suggestCache[keyword].slice(0);
    }
    let response;
    try {
      response = host.fetch({
        url: SITE + "/index.php/ajax/suggest?mid=1&wd=" + encodeURIComponent(keyword),
        method: "GET",
        headers: { Referer: SITE + "/", "User-Agent": USER_AGENT },
        timeoutMs: 8000,
        limit: 262144,
      });
    } catch (failure) {
      return [];
    }
    const status = response.status || 0;
    if (status < 200 || status >= 300) return [];
    let data = null;
    try {
      data = JSON.parse(str(response.body));
    } catch (error) {
      return [];
    }
    const list = data && Array.isArray(data.list) ? data.list : [];
    const names = [];
    const seenNames = {};
    for (const item of list) {
      const name = str(item && item.name).trim();
      if (!name || seenNames[name]) continue;
      seenNames[name] = true;
      names.push(name);
      if (names.length >= 10) break;
    }
    if (suggestCacheSize >= 100) {
      for (const key of Object.keys(suggestCache)) delete suggestCache[key];
      suggestCacheSize = 0;
    }
    suggestCache[keyword] = names;
    suggestCacheSize++;
    return names.slice(0);
  } catch (error) {
    return [];
  }
}

// —— 擴充 API：推薦 ——
//
// No recommend API on the site; recommendations reuse the channel
// list pages with the 周人氣 (hits_week) sort the filters already
// expose. genre resolves to a category by id or display name (empty
// or unknown -> first category, same fallback as catEntry); cursor
// is the next list page number. validRecommendation is a 5 s quick
// call: pure lookup, no network, never throws on genre.
function genreEntryOf(genre) {
  const key = str(genre).trim();
  if (key === "") return CATS[0];
  for (const entry of CATS) {
    if (entry.id === key) return entry;
  }
  for (const entry of CATS) {
    if (entry.name === key) return entry;
  }
  return null;
}

function validRecommendation(genre, cursor) {
  // Never throw on genre: unknown values (incl. the app's
  // "find_drama") fall back to the default rail in
  // recommendations(). The app calls this first and drops the
  // source if it throws, so a throw here would empty the feed.
  return true;
}

function recommendations(genre, cursor, seen) {
  const entry = genreEntryOf(genre) || CATS[0];
  let page = parseInt(cursor, 10);
  if (isNaN(page) || page < 1) page = 1;
  const exclude = {};
  if (Array.isArray(seen)) {
    for (const item of seen) exclude[str(item)] = true;
  } else if (isRecord(seen)) {
    for (const key of Object.keys(seen)) exclude[key] = true;
  }
  // Same 12-segment list URL catalogPage builds, sort pinned to
  // hits_week. catalogPage itself is left untouched.
  const segments = [
    entry.id,
    "",
    "hits_week",
    "", "", "", "", "",
    String(page),
    "", "",
    "",
  ];
  const encoded = segments.map((segment) => (segment ? encodeURIComponent(segment) : ""));
  const html = fetchPage(SITE + "/list/" + encoded.join("-") + ".html", "讀取推薦");
  const all = cardsFromHtml(html, entry.name);
  const items = all.filter((drama) => !exclude[drama.id] && !exclude[drama.sourceId]);
  const maxPage = maxPageOf(html, "list");
  return { items: items, cursor: page + 1, hasMore: page < maxPage && all.length > 0 };
}

// —— 擴充 API：封面 / 補充資訊 ——
//
// Metadata-only parse of a detail page: the same fields detail()
// reads (title/cover/year/type/cast/intro + primary-source episode
// count) without building chapter objects, so detail() itself stays
// untouched. Keep the regexes in step with detail() if they change.
function detailMetaOf(html, code) {
  const text = str(html);
  const titleMatch = /<h1 class="detail__title">([^<]+)<\/h1>/.exec(text);
  const coverMatch = /<div class="detail__poster"><img src="([^"]+)"/.exec(text) ||
    /<meta property="og:image" content="([^"]+)"/.exec(text);
  let year = "";
  let typeName = "";
  const metaMatch = /<div class="detail__meta">([\s\S]*?)<\/div>/.exec(text);
  if (metaMatch) {
    const spans = [];
    const spanPattern = /<span>([^<]*)<\/span>/g;
    let spanMatch;
    while ((spanMatch = spanPattern.exec(metaMatch[1])) !== null) {
      spans.push(decodeHtml(spanMatch[1]));
    }
    if (spans.length >= 1 && /^\d{4}$/.test(spans[0])) year = spans[0];
    const typeMatch = /<a href="\/channel\/[A-Za-z0-9_]+\.html">([^<]+)<\/a>/.exec(metaMatch[1]);
    if (typeMatch) typeName = decodeHtml(typeMatch[1]);
  }
  let cast = "";
  const castMatch = /<p class="detail__cast-line">([\s\S]*?)<\/p>/.exec(text);
  if (castMatch) {
    cast = stripTags(castMatch[1]).replace(/^主演：/, "").replace(/\s*、\s*/g, "、").trim();
  }
  let intro = "";
  const synMatch = /<p id="syn"[^>]*>([\s\S]*?)<\/section>/.exec(text);
  if (synMatch) {
    intro = stripTags(synMatch[1]);
  }
  if (cast) {
    intro = intro ? "主演：" + cast + "\n\n" + intro : "主演：" + cast;
  }
  let total = 0;
  const sources = sourcesFromHtml(text, code);
  const primary = primarySourceOf(sources);
  if (primary) total = primary.links.length;
  return {
    title: titleMatch ? truncate(decodeHtml(titleMatch[1]), 512) : "",
    cover: coverMatch ? decodeHtml(coverMatch[1]) : "",
    year: year,
    typeName: typeName,
    intro: intro,
    total: total,
  };
}

function coverAddress(drama, id) {
  if (isRecord(drama) && typeof drama.cover === "string" && drama.cover.trim() !== "") {
    return drama.cover;
  }
  const code = checkSourceId(id || (isRecord(drama) ? drama.sourceId : ""));
  const html = fetchPage(SITE + "/album/" + code + ".html", "讀取封面");
  return detailMetaOf(html, code).cover;
}

// Quick call (5 s): no network. The app passes a LibraryDrama whose
// synopsis field is `description` (detail()'s intro lands there via
// NativeNormalize); `intro` is checked too so Drama-shaped callers
// behave the same. Cards carry neither, detail pages provide both.
function needsExtraMetadata(drama) {
  if (!isRecord(drama)) return false;
  return str(drama.description).trim() === "" && str(drama.intro).trim() === "";
}

function extraMetadata(drama, id) {
  try {
    const code = str(id || (isRecord(drama) ? drama.sourceId : "")).trim();
    if (!/^[A-Za-z0-9]+$/.test(code)) return null;
    const html = fetchPage(SITE + "/album/" + code + ".html", "讀取補充資訊");
    const meta = detailMetaOf(html, code);
    const patch = {
      id: (isRecord(drama) && str(drama.id)) || host.dramaId(code),
      sourceId: code,
      source: host.source,
    };
    if (meta.intro) {
      patch.intro = meta.intro;
      patch.desc = meta.intro;
    }
    if (meta.cover) {
      patch.cover = meta.cover;
      patch.coverUrl = meta.cover;
    }
    if (meta.year) patch.onlineDate = meta.year;
    if (meta.typeName) patch.categoryName = meta.typeName;
    if (meta.total > 0) patch.totalEpisode = meta.total;
    return patch;
  } catch (error) {
    return null;
  }
}

module.exports = {
  validCategory,

  categories() {
    return CATS.map((entry) => ({ id: entry.id, name: entry.name }));
  },

  categoryName,

  filters,

  catalogPage(page, category, filters) {
    if (!validCategory(category)) {
      throw new Error(channel + " 沒有這個分類");
    }
    const entry = catEntry(category);
    const current = page > 0 ? page : 1;
    const segments = [
      entry.id,
      filterPick(filters, "area"),
      filterPick(filters, "sort"),
      "", "", "", "", "",
      String(current),
      "", "",
      filterPick(filters, "year"),
    ];
    const encoded = segments.map((segment) => (segment ? encodeURIComponent(segment) : ""));
    const html = fetchPage(SITE + "/list/" + encoded.join("-") + ".html", "讀取列表");
    const items = cardsFromHtml(html, entry.name);
    const maxPage = maxPageOf(html, "list");
    return { items: items, hasMore: current < maxPage && items.length > 0 };
  },

  search(page, query) {
    const keyword = str(query).trim();
    if (!keyword) return { items: [], hasMore: false };
    const current = page > 0 ? page : 1;
    const path = "/search/" + encodeURIComponent(keyword) + "----------" + current + "---.html";
    const html = fetchPage(SITE + path, "搜尋");
    const items = searchCardsFromHtml(html);
    const maxPage = maxPageOf(html, "search");
    return { items: items, hasMore: current < maxPage && items.length > 0 };
  },

  detail(sourceId) {
    const code = checkSourceId(sourceId);
    const html = fetchPage(SITE + "/album/" + code + ".html", "讀取詳情頁");
    const titleMatch = /<h1 class="detail__title">([^<]+)<\/h1>/.exec(html);
    if (!titleMatch) {
      throw new Error(channel + " 找不到這一部影片（可能已下架）");
    }
    const title = decodeHtml(titleMatch[1]);
    const coverMatch = /<div class="detail__poster"><img src="([^"]+)"/.exec(html) ||
      /<meta property="og:image" content="([^"]+)"/.exec(html);
    const cover = coverMatch ? decodeHtml(coverMatch[1]) : "";
    let year = "";
    let typeName = "";
    const metaMatch = /<div class="detail__meta">([\s\S]*?)<\/div>/.exec(html);
    if (metaMatch) {
      const spans = [];
      const spanPattern = /<span>([^<]*)<\/span>/g;
      let spanMatch;
      while ((spanMatch = spanPattern.exec(metaMatch[1])) !== null) {
        spans.push(decodeHtml(spanMatch[1]));
      }
      if (spans.length >= 1 && /^\d{4}$/.test(spans[0])) year = spans[0];
      const typeMatch = /<a href="\/channel\/[A-Za-z0-9_]+\.html">([^<]+)<\/a>/.exec(metaMatch[1]);
      if (typeMatch) typeName = decodeHtml(typeMatch[1]);
    }
    let cast = "";
    const castMatch = /<p class="detail__cast-line">([\s\S]*?)<\/p>/.exec(html);
    if (castMatch) {
      cast = stripTags(castMatch[1]).replace(/^主演：/, "").replace(/\s*、\s*/g, "、").trim();
    }
    let intro = "";
    const synMatch = /<p id="syn"[^>]*>([\s\S]*?)<\/section>/.exec(html);
    if (synMatch) {
      intro = stripTags(synMatch[1]);
    }
    if (cast) {
      intro = intro ? "主演：" + cast + "\n\n" + intro : "主演：" + cast;
    }
    const sources = sourcesFromHtml(html, code);
    // A title can be listed before any play source exists (verified
    // live 2026-12-17: the dm channel's first item has an empty
    // source-tabs block, no ep tiles, and its /play/{code}-1-1.html
    // player JSON carries url:"" / from:"" — identical from a second
    // egress, so it is station data, not a parse or egress failure).
    // Return the drama with no chapters instead of throwing: the app
    // renders its "暂时没有可播放的集数" empty state, and a station
    // placeholder stops surfacing as a module detail error.
    // Chapters come from the fullest source (see primarySourceOf);
    // other sources are used by resolveMedia as fallback lines.
    const primary = primarySourceOf(sources);
    let ordered = primary
      ? primary.links.slice().sort((a, b) => parseInt(a.nid, 10) - parseInt(b.nid, 10))
      : [];
    // Version/line entries in one block are one film, not
    // episodes (same guard as kkys, Chen 2027-01-01).
    if (ordered.length > 1 && ordered.length <= 6 &&
        ordered.every((l) => labelEpisodeNumber(l.label) === 0) &&
        new Set(ordered.map((l) => str(l.label).trim())).size === ordered.length) {
      ordered = [ordered[0]];
    }
    const chapters = ordered.map((link) => ({
      id: host.chapterId(code, primary.sid + "-" + link.nid),
      source: host.source,
      title: episodeTitle(link.label, link.nid, ordered.length),
      currentEpisode: episodeNumber(link.label, link.nid),
      pageUrl: SITE + "/play/" + code + "-" + primary.sid + "-" + link.nid + ".html",
      referer: SITE + "/",
      vip: false,
    }));
    const drama = {
      id: host.dramaId(code),
      source: host.source,
      sourceId: code,
      title: truncate(title, 512),
      name: truncate(title, 512),
      intro: intro,
      cover: cover,
      coverUrl: cover,
      // Detail pages carry no tag/genre links — leave empty, don't guess.
      tags: [],
      categoryName: typeName,
      onlineDate: year,
      totalEpisode: chapters.length,
      remark: chapters.length ? "" : "暫無可播放線路",
    };
    // 主演陣容（detail 合約可選欄 cast）：detail__cast-line 純文字名單
    // （「、」分隔，名字是搜尋連結，無頭像／角色）；「暫無」是站方
    // 佔位字，唔入 cast。
    const castMembers = [];
    if (cast) {
      for (const part of cast.split(/[、,，\/]+/)) {
        const name = part.trim();
        if (name && name !== "暫無" && name !== "暂无") {
          castMembers.push({ name });
        }
        if (castMembers.length >= 30) break;
      }
    }
    if (castMembers.length > 0) drama.cast = castMembers;
    return { drama: drama, chapters: chapters };
  },

  resolveMedia(task) {
    const chapter = task && isRecord(task.chapter) ? task.chapter : {};
    let playUrl = str(chapter.pageUrl);
    if (!playUrl) {
      // chapter.id is "xykk:<code>:<sid>-<nid>".
      const parts = str(chapter.id).split(":");
      if (parts.length >= 3 && /^[A-Za-z0-9]+$/.test(parts[1]) && /^\d+-\d+$/.test(parts[2])) {
        playUrl = SITE + "/play/" + parts[1] + "-" + parts[2] + ".html";
      }
    }
    if (!playUrl) {
      throw new Error(channel + " 播放資訊無效，請返回詳情重新進入");
    }
    const startedAt = Date.now();
    const playMatch = /\/play\/([A-Za-z0-9]+)-(\d+)-(\d+)\.html/.exec(playUrl);
    // Enumerate every source on the detail page and resolve the same
    // episode on each, returning them as media.variants: the host
    // validates playlists, falls back across lines and records host
    // health. The module itself never probes media CDNs.
    let sources = [];
    if (playMatch) {
      // One retry: without the source list only the chapter's own
      // line can be tried, and a transient detail-page failure must
      // not silently drop every fallback line.
      for (let attempt = 0; attempt < 2 && sources.length === 0; attempt++) {
        try {
          sources = sourcesFromHtml(
            fetchPage(SITE + "/album/" + playMatch[1] + ".html", "讀取詳情頁"),
            playMatch[1],
          );
        } catch (error) {
          sources = [];
        }
      }
    }
    // Match the same episode by its label number when the chapter's
    // own source states one; nid positions can be offset between
    // sources (see labelEpisodeNumber), and a nid-only match would
    // silently play the wrong episode.
    let targetEpisode = 0;
    let ownName = "";
    if (playMatch) {
      for (const source of sources) {
        if (source.sid !== playMatch[2]) continue;
        ownName = source.name;
        const own = source.links.find((item) => item.nid === playMatch[3]);
        if (own) targetEpisode = labelEpisodeNumber(own.label);
      }
    }
    const options = [];
    const seen = {};
    let lastError = null;
    const addOption = (url, referer, label) => {
      if (!/^https?:\/\//.test(url) || !/\.(m3u8|mp4)(\?|$)/i.test(url)) {
        lastError = new Error(channel + " 播放地址無效");
        return;
      }
      if (seen[url]) return;
      seen[url] = true;
      options.push({ url: url, referer: referer, quality: 0, label: label || "" });
    };
    // The chapter's own line first (full timeout), then the other
    // sources in tab order with a short timeout. The total budget
    // counts failed attempts too.
    try {
      addOption(streamUrlFromPlayPage(playUrl), playUrl, ownName);
    } catch (error) {
      lastError = error;
    }
    if (playMatch) {
      for (const source of sources) {
        if (source.sid === playMatch[2]) continue;
        if (options.length >= 8) break;
        if (Date.now() - startedAt > 40000) break;
        const link = targetEpisode > 0
          ? source.links.find((item) => labelEpisodeNumber(item.label) === targetEpisode)
          : source.links.find((item) => item.nid === playMatch[3]);
        if (!link) continue;
        const altUrl = SITE + "/play/" + playMatch[1] + "-" + source.sid + "-" + link.nid + ".html";
        try {
          addOption(streamUrlFromPlayPage(altUrl, 8000), altUrl, source.name);
        } catch (error) {
          lastError = error;
        }
      }
    }
    if (options.length === 0) {
      throw lastError || new Error(channel + " 取流失敗：所有線路都沒有返回播放地址");
    }
    const primary = options[0];
    const media = { url: primary.url, referer: primary.referer, quality: 0, label: primary.label };
    media.variants = options.slice();
    return media;
  },

  suggestions,

  validRecommendation,

  recommendations,

  coverAddress,

  needsExtraMetadata,

  extraMetadata,
};
