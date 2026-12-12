# Manifest API 1 公開 HTTP 通用契約擴充

依 guoapp 公開 DEVELOPMENT.md，新增同步 fetch/fetchText、GET/HEAD/POST、字串/Uint8Array、標頭白名單、acceptStatus、結構化 HTTP 錯誤、preferredSite、retries/maxPages、可取消 sleep。每個 URL/方法須由原生呼叫者獨立核准；既有 metadata adapter 只授予 GET 與 JSON，公開排行榜仍走既有受限 broker。無自動重導向、Cookie、Authorization、裝置簽章或媒體金鑰。POST/HEAD/binary 以合成公用服務測試，尚未連到紅果 App 端點；fetchPlaylist、reserve、mirrors、任意模組網路權限仍未完成。不聲稱完整 guoapp 相容或恢復播放。另修正 Windows PE 圖示檢查成功時的非 UTF-8 控制台輸出錯誤。原作者的公開文件描述私有紅果模組與通用宿主，但未證明其持有專用官方播放授權 API；不將 HTTP 200 空正文直接判定為必須登入。
