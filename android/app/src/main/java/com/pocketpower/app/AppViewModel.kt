package com.pocketpower.app

import android.app.Application
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.Build
import android.os.SystemClock
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.pocketpower.app.data.BeaconListener
import com.pocketpower.app.data.Creds
import com.pocketpower.app.data.Discovered
import com.pocketpower.app.data.Errors
import com.pocketpower.app.data.PairingStore
import com.pocketpower.app.data.PocketPowerClient
import com.pocketpower.app.data.PpException
import com.pocketpower.app.data.Protocol
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull

enum class Screen { HOME, PAIR }
enum class Path { WIFI, HOTSPOT, TAILSCALE }
enum class Conn { SEARCHING, CONNECTED, OFFLINE }

data class UiState(
    val screen: Screen = Screen.PAIR,
    val paired: Boolean = false,
    val laptopName: String = "Laptop",
    val conn: Conn = Conn.SEARCHING,
    val path: Path? = null,
    val host: String? = null,
    val port: Int = Protocol.HTTP_PORT,
    val paused: Boolean = false,
    val busy: String? = null,
    val notice: String? = null,
    val error: String? = null,
    // Pairing screen.
    val discoveredName: String? = null,
    val discoveredHost: String? = null,
    val discoveredPort: Int = Protocol.HTTP_PORT,
    val discoveredTailscale: String = "",
    val codeInput: String = "",
    val tsInput: String = "",
    val pairing: Boolean = false,
    val pairError: String? = null,
    // Daily use.
    val clipboardInput: String = "",
)

class AppViewModel(app: Application) : AndroidViewModel(app) {
    private val store = PairingStore(app)
    private val client = PocketPowerClient()
    private val _state = MutableStateFlow(initialState())
    val state: StateFlow<UiState> = _state.asStateFlow()

    private val beacons = MutableSharedFlow<Discovered>(
        extraBufferCapacity = 8,
        onBufferOverflow = BufferOverflow.DROP_OLDEST,
    )
    private val listener = BeaconListener(app) { beacons.tryEmit(it) }
    private var lastFailure: String? = null

    private sealed interface StatusOutcome {
        data class Ok(val name: String, val paused: Boolean) : StatusOutcome
        data class Denied(val message: String) : StatusOutcome
        data class Failed(val message: String) : StatusOutcome
    }

    private data class Connection(
        val host: String,
        val port: Int,
        val path: Path,
        val status: StatusOutcome.Ok,
        val tailscale: String,
    )

    private fun initialState(): UiState {
        val paired = store.isPaired()
        val laptop = store.laptopName
        return UiState(
            screen = if (paired) Screen.HOME else Screen.PAIR,
            paired = paired,
            laptopName = laptop.ifBlank { "Laptop" },
            tsInput = "",
        )
    }

    init {
        listener.start(viewModelScope)
        viewModelScope.launch {
            beacons.collect { d -> onBeaconForPairing(d) }
        }
        viewModelScope.launch { connectionLoop() }
    }

    // ---------------------------------------------------------------- inputs

    fun setCodeInput(value: String) {
        val digits = value.filter { it.isDigit() }.take(6)
        _state.update { it.copy(codeInput = digits, pairError = null) }
    }

    fun setTsInput(value: String) {
        _state.update { it.copy(tsInput = value.take(253), pairError = null) }
    }

    fun setClipboardInput(value: String) {
        _state.update { it.copy(clipboardInput = value.take(8000)) }
    }

    // ------------------------------------------------------------- pairing

    private fun onBeaconForPairing(d: Discovered) {
        _state.update { s ->
            if (s.screen != Screen.PAIR) s
            else s.copy(
                discoveredName = d.beacon.name,
                discoveredHost = d.host,
                discoveredPort = d.beacon.port,
                discoveredTailscale = d.beacon.tailscale,
            )
        }
    }

