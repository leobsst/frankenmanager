package dev.frankenmanager.mobile;

import android.annotation.TargetApi;
import android.app.KeyguardManager;
import android.content.Context;
import android.content.SharedPreferences;
import android.os.Build;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyPermanentlyInvalidatedException;
import android.security.keystore.KeyProperties;
import android.security.keystore.UserNotAuthenticatedException;
import android.util.Base64;

import com.getcapacitor.JSObject;
import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.CapacitorPlugin;

import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.security.KeyFactory;
import java.security.KeyPairGenerator;
import java.security.KeyStore;
import java.security.PrivateKey;
import java.security.PublicKey;
import java.security.spec.MGF1ParameterSpec;
import java.security.spec.X509EncodedKeySpec;
import java.util.Map;

import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;
import javax.crypto.spec.OAEPParameterSpec;
import javax.crypto.spec.PSource;

/**
 * Secret storage backed by the Android Keystore, for the session tokens of the instances (src/lib/secureStore.ts).
 *
 * An AES-256 key is generated inside the Keystore (it never leaves it, hardware-backed when the device allows it);
 * each value is encrypted with it (AES/GCM) and the ciphertext kept in a private SharedPreferences file. That file is
 * left out of backups (res/xml/backup_rules.xml, data_extraction_rules.xml): restored elsewhere, it could not be
 * decrypted anyway, since the key stays in this device's Keystore. A value that cannot be decrypted any more (key
 * lost after a reset) reads as missing and is dropped.
 *
 * Bound to the lock of the app (`protect`, Android 11 and later): the values are then encrypted with the public key
 * of an RSA key pair of the Keystore whose private key only works within PROTECTED_WINDOW seconds of the owner's
 * authentication (strong biometry or screen lock: AppLockPlugin). Writing needs nothing, so that a new session can be
 * stored at any time; reading needs the owner to have just unlocked the app, otherwise it rejects with the code
 * `authRequired`. Adding a fingerprint does not invalidate the key. Below Android 11 the values stay as above:
 * `canBind` is false.
 */
@CapacitorPlugin(name = "SecureStore")
public class SecureStorePlugin extends Plugin {
    private static final String KEYSTORE = "AndroidKeyStore";
    private static final String KEY_ALIAS = "frankenmanager.secure-store";
    private static final String PREFS = "frankenmanager_secure_store";
    private static final String TRANSFORMATION = "AES/GCM/NoPadding";
    private static final int IV_LENGTH = 12;
    private static final int TAG_LENGTH = 128;
    /** Entry of the preferences that says whether the values are bound to the lock of the app. */
    private static final String PROTECTED_FLAG = "__protected";
    /** Prefix of the values encrypted with the key pair of the lock. */
    private static final String PROTECTED_PREFIX = "rsa:";
    private static final String PROTECTED_ALIAS = "frankenmanager.secure-store.lock";
    private static final String PROTECTED_TRANSFORMATION = "RSA/ECB/OAEPWithSHA-256AndMGF1Padding";
    /** Seconds after an authentication during which the private key can be used. */
    private static final int PROTECTED_WINDOW = 20;
    /** RSA-2048 with OAEP and SHA-256 seals 190 bytes at most. */
    private static final int PROTECTED_MAX_BYTES = 190;
    /** The Keystore applies MGF1 with SHA-1 whatever the digest: the same parameters on both sides. */
    private static final OAEPParameterSpec OAEP =
        new OAEPParameterSpec("SHA-256", "MGF1", MGF1ParameterSpec.SHA1, PSource.PSpecified.DEFAULT);

    private SharedPreferences prefs() {
        return getContext().getSharedPreferences(PREFS, Context.MODE_PRIVATE);
    }

    private SecretKey key() throws Exception {
        KeyStore ks = KeyStore.getInstance(KEYSTORE);
        ks.load(null);
        KeyStore.Entry entry = ks.getEntry(KEY_ALIAS, null);
        if (entry instanceof KeyStore.SecretKeyEntry) {
            return ((KeyStore.SecretKeyEntry) entry).getSecretKey();
        }
        KeyGenerator generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, KEYSTORE);
        generator.init(new KeyGenParameterSpec.Builder(KEY_ALIAS, KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .build());
        return generator.generateKey();
    }

