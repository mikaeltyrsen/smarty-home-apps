# 0.10.3

- Choose your own home or a customer's home during setup. Check dashboard access before handoff and open My dashboards and devices from Smarty Homes.

# 0.10.2

- Relay local Smarty Dash panel requests to the Smarty Homes portal for account approval.

- Find Smarty Scenes and Smarty Dash under My Smarty Apps on the connected home screen. Check local status, open Scenes or the Dash app page and follow setup instructions. No new permissions are required by Smarty Homes.

# 0.10.1

- Show the installer’s address, support email and texting number under the company name. Use **Change installer** to open the home’s Access tab.
- The address appears when supplied by Smarty Homes. Existing installations keep their pairing and settings.

# 0.10.0

- Show the last connection under the connection status. Find health reports in the home portal.
- Open account and installer settings directly. Email or text the installer when those options are available.
- Request support by email or text. See who is requesting access and track approved time and live connections.
- Homeowners can enable decisions on the portal’s Access tab. The Home Assistant owner can then accept, decline, or extend access by 15 minutes up to one hour total. Closing an approval keeps support set up.
- Apply migrations `0046_installer_contact` and `0047_support_decisions` and deploy the portal and device API before updating the app.

# 0.9.0

- Add synchronized diagnostic-log sharing checkboxes in the Home Assistant app and homeowner portal. Sharing is off by default and grants ongoing read-only access to the connected company’s authorized team.
- Verify the active Home Assistant owner before local permission changes. Collect bounded, redacted warnings/errors only after fresh consent; revocation removes the shared snapshot. Remote-support approval remains separate.

# 0.8.0

- Show optional installer service subscriptions, signup links, and unpaid warnings in the connected home dashboard.

## 0.7.0

Add leased MCP tools to the existing outbound support bridge for the installer webchat. Inspect selected entity states, Home Assistant status, and automation structure. Support explicit, bounded light/switch/fan/climate/cover controls and automation enable/disable. No separate integration or inbound port is needed. The gateway requires homeowner AI consent and technician confirmation for writes. Local lease expiry cancels MCP requests.

# 0.6.1

Rename the app and its connection and support screens to Smarty Homes. Keep existing app identifiers, saved connections and configured development domains.

# 0.6.0

Combine private monitoring and homeowner-approved remote support in this App. No separate Core custom integration or Core restart is needed for new setups.

**Permission change:** the App now requests Home Assistant Core API access. The Supervisor credential stays on this device. It is used only during an approved support session, except for existing allowlisted Supervisor health checks. Remote support starts disabled and requires homeowner enrollment, a claimed home, and approval of each technician session.

Add support setup, connection state and a local off switch. Close local HTTP/WebSocket work on lease expiry, revocation, disconnect or disable; retry cloud credential removal after an offline disable. Block account/token-management and Supervisor requests; never relay the real local credential. Bound request sizes and session counts.

Home Assistant records the App/Supervisor identity. Smarty Homes records the named technician and approval. This is broad Core configuration access, not a sandbox for individual devices. Other Apps' ingress, Supervisor/OS administration, local HTTPS/custom Core ports and large/streaming transfers remain unsupported.

# 0.5.1

Make Claim your home the primary action after an installer connects an unclaimed home. Open sign-in/sign-up directly and return to the existing ownership and installer approval screen. Claim links expire after 15 minutes, require the verified homeowner email and do not send email or invalidate emailed links. Email handoff is a secondary expandable option. Show Open Smarty Homes after claiming.

# 0.5.0

Add the connected-home dashboard: homeowner claim status, current installer, last successful contact and health report, and Open Smarty Homes. The portal link uses the configured website and checks the signed-in user's home permissions.

Show invitation acceptance, failure and expiration separately. After claiming, replace the invitation form with the homeowner's name. Preserve edited email addresses while polling. Reconnection clearly labels cached details; rejected credentials clear them. No additional Home Assistant permissions or remote controls.

