package dev.frankenmanager.mobile;

import android.content.ComponentName;
import android.content.pm.PackageManager;
import android.os.Build;

import com.getcapacitor.JSObject;
import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.CapacitorPlugin;

import java.util.Locale;

/**
 * The icon of the application on the home screen (src/lib/appIcon.ts), for a theme that has one: one launcher alias of the
 * manifest per icon (`IconDefault`, `IconChristmas`), only one of them enabled. A theme's `appIcon` is the name of its alias
 * in lower case (`christmas`); none: the usual icon (`IconDefault`). The launcher shows the change after a few seconds, and
 * the app keeps running (DONT_KILL_APP).
 */
@CapacitorPlugin(name = "AppIcon")
public class AppIconPlugin extends Plugin {
    /** The aliases of the manifest are named after the namespace, not the application id (which the builds can change). */
    private static final String ALIAS_PREFIX = "dev.frankenmanager.mobile.Icon";
    /** `Default` is the usual icon, enabled in the manifest until another one is. */
    private static final String[] ICONS = {"Default", "Christmas"};

    private ComponentName alias(String icon) {
        return new ComponentName(getContext().getPackageName(), ALIAS_PREFIX + icon);
    }

    /** `christmas` -> `Christmas`. */
    private static String iconOf(String name) {
        if (name == null || name.isEmpty()) return "Default";
        return name.substring(0, 1).toUpperCase(Locale.ROOT) + name.substring(1);
    }

    private boolean enabled(PackageManager pm, String icon) {
        int state = pm.getComponentEnabledSetting(alias(icon));
        if (state == PackageManager.COMPONENT_ENABLED_STATE_ENABLED) return true;
        // Never changed: the manifest says, and only the usual icon is enabled there
        return state == PackageManager.COMPONENT_ENABLED_STATE_DEFAULT && "Default".equals(icon);
    }

    /** Resolves `{ name }`, the icon in use, absent for the usual one. */
    @PluginMethod
    public void get(PluginCall call) {
        PackageManager pm = getContext().getPackageManager();
        JSObject result = new JSObject();
        for (String icon : ICONS) {
            if (!"Default".equals(icon) && enabled(pm, icon)) {
                result.put("name", icon.substring(0, 1).toLowerCase(Locale.ROOT) + icon.substring(1));
                break;
            }
        }
        call.resolve(result);
    }

    /** Puts the icon named `name` (the usual one without it); rejects with `unknown` or `failed`. */
    @PluginMethod
    public void set(PluginCall call) {
        String target = iconOf(call.getString("name"));
        boolean known = false;
        for (String icon : ICONS) known |= icon.equals(target);
        if (!known) {
            call.reject("Unknown icon.", "unknown");
            return;
        }
        try {
            PackageManager pm = getContext().getPackageManager();
            // The new one first: there is always an icon to launch from
            pm.setComponentEnabledSetting(alias(target), PackageManager.COMPONENT_ENABLED_STATE_ENABLED, PackageManager.DONT_KILL_APP);
            for (String icon : ICONS) {
                if (!icon.equals(target)) {
                    pm.setComponentEnabledSetting(alias(icon), PackageManager.COMPONENT_ENABLED_STATE_DISABLED, PackageManager.DONT_KILL_APP);
                }
            }
            call.resolve();
        } catch (RuntimeException e) {
            call.reject(e.getMessage() == null ? "The icon could not be changed." : e.getMessage(), "failed");
        }
    }
}