    private String encrypt(String value) throws Exception {
        Cipher cipher = Cipher.getInstance(TRANSFORMATION);
        cipher.init(Cipher.ENCRYPT_MODE, key());
        byte[] iv = cipher.getIV();
        byte[] sealed = cipher.doFinal(value.getBytes(StandardCharsets.UTF_8));
        ByteBuffer out = ByteBuffer.allocate(iv.length + sealed.length).put(iv).put(sealed);
        return Base64.encodeToString(out.array(), Base64.NO_WRAP);
    }

    private String decrypt(String stored) throws Exception {
        byte[] raw = Base64.decode(stored, Base64.NO_WRAP);
        if (raw.length <= IV_LENGTH) throw new IllegalArgumentException("Truncated value");
        Cipher cipher = Cipher.getInstance(TRANSFORMATION);
        cipher.init(Cipher.DECRYPT_MODE, key(), new GCMParameterSpec(TAG_LENGTH, raw, 0, IV_LENGTH));
        byte[] plain = cipher.doFinal(raw, IV_LENGTH, raw.length - IV_LENGTH);
        return new String(plain, StandardCharsets.UTF_8);
    }


    /** Android 11+, with a screen lock: the values can be bound to the lock of the app. */
    private boolean canBind() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) return false;
        KeyguardManager km = getContext().getSystemService(KeyguardManager.class);
        return km != null && km.isDeviceSecure();
    }

    private boolean isProtected() {
        return prefs().getBoolean(PROTECTED_FLAG, false);
    }

    // Only reached once canBind() allowed it (Android 11+): the key authorization parameters need API 30
    @TargetApi(Build.VERSION_CODES.R)
    private PublicKey lockPublicKey() throws Exception {
        KeyStore ks = KeyStore.getInstance(KEYSTORE);
        ks.load(null);
        if (!ks.containsAlias(PROTECTED_ALIAS)) {
            KeyPairGenerator generator = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_RSA, KEYSTORE);
            generator.initialize(new KeyGenParameterSpec.Builder(PROTECTED_ALIAS, KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                .setKeySize(2048)
                .setDigests(KeyProperties.DIGEST_SHA256, KeyProperties.DIGEST_SHA1)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_RSA_OAEP)
                .setUserAuthenticationRequired(true)
                .setUserAuthenticationParameters(PROTECTED_WINDOW, KeyProperties.AUTH_DEVICE_CREDENTIAL | KeyProperties.AUTH_BIOMETRIC_STRONG)
                .setInvalidatedByBiometricEnrollment(false)
                .build());
            generator.generateKeyPair();
        }
        // Rebuilt outside the Keystore: encrypting with it needs no authentication
        PublicKey key = ks.getCertificate(PROTECTED_ALIAS).getPublicKey();
        return KeyFactory.getInstance(key.getAlgorithm()).generatePublic(new X509EncodedKeySpec(key.getEncoded()));
    }

    private String encryptForLock(String value) throws Exception {
        byte[] plain = value.getBytes(StandardCharsets.UTF_8);
        if (plain.length > PROTECTED_MAX_BYTES) throw new IllegalArgumentException("Value too long");
        Cipher cipher = Cipher.getInstance(PROTECTED_TRANSFORMATION);
        cipher.init(Cipher.ENCRYPT_MODE, lockPublicKey(), OAEP);
        return PROTECTED_PREFIX + Base64.encodeToString(cipher.doFinal(plain), Base64.NO_WRAP);
    }

    private String decryptForLock(String stored) throws Exception {
        KeyStore ks = KeyStore.getInstance(KEYSTORE);
        ks.load(null);
        PrivateKey key = (PrivateKey) ks.getKey(PROTECTED_ALIAS, null);
        if (key == null) throw new KeyPermanentlyInvalidatedException("Key lost");
        Cipher cipher = Cipher.getInstance(PROTECTED_TRANSFORMATION);
        cipher.init(Cipher.DECRYPT_MODE, key, OAEP);
        byte[] plain = cipher.doFinal(Base64.decode(stored.substring(PROTECTED_PREFIX.length()), Base64.NO_WRAP));
        return new String(plain, StandardCharsets.UTF_8);
    }

    /** Whether the failure means "the owner has to authenticate first" (the key's window is closed). */
    private static boolean needsAuthentication(Throwable e) {
        for (Throwable t = e; t != null; t = t.getCause()) {
            if (t instanceof UserNotAuthenticatedException) return true;
        }
        return false;
    }

    /** Reads a stored value, whichever way it is sealed. */
    private String open(String stored) throws Exception {
        return stored.startsWith(PROTECTED_PREFIX) ? decryptForLock(stored) : decrypt(stored);
    }

    /** Seals a value the way the store is now: bound to the lock, or with the plain key. */
    private String seal(String value) throws Exception {
        return isProtected() ? encryptForLock(value) : encrypt(value);
    }

    /** Resolves { value }, null when the key is not stored (or no longer readable). */
    @PluginMethod
    public void get(PluginCall call) {
        String key = call.getString("key");
        if (key == null || key.isEmpty()) {
            call.reject("Missing key.");
            return;
        }
        JSObject ret = new JSObject();
        String stored = prefs().getString(key, null);
        if (stored == null) {
            ret.put("value", JSObject.NULL);
            call.resolve(ret);
            return;
        }
        try {
            ret.put("value", open(stored));
        } catch (Exception e) {
            if (needsAuthentication(e)) {
                call.reject("The owner has to authenticate first.", "authRequired");
                return;
            }
            prefs().edit().remove(key).apply();
            ret.put("value", JSObject.NULL);
        }
        call.resolve(ret);
    }

    /** Stores value under key, replacing a previous value. */
    @PluginMethod
    public void set(PluginCall call) {
        String key = call.getString("key");
        String value = call.getString("value");
        if (key == null || key.isEmpty() || value == null) {
            call.reject("Missing key or value.");
            return;
        }
        try {
            if (key.equals(PROTECTED_FLAG) || !prefs().edit().putString(key, seal(value)).commit()) {
                call.reject("Secure store write failed.");
                return;
            }
            call.resolve();
        } catch (Exception e) {
            call.reject("Secure store write failed.", e);
        }
    }

    /** Deletes key; no error when it is not stored. */
    @PluginMethod
    public void remove(PluginCall call) {
        String key = call.getString("key");
        if (key == null || key.isEmpty()) {
            call.reject("Missing key.");
            return;
        }
        prefs().edit().remove(key).commit();
        call.resolve();
    }

    /** Resolves { bound, canBind }: whether the values are bound to the lock of the app, and whether this device can. */
    @PluginMethod
    public void status(PluginCall call) {
        JSObject ret = new JSObject();
        ret.put("bound", isProtected());
        ret.put("canBind", canBind());
        call.resolve(ret);
    }

    /**
     * Binds the values to the lock of the app (`on`), or frees them again: every value is sealed again the other way.
     * Freeing them reads them, so the owner must have authenticated just before (rejects with `authRequired`).
     * Resolves { bound }.
     */
    @PluginMethod
    public synchronized void protect(PluginCall call) {
        boolean on = Boolean.TRUE.equals(call.getBoolean("on", false));
        JSObject ret = new JSObject();
        if (on == isProtected()) {
            ret.put("bound", on);
            call.resolve(ret);
            return;
        }
        if (on && !canBind()) {
            call.reject("The values cannot be bound to the lock on this device.", "unavailable");
            return;
        }
        SharedPreferences.Editor edit = prefs().edit();
        try {
            for (Map.Entry<String, ?> entry : prefs().getAll().entrySet()) {
                if (PROTECTED_FLAG.equals(entry.getKey()) || !(entry.getValue() instanceof String)) continue;
                String stored = (String) entry.getValue();
                // Already bound (an earlier attempt stopped half way): nothing to read, nothing to seal again
                if (on && stored.startsWith(PROTECTED_PREFIX)) continue;
                String plain = open(stored);
                edit.putString(entry.getKey(), on ? encryptForLock(plain) : encrypt(plain));
            }
        } catch (Exception e) {
            if (needsAuthentication(e)) {
                call.reject("The owner has to authenticate first.", "authRequired");
            } else {
                call.reject("Secure store update failed.", e);
            }
            return;
        }
        edit.putBoolean(PROTECTED_FLAG, on);
        if (!edit.commit()) {
            call.reject("Secure store write failed.");
            return;
        }
        ret.put("bound", on);
        call.resolve(ret);
    }
}
