package ba.pcpanel;

import android.Manifest;
import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.PowerManager;
import android.provider.Settings;
import android.util.Log;
import android.view.View;
import android.view.WindowManager;
import android.webkit.JavascriptInterface;
import android.webkit.WebResourceRequest;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import java.util.Map;
import org.json.JSONArray;
import org.json.JSONObject;

public class MainActivity extends Activity {
    static volatile MainActivity me;
    static volatile boolean visible;
    WebView web;
    volatile boolean ready;
    boolean dark;
    float night = -1f; // -1: normal brightness

    @Override protected void onCreate(Bundle b) {
        super.onCreate(b);
        me = this;
        web = new WebView(this);
        web.setBackgroundColor(0xFF000000);
        web.getSettings().setJavaScriptEnabled(true);
        web.getSettings().setTextZoom(100);
        web.getSettings().setUseWideViewPort(true); // follow the page's own rule: fits the screen, no zoom
        web.getSettings().setSupportZoom(false);
        web.setOverScrollMode(View.OVER_SCROLL_NEVER);
        web.setVerticalScrollBarEnabled(false);
        web.addJavascriptInterface(new Bridge(), "N");
        web.setWebViewClient(new WebViewClient() {
            /** Only our own page is shown here. A link that the user taps opens in the browser. */
            @Override public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
                if (r.hasGesture() && "https".equals(r.getUrl().getScheme()))
                    try { startActivity(new Intent(Intent.ACTION_VIEW, r.getUrl())); } catch (Exception e) { Log.w("PCPanel", "no browser", e); }
                return true;
            }
        });
        setContentView(web);
        web.loadUrl("file:///android_asset/index.html");
        startForegroundService(new Intent(this, LinkService.class));
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED)
            requestPermissions(new String[] {Manifest.permission.POST_NOTIFICATIONS}, 1);
    }

    @Override protected void onStart() { super.onStart(); visible = true; }

    @Override protected void onResume() {
        super.onResume();
        full();
        LinkService.userOff = false;
        if (!"on".equals(LinkService.mode)) LinkService.tryNow(20000);
        LinkService.push();
        page("{\"t\":\"resume\"}");
    }

    @Override public void onRequestPermissionsResult(int code, String[] names, int[] answers) {
        if (code != 2 || answers.length == 0) return;
        boolean blocked = answers[0] != PackageManager.PERMISSION_GRANTED && !shouldShowRequestPermissionRationale(Manifest.permission.READ_CALENDAR);
        Prefs.of(this).edit().putBoolean("calBlocked", blocked).apply();
        Agenda.send(this);
    }

    /** The only place that sets the brightness: dark wins over night. */
    void bright() {
        WindowManager.LayoutParams p = getWindow().getAttributes();
        p.screenBrightness = dark ? 0f : night >= 0 ? night : WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE;
        getWindow().setAttributes(p);
    }

    @Override protected void onStop() {
        super.onStop();
        visible = false;
        PowerManager pm = (PowerManager) getSystemService(POWER_SERVICE);
        if (!pm.isInteractive() && "on".equals(LinkService.mode)) LinkService.userOff = true;
    }

    @Override protected void onDestroy() { if (me == this) { me = null; visible = false; } web.destroy(); super.onDestroy(); }

    @Override public void onWindowFocusChanged(boolean f) { super.onWindowFocusChanged(f); if (f) full(); }

    @Override public void onBackPressed() { page("{\"t\":\"back\"}"); }

    void full() {
        getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY | View.SYSTEM_UI_FLAG_FULLSCREEN
            | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION | View.SYSTEM_UI_FLAG_LAYOUT_STABLE | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
            | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION);
    }

    void page(final String json) {
        runOnUiThread(new Runnable() {
            @Override public void run() { if (ready) web.evaluateJavascript("P.on(" + json.replace("\u2028", " ").replace("\u2029", " ") + ")", null); }
        });
    }

    @SuppressWarnings("deprecation")
    static void wakeScreen(Context c, long ms) {
        try {
            PowerManager pm = (PowerManager) c.getSystemService(POWER_SERVICE);
            if (pm.isInteractive()) return;
            pm.newWakeLock(PowerManager.SCREEN_BRIGHT_WAKE_LOCK | PowerManager.ACQUIRE_CAUSES_WAKEUP | PowerManager.ON_AFTER_RELEASE, "pcpanel:screen").acquire(ms);
        } catch (Exception e) { Log.w("PCPanel", e); }
    }

    final class Bridge {
        @JavascriptInterface public void ready() { ready = true; LinkService.push(); }
        @JavascriptInterface public void cmd(String a) { LinkService.command(a); }
        @JavascriptInterface public String load(String k) { return Prefs.of(MainActivity.this).getString("ui_" + k, ""); }
        @JavascriptInterface public void save(String k, String v) { Prefs.of(MainActivity.this).edit().putString("ui_" + k, v).apply(); }
        @JavascriptInterface public String times(int y, int m, int d) {
            JSONArray a = Prayer.day(MainActivity.this, y, m, d);
            return a == null ? "" : a.toString();
        }
        @JavascriptInterface public void option(String k, boolean on) {
            if (k.matches("soon|sound|sabah|offsound")) Prefs.of(MainActivity.this).edit().putBoolean(k, on).apply();
        }
        @JavascriptInterface public void testSound() { AlarmReceiver.chime(MainActivity.this); }

        /** The page asks for a bright screen that stays on, or a dark one that may fall asleep. */
        @JavascriptInterface public void screen(final boolean stay, final boolean off) {
            runOnUiThread(new Runnable() {
                @Override public void run() {
                    dark = off;
                    bright();
                    if (stay) getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
                    else getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
                }
            });
        }

        /** The backlight at night, 0.01 to 1. -1 is normal brightness. */
        @JavascriptInterface public void night(final float level) {
            runOnUiThread(new Runnable() { @Override public void run() { night = level < 0 ? -1f : Math.max(.01f, Math.min(1f, level)); bright(); } });
        }

        /** The tablet's own brightness, 0 to 1, or -1 when Android sets it by itself and does not tell. */
        @JavascriptInterface public float brightness() {
            try {
                if (Settings.System.getInt(getContentResolver(), Settings.System.SCREEN_BRIGHTNESS_MODE, 0) != 0) return -1f;
                return Math.min(1f, Settings.System.getInt(getContentResolver(), Settings.System.SCREEN_BRIGHTNESS) / 255f);
            } catch (Exception e) { return -1f; }
        }

        @JavascriptInterface public void focusSound() { AlarmReceiver.focus(MainActivity.this); }

        @JavascriptInterface public void agenda() { Agenda.send(MainActivity.this); }

        @JavascriptInterface public void askCalendar() {
            runOnUiThread(new Runnable() { @Override public void run() { requestPermissions(new String[] {Manifest.permission.READ_CALENDAR}, 2); } });
        }

        @JavascriptInterface public void calendarSettings() {
            startActivity(new Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:" + getPackageName())));
        }

        @JavascriptInterface public void search() {
            new Thread() {
                @Override public void run() {
                    try {
                        JSONArray a = new JSONArray();
                        for (Map.Entry<String, String> e : Link.search(LinkService.targets(), 2500).entrySet())
                            try { a.put(new JSONObject().put("ip", e.getKey()).put("pc", new JSONObject(e.getValue()).optString("pc"))); } catch (Exception x) { }
                        LinkService.toPage(new JSONObject().put("t", "found").put("list", a));
                    } catch (Exception e) { Log.w("PCPanel", e); }
                }
            }.start();
        }

        @JavascriptInterface public void pair(final String ip, final String code) {
            new Thread() {
                @Override public void run() {
                    try {
                        String e = LinkService.pair(MainActivity.this, ip, code);
                        LinkService.toPage(new JSONObject().put("t", "pair").put("error", e));
                    } catch (Exception e) { Log.w("PCPanel", e); }
                }
            }.start();
        }

        @JavascriptInterface public void forget() { LinkService.forget(MainActivity.this); }

        @JavascriptInterface public void cities() {
            new Thread() {
                @Override public void run() {
                    try {
                        JSONArray a = new JSONArray(Prayer.get("https://api.vaktija.ba/vaktija/v1/lokacije"));
                        LinkService.toPage(new JSONObject().put("t", "cities").put("list", a));
                    } catch (Exception e) { Log.w("PCPanel", e); }
                }
            }.start();
        }

        @JavascriptInterface public void city(final int id) {
            Prefs.of(MainActivity.this).edit().putInt("city", id).apply();
            refresh();
        }

        @JavascriptInterface public void refresh() {
            new Thread() {
                @Override public void run() { Prayer.refresh(MainActivity.this); Prayer.schedule(MainActivity.this); LinkService.push(); }
            }.start();
        }

        @JavascriptInterface public void weather() {
            new Thread() {
                @Override public void run() { Weather.refresh(MainActivity.this); LinkService.push(); }
            }.start();
        }

        @JavascriptInterface public void allowBackground() {
            try {
                startActivity(new Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:" + getPackageName())));
            } catch (Exception e) { startActivity(new Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS)); }
        }
    }
}
