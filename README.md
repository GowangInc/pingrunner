# Pingrunner · VPN & Route Control

This build is an offline routing demo, a local profile inspector and a separate networking lab. **It does not replace a VPN client.** Keep your existing proxy and Tailscale running. No account, home gateway or private configuration is required to build or try the demo.

## Try the demo

Open `Pingrunner-v1.html` directly in a modern browser. It contains the complete interface and a Go WebAssembly route planner. No server or extension is required. The layout button on a desktop switches to the phone example and restarts the demo. Measurements, servers, app names and connection state are examples. Reloading resets changes.

- **Linux:** extract `Pingrunner-Linux-v1.zip` and run `./pingrunner` in the extracted directory. Requires system Python 3 with PyGObject, GTK 3 and WebKitGTK 4.1. Ayatana AppIndicator is optional.
- **macOS:** `Pingrunner-macOS-v1.zip` contains a universal Intel / Apple silicon app for macOS 13 or later. It is ad-hoc signed for local testing, not notarized. If macOS blocks it, use the HTML file rather than disabling Gatekeeper.
- **Android:** `Pingrunner-Android-demo-v1.apk` is a test-signed Android 10+ app. It uses the system WebView and requests no permissions, including internet and VPN access. The separate Lab APK is not needed for the demo.

In **Servers**, browse All Servers or change the regions included in Favorites. Stars override a region. Double-rate servers remain visible but cannot be starred. Pinning from All Servers is an explicit choice independent of Favorites. In **Settings → Try a failure**, double Seattle’s rate, then check which routes are blocked and which can still use another favorite.

In **Routes**, add an application, exact domain, domain suffix or network. Preview before applying. In **Activity → Test route**, enter an app and a destination to see which rule wins. The test never looks up the name. Selective sends unmatched public traffic direct; Smart follows the sample provider order; Global uses the selected server for covered public traffic, retaining bypasses and blocks. Private destinations take precedence in each mode. Proxy coverage cannot control an app that ignores the proxy. The power button pauses subscription paths without turning off simulated private access.

## Build locally

Use GNU Make, Go 1.24.0 and Python 3.11+. The policy parser dependency is recorded in `go.sum`. Build outside the source tree (default `../pingrunner-builds`, temporary work under `~/.cache/pingrunner-build`). Run `make check linux source` from this directory. `make verify` inspects the named outputs and writes `SHA256SUMS`. Verify from the output directory with `sha256sum -c SHA256SUMS` on Linux or `shasum -a 256 -c SHA256SUMS` on macOS.

- `make android`: set `ANDROID_HOME` to an SDK with platform 35 and build-tools 35.0.0, and `JAVA_HOME` to JDK 21. Requires Bash, OpenSSL, zip and unzip on Linux. A new test signer is generated outside the source tree unless a local `PINGRUNNER_TEST_STORE` and `PINGRUNNER_TEST_PASS` are provided through the environment. Never use a production key. Android requires a matching signer to update an installation.
- `make mac-inputs`: copy only the contents of the cache’s `mac-inputs` directory to an empty directory on a Mac with Command Line Tools. Run `bash build-mac.sh` there. Copy the resulting ZIP to the output directory before verification.
- `make inspect`: build the read-only native inspector. Run `~/.cache/pingrunner-build/inspect --verge` for the selected Linux Clash Verge profile, or pipe a local YAML file to the inspector. Output is aggregate inventory only. The inspector does not run scripts, fetch a link, query servers, modify the original or authorize a migration. Keep the input file in private storage outside this project. A recognized profile may still require unsupported rules or unverifiable TLS identities.
- `make parity`: Linux x86-64 with user/network namespaces, `ip`, and locally obtained `MIHOMO` and `SING_BOX` executables at the exact SHA-256 digests in `tools/upstreams.lock`. Set their absolute paths as Make variables if needed. The tests start in a network namespace with only loopback. They send TCP and UDP payloads through real Trojan and AnyTLS listeners, check independent destinations and observe DNS. They exercise the fixture policy, not a complete provider translation. A certificate hash and a public-key hash are different; the test generates the appropriate pin for each client. Never translate a provider leaf pin into a public-key pin by copying its bytes.
- `make mobile` then `make lab`: in addition to the Android demo tools, set `ANDROID_NDK_HOME` to the locked NDK. Go 1.26.12, the locked SagerNet gomobile tools and signed Go module downloads or an already populated cache are required. The build uses one native library per ABI (arm64-v8a and x86_64). The engineering APK stays in `~/.cache/pingrunner-build/private/`, outside the demo and source packages. See [the device test boundary](checks/phone.md) before using it.

## Before sharing

In a new dedicated Git repository run `git config --local core.hooksPath .githooks` and verify the two hooks are executable. Run `make check`, `python3 -B tools/check-public.py history` and `make verify` and manually review all outgoing changes. The local guard is a second line of defense, not proof that arbitrary content is safe. Never add a real profile, link, account, peer inventory, signing material, local build cache, capture or log. The source ZIP is assembled from an explicit allowlist and contains no Git history. Keep experiment builds private; review [third-party notices](THIRD_PARTY_NOTICES.md) and choose a compatible project license before distributing anything.
