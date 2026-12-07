# Geoyuan GyID Mobile SDK

移动端动态身份识别 SDK — iOS (Swift) + Android (Kotlin)。

**核心机制**（和 SSH / Web 入口完全统一）:
```
GyID = HMAC-SHA256(server_master_key,
  "GYID:v1|u=<username>|f=<sorted factors>|d=geoyuan.com|e=mobile")[:16].hex()
```

三入口共享同一个 `server_master_key` + 同一套后端服务 →
**同一用户名跨 SSH / Web / Mobile 自动识别为同一人**。

---

## 1. iOS

### 集成

Xcode → `File → Add Package Dependencies` →
`https://github.com/huanghe2026/diliy.cn`，选 gyid-mobile/ios 路径。

或 Package.swift:
```swift
dependencies: [.package(url: "https://github.com/huanghe2026/diliy.cn", branch: "main")],
targets: [.target(name: "MyApp", dependencies: [.product(name: "GeoyuanGyID", package: "diliy.cn")])]
```

### Info.plist 权限

```xml
<key>NSLocationWhenInUseUsageDescription</key>
<string>Geoyuan 需要读取位置以识别身份</string>

<key>NSPhotoLibraryUsageDescription</key>
<string>Geoyuan 需要读取相册 EXIF 以识别身份</string>

<!-- iOS 14+ 可选: limited photo library access -->
<key>NSPhotoLibraryUsageDescription</key>
<string>读取相册</string>
```

### 登录流程（SwiftUI）

```swift
import SwiftUI
import GeoyuanGyID

struct LoginView: View {
    @State private var username = ""
    @State private var isLoading = false
    @State private var result: GyIDAuthResult?

    private let collector = GeoyuanGyID()
    private let api = GyIDAPIClient(baseURL: URL(string: "https://api.geoyuan.com")!)

    var body: some View {
        VStack(spacing: 16) {
            TextField("用户名", text: $username)
                .textFieldStyle(.roundedBorder)

            Button("登录 Geoyuan") { Task { await login() } }
                .disabled(isLoading || username.count < 2)

            if isLoading { ProgressView() }
            if let r = result {
                Text("GyID: \(r.gyid.prefix(12))")
                Text("confidence: \(r.confidence, format: "%.2f")")
            }
        }
        .padding()
    }

    private func login() async {
        isLoading = true
        defer { isLoading = false }
        do {
            // 1. 向服务器要 challenge
            let (sessionID, challenge) = try await api.initiate(username: username)

            // 2. 采集因子（用户需先授权 Location / Photos）
            let factors = await collector.collectFactors()

            // 3. 提交 → 服务器算 GyID + 绑定 + 签 JWT
            result = try await api.complete(
                username: username,
                sessionID: sessionID,
                challenge: challenge,
                factors: factors
            )

            // 4. 存 session_token（Keychain 或 UserDefaults）
            UserDefaults.standard.set(result!.sessionToken, forKey: "gyid_token")
        } catch {
            print("GyID login failed: \(error)")
        }
    }
}
```

### 因子可用性矩阵

| 因子 | iOS 原生 API | 权限要求 | 说明 |
|---|---|---|---|
| device_check | `DCAppAttestService` | 无！Apple 硬件内置 | **最高等级，不可伪造**，模拟器上会返回 nil |
| device_id | `UIDevice.identifierForVendor` | 无 | App 不卸载就稳定 |
| gps | `CLLocationManager` | `NSLocationWhenInUseUsageDescription` | 每次登录实时读取 |
| photo_exif_gps | `PHPhotoLibrary` | `NSPhotoLibraryUsageDescription` | 取最近一张带 location 的照片 |

### Confidence 计算示例

```
device_check(0.25) + device_id(0.15) + gps(0.10) + photo_exif_gps(0.05) + mobile_bonus(0.05)
= 0.60 (基础)
如果有更多因子，最高可接近 1.0
```

---

## 2. Android

### 集成

settings.gradle.kts:
```kotlin
include(":geoyuan-gyid")
project(":geoyuan-gyid").projectDir =
    File(rootDir, "gyid-mobile/android/geoyuan-gyid")
```

app/build.gradle.kts:
```kotlin
dependencies {
    implementation(project(":geoyuan-gyid"))
}
```

### AndroidManifest.xml 权限

```xml
<!-- GPS -->
<uses-permission android:name="android.permission.ACCESS_FINE_LOCATION" />
<uses-permission android:name="android.permission.ACCESS_COARSE_LOCATION" />

<!-- 相册 EXIF (Android 13+) -->
<uses-permission android:name="android.permission.READ_MEDIA_IMAGES" />
<!-- 旧版 Android -->
<uses-permission android:name="android.permission.READ_EXTERNAL_STORAGE"
                 android:maxSdkVersion="32" />

<!-- WiFi BSSID (可选) -->
<uses-permission android:name="android.permission.ACCESS_WIFI_STATE" />
```

### 登录流程（Kotlin）

```kotlin
class MainActivity : ComponentActivity() {
    private val collector by lazy { GyIDCollector(this) }
    private val api by lazy { GyIDAPIClient("https://api.geoyuan.com") }

    suspend fun login(username: String): GyIDAuthResult {
        // 1. 用户授权权限（需要 Activity 上下文请求）
        requestPermissions()  // ACCESS_FINE_LOCATION / READ_MEDIA_IMAGES

        // 2. 采集因子
        val factors = collector.collectFactors()

        // 3. 两阶段协议
        val (sessionId, challenge) = api.initiate(username)
        val result = api.complete(username, sessionId, challenge, factors, entry = "mobile")

        // 4. 存 session_token
        getSharedPreferences("geoyuan", MODE_PRIVATE)
            .edit().putString("gyid_token", result.sessionToken).apply()

        return result
    }
}
```

