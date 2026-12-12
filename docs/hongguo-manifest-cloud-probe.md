# 雲端更新端對端診斷

> 歷史文件（1.0.8 開發期間紀錄，已封存）：1.0.8 已於 2026-12-12 正式發布，紅果現由內建 JS 模組同名取代；本文狀態描述為當時紀錄，實際發布內容以 CHANGELOG 1.0.8 段為準。


私有建置的更新網址與公鑰設定完成後，每次啟動可平行驗證已部署的 /v1/modules/probe/latest.json。只接受已知的 dtv-probe 1.0.0 manifest、JS、Ed25519 簽章及雙 SHA-256，在離線 VM 執行 probe()，不啟用為片源、不改寫正式紅果快取。成功日誌 hongguo.manifest_cloud_probe status=verified signature=ok sha256=ok js_runtime=ok activated=false。正式模組更新仍走獨立端點。Windows ANGLE 下載採官方雙端點預先下載，維持原始大小及 SHA-256 校驗。尚未完成原作者取流介接，也未發布任何私有 JS。
