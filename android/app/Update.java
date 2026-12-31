package org.pingrunner.app;

import android.content.Intent;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.content.pm.Signature;
import android.net.Uri;
import android.provider.Settings;
import java.io.File;
import java.util.HashSet;
import java.util.Arrays;
import java.util.function.Consumer;
import org.json.JSONObject;
import org.pingrunner.mobile.Mobile;

/** Native-only, explicit updater. No subscription information enters the release request. */
final class Update {
    private final MainActivity activity;
    private final Consumer<String> reply;
    private JSONObject offer;

    Update(MainActivity activity, Consumer<String> reply) { this.activity=activity; this.reply=reply; }

    private PackageInfo installed() throws PackageManager.NameNotFoundException {
        return activity.getPackageManager().getPackageInfo(activity.getPackageName(), PackageManager.GET_SIGNING_CERTIFICATES);
    }

    void check() {
        Host.queue.execute(() -> {
            try {
                JSONObject result = new JSONObject(Mobile.checkUpdate(installed().versionName));
                Host.main.post(() -> {
                    offer = result.optBoolean("available") ? result : null;
                    answer("update", result);
                });
            } catch (Exception failed) { Host.reply(reply, Host.error("Could not check GitHub releases. Check your connection and try again.")); }
        });
    }

    void download() {
        if (!EngineService.idleForUpdate()) { reply.accept(Host.error("Stop Pingrunner VPN before installing an update. Use local device access.")); return; }
        if (offer == null) { reply.accept(Host.error("Check for updates first.")); return; }
        if (!activity.getPackageManager().canRequestPackageInstalls()) {
            activity.startActivityForResult(new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                Uri.parse("package:"+activity.getPackageName())), MainActivity.INSTALL_PERMISSION);
            return;
        }
        JSONObject selected = offer;
        Host.queue.execute(() -> {
            File saved = null;
            try {
                // Installation can interrupt routing and remote access. Refuse if anything is active.
                JSONObject state = new JSONObject(Host.client(activity.getApplicationContext()).request("{\"version\":1,\"op\":\"state\"}"));
                JSONObject view = state.optJSONObject("state");
                if (view == null || view.optBoolean("running")) {
                    Host.reply(reply, Host.error("Stop Pingrunner VPN before installing an update. Use local device access.")); return;
                }
                File dir = new File(activity.getCacheDir(), "updates");
                if (!dir.isDirectory() && !dir.mkdir()) throw new IllegalStateException();
                PackageInfo before = installed();
                JSONObject downloaded = new JSONObject(Mobile.downloadUpdate(before.versionName, selected.getString("tag"),
                    selected.getString("digest"), dir.getAbsolutePath(), message -> Host.main.post(() -> activity.postMessage(message))));
                if (downloaded.has("error")) {
                    Host.reply(reply, Host.error(downloaded.getString("error"))); return;
                }
                saved = new File(downloaded.getString("path"));
                PackageInfo next = activity.getPackageManager().getPackageArchiveInfo(saved.getAbsolutePath(), PackageManager.GET_SIGNING_CERTIFICATES);
                if (next == null || !before.packageName.equals(next.packageName) ||
                    next.getLongVersionCode() <= before.getLongVersionCode() ||
                    !selected.getString("tag").replaceFirst("^v", "").equals(next.versionName) ||
                    before.signingInfo == null || next.signingInfo == null ||
                    before.signingInfo.getApkContentsSigners().length == 0 || next.signingInfo.getApkContentsSigners().length == 0 ||
                    !new HashSet<Signature>(Arrays.asList(before.signingInfo.getApkContentsSigners())).equals(
                     new HashSet<Signature>(Arrays.asList(next.signingInfo.getApkContentsSigners())))) {
                    saved.delete();
                    Host.reply(reply, Host.error("The APK is not a newer Pingrunner build signed by the same key. Do not uninstall the existing app.")); return;
                }
                Host.main.post(this::install);
            } catch (Exception failed) {
                if (saved != null) saved.delete();
                Host.reply(reply, Host.error("Update download or verification failed. Your existing app is unchanged."));
            }
        });
    }

    private void install() {
        if (activity.isFinishing() || activity.isDestroyed()) return;
        if (!activity.hasWindowFocus() || !EngineService.idleForUpdate()) {
            reply.accept(Host.error("Keep Pingrunner open with the VPN off while updating."));
            return;
        }
        // Let the system installer offer Open. Android can block foreground
        // launches from a completion callback after replacing our process.
        Intent install = new Intent(Intent.ACTION_VIEW)
            .setDataAndType(UpdateProvider.APK, "application/vnd.android.package-archive")
            .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
        try {
            activity.startActivityForResult(install, MainActivity.INSTALL);
        } catch (RuntimeException failed) {
            reply.accept(Host.error("Android could not open its package installer. Your existing app is unchanged."));
        }
    }

    private void answer(String key, JSONObject result) {
        try { reply.accept(new JSONObject().put("version",1).put(key,result).toString()); }
        catch (Exception e) { reply.accept(Host.error("Could not open the update result.")); }
    }
}
