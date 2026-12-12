# 紅果 Manifest API 1 官網榜單資料橋接

實際榜單讀取接入固定 SHA-256 的原始 JS rankingPage，沿用既有 native 官網 HTTPS 請求及快取，將當次公開 HTML 回應提供給同步 CommonJS 宿主，限制唯一 URL 與單次快照。JS 結果必須與 native 驗證的榜單 ID、排名、標題、頁數相符才採用；原生海報、集數與授權欄位保留。不符時回退同一份原生資料，不額外送網路請求。新增合成測試、精確大整數及 HTML 解析。尚未實測原始 JS 對現行官網 HTML 的解析成功率。此橋接不是完整 App API 宿主；resolveMedia 的 App 授權介接仍未建立，播放保持原路徑，不能宣稱已修復。原始私有 JS、其他片源、MPV Embed 及發布閘門不變。
