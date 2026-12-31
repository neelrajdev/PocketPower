package com.pocketpower.app.data

import android.content.Context
import android.net.wifi.WifiManager
import android.os.SystemClock
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import java.net.DatagramPacket
import java.net.Inet4Address
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.MulticastSocket
import java.net.NetworkInterface
import java.net.SocketTimeoutException

/**
 * Listens for PocketPower beacons on UDP 47823 and sends a tiny probe so the
 * laptop answers right away. Works on home Wi-Fi and on the phone's hotspot.
 */
class BeaconListener(
    private val context: Context,
    private val onBeacon: (Discovered) -> Unit,
) {
    private var job: Job? = null

    fun start(scope: CoroutineScope) {
        if (job != null) return
        job = scope.launch(Dispatchers.IO) { runLoop() }
    }

    private suspend fun runLoop() {
        val wifi = context.applicationContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager
        val lock = try {
            wifi?.createMulticastLock("pocketpower")?.apply {
                setReferenceCounted(false)
                acquire()
            }
        } catch (e: Exception) {
            null
        }
        try {
            while (currentCoroutineContext().isActive) {
                var socket: MulticastSocket? = null
                try {
                    socket = openSocket()
                    val probe = Protocol.DISCOVERY_PROBE.toByteArray(Charsets.UTF_8)
                    val targets = probeTargets()
                    var lastProbe = 0L
                    while (currentCoroutineContext().isActive) {
                        val now = SystemClock.elapsedRealtime()
                        if (now - lastProbe >= PROBE_EVERY_MS) {
                            lastProbe = now
                            for (addr in targets) {
                                try {
                                    socket.send(DatagramPacket(probe, probe.size, addr, Protocol.UDP_PORT))
                                } catch (e: Exception) {
                                    // One bad target must not stop the others.
                                }
                            }
                        }
                        val buf = ByteArray(1024)
                        val packet = DatagramPacket(buf, buf.size)
                        try {
                            socket.receive(packet)
                        } catch (e: SocketTimeoutException) {
                            continue
                        }
                        val text = String(packet.data, packet.offset, packet.length, Charsets.UTF_8)
                        val beacon = BeaconParser.parse(text) ?: continue
                        val host = packet.address?.hostAddress ?: continue
                        onBeacon(Discovered(beacon, host))
                    }
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    if (!currentCoroutineContext().isActive) break
                    delay(RETRY_MS)
                } finally {
                    try {
                        socket?.close()
                    } catch (e: Exception) {
                        // ignore
                    }
                }
            }
        } finally {
            try {
                lock?.release()
            } catch (e: Exception) {
                // ignore
            }
        }
    }

    private fun openSocket(): MulticastSocket {
        val s = MulticastSocket(null)
        s.reuseAddress = true
        s.broadcast = true
        s.bind(InetSocketAddress(Protocol.UDP_PORT))
        s.soTimeout = RECEIVE_TIMEOUT_MS
        try {
            val group: java.net.SocketAddress =
                InetSocketAddress(InetAddress.getByName(Protocol.MULTICAST_ADDRESS), Protocol.UDP_PORT)
            s.joinGroup(group, null)
        } catch (e: Exception) {
            // Multicast can be blocked on some networks; broadcast still works.
        }
        return s
    }

    /** Where to send probes: every local subnet broadcast plus the group. */
    private fun probeTargets(): List<InetAddress> {
        val out = mutableListOf<InetAddress>()
        try {
            out.add(InetAddress.getByName("255.255.255.255"))
        } catch (e: Exception) {
            // ignore
        }
        try {
            out.add(InetAddress.getByName(Protocol.MULTICAST_ADDRESS))
        } catch (e: Exception) {
            // ignore
        }
        try {
            val ifaces = NetworkInterface.getNetworkInterfaces()
            while (ifaces != null && ifaces.hasMoreElements()) {
                val nif = ifaces.nextElement()
                if (!nif.isUp || nif.isLoopback) continue
                for (ia in nif.interfaceAddresses) {
                    val addr = ia.address
                    val bcast = ia.broadcast
                    if (bcast != null && addr is Inet4Address && !addr.isLoopbackAddress && !addr.isLinkLocalAddress) {
                        out.add(bcast)
                    }
                }
            }
        } catch (e: Exception) {
            // ignore
        }
        return out.distinct()
    }

    companion object {
        private const val PROBE_EVERY_MS = 1500L
        private const val RECEIVE_TIMEOUT_MS = 1000
        private const val RETRY_MS = 1200L
    }
}
