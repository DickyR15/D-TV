# Manifest API 1 第三階段：詳情快取與並行管理

新增共用記憶體快取、cacheGet/cacheSet 與 exclusive 的 metadata-only 子集。快取以模組 SHA、操作、劇集識別及原生投影內容 SHA 區隔，64 筆／4MiB、單筆 512KiB、最長 5 分鐘；只允許已選定的 detail key、原始解析結果及刪除，不保存裝置、登入、播放憑證等任意資料。正式 App detail 與 SDK detail 備援都走匯出的 JS detail 方法，已有 native 結果仍是權威；結果必須通過原生識別、分集與權限驗證。互斥執行可取消，不允許巢狀或非同步。新增快取容量、TTL、跨實例、拒絕未授權值及取消測試。此非通用無限制快取或 App API 授權工作階段，未改動平台簽章、裝置識別、媒體解密或上游回應。紅果 App API 空回應仍未修復，完整 JS 取流仍需平台支援的合法介接。
