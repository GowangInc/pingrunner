# Android networking checks

The demo (`org.pingrunner.demo`) never takes the Android VPN slot. The separate lab (`org.pingrunner.lab`) is an engineering build. Do not install it on a working phone without the operator’s approval.

## Local checks

On an isolated Android 10+ test device, open **Pingrunner Lab → Run local network tests**. It checks the fixed tunnel configuration and parses a Tailscale endpoint without starting it. The test then creates disposable loopback TLS listeners, uses the same Go policy and expected outcomes as `make parity`, and checks real packet delivery. It does not enroll a device. A failure or missing positive control is a failed test. **Inspect a local Clash file** reads at most 2 MiB from the file picker and shows only counts. It cannot activate the file or refresh a subscription.

**Review one-app VPN test** is optional and requires separate Android consent. Use only a disposable device with no existing VPN, always-on policy or lockdown. The service limits capture to the lab’s own package and two documentation addresses. It requires the expected package identity and a matching return payload over both address families. It stops after the test. If it hangs, stop the lab through Android’s VPN settings and verify that the VPN indicator clears. Passing does not establish internet coverage or peer reachability.

## Home and navigation

On a disposable guest, import a test profile. Verify that Home shows the saved server, mode and **Connect** without listing servers. The banner moves by default unless reduced motion is enabled. Tap the banner twice to pause and resume. Open **Routes → Add route**. Back must close the editor without adding a rule; Back again must return to Home. Open **Settings → Replace profile**, cancel and check that the server and mode are unchanged.

Tap **Connect** before any test. With no prior VPN consent, expect only Android’s VPN dialog. Cancel and verify the VPN stays off. On an authorized guest, approve once, stop and reconnect. No tests or extra dialogs should appear. Stop and use the separate **Test** button on an unreachable server. Check that the failed server is blocked and **Servers** counts only that test.

With VPN notifications enabled, connect without a test. Check that the shade shows the default server and no invented ping. Transfer data through a controlled relay in both directions. Verify a measured ping, nonzero rates and then zero rates at idle. Expand for mode and uptime. With the screen off or notifications blocked, check that notification posts stop and the tunnel still passes data. Wake or unblock and confirm the rates resume without a spike. Stop from the notification and reconnect: no old ping or byte spike should carry over.

While connected, switch **Settings → Appearance** from **Belter** to **Original**. Press Back. Verify that **Servers** shows the purple dashboard with full artwork, power button, selected server, modes and Favorites together. Check that the VPN stays up, **All** and search work, and Back from Routes returns to Servers. Stop, restart the app and verify that it opens on the same dashboard. Switch back to Belter and verify that Back returns to the separate Home dial.

## In-app upgrade

Use two increasing versions with the same test signer on a disposable guest. Save a server and nondefault mode. With the VPN off, check for updates, tap **Download and install**, allow installs from Pingrunner if authorized and return. Cancel Android’s update prompt once and verify the old version remains. Repeat and confirm **Update**. Tap **Open** in Android’s installer. Verify that the new version returns to Home with the same server and mode, VPN off. For a failed download, check that the browser option opens only the official GitHub APK URL on request.

## Android app: combined VPN and Tailscale

Use the native app (`org.pingrunner.app`), not the lab. For isolated emulator checks, use a disposable coordinator, test peer and synthetic relays. Only a separate test build may substitute the coordinator at link time. Do not change VPN ownership on a working phone. Verify actual request and response bytes, not just an Online label.

1. Before connecting Tailscale, verify subscription traffic reaches the selected relay and private traffic does not. Confirm the phone service works locally over TCP and UDP. Check the public DNS and relay observers with known test requests.
2. Connect Tailscale. Confirm the peer cannot reach the service until you grant one TCP port to that peer. Cold-start the app, start the VPN and reconnect Tailscale. Have the peer initiate the first application connection. Verify the full response and reject a different port, a different peer and unsolicited UDP.
3. With the subscription active, reach the peer by short name, full name, IPv4 and IPv6 over TCP and UDP. Check that private requests never reach the public DNS or relay observers, including for unknown names and addresses.
4. Stop and restore the subscription relay during a private transfer. Disconnect and reconnect Tailscale during a public transfer. For each outage, prove the failed path is down, exchange fresh data on the same unaffected TCP connection throughout, then verify recovery.
5. Withdraw peer authorization and check the active stream closes. Restore authorization, revoke access in the app and verify existing streams close and new connections fail, including after restart. Stop the VPN while sharing is active and verify the listener and VPN interface are gone.

### Physical device gate

Passing an emulator test does not authorize migration. The following checks require a physically present operator, a second authorized device and a recovery path independent of the tested VPN.

1. Record the original VPN app, account, approved routes, always-on and lockdown settings privately. Check the original enrollment works. Establish a baseline on mobile data: a peer must initiate an authorized application connection to the phone and receive a response. Check the reverse direction by name and address. A ping alone is insufficient.
2. Rehearse local restoration before the switch. Stop the candidate, select the original VPN in Android settings, reopen the original app, reconnect its original identity and restore the recorded policies. Confirm access in both directions. If any step depends on the candidate staying online, stop.
3. With no home gateway or peer available, test a first subscription import, successful renewal, failed refresh with valid cache, expiry and both transports. Verify identity mismatches fail closed. Do not use a hosted converter or copy a VPN app’s private node state.
4. Under the approved new enrollment, cold-start the combined client. Before any phone-originated peer request, have the second device connect to one explicitly authorized existing phone service. Verify the full reply and rejection of an unauthorized port. No catch-all forwarding to loopback or LAN. Test the reverse direction by name, IPv4 and IPv6.
5. During a public transfer, disconnect and restore the private endpoint. During a private transfer, fail and restore the subscription. Verify unrelated transfers continue and neither private DNS nor private traffic appears at a public observer. Repeat after sleep and Wi-Fi/mobile handover. Check Android-managed always-on and lockdown separately, including a process crash.
6. Restore the original app locally, confirm the expected node identity and repeat both application checks. Keep evidence outside the source and output trees. Any failed isolation, authorization, DNS, restoration or first-inbound check blocks migration.
