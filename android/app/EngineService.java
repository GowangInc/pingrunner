package org.pingrunner.app;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.VpnService;
import android.os.ParcelFileDescriptor;
import android.os.UserManager;
import android.provider.Settings;
import java.io.IOException;
import java.net.InetAddress;
import java.net.NetworkInterface;
import java.util.Enumeration;
import java.util.function.Consumer;
import org.json.JSONObject;
import org.pingrunner.mobile.Client;

public final class EngineService extends VpnService {
    private static final String START = "org.pingrunner.app.START", STOP = "org.pingrunner.app.STOP";
    static final String BUSY = "Check Android VPN settings. Disconnect other VPNs, including Tailscale, and disable always-on VPN and lockdown before starting.";
    // Only the main thread hands an explicit, in-process start request to the service.
    private static Consumer<String> pending;
    private static EngineService live;
    private volatile boolean stopping;
    private ParcelFileDescriptor tun;
    private Platform platform;
    private final android.os.Handler shade = new android.os.Handler(android.os.Looper.getMainLooper());
    // The engine resolves names and tests on its own schedule; this only mirrors what the app shows.
    private final Runnable shadeTick = new Runnable() {
        @Override public void run() {
            if (live != EngineService.this || stopping) return;
            refreshShade();
            shade.postDelayed(this, SHADE_INTERVAL_MS);
        }
    };

    // Called only on the main thread; another app’s VPN need not be stopped for an update.
    static boolean idleForUpdate() { return live == null && pending == null; }

    static boolean available(Context context) {
        try {
            if (context.getSystemService(UserManager.class).hasUserRestriction(UserManager.DISALLOW_CONFIG_VPN)) return false;
            try {
                String always = Settings.Secure.getString(context.getContentResolver(), "always_on_vpn_app");
                if ((always != null && !always.isEmpty()) || Settings.Secure.getInt(context.getContentResolver(), "always_on_vpn_lockdown", 0) != 0) return false;
            } catch (SecurityException restricted) {
                // Newer releases hide other apps' secure settings. Android enforces ownership at prepare/establish.
            }
            ConnectivityManager cm = context.getSystemService(ConnectivityManager.class);
            for (Network n : cm.getAllNetworks()) {
                NetworkCapabilities caps = cm.getNetworkCapabilities(n);
                if (caps != null && caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) return false;
            }
            // Split VPNs may exclude this UID, including a Tailscale route used for remote access.
            Enumeration<NetworkInterface> devices = NetworkInterface.getNetworkInterfaces();
            while (devices != null && devices.hasMoreElements()) {
                NetworkInterface device = devices.nextElement();
                String name = device.getName();
                if ((name.startsWith("tun") || name.startsWith("tailscale")) && device.isUp()) return false;
            }
            return true;
        } catch (Exception unavailable) { return false; }
    }

    private static final long SHADE_INTERVAL_MS = 5000;
    static void launch(Context app, Consumer<String> receiver) {
        if (live != null || pending != null) {
            receiver.accept(Host.error("A VPN session is already active or changing. Check its status."));
            return;
        }
        pending = receiver;
        try {
            if (app.startForegroundService(new Intent(app, EngineService.class).setAction(START)) == null) throw new IllegalStateException();
        } catch (RuntimeException failed) {
            pending = null;
            receiver.accept(Host.error("Android could not start the VPN service. Reopen Pingrunner and try again."));
        }
    }

    static void stop(Context app, Consumer<String> receiver) {
        if (pending != null) {
            Consumer<String> cancelled = pending;
            pending = null;
            cancelled.accept(Host.error("VPN start cancelled."));
        }
        if (live != null && !live.stopping) live.shutdown(receiver);
        else Host.queue.execute(() -> Host.reply(receiver, Host.stop(app)));
    }

