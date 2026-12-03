package dev.frankenmanager.mobile;

import android.content.ClipData;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.webkit.WebView;

import androidx.core.content.FileProvider;

import com.getcapacitor.JSObject;
import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.CapacitorPlugin;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.net.URLConnection;
import java.nio.charset.StandardCharsets;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * Share sheet of a file (src/lib/share.ts): the WebView ignores the downloads of the page, so the logs export and the
 * S3 object downloads are written to the cache and handed to the system share sheet through the FileProvider of the
 * app (AndroidManifest.xml, res/xml/file_paths.xml). Those files are deleted at launch (shares of an earlier run are
 * over) and once older than KEEP_MS (when the next one is written), and with the WebView's cache by clearCache
 * (Settings).
 */
@CapacitorPlugin(name = "FileShare")
public class FileSharePlugin extends Plugin {
    private final ExecutorService downloads = Executors.newSingleThreadExecutor();
    /** The cache size and its clearing: not queued behind a long download. */
    private final ExecutorService work = Executors.newSingleThreadExecutor();
    /** Downloads in progress by id (shareUrl): their cancel flag and connection. */
    private final Map<String, AtomicBoolean> cancelled = new ConcurrentHashMap<>();
    private final Map<String, HttpURLConnection> connections = new ConcurrentHashMap<>();
    /** A shared file is left this long to the app it went to (it may still be reading it), then deleted. */
    private static final long KEEP_MS = 10 * 60 * 1000;

    @Override
    public void load() {
        deleteTree(sharedDir());
    }

    /** Resolves `{ bytes }`: everything the app keeps in its cache directory (shared files, WebView cache). */
    @PluginMethod
    public void cacheSize(PluginCall call) {
        work.execute(() -> {
            JSObject result = new JSObject();
            result.put("bytes", size(getContext().getCacheDir()));
            call.resolve(result);
        });
    }

    /** Deletes the shared files and the WebView's HTTP cache: its storage (the preferences of the page) and the instances stay. */
    @PluginMethod
    public void clearCache(PluginCall call) {
        work.execute(() -> {
            deleteTree(sharedDir());
            getActivity().runOnUiThread(() -> {
                WebView view = getBridge().getWebView();
                if (view != null) view.clearCache(true);
                call.resolve();
            });
        });
    }

    private File sharedDir() {
        return new File(getContext().getCacheDir(), "shared");
    }

    private static long size(File file) {
        if (!file.isDirectory()) return file.length();
        long total = 0;
        File[] children = file.listFiles();
        if (children != null) for (File child : children) total += size(child);
        return total;
    }

    private static void deleteTree(File file) {
        File[] children = file.isDirectory() ? file.listFiles() : null;
        if (children != null) for (File child : children) deleteTree(child);
        //noinspection ResultOfMethodCallIgnored
        file.delete();
    }

    /** Writes `text` as the file `name` and shows the share sheet. Resolves `{}`: Android does not tell the outcome. */
    @PluginMethod
    public void shareText(PluginCall call) {
        String text = call.getString("text", "");
        try {
            File file = sharedFile(call.getString("name", "file.txt"));
            try (OutputStream out = new FileOutputStream(file)) {
                out.write(text.getBytes(StandardCharsets.UTF_8));
            }
            share(file, "text/plain");
            call.resolve(new JSObject());
        } catch (IOException e) {
            call.reject(e.getMessage());
        }
    }

