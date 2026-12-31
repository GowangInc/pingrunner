package org.pingrunner.app;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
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
    private long sampledAt, lastDown, lastUp;
    private String lastTitle, lastDetail;
    private Client shadeClient;
    private Runnable shadeTick;
    private final BroadcastReceiver visibility = new BroadcastReceiver() {
        @Override public void onReceive(Context context, Intent intent) { updateShadeVisibility(); }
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

    static void notificationSettingsChanged() {
        if (live != null) live.updateShadeVisibility();
    }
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

    private void watchShade(Client current) {
        if (stopping || live != this) return;
        IntentFilter filter = new IntentFilter(Intent.ACTION_SCREEN_ON);
        filter.addAction(Intent.ACTION_SCREEN_OFF);
        filter.addAction(NotificationManager.ACTION_APP_BLOCK_STATE_CHANGED);
        filter.addAction(NotificationManager.ACTION_NOTIFICATION_CHANNEL_BLOCK_STATE_CHANGED);
        if (android.os.Build.VERSION.SDK_INT >= 33) registerReceiver(visibility, filter, Context.RECEIVER_NOT_EXPORTED);
        else registerReceiver(visibility, filter);
        shadeClient = current;
        updateShadeVisibility();
    }

    private void updateShadeVisibility() {
        if (stopping || shadeClient == null) return;
        NotificationManager manager = getSystemService(NotificationManager.class);
        boolean visible = getSystemService(android.os.PowerManager.class).isInteractive()
            && manager.areNotificationsEnabled()
            && manager.getNotificationChannel("vpn").getImportance() != NotificationManager.IMPORTANCE_NONE;
        if (visible == (shadeTick != null)) return;
        if (!visible) {
            shade.removeCallbacks(shadeTick);
            shadeTick = null;
            return;
        }
        sampledAt = 0;
        lastDetail = null;
        Client current = shadeClient;
        shadeTick = new Runnable() {
            @Override public void run() {
                Host.queue.execute(() -> {
                    if (stopping) return;
                    String sample = current.shade();
                    shade.post(() -> {
                        // A sample queued before sleep or Stop must not restart the loop.
                        if (stopping || shadeTick != this || sample.isEmpty()) return;
                        try {
                            boolean active = showShade(new JSONObject(sample));
                            shade.postDelayed(this, active ? 2000 : 5000);
                        } catch (org.json.JSONException invalid) { return; }
                    });
                });
            }
        };
        shade.post(shadeTick);
    }

    private static String rate(long bytes, long elapsed) {
        if (elapsed <= 0 || bytes < 0) return "—";
        double speed = bytes * 1000.0 / elapsed;
        if (speed < 1000) return Math.round(speed) + " B/s";
        if (speed < 1000000) return Math.round(speed / 1000) + " kB/s";
        return String.format(java.util.Locale.ROOT, "%.1f MB/s", speed / 1000000);
    }

    private boolean showShade(JSONObject state) throws org.json.JSONException {
        long now = android.os.SystemClock.elapsedRealtime();
        long elapsed = sampledAt == 0 ? 0 : now - sampledAt;
        long down = state.getLong("down"), up = state.getLong("up");
        long ping = state.getLong("ping");
        String metrics = "Ping " + (ping > 0 ? ping + " ms" : "—")
            + "  ↓ " + rate(down - lastDown, elapsed) + "  ↑ " + rate(up - lastUp, elapsed);
        boolean active = elapsed == 0 || down != lastDown || up != lastUp || state.has("testing");
        sampledAt = now;
        lastDown = down;
        lastUp = up;
        String title = state.getString("name");
        String detail = metrics + "\n" + state.getString("mode");
        if (state.has("testing")) detail += " · " + state.getString("testing");
        if (title.equals(lastTitle) && detail.equals(lastDetail)) return active;
        lastTitle = title;
        lastDetail = detail;
        PendingIntent open = PendingIntent.getActivity(this, 0, new Intent(this, MainActivity.class), PendingIntent.FLAG_IMMUTABLE);
        PendingIntent stop = PendingIntent.getService(this, 0, new Intent(this, EngineService.class).setAction(STOP), PendingIntent.FLAG_IMMUTABLE);
        Notification.Builder shade = new Notification.Builder(this, "vpn").setSmallIcon(getApplicationInfo().icon)
            .setContentTitle(title).setContentText(metrics).setStyle(new Notification.BigTextStyle().bigText(detail))
            .setWhen(state.getLong("started") * 1000).setUsesChronometer(true).setShowWhen(true)
            .setContentIntent(open).addAction(new Notification.Action.Builder((android.graphics.drawable.Icon) null, "Stop", stop).build())
            .setOngoing(true).setOnlyAlertOnce(true);
        getSystemService(NotificationManager.class).notify(1, shade.build());
        return active;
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
                    shade.post(() -> watchShade(current));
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
        if (shadeClient != null) {
            unregisterReceiver(visibility);
            shadeClient = null;
        }
        shade.removeCallbacksAndMessages(null);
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
