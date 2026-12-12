# Manifest API 1 共用宿主第一階段

依據 Xanerix/guoapp 公開 DEVELOPMENT.md 的 CommonJS、host API 與同步回應契約自行實作（未複製 GPL 原始碼）。四條現有正式橋接路徑共用新建 VM、2 秒逾時、呼叫堆疊限制、模組大小檢查、ID 及基本解析介面，保留原本資料驗證。排名 fetchText 仍僅限既有公開回應，播放 finishMedia 仍僅限已獨立取得的明文媒體；不開放任意網路、裝置或授權簽章。修復 resolve／resolveOnline 權限檢查與取消順序，非紅果片源不增加非必要 await。新增共用執行環境隔離與取消測試。完整網路宿主、跨呼叫快取與授權工作階段仍未完成；播放空回應仍未修復。
