# 完整紅果 JS 候選更新

新增與公開影片模組不同的 review-only 線上更新通道。程式啟動後非阻塞檢查固定 GitHub 路徑 config/hongguo-review-candidate.release.json，缺少更新不影響正常啟動。管理員可在 JavaScript 片源管理手動檢查並匯入已驗證的完整檔案。原始檔最多 512 KiB，以 Base64 保留每個位元組（包含換行）；Ed25519 簽章涵蓋獨立用途、版本、序號、SHA-256；快取原子寫入、驗證舊版與同序號不同內容、保留上一份有效快取。無重新導向，無片源帳密或裝置標頭。

此通道只保存候選原檔供檢查，不提供新的執行權限，不改變原有紅果播放或公開模組線上更新。不會自動發布使用者提供的 hongguo(6).js（其中有第三方簽章設定），目前沒有已發布的完整候選更新檔，也沒有啟用整份 JS 作為播放解析器。更新格式：JSON 的 manifest（內含 schema=1, source=hongguo, purpose=review-only, sequence, version, sha256）、signature（Ed25519 Base64）、scriptBase64（原始檔）。正式啟用須使用有權發布、經核准的內容及相容播放介面，並完成真實播放測試。
