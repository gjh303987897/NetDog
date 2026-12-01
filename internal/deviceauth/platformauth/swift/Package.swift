// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Platformauth",
    platforms: [.macOS(.v13), .iOS(.v17)],
    products: [.library(name: "Platformauth", type: .dynamic, targets: ["Platformauth"])],
    dependencies: [],
    targets: [
        .target(name: "Platformauth"),
    ],
    swiftLanguageModes: [.v5]
)
