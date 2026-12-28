package ba.pcpanel;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.media.AudioAttributes;
import android.media.MediaPlayer;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import android.os.PowerManager;
import android.os.SystemClock;
import android.util.Log;
import org.json.JSONObject;

public class AlarmReceiver extends BroadcastReceiver {
    static MediaPlayer player;
    static volatile long prayerUntil; // a prayer sound plays until then

    @Override public void onReceive(final Context c, final Intent in) {
        final PendingResult r = goAsync();
        PowerManager pm = (PowerManager) c.getSystemService(Context.POWER_SERVICE);
        final PowerManager.WakeLock wl = pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "pcpanel:prayer");
        wl.acquire(20000);
        try {
            // Not when the tablet was switched off and the time has passed.
            if (in.hasExtra("i") && Math.abs(System.currentTimeMillis() - in.getLongExtra("at", 0)) < 10 * 60000L) tell(c, in);
        } catch (Exception e) { Log.w("PCPanel", e); }
        Prayer.schedule(c);
        new Thread() {
            @Override public void run() {
                try { if (Prayer.refresh(c)) { Prayer.schedule(c); LinkService.push(); } }
                finally {
                    r.finish();
                    // Keep the tablet awake until the sound has ended.
                    if (player == null && wl.isHeld()) try { wl.release(); } catch (RuntimeException e) { }
                }
            }
        }.start();
    }

    static void tell(Context c, Intent in) throws Exception {
        int i = in.getIntExtra("i", 0);
        boolean now = in.getBooleanExtra("now", false), visible = MainActivity.visible;
        if (!now && !Prefs.on(c, "soon")) return;
        String time = in.getStringExtra("time"), name = Prayer.NAMES[i];
        boolean sound = now && Prefs.on(c, "sound") && (i != 0 || Prefs.on(c, "sabah"))
            && (!LinkService.pcIsOff() || Prefs.on(c, "offsound"));
        if (sound) prayerUntil = SystemClock.elapsedRealtime() + 7000;
        channels(c);
        // With the panel on the screen, the panel shows the message itself.
        String ch = visible ? "shade" : now && sound ? "now" : "soon";
        PendingIntent open = PendingIntent.getActivity(c, 2, new Intent(c, MainActivity.class), PendingIntent.FLAG_IMMUTABLE);
        Notification n = new Notification.Builder(c, ch).setSmallIcon(R.drawable.small)
            .setContentTitle(now ? "Time to pray: " + name : name + " in 30 minutes")
            .setContentText(name + " " + time).setContentIntent(open).setAutoCancel(true)
            .setCategory(Notification.CATEGORY_REMINDER).setVisibility(Notification.VISIBILITY_PUBLIC)
            .setTimeoutAfter(now ? 60 * 60000L : 30 * 60000L).build();
        ((NotificationManager) c.getSystemService(Context.NOTIFICATION_SERVICE)).notify(2, n);
        if (visible && sound) chime(c);
        LinkService.toPage(new JSONObject().put("t", "prayer").put("now", now).put("i", i).put("time", time).put("day", in.getStringExtra("day")));
        if (now && !visible && (sound || !LinkService.pcIsOff())) MainActivity.wakeScreen(c, 20000);
    }

    static Uri sound(Context c, int id) { return Uri.parse("android.resource://" + c.getPackageName() + "/" + id); }

    static AudioAttributes attrs() {
        return new AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_NOTIFICATION)
            .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build();
    }

    static void chime(Context c) { prayerUntil = SystemClock.elapsedRealtime() + 7000; play(c, R.raw.chime); }

    /** The soft sound of the focus timer. A prayer sound always wins. */
    static void focus(Context c) { if (SystemClock.elapsedRealtime() > prayerUntil) play(c, R.raw.focus); }

    static void play(final Context c, final int id) {
        new Handler(Looper.getMainLooper()).post(new Runnable() {
            @Override public void run() {
                try {
                    if (id != R.raw.chime && SystemClock.elapsedRealtime() < prayerUntil) return; // a prayer came first
                    if (player != null) player.release();
                    player = new MediaPlayer();
                    player.setAudioAttributes(attrs());
                    player.setDataSource(c.getApplicationContext(), sound(c, id));
                    player.setOnCompletionListener(new MediaPlayer.OnCompletionListener() {
                        @Override public void onCompletion(MediaPlayer m) { m.release(); if (player == m) player = null; }
                    });
                    player.prepare();
                    player.start();
                } catch (Exception e) { Log.w("PCPanel", e); player = null; }
            }
        });
    }

    static void channels(Context c) {
        NotificationManager m = (NotificationManager) c.getSystemService(Context.NOTIFICATION_SERVICE);
        NotificationChannel a = new NotificationChannel("soon", "Prayer, silent", NotificationManager.IMPORTANCE_HIGH);
        a.setSound(null, null);
        NotificationChannel b = new NotificationChannel("now", "Prayer, with sound", NotificationManager.IMPORTANCE_HIGH);
        b.setSound(sound(c, R.raw.chime), attrs());
        NotificationChannel s = new NotificationChannel("shade", "Prayer, while the panel is open", NotificationManager.IMPORTANCE_LOW);
        NotificationChannel l = new NotificationChannel("link", "PC connection", NotificationManager.IMPORTANCE_MIN);
        for (NotificationChannel x : new NotificationChannel[] {a, b, s, l}) m.createNotificationChannel(x);
    }
}
