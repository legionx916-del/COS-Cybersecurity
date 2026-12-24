package com.isi.launcher;

import android.content.Context;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.util.TypedValue;
import android.view.View;
import android.view.ViewGroup;
import android.widget.TextView;

/** Small UI helpers so the launcher needs no XML layouts or support libraries. */
public final class Ui {

    public static final int BG = Color.parseColor("#05080A");
    public static final int PANEL = Color.parseColor("#0B1418");
    public static final int PANEL2 = Color.parseColor("#0F1C21");
    public static final int LINE = Color.parseColor("#1B2F36");
    public static final int TEXT = Color.parseColor("#E7F3F1");
    public static final int MUTED = Color.parseColor("#8BA4A6");
    public static final int ACCENT = Color.parseColor("#00E5A0");
    public static final int AMBER = Color.parseColor("#FFB020");

    private Ui() {
    }

    public static int dp(Context context, float value) {
        return (int) (value * context.getResources().getDisplayMetrics().density + 0.5f);
    }

    public static TextView text(Context context, String value, int color, float sp, boolean mono, boolean bold) {
        TextView view = new TextView(context);
        view.setText(value);
        view.setTextColor(color);
        view.setTextSize(TypedValue.COMPLEX_UNIT_SP, sp);
        if (mono) view.setTypeface(Typeface.MONOSPACE, bold ? Typeface.BOLD : Typeface.NORMAL);
        else view.setTypeface(Typeface.DEFAULT, bold ? Typeface.BOLD : Typeface.NORMAL);
        return view;
    }

    public static TextView button(Context context, String value, int textColor, int background, int stroke) {
        TextView view = text(context, value, textColor, 12f, true, true);
        GradientDrawable shape = new GradientDrawable();
        shape.setColor(background);
        shape.setCornerRadius(dp(context, 20));
        shape.setStroke(dp(context, 1), stroke);
        view.setBackground(shape);
        view.setPadding(dp(context, 14), dp(context, 8), dp(context, 14), dp(context, 8));
        view.setGravity(android.view.Gravity.CENTER);
        return view;
    }

    public static GradientDrawable rounded(Context context, int fill, int stroke, float radiusDp) {
        GradientDrawable shape = new GradientDrawable();
        shape.setColor(fill);
        shape.setCornerRadius(dp(context, radiusDp));
        if (stroke != 0) shape.setStroke(dp(context, 1), stroke);
        return shape;
    }

    public static void marginBottom(Context context, View view, float dpValue) {
        ViewGroup.MarginLayoutParams params = (ViewGroup.MarginLayoutParams) view.getLayoutParams();
        if (params == null) return;
        params.bottomMargin = dp(context, dpValue);
        view.setLayoutParams(params);
    }

    public static void marginTop(Context context, View view, float dpValue) {
        ViewGroup.MarginLayoutParams params = (ViewGroup.MarginLayoutParams) view.getLayoutParams();
        if (params == null) return;
        params.topMargin = dp(context, dpValue);
        view.setLayoutParams(params);
    }
}
