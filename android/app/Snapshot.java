package org.pingrunner.app;

import android.content.Context;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.AtomicFile;
import java.io.File;
import java.io.FileNotFoundException;
import java.io.FileOutputStream;
import java.io.IOException;
import java.security.KeyStore;
import java.util.Arrays;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

/** One owner per file. Disk format: 96-bit nonce, ciphertext and 128-bit tag. */
final class Snapshot {
    private final String alias;
    private static final String PROVIDER = "AndroidKeyStore";
    private static final int NONCE = 12;
    private final AtomicFile file;

    Snapshot(Context app, String name) {
        alias = "org.pingrunner.app." + name;
        file = new AtomicFile(new File(app.getNoBackupFilesDir(), name));
    }

    private SecretKey key(boolean create) throws Exception {
        KeyStore store = KeyStore.getInstance(PROVIDER);
        store.load(null);
        SecretKey key = (SecretKey) store.getKey(alias, null);
        if (key != null || !create) return key;
        KeyGenerator generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, PROVIDER);
        if (file.getBaseFile().exists()) throw new IOException("Missing storage key");
        generator.init(new KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256).build());
        return generator.generateKey();
    }

    byte[] load() throws Exception {
        byte[] record;
        try { record = file.readFully(); }
        catch (FileNotFoundException missing) {
            if (file.getBaseFile().exists() || key(false) != null) throw missing;
            return null;
        }
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        cipher.init(Cipher.DECRYPT_MODE, key(false), new GCMParameterSpec(128, record, 0, NONCE));
        byte[] data = cipher.doFinal(record, NONCE, record.length - NONCE);
        if (data.length == 0) throw new IOException("Empty encrypted record");
        return data;
    }

    void save(byte[] data) throws Exception {
        byte[] encrypted;
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        try {
            cipher.init(Cipher.ENCRYPT_MODE, key(true));
            encrypted = cipher.doFinal(data);
        } finally { Arrays.fill(data, (byte) 0); }
        FileOutputStream out = file.startWrite();
        try {
            out.write(cipher.getIV());
            out.write(encrypted);
            file.finishWrite(out);
        } catch (Exception failed) {
            file.failWrite(out);
            throw failed;
        }
        // AtomicFile only logs a failed rename. Do not acknowledge an old grant.
        byte[] actual = file.readFully();
        if (actual.length != NONCE + encrypted.length) throw new IOException();
        for (int i = 0; i < encrypted.length; i++) {
            if (actual[NONCE + i] != encrypted[i]) throw new IOException();
        }
    }
}
