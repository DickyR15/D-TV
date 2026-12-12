# 行動版 JS HTTP 宿主橋接

Windows/macOS 使用隔離 Go worker；Android/Android TV 維持 isolatedProcess，JNI 呼叫經 Binder 傳至主程序；iOS 使用非持久 WebKit content process 與 message reply。兩種行動平台透過 Flutter 的單次工作回呼，交由共用 Go HTTPS transport；不開放 WebView 外部資源或 isolated UID 直接網路權限。管理員明確核准單一公開主機，最多四次請求、總量限制、逾時與使用者切換檢查。支援 GET/HEAD/一般 JSON POST；不使用 Cookie、帳密、專屬簽章或跨主機重新導向。原始 JS 不修改。

此變更接通一般網路宿主，不是紅果專屬 App API 授權接通；指定本機 hongguo(6).js 的內建播放仍需獨立授權與完整模型驗證。未移除官網分集驗證或媒體保護判定。