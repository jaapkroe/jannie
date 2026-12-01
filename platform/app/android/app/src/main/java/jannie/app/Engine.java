package jannie.app;

import android.app.Activity;
import android.util.Log;

import androidx.webkit.JavaScriptReplyProxy;

import org.json.JSONObject;

import java.io.BufferedReader;
import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * The game's native engine (docs/app.md#the-native-engine): the game's
 * server built for Android, packed as the app's native library
 * libengine.so, which the installer unpacks with the app's code, and run
 * as a process of its own with -engine. The page's messages for it come
 * through KJNative as {op: "engine", m}: a boot starts it anew, an end
 * stops it, every other m goes to the process as a line, and every line
 * it writes goes back to the page as the m of the same. It tells the page
 * stopped when it could not start or has ended. The process ends with its
 * input, so it never outlives the app.
 */
final class Engine {
    private static final String STOPPED = "{\"op\":\"stopped\"}";
    private static final String TO_PAGE = "{\"op\":\"engine\",\"m\":";

    private final Activity activity;
    private final File binary;
    private final ExecutorService writer = Executors.newSingleThreadExecutor();
    private Process process; // the running one, on the UI thread

    Engine(Activity activity) {
        this.activity = activity;
        binary = new File(activity.getApplicationInfo().nativeLibraryDir, "libengine.so");
    }

    // Whether this app has a native engine.
    boolean present() {
        return binary.isFile();
    }

    // A message from the page, on the UI thread.
    void message(JSONObject m, JavaScriptReplyProxy reply) {
        switch (m.optString("op")) {
            case "boot":
                start(m.optBoolean("fast"), reply);
                break;
            case "end":
                stop();
                break;
            default: {
                Process p = process;
                if (p == null) break;
                byte[] line = (m.toString() + "\n").getBytes(StandardCharsets.UTF_8);
                writer.execute(() -> {
                    try {
                        OutputStream out = p.getOutputStream();
                        out.write(line);
                        out.flush();
                    } catch (IOException e) {
                        // It has ended: its reader tells the page.
                    }
                });
            }
        }
    }

    private void start(boolean fast, JavaScriptReplyProxy reply) {
        stop();
        List<String> cmd = new ArrayList<>();
        cmd.add(binary.getPath());
        cmd.add("-engine");
        if (fast) cmd.add("-fast");
        Process p;
        try {
            p = new ProcessBuilder(cmd).start();
        } catch (IOException e) {
            Log.w("engine", "cannot start: " + e);
            reply.postMessage(TO_PAGE + STOPPED + "}");
            return;
        }
        process = p;
        new Thread(() -> {
            try (BufferedReader in = reader(p.getInputStream())) {
                for (String line; (line = in.readLine()) != null; ) {
                    String l = line;
                    activity.runOnUiThread(() -> {
                        if (process == p) reply.postMessage(TO_PAGE + l + "}");
                    });
                }
            } catch (IOException e) {
                // Ended.
            }
            activity.runOnUiThread(() -> {
                if (process != p) return;
                process = null;
                reply.postMessage(TO_PAGE + STOPPED + "}");
            });
        }, "engine-out").start();
        // Its warnings, into the log; read, so that it never waits to write them.
        new Thread(() -> {
            try (BufferedReader in = reader(p.getErrorStream())) {
                for (String line; (line = in.readLine()) != null; ) Log.w("engine", line);
            } catch (IOException e) {
                // Ended.
            }
        }, "engine-err").start();
    }

    // Stops the running engine, if any, without telling the page.
    void stop() {
        Process p = process;
        process = null;
        if (p != null) p.destroy();
    }

    void close() {
        stop();
        writer.shutdown();
    }

    private static BufferedReader reader(InputStream in) {
        return new BufferedReader(new InputStreamReader(in, StandardCharsets.UTF_8));
    }
}
