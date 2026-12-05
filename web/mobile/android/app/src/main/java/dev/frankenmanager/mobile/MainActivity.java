package dev.frankenmanager.mobile;

import android.os.Bundle;

import androidx.activity.EdgeToEdge;

import com.getcapacitor.BridgeActivity;

/** Capacitor activity of the app: registers the plugins written in the app itself (outside npm packages). */
public class MainActivity extends BridgeActivity {
    @Override
    public void onCreate(Bundle savedInstanceState) {
        registerPlugin(SecureStorePlugin.class);
        registerPlugin(AppLockPlugin.class);
        registerPlugin(LocalNetworkPlugin.class);
        registerPlugin(FileSharePlugin.class);
        registerPlugin(AppIconPlugin.class);
        super.onCreate(savedInstanceState);
        // Under the status and navigation bars on every version, as Android 15 and later impose: below them, the system
        // already kept the page clear of the bars while Capacitor still gave their height to the page (the safe-area
        // variables), which added it a second time above the header. After super.onCreate: the window is then on the
        // app's theme, not the launch one, whose background (the splash image) every view created before would take.
        EdgeToEdge.enable(this);
    }
}
