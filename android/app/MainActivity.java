package org.pingrunner.app;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.graphics.Insets;
import android.net.Uri;
import android.net.VpnService;
import android.os.Build;
import android.os.Bundle;
import android.provider.Settings;
import android.text.InputType;
import android.view.View;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.view.inputmethod.EditorInfo;
import android.webkit.WebMessage;
import android.webkit.WebMessagePort;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.EditText;
import android.widget.FrameLayout;
import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.util.Collections;
import java.util.HashMap;
import java.util.Map;
import org.json.JSONObject;

public final class MainActivity extends Activity {
    private static final Uri ORIGIN = Uri.parse("https://appassets.androidplatform.net");
    private static final String PAGE = ORIGIN + "/Pingrunner.html";
    private static final int FILE = 1, VPN = 2;
    static final int INSTALL_PERMISSION = 3, INSTALL = 4;
    private WebView browser;
    private WebMessagePort port;
    private JSONObject picking;
    private AlertDialog dialog;
    private Tailnet tailnet;
    private Update updater;
    private boolean busy, starting;

    @Override public void onCreate(Bundle saved) {
        super.onCreate(saved);
        FrameLayout content = new FrameLayout(this);
        content.setBackgroundColor(0xff131422);
        browser = new WebView(this);
        browser.setBackgroundColor(0xff131422);
        browser.setSaveEnabled(false);
        content.addView(browser);
        if (Build.VERSION.SDK_INT >= 35) {
            content.setOnApplyWindowInsetsListener((v, insets) -> {
                Insets bars = insets.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout() | WindowInsets.Type.ime());
                v.setPadding(bars.left, bars.top, bars.right, bars.bottom);
                return WindowInsets.CONSUMED;
            });
        }
        WebSettings settings = browser.getSettings();
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        settings.setBlockNetworkLoads(true);
        settings.setJavaScriptCanOpenWindowsAutomatically(false);
        settings.setSupportMultipleWindows(true);
        settings.setDomStorageEnabled(false);
        settings.setCacheMode(WebSettings.LOAD_NO_CACHE);
        settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        settings.setJavaScriptEnabled(true);
        browser.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) { return true; }
            @Override public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest request) {
                if (request.isForMainFrame() && "GET".equals(request.getMethod()) && PAGE.equals(request.getUrl().toString())) {
                    Map<String, String> headers = new HashMap<>();
                    headers.put("Cache-Control", "no-store");
                    headers.put("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; frame-src 'none'; base-uri 'none'; form-action 'none'; object-src 'none'");
                    try {
                        return new WebResourceResponse("text/html", "utf-8", 200, "OK", headers, getAssets().open("Pingrunner.html"));
                    } catch (IOException missing) {
                        return new WebResourceResponse("text/plain", "utf-8", new ByteArrayInputStream("Offline bundle missing".getBytes(StandardCharsets.UTF_8)));
                    }
                }
                return new WebResourceResponse("text/plain", "utf-8", 403, "Blocked", Collections.emptyMap(), new ByteArrayInputStream(new byte[0]));
            }
            @Override public void onPageFinished(WebView view, String url) {
                if (port != null || view != browser || !PAGE.equals(url) || !PAGE.equals(view.getUrl())) return;
                WebMessagePort[] pair = view.createWebMessageChannel();
                port = pair[0];
                port.setWebMessageCallback(new WebMessagePort.WebMessageCallback() {
                    @Override public void onMessage(WebMessagePort channel, WebMessage message) {
                        if (channel != port) return;
                        if (busy) {
                            channel.postMessage(new WebMessage(Host.error("Wait for the previous request to finish.")));
                            return;
                        }
                        busy = true;
                        String data = message.getData();
                        Host.queue.execute(() -> parse(data));
                    }
                });
                view.postWebMessage(new WebMessage("pingrunner", new WebMessagePort[]{pair[1]}), ORIGIN);
            }
        });
        setContentView(content);
        browser.loadUrl(PAGE);
    }

    private void parse(String data) {
        try {
            if (data == null || data.length() > 16384 || data.getBytes(StandardCharsets.UTF_8).length > 16384) throw new IOException();
            JSONObject input = new JSONObject(data);
            if (!Integer.valueOf(1).equals(input.get("version")) || !(input.get("op") instanceof String)) throw new IOException();
            String op = input.getString("op");
            JSONObject request = new JSONObject().put("version", 1).put("op", op);
            for (String key : new String[]{"revision", "edit", "flow", "id"}) {
                if (input.has(key)) request.put(key, input.get(key));
            }
            if (op.equals("state")) {
                android.net.ConnectivityManager cm = getSystemService(android.net.ConnectivityManager.class);
                request.put("unmetered", !cm.isActiveNetworkMetered());
            }
            Host.main.post(() -> dispatch(op, request));
        } catch (Exception invalid) { Host.reply(this::reply, Host.error("Invalid request. Reopen Pingrunner.")); }
    }

    private void dispatch(String op, JSONObject request) {
        if (port == null) return;
        try {
            switch (op) {
                case "state": case "preview": case "apply": case "cancel": case "explain":
                case "test": case "auto": case "appearance": case "refresh":
                    Host.request(getApplicationContext(), request, null, null, this::reply);
                    break;
                case "file":
                    picking = request;
                    startActivityForResult(new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                        .setType("*/*").putExtra(Intent.EXTRA_LOCAL_ONLY, true), FILE);
                    break;
                case "updateCheck":
                    updater = new Update(this, this::reply); updater.check(); break;
                case "updateDownload":
                    if (updater == null) reply(Host.error("Check for updates first.")); else updater.download(); break;
                case "updateBrowser":
                    // Resolve a general web browser, not a GitHub app link handler.
                    Intent web = new Intent(Intent.ACTION_VIEW, Uri.parse("https://example.org/")).addCategory(Intent.CATEGORY_BROWSABLE);
                    android.content.ComponentName browserApp = web.resolveActivity(getPackageManager());
                    if (browserApp == null) { reply(Host.error("No web browser is available.")); break; }
                    web.setData(Uri.parse("https://github.com/GowangInc/pingrunner/releases/latest/download/Pingrunner-Android-v3.apk"));
                    if (!browserApp.getPackageName().equals("android")) web.setComponent(browserApp);
                    startActivity(web);
                    reply("{\"version\":1,\"opened\":true}");
                    break;
                case "notifications":
                    startActivity(new Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, getPackageName()));
                    reply("{\"version\":1,\"opened\":true}");
                    break;
                case "link": showLink(request); break;
                case "start": starting = true; checkVpn(false); break;
                case "tailnet":
                    tailnet = new Tailnet(this, this::reply);
                    tailnet.open();
                    break;
                case "stop": EngineService.stop(getApplicationContext(), this::reply); break;
                case "verge": reply(Host.error("Verge import is available on desktop only.")); break;
                default: reply(Host.error("Unsupported request."));
            }
        } catch (RuntimeException failed) { reply(Host.error("Android could not open this action.")); }
    }

    private void reply(String result) {
        busy = false;
        picking = null;
        starting = false;
        postMessage(result);
    }

    void postMessage(String result) {
        if (port != null) port.postMessage(new WebMessage(result));
    }

    private void cancel() { reply(Host.error("Cancelled. No changes were made.")); }

    private void showLink(JSONObject request) {
        EditText text = new EditText(this);
        text.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        text.setSingleLine(true);
        text.setSaveEnabled(false);
        text.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS);
        text.setImportantForContentCapture(View.IMPORTANT_FOR_CONTENT_CAPTURE_NO_EXCLUDE_DESCENDANTS);
        text.setImeOptions(EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING | EditorInfo.IME_FLAG_NO_EXTRACT_UI);
        text.setHint("HTTPS subscription link");
        dialog = new AlertDialog.Builder(this).setTitle("Import a private HTTPS link").setView(text)
            .setNegativeButton("Cancel", (d, w) -> cancel()).setOnCancelListener(d -> cancel())
            .setPositiveButton("Import", (d, w) -> {
                String link = text.getText().toString();
                text.getText().clear();
                try {
                    URI uri = new URI(link);
                    if (link.getBytes(StandardCharsets.UTF_8).length > 4096 || !"https".equalsIgnoreCase(uri.getScheme()) || uri.getHost() == null) throw new IOException();
                    Host.request(getApplicationContext(), request, null, link, this::reply);
                } catch (Exception invalid) { reply(Host.error("Enter a valid HTTPS link up to 4096 bytes.")); }
            }).create();
        dialog.getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        dialog.setOnDismissListener(d -> { text.getText().clear(); dialog = null; });
        dialog.show();
    }

    private void checkVpn(boolean afterConsent) {
        Host.queue.execute(() -> {
            boolean available = EngineService.available(getApplicationContext());
            Host.main.post(() -> {
                if (!starting || port == null || isFinishing()) return;
                if (!available) { reply(Host.error(EngineService.BUSY)); return; }
                try {
                    Intent consent = VpnService.prepare(this);
                    if (consent == null) EngineService.launch(getApplicationContext(), this::reply);
                    else if (!afterConsent) startActivityForResult(consent, VPN);
                    else reply(Host.error(EngineService.BUSY));
                } catch (RuntimeException denied) { reply(Host.error(EngineService.BUSY)); }
            });
        });
    }

    @Override protected void onActivityResult(int code, int result, Intent data) {
        super.onActivityResult(code, result, data);
        if (code == FILE && picking != null) {
            Uri uri = data == null ? null : data.getData();
            if (result != RESULT_OK || uri == null) cancel();
            else Host.request(getApplicationContext(), picking, uri, null, this::reply);
        } else if (code == INSTALL_PERMISSION) {
            if (updater == null) {
                android.widget.Toast.makeText(this, "Check for app updates again to continue.", android.widget.Toast.LENGTH_LONG).show();
            } else if (getPackageManager().canRequestPackageInstalls()) updater.download();
            else reply(Host.error("Android did not allow installs from Pingrunner."));
        } else if (code == INSTALL && updater != null) {
            // Only the old process returns here. Successful replacement starts
            // a new process when the user taps Open.
            reply("{\"version\":1,\"update\":{\"installedPrompt\":true}}");
        } else if (code == VPN && starting) {
            if (result != RESULT_OK) cancel(); else checkVpn(true);
        }
    }

    @Override protected void onResume() {
        super.onResume();
        EngineService.notificationSettingsChanged();
    }

    @Override public void onBackPressed() {
        browser.evaluateJavascript("(() => { const x = document.querySelector('dialog[open] [data-act=close]') || document.querySelector('#nav:not([hidden]) button:first-child:not([aria-current])'); if (x) x.click(); return !!x; })()",
            result -> { if (!"true".equals(result)) moveTaskToBack(true); });
    }

    @Override protected void onDestroy() {
        if (dialog != null) dialog.dismiss();
        if (tailnet != null) tailnet.dismiss();
        if (port != null) port.close();
        port = null;
        browser.destroy();
        browser = null;
        super.onDestroy();
    }
}
