# CatPaw / CatVod 片源函式工作程序（候選版）

提供 CommonJS、spider 及五個常用函式的 JSON 呼叫測試；不是完整 CatPawOpen/CatVodOpen SDK。Windows/macOS 使用 DTV-JSWorker，Android 使用非匯出 isolatedProcess service + JNI，iOS 使用非持久 WebKit 內容程序。手機目前只有離線手動測試；沒有把任意下載腳本接到內建紅果，也沒有 iOS/Android 的硬性記憶體配額。桌面允許使用者每次明確核准單一公開 HTTPS 主機的 GET，無 Cookie、帳號、裝置簽章、任意標頭、重新導向、檔案或解密橋接。DNS 結果驗證後固定連線 IP，拒絕非公開位址。限制輸入、回應、請求次數及逾時。WebKit 離線測試只供明確信任的腳本，不宣稱完整 OS 沙箱。

紅果仍為內建單一入口，原生解析、公開影片資料驗證與已簽章線上更新保持原狀。使用者提供的 hongguo(6).js（meta 1.1.0-dev.23）包含 GPL-3.0-only 區塊及專屬 App 簽章、帳號與影片保護處理；未將完整原始檔重新發布或自動執行，也沒有將該檔標示為已相容／已替換。要完整整合需先確認授權與分離可公開使用的宿主介面，再通過實際片源測試。
