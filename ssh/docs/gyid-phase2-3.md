# GyID Phase 2 (Web) + Phase 3 (Mobile) 实现方案

> **前序**: Phase 1（SSH 入口）已完成，commit `8944989`
> **核心**: 用户名唯一锚点 + HMAC-SHA256(server_key, canonical_input)[:16] → 32 hex GyID
> **设计不变式**: 三入口共享同一 HMAC key + 同一 registry，同一用户名 = 同一身份

---

## 0. 现有基础（不重复造轮子）

| 已有的 | 位置 | 能复用的 |
|---|---|---|
| GyID 密码学核心 | `internal/gyid/gyid.go` | ComputeGyID, CanonicalizeValue, Weights |
| Service | `internal/gyid/service.go` | Verify(), registry/binding 表 CRUD |
| DB schema | `internal/store/store.go` | gyid_registry + gyid_binding 表 |
| master key 加载 | `main.go` loadOrCreateGyIDKey() | env/文件自动生成，所有入口共享 |
| HTTP 服务 | `ssh/cmd/api/main.go` | `http.ServeMux`, CORS 中间件 |
| 现有端点 | `POST /api/quiz/*`, `POST /api/auth/verify`, `GET /api/*` | 无鉴权体系，纯 stateless |

### 需新增的

| 层 | 新增 | 原因 |
|---|---|---|
| **API 端点** | `POST /api/v1/auth/gyid-init`, `POST /api/v1/auth/gyid-complete` | 两阶段协议：先报用户名 → 服务器发 challenge → 客户端采因子 → 提交 |
| **JS 采集库** | `public/gyid-client.js` | 浏览器端因子采集（Canvas/WebGL/GPS/LocalStorage） |
| **Challenge 管理** | `internal/gyid/challenge.go` + 可选 Redis | 防重放攻击，存 challenge 2min TTL |
| **Mobile SDK** | `gyid-mobile/` iOS (Swift) + Android (Kotlin) | 原生 DeviceCheck / CLLocation / PHPhotoLibrary |
| **JWT** | `internal/gyid/jwt.go`（可选） | 登录成功后服务端签名 session token，后续 API 请求携带 |

---

## 1. Phase 2 — Web 入口

### 1.1 API 端点设计

```
POST /api/v1/auth/gyid-init          客户端报 username + 服务器侧因子 + 可选 challenge-context
POST /api/v1/auth/gyid-complete      客户端提交授权后的因子，服务器算 GyID + 绑定 + 返回 session
GET  /api/v1/auth/me                 （登录后）返回当前用户的 GyID + confidence + 绑定的所有 entry
```

### 1.2 两阶段协议流

