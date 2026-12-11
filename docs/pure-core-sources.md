# pure_core/sources 內建 JS 模組

D TV 1.0.8 採 THLRedGuo 的 preset 方式整合 CatPawOpen/CatVodOpen spider
模組：模組隨程式內建，首次啟動自動匯入本機目錄並預設啟用，並以正式
UI 片源「官方免費短劇」（`hongguo-js`）接入主首頁與播放，不取代原生
紅果。

## UI 片源「官方免費短劇」

- 片源身分 `hongguo-js:<seriesId>` 與原生紅果 `hongguo:<seriesId>`
  完全隔離：收藏、觀看紀錄、預載與詳情快取互不混用；非管理員使用者
  需經片源授權才可使用（比照一般片源，預設開啟）。
- 首頁切換、分類 chips、搜尋（含建議）、詳情、分集、seasons、播放器
  與下一集預載全部走既有 UI 元件；資料由 `NativeRepository` 路由到
  `pureCoreInvoke('hongguo', …)`，經 `lib/pure_core_adapter.dart`
  嚴格解析（詳情分集驗證 player URL 主機/路徑/series/video id）。
  詳情頁不做投機預載（比照原生紅果），播放器下一集預載照常。
- 停用、未注入簽章、版本 conflict 或 JS 失敗時顯示正式失敗 UI
  （既有 StatusPanel 等），錯誤碼 `pure_core_disabled` /
  `pure_core_signing_missing` / `pure_core_conflict` 並指引
  設定→模組管理；不捏造資料、不 fallback 原生紅果、不退回離線預覽。
  背景片源任務與追劇檢查亦映射模組狀態，不持續報錯。
- 設定→模組管理頂部顯示模組名稱/版本/啟用開關/簽章狀態/conflict/
  錯誤；切換啟用後清除目錄與詳情快取。外部 JS 模組仍僅離線預覽，
  與內建 preset 是不同狀態。
- 封面走既有原生封面快取（native 僅對 cover/prepareCover 將
  `hongguo-js` alias 至紅果封面路徑）；其餘原生 action 明確拒絕
  `hongguo-js` 身分，Dart 路由漏接時失敗關閉，永不 fallback 原生紅果。
- `accessible_count` 為模組硬編碼 0、無 VIP 資訊，UI 保持 VIP 狀態
  未知，不宣稱免費；下載與投屏不支援並回報正式錯誤。榜單/推薦/
  danmaku 本階段不接（`hasRankings` 為 false）。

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
  覆蓋；其餘情況以內建版原子更新。使用者停用狀態跨啟動保留，預設啟用。
- 完整性驗證：import 與每次 invoke 都雜湊實際檔案。簽章注入版不跳過
  驗證——由內建腳本加本機 `.signing` 設定即時重算注入後預期內容並
  比對檔案；本機較新版與 conflict 分支比對實際檔案雜湊與 `state.json`
  記錄一致才可執行。永不執行未驗證腳本。
- Dart 端快取模組狀態（initialize 快照 + 短 TTL + 啟停後失效），不會在
  每次 invoke 前重跑 native import；停用/未注入/conflict 由狀態預檢
  攔截，不打 JS。

## 執行與宿主介面

- 執行走既有 Goja runtime（`native/jsworker`），方法含
  `meta/home/homeVod/category/search/detail/play/suggestions/
  rankingBoards/rankings/recommendations/seriesSeasons/danmaku/feed`，
  結果經 Core Bridge（`pureCoreInvoke`）回傳 Flutter；UI 目前接線
  home/category/search/suggestions/detail/seriesSeasons/play。
  目錄/分類/搜尋建議/預載的 invoke 納入既有 read 取消機制。
- 宿主 shim（`native/jsworker/host_shims.go`）補齊通用介面，僅在模組
  執行環境內安裝、不改變其他 JS 路徑的權限：`fetch`（僅核准網域
  HTTPS、標頭白名單、公開 IP 檢查，受控 fetch 不放寬）、`console`
  （靜默）、`setTimeout/clearTimeout/setInterval/clearInterval`（有界）、
  `TextEncoder/TextDecoder`、`atob/btoa`、`URL/URLSearchParams`、
  `crypto.getRandomValues`、HTML/JSON 長整數相容。`Buffer`/crypto-js
  由模組自行打包。宿主不提供檔案系統、程序、帳號憑證或解密橋接，
  不繞過登入/付費牆/DRM/簽章。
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
佔位符，其餘內容不變。腳本本身將 `__THL_` 開頭的 id 視為未設定，
簽章呼叫會回報設定缺失。THLRedGuo 公開版同樣只內建佔位符，僅本機
debug 以 transformer 注入本機簽章；真實簽章材料不進入公開 repo、
log 或報告。

本機注入方式：將授權取得的設定放在使用者裝置的
`pure_core/sources/.signing/hongguo.json`（`{"id":"<base64>",
"material":"<base64, 32 bytes>"}`，僅接受 canonical base64 且兩個
佔位符都存在才注入）。請將 `.signing` 目錄權限設為 0700、
`hongguo.json` 設為 0600（Windows 請限制為本人帳戶可讀），不要同步
或分享該檔案。下次啟動匯入時只替換本機副本的佔位符，注入後腳本
權限設為 0600，材料不寫入 log 或狀態回報。未注入時「官方免費短劇」
片源失敗關閉並顯示正式錯誤（模組 meta 仍可查詢），原生紅果目錄/
詳情/播放不受影響。

## 授權

模組內含 GPL-3.0-only 區塊（App signing/Spade 歸屬見腳本內聲明）與
MIT/BSD 第三方打包元件，聲明保留於腳本原文。D TV 本身為 GPL-3.0，
與該區塊相容，見根目錄 `LICENSE` 與 `UPSTREAM-NOTICE.md`。THLRedGuo
與 CatPawOpen repo 根目錄無 LICENSE，僅作為架構/介面參考，未複製其
宿主程式碼。
