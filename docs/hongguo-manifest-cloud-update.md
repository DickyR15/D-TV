# 紅果 Manifest API 1 啟動時簽章更新

參照 guoapp 的內建備援、靜默雲更新與版本驗證概念，自行實作 D-TV 專屬簽章封包。D-TV 原生核心啟動後（既有相容性驗證完成）一次非阻塞檢查，先驗證本機快取，再下載指定 HTTPS JSON 封包；驗證 Ed25519 release、manifest/main.js SHA-256、版本單調遞增、來源/API/離線分類和匯出介面，快取寫入後才替換，失敗保留既有版本。新資料呼叫採用已驗證的雲端模組，已進行中的工作不變。Dart 顯示資料仍使用內建 manifest；舊版備援仍固定 1.0.9。這不是 guoapp 既有伺服器或簽章信任鏈的直接相容：需有權分發的自有 HTTPS JSON 端點與 Ed25519 公鑰。封包欄位 release（JSON 原文）、signature（Base64 Ed25519 簽章）、manifest（原文）、script（原文）；release 欄位 schema=1,id=hongguo,api=1,version,manifestSha256,scriptSha256。建置環境 DTV_HONGGUO_MODULE_UPDATE_URL 與 DTV_HONGGUO_MODULE_UPDATE_KEY_HEX（64 個十六進位字元）。不在客戶端放置 GitHub PAT/Deploy Key，不自動發布私有模組。尚未配置可用服務或測試實際下載；現有播放權限及受限宿主不變，不宣稱紅果 App API 空回應已修復。參考 https://github.com/Xanerix/guoapp/blob/main/DEVELOPMENT.md 。

## 2026-12-04 啟動更新接線

官方 D-TV 倉庫的四平台建置現在傳入已設定的 Worker 正式更新 URL 與先前提供的公開 Ed25519 驗證金鑰；fork 不繼承此設定。下載經既有簽章、SHA-256、版本及離線匯出驗證後寫入 ApplicationSupport/D TV/modules/hongguo/hongguo-manifest-api1.signed.json（封包內含 manifest 與 JS，不分開信任兩個檔案）。舊快取仍可驗證讀取，未移除。第一次播放沒有可用模組時，才等待既有有界啟動下載；已有模組不等待。未改動 Worker、私有倉庫或發布權限，未上傳任何模組；正式模組端點是否已有可用簽章封包仍需確認。測試版仍不打包私有 JS。媒體解析權限不變。

## 外部模組管理分離

設定入口改為「模組管理」，不再指向紅果雙檔手動安裝。新頁面僅供管理員匯入、列出及刪除本機外部 JS，與內建紅果簽章快取分開；目前不宣稱外部模組已加入首頁或具備播放能力。內建模組缺失訊息不再要求手動匯入。雲端更新失敗日誌區分 HTTP 狀態、網路錯誤、簽章封包及離線契約。正式 Worker 封包仍未經端對端驗證，沒有發布私有程式碼。

## Pure streaming and module cache location

Production build scripts enable STREAMING_ONLY on Flutter and buildStreamingOnly on Go. The download manager retains empty bookkeeping structures without loading or creating media directories; native download mutations and local playback are disabled. No old media directory is removed. The signed module cache is now relative to the actual app-support root, modules/hongguo/hongguo-manifest-api1.signed.json, avoiding a duplicated D TV folder. Previously verified legacy caches and manual pairs remain readable. The live CI job checks the actual configured Worker HTTP response, signature and offline export contract without printing or deploying script contents. It is a separate diagnostic job; failure does not imply a build compile error. No Cloudflare credentials or deployment changes were made.

## 2026-12-04 first-launch field test