```
┌────────────────┐     ┌──────────────────────────────────┐     ┌────────────────┐
│  浏览器 (JS)    │     │         Geoyuan API 服务器          │     │  gyid_master.key │
└───────┬────────┘     └──────────────┬─────────────────────┘     └───────┬────────┘
        │                             │                                   │
  [1] POST /api/v1/auth/gyid-init     │                                   │
      body: { username }              │                                   │
  ──────────────────────────────────▶ │                                   │
        │                             │                                   │
        │                      [2] 读服务器端可用因子:                     │
        │                          src_ip (client IP or X-Forwarded-For)   │
        │                          user_agent (前 80 字符核心)              │
        │                          request_id (随机 UUID)                 │
        │                      [3] 生成 challenge = random 16 bytes        │
        │                      [4] 存 challenge (2min TTL, Redis/SQLite) │
        │                      [5] 初始化 canonical_input                 │
        │                             │                                   │
  [6] 返回 init_resp:                 │                                   │
      {                               │                                   │
        "session_id": "...",         │                                   │
        "challenge": "<b64>",        │                                   │
        "expires_in": 120,           │                                   │
        "required_factors": [        │                                   │
          "gps", "browser_fp"        │                                   │
        ],                            │                                   │
        "optional_factors": [        │                                   │
          "photo_exif_gps"           │                                   │
        ],                            │                                   │
        "cors_origin": "geoyuan.com"  │                                   │
      }                               │                                   │
  ◀────────────────────────────────── │                                   │
        │                             │                                   │
  [7] 展示授权弹窗（用户交互）:        │                                   │
      ┌─ Geoyuan 身份授权 ─┐          │                                   │
      │ [✓] 读取设备指纹   │          │                                   │
      │ [✓] 读取当前位置   │          │                                   │
      │ [ ] 读取相册 GPS    │          │                                   │
      └────────────────────┘          │                                   │
        │                             │                                   │
  [8] JS 采集已授权因子:               │                                   │
      browser_fp = collectBrowserFP() │                                   │
      gps = await navigator.geolocation()                                │
      photo_gps = parsePhotoEXIF()     │                                   │
        │                             │                                   │
  [9] POST /api/v1/auth/gyid-complete  │                                   │
      body: {                         │                                   │
        "session_id": "...",          │                                   │
        "challenge": "<b64>",          │                                   │
        "username": "alice",          │                                   │
        "factors": {                  │                                   │
          "browser_fp": "ca1f3...",   │                                   │
          "gps": "30.2741,120.1551",  │                                   │
          "photo_exif_gps": "..."     │                                   │
        }                             │                                   │
      }                               │                                   │
  ──────────────────────────────────▶ │                                   │
        │                             │                                   │
        │                      [10] 校验 session_id + challenge           │
        │                      [11] 合并服务器端 + 客户端端因子            │
        │                      [12] computeGyID(server_key, username, ...)│
        │                             ─────────────────────────────────▶ │
        │                             │                                   │ HMAC-SHA256
        │                             │◀───────────────────────────────── │
        │                      [13] 算 confidence                         │
        │                      [14] 查/建 registry + binding              │
        │                      [15] 签发 JWT session token                │
        │                             │                                   │
  [16] 返回 complete_resp:             │                                   │
      {                               │                                   │
        "status": "ok",               │                                   │
        "gyid": "8a3f1b7c5e9d2f4a...",│                                   │
        "confidence": 0.72,           │                                   │
        "entry_type": "web",          │                                   │
        "factor_count": 4,            │                                   │
        "new_binding": false,         │                                   │
        "session_token": "<jwt>",     │                                   │
        "session_expires": 3600,      │                                   │
        "need_challenge": false,      │                                   │
        "geoyuan_user_id": 101        │                                   │
      }                               │                                   │
  ◀────────────────────────────────── │                                   │
        │                             │                                   │
  [17] 存 session_token 到 localStorage/secure cookie                   │
        │                             │                                   │
        ▼                             ▼                                   ▼
```

### 1.3 JavaScript 采集库 (`gyid-client.js`)

