# Smarty Homes · Home Assistant apps

Development app for installer-led pairing and customer handoff. Install on Home Assistant OS from this repository:

`https://github.com/mikaeltyrsen/smarty-home-apps`

Settings → Apps → Install app → repositories → add the URL. Install **Smarty Homes Dev** and open its Configuration tab.

Set `authorized_user_ids` to the Home Assistant user IDs permitted to manage this app. The app shows the current user's ID if it is not yet authorized. Only an HA administrator can change app configuration. Restart after changing options.

Set `website_url` to the public website origin (currently `https://smartyhome.zctrl.io`). The footer shows **Learn more at smartyhome.zctrl.io.** and opens the website in a new tab. Both the displayed domain and destination come from this option; HTML contains no environment-specific hostname. For a production installation, set `website_url` to the live HTTPS origin. The separate `api_origin` option controls backend API traffic, and account setup links are returned by that API. Changing the website link does not migrate a paired installation. Older configurations without this option keep the development website default.

The dev API is `https://api.smartyhome.zctrl.io`. Start in this Home Assistant app and choose **I’m an installer**. Open **Continue in Smarty Homes** or scan the locally generated QR code, sign in, then choose your company, customer and home. Customers and homes can be created along the way. Review the details and connect; the portal emails the customer an invitation and this app updates automatically. Company owner/admin access is required. An already claimed home must be reconnected by its homeowner, using the homeowner path.

Homeowners use the same short-lived link/QR pattern to sign in or create an account and authorize their home. The connection reference is shown on both screens for comparison; it does not need to be copied. Links expire after 15 minutes and can complete only once. The card animates only while waiting, with a static reduced-motion alternative, and stops on connection, expiry, cancellation or loss of connectivity.

Email can be corrected and an invitation resent until ownership is claimed. Connecting never grants ownership to the installer or opens remote support. A customer account and explicit approval are required before support access can be granted.

## Homeowner setup and reinstall

Choose **I’m the homeowner**, then **Create a new account** or **I already have an account**. The selected account page opens directly in a new tab, outside the Home Assistant iframe. After Google/email sign-in or signup, you return to authorize your home. Phone signup uses SMS verification when the platform has Twilio Verify configured. No home-connection code needs to be copied or entered. If the browser blocks the new tab, use **Continue in Smarty Homes**. The app never receives your Google or Smarty Homes password or account session.

Existing homes appear first. Choose the correct home to reconnect, or **Add a new home**. If the previous installation is still registered, explicitly confirm replacement. Reconnection keeps the home, history and installer relationships; it replaces the installation credential and revokes existing support approvals. It never guesses which home belongs to this physical device. A new home belongs directly to the homeowner, without requiring a company or installer.

The app detects completion automatically. Setup links expire after 15 minutes and are single use. Cancel setup before starting again; cancellation is saved locally and retries if offline. Signing in alone does not connect or grant support access.

## What this release does

- Outbound HTTPS API connection; no router port forwarding.
- Per-installation random credential persisted only in `/data/identity.json` with mode 0600. The server stores its SHA-256 hash.
- Setup links expire in 15 minutes and are single use.
- Connection heartbeat, recipient correction, invitation resend, and local disconnect. Basic system reports arrive about once a minute: Core/OS/Supervisor versions and available updates, Supervisor health/support, repair count, and disk space. Only the latest report is kept; reports older than three minutes are marked out of date.
- Ingress-only UI: rejects connections not from Supervisor and rejects management requests from unconfigured/missing user IDs. Local mutation requests also require a CSRF token.
- Uses Supervisor API access with the default role and reads only `/core/info`, `/os/info`, `/supervisor/info`, `/host/info`, and `/resolution/info`. It exports a closed list of system fields, never raw responses, hostnames, IP addresses, issue details or app inventories. Monitoring does not inspect entities or record sensor states. Version 0.6.0 also requests Core API access for optional approved remote support; see below. It does not expose a shell.

## Development limitations

