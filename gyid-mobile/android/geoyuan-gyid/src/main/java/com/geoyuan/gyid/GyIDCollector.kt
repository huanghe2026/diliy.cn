// GyIDCollector.kt — Android GyID 因子采集
//
// 依赖的 Android/Google Play 库:
//   - com.google.android.play:integrity:1.5.0         // Play Integrity API
//   - com.google.android.gms:play-services-location:21.2.0 // FusedLocation
//
// 权限（AndroidManifest.xml 示例见项目根 README）:
//   - ACCESS_FINE_LOCATION, ACCESS_COARSE_LOCATION   // GPS
//   - READ_MEDIA_IMAGES 或 READ_EXTERNAL_STORAGE      // 相册 EXIF
//   - ACCESS_WIFI_STATE                               // WiFi BSSID
//
// 用法:
//   val collector = GyIDCollector(context)
//   val factors = collector.collectFactors()
//   → Map<String, String>，直接传给 API client

package com.geoyuan.gyid

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.location.LocationManager
import android.net.Uri
import android.os.Build
import android.os.SSL_KEYCHAIN_PASSWORD
import android.provider.MediaStore
import android.provider.Settings
import androidx.core.content.ContextCompat
import com.google.android.gms.location.FusedLocationProviderClient
import com.google.android.gms.location.LocationServices
import com.google.android.gms.location.Priority
import com.google.android.play.integrity.IntegrityManager
import com.google.android.play.integrity.IntegrityTokenRequest
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/// GyID 因子采集器（Android）
class GyIDCollector(private val context: Context) {

    private val fusedLocation: FusedLocationProviderClient =
        LocationServices.getFusedLocationProviderClient(context)

    private val playIntegrity: IntegrityManager by lazy(LazyThreadSafetyMode.NONE) {
        IntegrityManager.create(context)
    }

    // ────────────────────────────────────────
    // MARK: 主入口
    // ────────────────────────────────────────

    /** 采集所有可用因子，不可用/未授权的自动跳过 */
    suspend fun collectFactors(): Map<String, String> {
        val factors = mutableMapOf<String, String>()

        // 1. Play Integrity（最高等级，Google 硬件级证明）
        collectPlayIntegrity()?.let { factors["device_check"] = it }

        // 2. Android ID（Settings.Secure.ANDROID_ID，设备级稳定）
        collectAndroidID()?.let { factors["device_id"] = it }

        // 3. GPS（需要 FINE_LOCATION 权限 + 用户授权弹窗）
        collectGPS()?.let { factors["gps"] = it }

        // 4. 相册 EXIF GPS（需要 READ_MEDIA_IMAGES 权限）
        collectPhotoEXIFGPS()?.let { factors["photo_exif_gps"] = it }

        // 5. WiFi SSID BSSID（辅助地理信号）
        collectBSSID()?.let { factors["bssid"] = it }

        return factors
    }

    // ────────────────────────────────────────
    // MARK: 1. Play Integrity
    // ────────────────────────────────────────

    private suspend fun collectPlayIntegrity(): String? {
        return try {
            val request = IntegrityTokenRequest.builder()
                .setNonce(randomNonce())  // 服务端也要验证 nonce 新鲜度
                .build()
            val response = playIntegrity.requestIntegrityToken(request).await()
            response.token
        } catch (_: Exception) {
            // Play Integrity 在模拟器/root 上可能失败 — 静默跳过
            null
        }
    }

    // ────────────────────────────────────────
    // MARK: 2. Android ID
    // ────────────────────────────────────────

    private fun collectAndroidID(): String? {
        return try {
            Settings.Secure.getString(context.contentResolver, Settings.Secure.ANDROID_ID)?.lowercase()
        } catch (_: Exception) { null }
    }

    // ────────────────────────────────────────
    // MARK: 3. FusedLocation GPS
    // ────────────────────────────────────────

    private suspend fun collectGPS(): String? {
        val fine = ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION)
        val coarse = ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_COARSE_LOCATION)
        if (fine != PackageManager.PERMISSION_GRANTED && coarse != PackageManager.PERMISSION_GRANTED) {
            return null
        }

        if (!locationServicesEnabled()) return null

        return try {
            val loc = fusedLocation.getCurrentLocation(
                Priority.PRIORITY_BALANCED_POWER_ACCURACY,
                null
            ).await() ?: return null
            // canonical 格式: "lat,lng"，4 位小数截断
            String.format("%.04f,%.04f", loc.latitude, loc.longitude)
        } catch (_: Exception) { null }
    }

    // ────────────────────────────────────────
    // MARK: 4. 最近相册照片 EXIF GPS
    // ────────────────────────────────────────

    private fun collectPhotoEXIFGPS(): String? {
        val readPerm = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU)
            Manifest.permission.READ_MEDIA_IMAGES
        else
            Manifest.permission.READ_EXTERNAL_STORAGE

        if (ContextCompat.checkSelfPermission(context, readPerm) != PackageManager.PERMISSION_GRANTED) {
            return null
        }

        val proj = arrayOf(MediaStore.Images.Media.DATE_ADDED, MediaStore.Images.Media._ID)
        val cursor = context.contentResolver.query(
            MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
            proj, null, null, "DATE_ADDED DESC LIMIT 1"
        ) ?: return null

        cursor.use { c ->
            if (!c.moveToFirst()) return null
            val idIdx = c.getColumnIndexOrThrow(MediaStore.Images.Media._ID)
            val id = c.getLong(idIdx)
            val uri = Uri.parse("content://media/external/images/media/$id")
            context.contentResolver.openInputStream(uri)?.use { stream ->
                val exif = androidx.exifinterface.media.ExifInterface(stream)
                val latLon = exif.latLong
                if (latLon != null) {
                    return String.format("%.04f,%.04f", latLon[0], latLon[1])
                }
            }
        }
        return null
    }

    // ────────────────────────────────────────
    // MARK: 5. WiFi SSID BSSID
    // ────────────────────────────────────────

    @Suppress("DEPRECATION")
    private fun collectBSSID(): String? {
        if (ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_WIFI_STATE)
            != PackageManager.PERMISSION_GRANTED) return null
        return try {
            val wifi = context.applicationContext.getSystemService(Context.WIFI_SERVICE) as? android.net.wifi.WifiManager
            val info = wifi?.connectionInfo ?: return null
            val bssid = info.bssid ?: return null
            bssid.lowercase().takeIf { it != "00:00:00:00:00:00" }
        } catch (_: Exception) { null }
    }

    // ────────────────────────────────────────
    // MARK: Helpers
    // ────────────────────────────────────────

    private fun locationServicesEnabled(): Boolean {
        val lm = context.getSystemService(Context.LOCATION_SERVICE) as LocationManager
        return lm.isProviderEnabled(LocationManager.GPS_PROVIDER) ||
               lm.isProviderEnabled(LocationManager.NETWORK_PROVIDER)
    }

    private fun randomNonce(): String {
        val chars = "abcdef0123456789"
        return (1..32).map { chars.random() }.joinToString("")
    }
}
