# 紅果相容性第二批

- 修復 #2506 的 HTTP Redirect 測試：宿主強制禁止自動跟隨及 cookie jar，不依賴呼叫者的 client 設定。
- 新增跨來源及帶 query 的 Location 不公開、不跟隨的回歸測試。
- 新增免登入 JS 的目錄、搜尋建議、排行、推薦、系列劇及詳情 metadata 轉換器和測試；尚未接到線上 API，不替換原生已驗證的分集及授權欄位。
- 內建不可變 asset 驗證結果做 process cache；本機檔仍每次驗證。並非持久 JS runtime/session。
- 播放診斷加入 module_lookup/module_verified/public_episode_verify/public_episode_rejected/invoke_play/invoke_failed/result_received/public_plan_verified；Flutter UI frame 記錄不再誤稱已取得第一個影片畫面。
- 維持現有 public projection、已驗證 URL、授權限制、其他片源及 MPV Embed。實際 App API、預載、Windows EGL 修復仍需後續驗證。原始 JS 不變。