# 0.4.0

Add privacy-limited system reports: Core, OS and Supervisor versions and update flags, Supervisor health/support, system repair count and disk space. Read only fixed Supervisor information endpoints with the default role. No Core API, private household data, controls or remote support tunnel.

Show the home name above the connected card and keep the customer email and invitation action inside it. Claimed homes do not show a signup prompt. Connected homes never show their consumed setup link, including while offline.

# 0.3.9

Preserve the original choice translucency in glass-item surfaces without applying a second backdrop blur inside the outer glass card.

# 0.3.8

Introduce reusable glass and glass-item finishes. Apply the choices’ translucent background and soft hover shadow to the code card.

# 0.3.7

Add a consistent 24px gap below the setup header so Back and Cancel have breathing room, while preserving the opening heading’s spacing.

# 0.3.6

Make both stops of the glass card gradient slightly more opaque while preserving the white inset glow.

# 0.3.5

Gently scale choice icons on hover with a smooth transition, respect reduced motion, and enlarge chevrons to 25 × 25px.

# 0.3.4

Soften the choice cards’ normal and hover drop shadows by approximately 25%, retaining the shared shadow shapes and smooth transition.

# 0.3.3

Remove the outer drop shadow from glass cards while retaining the translucent finish and inset glow. Use black text links and a subtle black footer divider. Choices inherit the shared button shadow instead of overriding it.

# 0.3.2

Use the translucent white choice gradient and soft inset glow. Update the shared glass card finish to a neutral white gradient with a lighter drop shadow, preserving smooth button shadow transitions. Use lime choice icons with a deeper left offset, the “Your home. In smart hands.” heading, and a cleaner icon header.

# 0.3.1

Use oversized unboxed role icons clipped at the lower-left corner, glass setup and QR cards, and a larger Code label/value. Keep Cancel in the top-left Back position. Remove the redundant waiting header and automatic-update copy. Show a live minutes/seconds countdown that expires locally, and apply matching shadow layers and transitions to both buttons and button links.

# 0.3.0

Start installer setup in Home Assistant and finish in the portal by choosing company, customer and home. Both roles share a locally generated QR/link card with an animated waiting border, connection reference, expiry, cancellation and connected states. Claimed homes remain homeowner-controlled.

# 0.2.7

Put Create a new account first as the primary action in homeowner setup, with I already have an account underneath as the secondary action.

# 0.2.6

Keep the tagline and introduction on the opening step only. Transition the complete page content into installer/homeowner setup, with prominent step titles and a smoothly resized card. Connection status remains visible when pending, paired, or disconnecting.

# 0.2.5

Animate installer/homeowner setup steps with a reusable slide-and-fade transition, smooth card resizing, reverse motion for Back, keyboard focus handling, and reduced-motion support.

# 0.2.4

Replace the footer tagline with a website link. Configure `website_url` to change both the destination and displayed domain; existing installations default to the development website.

# 0.2.3

Replace the installer and homeowner text symbols with matching SVG icons: a wrench and a house with a person. Add matching navigation chevrons.

# 0.2.2

Set an explicit dark text color and disable native browser appearance on buttons so Safari and embedded browsers do not display blue labels.

# 0.2.1

Homeowner account buttons open sign-in or signup directly in a new tab and return to home authorization. No connection code to copy or enter. Includes a continuation link if the browser blocks the new tab.

# 0.2.0

Separate installer and homeowner setup paths. Homeowners can sign in or create an account, reconnect an existing home or create a new one. Explicit connection replacement preserves home history and revokes old credentials/support approvals. Added expiring setup links and local cancellation.

# 0.1.1

Preserve the installation identity if pairing succeeds but network responses are lost, allowing heartbeat recovery or explicit disconnect. Added a regression test.

# 0.1.0

Initial development release: HTTPS pairing, customer email invitations, protected local setup UI, connection heartbeat and local disconnect. No remote Home Assistant control.