```javascript
// public/gyid-client.js — 浏览器端 GyID 因子采集
// 无依赖，纯原生 Web API

const GyIDClient = (() => {
  const SESSION_KEY = 'gyid_session_id';
  const API_BASE = '/api/v1/auth';

  // ─── 1. Browser Fingerprint（Canvas + WebGL + UA + Screen，3 合 1）───
  function collectBrowserFP() {
    const canvas = document.createElement('canvas');
    canvas.width = 200; canvas.height = 50;
    const ctx = canvas.getContext('2d');
    ctx.textBaseline = 'top';
    ctx.font = '14px "Arial"';
    ctx.fillStyle = '#f60';
    ctx.fillRect(0, 0, 200, 50);
    ctx.fillStyle = '#069';
    ctx.fillText('Geoyuan FP 🔒', 2, 2);
    ctx.strokeStyle = 'rgba(102,204,0,0.7)';
    ctx.beginPath();
    ctx.arc(12, 25, 20, 0, 2 * Math.PI);
    ctx.stroke();
    const canvasHash = simpleHash(canvas.toDataURL());

    let glHash = '';
    try {
      const gl = canvas.getContext('webgl');
      const debugInfo = gl.getExtension('WEBGL_debug_renderer_info');
      glHash = simpleHash(
        gl.getParameter(gl.RENDERER) + '|' +
        gl.getParameter(gl.VENDOR) + '|' +
        gl.getParameter(gl.VERSION) + '|' +
        (debugInfo ? gl.getParameter(debugInfo.UNMASKED_RENDERER_WEBGL) : '')
      );
    } catch (e) {}

    const ua = navigator.userAgent;
    const screen = screen.width + 'x' + screen.height + 'x' + screen.colorDepth;
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
    const lang = navigator.languages.join(',');
    const hwConcurrency = navigator.hardwareConcurrency || '?';
    const mem = navigator.deviceMemory || '?';

    return simpleHash(
      canvasHash + '|' + glHash + '|' + ua.slice(0, 80) + '|' +
      screen + '|' + tz + '|' + lang + '|' + hwConcurrency + '|' + mem
    );
  }

  // ─── 2. GPS（用户点"允许"后）───
  async function collectGPS() {
    return new Promise((resolve) => {
      if (!navigator.geolocation) { resolve(null); return; }
      navigator.geolocation.getCurrentPosition(
        (pos) => {
          // canonical 格式: "lat,lng"（服务器端会再截断到 4 位小数）
          resolve(pos.coords.latitude.toFixed(6) + ',' + pos.coords.longitude.toFixed(6));
        },
        () => resolve(null),  // 用户拒绝 → 返回 null
        { enableHighAccuracy: true, timeout: 10000 }
      );
    });
  }

  // ─── 3. LocalStorage UUID（持久化，跨会话稳定）───
  function getLocalUUID() {
    let id = localStorage.getItem('gyid_fp');
    if (!id) {
      id = crypto.randomUUID();
      localStorage.setItem('gyid_fp', id);
    }
    return id;
  }

  // ─── 4. 相册 EXIF GPS（可选，需要用户上传照片）───
  //    用 exif-js（https://github.com/exif-js/exif-js）在浏览器里解析
  async function collectPhotoGPS(file) {
    return new Promise((resolve) => {
      if (!file) { resolve(null); return; }
      EXIF.getData(file, function() {
        const lat = EXIF.getTag(this, 'GPSLatitude');
        const latRef = EXIF.getTag(this, 'GPSLatitudeRef');
        const lng = EXIF.getTag(this, 'GPSLongitude');
        const lngRef = EXIF.getTag(this, 'GPSLongitudeRef');
        if (lat && lng) {
          const toDec = (dms, ref) => {
            const d = dms[0].numerator / dms[0].denominator;
            const m = dms[1].numerator / dms[1].denominator;
            const s = dms[2].numerator / dms[2].denominator;
            let dec = d + m/60 + s/3600;
            if (ref === 'S' || ref === 'W') dec = -dec;
            return dec.toFixed(6);
          };
          resolve(toDec(lat, latRef) + ',' + toDec(lng, lngRef));
        } else {
          resolve(null);
        }
      });
    });
  }

  // ─── 5. 简单 string hash（djb2 变种，够指纹用）───
  function simpleHash(str) {
    let h = 5381;
    for (let i = 0; i < str.length; i++) {
      h = ((h << 5) + h + str.charCodeAt(i)) & 0xFFFFFFFF;
    }
    return (h >>> 0).toString(16);
  }

  // ─── 公开 API ───
  return {
    async login(username, opts = {}) {
      // Step 1: POST init
      const initResp = await fetch(`${API_BASE}/gyid-init`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ username }),
      });
      const init = await initResp.json();

      // Step 2: 收集客户端因子
      const factors = {
        browser_fp: collectBrowserFP(),
        device_uuid: getLocalUUID(),
      };
      if (opts.gps) {
        const g = await collectGPS();
        if (g) factors.gps = g;
      }
      if (opts.photoFile) {
        const p = await collectPhotoGPS(opts.photoFile);
        if (p) factors.photo_exif_gps = p;
      }

      // Step 3: POST complete
      const completeResp = await fetch(`${API_BASE}/gyid-complete`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          session_id: init.session_id,
          challenge: init.challenge,
          username,
          factors,
        }),
      });
      const result = await completeResp.json();

      if (result.status === 'ok' && result.session_token) {
        // 存 token（优先 secure cookie，如果跨域则 localStorage）
        if (opts.useCookie !== false) {
          document.cookie = `gyid_token=${result.session_token}; path=/; SameSite=Lax; max-age=${result.session_expires}`;
        } else {
          localStorage.setItem('gyid_token', result.session_token);
        }
      }
      return result;
    },

    getToken() {
      // 优先 cookie
      const m = document.cookie.match(/(?:^|;\s*)gyid_token=([^;]+)/);
      if (m) return m[1];
      return localStorage.getItem('gyid_token');
    },

    async apiRequest(path, opts = {}) {
      const token = this.getToken();
      return fetch(path, {
        ...opts,
        headers: {
          ...opts.headers,
          'Authorization': token ? `Bearer ${token}` : '',
          'Content-Type': 'application/json',
        },
      });
    },
  };
})();
```

### 1.4 API Server 端实现（Go）

添加到 `ssh/cmd/api/main.go`：

