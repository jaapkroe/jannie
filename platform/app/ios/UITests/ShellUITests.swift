import XCTest

// The app's probe on a simulator (docs/app.md#ios): the page comes up from
// the bundle under the app's scheme, and Snel spelen deals a hand, which
// takes the engine running in its worker. About a minute.
final class ShellUITests: XCTestCase {
    func testSnelSpelenDealsOnTheEngine() {
        let app = XCUIApplication()
        app.launch()
        let quick = app.webViews.buttons.matching(NSPredicate(format: "label CONTAINS 'Snel spelen'")).firstMatch
        XCTAssertTrue(quick.waitForExistence(timeout: 60), "no Snel spelen on the home screen")
        quick.tap()
        let hand = app.webViews.descendants(matching: .any)["Jouw kaarten"]
        XCTAssertTrue(hand.waitForExistence(timeout: 60), "no hand dealt after Snel spelen")
    }
}