User logs confirm signed cloud module 1.0.9 activated, rankings and detail validated against native snapshots. The Flutter legacy-pair check misleadingly reported missing because the signed package lives in the native registry. Rename the legacy diagnostic and report actual native playback selection without exporting script contents. Official public player page exposes an explicitly labeled open-video anchor; permit only a same-origin public MP4 anchor for the exact independently verified website episode, without generating URLs, changing resolution, or accepting protected/preview metadata. The published link's media bytes were not accessible to our web inspection; this is a guarded compatibility change with synthetic tests, not proof of real playback. No change to private JS or Worker deployment.

## 2026-12-04 HTML video compatibility

Production-client HTML diagnostic run 47325451549 observed one exact-episode same-origin public MP4 video src on episode 1 and no video src on episodes 2 and 3. Accept only an explicit video src or nested source src under the same existing strict public episode and URL checks; reject picture sources, protected/preview markers, invalid sources and ambiguous videos. Preserve the actual offered resolution (including 1080p when explicitly offered); never synthesize higher quality URLs. Synthetic regression tests are not evidence of real streaming. User-supplied CatPawOpen JS 1.1.0-dev.23 is a separate interface, includes third-party GPL-3.0-only notices and protected-media functionality; it is not installed, uploaded or executed by this change. Existing signed module 1.0.9 and cloud deployment are unchanged.

## 2026-12-04 quality-first recovery and Windows initialization

The HTML video-source compatibility commit 29c1cd2 passed native tests and the live page diagnostic; the parser accepted episode 1 only. It did not fetch or decode that media. Red Fruit automatic quality recovery now keeps untried highest-quality routes ahead of lower-quality routes, while preferring healthy hosts within that quality and preserving ordering across refresh. Explicit quality selection and other providers retain existing policy. Windows VideoController receives the existing d3d11va-copy decoder choice at construction, with software rendering choosing no hardware decoding. This is an initialization change, not a verified EGL fix or zero-copy D3D11 renderer. No changes to module trust, upstream authorization, or download behavior. Real 1080p playback remains unverified.

## 2026-12-04 Windows device observation

User logs for 4c15d9e show 360p (640x360) decoded with d3d11va-copy, an HTTP 206 stream and playback ending near 10 seconds before the second episode fails resolution. This is not evidence of complete episode playback or native 1080p. Record actual media completion duration and position; do not interpret a resolver failure as a renderer failure. Persist the runtime software hint only on the existing confirmed no-video EGL recovery path. Label the optional legacy pair probe separately from the verified cloud module. No change to media authorization or automatic quality policy.

## 2026-12-04 reviewed CatPaw/CatVod data contract expansion

The reviewed, data-only adapter now accepts homeVod and the play/player method alias, CommonJS default-export wrappers and exact-method precedence. Added offline Promise, string ID, export and denied-host regression tests. This is limited compatibility work, not full CatPawOpen/CatVodOpen support. No external unreviewed script execution, live network, account login, protected media handling, or changes to the signed Hongguo module. The uploaded module is not installed or executed. Existing 1080p synthetic full playback passed in workflow 47334558061; production full-episode media remains unavailable. Do not distribute a new device test solely for this change.

## 2026-12-04 reviewed metadata Fetch compatibility

Added an opt-in, exact-grant read-only Fetch-shaped adapter for reviewed catalog metadata modules. Async text/json, GET/HEAD, string IDs, request limit, denied response handling and redirect refusal have synthetic regression tests. The host rejects playback methods and credential headers, does not perform concurrent IO, and is not wired to external or production scripts. This does not establish full CatPawOpen/CatVodOpen compatibility or provide full Hongguo episodes. Signed module and cloud state unchanged.

## 2026-12-04 review build gate and playback diagnosis

Review branch pushes continue shared Go/Flutter validation and Goja integration tests but do not create four-platform packages. Explicit workflow_dispatch remains available once a change warrants device testing. Existing main, release, PR and tag behavior is unchanged. Public verifier records fixed result codes, quality and declared duration only; candidate availability is explicitly not full-episode verification. Missing public media is distinguished from module failure without expanding access or altering the existing selection policy. Production full episode playback is still blocked on a supported authorized media source.

