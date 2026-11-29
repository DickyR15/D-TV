# 原始 JS 宿主相容原則

hongguo(6).js 保持原始位元組；相容性修改集中於 D-TV。公開網頁投影的 fetch 支援 timeoutMs（資料已在宿主取得，因此不另發網路請求）、headers.get() 與 content-type 屬性。play() 已知錯誤代碼以繁中呈現，任意錯誤內容不輸出。Android/桌面共用 Go worker，iOS WebKit 對齊回應格式。

本次不新增 App API 簽章、任意 POST、裝置註冊或影片解密介面，也不將公開投影誤稱為完整動態網路。完整 App API 相容性仍待經授權的宿主規格及真實播放驗證。原始檔未上傳或更改。