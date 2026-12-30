package org.pingrunner.lab;

import android.net.ConnectivityManager;
import android.net.LinkAddress;
import android.net.LinkProperties;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.NetworkRequest;
import android.system.OsConstants;
import java.io.IOException;
import java.net.InetSocketAddress;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Iterator;
import java.util.List;
import java.util.concurrent.ArrayBlockingQueue;
import java.util.concurrent.TimeUnit;
import org.pingrunner.libbox.*;

/** libbox gets no shell, bridge, system proxy, debug, DNS or account authority. */
final class Platform implements PlatformInterface, CommandServerHandler {
    private final EngineService service;
    private final ConnectivityManager cm;
    private volatile String tunnel;
    private ConnectivityManager.NetworkCallback monitor;

    Platform(EngineService service, ConnectivityManager cm) {
        this.service = service;
        this.cm = cm;
    }

    @Override public int openTun(TunOptions options) throws Exception { return service.openTunnel(options.getMTU()); }
    @Override public void registerMyInterface(String name) { tunnel = name; }
    @Override public boolean usePlatformAutoDetectInterfaceControl() { return true; }
    @Override public void autoDetectInterfaceControl(int fd) throws Exception {
        if (!service.protect(fd)) throw new IOException("Cannot protect outbound socket");
    }

    Network awaitTunnel() throws Exception {
        ArrayBlockingQueue<Network> ready = new ArrayBlockingQueue<>(1);
        ConnectivityManager.NetworkCallback callback = new ConnectivityManager.NetworkCallback() {
            @Override public void onLinkPropertiesChanged(Network n, LinkProperties links) {
                if (tunnel != null && tunnel.equals(links.getInterfaceName())) ready.offer(n);
            }
        };
        NetworkRequest request = new NetworkRequest.Builder().removeCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
            .addTransportType(NetworkCapabilities.TRANSPORT_VPN).build();
        cm.registerNetworkCallback(request, callback);
        try {
            Network n = ready.poll(5, TimeUnit.SECONDS);
            if (n == null) throw new IOException("No matching VPN network");
            return n;
        } finally { cm.unregisterNetworkCallback(callback); }
    }

    private static StringIterator strings(List<String> values) {
        Iterator<String> it = values.iterator();
        return new StringIterator() {
            public int len() { return values.size(); }
            public boolean hasNext() { return it.hasNext(); }
            public String next() { return it.next(); }
        };
    }

    @Override public ConnectionOwner findConnectionOwner(int proto, String src, int srcPort, String dst, int dstPort) throws Exception {
        int uid = cm.getConnectionOwnerUid(proto, new InetSocketAddress(src, srcPort), new InetSocketAddress(dst, dstPort));
        if (uid != android.os.Process.myUid()) throw new IOException("Unknown or unrelated connection");
        String[] packages = service.getPackageManager().getPackagesForUid(uid);
        if (packages == null || packages.length != 1 || !service.getPackageName().equals(packages[0])) throw new IOException("Ambiguous package");
        ConnectionOwner owner = new ConnectionOwner();
        owner.setUserId(uid);
        owner.setAndroidPackageNames(strings(Arrays.asList(packages)));
        return owner;
    }