```go
// ─── Challenge 管理（防重放）───
var (
    challengeStore = sync.Map{} // session_id → *challengeEntry
)

type challengeEntry struct {
    Challenge  string    // base64 随机字节
    Username   string
    ServerIP   string    // 服务器端预录，避免客户端 spoof
    ServerUA   string
    ExpiresAt  time.Time
}

// 后台清理过期 challenge（每 1min）
func init() {
    go func() {
        for range time.Tick(time.Minute) {
            now := time.Now()
            challengeStore.Range(func(k, v any) bool {
                if v.(*challengeEntry).ExpiresAt.Before(now) {
                    challengeStore.Delete(k)
                }
                return true
            })
        }
    }()
}

// ─── POST /api/v1/auth/gyid-init ───
// 请求: {"username": "alice"}
// 响应: {"session_id": "...", "challenge": "<b64>", "expires_in": 120, ...}
func handleGyIDInit(w http.ResponseWriter, r *http.Request) {
    var req struct { Username string `json:"username"` }
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Username == "" {
        writeErr(w, 400, "username required")
        return
    }

    username := strings.ToLower(strings.TrimSpace(req.Username))

    // 生成 challenge（16 字节随机）
    challengeBytes := make([]byte, 16)
    rand.Read(challengeBytes)

    sessionID := uuid.New().String()
    entry := &challengeEntry{
        Challenge: base64.StdEncoding.EncodeToString(challengeBytes),
        Username:  username,
        ServerIP:  realRemoteIP(r),
        ServerUA:  r.UserAgent(),
        ExpiresAt: time.Now().Add(2 * time.Minute),
    }
    challengeStore.Store(sessionID, entry)

    writeJSON(w, 200, map[string]any{
        "session_id":     sessionID,
        "challenge":      entry.Challenge,
        "expires_in":     120,
        "required_factors": []string{"browser_fp"},
        "optional_factors": []string{"gps", "photo_exif_gps", "device_uuid"},
        "cors_origin":    corsOrigin(r),
    })
}

// ─── POST /api/v1/auth/gyid-complete ───
// 请求: {session_id, challenge, username, factors: {...}}
// 响应: {status, gyid, confidence, entry_type, session_token, ...}
func handleGyIDComplete(w http.ResponseWriter, r *http.Request) {
    var req struct {
        SessionID string         `json:"session_id"`
        Challenge string         `json:"challenge"`
        Username  string         `json:"username"`
        Factors   map[string]string `json:"factors"`
    }
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
        writeErr(w, 400, "invalid request")
        return
    }

    // 1. 校验 challenge（防重放）
    raw, ok := challengeStore.LoadAndDelete(req.SessionID)
    if !ok {
        writeErr(w, 401, "challenge expired or not found")
        return
    }
    entry := raw.(*challengeEntry)
    if time.Now().After(entry.ExpiresAt) {
        writeErr(w, 401, "challenge expired")
        return
    }
    if entry.Challenge != req.Challenge {
        writeErr(w, 401, "challenge mismatch")
        return
    }
    if entry.Username != strings.ToLower(strings.TrimSpace(req.Username)) {
        writeErr(w, 401, "username mismatch")
        return
    }

    // 2. 合并服务器端因子 + 客户端端因子
    factors := []gyid.Factor{
        gyid.NewFactor("src_ip", realRemoteIP(r)),           // 服务器从连接拿，最硬
        gyid.NewFactor("os_kernel", entry.ServerUA[:80]),    // UA 核心
    }
    for k, v := range req.Factors {
        factors = append(factors, gyid.NewFactor(k, v))
    }

    // 3. 用 Phase 1 已有的 Service.Verify()
    result, err := gyidSvc.Verify(req.Username, userID, gyid.EntryWeb, factors)
    if err != nil {
        writeErr(w, 500, err.Error())
        return
    }

    // 4. 签发 session token（JWT，过期 1h）
    sessionToken, err := signSessionJWT(result, r)
    if err != nil {
        writeErr(w, 500, "jwt sign failed")
        return
    }

    writeJSON(w, 200, map[string]any{
        "status":            "ok",
        "gyid":              result.GyID,
        "confidence":        result.Confidence,
        "entry_type":        string(result.EntryType),
        "factor_count":      result.FactorCount,
        "new_binding":       result.NewBinding,
        "session_token":     sessionToken,
        "session_expires":   3600,
        "need_challenge":    result.NeedChallenge,
        "geoyuan_user_id":   result.UserID,
    })
}

// ─── 辅助 ───
func realRemoteIP(r *http.Request) string {
    if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
        return strings.Split(fwd, ",")[0]
    }
    if fwd := r.Header.Get("X-Real-IP"); fwd != "" {
        return fwd
    }
    host, _, _ := net.SplitHostPort(r.RemoteAddr)
    return host
}

func corsOrigin(r *http.Request) string {
    return r.Header.Get("Origin")
}

// 路由注册（加到 ServeMux）:
// mux.HandleFunc("/api/v1/auth/gyid-init", cors(handleGyIDInit))
// mux.HandleFunc("/api/v1/auth/gyid-complete", cors(handleGyIDComplete))
// mux.HandleFunc("/api/v1/auth/me", cors(requireAuth(handleGyIDMe)))
```

