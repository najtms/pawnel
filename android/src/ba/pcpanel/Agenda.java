package ba.pcpanel;

import android.Manifest;
import android.content.Context;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.provider.CalendarContract.Attendees;
import android.provider.CalendarContract.Calendars;
import android.provider.CalendarContract.Instances;
import android.util.Log;
import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneId;
import java.time.ZonedDateTime;
import java.util.Locale;
import org.json.JSONArray;
import org.json.JSONObject;

/** Reads the calendar that Android keeps on the tablet. Read only; events are never saved, logged or sent to the PC. */
final class Agenda {
    static final long JULIAN = 2440588; // the Julian day of 1 January 1970

    static void send(final Context c) {
        new Thread() {
            @Override public void run() {
                try {
                    JSONObject o;
                    try { o = read(c); }
                    catch (Exception e) {
                        Log.w("PCPanel", "calendar: " + e.getClass().getSimpleName()); // the text could hold a title
                        o = message("error");
                    }
                    LinkService.toPage(o);
                } catch (Exception e) { Log.w("PCPanel", "calendar message"); }
            }
        }.start();
    }

    static JSONObject message(String status) throws Exception {
        return new JSONObject().put("t", "agenda").put("status", status).put("events", new JSONArray());
    }

    static JSONObject read(Context c) throws Exception {
        if (c.checkSelfPermission(Manifest.permission.READ_CALENDAR) != PackageManager.PERMISSION_GRANTED)
            return message("denied").put("blocked", Prefs.of(c).getBoolean("calBlocked", false));
        try (Cursor q = c.getContentResolver().query(Calendars.CONTENT_URI, new String[] {Calendars._ID}, null, null, null)) {
            if (q == null) throw new Exception("no answer");
            if (q.getCount() == 0) return message("none");
        }
        ZoneId zone = ZoneId.systemDefault();
        LocalDate now = LocalDate.now(zone), from = now.minusDays(now.getDayOfWeek().getValue() - 1), to = now.plusDays(30);
        JSONArray out = new JSONArray();
        String[] want = {Instances.TITLE, Instances.BEGIN, Instances.END, Instances.START_DAY, Instances.END_DAY, Instances.ALL_DAY,
            Instances.SELF_ATTENDEE_STATUS, Instances.OWNER_ACCOUNT, Instances.STATUS};
        try (Cursor q = c.getContentResolver().query(Instances.CONTENT_BY_DAY_URI.buildUpon()
                .appendPath(String.valueOf(from.toEpochDay() + JULIAN)).appendPath(String.valueOf(to.toEpochDay() + JULIAN)).build(),
                want, Instances.VISIBLE + " = 1", null, Instances.BEGIN + " ASC")) {
            if (q == null) throw new Exception("no answer");
            while (q.moveToNext() && out.length() < 500) {
                String owner = q.getString(7), title = q.getString(0);
                if (q.getInt(6) == Attendees.ATTENDEE_STATUS_DECLINED) continue;
                if (!q.isNull(8) && q.getInt(8) == Instances.STATUS_CANCELED) continue;
                if (owner != null && owner.endsWith("#holiday@group.v.calendar.google.com")) continue;
                boolean all = q.getInt(5) != 0;
                LocalDate a, b;
                String time = "";
                long end = 0;
                if (all) { // these times are in UTC, so only the day numbers are right
                    a = LocalDate.ofEpochDay(q.getLong(3) - JULIAN);
                    b = LocalDate.ofEpochDay(q.getLong(4) - JULIAN);
                } else {
                    ZonedDateTime s = Instant.ofEpochMilli(q.getLong(1)).atZone(zone);
                    end = q.getLong(2);
                    a = s.toLocalDate();
                    b = Instant.ofEpochMilli(Math.max(q.getLong(1), end - 1)).atZone(zone).toLocalDate(); // ends at midnight: the day before
                    time = String.format(Locale.US, "%02d:%02d", s.getHour(), s.getMinute());
                }
                out.put(new JSONObject().put("title", title == null || title.trim().isEmpty() ? "(No title)" : title.trim())
                    .put("first", a.toString()).put("last", b.toString()).put("time", time).put("end", end).put("allDay", all));
            }
        }
        return message("ok").put("from", from.toString()).put("to", to.toString()).put("events", out);
    }
}
