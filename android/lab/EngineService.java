package org.pingrunner.lab;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Intent;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.VpnService;
import android.os.Bundle;
import android.os.ParcelFileDescriptor;
import android.os.ResultReceiver;
import java.io.DataInputStream;
import java.io.IOException;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.security.SecureRandom;
import java.util.Arrays;
import org.pingrunner.libbox.CommandServer;
import org.pingrunner.libbox.Libbox;
import org.pingrunner.libbox.OverrideOptions;
import org.pingrunner.libbox.SetupOptions;

/** No user profile reaches this service. libbox writes a snapshot of this fixed test plan. */
public final class EngineService extends VpnService {
    static final String V4 = "192.0.2.44", V6 = "2001:db8::12";
    private static final int PORT = 9366;
    private static final String CONFIG = "{\"log\":{\"disabled\":true},\"inbounds\":[{\"type\":\"tun\",\"tag\":\"lab\",\"stack\":\"gvisor\","
        + "\"mtu\":1400,\"address\":[\"192.0.2.1/30\",\"2001:db8:1::1/126\"],\"dns_mode\":\"disabled\",\"auto_route\":true,"
        + "\"route_address\":[\"" + V4 + "/32\",\"" + V6 + "/128\"]}],\"outbounds\":[{\"type\":\"direct\",\"tag\":\"local\"}],"
        + "\"route\":{\"auto_detect_interface\":true,\"rules\":[{\"inbound\":\"lab\",\"network\":\"tcp\",\"package_name\":\"org.pingrunner.lab\","
        + "\"port\":" + PORT + ",\"ip_cidr\":[\"" + V4 + "/32\",\"" + V6 + "/128\"],\"action\":\"route\",\"outbound\":\"local\","
        + "\"override_address\":\"127.0.0.1\"},{\"action\":\"reject\"}]}}";
    static void validatePlan() throws Exception {
        Libbox.checkConfig(CONFIG);
    }

    private Thread worker;
    private volatile boolean revoked;
    private ParcelFileDescriptor tun;

    @Override public int onStartCommand(Intent intent, int flags, int startId) {
        if (worker != null) return START_NOT_STICKY;
        ResultReceiver result = intent == null ? null : intent.getParcelableExtra("result");
        if (result == null) { stopSelf(); return START_NOT_STICKY; }
        String channel = "test";
        getSystemService(NotificationManager.class).createNotificationChannel(new NotificationChannel(channel, "Local VPN test", NotificationManager.IMPORTANCE_LOW));
        PendingIntent stop = PendingIntent.getActivity(this, 0, new Intent(android.provider.Settings.ACTION_VPN_SETTINGS), PendingIntent.FLAG_IMMUTABLE);
        startForeground(1, new Notification.Builder(this, channel).setSmallIcon(getApplicationInfo().icon)
            .setContentTitle("Pingrunner Lab · testing only this app").setContentText("Open VPN settings to stop").setContentIntent(stop).setOngoing(true).build());
        worker = new Thread(() -> test(result), "pingrunner-tun");
        worker.start();
        return START_NOT_STICKY;
    }

    synchronized int openTunnel(int mtu) throws Exception {
        if (revoked || tun != null || mtu != 1400 || prepare(this) != null || isAlwaysOn() || isLockdownEnabled()) throw new IOException();
        tun = new Builder().setSession("Pingrunner Lab").setMtu(mtu).setMetered(false)
            .addAllowedApplication(getPackageName()).addAddress("192.0.2.1", 30).addAddress("2001:db8:1::1", 126)
            .addRoute(V4, 32).addRoute(V6, 128).establish();
        if (tun == null) throw new IOException();
        return tun.getFd(); // libbox duplicates the descriptor; this service owns the original.
    }

    private synchronized void releaseTunnel() {
        if (tun != null) {
            try { tun.close(); } catch (IOException ignored) { /* revoked by Android */ }
            tun = null;
        }
    }

    private void test(ResultReceiver reply) {
        String outcome = "Test stopped. No tunnel remains.";
        CommandServer engine = null;
        ConnectivityManager cm = getSystemService(ConnectivityManager.class);
        try (ServerSocket sink = new ServerSocket(PORT, 1, InetAddress.getByName("127.0.0.1"))) {
            if (revoked || MainActivity.activeVPN(cm) || prepare(this) != null || isAlwaysOn() || isLockdownEnabled()) {
                outcome = "VPN ownership changed or is managed by Android. Test refused.";
                return;
            }
            SetupOptions setup = new SetupOptions();
            setup.setBasePath(getNoBackupFilesDir().getPath());
            setup.setWorkingPath(getNoBackupFilesDir().getPath());
            setup.setTempPath(getCacheDir().getPath());
            setup.setFixAndroidStack(true);
            setup.setLogMaxLines(16);
            Libbox.setup(setup);
            validatePlan();
            Platform platform = new Platform(this, cm);
            engine = Libbox.newCommandServer(platform, platform);
            // Do not start a command listener. This instance has exactly one immutable plan.
            engine.startOrReloadService(CONFIG, new OverrideOptions());
            Network owned = platform.awaitTunnel();
            sink.setSoTimeout(3500);
            for (String addr : new String[]{V4, V6}) {
                try (Socket request = owned.getSocketFactory().createSocket()) {
                    request.setSoTimeout(3500);
                    request.connect(new InetSocketAddress(addr, PORT), 3500);
                    byte[] nonce = new byte[16], received = new byte[16];
                    new SecureRandom().nextBytes(nonce);
                    request.getOutputStream().write(nonce);
                    try (Socket peer = sink.accept()) {
                        peer.setSoTimeout(3500);
                        new DataInputStream(peer.getInputStream()).readFully(received);
                        if (!Arrays.equals(nonce, received)) throw new IOException();
                        peer.getOutputStream().write(42);
                        if (request.getInputStream().read() != 42) throw new IOException();
                    }
                }
            }
            outcome = "One-app VPN passed: IPv4 and IPv6 reached the local test service and replied. Tunnel closed. No peer was tested.";
        } catch (Exception failed) {
            outcome = "Test failed. Check VPN permission, app attribution and the local test port. No network profile was applied.";
        } finally {
            if (engine != null) engine.close();
            releaseTunnel();
            Bundle data = new Bundle();
            data.putString("status", revoked ? "VPN permission was revoked. Test stopped." : outcome);
            stopForeground(STOP_FOREGROUND_REMOVE);
            stopSelf();
            reply.send(0, data);
        }
    }

    @Override public void onRevoke() {
        revoked = true;
        releaseTunnel();
        super.onRevoke();
    }

    @Override public void onDestroy() {
        revoked = true;
        releaseTunnel();
        super.onDestroy();
    }
}
