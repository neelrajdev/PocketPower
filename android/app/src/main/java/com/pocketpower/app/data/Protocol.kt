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
}

/** Credentials of this phone, received once during pairing. */
class Creds(val deviceId: String, val key: ByteArray)

/** Pairing result from the laptop. */
data class PairResult(val deviceId: String, val deviceKey: String, val laptop: String)

/** Answer of GET /v1/status. */
data class StatusResult(val name: String, val paused: Boolean)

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
        "bad_action" -> "The laptop does not allow that action. Only sleep, restart and shut down work."
        "too_long" -> "The text is too long. Keep it under 8000 characters."
        "empty_text" -> "Type some text first."
        "clipboard_failed" -> "The laptop could not copy the text to its clipboard."
        else -> "Something went wrong. Try again."
    }

    fun forIo(): String = OFFLINE_LOCAL
}
