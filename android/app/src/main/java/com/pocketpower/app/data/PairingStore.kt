package com.pocketpower.app.data

import android.content.Context

/** Stores this phone's pairing on the device. No account, no cloud. */
class PairingStore(context: Context) {
    private val prefs = context.applicationContext.getSharedPreferences("pocketpower", Context.MODE_PRIVATE)

    val deviceId: String? get() = prefs.getString(KEY_DEVICE_ID, null)
    val deviceKey: String? get() = prefs.getString(KEY_DEVICE_KEY, null)
    val laptopName: String get() = prefs.getString(KEY_LAPTOP, "") ?: ""

    var tailscaleHost: String
        get() = prefs.getString(KEY_TAILSCALE, "") ?: ""
        set(value) {
            prefs.edit().putString(KEY_TAILSCALE, value.trim()).apply()
        }

    /** The last ping ID the phone already showed as a notification. */
    var lastPingId: Long
        get() = prefs.getLong(KEY_LAST_PING, 0L)
        set(value) {
            prefs.edit().putLong(KEY_LAST_PING, value).apply()
        }

    fun isPaired(): Boolean = !deviceId.isNullOrEmpty() && !deviceKey.isNullOrEmpty()

    fun creds(): Creds? {
        val id = deviceId ?: return null
        val key = deviceKey ?: return null
        return try {
            Creds(id, Protocol.decodeKey(key))
        } catch (e: Exception) {
            null
        }
    }

    fun savePairing(deviceId: String, deviceKey: String, laptop: String, tailscale: String) {
        prefs.edit()
            .putString(KEY_DEVICE_ID, deviceId)
            .putString(KEY_DEVICE_KEY, deviceKey)
            .putString(KEY_LAPTOP, laptop)
            .putString(KEY_TAILSCALE, tailscale.trim())
            .apply()
    }

    fun forget() {
        prefs.edit().clear().apply()
    }

    companion object {
        private const val KEY_DEVICE_ID = "device_id"
        private const val KEY_DEVICE_KEY = "device_key"
        private const val KEY_LAPTOP = "laptop"
        private const val KEY_TAILSCALE = "tailscale"
        private const val KEY_LAST_PING = "last_ping_id"
    }
}
