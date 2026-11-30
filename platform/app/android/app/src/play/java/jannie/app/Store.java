package jannie.app;

import android.app.Activity;

import com.android.billingclient.api.AcknowledgePurchaseParams;
import com.android.billingclient.api.BillingClient;
import com.android.billingclient.api.BillingClientStateListener;
import com.android.billingclient.api.BillingFlowParams;
import com.android.billingclient.api.BillingResult;
import com.android.billingclient.api.PendingPurchasesParams;
import com.android.billingclient.api.ProductDetails;
import com.android.billingclient.api.Purchase;
import com.android.billingclient.api.PurchasesUpdatedListener;
import com.android.billingclient.api.QueryProductDetailsParams;
import com.android.billingclient.api.QueryPurchasesParams;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.function.Consumer;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Google Play's subscription Onbeperkt spelen, the product
 * {@code <applicationId>.onbeperkt} (docs/app.md#the-free-tier). The app asks
 * Google Play at every start and after a purchase; Google Play keeps the
 * subscription with the player's account, so asking again restores it. The
 * results come back on the UI thread; full is null when Google Play could not
 * be asked (the page keeps the plan it had). A free first month is an offer
 * on the subscription's base plan, set up in the Play Console; Google Play
 * lists it only for a player who may still take it.
 */
final class Store implements PurchasesUpdatedListener {
    interface Result {
        void done(Boolean full, String price, String trial);
    }

    private static final Pattern PERIOD = Pattern.compile("P(\\d+)([DWMY])");

    private final Activity activity;
    private final String product;
    private final BillingClient client;
    private final List<Runnable[]> waiting = new ArrayList<>(); // {then, fail} while connecting
    private boolean connecting;
    private ProductDetails details;
    private String price = "";
    private String trial = ""; // the free trial of the offer to buy, as ISO 8601 ("P1M"), or ""
    private Result buying;

    Store(Activity activity) {
        this.activity = activity;
        product = activity.getPackageName() + ".onbeperkt";
        client = BillingClient.newBuilder(activity)
                .setListener(this)
                .enablePendingPurchases(PendingPurchasesParams.newBuilder().enableOneTimeProducts().build())
                .build();
    }

    // Runs then once connected to Google Play, fail when it cannot be (no
    // Google Play on the device, no network).
    private void connected(Runnable then, Runnable fail) {
        if (client.isReady()) {
            then.run();
            return;
        }
        waiting.add(new Runnable[] {then, fail});
        if (connecting) return;
        connecting = true;
        client.startConnection(new BillingClientStateListener() {
            @Override
            public void onBillingSetupFinished(BillingResult r) {
                boolean ok = r.getResponseCode() == BillingClient.BillingResponseCode.OK;
                activity.runOnUiThread(() -> {
                    connecting = false;
                    List<Runnable[]> all = new ArrayList<>(waiting);
                    waiting.clear();
                    for (Runnable[] w : all) w[ok ? 0 : 1].run();
                });
            }

            @Override
            public void onBillingServiceDisconnected() {
                activity.runOnUiThread(() -> connecting = false);
            }
        });
    }

    private void ui(Result r, Boolean full) {
        activity.runOnUiThread(() -> r.done(full, price, trial));
    }

    void plan(Result r) {
        connected(() -> details(() -> owned(full -> ui(r, full))), () -> ui(r, null));
    }

    void restore(Result r) {
        plan(r);
    }

    void buy(Result r) {
        connected(() -> details(() -> activity.runOnUiThread(() -> launch(r))), () -> ui(r, null));
    }

    private void launch(Result r) {
        ProductDetails.SubscriptionOfferDetails offer = offer(details);
        if (offer == null) {
            owned(full -> ui(r, full));
            return;
        }
        BillingFlowParams flow = BillingFlowParams.newBuilder()
                .setProductDetailsParamsList(Collections.singletonList(BillingFlowParams.ProductDetailsParams.newBuilder()
                        .setProductDetails(details)
                        .setOfferToken(offer.getOfferToken())
                        .build()))
                .build();
        buying = r;
        if (client.launchBillingFlow(activity, flow).getResponseCode() != BillingClient.BillingResponseCode.OK) {
            buying = null;
            owned(full -> ui(r, full));
        }
    }

    @Override
    public void onPurchasesUpdated(BillingResult result, List<Purchase> purchases) {
        boolean full = result.getResponseCode() == BillingClient.BillingResponseCode.OK && take(purchases);
        activity.runOnUiThread(() -> {
            Result r = buying;
            buying = null;
            if (r == null) return;
            if (full) r.done(true, price, trial);
            else owned(f -> ui(r, f));
        });
    }

    // The subscription's details, its price a month and its free trial, then
    // then.
    private void details(Runnable then) {
        QueryProductDetailsParams q = QueryProductDetailsParams.newBuilder()
                .setProductList(Collections.singletonList(QueryProductDetailsParams.Product.newBuilder()
                        .setProductId(product)
                        .setProductType(BillingClient.ProductType.SUBS)
                        .build()))
                .build();
        client.queryProductDetailsAsync(q, (result, found) -> {
            List<ProductDetails> list = found.getProductDetailsList();
            details = list == null || list.isEmpty() ? null : list.get(0);
            ProductDetails.SubscriptionOfferDetails offer = offer(details);
            List<ProductDetails.PricingPhase> phases = offer == null ? Collections.emptyList() : offer.getPricingPhases().getPricingPhaseList();
            price = phases.isEmpty() ? "" : phases.get(phases.size() - 1).getFormattedPrice();
            trial = phases.isEmpty() ? "" : free(phases.get(0));
            then.run();
        });
    }

    // The offer to buy: one that starts free when Google Play lists one,
    // else the base plan (the offer without an id).
    private static ProductDetails.SubscriptionOfferDetails offer(ProductDetails d) {
        List<ProductDetails.SubscriptionOfferDetails> offers = d == null ? null : d.getSubscriptionOfferDetails();
        if (offers == null || offers.isEmpty()) return null;
        ProductDetails.SubscriptionOfferDetails base = offers.get(0);
        for (ProductDetails.SubscriptionOfferDetails o : offers) {
            List<ProductDetails.PricingPhase> phases = o.getPricingPhases().getPricingPhaseList();
            if (!phases.isEmpty() && !free(phases.get(0)).isEmpty()) return o;
            if (o.getOfferId() == null) base = o;
        }
        return base;
    }

    // How long a free phase lasts, as ISO 8601 ("P1M"); "" for a paid one.
    private static String free(ProductDetails.PricingPhase p) {
        if (p.getPriceAmountMicros() != 0) return "";
        Matcher m = PERIOD.matcher(p.getBillingPeriod());
        int cycles = Math.max(1, p.getBillingCycleCount());
        return m.matches() ? "P" + Long.parseLong(m.group(1)) * cycles + m.group(2) : "";
    }

    // Whether the player has the subscription; null when Google Play did
    // not say.
    private void owned(Consumer<Boolean> then) {
        client.queryPurchasesAsync(QueryPurchasesParams.newBuilder().setProductType(BillingClient.ProductType.SUBS).build(),
                (result, purchases) -> then.accept(result.getResponseCode() == BillingClient.BillingResponseCode.OK ? take(purchases) : null));
    }

    // Whether purchases hold the subscription; each is acknowledged, or
    // Google Play refunds it after three days.
    private boolean take(List<Purchase> purchases) {
        boolean full = false;
        if (purchases == null) return false;
        for (Purchase p : purchases) {
            if (!p.getProducts().contains(product) || p.getPurchaseState() != Purchase.PurchaseState.PURCHASED) continue;
            full = true;
            if (!p.isAcknowledged()) {
                client.acknowledgePurchase(AcknowledgePurchaseParams.newBuilder().setPurchaseToken(p.getPurchaseToken()).build(), r -> { });
            }
        }
        return full;
    }

    void close() {
        client.endConnection();
    }
}
