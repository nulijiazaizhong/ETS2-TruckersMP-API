# ETS2 TruckersMP API

基于 Gin、PostgreSQL、Redis 和标准库 `net/http` 的 TruckersMP 数据服务，可独立构建和部署。

## 目录

```text
cmd/server/                 进程入口、依赖装配、优雅停机
internal/api/handlers/      请求校验与统一响应
internal/api/middleware/    请求日志、限流、鉴权、恢复、CORS
internal/api/router/        /api/v1 路由
internal/clients/           TruckersMP、地图、Steam 和翻译客户端
internal/services/          业务处理、缓存策略、增量同步、调度
internal/repositories/      PostgreSQL 读写
internal/models/            统一领域模型
internal/cache/             Redis JSON 缓存
internal/config/            YAML + 环境变量配置
migrations/                 PostgreSQL 表结构和初始地图数据
docs/openapi.yaml           OpenAPI 3.1 文档
```

## 启动

要求 Go 1.26+（仅源码构建）或 Docker Compose v2。

```bash
cp .env.example .env
# 修改两个 please-change-me 密码
docker compose up -d --build
```

服务地址为 `http://localhost:9100`，文档为 `http://localhost:9100/docs`，原始规范为 `http://localhost:9100/docs/openapi.yaml`。

本地开发需自备 PostgreSQL 和 Redis，空库按文件名顺序执行 `migrations/` 下的 SQL。已有数据库升级 VTC 功能时，先执行 `migrations/009_vtc_profile.sql`，再启动新版服务。该迁移为 `game_vtc` 新增 `profile` 列，旧记录在首次查询时补全资料。

```bash
go run ./cmd/server
```

正式服务入口为 `./cmd/server`。构建并运行测试：

```bash
go build ./cmd/server
go test ./...
```

`config.yaml` 提供默认配置，环境变量优先。常用变量包括 `PORT`、`DB_HOST`、`DB_PORT`、`DB_USER`、`DB_PASSWORD`、`DB_NAME`、`REDIS_ADDR`、`REDIS_PASSWORD`、`LOG_LEVEL`、`SYNC_ENABLED`、`RATE_LIMIT_ENABLED`、`RATE_LIMIT_RPM`、`HTTP_RPM`、`AI_API_KEY`、`BAIDU_TRANSLATE_APP_ID`、`BAIDU_TRANSLATE_KEY`、`NEWS_BLOG_BASE_URL`、`NEWS_GITHUB_REPOSITORY`、`NEWS_GITHUB_TOKEN` 和 `NEWS_R2_*`。

设置 `API_KEY` 后，`/api/v1/` 接口需携带 `X-API-Key` 或 `Authorization: Bearer <key>`；健康检查和文档保持公开。

## Index-Translate 翻译

