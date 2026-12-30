// Posts real mouse events to the trial app and prints where its window is.
import Cocoa

func bounds() -> CGRect {
    let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly], kCGNullWindowID) as! [[String: Any]]
    for w in list where (w[kCGWindowOwnerName as String] as? String) == "CullSnap" {
        let b = CGRect(dictionaryRepresentation: w[kCGWindowBounds as String] as! CFDictionary)!
        if b.height > 200 { return b }
    }
    print("FAIL: no CullSnap window"); exit(1)
}

func post(_ type: CGEventType, _ p: CGPoint, _ clicks: Int64 = 1) {
    let e = CGEvent(mouseEventSource: nil, mouseType: type, mouseCursorPosition: p, mouseButton: .left)!
    e.setIntegerValueField(.mouseEventClickState, value: clicks)
    e.post(tap: .cghidEventTap)
    usleep(80_000)
}

func click(_ p: CGPoint, _ n: Int64 = 1) {
    post(.mouseMoved, p)
    for i in 1...n { post(.leftMouseDown, p, i); post(.leftMouseUp, p, i) }
}

func drag(_ from: CGPoint, dx: CGFloat, dy: CGFloat) {
    post(.mouseMoved, from)
    post(.leftMouseDown, from)
    for i in 1...20 {
        post(.leftMouseDragged, CGPoint(x: from.x + dx * CGFloat(i) / 20, y: from.y + dy * CGFloat(i) / 20))
    }
    post(.leftMouseUp, CGPoint(x: from.x + dx, y: from.y + dy))
}

func shot(_ name: String) {
    sleep(2)
    let p = Process()
    p.executableURL = URL(fileURLWithPath: "/usr/sbin/screencapture")
    p.arguments = ["-x", "shots/\(CommandLine.arguments[1])-\(name).png"]
    try! p.run(); p.waitUntilExit()
}

func report(_ what: String) { print("\(what): \(bounds())") }

print("accessibility trusted: \(AXIsProcessTrusted())")
print("screen: \(CGDisplayBounds(CGMainDisplayID()))")
report("start")
let start = bounds()
// A click in the page first, so that the window is active.
click(CGPoint(x: start.midX, y: start.midY))
shot("1-start")
// Twice near the top and bottom edges of the button, so that the counter says 3.
for dy in [26.0, 16.0, 36.0] { click(CGPoint(x: start.minX + 126, y: start.minY + dy)); sleep(1) }
shot("2-after-button-click")
drag(CGPoint(x: start.minX + 118, y: start.minY + 22), dx: 80, dy: 60)
sleep(1); report("after dragging the button (should not move)")
var b = bounds()
drag(CGPoint(x: b.minX + 600, y: b.minY + 22), dx: 90, dy: 70)
sleep(1); report("after dragging the empty bar (should move by 90,70)")
b = bounds()
drag(CGPoint(x: b.minX + 600, y: b.minY + 40), dx: -90, dy: -50)
sleep(1); report("after dragging low in the bar, y=40 (should move by -90,-50)")
b = bounds()
click(CGPoint(x: b.minX + 600, y: b.minY + 22), 2)
sleep(3); report("after double click (should zoom)")
shot("3-zoomed")
b = bounds()
click(CGPoint(x: b.minX + 600, y: b.minY + 22), 2)
sleep(3); report("after second double click (should restore)")
b = bounds()
click(CGPoint(x: b.minX + 230, y: b.minY + 22))
sleep(5); report("after the full screen button")
shot("4-full-screen")
b = bounds()
click(CGPoint(x: b.minX + 160, y: b.minY + 22))
sleep(5); report("after leaving full screen")
shot("5-back")
