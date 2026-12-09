import XCTest

// The app's probe on a simulator (docs/app.md#ios). About a minute and a
// quarter for both.
final class ShellUITests: XCTestCase {
    // The page comes up from the bundle under the app's scheme, and Snel
    // spelen deals a hand, which takes the engine running in its worker.
    // About a minute.
    func testSnelSpelenDealsOnTheEngine() {
        let app = XCUIApplication()
        app.launch()
        let quick = app.webViews.buttons.matching(NSPredicate(format: "label CONTAINS 'Snel spelen'")).firstMatch
        XCTAssertTrue(quick.waitForExistence(timeout: 60), "no Snel spelen on the home screen")
        quick.tap()
        let hand = app.webViews.descendants(matching: .any)["Jouw kaarten"]
        XCTAssertTrue(hand.waitForExistence(timeout: 60), "no hand dealt after Snel spelen")
    }

    // The page under the app's scheme is a secure context with getUserMedia,
    // so a call may ask for the microphone and camera; the shell, launched
    // with its probe argument, shows what the page has. Asks for neither.
    // About 15 seconds.
    func testPageMayAskForMicrophoneAndCamera() {
        let app = XCUIApplication()
        app.launchArguments = ["-probeMedia"]
        app.launch()
        let probe = app.webViews.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'probe:'")).firstMatch
        XCTAssertTrue(probe.waitForExistence(timeout: 60), "no probe line in the page")
        XCTAssertEqual(probe.label, "probe: secure true, getUserMedia function")
    }
}
