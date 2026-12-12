# 指定紅果 JS 離線播放介面測試

使用者日誌確認 #2515 已選用正確本機模組且 home(false) 成功。正式播放在 public_episode_verify 階段因官網 opaque vid 與 App numeric vid 無法對應而停止，play 尚未執行。

新增設定頁「驗證 JS 播放函式（離線）」：使用指定已驗證原始模組、合成劇集及分集 ID、無 allowedHost、無 publicPages。只接受已知錯誤代碼與空 URL，不建立播放計畫，不接觸實際供應商 API，不改變正式公開分集驗證及授權範圍。增加對 opaque ID 不發出 player 請求的測試。

未取得官網與 App 分集的可信對應資料，不能由集數順序或 token 推測。尚未接入專屬 App API。EGL 錯誤發生於 before_media，沒有播放計畫可以復原；目前可使用既有 Windows 軟體渲染選項獨立驗證其他合法影片，未修改其他片源或播放器。
