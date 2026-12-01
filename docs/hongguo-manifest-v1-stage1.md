# 紅果 manifest API 1 遷移

依 Xanerix/guoapp DEVELOPMENT.md 的公開規格，使用 CommonJS 同步模組及 modules/hongguo/main.js + manifest.json。D-TV 本機位置 ApplicationSupport/D TV/modules/hongguo。原始雙檔固定 SHA-256 驗證；公開 CI 不含私有模組。
第一階段：移除舊版 CatPaw 使用者選擇、首頁覆蓋、離線 play 測試、舊候選更新入口與本機封裝工具；清除舊設定，不刪除本機原始檔。其他片源及原生公開媒體驗證保留。
第二階段：Goja 同步 CommonJS 離線診斷，僅提供 hexDecode，兩秒逾時，固定腳本雜湊、五個基本分類識別驗證；無網路、簽章、媒體、裝置或持久化宿主。第三階段部分：設定頁可執行新版 categories(false)，manifest 四個排行榜 metadata 已驗證。離線回傳 incomplete=true；不覆蓋正式首頁或其他功能。線上分類、搜尋、詳情、排行榜內容、推薦、resolveMedia、簽名雙檔更新及安裝包封裝均未完成。原生解析暫留。
