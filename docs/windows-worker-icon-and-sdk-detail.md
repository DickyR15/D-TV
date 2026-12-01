# Windows JSWorker 圖示與 SDK 詳情接續

Windows helper 編譯前使用 MinGW windres 將主程式多尺寸 ICO 編入暫存 COFF .syso，編譯後移除暫存檔，透過 Windows PE resource API 比對每個圖示資源後才執行 worker self-test 及封裝。公開與私有建置共用同一流程。

紅果 SDK 分集備援成功時，已驗證的分集識別與顯示資料經 metadata projection 進入原始 JS parseAppDetail 並透過限定的單次 cacheGet 呼叫正式匯出 detail；比對結果後保留原生分集、VIP 與播放欄位，失敗維持原生結果。新增私有原始 JS 測試。這不是完整網路宿主，App API 播放空回應未修復，resolveMedia 正式播放仍未啟用；不修改授權或簽章，不修改私有 JS。
