# Manifest API 1 播放 Provider 重構（候選版）

> 歷史文件（1.0.8 開發期間紀錄，已封存）：1.0.8 已於 2026-12-12 正式發布，紅果現由內建 JS 模組同名取代；本文狀態描述為當時紀錄，實際發布內容以 CHANGELOG 1.0.8 段為準。


- 第一階段：互動紅果播放的模組分派從 nativeResolve 移至 provider_media，獨立 backend 優先處理已驗證公開明文分集；無法解析時維持原生 fallback，取消請求不重試。
- 第二階段：已簽章／固定雜湊的 JS 編譯程式最多保留兩個版本，VM 仍每次隔離；保留明確 loginRequired、取消、逾時等診斷，不輸出私有 JS 錯誤資料。finishMedia 及回傳契約保留已授權 Referer、畫質和長度，不接受其他 URL 或憑據。
- 第三階段：維持 nativeInitialPlaybackChoice、既有線路排序與 nativeOpenPlayback／MPV，測試 backend 分派、fallback、取消、VM 隔離、錯誤格式及 Referer。其他片源不變。
- 未完成：完整 App API 宿主、平台授權工作階段、實際紅果全劇播放、四平台實機驗證。這次不是完整原作者 JS Provider 移植，也不包含任何私有 JS、裝置資料或媒體金鑰。原始模組與雲端更新設定不變。