    /**
     * Downloads `url` (an S3 object streamed by the daemon, its token in the query) as the file `name`, off the main
     * thread, then shows the share sheet. Resolves like shareText; rejects when the download fails or the daemon
     * refuses it, with the code CANCELLED when cancelled (cancelDownload). With an `id`, `downloadProgress` events tell
     * the bytes received and expected (0: unknown), at most four times a second, and once more with `done` before the
     * share sheet. HTTPS trusts the user CAs (res/xml/network_security_config.xml), as the WebView does.
     */
    @PluginMethod
    public void shareUrl(PluginCall call) {
        String raw = call.getString("url", "");
        String name = call.getString("name", "file");
        String id = call.getString("id");
        AtomicBoolean cancel = new AtomicBoolean(false);
        if (id != null) cancelled.put(id, cancel);
        downloads.execute(() -> {
            HttpURLConnection conn = null;
            File file = null;
            try {
                if (cancel.get()) throw new IOException("cancelled");
                URL url = new URL(raw);
                if (!"https".equals(url.getProtocol()) && !"http".equals(url.getProtocol())) throw new IOException("Invalid URL.");
                conn = (HttpURLConnection) url.openConnection();
                if (id != null) connections.put(id, conn);
                int status = conn.getResponseCode();
                if (status < 200 || status >= 300) throw new IOException("HTTP " + status);
                long total = Math.max(conn.getContentLengthLong(), 0);
                long received = 0;
                long last = 0;
                file = sharedFile(name);
                try (InputStream in = conn.getInputStream(); OutputStream out = new FileOutputStream(file)) {
                    byte[] buf = new byte[64 * 1024];
                    for (int n; (n = in.read(buf)) > 0; ) {
                        if (cancel.get()) throw new IOException("cancelled");
                        out.write(buf, 0, n);
                        received += n;
                        long now = System.currentTimeMillis();
                        if (id != null && now - last >= 250) {
                            last = now;
                            progress(id, received, total, false);
                        }
                    }
                }
                if (cancel.get()) throw new IOException("cancelled");
                if (id != null) progress(id, received, received, true);
                String type = conn.getContentType();
                if (type == null || type.isEmpty()) type = URLConnection.guessContentTypeFromName(file.getName());
                String mime = type == null ? "application/octet-stream" : type.split(";")[0].trim();
                File shared = file;
                getActivity().runOnUiThread(() -> {
                    share(shared, mime);
                    call.resolve(new JSObject());
                });
            } catch (IOException | ClassCastException e) {
                if (file != null && cancel.get()) deleteTree(file);
                if (cancel.get()) call.reject("Download cancelled.", "CANCELLED");
                else call.reject(e.getMessage());
            } finally {
                if (conn != null) conn.disconnect();
                if (id != null) {
                    cancelled.remove(id);
                    connections.remove(id);
                }
            }
        });
    }

    /** Cancels the download `id`: its shareUrl rejects with the code CANCELLED, nothing is kept. */
    @PluginMethod
    public void cancelDownload(PluginCall call) {
        String id = call.getString("id", "");
        AtomicBoolean cancel = cancelled.get(id);
        if (cancel != null) cancel.set(true);
        // Unblocks a read waiting for the network.
        HttpURLConnection conn = connections.get(id);
        if (conn != null) work.execute(conn::disconnect);
        call.resolve();
    }

    private void progress(String id, long received, long total, boolean done) {
        JSObject data = new JSObject();
        data.put("id", id);
        data.put("received", received);
        data.put("total", total);
        data.put("done", done);
        notifyListeners("downloadProgress", data);
    }

    /**
     * The file `name` in the shared cache directory (the file name only: no directory taken from the page). The files
     * shared more than KEEP_MS ago go first.
     */
    private File sharedFile(String name) throws IOException {
        File dir = sharedDir();
        if (!dir.isDirectory() && !dir.mkdirs()) throw new IOException("Cannot create " + dir);
        File[] files = dir.listFiles();
        long old = System.currentTimeMillis() - KEEP_MS;
        if (files != null) for (File f : files) if (f.lastModified() < old) deleteTree(f);
        // "." and ".." would name the shared directory or its parent (deleted on cancel): never taken
        String base = new File(name).getName();
        return new File(dir, base.isEmpty() || base.equals(".") || base.equals("..") ? "file" : base);
    }

    private void share(File file, String mime) {
        Context ctx = getContext();
        Uri uri = FileProvider.getUriForFile(ctx, ctx.getPackageName() + ".fileprovider", file);
        Intent send = new Intent(Intent.ACTION_SEND)
            .setType(mime)
            .putExtra(Intent.EXTRA_STREAM, uri)
            .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
        // The chooser passes the read permission on to the chosen app through the clip data.
        send.setClipData(ClipData.newRawUri(file.getName(), uri));
        getActivity().startActivity(Intent.createChooser(send, null));
    }
}
