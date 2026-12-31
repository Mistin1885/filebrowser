# Team Spaces 第一版

基於 `1672af6a6ffc0ee59601e46e74e019f13e78365e` 的工作區變更；尚未 commit。

## 使用方式

側欄保留現有帳號卡、深淺色與元件，新增 My Files、Team Space、與我分享、回收筒。每個群組是一個獨立空間；帳號可以加入多個群組，在各空間分別設定角色。切換空間會重新載入，避免列表／預覽快取跨空間混用；進行中的上傳沿用離開確認。

在 **設定 > 使用者管理** 建立群組、加入既有帳號並指定 Viewer / Editor / Space Manager。新加入成員預設 Viewer。若要建立帳號，使用同頁既有「新增使用者」。

| 身分 | 可見設定與權限 |
| --- | --- |
| Admin | 原有系統、帳號管理；新增／封存群組、成員指派與任命 Space Manager；可管理所有團隊空間 |
| Space Manager | 個人設定，以及使用者管理內自己管理的群組；只能調整既有一般成員的 Viewer / Editor，不能任命管理員、加人或改系統設定 |
| User | 個人設定；僅看到自己加入的團隊空間；既有 API／分享設定仍受帳號相應功能開關控制 |
| Viewer | 瀏覽、預覽、下載 |
| Editor / Space Manager | 上述功能加新增、上傳、修改、刪除至回收筒與還原 |

空間角色取代舊的每使用者 source scope／讀寫授權；來源唯讀與既有路徑拒絕規則仍生效。舊群組／來源權限編輯區在團隊模式隱藏，避免兩套指派介面互相矛盾。後端獨立驗權，不依賴選單隱藏。API token 的全域功能上限仍保留。

### 分享範圍

- **內部分享** 預設使用 `/internal/share/{hash}`，須登入。My Files 需指定帳號或群組，收件者可從「與我分享」開啟。Team Space 只允許目前成員。既有工作區分享仍為內部，請從分享管理重新複製網址。
- **公開分享** 使用 `/public/share/{hash}`，限單一檔案。持有連結者可預覽支援的格式、顯示 QR Code 或下載。可設定有效期和分享密碼。公開頁不使用會員登入狀態，也不將檔案加入「與我分享」。若要更改分享範圍，請建立新連結並撤銷舊連結。
- Team Spaces 部署中，`/public/*` 僅提供公開分享頁、專用的 `static/viewer.js`、`static/viewer.css` 與 `api/resources/` 下的 `info`、`view`、`download`。會員頁面、PWA 和播放元件改用 `/static/*`，原分享 API 移至 `/internal/api/*`。請先部署新版再設定 Cloudflare Access 例外，並保持首頁、`/static/*`、`/api/*`、`/internal/*` 的存取限制。若有 Base URL，需加上該前綴。
- 使用量與分享清單顯示 GitHub 帳號。只有管理員的使用者清單顯示經 Access 驗證的 Email，既有帳號可在下次 GitHub 登入時補齊。

## 儲存與啟動

使用既有 Go、Vue、SQLite、檔案系統與傳輸流程，不新增外部服務。`compose.local.yaml` 改用本機 checkout 作 build context，不能再用遠端舊 commit 建置本次未提交程式碼。

```sh
docker compose -f compose.local.yaml up -d --build
```

- `FILEBROWSER_TEAM_SPACES=true` 啟用；未啟用維持原行為。
- `FILEBROWSER_WORKSPACE_SOURCE=/persist/files` 必須精確對應配置來源。
- `FILEBROWSER_TRASH_PATH=/persist/trash` 位於一般索引之外；須與來源相同檔案系統以支援安全 rename。
- 主機 `/data/filebrowser/files/personal/<user-id>/`：個人空間。
- 主機 `/data/filebrowser/files/teams/<group-id>/`：團隊空間；群組更名不搬檔。
- SQLite 新增群組、成員與管理異動紀錄，沿用既有帳號資料庫。
- 回收筒保存原路徑與刪除時間；還原不覆蓋同名項目，無自動清空或永久刪除按鈕。

**既有 `/data/filebrowser/files` 根目錄資料不搬動、不刪除，也不自動授權給任何群組。** 第一版尚無 Legacy Files 遷移介面；需另行確認歸屬後搬入指定個人或團隊目錄。切回舊版前須停寫、備份並重新檢查舊 source scope，避免舊版廣泛 scope 曝露新的 personal/teams 目錄。

## 驗證與範圍

自動化涵蓋：多群組隔離、空間角色、管理員升權限制、版本衝突、撤權後舊 session、分享收件人、過期 session、路徑／symlink 邊界、回收還原與衝突、設定導覽顯示。另跑現有 web/state/transcoding 測試、Vue 型別檢查與正式 build。瀏覽器使用隔離資料庫與合成帳號驗證，不把測試帳號加入正式站。

此版完成空間與角色基礎，內部分享、回收筒可試用；原計畫的完整資料遷移、跨空間移交、獨立群組配額、版本歷史及完整稽核 UI 尚未實作。

限制：

- 分享暫以路徑及檔案身分驗證；改名、移動或原子替換後可能需重新分享，尚非完整 resource reference 系統。應用內刪除會撤銷相關分享，還原不復活舊連結；不承諾任意主機端搬檔／重建能維持分享。
- 一般全域即時事件暫不傳遞未標示空間的內容；需重新整理查看他人變更。即時 file watcher SSE 尚未開放，避免既有 username 共用頻道混入別的空間。
- 保留既有分塊上傳，並於提交前再次驗權；尚未完成多 GB／Cloudflare Tunnel 實測。已開始的單次下載不是可回收的資料。
- 線上 Office 整合與影音轉碼已接入空間授權，但本輪未對外部 Office server／大型影音逐項實測。
- 主機管理員仍可讀取磁碟；My Files 的私人性指應用帳號隔離，非端對端加密。


## 本次交付狀態

2026-12-08 16:29（台北）已透過 Deploy Monitor 部署至 http://127.0.0.1:18082/ 。映像版號 `team-spaces-v1`，來源 `1672af6-worktree-5a52f508f126`；未 commit／push。容器 running / healthy，既有檔案保留，測試站已停止。正式站目前停在登入畫面，待原管理員登入後確認正式資料的設定頁。

隔離測試帳號實測結果：

- Admin 可建立群組、指派多群組成員與角色。
- Space Manager 只看自己管理的 FDE，無帳號新增／成員新增／System Admin 選項，能保存既有成員 Viewer / Editor 變更。
- 一般 User 在 FDE 為 Editor、GB300 為 Viewer；GB300 不顯示新增／上傳按鈕；直接輸入使用者管理網址會回到個人設定。
- FDE 可新增資料夾、刪除到回收筒並還原原位置。
- Admin 的 My Files 分享給指定成員後，對方在「與我分享」看到項目，並能讀取內容。
- 前端型別檢查、19 個相關前端測試、正式 build 通過；後端 workspaces/web/state/transcoding 測試通過。最後的分享導覽修正另跑 workspace 回歸測試通過。
- 窄螢幕 viewport 測試工具未實際改變畫面尺寸，因此不宣稱完成手機實機驗收。

![群組空間與多群組角色，隔離測試帳號畫面](screenshots/team-spaces-v1.jpg)
