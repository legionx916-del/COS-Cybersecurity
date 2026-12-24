package com.isi.launcher;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.ComponentName;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.content.pm.ResolveInfo;
import android.graphics.Typeface;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.Settings;
import android.text.Editable;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.AdapterView;
import android.widget.EditText;
import android.widget.GridView;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.Toast;

import java.text.SimpleDateFormat;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Comparator;
import java.util.Date;
import java.util.List;
import java.util.Locale;
import java.util.regex.Pattern;

/**
 * The ISI home screen.
 *
 * Registers as HOME, lists everything installed, filters to AI apps with one tap, and keeps the ISI
 * bubble available over whatever the user opens next.
 */
public class LauncherActivity extends Activity {

    private static final Pattern AI_LABEL = Pattern.compile(
            "\\b(ai|gpt|chatgpt|llm|ollama|claude|gemini|perplexity|copilot|qwen|deepseek|grok|termux|jan|llama|mistral|whisper|comfy|openai|huggingface|poe|lmstudio|localai)\\b",
            Pattern.CASE_INSENSITIVE);

    private final List<AppEntry> all = new ArrayList<>();
    private final Handler handler = new Handler(Looper.getMainLooper());

    private GridView grid;
    private AppAdapter adapter;
    private EditText search;
    private TextView clock;
    private TextView aiChip;
    private TextView allChip;
    private TextView bubbleChip;
    private boolean aiOnly = false;

