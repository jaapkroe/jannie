package jannie.app;

import android.app.Activity;

/**
 * The store of the fdroid flavor: there is none, and nothing is limited
 * (docs/app.md#the-free-tier); the page does not ask it.
 */
final class Store {
    interface Result {
        void done(Boolean full, String price, String trial);
    }

    Store(Activity activity) {
    }

    void plan(Result r) {
        r.done(true, "", "");
    }

    void buy(Result r) {
        r.done(true, "", "");
    }

    void restore(Result r) {
        r.done(true, "", "");
    }

    void close() {
    }
}
