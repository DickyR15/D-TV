# 指定免登入紅果 JS：本機私人建置
在已取得模組使用及私人封裝授權的環境，使用 D-TV 現行平台建置腳本。公開 CI 不含指定原始 JS，且私人工具拒絕 CI 環境。請勿公開散布可解包取得非公開簽章材料的安裝檔。

Windows 範例（在 Git 專案根目錄，Flutter、Go、.NET SDK 及原有建置依賴已安裝）：

    python tools/build_private_hongguo.py --module "D:\\private\\hongguo_no_login.js" --private-authorized --output "D:\\DTV-private" windows

其他平台使用 apk、macos、ipa；iOS 可選 --export-options。Android 預設 Universal + MPV Embed。預設保留全部片源，--standard-only 才切換一般版。
工具驗證原始檔 SHA-256，使用獨立臨時 Git worktree 執行完整原生核心／Flutter／平台封裝流程，重新開啟 ZIP/APK/IPA 或唯讀掛載 DMG，確認唯一資源及位元組；只複製通過驗證的私人產物至專案外，移除臨時 worktree。不建立或上傳 Release。
安裝後可於「紅果 JS 模組」確認來源為安裝檔內建資源並進行離線 home(false) 驗證。未經授權的 App API 簽章、裝置工作階段、受保護影片播放仍未接通；公開網頁及原生授權驗證保持不變。