Compose 会同时构建并启动 `index-translate-proxy`，API 固定通过 `http://index-translate-proxy:8080/v1` 调用 `Index-Translate-35B-A3B`。代理源码位于 `index-translate-proxy/`，基于 [bili-translate-proxy](https://github.com/zzhzhouzhou/bili-translate-proxy) 使用 Go 标准库重写，无需 Python 运行时。

代理不发布宿主机端口，只与 API 共享 `translation` 内部网络；另一个 `translation-egress` 网络仅供代理访问 B 站上游。即使代理不校验 API Key，其他宿主机应用和其他 Compose 服务也不能通过端口或默认网络调用它。翻译文本会发送到 B 站公开接口，请勿提交涉密内容。

```bash
curl --get --data-urlencode "text=Dangerous driving" \
  "http://127.0.0.1:9100/api/v1/other/translation"
```

翻译代理仅作为 Compose 服务运行，不提供本机安装、开机启动或交互式配置，也不需要额外启动本机翻译中转程序。Index-Translate 失败时仍可使用 `BAIDU_TRANSLATE_APP_ID` 和 `BAIDU_TRANSLATE_KEY` 配置百度翻译降级。

## API

所有业务接口使用 `/api/v1` 前缀，响应统一为 `{ "code": 200, "msg": "操作成功", "data": ... }`。

| 方法与路径 | 功能 |
| --- | --- |
| `GET /player/info?tmpId=` / `GET /player/info?steamId=` | 按 TMP ID 或 SteamID64 查询玩家信息，30 分钟数据库新鲜度 + Redis 缓存 |
| `GET /player/banList?tmpId=` | 玩家公开封禁列表 |
| `GET /player/mileage?tmpIdList=1,2` | 批量里程 |
| `GET /statistics/mileageRankingList?rankingType=1` | 总里程/今日里程排行 |
| `GET /server/list` | 服务器与近 24 小时人数历史 |
| `GET /server/info?serverId=` | 单个服务器 |
| `GET /server/time` | TruckersMP 游戏内服务器时间 |
| `GET /vtc/list` | 最新、精选、封面精选车队 |
| `GET /vtc/info?vtcId=` | 车队资料，可组合新闻、角色、成员、活动和合作伙伴 |
| `GET /vtc/memberAll?vtcId=` | 直接返回成员数组，与车队详情的 `members` 共用缓存 |
| `GET /events` | 精选、今日、正在进行和即将开始的活动 |
| `GET /events/{id}` | 活动详情与报名名单 |
| `GET /events/{id}/slots` | 活动车位及申请车队 |
| `GET /events/user/{id}` | 指定用户创建的活动 |
| `GET /map/playerList` | 在线地图玩家，支持名称、ID、服务器和坐标过滤 |
| `GET /map/online?playerID=` | Trucky 实时在线状态、位置、服务器详情与地点解析 |
| `GET /map/marker?mapType=1` | 地图标点 |
| `GET /map/playerHistory` | 玩家历史轨迹 |
| `GET /dlc/list` | Steam DLC |
| `GET /other/tmpVersion` | TruckersMP 版本 |
| `GET /other/translation?text=` | Index-Translate 优先、百度降级的翻译 |
| `GET /news/list?source=scs&limit=10` | SCS Software、TruckersMP 资讯；返回整理后的正文、封面、博客文章与海报地址 |
| `GET /health` | 进程存活 |
| `GET /ready` | PostgreSQL 与 Redis 就绪检查 |

完整参数和模型见 OpenAPI 文档。

## VTC 组合查询

三个入口覆盖 [TruckersMP Virtual Trucking Companies](https://docs.truckersmp.com/web-api/) 的 12 项查询。`/vtc/list` 返回 `recent`、`featured`、`featuredCover` 三组摘要。取其中的 `vtcId` 调用 `/vtc/info`，默认返回车队资料，包括招募状态、语言、游戏、DLC、规则及社交链接。

```bash
curl "http://127.0.0.1:9100/api/v1/vtc/info?vtcId=87113&include=all"
curl "http://127.0.0.1:9100/api/v1/vtc/info?vtcId=87113&include=news,events&newsId=67877&eventId=34889"
```

`include` 接受逗号分隔的列表名，`all` 选取下表六类列表。详情参数可独立使用或同时传入，响应字段与车队资料同级。所有 ID 均为正整数。

| `include` 选项 | 列表内容 | 详情参数 → 响应字段 |
| --- | --- | --- |
| `news` | 新闻摘要 | `newsId` → `article`，含 Markdown 正文 |
| `roles` | 角色 | `roleId` → `role` |
| `members` | 成员 | `memberId` → `member`，取成员记录的 `memberId`，`tmpId` 为玩家 ID |
| `events` | 主办活动 | `eventId` → `event`，含报名详情 |
| `attending` | 参加的活动 | — |
| `partners` | 合作关系及 `pendingRequestsCount` | — |

各项独立缓存，默认车队资料 24 小时、活动 1 分钟、其他数据 10 分钟。已选列表无记录时返回 `[]`。参数错误返回 HTTP 400。任一所选项查询失败时 `data` 为 `null`，车队或指定资源不存在返回业务码 `10002`，上游查询失败且无可用数据返回 `500`，两者均使用 HTTP 200。

## 官方资讯

`/api/v1/news/list` 支持 `source=scs|truckersmp` 和 `limit=1..100`，从数据库按发布时间倒序读取。后台同步 SCS 的 Blogger JSON 和 TruckersMP 的博客 RSS，可通过 `HTTPS_PROXY` 配置代理。

SCS 的 `image` 优先采用原始宽度至少 1280 像素、宽高比在 1.6 到 2.0 之间且最接近 16:9 的配图。原图链接优先于预览图。缺少合适的横图时，依次回退到第一张可用的 Blogger 原图、正文预览图和订阅缩略图。

SCS 正文中带有 Blogger 原图链接的配图使用 `img[src]` 懒加载最长边约 960 像素的预览图，`a[href]` 指向点击放大时使用的原图。较小的原图直接复用。启用 R2 后两种尺寸分别转存，历史文章从已存 HTML 的原图链接分批回填，预览图转存失败时保留旧图。已完成的图片会跳过，失败的地址在冷却后重试。默认拉取最近 62 篇 SCS 文章，以覆盖博客现有文章。

**已有数据库升级前需执行 `migrations/010_news_cover.sql`**。下次 SCS 同步成功后自动回填历史封面，订阅范围外的文章按已存正文中的 Blogger 链接估计图片尺寸。启用 R2 时，转存失败会保留旧封面并在后续同步中重试。回填不会触发博客建文。

```bash
docker compose exec -T postgres sh -c 'psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"' < migrations/010_news_cover.sql
```

`NEWS_BLOG_BASE_URL` 用于生成 `articleUrl` 和 `shareUrl`，必须显式设置，没有默认地址。未设置或留空时，这两个字段返回空字符串，且不会触发 GitHub 工作流；资讯查询与缓存不受影响。配置后，Astro_Momo 仓库的工作流可调用此接口自动创建文章，并通过 `/other/translation` 将标题、摘要和正文翻译成中文；因此同步资讯前必须启用 Index-Translate 或百度翻译。博客构建时生成中文分享海报。默认翻译提示词会保留数字与字母占位符；自定义 `ai.prompt` 时也应保留这一要求。接口会移除脚本、事件属性及非 HTTP(S) 链接，将安全的 YouTube iframe 转换为普通链接并移除其他 iframe，响应正文仍为 HTML；Astro_Momo 同步写文时再转换为 Markdown 及 YouTube、Steam 卡片，避免把不可信 Feed 内容直接发布到博客。

同时设置 `NEWS_BLOG_BASE_URL` 和 `NEWS_GITHUB_TOKEN` 后，接口发现新文章会通过 `repository_dispatch` 主动触发 Astro_Momo 的 `Sync official news` 工作流，不再只依赖 GitHub 定时调度；定时任务仍保留为兜底。`NEWS_GITHUB_REPOSITORY` 默认是 `nulijiazaizhong/Astro_Momo`。Token 只需该仓库的 Contents 读写权限，且只保存在 API 服务端。首次启用也会触发一次同步，用于补齐启用前已发现但博客尚未发布的文章，之后只通知新增文章；通知失败会记录日志并在下次 RSS 刷新时重试，不影响 `/news/list` 返回。

配置 `NEWS_R2_ACCOUNT_ID`、`NEWS_R2_ACCESS_KEY_ID`、`NEWS_R2_SECRET_ACCESS_KEY`、`NEWS_R2_BUCKET` 和 `NEWS_R2_PUBLIC_BASE_URL` 后，接口会把封面和正文中的所有图片转存到 Cloudflare R2，再返回自己的公开图片地址。R2 API Token 只需目标 Bucket 的对象写入权限；Bucket 需绑定公开自定义域名或启用 `r2.dev` 公开访问，并将对应地址填入 `NEWS_R2_PUBLIC_BASE_URL`。

可选的 `NEWS_R2_CDN_BASE_URL` 用于给 Astro_Momo 返回 CDN 图片地址，配置后优先于 `NEWS_R2_PUBLIC_BASE_URL`，留空则回退到后者；上传始终使用 R2 S3 端点，不经过 CDN。`NEWS_R2_FOLDER` 用于区分同一 Bucket 中的内容，支持 `astro-momo/news` 等多级目录，默认为 `news`，对象路径为 `<folder>/<图片内容哈希>.<扩展名>`。CDN 和 R2 公开域名都应指向 Bucket 根目录，存储目录会由接口自动追加。

`NEWS_R2_MIRROR_TIMEOUT` 默认为 `5m`。每个来源的新文章、历史封面和正文回填分别限时，单批到时后在下次同步继续。大批历史图片可能需要多轮同步。每个来源的订阅抓取单独限时 20 秒。

对象按图片内容哈希命名并去重，下载的临时文件在上传结束后立即删除。新文章的图片转存失败时会暂时保留源站 URL，后台定期重试。五项必需配置必须同时填写，全部留空则关闭转存。

## 同步与可靠性

- 外部请求按目标主机限流，并有总超时、指数退避重试及 429/5xx 处理。
- 玩家与 VTC 仅在数据过期时更新；上游故障时可返回数据库中的旧数据。
- 服务器、地图和 DLC 使用 `UPSERT` 增量更新；地图快照同步会计算增量里程并保存轨迹。
- DLC 每小时检查一次，但仅重新拉取超过 24 小时未更新的条目；价格继续使用 Steam `appdetails.price_overview`。
- DLC 分类优先使用 `dlc_categories.yaml`，未配置的条目保留数据库分类；修改 YAML 后需重新构建并启动容器。
- 每日重置今日里程，并清理 30 天前的地图与服务器历史。
- `officialETS2GameVersion` 与 `officialATSGameVersion` 通过 DepotDownloader + ExifTool 更新；同步失败时保留数据库旧值。

## DLC 人工分类

`dlc_categories.yaml` 维护接口使用的 DLC 分类。`appId` 不可重复，`type` 取值为：0 玩法、1 地图、2 货物、3 挂车、4 改装/内饰、5 涂装、6 免费。`name` 仅用于开发者识别，不覆盖 Steam 同步名称。

修改后重新构建并启动 API 容器：

```bash
docker compose up -d --build api
```

YAML 未配置的新 DLC 保留数据库分类；新同步的免费 DLC 默认归入 6。价格、名称、描述和图片仍从 Steam 获取。

## Steam 游戏版本同步

`GET /api/v1/other/tmpVersion` 返回 TruckersMP 版本及两款 SCS 游戏的 Steam EXE 产品版本：

```json
{
  "tmpVersion": "0.7.13.2",
  "supportETS2GameVersion": "1.62.3.3s",
  "supportATSGameVersion": "1.62.2.2s",
  "officialETS2GameVersion": "1.62.3.3s",
  "officialATSGameVersion": "1.62.2.2s"
}
```

公开 Steam Web API 无法直接取得 `ProductVersion`，因此使用以下链路：

1. DepotDownloader 按 AppID、DepotID 和 `file_rules` 只下载游戏主程序。
2. ExifTool 读取 EXE 的 `ProductVersion`。
3. 追加 `version_suffix` 后写入 `game_tmp_version`。
4. 每个游戏下载完成后立即删除临时目录。

### 前置条件

- DepotDownloader 3.4.0+，Linux x64 自包含版本。
- ExifTool。
- 同时拥有 ETS2 和 ATS 的 Steam 账号。
- 账号密码只通过环境变量传入，不要写入 `config.yaml` 或提交到 Git。
- 账号启用 Steam Guard 时，首次运行可能需要交互式确认；服务器建议先在安全环境中完成一次登录并保存登录令牌。

Docker 镜像已内置 DepotDownloader 和 ExifTool，路径为：

```text
/opt/depot-downloader/DepotDownloader
/usr/bin/exiftool
```

### 游戏参数

| 游戏 | key | AppID | DepotID | EXE |
| --- | --- | ---: | ---: | --- |
| Euro Truck Simulator 2 | `ets2` | 227300 | 227302 | `bin/win_x64/eurotrucks2.exe` |
| American Truck Simulator | `ats` | 270880 | 270882 | `bin/win_x64/amtrucks.exe` |

完整 manifest 相对路径已实测通过后，`config.yaml` 精简为正则文件规则：

```yaml
depot_downloader:
  enabled: true
  timeout: 2m
  work_dir: /var/lib/tmp-api-steam-version
  path: /opt/depot-downloader
  execute: DepotDownloader
  exiftool: /usr/bin/exiftool
  games:
    - key: ets2
      app_id: 227300
      depot_id: 227302
      executable: bin/win_x64/eurotrucks2.exe
      file_rules:
        - "regex:(^|/)eurotrucks2\\.exe$"
      version_suffix: s
    - key: ats
      app_id: 270880
      depot_id: 270882
      executable: bin/win_x64/amtrucks.exe
      file_rules:
        - "regex:(^|/)amtrucks\\.exe$"
      version_suffix: s
```

如果 DepotDownloader 找不到文件，排障时可暂时把 `file_rules` 改回完整 manifest 相对路径：

```yaml
file_rules:
  - bin/win_x64/eurotrucks2.exe
```

### 启用

`.env` 配置：

```bash
DEPOT_DOWNLOADER_ENABLED=true
DEPOT_DOWNLOADER_STEAM_USERNAME=your-account
DEPOT_DOWNLOADER_STEAM_PASSWORD=your-password
```

已有数据库执行迁移：

```bash
docker compose exec -T postgres psql -U tmpapi -d tmpapi \
  < migrations/006_official_ats_game_version.sql
```

重建并启动：

```bash
docker compose up -d --build api
```

### 首次 Steam Guard 登录

后台同步无法自动输入邮件验证码。首次部署或令牌失效时，需要在本机终端交互执行一次：

```bash
docker compose exec -it api sh -lc '
  cd /var/lib/tmp-api-steam-version
  printf "bin/win_x64/eurotrucks2.exe\n" > /tmp/file-ets2.txt
  /opt/depot-downloader/DepotDownloader \
    -app 227300 -depot 227302 -filelist /tmp/file-ets2.txt \
    -dir /tmp/ets2-bootstrap \
    -remember-password \
    -username "$DEPOT_DOWNLOADER_STEAM_USERNAME" \
    -password "$DEPOT_DOWNLOADER_STEAM_PASSWORD"
'
```

按提示输入 Steam Guard 邮件验证码；也可改用 DepotDownloader 的 `-qr` 参数扫码登录。容器的 `HOME` 指向 `steam-version-data` 卷，DepotDownloader 的 `.local/share/IsolatedStorage` 登录令牌会随卷保留，后续 ETS2、ATS 定时同步会复用该登录状态。临时下载目录仍按游戏自动删除。

验证：

```bash
curl "http://127.0.0.1:9100/api/v1/other/tmpVersion"
```

关闭 `DEPOT_DOWNLOADER_ENABLED=false` 后，版本同步仍会更新 TruckersMP 字段，但两个 Steam 版本字段保留数据库已有值。

### 手工验证命令

```bash
DepotDownloader -app 227300 -depot 227302 \
  -filelist file-ets2.txt -dir /tmp/ets2-version \
  -remember-password -username "$DEPOT_DOWNLOADER_STEAM_USERNAME" \
  -password "$DEPOT_DOWNLOADER_STEAM_PASSWORD"

exiftool -ProductVersion \
  /tmp/ets2-version/depots/227302/*/bin/win_x64/eurotrucks2.exe -S3

DepotDownloader -app 270880 -depot 270882 \
  -filelist file-ats.txt -dir /tmp/ats-version \
  -remember-password -username "$DEPOT_DOWNLOADER_STEAM_USERNAME" \
  -password "$DEPOT_DOWNLOADER_STEAM_PASSWORD"

exiftool -ProductVersion \
  /tmp/ats-version/depots/270882/*/bin/win_x64/amtrucks.exe -S3
```

`file-ets2.txt` 内容：

```text
bin/win_x64/eurotrucks2.exe
```

`file-ats.txt` 内容：

```text
bin/win_x64/amtrucks.exe
```

### 磁盘与复用

- 完整下载 ETS2/ATS 通常需要 25 GB 以上空间，本功能不会下载完整游戏。
- 两个 Windows 主程序 Depot 约各 60 MiB；使用 `file_rules` 后只下载 EXE，实际占用通常为几 MB。
- 建议为工具、运行时和临时目录预留 200～500 MB。
- 每个游戏处理完成后会删除 `work_dir/<key>`，两个游戏串行执行，峰值磁盘不会叠加。
- 其他项目复用时修改 `games` 中的 `key`、`app_id`、`depot_id`、`executable` 和 `file_rules` 即可；字段名称、数据库迁移和 ExifTool 参数无需修改。
- 如果 DepotDownloader 报告找不到文件，先保留完整路径规则，查看 manifest 下载出来的实际目录；确认后再改成 `regex:` 规则。

迁移仅在 PostgreSQL 数据卷首次初始化时自动执行。已有 Java 版数据库可手动执行 `001_schema.sql` 补齐自增默认值；不要重复执行 `002_data.sql`，以免地图主键冲突。已有版本表需执行 `005_tmp_version_ats.sql` 增加美卡版本字段。
