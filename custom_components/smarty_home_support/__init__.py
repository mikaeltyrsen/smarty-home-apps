"""Opt-in, temporary support sessions. No homeowner password or token is exported."""
from .bridge import SupportBridge
DOMAIN = "smarty_home_support"

async def async_setup_entry(hass, entry):
    bridge = SupportBridge(hass, entry)
    await bridge.cleanup_orphans()
    hass.data.setdefault(DOMAIN, {})[entry.entry_id] = bridge
    entry.async_on_unload(hass.bus.async_listen_once("homeassistant_stop", bridge.stop))
    bridge.task = hass.async_create_background_task(bridge.run(), "smarty support connector")
    return True

async def async_unload_entry(hass, entry):
    bridge = hass.data[DOMAIN].pop(entry.entry_id)
    await bridge.stop()
    return True