    private final Runnable tick = new Runnable() {
        @Override
        public void run() {
            updateClock();
            handler.postDelayed(this, 20000);
        }
    };

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        setContentView(buildUi());
        loadApps();
        askNotificationPermission();
    }

    @Override
    protected void onResume() {
        super.onResume();
        handler.removeCallbacks(tick);
        handler.post(tick);
        syncBubble();
    }

    @Override
    protected void onPause() {
        super.onPause();
        handler.removeCallbacks(tick);
    }

    private View buildUi() {
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setBackgroundColor(Ui.BG);
        root.setPadding(Ui.dp(this, 16), Ui.dp(this, 14), Ui.dp(this, 16), Ui.dp(this, 8));

        LinearLayout header = new LinearLayout(this);
        header.setOrientation(LinearLayout.HORIZONTAL);
        header.setGravity(Gravity.CENTER_VERTICAL);

        LinearLayout titles = new LinearLayout(this);
        titles.setOrientation(LinearLayout.VERTICAL);
        TextView brand = Ui.text(this, "ISI", Ui.ACCENT, 24f, true, true);
        brand.setLetterSpacing(0.08f);
        TextView sub = Ui.text(this, "crewai · autogen · swarm · kernel gate", Ui.MUTED, 10f, true, false);
        titles.addView(brand);
        titles.addView(sub);
        header.addView(titles, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f));

        clock = Ui.text(this, "", Ui.TEXT, 18f, true, true);
        header.addView(clock);

        root.addView(header, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

        search = new EditText(this);
        search.setHint("Search apps");
        search.setHintTextColor(Ui.MUTED);
        search.setTextColor(Ui.TEXT);
        search.setTextSize(14f);
        search.setSingleLine(true);
        search.setBackground(Ui.rounded(this, Ui.PANEL, Ui.LINE, 10));
        search.setPadding(Ui.dp(this, 12), Ui.dp(this, 8), Ui.dp(this, 12), Ui.dp(this, 8));
        LinearLayout.LayoutParams searchParams = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        searchParams.topMargin = Ui.dp(this, 14);
        root.addView(search, searchParams);

        search.addTextChangedListener(new TextWatcher() {
            @Override
            public void beforeTextChanged(CharSequence s, int start, int count, int after) {
            }

            @Override
            public void onTextChanged(CharSequence s, int start, int before, int count) {
                applyFilter();
            }

            @Override
            public void afterTextChanged(Editable s) {
            }
        });

        LinearLayout chips = new LinearLayout(this);
        chips.setOrientation(LinearLayout.HORIZONTAL);
        LinearLayout.LayoutParams chipsParams = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        chipsParams.topMargin = Ui.dp(this, 10);
        root.addView(chips, chipsParams);

        allChip = Ui.button(this, "All apps", Ui.ACCENT, Ui.PANEL2, Ui.ACCENT);
        allChip.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                aiOnly = false;
                styleChips();
                applyFilter();
            }
        });
        chips.addView(allChip);

        aiChip = Ui.button(this, "AI only", Ui.MUTED, Ui.PANEL2, Ui.LINE);
        LinearLayout.LayoutParams aiParams = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        aiParams.leftMargin = Ui.dp(this, 8);
        chips.addView(aiChip, aiParams);
        aiChip.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                aiOnly = true;
                styleChips();
                applyFilter();
            }
        });

        bubbleChip = Ui.button(this, "Bubble", Ui.MUTED, Ui.PANEL2, Ui.LINE);
        LinearLayout.LayoutParams bubbleParams = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        bubbleParams.leftMargin = Ui.dp(this, 8);
        chips.addView(bubbleChip, bubbleParams);
        bubbleChip.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                toggleBubble();
            }
        });

        grid = new GridView(this);
        grid.setNumColumns(4);
        grid.setHorizontalSpacing(Ui.dp(this, 4));
        grid.setVerticalSpacing(Ui.dp(this, 10));
        grid.setStretchMode(GridView.STRETCH_COLUMN_WIDTH);
        grid.setPadding(0, Ui.dp(this, 10), 0, 0);
        grid.setClipToPadding(false);
        adapter = new AppAdapter(this);
        grid.setAdapter(adapter);

        grid.setOnItemClickListener(new AdapterView.OnItemClickListener() {
            @Override
            public void onItemClick(AdapterView<?> parent, View view, int position, long id) {
                launch(adapter.getItem(position));
            }
        });

        grid.setOnItemLongClickListener(new AdapterView.OnItemLongClickListener() {
            @Override
            public boolean onItemLongClick(AdapterView<?> parent, View view, int position, long id) {
                showAppMenu(adapter.getItem(position));
                return true;
            }
        });

        root.addView(grid, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f));

        LinearLayout footer = new LinearLayout(this);
        footer.setOrientation(LinearLayout.HORIZONTAL);
        footer.setGravity(Gravity.CENTER_VERTICAL);

        TextView isi = Ui.button(this, "Open ISI", Ui.BG, Ui.ACCENT, Ui.ACCENT);
        isi.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                startActivity(new Intent(LauncherActivity.this, IsiActivity.class));
            }
        });
        footer.addView(isi, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f));

        TextView launcher = Ui.button(this, "Default launcher", Ui.MUTED, Ui.PANEL2, Ui.LINE);
        LinearLayout.LayoutParams launcherParams = new LinearLayout.LayoutParams(
                0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f);
        launcherParams.leftMargin = Ui.dp(this, 8);
        footer.addView(launcher, launcherParams);
        launcher.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                startActivity(new Intent(Settings.ACTION_HOME_SETTINGS));
            }
        });

        LinearLayout.LayoutParams footerParams = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        footerParams.topMargin = Ui.dp(this, 10);
        root.addView(footer, footerParams);

        return root;
    }

    private void styleChips() {
        allChip.setTextColor(aiOnly ? Ui.MUTED : Ui.ACCENT);
        allChip.setBackground(Ui.rounded(this, Ui.PANEL2, aiOnly ? Ui.LINE : Ui.ACCENT, 20));
        aiChip.setTextColor(aiOnly ? Ui.ACCENT : Ui.MUTED);
        aiChip.setBackground(Ui.rounded(this, Ui.PANEL2, aiOnly ? Ui.ACCENT : Ui.LINE, 20));
    }

    private void updateClock() {
        if (clock != null) {
            clock.setText(new SimpleDateFormat("HH:mm", Locale.getDefault()).format(new Date()));
        }
    }

    private void loadApps() {
        final PackageManager pm = getPackageManager();
        new Thread(new Runnable() {
            @Override
            public void run() {
                Intent intent = new Intent(Intent.ACTION_MAIN, null);
                intent.addCategory(Intent.CATEGORY_LAUNCHER);
                List<ResolveInfo> resolved = pm.queryIntentActivities(intent, 0);
                final List<AppEntry> loaded = new ArrayList<>();

                for (ResolveInfo info : resolved) {
                    if (info.activityInfo == null) continue;
                    String pkg = info.activityInfo.packageName;
                    if (getPackageName().equals(pkg)) continue;
                    CharSequence labelChars = info.loadLabel(pm);
                    String label = labelChars == null ? pkg : labelChars.toString();
                    ComponentName component = new ComponentName(pkg, info.activityInfo.name);
                    boolean ai = AI_LABEL.matcher(label).find() || AI_LABEL.matcher(pkg).find();
                    loaded.add(new AppEntry(label, pkg, component, info.loadIcon(pm), ai));
                }

                Collections.sort(loaded, new Comparator<AppEntry>() {
                    @Override
                    public int compare(AppEntry a, AppEntry b) {
                        return a.label.compareToIgnoreCase(b.label);
                    }
                });

                runOnUiThread(new Runnable() {
                    @Override
                    public void run() {
                        all.clear();
                        all.addAll(loaded);
                        applyFilter();
                    }
                });
            }
        }).start();
    }

    private void applyFilter() {
        String needle = search == null ? "" : search.getText().toString().trim().toLowerCase(Locale.getDefault());
        List<AppEntry> visible = new ArrayList<>();
        for (AppEntry entry : all) {
            if (aiOnly && !entry.ai) continue;
            if (!needle.isEmpty() && !entry.key().contains(needle)) continue;
            visible.add(entry);
        }
        if (adapter != null) adapter.setItems(visible);
    }

    private void launch(AppEntry entry) {
        Intent intent = new Intent(Intent.ACTION_MAIN);
        intent.addCategory(Intent.CATEGORY_LAUNCHER);
        intent.setComponent(entry.component);
        intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_RESET_TASK_IF_NEEDED);
        try {
            startActivity(intent);
        } catch (Exception error) {
            Toast.makeText(this, "Could not open " + entry.label, Toast.LENGTH_SHORT).show();
        }
    }

    private void showAppMenu(final AppEntry entry) {
        new AlertDialog.Builder(this)
                .setTitle(entry.label)
                .setItems(new String[]{"Open", "App info"}, new android.content.DialogInterface.OnClickListener() {
                    @Override
                    public void onClick(android.content.DialogInterface dialog, int which) {
                        if (which == 0) {
                            launch(entry);
                        } else {
                            Intent info = new Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                                    Uri.parse("package:" + entry.pkg));
                            info.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                            startActivity(info);
                        }
                    }
                })
                .show();
    }

    private boolean bubbleAllowed() {
        return Build.VERSION.SDK_INT < Build.VERSION_CODES.M || Settings.canDrawOverlays(this);
    }

    private void toggleBubble() {
        SharedPreferences preferences = getSharedPreferences("isi", MODE_PRIVATE);
        boolean running = OverlayService.isRunning();

        if (running) {
            OverlayService.stop(this);
            preferences.edit().putBoolean("bubble", false).apply();
            syncBubble();
            return;
        }

        if (!bubbleAllowed()) {
            Toast.makeText(this, getString(R.string.overlay_permission), Toast.LENGTH_LONG).show();
            try {
                startActivity(new Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION,
                        Uri.parse("package:" + getPackageName())));
            } catch (Exception ignored) {
                startActivity(new Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION));
            }
            return;
        }

        preferences.edit().putBoolean("bubble", true).apply();
        OverlayService.start(this);
        handler.postDelayed(new Runnable() {
            @Override
            public void run() {
                syncBubble();
            }
        }, 400);
    }

    private void syncBubble() {
        if (bubbleChip == null) return;
        boolean allowed = bubbleAllowed();
        boolean running = OverlayService.isRunning();
        // Without the overlay grant there is no bubble, so the chip asks for it instead of lying.
        bubbleChip.setText(running ? "Bubble on" : allowed ? "Bubble off" : "Allow bubble");
        bubbleChip.setTextColor(running ? Ui.ACCENT : allowed ? Ui.MUTED : Ui.AMBER);
        bubbleChip.setBackground(Ui.rounded(this, Ui.PANEL2, running ? Ui.ACCENT : allowed ? Ui.LINE : Ui.AMBER, 20));
    }

    private void maybeStartBubble() {
        SharedPreferences preferences = getSharedPreferences("isi", MODE_PRIVATE);
        if (preferences.getBoolean("bubble", true) && bubbleAllowed() && !OverlayService.isRunning()) {
            OverlayService.start(this);
        }
    }

    private void askNotificationPermission() {
        if (Build.VERSION.SDK_INT >= 33) {
            try {
                requestPermissions(new String[]{"android.permission.POST_NOTIFICATIONS"}, 11);
            } catch (Exception ignored) {
                // the service still runs; only its notification is suppressed
            }
        }
    }

    @Override
    protected void onStart() {
        super.onStart();
        maybeStartBubble();
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
    }

    @Override
    public void onBackPressed() {
        if (search != null && search.getText().length() > 0) {
            search.setText("");
            return;
        }
        // A home screen does not exit on back; that is the platform's job.
        moveTaskToBack(true);
    }
}
