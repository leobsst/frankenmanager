package dev.frankenmanager.mobile;

import android.content.ClipData;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;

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
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Share sheet of a file (src/lib/share.ts): the WebView ignores the downloads of the page, so the logs export and the
 * S3 object downloads are written to the cache and handed to the system share sheet through the FileProvider of the
 * app (AndroidManifest.xml, res/xml/file_paths.xml).
 */
@CapacitorPlugin(name = "FileShare")
public class FileSharePlugin extends Plugin {
    private final ExecutorService downloads = Executors.newSingleThreadExecutor();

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
     * refuses it. HTTPS trusts the user CAs (res/xml/network_security_config.xml), as the WebView does.
     */
    @PluginMethod
    public void shareUrl(PluginCall call) {
        String raw = call.getString("url", "");
        String name = call.getString("name", "file");
        downloads.execute(() -> {
            HttpURLConnection conn = null;
            try {
                URL url = new URL(raw);
                if (!"https".equals(url.getProtocol()) && !"http".equals(url.getProtocol())) throw new IOException("Invalid URL.");
                conn = (HttpURLConnection) url.openConnection();
                int status = conn.getResponseCode();
                if (status < 200 || status >= 300) throw new IOException("HTTP " + status);
                File file = sharedFile(name);
                try (InputStream in = conn.getInputStream(); OutputStream out = new FileOutputStream(file)) {
                    byte[] buf = new byte[64 * 1024];
                    for (int n; (n = in.read(buf)) > 0; ) out.write(buf, 0, n);
                }
                String type = conn.getContentType();
                if (type == null || type.isEmpty()) type = URLConnection.guessContentTypeFromName(file.getName());
                String mime = type == null ? "application/octet-stream" : type.split(";")[0].trim();
                getActivity().runOnUiThread(() -> {
                    share(file, mime);
                    call.resolve(new JSObject());
                });
            } catch (IOException | ClassCastException e) {
                call.reject(e.getMessage());
            } finally {
                if (conn != null) conn.disconnect();
            }
        });
    }

    /** The file `name` in the shared cache directory (the file name only: no directory taken from the page). */
    private File sharedFile(String name) throws IOException {
        File dir = new File(getContext().getCacheDir(), "shared");
        if (!dir.isDirectory() && !dir.mkdirs()) throw new IOException("Cannot create " + dir);
        String base = new File(name).getName();
        return new File(dir, base.isEmpty() ? "file" : base);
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
