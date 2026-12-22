#if os(macOS)
import SwiftUI
import AppKit

/// Keeps the main window's size and place across launches and updates.
/// SwiftUI saves them under a name made from the view's type, which every
/// build changes, so each update forgot them; this names the window itself.
/// A second window opens where macOS puts it.
struct RemembersFrame: NSViewRepresentable {
    static let name = "Correspondent"

    func makeNSView(context: Context) -> NSView { Tracker() }
    func updateNSView(_ view: NSView, context: Context) {}

    private final class Tracker: NSView {
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            guard let window else { return }
            // After SwiftUI has set up the window: naming it moves it to the
            // frame saved under the name, and AppKit then saves each move and
            // resize. It fails, harmlessly, when another window has the name.
            DispatchQueue.main.async {
                #if DEBUG
                // Screenshots: a fixed size (CORR_WINDOW=1440x900), and the
                // reader's saved frame left alone.
                if let size = ProcessInfo.processInfo.environment["CORR_WINDOW"]?.split(separator: "x").compactMap({ Double($0) }), size.count == 2 {
                    window.setContentSize(NSSize(width: size[0], height: size[1]))
                    window.center()
                    return
                }
                #endif
                guard window.frameAutosaveName != RemembersFrame.name else { return }
                if window.setFrameAutosaveName(RemembersFrame.name) {
                    window.setFrameUsingName(RemembersFrame.name)
                }
            }
        }
    }
}
#endif
