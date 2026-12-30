package org.pingrunner.app;

import android.content.Context;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.AtomicFile;
import java.io.File;
import java.io.FileNotFoundException;
import java.io.FileOutputStream;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import java.util.Arrays;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

/** Only called on the client executor. Disk format: 96-bit nonce, ciphertext and 128-bit tag. */
final class Snapshot {
    private static final String ALIAS = "org.pingrunner.app.snapshot.v1";
    private static final String PROVIDER = "AndroidKeyStore";
    private static final int NONCE = 12;
    private final AtomicFile file;

    Snapshot(Context app) {
        file = new AtomicFile(new File(app.getNoBackupFilesDir(), "snapshot.v1"));
    }

    private SecretKey key(boolean create) throws Exception {
        KeyStore store = KeyStore.getInstance(PROVIDER);
        store.load(null);
        SecretKey key = (SecretKey) store.getKey(ALIAS, null);
        if (key != null || !create) return key;
        KeyGenerator generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, PROVIDER);
        generator.init(new KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256).build());
        return generator.generateKey();
    }

    String load() throws Exception {
        byte[] record;
        try { record = file.readFully(); }
        catch (FileNotFoundException missing) {
            if (file.getBaseFile().exists()) throw missing;
            return null;
        }
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        cipher.init(Cipher.DECRYPT_MODE, key(false), new GCMParameterSpec(128, record, 0, NONCE));
        byte[] data = cipher.doFinal(record, NONCE, record.length - NONCE);
        try { return new String(data, StandardCharsets.US_ASCII); }
        finally { Arrays.fill(data, (byte) 0); }
    }

    void save(String payload) throws Exception {
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        cipher.init(Cipher.ENCRYPT_MODE, key(true));
        byte[] data = payload.getBytes(StandardCharsets.US_ASCII);
        byte[] encrypted;
        try { encrypted = cipher.doFinal(data); }
        finally { Arrays.fill(data, (byte) 0); }
        FileOutputStream out = file.startWrite();
        try {
            out.write(cipher.getIV());
            out.write(encrypted);
            file.finishWrite(out);
        } catch (Exception failed) {
            file.failWrite(out);
            throw failed;
        }
    }
}
