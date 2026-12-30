# Pingrunner · VPN & Route Control

Choose a server for an app or website, compare regional Favorites and preview which connections would change. **The desktop and Android demos run offline** with fictional data. Keep your existing VPN and Tailscale running. Real latency checks use a separate, opt-in desktop command.

<p align="center">
  <img src="ui/screenshots/desktop-v1.png" width="58%" alt="Desktop demo: latency winners for Hong Kong and the United States, with a separate pinned server">
  <img src="ui/screenshots/android-v1.png" width="38%" alt="Android demo: per-app routes for ChatGPT, YouTube, WeChat and Plex">
</p>

## Try the demo

Run `make demo` from the repository root, then open `../pingrunner-builds/Pingrunner-v1.html` directly in a modern browser. It contains the complete interface and a Go WebAssembly route planner. No server, subscription or extension is required. The layout button on a desktop switches to the phone example and restarts the demo. Reloading resets changes.

- **Linux:** extract `Pingrunner-Linux-v1.zip` and run `./pingrunner` in the extracted directory. Requires system Python 3 with PyGObject, GTK 3 and WebKitGTK 4.1. Ayatana AppIndicator is optional.
- **macOS:** `Pingrunner-macOS-v1.zip` contains a universal Intel / Apple silicon app for macOS 13 or later. It is ad-hoc signed for local testing, not notarized. If macOS blocks it, use the HTML file rather than disabling Gatekeeper.
- **Android:** `Pingrunner-Android-demo-v1.apk` is a test-signed Android 10+ app. It uses the system WebView and requests no permissions, including internet and VPN access. The separate Lab APK is not needed for the demo.

In **Servers → Favorites**, choose **Test all** to refresh sample response times in milliseconds, including favorites hidden by a search. **Auto 30s** repeats the sample while the demo is visible, waiting for open dialogs and text entry to finish. Both controls are simulations. The lowest-latency eligible server in each region appears first, followed by the remaining favorites. Select a region as the default to follow its winner, or pin a server to keep it fixed.

Change the included regions or star individual servers in **All Servers**. Stars override a region. Double-rate servers remain visible but cannot be starred. Pinning from All Servers is independent of Favorites. In **Settings → Try a failure**, double Seattle’s rate, then check which routes are blocked and which can still use another favorite.

In **Routes**, add an application, exact domain, domain suffix or network. Preview before applying. In **Activity → Test route**, enter an app and a destination to see which rule wins. The test never looks up the name. Selective sends unmatched public traffic direct; Smart follows the sample provider order; Global uses the selected server for covered public traffic, retaining bypasses and blocks. Private destinations take precedence in each mode. Proxy coverage cannot control an app that ignores the proxy. The power button pauses subscription paths without turning off simulated private access.

## Test real Favorites on desktop

`make latency` builds a separate local tool. It uses the selected Clash Verge profile to identify Favorites and asks your running Mihomo client to measure them. It cannot import or activate a subscription. The demo never calls it.

```sh
make latency
tester="$HOME/.cache/pingrunner-build/latency"
"$tester" --list                 # offline: eligible IDs, regions, rates and protocols
"$tester" --run --names          # one live check; show server names in this terminal
"$tester" --run --watch          # repeat about every five minutes; Ctrl+C stops it
```

The default regions are US and HK. Use `--regions US,HK,JP` to add Japan or `--stars +ID,-ID` with the eight-character IDs from `--list` to include or exclude individual servers. These choices are separate from the fictional demo. Names stay hidden unless you add `--names`. Keep that output private.

The Linux default is the current user's Clash Verge service socket. For other installations, including macOS, pass `--socket` with an absolute path to an owner-only Mihomo Unix socket and `--dir` if the Verge data directory differs. The tool reports the engine’s mixed port. It never tries a different controller, edits configuration or changes a selector. A changed inventory stops the run.

Each check asks Mihomo for an HTTPS response from `www.gstatic.com/generate_204` through each favorite, at most two at once. This uses subscription traffic and updates Mihomo's health history. Only fresh responses matching HTTP 204 count. Each region’s fastest responding member of provider Auto appears first. Manual-only and failed servers stay in the list. This measures latency, not download bandwidth or the proxy server's identity. **Watch** is off by default and backs off if every check fails.

## Build locally

Use GNU Make, Go 1.24.0 and Python 3.11+. The policy parser dependency is recorded in `go.sum`. Build outside the source tree (default `../pingrunner-builds`, temporary work under `~/.cache/pingrunner-build`). Run `make check linux source` from this directory. `make verify` inspects the named outputs and writes `SHA256SUMS`. Verify from the output directory with `sha256sum -c SHA256SUMS` on Linux or `shasum -a 256 -c SHA256SUMS` on macOS.

- `make android`: set `ANDROID_HOME` to an SDK with platform 35 and build-tools 35.0.0, and `JAVA_HOME` to JDK 21. Requires Bash, OpenSSL, zip and unzip on Linux. A new test signer is generated outside the source tree unless a local `PINGRUNNER_TEST_STORE` and `PINGRUNNER_TEST_PASS` are provided through the environment. Never use a production key. Android requires a matching signer to update an installation.
- `make mac-inputs`: copy only the contents of the cache’s `mac-inputs` directory to an empty directory on a Mac with Command Line Tools. Run `bash build-mac.sh` there. Copy the resulting ZIP to the output directory before verification.
- `make inspect`: build the read-only native inspector. Run `~/.cache/pingrunner-build/inspect --verge` for the selected Linux Clash Verge profile, or pipe a local YAML file to the inspector. Output is aggregate inventory only. The inspector does not run scripts, fetch a link, query servers, modify the original or authorize a migration. Keep the input file in private storage outside this project. A recognized profile may still require unsupported rules or unverifiable TLS identities.
- `make parity`: Linux x86-64 with user/network namespaces, `ip`, and locally obtained `MIHOMO` and `SING_BOX` executables at the exact SHA-256 digests in `tools/upstreams.lock`. Set their absolute paths as Make variables if needed. The tests start in a network namespace with only loopback. They send TCP and UDP payloads through real Trojan and AnyTLS listeners, check independent destinations and observe DNS. They exercise the fixture policy, not a complete provider translation. A certificate hash and a public-key hash are different; the test generates the appropriate pin for each client. Never translate a provider leaf pin into a public-key pin by copying its bytes.
- `make mobile` then `make lab`: in addition to the Android demo tools, set `ANDROID_NDK_HOME` to the locked NDK. Go 1.26.12, the locked SagerNet gomobile tools and signed Go module downloads or an already populated cache are required. The build uses one native library per ABI (arm64-v8a and x86_64). The engineering APK stays in `~/.cache/pingrunner-build/private/`, outside the demo and source packages. See [the device test boundary](checks/phone.md) before using it.

## Before sharing

In a new dedicated Git repository run `git config --local core.hooksPath .githooks` and verify the two hooks are executable. Run `make check`, `python3 -B tools/check-public.py history` and `make verify` and manually review all outgoing changes. The local guard is a second line of defense, not proof that arbitrary content is safe. Never add a real profile, link, account, peer inventory, signing material, local build cache, private capture or log. Screenshots must show only the offline demo. The source ZIP is assembled from an explicit allowlist and contains no Git history. Keep experiment builds private; review [third-party notices](THIRD_PARTY_NOTICES.md) and choose a compatible project license before distributing anything.
