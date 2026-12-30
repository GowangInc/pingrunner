# Android networking checks

The demo (`org.pingrunner.demo`) never takes the Android VPN slot. The separate lab (`org.pingrunner.lab`) is an engineering build. Do not install it on a working phone without the operator’s approval.

## Local checks

On an isolated Android 10+ test device, open **Pingrunner Lab → Run local network tests**. It checks the fixed tunnel configuration and parses a Tailscale endpoint without starting it. The test then creates disposable loopback TLS listeners, uses the same Go policy and expected outcomes as `make parity`, and checks real packet delivery. It does not enroll a device. A failure or missing positive control is a failed test. **Inspect a local Clash file** reads at most 2 MiB from the file picker and shows only counts. It cannot activate the file or refresh a subscription.

**Review one-app VPN test** is optional and requires separate Android consent. Use only a disposable device with no existing VPN, always-on policy or lockdown. The service limits capture to the lab’s own package and two documentation addresses. It requires the expected package identity and a matching return payload over both address families. It stops after the test. If it hangs, stop the lab through Android’s VPN settings and verify that the VPN indicator clears. Passing does not establish internet coverage or peer reachability.

## Conditions for a future combined-client trial

The current lab cannot perform this trial. Do not switch a working phone to it. The following gate applies to an enrollment-capable candidate and requires a physically present operator, a second authorized device and a recovery path independent of the tested VPN.

1. Record the original VPN app, account, approved routes, always-on and lockdown settings privately. Check the original enrollment works. Establish a baseline on mobile data: a peer must initiate an authorized application connection to the phone and receive a response. Check the reverse direction by name and address. A ping alone is insufficient.
2. Rehearse local restoration before the switch. Stop the candidate, select the original VPN in Android settings, reopen the original app, reconnect its original identity and restore the recorded policies. Confirm access in both directions. If any step depends on the candidate staying online, stop.
3. With no home gateway or peer available, test a first subscription import, successful renewal, failed refresh with valid cache, expiry and both transports. Verify identity mismatches fail closed. Do not use a hosted converter or copy a VPN app’s private node state.
4. Under the approved new enrollment, cold-start the combined client. Before any phone-originated peer request, have the second device connect to one explicitly authorized existing phone service. Verify the full reply and rejection of an unauthorized port. No catch-all forwarding to loopback or LAN. Test the reverse direction by name, IPv4 and IPv6.
5. During a public transfer, disconnect and restore the private endpoint. During a private transfer, fail and restore the subscription. Verify unrelated transfers continue and neither private DNS nor private traffic appears at a public observer. Repeat after sleep and Wi-Fi/mobile handover. Check Android-managed always-on and lockdown separately, including a process crash.
6. Restore the original app locally, confirm the expected node identity and repeat both application checks. Keep evidence outside the source and output trees. Any failed isolation, authorization, DNS, restoration or first-inbound check blocks migration.
