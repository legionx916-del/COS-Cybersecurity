package com.isi.launcher;

import android.content.Context;
import android.graphics.Color;
import android.graphics.Typeface;
import android.text.TextUtils;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.BaseAdapter;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import java.util.ArrayList;
import java.util.List;

/** Grid adapter: icon over label, no external dependencies. */
public class AppAdapter extends BaseAdapter {

    private final Context context;
    private final List<AppEntry> items = new ArrayList<>();

    public AppAdapter(Context context) {
        this.context = context;
    }

    public void setItems(List<AppEntry> next) {
        items.clear();
        items.addAll(next);
        notifyDataSetChanged();
    }

    @Override
    public int getCount() {
        return items.size();
    }

    @Override
    public AppEntry getItem(int position) {
        return items.get(position);
    }

    @Override
    public long getItemId(int position) {
        return position;
    }

    @Override
    public View getView(int position, View convertView, ViewGroup parent) {
        LinearLayout cell;
        ImageView icon;
        TextView label;

        if (convertView == null) {
            cell = new LinearLayout(context);
            cell.setOrientation(LinearLayout.VERTICAL);
            cell.setGravity(Gravity.CENTER_HORIZONTAL);
            cell.setPadding(dp(4), dp(8), dp(4), dp(4));

            icon = new ImageView(context);
            LinearLayout.LayoutParams iconParams = new LinearLayout.LayoutParams(dp(46), dp(46));
            iconParams.gravity = Gravity.CENTER_HORIZONTAL;
            icon.setLayoutParams(iconParams);
            icon.setScaleType(ImageView.ScaleType.FIT_CENTER);
            cell.addView(icon);

            label = new TextView(context);
            LinearLayout.LayoutParams textParams = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            textParams.topMargin = dp(6);
            label.setLayoutParams(textParams);
            label.setTextColor(Color.parseColor("#E7F3F1"));
            label.setTextSize(TypedValue.COMPLEX_UNIT_SP, 10.5f);
            label.setGravity(Gravity.CENTER_HORIZONTAL);
            label.setMaxLines(1);
            label.setEllipsize(TextUtils.TruncateAt.END);
            cell.addView(label);

            cell.setTag(new Object[]{icon, label});
        } else {
            cell = (LinearLayout) convertView;
            Object[] holders = (Object[]) cell.getTag();
            icon = (ImageView) holders[0];
            label = (TextView) holders[1];
        }

        AppEntry entry = getItem(position);
        icon.setImageDrawable(entry.icon);
        label.setText(entry.label);
        label.setTypeface(Typeface.DEFAULT, entry.ai ? Typeface.BOLD : Typeface.NORMAL);

        return cell;
    }

    private int dp(float value) {
        return (int) (value * context.getResources().getDisplayMetrics().density + 0.5f);
    }
}
