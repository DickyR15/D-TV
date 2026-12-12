# Manifest API 1 共用網路宿主第二階段

新增受控的同步 read-only fetch/fetchText broker，共用 runtime，僅允許應用獨立選定的精確 HTTPS URL、GET、請求上限與逾時。公開排行榜的正式線上請求改為原始 JS rankingPage 透過 fetchText 觸發既有 native 網路層；同一次回應供 native 排行榜驗證與備援使用，不重複發送、不新增端點。原生排行榜 TTL、持久快取、權限與重試規則維持。單次呼叫快取保留成功或失敗結果，不能用 JS 重複請求避開 backoff。合成 JSON metadata 宿主也改共用 broker 與 runtime。新增網路請求次數、拒絕非核准 URL、POST、Cookie、錯誤回應及備援測試。未新增跨呼叫的任意 JS 快取或平台登入工作階段，未提供裝置簽章、媒體金鑰、任意網路權限。紅果 App 播放空回應仍未修復。依公開 API 規格自行實作，不複製 guoapp GPL 原始碼。
