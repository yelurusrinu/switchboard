// Tests for PetGeometry: the pet must not move when a popup opens, on either side, and must follow the cursor.
var failures = 0
func check(_ ok: Bool, _ what: String) { if !ok { failures += 1; print("FAIL: \(what)") } else { print("ok:   \(what)") } }
func near(_ a: Double, _ b: Double) -> Bool { abs(a - b) < 0.0001 }

typealias G = PetGeometry
let sizes: [(String, Double, Double, Bool)] = [("small", 72, 72, true), ("open", 260, 300, false), ("news", 340, 420, false), ("chat", 400, 600, false)]
let screen = (minX: 0.0, maxX: 1440.0, minY: 0.0, maxY: 860.0)

// Where the popup opens: toward the middle.
check(G.side(petX: 20, midX: 720) == .left, "a pet on the left opens popups to its right (side = left)")
check(G.side(petX: 1370, midX: 720) == .right, "a pet on the right opens popups to its left (side = right)")

// THE BUG: for every size, the pet's own position is the same before and after the panel changes shape.
// Horizontally it NEVER moves. Vertically it moves only when the tall panel would not otherwise fit (the pet is the
// bottom of its panel, so a 600-tall chat above a pet at y=400 on an 860-high screen has to come down 140).
for startX in [20.0, 300.0, 700.0, 1100.0, 1370.0] {
    for petY in [100.0, 400.0] {
        let side = G.side(petX: startX, midX: 720)
        for (name, w, h, small) in sizes {
            let o = G.origin(petX: startX, petY: petY, side: side, panelWidth: w, small: small)
            let c = G.clamp(x: o.x, y: o.y, width: w, height: h, minX: screen.minX, maxX: screen.maxX, minY: screen.minY, maxY: screen.maxY)
            let back = G.pet(originX: c.x, originY: c.y, side: side, panelWidth: w, small: small)
            check(near(back.x, startX), "pet at x=\(Int(startX)) does not move sideways when the panel becomes \(name) (y=\(Int(petY)))")
            let needsRoom = petY - G.pad + h > screen.maxY
            check(needsRoom ? back.y < petY : near(back.y, petY), "pet at y=\(Int(petY)) \(needsRoom ? "comes down only because the \(name) panel does not fit" : "does not move up or down for \(name)")")
        }
    }
}

// A pet on the LEFT edge, opening the chat: the pet button is still on the left edge (the reported bug moved it right).
do {
    let side = G.side(petX: 8, midX: 720)
    let o = G.origin(petX: 8, petY: 400, side: side, panelWidth: 400, small: false)
    check(near(o.x, 4), "left pet: the chat panel starts just left of the button, so it grows to the right")
    check(o.x + 400 <= screen.maxX, "left pet: the chat fits on screen without being shoved")
    let c = G.clamp(x: o.x, y: o.y, width: 400, height: 600, minX: 0, maxX: 1440, minY: 0, maxY: 860)
    check(near(c.x, o.x), "left pet: nothing was nudged")
}
// A pet on the RIGHT edge: the chat grows leftwards, as it always did.
do {
    let side = G.side(petX: 1370, midX: 720)
    let o = G.origin(petX: 1370, petY: 400, side: side, panelWidth: 400, small: false)
    check(side == .right, "right pet: side is right")
    check(near(o.x, 1370 - (400 - G.pad - G.button)), "right pet: the button is at the panel's right, so the chat grows to the left (origin \(o.x))")
    check(near(o.x + 400, 1370 + G.button + G.pad), "right pet: the panel's right edge is just past the button")
}

// Closed, the pet is drawn the same on either side (right-aligned in its small panel).
check(near(G.buttonX(side: .left, panelWidth: 72, small: true), G.buttonX(side: .right, panelWidth: 72, small: true)), "a closed pet is the same picture on either side")
check(near(G.buttonX(side: .left, panelWidth: 400, small: false), G.pad), "an open panel puts the button at the left when it grows right")
check(near(G.buttonX(side: .right, panelWidth: 400, small: false), 400 - G.pad - G.button), "an open panel puts the button at the right when it grows left")

// Only a panel that genuinely does not fit is nudged, and then by the least needed.
do {
    let c = G.clamp(x: 1300, y: 400, width: 400, height: 600, minX: 0, maxX: 1440, minY: 0, maxY: 860)
    check(near(c.x, 1040), "too far right: pulled in just enough")
    check(near(c.y, 260), "too tall: lowered just enough (860 - 600)")
    let ok = G.clamp(x: 100, y: 100, width: 400, height: 600, minX: 0, maxX: 1440, minY: 0, maxY: 860)
    check(near(ok.x, 100) && near(ok.y, 100), "a panel that fits is left exactly where it is")
    let neg = G.clamp(x: -30, y: -10, width: 72, height: 72, minX: 0, maxX: 1440, minY: 0, maxY: 860)
    check(near(neg.x, 0) && near(neg.y, 0), "off the left or bottom: brought back")
}

// Dragging: the panel follows the CURSOR. After any path, the pet is under the cursor by the same offset it was grabbed at.
do {
    let start = (x: 600.0, y: 300.0), mouse0 = (x: 630.0, y: 330.0) // grabbed 30 right and 30 above the corner
    var maxGap = 0.0
    // A fast, jerky drag with a stall in the middle.
    for m in [(640.0, 335.0), (900.0, 500.0), (900.0, 500.0), (200.0, 120.0), (210.0, 125.0)] {
        let o = G.dragged(startX: start.x, startY: start.y, mouseStartX: mouse0.x, mouseStartY: mouse0.y, mouseX: m.0, mouseY: m.1)
        let gapX = (m.0 - o.x) - (mouse0.x - start.x), gapY = (m.1 - o.y) - (mouse0.y - start.y)
        maxGap = max(maxGap, abs(gapX), abs(gapY))
    }
    check(near(maxGap, 0), "while dragging, the pet stays under the cursor at the point it was grabbed (max gap \(maxGap))")
    // Not cumulative: reading the same cursor position twice gives the same panel position (no drift).
    let a = G.dragged(startX: 10, startY: 10, mouseStartX: 5, mouseStartY: 5, mouseX: 105, mouseY: 55)
    let b = G.dragged(startX: 10, startY: 10, mouseStartX: 5, mouseStartY: 5, mouseX: 105, mouseY: 55)
    check(near(a.x, b.x) && near(a.y, b.y) && near(a.x, 110) && near(a.y, 60), "the same cursor position always gives the same panel position")
    // Moving and coming back to the start returns to the start.
    let home = G.dragged(startX: 10, startY: 10, mouseStartX: 5, mouseStartY: 5, mouseX: 5, mouseY: 5)
    check(near(home.x, 10) && near(home.y, 10), "back at the press point, back at the start")
}

if failures > 0 { print("\n\(failures) FAILED"); exit(1) }
print("\nall pass")
