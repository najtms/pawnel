package ba.pcpanel;

import android.content.Context;
import android.util.Log;
import org.json.JSONObject;

/** The weather now in the chosen city, from open-meteo.com. The page asks for it every 15 minutes. */
final class Weather {
    /** Latitude and longitude of every city, in the order of the vaktija.ba list. */
    static final String[] PLACES = (""
        + "44.41,18.53;44.78,17.21;44.82,15.87;44.76,19.21;42.88,18.43;45.14,17.99;45.18,16.81;45.14,17.25;44.18,16.36;44.88,16.15;"
        + "45.05,16.38;44.56,16.37;45.06,18.47;44.18,19.33;44.87,18.82;44.04,18.25;44.06,17.45;44.1,17.88;45.05,16.03;44.97,15.94;"
        + "43.56,19.07;43.12,17.68;44.73,18.81;44.72,17.32;43.23,17.7;44.98,17.91;44.73,18.09;44.14,17.4;44.37,16.38;43.51,18.78;"
        + "43.96,17.9;43.17,18.54;44.05,16.85;43.67,18.98;43.94,17.59;44.7,18.31;44.88,18.43;43.37,17.41;43.82,18.21;44.08,18.95;"
        + "43.83,17.01;43.95,18.27;43.66,17.76;44.34,17.27;44.13,18.12;44.44,18.91;43.5,18.45;43.94,18.08;44.23,18.69;44.53,16.78;"
        + "43.65,17.96;44.62,17.37;43.87,18.04;43.99,17.28;44.91,17.3;44.63,18.84;44.54,18.53;42.95,18.09;43.2,17.55;44.55,18.1;"
        + "44.96,18.3;43.34,17.81;44.42,17.08;42.92,17.62;43.26,18.11;44.17,17.66;45.02,18.32;44.13,18.58;45.03,18.69;43.82,18.57;"
        + "43.47,17.33;44.98,16.71;44.87,17.66;43.82,17.61;43.8,19;43.62,19.37;44.77,16.67;43.85,18.36;44.49,17.38;43.94,18.8;"
        + "45.1,17.52;44.11,19.3;44.71,18.49;43.08,17.96;44.3,18.86;44.28,17.09;43.38,17.59;44.61,17.86;44.61,17.99;43.72,17.23;"
        + "44.23,17.67;42.71,18.34;43.67,18.45;44.54,18.67;44.69,18.99;44.16,18.33;45.18,15.81;43.99,18.18;43.78,19.29;44.15,17.79;"
        + "44.18,18.94;44.45,18.15;44.2,17.9;44.39,19.1;43.95,19.13;44.43,18.04;44.45,18.65;43.04,19.75;42.56,19.83;43.46,19.81;"
        + "43.14,20.51;42.6,19.94;43.36,19.36;43.58,19.53;43.39,19.65;42.83,20.17;43.27,20;42.99,20.33").split(";");

    static synchronized void refresh(Context c) {
        int city = Prayer.city(c);
        if (city < 0 || city >= PLACES.length) return;
        String[] p = PLACES[city].split(",");
        try {
            JSONObject n = new JSONObject(Prayer.get("https://api.open-meteo.com/v1/forecast?current=temperature_2m,weather_code,wind_speed_10m,visibility,cloud_cover&latitude="
                + p[0] + "&longitude=" + p[1])).getJSONObject("current");
            JSONObject o = new JSONObject().put("city", city).put("at", System.currentTimeMillis())
                .put("temp", Math.round(n.getDouble("temperature_2m"))).put("code", n.getInt("weather_code"));
            if (!n.isNull("wind_speed_10m")) o.put("wind", Math.round(n.getDouble("wind_speed_10m")));
            if (!n.isNull("visibility")) o.put("vis", n.getDouble("visibility")); // meters
            if (!n.isNull("cloud_cover")) o.put("cloud", n.getInt("cloud_cover"));
            Prefs.of(c).edit().putString("weather", o.toString()).apply();
        } catch (Exception e) { Log.w("PCPanel", "weather", e); }
    }
}
