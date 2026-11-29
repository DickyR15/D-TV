# 紅果 JS 公開網頁資料橋接

實驗播放模式先由 native 核心即時取得並驗證所選官網公開分集，將最少量的公開播放器欄位投影為 ROUTER_DATA，再交給 Windows/macOS/Android/iOS 隔離 worker。原始 JS 不改寫。worker 的 fetch 僅能讀取當次已核准的單一分集投影，GET、無自訂標頭轉送、無 POST、無其他網址、無原始 HTML、無帳密或解密金鑰。這是有限的公開資料橋接，不是完整動態網路代理；原始 hongguo(6).js 的 App 播放 API 仍不相容，也未確認實際播放。保留原先的公開影片 URL 再驗證、MPV Embed 及原生播放手動還原。