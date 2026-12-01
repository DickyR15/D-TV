# Manifest API 1 resolveMedia 契約（離線測試）

新增獨立的同步 CommonJS resolveMedia(task) 介接及原生已授權影片選擇驗證。僅接受劇集、分集識別與原生授權結果完全相同的既有 HTTPS URL；保留原生畫質、長度與 Referer，拒絕 JS 自行提供的憑證、播放清單、金鑰或未核准變體。不得把 VIP、空回應、不同分集、簽名或裝置拒絕視為授權。本機輸出路徑不傳入 JS。正式入口驗證固定原始 SHA-256；測試僅用合成腳本與 example.test 資料，不連線。正式播放仍走既有 native backend，因尚無確認可用的紅果授權工作階段及受支援的線上宿主；不註冊此離線 adapter 為正式 backend，不宣稱紅果恢復播放。原始模組與其他片源未改。
