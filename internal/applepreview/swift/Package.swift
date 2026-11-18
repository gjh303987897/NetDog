// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Applepreview",
    platforms: [.macOS(.v13), .iOS(.v17)],
    products: [.library(name: "Applepreview", type: .dynamic, targets: ["Applepreview"])],
    targets: [.target(name: "Applepreview")],
    swiftLanguageModes: [.v5]
)
