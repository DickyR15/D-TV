# 紅果內建公開影片模組線上更新

紅果首頁、片源 ID、觀看紀錄及 MPV 播放器不變。Windows／macOS 啟動及手動重新整理相容性設定時，會檢查同一 GitHub 儲存庫的簽章更新包。先驗證 Ed25519 與 SHA-256，再在獨立 JS 工作程序執行離線資料檢查；通過才快取及啟用。更新失敗保留上次有效版本或內建模組，不另新增紅果入口。

發佈：修改 `config/hongguo-public-module.js`（僅限已核准的公開影片候選排序），提升 `config/hongguo-public-module.version` 整數版本。Sign Hongguo Public Module workflow 使用現有簽章 secret 產生 `config/hongguo-public-module.release.json`；不需要發布 App Release。不可把簽章金鑰放在 JS 或 App。

安全界線：工作程序沒有網路、帳號、檔案或解密橋接；原生核心先確認公開分集及媒體候選，並逐一核對工作程序回傳的網址、分集、畫質、時間與候選數量。逾時由主程序終止工作程序，Go 記憶體限制為軟限制，不是 OS 硬上限或完整 OS 沙箱。Android／iOS 目前保留內建模組，尚未導入下載 JS 的獨立執行環境。此更新只涵蓋已核准公開影片資料適配器，並非 THLRedLook 完整 CatPaw/CatVod 執行環境，也不替換 SDK 帳號、網路及授權流程。
