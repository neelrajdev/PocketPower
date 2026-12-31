package com.pocketpower.app.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ProtocolTest {

    // Same key, canonical string and signature as the Go test
    // TestSignTestVector in agent/internal/auth. Both apps must agree.
    private val sharedKey = Protocol.decodeKey("AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=")
    private val body = """{"action":"sleep"}"""

    @Test
    fun bodyHashMatchesGo() {
        assertEquals("2d4b321655a503fd04f7fd41583a2c9f63f61b55a44522805038fab52ab6a56b", Protocol.bodyHash(body))
    }

    @Test
    fun canonicalStringHasSevenLines() {
        val canonical = Protocol.canonical("dev_test", "1700000000", "a1b2c3d4e5f60718", "post", "/v1/command", Protocol.bodyHash(body))
        val lines = canonical.split("\n")
        assertEquals(7, lines.size)
        assertEquals("pp1", lines[0])
        assertEquals("dev_test", lines[1])
        assertEquals("1700000000", lines[2])
        assertEquals("a1b2c3d4e5f60718", lines[3])
        assertEquals("POST", lines[4])
        assertEquals("/v1/command", lines[5])
        assertEquals("2d4b321655a503fd04f7fd41583a2c9f63f61b55a44522805038fab52ab6a56b", lines[6])
    }

    @Test
    fun signatureMatchesGo() {
        val canonical = Protocol.canonical("dev_test", "1700000000", "a1b2c3d4e5f60718", "POST", "/v1/command", Protocol.bodyHash(body))
        assertEquals("ba57c38fde37d59723efc73d9286816bf2fae407f97da9cfb0064ef0bf919f71", Protocol.sign(sharedKey, canonical))
    }

    @Test
    fun signatureChangesWithBodyAndKey() {
        val a = Protocol.sign(sharedKey, Protocol.canonical("dev_test", "1700000000", "a1b2c3d4e5f60718", "POST", "/v1/command", Protocol.bodyHash(body)))
        val b = Protocol.sign(sharedKey, Protocol.canonical("dev_test", "1700000000", "a1b2c3d4e5f60718", "POST", "/v1/command", Protocol.bodyHash("""{"action":"restart"}""")))
        val otherKey = ByteArray(32) { 7 }
        val c = Protocol.sign(otherKey, Protocol.canonical("dev_test", "1700000000", "a1b2c3d4e5f60718", "POST", "/v1/command", Protocol.bodyHash(body)))
        assertNotEquals(a, b)
        assertNotEquals(a, c)
    }

    @Test
    fun nonceIsRandomHex() {
        val n1 = Protocol.randomNonce()
        val n2 = Protocol.randomNonce()
        assertEquals(32, n1.length)
        assertTrue(n1.all { it in "0123456789abcdef" })
        assertNotEquals(n1, n2)
    }

    @Test
    fun errorMessagesArePlainWords() {
        assertEquals(Errors.NOT_PAIRED, Errors.forCode("unauthorized"))
        assertTrue(Errors.forCode("paused").contains("paused"))
        assertTrue(Errors.forCode("bad_code").contains("code"))
        assertTrue(Errors.forCode("clock").contains("clock"))
        assertTrue(Errors.forCode("full").contains("Unpair"))
        assertTrue(Errors.forCode("something-unknown").isNotEmpty())
        assertTrue(Errors.OFFLINE_LOCAL.contains("offline"))
        assertTrue(Errors.OFFLINE_SAME_NETWORK.contains("Not on the same network"))
        assertTrue(Errors.OFFLINE_TAILSCALE.contains("Tailscale"))
        assertNull(null)
    }
}
