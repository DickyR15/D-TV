# pure_core/sources 內建 JS 模組

D TV 1.0.8 採 THLRedGuo 的 preset 方式整合 CatPawOpen/CatVodOpen spider
模組：模組隨程式內建，首次啟動自動匯入本機目錄並預設啟用。模組就是
紅果片源本身，取代原內建紅果 provider，同 id、同名，片源清單只出現
一個「紅果」。

## UI 片源「紅果」（JS 模組）

- 片源身分 `hongguo:<seriesId>` 與原內建紅果相同：收藏、觀看紀錄、
  續播與預載身分延續；短暫存在的 `hongguo-js` 身分紀錄會遷移為
  `hongguo`。非管理員使用者需經片源授權才可使用（預設開啟）。
- 首頁切換、分類 chips、搜尋（含建議）、詳情、分集、seasons、播放器
  與下一集預載全部走既有 UI 元件；資料由 `NativeRepository` 路由到
  `pureCoreInvoke('hongguo', …)`，經 `lib/pure_core_adapter.dart`
  嚴格解析（詳情分集驗證 player URL 主機/路徑/series/video id）。
  詳情頁不做投機預載，播放器下一集預載照常。榜單（rankingBoards/
  rankings）與推薦（recommendations）亦由模組提供。分類 chips 回到
  1.0.7 可見清單：全部／真人劇／漫劇／AI 劇（不重複全部、不加推薦流
  與新劇預約 chip）；分類第 1 頁傳 extend.initialBatch=24 一次載滿
  首屏。彈幕已於先前版本完全移除，宿主不呼叫 JS danmaku() 介面
  （allowlist 不含 danmaku）、播放器無彈幕顯示與開關。系列季別官方
  same-IP 查詢拒絕（DISCOVERY_REJECTED/SERIES_REJECTED）時比照 1.0.7
  原生 fallback 只保留目前作品、不捏造兄弟季，詳情頁不顯示紅字錯誤。
- 紅果強制啟用、簽章由宿主開箱提供，不需任何手動設定；版本
  conflict 或 JS 失敗時顯示正式失敗 UI（既有 StatusPanel 等），
  錯誤碼 `pure_core_disabled` / `pure_core_conflict`，文案指引稍後
  重試或查看片源診斷；不捏造資料、不 fallback 其他路徑、不退回
  離線預覽。背景片源任務與追劇檢查亦映射模組狀態，不持續報錯。
- 設定→模組管理不顯示紅果（無卡片、無開關），僅管理外部 JS 模組
  （仍僅離線預覽）；紅果版本/session/簽章來源事實顯示於片源診斷。
- 封面走既有封面快取；native 守衛拒絕所有紅果原生 provider action
  （catalog/detail/resolve/下載/投屏/榜單/推薦/建議等），僅放行封面與
  既有下載檔案的本機播放，Dart 路由漏接時失敗關閉，永不 fallback。
- `accessible_count` 為模組硬編碼 0、無 VIP 資訊，UI 保持 VIP 狀態
  未知，不宣稱免費；新下載與投屏不支援並回報正式錯誤，既有下載檔案
  仍可本機播放。

## 目錄與生命週期

- 內建腳本以 Go `embed` 隨共用核心封裝（Windows DLL、Android `.so`、
  Android TV 共用 Android、macOS dylib、iOS process symbols），五平台
  使用同一份位元組，不需各平台 asset 管線。五平台封裝與實機驗收待
  CI 與裝置測試，未驗證前不宣稱通過。
- 首次啟動（native `initialize`）匯入至
  `<dataDir>/pure_core/sources/<id>.js`，並寫入 `<id>.json` 描述檔與
  `state.json`（0600；版本、佔位符 SHA-256、實際安裝檔案 SHA-256、
  啟用狀態、簽章設定狀態、conflict）。
