# Pingrunner · VPN & Route Control

Pingrunner runs a local HTTP/SOCKS5 proxy on Linux and macOS, and a VPN with optional Tailscale access on Android. Import a Clash subscription, test your Favorites and choose which server handles an app or a website. Clash does not need to be running.

**[Download 3.0.7 for Linux, macOS or Android](https://github.com/GowangInc/pingrunner/releases/tag/v3.0.7)** · [Build from source](#build-locally) · [GPL-3.0-only](LICENSE)

| Platform | Download and run |
| --- | --- |
| Linux x86-64 | [Linux ZIP](https://github.com/GowangInc/pingrunner/releases/download/v3.0.7/Pingrunner-Linux-v3.zip) · Extract and run `./pingrunner`. Requires Python 3, PyGObject, GTK 3 and WebKitGTK 4.1. |
| macOS 13+, Apple silicon and Intel | [Universal Mac ZIP](https://github.com/GowangInc/pingrunner/releases/download/v3.0.7/Pingrunner-macOS-v3.zip) · Extract and open Pingrunner.app. Ad-hoc signed, not Apple notarized. |
| Android 10+, arm64 and x86-64 | [Android APK](https://github.com/GowangInc/pingrunner/releases/download/v3.0.7/Pingrunner-Android-v3.apk) · Use a test device with local access. The release signature differs from local development builds. |

Compare the download with [SHA256SUMS](https://github.com/GowangInc/pingrunner/releases/download/v3.0.7/SHA256SUMS) before opening. On Linux use `sha256sum filename`; on macOS use `shasum -a 256 filename`. Never uninstall a working VPN to resolve a signature mismatch.

Choose **Settings → Appearance → Original** for the purple desktop-style dashboard. The power button, routing modes and server list share one screen. **Belter** keeps the large dial and cracked amber glass, with servers on a separate tab. Switching layouts keeps the VPN and routes intact. On Android, the title scrolls twice, then rests to save power. Tap it to pause or resume continuous motion.

<p align="center">
  <img src="ui/screenshots/android-home.png" width="31%" alt="Belter Home with amber glass and a cracked screen">
  <img src="ui/screenshots/android-settings.png" width="31%" alt="Settings with the Original and Belter appearance switch">
  <img src="ui/screenshots/android-original.png" width="31%" alt="Original dashboard with the full Pingrunner banner, power button and Favorites list">
</p>

<details>
<summary>Earlier desktop and Android interfaces</summary>

<p align="center">
  <img src="ui/screenshots/desktop-v2.png" width="58%" alt="Pingrunner desktop app with the local proxy and regional Favorites">
  <img src="ui/screenshots/android-v3.png" width="38%" alt="Pingrunner on Android with the VPN active and Tailscale online">
</p>

Both screenshots use a test profile. The Android emulator is connected to an isolated test tailnet.
</details>

## Connect

1. Choose **Import HTTPS link** or **Open Clash YAML**. On desktop, **Copy from Clash Verge** reads the selected profile and, when available, its HTTPS refresh link. It does not change Verge.
2. Tap the power button on **Home** (Belter) or **Servers** (Original). Pingrunner uses your saved server or region immediately. **Test** beside the server and **Servers → Test favorites** are optional.
3. On desktop, choose **Set up an app**. Set the HTTP or SOCKS5 proxy **in the app you want to route** to `127.0.0.1:9368`. Use remote DNS with SOCKS5. No system proxy, DNS setting or existing listener is replaced. Other local processes can use the listener while it is on.
4. Android asks for VPN permission the first time or if permission was revoked. Approve only when you can safely use the VPN slot. Pingrunner captures IPv4 and IPv6 from other apps, subject to Android exclusions. Enable **Settings → VPN notifications** to see the default server, ping, download (↓) and upload (↑) rates. Expand for mode, uptime and **Stop**. Rates cover traffic routed through Pingrunner, including direct routes. Ping is the TCP round-trip time to the default relay, sampled from authenticated connections. A dash means no sample yet. No extra test traffic is sent.
5. Open **Activity** to see which rule and server handled a connection. A successful dial does not prove the site replied. **Explain route** predicts a decision without making a request or looking up a name.

Tap the status bar to return to the power button. Android Back closes a dialog first, then returns to **Home** (Belter) or **Servers** (Original). **Settings → Refresh subscription** updates a linked profile. **Replace profile** imports a different subscription or file and resets custom routes and Favorites. A failed download or invalid replacement leaves the last profile intact.

Closing the desktop window keeps the proxy running. Use the tray or menu bar to reopen it, or quit to stop it. On restart, the saved profile, server choice and mode load with routing off.

If you remove your default server from Favorites, Pingrunner keeps the selection but blocks that route. Open **Choose server → Restore favorite** and confirm to add just that server back, or choose a different server.

### Update Pingrunner itself

Open **Settings → Check for app updates** (also in Help). This queries only the public GitHub release API for this repository. It never uploads your profile or subscription, and does not install prereleases or older versions over a stable build. A missing platform asset or SHA-256 digest blocks the download. If GitHub's anonymous API limit is exhausted, the updater checks the same repository's latest-release redirect and published SHA256SUMS instead. A changed release requires checking again.

Stop routing before choosing **Download and install**. First make sure you can access the device locally. If Android opens **Allow from this source**, enable it for Pingrunner and return. Tap **Update** in Android’s installer, then **Open** to return to Pingrunner with your saved settings and the VPN off. If the download fails, **Download APK in browser** opens the official GitHub download. The in-app installer checks the package ID, signing certificate, higher Android version code and advertised version. Never uninstall a working app to get around a signature mismatch.

Starting with 3.0.5, the progress bar shows how much of the package has arrived, the average speed and the estimated time left. If data stops arriving for eight seconds, the estimate changes to a waiting message. A full bar means the download finished. Pingrunner still has to verify it before installation.

Linux and macOS use the matching ZIP, verify the SHA-256 digest, and stage a replacement before closing the app. The original app directory is retained as a sibling backup. Linux requires a standalone extracted Pingrunner directory; macOS requires a writable app bundle and validates the replacement bundle signature and identity. If the directory contains unrelated files, the install refuses and leaves the existing app unchanged. Install from the verified archive manually if necessary. No administrator access is requested. The encrypted app data is stored outside the replaced directory. The updater restarts the app, not the VPN/proxy.

The browser-only offline demo is not an installed app and has no automatic updater. Release maintainers must preserve the platform asset names in the download table, use monotonically increasing release tags and Android version codes, and keep the same Android release signer. Current application version: 3.0.7; Android version code: 10.

### Using Tailscale

On desktop, keep the existing Tailscale client and bypass the app proxy for peers, private names and local services. Pingrunner blocks tailnet addresses, `ts.net` and single-label peer names inside the proxy so they cannot reach a public relay. Local IP addresses go direct. It does not advertise routes or accept incoming peer connections.

**Android has one VPN slot.** The preview can run an embedded Tailscale node inside Pingrunner's VPN. It does not run a second VPN alongside the Tailscale app. Do not switch a remotely managed phone. Keep your existing client until you have tested local recovery and both traffic directions on your device. See [device checks](checks/phone.md).

1. Import a profile and start the VPN. Subscription routing works without a tailnet. Tap **Tailscale → Connect** to start the private connection. When the status says **Sign in**, tap it and choose **Sign in** to open Tailscale in your browser. Approve the new device as required by your tailnet, then return to Pingrunner. It has its own identity and addresses, not those of another app.
2. **Online** means there is a current peer map, not that every service is reachable. Use a peer's short name, full MagicDNS name, IPv4 or IPv6 address for TCP or UDP. Names are matched locally against the peer map. Unavailable, unknown and ambiguous private destinations stay blocked. No exit nodes or subnet routes. Apps using their own encrypted DNS can hide queries from the VPN.
3. **Incoming access is off by default.** To let one peer reach an existing authenticated phone service, choose **Tailscale → Allow a peer**, select the device and enter the TCP port. Check the peer and port before allowing access. The service sees a local connection to `127.0.0.1` on that port. Permission applies to whichever app listens there. Tailnet policy still applies. Use **Revoke access** to close active sessions and forget the grant.
4. **Disconnect** stops only Tailscale. **Stop VPN** stops both paths. On the next launch, start the VPN and reconnect Tailscale explicitly. The node and saved permission are encrypted separately from the subscription using Android Keystore. Removing Pingrunner's device in the Tailscale admin console revokes the enrollment.

## Servers and routing

- **Favorites** starts with US and Hong Kong. Add regions or star individual servers in **All Servers**. Individual choices override a region. Double-rate and ambiguous entries stay out of Favorites.
- **Test favorites** works from either list. It sends an HTTPS request to `www.gstatic.com/generate_204` through each Favorite, two at a time, including entries hidden by a search. Only HTTP 204 counts. This measures response time in milliseconds, not download bandwidth, and uses subscription data. **Auto 5m** repeats while the app is visible with no dialog open, on unmetered networks only on Android. It backs off after failed rounds.
- The fastest responding eligible Favorite in each region appears first. Open the default server menu to follow a region’s winner, or choose a row to keep one server. **Regions** edits which countries appear in Favorites. Before testing, a saved default region uses its first eligible Favorite in subscription order. Separate regional rules still require a passing test. Neither switches countries. A failed server stays blocked for the rest of the session unless it passes a retest. Restarting clears test results.
- **Selective** sends unmatched public traffic direct. **Smart** follows the imported rule order after your own rules. **Global** uses the default server for covered public traffic, keeping explicit Direct and Block rules. It pauses other overrides. These modes do not expand which traffic the app receives.
- **Routes** accepts an executable name on desktop, an Android package name, an exact domain, a suffix or an IP network. Use the app name shown in Activity. If the OS cannot identify an app, a potentially matching app rule blocks rather than guessing. IP rules require a known address. Preview changes before applying. Changes affect new connections. Undo restores settings, not earlier prices or health results.

## Profile support and privacy

The importer accepts up to 2 MiB of supported Clash YAML with inline Trojan and AnyTLS servers, `select` and `url-test` groups and ordered domain, IP, `GEOIP,CN` and `MATCH` rules. Nested selectors use their first choice; provider Auto maps to Pingrunner's chosen default. Provider listeners, DNS settings and test URLs are not installed. Scripts, remote providers and unsupported formats are rejected. TLS uses system trust or a supplied SHA-256 certificate fingerprint. A bare `skip-cert-verify` cannot disable authentication. Refresh links must be HTTPS, without user information or redirects.

The profile and preferences are encrypted locally with a key held by Secret Service on Linux, Keychain on macOS or Android Keystore. Desktop warns when only session storage is available. Activity retains the last 32 decisions in memory. Smart rules that need an address can use the device resolver. The app does not provide a kill switch; stopping the Android VPN restores normal OS routing.

## Build locally

Use a clean checkout, GNU Make, Bash, Python 3.11+, Go with toolchain downloads enabled, `curl` and `sha256sum`. The native build uses Go 1.26.12, a pinned sing-box module and a digest-checked CN address list. Tests of the shared policy use Go 1.24.0. Versions and hashes are in [`tools/upstreams.lock`](tools/upstreams.lock). Build from the repository root on Linux. Packages go to `../pingrunner-builds/app-v3/`; build work stays under `~/.cache/pingrunner-build/` by default.

| Platform | Build | Run |
| --- | --- | --- |
| Linux | `make linux` | Extract `Pingrunner-Linux-v3.zip` and run `./pingrunner`. Secret Service enables persistence. Ayatana AppIndicator is optional. |
| macOS 13+ | `make mac-inputs` | Copy the contents of the cache's `mac-app` folder to an empty directory on a Mac with Command Line Tools. Run `bash build-mac.sh`. The universal Intel / Apple silicon app is ad-hoc signed, not notarized. |
| Android 10+ | `make android` | Install `Pingrunner-Android-v3.apk` on a test device. Supports arm64-v8a and x86_64. |

For Android set `ANDROID_HOME` to an SDK with platform 35 and build-tools 35.0.0, `ANDROID_NDK_HOME` to NDK 28.2.13676358 and `JAVA_HOME` to JDK 21. Install OpenSSL, zip and unzip. A new development signer is generated unless you supply a local test keystore and passphrase via `PINGRUNNER_TEST_STORE` and `PINGRUNNER_TEST_PASS`. Updates require the same signer. Do not use a production key.

The release includes the Pingrunner source, source archives and notices for the linked Go modules, the Go runtime source, and the exact CN list. `tools/build-engines.sh` stages the upstream module without changing the global module cache. It adds the local `pingrunner` module, copies the Android bindings and platform adapter into `experimental/`, and compiles with the tags shown in that script and the lock file. The dependency archive uses the Go file-proxy layout for linked modules. Other build tools and test-only dependencies may still require a download. Place the supplied list in the build cache as `cn-<GEO_COMMIT>.list` to use it instead of downloading it.

## Verify

- `make check` runs policy, importer, desktop, interface model and privacy checks. `make app-check` runs race-enabled native checks and real TLS relay traffic in a loopback-only Linux network namespace. It needs `ip`, a C compiler and unprivileged user namespaces. No subscription is needed.
- `make source` assembles an allowlisted source ZIP without Git history. Copy the Mac ZIP into the package directory if built separately. `make verify` checks packages and writes `SHA256SUMS`. From the output directory run `sha256sum -c SHA256SUMS` or `shasum -a 256 -c SHA256SUMS`.
- `make parity` compares the reference engines using locally supplied `MIHOMO` and `SING_BOX` binaries at the locked digests. `make mobile` then `make lab` builds the separate Android engineering harness. `make demo` creates a separate offline example for use without a profile.
- `make inspect` builds the read-only inventory tool. `make latency` builds an optional command-line tester for an existing Mihomo Unix socket. The native apps do not use either command.

Before contributing, set `git config --local core.hooksPath .githooks`, inspect outgoing files and run `python3 -B tools/check-public.py history`. Do not commit subscriptions, profiles, personal screenshots, keys, logs or build products. Review [third-party notices](THIRD_PARTY_NOTICES.md) before redistribution.
