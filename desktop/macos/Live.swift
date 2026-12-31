import AppKit
import Darwin
import Security
import WebKit

private typealias Object = [String: Any]
private let maxFile = 2 * 1024 * 1024
private let maxReply = 6 * 1024 * 1024
private let maxSnapshot = 5 * 1024 * 1024 - 128
private let operations: Set<String> = ["state", "preview", "apply", "cancel", "explain", "test", "auto", "appearance", "start", "stop", "refresh", "file", "link", "verge", "updateCheck", "updateDownload"]
private enum Failure: Error { case invalid, storage, restore, transport }

private func json(_ value: Any) throws -> String {
    let bytes = try JSONSerialization.data(withJSONObject: value, options: [.fragmentsAllowed, .withoutEscapingSlashes])
    return String(decoding: bytes, as: UTF8.self)
}

private func failure(_ message: String) -> String {
    // A string and an integer are always JSON-serializable.
    try! json(["version": 1, "error": message])
}

private func decode(_ bytes: Data) throws -> Object {
    guard let object = try JSONSerialization.jsonObject(with: bytes) as? Object,
          let version = object["version"] as? NSNumber,
          CFGetTypeID(version) != CFBooleanGetTypeID(), version == 1 else { throw Failure.invalid }
    return object
}

private func readRegular(_ url: URL, limit: Int) throws -> Data {
    let fd = open(url.path, O_RDONLY | O_CLOEXEC | O_NOFOLLOW | O_NONBLOCK)
    guard fd >= 0 else { throw Failure.invalid }
    let file = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
    defer { try? file.close() }
    var info = stat()
    guard fstat(fd, &info) == 0, (info.st_mode & S_IFMT) == S_IFREG,
          info.st_size > 0, info.st_size <= limit else { throw Failure.invalid }
    var bytes = Data()
    while let chunk = try file.read(upToCount: limit + 1 - bytes.count), !chunk.isEmpty {
        bytes.append(chunk)
        if bytes.count > limit { throw Failure.invalid }
    }
    guard !bytes.isEmpty else { throw Failure.invalid }
    return bytes
}

private func storageKey(existing: Bool) throws -> String {
    let identity: Object = [kSecClass as String: kSecClassGenericPassword,
                            kSecAttrService as String: "org.pingrunner.desktop.snapshot",
                            kSecAttrAccount as String: "desktop-v1"]
    var query = identity
    query[kSecReturnData as String] = true
    var result: CFTypeRef?
    let status = SecItemCopyMatching(query as CFDictionary, &result)
    if status == errSecSuccess, let bytes = result as? Data, bytes.count == 32 {
        return bytes.base64EncodedString()
    }
    guard !existing, status == errSecItemNotFound else { throw Failure.storage }
    var bytes = Data(count: 32)
    let generated = bytes.withUnsafeMutableBytes { buffer in
        SecRandomCopyBytes(kSecRandomDefault, buffer.count, buffer.baseAddress!)
    }
    guard generated == errSecSuccess else { throw Failure.storage }
    var item = identity
    item[kSecValueData as String] = bytes
    item[kSecAttrAccessible as String] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
    guard SecItemAdd(item as CFDictionary, nil) == errSecSuccess else { throw Failure.storage }
    return bytes.base64EncodedString()
}

private final class Snapshot {
    let url: URL
    private let lock: Int32

