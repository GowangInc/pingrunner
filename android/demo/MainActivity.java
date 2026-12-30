package org.pingrunner.demo;

import android.app.Activity;
import android.graphics.Insets;
import android.os.Build;
import android.os.Bundle;
import android.view.WindowInsets;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;
import java.io.IOException;
import java.io.ByteArrayInputStream;
import java.util.Collections;

/** No network permission, native JavaScript interface, file URLs or shared storage. */
public final class MainActivity extends Activity {
    private static final String PAGE = "https://appassets.androidplatform.net/Pingrunner.html";
    private WebView browser;

    @Override public void onCreate(Bundle saved) {
        super.onCreate(saved);
        FrameLayout content = new FrameLayout(this);
        content.setBackgroundColor(0xff131422);
        browser = new WebView(this);
        browser.setBackgroundColor(0xff131422);
        content.addView(browser);
        if (Build.VERSION.SDK_INT >= 35) {
            // WebView draws its own viewport. Inset the parent so the viewport actually shrinks.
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
        settings.setDomStorageEnabled(false);
        settings.setCacheMode(WebSettings.LOAD_NO_CACHE);
        settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        settings.setJavaScriptEnabled(true);
        browser.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                return true;
            }
            @Override public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest request) {
                if (request.isForMainFrame() && "GET".equals(request.getMethod()) && PAGE.equals(request.getUrl().toString())) {
                    try {
                        return new WebResourceResponse("text/html", "utf-8", 200, "OK",
                            Collections.singletonMap("Cache-Control", "no-store"), getAssets().open("Pingrunner.html"));
                    } catch (IOException missing) {
                        return new WebResourceResponse("text/plain", "utf-8", new ByteArrayInputStream("Offline bundle missing".getBytes()));
                    }
                }
                return new WebResourceResponse("text/plain", "utf-8", 403, "Blocked", Collections.emptyMap(), new ByteArrayInputStream(new byte[0]));
            }
        });
        setContentView(content);
        browser.loadUrl(PAGE);
    }

    @Override public void onBackPressed() {
        browser.evaluateJavascript("(() => { const x = document.querySelector('dialog[open] [data-act=close]'); if (x) x.click(); return !!x; })()",
            result -> { if (!"true".equals(result)) moveTaskToBack(true); });
    }

    @Override public void onDestroy() {
        browser.destroy();
        super.onDestroy();
    }
}
