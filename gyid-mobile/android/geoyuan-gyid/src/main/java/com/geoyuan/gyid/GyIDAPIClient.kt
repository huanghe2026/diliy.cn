// GyIDAPIClient.kt — Android 两阶段登录协议
// 和 iOS/Web 共享同一组 API 端点

package com.geoyuan.gyid

import android.util.Log
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject
import java.io.IOException
import java.util.concurrent.TimeUnit

/// GyID 登录结果（等价 iOS GyIDAuthResult）
data class GyIDAuthResult(
    val status: String,
    val gyid: String,
    val confidence: Double,
    val entryType: String,
    val factorCount: Int,
    val newBinding: Boolean,
    val sessionToken: String,
    val sessionExpires: Int,
    val needChallenge: Boolean,
    val geoyuanUserID: Long
) {
    val isOk: Boolean get() = status == "ok"
}

/// GyID API 客户端
class GyIDAPIClient(
    private val baseUrl: String,
    private val client: OkHttpClient = defaultClient()
) {
    private val TAG = "GyIDAPI"

    companion object {
        private fun defaultClient() = OkHttpClient.Builder()
            .connectTimeout(10, TimeUnit.SECONDS)
            .readTimeout(10, TimeUnit.SECONDS)
            .build()
    }

    // MARK: Stage 1 — gyid-init

    /** 返回 (session_id, challenge) 给 complete */
    suspend fun initiate(username: String): Pair<String, String> = withContext(Dispatchers.IO) {
        val body = JSONObject().put("username", username).toString()
        val req = Request.Builder()
            .url("$baseUrl/api/v1/auth/gyid-init")
            .post(body.toRequestBody("application/json".toMediaType()))
            .addHeader("X-Geoyuan-Client", "geoyuan-android")
            .build()

        client.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) {
                val msg = resp.body?.string() ?: "HTTP ${resp.code}"
                throw GyIDError.Server(resp.code, msg)
            }
            val json = JSONObject(resp.body?.string() ?: throw GyIDError.DecodeFailed)
            Pair(json.getString("session_id"), json.getString("challenge"))
        }
    }

    // MARK: Stage 2 — gyid-complete

    /** 提交 challenge + 因子 → GyID + JWT */
    suspend fun complete(
        username: String,
        sessionId: String,
        challenge: String,
        factors: Map<String, String>,
        entry: String = "mobile"
    ): GyIDAuthResult = withContext(Dispatchers.IO) {
        val body = JSONObject().apply {
            put("session_id", sessionId)
            put("challenge", challenge)
            put("username", username)
            put("factors", JSONObject(factors))
            put("entry_type", entry)
        }.toString()

        val req = Request.Builder()
            .url("$baseUrl/api/v1/auth/gyid-complete")
            .post(body.toRequestBody("application/json".toMediaType()))
            .addHeader("X-Geoyuan-Client", "geoyuan-android")
            .build()

        client.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) {
                val msg = resp.body?.string() ?: "HTTP ${resp.code}"
                throw GyIDError.Server(resp.code, msg)
            }
            parseCompleteResponse(resp.body?.string() ?: throw GyIDError.DecodeFailed)
        }
    }

    private fun parseCompleteResponse(jsonStr: String): GyIDAuthResult {
        val j = JSONObject(jsonStr)
        return GyIDAuthResult(
            status = j.optString("status"),
            gyid = j.optString("gyid"),
            confidence = j.optDouble("confidence"),
            entryType = j.optString("entry_type"),
            factorCount = j.optInt("factor_count"),
            newBinding = j.optBoolean("new_binding"),
            sessionToken = j.optString("session_token"),
            sessionExpires = j.optInt("session_expires"),
            needChallenge = j.optBoolean("need_challenge"),
            geoyuanUserID = j.optLong("geoyuan_user_id")
        )
    }
}

sealed class GyIDError : Exception() {
    object Network : GyIDError()
    object DecodeFailed : GyIDError()
    data class Server(val code: Int, override val message: String) : GyIDError()
}
