package org.pingrunner.app;

import android.content.Context;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import android.util.Base64;
import java.io.IOException;
import java.io.InputStream;
import java.io.File;
import java.nio.charset.StandardCharsets;
import java.util.Arrays;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.function.Consumer;
import org.json.JSONObject;
import org.pingrunner.libbox.Libbox;
import org.pingrunner.libbox.SetupOptions;
import org.pingrunner.mobile.Client;
import org.pingrunner.mobile.Mobile;

/** One queue, Go client and snapshot owner for the lifetime of this process. */
final class Host {
    static final ExecutorService queue = Executors.newSingleThreadExecutor();
    static final Handler main = new Handler(Looper.getMainLooper());
    private static Client client;
    private static Snapshot storage;
    private static boolean restored;
    private static String unsaved;

    static String error(String message) {
        return "{\"version\":1,\"error\":" + JSONObject.quote(message) + "}";
    }

    static void reply(Consumer<String> receiver, String result) {
        main.post(() -> receiver.accept(result));
    }

    static Client client(Context app) throws Exception {
        if (client == null) {
            SetupOptions setup = new SetupOptions();
            setup.setBasePath(app.getNoBackupFilesDir().getPath());
            setup.setWorkingPath(app.getNoBackupFilesDir().getPath());
            setup.setTempPath(app.getCacheDir().getPath());
            setup.setFixAndroidStack(true);
            setup.setLogMaxLines(16);
            Libbox.setup(setup);
            storage = new Snapshot(app, "snapshot.v1");
            client = Mobile.newClient();
        }
        if (!restored) {
            byte[] saved = storage.load();
            if (saved != null) {
                JSONObject restore = new JSONObject().put("version", 1).put("op", "restore")
                    .put("payload", new String(saved, StandardCharsets.US_ASCII));
                Arrays.fill(saved, (byte) 0);
                JSONObject result = new JSONObject(client.request(restore.toString()));
                if (result.getInt("version") != 1 || !result.optString("error").isEmpty()) throw new IOException();
                if (result.has("save")) unsaved = result.getString("save");
            }
            restored = true;
        }
        flush();
        return client;
    }

    private static void flush() throws Exception {
        if (unsaved != null) {
            storage.save(unsaved.getBytes(StandardCharsets.US_ASCII));
            unsaved = null;
        }
    }

    static void join(Context app, Client current) throws Exception {
        Snapshot vault = new Snapshot(app, "tailnet.v1");
        byte[] saved = vault.load();
        try {
            current.join(new File(app.getNoBackupFilesDir(), "mesh").getPath(), saved, vault::save);
        } finally {
            if (saved != null) Arrays.fill(saved, (byte) 0);
        }
    }

    static String publish(JSONObject result) throws Exception {
        if (result.getInt("version") != 1) throw new IOException();
        if (result.has("save")) {
            unsaved = result.getString("save");
            result.remove("save");
        }
        try { flush(); }
        catch (Exception failed) { return error("Changes are in memory only. Check secure storage before closing Pingrunner."); }
        return result.toString();
    }

    // A storage failure must never prevent shutdown of a running client.
    static String stop(Context app) {
        try {
            Client current = client == null || !restored ? client(app) : client;
            return publish(new JSONObject(current.stop()));
        } catch (Exception failed) { return error("Could not read the engine status after stopping. Check Android VPN settings."); }
    }

    static void request(Context app, JSONObject request, Uri file, String link, Consumer<String> reply) {
        queue.execute(() -> {
            try {
                Client current = client(app);
                if (file != null) request.put("payload", readFile(app, file));
                if (link != null) request.put("payload", link);
                reply(reply, publish(new JSONObject(current.request(request.toString()))));
            } catch (Exception failed) {
                reply(reply, error(file != null ? "Cannot read this file. Choose a local file up to 2 MiB."
                    : "Cannot load the engine or encrypted settings. Check device storage and try again."));
            } finally { request.remove("payload"); }
        });
    }

    private static String readFile(Context app, Uri uri) throws IOException {
        if (!"content".equals(uri.getScheme())) throw new IOException();
        byte[] bytes = new byte[(2 << 20) + 1];
        try (InputStream in = app.getContentResolver().openInputStream(uri)) {
            if (in == null) throw new IOException();
            int used = 0;
            while (used < bytes.length) {
                int count = in.read(bytes, used, bytes.length - used);
                if (count < 0) break;
                if (count == 0) throw new IOException();
                used += count;
            }
            if (used == 0 || used == bytes.length) throw new IOException();
            return Base64.encodeToString(bytes, 0, used, Base64.NO_WRAP);
        } finally { Arrays.fill(bytes, (byte) 0); }
    }
}
