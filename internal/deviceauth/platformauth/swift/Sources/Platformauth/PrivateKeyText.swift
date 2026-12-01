#if os(iOS)
import UIKit

@MainActor func makePrivateKeyText() throws -> any PrivateKeyText {
    guard UIApplication.shared.applicationState == .active else {
        throw NativeError.unsupported
    }
    return KeyTextView(frame: .zero, textContainer: nil)
}

@MainActor private final class KeyTextView: UITextView, PrivateKeyText {
    override init(frame: CGRect, textContainer: NSTextContainer?) {
        super.init(frame: frame, textContainer: textContainer)
        isEditable = false
        isSelectable = false
        font = .monospacedSystemFont(ofSize: 12, weight: .regular)
        let center = NotificationCenter.default
        center.addObserver(self, selector: #selector(sceneInactive(_:)),
                           name: UIScene.willDeactivateNotification, object: nil)
        center.addObserver(self, selector: #selector(sceneInactive(_:)),
                           name: UIScene.didEnterBackgroundNotification, object: nil)
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) is unsupported") }

    func show(text: String, foreground: Int, background: Int) throws {
        guard UIApplication.shared.applicationState == .active else {
            throw NativeError.unsupported
        }
        textColor = Self.color(foreground)
        backgroundColor = Self.color(background)
        self.text = text
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        if window?.windowScene?.activationState != .foregroundActive {
            text = nil
        }
    }

    @objc private func sceneInactive(_ notification: Notification) {
        if let scene = window?.windowScene, scene !== (notification.object as? UIScene) {
            return
        }
        text = nil
    }

    nonisolated func close() {
        MainActor.assumeIsolated {
            NotificationCenter.default.removeObserver(self)
            text = nil
        }
    }

    private static func color(_ rgb: Int) -> UIColor {
        UIColor(red: CGFloat((rgb >> 16) & 255) / 255,
                green: CGFloat((rgb >> 8) & 255) / 255,
                blue: CGFloat(rgb & 255) / 255, alpha: 1)
    }
}
#else
@MainActor func makePrivateKeyText() throws -> any PrivateKeyText {
    throw NativeError.unsupported
}
#endif
