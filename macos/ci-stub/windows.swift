// The windows on the screen, for screenshots.sh: number, owner, title, width, height and layer
import AppKit
import CoreGraphics

let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly], kCGNullWindowID) as? [[String: Any]] ?? []
for w in list {
    let bounds = w[kCGWindowBounds as String] as? [String: Any] ?? [:]
    print("\(w[kCGWindowNumber as String] ?? 0)\t\(w[kCGWindowOwnerName as String] ?? "")\t\(w[kCGWindowName as String] ?? "")\t\(bounds["Width"] ?? 0)\t\(bounds["Height"] ?? 0)\t\(w[kCGWindowLayer as String] ?? 0)")
}
