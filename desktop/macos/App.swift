import AppKit
import WebKit

final class Preview: NSObject, NSApplicationDelegate, WKNavigationDelegate, NSWindowDelegate {
    private let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 548, height: 722), styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
    private let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
    private let file = Bundle.main.url(forResource: "Pingrunner", withExtension: "html")!

    func applicationDidFinishLaunching(_ notification: Notification) {
        let settings = WKWebViewConfiguration()
        settings.websiteDataStore = .nonPersistent()
        settings.preferences.javaScriptCanOpenWindowsAutomatically = false
        let web = WKWebView(frame: .zero, configuration: settings)
        web.navigationDelegate = self
        window.contentView = web
        window.title = "Pingrunner · Offline Demo"
        window.isReleasedWhenClosed = false
        window.delegate = self
        window.center()
        let menu = NSMenu()
        let showItem = menu.addItem(withTitle: "Show / hide Pingrunner", action: #selector(toggle), keyEquivalent: "")
        showItem.target = self
        menu.addItem(withTitle: "Quit demo", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        item.button?.title = "≫ PR"
        item.menu = menu
        web.loadFileURL(file, allowingReadAccessTo: file)
        toggle()
    }

    @objc private func toggle() {
        if window.isVisible && !window.isMiniaturized {
            window.orderOut(nil)
        } else {
            window.makeKeyAndOrderFront(nil)
            NSApp.activate(ignoringOtherApps: true)
        }
    }

    func windowShouldClose(_ sender: NSWindow) -> Bool {
        sender.orderOut(nil)
        return false
    }

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        guard let url = action.request.url, action.targetFrame?.isMainFrame == true,
              url.isFileURL, url.standardizedFileURL.path == file.standardizedFileURL.path,
              url.query == nil, [nil, "desktop", "phone"].contains(url.fragment) else {
            decisionHandler(.cancel)
            return
        }
        decisionHandler(.allow)
    }
}

let app = NSApplication.shared
let delegate = Preview()
app.delegate = delegate
app.setActivationPolicy(.regular)
app.run()
