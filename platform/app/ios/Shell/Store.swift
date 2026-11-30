import StoreKit

// The App Store's subscription Onbeperkt spelen, the product
// <bundle id>.onbeperkt (docs/app.md#the-free-tier), with StoreKit 2: the
// App Store signs every transaction, and StoreKit checks it on the device.
// Each answer is the page's {full, price, trial}. A free first month is the
// subscription's introductory offer, set up in App Store Connect; a purchase
// takes it by itself while the Apple ID may.
@MainActor
final class Store {
    static let shared = Store()
    private let productID = (Bundle.main.bundleIdentifier ?? "") + ".onbeperkt"
    private var updates: Task<Void, Never>?

    private init() {
        // Renewals, refunds and purchases made elsewhere (Ask to Buy) arrive
        // here; finishing them is all the app does, as it asks at every start.
        updates = Task.detached {
            for await result in Transaction.updates {
                if case .verified(let t) = result { await t.finish() }
            }
        }
    }

    func plan() async -> [String: Any] {
        let product = try? await Product.products(for: [productID]).first
        return ["full": await owned(), "price": product?.displayPrice ?? "", "trial": await trial(product)]
    }

    func buy() async -> [String: Any] {
        guard let product = try? await Product.products(for: [productID]).first else { return await plan() }
        if case .success(let verification)? = try? await product.purchase(),
           case .verified(let t) = verification {
            await t.finish()
        }
        return await plan()
    }

    // The App Store keeps the subscription with the Apple ID; a sync asks
    // it again, after it asks the player to sign in.
    func restore() async -> [String: Any] {
        try? await AppStore.sync()
        return await plan()
    }

    private func owned() async -> Bool {
        for await result in Transaction.currentEntitlements {
            if case .verified(let t) = result, t.productID == productID, t.revocationDate == nil { return true }
        }
        return false
    }

    // How long the free introductory offer lasts, as ISO 8601 ("P1M"), when
    // this Apple ID may still take it; "" when not.
    private func trial(_ product: Product?) async -> String {
        guard let sub = product?.subscription, let offer = sub.introductoryOffer,
              offer.paymentMode == .freeTrial, await sub.isEligibleForIntroOffer else { return "" }
        let unit = offer.period.unit
        let letter = unit == .day ? "D" : unit == .week ? "W" : unit == .month ? "M" : "Y"
        return "P\(offer.period.value * offer.periodCount)\(letter)"
    }
}
