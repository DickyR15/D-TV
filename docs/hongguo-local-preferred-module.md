# 指定本機紅果原始 JS

指定檔案 hongguo(6).js，SHA-256 d2c739348d5b92830aa3986c2e71346863b3595d671012211a9620a97d72bd08。在既有匯入目錄存在且驗證完全相符時，未選擇播放解析的使用者設定預設採用此檔；手動匯入此確切檔案也會採用。管理員仍可還原原生解析（明確 native 設定）。原始檔不改寫、不公開上傳，不將上游目前不同內容當成同一檔。D-TV 沒有紅果帳號或 QR 登入入口，JS worker 仍僅允許 home/category/detail/search/play，不呼叫 accountRequest 或 accountParse。D-TV 本身登入、使用者資料、其他片源與 MPV Embed 不變。畫質參數傳給原始 play。

此修改不是把完整 JS 封裝進公開發行檔，也不等同完整 App API 相容。既有官網分集驗證仍可能中止，沒有放寬授權檢查。完整 App API 網路宿主、正式授權及真實播放尚未完成。
