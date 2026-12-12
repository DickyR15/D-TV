# 紅果私有模組部署與公開發布

> 歷史文件（1.0.8 開發期間紀錄，已封存）：1.0.8 已於 2026-12-12 正式發布，紅果現由內建 JS 模組同名取代；本文狀態描述為當時紀錄，實際發布內容以 CHANGELOG 1.0.8 段為準。


- 原始碼保留於私有倉庫 `DickyR15/hongguo-private`；公開 D-TV 不提交模組檔案。
- 使用僅具讀取權限的 SSH Deploy Key。在私有倉庫設定公鑰，在 D-TV Actions Secrets 設定 `HONGGUO_DEPLOY_KEY` 私鑰。
- 候選分支手動執行 Cross-platform Release Build 的 `verify-hongguo` 選項，只驗證部署金鑰與 SHA-256，不上傳成品。
- 一般 PR、分支 push 與手動平台建置不使用私有金鑰。現有私有倉庫 Actions 可繼續進行內部測試。
- 確認再散布授權、接受公開安裝包可擷取模組並完成測試後，才在 D-TV Actions Variables 設定 `HONGGUO_PUBLIC_BUNDLE_ENABLED=true`，並將候選版正式整合至發布分支。
- 啟用後，原有正式發布事件（版本標籤或 main 的 [release] 提交）會取得固定私有提交，驗證兩個檔案，暫存至 assets/hongguo，使用既有四平台建置和 Release 流程。金鑰或驗證失敗應使建置失敗。
- 更新模組時須人工審查並同步調整私有 commit、SHA-256、大小及 App 版本相容性，不直接追蹤可變動的 main。
- 這是建置整合，不代表平台播放授權或完整 JS 相容性已確認。
