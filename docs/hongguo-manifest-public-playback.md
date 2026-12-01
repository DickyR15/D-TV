# 紅果公開分集獨立播放路徑

已驗證的 Manifest API 1 模組，於互動播放及 handoff 優先使用原生官網公開範圍驗證器取得精確分集的明文媒體，再執行 JS resolveMedia；成功時不呼叫 openhongguo，沿用 nativeInitialPlaybackChoice、既有線路排序與 MPV，不使用瀏覽器。公開範圍無法確認時保留既有 SDK；SDK 失敗後不重複請求相同公開頁面。禁止猜測網頁/App ID 對應、VIP、金鑰、憑證或受保護媒體。這不是 guoapp 專屬 App API 的 JS 優先取流，現有測試劇集的網頁/App ID 不相容仍未解決。沒有實際播放成功證據。
