// swift-tools-version:5.9
// Rimokon for macOS: a menu-bar app over the rimokon command.
// Build the app bundle with ./build-app.sh (swift build, then Rimokon.app).
import PackageDescription

let package = Package(
    name: "Rimokon",
    platforms: [.macOS(.v13)],
    targets: [
        .executableTarget(name: "Rimokon", path: "Sources/Rimokon"),
        // The app inside it that hears what this Mac plays, and its microphone
        .executableTarget(name: "RimokonSound", path: "Sources/Sound"),
    ]
)
