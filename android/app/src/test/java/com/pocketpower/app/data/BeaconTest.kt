package com.pocketpower.app.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class BeaconTest {

    @Test
    fun parsesValidBeacon() {
        val b = BeaconParser.parse(
            """{"pp":1,"name":"NEEL-LAPTOP","port":47824,"ips":["192.168.1.20","10.0.0.5"],"ts":"100.101.102.103","ver":"1.0.0"}"""
        )
        assertNotNull(b)
        assertEquals("NEEL-LAPTOP", b!!.name)
        assertEquals(47824, b.port)
        assertEquals(listOf("192.168.1.20", "10.0.0.5"), b.ips)
        assertEquals("100.101.102.103", b.tailscale)
        assertEquals("1.0.0", b.version)
    }

    @Test
    fun parsesBeaconWithoutOptionalFields() {
        val b = BeaconParser.parse("""{"pp":1,"name":"PC","port":47824}""")
        assertNotNull(b)
        assertTrue(b!!.ips.isEmpty())
        assertEquals("", b.tailscale)
        assertEquals("", b.version)
    }

    @Test
    fun rejectsBadBeacons() {
        val bad = listOf(
            "",
            "   ",
            "POCKETPOWER_DISCOVER_V1",
            "not json at all",
            """{"pp":1,"name":"PC","port":47824""", // cut off
            """[]""",
            """{"pp":2,"name":"PC","port":47824}""",
            """{"name":"PC","port":47824}""",
            """{"pp":1,"name":"PC","port":47824} trailing""",
            """{"pp":1,"name":"","port":47824}""",
            """{"pp":1,"name":"   ","port":47824}""",
            """{"pp":1,"name":"${"A".repeat(65)}","port":47824}""",
            """{"pp":1,"name":"PC","port":0}""",
            """{"pp":1,"name":"PC","port":70000}""",
            """{"pp":1,"name":"PC","port":-1}""",
            """{"pp":1,"name":"PC","port":"47824"}""",
            """{"pp":1,"name":"PC"}""",
            """{"pp":1,"name":"PC","port":47824,"ips":["not-an-ip"]}""",
            """{"pp":1,"name":"PC","port":47824,"ips":["999.1.1.1"]}""",
            """{"pp":1,"name":"PC","port":47824,"ips":["192.168.01.1"]}""",
            """{"pp":1,"name":"PC","port":47824,"ips":${(1..9).joinToString(",", "[", "]") { "\"192.168.1.1\"" }}}""",
            """{"pp":1,"name":"PC","port":47824,"ver":"${"1".repeat(25)}"}""",
            """{"pp":1,"name":"PC","port":47824,"ts":"${"t".repeat(254)}"}""",
            """{"pp":1,"name":"${"A".repeat(500)}","port":47824}""",
        )
        for (text in bad) {
            assertNull("should reject: $text", BeaconParser.parse(text))
        }
    }

    @Test
    fun ipv4CheckIsStrict() {
        assertTrue(BeaconParser.isIpv4("192.168.1.1"))
        assertTrue(BeaconParser.isIpv4("0.0.0.0"))
        assertTrue(BeaconParser.isIpv4("255.255.255.255"))
        assertFalse(BeaconParser.isIpv4("256.1.1.1"))
        assertFalse(BeaconParser.isIpv4("1.2.3"))
        assertFalse(BeaconParser.isIpv4("1.2.3.4.5"))
        assertFalse(BeaconParser.isIpv4("01.2.3.4"))
        assertFalse(BeaconParser.isIpv4("a.b.c.d"))
        assertFalse(BeaconParser.isIpv4(""))
    }

    @Test
    fun tailscaleRangeCheck() {
        assertTrue(Tailscale.isTailscaleIpv4("100.64.0.1"))
        assertTrue(Tailscale.isTailscaleIpv4("100.101.102.103"))
        assertTrue(Tailscale.isTailscaleIpv4("100.127.255.254"))
        assertFalse(Tailscale.isTailscaleIpv4("100.63.255.255"))
        assertFalse(Tailscale.isTailscaleIpv4("100.128.0.1"))
        assertFalse(Tailscale.isTailscaleIpv4("192.168.1.1"))
        assertFalse(Tailscale.isTailscaleIpv4("100.100.1"))
        assertFalse(Tailscale.isTailscaleIpv4(""))
    }

    @Test
    fun tailscaleHostNames() {
        assertTrue(Tailscale.isTailscaleHost("100.101.102.103"))
        assertTrue(Tailscale.isTailscaleHost("neel-laptop.tail1234.ts.net"))
        assertTrue(Tailscale.isTailscaleHost("laptop.tailscale.net"))
        assertFalse(Tailscale.isTailscaleHost("192.168.1.20"))
        assertFalse(Tailscale.isTailscaleHost("neel-laptop"))
    }

    @Test
    fun hostCheck() {
        assertTrue(BeaconParser.looksLikeHost("neel-laptop.tail1234.ts.net"))
        assertTrue(BeaconParser.looksLikeHost("100.101.102.103"))
        assertFalse(BeaconParser.looksLikeHost(""))
        assertFalse(BeaconParser.looksLikeHost("has space"))
        assertFalse(BeaconParser.looksLikeHost("http://host"))
        assertFalse(BeaconParser.looksLikeHost("host:47824"))
    }
}
