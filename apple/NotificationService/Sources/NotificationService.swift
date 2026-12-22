import UserNotifications
import os
import CorrespondentKit

/// Opens notifications that come through the push relay (docs/PUSH-RELAY.md):
/// the `wp` envelope, sealed to this device's key. If anything is missing or
/// wrong (unknown key, tampered, too old, another server) the relay's own
/// text stays: "Correspondent", "New articles in your feeds".
final class NotificationService: UNNotificationServiceExtension, @unchecked Sendable {
    private static let log = Logger(subsystem: "org.arenzana.correspondent", category: "push")
    private var deliver: ((UNNotificationContent) -> Void)?
    private var original: UNNotificationContent?

    override func didReceive(_ request: UNNotificationRequest, withContentHandler handler: @escaping (UNNotificationContent) -> Void) {
        deliver = handler
        original = request.content
        // A direct notification (the server's own APNs key) has no envelope.
        guard request.content.userInfo["wp"] != nil,
              let content = request.content.mutableCopy() as? UNMutableNotificationContent else { return finish(request.content) }
        switch PushKeys.shared.examine(request.content.userInfo) {
        case .opened(let payload):
            PushRelay.fill(content, with: payload)
            finish(content)
        case .failed(let why):
            Self.log.notice("left the relay's text: \(why, privacy: .public)")
            finish(request.content)
        }
    }

    override func serviceExtensionTimeWillExpire() {
        if let original { finish(original) }
    }

    private func finish(_ content: UNNotificationContent) {
        let handler = deliver
        deliver = nil
        handler?(content)
    }
}
