package com.pocketpower.app.data

import org.json.JSONObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

/** Tests for the 1.1.0 client additions: new commands, status, files. */
class FeaturesClientTest {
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
    fun parsesFullStatus() {
        val json = JSONObject(
            """
            {"ok":true,"name":"LAPTOP","version":"1.1.0","paused":false,
             "pending":{"action":"shutdown","seconds_left":7},
             "sleep_timer":{"minutes":30,"seconds_left":1790},
             "stats":{"battery_percent":82,"charging":true,"battery_present":true,"cpu_percent":23,"disk_free_mb":51200,"disk_total_mb":204800},
             "commands":[{"id":"abc12345","name":"Build"},{"id":"def67890","name":"Music"}],
             "ping":{"id":4,"text":"Build done","at":1700000000}}
            """.trimIndent()
        )
        val s = PocketPowerClient.parseStatus(json)
        assertEquals("LAPTOP", s.name)
        assertFalse(s.paused)
        assertEquals("shutdown", s.pending?.action)
        assertEquals(7, s.pending?.secondsLeft)
        assertEquals(30, s.sleepTimer?.minutes)
        assertEquals(1790, s.sleepTimer?.secondsLeft)
        assertEquals(82, s.stats?.batteryPercent)
        assertTrue(s.stats?.charging == true)
        assertEquals(23, s.stats?.cpuPercent)
        assertEquals(51200L, s.stats?.diskFreeMb)
        assertEquals(listOf("Build", "Music"), s.commands.map { it.name })
        assertEquals("abc12345", s.commands[0].id)
        assertEquals(4L, s.ping?.id)
        assertEquals("Build done", s.ping?.text)
    }

    @Test
    fun parsesStatusWithoutNewFields() {
        val s = PocketPowerClient.parseStatus(JSONObject("""{"ok":true,"name":"OLD","paused":true}"""))
        assertEquals("OLD", s.name)
        assertTrue(s.paused)
        assertNull(s.pending)
        assertNull(s.sleepTimer)
        assertNull(s.stats)
        assertNull(s.ping)
        assertTrue(s.commands.isEmpty())
    }

    @Test
    fun newCommandsAreSigned() {
        val seen = mutableListOf<String>()
        var allVerified = true
        val port = start { req ->
            if (req.path == "/v1/command") {
                if (!verify(req)) {
                    allVerified = false
                    401 to """{"error":"unauthorized"}"""
                } else {
                    val o = JSONObject(req.body)
                    seen.add(o.optString("action") + ":" + o.optInt("minutes", -1) + ":" + o.optString("id", ""))
                    200 to """{"ok":true}"""
                }
            } else {
                404 to """{"error":"not_found"}"""
            }
        }
        val actions = listOf(
            Protocol.ACTION_LOCK,
            Protocol.ACTION_LOCK_MUTE,
            Protocol.ACTION_MUTE,
            Protocol.ACTION_PLAY_PAUSE,
            Protocol.ACTION_NEXT,
            Protocol.ACTION_VOLUME_UP,
            Protocol.ACTION_VOLUME_DOWN,
            Protocol.ACTION_FIND,
        )
        for (a in actions) client.command(creds, "127.0.0.1", port, a)
        client.command(creds, "127.0.0.1", port, Protocol.ACTION_SLEEP_IN, minutes = 30)
        client.command(creds, "127.0.0.1", port, Protocol.ACTION_CUSTOM, id = "custom1")
        assertTrue(allVerified)
        assertEquals(actions.size + 2, seen.size)
        assertTrue(seen.contains("lock:-1:"))
        assertTrue(seen.contains("find:-1:"))
        assertTrue(seen.contains("sleep_in:30:"))
        assertTrue(seen.contains("custom:-1:custom1"))
    }

    @Test
    fun cancelReportsWhetherSomethingWasStopped() {
        var verified = false
        var action = ""
        val port = start { req ->
            if (req.path == "/v1/command" && verify(req)) {
                verified = true
                action = JSONObject(req.body).optString("action")
                val stopped = action == Protocol.ACTION_CANCEL
                200 to """{"ok":true,"action":"$action","cancelled":$stopped}"""
            } else {
                401 to """{"error":"unauthorized"}"""
            }
        }
        val r = client.cancel(creds, "127.0.0.1", port, Protocol.ACTION_CANCEL)
        assertTrue(verified)
        assertTrue(r.cancelled)
        assertEquals(Protocol.ACTION_CANCEL, action)
        val r2 = client.cancel(creds, "127.0.0.1", port, Protocol.ACTION_SLEEP_IN_CANCEL)
        assertFalse(r2.cancelled)
    }

