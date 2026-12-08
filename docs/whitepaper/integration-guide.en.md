---
title: "GyID Developer Integration Guide"
layout: default
---

# GyID Developer Integration Guide

v1.0 · 2026-12-08

> What GyID is and why it's designed this way, see the whitepaper at
> [README.html](./README.html). This guide only answers "how do I plug GyID into my app".

---

## Table of Contents

1. [Quick Start](#1-quick-start)
2. [Protocol Overview](#2-protocol-overview)
3. [Endpoint Reference (with curl examples)](#3-endpoint-reference-with-curl-examples)
4. [Three-Entry Integration Steps](#4-three-entry-integration-steps)
5. [Factor Value Specifications](#5-factor-value-specifications)
6. [Error Codes](#6-error-codes)
7. [Server Deployment (Minimum Requirements)](#7-server-deployment-minimum-requirements)
8. [Production Notes](#8-production-notes)
9. [FAQ](#9-faq)

---

## 1. Quick Start

GyID exposes 3 HTTP endpoints. The shortest path is:

```bash
# Step 1: init — tell server who you are, get session_id + challenge
curl -X POST https://your-api.com/api/v1/auth/gyid-init \
  -H "Content-Type: application/json" \
  -d '{"username": "alice"}'

# → {"session_id":"sess-0x...","challenge":"<base64>","expires_in":120,...}

# Step 2: complete — come back with the challenge, submit every factor you can collect
curl -X POST https://your-api.com/api/v1/auth/gyid-complete \
  -H "Content-Type: application/json" \
  -d '{
    "session_id": "...from-init...",
    "challenge": "...from-init...",
    "username":   "alice",
    "entry_type": "web",
    "factors": {
      "browser_fp":   "<your computed 64+ char hex>",
      "gps":          "-37.8123,144.9678",
      "device_uuid":  "<localStorage UUID>"
    }
  }'

# → {"gyid":"341c2ee6c02bcfbb32130205fceaa133","confidence":0.70,
#    "session_token":"<JWT>","new_binding":true,"need_challenge":false,...}

# Step 3 (optional): look up "me" with the JWT
curl https://your-api.com/api/v1/auth/me \
  -H "Authorization: Bearer <session_token>"

# → {"username":"alice","gyid":"...","bindings":[...]}
```

That's it. No handshake, no WebAuthn, no hardware key.

---

## 2. Protocol Overview

### 2.1 Endpoint Summary

| Method | Path | Auth | Purpose |
|---|---|---|---|
| POST | `/api/v1/auth/gyid-init` | None | Initialize session, return session_id + challenge |
| POST | `/api/v1/auth/gyid-complete` | None (challenge-protected) | Submit factors, receive GyID + JWT |
| GET  | `/api/v1/auth/me` | Bearer JWT | Query all known bindings for current user |

### 2.2 Two-Phase Flow

```
Client                         Server
  │                              │
  │  ──POST /gyid-init────────►  │
  │  {username}                  │  Validate username whitelist
  │                              │  Pre-record src_ip + UserAgent
  │                              │  Generate session_id + challenge (TTL 120s)
  │  ◄──{session_id, challenge}── │
  │                              │
  │  (Collect factors)           │
  │                              │
  │  ──POST /gyid-complete────►  │
  │  {session_id, challenge,     │  1. Validate challenge (one-time consumption)
  │   username, factors,         │  2. Merge src_ip + UA + client factors
  │   entry_type}                │  3. Canonicalize → HMAC-SHA256 → GyID
  │                              │  4. Look up/create registry → write binding
  │                              │  5. Sign JWT
  │  ◄──{gyid, confidence,       │
  │      session_token,          │
  │      new_binding, ...}       │
```

**Challenge is one-time consumption**: immediately deleted from server map after successful
complete. A second complete with the same session_id+challenge returns 401.
Challenge TTL is 120 seconds; expired complete returns 419.

### 2.3 What We Don't Do

- ❌ No encryption protocol beyond HTTPS (but you should enable HTTPS)
- ❌ No client-side pre-registration of credentials
- ❌ No enforced factors (**missing factors do not block login**)
- ❌ No server-initiated push
- ❌ No post-challenge secondary verification (`need_challenge=true` is just a return field)

---

## 3. Endpoint Reference (with curl examples)

### 3.1 POST `/api/v1/auth/gyid-init`

**Request**:

```json
{
  "username": "alice"
}
```

| Field | Type | Required | Description |
|---|---|---|---|
| `username` | string | ✅ | 2-64 characters, whitelist `[a-z0-9][a-z0-9._-]{1,63}` |

**200 Response**:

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

| Field | Description |
|---|---|
| `session_id` | Server-generated; must be returned verbatim in complete |
| `challenge` | base64 of 16 random bytes; must be returned verbatim in complete |
| `expires_in` | Challenge TTL in seconds; expired complete returns 419 |
| `required_factors` | **Not actually enforced** — just API's suggested minimum set. Missing any factor returns 400. Lower confidence only. There is a discrepancy here between field name and behavior. |
| `optional_factors` | Suggested optional factors |
| `entry_type` | Server-recorded entry type |

**Errors**:

| HTTP | Scenario |
|---|---|
| 400 | Username empty / too long / illegal characters (`'` `;` `--`, etc.) |
| 405 | Not POST |

**curl example**:

```bash
curl -sS -X POST https://api.yourdomain.com/api/v1/auth/gyid-init \
  -H "Content-Type: application/json" \
  -d '{"username":"alice"}' | jq .
```

### 3.2 POST `/api/v1/auth/gyid-complete`

**Request**:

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

| Field | Type | Required | Description |
|---|---|---|---|
| `session_id` | string | ✅ | Value from init |
| `challenge`  | string | ✅ | Value from init; **must pair with session_id** |
| `username`   | string | ✅ | Must match init (case trimmed + lower) |
| `entry_type` | string | ⚠️ | `web` / `mobile` / `ios` / `android`; defaults to `web` if omitted |
| `factors`    | object | ❌ | Arbitrary string→string key-value pairs; see [§5](#5-factor-value-specifications) |

**200 Response**:

```json
{
  "status":          "ok",
  "gyid":            "341c2ee6c02bcfbb32130205fceaa133",
  "confidence":      0.70,
  "entry_type":      "web",
  "factor_count":    5,
  "new_binding":     true,
  "session_token":   "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
  "session_expires": 3600,
  "need_challenge":  false,
  "geoyuan_user_id": 28
}
```

| Field | Description |
|---|---|
| `gyid` | 32 hex chars; **same username + same factors always produce the same GyID** |
| `confidence` | 0-1, sum of all factor weights + entry bonus |
| `entry_type` | Server-recorded entry type (`web` / `mobile` / `ssh`) |
| `factor_count` | Factors participating in hash (server auto-adds src_ip + UA) |
| `new_binding` | First time this GyID was seen |
| `session_token` | HS256 JWT with `gyid` / `username` / `user_id` / `confidence` / `entry_type` / `exp=now+3600` |
| `session_expires` | Token validity in seconds |
| `need_challenge` | true when confidence < 0.50; future will trigger secondary verification (current version only returns, does not block) |
| `geoyuan_user_id` | Your user ID; first login auto-creates placeholder user |

**Errors**:

| HTTP | Scenario |
|---|---|
| 400 | Body parse failed / required field missing |
| 401 | Challenge not found (already consumed / session_id does not exist) / challenge mismatch / username mismatch |
| 419 | Challenge expired (≥120s before complete) |
| 500 | Server internal error (DB / HMAC / JWT) |

**curl example**:

```bash
# First init to get session_id + challenge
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

**Auth**: `Authorization: Bearer <session_token>`

**200 Response**:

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

`bindings` contains all known GyIDs for this username, sorted by confidence descending.
The `last_seen` of an existing binding refreshes on repeated login from the same entry.

**Errors**:

| HTTP | Scenario |
|---|---|
| 401 | No `Authorization` header / JWT expired / JWT signature invalid / `alg:none` attack |

---

## 4. Three-Entry Integration Steps

### 4.1 Web Frontend (Browser)

> This project ships a production-ready zero-dependency library:
> [`public/gyid-client.js`](https://github.com/huanghe2026/diliy.cn/blob/main/public/gyid-client.js) (11.7KB)

**HTML**:

```html
<script src="https://yourdomain.com/gyid-client.js" defer></script>

<script>
  async function onLogin() {
    const result = await window.GyID.login("alice", { gps: true });
    if (!result.ok) {
      // GyID failure does not block your business login; or offer user retry
      console.warn("GyID failed:", result.error);
      return;
    }
    // result.gyid → 32 hex
    // result.confidence → 0-1
    // result.token → JWT; auto-stored in cookie 'gyid_token' + localStorage fallback
    console.log("GyID ok:", result.gyid, result.confidence);
  }
</script>
```

**What the browser library does**:

| Step | Implementation |
|---|---|
| device_uuid | localStorage; generates random UUID once on first visit |
| browser_fp | Canvas font render + WebGL vendor/renderer + Screen dimensions/depth + UserAgent + Timezone → SHA256 |
| gps | `navigator.geolocation.getCurrentPosition()`; requires user consent |
| src_ip | **Not collected** — server reads from `X-Forwarded-For` (after Nginx proxy) |

**GPS collection pseudocode**:

```javascript
function getGPS() {
  return new Promise((resolve) => {
    if (!navigator.geolocation) return resolve(null);
    navigator.geolocation.getCurrentPosition(
      pos => resolve(
        pos.coords.latitude.toFixed(4).slice(0,7) + "," +
        pos.coords.longitude.toFixed(4).slice(0,8)
      ),
      () => resolve(null),     // user rejected → return null
      { timeout: 5000 }
    );
  });
}
```

### 4.2 SSH Client

> SSH entry **does not use HTTP** — it uses a separate SSH protocol. You only need:
> 1. Clients using key-based login (password login will have no `ssh_pubkey_fp` factor → lower confidence)
> 2. `geoyuan-ssh.service` running on the server

```bash
ssh samhuang@ssh.yourdomain.com -i ~/.ssh/id_ed25519
```

SSH entry factors are collected server-side directly from the protocol layer:

- `src_ip` → source IP of TCP connection
- `ssh_pubkey_fp` → fingerprint after SSH negotiation
- `hostname` → reverse DNS of source IP (optional; failure does not block)

On first SSH login for a new user, the server auto-creates a placeholder record in the
`users` table (username + short random fp + default locale) — no pre-registration needed.

### 4.3 Mobile SDK (iOS / Android)

SDK source locations:
- iOS Swift: [`gyid-mobile/ios/`](https://github.com/huanghe2026/diliy.cn/tree/main/gyid-mobile/ios)
- Android Kotlin: [`gyid-mobile/android/`](https://github.com/huanghe2026/diliy.cn/tree/main/gyid-mobile/android)

**iOS key factors**:

| Factor | API | Permission |
|---|---|---|
| device_check | `DeviceCheck.DCAppAttestGenerator` | Needs Apple App Attest backend config |
| device_id (IDFV) | `UIDevice.current.identifierForVendor` | None |
| gps | `CLLocationManager` | NSLocationWhenInUseUsageDescription |
| photo_exif_gps | `PHPhotoLibrary` + `PHAssetResourceData` | NSPhotoLibraryUsageDescription |
| src_ip | Server-side | — |

**Android key factors**:

| Factor | API | Permission |
|---|---|---|
| device_check | `PlayIntegrity` | Needs Google Play Console config |
| device_id | `Settings.Secure.ANDROID_ID` | None |
| gps | `FusedLocationProviderClient` | ACCESS_FINE_LOCATION |
| bssid | `WifiManager.getConnectionInfo()` | ACCESS_WIFI_STATE |
| photo_exif_gps | `MediaStore` + `ExifInterface` | READ_MEDIA_IMAGES (Android 13+) |

**iOS integration pseudocode**:

```swift
// iOS Swift
import GeoyuanGyID

let client = GyIDAPIClient(baseURL: "https://api.yourdomain.com")

func login(username: String) async throws -> GyIDResult {
    var factors = try await GyIDCollector.collect()  // collect everything collectable
    factors["device_uuid"] = UUID().uuidString.lowercased()  // persist locally

    let initResp = try await client.initiate(username: username)
    let result   = try await client.complete(
        sessionID:  initResp.sessionID,
        challenge:  initResp.challenge,
        username:   username,
        factors:    factors,
        entryType:  .mobile   // or .ios
    )
    return result
}
```

**Android integration pseudocode**:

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

## 5. Factor Value Specifications

The server canonicalizes all factors — you **do not** need to duplicate this client-side,
but understanding it clarifies why seemingly different values produce the same GyID.

| Factor | Canonicalization | Example |
|---|---|---|
| `src_ip` | Manually strip leading zeros from IPv4; IPv6 in standard compressed format | `"192.168.001.010"` → `"192.168.1.10"` |
| `gps` | String truncation to 4 decimals, **no rounding** | `"-37.812399,144.967899"` → `"-37.8123,144.9678"` |
| `ssh_pubkey_fp` | Lowercase + colons prefix | `"SHA256:AAA..."` → `"sha256:aaa..."` |
| `browser_fp` | **No canonicalization** — client outputs hex, used as-is | 64+ chars hex |
| `device_uuid` / `IDFV` / `ANDROID_ID` | trim + lower | As-is |
| `hostname` / `bssid` / `photo_exif_gps` | trim | As-is |

GPS truncated to 4 decimals ≈ 11-meter precision.

All factors are joined as `key=value` pairs before HMAC, then sorted by key name.
Order does not affect hash output.

When a factor is missing, it's cleaner to **omit the key entirely** than to send it with
an empty value.

---

## 6. Error Codes

API uses standard HTTP status codes + uniform error body:

```json
{"error": "human-readable message"}
```

| Status Code | Scenario | Client Action |
|---|---|---|
| **400** | Bad request format / required field missing / illegal username | Prompt user to correct parameters |
| **401** | Challenge not found / mismatch / username mismatch / JWT invalid | Re-init → complete |
| **405** | Wrong method (GET when POST expected) | Change HTTP method |
| **419** | Challenge expired (120s without complete) | Re-init → complete |
| **500** | Server internal error (DB / HMAC / JWT) | Log, retry later; may need ops |

---

## 7. Server Deployment (Minimum Requirements)

### 7.1 Two Binaries

| Binary | Responsibility | Listening | Dependencies |
|---|---|---|---|
| `geoyuan-ssh` | SSH entry (:22) | :22 (TCP) | `gyid_master.key`, `geoyuan.db` |
| `geoyuan-api` | HTTP API (:3002) | :3002 (HTTP) | `gyid_master.key`, `geoyuan.db` |

### 7.2 Shared Data Directory

```
/opt/geoyuan-ssh/data/
  ├─ geoyuan.db          (SQLite WAL)
  ├─ geoyuan.db-shm
  ├─ geoyuan.db-wal
  ├─ gyid_master.key     (32 bytes, chmod 600)
  └─ ssh_host_ed25519_key (required by SSH entry)
```

**Critical**: Both binaries **must read the same `gyid_master.key`**.
API systemd achieves this with `GEOYUAN_DATA_DIR=/opt/geoyuan-ssh/data` env var.

### 7.3 Build

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags='-s -w' \
  -o /tmp/geoyuan-ssh ./ssh/main.go \
  -o /tmp/geoyuan-api ./ssh/cmd/api/main.go
```

### 7.4 systemd Snippets

`/etc/systemd/system/geoyuan-api.service`:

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

`/etc/systemd/system/geoyuan-ssh.service` (simplified):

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

### 7.5 Nginx Reverse Proxy

```nginx
server {
    listen 443 ssl http2;
    server_name yourdomain.com;

    # GyID two-phase API
    location /api/v1/auth/ {
        proxy_pass http://127.0.0.1:3002;
        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 30s;
    }

    # Existing quiz API continues here
    location /api/ {
        proxy_pass http://127.0.0.1:3002;
        ...
    }

    # Frontend static
    root /var/www/html/yourdomain;
}
```

**Important**: `X-Forwarded-For` must forward correctly — API uses it for src_ip.
If there's a CDN in front of your Nginx, make sure the CDN also forwards/appends this header.

---

## 8. Production Notes

### 8.1 Master Key Permissions

```bash
chown geoyuan:geoyuan /opt/geoyuan-ssh/data/gyid_master.key
chmod 600 /opt/geoyuan-ssh/data/gyid_master.key
```

**Never** commit to git, **never** put in any Docker image or environment variable.

### 8.2 Username Whitelist

Current whitelist is `[a-z0-9][a-z0-9._-]{1,63}`. To support Chinese usernames, modify the
`validUsername` regex (in `cmd/api/main.go`) and handle Unicode normalization for HMAC
input (use `golang.org/x/text/unicode/norm.NFKC`).

### 8.3 CORS

Current Nginx layer has no CORS; API wraps it itself (`Access-Control-Allow-Origin: *`).
If frontend and API are on different origins, either restrict at Nginx to your frontend
domain or modify the API's cors() function.

### 8.4 Challenge TTL Tuning

Current TTL=120s. If network latency is high (cross-border), increase to 180-300s.
But longer TTL means more unconsumed challenge entries accumulate in memory — the
`cleanupLoop` clears expired entries every minute, memory does not leak continuously,
but longer TTL raises peak memory.

### 8.5 Rate Limiting

**No explicit rate limiting currently implemented**. An aggressive user can issue hundreds
of init requests per second (each consuming small memory). If you want to rate-limit,
recommend doing it at Nginx:

```nginx
limit_req_zone $binary_remote_addr zone=gyid_init:10m rate=30r/m;

location /api/v1/auth/gyid-init {
    limit_req zone=gyid_init burst=5 nodelay;
    proxy_pass http://127.0.0.1:3002;
}
```

### 8.6 SQLite WAL Backups

Backups in SQLite WAL mode **must copy `geoyuan.db` together with `-wal` and `-shm`**,
or first run `PRAGMA wal_checkpoint(TRUNCATE)`. Recommended daily:

```bash
# systemd timer / cron
sqlite3 /opt/geoyuan-ssh/data/geoyuan.db \
  "PRAGMA wal_checkpoint(TRUNCATE);"

cp /opt/geoyuan-ssh/data/geoyuan.db \
   /backup/geoyuan-$(date +%F-%H%M).db
```

### 8.7 Log Redaction

API logs only print the **first 12 characters** of GyID, **never** the full 32 chars,
**never** the master key. If you add your own logs, keep this habit.

---

## 9. FAQ

### Q1: Why 32 hex chars for GyID? Why not UUID?

HMAC-SHA256 outputs 32 bytes. Taking the first 16 bytes = 128 bits = 32 hex chars.
This length is a reasonable tradeoff between collision probability (birthday paradox
requires 2^64 pairs for 50% collision) and human readability. UUID v4 or v5 would also work
—but HMAC's property of "same input → same output, tiny input change → snowflake output"
happens to be exactly the stability we want for identity.

### Q2: Can I pre-register a username?

**No, and you don't need to**. First login with this username automatically:
1. `gyid_registry` INSERT username + user_id (new)
2. `users` INSERT placeholder (username + short random fp)
3. `gyid_binding` INSERT first binding

"Registration" and "first login" are the same thing.

### Q3: Will the same username produce the same GyID from Web and Mobile?

**Depends on the factor set**. If Web and Mobile submit **exactly the same shared factors**,
v2 design gives the same GyID (entry doesn't enter hash). But in practice Web and Mobile
collect **naturally different factors** (Web has browser_fp, Mobile has DeviceCheck), so
they usually produce **different GyIDs**, corresponding to two different bindings. This
is intentional design, not a bug.

### Q4: What happens when confidence drops below ChallengeThreshold (0.50)?

Current version complete returns `"need_challenge": true` but **does not block login**.
Future versions will trigger secondary verification (email OTP / second DeviceCheck /
existing session push). The field currently just means "this login is somewhat suspicious".

### Q5: User changes browser / clears localStorage, what happens?

device_uuid changes → factor set changes → new GyID → new binding.
Old binding's `last_seen` stops refreshing, not auto-deleted, not "coming back".
Same thing as "changed phone" — same username, new device, new binding.

### Q6: What if GyID leaks?

GyID itself is HMAC output — no key → no forgery. So **leaking a GyID cannot be directly
used to login**. But knowing a user's GyID can be used for **information gathering**:
iterate over known GyIDs to find whether a username has a particular entry binding. Low-sensitivity
info leak.

If master key leaks → replace immediately + clear all bindings + force all users to re-login.

### Q7: Can I integrate GyID into my own app instead of Geoyuan's server?

Yes. Server code is fully open source:
- Go core library: `ssh/internal/gyid/`
- Store: `ssh/internal/store/`
- API framework: `ssh/cmd/api/main.go` (you can swap mux for gin/echo/fiber)
- Database: single SQLite table schema; migration to PostgreSQL / MySQL only requires Store-layer changes
- Master key: replace the file, no password reset needed

See LICENSE section [above](#appendix-license-statement) for commercial license requirements.

---

## License

This integration guide and all related materials (whitepaper, reference implementation,
API spec, test plan, deployment scripts) are subject to a dual-layer license —
complete terms at [LICENSE](./LICENSE) (same directory).

- **Non-commercial use**: CC BY-NC-ND 4.0 International Public License, free
- **Commercial use**: **Must pay a fee + sign a written commercial license agreement**,
  regardless of scale (see LICENSE § II, III). Commercial licenses do not grant free
  sub-licensing rights.

Commercial license inquiries → contact author through project repository Issues or PRs.

---

*GyID v2 · Dynamic Identity · No Password*
*Copyright © 2026 Sam Huang, Geoyuan Project. All rights reserved.*
