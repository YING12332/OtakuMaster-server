# OtakuMaster 首次迁移到阿里云 ECS

**已部署云端账号版的实例**请直接使用[云端服务升级与版本恢复](#upgrade)，不要再执行首次迁移或重建证书。

适用范围为现有的 APK 下载站迁移到带账号、存档、封面和管理台的云端版本。旧站目录为 `/opt/OtakuMaster`，新站为 `/opt/OtakuMasterCloud`。使用有 sudo 权限的运维账号。只读账号无法管理 Docker。操作前安排维护窗口，暂停发布 APK。

## 1. 核对主机资源

确认已有服务、端口及剩余空间。其他项目由其运维人员独立管理。

```bash
sudo docker ps -a --format 'table {{.Names}}\t{{.Status}}\t{{.Ports}}'
free -h
sudo docker stats --no-stream
```

## 2. 上线前检查

- 请先用独立管理员账号验证第二条 SSH 会话能够登录并使用 sudo。请更换已泄露或分享过的凭据。不要把新密码写进命令行、配置仓库或聊天。
- 在[阿里云安全组](https://help.aliyun.com/zh/ecs/user-guide/start-using-security-groups)和系统防火墙放行公网 TCP 80、443。SSH 22 限管理来源，确认新连接可用后再移除宽泛规则。无需开放 8080、MySQL 或 MinIO 端口。
- 确认 ying12332.top 的 A 记录仍指向 目标 ECS 公网地址，如有 AAAA 也需正确路由。旧站应为 otaku-api，80 映射至容器 8080，目录 /opt/OtakuMaster/data 挂载到 /data。确认 443 空闲、172.29.117.0/28 与现有网络和路由不重叠。需有外网 DNS 与证书签发服务访问能力，详见 [Caddy 自动 HTTPS](https://caddyserver.com/docs/automatic-https)。
- 使用 x86_64 Linux、Docker Engine、Bash、Python 3.8+、curl、flock、GNU coreutils。小内存主机使用单 API、SQLite、Caddy。GOMEMLIMIT=192MiB 是 Go 软目标，实际总内存可能更高。按停服后的 free、stats、df 结果评估，磁盘至少留够旧目录备份、APK 副本、镜像和后续用户存档。
- 建议先做 ECS 磁盘快照或受保护的机外备份。也可以先在服务器上做以下本地副本。备份可能含旧配置和凭据，不能放到下载目录。

```bash
getent ahosts ying12332.top
sudo ss -lntp | grep -E ':(80|443)\b'
ip route
df -h /opt /var/lib/docker
sudo du -sh /opt/OtakuMaster
sudo bash -ec 'umask 077; tar -C /opt -cf "/root/otaku-before-$(date +%Y%m%d-%H%M%S).tar" OtakuMaster'
```

## 3. 本地打包并上传

已拿到本次离线包可以跳过构建。重新打包时，Windows 在项目根目录执行 `.\pack_for_server.bat`，需要 Go、Docker Desktop 的 Linux 容器模式和 tar.exe。使用 vendor 编译 Linux amd64，本机缺少 Caddy 时会拉取官方镜像。成功后输出新包路径及 SHA-256。包里没有线上数据、项目 .env 或管理员口令。不要上传以前的 zip、旧 tar 或本地 data。

在 FinalShell 的远程文件管理器中进入 SSH 账号的家目录，上传新生成的 `otaku-cloud.tar.gz`。仅首次部署按第 4 节操作，已有云端版升级请直接按第 6 节操作。

## 4. 在 ECS 上检查、安装

在 SSH 会话运行 `sha256sum ~/otaku-cloud.tar.gz`。与本机值完全一致再继续。下面使用 mkdir 创建新目录，若已存在先检查旧内容，避免覆盖。解压时只取预期文件。

```bash
sudo mkdir -m 700 /opt/OtakuMasterCloud &&
sudo tar -xzf "$HOME/otaku-cloud.tar.gz" -C /opt/OtakuMasterCloud --no-same-owner \
  ./SHA256SUMS ./images.env ./images.tar ./deploy.sh ./Caddyfile.cloud ./check-release.py ./compose.cloud.yml \
  ./upgrade.sh ./check-history.py ./history.json &&
sudo bash /opt/OtakuMasterCloud/deploy.sh check
```

check 不启停服务。检查输出的源版本和预期一致，最近一次只读检查为 3.3.0（30300）。若容器名、挂载点、端口或 APK 哈希不符，先核实实际配置，不要跳过校验。通过后执行以下命令。

```bash
sudo bash /opt/OtakuMasterCloud/deploy.sh install
```

输入两次新管理员密码，8 到 128 个字符，输入时不回显。首次管理员名为 admin。引导容器仅在回环地址短暂运行，结束后自动移除。正式容器不带引导密码。重试若已建立 cloud.db 则沿用首次口令。

脚本加载两份本地镜像，不依赖旧版 Compose，也不在服务器构建或清理镜像。旧站只读取。脚本复制原 apks，检查单层和双层 android 目录，同号优先单层，选用较高版本并核对大小、SHA-256，再写入新目录的 data/version/android/stable.json。首次导入后 SQLite 负责版本管理，以后在管理台发布，直接改 JSON 不会更新正式版本。

脚本先核对临时服务的管理页、版本接口与 APK，再启动正式 API，最后停旧容器并由 Caddy 接管 80 和 443。证书签发期间可能短暂中断。若切换中健康检查、证书或 APK 验证失败，脚本会尝试停新服务并重新启动原容器。断电、强制杀进程等情况需要人工核实。此命令只用于首次迁移及失败重试。不要同时启动包内的 Compose 示例。

## 5. 验收和回退

从服务器外再验收一次，验证公网 DNS 和防火墙。以下示例适用于 Linux，Windows 使用 curl.exe。

```bash
curl -fsS https://ying12332.top/health
curl -fsS http://ying12332.top/api/v1/version
curl -fsSI https://ying12332.top/download/latest
curl -sS -o /dev/null -w '%{http_code}\n' http://ying12332.top/admin/
curl -sS -w '\n%{http_code}\n' https://ying12332.top/api/v1/me/avatar
```

依次检查 ok、当前版本和带版本号的 HTTPS 下载地址、no-store 缓存头、403、401。最后一条不带用户令牌，返回 401 和 SESSION_EXPIRED 说明新版头像路由已启用并要求登录。头像与用户资料一起保存在 data/cloud/cloud.db，无需新增挂载或手工建表。可用测试账号按[头像接口说明](superpowers/specs/2026-12-27-otakumaster-api.md#auth)验证上传、下载和删除。

已在客户端缓存的旧 latest 响应可能仍会保留，版本接口的新地址可以避开它。仅旧客户端的健康检查、查版本和 APK 下载允许明文 GET/HEAD。请用 [HTTPS 管理台](https://ying12332.top/admin/) 登录，检查版本、测试账号、上传和游客分享，确认关闭分享后下载失效。按实际磁盘余量设置账号容量与数量限制。

```bash
sudo docker ps -a --format 'table {{.Names}}\t{{.Status}}\t{{.Ports}}'
sudo docker logs --tail 60 otaku-cloud-api
sudo docker logs --tail 60 otaku-cloud-proxy
sudo docker stats --no-stream
```

切换后需要立即回退时执行以下命令。回退会中止新云端功能，保留新目录与旧站数据，新增用户、存档和新发布的 APK 不会自动同步给旧站。重新开放前确认两边数据。若已用管理台发布新版，请勿再把首次迁移脚本当作日常升级工具。

```bash
sudo bash /opt/OtakuMasterCloud/deploy.sh rollback
sudo docker ps
curl -fsS http://ying12332.top/health
```

若脚本提示自动回退失败，核对容器名称，确认新代理已停止且 80 端口空闲，再执行 `sudo docker start otaku-api`。未切换时的 initial-* 目录仅是未完成的副本，含敏感信息，核查前保留。正式数据在 /opt/OtakuMasterCloud/data，证书在 caddy-data，不能当作临时文件清理。机外备份尚需单独配置，参见[运行与恢复说明](cloud-operations.md)。

<a id="upgrade"></a>

## 6. 在 FinalShell 中原地升级云端服务

适用于已通过本项目 deploy.sh 安装的云端版，当前容器为 otaku-cloud-api，代理为 otaku-cloud-proxy。升级前暂停发布和上传，建议先做 ECS 快照。新版延用原部署的环境变量、数据挂载和网络。如手工改过配置或增加了机外备份挂载，先对照 upgrade.sh 中的 docker run 参数保留这些定制。无需重新输入管理员密码。

用 FinalShell 连接 ECS。在下方文件管理器的远端地址栏输入 `/opt/OtakuMasterCloud/` 并回车。终端和文件管理器可能位于不同路径。把本地升级包拖到文件管理器，等待传输结束，确认文件名与实际上传路径。下面以持久登录版的 `otaku-session.tar.gz` 为例。后续打包如使用 `otaku-cloud.tar.gz`，请相应修改文件名并核对该次发布的 SHA-256。

在 FinalShell 终端以 root 执行以下命令，与本地升级包校验值核对。

```bash
cd /opt/OtakuMasterCloud && sha256sum otaku-session.tar.gz
```

校验通过后解压至固定的 `update/` 子目录。它只放升级工具和镜像，实际数据、容器名称、域名和端口均沿用原部署。不要在运行目录直接展开整包，以免覆盖 Caddy 配置。不要运行首次安装命令。

```bash
cd /opt/OtakuMasterCloud &&
mkdir -p -m 700 update &&
tar -xzf otaku-session.tar.gz --no-same-owner -C update &&
bash update/upgrade.sh check
```

检查会核对离线包、现有容器、HTTPS 和 18 个历史 APK。若提示缺失或摘要不符，请核对 /opt/OtakuMaster/data/apks 和 /opt/OtakuMasterCloud/data/apks，保留全部原件，勿直接覆盖。检查通过后执行以下命令，切换期间服务会短暂中断。

```bash
bash /opt/OtakuMasterCloud/update/upgrade.sh apply
```

脚本在停 API 后将数据库与可能存在的日志文件备份到 /opt/OtakuMasterCloud/pre-upgrade-*，保留上一版容器，复用云端数据，保持 Caddy 运行。新版启动时校验并导入匹配的旧包。预期看到 `Historical releases (verify): 18 OK` 和 Ready。刷新管理台，在版本发布筛选历史版本，检查两页共 18 个旧版、更新说明和下载链接，并确认当前版本仍是升级前的正式版本。运行日志里可以查看导入数量、启动和请求事件。

切换失败时脚本会尝试恢复上一版 API。若成功切换后需要主动回退，运行以下命令。回退复用同一数据库，保留新增历史记录和用户数据，不会还原旧数据库或切回最初的 APK 下载站。

```bash
bash /opt/OtakuMasterCloud/update/upgrade.sh rollback
```
