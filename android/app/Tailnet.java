package org.pingrunner.app;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.net.Uri;
import android.text.InputFilter;
import android.text.InputType;
import android.view.WindowManager;
import android.widget.EditText;
import java.util.function.Consumer;
import org.json.JSONArray;
import org.json.JSONObject;
import org.pingrunner.mobile.Client;

/** All inputs to a grant come from a native picker and the current authenticated map. */
final class Tailnet {
    private static final String STATE = "{\"version\":1,\"op\":\"state\"}";
    private final Activity activity;
    private final Consumer<String> reply;
    private AlertDialog dialog;

    Tailnet(Activity activity, Consumer<String> reply) {
        this.activity = activity;
        this.reply = reply;
    }

    void dismiss() {
        if (dialog != null) dialog.dismiss();
    }

    private void present(AlertDialog.Builder builder) {
        if (activity.isDestroyed() || activity.isFinishing()) return;
        dialog = builder.setOnCancelListener(d -> finish()).create();
        dialog.getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        dialog.show();
    }

    private interface Action { void run(Client current) throws Exception; }

    private void change(Action action) {
        Host.queue.execute(() -> {
            try {
                Client current = Host.client(activity.getApplicationContext());
                action.run(current);
                Host.reply(reply, Host.publish(new JSONObject(current.request(STATE))));
            } catch (Exception failed) {
                Host.reply(reply, Host.error("Tailscale change failed. Check secure storage, peer access and the VPN. Verify any saved permission before reconnecting."));
            }
        });
    }

    private void finish() {
        Host.queue.execute(() -> {
            try { Host.reply(reply, Host.client(activity.getApplicationContext()).request(STATE)); }
            catch (Exception failed) { Host.reply(reply, Host.error("Cannot read VPN status.")); }
        });
    }

    void open() {
        Host.queue.execute(() -> {
            try {
                Client current = Host.client(activity.getApplicationContext());
                JSONObject state = new JSONObject(current.request(STATE)).getJSONObject("state");
                if (!state.getBoolean("running")) {
                    Host.reply(reply, Host.error("Start the Android VPN before connecting Tailscale."));
                    return;
                }
                String status = state.optString("tailscale");
                JSONObject info = status.isEmpty() ? null : new JSONObject(current.devices());
                Host.main.post(() -> menu(status, info));
            } catch (Exception failed) { Host.reply(reply, Host.error("Cannot read Tailscale status. Check the VPN and try again.")); }
        });
    }

    private void menu(String status, JSONObject info) {
        AlertDialog.Builder builder = new AlertDialog.Builder(activity);
        if (info == null) {
            present(builder.setTitle("Connect Tailscale?")
                .setMessage("Use this VPN to reach devices on your tailnet. On first sign-in, Pingrunner joins as a new device with its own addresses. It stores its identity separately on this phone. Incoming access starts off. Reconnecting restores any permission you saved.\n\nThis does not run the Tailscale app or use an exit node.")
                .setNegativeButton("Cancel", (d, w) -> finish())
                .setPositiveButton("Connect", (d, w) -> change(current -> Host.join(activity.getApplicationContext(), current))));
            return;
        }
        JSONObject local = info.optJSONObject("Local");
        JSONArray peers = info.optJSONArray("Peers");
        JSONObject grant = info.optJSONObject("Grant");
        int port = grant.optInt("Port");
        String message = "Subscription routing stays on when you disconnect Tailscale.";
        if (local.optJSONArray("IPs") != null) message = label(local) + "\n\n" + message;
        if (port != 0) {
            String peer = grant.optString("Peer");
            if (peers != null) for (int i = 0; i < peers.length(); i++) {
                JSONObject candidate = peers.optJSONObject(i);
                if (peer.equals(candidate.optString("ID"))) { peer = label(candidate); break; }
            }
            message += "\n\nIncoming TCP " + port + (info.optBoolean("Sharing") ? " allowed for " : " saved but inactive for ") + peer;
            builder.setPositiveButton("Revoke access", (d, w) -> change(current -> current.share("", "", 0)));
        } else {
            message += "\n\nIncoming access is off.";
            if (peers != null && peers.length() > 0) {
                builder.setPositiveButton("Allow a peer", (d, w) -> choose(local, peers));
            } else if (status.equals("Online")) message += " No eligible peers are visible.";
        }
        if (status.equals("Sign in")) {
            message += "\n\nSign in at login.tailscale.com in your browser, then return to Pingrunner.";
            builder.setPositiveButton("Sign in", (d, w) -> signIn());
        } else if (status.equals("Connecting")) {
            message += "\n\nIf sign-in is needed, tap Tailscale again when it says Sign in.";
        } else if (status.equals("Approval needed")) message += "\n\nAsk your tailnet administrator to approve this device.";
        else if (status.equals("Locked") || status.equals("Interrupted")) message += "\n\nPrivate traffic is blocked. Check device storage and reconnect.";
        present(builder.setTitle("Tailscale · " + status).setMessage(message)
            .setNegativeButton("Close", (d, w) -> finish())
            .setNeutralButton("Disconnect", (d, w) -> change(Client::leave)));
    }