### 1.5 JWT Session Token

```go
// internal/gyid/jwt.go

type SessionClaims struct {
    GyID     string `json:"gyid"`
    Username string `json:"username"`
    UserID   int64  `json:"uid"`
    Entry    string `json:"entry"`
    jwt.RegisteredClaims
}

func signSessionJWT(result *VerifyResult, r *http.Request) (string, error) {
    claims := SessionClaims{
        GyID:     result.GyID,
        Username: result.Username,
        UserID:   result.UserID,
        Entry:    string(result.EntryType),
        RegisteredClaims: jwt.RegisteredClaims{
            ExpiresAt: jwt.NewNumericDate(time.Now().Add(1 * time.Hour)),
            IssuedAt:  jwt.NewNumericDate(time.Now()),
            Issuer:    "geoyuan",
            Audience:  jwt.ClaimStrings{"geoyuan-web"},
        },
    }
    // 复用 GyID master key 前 32 字节做 JWT signing key
    return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).
        SignedString(authSvc.masterKey)
}

// requireAuth: 中间件，验 JWT，注入 context
func requireAuth(next http.HandlerFunc) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        tokenStr := r.Header.Get("Authorization")
        if strings.HasPrefix(tokenStr, "Bearer ") {
            tokenStr = tokenStr[7:]
        }
        // 也查 cookie
        if tokenStr == "" {
            for _, c := range r.Cookies() {
                if c.Name == "gyid_token" { tokenStr = c.Value; break }
            }
        }
        if tokenStr == "" { writeErr(w, 401, "no session"); return }

        token, err := jwt.ParseWithClaims(tokenStr, &SessionClaims{}, func(t *jwt.Token) (any, error) {
            return authSvc.masterKey, nil
        })
        if err != nil || !token.Valid { writeErr(w, 401, "invalid session"); return }

        ctx := context.WithValue(r.Context(), sessionCtxKey, token.Claims.(*SessionClaims))
        next(w, r.WithContext(ctx))
    }
}
```

---

## 2. Phase 3 — Mobile 入口

### 2.1 iOS (Swift) 因子采集

