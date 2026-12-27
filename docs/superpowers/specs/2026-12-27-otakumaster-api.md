# OtakuMaster 云端服务 API 契约

**2026-12-27 · 契约 1.3 · 管理后台持久登录**

依据 [云端服务项目计划与 Android 交接](2026-12-27-otakumaster-cloud-design.md)。本文对应本地后端源码，线上可用性以实际部署为准。文中域名、账号、标识与样例数据仅用于演示。

| 使用方 | 阅读顺序 |
|---|---|
| Android | [通用规则](#common) → [版本与下载](#legacy) → [账号](#auth) → [存档](#backups) → [游客分享](#shares) → [作品与封面](#public) |
| 管理后台 | [用户与配额](#users) → [作品管理](#works) → [封面与审核](#covers) → [运行设置](#settings) → [版本发布](#releases) → [运维](#ops) |
| 开发与测试 | [错误码](#errors) · [独立验收](#tests) |

**接口总数**　79 个，其中现有 4 个，新增 App 与公开接口 26 个，管理接口 49 个。计数按 HTTP 方法与路径组合，GET 和 HEAD 分开计。表中路径都从站点根目录开始。

<a id="common"></a>

## 1. 通用规则

### 1.1 传输、类型和权限

- 新接口仅用 HTTPS。示例根地址为 `https://api.example.com`。HTTP API 保持 `/api/v1` 前缀。存档 `formatVersion=2` 是文件版本，不改变 API 路径。
- 请求、响应默认 `application/json`，UTF-8，字段名 lowerCamelCase。`Q` 为查询参数，`J` 为 JSON 对象，`F` 为 `multipart/form-data`，`H` 为请求头。路径中 `{...}` 均为必填单段标识。`—` 表示除此之外无业务参数。禁止用 GET 请求体传参。
- `s` 字符串，`i` 非负整数，`b` 布尔，`t` Unix 毫秒整数，`id` 不透明字符串，`sha` 64 位小写十六进制 SHA-256，`T[]` 数组，`T?` 可为 null。参数名后 `?` 表示可省略，未标记则必填。`x?:i=20` 表示可省略且默认 20。响应字段除明确可省略外全部返回。`A + {…}` 表示在 A 的同一对象上增加字段。
- ID 作为字符串原样保存，不解析数字或前缀。字节数、时间和计数使用 64 位整数，JSON 整数不超过 9007199254740991。1 MiB = 1048576 字节。布尔查询参数和表单文本用 `true` 或 `false`。枚举区分大小写。文本长度按 Unicode 码点，普通文本去首尾空白，密码不裁剪。表单中的普通数值使用十进制文本。可选字段省略表示使用默认值或保留原值。PATCH 至少提交一个可写字段，未知字段、重复单值参数、无效类型返回 `400 INVALID_ARGUMENT`。
- **公开** 接口无需登录，访客可直接使用。**本人** 要求有效普通会话，资源所有者由会话确定，不接受客户端指定所有者。跨账号访问私人资源与不存在均返回 `404 NOT_FOUND`。**管理** 要求独立管理员会话，普通或可信等级都不授予管理权。管理端不提供私人存档内容下载或单独封禁共享的接口。
- App 和管理 API 客户端使用 `Authorization: Bearer <accessToken>`。管理网页使用第 3 节的同源 Cookie 模式。普通会话绝对有效期 30 天，管理会话 8 小时，过期重新登录，不设续期接口。退出撤销当前会话，改密、重置密码、禁用和注销立即撤销目标账号全部会话。认证、存档、分享、管理结果和错误响应均用 `Cache-Control: no-store`。
- 不记录原始口令、令牌、分享 ID、上传内容、私人备注或封面提交人关联。日志只记路由模板和必要结果。上传原文件名不可用作服务器存储路径。文件大小上限针对文件本体，代理需额外容纳表单开销。

### 1.2 成功、失败和分页

新接口成功直接返回表中定义的对象，无统一外层包装。`204` 和 HEAD 无正文，文件接口成功返回二进制。新接口每次响应携带 `X-Request-Id`。失败统一返回以下结构，`fields` 为字段名到错误说明的映射，`details` 为附加信息，无内容时均为 `{}`。客户端按 HTTP 状态和 `code` 分支。

```json
{
  "code": "QUOTA_BYTES_EXCEEDED",
  "message": "剩余容量不足",
  "requestId": "req_example",
  "fields": {},
  "details": {"usedBytes": 100663296, "limitBytes": 104857600, "incomingBytes": 5242880}
}
```

所有 `Page<T>` 接口自动接受 `Q page?:i=1, pageSize?:i=20`，page ≥ 1，pageSize 为 1–100。返回 `{items:T[],page:i,pageSize:i,total:i}`，total 为筛选后的总数，越界返回空数组。条件同时生效。除另有排序约定外，列表按创建时间倒序，同值按主 ID 升序。名称查询 `q` 为 1–120 字符，省略不筛选。

### 1.3 写操作重试

标注 **K** 的接口必须带 `Idempotency-Key` 请求头，值为每次独立操作新生成的 UUID。同一调用方、方法及路径下保留 24 小时。网络中断原样重试沿用原键。按字段值和文件字节判断同一请求，不比较 multipart 边界。并发执行中返回 `409 IN_PROGRESS` 和 `Retry-After`，同键改参数返回 `409 KEY_CONFLICT`。已成功时返回原状态及资源的当前结果，不重复占额、重置或发布。先重新检查权限，已删除资源返回 404，不得返回失效分享 ID。失败未提交可重试。未标 K 的非幂等请求断线后先查状态。用户封面贡献不保存按用户关联的幂等记录，使用名称解析和图片内容去重。

<a id="legacy"></a>

## 2. 现有公开接口与兼容边界

| 方法和路径 | 参数 | 成功与行为 |
|---|---|---|
| GET `/health` | — | 200 `{"status":"ok"}`，只表示进程应答 |
| GET `/api/v1/version` | Q `platform?:s=android, channel?:s=stable, currentVersionCode?:i=0` | 200 `VersionInfo`。当前版本大于 0 且低于最低版本时强制更新，否则保留发布配置。当前实现缺失或无法解析的版本号按 0 处理 |
| GET `/download/{file}` | `file` 为单个 APK 文件名或 `latest`，H `Range?` | 200 APK 文件或 206 部分内容。当前 latest 按 APK 文件名数字版本选最高版本 |
| HEAD `/download/{file}` | 同上 | 与 GET 对应的文件头，无正文 |

`VersionInfo` 中版本号和字节数为整数，`forceUpdate` 为布尔，其余均为字符串。Android 兼容旧数据中缺失或为 null 的校验值。现有版本读取失败返回 `500 {"error":"failed to load version info"}`，APK 非法路径、缺失和无效范围分别为 400、404、416，可能无 JSON。保留旧格式。

```json
{
  "latestVersionCode": 30300, "latestVersionName": "3.3.0",
  "minSupportedVersionCode": 30000, "minSupportedVersionName": "3.0.0",
  "downloadUrl": "https://api.example.com/download/OtakuMaster_3.3.0.apk",
  "releaseNotes": "更新说明", "forceUpdate": false,
  "forceUpdateMessage": "请更新至支持的版本",
  "checksumSha256": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
  "apkSizeBytes": 5667756
}
```

迁移时保留上述接口、字段和 Range 支持。后台发布前先导入线上有效版本。统一读取已发布的 android/stable 记录，避免重复拼接 android 目录。新版不因查询未知平台或渠道自动创建配置。发布后 `latest` 指向当前正式包并返回 `Cache-Control: no-store, max-age=0`。版本接口给出带版本号的 HTTPS 下载地址，固定版本文件可长期缓存。

<a id="auth"></a>

## 3. 注册、会话与账号

`Credentials` 为 `{username:s,password:s}`。注册用户名 3–32 字符，允许中英文字母、其他 Unicode 字母、数字、下划线和连字符，规范化及忽略大小写后唯一，注销仍保留。新密码 8–128 字符。登录按现有口令原样验证。无邀请码、邮箱、短信或自助找回密码接口。

| 方法和路径 | 权限 | 参数 | 成功 |
|---|---|---|---|
| POST `/api/v1/auth/register` | 公开 | J `Credentials` | 201 `Profile`，随后调用登录 |
| POST `/api/v1/auth/login` | 公开 | J `Credentials` | 200 `Session` |
| POST `/api/v1/auth/logout` | 本人 | — | 204，撤销本次会话 |
| GET `/api/v1/me` | 本人 | — | 200 `Profile` |
| PUT `/api/v1/me/avatar` | 本人 | F `image:binary`，一张静态 WebP | 200 更新后的 `Profile`，替换原头像 |
| GET `/api/v1/me/avatar` | 本人 | — | 200 `image/webp`，响应头 `X-Avatar-Version` 为返回图片的 SHA-256。无头像时 404 `NOT_FOUND` |
| DELETE `/api/v1/me/avatar` | 本人 | — | 204，移除头像，重复删除仍返回 204 |
| PUT `/api/v1/me/password` | 本人 | J `currentPassword:s,newPassword:s` | 204，不能与旧口令相同，改密后重新登录 |
| POST `/api/v1/me/deactivate` | 本人 | J `password:s` | 204，软删除账号，保留存档，立即停用所有共享 |
| POST `/api/v1/admin/auth/login` | 公开入口，仅管理员可登录 | J `Credentials` | 200 `AdminSession` |
| GET `/api/v1/admin/me` | 管理 | — | 200 `Admin` |
| POST `/api/v1/admin/auth/logout` | 管理 | — | 204，撤销当前管理会话 |
| PUT `/api/v1/admin/me/password` | 管理 | J `currentPassword:s,newPassword:s` | 204，撤销该管理员全部会话 |

- `Profile` = `{uid:id,username:s,level:Level,canContribute:b,mustChangePassword:b,createdAt:t,avatarVersion:sha?}`。`Level` 为 `NORMAL` 或 `TRUSTED`。`canContribute` 代表是否允许贡献，审核豁免由服务端判定。
- `Session` = `{accessToken:s,expiresAt:t,user:Profile}`。`Admin` = `{adminId:id,username:s}`，`AdminSession` = `{accessToken:s,expiresAt:t,admin:Admin}`。管理员由部署时创建，不开放管理员注册。
- 管理网页的登录和后续管理请求统一带 `X-Otaku-Admin: 1`，不传 Authorization。同源登录返回 `{admin:Admin,expiresAt:t,serverTime:t}`，并设置 `__Host-otaku-admin` 持久 Cookie（Secure、HttpOnly、SameSite=Strict、Path=/，最长 28800 秒）。Cookie 模式的 GET /api/v1/admin/me 返回 `Admin + {expiresAt:t,serverTime:t}`。刷新按服务器返回的剩余时间恢复，未登录或到期返回 401 SESSION_EXPIRED。该模式与 Bearer 凭证分开验证，管理网页退出或改密后清除 Cookie。
- 重置后的用户用临时口令登录，`mustChangePassword=true` 时普通会话只允许读本人资料、修改密码和退出。禁用或注销不允许登录。普通账号找回仅走第 7 节管理员重置。

### 3.1 账号头像

App 裁剪为 256 × 256 像素、静态 WebP，最大 524288 字节。以 `multipart/form-data` 提交唯一文件字段 `image`，带文件名和分段类型 `image/webp`。不传 UID 或其他字段。每账号每分钟最多 10 次上传尝试。超限文件返回 413，类型错误返回 415，解码、动画或尺寸不符返回 422。失败保留原头像。服务器重编码去除图片元数据，版本值取自最终文件。

注册、登录的 user 和 GET /me 均提供 avatarVersion。空值显示默认头像。非空时按 UID 和版本隔离本地私有缓存，版本变化或本机无图时携带用户令牌下载。以下载响应的 X-Avatar-Version 标记图片，防止另一设备在请求期间更新。退出、切换账号或删除后清理旧图。临时密码用户先改密再读取头像。头像随账号恢复，独立于存档、分享和封面库。

<a id="backups"></a>

## 4. 我的云端存档

### 4.1 接口

以下均要求本人登录。`{cloudBackupId}` 为服务端存档 ID，不接受文件内的 `backupId` 或分享 ID 替代。

| 方法和路径 | 参数 | 成功 |
|---|---|---|
| GET `/api/v1/me/backup-quota` | — | 200 `Quota`，统计本人所有存档 |
| GET `/api/v1/me/backups` | Q `backupType?:BackupType,isShared?:b,sort?:s=TIME_DESC`，分页 | 200 `Page<Backup> + {quota:Quota}`。另支持 `TIME_ASC`，按存档时间排序 |
| POST `/api/v1/me/backups` | **K** F `file:binary,note?:s="",isShared?:b=false` | 201 `{backup:Backup,quota:Quota}`，私有及共享均可直接上传 |
| GET `/api/v1/me/backups/{cloudBackupId}` | — | 200 `Backup` |
| PATCH `/api/v1/me/backups/{cloudBackupId}` | J `note?:s,isShared?:b` | 200 `Backup`。空串清除备注，开关不改变分享 ID |
| POST `/api/v1/me/backups/{cloudBackupId}/reset-share-id` | **K**，无正文 | 200 `Backup`，保留当前开关，旧 ID 永久作废 |
| GET `/api/v1/me/backups/{cloudBackupId}/download` | — | 200 原始 ZIP 文件流，见第 5 节 |
| DELETE `/api/v1/me/backups/{cloudBackupId}` | — | 200 `Quota`，删除文件记录、释放用量并使分享永久失效 |

### 4.2 对象、时间、容量

| 对象 | 字段、类型与约束 |
|---|---|
| `BackupType` | `FULL` 完整存档，`ANIME_LIST` 番剧清单，严格大写 |
| `Stats` | `{animeCount:i,seriesCount:i,eventCount:i,textEntryCount:i}`，来自清单统计 |
| `Quota` | `{usedCount:i,usedBytes:i,limitCount:i?,limitBytes:i?,maxFileBytes:i}`。两项 limit 返回最终生效值，null 不限，0 禁止新增。maxFileBytes 是独立安全上限 |
| `Backup` 标识 | `cloudBackupId:id,backupId:id,shareId:id,isShared:b`。首次保存即分配随机分享 ID，私有时仅本人可见且不可访问 |
| `Backup` 文件 | `originalFileName:s,backupType:BackupType,formatVersion:i,versionCode:i,backupTime:t,sizeBytes:i,sha256:sha,statistics:Stats,note:s`。两行字段组成同一对象，备注 0–500 字符，仅本人可见 |

`backupTime` 只取 `createdAt.timestamp`，`versionCode` 只取 `app.versionCode`。上传成功由服务端另记 `uploadedAt`，只给后台。用户列表不按大小排序，无收藏。文件名可能含用户标识，不参与时间、鉴权或服务器路径判断。

**上传请求示例**　以下展示三个表单部件。二进制占位符应替换为原始 ZIP 字节。上传清单也不在表单额外提交类型。

```http
POST /api/v1/me/backups HTTP/1.1
Host: api.example.com
Authorization: Bearer <accessToken>
Idempotency-Key: 068739db-084a-480a-8513-9e4acf6fb9c8
Content-Type: multipart/form-data; boundary=BackupBoundary

--BackupBoundary
Content-Disposition: form-data; name="file"; filename="OtakuMaster_20261227_1030_123.otaku_backup"
Content-Type: application/zip

<ZIP 二进制>
--BackupBoundary
Content-Disposition: form-data; name="note"

换机前备份
--BackupBoundary
Content-Disposition: form-data; name="isShared"

false
--BackupBoundary--
```

**上传成功示例**　完整包及清单的外层字段相同。

```json
{
  "backup": {
    "cloudBackupId": "b_10086", "backupId": "550e8400-e29b-41d4-a716-446655440000",
    "shareId": "OM-7K9M-4X2P-8QTF-W6RD", "isShared": false,
    "originalFileName": "OtakuMaster_20261227_1030_123.otaku_backup",
    "backupType": "FULL", "formatVersion": 2, "versionCode": 30300,
    "backupTime": 1798338600123, "sizeBytes": 524288,
    "sha256": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
    "statistics": {"animeCount": 386, "seriesCount": 72, "eventCount": 1130, "textEntryCount": 26},
    "note": "换机前备份"
  },
  "quota": {"usedCount": 1, "usedBytes": 524288, "limitCount": null, "limitBytes": null, "maxFileBytes": 67108864}
}
```

上传按实际压缩包字节统计用量，两类合计。个人两项设置分别覆盖全局。任一已满或新增后超额即拒绝，最后一次恰好达到上限允许。降低上限不自动清理，仍可管理现有记录。按账号原子复核两项配额，同一账号相同整包哈希的再次上传返回 `409 DUPLICATE_BACKUP` 和已有 `details.cloudBackupId`，同键成功重放优先。跨账号不透露重复情况。上传失败清理临时文件，不扣用量。

### 4.3 存档文件协议

`file` 为单个 `.otaku_backup`，接受 `application/zip` 或 `application/octet-stream`。ZIP 保留根部 `manifest.json` 与 `db/otaku_master.db`。只接受这两个普通文件及可选目录项 `db/`，拒绝重复条目、路径越界、符号链接及加密压缩包。按实际读出大小限制资源，manifest 最多 256 KiB，数据库最多 256 MiB。流式计算数据库大小和哈希，匹配 `files`，不读取个人业务记录。按原始 ZIP 存取，另算整包哈希。App 从最新成功导出文件中选择，不传单独的时间、版本、文件类型或 UID。

| manifest 字段 | v1、v2 约定 |
|---|---|
| `formatVersion:i` | v1 为 1，原版无类型时按 FULL，仅兼容缺省或 FULL。v2 必须为整数 2 |
| `backupType:s` | v2 唯一新增的顶层字段，必填 FULL 或 ANIME_LIST，缺失、空值及其他值拒绝。v1 不允许声明清单 |
| `backupId:id` | 原始备份 UUID，原样保留 |
| `createdAt` | `{timestamp:t,formatted:s}`，timestamp 必须是正整数，缺失或无效则拒绝，绝不从文件名补值 |
| `app` | `{packageName:s,versionName:s,versionCode:i}`，整数版本示例 30300 |
| `database` | `{name:s,roomVersion:i,sqliteUserVersion:i,journalMode:s,schemaIdentityHash?:s?}` |
| `statistics` | `Stats` |
| `files` | 一项 `{path:s,size:i,sha256:sha}`，path 固定为 `db/otaku_master.db`，哈希针对该数据库文件 |

两类 v2 沿用同一数据库结构和校验规则。清单只装类型、基本番剧信息、系列关系和个人标签，App 在导出时过滤。服务端根据声明分类，无法凭类型证明其中已排除私人数据。登录凭证不得进入备份。

<a id="shares"></a>

## 5. 游客凭分享 ID 预览和下载

| 方法和路径 | 权限 | 参数 | 成功 |
|---|---|---|---|
| POST `/api/v1/shares/preview` | 公开 | J `shareId:s` | 200 `SharePreview` |
| POST `/api/v1/shares/download` | 公开 | J `shareId:s` | 200 原始 ZIP 文件流，无需先预览 |

- `SharePreview` = `{backupType:BackupType,formatVersion:i,versionCode:i,backupTime:t,sizeBytes:i,sha256:sha,animeCount:i,seriesCount:i}`。不含账号、云端 ID、原文件名、备注、上传时间、服务器路径或永久链接。
- 分享 ID 用安全随机源生成 16 位 Crockford Base32 字符，输出格式 `OM-XXXX-XXXX-XXXX-XXXX`。输入去首尾空白、忽略大小写，采用上述分组。通过 POST 正文传递，防止进入 URL。格式不符、不存在、已删除、关闭、账号停用或已重置统一 `404 SHARE_UNAVAILABLE`。每次获取都重新校验，关闭后再开沿用原 ID，重置后不恢复旧 ID。
- 两种下载均返回 `Content-Type: application/octet-stream`、`Content-Length`、`X-Content-SHA256` 及 `Content-Disposition: attachment`。本人下载使用安全编码的原始文件名，游客固定为 `OtakuMaster_shared.otaku_backup`。本期整包传输，无续传，断线重新发请求。关闭后阻止新下载，已取得的副本不能远程收回。改响应文件名不改变 ZIP 内数据。
- Android 下载时先写临时文件，核对整包字节数、哈希和 manifest 再导入。完整存档启用共享前提示其中包含个人数据，持有 ID 的任何人均可下载。

<a id="public"></a>

## 6. 公共作品、封面与贡献

| 方法和路径 | 权限 | 参数 | 成功 |
|---|---|---|---|
| GET `/api/v1/works` | 公开 | Q `q:s`，分页 | 200 `Page<Work>`，按标准名、别名、关键词的匹配程度排序 |
| GET `/api/v1/works/{workId}` | 公开 | — | 200 `Work`，旧 ID 直接返回合并后的有效作品 |
| GET `/api/v1/works/{workId}/covers` | 公开 | 分页 | 200 `Page<Cover> + {workId:id,defaultCoverId:id?}`，默认图排首位 |
| POST `/api/v1/works/resolve` | 公开 | J `items:Lookup[]`，1–100 项 | 200 `{items:Resolved[]}`，按请求顺序逐项返回，支持合并、默认图更新和指定图失效检测 |
| GET `/api/v1/covers/{coverId}/image` | 公开 | Q `size?:Size=STANDARD`，H `If-None-Match?` | 200 `image/webp` 或 304，失效或未公开为 404 |
| POST `/api/v1/covers/contributions` | 本人 | F 仅 `name:s,image:binary` | 202 `{"accepted":true}`，表示已接收，重复图片也返回相同结果 |

| 模型 | 字段 |
|---|---|
| `Work` | `{workId:id,name:s,aliases:s[],defaultCoverId:id?,coverCount:i,updatedAt:t}`。只统计公开可用图。不改变本地番剧 ID 和用户标题 |
| `Cover` | `{coverId:id,width:i,height:i,updatedAt:t}`，尺寸指标准图。图片由上述公开路径和 size 拼出 |
| `Lookup` | `{workId:id,coverId?:id}`。不传 coverId 表示跟随默认，传入表示用户指定图片 |
| `Resolved` | `{requestedWorkId:id,workId:id?,defaultCoverId:id?,selectedCoverValid:b?,effectiveCoverId:id?,updatedAt:t?}`。无选图时 selectedCoverValid 为 null。选图仍有效则优先返回，否则回退默认图。无可用图片时 effectiveCoverId 为 null。作品不存在时 workId、时间及各图 ID 为 null |
| `Size` | `STANDARD` 600 × 900、`MEDIUM` 300 × 450、`SMALL` 160 × 240。尺寸单位为像素，宽在前 |

**批量解析示例**　旧作品 w_2 已并入 w_1，原指定封面 c_8 已被删除，当前有效图回退至 c_3。

```json
{"items":[{"workId":"w_2","coverId":"c_8"}]}
```

```json
{
  "items": [{
    "requestedWorkId": "w_2", "workId": "w_1",
    "defaultCoverId": "c_3", "selectedCoverValid": false,
    "effectiveCoverId": "c_3", "updatedAt": 1798338600123
  }]
}
```

**用户贡献固定请求**　登录凭证放请求头。表单仅接受去首尾空白后 1–120 字符的 `name` 与一张 600 × 900、静态 WebP 格式的 `image`，体积上限从第 10 节读取。App 只裁剪、转换和初压一张图。禁止附带 UID、作品 ID、别名、审核设置或缩略图。以下示例只说明请求格式，域名不可用于生产。

```http
POST /api/v1/covers/contributions HTTP/1.1
Host: api.example.com
Authorization: Bearer <accessToken>
Content-Type: multipart/form-data; boundary=OtakuBoundary

--OtakuBoundary
Content-Disposition: form-data; name="name"

芙莉莲
--OtakuBoundary
Content-Disposition: form-data; name="image"; filename="cover.webp"
Content-Type: image/webp

<标准图二进制>
--OtakuBoundary--
```

1. 仅 App 限制从已添加的番剧进入。服务端验证会话、贡献权限和实际图片。后台串行生成两个缩略图，按内容哈希复用图片，同一作品的同图不重复关联。去除原始文件名和内嵌身份元数据。
2. 名称做 Unicode NFKC、忽略大小写和空白差异后，与标准名和别名精确比对。唯一命中则关联，未命中则在公开时创建作品。多匹配交后台分配，关键词模糊结果不能自动绑定。未定归属与审核分别处理，免审的归属队列不保存提交人。
3. 客户端只收到提交成功或失败，没有审核进度、贡献者列表或贡献历史接口。私人图片不上传，缺图回退本地渐变文字。
4. 公开图片返回按内容和尺寸生成的 `ETag` 及 `Cache-Control: public, max-age=0, must-revalidate`。先检查仍公开再决定是否返回 304。App 离线可使用本地缓存，在线批量解析发现失效引用时清除。指定图仍有效时不随默认图变化。

<a id="users"></a>

## 7. 管理后台 · 账号与存档

第 7–12 节路径带 `/admin/` 的接口全部要求管理会话。手机和桌面调用同一套接口。账号状态 `Status` 为 `ACTIVE`、`DISABLED`、`DEACTIVATED`，分别表示正常、禁用和已注销。

| 方法和路径 | 参数 | 成功及副作用 |
|---|---|---|
| GET `/api/v1/admin/users` | Q `q?:s,status?:Status,level?:Level,canContribute?:b`，分页 | 200 `Page<ManagedUser>`，q 匹配 UID 或用户名 |
| GET `/api/v1/admin/users/{uid}` | — | 200 `ManagedUser` |
| PATCH `/api/v1/admin/users/{uid}` | J `level?:Level,canContribute?:b` | 200 `ManagedUser`，禁止贡献优先于免审 |
| PUT `/api/v1/admin/users/{uid}/quota` | J `count:Override,bytes:Override`，全量替换个人设置 | 200 `ManagedUser`，立即重算两项有效上限 |
| POST `/api/v1/admin/users/{uid}/reset-password` | — | 200 `{temporaryPassword:s,expiresAt:t}`，仅正常账号，随机临时密码仅本次响应显示，24 小时失效，登录后须改密 |
| POST `/api/v1/admin/users/{uid}/disable` | — | 200 `ManagedUser`，正常 → 禁用，撤销会话并关闭共享 |
| POST `/api/v1/admin/users/{uid}/enable` | — | 200 `ManagedUser`，禁用 → 正常，不自动重开共享 |
| POST `/api/v1/admin/users/{uid}/restore` | — | 200 `ManagedUser`，软删除 → 正常，保留原 UID、存档及配额，不自动重开共享 |
| GET `/api/v1/admin/backups` | Q `uid?:id,backupType?:BackupType,isShared?:b,sort?:s=UPLOAD_DESC`，分页 | 200 `Page<ManagedBackup>`。支持 UPLOAD_DESC、UPLOAD_ASC、TIME_DESC、TIME_ASC，分别按上传或存档时间排序 |
| GET `/api/v1/admin/backups/{cloudBackupId}` | — | 200 `ManagedBackup`，仅元数据 |
| DELETE `/api/v1/admin/backups/{cloudBackupId}` | — | 200 `{uid:id,quota:Quota}`，撤销访问，记录管理员删除动作 |

- `ManagedUser` = `Profile + {status:Status,deactivatedAt:t?,overrides:{count:Override,bytes:Override},quota:Quota}`。状态转换不符返回 `409 STATE_CONFLICT`。注销与恢复都不改变已贡献图片。
- `Override` = `{mode:s,value:i?}`。`INHERIT` 继承全局，`UNLIMITED` 单独不限，两者 value 必须为 null。`LIMIT` 指定上限，value 必填非负整数，允许 0。全局上限调整不覆盖个人设置。
- `ManagedBackup` = `{cloudBackupId:id,uid:id,username:s,backupType:BackupType,formatVersion:i,versionCode:i,backupTime:t,uploadedAt:t,sizeBytes:i,isShared:b}`。不暴露分享 ID、个人备注、内部文件路径和私人下载入口。

**个人配额请求示例**　数量继承，容量单独设为 100 MiB。

```json
{
  "count": {"mode": "INHERIT", "value": null},
  "bytes": {"mode": "LIMIT", "value": 104857600}
}
```

<a id="works"></a>

## 8. 管理后台 · 作品与别名

`WorkName` 为 1–120 字符非空文本。只允许管理员维护别名。后台可管理尚无公开图片的作品。写操作需使用有效主 ID，若传入已合并 ID，返回 `409 WORK_MERGED` 和 `details.workId`。

| 方法和路径 | 参数 | 成功 |
|---|---|---|
| GET `/api/v1/admin/works` | Q `q?:s,hasCover?:b`，分页 | 200 `Page<Work>`，含未配图作品 |
| POST `/api/v1/admin/works` | J `name:WorkName,aliases?:WorkName[]=[],allowSameName?:b=false` | 201 `Work`。撞名默认 409，管理员确认为不同作品可显式允许 |
| GET `/api/v1/admin/works/{workId}` | — | 200 `Work`，包含别名，旧 ID 返回主记录 |
| PATCH `/api/v1/admin/works/{workId}` | J `name?:WorkName,aliases?:WorkName[]` | 200 `Work`。传 aliases 时替换整组，空数组清空。组内规范化后去重，最多 100 个，可与其他作品同名 |
| PUT `/api/v1/admin/works/{workId}/default-cover` | J `coverId:id` | 200 `Work`，必须是当前作品关联的公开图 |
| POST `/api/v1/admin/works/merge-preview` | J `sourceWorkId:id,targetWorkId:id` | 200 `MergePreview`，源和目标必须为不同的有效作品 |
| POST `/api/v1/admin/works/merge` | **K** J `sourceWorkId:id,targetWorkId:id,defaultCoverId:id?,previewToken:s` | 200 合并后的 `Work`，有候选图时须选择有效默认图，否则传 null |

`MergePreview` = `{source:Work,target:Work,mergedAliases:s[],commonCoverIds:id[],candidateDefaultIds:id[],previewToken:s,expiresAt:t}`。源标准名并入目标别名，合并全部图片关联并去重，保留封面 ID。旧作品 ID 持续解析至最终目标。合并时同步处理待归属记录。所有预览凭据仅供当前管理员 5 分钟内对相同资源使用一次，相关数据改变后返回 `409 PREVIEW_STALE` 并重新预览。

<a id="covers"></a>

## 9. 管理后台 · 封面、审核与全库删除

### 9.1 导入与图片资源

| 方法和路径 | 参数 | 成功 |
|---|---|---|
| GET `/api/v1/admin/covers` | Q `workId?:id,state?:CoverState`，分页 | 200 `Page<ManagedCover>` |
| GET `/api/v1/admin/covers/{coverId}` | — | 200 `ManagedCover` |
| GET `/api/v1/admin/covers/{coverId}/image` | Q `size?:Size=STANDARD` | 200 `image/webp`，允许查看下架图片 |
| POST `/api/v1/admin/covers` | **K** F `workId:id,image:binary` | 201 `ManagedCover`，直接关联，重复关联返回 200 已有结果 |
| POST `/api/v1/admin/covers/import` | **K** F 重复的 `image` 文件部件及一个 `workIds` 文本部件，内容为 JSON 字符串数组 | 200 `{items:ImportResult[]}`，按下标一一配对，1–20 张且长度一致。总文件字节不超过 20 MiB |
| PATCH `/api/v1/admin/covers/{coverId}` | J `state:CoverState` | 200 `ManagedCover`，下架或重新公开，影响所有关联作品 |
| GET `/api/v1/admin/covers/{coverId}/deletion-preview` | — | 200 `DeletionPreview`，列出全部影响及替代默认图 |
| DELETE `/api/v1/admin/covers/{coverId}` | H `X-Preview-Token:s` | 200 `{coverId:id,affected:Impact[]}`，全库删除，禁止只从单一作品剔除 |

`CoverState` 为 `PUBLIC` 或 `HIDDEN`。`ManagedCover` = `Cover + {state:CoverState,workIds:id[],defaultFor:id[],sizeBytes:i,sha256:sha}`。`sizeBytes` 和 `sha256` 指标准图。管理员先创建或选择作品再传图。管理页在浏览器内裁剪、转码，提交与用户端相同规格的标准图。管理员无需审核，图片仍需校验。批量请求结构错误整批拒绝，结构正确后逐张独立处理。`ImportResult` = `{index:i,workId:id,coverId:id?,outcome:s,errorCode:s?}`，index 从 0 起，outcome 为 `CREATED`、`REUSED` 或 `FAILED`，失败项带错误码且 coverId 为 null。

`DeletionPreview` = `{coverId:id,affected:Impact[],previewToken:s,expiresAt:t}`。`Impact` = `{workId:id,name:s,wasDefault:b,nextDefaultCoverId:id?}`。删除时复核影响范围。删除或下架默认图后逐作品选最早关联的可用公开图，同时间按 coverId 升序，无候选则 null。重新公开不替换已有默认图。直接删除同时清除所有关联、相关待处理记录、标准图及缩略图。提交成功后旧 ID 不再分发，即使清理文件需要重试。重新上传同一图片不得复活已删 ID。

### 9.2 审核和名称归属

| 方法和路径 | 参数 | 成功 |
|---|---|---|
| GET `/api/v1/admin/submissions` | Q `needsReview?:b,needsMatch?:b`，分页 | 200 `Page<Submission>`，只列当前待处理记录 |
| GET `/api/v1/admin/submissions/{submissionId}` | — | 200 `Submission`，仅审核中允许包含临时提交人信息 |
| GET `/api/v1/admin/submissions/{submissionId}/image` | — | 200 标准图 `image/webp`，仅管理可见 |
| POST `/api/v1/admin/submissions/{submissionId}/resolve` | J `action:s,workId?:id,newWorkName?:WorkName` | 200 `{result:s,workId:id?,coverId:id?}`，result 为 PUBLISHED、REJECTED 或 CANCELLED |

`Submission` = `{submissionId:id,name:s,needsReview:b,needsMatch:b,candidateWorkIds:id[],submittedAt:t,submitter?:{uid:id,username:s}}`。队列列表不返回 submitter，只有待审详情临时提供。action 为 `APPROVE`（需审核）或 `ASSIGN`（仅待归属）时，可通过 workId 选已有作品或 newWorkName 新建，两者互斥，存在归属歧义必须选其一。无歧义时省略两者按名称规则处理。`REJECT` 或 `CANCEL` 不传目标，返回两个 null ID。重复处理已结束记录返回 404。

`APPROVE`、`ASSIGN` 成功时 result 为 `PUBLISHED` 并返回最终的两个 ID。若同图仍处于全库下架状态，返回 `409 STATE_CONFLICT`，不能通过重新贡献恢复公开。

免审不保存贡献者。待审身份仅从认证上下文取得，审核通过、拒绝或撤销时与处理动作一并清除。免审待归属不记录身份。审核日志仅记录管理员，不能从公开图片、操作历史、统计或请求日志重建提交者与封面的对应关系。用户注销不影响已贡献的封面。

<a id="settings"></a>

## 10. 客户端能力、后台概览与设置

| 方法和路径 | 权限 | 参数 | 成功 |
|---|---|---|---|
| GET `/api/v1/config` | 公开 | — | 200 `ClientConfig`，上传前可刷新限制 |
| GET `/api/v1/admin/dashboard` | 管理 | — | 200 `Dashboard` |
| GET `/api/v1/admin/settings` | 管理 | — | 200 `Settings` |
| PATCH `/api/v1/admin/settings` | 管理 | J `Settings` 中至少一个字段，允许显式 null 恢复不限 | 200 更新后的完整 `Settings`。原子校验，省略的字段不变 |

`ClientConfig` = `{registrationEnabled:b,maxBackupBytes:i,maxCoverBytes:i,coverMime:s,coverWidth:i,coverHeight:i,readFormatVersions:i[],writeFormatVersion:i}`。后五项固定为 `image/webp`、600、900、`[1,2]`、2。`maxBackupBytes` 与 Quota.maxFileBytes 同源。

`Dashboard` = `{sampledAt:t,activeUsers:i,disabledUsers:i,deactivatedUsers:i,backupCount:i,backupBytes:i,sharedCount:i,workCount:i,publicCoverCount:i,coverBytes:i,pendingReviewCount:i,pendingMatchCount:i,diskTotalBytes:i?,diskFreeBytes:i?,memoryTotalBytes:i?,memoryAvailableBytes:i?}`。共用图片按实际文件计一次，包含缩略图。无法取得主机指标时返回 null，不伪造零值。

| Settings 字段 | 类型及初始值 | 边界与生效范围 |
|---|---|---|
| `registrationEnabled` | b，true | 仅影响新注册 |
| `defaultUserLevel` | Level，NORMAL | NORMAL 或 TRUSTED，仅影响之后注册的用户 |
| `reviewMode` | s，NONE | NONE 全部免审，NORMAL_ONLY 仅审核普通用户，ALL 审核全部普通和可信用户。管理员直接导入。改变策略不自动处理已有待审记录 |
| `defaultCountLimit` | i?，null | 全局存档份数。null 不限，0 禁止新增 |
| `defaultBytesLimit` | i?，null | 全局存档字节数。null 不限，0 禁止新增 |
| `maxBackupBytes` | i，67108864 | 1–268435456，单个存档的压缩包上限 |
| `maxCoverBytes` | i，1048576 | 1–5242880，单张标准图上限 |
| `minFreeDiskBytes` | i，2147483648 | 至少 268435456，扣除本次及已预留写入后仍要保有的磁盘余量 |
| `maxTemporaryBytes` | i，536870912 | 全部上传临时空间上限，最小 256 MiB |

这些是本契约的启动默认值，账号数量和总容量默认均不限。运维可通过设置调整。上传时分别检查文件大小、临时空间、磁盘余量和账号配额。触发整机保护时暂停新写入，已有下载和删除仍可用。

<a id="releases"></a>

## 11. 管理后台 · Android 版本发布

首期固定 android/stable。暂存区与公开 APK 目录隔离，上传不自动改变用户可见版本。公开查询继续使用第 2 节。

| 方法和路径 | 参数 | 成功 |
|---|---|---|
| GET `/api/v1/admin/releases` | Q `state?:ReleaseState`，分页 | 200 `Page<Release>` |
| GET `/api/v1/admin/releases/current` | — | 200 当前 `Release`，未初始化返回 404 |
| GET `/api/v1/admin/releases/{releaseId}` | — | 200 `Release` |
| POST `/api/v1/admin/releases` | **K** F `file:binary,versionCode:i,versionName:s` | 201 草稿 `Release`，APK 最多 256 MiB，服务器校验包并计算实际大小和 SHA-256 |
| PATCH `/api/v1/admin/releases/{releaseId}` | J `minSupportedVersionCode?:i,minSupportedVersionName?:s,releaseNotes?:s,forceUpdate?:b,forceUpdateMessage?:s` | 200 `Release`，修改草稿或当前正式版的更新策略。当前版立即生效，历史版只读 |
| POST `/api/v1/admin/releases/{releaseId}/publish` | **K** J `expectedCurrentId:id?` | 200 已发布 `Release`。首发传 null，当前版本与预期不符返回 409 |
| DELETE `/api/v1/admin/releases/{releaseId}` | — | 204，仅删除未发布草稿 |

`Release` = `{releaseId:id,state:ReleaseState,createdAt:t,publishedAt:t?,version:VersionInfo}`。`ReleaseState` 为 `DRAFT`、`CURRENT`、`ARCHIVED`。versionCode 为正整数，versionName 由三段十进制版本号组成，如 `3.3.0`，映射至 latestVersionCode 和 latestVersionName。代码和固定文件名分别唯一，下载路径由服务端生成，草稿 URL 不公开可用。最低版本号和名称成对更新，代码须在 1 至当前发布代码之间。草稿默认沿用当前最低版本和策略，首次发布默认最低版本为自身，强制更新为 false，说明和提示默认为空。说明最多 4000 字符，提示最多 500 字符。

发布前校验文件和版本递增。成功后原正式版转历史、固定 URL 仍可下载，版本查询和 latest 一起切换。失败保留原发布状态。只有成功发布的包可从公开路径访问。

历史迁移会在管理端 Release 增加 `packageName:s?` 与 `fileModifiedAt:t?`。导入旧 APK 后状态为 ARCHIVED，createdAt 为导入时间，文件时间单独显示，publishedAt 未知时为 null。旧版没有保存的最低版本、强更开关和提示均为 null。当前正式版及公开版本接口保持原格式。旧记录按 APK 的实际版本代码降序列在原有记录后。

<a id="ops"></a>

## 12. 管理后台 · 日志、备份与一致性检查

| 方法和路径 | 参数 | 成功 |
|---|---|---|
| GET `/api/v1/admin/audit-logs` | Q `adminId?:id,action?:s,from?:t,to?:t,success?:b`，分页 | 200 `Page<Audit>`，起始含、结束不含，按发生时间降序 |
| GET `/api/v1/admin/runtime-logs` | Q `level?:s,q?:s`，分页 | 200 `Page<RuntimeLog> + {memoryOnly:b}`，最近 1000 条内按新到旧筛选 |
| POST `/api/v1/admin/jobs` | **K** J `type:JobType` | 202 `Job`，一次运行一项维护任务 |
| GET `/api/v1/admin/jobs` | Q `type?:JobType,state?:JobState`，分页 | 200 `Page<Job>` |
| GET `/api/v1/admin/jobs/{jobId}` | — | 200 `Job`，运行时按 5 秒间隔查询 |

运行日志仅供管理员使用。每条包含 `occurredAt:t,level:s,message:s`，请求事件另含 `requestId:s,status:i,durationMs:i,errorCode:s`。level 选 INFO、WARN 或 ERROR，q 匹配事件文本、请求路径模板、错误码或请求 ID。memoryOnly 表示最近写文件失败。日志查询本身不生成请求日志。

- `Audit` = `{logId:id,adminId:id,action:s,targetId:id?,occurredAt:t,success:b,errorCode:s?}`，action 为方法和路由模板，如 `DELETE /api/v1/admin/covers/{coverId}`。不返回请求体、凭证、用户图片提交人或私人文件内容。
- `JobType` 为 `BACKUP`（一致性快照并写至预配置机外目标）或 `VERIFY_FILES`（只读核对数据库、文件引用、字节数及校验值）。操作仅使用部署端配置，不接受任意命令、路径或外部目标地址。
- `Job` = `{jobId:id,type:JobType,state:JobState,createdAt:t,startedAt:t?,finishedAt:t?,result:JobResult?,errorCode:s?}`。`JobState` 为 `QUEUED`、`RUNNING`、`SUCCEEDED`、`FAILED`。成功时 `JobResult` 为备份 `{snapshotId:id,sizeBytes:i}` 或检查 `{checked:i,missing:i,orphaned:i,corrupt:i}`。未配置备份目标返回 503。检查不自动删文件。恢复演练在隔离运维环境执行，不提供网页一键覆盖生产数据的接口。

<a id="errors"></a>

## 13. 新接口错误码与客户端处理

| HTTP | code | 处理约定 |
|---|---|---|
| 400 | `INVALID_ARGUMENT` | 缺参、枚举或格式错误，按 fields 提示。错误的分享 ID 走下方 404 |
| 400 | `IDEMPOTENCY_KEY_REQUIRED` | 缺少或无法解析必需的幂等键 |
| 401 | `INVALID_CREDENTIALS`、`SESSION_EXPIRED` | 用户名口令错误或临时密码失效。会话缺失、过期或撤销走 SESSION_EXPIRED，清理本地会话 |
| 403 | `FORBIDDEN`、`ACCOUNT_DISABLED`、`ACCOUNT_DEACTIVATED` | 权限不足或凭证正确但账号不可用，必要时联系管理员 |
| 403 | `PASSWORD_CHANGE_REQUIRED`、`REGISTRATION_CLOSED`、`CONTRIBUTION_DISABLED` | 先改密，或禁用对应入口。访客仍可使用公开接口 |
| 404 | `NOT_FOUND`、`SHARE_UNAVAILABLE` | 资源失效、跨用户访问，或分享不可用。不得提示私有资源是否存在 |
| 409 | `USERNAME_TAKEN`、`NAME_CONFLICT`、`RELEASE_CONFLICT` | 用户名占用、作品同名或版本代码及文件名冲突 |
| 409 | `QUOTA_COUNT_EXCEEDED`、`QUOTA_BYTES_EXCEEDED` | 分别返回 details 中的 `usedCount,limitCount` 或 `usedBytes,limitBytes,incomingBytes`。同时命中时先报告数量，客户端刷新用量 |
| 409 | `DUPLICATE_BACKUP`、`KEY_CONFLICT`、`IN_PROGRESS` | 查看已有记录、修正幂等键或等待重试 |
| 409 | `STATE_CONFLICT`、`WORK_MERGED`、`PREVIEW_STALE`、`JOB_BUSY` | 刷新状态、切换至主 ID、重做预览或等待任务结束 |
| 413 | `FILE_TOO_LARGE` | `details.maxBytes` 给出单文件、解压项或批次上限 |
| 415 | `UNSUPPORTED_MEDIA_TYPE` | 修正 Content-Type、文件格式或图片编码 |
| 422 | `INVALID_ARCHIVE`、`INVALID_MANIFEST`、`UNSUPPORTED_FORMAT_VERSION`、`INVALID_BACKUP_TYPE`、`CHECKSUM_MISMATCH` | 按文件结构、元数据、版本、类型、校验错误分别提示，禁止自动降级类型 |
| 422 | `INVALID_IMAGE`、`INVALID_APK` | 图片无法解码或尺寸不符，APK 包校验失败 |
| 429 | `RATE_LIMITED` | 响应头 `Retry-After` 以秒计，按提示等待 |
| 500 | `INTERNAL_ERROR` | 提供 requestId 排查，隐藏服务器路径与内部错误 |
| 503 | `UPLOAD_BUSY`、`BACKUP_TARGET_UNAVAILABLE` | 临时空间或处理资源不足时按 Retry-After 重试，备份目标未配置时由运维处理 |
| 507 | `STORAGE_LOW` | 整机磁盘保护已触发，提示暂停上传，禁止紧密重试 |

初始限频按滚动窗口执行。注册每来源 IP 每小时 10 次，登录失败按账号和 IP 组合每 10 分钟 10 次，访客分享查询与下载每 IP 每分钟合计 30 次，存档上传和封面贡献每账号各每分钟 10 次。限频状态短期保存，不包含封面 ID 或图片内容。部署反向代理时只信任已配置代理的转发信息。

<a id="tests"></a>

## 14. 后端独立验收与交付

以下是交付前必须执行的场景，文档编写阶段不代表已有测试通过。

| 场景 | 请求顺序与判定 |
|---|---|
| 兼容 | 查版本、下载 latest 和指定 APK、HEAD、Range。上传草稿不影响旧客户端，发布成功才切换 |
| 账号 | 注册 → 登录 → 管理员重置 → 旧会话失效 → 临时口令登录 → 改密 → 重新登录。禁用和注销分别走对应恢复接口，已关闭共享不自动恢复 |
| 文件协议 | 用脱敏 v1 完整包及两类 v2 包上传，改名不影响时间。v2 缺类型或哈希不符拒绝。整包下载哈希一致 |
| 配额与并发 | 全局不限、个人继承、个人 0、恰好满额、管理员降额、删除释放。两个请求争用最后一个名额只成功一份，同键重放不重复计数 |
| 游客访问 | 共享上传 → 无登录预览 → 关闭后下载失败 → 重开 → 重置 → 旧 ID 失败、新 ID 成功。检查预览、文件名及日志无私人元数据 |
| 封面 | 仅传 name 和 image，免审不记录身份，审核时可查看，完成后清除。多名称匹配由后台分配，注销不影响已公开资源 |
| 图片复用 | A、B 共用默认图，只有 A 有备选图。预览后删除，A 改用备选，B 默认图为 null。旧图片各尺寸不可访问，批量解析返回正确回退 |
| 运维 | 电脑及手机浏览器完成用户、存档、图片、发布管理。隔离环境中校验备份、恢复、磁盘保护与限流 |

交付给 Android 的材料包括实测根地址、本文的实现核对版、成功与失败样例、三类脱敏存档和校验值、图片上传样本以及已知限制。登录密钥、生产密码和真实用户数据不得写入文档。
