# OtakuMaster 云端服务运行与验收

此文档对应 [API 契约](superpowers/specs/2026-12-27-otakumaster-api.md) 与 [项目计划](superpowers/specs/2026-12-27-otakumaster-cloud-design.md)。Go 进程提供 API、管理页面和 SQLite 存储。管理页使用 Go embed 打包，生产环境无需 Node.js。Android App 的接入是后续独立阶段。

## 1. 仅在本机试用

使用 Go 1.25.5 或更高兼容版本。依赖已在 vendor 中。下面的 PowerShell 示例从仓库根目录执行，使用随机的独立数据目录。程序按现有逻辑监听指定端口的所有网卡，只在可信的隔离开发环境运行。公网请使用第 4 节的 TLS 代理。

```powershell
$testRoot = Join-Path $env:TEMP ("otaku-test-" + [guid]::NewGuid())
$env:DATA_DIR = $testRoot
$env:APK_DIR = Join-Path $testRoot "apks"
$env:VERSION_DATA_DIR = Join-Path $testRoot "version/android"
$env:OTAKU_CLOUD_DIR = Join-Path $testRoot "cloud"
$env:OTAKU_ADMIN_USERNAME = "admin"
$env:OTAKU_ADMIN_PASSWORD = Read-Host "首次管理员密码（8 到 128 个字符）" -MaskInput
$env:APP_PORT = "18080"
$env:OTAKU_PUBLIC_URL = "http://127.0.0.1:18080"
go run -mod=vendor ./cmd/server
```

