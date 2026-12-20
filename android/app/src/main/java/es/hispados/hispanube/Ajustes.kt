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
    private const val K_CONTACTO = "ultimo_contacto_ms"
    private const val K_VIDA = "ultima_vida_ms"
    private const val K_PARADA_CUANDO = "parada_cuando_ms"
    private const val K_PARADA_DURACION = "parada_duracion_ms"
    private const val K_GUIA_HECHOS = "guia_hechos"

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

    // --- Señal de vida (ver Vida) -----------------------------------------------------------

    /** Última vez que la nube CONTESTÓ a la copia de este móvil (0 = nunca). */
    val ultimoContactoMs: Long
        get() = p(ctxGlobal).getLong(K_CONTACTO, 0L)

    @Volatile private var contactoApuntado = 0L

    /** Cuántas veces ha contestado la nube desde que arrancó el proceso (para saber si una
     *  pasada llegó a hablar con ella). */
    @Volatile var contactos = 0L
        private set

    /** Apunta que la nube acaba de contestar. Se llama en cada respuesta: escribe como mucho
     *  una vez cada 5 segundos. */
    fun marcarContacto(ahoraMs: Long = System.currentTimeMillis()) {
        contactos++
        if (ahoraMs - contactoApuntado in 0 until 5000) return
        contactoApuntado = ahoraMs
        p(ctxGlobal).edit().putLong(K_CONTACTO, ahoraMs).apply()
    }

    /** Última vez que la copia se despertó SOLA en segundo plano, hubiera red o no (0 = nunca). */
    var ultimaVidaMs: Long
        get() = p(ctxGlobal).getLong(K_VIDA, 0L)
        set(v) { p(ctxGlobal).edit().putLong(K_VIDA, v).apply() }

    fun marcarVida() { ultimaVidaMs = System.currentTimeMillis() }

    /** La última vez que, al abrir la app, se vio que la copia había estado parada: cuándo se
     *  vio y cuánto llevaba parada. Sirve para decírselo a la persona en la pantalla principal. */
    val paradaCuandoMs: Long get() = p(ctxGlobal).getLong(K_PARADA_CUANDO, 0L)
    val paradaDuracionMs: Long get() = p(ctxGlobal).getLong(K_PARADA_DURACION, 0L)

    fun apuntarParada(cuandoMs: Long, duracionMs: Long) {
        p(ctxGlobal).edit().putLong(K_PARADA_CUANDO, cuandoMs).putLong(K_PARADA_DURACION, duracionMs).apply()
    }

    /** Al empezar de cero (activar la copia, otra cuenta): los relojes de antes ya no valen. */
    fun reiniciarVida() {
        contactoApuntado = 0L
        p(ctxGlobal).edit().remove(K_CONTACTO).remove(K_PARADA_CUANDO).remove(K_PARADA_DURACION)
            .putLong(K_VIDA, System.currentTimeMillis()).apply()
    }

    // --- Guía de ajustes del fabricante (ver Fabricante) -------------------------------------

    /** Pasos de la guía que la persona ha dicho que ya hizo (por su clave). */
    var guiaHechos: Set<String>
        get() = HashSet(p(ctxGlobal).getStringSet(K_GUIA_HECHOS, emptySet()) ?: emptySet())
        set(v) { p(ctxGlobal).edit().putStringSet(K_GUIA_HECHOS, HashSet(v)).apply() }

    fun guiaMarcar(clave: String, hecho: Boolean) {
        val s = guiaHechos.toMutableSet()
        if (hecho) s.add(clave) else s.remove(clave)
        guiaHechos = s
    }

    // Contexto de aplicación (lo fija App.onCreate) para no tener que pasarlo en cada getter.
    lateinit var ctxGlobal: Context
}