- 版本規則比照 THLRedGuo preset：本機版本嚴格較新時保留本機版；同版本
  但實際檔案與預期安裝內容不同時保留既有檔案並標記 conflict，不靜默
  覆蓋；其餘情況以內建版原子更新。紅果恆啟用：舊版停用狀態遷移回
  啟用並寫回，disable 請求為 no-op。
- 完整性驗證：import 與每次 invoke 都雜湊實際檔案。簽章注入版不跳過
  驗證——由內建腳本加簽章設定（本機覆寫優先，否則宿主內建）即時
  重算注入後預期內容並
  比對檔案；本機較新版與 conflict 分支比對實際檔案雜湊與 `state.json`
  記錄一致才可執行。永不執行未驗證腳本。
- Dart 端快取模組狀態（initialize 快照 + 短 TTL + 啟停後失效），不會在
  每次 invoke 前重跑 native import；conflict/未就緒由狀態預檢攔截，
  不打 JS。簽章狀態不作預檢閘門。

## 執行與宿主介面

- 執行走既有 Goja runtime（`native/jsworker`），方法含
  `meta/home/homeVod/category/search/detail/play/suggestions/
  rankingBoards/rankings/recommendations/seriesSeasons/feed`，
  結果經 Core Bridge（`pureCoreInvoke`）回傳 Flutter；UI 目前接線
  home/category/search/suggestions/detail/seriesSeasons/play/
  rankingBoards/rankings/recommendations/feed。每次 invoke 為新 Goja VM，
  模組分頁游標不跨 invoke 保留；宿主對 rankings/category/recommendations
  的 page>1 在同一 VM 內重播前頁重建游標。紅果排行榜開啟/刷新時一次
  載滿約 100 名後一次呈現，不靠捲動逐頁載入：宿主對 rankings page 1
  在同一 VM 內連續取頁聚合（AggregateRankings），UI 前景等待完整榜單。
  legacy 熱播榜入口對應官方熱播榜 slug（*hot_play*：
  ranklist_hot_play_sc/human_hot_play/ai_playlet_hot_play/
  comic_series_hot_play）；*_hot_sc 為官方推薦榜，不得選作熱播榜。
  目錄/分類/搜尋建議/預載的 invoke 納入既有 read 取消機制。
- 宿主 shim（`native/jsworker/host_shims.go`）補齊通用介面，僅在模組
  執行環境內安裝、不改變其他 JS 路徑的權限：`fetch`（僅核准網域
  HTTPS、標頭白名單、公開 IP 檢查，受控 fetch 不放寬）、`console`
  （靜默）、`setTimeout/clearTimeout/setInterval/clearInterval`（有界）、
  `TextEncoder/TextDecoder`、`atob/btoa`、`URL/URLSearchParams`、
  `crypto.getRandomValues`、HTML/JSON 長整數相容。`Buffer`/crypto-js
  由模組自行打包。宿主不提供檔案系統、程序或解密橋接，
  不繞過登入/付費牆/DRM/簽章/二次驗證。

## 簽章/session/帳號宿主橋接（比照 THLRedGuo）

- 可信判定：安裝位元組與內建 preset（宿主簽章注入版）雜湊
  完全一致才為 trusted，比照原作者 bundled-hash 檢查。僅 trusted 腳本
  取得 guest device session 與帳號介面；本機較新版模組照常執行但無
  session、無帳號能力，被竄改腳本不執行。
- Guest device session：模組自行註冊裝置後經 `__native_save_device`
  交給宿主，宿主驗證 iid/device_id 格式後存於
  `pure_core/sources/.session/hongguo-device.json`（0600，不入 log/
  狀態回報），後續 invoke 預載為 `__hongguoCachedDevice` 並提供
  `__hongguoEntropy`，使裝置身分跨 Goja VM 穩定。讀取類 invoke 失敗
  且已有 session 時，宿主清除 session 並重試一次讓模組重新註冊
  （play 不在此重試）。啟動 import 即預載/驗證 session，片源診斷
  顯示 session 已建立/建立中（不顯示值）。首次請求無 session 時
  模組自行註冊。
