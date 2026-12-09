package app.salesanddungeons

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.GeneralSecurityException
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import mobile.SecretBridge

/**
 * Stores credentials (package repository tokens) for the Go server.
 *
 * Each secret is encrypted with AES-256-GCM under a non-exportable key that lives in the Android
 * Keystore (hardware backed where the device supports it). Only the ciphertext is kept in app-private
 * SharedPreferences, which are excluded from backups (see backup_rules.xml / data_extraction_rules.xml).
 * The reference is bound as associated data, so a ciphertext cannot be moved to another reference.
 */
class AndroidSecretBridge(context: Context) : SecretBridge {
    private val prefs = context.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    override fun getSecret(ref: String): String {
        val stored = prefs.getString(ref, null) ?: return ""
        return try {
            val data = Base64.decode(stored, Base64.NO_WRAP)
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(TAG_BITS, data, 0, IV_BYTES))
            cipher.updateAAD(ref.toByteArray(Charsets.UTF_8))
            String(cipher.doFinal(data, IV_BYTES, data.size - IV_BYTES), Charsets.UTF_8)
        } catch (e: GeneralSecurityException) {
            // The key was lost (for example after a restore to another device): the secret is unusable.
            prefs.edit().remove(ref).commit()
            ""
        } catch (e: IllegalArgumentException) {
            prefs.edit().remove(ref).commit()
            ""
        }
    }

    override fun setSecret(ref: String, secret: String) {
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, key())
        cipher.updateAAD(ref.toByteArray(Charsets.UTF_8))
        val encrypted = cipher.doFinal(secret.toByteArray(Charsets.UTF_8))
        val iv = cipher.iv
        check(iv.size == IV_BYTES) { "unexpected IV length" }
        if (!prefs.edit().putString(ref, Base64.encodeToString(iv + encrypted, Base64.NO_WRAP)).commit()) {
            throw IllegalStateException("could not store the credential")
        }
    }

    override fun deleteSecret(ref: String) {
        if (!prefs.edit().remove(ref).commit()) {
            throw IllegalStateException("could not delete the credential")
        }
    }

    private fun key(): SecretKey {
        val keyStore = KeyStore.getInstance(KEYSTORE).apply { load(null) }
        (keyStore.getKey(ALIAS, null) as? SecretKey)?.let { return it }
        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, KEYSTORE)
        generator.init(
            KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .setRandomizedEncryptionRequired(true)
                .build(),
        )
        return generator.generateKey()
    }

    private companion object {
        const val KEYSTORE = "AndroidKeyStore"
        const val ALIAS = "snd-credentials-v1"
        const val PREFS = "snd_credentials"
        const val TRANSFORMATION = "AES/GCM/NoPadding"
        const val IV_BYTES = 12
        const val TAG_BITS = 128
    }
}
