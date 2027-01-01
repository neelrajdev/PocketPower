package com.pocketpower.app.data

import org.json.JSONArray
import org.json.JSONObject
import java.io.ByteArrayOutputStream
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
        val reply = call("POST", "/v1/pair", host, port, body.toByteArray(Charsets.UTF_8), null)
        val id = reply.optString("device_id", "")
        val key = reply.optString("device_key", "")
        if (id.isEmpty() || key.isEmpty()) throw PpException("bad_reply", Errors.forCode("bad_reply"))
        return PairResult(id, key, reply.optString("laptop", "Laptop"))
    }

    fun command(creds: Creds, host: String, port: Int, action: String, minutes: Int? = null, id: String? = null) {
        val body = JSONObject().put("action", action)
        if (minutes != null) body.put("minutes", minutes)
        if (id != null) body.put("id", id)
        call("POST", "/v1/command", host, port, body.toString().toByteArray(Charsets.UTF_8), creds)
    }

    /** Sends cancel or sleep_in_cancel and reports whether something was waiting. */
    fun cancel(creds: Creds, host: String, port: Int, action: String): CancelResult {
        val body = JSONObject().put("action", action).toString()
        val reply = call("POST", "/v1/command", host, port, body.toByteArray(Charsets.UTF_8), creds)
        return CancelResult(reply.optBoolean("cancelled", false))
    }

    fun status(creds: Creds, host: String, port: Int): StatusResult {
        val reply = call("GET", "/v1/status", host, port, ByteArray(0), creds)
        return parseStatus(reply)
    }

    fun clipboard(creds: Creds, host: String, port: Int, text: String) {
        val body = JSONObject().put("text", text).toString()
        call("POST", "/v1/clipboard", host, port, body.toByteArray(Charsets.UTF_8), creds)
    }

    /** Uploads one chunk of a file. Returns the reply JSON. */
    fun uploadChunk(
        creds: Creds,
        host: String,
        port: Int,
        fileId: String,
        name: String,
        offset: Long,
        chunk: ByteArray,
        final: Boolean,
    ): JSONObject {
        val headers = mapOf(
            Protocol.HEADER_FILE_ID to fileId,
            Protocol.HEADER_FILE_NAME to Protocol.encodeFileName(name),
            Protocol.HEADER_FILE_OFFSET to offset.toString(),
            Protocol.HEADER_FILE_FINAL to if (final) "1" else "0",
        )
        return call("POST", "/v1/file", host, port, chunk, creds, headers)
    }

    fun listFiles(creds: Creds, host: String, port: Int): List<RemoteFile> {
        val reply = call("GET", "/v1/files", host, port, ByteArray(0), creds)
        val arr = reply.optJSONArray("files") ?: return emptyList()
        return parseFileList(arr)
    }

    /** Downloads one chunk of a shared file from the laptop. */
    fun downloadChunk(creds: Creds, host: String, port: Int, name: String, offset: Long): FileChunk {
        val headers = mapOf(
            Protocol.HEADER_FILE_NAME to Protocol.encodeFileName(name),
            Protocol.HEADER_FILE_OFFSET to offset.toString(),
        )
        val raw = request("GET", "/v1/file", host, port, ByteArray(0), creds, headers)
        return FileChunk(raw.body, raw.total)
    }

    // ------------------------------------------------------------- internals

    private class Raw(val body: ByteArray, val total: Long)

    private fun call(
        method: String,
        path: String,
        host: String,
        port: Int,
        body: ByteArray,
        creds: Creds?,
        extraHeaders: Map<String, String> = emptyMap(),
    ): JSONObject {
        val raw = request(method, path, host, port, body, creds, extraHeaders)
        val text = String(raw.body, Charsets.UTF_8)
        return try {
            JSONObject(text)
        } catch (e: Exception) {
            JSONObject()
        }
    }

    /**
     * Opens the connection, signs the request and returns the answer bytes.
     * A non-2xx answer becomes a PpException with a plain message.
     */
    private fun request(
        method: String,
        path: String,
        host: String,
        port: Int,
        body: ByteArray,
        creds: Creds?,
        extraHeaders: Map<String, String> = emptyMap(),
    ): Raw {
        val conn: HttpURLConnection
        try {
            conn = URL("http://$host:$port$path").openConnection() as HttpURLConnection
        } catch (e: Exception) {
            throw PpException("network", Errors.forIo())
        }
        try {
            conn.requestMethod = method
            conn.connectTimeout = CONNECT_TIMEOUT_MS
            conn.readTimeout = if (path == "/v1/file") FILE_READ_TIMEOUT_MS else READ_TIMEOUT_MS
            conn.useCaches = false
            conn.instanceFollowRedirects = false
            conn.setRequestProperty("Accept", "application/json")
            if (creds != null) {
                val timestamp = (System.currentTimeMillis() / 1000).toString()
                val nonce = Protocol.randomNonce()
                val hash = Protocol.bodyHash(body)
                val canonical = Protocol.canonical(creds.deviceId, timestamp, nonce, method, path, hash)
                conn.setRequestProperty("X-PP-Device", creds.deviceId)
                conn.setRequestProperty("X-PP-Timestamp", timestamp)
                conn.setRequestProperty("X-PP-Nonce", nonce)
                conn.setRequestProperty("X-PP-Signature", Protocol.sign(creds.key, canonical))
            }
            for ((k, v) in extraHeaders) conn.setRequestProperty(k, v)
            if (method != "GET") {
                conn.doOutput = true
                conn.setRequestProperty("Content-Type", "application/json; charset=utf-8")
                conn.setFixedLengthStreamingMode(body.size)
                conn.outputStream.use { it.write(body) }
            }
            val status = conn.responseCode
            val isFileDownload = path == "/v1/file" && method == "GET"
            if (status !in 200..299) {
                val errText = conn.errorStream?.bufferedReader(Charsets.UTF_8)?.use { it.readText() }.orEmpty()
                val json = try {
                    JSONObject(errText)
                } catch (e: Exception) {
                    JSONObject()
                }
                val code = json.optString("error", "").ifEmpty { fallbackCode(status) }
                throw PpException(code, if (code.startsWith("http_")) Errors.OFFLINE_LOCAL else Errors.forCode(code))
            }
            val bytes = conn.inputStream.use { readAll(it) }
            if (isFileDownload) {
                val total = conn.getHeaderField(Protocol.HEADER_FILE_TOTAL)?.toLongOrNull() ?: bytes.size.toLong()
                return Raw(bytes, total)
            }
            if (bytes.isEmpty()) return Raw(bytes, 0)
            val json = try {
                JSONObject(String(bytes, Charsets.UTF_8))
            } catch (e: Exception) {
                JSONObject()
            }
            if (!json.optBoolean("ok", true)) {
                val code = json.optString("error", "unknown")
                throw PpException(code, Errors.forCode(code))
            }
            return Raw(bytes, 0)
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

    private fun readAll(input: java.io.InputStream): ByteArray {
        val out = ByteArrayOutputStream()
        val buf = ByteArray(16 * 1024)
        while (true) {
            val n = input.read(buf)
            if (n < 0) break
            out.write(buf, 0, n)
        }
        return out.toByteArray()
    }

    private fun fallbackCode(status: Int): String = when (status) {
        400 -> "bad_request"
        401 -> "unauthorized"
        404 -> "not_found"
        409 -> "bad_offset"
        413 -> "too_large"
        423 -> "paused"
        else -> "http_$status"
    }

    companion object {
        const val CONNECT_TIMEOUT_MS = 2500
        const val READ_TIMEOUT_MS = 8000
        const val FILE_READ_TIMEOUT_MS = 20000

        /** Parses the JSON of GET /v1/status. Separate from the network so tests can call it. */
        fun parseStatus(reply: JSONObject): StatusResult {
            val pending = reply.optJSONObject("pending")?.let {
                PendingInfo(it.optString("action", ""), it.optInt("seconds_left", 0))
            }
            val timer = reply.optJSONObject("sleep_timer")?.let {
                SleepTimerInfo(it.optInt("minutes", 0), it.optInt("seconds_left", 0))
            }
            val stats = reply.optJSONObject("stats")?.let {
                StatsInfo(
                    batteryPercent = it.optInt("battery_percent", -1),
                    charging = it.optBoolean("charging", false),
                    batteryPresent = it.optBoolean("battery_present", false),
                    cpuPercent = it.optInt("cpu_percent", 0),
                    diskFreeMb = it.optLong("disk_free_mb", 0),
                    diskTotalMb = it.optLong("disk_total_mb", 0),
                )
            }
            val commands = reply.optJSONArray("commands")?.let { parseCommands(it) } ?: emptyList()
            val ping = reply.optJSONObject("ping")?.let {
                PingInfo(it.optLong("id", 0), it.optString("text", ""), it.optLong("at", 0))
            }
            return StatusResult(
                name = reply.optString("name", ""),
                paused = reply.optBoolean("paused", false),
                pending = pending,
                sleepTimer = timer,
                stats = stats,
                commands = commands,
                ping = ping,
            )
        }

        private fun parseCommands(arr: JSONArray): List<CommandInfo> {
            val out = ArrayList<CommandInfo>(arr.length())
            for (i in 0 until arr.length()) {
                val o = arr.optJSONObject(i) ?: continue
                val id = o.optString("id", "")
                val name = o.optString("name", "")
                if (id.isNotEmpty() && name.isNotEmpty()) out.add(CommandInfo(id, name))
            }
            return out
        }

        private fun parseFileList(arr: JSONArray): List<RemoteFile> {
            val out = ArrayList<RemoteFile>(arr.length())
            for (i in 0 until arr.length()) {
                val o = arr.optJSONObject(i) ?: continue
                val name = o.optString("name", "")
                if (name.isNotEmpty()) out.add(RemoteFile(name, o.optLong("size", 0)))
            }
            return out
        }
    }
}
