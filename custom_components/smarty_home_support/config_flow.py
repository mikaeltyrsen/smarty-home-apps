"""One-time homeowner enrollment; technicians never enter HA credentials."""
import os
import secrets
from urllib.parse import urlsplit
import aiohttp
import voluptuous as vol
from homeassistant import config_entries
from homeassistant.helpers.aiohttp_client import async_get_clientsession
from . import DOMAIN

class ConfigFlow(config_entries.ConfigFlow, domain=DOMAIN):
    VERSION = 1
    async def async_step_user(self, user_input=None):
        if self._async_current_entries():
            return self.async_abort(reason="already_configured")
        errors = {}
        if user_input:
            origin = user_input["gateway_url"].rstrip("/")
            parsed = urlsplit(origin)
            insecure_test = os.environ.get("SMARTY_SUPPORT_TEST_HTTP") == "1" and parsed.hostname in ("127.0.0.1", "host.docker.internal", "localhost")
            if (parsed.scheme != "https" and not insecure_test) or parsed.path or parsed.query or parsed.fragment or parsed.username or parsed.password:
                errors["base"] = "invalid_url"
            else:
                key = secrets.token_urlsafe(32)
                try:
                    async with async_get_clientsession(self.hass).post(origin + "/enroll", headers={"Authorization": "Bearer " + user_input["pairing_code"]}, json={"credential": key}, timeout=10) as response:
                        if response.status != 200:
                            raise ValueError("Enrollment rejected")
                        data = await response.json()
                    await self.async_set_unique_id(data["homeId"])
                    self._abort_if_unique_id_configured()
                    return self.async_create_entry(title="Smarty Homes Support", data={"gateway_url": origin, "credential": key, "home_id": data["homeId"]})
                except (ValueError, KeyError, OSError, aiohttp.ClientError, TimeoutError):
                    errors["base"] = "cannot_connect"
        return self.async_show_form(step_id="user", data_schema=vol.Schema({vol.Required("gateway_url", default="https://support.smartyhome.zctrl.io"): str, vol.Required("pairing_code"): str}), errors=errors)
