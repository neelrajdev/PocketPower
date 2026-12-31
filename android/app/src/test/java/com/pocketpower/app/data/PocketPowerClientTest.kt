package com.pocketpower.app.data

import org.json.JSONObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.io.InputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import kotlin.concurrent.thread

/**
 * Runs the real client against a tiny local HTTP server that checks the
 * request signature the same way the Go agent does.
 */
class PocketPowerClientTest {
    private var server: MiniServer? = null
    private val client = PocketPowerClient()
    private val creds = Creds("dev_test", Protocol.decodeKey("AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="))

    @After
    fun stop() {
        server?.close()
    }

    private fun start(handler: (MiniServer.Request) -> Pair<Int, String>): Int {
        val s = MiniServer(handler)
        server = s
        return s.port
    }

    /** Same check as auth.Verify in the Go agent. */
    private fun verify(request: MiniServer.Request): Boolean {
        val device = request.headers["x-pp-device"] ?: return false
        val ts = request.headers["x-pp-timestamp"] ?: return false
        val nonce = request.headers["x-pp-nonce"] ?: return false
        val sig = request.headers["x-pp-signature"] ?: return false
        if (device != creds.deviceId) return false
        val now = System.currentTimeMillis() / 1000
        if (kotlin.math.abs(now - (ts.toLongOrNull() ?: return false)) > 120) return false
        val canonical = Protocol.canonical(device, ts, nonce, request.method, request.path, Protocol.bodyHash(request.body))
        return Protocol.sign(creds.key, canonical) == sig
    }

    @Test
    fun signedStatusAndCommandAreAcceptedByTheServer() {
        var statusVerified = false
        var commandVerified = false
        var actionSeen = ""
        val port = start { req ->
            when (req.path) {
                "/v1/status" -> {
                    statusVerified = verify(req)
                    if (statusVerified) 200 to """{"ok":true,"name":"TEST-PC","version":"1.0.0","paused":true}"""
                    else 401 to """{"error":"unauthorized","message":"nope"}"""
                }
                "/v1/command" -> {
                    commandVerified = verify(req)
                    actionSeen = JSONObject(req.body).optString("action")
                    if (commandVerified) 200 to """{"ok":true,"action":"$actionSeen"}"""
                    else 401 to """{"error":"unauthorized","message":"nope"}"""
                }
                else -> 404 to """{"error":"not_found"}"""
            }
        }

        val status = client.status(creds, "127.0.0.1", port)
        assertTrue(statusVerified)
        assertEquals("TEST-PC", status.name)
        assertTrue(status.paused)

        client.command(creds, "127.0.0.1", port, Protocol.ACTION_RESTART)
        assertTrue(commandVerified)
        assertEquals("restart", actionSeen)
    }

    @Test
    fun clipboardAndPairRequests() {
        var clipboardVerified = false
        var clipboardText = ""
        var pairBody = ""
        val port = start { req ->
            when (req.path) {
                "/v1/clipboard" -> {
                    clipboardVerified = verify(req)
                    clipboardText = JSONObject(req.body).optString("text")
                    200 to """{"ok":true}"""
                }
                "/v1/pair" -> {
                    pairBody = req.body
                    200 to """{"ok":true,"device_id":"abc123","device_key":"${"A".repeat(43)}=","laptop":"TEST-PC"}"""
                }
                else -> 404 to """{"error":"not_found"}"""
            }
        }
        client.clipboard(creds, "127.0.0.1", port, "hello laptop")
        assertTrue(clipboardVerified)
        assertEquals("hello laptop", clipboardText)

        val result = client.pair("127.0.0.1", port, "123456", "Pixel 8")
        assertEquals("abc123", result.deviceId)
        assertEquals("TEST-PC", result.laptop)
        assertEquals("123456", JSONObject(pairBody).optString("code"))
        assertEquals("Pixel 8", JSONObject(pairBody).optString("name"))
    }

