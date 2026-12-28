package ba.pcpanel;

import android.app.AlarmManager;
import android.app.Notification;
import android.app.PendingIntent;
import android.app.Service;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.SharedPreferences;
import android.os.Build;
import android.os.IBinder;
import android.os.PowerManager;
import android.os.SystemClock;
import android.util.Log;
import java.net.DatagramPacket;
import java.net.DatagramSocket;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.InterfaceAddress;
import java.net.NetworkInterface;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Map;
import org.json.JSONArray;
import org.json.JSONObject;

/**
 * Keeps the connection to the PC.
 * mode: none (not paired), connecting, on, lost (trying for a minute), off (PC is off, tablet may sleep).
 * In "off" nothing runs: the tablet waits for a wake message, power on the cable, a touch, or a check every 15 minutes.
 */
public class LinkService extends Service {
    static volatile LinkService me;
    static volatile String mode = "connecting";
    static volatile String state = "";
    static volatile String problem = "";
    static volatile boolean userOff; // the user switched the screen off
    static final Object lock = new Object();
    static boolean kick;
    static long tryUntil;

    volatile Link link;
    volatile boolean alive = true;
    long lastWake, lastStart;
    PowerManager.WakeLock cpu;
    DatagramSocket udp;

    static boolean pcIsOff() { return !"on".equals(mode); }

    @Override public IBinder onBind(Intent i) { return null; }

    @Override public int onStartCommand(Intent i, int f, int id) {
        foreground(); // Android stops the app if this is missing after a start
        if (i != null && "check".equals(i.getAction())) tryNow(12000);
        return START_STICKY;
    }

