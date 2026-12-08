# FileBrowser 團隊共享平台改造計畫

狀態：原始設計提案；第一版實作進度與限制請見 `team-spaces-v1.md`。基準：本機 FileBrowser Quantum fork，commit `1672af6a6ffc0ee59601e46e74e019f13e78365e`。規劃日期：2026-12-08。

## 1. 建議方向

保留 Go、Vue、SQLite、本機檔案系統、既有索引／預覽／串流／分塊上傳，新增「空間、歸屬與內部分享」模型。介面以 My Files、Team Space 為兩個主要分區，讓使用者不必理解 source、scope 或 ACL 才能分享。

已確認需求：**僅依群組隔離 Team Space，使用者可被指派多個群組，不設全員共用區。** 建議第一版每個啟用團隊空間的群組對應一個 Team Space。所有資料與必要服務留在本機，不引入雲端資料庫、物件儲存或外部身份服務依賴。可繼續使用既有登入方式。

核心區別：

- **My Files**：檔案屬於個人，預設僅本人可用；主動分享給帳號或群組後，對方才取得權限。
- **Team Space**：檔案屬於空間，僅對應群組成員可進入，再依角色決定操作；上傳者離職或移出群組，不影響團隊資料的歸屬。加入多群組不會使群組彼此取得權限。
- **Shared with me**：顯示別人分享給我的原始項目，是存取入口，不是複製檔，也不代表我擁有它。
- **連結分享**：保留既有功能，但成為獨立、可關閉的選項；不作為部門協作的必要步驟。

## 2. 現有架構可重用與缺口

| 目前能力與程式位置 | 規劃處理 |
| --- | --- |
| `backend/internal/database/users/users.go`：穩定 user ID、BackendScopes、每個來源的檔案權限 | 保留帳號與操作能力；新增 workspace context，不能只把現有 Files 換名稱 |
| `backend/pkg/settings/user_scopes.go`：createUserDir 依帳號建立個人 scope | 可作遷移入口；新個人空間採固定 user ID，帳號更名不搬家 |
| `backend/internal/database/access/`：來源／路徑 allow、deny、群組規則 | 保留既有資料與防護；新空間模式透過單一授權服務整合，避免多套規則分別放行 |
| `backend/internal/database/sqldb/groups.go`：以群組名稱與 username 清單儲存 | 以相容遷移補上不可變 group ID、user ID membership；不拿名稱當新授權主鍵 |
| `backend/internal/database/share/`、`backend/internal/web/middleware.go`：分享 hash、AllowedUsernames、操作限制 | 保留舊連結；另建內部帳號／群組授權及收件清單，不把所有內部分享轉成公開 link |
| `frontend/src/components/sidebar/General.vue`、`Links.vue`：帳號卡、來源／工具、自訂連結、目錄樹 | 加入固定空間導覽；自訂連結不能覆蓋空間與權限規則 |
| SQLite 持久層、既有 quota/activity、upload_session/upload_validate | 擴充空間關聯與稽核；保留分塊傳輸路徑並補上逐次授權 |

現有「可開啟某個 source」與「在某個 source 可操作哪些項目」不是完整的團隊角色模型。最重要的工作是把同一份有效權限用在每個檔案入口，而非僅隱藏側欄。

## 3. 圖片中側欄的建議改法

保留現在上方帳號卡與下方導覽卡的整體形狀、深淺色風格。重點改動集中在現在的 Files／Tools 區域。

| 區域 | 內容與互動 |
| --- | --- |
| 帳號卡 | 保留帳號、設定、登出；主題／單擊／固定側欄可收在偏好設定，避免搶走空間導覽的注意力 |
| 新增按鈕 | 顯示「新增」與目前目的地；在 My Files 上傳屬於自己，在團隊上傳屬於該空間。唯讀位置不提供上傳 |
| My Files | 點主項目即回個人根目錄；下面提供 Shared with me、Shared by me，明確標示後兩者是分享清單 |
| Team Space | 固定分區，列出所屬群組的空間，例如 FDE 團隊、GB300 專案；可收合，點空間直接開檔案列表 |
| 空間狀態 | 用個人／團隊圖示與名稱辨識；內容區顯示空間名稱、目前角色與「誰可以存取」入口 |
| 容量列 | 顯示目前空間的已用量／配額；未設配額則只顯示已用量。整顆磁碟剩餘量放管理介面，不把 279.6 GB 當成每個人的配額 |
| Tools／進階來源 | 放次要位置或收合區；底層 source 設定主要由管理員使用 |
| 原本目錄樹切換 | 保留，但只影響目前空間內的樹狀瀏覽，不讓 My Files／Team Space 分區消失 |