    @Test
    fun errorsBecomePlainMessages() {
        val port = start { req ->
            when (req.path) {
                "/v1/status" -> 423 to """{"error":"paused","message":"The laptop is paused"}"""
                "/v1/pair" -> 400 to """{"error":"bad_code","message":"Wrong code"}"""
                "/v1/command" -> 401 to """{"error":"clock","message":"Clock"}"""
                "/v1/clipboard" -> 401 to ""
                else -> 500 to "not json"
            }
        }
        try {
            client.status(creds, "127.0.0.1", port)
            fail("expected PpException")
        } catch (e: PpException) {
            assertEquals("paused", e.code)
            assertEquals(Errors.forCode("paused"), e.userMessage)
        }
        try {
            client.pair("127.0.0.1", port, "000000", "Pixel")
            fail("expected PpException")
        } catch (e: PpException) {
            assertEquals("bad_code", e.code)
            assertTrue(e.userMessage.contains("pairing code"))
        }
        // On 401 many HTTP stacks hide the body, so the client falls back to
        // the status code and still shows a plain message.
        try {
            client.clipboard(creds, "127.0.0.1", port, "hi")
            fail("expected PpException")
        } catch (e: PpException) {
            assertEquals("unauthorized", e.code)
            assertEquals(Errors.NOT_PAIRED, e.userMessage)
        }
    }

    @Test
    fun offlineLaptopGivesOfflineMessage() {
        // Grab a free port, then close it, so the connection is refused.
        val probe = ServerSocket(0, 1, InetAddress.getByName("127.0.0.1"))
        val port = probe.localPort
        probe.close()
        try {
            client.status(creds, "127.0.0.1", port)
            fail("expected PpException")
        } catch (e: PpException) {
            assertEquals("network", e.code)
            assertEquals(Errors.OFFLINE_LOCAL, e.userMessage)
            assertFalse(e.userMessage.isBlank())
        }
    }
}

/** A very small HTTP/1.1 server for JVM tests (no extra libraries). */
class MiniServer(private val handler: (Request) -> Pair<Int, String>) {
    data class Request(val method: String, val path: String, val headers: Map<String, String>, val body: String)

    private val socket = ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"))
    @Volatile
    private var running = true
    val port: Int get() = socket.localPort

    init {
        thread(isDaemon = true, name = "mini-server") {
            while (running) {
                val client = try {
                    socket.accept()
                } catch (e: Exception) {
                    break
                }
                thread(isDaemon = true) { handle(client) }
            }
        }
    }

    private fun handle(client: Socket) {
        client.use { c ->
            val input = c.getInputStream()
            val requestLine = readLine(input) ?: return
            val parts = requestLine.split(" ")
            if (parts.size < 2) return
            val headers = mutableMapOf<String, String>()
            while (true) {
                val line = readLine(input) ?: break
                if (line.isEmpty()) break
                val i = line.indexOf(':')
                if (i > 0) headers[line.substring(0, i).trim().lowercase()] = line.substring(i + 1).trim()
            }
            val length = headers["content-length"]?.toIntOrNull() ?: 0
            val buf = ByteArray(length)
            var read = 0
            while (read < length) {
                val n = input.read(buf, read, length - read)
                if (n < 0) break
                read += n
            }
            val req = Request(parts[0], parts[1], headers, String(buf, 0, read, Charsets.UTF_8))
            val (code, text) = handler(req)
            val bytes = text.toByteArray(Charsets.UTF_8)
            val out = c.getOutputStream()
            out.write("HTTP/1.1 $code X\r\nContent-Type: application/json\r\nContent-Length: ${bytes.size}\r\nConnection: close\r\n\r\n".toByteArray(Charsets.US_ASCII))
            out.write(bytes)
            out.flush()
        }
    }

    private fun readLine(input: InputStream): String? {
        val sb = StringBuilder()
        while (true) {
            val b = input.read()
            if (b < 0) return if (sb.isEmpty()) null else sb.toString()
            if (b == '\n'.code) {
                if (sb.isNotEmpty() && sb.last() == '\r') sb.setLength(sb.length - 1)
                return sb.toString()
            }
            sb.append(b.toChar())
        }
    }

    fun close() {
        running = false
        try {
            socket.close()
        } catch (e: Exception) {
            // ignore
        }
    }
}
