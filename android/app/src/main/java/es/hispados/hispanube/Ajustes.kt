// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.content.Context

/**
 * Ajustes de la app, guardados en las preferencias del móvil. Nada de datos de ninguna casa
 * concreta va aquí dentro del código: la dirección del servidor la escribe el usuario.
 */
object Ajustes {
    private const val PREF = "hn_ajustes"
    private const val K_URL = "servidor_url"
    private const val K_SOLO_WIFI = "solo_wifi"
    private const val K_COPIA = "copia_activa"
    private const val K_SINC_BORRADOS = "sinc_borrados"
    private const val K_BUCKETS = "buckets"
    private const val K_CARPETAS_AL_DIA = "carpetas_al_dia"
    private const val K_ULT_COPIADAS = "ult_copiadas"
    private const val K_ULT_PENDIENTES = "ult_pendientes"
    private const val K_ULT_MENSAJE = "ult_mensaje"
    private const val K_ULT_FALLIDAS = "ult_fallidas"
    private const val K_ULT_DETENIDA = "ult_detenida"
    private const val K_AVISO_PARADA = "aviso_parada"
    private const val K_CUENTA_REGISTRO = "cuenta_registro"

    private fun p(ctx: Context) = ctx.getSharedPreferences(PREF, Context.MODE_PRIVATE)

    var servidorUrl: String
        get() = p(ctxGlobal).getString(K_URL, "") ?: ""
        set(v) { p(ctxGlobal).edit().putString(K_URL, v.trim().trimEnd('/')).apply() }

    /** La dirección a usar de verdad: la que guardó el usuario o, si está vacía, la sugerida
     *  de fábrica (BuildConfig.URL_DEFECTO, que en el repo público va vacía). */
    val servidorEfectivo: String
        get() = servidorUrl.ifBlank { BuildConfig.URL_DEFECTO }

    var soloWifi: Boolean
        get() = p(ctxGlobal).getBoolean(K_SOLO_WIFI, true)
        set(v) { p(ctxGlobal).edit().putBoolean(K_SOLO_WIFI, v).apply() }

    var copiaActiva: Boolean
        get() = p(ctxGlobal).getBoolean(K_COPIA, false)
        set(v) { p(ctxGlobal).edit().putBoolean(K_COPIA, v).apply() }

    /**
     * Sincronizar borrados: lo que el usuario borra en la WEB se quita también de ESTE teléfono
     * (la nube conserva la foto en la papelera; solo se libera la copia local). Es DESTRUCTIVO en
     * el móvil, así que viene DESACTIVADO por defecto: el usuario lo activa a propósito, avisado.
     */
    var sincronizarBorrados: Boolean
        get() = p(ctxGlobal).getBoolean(K_SINC_BORRADOS, false)
        set(v) { p(ctxGlobal).edit().putBoolean(K_SINC_BORRADOS, v).apply() }

    /**
     * Ids de las carpetas (álbumes) del móvil que se copian. Vacío = TODAS las carpetas de fotos y
     * vídeos (Cámara, WhatsApp, Capturas, Descargas…), también las que aparezcan después. Para
     * leerla hay que pasar por Medios.seleccion(), que la pone al día al actualizar la app.
     */
    var buckets: Set<String>
        get() = HashSet(p(ctxGlobal).getStringSet(K_BUCKETS, emptySet()) ?: emptySet())
        set(v) { p(ctxGlobal).edit().putStringSet(K_BUCKETS, HashSet(v)).apply() }

    /**
     * La selección guardada ya habla el idioma de ahora (vacío = todas). Falso solo en un móvil
     * que viene de una versión en la que vacío era «solo la Cámara» y aún no se ha repasado.
     */
    var carpetasAlDia: Boolean
        get() = p(ctxGlobal).getBoolean(K_CARPETAS_AL_DIA, false)
        set(v) { p(ctxGlobal).edit().putBoolean(K_CARPETAS_AL_DIA, v).apply() }

    fun guardarEstado(
        ctx: Context, copiadas: Int, pendientes: Int, mensaje: String,
        fallidas: Int = 0, detenida: Boolean = false
    ) {
        p(ctx).edit()
            .putInt(K_ULT_COPIADAS, copiadas)
            .putInt(K_ULT_PENDIENTES, pendientes)
            .putString(K_ULT_MENSAJE, mensaje)
            .putInt(K_ULT_FALLIDAS, fallidas)
            .putBoolean(K_ULT_DETENIDA, detenida)
            .apply()
    }

    /** Las que no se pudieron copiar en la última pasada (no cuentan como pendientes). */
    fun ultFallidas(ctx: Context) = p(ctx).getInt(K_ULT_FALLIDAS, 0)

    /** La última pasada se paró por algo que tiene que arreglar la persona (ver ultMensaje). */
    fun ultDetenida(ctx: Context) = p(ctx).getBoolean(K_ULT_DETENIDA, false)

    /** Motivo de parada del que ya se avisó, para no repetir el mismo aviso en cada pasada. */
    var ultimoAvisoParada: String
        get() = p(ctxGlobal).getString(K_AVISO_PARADA, "") ?: ""
        set(v) { p(ctxGlobal).edit().putString(K_AVISO_PARADA, v).apply() }

    /** De qué cuenta (Cuenta.clave) es el registro local de fotos ya copiadas. Vacío = sin apuntar. */
    var cuentaRegistro: String
        get() = p(ctxGlobal).getString(K_CUENTA_REGISTRO, "") ?: ""
        set(v) { p(ctxGlobal).edit().putString(K_CUENTA_REGISTRO, v).apply() }

    fun ultCopiadas(ctx: Context) = p(ctx).getInt(K_ULT_COPIADAS, 0)
    fun ultPendientes(ctx: Context) = p(ctx).getInt(K_ULT_PENDIENTES, 0)
    fun ultMensaje(ctx: Context) = p(ctx).getString(K_ULT_MENSAJE, "") ?: ""

    // Contexto de aplicación (lo fija App.onCreate) para no tener que pasarlo en cada getter.
    lateinit var ctxGlobal: Context
}