## 2026-12-04 Manifest metadata Promise compatibility

Allow already-settled native Goja Promises for the five existing metadata exports (categories, catalogPage, search, rankingPage, detail). Preserve synchronous resolveMedia and every existing request-specific host grant. Pending/rejected Promises and arbitrary thenables are rejected; no event loop or concurrent host IO is introduced. Tests cover exact IDs, receiver binding, cancellation/bounds inherited from the existing runtime, and the production-shaped ranking reader with synthetic data. This is metadata compatibility only, not full episode playback or external JS support. No cloud module change.

## Metadata async regression correction

Workflow 47338891898 stopped at the formatting gate; workflow 47338891945 failed TestManifestV1MetadataRejectsUnapprovedTransportAndResults because its original test expected all async metadata exports to be rejected. Corrected the Go test formatting and replaced only that obsolete expectation with pending/rejected Promise and unauthorized async transport cases. Added a positive exact-grant async search test and rejection of forged async result identity. Playback authorization and synchronous resolveMedia policy are unchanged. No production playback claim or device package.

## Permanent three-episode synthetic handoff regression

Replace the temporary Python test-source rewrite in CI with a checked-in Go regression. Three distinct episode identities receive independently verified clear media, each with its own native stream session. Verify HTTP Range, overlapping sessions, release isolation, and (when the generated 1080p fixture is provided) all 750 decoded frames and headless MPV per episode. The same synthetic file is intentionally reused on distinct local fixture routes. This tests native session handoff, not Flutter automatic switching, preloader timing, production Hongguo access, or actual Hongguo 1080p. No cloud update or device package until there is a supported authorized complete-media source.

## Formal signed module three-episode handoff validation

The private repository already contains main.js and Manifest API 1 version 1.0.9. Its resolveMedia export includes a direct verified-media route. Exercise the exact currently deployed, Ed25519-verified cloud module through the same native three-episode local 1080p fixture regression, rather than only testing a synthetic JS export. No script content, keys, production video URLs or upstream response bodies are published. The test does not change production JS, grant network access to the resolver, or demonstrate production episode availability. If the signed module passes, the remaining blocker is upstream media availability/authorization, not the tested direct handoff path.

## Unverified public HTML media completion guard

An explicit public HTML video or open-video anchor establishes an independently checked playable candidate, not full episode length. Preserve that distinction as native providerMedia.fullEpisodeUnverified and nativePlan.fullEpisodeUnverified through the Flutter PlaybackPlan. Such a candidate can still play, but its completion stops rather than auto-advancing, its playback position does not update the regular episode watch record, and it does not trigger next-episode preload. No duration threshold, guessed preview classification or change to media authorization; other routes retain their existing behavior. Existing watch records are not deleted. This fixes a false completion behavior and does not restore unavailable full episodes.

## Public clip resume and preload regression

Keep the fullEpisodeUnverified marker through the signed JS handoff and native plan, including the three-episode synthetic test. Native preload releases such a session before warming bytes, and Flutter rejects and releases an unverified returned plan as a second boundary. Explicit foreground playback begins at zero rather than applying saved full-episode resume seconds. Ordinary plans retain existing resume and preload behavior. Added Dart unit and widget regressions. This does not claim the public clip is a full episode or establish a new production media source.

## Preload regression compilation correction

Run 47347883305 failed Flutter test compilation because the added test referenced a nonexistent PlaybackPreloader.ready getter. Use the existing public loading/error/take contract and check the error before taking a plan. The native review run 47347883334 passed. Also guard the PlayerScreen dispose progress callback against an unverified public clip, so exit does not report the clip position as episode progress. No new production media integration or cloud module changes. New validation is required.

## Live detail export compatibility

