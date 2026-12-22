// Prints the window number and size (points) of an app's frontmost normal
// window, for `screencapture -l`: winid <pid>.
import CoreGraphics
import Foundation

let pid = Int(CommandLine.arguments[1]) ?? -1
let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] ?? []
for w in list where (w[kCGWindowOwnerPID as String] as? Int) == pid && (w[kCGWindowLayer as String] as? Int) == 0 {
    let b = w[kCGWindowBounds as String] as? [String: Any] ?? [:]
    print(w[kCGWindowNumber as String] ?? 0, b["Width"] ?? 0, b["Height"] ?? 0)
    exit(0)
}
exit(1)
