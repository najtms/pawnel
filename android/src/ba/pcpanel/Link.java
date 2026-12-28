package ba.pcpanel;

import java.io.BufferedReader;
import java.io.Closeable;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.net.DatagramPacket;
import java.net.DatagramSocket;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.Socket;
import java.net.SocketTimeoutException;
import java.security.MessageDigest;
import java.security.cert.X509Certificate;
import java.util.LinkedHashMap;
import java.util.Map;
import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;
import javax.net.ssl.SSLContext;
import javax.net.ssl.SSLSocket;
import javax.net.ssl.TrustManager;
import javax.net.ssl.X509TrustManager;

/** The network part: no Android classes, so it can be tested on a normal computer. */
final class Link implements Closeable {
    static final int PORT = 47620, WAKE = 47622;

    final SSLSocket s;
    final BufferedReader in;
    final OutputStream out;
    final String print; // fingerprint of the PC's certificate

    /** Connects to the PC. A known fingerprint must match; it is null only while pairing. */
    Link(String ip, final String known) throws Exception {
        SSLContext c = SSLContext.getInstance("TLS");
        c.init(null, new TrustManager[] {new X509TrustManager() {
            // The PC has its own certificate, so it is checked by fingerprint below.
            public void checkClientTrusted(X509Certificate[] a, String b) { }
            public void checkServerTrusted(X509Certificate[] a, String b) { }
            public X509Certificate[] getAcceptedIssuers() { return new X509Certificate[0]; }
        }}, null);
        Socket raw = new Socket();
        try {
            raw.connect(new InetSocketAddress(ip, PORT), 4000);
            raw.setTcpNoDelay(true);
            raw.setSoTimeout(8000);
            s = (SSLSocket) c.getSocketFactory().createSocket(raw, ip, PORT, true);
            s.startHandshake();
            print = hex(MessageDigest.getInstance("SHA-256").digest(s.getSession().getPeerCertificates()[0].getEncoded()));
            if (known != null && !known.equals(print)) throw new IOException("This is a different PC");
            in = new BufferedReader(new InputStreamReader(s.getInputStream(), "UTF-8"));
            out = s.getOutputStream();
        } catch (Exception e) { raw.close(); throw e; }
    }

    void send(String json) throws IOException {
        byte[] b = (json + "\n").getBytes("UTF-8");
        synchronized (out) { out.write(b); out.flush(); }
    }

    String read(int ms) throws IOException {
        s.setSoTimeout(ms);
        String l = in.readLine();
        if (l == null) throw new IOException("closed");
        return l;
    }

    @Override public void close() { try { s.close(); } catch (IOException e) { } }

    static String hex(byte[] b) {
        StringBuilder o = new StringBuilder();
        for (byte x : b) o.append(String.format("%02x", x & 255));
        return o.toString();
    }

    /** Asks the network which PCs run Pawnel. Returns address and raw answer. */
    static Map<String, String> search(Iterable<InetAddress> to, int ms) {
        Map<String, String> found = new LinkedHashMap<String, String>();
        try {
            DatagramSocket d = new DatagramSocket();
            try {
                d.setBroadcast(true);
                byte[] q = "PCPANEL?".getBytes("UTF-8");
                long end = System.currentTimeMillis() + ms, next = 0;
                while (System.currentTimeMillis() < end) {
                    if (System.currentTimeMillis() >= next) {
                        for (InetAddress a : to) try { d.send(new DatagramPacket(q, q.length, a, PORT)); } catch (IOException e) { }
                        next = System.currentTimeMillis() + 600;
                    }
                    d.setSoTimeout(200);
                    DatagramPacket p = new DatagramPacket(new byte[512], 512);
                    try {
                        d.receive(p);
                        found.put(p.getAddress().getHostAddress(), new String(p.getData(), 0, p.getLength(), "UTF-8"));
                    } catch (SocketTimeoutException e) { }
                }
            } finally { d.close(); }
        } catch (IOException e) { }
        return found;
    }

    /** Checks a wake message. Returns {time, PC start time}, or null when it is not from our PC. */
    static long[] wake(String text, String token) {
        try {
            String[] p = text.split(" ");
            if (p.length != 3 || !p[0].equals("PCPANEL-WAKE")) return null;
            Mac m = Mac.getInstance("HmacSHA256");
            m.init(new SecretKeySpec(token.getBytes("UTF-8"), "HmacSHA256"));
            byte[] want = hex(m.doFinal(("wake" + p[1]).getBytes("UTF-8"))).getBytes("UTF-8");
            if (!MessageDigest.isEqual(want, p[2].getBytes("UTF-8"))) return null;
            String[] t = p[1].split("\\.");
            return new long[] {Long.parseLong(t[0]), Long.parseLong(t[1])};
        } catch (Exception e) { return null; }
    }
}