側欄只呈現可進入的空間；空間清單為空時，顯示「尚未加入團隊空間」。手機仍沿用抽屜導覽，主畫面標題保留空間名稱。長名稱、省略提示、鍵盤操作與深淺色都納入驗收。

## 4. 常見操作應該有多簡單

### 分享個人檔案給已註冊同事

選檔案 → 分享 → 搜尋帳號或群組 → 選「可檢視／可編輯」→ 儲存。

預設「可檢視」、不允許再次分享。對方登入後在 Shared with me 找到同一份檔案；不需要複製 URL、調 source 或輸入主機路徑。可複製的站內深層連結仍需登入與授權。

「誰可以存取」區分直接授權與從上層／群組繼承，顯示授權來源。移除一筆直接授權後，如果對方仍透過群組可用，必須明確說明，不能顯示成已完全撤權。

### 群組內日常交換

進入 Team Space／FDE 團隊 → 上傳。FDE 群組成員依角色立即可用，不需每個檔案再設定共享。只加入 EE 群組的同事看不到它。

群組成員由 System Admin 明確指派，不因帳號註冊而自動加入任何團隊。使用者可同時加入 FDE、GB300 等群組，側欄分別顯示兩個空間；對 FDE 是 Editor、對 GB300 是 Viewer 也能成立。

### 個人資料移交團隊

My Files 的「移至 Team Space」須選目標並預覽：新歸屬、可存取對象、配額與原分享的處理。完成後由團隊持有；第一版撤銷原個人分享與舊連結，避免帶入不相容授權。「複製至」保留個人原件、建立團隊新件，兩者不自動同步。

團隊資料移往另一群組或個人空間屬於匯出／重新分發。第一版不因使用者同屬兩群組而自動允許，須來源空間管理權、管理員開啟匯出政策及目的地寫入權，並預覽新的接收群組。這是應用操作政策，不是防止有下載權的人在本機另存或重新上傳的 DLP 保證。

## 5. 群組、空間與角色

群組描述「哪些人」，空間描述「哪批資料」，角色描述「能做什麼」。第一版採 `User ↔ Group` 多對多、`Group ↔ Team Space` 一對一（可不啟用空間）。角色只在該空間生效，不要建立大量 reader/editor 群組來繞過資料模型。

建議群組空間設定一個預設角色（協作用途預設 Editor，可由管理員改為 Viewer），再針對既有群組成員設定角色覆寫。移出群組即失去該空間存取權，留下的角色紀錄不能單獨重新授權。

第一版使用三個空間角色：

| 能力 | Viewer | Editor | Space Manager |
| --- | --- | --- | --- |
| 瀏覽、預覽、下載 | 可 | 可 | 可 |
| 上傳、新增資料夾、修改內容、重新命名 | 不可 | 可 | 可 |
| 空間內移動、移至回收筒 | 不可 | 可 | 可 |
| 調整既有群組成員在本空間的角色 | 不可 | 不可 | 可；管理員指定 Space Manager |
| 新增／移除群組成員 | 不可 | 不可 | 第一版由 System Admin 負責 |
| 站內連結 | 可複製，但不增加接收者權限 | 同左 | 同左；仍須群組資格 |
| 設定容量、刪除整個空間、永久清除 | 不可 | 不可 | 第一版由 System Admin 負責 |

補充規則：

- 個人空間本人為 Owner；個人項目分享只給 Viewer／Editor，不給空間管理權。
- 第一版內部分享接收者不能再次分享。Team Space 預設僅空間成員可存取，暫不支援大量子資料夾例外 ACL；需要限制對象時，建立另一個專案空間。
- Team Space 第一版不允許匿名連結，也不允許個別分享繞過群組資格；其他群組要加入專案協作，先由管理員將指定帳號加入該專案群組。My Files 的指定帳號／群組分享則是獨立的個人授權，不會連帶開放團隊資料。
- 「可以上傳但不能修改／刪除他人檔案」若有收件需求，可第二版加 Contributor 或獨立收件匣，不塞進第一版角色選單。
- 群組或帳號停用／移除後，後續請求及上傳完成提交應重新判定；失效快取、WebDAV token、分享入口不能繼續授權。已下載到本機的副本無法收回。
- Manager 離開時先移交或由系統管理員接管；團隊檔案不跟帳號刪除。個人帳號刪除預設封存，另行執行保留／移交政策。
- System Admin 的應用層管理權要明確揭露並記錄存取；「私人」指其他一般使用者預設不可見，不代表主機管理員無法讀取磁碟。不宣稱端對端加密。

## 6. 單一授權規則

新增 `Authorize(subject, workspace, resource, action)`；身份包含 user ID、群組、token 限制與授權版本。