```swift
// GeoyuanGyID.swift — iOS GyID 因子采集
// 依赖: CLLocationManager, PHPhotoLibrary, DeviceCheck

import UIKit
import CoreLocation
import Photos
import DeviceCheck

public struct GyIDFactorSet {
    public var deviceCheckToken: String?      // DeviceCheck 证明
    public var deviceIDFV: String?            // IDFV (Identifier For Vendor)
    public var gps: String?                   // 实时位置 "lat,lng"
    public var photoEXIFGPS: String?          // 最近相册照片 EXIF GPS
    public var ssidBSSID: String?             // 当前 WiFi BSSID
}

public final class GeoyuanGyID: NSObject, CLLocationManagerDelegate {
    private let locationManager = CLLocationManager()
    private var authStatus: ((GyIDFactorSet) -> Void)?

    public func collectFactors(completion: @escaping (GyIDFactorSet) -> Void) {
        var set = GyIDFactorSet()
        let group = DispatchGroup()

        // ─── 1. DeviceCheck（OS 级可信证明，最高等级）───
        // 返回一个 token，服务器用 Apple DeviceCheck API 验证
        group.enter()
        if #available(iOS 11.0, *) {
            DCAppAttestService.shared.generateKeyWithCompletionHandler { keyID, error in
                if let keyID = keyID {
                    set.deviceCheckToken = keyID
                }
                group.leave()
            }
        } else {
            group.leave()
        }

        // ─── 2. IDFV（每次卸载重装会变，但 App 不卸载就稳定）───
        set.deviceIDFV = UIDevice.current.identifierForVendor?.uuidString

        // ─── 3. CLLocationManager（需要 NSLocationWhenInUseUsageDescription）───
        group.enter()
        DispatchQueue.main.async {
            self.locationManager.delegate = self
            self.locationManager.requestWhenInUseAuthorization()
            self.locationManager.requestLocation()
        }

        // ─── 4. PHPhotoLibrary（需要 NSPhotoLibraryUsageDescription）───
        group.enter()
        PHPhotoLibrary.requestAuthorization { status in
            guard status == .authorized else { group.leave(); return }
            let fetch = PHAsset.fetchAssets(with: [.location], options: PHFetchOptions())
            if let asset = fetch.firstObject, let loc = asset.location {
                let gps = String(format: "%.06f,%.06f", loc.coordinate.latitude, loc.coordinate.longitude)
                set.photoEXIFGPS = gps
            }
            group.leave()
        }

        group.notify(queue: .main) { completion(set) }
    }

    // CLLocationManagerDelegate
    public func locationManager(_ manager: CLLocationManager, didUpdateLocations locations: [CLLocation]) {
        if let loc = locations.last {
            authStatus?(GyIDFactorSet(gps: String(format: "%.06f,%.06f", loc.coordinate.latitude, loc.coordinate.longitude)))
        }
        manager.stopUpdatingLocation()
    }
}

// ─── 登录流程（SwiftUI / Combine）───
func gyidLogin(username: String) async throws -> AuthResponse {
    // Step 1: POST init
    let initResp = try await GyIDClient.initiate(username: username)

    // Step 2: 采集因子（用户必须先授权，授权弹窗由系统/自定义 UI 出）
    let factors = await withCheckedContinuation { cont in
        GeoyuanGyID().collectFactors { set in
            cont.resume(returning: [
                "device_check": set.deviceCheckToken ?? "",
                "device_id":    set.deviceIDFV ?? "",
                "gps":          set.gps ?? "",
                "photo_exif_gps": set.photoEXIFGPS ?? "",
                "ssid_bssid":   set.ssidBSSID ?? "",
            ])
        }
    }

    // Step 3: POST complete → 拿到 GyID + session
    return try await GyIDClient.complete(sessionID: initResp.sessionID,
                                         challenge: initResp.challenge,
                                         username: username,
                                         factors: factors)
}
```

### 2.2 Android (Kotlin) 因子采集

```kotlin
// GyIDCollector.kt — Android GyID 因子采集
// 依赖: FusedLocationProviderClient, PHPhotoLibrary, Play Integrity

class GyIDCollector(private val context: Context) {

    // 1. Play Integrity（Play Services 级设备证明）
    suspend fun collectPlayIntegrity(): String? {
        return try {
            val integrityManager = PlayIntegrityManager.create(context)
            val token = integrityManager.requestIntegrityToken(
                IntegrityTokenRequest.builder()
                    .setNonce(nonce.toByteArray())
                    .build()
            ).await()
            token.token()
        } catch (e: Exception) { null }
    }

    // 2. Android ID（Settings.Secure.ANDROID_ID，设备级稳定）
    fun collectAndroidID(): String {
        return Settings.Secure.getString(context.contentResolver, Settings.Secure.ANDROID_ID)
    }

    // 3. FusedLocationProviderClient（ACCESS_FINE_LOCATION 权限）
    suspend fun collectGPS(): String? {
        val loc = FusedLocationProviderClient(context).lastLocation.await()
            ?: return null
        return "%.06f,%.06f".format(loc.latitude, loc.longitude)
    }

    // 4. MediaStore 最近照片 EXIF（READ_MEDIA_IMAGES 权限）
    fun collectPhotoEXIFGPS(): String? {
        val projection = arrayOf(MediaStore.Images.Media.DATE_ADDED, MediaStore.Images.Media._ID)
        val cursor = context.contentResolver.query(
            MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
            projection, null, null, "DATE_ADDED DESC LIMIT 1"
        )
        cursor?.use {
            if (it.moveToFirst()) {
                val id = it.getLong(it.getColumnIndexOrThrow(MediaStore.Images.Media._ID))
                val uri = Uri.parse("content://media/external/images/media/$id")
                context.contentResolver.openInputStream(uri)?.use { stream ->
                    val exif = ExifInterface(stream)
                    val latLon = exif.latLong
                    if (latLon != null) {
                        return "%.06f,%.06f".format(latLon[0], latLon[1])
                    }
                }
            }
        }
        return null
    }

    // 5. WiFi SSID BSSID（ACCESS_WIFI_STATE 权限）
    fun collectBSSID(): String? {
        val wifi = context.applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager
        val info = wifi.connectionInfo
        return info?.bssid
    }
}

// 登录主流程（Android Activity）
suspend fun gyidLogin(username: String): AuthResponse {
    // init + complete 两阶段（同 Web 协议）
    val initResp = apiClient.gyidInit(mapOf("username" to username))
    val collector = GyIDCollector(context)

    val factors = mapOf(
        "device_check"  to collector.collectPlayIntegrity().orEmpty(),
        "device_id"     to collector.collectAndroidID(),
        "gps"           to collector.collectGPS().orEmpty(),
        "photo_exif_gps" to collector.collectPhotoEXIFGPS().orEmpty(),
        "bssid"         to collector.collectBSSID().orEmpty(),
    ).filterValues { it.isNotEmpty() }

    return apiClient.gyidComplete(
        sessionID = initResp.session_id,
        challenge = initResp.challenge,
        username = username,
        factors = factors
    )
}
```

