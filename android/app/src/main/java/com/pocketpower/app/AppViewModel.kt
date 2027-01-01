package com.pocketpower.app

import android.app.Application
import android.content.ContentValues
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.os.SystemClock
import android.provider.MediaStore
import android.provider.OpenableColumns
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.pocketpower.app.data.BeaconListener
import com.pocketpower.app.data.CommandInfo
import com.pocketpower.app.data.Creds
import com.pocketpower.app.data.Discovered
import com.pocketpower.app.data.Errors
import com.pocketpower.app.data.PairingStore
import com.pocketpower.app.data.PocketPowerClient
import com.pocketpower.app.data.PpException
import com.pocketpower.app.data.Protocol
import com.pocketpower.app.data.RemoteFile
import com.pocketpower.app.data.StatsInfo
import com.pocketpower.app.data.StatusResult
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
import java.io.File
import java.io.FileOutputStream
import java.io.InputStream
import java.io.OutputStream
import java.security.SecureRandom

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
    // New in 1.1.0.
    val pendingAction: String? = null,
    val pendingSeconds: Int = 0,
    val sleepTimerMinutes: Int = 0,
    val sleepTimerSeconds: Int = 0,
    val stats: StatsInfo? = null,
    val commands: List<CommandInfo> = emptyList(),
    val files: List<RemoteFile> = emptyList(),
    val filesLoaded: Boolean = false,
    val transfer: String? = null,
)

class AppViewModel(app: Application) : AndroidViewModel(app) {
    private val store = PairingStore(app)
    private val client = PocketPowerClient()
    private val notifier = PocketPowerNotifier(app)
    private val _state = MutableStateFlow(initialState())
    val state: StateFlow<UiState> = _state.asStateFlow()

    private val beacons = MutableSharedFlow<Discovered>(
        extraBufferCapacity = 8,
        onBufferOverflow = BufferOverflow.DROP_OLDEST,
    )
    private val listener = BeaconListener(app) { beacons.tryEmit(it) }
    private var lastFailure: String? = null
    private var pendingShare: String? = null

    private sealed interface StatusOutcome {
        data class Ok(val status: StatusResult) : StatusOutcome
        data class Denied(val message: String) : StatusOutcome
        data class Failed(val message: String) : StatusOutcome
    }

    private data class Connection(
        val host: String,
        val port: Int,
        val path: Path,
        val status: StatusResult,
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
        viewModelScope.launch { countdownLoop() }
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
        pendingShare = null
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
                StatusOutcome.Ok(client.status(c, host, port))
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
                    return Connection(d.host, d.beacon.port, localPath(), o.status, d.beacon.tailscale)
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
            is StatusOutcome.Ok -> Connection(ts, Protocol.HTTP_PORT, Path.TAILSCALE, o.status, ts)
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
        applyStatus(c.status)
    }

    /** Copies the laptop numbers and lists from a status answer into the UI. */
    private fun applyStatus(r: StatusResult) {
        _state.update { s ->
            s.copy(
                paused = r.paused,
                laptopName = r.name.ifBlank { s.laptopName },
                stats = r.stats ?: s.stats,
                commands = r.commands,
                pendingAction = r.pending?.action,
                pendingSeconds = r.pending?.secondsLeft ?: 0,
                sleepTimerMinutes = r.sleepTimer?.minutes ?: 0,
                sleepTimerSeconds = r.sleepTimer?.secondsLeft ?: 0,
            )
        }
        maybeNotifyPing(r)
        flushPendingShare()
    }

    private fun maybeNotifyPing(r: StatusResult) {
        val ping = r.ping ?: return
        if (ping.id <= store.lastPingId) return
        store.lastPingId = ping.id
        val title = "Ping from ${_state.value.laptopName}"
        notifier.notifyPing(0, title, ping.text)
        _state.update { it.copy(notice = "Ping: ${ping.text}") }
    }