對 Team Space，先檢查對應 group membership，再取得該使用者的角色覆寫或空間預設角色；資格不符立即拒絕。對 My Files，以本人擁有權或有效內部分享取得權限。最後與帳號狀態、來源操作上限、空間政策、token scope 取交集。既有明確 deny 與路徑安全限制優先，未配置一律拒絕。不同空間角色不能合併成全域權限。個人分享同時來自多筆直接／群組授權時，合併仍有效的允許權限，並顯示各授權來源。

分享個人項目時，收件人取得的是該項目及核准子樹的有限存取上下文，不把原擁有者的整個 home/source 加進收件人 scope。不得回傳分享項目以外的父目錄、兄弟目錄或搜尋結果。

下列入口必須全部經過同一判定：列表、搜尋、縮圖、預覽、串流／Range、下載／壓縮、上傳各 chunk 與最終提交、rename/move/copy/delete、分享／舊連結、WebDAV、API token、Office callback（若啟用）、即時事件與背景工作。衍生快取仍須先驗權；下載或非同步工作應限制授權期限。

路徑檢查涵蓋 lexical path、實際 symlink target、父目錄與跨空間移動；不能用 OS symlink 把別人的目錄接到 My Files 當成共享功能。

## 7. 資料模型與實體儲存

不更換資料庫。新增概念表，實際 schema 在實作前再依既有 migration 規則細化：

| 模型 | 用途 |
| --- | --- |
| workspaces | 不可變 ID、personal/team、owner user 或唯一 owner group、來源根映射、名稱、狀態、預設角色、配額、政策版本 |
| groups / group_members | 為既有群組增補穩定 ID、user ID 成員關係；保留名稱相容層 |
| workspace_member_roles | workspace + user ID + role 覆寫，含設定者與時間；只有 owner group 的有效成員可取得權限 |
| resource_refs | 被分享資源的穩定 ID、workspace、相對路徑、世代、刪除狀態；不能直接用可重建搜尋索引的 row ID |
| internal_grants | 資源 + 接收 user/group + Viewer/Editor + 授權者 + 有效期／撤銷紀錄 |
| activity / trash metadata | 擴充既有活動紀錄；回收項目保存原空間、原位置、刪除者、保留期限與復原狀態 |

新空間的建議實體目錄：

| 主機路徑 | 內容 |
| --- | --- |
| `/data/filebrowser/files/personal/<user-id>/` | 個人原始檔案 |
| `/data/filebrowser/files/teams/<workspace-id>/` | 團隊原始檔案 |
| `/data/filebrowser/state/` | 既有 SQLite 與新增權限 metadata |
| `/data/filebrowser/trash/<workspace-id>/` | 未永久清除的刪除內容，不作一般 source 曝露 |
| `/data/filebrowser/cache/`、`tmp/` | 保留預覽快取與上傳暫存 |

檔案仍是一般檔案，SQLite 保存管理資訊；space 名稱、帳號名稱改動不改實體目錄。容量計入實際擁有空間；分享引用不重複計量，複製另計，上傳預留與回收筒政策須計入容量管理。SQLite 備份應採一致性方式，不只複製正在寫入的主檔。

權限與檔案移動需要一致性處理：站內 rename/move 同步更新 resource refs；以操作 journal 與復原流程處理 filesystem／SQLite 無法單一交易提交的中斷。刪除後重建同名檔案取得新身分，不能繼承舊分享。外部直接搬檔先由 watcher 偵測；無法證明是同一資源時使相關授權失效並提示修復，不依路徑或 inode 猜測重新授權。第一版不承諾任意外部搬檔後仍能保留分享。

## 8. 漸進導入與相容性

1. 以 `teamSpaces` 功能開關及測試資料先上線；不直接改現有 Files 的公開範圍。
2. 先盤點現有 source、scopes、群組、資料夾、連結與配額；產生遷移預覽，無法判定歸屬的資料暫留 Legacy Files。
3. 管理員明確指定哪些資料轉成哪個群組的空間、哪些屬於個人；不得自動把現有 Files 根目錄全部開給所有人。
4. 可先把某個既有獨立目錄註冊成空間，避免為了符合新建議路徑而大量搬檔；禁止重疊／巢狀空間根造成繞過隔離。
5. 遷移前保存資料庫、設定與檔案備份／快照；遷移有 dry-run、操作清單及可重跑標記。
6. Legacy Files 的舊分享暫保留既有語意並可稽核；資料轉入 Team Space 時，舊 hash 路徑也必須受群組資格限制，或明確撤銷舊分享。不能保留繞過群組隔離的匿名入口。
7. 灰度期間保留舊導覽入口給管理員。回復舊程式不能只降版資料庫；若已有新資料，先停寫並依備份／journal 恢復，不刪除使用者新增檔案。

