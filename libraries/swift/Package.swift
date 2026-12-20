// swift-tools-version: 5.9
// Privatize API client for Swift. Name the companies your house talks to.
// MIT License. Copyright 2026 The Okay Company. Repository: github.com/theokayco/privatize (libraries/swift).
// Dependencies: none (Foundation and CryptoKit only).
import PackageDescription

let package = Package(
    name: "Privatize",
    platforms: [.iOS(.v15), .macOS(.v12), .tvOS(.v15), .watchOS(.v8)],
    products: [
        .library(name: "Privatize", targets: ["Privatize"]),
    ],
    targets: [
        .target(name: "Privatize", path: "Sources/Privatize"),
        .testTarget(name: "PrivatizeTests", dependencies: ["Privatize"], path: "Tests/PrivatizeTests"),
    ]
)