浏览器访问 [本机管理台](http://127.0.0.1:18080/admin/)。生产环境将域名换成部署的 HTTPS 域名。初次登录空库时没有正式 APK，发布首版前查版本会返回错误。

管理员登录后，浏览器通过 HttpOnly、Secure、SameSite=Strict 的持久 Cookie 保留会话。会话从登录时起固定 8 小时，刷新、重新打开后台和日志自动刷新都不续期。刷新时先向服务器验证会话，通过后回到原栏目。到期自动返回登录页。手动退出会撤销本次会话，修改密码会撤销所有管理会话。共用设备请主动退出。清除 Cookie、关闭无痕窗口或浏览器禁止保存 Cookie 会影响登录保持。

第一次提供管理口令时建立管理员，之后启动不会重置原密码。确认已建号后从运行环境删除引导密码，例如 PowerShell 的 `Remove-Item Env:OTAKU_ADMIN_PASSWORD`，在管理台内改密。若未建号也未传入引导密码，管理接口没有默认口令。用户注册与管理员身份完全独立。

## 2. 部署参数

| 参数 | 作用 |
|---|---|
| `APP_PORT` | Go 监听端口，默认 8080 |
| `DATA_DIR` | 默认 ./data。容器明确设为 /data |
| `OTAKU_CLOUD_DIR` | 持久化目录，默认 APK 目录同级的 cloud。需位于私有、可写、同一文件系统 |
| `OTAKU_ADMIN_USERNAME`、`OTAKU_ADMIN_PASSWORD` | 首次建号。默认用户名 admin。用运行时安全注入，禁止写入镜像和 Git |
| `OTAKU_PUBLIC_URL` | 生成正式版 APK 下载地址所用的外部根地址，需带协议 |
| `OTAKU_TRUSTED_PROXIES` | 逗号分隔的受信反向代理 IP 或 CIDR。默认不信任代理头，配置应只指向受控代理 |
| `OTAKU_SNAPSHOT_DIR` | 可选，预先挂载的机外存储绝对路径，需可写。未设置时 BACKUP 接口返回 503，文件核验仍可执行 |
| `OTAKU_DOMAIN` | 独立 Compose 配置用于 Caddy 签发证书的域名，不带协议 |
| `OTAKU_IMAGE` | 可选，独立 Compose 配置默认使用 otakumaster-server-api:cloud |

目录结构如下。禁止把 cloud 目录作为公开静态资源目录。

```text
data/
  apks/                         原有 APK
  version/android/              旧版本配置，兼容再嵌套一层 android
  cloud/
    cloud.db                    用户、私有头像、会话、元数据、发布记录、审核、审计和设置
    runtime.jsonl[.1]           运行日志与上一份轮转文件，各最多 512 KiB
    backups/                    私有存档，按云端 ID 保存
    covers/                     标准图及缩略图
    releases/                   新版 APK 草稿和正式文件，通过数据库判断可见性
    tmp/                        未提交的上传
```

首次导入同时检查 `VERSION_DATA_DIR/stable.json` 与旧版 `VERSION_DATA_DIR/android/stable.json`，选取较高的 latestVersionCode，同号优先前者。存在当前发布记录后以 SQLite 为准。旧版需先核实公开文件名与 `OtakuMaster_<版本名>.apk` 一致，核对服务器实际版本、SHA-256 和大小，切勿用仓库里的本地示例替换线上数据。

## 3. 开发验证

```powershell
go test -mod=vendor -count=1 ./...
go vet -mod=vendor ./...
go build -mod=vendor -o ./bin/server.exe ./cmd/server
```

可选浏览器测试需要 Chrome、Node.js 和 playwright-core。它使用 `httptest` 的回环地址、临时 SQLite 和测试账号，不连接生产服务器。

```powershell
$tools = Join-Path $env:TEMP "otaku-browser-tools"
npm.cmd install --prefix $tools --ignore-scripts --no-audit --no-fund playwright-core@1.56.1
$env:NODE_PATH = Join-Path $tools "node_modules"
$env:OTAKU_BROWSER_TEST = "1"
go test -mod=vendor -count=1 -run TestAdminBrowser -v ./internal/cloud
Remove-Item Env:OTAKU_BROWSER_TEST
```

接口契约测试对照 79 个方法与路径，关键业务另有集成测试。路由存在不代表每个参数组合和异常分支均已测试。合成存档只验证服务端解析和校验链路，不能替代真实 Android Room 数据库的恢复测试。APK 校验覆盖包结构、大小、散列，不校验签名证书或解析内部版本，发布前仍需核对签名和填写的版本号。

历史目录清单 `internal/cloud/history.json` 对照旧站 18 个归档 APK 和本地发行说明，包名和版本号由 Android SDK aapt 读取。启动时只导入摘要一致、结构有效、版本低于当前且无冲突的文件，保留现有正式版、草稿及已导入记录。设置环境变量 `OTAKU_APK_FIXTURE` 指向本地历史 APK 目录可额外运行两次启动的真实包测试。

管理员可在运行日志里查看最近 1000 条服务初始化、导入、运维任务结果、API 与下载事件，按需启用首页每 5 秒刷新。仅记录路由模板、结果、耗时与请求 ID，不记录用户身份、令牌、原始路径或请求内容。日志从本版启动开始产生，轮转后旧日志会被覆盖，不进入数据库快照。操作日志仍独立保留管理审计。TLS 或代理层故障请用 `docker logs --tail 60 otaku-cloud-proxy` 核对。

## 4. 独立部署配置

现有阿里云主机首次迁移请使用[离线包与回滚手册](aliyun-deploy.md)。脚本直接使用 Docker。以下 Compose 方式供其他独立环境使用，不能与迁移脚本或现有占用 80 端口的服务同时启动。无需启用 MySQL、MinIO 或清理 Docker 镜像。

1. 在独立构建环境从已验证的提交构建 `docker build -t otakumaster-server-api:cloud .`。上传预构建镜像时用 docker save / docker load，同时准备 Caddy 镜像。独立配置不在服务器编译源码。
2. 在隔离环境用数据副本试运行。检查 DNS、80/443 端口和专用网段 `172.29.117.0/28` 是否可用。如变更网段，同步调整固定代理 IP 及受信代理参数。运行 `docker-compose -f compose.cloud.yml config --quiet` 验证配置。生产主机的旧版 docker-compose 需保留 version 3.8 声明。
3. 提供域名、引导账号以及上表所需变量，保护配置文件。Caddy 是唯一发布端口的服务，HTTP 只为旧 App 提供健康检查、查版本和 APK 下载。账号、分享、封面及管理台走 HTTPS。切换前完成证书、代理和旧客户端兼容验证。
4. 在维护窗口备份原数据、配置和镜像，确认卷路径，再切换至新栈。通过 `/health`、已发布版本、APK HEAD/Range、管理员登录、测试用户上传下载进行冒烟验证。失败时停用新栈并恢复原镜像和原数据副本。不得直接在原数据上试验恢复。
5. 备份目标需额外挂载到 api 容器，并为其设置 `OTAKU_SNAPSHOT_DIR`。默认配置不会自动备份到本机，也不会主动上传至外部平台。

## 5. 维护与恢复边界

- 单实例 SQLite 使用单连接串行化元数据写入。上传采用临时文件，提交前复核会话和配额。图片处理、存档校验、快照及全量核验可能阻塞其他数据库请求，大文件操作应安排在低峰，在现有硬件上测量后再确定生产阈值。
- 快照包含 cloud.db、已保存存档、公共图片、新版发布包及 apks 下旧安装包。敏感数据与会话都在其中，目标须限制访问并独立保护。域名、引导配置、TLS、旧版本目录及部署文件需另外备份。快照生成时不要让其他程序直接改写数据目录。
- 在隔离目录检查 ZIP 完整性并恢复到全新的 data 路径，确保使用对应版本的程序。恢复后核对用户数、配额、文件一致性、APK 校验值、抽样存档和封面。生产恢复前撤销旧会话，评估历史快照中已经失效的共享链接和待审核记录，防止恢复后重新公开。
- `VERIFY_FILES` 只报告缺失、孤立和损坏的数量，不删除文件。机外备份、线上证书及真实机器容量测试需在具备实际环境时验证。