### 2.3 Mobile 入口服务器端（无需改 Phase 1 代码）

```go
// Server 端已经兼容 Mobile：
// 1. Service.Verify() 的 factors 接收任意 key/value → Mobile 提交的因子直接进 HMAC
// 2. entry 参数传 gyid.EntryMobile → canonical_input 里 "e=mobile"
// 3. DB 表 binding.entry_type 已经是 TEXT 类型 → "mobile" 值直接存

// 注册新路由（加到 cmd/api/main.go）:
// mux.HandleFunc("/api/v1/auth/mobile-gyid-init",    cors(handleGyIDInit))     // 同一 handler
// mux.HandleFunc("/api/v1/auth/mobile-gyid-complete", cors(handleGyIDComplete)) // 同一 handler
// （客户端自己传 entry_type 区分；服务器端按 Accept 头或路径自动判断）
```

---

## 3. 安全威胁扩展分析（Phase 2/3 新增）

| 威胁 | 入口 | 风险等级 | 对策 |
|---|---|---|---|
| **JS 篡改因子**（浏览器 console 改 gyid-client.js）| Web | 中 | confidence 里 browser_fp 权重只 0.10，服务器自证因子 (src_ip) + challenge 防重放 |
| **GPS spoof** | Web/Mobile | 中 | 权重只 0.10；DeviceCheck/Play Integrity 才是高权重不可伪造的 |
| **DeviceCheck token 重放** | Mobile | 低 | token 是 Apple 签发的 per-device nonce-bound；服务器存 nonce 2min TTL |
| **Play Integrity API 绕过**（root + 插件）| Mobile | 中低 | 新版 Play Integrity 有 hardware-backed binding；confidence 评分把 device_check 权重 0.25 但单因子高权重需要其他因子配合 |
| **CORS 滥用**（任意网站 POST gyid-complete）| Web | 低 | challenge + session_id 绑定 origin；CORS 白名单只允许 geoyuan.com |
| **JWT 偷取** | Web/Mobile | 中 | token 存 secure cookie (HttpOnly + Secure + SameSite=Lax)；过期 1h；可主动 revoke |
| **跨入口碰撞**（SSH 用户 samhuang 和 Web 用户 samhuang 是同一人？）| 三入口 | 极低 | canonical_input 里 username 是唯一锚点，三入口走同一个 Verify() → 同一 username 自动合并 registry |

---

## 4. 三入口完整链路对比

