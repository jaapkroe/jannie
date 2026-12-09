package jannie.app;

import android.Manifest;
import android.app.Activity;
import android.content.ActivityNotFoundException;
import android.content.ClipData;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.graphics.Insets;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.SystemClock;
import android.util.Base64;
import android.view.Gravity;
import android.view.View;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.webkit.PermissionRequest;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.widget.FrameLayout;
import android.widget.TextView;
import android.window.OnBackInvokedDispatcher;

import androidx.core.content.FileProvider;
import androidx.webkit.JavaScriptReplyProxy;
import androidx.webkit.WebMessageCompat;
import androidx.webkit.WebViewAssetLoader;
import androidx.webkit.WebViewClientCompat;
import androidx.webkit.WebViewCompat;
import androidx.webkit.WebViewFeature;

import org.json.JSONException;
import org.json.JSONObject;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.util.Collections;
import java.util.HashMap;
import java.util.Locale;
import java.util.Map;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * The shell of a game's app (docs/app.md#android): a WebView with the game's
 * bundle from the app's assets at {@link #ORIGIN}, which WebViewAssetLoader
 * serves as an https origin, so the page is a secure context with workers
 * and WebAssembly. The page talks to the shell through KJNative, a web
 * message listener for that origin alone: share, keep the screen on, what
 * the shell is, the store's subscription (Store, a class per flavor) and
 * the game's native engine, if the app has one (Engine). An answer carries
 * the id of its question. The page may have the microphone and the camera
 * for a call once the person allows them ({@link #mediaRequest}).
 */
public final class MainActivity extends Activity {
    static final String HOST = "appassets.androidplatform.net";
    static final String ORIGIN = "https://" + HOST;
    // The oldest WebView the page runs on: module workers, top-level await,
    // class fields and the CSS the site uses.
    static final int MIN_WEBVIEW = 111;
    // A room's address, the page at /ABCD.
    static final Pattern ROOM = Pattern.compile("^/[A-Za-z]{4}/?$");
    // The page's process may end once more within this long of the last
    // start before the app gives up (a page that crashes at every load).
    static final long CRASH_WINDOW_MS = 10000;
    static long lastGone;
    // The request code of the system's question for the microphone and camera.
    static final int ASK_MEDIA = 1;

    private WebView web;
    private Store store;
    private Engine engine;
    private boolean started;
    private boolean goneWhileStopped;
    // The system's question for the microphone or camera is open (asking),
    // for the page's request media, null once the page withdrew it.
    private boolean asking;
    private PermissionRequest media;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        int version = webViewVersion();
        if (version > 0 && version < MIN_WEBVIEW) {
            tooOld();
            return;
        }
        store = new Store(this);
        engine = new Engine(this);
        web = new WebView(this);
        FrameLayout frame = new FrameLayout(this);
        frame.addView(web, new FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
        setContentView(frame);
        padForBars(frame);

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

            // The page's process ended (memory): start again, at the page's
            // address, as after a reload (a game on the engine is gone with
            // it); in the background, once the app is back. A page whose
            // process ends again at once ends the app.
            @Override
            public boolean onRenderProcessGone(WebView view, RenderProcessGoneDetail detail) {
                savePath();
                long now = SystemClock.elapsedRealtime();
                if (lastGone != 0 && now - lastGone < CRASH_WINDOW_MS) {
                    finish();
                    return true;
                }
                lastGone = now;
                if (started) recreate();
                else goneWhileStopped = true;
                return true;
            }
        });
        web.setWebChromeClient(new WebChromeClient() {
            @Override
            public void onPermissionRequest(PermissionRequest request) {
                mediaRequest(request);
            }

            @Override
            public void onPermissionRequestCanceled(PermissionRequest request) {
                if (request == media) media = null;
            }
        });
        if (WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER)) {
            WebViewCompat.addWebMessageListener(web, "KJNative", Collections.singleton(ORIGIN), this::onPageMessage);
        }
        if (Build.VERSION.SDK_INT >= 33) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT, this::back);
        }
        web.loadUrl(ORIGIN + savedPath());
    }

    // The page's address as the app last left it, kept so that a page started
    // anew (Android ended the app in the background, the page's process
    // ended, a setting changed) comes back to its room: at /ABCD the page
    // rejoins with its seat token, or says the game on the engine is gone.
    private SharedPreferences prefs() {
        return getSharedPreferences("shell", MODE_PRIVATE);
    }

    private void savePath() {
        if (web == null || web.getUrl() == null) return;
        Uri u = Uri.parse(web.getUrl());
        if (!HOST.equals(u.getHost())) return;
        String path = u.getPath() == null ? "/" : u.getPath();
        prefs().edit().putString("path", ROOM.matcher(path).matches() ? path : "/").apply();
    }

    private String savedPath() {
        String path = prefs().getString("path", "/");
        return ROOM.matcher(path).matches() ? path : "/";
    }

    @Override
    protected void onStart() {
        super.onStart();
        started = true;
        if (goneWhileStopped) {
            goneWhileStopped = false;
            recreate();
        }
    }

    @Override
    protected void onStop() {
        started = false;
        savePath();
        super.onStop();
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
        if (store != null) store.close();
        if (engine != null) engine.close();
        if (web != null) web.destroy();
        super.onDestroy();
    }

    // The page asks for the microphone or the camera (getUserMedia, after a
    // tap on Meebellen or the camera's switch): granted to the app's own page
    // alone, for those two alone, once the app has their permissions. A
    // permission the app lacks the system asks the person for, one question
    // at a time (another request meanwhile is refused); refused, the page's
    // request is too, and the question comes again at its next request until
    // Android stops asking after a second refusal. A request for both whose
    // permissions are not both there is refused at once: the page then asks
    // for each on its own (docs/frontend.md#calling), so the person may allow
    // one and not the other, which a request for both cannot give.
    private void mediaRequest(PermissionRequest r) {
        Uri o = r.getOrigin();
        String[] resources = r.getResources();
        boolean ok = !asking && "https".equals(o.getScheme()) && HOST.equals(o.getHost()) && o.getPort() == -1;
        String missing = null;
        for (String res : resources) {
            String p = permission(res);
            if (p == null) ok = false;
            else if (checkSelfPermission(p) != PackageManager.PERMISSION_GRANTED) missing = p;
        }
        if (!ok || (missing != null && resources.length > 1)) {
            r.deny();
        } else if (missing == null) {
            r.grant(resources);
        } else {
            asking = true;
            media = r;
            requestPermissions(new String[] {missing}, ASK_MEDIA);
        }
    }

    @Override
    public void onRequestPermissionsResult(int code, String[] permissions, int[] results) {
        if (code != ASK_MEDIA) return;
        PermissionRequest r = media;
        asking = false;
        media = null;
        if (r == null) return;
        for (String res : r.getResources()) {
            if (checkSelfPermission(permission(res)) != PackageManager.PERMISSION_GRANTED) {
                r.deny();
                return;
            }
        }
        r.grant(r.getResources());
    }

    // The Android permission a page's resource needs: null for any but the
    // microphone and the camera.
    private static String permission(String resource) {
        if (PermissionRequest.RESOURCE_AUDIO_CAPTURE.equals(resource)) return Manifest.permission.RECORD_AUDIO;
        if (PermissionRequest.RESOURCE_VIDEO_CAPTURE.equals(resource)) return Manifest.permission.CAMERA;
        return null;
    }

    // A message from the page: {op, ...} as JSON.
    private void onPageMessage(WebView view, WebMessageCompat message, Uri origin, boolean main, JavaScriptReplyProxy reply) {
        JSONObject m;
        try {
            m = new JSONObject(message.getData() == null ? "" : message.getData());
        } catch (JSONException e) {
            return;
        }
        Object id = m.opt("id");
        String op = m.optString("op");
        switch (op) {
            case "hello":
                // A new page asks first: an engine of the page before it ends
                // with that page, as a worker would.
                engine.stop();
                // test: a build of the play flavor that has no Google Play to
                // ask (a debug build); the page plays with a test store then.
                // engine: the app has the game's native engine.
                answer(reply, id, op, "platform", "android", "store", BuildConfig.FLAVOR, "version", BuildConfig.VERSION_NAME,
                        "test", BuildConfig.DEBUG && "play".equals(BuildConfig.FLAVOR), "engine", engine.present());
                break;
            case "engine": {
                JSONObject e = m.optJSONObject("m");
                if (e != null) engine.message(e, reply);
                break;
            }
            case "plan":
            case "buy":
            case "restore": {
                Store.Result done = (full, price, trial) -> answer(reply, id, op, "price", price, "trial", trial, "full", full);
                if (op.equals("plan")) store.plan(done);
                else if (op.equals("buy")) store.buy(done);
                else store.restore(done);
                break;
            }
            case "share": {
                String text = m.optString("text"), url = m.optString("url");
                Intent send = new Intent(Intent.ACTION_SEND)
                        .setType("text/plain")
                        .putExtra(Intent.EXTRA_TEXT, url.isEmpty() ? text : text.isEmpty() ? url : text + "\n" + url);
                Uri png = sharedPng(m.optString("png"));
                if (png != null) {
                    send.setType("image/png").putExtra(Intent.EXTRA_STREAM, png).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
                    send.setClipData(ClipData.newRawUri(null, png));
                }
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

    // A PNG from the page (Deel uitslag, base64) as a file in the cache, which
    // the app chosen in the share sheet may read through the FileProvider;
    // null without one, or when it cannot be written. A name of its own each
    // time, so an app that keeps files by their address shows this one; the
    // earlier ones go.
    private Uri sharedPng(String base64) {
        if (base64.isEmpty()) return null;
        File dir = new File(getCacheDir(), "share");
        dir.mkdirs();
        File[] old = dir.listFiles();
        if (old != null) for (File f : old) f.delete();
        File file = new File(dir, "uitslag-" + System.currentTimeMillis() + ".png");
        try (FileOutputStream out = new FileOutputStream(file)) {
            out.write(Base64.decode(base64, Base64.DEFAULT));
            return FileProvider.getUriForFile(this, getPackageName() + ".share", file);
        } catch (IOException | IllegalArgumentException e) {
            return null;
        }
    }

    // Answers the page's question id: the op and the pairs of a name and its
    // value. On the UI thread.
    private static void answer(JavaScriptReplyProxy reply, Object id, String op, Object... pairs) {
        try {
            JSONObject a = new JSONObject().put("id", id).put("op", op);
            for (int i = 0; i + 1 < pairs.length; i += 2) a.put((String) pairs[i], pairs[i + 1]);
            reply.postMessage(a.toString());
        } catch (JSONException e) {
            // Not with these values.
        }
    }

    // The system bars and the keyboard are padding of the page's frame, so
    // the page never draws under them (the window is edge to edge from
    // Android 15). Padding on the WebView itself would not move its page.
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

    // The Chromium major version of the WebView in use, from its user agent;
    // 0 when unknown, which is let through.
    private int webViewVersion() {
        try {
            Matcher m = Pattern.compile("Chrome/(\\d+)").matcher(WebSettings.getDefaultUserAgent(this));
            return m.find() ? Integer.parseInt(m.group(1)) : 0;
        } catch (RuntimeException e) {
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
        @Override
        public WebResourceResponse handle(String path) {
            if (path.isEmpty() || ROOM.matcher("/" + path).matches()) path = "index.html";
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
