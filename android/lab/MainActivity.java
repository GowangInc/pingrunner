package org.pingrunner.lab;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.graphics.Insets;
import android.graphics.Typeface;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.Uri;
import android.net.VpnService;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.os.ResultReceiver;
import android.view.WindowInsets;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import java.io.IOException;
import java.io.InputStream;
import java.util.Arrays;
import java.util.concurrent.Callable;
import org.pingrunner.libbox.Libbox;
import org.pingrunner.mobile.Mobile;

/** The lab does not accept intents with configuration, links or commands. */
public final class MainActivity extends Activity {
    private static final int OPEN = 1, CONSENT = 2, LIMIT = 2 << 20;
    private LinearLayout panel;
    private TextView status;
    private Button tests, inspect, tunnel;

    private TextView line(String message, int size, int color) {
        TextView v = new TextView(this);
        v.setTypeface(Typeface.MONOSPACE);
        v.setTextSize(size);
        v.setTextColor(color);
        v.setText(message);
        v.setPadding(0, 16, 0, 18);
        panel.addView(v);
        return v;
    }

    private Button button(String title, Runnable action) {
        Button b = new Button(this);
        b.setText(title);
        b.setAllCaps(false);
        b.setOnClickListener(v -> action.run());
        panel.addView(b, LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        return b;
    }

    @Override public void onCreate(Bundle saved) {
        super.onCreate(saved);
        ScrollView scroll = new ScrollView(this);
        scroll.setBackgroundColor(0xff111224);
        panel = new LinearLayout(this);
        panel.setOrientation(LinearLayout.VERTICAL);
        int margin = Math.round(getResources().getDisplayMetrics().density * 20);
        panel.setPadding(margin, margin, margin, margin);
        scroll.addView(panel);
        if (Build.VERSION.SDK_INT >= 35) {
            scroll.setOnApplyWindowInsetsListener((v, insets) -> {
                Insets bars = insets.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
                v.setPadding(bars.left, bars.top, bars.right, bars.bottom);
                return WindowInsets.CONSUMED;
            });
        }
        setContentView(scroll);
        line(">> PINGRUNNER / LAB", 23, 0xffbeff61);
        line("sing-box " + Libbox.version() + " · " + Libbox.goVersion(), 13, 0xff70f6db);
        line("Local checks use temporary test servers on this device. They do not need a subscription, VPN permission or a tailnet account.", 15, 0xffeeeeff);
        tests = button("Run local network tests", () -> runTest(() -> {
            EngineService.validatePlan();
            return Mobile.run();
        }, true));
        inspect = button("Inspect a local Clash file", () -> startActivityForResult(new Intent(Intent.ACTION_OPEN_DOCUMENT)
            .addCategory(Intent.CATEGORY_OPENABLE).setType("*/*").putExtra(Intent.EXTRA_LOCAL_ONLY, true), OPEN));
        line("Inspection reads one file in memory. It shows totals only and cannot activate or refresh a profile.", 13, 0xffbfc1db);
        status = line("Ready. No tunnel is running.", 15, 0xffbeff61);
        line("ISOLATED TEST DEVICE ONLY", 14, 0xffffd674);
        tunnel = button("Review one-app VPN test", this::review);
        line("After Android consent, this test captures only the lab app and two test addresses. It stops automatically. Do not use it on a phone you rely on for remote access.", 13, 0xffbfc1db);
    }

    private void update(String message, boolean busy) {
        status.setText(message);
        for (Button b : new Button[]{tests, inspect, tunnel}) b.setEnabled(!busy);
    }

    private void runTest(Callable<String> action, boolean synthetic) {
        update("Checking locally…", true);
        new Thread(() -> {
            String text;
            try { text = action.call(); }
            catch (Exception e) {
                // Only the synthetic suite can provide details, never a document provider or YAML parser.
                text = synthetic ? "Local protocol check failed. " + e.getMessage() : "File not imported. Check the file format and 2 MiB limit.";
            }
            final String result = text;
            runOnUiThread(() -> { if (!isDestroyed()) update(result, false); });
        }, "pingrunner-local").start();
    }

    private String inventory(Uri uri) throws Exception {
        if (uri == null || !"content".equals(uri.getScheme())) throw new IOException();
        byte[] data = new byte[LIMIT + 1];
        try (InputStream input = getContentResolver().openInputStream(uri)) {
            if (input == null) throw new IOException();
            int used = 0, count;
            while (used < data.length && (count = input.read(data, used, data.length - used)) > 0) used += count;
            if (used == 0 || used > LIMIT) throw new IOException();
            byte[] body = Arrays.copyOf(data, used);
            try { return Mobile.inspect(body); } finally { Arrays.fill(body, (byte)0); }
        } finally { Arrays.fill(data, (byte)0); }
    }

    static boolean activeVPN(ConnectivityManager cm) {
        for (Network n : cm.getAllNetworks()) {
            NetworkCapabilities cap = cm.getNetworkCapabilities(n);
            if (cap != null && cap.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) return true;
        }
        return false;
    }

    private void review() {
        if (activeVPN(getSystemService(ConnectivityManager.class))) {
            update("Another VPN is active. The lab will not replace it.", false);
            return;
        }
        new AlertDialog.Builder(this).setTitle("Use the VPN slot once?")
            .setMessage("Only continue on an isolated test device. Android can revoke an earlier VPN’s permission. The lab tests its own TCP connection, then stops. No account or peer is used. To recover, stop Pingrunner Lab in Android VPN settings, then reopen and approve the original VPN.")
            .setNegativeButton("Cancel", null).setPositiveButton("Request Android consent", (d, w) -> {
                Intent request = VpnService.prepare(this);
                if (request == null) startTunnel(); else startActivityForResult(request, CONSENT);
            }).show();
    }

    private void startTunnel() {
        update("Testing the isolated app tunnel…", true);
        ResultReceiver result = new ResultReceiver(new Handler(Looper.getMainLooper())) {
            @Override protected void onReceiveResult(int code, Bundle data) {
                if (!isDestroyed()) update(data.getString("status"), false);
            }
        };
        startForegroundService(new Intent(this, EngineService.class).putExtra("result", result));
    }

    @Override protected void onActivityResult(int code, int result, Intent data) {
        super.onActivityResult(code, result, data);
        if (result != RESULT_OK) { update("Cancelled. No test was started.", false); return; }
        if (code == CONSENT) startTunnel();
        if (code == OPEN && data != null) runTest(() -> inventory(data.getData()), false);
    }
}
