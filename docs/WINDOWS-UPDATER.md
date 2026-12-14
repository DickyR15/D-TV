# Windows 獨立更新器

D TV Windows 免安裝版保留完整 Portable ZIP；DTV-Updater.exe 是獨立、以 .NET 10 self-contained single-file 發行的更新程序，自 1.0.9 起僅附於 Windows Portable ZIP，不再單獨發布。

## 更新流程

1. D TV 讀取 GitHub 最新正式 Release，確認 Windows ZIP 與其 SHA-256 存在。
2. 優先使用安裝資料夾內隨包附帶的 updater；若缺少或過小，驗證 ZIP SHA-256 後，僅解壓根目錄的更新器至暫存檔，不再額外下載 EXE。
3. D TV 將 updater 複製到 %LOCALAPPDATA%\D TV\Updater\DTV-Updater.exe，再啟動它並正常結束自己。
4. updater 等待舊版程序結束，檢查 ZIP 雜湊、拒絕路徑穿越、符號連結與重複路徑，解壓並檢查必要執行檔及 DLL。
5. updater 先備份每個將被覆寫的檔案，再安裝完整 Portable ZIP。
6. updater 啟動新版 DTV.exe，透過 Flutter 首幀回報版本及一次性 token；確認版本符合目標版本才視為成功。
7. 成功後刪除下載 ZIP、空的下載資料夾與暫存備份；失敗時停止新版、還原原檔並重新啟動舊版。若還原不完整，保留備份並寫入紀錄。

更新紀錄位於 %LOCALAPPDATA%\D TV\updater.log。已快取的 updater 保留在 %LOCALAPPDATA%\D TV\Updater，供後續更新使用；新版本可安全覆寫安裝資料夾中的舊 updater，因為實際執行的是快取副本。

## 建置與本機驗證

在 Windows 10/11 x64、.NET 10 SDK 環境執行：

    dotnet publish windows_updater/DTVUpdater.csproj -c Release -r win-x64 --self-contained true -p:PublishSingleFile=true -p:IncludeNativeLibrariesForSelfExtract=true -o dist/windows-updater
    dist/windows-updater/DTV-Updater.exe --self-test

GitHub Actions 的 Windows job 會建置 updater、執行 self-test，將它放入 Portable bundle；Release job 驗證 ZIP 內含 updater，僅發布四平台套件及 SHA256SUMS.txt（四筆套件雜湊）。

## 首次升級相容性

D TV 1.0.7 及更早版本沒有獨立 updater。首次更新仍由當時版本內建的更新流程下載完整 Portable ZIP；新版 ZIP 內已包含 DTV-Updater.exe，因此這次升級完成後就會安裝 updater。後續版本即可使用獨立更新器。1.0.8 已包含 updater，正常安裝可直接升級至不提供獨立 EXE 的 1.0.9；若 1.0.8 的 updater 被手動刪除，須從原 1.0.8 ZIP 或原 Release 恢復後再升級，亦可手動解壓新版。1.0.9 起支援從已驗證的新 ZIP 取得更新器。1.0.8 原 Release 附件保留不動。
