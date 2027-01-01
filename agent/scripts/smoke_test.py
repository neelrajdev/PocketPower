#!/usr/bin/env python3
"""End-to-end smoke test of the PocketPower HTTP API and UDP discovery.

Runs against a live agent. On Linux use the headless dev build (go run .);
on Windows use the real exe. It reads the pairing code from the agent log or
the tray, pairs like a phone would, then sends each request signed exactly
like the Android app.

Usage:
    python3 scripts/smoke_test.py --code 123456 [--host 127.0.0.1] [--port 47824]
"""
import argparse
import base64
import hashlib
import hmac
import json
import os
import socket
import sys
import time


def body_hash(body: bytes) -> str:
    return hashlib.sha256(body).hexdigest()


def canonical(device, ts, nonce, method, path, bh):
    return "\n".join(["pp1", device, ts, nonce, method.upper(), path, bh.lower()])


def sign(key: bytes, text: str) -> str:
    return hmac.new(key, text.encode(), hashlib.sha256).hexdigest()


class Phone:
    def __init__(self, host, port):
        self.host = host
        self.port = port
        self.device = None
        self.key = None

    def request(self, method, path, payload=None, signed=True, extra_headers=None):
        body = b"" if payload is None else json.dumps(payload, separators=(",", ":")).encode()
        headers = {"Content-Type": "application/json"}
        if signed and self.device:
            ts = str(int(time.time()))
            nonce = os.urandom(16).hex()
            canon = canonical(self.device, ts, nonce, method, path, body_hash(body))
            headers.update({
                "X-PP-Device": self.device,
                "X-PP-Timestamp": ts,
                "X-PP-Nonce": nonce,
                "X-PP-Signature": sign(self.key, canon),
            })
        if extra_headers:
            headers.update(extra_headers)
        return self._send(method, path, body, headers)

    def _send(self, method, path, body, headers):
        import http.client
        conn = http.client.HTTPConnection(self.host, self.port, timeout=5)
        try:
            conn.request(method, path, body=body if method != "GET" else None, headers=headers)
            resp = conn.getresponse()
            raw = resp.read().decode()
            try:
                data = json.loads(raw)
            except ValueError:
                data = {"raw": raw}
            return resp.status, data
        finally:
            conn.close()

    def pair(self, code, name="Smoke Test Phone"):
        status, data = self.request("POST", "/v1/pair", {"code": code, "name": name}, signed=False)
        if status == 200:
            self.device = data["device_id"]
            self.key = base64.b64decode(data["device_key"])
        return status, data


