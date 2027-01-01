package com.pocketpower.app.ui

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.pocketpower.app.AppViewModel
import com.pocketpower.app.Conn
import com.pocketpower.app.Path
import com.pocketpower.app.Screen
import com.pocketpower.app.UiState
import com.pocketpower.app.data.Protocol
import com.pocketpower.app.data.RemoteFile

fun pathLabel(path: Path?): String = when (path) {
    Path.WIFI -> "Same Wi-Fi"
    Path.HOTSPOT -> "Phone hotspot"
    Path.TAILSCALE -> "Tailscale"
    null -> "Looking for laptop…"
}

fun connLabel(state: UiState): String = when {
    state.conn == Conn.CONNECTED && state.paused -> "Paused"
    state.conn == Conn.CONNECTED -> "Connected"
    state.conn == Conn.SEARCHING -> "Searching…"
    else -> "Offline"
}

fun connColor(state: UiState): Color = when {
    state.conn == Conn.CONNECTED && state.paused -> Amber
    state.conn == Conn.CONNECTED -> Green
    state.conn == Conn.SEARCHING -> Blue
    else -> LightRed
}

fun formatDisk(mb: Long): String {
    if (mb <= 0) return "—"
    if (mb >= 1024 * 1024) return String.format(java.util.Locale.ROOT, "%.1f TB", mb / (1024.0 * 1024.0))
    if (mb >= 1024) return String.format(java.util.Locale.ROOT, "%.1f GB", mb / 1024.0)
    return "$mb MB"
}

fun formatSize(bytes: Long): String {
    if (bytes >= 1024 * 1024) return String.format(java.util.Locale.ROOT, "%.1f MB", bytes / (1024.0 * 1024.0))
    if (bytes >= 1024) return String.format(java.util.Locale.ROOT, "%.0f KB", bytes / 1024.0)
    return "$bytes B"
}

fun formatTimer(seconds: Int): String {
    val m = seconds / 60
    val s = seconds % 60
    return "%d:%02d".format(m, s)
}

fun actionLabel(action: String?): String = when (action) {
    Protocol.ACTION_SHUTDOWN -> "Shutting down"
    Protocol.ACTION_RESTART -> "Restarting"
    else -> "Action"
}

@Composable
fun Pill(text: String, color: Color, modifier: Modifier = Modifier) {
    Row(
        modifier = modifier
            .clip(RoundedCornerShape(50))
            .background(color.copy(alpha = 0.14f))
            .border(1.dp, color.copy(alpha = 0.35f), RoundedCornerShape(50))
            .padding(horizontal = 12.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(8.dp).clip(CircleShape).background(color))
        Spacer(Modifier.width(6.dp))
        Text(text, color = color, fontSize = 12.sp, fontWeight = FontWeight.SemiBold, maxLines = 1)
    }
}

@Composable
fun Banner(text: String, color: Color, modifier: Modifier = Modifier) {
    Row(
        modifier = modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(16.dp))
            .background(color.copy(alpha = 0.12f))
            .border(1.dp, color.copy(alpha = 0.30f), RoundedCornerShape(16.dp))
            .padding(14.dp),
    ) {
        Text(text, color = color, fontSize = 14.sp, lineHeight = 20.sp)
    }
}

@Composable
private fun fieldColors() = OutlinedTextFieldDefaults.colors(
    focusedBorderColor = Green,
    unfocusedBorderColor = Stroke,
    focusedLabelColor = Green,
    unfocusedLabelColor = TextDim,
    cursorColor = Green,
    focusedTextColor = TextMain,
    unfocusedTextColor = TextMain,
    focusedContainerColor = Surface,
    unfocusedContainerColor = Surface,
)

