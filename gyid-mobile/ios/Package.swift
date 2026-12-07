// swift-tools-version: 5.9
import PackageDescription

let package = Package(
    name: "GeoyuanGyID",
    platforms: [
        .iOS(.v14),   // CLLocationManager + PHPhotoLibrary 现代 API 都在 iOS 14+
        .macOS(.v12), // DeviceCheck 也在 macOS 上可用（调试方便）
    ],
    products: [
        .library(name: "GeoyuanGyID", targets: ["GeoyuanGyID"]),
    ],
    targets: [
        .target(
            name: "GeoyuanGyID",
            dependencies: [],
            path: "Sources/GeoyuanGyID",
            linkerSettings: [
                .linkedFramework("DeviceCheck"),
                .linkedFramework("CoreLocation"),
                .linkedFramework("Photos"),
                .linkedFramework("UIKit"),
            ]
        ),
    ]
)
