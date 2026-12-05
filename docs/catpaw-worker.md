# CatPaw / CatVod 片源函式工作程序（候選版）

提供 CommonJS、spider 及五個常用函式的 JSON 呼叫測試；不是完整 CatPawOpen/CatVodOpen SDK。Windows/macOS 使用 DTV-JSWorker，Android 使用非匯出 isolatedProcess service + JNI，iOS 使用非持久 WebKit 內容程序。手機目前只有離線手動測試；沒有把任意下載腳本接到內建紅果，也沒有 iOS/Android 的硬性記憶體配額。桌面允許使用者每次明確核准單一公開 HTTPS 主機的 GET，無 Cookie、帳號、裝置簽章、任意標頭、重新導向、檔案或解密橋接。DNS 結果驗證後固定連線 IP，拒絕非公開位址。限制輸入、回應、請求次數及逾時。WebKit 離線測試只供明確信任的腳本，不宣稱完整 OS 沙箱。

紅果仍為內建單一入口，原生解析、公開影片資料驗證與已簽章線上更新保持原狀。使用者提供的 hongguo(6).js（meta 1.1.0-dev.23）包含 GPL-3.0-only 區塊及專屬 App 簽章、帳號與影片保護處理；未將完整原始檔重新發布或自動執行，也沒有將該檔標示為已相容／已替換。要完整整合需先確認授權與分離可公開使用的宿主介面，再通過實際片源測試。

## CommonJS／CatVod Content 函式相容性

依 CatPawOpen 的公開介面參考文件與 FongMi CatVod 的 Content 命名介面，統一既有隔離 Goja 工作程序及已審查的內建 Goja 呼叫器：支援 CommonJS default 包裝、home/homeContent、homeVod/homeVideoContent、category/categoryContent、detail/detailContent、search/searchContent、play/player/playerContent，優先使用原本要求的精確函式。僅在 Content 別名回退時將單一詳情 ID 包成陣列，無參數的 homeContent 預設提供 true（請求分類篩選）；其餘參數保持原樣。標準七種操作必須回傳 JSON 物件，選用的其他方法維持原有結果格式。iOS 既有測試工作程序同步介面，未用 WebKit 播放影片；需實機驗證。沒有放寬任何網路核准、公開網頁投影、授權或媒體限制。外部模組匯入後仍未接入首頁與播放，ESM、Node.js、QuickJS 專屬 API 等尚未完成，不能稱為完整 SDK。

介面參考（並非所有平台相同）：https://github.com/git8477/CatPawOpen （非官方 HTTP 協議）、https://github.com/FongMi/TV/blob/fongmi/website/app/spider/page.tsx 。

## 外部模組管理離線首頁測試

管理員可明確確認後對已匯入的非紅果 JS 執行離線 home 呼叫，使用既有 NativeRepository 隔離工作程序；重新校驗檔案摘要、檔案型別與使用者工作階段，不授予網路主機、不開啟影片、不自動啟用。回應必須含有效 class 陣列、字串分類 ID 與名稱且無重複；僅顯示分類數量，不顯示原始回應。仍未將外部模組接入主首頁或播放。新增 Dart 回歸測試；實機隔離程序仍需驗證。

## 本機檔案更新

管理員可選取相同已知片源 ID 的新版 JS，確認後先寫入並校驗新摘要，再移除原檔；若原檔刪除失敗，保留兩份並提示。拒絕相同摘要、未知或不同片源 ID 及內建紅果。更新不會自動啟用或執行，仍須重新離線測試。此功能不含網址下載或遠端自動更新。

## GitHub Raw 網址匯入及手動更新

僅支援使用者明確輸入的公開 raw.githubusercontent.com HTTPS JS 網址，不允許重新導向、認證資訊、查詢參數、片段或其他連接埠。GET 逾時 20 秒，串流讀取最多 512 KiB；先顯示模組資訊與 SHA-256，再由管理員確認保存。沿用原檔更新及摘要驗證流程。此功能不會自動下載、執行或啟用片源，也不下載影片；其他網址與自動遠端更新尚未支援。

## 離線分類、搜尋與詳情預覽

模組管理提供 home、homeVod、category、search、detail 五項離線測試，使用 CatVod 常見第 1 頁參數。只投影有界的分類／影片識別及名稱；不顯示播放網址、選集 token 或原始回應，不授予網路權限、不啟用片源。各 SDK 特有參數仍需驗證。新增回歸測試，主首頁、線上搜尋、播放及片源啟用管理仍未接通。

## CatPaw 公開資料形狀一致化

離線模組首頁計數與預覽共用同一套驗證，支援 class 或 classes；詳情接受單一 vod、單一 list 項目或直接物件。拒絕混合欄位、重複識別、超過上限及非離線回應。只顯示識別與名稱，不讀取播放網址或授予網路權限。既有匯入與啟用限制保持不變。

## 共用離線 HTML 宿主

內建 Goja 與獨立 Goja 工作程序共用有界的純 HTML 解析器（html.parse、find、text、attr、eq、first、length），僅限離線資料操作。網路模式、播放操作及原有網路與媒體授權邊界維持不變。iOS WebKit 宿主尚未同步。

## iOS WebKit 離線 HTML 相容層

iOS 的非持久 WebKit 測試宿主加入同樣的 html.parse/find/text/attr/eq/first/length 基本介面與輸入、呼叫次數、節點數、深度限制。使用不插入頁面的 template 內容作為純資料，既有 CSP 與外部資源封鎖維持不變；僅離線資料操作注入，網路與播放操作不注入。不宣稱完整 DOM 或與 Goja 逐位元一致（不同 HTML parser），需要 iOS 編譯及實機驗證。

## 離線 meta 與 feed 呼叫規格

獨立 Goja 工作程序與 iOS WebKit 離線宿主同步 meta 物件優先順序（spider.meta、全域 meta、CommonJS/default meta）及 feed(page, session) 呼叫；兩者只接受 JSON 物件結果，拒絕網路核准及公開播放器網頁投影。不變更既有其他函式的網路模式或回傳規格。這是宿主介面相容，不是原始片源啟用；iOS 仍需編譯及實機驗收。

## 工作程序生命週期與參數上限

Goja 獨立工作程序在啟動 VM 前檢查已取消的工作。iOS 拒絕未知請求欄位、錯誤型別的網路／網頁投影參數，並與 Goja 一樣限制序列化參數 64 KiB。離線 WebKit 初始化最多 10 秒，文件載入後的 JS 執行期限為 2 秒；導航失敗立即回收工作程序。既有線上模式 35 秒上限不變。WebKit 期限是呼叫端停止等待及清理，不宣稱作業系統硬性中斷；需 iOS 實機確認。

## 離線 JSON 長整數相容

參考 THLRedGuo 的 JSON 資料行為，離線資料操作將未加引號、15 位以上的十進位整數保留為字串，避免劇集識別值經 IEEE-754 失真。既有引號字串、一般數字、小數與科學記號不改寫；先驗證原始 JSON，保留 reviver 呼叫。內建及獨立 Goja 共用實作，iOS 同步等價 shim。只在離線資料操作安裝，不適用網路或播放模式。iOS 仍待實機驗證。


### Local-file import only

External source management accepts local `.js` files for import and replacement. URL import and URL replacement are removed, including the HTTP download handler. Built-in Hongguo remains separate; external import cannot replace it. Existing imported files are not deleted by this UI change. Preview-only restrictions remain unchanged.
