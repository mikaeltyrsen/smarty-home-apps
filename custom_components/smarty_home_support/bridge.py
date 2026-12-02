"""Outbound-only support bridge. HA credentials never leave this process.

The gateway sends renewable 20-second leases backed by homeowner approval.
Loss of the gateway, revocation, unload or the local deadline removes the
session's generated HA user and tokens, which also closes its HA websockets.
"""
import asyncio
import base64
from datetime import timedelta
import json
import logging
import re
import time
from urllib.parse import unquote
import aiohttp
from homeassistant.auth.const import GROUP_ID_ADMIN
from homeassistant.helpers.aiohttp_client import async_get_clientsession
from homeassistant.util import dt as dt_util

UUID = re.compile(r"^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
_LOGGER = logging.getLogger(__name__)
MAX_BODY = 4 * 1024 * 1024

class SupportBridge:
    def __init__(self, hass, entry):
        self.hass, self.entry = hass, entry
        self.sessions, self.sockets, self.jobs = {}, {}, {}
        self.stream_ready = {}
        self.ws, self.task = None, None
        self.stopping = False
        self.prefix = f"Smarty Support [{entry.entry_id}/"
        # The destination is fixed to this HA instance, never supplied by the gateway.
        port = hass.http.server_port
        self.local_url = f"http://127.0.0.1:{port}"

    async def cleanup_orphans(self):
        for user in await self.hass.auth.async_get_users():
            if user.system_generated and not user.is_owner and user.name and user.name.startswith(self.prefix):
                await self.hass.auth.async_remove_user(user)

    async def send(self, payload):
        if self.ws and not self.ws.closed:
            await self.ws.send_json(payload)

    async def end(self, sid):
        session = self.sessions.pop(sid, None)
        for stream, (owner, ws) in list(self.sockets.items()):
            if owner == sid:
                self.sockets.pop(stream, None)
                await ws.close()
        if session:
            await self.hass.auth.async_remove_user(session["user"])

    async def stop(self, event=None):
        self.stopping = True
        if self.ws:
            await self.ws.close()
        if self.task and self.task is not asyncio.current_task():
            self.task.cancel()
            await asyncio.gather(self.task, return_exceptions=True)
        await self.clear()

    async def clear(self):
        for job in self.jobs.values():
            job.cancel()
        if self.jobs:
            await asyncio.gather(*self.jobs.values(), return_exceptions=True)
        self.jobs.clear()
        for ready in self.stream_ready.values():
            ready.set()
        self.stream_ready.clear()
        for sid in list(self.sessions):
            await self.end(sid)

    async def sweep(self):
        while True:
            await asyncio.sleep(0.5)
            for sid, session in list(self.sessions.items()):
                if time.monotonic() >= session["deadline"] or time.time() >= session["expires"]:
                    await self.end(sid)

    def active(self, sid):
        session = self.sessions.get(sid)
        if not session or time.monotonic() >= session["deadline"] or time.time() >= session["expires"]:
            raise ValueError("Expired support lease")
        return session

    async def lease(self, message):
        sid = message["id"]
        expires = dt_util.parse_datetime(message["expiresAt"]).timestamp()
        until = dt_util.parse_datetime(message["leaseUntil"]).timestamp()
        remaining = min(until, expires) - time.time()
        if not UUID.fullmatch(sid) or message["homeId"] != self.entry.data["home_id"] or not 0 < remaining <= 25 or expires > time.time() + 3605:
            raise ValueError("Invalid lease")
        name = message["technicianName"]
        if not isinstance(name, str) or not 1 <= len(name) <= 100:
            raise ValueError("Invalid technician")
        session = self.sessions.get(sid)
        if session and (session["name"] != name or session["expires"] != expires):
            raise ValueError("Session cannot change identity or extend consent")
        if not session:
            if len(self.sessions) >= 2:
                raise ValueError("Too many sessions")
            user = await self.hass.auth.async_create_system_user(f"{self.prefix}{sid}] {name}", group_ids=[GROUP_ID_ADMIN], local_only=True)
            try:
                token = await self.hass.auth.async_create_refresh_token(user, access_token_expiration=timedelta(seconds=25))
            except BaseException:
                await self.hass.auth.async_remove_user(user)
                raise
            session = {"user": user, "token": token, "name": name, "expires": expires}
            self.sessions[sid] = session
        session["deadline"] = time.monotonic() + remaining

    def token(self, sid):
        return self.hass.auth.async_create_access_token(self.active(sid)["token"])

    async def http(self, message):
        sid, rid = message["session"], message["id"]
        try:
            self.active(sid)
            path = message["path"]
            if not isinstance(path, str) or not path.startswith("/") or path.startswith("//") or re.search(r"[\\\r\n\x00]|%(2f|5c|00|0d|0a)", path.split("?")[0], re.I):
                raise ValueError("Invalid path")
            decoded = unquote(path.split("?")[0], errors="strict")
            if "%" in decoded or any(part in (".", "..") for part in decoded.split("/")):
                raise ValueError("Non-canonical path")
            if decoded.startswith(("/auth/", "/api/smarty_home_support", "/_smarty/")):
                raise ValueError("Authentication endpoints unavailable")
            method = message["method"]
            if method not in ("GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"):
                raise ValueError("Invalid method")
            data = base64.b64decode(message["body"], validate=True)
            if len(data) > MAX_BODY:
                raise ValueError("Large body")
            headers = {k: v for k, v in message.get("headers", {}).items() if k in ("accept", "content-type") and isinstance(v, str)}
            headers["Authorization"] = "Bearer " + self.token(sid)
            async with async_get_clientsession(self.hass).request(method, self.local_url + path, headers=headers, data=data, allow_redirects=False, timeout=aiohttp.ClientTimeout(total=12)) as response:
                chunks, size = [], 0
                async for chunk in response.content.iter_chunked(65536):
                    size += len(chunk)
                    if size > MAX_BODY:
                        raise ValueError("Large response")
                    chunks.append(chunk)
                content = b"".join(chunks)
                outgoing = {k.lower(): v for k, v in response.headers.items() if k.lower() in ("content-type", "location", "content-disposition")}
                if response.headers.get("Content-Type", "").startswith("text/html"):
                    content = re.sub(b"(<head[^>]*>)", rb'\1<script src="/_smarty/bootstrap.js"></script>', content, count=1, flags=re.I)
                self.active(sid)
                await self.send({"type": "response", "id": rid, "status": response.status, "headers": outgoing, "body": base64.b64encode(content).decode()})
        except (ValueError, KeyError, OSError, aiohttp.ClientError, TimeoutError):
            await self.send({"type": "response", "id": rid, "status": 503, "headers": {}, "body": ""})

    async def ws_open(self, message):
        sid, rid = message["session"], message["id"]
        try:
            self.active(sid)
            if len(self.sockets) >= 8:
                raise ValueError("Too many sockets")
            async with async_get_clientsession(self.hass).ws_connect(self.local_url + "/api/websocket", max_msg_size=1024*1024) as ws:
                self.sockets[rid] = (sid, ws)
                self.stream_ready[rid].set()
                async for incoming in ws:
                    self.active(sid)
                    if incoming.type == aiohttp.WSMsgType.TEXT:
                        await self.send({"type": "ws-data", "id": rid, "data": incoming.data})
                    elif incoming.type in (aiohttp.WSMsgType.CLOSE, aiohttp.WSMsgType.ERROR):
                        break
        except (ValueError, KeyError, OSError, aiohttp.ClientError, TimeoutError):
            pass
        finally:
            self.sockets.pop(rid, None)
            if rid in self.stream_ready:
                self.stream_ready.pop(rid).set()
            await self.send({"type": "ws-close", "id": rid})

    async def ws_data(self, message):
        sid, rid = message["session"], message["id"]
        self.active(sid)
        # HA's browser sends auth immediately after its cloud socket opens,
        # before the independent local HA handshake has necessarily completed.
        ready = self.stream_ready.get(rid)
        if ready and not ready.is_set():
            await asyncio.wait_for(ready.wait(), 5)
        self.active(sid)
        pair = self.sockets.get(rid)
        if not pair:
            return  # An in-flight frame after normal stream close is harmless.
        if pair[0] != sid:
            raise ValueError("Unknown stream")
        data = json.loads(message["data"])
        kind = data.get("type", "")
        if kind == "auth":
            data = {"type": "auth", "access_token": self.token(sid)}
        elif (kind.startswith("auth/") and kind != "auth/current_user") or kind.startswith("config/auth/"):
            await self.send({"type": "ws-data", "id": rid, "data": json.dumps({"id": data.get("id"), "type": "result", "success": False, "error": {"code": "unauthorized", "message": "Account changes are unavailable during support."}})})
            return
        await pair[1].send_json(data)

    async def run(self):
        sweep = asyncio.create_task(self.sweep())
        try:
            while not self.stopping:
                try:
                    async with async_get_clientsession(self.hass).ws_connect(self.entry.data["gateway_url"] + "/connector", headers={"Authorization": "Bearer " + self.entry.data["credential"]}, heartbeat=5, max_msg_size=6*1024*1024) as ws:
                        self.ws = ws
                        async for incoming in ws:
                            if incoming.type != aiohttp.WSMsgType.TEXT:
                                break
                            msg = json.loads(incoming.data)
                            kind = msg["type"]
                            if kind == "lease":
                                await self.lease(msg)
                            elif kind == "end":
                                await self.end(msg["session"])
                            elif kind in ("http", "ws-open"):
                                rid = msg["id"]
                                if not UUID.fullmatch(rid) or rid in self.jobs or len(self.jobs) >= 64:
                                    raise ValueError("Request limit")
                                if kind == "ws-open":
                                    if len(self.stream_ready) >= 8:
                                        raise ValueError("Request limit")
                                    self.stream_ready[rid] = asyncio.Event()
                                task = asyncio.create_task(self.http(msg) if kind == "http" else self.ws_open(msg))
                                self.jobs[rid] = task
                                task.add_done_callback(lambda _, key=rid: self.jobs.pop(key, None))
                            elif kind == "ws-data":
                                await self.ws_data(msg)
                            elif kind in ("ws-close", "cancel"):
                                if msg["id"] in self.jobs:
                                    self.jobs[msg["id"]].cancel()
                            else:
                                raise ValueError("Unknown message")
                except (ValueError, KeyError, TypeError, AttributeError, OSError, aiohttp.ClientError, TimeoutError) as error:
                    reason = str(error) if str(error) in ("Invalid lease", "Invalid technician", "Session cannot change identity or extend consent", "Too many sessions", "Request limit", "Unknown stream", "Expired support lease", "Unknown message") else type(error).__name__
                    _LOGGER.warning("Support connection interrupted (%s)", reason)
                finally:
                    self.ws = None
                    await self.clear()
                await asyncio.sleep(5)
        finally:
            sweep.cancel()
            await asyncio.gather(sweep, return_exceptions=True)
            await self.clear()
