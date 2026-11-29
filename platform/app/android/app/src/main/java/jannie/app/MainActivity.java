package jannie.app;

import android.app.Activity;
import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.content.pm.PackageInfo;
import android.graphics.Insets;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.widget.TextView;
import android.window.OnBackInvokedDispatcher;

import androidx.webkit.JavaScriptReplyProxy;
import androidx.webkit.WebMessageCompat;
import androidx.webkit.WebViewAssetLoader;
import androidx.webkit.WebViewClientCompat;
import androidx.webkit.WebViewCompat;
import androidx.webkit.WebViewFeature;

import org.json.JSONException;
import org.json.JSONObject;

import java.io.IOException;
import java.io.InputStream;
import java.util.Collections;
import java.util.HashMap;
import java.util.Locale;
import java.util.Map;
import java.util.regex.Pattern;

/**
 * The shell of a game's app (docs/app.md#android): a WebView with the game's
 * bundle from the app's assets at {@link #ORIGIN}, which WebViewAssetLoader
 * serves as an https origin, so the page is a secure context with workers
 * and WebAssembly. The page talks to the shell through KJNative, a web
 * message listener for that origin alone: share, keep the screen on, and
 * what the shell is.
 */
public final class MainActivity extends Activity {
    static final String HOST = "appassets.androidplatform.net";
    static final String ORIGIN = "https://" + HOST;
    // The oldest WebView the page runs on: module workers, top-level await,
    // class fields and the CSS the site uses.
    static final int MIN_WEBVIEW = 111;

    private WebView web;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        int version = webViewVersion();
        if (version < MIN_WEBVIEW) {
            tooOld();
            return;
        }
        web = new WebView(this);
        setContentView(web);
        padForBars(web);

        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setMediaPlaybackRequiresUserGesture(false);
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        WebView.setWebContentsDebuggingEnabled(BuildConfig.DEBUG);
        // A debug build may talk to a server from source over plain ws
        // (src/debug); a release build talks only to its https server.
        if (BuildConfig.DEBUG) s.setMixedContentMode(WebSettings.MIXED_CONTENT_ALWAYS_ALLOW);

        WebViewAssetLoader loader = new WebViewAssetLoader.Builder()
                .setDomain(HOST)
                .addPathHandler("/", new Files())
                .build();
        web.setWebViewClient(new WebViewClientCompat() {
            @Override
            public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest request) {
                return loader.shouldInterceptRequest(request.getUrl());
            }

            // Links away from the app (the source code, a manual's link)
            // open in the browser.
            @Override
            public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                Uri u = request.getUrl();
                if (HOST.equals(u.getHost())) return false;
                try {
                    startActivity(new Intent(Intent.ACTION_VIEW, u));
                } catch (ActivityNotFoundException e) {
                    // No browser: the link stays unopened.
                }
                return true;
            }

