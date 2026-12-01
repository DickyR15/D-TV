# Manifest API 1 網路宿主補充介面

依 guoapp 公開 DEVELOPMENT.md／module_script.go 的介面名稱與回傳欄位自行實作：fetchPlaylist 回傳 playlist/url/durationMs，僅接受原生獨立核准的明文 HLS media playlist，不追蹤分段、不讀取金鑰、不接受 protected/master playlist；reserve 提供單次、短效、限定 URL 的呼叫內請求名額（不是平台憑證）；fetchText mirrors 限 3 個預先核准的候選 URL，只在傳輸或 502/504 失敗時切換，401/403/429/503 不切換。新增合成 HTTP 測試。仍非完整 upstream 宿主：不支援 credentials、簽章工作階段、任意網路、跨呼叫限流票券。現有公開排行榜 broker 不變；紅果 App API 並未授予這些新能力，播放空回應未修復。