- 簽章開箱即用：宿主以 native 紅果 signer 既有的 license/material
  常數組出內建簽章設定，僅注入雜湊驗證通過的內建腳本，狀態回報
  `signingConfigured=true` 與 `signingSource`（`builtin`/`local`，
  不含值）。本機 `.signing/hongguo.json` 覆寫仍優先；每次 invoke 前
  重跑 import 重讀，新增/輪替覆寫不需重啟。非 trusted/被竄改腳本
  永不取得簽章注入、session 或簽章 headers；簽章 headers 僅在
  trusted invoke 的核准網域模式下放行單值。
- 帳號橋接：`accountRequest`/`accountParse` 僅 trusted 且模組有匯出
  時可用；二次驗證（SECONDARY_VERIFICATION_REQUIRED）與挑戰
  （CHALLENGE_REQUIRED）以正式錯誤呈現，不繞過。目前內建
  1.1.0-dev.23 preset 無帳號匯出，D-TV 亦無既有紅果帳號流程，
  片源診斷明示「目前模組版本不支援」，不留死入口、不捏造帳號資料。
  與原作者差距：THLRedGuo 另有 QR 掃碼登入與帳號資料 UI，待模組
  提供帳號匯出後再接。
- `play` 結果僅以原生 verified playback plan 回傳 Flutter（URL 主機須
  在模組媒體網域清單內、拒絕 userinfo/fragment、媒體標頭 allowlist
  且排除 Authorization/Cookie、帶入經驗證的 quality/qualities/
  expiresAt；無 session/備援線路），供 libmpv/media_kit 播放與下一集
  預載共用；模組回傳的原始 URL/標頭與 `decryptionKey` 在 native 端
  刪除，永不轉交播放器或 Flutter。

## 簽章材料與佔位符（與 THLRedGuo 的關鍵差異）

內建的 `hongguo_preset.js` 是原始模組（meta 1.1.0-dev.23，佔位符版
SHA-256 `10e72524804fd4c1c55f18d31f811cd60b6561a5e9eadb605580ebd16714d5fe`）
僅將 `builtInConfiguration` 的 id/material 換成
`__THL_HONGGUO_SIGNING_ID__` / `__THL_HONGGUO_SIGNING_MATERIAL__`
佔位符，其餘內容不變。執行時宿主將簽章設定注入本機副本的佔位符
（注入後腳本權限 0600），材料不寫入 log、狀態回報或報告；狀態僅
回報來源 `signingSource`。

簽章來源優先序：使用者裝置的
`pure_core/sources/.signing/hongguo.json` 覆寫（`{"id":"<base64>",
"material":"<base64, 32 bytes>"}`，僅接受 canonical base64 且兩個
佔位符都存在才採用；請將 `.signing` 目錄權限設為 0700、
`hongguo.json` 設為 0600，不要同步或分享該檔案），否則使用宿主
內建設定（與 native 紅果 signer 共用同一組常數），開箱即用、
不需手動注入。

## Windows CRLF 完整性修復

`.gitattributes` 對 `*.js`/`*.json` 固定 `eol=lf`，避免 Windows
checkout 將 embed 腳本轉為 CRLF 而改變位元組。Go 端另有防禦：embed
內容或本機副本僅在 CRLF 正規化後雜湊與釘住 SHA-256 完全一致時才
採用/修復；已損壞的匯入（衝突標記、被停用）會在升級後自動重新匯入
並恢復啟用。任意竄改仍標記 conflict 並拒絕執行，檢查不放寬。

## 授權

模組內含 GPL-3.0-only 區塊（App signing/Spade 歸屬見腳本內聲明）與
MIT/BSD 第三方打包元件，聲明保留於腳本原文。D TV 本身為 GPL-3.0，
與該區塊相容，見根目錄 `LICENSE` 與 `UPSTREAM-NOTICE.md`。THLRedGuo
與 CatPawOpen repo 根目錄無 LICENSE，僅作為架構/介面參考，未複製其
宿主程式碼。
