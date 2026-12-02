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

The monitoring App is an experimental dev release. SMS, installer replacement on an existing home, CPU/memory statistics, per-device diagnostics, installing updates, duplicate/restored device detection, and credential rotation are not enabled yet. The App alone does not open remote transport; the separate opt-in support integration below is required.

Disconnect stops the local connection immediately; if offline, cloud disconnection retries when connectivity returns. Removing the installer in the owner portal blocks that company's reads immediately; the owner retains the paired installation. An installer using an independent HA account or VPN must be removed separately.

Do not publish identity files or backups containing them. Treat a restored copy of a paired app as the same installation credential until it is explicitly disconnected and re-paired. Production clone detection remains required.

## Temporary support integration · development preview

`custom_components/smarty_home_support` is a separate Home Assistant Core integration. It is not installed or enabled by updating the monitoring App. It lets an approved technician open this Home Assistant interface from Smarty Home without receiving your Home Assistant password or access tokens.

Tested with Core **2026.11.3** and **2026.12.0b3**, using the standard local HTTP endpoint. Local HTTPS, other Apps' ingress interfaces, large file transfers and third-party interfaces are not supported or fully validated. This privileged development preview is not ready for production customer installations.

### Install and connect

1. Claim the home in your Smarty Home homeowner account. The monitoring App must already be connected to the same home.
2. In Home Assistant's Marketplace, add this repository as a custom **integration** repository and install **Smarty Home Support (Development)**. Review the Marketplace warning before accepting it. Alternatively, copy only `custom_components/smarty_home_support` to `/config/custom_components/smarty_home_support`.
3. Restart Home Assistant once to load the new integration.
4. In the homeowner portal, open your home and choose **Set up support connection**. Generate its one-time setup code; it expires after ten minutes.
5. In Home Assistant, open **Settings → Devices & services → Add integration → Smarty Home Support (Development)**. Enter the support server and setup code shown by your portal. This enrolls the connector; it does not approve a technician session.
6. When your installer requests configuration access, review the named technician, reason and time limit in Smarty Home. Approve only when you want the work to start. Existing approvals from before this preview require new explicit configuration consent.

The support server is `https://support.smartyhome.zctrl.io` for development. Enrollment is available only when the server deployment enables the feature. Never enter a Home Assistant long-lived token, owner password or provider API key.

### During and after support

Each session uses a temporary, named Home Assistant administrator with no password. Home Assistant credentials stay inside this installation. Access expires with the approved time limit, revocation or loss of the renewable connection lease. Configuration access is broad: a technician can view and change your setup, and their changes may remain after the session ends. It is not limited to individual lights or devices.

End access in Smarty Home to revoke a session. Removing this integration under **Settings → Devices & services** closes its connection and removes its active temporary users and tokens. The monitoring App and ordinary Home Assistant operation remain separate. To remove its files through Marketplace, remove the integration entry first, then uninstall and restart Home Assistant.

The connector opens an outbound encrypted connection; no router port forwarding is needed. Treat Home Assistant backups containing this integration's configuration as credentials. No installer access is granted to unclaimed homes.

## Development

The Go app uses the standard library only. Run `go test ./...` in `smarty_home`. Source is intentionally safe to inspect: there are no backend credentials, email provider keys, or shared installer secrets here.

The QR browser bundle is built from `frontend/qr-code.js` with node-qrcode 1.5.4 and esbuild. From the parent web project run:

```sh
node_modules/.bin/esbuild home-assistant/frontend/qr-code.js --bundle --platform=browser --format=iife --global-name=SmartyQRCode --minify --outfile=home-assistant/smarty_home/web/qr-code.js
```

Bundled dependency licenses are in `smarty_home/THIRD_PARTY_NOTICES.md`. QR contents stay in the app; no external QR service is used.

System reports are visible to the homeowner and the currently linked company’s permitted teammates. Removing the installer immediately blocks its reads. Disconnecting or replacing the app credential clears the previous report. Missing measurements are shown as unavailable, never as zero or healthy. Update availability is reported; no updates are installed.