### 因子可用性矩阵

| 因子 | Android 原生 API | 权限要求 | 说明 |
|---|---|---|---|
| device_check | `PlayIntegrityManager` | 无！Play Services 硬件级 | **最高等级**，模拟器/root 可能失败 |
| device_id | `Settings.Secure.ANDROID_ID` | 无 | 设备级稳定，恢复出厂会变 |
| gps | `FusedLocationProviderClient` | `ACCESS_FINE_LOCATION` | Google Location Services |
| photo_exif_gps | `MediaStore` + `ExifInterface` | `READ_MEDIA_IMAGES` | 最近一张照片的 EXIF |
| bssid | `WifiManager.connectionInfo` | `ACCESS_WIFI_STATE` | 当前 WiFi BSSID，可选 |

### ProGuard / R8 规则（Consumer Proguard）

已自动包含 `consumer-rules.pro`（build.gradle.kts 里 `consumerProguardFiles`），无需宿主 App 额外配置。

---

## 3. 后端零改动复用

Mobile 入口和 Web 入口**共用同一组 API 端点**，后端已在 Phase 2 实现：

```
POST /api/v1/auth/gyid-init           ← Mobile 用
POST /api/v1/auth/gyid-complete        ← Mobile 用，client 传 entry_type="mobile"
GET  /api/v1/auth/me                  ← JWT session 查询
```

后端 `GyIDService.Verify()` 签名：
```go
func (svc *GyIDService) Verify(username string, userID int64,
    entry EntryType, factors []Factor) (*VerifyResult, error)
```

`entry` 参数可以是 `gyid.EntrySSH` / `gyid.EntryWeb` / `gyid.EntryMobile`——
canonical_input 格式里的 `e=<entry>` 字段会自动区分入口，
但同一 username 永远绑定到同一 geoyuan_user_id（跨入口同一人）。

### 三入口 GyID 示例（同一 samhuang）

```
samhuang: SSH 登录  → GyID = e47b5e46...  | registry.user_id=28
samhuang: Web 登录  → GyID = 2d05505e...  | registry.user_id=28  ← 同一 user！
samhuang: Mobile 登录 → GyID = ?          | registry.user_id=28  ← 同一 user！
```

GyID 值不同（因为 IP + 设备 + GPS 等因子不同），
但都绑定到同一个 `geoyuan_user_id=28` ——
**用户身份稳定，因子集合动态**。

---

## 4. Master Key 共享

SSH / API / 未来 Mobile 后端 **必须用同一份 HMAC key**：

```
/opt/geoyuan-ssh/data/gyid_master.key  ← SSH 进程自动生成
                                        ← API 进程读同一个（GEOYUAN_DATA_DIR 指向这里）
                                        ← 如果 Mobile 后端有独立服务，也要指向同一个文件
```

**部署 checklist**:
1. SSH 首次启动自动生成 → key 存在
2. API 的 `Environment=GEOYUAN_DATA_DIR=/opt/geoyuan-ssh/data` → 读同一个
3. 不要手动改 key 文件（否则所有已算的 GyID 都会失效）
4. key 轮换要双 key 过渡（90 天轮换，旧 key 留 7 天）

---

## 5. 服务器端 Weights 表（完整三入口）

```go
// gyid.go Weights — 只有列在表里的因子才贡献 confidence
var Weights = map[string]float64{
    // —— 三入口通用 ——
    "src_ip":              0.20,  // 服务器端自证，最硬
    // —— Phase 1 SSH 独有 ——
    "ssh_pubkey_fp":       0.25,  // SSH 协议层
    "hostname":            0.05,  // Reverse DNS
    "os_kernel":           0.05,  // UA 核心
    // —— Phase 2 Web ——
    "browser_fp":          0.10,  // Canvas + WebGL
    "webauthn_cred":       0.25,  // FIDO2（如果用户启用）
    "gps":                 0.10,  // navigator.geolocation / CLLocation / FusedLocation
    "photo_exif_gps":      0.05,  // 相册 EXIF GPS
    // —— Phase 3 Mobile ——
    "device_check":        0.25,  // DeviceCheck / Play Integrity ⭐ 最高等级
    "device_id":           0.15,  // IDFV / ANDROID_ID
    "bssid":               0.05,  // WiFi BSSID（辅助）
}

// 入口 bonus（服务器自证因子最多的入口额外 +0.05）
// entry == EntrySSH || EntryWeb || EntryMobile → +0.05
```

### confidence 阈值

```go
const ChallengeThreshold = 0.50  // ← 低于此需要额外挑战（Phase 1/2/3 只打日志，Phase 4 实现挑战）
const AutoBindThreshold  = 0.70  // ← 高于此自动绑定新 GyID（同一用户新设备）
```

---

## 6. 安全威胁与对策

| 威胁 | 影响 | 对策 |
|---|---|---|
| **Mobile DeviceCheck 绕过**（root + Magisk）| 低 | Play Integrity 有 hardware-backed binding；confidence 里 device_check=0.25 但单因子不会让 confidence 爆表 |
| **GPS spoof** | 低 | gps 只占 0.10，权重被 device_check/device_id 盖过 |
| **非授权因子提交** | 极低 | HMAC server_master_key 客户端拿不到 → 客户端算不出正确 GyID |
| **challenge 重放** | 无 | challengeStore.Consume() 一次性消费（consume-on-read），TLL 2min |
| **跨入口身份碰撞**（同一用户名跨不同 IP/设备）| 无 | GyID 会不同，但 registry 绑定到同一 geoyuan_user_id → 服务端自动合并 |
| **JWT 偷取**（手机丢了）| 中 | token 存 secure storage（Keychain / EncryptedSharedPreferences）；1h 过期；可手动 revoke（Phase 4 加黑名单） |
