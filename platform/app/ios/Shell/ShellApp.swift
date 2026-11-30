import SwiftUI

// The shell of a game's app on iOS (docs/app.md#ios): one scene with a
// WKWebView showing the game's bundle. The page reaches under the notch and
// the home indicator and keeps clear of them itself (viewport-fit=cover and
// the safe-area insets of its CSS).
@main
struct ShellApp: App {
    var body: some Scene {
        WindowGroup {
            WebScreen()
                .ignoresSafeArea()
                .background(Color(Shell.background))
        }
    }
}

struct WebScreen: UIViewControllerRepresentable {
    func makeUIViewController(context: Context) -> WebController { WebController() }
    func updateUIViewController(_ controller: WebController, context: Context) {}
}

// What the build put into Info.plist for the game (scripts/app-ios).
enum Shell {
    static let game = Bundle.main.object(forInfoDictionaryKey: "ShellGame") as? String ?? "game"
    static let background: UIColor = {
        let hex = Bundle.main.object(forInfoDictionaryKey: "ShellBackground") as? String ?? "#000000"
        let v = UInt32(hex.dropFirst(), radix: 16) ?? 0
        return UIColor(red: CGFloat((v >> 16) & 0xFF) / 255, green: CGFloat((v >> 8) & 0xFF) / 255,
                       blue: CGFloat(v & 0xFF) / 255, alpha: 1)
    }()
    static let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""
}
