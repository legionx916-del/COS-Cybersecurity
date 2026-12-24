package com.isi.launcher;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.graphics.PixelFormat;
import android.os.Build;
import android.os.IBinder;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.WindowManager;
import android.widget.FrameLayout;
import android.widget.TextView;

/**
 * The floating ISI bubble.
 *
 * A foreground service holding an application overlay: it stays above the launcher and any app the
 * user opens, can be dragged anywhere, and a tap opens the ISI panel. Position survives restarts.
 */
public class OverlayService extends Service {

    private static final String CHANNEL = "isi_bubble";
    private static final int NOTIFICATION_ID = 4101;

    private static volatile boolean running = false;

    private WindowManager windowManager;
    private FrameLayout bubble;
    private WindowManager.LayoutParams params;

    public static boolean isRunning() {
        return running;
    }

    public static void start(Context context) {
        Intent intent = new Intent(context, OverlayService.class);
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            context.startForegroundService(intent);
        } else {
            context.startService(intent);
        }
    }

    public static void stop(Context context) {
        context.stopService(new Intent(context, OverlayService.class));
    }

    @Override
    public void onCreate() {
        super.onCreate();
        windowManager = (WindowManager) getSystemService(WINDOW_SERVICE);
        startInForeground();
        addBubble();
        running = true;
    }

    private void startInForeground() {
        NotificationManager manager = (NotificationManager) getSystemService(NOTIFICATION_SERVICE);
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            NotificationChannel channel = new NotificationChannel(
                    CHANNEL, "ISI bubble", NotificationManager.IMPORTANCE_LOW);
            channel.setDescription("Keeps the ISI assistant above your apps.");
            manager.createNotificationChannel(channel);
        }

        Intent open = new Intent(this, IsiActivity.class);
        open.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        PendingIntent content = PendingIntent.getActivity(
                this, 1, open, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);

        Notification.Builder builder = Build.VERSION.SDK_INT >= Build.VERSION_CODES.O
                ? new Notification.Builder(this, CHANNEL)
                : new Notification.Builder(this);

        Notification notification = builder
                .setContentTitle("ISI is floating")
                .setContentText("Tap the bubble to talk to ISI, or open this notification.")
                .setSmallIcon(android.R.drawable.presence_online)
                .setOngoing(true)
                .setContentIntent(content)
                .build();

        startForeground(NOTIFICATION_ID, notification);
    }

    private void addBubble() {
        SharedPreferences preferences = getSharedPreferences("isi", MODE_PRIVATE);

        bubble = new FrameLayout(this);
        bubble.setBackground(getResources().getDrawable(R.drawable.bubble, getTheme()));

        TextView label = Ui.text(this, "ISI", Ui.ACCENT, 12f, true, true);
        label.setLetterSpacing(0.14f);
        FrameLayout.LayoutParams labelParams = new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.WRAP_CONTENT, FrameLayout.LayoutParams.WRAP_CONTENT);
        labelParams.gravity = Gravity.CENTER;
        bubble.addView(label, labelParams);

        int type = Build.VERSION.SDK_INT >= Build.VERSION_CODES.O
                ? WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY
                : WindowManager.LayoutParams.TYPE_PHONE;

        params = new WindowManager.LayoutParams(
                Ui.dp(this, 58),
                Ui.dp(this, 58),
                type,
                WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE
                        | WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL
                        | WindowManager.LayoutParams.FLAG_LAYOUT_NO_LIMITS,
                PixelFormat.TRANSLUCENT);

        params.gravity = Gravity.TOP | Gravity.START;
        params.x = preferences.getInt("bubble_x", 24);
        params.y = preferences.getInt("bubble_y", 420);

        bubble.setOnTouchListener(new View.OnTouchListener() {
            private int startX;
            private int startY;
            private float touchX;
            private float touchY;
            private boolean moved;

            @Override
            public boolean onTouch(View view, MotionEvent event) {
                switch (event.getActionMasked()) {
                    case MotionEvent.ACTION_DOWN:
                        startX = params.x;
                        startY = params.y;
                        touchX = event.getRawX();
                        touchY = event.getRawY();
                        moved = false;
                        return true;
                    case MotionEvent.ACTION_MOVE: {
                        int dx = (int) (event.getRawX() - touchX);
                        int dy = (int) (event.getRawY() - touchY);
                        if (Math.abs(dx) > Ui.dp(OverlayService.this, 6)
                                || Math.abs(dy) > Ui.dp(OverlayService.this, 6)) {
                            moved = true;
                        }
                        params.x = startX + dx;
                        params.y = startY + dy;
                        try {
                            windowManager.updateViewLayout(bubble, params);
                        } catch (Exception ignored) {
                            // the view may be detaching while the service stops
                        }
                        return true;
                    }
                    case MotionEvent.ACTION_UP:
                        getSharedPreferences("isi", MODE_PRIVATE)
                                .edit()
                                .putInt("bubble_x", params.x)
                                .putInt("bubble_y", params.y)
                                .apply();
                        if (!moved) {
                            Intent intent = new Intent(OverlayService.this, IsiActivity.class);
                            intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                            startActivity(intent);
                        }
                        return true;
                    default:
                        return false;
                }
            }
        });

        try {
            windowManager.addView(bubble, params);
        } catch (Exception error) {
            running = false;
            stopSelf();
        }
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        if (intent != null && "stop".equals(intent.getAction())) {
            stopSelf();
            return START_NOT_STICKY;
        }
        return START_STICKY;
    }

    @Override
    public void onDestroy() {
        super.onDestroy();
        running = false;
        if (bubble != null && windowManager != null) {
            try {
                windowManager.removeView(bubble);
            } catch (Exception ignored) {
                // already detached
            }
            bubble = null;
        }
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }
}
