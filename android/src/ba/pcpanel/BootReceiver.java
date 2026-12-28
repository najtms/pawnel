package ba.pcpanel;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.util.Log;

public class BootReceiver extends BroadcastReceiver {
    @Override public void onReceive(Context c, Intent in) {
        Prayer.schedule(c);
        try { c.startForegroundService(new Intent(c, LinkService.class)); }
        catch (Exception e) { Log.w("PCPanel", e); }
    }
}
