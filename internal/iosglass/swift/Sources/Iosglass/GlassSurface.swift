#if os(iOS)
import UIKit

@MainActor func makeSurface() throws -> any Surface {
    #if compiler(>=6.2)
    if #available(iOS 26.0, *) {
        return GlassSurface(frame: .zero)
    }
    #endif
    throw NativeError.unsupported
}

#if compiler(>=6.2)
@available(iOS 26.0, *)
@MainActor private final class GlassSurface: UIView, Surface {
    private let glass = UIVisualEffectView()
    private let solid = UIView()
    private var tint: Int?

    override init(frame: CGRect) {
        super.init(frame: frame)
        isUserInteractionEnabled = false
        accessibilityElementsHidden = true
        addSubview(glass)
        solid.backgroundColor = .secondarySystemBackground
        solid.layer.cornerCurve = .continuous
        addSubview(solid)
        let center = NotificationCenter.default
        for name in [UIAccessibility.reduceTransparencyStatusDidChangeNotification,
                     UIAccessibility.darkerSystemColorsStatusDidChangeNotification] {
            center.addObserver(self, selector: #selector(accessibilityChanged(_:)), name: name, object: nil)
        }
        registerForTraitChanges([UITraitUserInterfaceStyle.self]) { (view: GlassSurface, _) in
            view.updateOutline()
        }
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) is unsupported") }

    override func layoutSubviews() {
        super.layoutSubviews()
        let frame = bounds.insetBy(dx: 3, dy: 3)
        glass.frame = frame
        solid.frame = frame
        solid.layer.cornerRadius = max(0, min(frame.width, frame.height) / 2)
    }

    func configure(background: Int, tint: Int) {
        // The MyGo renderer leaves a hole for this view. Continue the canvas
        // color inside it so the material can sit over a real UIKit backdrop.
        backgroundColor = color(background)
        guard self.tint != tint else { return }
        self.tint = tint
        updateMaterial()
    }

    // MyGo observes Reduce Motion. Handle these other two UIKit settings
    // here so the material follows changes even while its view is mounted.
    @objc nonisolated private func accessibilityChanged(_ notification: Notification) {
        DispatchQueue.main.async { [weak self] in self?.updateMaterial() }
    }

    private func updateMaterial() {
        guard let tint else { return }
        let opaque = UIAccessibility.isReduceTransparencyEnabled || UIAccessibility.isDarkerSystemColorsEnabled
        solid.isHidden = !opaque
        if opaque {
            glass.effect = nil
            updateOutline()
            return
        }
        let effect = UIGlassEffect(style: .regular)
        if tint >= 0 {
            effect.tintColor = color(tint).withAlphaComponent(0.20)
        }
        glass.effect = effect
    }

    private func updateOutline() {
        solid.layer.borderWidth = UIAccessibility.isDarkerSystemColorsEnabled ? 1.5 : 1
        solid.layer.borderColor = UIColor.opaqueSeparator.resolvedColor(with: traitCollection).cgColor
    }

    nonisolated func close() {
        // MyGo closes native views on the UIKit thread.
        MainActor.assumeIsolated {
            NotificationCenter.default.removeObserver(self)
            tint = nil
            glass.effect = nil
        }
    }

    private func color(_ rgb: Int) -> UIColor {
        UIColor(red: CGFloat((rgb >> 16) & 255) / 255,
                green: CGFloat((rgb >> 8) & 255) / 255,
                blue: CGFloat(rgb & 255) / 255, alpha: 1)
    }
}
#endif
#endif