    init() throws {
        let manager = FileManager.default
        let root = try manager.url(for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true)
        let directory = root.appendingPathComponent("org.pingrunner.desktop", isDirectory: true)
        try manager.createDirectory(at: directory, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        url = directory.appendingPathComponent("snapshot.v1")
        lock = open(directory.path, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
        guard lock >= 0, flock(lock, LOCK_EX | LOCK_NB) == 0, fchmod(lock, 0o700) == 0 else {
            throw Failure.storage
        }
    }

    deinit { if lock >= 0 { close(lock) } }

    func load() throws -> String? {
        var info = stat()
        if lstat(url.path, &info) != 0 {
            guard errno == ENOENT else { throw Failure.storage }
            return nil
        }
        guard let data = try? readRegular(url, limit: maxSnapshot),
              let value = String(data: data, encoding: .ascii), Data(base64Encoded: value) != nil else {
            throw Failure.restore
        }
        return value
    }

    func write(_ value: Any) throws {
        guard let text = value as? String, !text.isEmpty, text.utf8.count <= maxSnapshot,
              Data(base64Encoded: text) != nil else { throw Failure.storage }
        let temp = url.deletingLastPathComponent().appendingPathComponent(UUID().uuidString)
        let fd = open(temp.path, O_WRONLY | O_CREAT | O_EXCL | O_CLOEXEC, 0o600)
        guard fd >= 0 else { throw Failure.storage }
        let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        defer { try? handle.close(); unlink(temp.path) }
        try handle.write(contentsOf: Data(text.utf8))
        try handle.synchronize()
        guard rename(temp.path, url.path) == 0 else { throw Failure.storage }
    }
}

private final class Child {
    private let task = Process()
    private let input = Pipe()
    private let output = Pipe()

    init() throws {
        guard let executable = Bundle.main.executableURL else { throw Failure.transport }
        task.executableURL = executable.deletingLastPathComponent().appendingPathComponent("pingrunner-core")
        task.standardInput = input
        task.standardOutput = output
        task.standardError = FileHandle.nullDevice
        try task.run()
    }

    func stop() {
        try? input.fileHandleForWriting.close()
        try? output.fileHandleForReading.close()
        task.waitUntilExit()
    }

    func exchange(_ object: Object) throws -> Object {
        var bytes = try JSONSerialization.data(withJSONObject: object, options: .withoutEscapingSlashes)
        bytes.append(10)
        try input.fileHandleForWriting.write(contentsOf: bytes)
        // Exactly one request outstanding: there is never a second reply to buffer.
        var line = Data()
        while let part = try output.fileHandleForReading.read(upToCount: 65536), !part.isEmpty {
            guard line.count + part.count <= maxReply + 1 else { throw Failure.transport }
            line.append(part)
            if let end = part.firstIndex(of: 10) {
                guard end == part.index(before: part.endIndex) else { throw Failure.transport }
                return try decode(line)
            }
        }
        throw Failure.transport
    }
}

private enum Selection { case cancelled, confirmed, file(URL), link(String) }

// All child I/O, vault access and profile reads run on the same serial queue.
private final class Session {
    private var child: Child?
    private var snapshot: Snapshot?
    private var saveFailed = false
    private var updateOffer: Object?

    func open() -> String? {
        do {
            let core = try Child()
            child = core
            do {
                let store = try Snapshot()
                let saved = try store.load()
                let key = try storageKey(existing: saved != nil)
                let unlocked = try core.exchange(["version": 1, "op": "unlock", "payload": key])
                guard (unlocked["error"] as? String ?? "").isEmpty else { throw Failure.storage }
                if let saved = saved {
                    let restored = try core.exchange(["version": 1, "op": "restore", "payload": saved])
                    guard (restored["error"] as? String ?? "").isEmpty else { throw Failure.restore }
                }
                snapshot = store
                return nil
            } catch {
                // A partially unlocked child must not advertise persistent storage.
                close()
                child = try Child()
                if case Failure.restore = error {
                    return "The saved profile could not be restored. It was left untouched. This session will not be saved."
                }
                return "Secure storage is unavailable. Changes will last only until you quit. Existing data will not be overwritten."
            }
        } catch {
            return "Could not start the bundled Pingrunner core."
        }
    }

    func close() {
        child?.stop()
        child = nil
        snapshot = nil
    }

    private func updateProcess(_ args: [String]) throws -> (Process, FileHandle) {
        guard let executable = Bundle.main.executableURL else { throw Failure.transport }
        let proc = Process()
        let pipe = Pipe()
        proc.executableURL = executable.deletingLastPathComponent().appendingPathComponent("pingrunner-core")
        proc.arguments = args
        proc.standardInput = FileHandle.nullDevice
        proc.standardOutput = pipe
        proc.standardError = FileHandle.nullDevice
        try proc.run()
        return (proc, pipe.fileHandleForReading)
    }

    private func updateCommand(_ args: [String], progress: (String) -> Void) throws -> Object {
        let (proc, pipe) = try updateProcess(args)
        var data = Data()
        while let part = try pipe.read(upToCount: 65536), !part.isEmpty {
            data.append(part)
            while let end = data.firstIndex(of: 10) {
                let line = data[..<end]
                guard line.count <= 65536, let result = try JSONSerialization.jsonObject(with: line) as? Object else {
                    throw Failure.transport
                }
                if result["progress"] == nil {
                    proc.waitUntilExit()
                    return result
                }
                progress(String(decoding: line, as: UTF8.self))
                data.removeSubrange(...end)
            }
            guard data.count <= 65536 else { throw Failure.transport }
        }
        throw Failure.transport
    }

    private func update(_ op: String, confirm: (String) -> Bool, progress: (String) -> Void, quit: () -> Void) -> String {
        do {
            if op == "updateCheck" {
                let offer = try updateCommand(["--update-check"], progress: progress)
                if let error = offer["error"] as? String { return failure(error) }
                updateOffer = (offer["available"] as? Bool == true) ? offer : nil
                return try json(["version": 1, "update": offer])
            }
            guard let offer = updateOffer, let tag = offer["tag"] as? String, let digest = offer["digest"] as? String else {
                return failure("Check for updates first.")
            }
            guard let core = child, let state = try core.exchange(["version": 1, "op": "state"])["state"] as? Object,
                  state["running"] as? Bool == false, !saveFailed else {
                return failure("Stop Pingrunner and make sure settings are saved before updating.")
            }
            guard confirm(tag) else { return failure("Update cancelled.") }
            let manager = FileManager.default
            let cache = try manager.url(for: .cachesDirectory, in: .userDomainMask, appropriateFor: nil, create: true)
            let dir = cache.appendingPathComponent("org.pingrunner.update/" + UUID().uuidString, isDirectory: true)
            try manager.createDirectory(at: dir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
            let downloaded = try updateCommand(["--update-download", tag, digest, dir.path], progress: progress)
            if let error = downloaded["error"] as? String { return failure(error) }
            guard let archive = downloaded["path"] as? String else { throw Failure.transport }
            let (helper, pipe) = try updateProcess(["--update-install", archive, digest, Bundle.main.bundleURL.path, String(ProcessInfo.processInfo.processIdentifier)])
            var line = Data()
            while let byte = try pipe.read(upToCount: 1), !byte.isEmpty, byte.first != 10 {
                guard line.count < 65536 else { throw Failure.transport }
                line.append(byte)
            }
            guard let result = try JSONSerialization.jsonObject(with: line) as? Object, result["ready"] as? Bool == true else {
                helper.waitUntilExit()
                return failure("Cannot stage replacement in this location. Verified archive saved in: " + dir.path)
            }
            // The helper waits for the current process to exit before swapping bundles.
            quit()
            return try json(["version": 1, "update": ["ready": true]])
        } catch {
            return failure("Could not verify or stage the update. The existing app is unchanged.")
        }
    }

    func respond(_ raw: String, prompt: (String) -> Selection, warn: (String) -> Void,
                 confirmUpdate: (String) -> Bool, progress: (String) -> Void, quitForUpdate: () -> Void) -> String {
        guard raw.utf8.count <= 16384, let body = try? decode(Data(raw.utf8)),
              let op = body["op"] as? String, operations.contains(op) else {
            return failure("Invalid Pingrunner request.")
        }
        if op == "updateCheck" || op == "updateDownload" { return update(op, confirm: confirmUpdate, progress: progress, quit: quitForUpdate) }
        guard let core = child else { return failure("The Pingrunner core is unavailable. Quit and reopen Pingrunner.") }
        var message = body.filter { ["version", "op", "revision", "edit", "flow", "id"].contains($0.key) }
        if ["file", "link", "verge"].contains(op) {
            switch prompt(op) {
            case .cancelled: return failure("Import cancelled.")
            case .confirmed: break
            case .file(let url):
                guard let bytes = try? readRegular(url, limit: maxFile) else {
                    return failure("Choose a readable local profile file up to 2 MiB.")
                }
                message["payload"] = bytes.base64EncodedString()
            case .link(let text):
                guard text.utf8.count <= 4096, text.rangeOfCharacter(from: .whitespacesAndNewlines.union(.controlCharacters)) == nil,
                      let parts = URLComponents(string: text), parts.scheme?.lowercased() == "https",
                      let host = parts.host, !host.isEmpty, parts.user == nil, parts.password == nil else {
                    return failure("Enter an HTTPS subscription link up to 4096 bytes.")
                }
                message["payload"] = text
            }
        }
        do {
            var reply = try core.exchange(message)
            if let save = reply.removeValue(forKey: "save"), let store = snapshot {
                do {
                    try store.write(save)
                    saveFailed = false
                } catch {
                    saveFailed = true
                    warn("Changes are active but could not be saved. Check your storage before quitting.")
                }
            }
            if saveFailed, var state = reply["state"] as? Object {
                state["persistent"] = false
                reply["state"] = state
            }
            return try json(reply)
        } catch {
            close()
            return failure("The Pingrunner core stopped responding. Quit and reopen Pingrunner.")
        }
    }
}

private final class Desktop: NSObject, NSApplicationDelegate, NSWindowDelegate, WKNavigationDelegate, WKScriptMessageHandler {
    private let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 548, height: 722), styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
    private let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
    private let file = Bundle.main.url(forResource: "Pingrunner", withExtension: "html")!
    private let worker = DispatchQueue(label: "org.pingrunner.desktop.core")
    private let session = Session()
    private var web: WKWebView!
    private var loaded = false
    private var quitting = false

    func applicationDidFinishLaunching(_ notification: Notification) {
        signal(SIGPIPE, SIG_IGN)
        window.title = "Pingrunner"
        window.appearance = NSAppearance(named: .darkAqua)
        window.backgroundColor = NSColor(white: 0.07, alpha: 1)
        window.isReleasedWhenClosed = false
        window.delegate = self
        window.center()
        let bar = NSMenu()
        let appMenu = NSMenu()
        let show = appMenu.addItem(withTitle: "Show / hide Pingrunner", action: #selector(toggle), keyEquivalent: "")
        show.target = self
        appMenu.addItem(withTitle: "Quit Pingrunner", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        let appItem = NSMenuItem()
        appItem.submenu = appMenu
        bar.addItem(appItem)
        let edit = NSMenu(title: "Edit")
        edit.addItem(withTitle: "Paste", action: #selector(NSText.paste(_:)), keyEquivalent: "v")
        edit.addItem(withTitle: "Select All", action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")
        let editItem = NSMenuItem()
        editItem.submenu = edit
        bar.addItem(editItem)
        NSApp.mainMenu = bar
        item.button?.title = "≫ PR"
        item.menu = appMenu.copy() as? NSMenu
        toggle()
        // The bundled page's hash-only CSP also restricts inline code and child frames.
        let rules = #"[{"trigger":{"url-filter":".*","resource-type":["script","style-sheet","media","raw","svg-document","popup"]},"action":{"type":"block"}},{"trigger":{"url-filter":"^https?:"},"action":{"type":"block"}}]"#
        WKContentRuleListStore.default().compileContentRuleList(forIdentifier: "PingrunnerLocal", encodedContentRuleList: rules) { [weak self] list, _ in
            guard let self = self, !self.quitting else { return }
            guard let list = list else {
                self.notice("The local web security rules could not be loaded.")
                NSApp.terminate(nil)
                return
            }
            let config = WKWebViewConfiguration()
            config.websiteDataStore = .nonPersistent()
            config.preferences.javaScriptCanOpenWindowsAutomatically = false
            config.userContentController.add(list)
            config.userContentController.add(self, name: "pingrunner")
            self.web = WKWebView(frame: .zero, configuration: config)
            self.web.underPageBackgroundColor = self.window.backgroundColor
            self.web.navigationDelegate = self
            self.window.contentView = self.web
            self.worker.async { [session = self.session] in
                let warning = session.open()
                DispatchQueue.main.async {
                    guard !self.quitting else { return }
                    self.web.loadFileURL(self.file, allowingReadAccessTo: self.file)
                    if let warning = warning { self.notice(warning) }
                }
            }
        }
    }

    @objc private func toggle() {
        if window.isVisible && !window.isMiniaturized { window.orderOut(nil) }
        else { showWindow() }
    }

    private func showWindow() {
        if window.isMiniaturized { window.deminiaturize(nil) }
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        showWindow()
        return true
    }

    func windowShouldClose(_ sender: NSWindow) -> Bool {
        sender.orderOut(nil)
        return false
    }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        if !quitting {
            quitting = true
            if NSApp.modalWindow != nil { NSApp.abortModal() }
            window.orderOut(nil)
            worker.async { [session] in
                session.close()
                DispatchQueue.main.async { NSApp.reply(toApplicationShouldTerminate: true) }
            }
        }
        return .terminateLater
    }

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        guard !loaded, action.targetFrame?.isMainFrame == true, action.request.url == file else {
            decisionHandler(.cancel)
            return
        }
        loaded = true
        decisionHandler(.allow)
    }

    private func notice(_ text: String) {
        guard !quitting else { return }
        let alert = NSAlert()
        alert.messageText = "Pingrunner"
        alert.informativeText = text
        alert.runModal()
    }

    private func prompt(_ op: String) -> Selection {
        guard !quitting else { return .cancelled }
        if op == "file" {
            let panel = NSOpenPanel()
            panel.title = "Import local profile"
            panel.canChooseDirectories = false
            panel.allowsMultipleSelection = false
            guard panel.runModal() == .OK, let url = panel.url, url.isFileURL else { return .cancelled }
            return .file(url)
        }
        let alert = NSAlert()
        let field = NSSecureTextField(frame: NSRect(x: 0, y: 0, width: 340, height: 24))
        if op == "link" {
            alert.messageText = "Import HTTPS subscription"
            field.placeholderString = "HTTPS subscription link"
            alert.accessoryView = field
            alert.window.initialFirstResponder = field
        } else {
            alert.messageText = "Import the selected Clash Verge profile?"
            alert.informativeText = "Pingrunner will copy the selected profile and its refresh credential, if available. Clash Verge will not be changed."
        }
        alert.addButton(withTitle: "Import")
        alert.addButton(withTitle: "Cancel").keyEquivalent = "\u{1b}"
        guard alert.runModal() == .alertFirstButtonReturn else { return .cancelled }
        return op == "link" ? .link(field.stringValue) : .confirmed
    }

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
        guard !quitting, message.name == "pingrunner", message.frameInfo.isMainFrame,
              message.webView === web, web.url == file else { return }
        let raw = message.body as? String ?? ""
        worker.async { [session] in
            let response = session.respond(raw, prompt: { op in
                DispatchQueue.main.sync { self.prompt(op) }
            }, warn: { text in
                DispatchQueue.main.async { self.notice(text) }
            }, confirmUpdate: { tag in
                DispatchQueue.main.sync {
                    guard !self.quitting else { return false }
                    let alert = NSAlert()
                    alert.messageText = "Install Pingrunner " + tag + "?"
                    alert.informativeText = "The app will verify the release, then close and reopen. The previous app is backed up and your encrypted profile is retained."
                    alert.addButton(withTitle: "Install")
                    alert.addButton(withTitle: "Cancel").keyEquivalent = "\u{1b}"
                    return alert.runModal() == .alertFirstButtonReturn
                }
            }, progress: self.deliver, quitForUpdate: {
                DispatchQueue.main.async { NSApp.terminate(nil) }
            })
            self.deliver(response)
        }
    }

    private func deliver(_ response: String) {
        let literal = try! json(response).replacingOccurrences(of: "\u{2028}", with: "\\u2028").replacingOccurrences(of: "\u{2029}", with: "\\u2029")
        DispatchQueue.main.async {
            guard !self.quitting, self.web.url == self.file else { return }
            self.web.evaluateJavaScript("window.pingrunnerReply(\(literal));", completionHandler: nil)
        }
    }
}

let app = NSApplication.shared
private let desktop = Desktop()
app.delegate = desktop
app.setActivationPolicy(.regular)
app.run()
