# D TV

**D TV 是跨平台短劇播放應用**，採用繁體中文，並針對 Android TV 遙控器操作進行最佳化。

**移植與維護：DickyR15**

## 支援平台

| 平台 | 發布格式 | 說明 |
|---|---|---|
| Android／Android TV | Universal APK | 單一 APK，包含 ARM64、ARMv7 與 x86_64 |
| Windows x64 | Portable ZIP | 解壓後即可執行，無須安裝 |
| macOS | Universal DMG | 支援 Apple Silicon 與 Intel |
| iOS | IPA | 未簽章 IPA，需自行簽署後側載安裝 |

## 功能

- 紅果熱播榜、真人劇熱播榜、AI 劇熱播榜及漫劇熱播榜
- 分類瀏覽、繁體中文關鍵字搜尋與手機 QR Code 搜尋
- 收藏、觀看紀錄及繼續觀看
- Android TV 遙控器焦點導覽；海報短按播放、長按立即開啟操作選單
- 線上串流播放、播放來源管理及跨平台進階片源排序
- Android／Windows 支援 Google Cast，並保留 DLNA／UPnP 投放
- 介面配色、播放設定、畫面調整及跨平台操作介面
- 使用者管理、設定備份與還原
- 模糊封面開關（只模糊限制級與限制級短劇海報）、自訂控制鍵位、選集正序／倒序
- 全部站源漸進顯示、點演員搜尋、站源批量開關、TV 驗證頁滑鼠模式
- TV 滑鼠模式平滑移動與勾選、按播放立即進入播放器
- 劇兔站源、海報與目錄加速、Android TV 驗證站源目錄與播放修復
- 不提供影片下載功能

## 下載正式版

最新正式版為 **D TV 1.0.18（2027-01-02）**，支援 Android／Android TV、Windows x64、macOS 與 iOS。請前往 [D TV 1.0.18 正式版 Releases](https://github.com/DickyR15/D-TV/releases/tag/v1.0.18)，依照裝置下載對應檔案：

- **Android／Android TV**：`DTV-1.0.18-Android.apk`（單一 Universal APK，包含 ARM64、ARMv7 與 x86_64）
- **Windows x64**：`DTV-1.0.18-Windows-Portable.zip`（解壓縮後執行，無須安裝）
- **macOS**：`DTV-1.0.18-macOS.dmg`（支援 Apple Silicon 與 Intel）
- **iOS**：`DTV-1.0.18-iOS.ipa`（未簽章，需使用 AltStore、Sideloadly 等工具自行簽署後側載安裝）

Windows Portable ZIP 內含 `DTV-Updater.exe`（Windows 獨立更新器）；Releases 另附 `SHA256SUMS.txt`，可用來核對下載檔案的 SHA-256 完整性。Android Universal APK 包含 `arm64-v8a`、`armeabi-v7a` 與 `x86_64` 三種 ABI，更新時使用正式簽署金鑰；若安裝時出現簽章不相容，請勿先移除舊版，以免遺失本機資料，應先確認安裝檔來源及簽署憑證。

本版四平台自動化建置與封裝檢查已通過。播放器功能仍應以實際裝置測試結果為準；CI 建置成功不等同所有電視盒與手機型號均已完成播放驗證。完整更新內容請參閱 [CHANGELOG](CHANGELOG.md)。

## Windows 線上更新

Windows 免安裝版使用獨立的 `DTV-Updater.exe` 更新程序，但每次仍會下載並替換完整 Portable ZIP，以確保 Flutter 執行環境及原生 DLL 一致。更新器會驗證 SHA-256、備份舊檔，並要求新版回報正確版本後才清除備份；更新失敗時會嘗試還原舊版。詳細流程請參閱 [Windows 獨立更新器說明](docs/WINDOWS-UPDATER.md)。

## 開發與建置

本專案使用 Flutter 作為跨平台介面，並以 `native/core` 作為共用 Go 核心。

- Windows x64：`python scripts/build_windows.py`（產生免安裝 ZIP）
- Android Universal：`python scripts/build_android.py --universal`
- iOS：`python scripts/build_ios.py --simulator`（需 macOS、Xcode 與 CocoaPods；預設輸出未簽章 IPA）
- macOS Universal：`python scripts/build_macos.py`

跨平台 CI 會執行 Flutter／Go 測試、各平台建置及必要的封裝檢查。Android 建置另驗證 APK 簽章、套件識別與三種 ABI，並嘗試在 Android 模擬器安裝啟動。

## 上游來源、著作權與授權

D TV 是以 [Xanerix/guoapp](https://github.com/Xanerix/guoapp) 為上游基礎所進行的移植與修改版本。上游程式碼的原始著作權仍歸各自權利人所有。

上游專案採用 **GNU General Public License v3.0（GPL-3.0）**。D TV 的上游衍生程式碼及修改版本依 GPL-3.0 條款提供。請參閱根目錄 [LICENSE](LICENSE) 完整授權條文，以及 [UPSTREAM-NOTICE.md](UPSTREAM-NOTICE.md) 的來源與修改聲明。

D TV 中由 DickyR15 創作的原創修改及新增內容，其著作權由相應創作者依法享有；此聲明不取代或移除上游作者的著作權。

繁體中文（台灣用語）轉換使用 OpenCC 字典，來源與授權見 [OPENCC-NOTICE.md](OPENCC-NOTICE.md)。其他第三方套件、媒體解碼元件及素材仍依各自授權條款使用。

重新散布 D TV 或其修改版本時，請遵守 GPL-3.0，包括保留必要聲明、附上授權全文，並依授權要求提供對應原始碼。D TV 名稱、標誌及品牌識別不因 GPL-3.0 而自動授權他人冒充官方版本或暗示官方背書。