    private NetworkInterface physical(Network network) throws IOException {
        NetworkCapabilities caps = cm.getNetworkCapabilities(network);
        LinkProperties links = cm.getLinkProperties(network);
        if (caps == null || links == null || links.getInterfaceName() == null || caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) return null;
        java.net.NetworkInterface nic = java.net.NetworkInterface.getByName(links.getInterfaceName());
        if (nic == null || !nic.isUp() || nic.isLoopback()) return null;
        NetworkInterface item = new NetworkInterface();
        item.setIndex(nic.getIndex());
        item.setName(nic.getName());
        item.setMTU(nic.getMTU());
        item.setFlags(OsConstants.IFF_UP | OsConstants.IFF_RUNNING | (nic.supportsMulticast() ? OsConstants.IFF_MULTICAST : 0));
        item.setMetered(!caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED));
        item.setType(caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) ? Libbox.InterfaceTypeWIFI :
            caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) ? Libbox.InterfaceTypeCellular :
            caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) ? Libbox.InterfaceTypeEthernet : Libbox.InterfaceTypeOther);
        List<String> addresses = new ArrayList<>();
        for (LinkAddress link : links.getLinkAddresses()) {
            String address = link.getAddress().getHostAddress().split("%", 2)[0];
            addresses.add(address + "/" + link.getPrefixLength());
        }
        item.setAddresses(strings(addresses));
        return item;
    }

    @Override public NetworkInterfaceIterator getInterfaces() throws Exception {
        List<NetworkInterface> list = new ArrayList<>();
        for (Network network : cm.getAllNetworks()) {
            NetworkInterface item = physical(network);
            if (item != null) list.add(item);
        }
        Iterator<NetworkInterface> it = list.iterator();
        return new NetworkInterfaceIterator() {
            public boolean hasNext() { return it.hasNext(); }
            public NetworkInterface next() { return it.next(); }
        };
    }

    @Override public void startDefaultInterfaceMonitor(InterfaceUpdateListener listener) {
        monitor = new ConnectivityManager.NetworkCallback() {
            private Network current;
            @Override public void onLinkPropertiesChanged(Network n, LinkProperties links) {
                try {
                    NetworkInterface item = physical(n);
                    if (item != null) {
                        current = n;
                        listener.updateDefaultInterface(item.getName(), item.getIndex(), item.getMetered(), false);
                    }
                } catch (IOException e) { onLost(n); }
            }
            @Override public void onLost(Network n) {
                if (n.equals(current)) {
                    current = null;
                    listener.updateDefaultInterface("", -1, false, false);
                }
            }
        };
        cm.registerNetworkCallback(new NetworkRequest.Builder().addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
            .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET).build(), monitor);
    }

    @Override public void closeDefaultInterfaceMonitor(InterfaceUpdateListener listener) {
        if (monitor != null) cm.unregisterNetworkCallback(monitor);
        monitor = null;
    }

    private static UnsupportedOperationException denied() { return new UnsupportedOperationException("Outside lab scope"); }
    @Override public boolean underNetworkExtension() { return false; }
    @Override public boolean underAppStore() { return false; }
    @Override public boolean includeAllNetworks() { return false; }
    @Override public LocalDNSTransport localDNSTransport() { return null; }
    @Override public WIFIState readWIFIState() { return null; }
    @Override public String tailscaleHostname() { return "pingrunner-lab"; }
    @Override public boolean usePlatformBridge() { return false; }
    @Override public boolean usePlatformShell() { return false; }
    @Override public BridgeSession createBridge(BridgeOptions options) { throw denied(); }
    @Override public void checkPlatformShell() { throw denied(); }
    @Override public ShellSession openShellSession(PlatformUser u, String c, StringIterator e, String term, int r, int cols) { throw denied(); }
    @Override public PlatformUser lookupUser(String name) { throw denied(); }
    @Override public String lookupSFTPServer() { throw denied(); }
    @Override public String readSystemSSHHostKey() { throw denied(); }
    @Override public int connectSSHAgent() { throw denied(); }
    @Override public void triggerNativeCrash() { throw denied(); }
    @Override public void serviceReload() { throw denied(); }
    @Override public void serviceStop() { service.onRevoke(); }
    @Override public SystemProxyStatus getSystemProxyStatus() { return new SystemProxyStatus(); }
    @Override public void setSystemProxyEnabled(boolean enabled) { throw denied(); }
    @Override public void sendNotification(Notification notification) { throw denied(); }
    @Override public void cancelNotification(String identifier, int type) { throw denied(); }
    @Override public void startNeighborMonitor(NeighborUpdateListener listener) { throw denied(); }
    @Override public void closeNeighborMonitor(NeighborUpdateListener listener) { throw denied(); }
    @Override public void clearDNSCache() { /* No platform resolver is registered. */ }
    @Override public void writeDebugMessage(String message) { /* Debug output must not leave libbox. */ }
}
