package org.pingrunner.app;

import android.net.ConnectivityManager;
import android.net.InetAddresses;
import android.net.LinkAddress;
import android.net.LinkProperties;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.os.Process;
import android.system.OsConstants;
import java.io.IOException;
import java.net.InetSocketAddress;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Iterator;
import java.util.List;
import org.pingrunner.libbox.*;

final class Platform implements PlatformInterface {
    private final EngineService service;
    private final ConnectivityManager cm;
    private volatile ConnectivityManager.NetworkCallback monitor;
    private volatile String tunnel;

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

    private static StringIterator strings(List<String> values) {
        Iterator<String> it = values.iterator();
        return new StringIterator() {
            public int len() { return values.size(); }
            public boolean hasNext() { return it.hasNext(); }
            public String next() { return it.next(); }
        };
    }

    @Override public ConnectionOwner findConnectionOwner(int proto, String src, int srcPort, String dst, int dstPort) throws Exception {
        int uid = cm.getConnectionOwnerUid(proto, new InetSocketAddress(InetAddresses.parseNumericAddress(src), srcPort),
            new InetSocketAddress(InetAddresses.parseNumericAddress(dst), dstPort));
        if (uid < 0 || uid == Process.myUid()) throw new IOException("Unknown connection owner");
        String[] packages = service.getPackageManager().getPackagesForUid(uid);
        if (packages == null || packages.length != 1 || service.getPackageName().equals(packages[0])) throw new IOException("Ambiguous package");
        ConnectionOwner owner = new ConnectionOwner();
        owner.setUserId(uid);
        owner.setAndroidPackageNames(strings(Collections.singletonList(packages[0])));
        return owner;
    }

    private NetworkInterface physical(NetworkCapabilities caps, LinkProperties links) throws IOException {
        if (caps == null || links == null || links.getInterfaceName() == null || links.getInterfaceName().equals(tunnel)
            || caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN) || !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)) return null;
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
            NetworkInterface item = physical(cm.getNetworkCapabilities(network), cm.getLinkProperties(network));
            if (item != null) list.add(item);
        }
        Iterator<NetworkInterface> it = list.iterator();
        return new NetworkInterfaceIterator() {
            public boolean hasNext() { return it.hasNext(); }
            public NetworkInterface next() { return it.next(); }
        };
    }

    @Override public synchronized void startDefaultInterfaceMonitor(InterfaceUpdateListener listener) {
        closeDefaultInterfaceMonitor(null);
        // The service UID is excluded from our VPN. Its default follows Android's actual choice
        // of underlying network, rather than whichever Wi-Fi or cellular callback arrived last.
        monitor = new ConnectivityManager.NetworkCallback() {
            private Network current;
            private NetworkCapabilities caps;
            private LinkProperties links;
            @Override public void onAvailable(Network n) {
                current = n;
                caps = null;
                links = null;
            }
            @Override public void onCapabilitiesChanged(Network n, NetworkCapabilities value) {
                if (!n.equals(current)) return;
                caps = value;
                update();
            }
            @Override public void onLinkPropertiesChanged(Network n, LinkProperties value) {
                if (!n.equals(current)) return;
                links = value;
                update();
            }
            private void update() {
                if (monitor != this || caps == null || links == null) return;
                try {
                    NetworkInterface item = physical(caps, links);
                    if (item != null) {
                        listener.updateDefaultInterface(item.getName(), item.getIndex(), item.getMetered(), false);
                        return;
                    }
                } catch (IOException unavailable) { /* The physical interface disappeared during handoff. */ }
                listener.updateDefaultInterface("", -1, false, false);
            }
            @Override public void onLost(Network n) {
                if (monitor != this || !n.equals(current)) return;
                current = null;
                listener.updateDefaultInterface("", -1, false, false);
            }
        };
        cm.registerDefaultNetworkCallback(monitor);
    }

    @Override public synchronized void closeDefaultInterfaceMonitor(InterfaceUpdateListener listener) {
        ConnectivityManager.NetworkCallback old = monitor;
        monitor = null;
        if (old != null) cm.unregisterNetworkCallback(old);
    }

    private static UnsupportedOperationException denied() { return new UnsupportedOperationException("Unsupported platform operation"); }
    @Override public boolean underNetworkExtension() { return false; }
    @Override public boolean underAppStore() { return false; }
    @Override public boolean includeAllNetworks() { return false; }
    @Override public LocalDNSTransport localDNSTransport() { return null; }
    @Override public WIFIState readWIFIState() { return null; }
    @Override public String tailscaleHostname() { return "pingrunner"; }
    @Override public boolean usePlatformBridge() { return false; }
    @Override public boolean usePlatformShell() { return false; }
    @Override public BridgeSession createBridge(BridgeOptions options) { throw denied(); }
    @Override public void checkPlatformShell() { throw denied(); }
    @Override public ShellSession openShellSession(PlatformUser u, String c, StringIterator e, String term, int r, int cols) { throw denied(); }
    @Override public PlatformUser lookupUser(String name) { throw denied(); }
    @Override public String lookupSFTPServer() { throw denied(); }
    @Override public String readSystemSSHHostKey() { throw denied(); }
    @Override public void sendNotification(Notification notification) { throw denied(); }
    @Override public void cancelNotification(String identifier, int type) { throw denied(); }
    @Override public void startNeighborMonitor(NeighborUpdateListener listener) { throw denied(); }
    @Override public void closeNeighborMonitor(NeighborUpdateListener listener) { throw denied(); }
    @Override public void clearDNSCache() { /* No platform resolver is registered. */ }
}
