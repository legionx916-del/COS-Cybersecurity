package com.isi.launcher;

import android.content.ComponentName;
import android.graphics.drawable.Drawable;

/** One launchable app on this device. */
public class AppEntry {
    public final String label;
    public final String pkg;
    public final ComponentName component;
    public final Drawable icon;
    public final boolean ai;

    public AppEntry(String label, String pkg, ComponentName component, Drawable icon, boolean ai) {
        this.label = label;
        this.pkg = pkg;
        this.component = component;
        this.icon = icon;
        this.ai = ai;
    }

    public String key() {
        return label == null ? "" : label.toLowerCase();
    }
}
