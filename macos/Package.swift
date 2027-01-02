// swift-tools-version:5.9
// Beam for macOS: a menu-bar app over the rimokon command.
// Build the app bundle with ./build-app.sh (swift build, then Rimokon.app).
import PackageDescription

let package = Package(
    name: "Beam",
    platforms: [.macOS(.v13)],
    targets: [
        .executableTarget(name: "Beam", path: "Sources/Beam"),
        // The app inside it that hears what this Mac plays, and its microphone
        .executableTarget(name: "RimokonSound", path: "Sources/Sound"),
    ]
)