    fun pair() {
        val s = _state.value
        if (s.pairing) return
        val code = s.codeInput.trim()
        if (code.length != 6) {
            _state.update { it.copy(pairError = "Enter the 6-digit code shown in the laptop tray app.") }
            return
        }
        val typedTs = s.tsInput.trim()
        val host = s.discoveredHost ?: typedTs.takeIf { it.isNotEmpty() }
        if (host == null) {
            _state.update {
                it.copy(pairError = "No laptop found on this network. Connect to the same Wi-Fi or hotspot, or type the laptop's Tailscale name or IP below.")
            }
            return
        }
        val port = if (s.discoveredHost != null) s.discoveredPort else Protocol.HTTP_PORT
        val tailscale = if (s.discoveredHost != null) s.discoveredTailscale.ifBlank { typedTs } else typedTs
        viewModelScope.launch {
            _state.update { it.copy(pairing = true, pairError = null) }
            val deviceName = "${Build.MANUFACTURER} ${Build.MODEL}".trim().ifEmpty { "Android phone" }
            val result = withContext(Dispatchers.IO) {
                runCatching { client.pair(host, port, code, deviceName) }
            }
            result.onSuccess { r ->
                store.savePairing(r.deviceId, r.deviceKey, r.laptop, tailscale)
                lastFailure = null
                _state.update {
                    it.copy(
                        pairing = false,
                        paired = true,
                        screen = Screen.HOME,
                        laptopName = r.laptop,
                        codeInput = "",
                        tsInput = "",
                        discoveredHost = null,
                        discoveredName = null,
                        pairError = null,
                        error = null,
                        conn = Conn.SEARCHING,
                        path = null,
                        host = null,
                        notice = "Paired with ${r.laptop}.",
                    )
                }
            }.onFailure { e ->
                val msg = (e as? PpException)?.userMessage ?: Errors.OFFLINE_LOCAL
                _state.update { it.copy(pairing = false, pairError = msg) }
            }
        }
    }

    fun forgetLaptop() {
        store.forget()
        lastFailure = null
        _state.update {
            UiState(
                screen = Screen.PAIR,
                paired = false,
                laptopName = "Laptop",
                conn = Conn.SEARCHING,
            )
        }
    }

    // ---------------------------------------------------------- connection

    private fun creds(): Creds? = store.creds()

