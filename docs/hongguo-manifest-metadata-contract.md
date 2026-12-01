# Manifest API 1：資料介接契約

依上游同步 CommonJS 文件新增獨立的 metadata host 契約及 catalogPage/search/detail/rankingPage 型別驗證，使用合成 JSON 回應測試。HTTP 只允許應用程式另外核准的精確 HTTPS GET 位址，不接受模組任意網址、憑證、自訂標頭、POST 或轉址。現階段沒有設定實際紅果線上端點，亦未把此宿主註冊成正式紅果資料提供者。內建雙檔仍做固定 SHA-256 驗證，背景離線診斷一併檢查六項必要匯出函式；排行榜既有項目可使用已驗證清單的名稱/描述，榜單內容仍走原生介接。詳情測試只採用已驗證的原生章節，保留原始 VIP 標記與播放資料，不採用未驗證的 JS 媒體欄位。resolveMedia 不開放於 metadata host，待平台確認正式播放授權及媒體契約。未修改紅果原始雙檔、其他片源、MPV Embed 或公開發布設定。