    private void signIn() {
        Host.queue.execute(() -> {
            try {
                String link = Host.client(activity.getApplicationContext()).signIn();
                if (link.isEmpty()) { finish(); return; }
                Host.main.post(() -> {
                    if (activity.isFinishing() || activity.isDestroyed()) return;
                    try {
                        activity.startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(link)).addCategory(Intent.CATEGORY_BROWSABLE));
                        finish();
                    } catch (RuntimeException failed) { reply.accept(Host.error("No browser could open Tailscale sign-in.")); }
                });
            } catch (Exception failed) { Host.reply(reply, Host.error("Tailscale sign-in is unavailable.")); }
        });
    }

    private String label(JSONObject node) {
        StringBuilder text = new StringBuilder(node.optString("Name"));
        JSONArray ips = node.optJSONArray("IPs");
        if (ips != null) for (int i = 0; i < ips.length(); i++) text.append('\n').append(ips.optString(i));
        return text.toString();
    }

    private void choose(JSONObject local, JSONArray peers) {
        String[] labels = new String[peers.length()];
        for (int i = 0; i < labels.length; i++) labels[i] = label(peers.optJSONObject(i));
        present(new AlertDialog.Builder(activity).setTitle("Choose one device")
            .setItems(labels, (d, index) -> port(local, peers.optJSONObject(index)))
            .setNegativeButton("Cancel", (d, w) -> finish()));
    }

    private void port(JSONObject local, JSONObject peer) {
        EditText input = new EditText(activity);
        input.setInputType(InputType.TYPE_CLASS_NUMBER);
        input.setFilters(new InputFilter[]{new InputFilter.LengthFilter(5)});
        input.setHint("TCP port (1–65535)");
        input.setSaveEnabled(false);
        present(new AlertDialog.Builder(activity).setTitle("Choose a phone service")
            .setMessage("Use an existing service with its own authentication.\n\n" + label(peer))
            .setView(input).setNegativeButton("Cancel", (d, w) -> finish())
            .setPositiveButton("Review", (d, w) -> {
                String text = input.getText().toString();
                int number = text.matches("[0-9]{1,5}") ? Integer.parseInt(text) : 0;
                if (number < 1 || number > 65535) { reply.accept(Host.error("Enter a TCP port from 1 to 65535.")); return; }
                present(new AlertDialog.Builder(activity).setTitle("Allow incoming TCP " + number + "?")
                    .setMessage(label(peer) + "\n\nIf your tailnet policy permits, this device can connect to 127.0.0.1:" + number + " on this phone. The service sees a local connection. This applies to any app listening there, including after reconnecting, until you revoke access.")
                    .setNegativeButton("Cancel", (back, which) -> finish())
                    .setPositiveButton("Allow access", (ok, which) -> change(current -> current.share(local.getString("ID"), peer.getString("ID"), number))));
            }));
    }
}
