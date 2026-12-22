import Foundation

/// The list with arrivals slotted in by its order (newest published first,
/// as the server sends it), and every row the page refreshed. Rows already
/// shown keep their places: in Unread the page leaves out what was read
/// here, and rebuilding from it pushed those rows, the open one too, to the
/// end, under a second heading for their day. In a list of unread
/// articles, what's been read leaves as new ones come, except the open one,
/// so the list holds only unread articles again. The web's placeArrivals.
public func placeArrivals(_ list: [Entry], page: [Entry], added: [Entry], unreadOnly: Bool = false, open: EntryID? = nil) -> [Entry] {
    let latest = Dictionary(page.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
    var out = list.map { latest[$0.id] ?? $0 }
    if unreadOnly { out.removeAll { $0.read && $0.id != open } }
    func before(_ a: Entry, _ b: Entry) -> Bool {
        (Int64(a.id) ?? 0) > (Int64(b.id) ?? 0) // by arrival, as the server lists
    }
    for e in added {
        out.insert(e, at: out.firstIndex { before(e, $0) } ?? out.count)
    }
    return out
}