    @Override public int onStartCommand(Intent intent, int flags, int startId) {
        String action = intent == null ? null : intent.getAction();
        if (STOP.equals(action)) {
            if (live == this) shutdown(null); else stopSelf(startId);
            return START_NOT_STICKY;
        }
        if (!START.equals(action) || pending == null || live != null) {
            if (live == null) stopSelf(startId);
            return START_NOT_STICKY;
        }
        Consumer<String> receiver = pending;
        pending = null;
        try {
            String channel = "vpn";
            getSystemService(NotificationManager.class).createNotificationChannel(new NotificationChannel(channel, "VPN session", NotificationManager.IMPORTANCE_LOW));
            PendingIntent open = PendingIntent.getActivity(this, 0, new Intent(this, MainActivity.class), PendingIntent.FLAG_IMMUTABLE);
            PendingIntent stop = PendingIntent.getService(this, 0, new Intent(this, EngineService.class).setAction(STOP), PendingIntent.FLAG_IMMUTABLE);
            startForeground(1, new Notification.Builder(this, channel).setSmallIcon(getApplicationInfo().icon)
                .setContentTitle("Pingrunner VPN").setContentText("Starting").setContentIntent(open)
                .addAction(new Notification.Action.Builder((android.graphics.drawable.Icon) null, "Stop", stop).build())
                .setOngoing(true).build());
        } catch (RuntimeException failed) {
            stopSelf(startId);
            receiver.accept(Host.error("Android refused the foreground VPN service. Check VPN permission."));
            return START_NOT_STICKY;
        }
        live = this;
        Host.queue.execute(() -> startEngine(receiver));
        return START_NOT_STICKY;
    }

    // Keeps the shade useful without opening the app: which server, which mode, how long.
    // Requests use the exact engine contract: version 1, known fields only.
    private static final String STATE_REQUEST = "{\"version\":1,\"op\":\"state\"}";

    private void refreshShade() {
        try {
            Host.request(this, new JSONObject(STATE_REQUEST), null, null, reply -> {
                if (stopping) return;
                try {
                    JSONObject state = new JSONObject(reply).getJSONObject("state");
                    if (!state.getBoolean("running")) return;
                    showShade(shadeDetail(state));
                } catch (org.json.JSONException stale) { /* The session ended between polls; the next tick is the arbiter. */ }
            });
        } catch (org.json.JSONException never) { return; }
    }

    private String shadeDetail(JSONObject state) {
        if (state.optBoolean("expired")) return "Subscription expired · renew in Pingrunner";
        JSONObject current = state.optJSONObject("current");
        if (current != null && current.optBoolean("blocked")) return "Blocked · " + current.optString("reason");
        String name = serverName(state, current == null ? "" : current.optString("server"));
        if (name.isEmpty()) name = pickSelection(state);
        String testing = state.optBoolean("testing") ? "Testing " + state.optInt("finished") + "/" + state.optInt("total") + " · " : "";
        return testing + (name.isEmpty() ? "Default server" : name) + " · " + state.optString("mode") + " · " + uptime(state.optLong("started"));
    }

    // current.server is a node ID; the human-readable name lives in the servers list.
    private static String serverName(JSONObject state, String id) {
        if (id.isEmpty()) return "";
        org.json.JSONArray servers = state.optJSONArray("servers");
        if (servers != null) for (int i = 0; i < servers.length(); i++) {
            JSONObject s = servers.optJSONObject(i);
            if (s != null && id.equals(s.optString("id"))) return s.optString("name");
        }
        return "";
    }

    private static String pickSelection(JSONObject state) {
        String selection = state.optString("selection");
        if (selection.startsWith("server:") || selection.startsWith("fav:")) {
            String name = serverName(state, selection.substring(selection.indexOf(':') + 1));
            if (!name.isEmpty()) return name;
        }
        if (selection.startsWith("region:")) {
            String region = selection.substring("region:".length());
            JSONObject leaders = state.optJSONObject("leaders");
            String winner = leaders == null ? "" : serverName(state, leaders.optString(region));
            if (!winner.isEmpty()) return winner + " · fastest in " + region;
            if (!region.isEmpty()) return region + " · fastest favorite";
        }
        return "Default server";
    }

