import AppKit

// Keep the private loopback server with its application. Clicking the Dock icon
// reopens the same authorized library after its browser tab has been closed.
final class LibraryApp: NSObject, NSApplicationDelegate {
    private var server: Process?
    private var address: URL?
    private var quitting = false

    func applicationDidFinishLaunching(_ notification: Notification) {
        let menu = NSMenu()
        let root = menu.addItem(withTitle: "vbear", action: nil, keyEquivalent: "")
        root.submenu = NSMenu()
        let open = root.submenu!.addItem(withTitle: "Open Harness Editor", action: #selector(reopen), keyEquivalent: "o")
        open.target = self
        root.submenu!.addItem(.separator())
        root.submenu!.addItem(withTitle: "Quit vbear", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        NSApp.mainMenu = menu

        let executable = Bundle.main.bundleURL.appendingPathComponent("Contents/MacOS/vbear")
        let process = Process()
        process.executableURL = executable
        process.arguments = ["harness", "ui", "--no-open"]
        let output = Pipe()
        process.standardOutput = output
        process.terminationHandler = { [weak self] _ in
            DispatchQueue.main.async {
                guard let self = self, !self.quitting else { return }
                self.fail("The local server stopped. Reopen vbear to restart it.")
            }
        }
        do {
            try process.run()
            server = process
        } catch {
            fail(error.localizedDescription)
            return
        }
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            var line = Data()
            while !line.contains(10) && line.count < 4096 {
                let chunk = output.fileHandleForReading.availableData
                if chunk.isEmpty { break }
                line.append(chunk)
            }
            let text = String(decoding: line, as: UTF8.self)
            guard let last = text.split(whereSeparator: { $0.isWhitespace }).last,
                  let url = URL(string: String(last)), url.scheme == "http",
                  url.host == "127.0.0.1", url.port != nil, url.path == "/open" else {
                DispatchQueue.main.async { self?.fail("The local server could not open the harness editor.") }
                return
            }
            DispatchQueue.main.async { self?.address = url; self?.reopen() }
        }
    }

    @objc private func reopen() {
        guard let address = address else { return }
        let workspace = NSWorkspace.shared
        if let chrome = workspace.urlForApplication(withBundleIdentifier: "com.google.Chrome") {
            workspace.open([address], withApplicationAt: chrome, configuration: NSWorkspace.OpenConfiguration()) { _, error in
                if error != nil { workspace.open(address) }
            }
        } else {
            workspace.open(address)
        }
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        reopen()
        return true
    }

    private func fail(_ message: String) {
        guard !quitting else { return }
        quitting = true
        let alert = NSAlert()
        alert.messageText = "Couldn’t open vbear"
        alert.informativeText = message
        alert.runModal()
        NSApp.terminate(nil)
    }

    func applicationWillTerminate(_ notification: Notification) {
        quitting = true
        if let server = server, server.isRunning { server.terminate() }
    }
}

let application = NSApplication.shared
let delegate = LibraryApp()
application.setActivationPolicy(.regular)
application.delegate = delegate
application.run()