            // The page's process ended (memory): start again, as after a
            // reload; a game on the engine is gone with it.
            @Override
            public boolean onRenderProcessGone(WebView view, RenderProcessGoneDetail detail) {
                recreate();
                return true;
            }
        });
        if (WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER)) {
            WebViewCompat.addWebMessageListener(web, "KJNative", Collections.singleton(ORIGIN), this::onPageMessage);
        }
        if (Build.VERSION.SDK_INT >= 33) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT, this::back);
        }
        web.loadUrl(ORIGIN + "/");
    }

    // Back closes what the page has open (its sheets are history entries),
    // and else leaves the app running, as Home does, so a game goes on.
    private void back() {
        if (web != null && web.canGoBack()) web.goBack();
        else moveTaskToBack(true);
    }

    @Override
    @SuppressWarnings("deprecation")
    public void onBackPressed() {
        back();
    }

    @Override
    protected void onPause() {
        super.onPause();
        if (web != null) web.onPause();
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (web != null) web.onResume();
    }

    @Override
    protected void onDestroy() {
        if (web != null) web.destroy();
        super.onDestroy();
    }

    // A message from the page: {op, ...} as JSON.
    private void onPageMessage(WebView view, WebMessageCompat message, Uri origin, boolean main, JavaScriptReplyProxy reply) {
        JSONObject m;
        try {
            m = new JSONObject(message.getData() == null ? "" : message.getData());
        } catch (JSONException e) {
            return;
        }
        switch (m.optString("op")) {
            case "hello":
                try {
                    reply.postMessage(new JSONObject()
                            .put("op", "hello")
                            .put("platform", "android")
                            .put("store", BuildConfig.FLAVOR)
                            .put("version", BuildConfig.VERSION_NAME)
                            .toString());
                } catch (JSONException e) {
                    // Not with these values.
                }
                break;
            case "share": {
                String text = m.optString("text"), url = m.optString("url");
                Intent send = new Intent(Intent.ACTION_SEND)
                        .setType("text/plain")
                        .putExtra(Intent.EXTRA_TEXT, url.isEmpty() ? text : text.isEmpty() ? url : text + "\n" + url);
                startActivity(Intent.createChooser(send, null));
                break;
            }
            case "awake":
                if (m.optBoolean("on")) getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
                else getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
                break;
            default:
                break;
        }
    }

    // The system bars and the keyboard are padding around the page, so it
    // never draws under them (the window is edge to edge from Android 15).
    private static void padForBars(View v) {
        if (Build.VERSION.SDK_INT >= 30) {
            v.setOnApplyWindowInsetsListener((view, insets) -> {
                Insets i = insets.getInsets(WindowInsets.Type.systemBars()
                        | WindowInsets.Type.displayCutout() | WindowInsets.Type.ime());
                view.setPadding(i.left, i.top, i.right, i.bottom);
                return WindowInsets.CONSUMED;
            });
        }
    }

    // The major version of the WebView in use, 0 when unknown.
    private int webViewVersion() {
        PackageInfo p = WebViewCompat.getCurrentWebViewPackage(this);
        if (p == null || p.versionName == null) return 0;
        try {
            return Integer.parseInt(p.versionName.split("\\.")[0]);
        } catch (NumberFormatException e) {
            return 0;
        }
    }

    private void tooOld() {
        TextView t = new TextView(this);
        t.setText(R.string.webview_old);
        t.setGravity(Gravity.CENTER);
        t.setPadding(64, 64, 64, 64);
        t.setTextSize(18);
        t.setTextColor(0xFFFFFFFF);
        setContentView(t);
    }

    // The bundle, assets/www, as the site: a room's address (/ABCD) is the
    // page, so a reload in a room comes back to it.
    private final class Files implements WebViewAssetLoader.PathHandler {
        private final Pattern room = Pattern.compile("^[A-Za-z]{4}/?$");

        @Override
        public WebResourceResponse handle(String path) {
            if (path.isEmpty() || room.matcher(path).matches()) path = "index.html";
            if (path.contains("..") || path.startsWith("/")) return missing();
            try {
                InputStream in = getAssets().open("www/" + path);
                String type = mime(path);
                return new WebResourceResponse(type, type.startsWith("text/") ? "utf-8" : null, in);
            } catch (IOException e) {
                return missing();
            }
        }

        private WebResourceResponse missing() {
            return new WebResourceResponse("text/plain", "utf-8", 404, "Not Found", Collections.emptyMap(), null);
        }
    }

    private static final Map<String, String> TYPES = new HashMap<>();
    static {
        TYPES.put("html", "text/html");
        TYPES.put("js", "text/javascript");
        TYPES.put("css", "text/css");
        TYPES.put("svg", "image/svg+xml");
        TYPES.put("png", "image/png");
        TYPES.put("json", "application/json");
        TYPES.put("webmanifest", "application/manifest+json");
        TYPES.put("wasm", "application/wasm");
    }

    static String mime(String path) {
        int dot = path.lastIndexOf('.');
        String t = dot < 0 ? null : TYPES.get(path.substring(dot + 1).toLowerCase(Locale.ROOT));
        return t == null ? "application/octet-stream" : t;
    }
}
