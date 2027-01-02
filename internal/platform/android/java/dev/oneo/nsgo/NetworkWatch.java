package dev.oneo.nsgo;

import android.content.Context;
import android.net.ConnectivityManager;
import android.net.LinkProperties;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.util.Log;
import java.net.InetAddress;
import java.util.ArrayList;
import java.util.List;
import java.util.function.Consumer;

/**
 * Follows the default route's connectivity and DNS servers for an engine while its process runs, as Go outside the runtime has no system resolver to ask. It holds the application's context and the engine, never a view: the system keeps the callback, and all it reaches, until stop. Both reports need ACCESS_NETWORK_STATE.
 */
final class NetworkWatch extends ConnectivityManager.NetworkCallback {
    private final ConnectivityManager connectivity;
    private final Runnable changed;
    private final Consumer<List<String>> dns;
    private volatile int flags;

    private NetworkWatch(ConnectivityManager connectivity, Runnable changed, Consumer<List<String>> dns) {
        this.connectivity = connectivity;
        this.changed = changed;
        this.dns = dns;
    }

    /** Starts following the default network, calling changed once flags changed and dns with the servers' addresses, both on the system's connectivity thread; null where the app may not. */
    static NetworkWatch start(Context application, Runnable changed, Consumer<List<String>> dns) {
        ConnectivityManager connectivity = application.getSystemService(ConnectivityManager.class);
        if (connectivity == null) return null;
        NetworkWatch watch = new NetworkWatch(connectivity, changed, dns);
        try {
            Network n = connectivity.getActiveNetwork();
            watch.flags = flags(n == null ? null : connectivity.getNetworkCapabilities(n));
            connectivity.registerDefaultNetworkCallback(watch);
        } catch (SecurityException e) {
            Log.w("nsgo", "the app cannot read its network state or DNS without ACCESS_NETWORK_STATE", e);
            return null;
        }
        return watch;
    }

    void stop() {
        connectivity.unregisterNetworkCallback(this);
    }

    /** The known, online and expensive bits of the environment's second flag byte. */
    int flags() {
        return flags;
    }

    private static int flags(NetworkCapabilities caps) {
        boolean online = caps != null && caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
                && caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED);
        return 8 | (online ? 16 : 0)
                | (online && !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED) ? 32 : 0);
    }

    private void take(int now) {
        if (flags == now) return;
        flags = now;
        changed.run();
    }

    @Override
    public void onCapabilitiesChanged(Network n, NetworkCapabilities caps) {
        take(flags(caps));
    }

    @Override
    public void onLost(Network n) {
        take(flags(null));
    }

    @Override
    public void onLinkPropertiesChanged(Network n, LinkProperties properties) {
        List<String> servers = new ArrayList<>();
        for (InetAddress server : properties.getDnsServers()) servers.add(server.getHostAddress());
        dns.accept(servers);
    }
}