## 9. 分階段實作與完成條件

| 階段 | 交付 | 完成條件 |
| --- | --- | --- |
| P0 設計確認 | 本計畫、側欄互動草圖、角色與案例確認 | 群組隔離與多群組成員已確認；其餘採本文件建議預設待整體 review |
| P1 空間基礎 | workspaces/member roles、穩定群組識別、多群組指派、統一授權、My Files／Team Space 導覽、三種角色、基本活動紀錄與回收復原 | 三個一般帳號＋管理員能驗證個人隔離、群組隔離、多空間不同角色與停權撤權；所有既有存取入口納入檢查 |
| P2 內部分享 | 個人檔案／資料夾分享到帳號／群組、Shared with/by me、存取詳情、撤銷、resource refs | 不傳連結也能找到；搜尋不洩漏；站內改名不斷分享；同名重建不繼承授權 |
| P3 團隊完整試用版 | 跨空間移交、配額與上傳預留、遷移工具、離職移交與完整稽核 | 現有資料可預覽遷移；大檔分塊上傳、撤權、備份復原、資料一致性測試通過 |
| P4 視實際需求擴充 | Contributor、受限子資料夾、選配通知、版本歷史、進階 SSO 群組同步 | 維持簡單預設，進階能力不成為一般分享的必要步驟 |

**建議第一個可完整試用的里程碑是 P1–P3。** 只有 P1 的側欄與團隊目錄不足以滿足「分享給指定帳號」；不會把改 UI 當成全部完成。

## 10. 驗收案例

- Alice 私人檔案：Bob 透過 URL、搜尋、縮圖、舊 API、WebDAV 都不能取得。
- Alice 分享單一資料夾給 Bob：Bob 在 Shared with me 看到它，無法返回 Alice 的其他資料夾。
- Viewer 可讀不可寫；Editor 只能在核准範圍操作；Manager 無法修改別的空間或把自己的權限提升成 System Admin。
- Alice 僅在 FDE、Bob 僅在 GB300、Casey 同時在兩群組：Alice/Bob 互相看不到對方空間，Casey 看到兩個但不能讓它們相互取得權限。
- FDE 成員上傳後同群組成員立即看到；移出 FDE 後其 Team Space 的所有後續入口拒絕，保留的 GB300 membership 不受影響；角色覆寫與舊分享連結不能繞過撤權。
- 有效權限變更時快取失效；chunk upload 每次與完成時重查，撤權後不能靠既有 upload ID 繼續提交。
- 上傳到 My Files／Team Space 不走錯目標；多個同名檔案衝突可選保留兩份或明確替換，避免悄悄覆蓋。
- 同一檔案多人編輯至少有 revision/ETag 衝突檢查；不宣稱已支援多人即時共編。
- 刪除可還原；非管理員不能永久清除；恢復時重新驗證目的地與權限。
- 跨空間移動中斷可重試／復原；quota reservation 不洩漏，索引可重建但分享身分不能被重用。
- 多 GB、經反向代理／實際 tunnel 的 chunk upload、續傳、取消、下載與 quota 實測。保留原傳輸機制不等於已保證繞過外部服務限制。
- 正常與窄螢幕、深淺色、鍵盤操作；不以顏色作為私人／團隊的唯一區別。

## 11. 參考產品與取捨

- Filex：參考 My files、Shared with me、可直接進入的儲存導覽與帳號／群組授權；不導入完整多協定、多租戶或 app 生態。
  - https://docs.filex.sh/
- Nextcloud Team Folders：參考集中管理的團隊資料、群組角色與獨立配額；第一版不直接搬入複雜的逐層 allow/deny 介面。
  - https://github.com/nextcloud/groupfolders/blob/master/README.md
- OneDrive／SharePoint shared libraries：參考個人檔案與團隊文件庫的歸屬分離、會員自動取得團隊入口，以及複製／移動的區別。
  - https://support.microsoft.com/en-au/onedrive/create-a-new-shared-library-from-onedrive-for-work-or-school

這些是產品設計參考，不代表引用其程式碼，也不代表本計畫包含其所有功能。

## 12. 開發與部署邊界

本計畫應在 `filebrowser` fork 實作。Deploy Monitor 繼續負責建置與啟停，不承擔檔案應用的使用者或共享權限。

目前 `compose.local.yaml`／Deploy Monitor 的 UI Defined Compose 使用固定遠端 Git commit；未提交的本地程式碼不會自動進入映像。正式實作後必須明確更新建置來源／固定版本，再以獨立測試資料驗證，才能切換現有 `/data/filebrowser`。本輪只新增規劃文件，不修改執行設定、資料庫或檔案權限。