    @Override public void onCreate() {
        super.onCreate();
        AlarmReceiver.channels(this);
        foreground();
        me = this;
        cpu = ((PowerManager) getSystemService(POWER_SERVICE)).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "pcpanel:link");
        cpu.setReferenceCounted(false);
        IntentFilter f = new IntentFilter(Intent.ACTION_POWER_CONNECTED);
        registerReceiver(power, f);
        tryNow(60000);
        startThreads();
    }

    void foreground() {
        PendingIntent open = PendingIntent.getActivity(this, 3, new Intent(this, MainActivity.class), PendingIntent.FLAG_IMMUTABLE);
        startForeground(1, new Notification.Builder(this, "link").setSmallIcon(R.drawable.small).setContentTitle("Pawnel is running")
            .setContentIntent(open).setOngoing(true).build());
    }

    void startThreads() {
        new Thread("link") { @Override public void run() { loop(); } }.start();
        new Thread("wake") { @Override public void run() { listen(); } }.start();
        new Thread("ping") {
            @Override public void run() {
                while (alive) {
                    SystemClock.sleep(10000);
                    Link l = link;
                    if (l != null) try { l.send("{\"t\":\"ping\"}"); } catch (Exception e) { l.close(); }
                }
            }
        }.start();
        new Thread() { @Override public void run() { Prayer.refresh(LinkService.this); Prayer.schedule(LinkService.this); push(); } }.start();
    }

    @Override public void onDestroy() {
        alive = false;
        me = null;
        unregisterReceiver(power);
        if (link != null) closeLater(link);
        if (udp != null) udp.close();
        synchronized (lock) { lock.notifyAll(); }
        if (cpu.isHeld()) cpu.release();
        super.onDestroy();
    }

    static void closeLater(final Link l) { new Thread() { @Override public void run() { l.close(); } }.start(); }

    /** The PC often starts to give power over the cable when it starts. */
    final BroadcastReceiver power = new BroadcastReceiver() {
        @Override public void onReceive(Context c, Intent i) { if ("off".equals(mode)) tryNow(60000); }
    };

    static void tryNow(long ms) {
        LinkService s = me;
        if (s != null && s.cpu != null) s.cpu.acquire(ms + 10000);
        synchronized (lock) {
            tryUntil = Math.max(tryUntil, SystemClock.elapsedRealtime() + ms);
            kick = true;
            lock.notifyAll();
        }
    }

    void setMode(String m) {
        if (m.equals(mode)) return;
        mode = m;
        Log.i("PCPanel", "mode " + m);
        PendingIntent p = PendingIntent.getService(this, 4, new Intent(this, LinkService.class).setAction("check"), PendingIntent.FLAG_IMMUTABLE);
        AlarmManager am = (AlarmManager) getSystemService(ALARM_SERVICE);
        am.cancel(p);
        if (m.equals("off")) am.setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, SystemClock.elapsedRealtime() + 15 * 60000L, p);
        push();
    }

    void loop() {
        SharedPreferences p = Prefs.of(this);
        while (alive) {
            String token = p.getString("token", ""), ip = p.getString("ip", ""), fp = p.getString("print", "");
            if (token.isEmpty()) {
                state = "";
                setMode("none");
                pause(3600000);
                continue;
            }
            if (SystemClock.elapsedRealtime() > tryUntil) {
                boolean again = "off".equals(mode);
                if (again) mode = "waiting"; // sets the 15 minute check again
                setMode("off");
                if (cpu.isHeld()) cpu.release();
                pause(24 * 3600000L);
                continue;
            }
            try {
                Link l = connect(p, ip, token, fp);
                if (l == null) { pause(2500); continue; }
                boolean bye = false;
                try {
                    link = l;
                    problem = "";
                    while (alive) {
                        JSONObject m = new JSONObject(l.read(25000));
                        String t = m.optString("t");
                        if (t.equals("state")) {
                            state = m.toString();
                            push();
                        } else if (t.equals("bye")) { bye = true; break; }
                    }
                } finally { link = null; l.close(); }
                if (bye) { synchronized (lock) { tryUntil = 0; } continue; }
            } catch (Exception e) { Log.i("PCPanel", "link: " + e); }
            if ("on".equals(mode)) { // lost without a goodbye: maybe only the Wi-Fi
                setMode("lost");
                tryNow(60000);
            }
            pause(1500);
        }
    }

    Link connect(SharedPreferences p, String ip, String token, String fp) throws Exception {
        Link l = null;
        try { l = new Link(ip, fp); }
        catch (Exception e) { // the address may have changed
            for (String a : Link.search(targets(), 1500).keySet()) {
                if (a.equals(ip)) continue;
                try { l = new Link(a, fp); p.edit().putString("ip", a).apply(); break; } catch (Exception x) { }
            }
            if (l == null) return null;
        }
        try {
            l.send(new JSONObject().put("t", "hello").put("token", token).toString());
            JSONObject m = new JSONObject(l.read(8000));
            if (m.optString("t").equals("state")) { state = m.toString(); onFirst(); return l; }
            if (m.optString("msg").equals("token")) {
                p.edit().remove("token").apply();
                problem = "The PC no longer knows this tablet. Please pair again.";
            }
        } catch (Exception e) { l.close(); throw e; }
        l.close();
        return null;
    }

    void onFirst() {
        boolean was = !"on".equals(mode);
        setMode("on");
        if (was && !userOff) MainActivity.wakeScreen(this, 3000);
        if (cpu.isHeld()) cpu.release();
        push();
    }

    void pause(long ms) {
        synchronized (lock) {
            if (!kick && alive) try { lock.wait(ms); } catch (InterruptedException e) { }
            kick = false;
        }
    }

    static List<InetAddress> targets() {
        List<InetAddress> out = new ArrayList<InetAddress>();
        try {
            for (NetworkInterface n : Collections.list(NetworkInterface.getNetworkInterfaces()))
                if (n.isUp() && !n.isLoopback()) for (InterfaceAddress a : n.getInterfaceAddresses())
                    if (a.getBroadcast() != null) out.add(a.getBroadcast());
            out.add(InetAddress.getByName("255.255.255.255"));
        } catch (Exception e) { Log.w("PCPanel", e); }
        return out;
    }

    /** Waits for "I'm on" from the PC. Waiting uses almost no battery. */
    void listen() {
        while (alive) {
            try {
                udp = new DatagramSocket(null);
                udp.setReuseAddress(true);
                udp.bind(new InetSocketAddress(Link.WAKE));
                while (alive) {
                    DatagramPacket d = new DatagramPacket(new byte[300], 300);
                    udp.receive(d);
                    if ("on".equals(mode)) continue;
                    long[] w = Link.wake(new String(d.getData(), 0, d.getLength(), "UTF-8"), Prefs.of(this).getString("token", ""));
                    if (w == null || w[0] <= lastWake) continue;
                    lastWake = w[0];
                    if (w[1] != lastStart) { lastStart = w[1]; userOff = false; } // the PC was started again
                    tryNow(30000);
                }
            } catch (Exception e) { if (alive) SystemClock.sleep(5000); }
        }
    }

    // ---- used by the page ----

    static String info(Context c) {
        try {
            JSONObject o = new JSONObject().put("t", "info").put("mode", mode).put("problem", problem)
                .put("pc", Prefs.of(c).getString("pc", "")).put("city", Prayer.city(c)).put("version", c.getPackageManager().getPackageInfo(c.getPackageName(), 0).versionName);
            if (!state.isEmpty()) o.put("state", new JSONObject(state));
            String w = Prefs.of(c).getString("weather", "");
            if (!w.isEmpty()) o.put("weather", new JSONObject(w));
            JSONObject s = new JSONObject();
            for (String k : new String[] {"soon", "sound", "sabah", "offsound"}) s.put(k, Prefs.on(c, k));
            PowerManager pm = (PowerManager) c.getSystemService(POWER_SERVICE);
            return o.put("set", s).put("free", pm.isIgnoringBatteryOptimizations(c.getPackageName())).toString();
        } catch (Exception e) { return "{}"; }
    }

    static void push() { MainActivity a = MainActivity.me; if (a != null) a.page(info(a)); }

    static void toPage(JSONObject o) { MainActivity a = MainActivity.me; if (a != null) a.page(o.toString()); }

    static void command(final String a) {
        final LinkService s = me;
        final Link l = s == null ? null : s.link;
        if (l == null) return;
        new Thread() {
            @Override public void run() {
                try { l.send(new JSONObject().put("t", "cmd").put("a", a).toString()); } catch (Exception e) { l.close(); }
            }
        }.start();
    }

    /** Returns an empty text, or what went wrong. */
    static String pair(Context c, String ip, String code) {
        Link l = null;
        try {
            l = new Link(ip, null);
            l.send(new JSONObject().put("t", "pair").put("code", code).put("name", Build.MODEL).toString());
            JSONObject m = new JSONObject(l.read(8000));
            if (m.optString("t").equals("paired")) {
                Prefs.of(c).edit().putString("token", m.getString("token")).putString("ip", ip).putString("print", l.print)
                    .putString("pc", m.optString("pc")).apply();
                problem = "";
                mode = "connecting";
                userOff = false;
                tryNow(60000);
                return "";
            }
            String e = m.optString("msg");
            return e.equals("code") ? "The code is not right. Check it on the PC."
                : e.equals("locked") ? "Too many wrong codes. Wait a minute and use the new code on the PC." : "The PC could not save the pairing.";
        } catch (Exception e) {
            return "No connection to " + ip + ". Is Pawnel running, and allowed in Windows Firewall?";
        } finally { if (l != null) l.close(); }
    }

    static void forget(Context c) {
        Prefs.of(c).edit().remove("token").remove("print").remove("ip").remove("pc").apply();
        LinkService s = me;
        if (s != null && s.link != null) closeLater(s.link);
        tryNow(1000);
    }
}