    private static String uptime(long started) {
        if (started <= 0) return "just now";
        long seconds = Math.max(0, System.currentTimeMillis() / 1000 - started);
        return String.format("%02d:%02d:%02d", seconds / 3600, seconds / 60 % 60, seconds % 60);
    }

    private void showShade(String detail) {
        PendingIntent open = PendingIntent.getActivity(this, 0, new Intent(this, MainActivity.class), PendingIntent.FLAG_IMMUTABLE);
        PendingIntent stop = PendingIntent.getService(this, 0, new Intent(this, EngineService.class).setAction(STOP), PendingIntent.FLAG_IMMUTABLE);
        Notification.Builder shade = new Notification.Builder(this, "vpn").setSmallIcon(getApplicationInfo().icon)
            .setContentTitle("Pingrunner VPN").setContentText(detail).setStyle(new Notification.BigTextStyle().bigText(detail))
            .setContentIntent(open).addAction(new Notification.Action.Builder((android.graphics.drawable.Icon) null, "Stop", stop).build())
            .setOngoing(true).setOnlyAlertOnce(true);
        getSystemService(NotificationManager.class).notify(1, shade.build());
    }

    private boolean canEstablish() {
        return !stopping && available(this) && prepare(this) == null && !isAlwaysOn() && !isLockdownEnabled();
    }

    private void startEngine(Consumer<String> receiver) {
        boolean attempted = false;
        String reply = Host.error(BUSY);
        try {
            Client current = Host.client(this);
            if (canEstablish()) {
                platform = new Platform(this, getSystemService(ConnectivityManager.class));
                attempted = true;
                JSONObject response = new JSONObject(current.start(platform));
                reply = Host.publish(response);
                if (!stopping && response.optString("error").isEmpty() && response.getJSONObject("state").getBoolean("running")) {
                    Host.reply(receiver, reply);
                    shade.post(shadeTick);
                    return;
                }
                if (stopping) reply = Host.error("VPN start cancelled.");
            }
        } catch (Exception failed) { reply = Host.error("Could not start the VPN. Check Android VPN settings and the active profile."); }
        if (attempted && !stopping) Host.stop(this);
        final String result = reply;
        Host.main.post(() -> {
            if (!stopping) finishSession();
            receiver.accept(result);
        });
    }

    synchronized int openTunnel(int mtu) throws Exception {
        if (tun != null || mtu != 1400 || !canEstablish()) throw new IOException();
        byte[] address = {(byte) 172, 30, (byte) 255, 1};
        InetAddress local = InetAddress.getByAddress(address);
        address[3] = 2;
        tun = new Builder().setSession("Pingrunner").setMtu(mtu)
            .addDisallowedApplication(getPackageName()).addAddress(local, 30).addAddress("fdfe:dcba:9876::1", 126)
            .addDnsServer(InetAddress.getByAddress(address)).addRoute(InetAddress.getByAddress(new byte[4]), 0)
            .addRoute(InetAddress.getByAddress(new byte[16]), 0).establish();
        if (tun == null || stopping) throw new IOException();
        return tun.getFd(); // Go duplicates this descriptor; Android retains the original until teardown.
    }

    private synchronized void closeTunnel() {
        if (tun == null) return;
        try { tun.close(); } catch (IOException alreadyRevoked) { /* Android closed the VPN. */ }
        tun = null;
    }

    private void shutdown(Consumer<String> receiver) {
        if (stopping) return;
        stopping = true;
        Host.queue.execute(() -> {
            String result = Host.stop(this);
            Host.main.post(() -> {
                finishSession();
                if (receiver != null) receiver.accept(result);
            });
        });
    }

    private void finishSession() {
        stopping = true;
        shade.removeCallbacksAndMessages(null);
        closeTunnel();
        if (platform != null) platform.closeDefaultInterfaceMonitor(null);
        if (live == this) {
            live = null;
            stopForeground(STOP_FOREGROUND_REMOVE);
            stopSelf();
        }
    }

    @Override public void onRevoke() { Host.main.post(() -> shutdown(null)); }

    @Override public void onDestroy() {
        if (live == this) shutdown(null);
        super.onDestroy();
    }
}
