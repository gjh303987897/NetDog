// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Iosglass",
    platforms: [.iOS(.v17)],
    products: [.library(name: "Iosglass", type: .dynamic, targets: ["Iosglass"])],
    targets: [.target(name: "Iosglass")],
    swiftLanguageModes: [.v5]
)
