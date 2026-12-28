package ba.pcpanel;

import android.app.AlarmManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.os.Build;
import android.util.Log;
import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.util.Calendar;
import java.util.Locale;
import java.util.TimeZone;
import org.json.JSONArray;
import org.json.JSONObject;

/** Prayer times from vaktija.ba, saved on the tablet, and the alarms for them. */
final class Prayer {
    static final String[] NAMES = {"Sabah", "Podne", "Ikindija", "Akšam", "Jacija"};
    /** The site gives six times; the second one is sunrise. */
    static final int[] SLOT = {0, 2, 3, 4, 5};
    static final TimeZone TZ = TimeZone.getTimeZone("Europe/Sarajevo");
    static final long SOON = 30 * 60000L;

    /** The place in the vaktija.ba list, or -1 until the user has chosen one. */
    static int city(Context c) { return Prefs.of(c).getInt("city", -1); }

    static String key(int city, int y, int m) { return "v_" + city + "_" + y + "_" + m; }

    /** Six times of one day, or null when they are not saved yet. Month is 1-12. */
    static JSONArray day(Context c, int y, int m, int d) {
        String s = Prefs.of(c).getString(key(city(c), y, m), null);
        if (s == null) return null;
        try {
            JSONArray a = new JSONArray(s).getJSONArray(d - 1);
            return a.length() == 6 ? a : null;
        } catch (Exception e) { return null; }
    }

    static String get(String url) throws Exception {
        HttpURLConnection h = (HttpURLConnection) new URL(url).openConnection();
        h.setConnectTimeout(15000);
        h.setReadTimeout(15000);
        try {
            if (h.getResponseCode() != 200) throw new Exception("HTTP " + h.getResponseCode());
            InputStream in = h.getInputStream();
            ByteArrayOutputStream o = new ByteArrayOutputStream();
            byte[] b = new byte[8192];
            for (int n; (n = in.read(b)) > 0 && o.size() < 2000000; ) o.write(b, 0, n);
            return o.toString("UTF-8");
        } finally { h.disconnect(); }
    }

    /** Checks one month before it is saved, so a changed or broken answer is never used. */
    static String month(String json, int y, int m) throws Exception {
        JSONArray in = new JSONObject(json).getJSONArray("dan"), out = new JSONArray();
        Calendar k = Calendar.getInstance(TZ);
        k.clear();
        k.set(y, m - 1, 1);
        if (in.length() != k.getActualMaximum(Calendar.DAY_OF_MONTH)) throw new Exception("wrong number of days");
        for (int i = 0; i < in.length(); i++) {
            JSONArray v = in.getJSONObject(i).getJSONArray("vakat");
            if (v.length() != 6) throw new Exception("wrong number of times");
            int last = -1;
            for (int j = 0; j < 6; j++) {
                int t = minutes(v.getString(j));
                if (t <= last || t >= 1440) throw new Exception("times are not in order");
                last = t;
            }
            out.put(v);
        }
        return out.toString();
    }

    static int minutes(String s) {
        String[] p = s.trim().split(":");
        return Integer.parseInt(p[0]) * 60 + Integer.parseInt(p[1]);
    }

    /** Downloads this month and the next two. Returns true when something new was saved. */
    static synchronized boolean refresh(Context c) {
        boolean got = false;
        int city = city(c);
        if (city < 0) return false;
        Calendar k = Calendar.getInstance(TZ);
        k.set(Calendar.DAY_OF_MONTH, 1);
        for (int i = 0; i < 3; i++, k.add(Calendar.MONTH, 1)) {
            int y = k.get(Calendar.YEAR), m = k.get(Calendar.MONTH) + 1;
            if (Prefs.of(c).contains(key(city, y, m))) continue;
            try {
                String s = month(get("https://api.vaktija.ba/vaktija/v1/" + city + "/" + y + "/" + m), y, m);
                Prefs.of(c).edit().putString(key(city, y, m), s).apply();
                got = true;
            } catch (Exception e) { Log.w("PCPanel", "prayer times " + y + "-" + m, e); }
        }
        k = Calendar.getInstance(TZ);
        k.add(Calendar.MONTH, -2);
        String old = key(city, k.get(Calendar.YEAR), k.get(Calendar.MONTH) + 1);
        if (Prefs.of(c).contains(old)) Prefs.of(c).edit().remove(old).apply();
        return got;
    }

    /** Sets one alarm: the next "in 30 minutes" or "now". */
    static void schedule(Context c) {
        long now = System.currentTimeMillis(), best = Long.MAX_VALUE;
        Intent in = new Intent(c, AlarmReceiver.class);
        Calendar k = Calendar.getInstance(TZ);
        for (int d = 0; d < 2; d++, k.add(Calendar.DAY_OF_MONTH, 1)) {
            int y = k.get(Calendar.YEAR), m = k.get(Calendar.MONTH) + 1, dd = k.get(Calendar.DAY_OF_MONTH);
            JSONArray a = day(c, y, m, dd);
            if (a == null) continue;
            for (int i = 0; i < 5; i++) {
                String s = a.optString(SLOT[i]);
                Calendar t = (Calendar) k.clone();
                t.set(Calendar.HOUR_OF_DAY, minutes(s) / 60);
                t.set(Calendar.MINUTE, minutes(s) % 60);
                t.set(Calendar.SECOND, 0);
                t.set(Calendar.MILLISECOND, 0);
                for (int kind = 0; kind < 2; kind++) {
                    long at = t.getTimeInMillis() - (kind == 0 ? SOON : 0);
                    if (at > now + 500 && at < best) {
                        best = at;
                        in.putExtra("i", i).putExtra("now", kind == 1).putExtra("time", s).putExtra("at", at)
                          .putExtra("day", String.format(Locale.US, "%04d-%02d-%02d", y, m, dd));
                    }
                }
            }
        }
        AlarmManager am = (AlarmManager) c.getSystemService(Context.ALARM_SERVICE);
        if (best == Long.MAX_VALUE) best = now + 3600000L; // no times yet: try again in an hour
        PendingIntent p = PendingIntent.getBroadcast(c, 1, in, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        if (Build.VERSION.SDK_INT >= 31 && !am.canScheduleExactAlarms()) am.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, best, p);
        else am.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, best, p);
    }
}
