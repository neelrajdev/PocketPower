package com.pocketpower.app.data

import org.json.JSONObject
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL

/**
 * Tiny HTTP client for the laptop API. It uses HttpURLConnection (built into
 * Android) so the app needs no networking library.
 *
 * All methods block and must run off the main thread.
 */
class PocketPowerClient {

    fun pair(host: String, port: Int, code: String, deviceName: String): PairResult {
        val body = JSONObject().put("code", code).put("name", deviceName).toString()
        val json = call("POST", "/v1/pair", host, port, body, null)
        val id = json.optString("device_id", "")
        val key = json.optString("device_key", "")
        if (id.isEmpty() || key.isEmpty()) throw PpException("bad_reply", Errors.forCode("bad_reply"))
        return PairResult(id, key, json.optString("laptop", "Laptop"))
    }

    fun command(creds: Creds, host: String, port: Int, action: String) {
        val body = JSONObject().put("action", action).toString()
        call("POST", "/v1/command", host, port, body, creds)
    }

    fun status(creds: Creds, host: String, port: Int): StatusResult {
        val json = call("GET", "/v1/status", host, port, "", creds)
        return StatusResult(name = json.optString("name", ""), paused = json.optBoolean("paused", false))
    }

    fun clipboard(creds: Creds, host: String, port: Int, text: String) {
        val body = JSONObject().put("text", text).toString()
        call("POST", "/v1/clipboard", host, port, body, creds)
    }

    private fun call(
        method: String,
        path: String,
        host: String,
        port: Int,
        body: String,
        creds: Creds?,
    ): JSONObject {
        val bytes = body.toByteArray(Charsets.UTF_8)
        val conn: HttpURLConnection
        try {
            conn = URL("http://$host:$port$path").openConnection() as HttpURLConnection
        } catch (e: Exception) {
            throw PpException("network", Errors.forIo())
        }
        try {
            conn.requestMethod = method
            conn.connectTimeout = CONNECT_TIMEOUT_MS
            conn.readTimeout = READ_TIMEOUT_MS
            conn.useCaches = false
            conn.instanceFollowRedirects = false
            conn.setRequestProperty("Accept", "application/json")
            if (creds != null) {
                val timestamp = (System.currentTimeMillis() / 1000).toString()
                val nonce = Protocol.randomNonce()
                val hash = Protocol.bodyHash(bytes)
                val canonical = Protocol.canonical(creds.deviceId, timestamp, nonce, method, path, hash)
                conn.setRequestProperty("X-PP-Device", creds.deviceId)
                conn.setRequestProperty("X-PP-Timestamp", timestamp)
                conn.setRequestProperty("X-PP-Nonce", nonce)
                conn.setRequestProperty("X-PP-Signature", Protocol.sign(creds.key, canonical))
            }
            if (method != "GET") {
                conn.doOutput = true
                conn.setRequestProperty("Content-Type", "application/json; charset=utf-8")
                conn.setFixedLengthStreamingMode(bytes.size)
                conn.outputStream.use { it.write(bytes) }
            }
            val status = conn.responseCode
            val stream = if (status in 200..299) conn.inputStream else conn.errorStream
            val text = stream?.bufferedReader(Charsets.UTF_8)?.use { it.readText() }.orEmpty()
            val json = try {
                JSONObject(text)
            } catch (e: Exception) {
                JSONObject()
            }
            if (status !in 200..299) {
                // Some HTTP stacks hide the error body (for example on 401),
                // so fall back to the status code when the body is empty.
                val code = json.optString("error", "").ifEmpty { fallbackCode(status) }
                throw PpException(code, if (code.startsWith("http_")) Errors.OFFLINE_LOCAL else Errors.forCode(code))
            }
            if (!json.optBoolean("ok", true)) {
                val code = json.optString("error", "unknown")
                throw PpException(code, Errors.forCode(code))
            }
            return json
        } catch (e: PpException) {
            throw e
        } catch (e: IOException) {
            throw PpException("network", Errors.forIo())
        } catch (e: Exception) {
            throw PpException("network", Errors.forIo())
        } finally {
            conn.disconnect()
        }
    }

    private fun fallbackCode(status: Int): String = when (status) {
        400 -> "bad_request"
        401 -> "unauthorized"
        409 -> "full"
        413 -> "too_long"
        423 -> "paused"
        else -> "http_$status"
    }

    companion object {
        const val CONNECT_TIMEOUT_MS = 2500
        const val READ_TIMEOUT_MS = 4500
    }
}