    @Test
    fun errorsForNewCodesArePlain() {
        assertTrue(Errors.forCode("bad_minutes").contains("15, 30 or 60"))
        assertTrue(Errors.forCode("unknown_command").contains("custom button"))
        assertTrue(Errors.forCode("too_large").contains("100 MB"))
        assertTrue(Errors.forCode("bad_name").contains("file name"))
        assertTrue(Errors.forCode("bad_offset").contains("interrupted"))
        assertTrue(Errors.forCode("not_found").contains("file"))
        assertTrue(Errors.forCode("command_failed").contains("custom"))
    }

    @Test
    fun uploadSendsSignedChunksWithHeaders() {
        val chunks = mutableListOf<String>()
        var headersOk = true
        val port = start { req ->
            when {
                req.path == "/v1/file" && req.method == "POST" && verify(req) -> {
                    val h = req.headers
                    if (h["x-pp-file-id"] != "aabbccdd11223344") headersOk = false
                    val name = String(java.util.Base64.getDecoder().decode(h["x-pp-file-name"] ?: ""), Charsets.UTF_8)
                    if (name != "notes.txt") headersOk = false
                    val offset = h["x-pp-file-offset"]
                    val final = h["x-pp-file-final"]
                    chunks.add("$offset:${req.body}:$final")
                    if (final == "1") 200 to """{"ok":true,"name":"notes.txt","size":11}"""
                    else 200 to """{"ok":true,"received":${req.body.toByteArray().size}}"""
                }
                else -> 401 to """{"error":"unauthorized"}"""
            }
        }
        client.uploadChunk(creds, "127.0.0.1", port, "aabbccdd11223344", "notes.txt", 0, "hello ".toByteArray(), false)
        val reply = client.uploadChunk(creds, "127.0.0.1", port, "aabbccdd11223344", "notes.txt", 6, "world".toByteArray(), true)
        assertTrue(headersOk)
        assertEquals("notes.txt", reply.optString("name"))
        assertEquals(listOf("0:hello :0", "6:world:1"), chunks)
    }

    @Test
    fun uploadTooLargeBecomesPlainError() {
        val port = start { req ->
            if (verify(req)) 413 to """{"error":"too_large"}""" else 401 to """{"error":"unauthorized"}"""
        }
        try {
            client.uploadChunk(creds, "127.0.0.1", port, "aabbccdd11223344", "big.bin", 0, ByteArray(10), true)
            fail("expected PpException")
        } catch (e: PpException) {
            assertEquals("too_large", e.code)
            assertTrue(e.userMessage.contains("100 MB"))
        }
    }

    @Test
    fun listsAndDownloadsInChunks() {
        val content = "abcdefgh".repeat(10)
        val port = start { req ->
            if (!verify(req)) {
                401 to """{"error":"unauthorized"}"""
            } else if (req.path == "/v1/files" && req.method == "GET") {
                200 to """{"ok":true,"files":[{"name":"a.txt","size":${content.length}},{"name":"b.txt","size":5}]}"""
            } else if (req.path == "/v1/file" && req.method == "GET") {
                val offset = req.headers["x-pp-file-offset"]?.toIntOrNull() ?: 0
                if (req.headers["x-pp-file-name"] == null) 400 to """{"error":"bad_name"}"""
                else if (offset >= content.length) 200 to ""
                else 200 to content.substring(offset, minOf(offset + 25, content.length))
            } else {
                404 to """{"error":"not_found"}"""
            }
        }
        val files = client.listFiles(creds, "127.0.0.1", port)
        assertEquals(2, files.size)
        assertEquals(RemoteFile("a.txt", 80), files[0])
        assertEquals("b.txt", files[1].name)

        val got = StringBuilder()
        var offset = 0L
        while (true) {
            val chunk = client.downloadChunk(creds, "127.0.0.1", port, "a.txt", offset)
            assertNotNull(chunk)
            got.append(String(chunk.bytes, Charsets.UTF_8))
            if (chunk.bytes.isEmpty()) break
            offset += chunk.bytes.size
            if (offset >= 80) break
        }
        // MiniServer does not send X-PP-File-Total, so total falls back to the chunk size.
        assertEquals(content, got.toString())
    }
}
