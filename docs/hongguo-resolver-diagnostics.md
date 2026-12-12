# 紅果解析器診斷

使用者 #2514 日誌顯示 backend=openhongguo、原生匿名回應 0 bytes，沒有 HongguoJS module_lookup，因此未證明指定 JS 已執行。
本次增加 resolver_selection mode（no_store/profile_locked/non_admin/source_disabled/native_explicit/no_selection/js_selected）與 module_status result（不含原始檔、憑證、網址或帳號）。設定頁顯示實際檔案狀態；重新偵測已驗證的指定 JS 時，未明確選擇原生的管理員可更新預設選擇，不改變權限。原生選擇仍可手動恢復。
本次沒有接入紅果專屬 App API，未放寬網路或授權檢查。公開網頁驗證模式若失敗不宣稱完整相容。Windows EGL 是獨立渲染問題，未變更播放器。
