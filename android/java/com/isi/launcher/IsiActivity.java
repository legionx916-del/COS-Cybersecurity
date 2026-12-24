package com.isi.launcher;

import android.annotation.SuppressLint;
import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.content.SharedPreferences;
import android.graphics.Color;
import android.net.Uri;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.inputmethod.EditorInfo;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

/**
 * The ISI panel.
 *
 * Loads the local ISI interface — the Trinity chat, launcher, kernel console — from whatever address
 * the user configured (loopback by default). If the Termux server is not running it explains exactly
 * what to start instead of showing a browser error page.
 */
public class IsiActivity extends Activity {

    private static final String DEFAULT_URL = "http://127.0.0.1:3000";

    private WebView web;
    private LinearLayout fallback;
    private TextView status;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        setContentView(buildUi());
        load(configuredUrl());
    }

    private String configuredUrl() {
        SharedPreferences preferences = getSharedPreferences("isi", MODE_PRIVATE);
        return preferences.getString("url", DEFAULT_URL);
    }

    /** The configured origin with any trailing slash removed, so a path can be appended once. */
    private String baseUrl() {
        String base = configuredUrl();
        while (base.endsWith("/")) {
            base = base.substring(0, base.length() - 1);
        }
        return base;
    }

    private View buildUi() {
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setBackgroundColor(Ui.BG);

        LinearLayout bar = new LinearLayout(this);
        bar.setOrientation(LinearLayout.HORIZONTAL);
        bar.setGravity(Gravity.CENTER_VERTICAL);
        bar.setBackgroundColor(Ui.PANEL);
        bar.setPadding(Ui.dp(this, 14), Ui.dp(this, 10), Ui.dp(this, 14), Ui.dp(this, 10));

        TextView title = Ui.text(this, "ISI", Ui.ACCENT, 15f, true, true);
        title.setLetterSpacing(0.12f);
        bar.addView(title, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f));

        status = Ui.text(this, "local", Ui.MUTED, 10f, true, false);
        bar.addView(status);

        TextView reload = Ui.button(this, "Reload", Ui.MUTED, Ui.PANEL2, Ui.LINE);
        LinearLayout.LayoutParams reloadParams = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        reloadParams.leftMargin = Ui.dp(this, 8);
        bar.addView(reload, reloadParams);
        reload.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                load(configuredUrl());
            }
        });

        TextView tesseract = Ui.button(this, "Tesseract", Ui.MUTED, Ui.PANEL2, Ui.LINE);
        LinearLayout.LayoutParams tesseractParams = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        tesseractParams.leftMargin = Ui.dp(this, 6);
        bar.addView(tesseract, tesseractParams);
        tesseract.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                load(baseUrl() + "/tesseract");
            }
        });

        TextView change = Ui.button(this, "URL", Ui.MUTED, Ui.PANEL2, Ui.LINE);
        LinearLayout.LayoutParams changeParams = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        changeParams.leftMargin = Ui.dp(this, 6);
        bar.addView(change, changeParams);
        change.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                askUrl();
            }
        });

        root.addView(bar, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

        FrameLayout content = new FrameLayout(this);
        root.addView(content, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f));

        web = new WebView(this);
        web.setBackgroundColor(Ui.BG);
        configureWeb();
        content.addView(web, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));

        fallback = buildFallback();
        fallback.setVisibility(View.GONE);
        content.addView(fallback, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));

        return root;
    }

    @SuppressLint("SetJavaScriptEnabled")
    private void configureWeb() {
        WebSettings settings = web.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setLoadWithOverviewMode(true);
        settings.setUseWideViewPort(true);
        settings.setCacheMode(WebSettings.LOAD_NO_CACHE);

        web.setWebViewClient(new WebViewClient() {
            @Override
            public void onPageFinished(WebView view, String url) {
                fallback.setVisibility(View.GONE);
                status.setText("local");
                status.setTextColor(Ui.MUTED);
            }

            @Override
            public void onReceivedError(WebView view, WebResourceRequest request, WebResourceError error) {
                if (request != null && request.isForMainFrame()) {
                    showFallback();
                }
            }

            @Override
            @SuppressWarnings("deprecation")
            public void onReceivedError(WebView view, int errorCode, String description, String failingUrl) {
                showFallback();
            }
        });
    }

    private LinearLayout buildFallback() {
        ScrollView scroll = new ScrollView(this);
        LinearLayout box = new LinearLayout(this);
        box.setOrientation(LinearLayout.VERTICAL);
        box.setBackgroundColor(Ui.BG);
        box.setPadding(Ui.dp(this, 20), Ui.dp(this, 28), Ui.dp(this, 20), Ui.dp(this, 20));

        TextView heading = Ui.text(this, "The ISI server is not answering", Ui.TEXT, 19f, false, true);
        box.addView(heading);

        TextView body = Ui.text(this,
                "ISI runs on this phone. Start it in Termux, then reload:\n\n"
                        + "cd ~/cos-cybersecurity-isi\n"
                        + "./scripts/termux-start.sh\n\n"
                        + "The launcher, the Trinity chat and the kernel console all load from that one process. "
                        + "No account, no key, nothing leaves the device.",
                Ui.MUTED, 12.5f, false, false);
        body.setLineSpacing(Ui.dp(this, 3), 1f);
        LinearLayout.LayoutParams bodyParams = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        bodyParams.topMargin = Ui.dp(this, 10);
        box.addView(body, bodyParams);

        TextView retry = Ui.button(this, "Retry", Ui.BG, Ui.ACCENT, Ui.ACCENT);
        LinearLayout.LayoutParams retryParams = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        retryParams.topMargin = Ui.dp(this, 18);
        box.addView(retry, retryParams);
        retry.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                load(configuredUrl());
            }
        });

        TextView termux = Ui.button(this, "Open Termux", Ui.MUTED, Ui.PANEL2, Ui.LINE);
        LinearLayout.LayoutParams termuxParams = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        termuxParams.topMargin = Ui.dp(this, 10);
        box.addView(termux, termuxParams);
        termux.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                openTermux();
            }
        });

        TextView url = Ui.button(this, "Change address", Ui.MUTED, Ui.PANEL2, Ui.LINE);
        LinearLayout.LayoutParams urlParams = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        urlParams.topMargin = Ui.dp(this, 10);
        box.addView(url, urlParams);
        url.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                askUrl();
            }
        });

        scroll.addView(box, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

        LinearLayout wrapper = new LinearLayout(this);
        wrapper.setOrientation(LinearLayout.VERTICAL);
        wrapper.addView(scroll, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        return wrapper;
    }

    private void showFallback() {
        fallback.setVisibility(View.VISIBLE);
        status.setText("offline");
        status.setTextColor(Ui.AMBER);
    }

    private void load(String url) {
        fallback.setVisibility(View.GONE);
        status.setText("loading");
        status.setTextColor(Ui.MUTED);
        try {
            web.loadUrl(url);
        } catch (Exception error) {
            showFallback();
        }
    }

    private void askUrl() {
        final EditText input = new EditText(this);
        input.setText(configuredUrl());
        input.setTextColor(Ui.TEXT);
        input.setHintTextColor(Ui.MUTED);
        input.setHint(DEFAULT_URL);
        input.setSingleLine(true);
        input.setImeOptions(EditorInfo.IME_ACTION_DONE);
        input.setPadding(Ui.dp(this, 12), Ui.dp(this, 10), Ui.dp(this, 12), Ui.dp(this, 10));

        new AlertDialog.Builder(this)
                .setTitle("ISI address")
                .setView(input)
                .setPositiveButton("Save", new android.content.DialogInterface.OnClickListener() {
                    @Override
                    public void onClick(android.content.DialogInterface dialog, int which) {
                        String value = input.getText().toString().trim();
                        if (value.isEmpty()) value = DEFAULT_URL;
                        getSharedPreferences("isi", MODE_PRIVATE).edit().putString("url", value).apply();
                        load(value);
                    }
                })
                .setNegativeButton("Cancel", null)
                .show();
    }

    private void openTermux() {
        Intent termux = getPackageManager().getLaunchIntentForPackage("com.termux");
        if (termux != null) {
            startActivity(termux);
            return;
        }
        Toast.makeText(this, "Termux is not installed. Install it, then run scripts/termux-start.sh.", Toast.LENGTH_LONG).show();
        try {
            startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse("https://termux.dev")));
        } catch (Exception ignored) {
            // nothing else to open
        }
    }

    @Override
    public void onBackPressed() {
        if (web != null && web.canGoBack()) {
            web.goBack();
            return;
        }
        super.onBackPressed();
    }
}