    private fun localPath(): Path {
        val cm = getApplication<Application>().getSystemService(ConnectivityManager::class.java)
        val caps = cm?.getNetworkCapabilities(cm.activeNetwork)
        val onWifi = caps?.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) == true
        return if (onWifi) Path.WIFI else Path.HOTSPOT
    }

    private suspend fun checkStatus(host: String, port: Int): StatusOutcome {
        val c = creds() ?: return StatusOutcome.Denied(Errors.NOT_PAIRED)
        return withContext(Dispatchers.IO) {
            try {
                val r = client.status(c, host, port)
                StatusOutcome.Ok(r.name, r.paused)
            } catch (e: PpException) {
                if (e.code == "network") StatusOutcome.Failed(Errors.OFFLINE_LOCAL)
                else StatusOutcome.Denied(e.userMessage)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                StatusOutcome.Failed(Errors.OFFLINE_LOCAL)
            }
        }
    }

    private suspend fun findLocal(timeoutMs: Long): Connection? {
        val deadline = SystemClock.elapsedRealtime() + timeoutMs
        while (true) {
            val left = deadline - SystemClock.elapsedRealtime()
            if (left <= 0) return null
            val d = withTimeoutOrNull(left) { beacons.first() } ?: return null
            when (val o = checkStatus(d.host, d.beacon.port)) {
                is StatusOutcome.Ok -> {
                    if (d.beacon.tailscale.isNotBlank()) store.tailscaleHost = d.beacon.tailscale
                    return Connection(d.host, d.beacon.port, localPath(), o, d.beacon.tailscale)
                }
                is StatusOutcome.Failed -> lastFailure = o.message
                is StatusOutcome.Denied -> {
                    lastFailure = o.message
                    _state.update { it.copy(error = o.message) }
                }
            }
        }
    }

    private suspend fun findTailscale(): Connection? {
        val ts = store.tailscaleHost.trim()
        if (ts.isEmpty()) {
            lastFailure = Errors.OFFLINE_SAME_NETWORK
            return null
        }
        return when (val o = checkStatus(ts, Protocol.HTTP_PORT)) {
            is StatusOutcome.Ok -> Connection(ts, Protocol.HTTP_PORT, Path.TAILSCALE, o, ts)
            is StatusOutcome.Failed -> {
                lastFailure = Errors.OFFLINE_TAILSCALE
                null
            }
            is StatusOutcome.Denied -> {
                lastFailure = o.message
                null
            }
        }
    }

    private fun applyConnected(c: Connection) {
        lastFailure = null
        if (c.tailscale.isNotBlank()) store.tailscaleHost = c.tailscale
        _state.update { s ->
            s.copy(
                conn = Conn.CONNECTED,
                path = c.path,
                host = c.host,
                port = c.port,
                paused = c.status.paused,
                laptopName = c.status.name.ifBlank { s.laptopName },
                error = null,
            )
        }
    }

    private suspend fun connectionLoop() {
        while (currentCoroutineContext().isActive) {
            val s = _state.value
            if (!s.paired) {
                _state.update { it.copy(conn = Conn.SEARCHING, path = null, host = null, paused = false) }
                delay(400)
                continue
            }
            lastFailure = null
            val found = findLocal(LOCAL_WAIT_MS) ?: findTailscale()
            if (found == null) {
                val msg = lastFailure ?: Errors.OFFLINE_LOCAL
                _state.update { it.copy(conn = Conn.OFFLINE, path = null, host = null, paused = false, error = msg) }
                delay(RETRY_MS)
                continue
            }
            applyConnected(found)
            stayConnected()
        }
    }

    /** Polls while connected. Returns when the laptop stops answering. */
    private suspend fun stayConnected() {
        while (currentCoroutineContext().isActive) {
            val cur = _state.value
            if (cur.conn != Conn.CONNECTED) return
            val beacon = withTimeoutOrNull(POLL_MS) { beacons.first() }
            val now = _state.value
            val c = creds() ?: return
            val host = now.host ?: return
            if (beacon != null && now.path == Path.TAILSCALE) {
                val o = checkStatus(beacon.host, beacon.beacon.port)
                if (o is StatusOutcome.Ok) {
                    applyConnected(Connection(beacon.host, beacon.beacon.port, localPath(), o, beacon.beacon.tailscale))
                    continue
                }
            }
            val result = withContext(Dispatchers.IO) {
                runCatching { client.status(c, host, now.port) }
            }
            result.onSuccess { r ->
                _state.update {
                    it.copy(
                        conn = Conn.CONNECTED,
                        paused = r.paused,
                        laptopName = r.name.ifBlank { it.laptopName },
                        error = null,
                    )
                }
            }.onFailure { e ->
                val msg = (e as? PpException)?.userMessage ?: Errors.OFFLINE_LOCAL
                lastFailure = msg
                _state.update { it.copy(conn = Conn.SEARCHING, path = null, host = null, paused = false, error = msg) }
                return
            }
        }
    }

    // -------------------------------------------------------------- actions

    fun sendCommand(action: String) {
        val s = _state.value
        if (s.busy != null || !s.paired) return
        val host = s.host
        if (s.conn != Conn.CONNECTED || host == null) {
            _state.update { it.copy(error = Errors.OFFLINE_LOCAL, notice = null) }
            return
        }
        if (s.paused) {
            _state.update { it.copy(error = Errors.forCode("paused"), notice = null) }
            return
        }
        val c = creds() ?: return
        viewModelScope.launch {
            _state.update { it.copy(busy = action, error = null, notice = null) }
            val result = withContext(Dispatchers.IO) {
                runCatching { client.command(c, host, s.port, action) }
            }
            result.onSuccess {
                val notice = when (action) {
                    Protocol.ACTION_SLEEP -> "Sleep command sent. The laptop is going to sleep."
                    Protocol.ACTION_RESTART -> "Restart command sent. The laptop is restarting."
                    else -> "Shut down command sent. The laptop is turning off."
                }
                _state.update { it.copy(busy = null, notice = notice) }
            }.onFailure { e ->
                val msg = (e as? PpException)?.userMessage ?: Errors.OFFLINE_LOCAL
                _state.update { it.copy(busy = null, error = msg) }
            }
        }
    }

    fun sendClipboard() {
        val s = _state.value
        if (s.busy != null) return
        val text = s.clipboardInput.trim()
        if (text.isEmpty()) {
            _state.update { it.copy(error = "Type some text first.") }
            return
        }
        val host = s.host
        if (!s.paired || s.conn != Conn.CONNECTED || host == null) {
            _state.update { it.copy(error = Errors.OFFLINE_LOCAL, notice = null) }
            return
        }
        if (s.paused) {
            _state.update { it.copy(error = Errors.forCode("paused"), notice = null) }
            return
        }
        val c = creds() ?: return
        viewModelScope.launch {
            _state.update { it.copy(busy = "clipboard", error = null, notice = null) }
            val result = withContext(Dispatchers.IO) {
                runCatching { client.clipboard(c, host, s.port, text) }
            }
            result.onSuccess {
                _state.update {
                    it.copy(busy = null, clipboardInput = "", notice = "Text copied to the laptop clipboard.")
                }
            }.onFailure { e ->
                val msg = (e as? PpException)?.userMessage ?: Errors.OFFLINE_LOCAL
                _state.update { it.copy(busy = null, error = msg) }
            }
        }
    }

    companion object {
        private const val LOCAL_WAIT_MS = 4000L
        private const val POLL_MS = 4000L
        private const val RETRY_MS = 2500L
    }
}