@Composable
private fun Card(title: String, content: @Composable () -> Unit) {
    Surface(
        shape = RoundedCornerShape(24.dp),
        color = Surface,
        border = BorderStroke(1.dp, Stroke),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(Modifier.padding(18.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(title, color = TextDim, fontSize = 11.sp, fontWeight = FontWeight.Bold, letterSpacing = 1.5.sp)
            content()
        }
    }
}

@Composable
private fun SmallButton(
    label: String,
    color: Color,
    enabled: Boolean,
    modifier: Modifier = Modifier,
    height: Int = 48,
    onClick: () -> Unit,
) {
    Button(
        onClick = onClick,
        enabled = enabled,
        shape = RoundedCornerShape(14.dp),
        colors = ButtonDefaults.buttonColors(
            containerColor = color.copy(alpha = 0.15f),
            contentColor = color,
            disabledContainerColor = SurfaceHigh,
            disabledContentColor = TextDim.copy(alpha = 0.45f),
        ),
        border = BorderStroke(1.dp, if (enabled) color.copy(alpha = 0.35f) else Stroke),
        contentPadding = PaddingValues(4.dp),
        modifier = modifier.height(height.dp),
    ) {
        Text(label, fontSize = 13.sp, fontWeight = FontWeight.SemiBold, maxLines = 2)
    }
}

// ------------------------------------------------------------------- HOME

@Composable
fun HomeScreen(state: UiState, vm: AppViewModel) {
    var confirm by remember { mutableStateOf<String?>(null) }
    val filePicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) vm.upload(uri)
    }

    confirm?.let { pending ->
        val restart = pending == Protocol.ACTION_RESTART
        AlertDialog(
            onDismissRequest = { confirm = null },
            containerColor = SurfaceHigh,
            titleContentColor = TextMain,
            textContentColor = TextDim,
            title = { Text(if (restart) "Restart the laptop?" else "Shut down the laptop?", fontWeight = FontWeight.Bold) },
            text = {
                Text(
                    if (restart) "The laptop will reboot after a 10 second cancel window. Save your work first."
                    else "The laptop will turn off after a 10 second cancel window. Save your work first."
                )
            },
            confirmButton = {
                TextButton(onClick = {
                    confirm = null
                    vm.sendCommand(pending)
                }) {
                    Text(if (restart) "Restart" else "Shut down", color = if (restart) Amber else LightRed, fontWeight = FontWeight.Bold)
                }
            },
            dismissButton = {
                TextButton(onClick = { confirm = null }) {
                    Text("Cancel", color = TextDim)
                }
            },
        )
    }

    val connected = state.conn == Conn.CONNECTED
    val ready = connected && !state.paused && state.busy == null

    Column(
        modifier = Modifier
            .fillMaxSize()
            .windowInsetsPadding(WindowInsets.systemBars)
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 20.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Spacer(Modifier.height(8.dp))

        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
            Column(Modifier.weight(1f)) {
                Text("POCKETPOWER", color = Green, fontSize = 12.sp, fontWeight = FontWeight.Bold, letterSpacing = 2.sp)
                Text(state.laptopName, color = TextMain, fontSize = 26.sp, fontWeight = FontWeight.Bold, maxLines = 1)
            }
            Pill(connLabel(state), connColor(state))
        }

        // Waiting shutdown/restart: big Cancel button and countdown.
        if (state.pendingAction != null) {
            Surface(
                shape = RoundedCornerShape(22.dp),
                color = Amber.copy(alpha = 0.14f),
                border = BorderStroke(1.dp, Amber.copy(alpha = 0.55f)),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(Modifier.padding(18.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text(
                        "${actionLabel(state.pendingAction)} in ${state.pendingSeconds} s",
                        color = Amber, fontSize = 22.sp, fontWeight = FontWeight.Bold,
                    )
                    Text(
                        "Tap Cancel to stop it. The laptop stays on.",
                        color = TextMain, fontSize = 13.sp,
                    )
                    Button(
                        onClick = { vm.sendCommand(Protocol.ACTION_CANCEL) },
                        enabled = state.busy == null,
                        shape = RoundedCornerShape(14.dp),
                        colors = ButtonDefaults.buttonColors(
                            containerColor = Amber,
                            contentColor = Color(0xFF241300),
                            disabledContainerColor = SurfaceHigh,
                            disabledContentColor = TextDim,
                        ),
                        modifier = Modifier.fillMaxWidth().height(52.dp),
                    ) {
                        Text("Cancel", fontSize = 16.sp, fontWeight = FontWeight.Bold)
                    }
                }
            }
        }

        // Power card.
        Surface(
            shape = RoundedCornerShape(28.dp),
            color = Surface,
            border = BorderStroke(1.dp, Stroke),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(Modifier.padding(20.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                    PowerGlyph(Glyph.POWER, color = connColor(state), modifier = Modifier.size(22.dp))
                    Spacer(Modifier.width(8.dp))
                    Column(Modifier.weight(1f)) {
                        Text("LAPTOP POWER", color = TextDim, fontSize = 11.sp, fontWeight = FontWeight.Bold, letterSpacing = 1.5.sp)
                        Text(
                            when {
                                connected && state.paused -> "Paused in the laptop tray"
                                connected -> "Ready for a command"
                                state.conn == Conn.SEARCHING -> "Looking for the laptop"
                                else -> "Not reachable now"
                            },
                            color = TextMain, fontSize = 15.sp, fontWeight = FontWeight.SemiBold,
                        )
                    }
                }

                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("Connection", color = TextDim, fontSize = 13.sp)
                    Spacer(Modifier.weight(1f))
                    Pill(pathLabel(state.path), if (state.path == Path.TAILSCALE) Blue else if (connected) Green else TextDim)
                }

                PowerButton(
                    label = "Sleep",
                    sub = "Suspend the laptop",
                    glyph = Glyph.SLEEP,
                    color = Blue,
                    enabled = ready,
                    modifier = Modifier.fillMaxWidth(),
                    onClick = { vm.sendCommand(Protocol.ACTION_SLEEP) },
                )
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.fillMaxWidth()) {
                    PowerButton(
                        label = "Restart",
                        sub = "Reboot",
                        glyph = Glyph.RESTART,
                        color = Amber,
                        enabled = ready,
                        modifier = Modifier.weight(1f),
                        onClick = { confirm = Protocol.ACTION_RESTART },
                    )
                    PowerButton(
                        label = "Shut down",
                        sub = "Power off",
                        glyph = Glyph.POWER,
                        color = Red,
                        enabled = ready,
                        modifier = Modifier.weight(1f),
                        onClick = { confirm = Protocol.ACTION_SHUTDOWN },
                    )
                }
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.fillMaxWidth()) {
                    SmallButton(
                        label = "Lock",
                        color = Green,
                        enabled = ready,
                        modifier = Modifier.weight(1f),
                        onClick = { vm.sendCommand(Protocol.ACTION_LOCK) },
                    )
                    SmallButton(
                        label = "Lock + Mute",
                        color = Green,
                        enabled = ready,
                        modifier = Modifier.weight(1f),
                        onClick = { vm.sendCommand(Protocol.ACTION_LOCK_MUTE) },
                    )
                }
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.fillMaxWidth()) {
                    SmallButton(
                        label = "Find my laptop",
                        color = Amber,
                        enabled = ready,
                        modifier = Modifier.weight(1f),
                        onClick = { vm.sendCommand(Protocol.ACTION_FIND) },
                    )
                    SmallButton(
                        label = "Mute",
                        color = TextMain,
                        enabled = ready,
                        modifier = Modifier.weight(1f),
                        onClick = { vm.sendCommand(Protocol.ACTION_MUTE) },
                    )
                }

                if (state.busy != null) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        CircularProgressIndicator(Modifier.size(16.dp), color = Green, strokeWidth = 2.dp)
                        Spacer(Modifier.width(8.dp))
                        Text(
                            when (state.busy) {
                                "clipboard" -> "Sending text…"
                                "upload", "download" -> state.transfer ?: "Transferring file…"
                                else -> "Sending command…"
                            },
                            color = TextDim, fontSize = 13.sp,
                        )
                    }
                }
                if (!connected && state.conn != Conn.SEARCHING) {
                    Text("Buttons turn on when the laptop is back.", color = TextDim, fontSize = 12.sp)
                }
            }
        }

        if (state.error != null) Banner(state.error, LightRed)
        if (state.notice != null) Banner(state.notice, Green)

        // Media keys.
        Card("MEDIA KEYS") {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                SmallButton(
                    label = "Play / Pause",
                    color = Blue,
                    enabled = ready,
                    modifier = Modifier.weight(1.3f),
                    onClick = { vm.sendCommand(Protocol.ACTION_PLAY_PAUSE) },
                )
                SmallButton(
                    label = "Next",
                    color = Blue,
                    enabled = ready,
                    modifier = Modifier.weight(1f),
                    onClick = { vm.sendCommand(Protocol.ACTION_NEXT) },
                )
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                SmallButton(
                    label = "Vol −",
                    color = TextMain,
                    enabled = ready,
                    modifier = Modifier.weight(1f),
                    onClick = { vm.sendCommand(Protocol.ACTION_VOLUME_DOWN) },
                )
                SmallButton(
                    label = "Vol +",
                    color = TextMain,
                    enabled = ready,
                    modifier = Modifier.weight(1f),
                    onClick = { vm.sendCommand(Protocol.ACTION_VOLUME_UP) },
                )
            }
        }

        // Sleep timer.
        Card("SLEEP TIMER") {
            if (state.sleepTimerMinutes > 0) {
                Text(
                    "Sleep in ${formatTimer(state.sleepTimerSeconds)}",
                    color = Blue, fontSize = 22.sp, fontWeight = FontWeight.Bold,
                )
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                for (m in intArrayOf(15, 30, 60)) {
                    SmallButton(
                        label = "$m min",
                        color = Blue,
                        enabled = ready,
                        modifier = Modifier.weight(1f),
                        onClick = { vm.sleepIn(m) },
                    )
                }
            }
            if (state.sleepTimerMinutes > 0) {
                SmallButton(
                    label = "Cancel sleep timer",
                    color = LightRed,
                    enabled = connected && state.busy == null,
                    modifier = Modifier.fillMaxWidth(),
                    onClick = { vm.cancelSleepTimer() },
                )
            }
        }

        // Laptop numbers.
        Card("LAPTOP STATUS") {
            val st = state.stats
            Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(8.dp).clip(CircleShape).background(connColor(state)))
                Spacer(Modifier.width(8.dp))
                Text(
                    when {
                        connected && state.paused -> "Paused. Resume it from the laptop tray."
                        connected -> "Online over ${pathLabel(state.path)}"
                        state.conn == Conn.SEARCHING -> "Searching for the laptop…"
                        else -> "Offline"
                    },
                    color = TextMain, fontSize = 14.sp, fontWeight = FontWeight.Medium,
                )
            }
            if (connected && st != null) {
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.fillMaxWidth()) {
                    StatTile(
                        title = "Battery",
                        value = if (st.batteryPresent && st.batteryPercent >= 0) "${st.batteryPercent}%" else "No battery",
                        sub = if (st.batteryPresent && st.batteryPercent >= 0) (if (st.charging) "Charging" else "On battery") else "Desktop",
                        color = when {
                            !st.batteryPresent -> TextDim
                            st.charging -> Green
                            st.batteryPercent <= 20 -> LightRed
                            else -> Green
                        },
                        modifier = Modifier.weight(1f),
                    )
                    StatTile(
                        title = "CPU load",
                        value = "${st.cpuPercent}%",
                        sub = "since last check",
                        color = if (st.cpuPercent >= 85) LightRed else Blue,
                        modifier = Modifier.weight(1f),
                    )
                    StatTile(
                        title = "Disk free",
                        value = formatDisk(st.diskFreeMb),
                        sub = if (st.diskTotalMb > 0) "of ${formatDisk(st.diskTotalMb)}" else "",
                        color = if (st.diskFreeMb in 1..(2048)) Amber else Green,
                        modifier = Modifier.weight(1f),
                    )
                }
                Text(
                    "Numbers refresh while the app is open (about every 4 seconds).",
                    color = TextDim, fontSize = 11.sp,
                )
            } else if (connected) {
                Text("Waiting for the laptop numbers…", color = TextDim, fontSize = 12.sp)
            }
        }

        // Custom buttons.
        if (state.commands.isNotEmpty()) {
            Card("CUSTOM BUTTONS (from the laptop tray)") {
                for (cmd in state.commands) {
                    SmallButton(
                        label = cmd.name,
                        color = Green,
                        enabled = ready,
                        modifier = Modifier.fillMaxWidth(),
                        onClick = { vm.runCustom(cmd) },
                    )
                }
                Text("Commands run hidden on the laptop.", color = TextDim, fontSize = 11.sp)
            }
        }

        // Files.
        Card("FILES") {
            SmallButton(
                label = "Send a file to the laptop",
                color = Blue,
                enabled = ready,
                modifier = Modifier.fillMaxWidth(),
                onClick = { filePicker.launch(arrayOf("*/*")) },
            )
            Text(
                "Files go to Downloads\\PocketPower on the laptop, in 128 KB chunks.",
                color = TextDim, fontSize = 11.sp,
            )
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                Text("Files on the laptop", color = TextMain, fontSize = 14.sp, fontWeight = FontWeight.Medium)
                Spacer(Modifier.weight(1f))
                TextButton(
                    onClick = { vm.refreshFiles() },
                    enabled = connected && state.busy == null,
                ) {
                    Text(if (state.filesLoaded) "Refresh" else "Show files", color = Colors_BLUE, fontSize = 13.sp)
                }
            }
            if (state.filesLoaded && state.files.isEmpty()) {
                Text("The shared folder is empty. Put files in the laptop's shared folder from the tray menu.", color = TextDim, fontSize = 12.sp, lineHeight = 17.sp)
            }
            for (f in state.files) {
                FileRow(f, enabled = ready, busy = state.busy != null) { vm.download(f) }
            }
        }

        // Daily use: clipboard text.
        Card("DAILY USE") {
            Text("Send clipboard text to laptop", color = TextMain, fontSize = 14.sp, fontWeight = FontWeight.Medium)
            OutlinedTextField(
                value = state.clipboardInput,
                onValueChange = vm::setClipboardInput,
                modifier = Modifier.fillMaxWidth(),
                placeholder = { Text("Type or paste text here", color = TextDim.copy(alpha = 0.6f)) },
                textStyle = androidx.compose.ui.text.TextStyle(color = TextMain, fontSize = 14.sp),
                colors = fieldColors(),
                minLines = 2,
                maxLines = 4,
                shape = RoundedCornerShape(14.dp),
            )
            Button(
                onClick = vm::sendClipboard,
                enabled = connected && !state.paused && state.busy == null && state.clipboardInput.isNotBlank(),
                shape = RoundedCornerShape(14.dp),
                colors = ButtonDefaults.buttonColors(
                    containerColor = Green.copy(alpha = 0.16f),
                    contentColor = Green,
                    disabledContainerColor = SurfaceHigh,
                    disabledContentColor = TextDim.copy(alpha = 0.5f),
                ),
                border = BorderStroke(1.dp, Green.copy(alpha = 0.35f)),
                modifier = Modifier.fillMaxWidth().height(48.dp),
            ) {
                Text("Copy to laptop clipboard", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
            }
            Text(
                "Tip: share text or a link from any app and pick PocketPower to send it to the laptop clipboard.",
                color = TextDim, fontSize = 11.sp, lineHeight = 16.sp,
            )
        }

        Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
            TextButton(onClick = vm::forgetLaptop) {
                Text("Forget this laptop", color = TextDim, fontSize = 13.sp)
            }
        }
        Spacer(Modifier.height(10.dp))
    }
}

