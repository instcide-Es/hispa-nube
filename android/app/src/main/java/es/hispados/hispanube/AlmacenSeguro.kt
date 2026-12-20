// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Guarda el token de acceso del móvil de forma SEGURA: cifrado con una clave guardada en el
 * almacén de claves de Android (AndroidKeyStore, respaldado por hardware si lo hay). En las
 * preferencias solo queda el texto cifrado; el token en claro nunca se guarda tal cual.
 */
object AlmacenSeguro {
    private const val PREF = "hn_seguro"
    private const val ALIAS = "hispa_nube_token_v1"
    private const val K_TOKEN = "token_cif"
    private const val K_IV = "token_iv"
    private const val K_USUARIO = "usuario"
    private const val K_NOMBRE = "nombre"
    private const val TRANS = "AES/GCM/NoPadding"

    private fun clave(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (ks.getKey(ALIAS, null) as? SecretKey)?.let { return it }
        val kg = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        kg.init(
            KeyGenParameterSpec.Builder(
                ALIAS,
                KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT
            )
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .build()
        )
        return kg.generateKey()
    }

    fun guardarToken(ctx: Context, token: String, usuario: String, nombre: String = "") {
        try {
            val c = Cipher.getInstance(TRANS)
            c.init(Cipher.ENCRYPT_MODE, clave())
            val ct = c.doFinal(token.toByteArray(Charsets.UTF_8))
            ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE).edit()
                .putString(K_TOKEN, Base64.encodeToString(ct, Base64.NO_WRAP))
                .putString(K_IV, Base64.encodeToString(c.iv, Base64.NO_WRAP))
                .putString(K_USUARIO, usuario)
                .putString(K_NOMBRE, nombre.ifBlank { usuario })
                .apply()
        } catch (e: Exception) {
            // Si el almacén falla, no guardamos nada (mejor pedir de nuevo el acceso).
        }
    }

    /** Actualiza solo el nombre real (p. ej. tras consultar /yo), sin tocar el token. */
    fun guardarNombre(ctx: Context, nombre: String) {
        if (nombre.isBlank()) return
        ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE).edit().putString(K_NOMBRE, nombre).apply()
    }

    fun leerToken(ctx: Context): String? {
        return try {
            val p = ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE)
            val ctB64 = p.getString(K_TOKEN, null) ?: return null
            val ivB64 = p.getString(K_IV, null) ?: return null
            val c = Cipher.getInstance(TRANS)
            c.init(
                Cipher.DECRYPT_MODE, clave(),
                GCMParameterSpec(128, Base64.decode(ivB64, Base64.NO_WRAP))
            )
            String(c.doFinal(Base64.decode(ctB64, Base64.NO_WRAP)), Charsets.UTF_8)
        } catch (e: Exception) {
            null
        }
    }

    fun usuario(ctx: Context): String =
        ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE).getString(K_USUARIO, "") ?: ""

    /** El nombre real para saludar; si no se guardó, cae al usuario de acceso. */
    fun nombre(ctx: Context): String {
        val p = ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE)
        val n = p.getString(K_NOMBRE, "") ?: ""
        return n.ifBlank { p.getString(K_USUARIO, "") ?: "" }
    }

    fun haySesion(ctx: Context): Boolean = leerToken(ctx) != null

    fun borrar(ctx: Context) {
        ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE).edit().clear().apply()
    }
}
