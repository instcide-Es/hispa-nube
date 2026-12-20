// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

/** Cómo está la copia vista desde fuera, de un vistazo. */
enum class Pulso {
    /** Todavía no ha hablado nunca con la nube desde este móvil. */
    SIN_DATOS,
    /** Ha hablado con la nube hace poco: está viva. */
    ACTIVA,
    /** Lleva rato sin hablar con la nube, pero ahora mismo no hay red por la que copiar. */
    ESPERANDO_RED,
    /** Lleva rato sin hablar con la nube y hay red: algo la tiene parada. */
    SIN_CONTACTO
}

/**
 * La SEÑAL DE VIDA de la copia, sin Android dentro (se prueba en la JVM).
 *
 * Dos relojes distintos, apuntados en Ajustes:
 *  - «contacto»: la última vez que la nube CONTESTÓ a la copia de este móvil (es el mismo momento
 *    que la nube apunta en su lado como «visto» de este dispositivo);
 *  - «vida»: la última vez que la copia SE DESPERTÓ sola en segundo plano (alarma, turno
 *    periódico, foto nueva…), hubiera red o no. Si pasa mucho rato sin despertarse, es que el
 *    móvil la ha matado (lo que hacen Xiaomi/MIUI y otros si no se les dice que no).
 */
object Vida {
    /** Sin contacto durante más de esto (con red) = en rojo. La copia pasa cada 15 minutos. */
    const val UMBRAL_MS = 60L * 60 * 1000

    /** Cada cuánto se despierta la copia. */
    const val TURNO_MS = 15L * 60 * 1000

    fun pulso(ahoraMs: Long, contactoMs: Long, hayRed: Boolean, umbralMs: Long = UMBRAL_MS): Pulso = when {
        contactoMs <= 0L -> if (hayRed) Pulso.SIN_DATOS else Pulso.ESPERANDO_RED
        ahoraMs - contactoMs <= umbralMs -> Pulso.ACTIVA
        !hayRed -> Pulso.ESPERANDO_RED
        else -> Pulso.SIN_CONTACTO
    }

    /**
     * Cuánto tiempo ha estado PARADA la copia en segundo plano hasta ahora, o 0 si no se puede
     * decir que lo haya estado. «encendidoMs» es el tiempo que lleva encendido el móvil: el rato
     * que estuvo apagado no cuenta como «el móvil la cortó».
     */
    fun parada(ahoraMs: Long, vidaMs: Long, encendidoMs: Long, umbralMs: Long = UMBRAL_MS): Long {
        if (vidaMs <= 0L || ahoraMs <= vidaMs) return 0L
        val hueco = minOf(ahoraMs - vidaMs, encendidoMs)
        return if (hueco > umbralMs) hueco else 0L
    }

    /** «hace un momento», «hace 5 minutos», «hace 2 horas», «hace 3 días». */
    fun haceCuanto(ahoraMs: Long, antesMs: Long): String {
        val d = duracion(ahoraMs - antesMs)
        return if (d == "un momento") "hace un momento" else "hace $d"
    }

    /** «un momento», «1 minuto», «5 minutos», «1 hora», «2 horas», «1 día», «3 días». */
    fun duracion(ms: Long): String {
        val min = ms / 60000
        return when {
            min < 1 -> "un momento"
            min == 1L -> "1 minuto"
            min < 60 -> "$min minutos"
            min < 120 -> "1 hora"
            min < 48 * 60 -> "${min / 60} horas"
            else -> "${min / (24 * 60)} días"
        }
    }
}

/**
 * Envuelve la API de subidas para apuntar el «contacto»: cada vez que la nube CONTESTA (aunque
 * sea para decir que no falta nada) se avisa a «alContactar». Si la llamada falla, no se apunta.
 */
class NubeConLatido(private val nube: NubeSubidas, private val alContactar: () -> Unit) : NubeSubidas {
    private fun <T> latir(f: () -> T): T {
        val r = f()
        try { alContactar() } catch (t: Throwable) { /* apuntar el latido nunca rompe la copia */ }
        return r
    }
    override fun tiene(hashes: List<String>) = latir { nube.tiene(hashes) }
    override fun subidaIniciar(hash: String, nombre: String, tamano: Long, tomadaMs: Long, origen: String) =
        latir { nube.subidaIniciar(hash, nombre, tamano, tomadaMs, origen) }
    override fun subidaRecibido(id: String) = latir { nube.subidaRecibido(id) }
    override fun subidaCompletar(id: String) = latir { nube.subidaCompletar(id) }
}
