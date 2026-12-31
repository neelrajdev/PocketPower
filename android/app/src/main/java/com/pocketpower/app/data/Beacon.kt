package com.pocketpower.app.data

import org.json.JSONArray
import org.json.JSONObject
import org.json.JSONTokener

/** The small announcement the laptop sends on UDP. */
data class Beacon(
    val name: String,
    val port: Int,
    val ips: List<String>,
    val tailscale: String,
    val version: String,
)

/** A laptop found by discovery, with the address the packet came from. */
data class Discovered(val beacon: Beacon, val host: String)

/**
 * Parses and checks a received beacon. It never throws: anything that is not
 * a valid PocketPower beacon returns null. The rules match the Go agent.
 */
object BeaconParser {
    const val MAX_SIZE = 512
    const val MAX_NAME = 64
    const val MAX_IPS = 8
    const val MAX_VERSION = 24
    const val MAX_TAILSCALE = 253
    private val IPV4 = Regex("^(\\d{1,3})\\.(\\d{1,3})\\.(\\d{1,3})\\.(\\d{1,3})$")
    private const val zeroChar = '\u0000'

    fun parse(text: String): Beacon? {
        val raw = text.trim()
        if (raw.isEmpty() || raw.toByteArray(Charsets.UTF_8).size > MAX_SIZE) return null
        if (!raw.startsWith("{")) return null
        val json = try {
            val tokener = JSONTokener(raw)
            val value = tokener.nextValue() as? JSONObject ?: return null
            // Reject anything after the JSON object (for example "{} junk").
            if (tokener.nextClean() != zeroChar) return null
            value
        } catch (e: Exception) {
            return null
        }
        // org.json is lenient (it turns "1" into 1), so check types by hand
        // to keep the same strict rules as the Go agent.
        val protocol = json.opt("pp")
        if (protocol !is Int || protocol != 1) return null
        val nameValue = json.opt("name")
        if (nameValue !is String) return null
        val name = nameValue.trim()
        if (name.isEmpty() || name.length > MAX_NAME) return null
        val portValue = json.opt("port")
        if (portValue !is Int) return null
        val port = portValue
        if (port !in 1..65535) return null
        val version = optionalString(json, "ver")
        if (version == null || version.length > MAX_VERSION) return null
        val tailscale = optionalString(json, "ts")
        if (tailscale == null || tailscale.length > MAX_TAILSCALE) return null

        val ips = mutableListOf<String>()
        val arrValue = json.opt("ips")
        if (arrValue != null) {
            val arr = arrValue as? JSONArray ?: return null
            if (arr.length() > MAX_IPS) return null
            for (i in 0 until arr.length()) {
                val ip = arr.opt(i) as? String ?: return null
                if (!isIpv4(ip)) return null
                ips.add(ip)
            }
        }
        return Beacon(name = name, port = port, ips = ips, tailscale = tailscale, version = version)
    }

    /** Returns the string value of an optional key, or "" when absent; null when the type is wrong. */
    private fun optionalString(json: JSONObject, key: String): String? {
        if (!json.has(key)) return ""
        val v = json.opt(key)
        return v as? String
    }

    /** Strict dotted-quad check, no name lookup. */
    fun isIpv4(text: String): Boolean {
        val m = IPV4.matchEntire(text) ?: return false
        for (i in 1..4) {
            val part = m.groupValues[i]
            if (part.length > 1 && part.startsWith("0")) return false
            val n = part.toIntOrNull() ?: return false
            if (n !in 0..255) return false
        }
        return true
    }

    /** True when a host string is a valid LAN/Tailscale address we can try. */
    fun looksLikeHost(host: String): Boolean {
        val h = host.trim()
        if (h.isEmpty() || h.length > 253) return false
        if (h.any { it.isWhitespace() || it == '/' || it == ':' }) return false
        return true
    }
}

/** The Tailscale address of this phone, if Tailscale is running. */
object Tailscale {
    private val RANGE = Regex("^100\\.(\\d{1,3})\\.(\\d{1,3})\\.(\\d{1,3})$")

    /** Tailscale uses 100.64.0.0/10. */
    fun isTailscaleIpv4(ip: String): Boolean {
        val m = RANGE.matchEntire(ip.trim()) ?: return false
        val second = m.groupValues[1].toIntOrNull() ?: return false
        return second in 64..127
    }

    /** Returns this phone's own Tailscale IPv4 address, or null when off. */
    fun localAddress(): String? {
        return try {
            val ifaces = java.net.NetworkInterface.getNetworkInterfaces() ?: return null
            while (ifaces.hasMoreElements()) {
                val nif = ifaces.nextElement()
                if (!nif.isUp) continue
                val byName = nif.name.contains("tailscale", ignoreCase = true)
                for (ia in nif.interfaceAddresses) {
                    val addr = ia.address
                    if (addr is java.net.Inet4Address) {
                        val host = addr.hostAddress ?: continue
                        if (byName || isTailscaleIpv4(host)) return host
                    }
                }
            }
            null
        } catch (e: Exception) {
            null
        }
    }

    /** True when the address is Tailscale, so the UI can say "Tailscale". */
    fun isTailscaleHost(host: String): Boolean {
        if (isTailscaleIpv4(host)) return true
        return host.trim().endsWith(".ts.net", ignoreCase = true) || host.trim().endsWith(".tailscale.net", ignoreCase = true)
    }
}
