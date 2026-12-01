# Mr Smarty Home · Home Assistant apps

Development app for installer-led pairing and customer handoff. Install on Home Assistant OS from this repository:

`https://github.com/mikaeltyrsen/smarty-home-apps`

Settings → Apps → Install app → repositories → add the URL. Install **Mr Smarty Home Dev** and open its Configuration tab.

Set `authorized_user_ids` to the Home Assistant user IDs permitted to manage this app. The app shows the current user's ID if it is not yet authorized. Only an HA administrator can change app configuration. Restart after changing options.

Set `website_url` to the public website origin (currently `https://smartyhome.zctrl.io`). The footer shows **Learn more at smartyhome.zctrl.io.** and opens the website in a new tab. Both the displayed domain and destination come from this option; HTML contains no environment-specific hostname. For a production installation, set `website_url` to the live HTTPS origin. The separate `api_origin` option controls backend API traffic, and account setup links are returned by that API. Changing the website link does not migrate a paired installation. Older configurations without this option keep the development website default.

The dev API is `https://api.smartyhome.zctrl.io`. In the installer portal, create/select a customer and home, choose **Connect Home Assistant**, enter the intended owner's email, then paste the generated one-use setup code into this app. The app emails the customer an invitation after pairing. Email can be corrected and an invitation resent until ownership is claimed. A customer account and explicit approval are required before support access can be granted.

## Homeowner setup and reinstall

Choose **I’m the homeowner**, then **I already have an account** or **Create a new account**. The selected account page opens directly in a new tab, outside the Home Assistant iframe. After Google/email sign-in or signup, you return to authorize your home. Phone signup uses SMS verification when the platform has Twilio Verify configured. No home-connection code needs to be copied or entered. If the browser blocks the new tab, use **Continue to account**. The app never receives your Google or Smarty Home password or account session.

Existing homes appear first. Choose the correct home to reconnect, or **Add a new home**. If the previous installation is still registered, explicitly confirm replacement. Reconnection keeps the home, history and installer relationships; it replaces the installation credential and revokes existing support approvals. It never guesses which home belongs to this physical device. A new home belongs directly to the homeowner, without requiring a company or installer.

The app detects completion automatically. Setup links expire after 15 minutes and are single use. Cancel setup before starting again; cancellation is saved locally and retries if offline. Signing in alone does not connect or grant support access.

## What this release does

- Outbound HTTPS API connection; no router port forwarding.
- Per-installation random credential persisted only in `/data/identity.json` with mode 0600. The server stores its SHA-256 hash.
- Pairing code expires in 15 minutes and is single use.
- Minimal connection heartbeat (app version and connectivity only), recipient correction, invitation resend, and local disconnect.
- Ingress-only UI: rejects connections not from Supervisor and rejects management requests from unconfigured/missing user IDs. Local mutation requests also require a CSRF token.
- Does not request Home Assistant Core or Supervisor API access. Does not inspect entities, record sensor states, expose a shell, or open remote support sessions.

## Development limitations

This is an experimental dev release, not a production remote-support agent. SMS, installer replacement on an existing home, rich health monitoring, updates, remote transport, duplicate/restored device detection, and scheduled credential rotation are not enabled yet. Customer approvals in the web portal record consent but do not open remote transport in this release.

Disconnect stops the local connection immediately; if offline, cloud disconnection retries when connectivity returns. Removing the installer in the owner portal blocks that company's reads immediately; the owner retains the paired installation. An installer using an independent HA account or VPN must be removed separately.

Do not publish identity files or backups containing them. Treat a restored copy of a paired app as the same installation credential until it is explicitly disconnected and re-paired. Production clone detection remains required.

## Development

The Go app uses the standard library only. Run `go test ./...` in `smarty_home`. Source is intentionally safe to inspect: there are no backend credentials, email provider keys, or shared installer secrets here.