def check(ok, label, detail=""):
    print(("PASS  " if ok else "FAIL  ") + label + (("  -> " + str(detail)) if detail else ""))
    return ok


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--code", required=True, help="current pairing code from the tray")
    ap.add_argument("--host", default="127.0.0.1")
    ap.add_argument("--port", type=int, default=47824)
    ap.add_argument("--udp-host", default="127.0.0.1", help="where to send the probe")
    ap.add_argument("--udp-port", type=int, default=47823)
    ap.add_argument("--no-power", action="store_true", help="do not send a real power action")
    ap.add_argument("--ping-key", default="", help="local script key (tray: Copy ping key) for the ping test")
    args = ap.parse_args()

    ok = True
    phone = Phone(args.host, args.port)

    status, info = phone.request("GET", "/v1/info", signed=False)
    ok &= check(status == 200 and info.get("protocol") == "pp1", "GET /v1/info", info)

    status, data = phone.request("POST", "/v1/command", {"action": "sleep"}, signed=False)
    ok &= check(status == 401, "unsigned command refused", status)

    status, data = phone.request("POST", "/v1/pair", {"code": "000000", "name": "x"}, signed=False)
    ok &= check(status == 401 and data.get("error") == "bad_code", "wrong pairing code refused", (status, data))

    status, data = phone.pair(args.code)
    ok &= check(status == 200 and phone.device is not None, "pair with one-time code", status)
    if status != 200:
        return 1

    status, data = phone.request("GET", "/v1/status")
    ok &= check(status == 200 and data.get("ok") is True, "GET /v1/status (signed)", data)

    status, data = phone.request("POST", "/v1/command", {"action": "wake"})
    ok &= check(status == 400 and data.get("error") == "bad_action", "unknown action refused", (status, data))

    # Replay: send one signed request twice with the same headers.
    body = json.dumps({"action": "sleep"}, separators=(",", ":")).encode()
    ts = str(int(time.time()))
    nonce = os.urandom(16).hex()
    headers = {
        "Content-Type": "application/json",
        "X-PP-Device": phone.device,
        "X-PP-Timestamp": ts,
        "X-PP-Nonce": nonce,
        "X-PP-Signature": sign(phone.key, canonical(phone.device, ts, nonce, "POST", "/v1/clipboard", body_hash(body))),
    }
    status, data = phone._send("POST", "/v1/clipboard", body, headers)
    ok &= check(status in (200, 400), "signed request with fixed nonce", status)
    status, data = phone._send("POST", "/v1/clipboard", body, headers)
    ok &= check(status == 401 and data.get("error") == "replay", "replayed nonce refused", (status, data))

    status, data = phone.request("POST", "/v1/clipboard", {"text": "hello from smoke test"})
    ok &= check(status == 200, "POST /v1/clipboard (signed)", data)

    status, data = phone.request("POST", "/v1/command", {"action": "wake"})
    ok &= check(status == 400 and data.get("error") == "bad_action", "unknown action refused", (status, data))

    # 1.1.0 additions that never touch the real power state.
    status, st = phone.request("GET", "/v1/status")
    ok &= check(status == 200 and isinstance(st.get("commands"), list), "status has commands list", st.get("commands"))
    ok &= check("stats" in st, "status has laptop numbers (battery/CPU/disk)", st.get("stats"))

    status, data = phone.request("POST", "/v1/command", {"action": "sleep_in", "minutes": 5})
    ok &= check(status == 400 and data.get("error") == "bad_minutes", "bad sleep timer refused", (status, data))
    status, data = phone.request("POST", "/v1/command", {"action": "sleep_in", "minutes": 15})
    ok &= check(status == 200 and data.get("minutes") == 15, "sleep timer 15 min accepted (signed)", data)
    status, st = phone.request("GET", "/v1/status")
    ok &= check(status == 200 and isinstance(st.get("sleep_timer"), dict), "sleep timer shown in status", st.get("sleep_timer"))
    status, data = phone.request("POST", "/v1/command", {"action": "sleep_in_cancel"})
    ok &= check(status == 200 and data.get("cancelled") is True, "sleep timer cancelled", data)

    # Shutdown waits 10 seconds; cancel it at once so nothing happens.
    status, data = phone.request("POST", "/v1/command", {"action": "shutdown"})
    ok &= check(status == 200 and data.get("cancel_seconds", 0) >= 1, "shutdown waits in cancel window", data)
    status, st = phone.request("GET", "/v1/status")
    ok &= check(isinstance(st.get("pending"), dict), "pending shutdown shown in status", st.get("pending"))
    status, data = phone.request("POST", "/v1/command", {"action": "cancel"})
    ok &= check(status == 200 and data.get("cancelled") is True, "shutdown cancelled before it runs", data)

    status, data = phone.request("POST", "/v1/command", {"action": "custom", "id": "deadbeefdeadbeef"})
    ok &= check(status == 404 and data.get("error") == "unknown_command", "unknown custom button refused", (status, data))

    if args.ping_key:
        import http.client
        conn = http.client.HTTPConnection(args.host, args.port, timeout=5)
        conn.request("POST", "/v1/ping", body=b"smoke test ping", headers={"X-PP-Script-Key": args.ping_key})
        resp = conn.getresponse()
        payload = json.loads(resp.read().decode() or "{}")
        conn.close()
        ok &= check(resp.status == 200 and payload.get("ok") is True, "POST /v1/ping with script key", payload)
        status, st = phone.request("GET", "/v1/status")
        ping = st.get("ping") or {}
        ok &= check(status == 200 and ping.get("text") == "smoke test ping", "ping shown in status for the phone", ping)
        conn = http.client.HTTPConnection(args.host, args.port, timeout=5)
        conn.request("POST", "/v1/ping", body=b"no key")
        resp = conn.getresponse()
        resp.read()
        conn.close()
        ok &= check(resp.status == 401, "ping without key refused", resp.status)
    else:
        print("SKIP  ping test (pass --ping-key KEY from the tray)")

    if args.no_power:
        # Safe on the headless dev build: these actions only fail on Linux.
        for action in ("lock", "lock_mute", "mute", "play_pause", "next", "volume_up", "volume_down", "find"):
            status, data = phone.request("POST", "/v1/command", {"action": action})
            ok &= check(status == 200 and data.get("action") == action, "POST /v1/command " + action + " (signed)", data)

    if not args.no_power:
        status, data = phone.request("POST", "/v1/command", {"action": "sleep"})
        ok &= check(status == 200 and data.get("action") == "sleep", "POST /v1/command sleep (signed)", data)

    # Discovery: send the probe and expect a beacon back.
    sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    sock.settimeout(3)
    sock.sendto(b"POCKETPOWER_DISCOVER_V1", (args.udp_host, args.udp_port))
    try:
        raw, _ = sock.recvfrom(1024)
        beacon = json.loads(raw.decode())
        ok &= check(bool(beacon.get("pp") == 1 and beacon.get("port") == args.port and beacon.get("name")), "UDP probe -> beacon", beacon)
    except Exception as e:  # noqa: BLE001
        ok &= check(False, "UDP probe -> beacon", e)
    sock.close()

    print("\nRESULT:", "ALL PASS" if ok else "FAILURES")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