This is an experimental dev release, not a production remote-support agent. SMS handoff, installer replacement inside the App, CPU/memory statistics, per-device diagnostics, installing updates, duplicate/restored device detection, and scheduled credential rotation are not enabled yet. Remote support is a development preview, with the compatibility limits below.

Disconnect stops the local connection immediately; if offline, cloud disconnection retries when connectivity returns. Removing the installer in the owner portal blocks that company's reads immediately; the owner retains the paired installation. An installer using an independent HA account or VPN must be removed separately.

Do not publish identity files or backups containing them. Treat a restored copy of a paired app as the same installation credential until it is explicitly disconnected and re-paired. Production clone detection remains required.

## Development

The Go app uses the standard library plus pinned `github.com/coder/websocket` 1.8.15 (ISC). Run `go test ./...` in `smarty_home`. Source is intentionally safe to inspect: there are no backend credentials, email provider keys, or shared installer secrets here.

System reports are visible to the homeowner and the currently linked company’s permitted teammates. Removing the installer immediately blocks its reads. Disconnecting or replacing the app credential clears the previous report. Missing measurements are shown as unavailable, never as zero or healthy. Update availability is reported; no updates are installed.

## Connected dashboard

The connection card shows the home name and the last confirmed connection time. **My Account** opens your profile in Smarty Homes. **Installer settings** opens the Access tab for this home. Both links require normal portal sign-in and permission checks. The app never supplies a user session.

Use **Email** or **Text** to start a message in your device’s mail or messaging app. These buttons appear when the linked installer has a support email or an active texting number. You review and send the message yourself.

An unclaimed home can show an invitation as sent, expired, failed, or not yet confirmed. Sent means the email provider accepted it, not that the customer received or opened it. Older invitations without a recorded sending receipt remain unconfirmed. Resending prepares a fresh link and revokes the old one. Only authorized local Home Assistant users can use these controls; the API independently checks the installation and installer relationship.

Claimed homes replace the email form with the homeowner's name. A connection interruption shows the last confirmed information while the app retries. For health reports, open **System details** under **My home** in the portal. Remote support starts disabled. The app does not execute unattended updates.


## Request support (0.10.0)

Use **Request support** to open an email or text to your installer. Sending a message grants no access. For temporary configuration access, follow these steps.


1. Update this App. It now requests Core API administrator access; review this permission change before installing the update. No separate integration is needed.
2. Claim the home in the homeowner portal. In that home, choose **Set up support connection**. A fresh sign-in (or fresh second-factor verification if enabled) is required.
3. In this App, paste the ten-minute setup code under **Request support → Support settings**, then choose **Enable remote support**. The code must belong to this exact home. The code is consumed once.
4. After enrollment, open **Access** in the homeowner portal. To let the Home Assistant owner respond in the app, enable the checkbox for support decisions. This requires recent sign-in or second-factor verification. The option starts off and resets when you replace the connector. Only an authorized, active Home Assistant owner can use these controls. You can also review requests in the portal.
5. Review the technician, company, reason and duration. **Accept** starts the countdown and allows configuration changes. **Decline** rejects the request. AI assistance requires separate portal consent. The installer still needs to open the session. The app shows a connection only when it receives the active session.
6. **Extend 15 min** adds 15 minutes to the approval, up to 60 minutes total. **Close connection** revokes the approval and stops access while keeping support set up. If the app cannot confirm closure, turn off support locally.
7. **Turn off remote support** closes local support immediately and removes the connector credential in the cloud. If offline, removal retries automatically and the saved local setting stays off. Monitoring continues. To re-enable, create a new homeowner setup code.

`support_origin` is the HTTPS gateway origin, currently `https://support.smartyhome.zctrl.io`. Production deployments must configure the live value alongside `api_origin` and `website_url`. It is an administrator-controlled setting, never supplied by an installer session.

