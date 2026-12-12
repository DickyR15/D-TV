# JS HTTP 宿主相容性

桌面隔離 worker 的既有管理員公開主機測試模式，支援實際 GET／HEAD、限定同主機安全標頭、回應標頭 get() 與屬性、text()/json()、timeoutMs、手動重新導向選項（不跟隨且拒絕 3xx）、逾時與回應大小限制。新增 HTTP 輸入、HEAD、回應、權限限制單元測試。

此變更沒有啟用任意 POST、專屬 API 簽章、帳號登入或受保護媒體播放；未變更原始 hongguo(6).js、內建紅果公開分集驗證、Android/iOS 隔離宿主。完整 App API 仍需要經授權的介接規格。