private val Colors_BLUE = Blue

@Composable
private fun StatTile(title: String, value: String, sub: String, color: Color, modifier: Modifier = Modifier) {
    Column(
        modifier = modifier
            .clip(RoundedCornerShape(14.dp))
            .background(SurfaceHigh)
            .padding(10.dp),
    ) {
        Text(title, color = TextDim, fontSize = 10.sp, fontWeight = FontWeight.Bold)
        Spacer(Modifier.height(4.dp))
        Text(value, color = color, fontSize = 16.sp, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (sub.isNotEmpty()) {
            Text(sub, color = TextDim, fontSize = 10.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}

@Composable
private fun FileRow(file: RemoteFile, enabled: Boolean, busy: Boolean, onDownload: () -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
        Column(Modifier.weight(1f)) {
            Text(file.name, color = TextMain, fontSize = 14.sp, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(formatSize(file.size), color = TextDim, fontSize = 11.sp)
        }
        Spacer(Modifier.width(8.dp))
        SmallButton(
            label = "Download",
            color = Blue,
            enabled = enabled && !busy,
            height = 40,
            onClick = onDownload,
        )
    }
}

@Composable
private fun PowerButton(
    label: String,
    sub: String,
    glyph: Glyph,
    color: Color,
    enabled: Boolean,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    val content = if (enabled) color else TextDim.copy(alpha = 0.45f)
    Button(
        onClick = onClick,
        enabled = enabled,
        shape = RoundedCornerShape(22.dp),
        colors = ButtonDefaults.buttonColors(
            containerColor = color.copy(alpha = 0.15f),
            contentColor = color,
            disabledContainerColor = SurfaceHigh,
            disabledContentColor = TextDim.copy(alpha = 0.45f),
        ),
        border = BorderStroke(1.dp, if (enabled) color.copy(alpha = 0.35f) else Stroke),
        contentPadding = PaddingValues(0.dp),
        modifier = modifier.height(98.dp),
    ) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
            PowerGlyph(glyph, color = content, modifier = Modifier.size(30.dp))
            Spacer(Modifier.height(8.dp))
            Text(label, fontSize = 15.sp, fontWeight = FontWeight.Bold, maxLines = 1)
            Text(sub, fontSize = 11.sp, color = content.copy(alpha = 0.8f), maxLines = 1)
        }
    }
}

// ------------------------------------------------------------------- PAIR

@Composable
fun PairScreen(state: UiState, vm: AppViewModel) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .windowInsetsPadding(WindowInsets.systemBars)
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 24.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Spacer(Modifier.height(16.dp))
        Text("POCKETPOWER", color = Green, fontSize = 12.sp, fontWeight = FontWeight.Bold, letterSpacing = 2.sp)
        Text("Pair with your laptop", color = TextMain, fontSize = 28.sp, fontWeight = FontWeight.Bold, lineHeight = 34.sp)
        Text(
            "1. Start PocketPower on the Windows laptop.\n" +
                "2. Click the pairing code in the tray icon for a fresh 6-digit code.\n" +
                "3. Type the code here.",
            color = TextDim, fontSize = 14.sp, lineHeight = 21.sp,
        )

        // Found laptop card.
        Surface(
            shape = RoundedCornerShape(20.dp),
            color = Surface,
            border = BorderStroke(1.dp, if (state.discoveredHost != null) Green.copy(alpha = 0.4f) else Stroke),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Row(Modifier.padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
                if (state.discoveredHost != null) {
                    Box(Modifier.size(10.dp).clip(CircleShape).background(Green))
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text("Found on this network", color = TextDim, fontSize = 12.sp)
                        Text(state.discoveredName ?: "Laptop", color = TextMain, fontSize = 17.sp, fontWeight = FontWeight.Bold)
                        Text("Tap Pair. No address needed.", color = TextDim, fontSize = 12.sp)
                    }
                } else {
                    CircularProgressIndicator(Modifier.size(18.dp), color = Blue, strokeWidth = 2.dp)
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text("Looking for a laptop", color = TextMain, fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
                        Text("Keep the phone on the same Wi-Fi as the laptop, or on the laptop's hotspot.", color = TextDim, fontSize = 12.sp, lineHeight = 17.sp)
                    }
                }
            }
        }

        OutlinedTextField(
            value = state.codeInput,
            onValueChange = vm::setCodeInput,
            modifier = Modifier.fillMaxWidth(),
            label = { Text("6-digit pairing code") },
            placeholder = { Text("123456", color = TextDim.copy(alpha = 0.5f)) },
            singleLine = true,
            textStyle = androidx.compose.ui.text.TextStyle(color = TextMain, fontSize = 22.sp, fontWeight = FontWeight.Bold, letterSpacing = 6.sp),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword, imeAction = ImeAction.Done),
            colors = fieldColors(),
            shape = RoundedCornerShape(16.dp),
        )

        OutlinedTextField(
            value = state.tsInput,
            onValueChange = vm::setTsInput,
            modifier = Modifier.fillMaxWidth(),
            label = { Text("Away from home? Tailscale name or IP") },
            placeholder = { Text("neel-laptop.tailxxxx.ts.net", color = TextDim.copy(alpha = 0.5f)) },
            supportingText = { Text("Optional. Used only when the laptop is not on this network.", color = TextDim, fontSize = 12.sp) },
            singleLine = true,
            textStyle = androidx.compose.ui.text.TextStyle(color = TextMain, fontSize = 15.sp),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Done),
            colors = fieldColors(),
            shape = RoundedCornerShape(16.dp),
        )

        Button(
            onClick = vm::pair,
            enabled = !state.pairing,
            shape = RoundedCornerShape(18.dp),
            colors = ButtonDefaults.buttonColors(
                containerColor = Green,
                contentColor = Color(0xFF04150E),
                disabledContainerColor = Green.copy(alpha = 0.4f),
                disabledContentColor = Color(0xFF04150E),
            ),
            modifier = Modifier.fillMaxWidth().height(56.dp),
        ) {
            if (state.pairing) {
                CircularProgressIndicator(Modifier.size(20.dp), color = Color(0xFF04150E), strokeWidth = 2.dp)
                Spacer(Modifier.width(10.dp))
                Text("Pairing…", fontSize = 16.sp, fontWeight = FontWeight.Bold)
            } else {
                Text("Pair", fontSize = 16.sp, fontWeight = FontWeight.Bold)
            }
        }

        if (state.pairError != null) Banner(state.pairError, LightRed)

        Text(
            "No account, no cloud. The laptop saves one key per phone on its own disk.",
            color = TextDim, fontSize = 12.sp, lineHeight = 17.sp,
        )
        Spacer(Modifier.height(16.dp))
    }
}

// ------------------------------------------------------------------- ROOT

@Composable
fun PocketPowerApp(state: UiState, vm: AppViewModel) {
    Surface(color = Bg, modifier = Modifier.fillMaxSize()) {
        if (state.screen == Screen.PAIR || !state.paired) {
            PairScreen(state, vm)
        } else {
            HomeScreen(state, vm)
        }
    }
}