The App keeps the Supervisor credential local and inserts it only into requests to fixed internal Supervisor endpoints. The browser receives an inert proxy marker, not a usable Home Assistant token. It opens no inbound router port. The local bridge requires a renewable 20-second lease, accepts at most 25 seconds for clock tolerance, and enforces the absolute consent deadline. Gateway revocation normally reaches the App within five seconds; a stalled gateway is bounded by the last local lease. Stopping the App also closes support.

Home Assistant logs actions under the App/Supervisor identity, not a separate named technician. Smarty Homes records the technician, approval and session events; this is not a complete per-action HA audit trail. Account creation, token management and Supervisor administration are blocked at the bridge. Approved Core configuration access is still broad: automations and integrations may expose sensitive information, and configuration changes can outlive the session. This is not a sandbox restricted to individual devices.

Tested with real Core 2026.12.0b3 and a simulated Supervisor proxy. Validate on HA OS before rollout. Uses the standard local HTTP frontend at `homeassistant:8123`. Local HTTPS/custom Core ports, other Apps' ingress, Supervisor/OS administration, large uploads and streaming downloads are not supported. TLS certificate verification is never disabled.

### Moving from the development companion

Leave the old companion idle until the combined App is verified. Preparing a new connector in the homeowner portal invalidates old connector credentials and sessions. Enroll the new App using that code, complete an approved session, and check revocation before removing the old integration. Do not copy its credentials into the App or remove an active integration first. New installations only install the Smarty Homes App.

## Installer AI chat (0.7.0)

This app now supplies MCP tools over the existing approved support connection. The installer opens **Chat with Home Assistant** in Smarty Homes after the homeowner opts into AI-assisted support. No extra integration, inbound port or homeowner OpenAI key is required. The app keeps credentials local and stops tool execution when the support lease expires.

The first tool set reads current device states and automation structure, controls selected light/switch/fan/climate/cover/helper services, and enables/disables automations. Every proposed change requires a one-time technician approval in the webchat. Automation editing, arbitrary service calls, locks/alarms and Supervisor operations are not available through these tools. The gateway requires the companion server deployment and its AI feature flag; updating this app alone does not enable AI access.


## Diagnostic log sharing (0.9.0)

Under **Diagnostic log sharing** in this app, or **Access → Diagnostic logs** in the homeowner portal, check **Allow [company] to view diagnostic logs**. The two checkboxes update the same per-home, per-company setting. It starts off, stays on until unchecked, and requires no per-session request. The local checkbox requires the active Home Assistant owner account in `authorized_user_ids`; other app users can see the setting but cannot change it. The portal requires the verified owner of the home. A claimed home and active installer relationship are required.

The collector uses the existing Core API permission and the read-only `system_log/list` command. It exports at most 100 current warning/error records with a timestamp, logger name, and bounded message, once a minute after a fresh consent check. It does not upload exception tracebacks, raw responses, auth user lists, or device history. Known credential-bearing messages, URLs, email addresses and long opaque values are redacted locally. Redaction is best effort; device names and integration details may remain. This is the current Home Assistant error buffer, not a complete log archive.

Installers see **Diagnostics & logs** under the home, with severity and text filters. Existing company, membership, assignment, and subscription restrictions apply. Log sharing does not create a remote-support session or permit fixes. Unchecking either checkbox deletes the shared snapshot and blocks subsequent reads/uploads. Removing an installer, changing ownership, disconnecting, or replacing the app resets consent. Only the latest snapshot is stored; reads expire after 24 hours, and the next authenticated settings poll deletes an expired snapshot. If the app is offline, a local checkbox change reports a failure instead of claiming that access was revoked; the homeowner portal can revoke access directly.

Apply migration `0045_home_logs`, then deploy the web and device API changes before updating the app to 0.9.0. No customer consent is enabled by the migration. Validation uses `npm test`, `npm run typecheck`, the app's `go test ./...`, and `ISOLATED_TEST_ADMIN_URL=postgresql://postgres@127.0.0.1:55432/postgres LOGS_TEST_SKIP_VECTOR=true node --import tsx scripts/test-home-logs.mts` (disposable local database only; the flag omits the unused pgvector extension for stock macOS PostgreSQL).