    private fun flushPendingShare() {
        val shared = pendingShare ?: return
        val s = _state.value
        val host = s.host ?: return
        val c = creds() ?: return
        if (s.conn != Conn.CONNECTED) return
        pendingShare = null
        viewModelScope.launch {
            _state.update { it.copy(busy = "share", error = null) }
            val result = withContext(Dispatchers.IO) {
                runCatching { client.clipboard(c, host, s.port, shared) }
            }
            result.onSuccess {
                _state.update {
                    it.copy(busy = null, notice = "Shared text copied to the laptop clipboard. Press Ctrl+V on the laptop.")
                }
            }.onFailure { e ->
                val msg = (e as? PpException)?.userMessage ?: Errors.OFFLINE_LOCAL
                _state.update { it.copy(busy = null, error = msg) }
            }
        }
    }

    /** Called when another app shares text with PocketPower. */
    fun shareText(text: String) {
        val clean = text.trim().take(8000)
        if (clean.isEmpty()) return
        pendingShare = clean
        val s = _state.value
        if (s.paired && s.conn == Conn.CONNECTED) {
            flushPendingShare()
        } else {
            _state.update { it.copy(notice = "Text received from the share sheet. It goes to the laptop clipboard when the laptop connects.") }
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
                    applyConnected(Connection(beacon.host, beacon.beacon.port, localPath(), o.status, beacon.beacon.tailscale))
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
                        laptopName = r.name.ifBlank { it.laptopName },
                        error = null,
                    )
                }
                applyStatus(r)
            }.onFailure { e ->
                val msg = (e as? PpException)?.userMessage ?: Errors.OFFLINE_LOCAL
                lastFailure = msg
                _state.update { it.copy(conn = Conn.SEARCHING, path = null, host = null, paused = false, error = msg) }
                return
            }
        }
    }

    /** Ticks the cancel countdown and the sleep timer once a second. */
    private suspend fun countdownLoop() {
        while (currentCoroutineContext().isActive) {
            delay(1000)
            _state.update { s ->
                var next = s
                if (next.pendingAction != null && next.pendingSeconds > 0) {
                    val left = next.pendingSeconds - 1
                    next = if (left <= 0) next.copy(pendingAction = null, pendingSeconds = 0)
                    else next.copy(pendingSeconds = left)
                }
                if (next.sleepTimerMinutes > 0 && next.sleepTimerSeconds > 0) {
                    val left = next.sleepTimerSeconds - 1
                    next = if (left <= 0) next.copy(sleepTimerMinutes = 0, sleepTimerSeconds = 0)
                    else next.copy(sleepTimerSeconds = left)
                }
                next
            }
        }
    }

    // -------------------------------------------------------------- actions

    private fun requireOnline(): Triple<Creds, String, Int>? {
        val s = _state.value
        val host = s.host
        if (!s.paired || s.conn != Conn.CONNECTED || host == null) {
            _state.update { it.copy(error = Errors.OFFLINE_LOCAL, notice = null) }
            return null
        }
        val c = creds() ?: return null
        return Triple(c, host, s.port)
    }

    fun sendCommand(action: String) {
        val s = _state.value
        if (s.busy != null || !s.paired) return
        if (action == Protocol.ACTION_CANCEL) {
            cancelPending()
            return
        }
        val online = requireOnline() ?: return
        if (s.paused) {
            _state.update { it.copy(error = Errors.forCode("paused"), notice = null) }
            return
        }
        val (c, host, port) = online
        viewModelScope.launch {
            _state.update { it.copy(busy = action, error = null, notice = null) }
            val result = withContext(Dispatchers.IO) {
                runCatching { client.command(c, host, port, action) }
            }
            result.onSuccess {
                val notice = when (action) {
                    Protocol.ACTION_SLEEP -> "Sleep command sent. The laptop is going to sleep."
                    Protocol.ACTION_RESTART -> "Restart in ${CANCEL_SECONDS} seconds. Tap Cancel to stop it."
                    Protocol.ACTION_SHUTDOWN -> "Shut down in ${CANCEL_SECONDS} seconds. Tap Cancel to stop it."
                    Protocol.ACTION_LOCK -> "Lock command sent."
                    Protocol.ACTION_LOCK_MUTE -> "Lock and mute sent."
                    Protocol.ACTION_MUTE -> "Mute sent."
                    Protocol.ACTION_PLAY_PAUSE -> "Play/pause sent."
                    Protocol.ACTION_NEXT -> "Next track sent."
                    Protocol.ACTION_VOLUME_UP -> "Volume up sent."
                    Protocol.ACTION_VOLUME_DOWN -> "Volume down sent."
                    Protocol.ACTION_FIND -> "The laptop is beeping."
                    else -> "Command sent."
                }
                _state.update { st ->
                    if (action == Protocol.ACTION_SHUTDOWN || action == Protocol.ACTION_RESTART) {
                        st.copy(
                            busy = null,
                            notice = notice,
                            pendingAction = action,
                            pendingSeconds = CANCEL_SECONDS,
                        )
                    } else {
                        st.copy(busy = null, notice = notice)
                    }
                }
            }.onFailure { e ->
                val msg = (e as? PpException)?.userMessage ?: Errors.OFFLINE_LOCAL
                _state.update { it.copy(busy = null, error = msg) }
            }
        }
    }

    fun cancelPending() {
        val s = _state.value
        if (s.busy != null) return
        val online = requireOnline() ?: return
        val (c, host, port) = online
        viewModelScope.launch {
            _state.update { it.copy(busy = Protocol.ACTION_CANCEL, error = null, notice = null) }
            val result = withContext(Dispatchers.IO) {
                runCatching { client.cancel(c, host, port, Protocol.ACTION_CANCEL) }
            }
            result.onSuccess { r ->
                _state.update {
                    it.copy(
                        busy = null,
                        pendingAction = null,
                        pendingSeconds = 0,
                        notice = if (r.cancelled) "Stopped. The laptop stays on." else "Nothing to cancel.",
                    )
                }
            }.onFailure { e ->
                val msg = (e as? PpException)?.userMessage ?: Errors.OFFLINE_LOCAL
                _state.update { it.copy(busy = null, error = msg) }
            }
        }
    }

    fun sleepIn(minutes: Int) {
        val s = _state.value
        if (s.busy != null) return
        val online = requireOnline() ?: return
        if (s.paused) {
            _state.update { it.copy(error = Errors.forCode("paused"), notice = null) }
            return
        }
        val (c, host, port) = online
        viewModelScope.launch {
            _state.update { it.copy(busy = Protocol.ACTION_SLEEP_IN, error = null, notice = null) }
            val result = withContext(Dispatchers.IO) {
                runCatching { client.command(c, host, port, Protocol.ACTION_SLEEP_IN, minutes = minutes) }
            }
            result.onSuccess {
                _state.update {
                    it.copy(
                        busy = null,
                        sleepTimerMinutes = minutes,
                        sleepTimerSeconds = minutes * 60,
                        notice = "Sleep timer set for $minutes minutes.",
                    )
                }
            }.onFailure { e ->
                val msg = (e as? PpException)?.userMessage ?: Errors.OFFLINE_LOCAL
                _state.update { it.copy(busy = null, error = msg) }
            }
        }
    }

    fun cancelSleepTimer() {
        val s = _state.value
        if (s.busy != null) return
        val online = requireOnline() ?: return
        val (c, host, port) = online
        viewModelScope.launch {
            _state.update { it.copy(busy = Protocol.ACTION_SLEEP_IN_CANCEL, error = null, notice = null) }
            val result = withContext(Dispatchers.IO) {
                runCatching { client.cancel(c, host, port, Protocol.ACTION_SLEEP_IN_CANCEL) }
            }
            result.onSuccess { r ->
                _state.update {
                    it.copy(
                        busy = null,
                        sleepTimerMinutes = 0,
                        sleepTimerSeconds = 0,
                        notice = if (r.cancelled) "Sleep timer cancelled." else "No sleep timer was set.",
                    )
                }
            }.onFailure { e ->
                val msg = (e as? PpException)?.userMessage ?: Errors.OFFLINE_LOCAL
                _state.update { it.copy(busy = null, error = msg) }
            }
        }
    }

    fun runCustom(cmd: CommandInfo) {
        val s = _state.value
        if (s.busy != null) return
        val online = requireOnline() ?: return
        if (s.paused) {
            _state.update { it.copy(error = Errors.forCode("paused"), notice = null) }
            return
        }
        val (c, host, port) = online
        viewModelScope.launch {
            _state.update { it.copy(busy = "custom", error = null, notice = null) }
            val result = withContext(Dispatchers.IO) {
                runCatching { client.command(c, host, port, Protocol.ACTION_CUSTOM, id = cmd.id) }
            }
            result.onSuccess {
                _state.update { it.copy(busy = null, notice = "Ran \"${cmd.name}\" on the laptop.") }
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
        val online = requireOnline() ?: return
        if (s.paused) {
            _state.update { it.copy(error = Errors.forCode("paused"), notice = null) }
            return
        }
        val (c, host, port) = online
        viewModelScope.launch {
            _state.update { it.copy(busy = "clipboard", error = null, notice = null) }
            val result = withContext(Dispatchers.IO) {
                runCatching { client.clipboard(c, host, port, text) }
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

    // ---------------------------------------------------------------- files

    fun refreshFiles() {
        val s = _state.value
        if (s.busy != null) return
        val online = requireOnline() ?: return
        val (c, host, port) = online
        viewModelScope.launch {
            _state.update { it.copy(busy = "files", error = null) }
            val result = withContext(Dispatchers.IO) {
                runCatching { client.listFiles(c, host, port) }
            }
            result.onSuccess { files ->
                _state.update { it.copy(busy = null, files = files, filesLoaded = true) }
            }.onFailure { e ->
                val msg = (e as? PpException)?.userMessage ?: Errors.OFFLINE_LOCAL
                _state.update { it.copy(busy = null, error = msg) }
            }
        }
    }

    /** Sends a picked file to the laptop in 128 KB chunks. */
    fun upload(uri: Uri) {
        val s = _state.value
        if (s.busy != null) return
        val online = requireOnline() ?: return
        if (s.paused) {
            _state.update { it.copy(error = Errors.forCode("paused"), notice = null) }
            return
        }
        val (c, host, port) = online
        val app = getApplication<Application>()
        val resolver = app.contentResolver
        val name = displayName(uri)
        viewModelScope.launch {
            _state.update { it.copy(busy = "upload", transfer = "Sending $name…", error = null, notice = null) }
            val result = withContext(Dispatchers.IO) {
                runCatching {
                    val input = resolver.openInputStream(uri) ?: throw PpException("file_failed", Errors.forCode("file_failed"))
                    input.use { uploadStream(c, host, port, it, name) }
                }
            }
            result.onSuccess { savedName ->
                _state.update {
                    it.copy(
                        busy = null,
                        transfer = null,
                        notice = "Sent \"$savedName\" to the laptop's Downloads\\PocketPower folder.",
                    )
                }
            }.onFailure { e ->
                val msg = (e as? PpException)?.userMessage ?: Errors.OFFLINE_LOCAL
                _state.update { it.copy(busy = null, transfer = null, error = msg) }
            }
        }
    }

    private fun uploadStream(c: Creds, host: String, port: Int, input: InputStream, name: String): String {
        val fileId = randomFileId()
        val buf = ByteArray(Protocol.UPLOAD_CHUNK)
        var offset = 0L
        var carry = -1
        var sendEmpty = true
        var savedName = name
        while (true) {
            var n = 0
            if (carry >= 0) {
                buf[0] = carry.toByte()
                n = 1
                carry = -1
            }
            var eof = false
            while (n < buf.size) {
                val r = input.read(buf, n, buf.size - n)
                if (r < 0) {
                    eof = true
                    break
                }
                n += r
            }
            if (n == 0) {
                if (sendEmpty) {
                    // Empty file: one empty final chunk creates it on the laptop.
                    val reply = client.uploadChunk(c, host, port, fileId, name, 0, ByteArray(0), true)
                    savedName = reply.optString("name", name)
                }
                break
            }
            sendEmpty = false
            var final = eof
            if (!eof) {
                val next = input.read()
                if (next < 0) final = true else carry = next
            }
            val chunk = if (n == buf.size) buf else buf.copyOf(n)
            val reply = client.uploadChunk(c, host, port, fileId, name, offset, chunk, final)
            offset += n
            if (offset > Protocol.MAX_FILE_SIZE) throw PpException("too_large", Errors.forCode("too_large"))
            if (final) {
                savedName = reply.optString("name", name)
                break
            }
            _state.update { it.copy(transfer = "Sending $name… ${offset / 1024} KB") }
        }
        return savedName
    }

    /** Downloads one file from the laptop's shared folder to the phone's Downloads. */
    fun download(file: RemoteFile) {
        val s = _state.value
        if (s.busy != null) return
        val online = requireOnline() ?: return
        val (c, host, port) = online
        viewModelScope.launch {
            _state.update { it.copy(busy = "download", transfer = "Receiving ${file.name}…", error = null, notice = null) }
            val result = withContext(Dispatchers.IO) {
                runCatching {
                    val sink = openSink(file.name)
                    try {
                        var offset = 0L
                        while (true) {
                            val chunk = client.downloadChunk(c, host, port, file.name, offset)
                            if (chunk.bytes.isEmpty()) break
                            sink.stream.write(chunk.bytes)
                            offset += chunk.bytes.size
                            if (offset >= chunk.total) break
                            _state.update { it.copy(transfer = "Receiving ${file.name}… ${offset / 1024} KB") }
                        }
                        sink.stream.flush()
                    } finally {
                        sink.close()
                    }
                    sink.location
                }
            }
            result.onSuccess { where ->
                _state.update {
                    it.copy(busy = null, transfer = null, notice = "Saved \"${file.name}\" to $where.")
                }
            }.onFailure { e ->
                val msg = (e as? PpException)?.userMessage ?: Errors.OFFLINE_LOCAL
                _state.update { it.copy(busy = null, transfer = null, error = msg) }
            }
        }
    }

    private inner class Sink(val stream: OutputStream, val location: String, private val onClose: () -> Unit) {
        fun close() {
            try {
                stream.close()
            } finally {
                onClose()
            }
        }
    }

    /**
     * Opens the place where a received file is saved: Downloads/PocketPower
     * through MediaStore on Android 10+, and the app's Downloads folder on
     * Android 8 and 9 (no extra permission needed).
     */
    private fun openSink(name: String): Sink {
        val app = getApplication<Application>()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            val resolver = app.contentResolver
            val values = ContentValues().apply {
                put(MediaStore.Downloads.DISPLAY_NAME, name)
                put(MediaStore.Downloads.MIME_TYPE, "application/octet-stream")
                put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS + "/PocketPower")
                put(MediaStore.Downloads.IS_PENDING, 1)
            }
            val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
                ?: throw PpException("file_failed", "The phone could not create the file in Downloads.")
            val out = resolver.openOutputStream(uri)
            if (out == null) {
                resolver.delete(uri, null, null)
                throw PpException("file_failed", "The phone could not create the file in Downloads.")
            }
            return Sink(out, "Downloads/PocketPower/$name") {
                val done = ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }
                try {
                    resolver.update(uri, done, null, null)
                } catch (e: Exception) {
                    // The file is already written; ignore a failed status update.
                }
            }
        }
        val base = app.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS) ?: app.filesDir
        val dir = File(base, "PocketPower")
        if (!dir.exists() && !dir.mkdirs()) {
            throw PpException("file_failed", "The phone could not create the download folder.")
        }
        val file = File(dir, name)
        return Sink(FileOutputStream(file), "PocketPower/$name in the app's Downloads folder") {}
    }

    private fun displayName(uri: Uri): String {
        val resolver = getApplication<Application>().contentResolver
        var name = ""
        try {
            resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
                if (c.moveToFirst()) {
                    val idx = c.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                    if (idx >= 0) name = c.getString(idx) ?: ""
                }
            }
        } catch (e: Exception) {
            name = ""
        }
        name = name.trim().ifEmpty { "file" }
        return name.take(100)
    }

    private fun randomFileId(): String {
        val raw = ByteArray(8)
        SecureRandom().nextBytes(raw)
        return Protocol.hex(raw)
    }

    companion object {
        private const val LOCAL_WAIT_MS = 4000L
        private const val POLL_MS = 4000L
        private const val RETRY_MS = 2500L
        private const val CANCEL_SECONDS = 10
    }
}
