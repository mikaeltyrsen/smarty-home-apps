# Mr Smarty Home · Home Assistant apps

Development app for installer-led pairing and customer handoff. Install on Home Assistant OS from this repository:

`https://github.com/mikaeltyrsen/smarty-home-apps`

Settings → Apps → Install app → repositories → add the URL. Install **Mr Smarty Home Dev** and open its Configuration tab.

Set `authorized_user_ids` to the Home Assistant user IDs permitted to manage this app. The app shows the current user's ID if it is not yet authorized. Only an HA administrator can change app configuration. Restart after changing options.

Set `website_url` to the public website origin (currently `https://smartyhome.zctrl.io`). The footer shows **Learn more at smartyhome.zctrl.io.** and opens the website in a new tab. Both the displayed domain and destination come from this option; HTML contains no environment-specific hostname. For a production installation, set `website_url` to the live HTTPS origin. The separate `api_origin` option controls backend API traffic, and account setup links are returned by that API. Changing the website link does not migrate a paired installation. Older configurations without this option keep the development website default.

The dev API is `https://api.smartyhome.zctrl.io`. Start in this Home Assistant app and choose **I’m an installer**. Open **Continue in Smarty Home** or scan the locally generated QR code, sign in, then choose your company, customer and home. Customers and homes can be created along the way. Review the details and connect; the portal emails the customer an invitation and this app updates automatically. Company owner/admin access is required. An already claimed home must be reconnected by its homeowner, using the homeowner path.

Homeowners use the same short-lived link/QR pattern to sign in or create an account and authorize their home. The connection reference is shown on both screens for comparison; it does not need to be copied. Links expire after 15 minutes and can complete only once. The card animates only while waiting, with a static reduced-motion alternative, and stops on connection, expiry, cancellation or loss of connectivity.

Email can be corrected and an invitation resent until ownership is claimed. Connecting never grants ownership to the installer or opens remote support. A customer account and explicit approval are required before support access can be granted.

## What this release does

- Outbound HTTPS API connection; no router port forwarding.
- Per-installation random credential persisted only in `/data/identity.json` with mode 0600. The server stores its SHA-256 hash.
- Setup links expire in 15 minutes and are single use. Opening a link alone does not connect the home.
- Connection heartbeat, recipient correction, invitation resend, and local disconnect. Basic system reports arrive about once a minute: Core/OS/Supervisor versions and available updates, Supervisor health/support, repair count, and disk space. Only the latest report is kept; reports older than three minutes are marked out of date.
- Ingress-only UI: rejects connections not from Supervisor and rejects management requests from unconfigured/missing user IDs. Local mutation requests also require a CSRF token.
- Uses Supervisor API access with the default role and reads only `/core/info`, `/os/info`, `/supervisor/info`, `/host/info`, and `/resolution/info`. It exports a closed list of system fields, never raw responses, hostnames, IP addresses, issue details or app inventories. Does not request Home Assistant Core API access, inspect entities, record sensor states, expose a shell, or open remote support sessions.

## Development limitations

This is an experimental dev release, not a production remote-support agent. SMS, installer replacement on an existing home, CPU/memory statistics, per-device diagnostics, installing updates, remote transport, duplicate/restored device detection, and credential rotation are not enabled yet. Customer approvals in the web portal record consent but do not open remote transport in this release.

Disconnect stops the local connection immediately; if offline, cloud disconnection retries when connectivity returns. Removing the installer in the owner portal blocks that company's reads immediately; the owner retains the paired installation. An installer using an independent HA account or VPN must be removed separately.

Do not publish identity files or backups containing them. Treat a restored copy of a paired app as the same installation credential until it is explicitly disconnected and re-paired. Production clone detection remains required.

## Development

The Go app uses the standard library only. Run `go test ./...` in `smarty_home`. Source is intentionally safe to inspect: there are no backend credentials, email provider keys, or shared installer secrets here.

The QR browser bundle is built from `frontend/qr-code.js` with node-qrcode 1.5.4 and esbuild. From the parent web project run:

```sh
node_modules/.bin/esbuild home-assistant/frontend/qr-code.js --bundle --platform=browser --format=iife --global-name=SmartyQRCode --minify --outfile=home-assistant/smarty_home/web/qr-code.js
```

Bundled dependency licenses are in `smarty_home/THIRD_PARTY_NOTICES.md`. QR contents stay in the app; no external QR service is used.

System reports are visible to the homeowner and the currently linked company’s permitted teammates. Removing the installer immediately blocks its reads. Disconnecting or replacing the app credential clears the previous report. Missing measurements are shown as unavailable, never as zero or healthy. Update availability is reported; no updates are installed.
