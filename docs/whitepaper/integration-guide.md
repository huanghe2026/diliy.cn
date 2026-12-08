---
title: "GyID 开发者接入指南"
layout: default
---

# GyID 开发者接入指南

v1.0 · 2026-12-08

> GyID 是什么、为什么这么设计，见同目录下的 [README.html 白皮书](./README.html)。
> 本指南只回答「我怎么把 GyID 接进我的应用」。

---

## 目录

1. [快速上手](#1-快速上手)
2. [协议总览](#2-协议总览)
3. [端点详解（带 curl 示例）](#3-端点详解带-curl-示例)
4. [三入口集成步骤](#4-三入口集成步骤)
5. [因子值规范](#5-因子值规范)
6. [错误码](#6-错误码)
7. [服务端部署（最少需要的）](#7-服务端部署最少需要的)
8. [生产注意事项](#8-生产注意事项)
9. [FAQ](#9-faq)

---

## 1. 快速上手

GyID 暴露 3 个 HTTP 端点。最短的路径是：

```bash
# 第一步：init — 告诉服务器你是谁，拿到 session_id + challenge
curl -X POST https://your-api.com/api/v1/auth/gyid-init \
  -H "Content-Type: application/json" \
  -d '{"username": "alice"}'

# → {"session_id":"sess-0x...","challenge":"<base64>","expires_in":120,...}

# 第二步：complete — 带着 challenge 回来，把你能采集到的因子都交上来
curl -X POST https://your-api.com/api/v1/auth/gyid-complete \
  -H "Content-Type: application/json" \
  -d '{
    "session_id": "...from-init...",
    "challenge": "...from-init...",
    "username":   "alice",
    "entry_type": "web",
    "factors": {
      "browser_fp":   "<你自己算的 64+ 字符 hex>",
      "gps":          "-37.8123,144.9678",
      "device_uuid":  "<localStorage 里的 UUID>"
    }
  }'

# → {"gyid":"341c2ee6c02bcfbb32130205fceaa133","confidence":0.70,
#    "session_token":"<JWT>","new_binding":true,"need_challenge":false,...}

# 第三步（可选）：用 JWT 查 "我"
curl https://your-api.com/api/v1/auth/me \
  -H "Authorization: Bearer <session_token>"

# → {"username":"alice","gyid":"...","bindings":[...]}
```

就这么多。没有握手、没有 WebAuthn、没有硬件 key。

---

## 2. 协议总览

### 2.1 端点一览

| 方法 | 路径 | 鉴权 | 作用 |
|---|---|---|---|
| POST | `/api/v1/auth/gyid-init` | 无 | 初始化会话，返回 session_id + challenge |
| POST | `/api/v1/auth/gyid-complete` | 无（challenge 保护） | 提交因子，换取 GyID + JWT |
| GET  | `/api/v1/auth/me` | Bearer JWT | 查询当前用户的所有已知 binding |

### 2.2 两阶段流程

```
客户端                          服务端
  │                              │
  │  ──POST /gyid-init────────►  │
  │  {username}                  │  校验 username 白名单
  │                              │  预录 src_ip + UserAgent
  │                              │  生成 session_id + challenge (TTL 120s)
  │  ◄──{session_id, challenge}── │
  │                              │
  │  (采集因子)                  │
  │                              │
  │  ──POST /gyid-complete────►  │
  │  {session_id, challenge,     │  1. 校验 challenge（一次性消费）
  │   username, factors,         │  2. 合并 src_ip + UA + 客户端因子
  │   entry_type}                │  3. 规范化 → HMAC-SHA256 → GyID
  │                              │  4. 查/建 registry → 写 binding
  │                              │  5. 签发 JWT
  │  ◄──{gyid, confidence,       │
  │      session_token,          │
  │      new_binding, ...}       │
```

**challenge 一次性消费**：complete 成功后立即从服务端 map 删除，
第二次 complete 同样的 session_id+challenge 直接返回 401。
challenge TTL 120 秒，过期返回 419。

### 2.3 不做什么

- ❌ 不要求 HTTPS 之外的传输加密协议（但你应该开 HTTPS）
- ❌ 不要求客户端预注册 credential
- ❌ 不强制任何因子（**因子缺失不阻塞登录**）
- ❌ 不支持服务端主动 push
- ❌ 不做 challenge 后触发的二次验证（当前版本 `need_challenge=true` 只是返回字段）

---

## 3. 端点详解（带 curl 示例）

### 3.1 POST `/api/v1/auth/gyid-init`

**请求**：

```json
{
  "username": "alice"
}
```

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `username` | string | ✅ | 2-64 字符，白名单 `[a-z0-9][a-z0-9._-]{1,63}` |

**200 响应**：

```json
{
  "session_id":       "sess-1733600000000-0a1b2c3d4e5f6a7b",
  "challenge":        "SGVsbG8gV29ybGQh...",
  "expires_in":       120,
  "required_factors": ["browser_fp"],
  "optional_factors": ["gps", "photo_exif_gps", "device_uuid"],
  "entry_type":       "web"
}
```

| 字段 | 说明 |
|---|---|
| `session_id` | 服务器生成，complete 时必须原样带回 |
| `challenge` | 16 字节随机数的 base64，complete 时必须原样带回 |
| `expires_in` | challenge 有效期（秒）。到期 complete 返回 419 |
| `required_factors` | **实际上不强制**，只是 API 建议的最小因子集。缺失不会导致 400，只会导致 confidence 降低。这一点和字段名有出入，注意 |
| `optional_factors` | 可选因子建议 |
| `entry_type` | 服务器记录的入口类型 |

**错误**：

| HTTP | 场景 |
|---|---|
| 400 | username 为空 / 超长 / 含非法字符（`'` `;` `--` 等） |
| 405 | 非 POST |

**curl 示例**：

```bash
curl -sS -X POST https://api.yourdomain.com/api/v1/auth/gyid-init \
  -H "Content-Type: application/json" \
  -d '{"username":"alice"}' | jq .
```

### 3.2 POST `/api/v1/auth/gyid-complete`

**请求**：

```json
{
  "session_id": "sess-...from-init...",
  "challenge":  "...from-init...",
  "username":   "alice",
  "entry_type": "web",
  "factors": {
    "browser_fp":   "8f2c63f87eb752abb25cd88c37733d2a",
    "device_uuid":  "550e8400-e29b-41d4-a716-446655440000",
    "gps":          "-37.8123,144.9678"
  }
}
```

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `session_id` | string | ✅ | init 返回的值 |
| `challenge`  | string | ✅ | init 返回的值，**必须和 session_id 成对出现** |
| `username`   | string | ✅ | 必须和 init 时一致（大小写会被 trim + lower） |
| `entry_type` | string | ⚠️ | `web` / `mobile` / `ios` / `android`；不传默认 `web` |
| `factors`    | object | ❌ | 任意 string→string 键值对；见 [§5 因子值规范](#5-因子值规范) |

**200 响应**：

```json
{
  "status":         "ok",
  "gyid":           "341c2ee6c02bcfbb32130205fceaa133",
  "confidence":     0.70,
  "entry_type":     "web",
  "factor_count":   5,
  "new_binding":    true,
  "session_token":  "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
  "session_expires": 3600,
  "need_challenge": false,
  "geoyuan_user_id": 28
}
```

| 字段 | 说明 |
|---|---|
| `gyid` | 32 位 hex，**同一 username + 同一因子集永远相同** |
| `confidence` | 0–1，所有因子权重之和 + entry bonus |
| `entry_type` | 服务器记录的入口类型（`web` / `mobile` / `ssh`） |
| `factor_count` | 参与哈希的因子数（服务器端自动加 src_ip + UA） |
| `new_binding` | 本次是否首次见到这个 gyid |
| `session_token` | HS256 JWT，带 `gyid` / `username` / `user_id` / `confidence` / `entry_type` / `exp=now+3600` |
| `session_expires` | 秒，token 有效期 |
| `need_challenge` | confidence < 0.50 时为 true，未来会触发二次验证（当前版本只返回，不阻塞） |
| `geoyuan_user_id` | 你的用户 ID；新用户第一次登录时服务端自动创建占位 user |

**错误**：

| HTTP | 场景 |
|---|---|
| 400 | body 解析失败 / 必填字段缺失 |
| 401 | challenge 找不到（已消费 / session_id 不存在） / challenge 不匹配 / username 和 init 时不一致 |
| 419 | challenge 过期（≥ 120s 未 complete） |
| 500 | 服务器内部错误（DB / HMAC / JWT） |

**curl 示例**：

```bash
# 先 init 拿到 session_id + challenge
INIT=$(curl -sS -X POST https://api.yourdomain.com/api/v1/auth/gyid-init \
  -H "Content-Type: application/json" \
  -d '{"username":"alice"}')
SID=$(echo "$INIT" | jq -r .session_id)
CHAL=$(echo "$INIT" | jq -r .challenge)

# complete
curl -sS -X POST https://api.yourdomain.com/api/v1/auth/gyid-complete \
  -H "Content-Type: application/json" \
  -d "{
    \"session_id\": \"$SID\",
    \"challenge\":  \"$CHAL\",
    \"username\":   \"alice\",
    \"entry_type\": \"web\",
    \"factors\": {
      \"browser_fp\":  \"8f2c63f87eb752abb25cd88c37733d2a\",
      \"device_uuid\": \"550e8400-e29b-41d4-a716-446655440000\",
      \"gps\":         \"-37.8123,144.9678\"
    }
  }" | jq .
```

### 3.3 GET `/api/v1/auth/me`

**鉴权**：`Authorization: Bearer <session_token>`

**200 响应**：

```json
{
  "username":   "alice",
  "gyid":       "341c2ee6c02bcfbb32130205fceaa133",
  "user_id":    28,
  "entry":      "web",
  "confidence": 0.70,
  "bindings": [
    {
      "gyid":        "341c2ee6c02bcfbb32130205fceaa133",
      "entry_type":  "web",
      "confidence":  0.70,
      "factor_count": 5,
      "first_seen":  "2026-12-08T01:59:50Z",
      "last_seen":   "2026-12-08T01:59:50Z"
    }
  ]
}
```

`bindings` 包含这个 username 已知的所有 GyID，按置信度降序。
同一条 binding 的 `last_seen` 会在同一入口重复登录时刷新。

**错误**：

| HTTP | 场景 |
|---|---|
| 401 | 没带 `Authorization` / JWT 过期 / JWT 签名无效 / `alg:none` 攻击 |

---

## 4. 三入口集成步骤

### 4.1 Web 前端（浏览器）

> 本项目已实现一份可直接用的零依赖库：
> [`public/gyid-client.js`](https://github.com/huanghe2026/diliy.cn/blob/main/public/gyid-client.js)（11.7KB）

**HTML**：

```html
<script src="https://yourdomain.com/gyid-client.js" defer></script>

<script>
  async function onLogin() {
    const result = await window.GyID.login("alice", { gps: true });
    if (!result.ok) {
      // GyID 失败不阻塞你的业务登录；或者给用户重试选项
      console.warn("GyID failed:", result.error);
      return;
    }
    // result.gyid → 32 hex
    // result.confidence → 0-1
    // result.token → JWT，自动写入 cookie 'gyid_token' 和 localStorage 兜底
    console.log("GyID ok:", result.gyid, result.confidence);
  }
</script>
```

**浏览器库内部做了什么**：

| 步骤 | 实现 |
|---|---|
| device_uuid | localStorage 首次生成随机 UUID |
| browser_fp | Canvas 字体渲染 + WebGL vendor/renderer + Screen 宽高色深 + UserAgent + Timezone → SHA256 |
| gps | `navigator.geolocation.getCurrentPosition()`，需要用户授权 |
| src_ip | **不采集**——服务器从 `X-Forwarded-For` 读（Nginx 代理后） |

**手动采集 GPS 的伪代码**：

```javascript
function getGPS() {
  return new Promise((resolve) => {
    if (!navigator.geolocation) return resolve(null);
    navigator.geolocation.getCurrentPosition(
      pos => resolve(
        pos.coords.latitude.toFixed(4).slice(0,7) + "," +
        pos.coords.longitude.toFixed(4).slice(0,8)
      ),
      () => resolve(null),     // 用户拒绝 → 返回 null
      { timeout: 5000 }
    );
  });
}
```

### 4.2 SSH 客户端

> SSH 入口 **不走 HTTP**——它走独立的 SSH 协议。你只需要确保：
> 1. 客户端用密钥登录（密码登录不会有 `ssh_pubkey_fp` 因子，confidence 会低）
> 2. 服务器端 `geoyuan-ssh.service` 跑起来

```bash
ssh samhuang@ssh.yourdomain.com -i ~/.ssh/id_ed25519
```

SSH 入口的因子由服务器端直接从协议层拿：

- `src_ip` → TCP 连接的源 IP
- `ssh_pubkey_fp` → SSH 协商结束后的公钥指纹
- `hostname` → 源 IP 的反向 DNS（可选，失败不阻塞）

新用户第一次 SSH 登录时，服务端会自动在 `users` 表里创建一条占位记录（username + 短随机 fp + 默认 locale），无需预先注册。

### 4.3 Mobile SDK（iOS / Android）

SDK 代码位置：
- iOS Swift: [`gyid-mobile/ios/`](https://github.com/huanghe2026/diliy.cn/tree/main/gyid-mobile/ios)
- Android Kotlin: [`gyid-mobile/android/`](https://github.com/huanghe2026/diliy.cn/tree/main/gyid-mobile/android)

**iOS 关键因子**：

| 因子 | API | 权限 |
|---|---|---|
| device_check | `DeviceCheck.DCAppAttestGenerator` | 需要 Apple 后台配置 App Attest |
| device_id (IDFV) | `UIDevice.current.identifierForVendor` | 无 |
| gps | `CLLocationManager` | NSLocationWhenInUseUsageDescription |
| photo_exif_gps | `PHPhotoLibrary` + `PHAssetResourceData` | NSPhotoLibraryUsageDescription |
| src_ip | 服务器端 | — |

**Android 关键因子**：

| 因子 | API | 权限 |
|---|---|---|
| device_check | `PlayIntegrity` | 需 Google Play Console 配置 |
| device_id | `Settings.Secure.ANDROID_ID` | 无 |
| gps | `FusedLocationProviderClient` | ACCESS_FINE_LOCATION |
| bssid | `WifiManager.getConnectionInfo()` | ACCESS_WIFI_STATE |
| photo_exif_gps | `MediaStore` + `ExifInterface` | READ_MEDIA_IMAGES (Android 13+) |

**iOS 接入伪代码**：

```swift
// iOS Swift
import GeoyuanGyID

let client = GyIDAPIClient(baseURL: "https://api.yourdomain.com")

func login(username: String) async throws -> GyIDResult {
    var factors = try await GyIDCollector.collect()  // 采所有能采的
    factors["device_uuid"] = UUID().uuidString.lowercased()  // 本地持久化

    let initResp = try await client.initiate(username: username)
    let result   = try await client.complete(
        sessionID:  initResp.sessionID,
        challenge:  initResp.challenge,
        username:   username,
        factors:    factors,
        entryType:  .mobile   // 或 .ios
    )
    return result
}
```

**Android 接入伪代码**：

```kotlin
// Android Kotlin
val client = GyIDAPIClient("https://api.yourdomain.com")

suspend fun login(username: String): GyIDResult {
    val factors = GyIDCollector.collect(context)
    val initResp = client.initiate(username)
    return client.complete(
        sessionId = initResp.sessionId,
        challenge = initResp.challenge,
        username  = username,
        factors   = factors + ("device_uuid" to getOrCreateUUID()),
        entryType = "mobile"
    )
}
```

---

## 5. 因子值规范

服务端会对所有因子做规范化——你**不需要**在客户端做同样的规范化，但了解它能帮你理解为什么某些看似不同的值会算出同一个 GyID。

| 因子 | 规范化规则 | 示例 |
|---|---|---|
| `src_ip` | IPv4 手动去前导零；IPv6 保持标准压缩格式 | `"192.168.001.010"` → `"192.168.1.10"` |
| `gps` | 字符串截断到 4 位小数，**不用四舍五入** | `"-37.812399,144.967899"` → `"-37.8123,144.9678"` |
| `ssh_pubkey_fp` | 统一小写 + 带冒号前缀 | `"SHA256:AAA..."` → `"sha256:aaa..."` |
| `browser_fp` | **不规范化**——客户端输出 hex，直接用 | 64+ chars hex |
| `device_uuid` / `IDFV` / `ANDROID_ID` | trim + lower | 原样 |
| `hostname` / `bssid` / `photo_exif_gps` | trim | 原样 |

### GPS 截断到 4 位小数 ≈ 11 米精度。

### 所有因子参与 HMAC 之前，会先按 `key=value` 格式拼起来，再按 key 名排序。顺序不影响哈希。

### 因子缺失时**不省略 key，而是 key 存在 value 为空字符串**也可以——但更干净的做法是直接不传这个 key。

**推荐**：能采到的才传，采不到的（GPS 被拒绝、相册无权限、DeviceCheck 失败）直接 omit。

---

## 6. 错误码

API 用标准 HTTP 状态码 + 统一错误体：

```json
{"error": "human-readable message"}
```

| 状态码 | 场景 | 客户端行为 |
|---|---|---|
| **400** | 请求格式错 / 必填字段缺 / username 非法 | 提示用户修正参数 |
| **401** | challenge 找不到 / 不匹配 / username 不匹配 / JWT 无效 | 重新 init → complete |
| **405** | 方法错（GET 当 POST） | 改 HTTP 方法 |
| **419** | challenge 过期（120s 没 complete） | 重新 init → complete |
| **500** | 服务器内部错误（DB / HMAC / JWT） | 记录日志，稍后重试；可能需要运维介入 |

---

## 7. 服务端部署（最少需要的）

### 7.1 两个二进制

| 二进制 | 职责 | 监听 | 依赖 |
|---|---|---|---|
| `geoyuan-ssh` | SSH 入口（:22） | :22 (TCP) | `gyid_master.key`、`geoyuan.db` |
| `geoyuan-api` | HTTP API（:3002） | :3002 (HTTP) | `gyid_master.key`、`geoyuan.db` |

### 7.2 共享数据目录

```
/opt/geoyuan-ssh/data/
  ├─ geoyuan.db          (SQLite WAL)
  ├─ geoyuan.db-shm
  ├─ geoyuan.db-wal
  ├─ gyid_master.key     (32 bytes, chmod 600)
  └─ ssh_host_ed25519_key (SSH 入口需要)
```

**关键**：两个二进制**必须读同一个 `gyid_master.key`**。
API 的 systemd 用 `GEOYUAN_DATA_DIR=/opt/geoyuan-ssh/data` 环境变量实现。

### 7.3 构建

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags='-s -w' \
  -o /tmp/geoyuan-ssh ./ssh/main.go \
  -o /tmp/geoyuan-api ./ssh/cmd/api/main.go
```

### 7.4 systemd 片段

`/etc/systemd/system/geoyuan-api.service`：

```ini
[Unit]
Description=Geoyuan GyID API
After=network.target

[Service]
Type=simple
User=geoyuan
Group=geoyuan
Environment="GEOYUAN_DATA_DIR=/opt/geoyuan-ssh/data"
ExecStart=/opt/geoyuan-api/geoyuan-api
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
```

`/etc/systemd/system/geoyuan-ssh.service`（简化版）：

```ini
[Unit]
Description=Geoyuan GyID SSH
After=network.target

[Service]
Type=simple
User=geoyuan
Group=geoyuan
Environment="GEOYUAN_DATA_DIR=/opt/geoyuan-ssh/data"
ExecStart=/opt/geoyuan-ssh/geoyuan-ssh
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
```

### 7.5 Nginx 反向代理

```nginx
server {
    listen 443 ssl http2;
    server_name yourdomain.com;

    # GyID 两阶段 API
    location /api/v1/auth/ {
        proxy_pass http://127.0.0.1:3002;
        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 30s;
    }

    # 原有 quiz API 继续走
    location /api/ {
        proxy_pass http://127.0.0.1:3002;
        ...
    }

    # 前端静态
    root /var/www/html/yourdomain;
}
```

**注意**：`X-Forwarded-For` 必须正确转发——API 用它读 src_ip。
如果你的 Nginx 前面还有一层 CDN，确保 CDN 也转发/追加这个 header。

---

## 8. 生产注意事项

### 8.1 master key 权限

```bash
chown geoyuan:geoyuan /opt/geoyuan-ssh/data/gyid_master.key
chmod 600 /opt/geoyuan-ssh/data/gyid_master.key
```

**绝对不要** commit 进 git，**绝对不要** 放到任何镜像或环境变量里。

### 8.2 username 白名单

当前白名单是 `[a-z0-9][a-z0-9._-]{1,63}`。如果你要支持中文用户名，改 `validUsername` 正则（`cmd/api/main.go`），同时考虑 HMAC 输入的 Unicode 规范化（用 `golang.org/x/text/unicode/norm.NFKC`）。

### 8.3 CORS

当前 Nginx 层没做 CORS，API 自己包了一层（`Access-Control-Allow-Origin: *`）。如果你的前端和 API 不同 origin，要么在 Nginx 层限制为你的前端域名，要么改 API 的 cors() 函数。

### 8.4 challenge TTL 调参

当前 TTL=120s。如果你的网络延迟高（比如跨境），可以加大到 180-300s。
但 TTL 越长，内存里 challenge map 里积累的未消费条目越多——
`cleanupLoop` 每分钟扫一次清理过期条目，内存不会持续泄漏，
但 TTL 拉长会让峰值内存上升。

### 8.5 rate limiting

当前**没有显式 rate limiting**。一个激进用户可以一秒钟发几百次 init
（每次消耗少量内存）。如果你要限流，建议放在 Nginx 层：

```nginx
limit_req_zone $binary_remote_addr zone=gyid_init:10m rate=30r/m;

location /api/v1/auth/gyid-init {
    limit_req zone=gyid_init burst=5 nodelay;
    proxy_pass http://127.0.0.1:3002;
}
```

### 8.6 SQLite WAL 备份

SQLite WAL 模式下的备份**不能只复制 `geoyuan.db`**——要连 `-wal` 和 `-shm` 一起，
或者先 `PRAGMA wal_checkpoint(TRUNCATE)` 再复制。
推荐每天做一次：

```bash
# systemd timer / cron 都可以
sqlite3 /opt/geoyuan-ssh/data/geoyuan.db \
  "PRAGMA wal_checkpoint(TRUNCATE);"

cp /opt/geoyuan-ssh/data/geoyuan.db \
   /backup/geoyuan-$(date +%F-%H%M).db
```

### 8.7 日志脱敏

API 日志只打印 `gyid=前12位`，**从不打印完整 32 位、从不打印 master key**。
如果你自己加日志，保持这个习惯。

---

## 9. FAQ

### Q1: 为什么 GyID 是 32 位 hex？为什么不用 UUID？

HMAC-SHA256 输出 32 字节，取前 16 字节 = 128 bit = 32 hex chars。
这个长度在碰撞概率（birthday paradox，需要 2^64 对才有 50% 碰撞概率）
和人类可读性之间是个合理的点。换成 UUID v4 或 v5 都可以——
但 HMAC 自带的"输入相同→输出相同，输入微变→输出雪崩"特性，
正好是我们想要的身份稳定性。

### Q2: 我能不能预先注册一个 username？

**不需要**。第一次用这个 username 登录时，服务端自动：
1. `gyid_registry` INSERT username + user_id（new）
2. `users` INSERT 占位用户（username + 短随机 fp）
3. `gyid_binding` INSERT 第一条 binding

所以"注册"和"第一次登录"是同一回事。

### Q3: 同一个 username 从 Web 和 Mobile 登录，GyID 相同吗？

**看因子集**。如果 Web 和 Mobile 传的**共享因子完全一致**，
v2 设计下 GyID 相同（entry 不进哈希）。但实际中 Web 和 Mobile
采集的因子**天然不同**（Web 有 browser_fp，Mobile 有 DeviceCheck），
所以通常会算出**不同的 GyID**，对应两条不同的 binding。
这是设计行为，不是 bug。

### Q4: confidence 到 ChallengeThreshold (0.50) 以下会怎样？

当前版本 complete 返回 `"need_challenge": true` 但**不阻塞登录**。
未来会接上二次验证（邮件 OTP / DeviceCheck 第二因子 / 已登录设备推送确认）。
现在这个字段只是告诉你"这个登录比较可疑"。

### Q5: 用户换了浏览器 / 清了 localStorage，会怎样？

device_uuid 会变 → 因子集变 → 算出新 GyID → 新 binding。
旧 binding 的 `last_seen` 不再刷新，不会被自动删除，
但也不会再"活"过来。这和"换了手机"一样——同一个 username，
新设备，新 binding。

### Q6: GyID 泄露了怎么办？

GyID 本身是 HMAC 输出，没有密钥就没法伪造，所以**泄露一个 GyID 无法直接被用来登录**。
但拿到某个用户的 GyID 可以被用来做**信息采集**：遍历你看到的 GyID 列表，
看某个 username 有没有某个 entry 的绑定。这是低敏感度的信息泄露。

如果 master key 泄露 → 立刻换 key + 清空所有 binding + 强制所有用户重新登录。

### Q7: 我能把 GyID 接到我的应用里，而不是 Geoyuan 的服务器？

可以。服务端代码全开源：
- Go 核心库：`ssh/internal/gyid/`
- Store：`ssh/internal/store/`
- API 框架：`ssh/cmd/api/main.go` （你可以替换 mux 为 gin/echo/fiber）
- 数据库：SQLite 单表 schema，迁移到 PostgreSQL / MySQL 只需要改 Store 层
- master key：换 key 只需要替换文件，不需要密码重置

---

## 许可证

本接入指南及其关联的白皮书、参考实现、API 规范、测试计划
和部署脚本受双层许可证约束——完整条款见
[LICENSE](./LICENSE)（与本文件同目录）。

- **非商业用途**：CC BY-NC-ND 4.0 International Public License，免费
- **商业用途**：**必须付费 + 与作者签署书面商业许可协议**，无论规模大小
  （见 LICENSE § 二、三）。商业许可不产生免费再授权权。

商业许可申请 / 询价 → 通过项目仓库的 Issue 或 PR 联系作者。

---

*GyID v2 · 动态身份 · 无需密码*
*Copyright © 2026 Sam Huang, Geoyuan Project. All rights reserved.*
