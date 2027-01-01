package com.pocketpower.app.data

import java.security.MessageDigest
import java.security.SecureRandom
import java.util.Base64
import java.util.Locale
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

/**
 * The parts of the protocol that both apps share: the signed string format,
 * ports and constants. This must match agent/internal/auth in the Go agent.
 */
object Protocol {
    const val TAG = "pp1"
    const val HTTP_PORT = 47824
    const val UDP_PORT = 47823
    const val MULTICAST_ADDRESS = "239.255.47.82"
    const val DISCOVERY_PROBE = "POCKETPOWER_DISCOVER_V1"

    const val ACTION_SLEEP = "sleep"
    const val ACTION_RESTART = "restart"
    const val ACTION_SHUTDOWN = "shutdown"
    const val ACTION_CANCEL = "cancel"

    const val ACTION_LOCK = "lock"
    const val ACTION_LOCK_MUTE = "lock_mute"
    const val ACTION_MUTE = "mute"
    const val ACTION_PLAY_PAUSE = "play_pause"
    const val ACTION_NEXT = "next"
    const val ACTION_VOLUME_UP = "volume_up"
    const val ACTION_VOLUME_DOWN = "volume_down"
    const val ACTION_FIND = "find"

    const val ACTION_SLEEP_IN = "sleep_in"
    const val ACTION_SLEEP_IN_CANCEL = "sleep_in_cancel"
    const val ACTION_CUSTOM = "custom"

    // File transfer chunks, same limits as the Go agent.
    const val MAX_FILE_CHUNK = 512 * 1024
    const val UPLOAD_CHUNK = 128 * 1024
    const val DOWNLOAD_CHUNK = 256 * 1024
    const val MAX_FILE_SIZE = 100L * 1024 * 1024

    // Header names for file transfer.
    const val HEADER_FILE_NAME = "X-PP-File-Name"
    const val HEADER_FILE_ID = "X-PP-File-Id"
    const val HEADER_FILE_OFFSET = "X-PP-File-Offset"
    const val HEADER_FILE_FINAL = "X-PP-File-Final"
    const val HEADER_FILE_TOTAL = "X-PP-File-Total"

    fun bodyHash(body: ByteArray): String =
        hex(MessageDigest.getInstance("SHA-256").digest(body))

    fun bodyHash(text: String): String = bodyHash(text.toByteArray(Charsets.UTF_8))

    /**
     * pp1
     * <device id>
     * <unix seconds>
     * <nonce>
     * <METHOD>
     * <path>
     * <sha256 hex of body>
     */
    fun canonical(
        deviceId: String,
        timestamp: String,
        nonce: String,
        method: String,
        path: String,
        bodyHash: String,
    ): String = listOf(
        TAG,
        deviceId,
        timestamp,
        nonce,
        method.uppercase(Locale.ROOT),
        path,
        bodyHash.lowercase(Locale.ROOT),
    ).joinToString("\n")

    fun sign(key: ByteArray, canonical: String): String {
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(key, "HmacSHA256"))
        return hex(mac.doFinal(canonical.toByteArray(Charsets.UTF_8)))
    }

    fun hex(bytes: ByteArray): String {
        val sb = StringBuilder(bytes.size * 2)
        for (b in bytes) sb.append(String.format(Locale.ROOT, "%02x", b.toInt() and 0xff))
        return sb.toString()
    }

    fun decodeKey(base64: String): ByteArray = Base64.getDecoder().decode(base64)

    fun randomNonce(): String {
        val raw = ByteArray(16)
        SecureRandom().nextBytes(raw)
        return hex(raw)
    }

    fun encodeFileName(name: String): String =
        Base64.getEncoder().encodeToString(name.toByteArray(Charsets.UTF_8))
}

/** Credentials of this phone, received once during pairing. */
class Creds(val deviceId: String, val key: ByteArray)

/** Pairing result from the laptop. */
data class PairResult(val deviceId: String, val deviceKey: String, val laptop: String)

/** A shutdown or restart waiting for its cancel window to end. */
data class PendingInfo(val action: String, val secondsLeft: Int)

/** The "Sleep in N min" timer on the laptop. */
data class SleepTimerInfo(val minutes: Int, val secondsLeft: Int)

/** Laptop numbers from GET /v1/status. */
data class StatsInfo(
    val batteryPercent: Int,
    val charging: Boolean,
    val batteryPresent: Boolean,
    val cpuPercent: Int,
    val diskFreeMb: Long,
    val diskTotalMb: Long,
)

/** One custom button defined in the laptop tray. */
data class CommandInfo(val id: String, val name: String)

/** The latest "ping me when done" message from a script on the laptop. */
data class PingInfo(val id: Long, val text: String, val at: Long)

/** Answer of GET /v1/status. */
data class StatusResult(
    val name: String,
    val paused: Boolean,
    val pending: PendingInfo? = null,
    val sleepTimer: SleepTimerInfo? = null,
    val stats: StatsInfo? = null,
    val commands: List<CommandInfo> = emptyList(),
    val ping: PingInfo? = null,
)

/** Answer of POST /v1/command for cancel and sleep timer cancel. */
data class CancelResult(val cancelled: Boolean)

/** One file in the laptop's shared folder. */
data class RemoteFile(val name: String, val size: Long)

/** One chunk of a file download and the full file size. */
class FileChunk(val bytes: ByteArray, val total: Long)

/** An error with a plain-language message that is safe to show to the user. */
class PpException(val code: String, val userMessage: String) : Exception(code)

/** Plain-language messages for every error the app can show. */
object Errors {
    const val NOT_PAIRED = "This phone is not paired with this laptop. Pair it again."

    const val OFFLINE_LOCAL =
        "Laptop is offline. Check that PocketPower is running on the laptop and that both devices are on the same Wi-Fi or hotspot."

    const val OFFLINE_SAME_NETWORK =
        "Not on the same network. Connect both devices to the same Wi-Fi or to the phone's hotspot, or use Tailscale."

    const val OFFLINE_TAILSCALE =
        "Laptop is offline. Cannot reach it over Tailscale. Check that Tailscale is on and connected on both devices."

    fun forCode(code: String?): String = when (code) {
        "clock" -> "The phone clock and the laptop clock do not match. Set the correct date and time on both devices."
        "unauthorized" -> NOT_PAIRED
        "replay" -> "The request was already used. Try again."
        "paused" -> "Laptop is paused. Resume it in the laptop tray app."
        "bad_code" -> "The pairing code is wrong or expired. Look at the new code in the laptop tray app."
        "full" -> "Too many phones are paired. Unpair one in the laptop tray app first."
        "bad_action" -> "The laptop does not allow that action."
        "bad_minutes" -> "The sleep timer must be 15, 30 or 60 minutes."
        "unknown_command" -> "That custom button no longer exists on the laptop. It was removed in the tray app."
        "command_failed" -> "The laptop could not run that custom button."
        "too_long" -> "The text is too long. Keep it under 8000 characters."
        "empty_text" -> "Type some text first."
        "clipboard_failed" -> "The laptop could not copy the text to its clipboard."
        "bad_name" -> "The laptop does not allow that file name."
        "bad_offset" -> "The file transfer was interrupted. Try again."
        "too_large" -> "The file is too large. The limit is 100 MB."
        "file_failed" -> "The laptop could not save or read the file."
        "not_found" -> "That file is no longer in the laptop's shared folder."
        else -> "Something went wrong. Try again."
    }

    fun forIo(): String = OFFLINE_LOCAL
}