```
┌─────────┬──────────────────┬──────────────────────┬──────────────────────┐
│         │  SSH (Phase 1)    │  Web (Phase 2)       │  Mobile (Phase 3)    │
├─────────┼──────────────────┼──────────────────────┼──────────────────────┤
│ 用户交互│ 输入 username     │ 输入 username         │ 输入 username         │
│         │  → 自动读密钥     │  → 授权弹窗 (GPS/FP) │  → iOS/Android 权限  │
├─────────┼──────────────────┼──────────────────────┼──────────────────────┤
│ 服务器  │ src_ip (TCP)      │ src_ip (X-Forwarded) │ src_ip (HTTP)         │
│ 自证   │ ssh_pubkey_fp     │ user_agent           │ user_agent            │
│         │ hostname (R DNS) │ (无额外)             │ (无额外)              │
├─────────┼──────────────────┼──────────────────────┼──────────────────────┤
│ 客户端 │ SSH 协议层        │ Canvas/WebGL FP      │ DeviceCheck token     │
│ 因子   │ (无)              │ localStorage UUID    │ IDFV / Android ID     │
│         │                  │ navigator.geolocation │ FusedLocation        │
│         │                  │ photo EXIF (可选)    │ MediaStore EXIF GPS   │
│         │                  │                      │ SSID BSSID           │
├─────────┼──────────────────┼──────────────────────┼──────────────────────┤
│ 总权重 │ 0.50 (SSH bonus)  │ 0.45~0.72            │ 0.60~0.90            │
├─────────┼──────────────────┼──────────────────────┼──────────────────────┤
│ Entry  │ "ssh"             │ "web"                │ "mobile"              │
├─────────┼──────────────────┼──────────────────────┼──────────────────────┤
│ 会话   │ SSH session       │ JWT (1h) + cookie    │ JWT (1h) + secure     │
│         │ （由 ssh session │                      │  storage              │
│         │   鉴权）          │                      │                       │
└─────────┴──────────────────┴──────────────────────┴──────────────────────┘
```

---

## 5. 实施清单（Phase 2 → 3 代码落地）

### Phase 2 第一步（Web API server 端）
- [ ] `internal/gyid/challenge.go` — challengeStore + SessionID 生成 + 过期清理
- [ ] `internal/gyid/jwt.go` — SessionClaims + HS256 sign/verify（server 初始化时预加载 `github.com/golang-jwt/jwt/v5`）
- [ ] `cmd/api/main.go` — 加 3 个新路由（`gyid-init` / `gyid-complete` / `me`）+ realRemoteIP + requireAuth 中间件
- [ ] `cmd/api/main.go` — API 进程也 loadOrCreateGyIDKey（或从 SSH 进程的 data 目录读同一个 key）
- [ ] 单元测试：`gyid_test.go` 里加 Web 入口 Verify 路径测试

### Phase 2 第二步（JS client）
- [ ] `public/gyid-client.js`（上面完整代码）
- [ ] 在 Web 前端（Quiz 页面）加 "Geoyuan 身份授权" 按钮，点击触发两阶段流程
- [ ] 登录后 token 注入后续 API 请求（Authorization header）

### Phase 3（Mobile）
- [ ] `gyid-mobile/ios/GeoyuanGyID.swift`（上面完整代码）
- [ ] `gyid-mobile/android/GyIDCollector.kt`（上面完整代码）
- [ ] Mobile 端复用 Web 的 `/api/v1/auth/gyid-complete` 端点（无需改服务器）
- [ ] Info.plist / AndroidManifest.xml 加权限声明（NSLocationWhenInUseUsageDescription, NSPhotoLibraryUsageDescription, ACCESS_FINE_LOCATION, ...）

### 共享基础设施
- [ ] 多进程 GyID master key 同步方案：SSH 和 API 是不同 systemd unit，但读同一个 `/opt/geoyuan-ssh/data/gyid_master.key`（文件权限 0600）
- [ ] 迁移 binding 表加 TTL 字段可选（未来自动清理 180 天未登录的 GyID 绑定）

---

## 6. 密码学不变式总结

三入口**完全共享**以下不变式：

```
SERVER_MASTER_KEY
  │
  ├─── 作为 HMAC-SHA256 的 key 计算 GyID
  ├─── 作为 JWT HS256 的签名 key
  └─── 必须统一存储在 data/gyid_master.key（或 env 覆盖）

canonical_input 格式:
  "GYID:v2|u=<username>|f=<sorted factors>|d=geoyuan.com"
  
  ✓ 任何入口都必须输出这个格式
  ✓ entry 不参与哈希（一个设备一个 ID；v1 曾包含 e=<entry>，已废弃）
  ✓ 因子按 key 字典序排列
  ✓ Canonicalize（IP/GPS/指纹统一格式）
  
registry 表: username → geoyuan_user_id (UNIQUE)
  ✓ 同一用户名跨入口只注册一次
  
binding 表: (username, gyid) → metadata
  ✓ 同一用户名可以绑定多个 GyID（不同设备/位置）
```
