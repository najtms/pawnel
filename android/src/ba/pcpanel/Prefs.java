package ba.pcpanel;

import android.content.Context;
import android.content.SharedPreferences;

final class Prefs {
    static SharedPreferences of(Context c) { return c.getSharedPreferences("panel", Context.MODE_PRIVATE); }
    static boolean on(Context c, String k) { return of(c).getBoolean(k, true); }
}
