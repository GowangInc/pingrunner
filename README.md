# Pingrunner · VPN & Route Control

Pingrunner runs a local HTTP/SOCKS5 proxy on Linux and macOS, and a standalone VPN on Android. Import a Clash subscription, test your Favorites and choose which server handles an app or a website. The native apps run their own networking engine. Clash does not need to be running.

<p align="center">
  <img src="ui/screenshots/desktop-v2.png" width="58%" alt="Pingrunner desktop app with the local proxy and regional Favorites">
  <img src="ui/screenshots/android-v2.png" width="38%" alt="Pingrunner on Android with the standalone VPN controls">
</p>

Screenshots use a test profile. **Build from source** using the commands below. These are local builds, not signed public releases.

## Connect

1. Choose **Import HTTPS link** or **Open Clash YAML**. On desktop, **Copy from Clash Verge** reads the selected profile and, when available, its HTTPS refresh link. It does not change Verge. Review the default server before starting.
2. Press **power**. On desktop, set the proxy **in the app you want to route** to `127.0.0.1:9368`. Use remote DNS with SOCKS5. No system proxy, DNS setting or existing listener is replaced. Other local processes can use the listener while it is on.
3. On Android, review the VPN prompt and approve it only on a device where you can safely use the VPN slot. Pingrunner captures IPv4 and IPv6 from other apps, subject to Android exclusions. Stop from the app or VPN notification.
4. Open **Activity** to see which rule and server handled a connection. A successful dial does not prove the site replied. **Explain route** predicts a decision without making a request or looking up a name.

Closing the desktop window keeps the proxy running. Use the tray or menu bar to reopen it, or quit to stop it. On restart, the profile loads with routing off. **Settings → Refresh subscription** updates a linked profile. A failed download or invalid replacement leaves the last profile intact.

### Using Tailscale

On desktop, keep the existing Tailscale client and bypass the app proxy for peers, private names and local services. Pingrunner blocks tailnet addresses, `ts.net` and single-label peer names inside the proxy so they cannot reach a public relay. Local IP addresses go direct. It does not advertise routes or accept incoming peer connections.

**Android has one VPN slot.** This build is a standalone VPN, not a Tailscale client. It checks for an active VPN before starting. Keep Tailscale active instead if you need two-way phone access. Do not switch a remotely managed phone. See [device checks](checks/phone.md).

## Servers and routing

- **Favorites** starts with US and Hong Kong. Add regions or star individual servers in **All Servers**. Individual choices override a region. Double-rate and ambiguous entries stay out of Favorites.
- **Test all** sends an HTTPS request to `www.gstatic.com/generate_204` through each Favorite, two at a time, including entries hidden by a search. Only HTTP 204 counts. This measures response time in milliseconds, not download bandwidth, and uses subscription data. **Auto 5m** repeats while the app is visible with no dialog open, on unmetered networks only on Android. It backs off after failed rounds.
- The fastest responding eligible Favorite in each region appears first, then the others. Choose a region to follow its winner, or pin one server. Regional choices require a fresh successful test after launch and never fall back to another country. If a test fails, retest or choose another server.
- **Selective** sends unmatched public traffic direct. **Smart** follows the imported rule order after your own rules. **Global** uses the default server for covered public traffic, keeping explicit Direct and Block rules. It pauses other overrides. These modes do not expand which traffic the app receives.
- **Routes** accepts an executable name on desktop, an Android package name, an exact domain, a suffix or an IP network. Use the app name shown in Activity. If the OS cannot identify an app, a potentially matching app rule blocks rather than guessing. IP rules require a known address. Preview changes before applying. Changes affect new connections. Undo restores settings, not earlier prices or health results.

## Profile support and privacy

The importer accepts up to 2 MiB of supported Clash YAML with inline Trojan and AnyTLS servers, `select` and `url-test` groups and ordered domain, IP, `GEOIP,CN` and `MATCH` rules. Nested selectors use their first choice; provider Auto maps to Pingrunner's chosen default. Provider listeners, DNS settings and test URLs are not installed. Scripts, remote providers and unsupported formats are rejected. TLS uses system trust or a supplied SHA-256 certificate fingerprint. A bare `skip-cert-verify` cannot disable authentication. Refresh links must be HTTPS, without user information or redirects.

The profile and preferences are encrypted locally with a key held by Secret Service on Linux, Keychain on macOS or Android Keystore. Desktop warns when only session storage is available. Activity retains the last 32 decisions in memory. Smart rules that need an address can use the device resolver. The app does not provide a kill switch; stopping the Android VPN restores normal OS routing.

## Build locally

Use a clean checkout, GNU Make, Bash, Python 3.11+, Go with toolchain downloads enabled, `curl` and `sha256sum`. The native build uses Go 1.26.12, a pinned sing-box module and a digest-checked CN address list. Tests of the shared policy use Go 1.24.0. Versions and hashes are in [`tools/upstreams.lock`](tools/upstreams.lock). Build from the repository root on Linux. Packages go to `../pingrunner-builds/app-v2/`; build work stays under `~/.cache/pingrunner-build/` by default.

| Platform | Build | Run |
| --- | --- | --- |
| Linux | `make linux` | Extract `Pingrunner-Linux-v2.zip` and run `./pingrunner`. Requires system Python 3, PyGObject, GTK 3, WebKitGTK 4.1 and a Secret Service keyring for persistence. Ayatana AppIndicator is optional. |
| macOS 13+ | `make mac-inputs` | Copy the contents of the cache's `mac-app` folder to an empty directory on a Mac with Command Line Tools. Run `bash build-mac.sh`. The universal Intel / Apple silicon app is ad-hoc signed, not notarized. |
| Android 10+ | `make android` | Install `Pingrunner-Android-v2.apk` on a test device. Supports arm64-v8a and x86_64. |

For Android set `ANDROID_HOME` to an SDK with platform 35 and build-tools 35.0.0, `ANDROID_NDK_HOME` to NDK 28.2.13676358 and `JAVA_HOME` to JDK 21. Install OpenSSL, zip and unzip. A new development signer is generated unless you supply a local test keystore and passphrase via `PINGRUNNER_TEST_STORE` and `PINGRUNNER_TEST_PASS`. Updates require the same signer. Do not use a production key.

## Verify

- `make check` runs policy, importer, desktop, interface model and privacy checks. `make app-check` runs race-enabled native checks and real TLS relay traffic in a loopback-only Linux network namespace. It needs `ip`, a C compiler and unprivileged user namespaces. No subscription is needed.
- `make source` assembles an allowlisted source ZIP without Git history. Copy the Mac ZIP into the package directory if built separately. `make verify` checks packages and writes `SHA256SUMS`. From the output directory run `sha256sum -c SHA256SUMS` or `shasum -a 256 -c SHA256SUMS`.
- `make parity` compares the reference engines using locally supplied `MIHOMO` and `SING_BOX` binaries at the locked digests. `make mobile` then `make lab` builds the separate Android engineering harness. `make demo` creates a separate offline example for use without a profile.
- `make inspect` builds the read-only inventory tool. `make latency` builds an optional command-line tester for an existing Mihomo Unix socket. The native apps do not use either command.

Before contributing, set `git config --local core.hooksPath .githooks`, inspect outgoing files and run `python3 -B tools/check-public.py history`. Do not commit subscriptions, profiles, personal screenshots, keys, logs or build products. Review [third-party notices](THIRD_PARTY_NOTICES.md) before redistribution.
