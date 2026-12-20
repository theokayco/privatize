// swift-tools-version:5.9
import PackageDescription
let package = Package(
  name: "ShopKit",
  dependencies: [
    .package(url: "https://github.com/getsentry/sentry-cocoa", from: "8.40.0"),
    .package(url: "https://github.com/apple/swift-collections.git", from: "1.1.0"),
  ]
)