Route the actual metadata-only detailExport bridge through the common bounded Provider invocation, retaining the same exclusive cache gate through settled Goja Promise completion. JS host.exclusive callbacks remain synchronous and non-reentrant. Native metadata projection, exact chapter identity and VIP flags remain authoritative; no additional network or playback grants. The detail export result is bounded to the common 512 KiB limit, consistent with the snapshot cache limit. Add settled/rejected/pending/thenable and forged identity tests, and run the existing native metadata snapshot fixture against the verified live cloud script in the endpoint test. This improves future module compatibility and tests the deployed module's actual metadata export; it does not restore production full-episode media.

## Public playback deadline precedence

Preserve the bounded resolver's cancellation/deadline error instead of replacing it with a late upstream verification error. Add cancellation, parent deadline and verifier deadline regressions. This improves failure classification; it does not supply an authorized production media source or restore full episodes.

## Public page HTTP cancellation boundary

The independently bounded eight-second detail/player-page verifier now checks its own context before each request, immediately after each response, and before returning parsed media. Extract the reader boundary for deterministic cancellation regressions (before any request, during detail, during player, and deadline with a late transport error). No endpoint, credentials, access checks, JS grants, or playback sources changed. Live public HTML still lacks media for episodes two and three; this is failure handling, not full-episode restoration.

## Provider category validation compatibility

Compared the deployed private script with guoapp `native/core/module_script.go` at `d5bc4b4908a148ac18f4076f5530bdcc993f6cc6`: `ValidCategory` is a synchronous boolean Provider export. D-TV now admits this specific one-string export through its bounded invocation layer, requires a real boolean result, and checks each offline category against the validator when advertised. Legacy modules without this optional export remain accepted. Live cloud test explicitly requires the deployed module's validator; fixtures reject incompatible results, promises, and network access. No new network, credential, or media grants; no production full-episode restoration.

## Public ranking HTML tree compatibility

Compared guoapp `native/core/module_host.go` (`d5bc4b4908a148ac18f4076f5530bdcc993f6cc6`, GPL-3.0) with the signed module's `isTextNode` / `htmlText` public ranking parser. Text nodes require an absent tag, not `#text`. Match the upstream omitted-field shape, omit comments/doctypes, preserve element attributes and order, and retain the existing input/node/depth limits. A regression checks the JavaScript-visible shape and the deployed module's helper is exercised with inert HTML in the live endpoint test. This changes public metadata parsing only; no additional network, media, or credential capability is granted.

## Signed module end-to-end HTML ranking regression

The live endpoint test now exercises the deployed module's complete `rankingPage` export against an inert HTML-only ranking fixture. Verify two distinct 19-digit IDs, ranks, escaped title, description and final-page state, then reconcile with the native parser. The snapshot broker serves only the synthetic approved page and does not contact a media source. This extends regression coverage for the HTML host correction, not full-episode playback.

## Public metadata snapshot failure handling

Discard any partial body returned alongside a transport error, retain the original failure (or the context error if the fetch was canceled), and check the caller context before returning a cached snapshot. Add regression coverage for a partial response with and without cancellation and ensure the same failed operation does not repeat the request. No change to allowed endpoints or media access; full-episode playback remains unverified.

## Scoped cache, HTTP cancellation, and reviewed CatPaw result validation

Acquire the existing metadata snapshot gate before module initialization and cache lookup/seeding, holding it through the detail export. A canceled waiter cannot seed shared data. Preserve HTTP cancellation before transport and during a failed body read; discard partial replies. Require a non-null JSON object envelope for reviewed CatPaw/CatVod methods, including stringified objects, rather than silently accepting scalars or arrays as empty catalogs. Add focused regressions for all three changes. No new network grants, media endpoints, external script execution, or playback credentials. Complete production episodes remain unverified.

## LAN handoff must not accept an unverified public clip

Reject a plan flagged `fullEpisodeUnverified` before the receiving device marks handoff prepared, and use the existing failure cleanup to release its session. Guard the receiving acknowledgement against both the originally prepared plan and the currently installed plan (including recovery), so a public clip cannot produce a successful episode handoff receipt. Add a regression for the shared plan check. This preserves normal LAN handoff for other plans and does not restore production media access.
