// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import java.io.IOException

/** Qué hacer cuando el servidor contesta con un error, según su código HTTP. */
enum class ClaseFallo {
    /** Pasajero (red, servidor ocupado, 5xx, 408, 429): se reintenta más tarde, como siempre. */
    REINTENTAR,
    /** 401/403: la ficha de este móvil ya no vale. Parar y pedir que vuelva a entrar. */
    SESION,
    /** 413: no cabe en la cuenta. Parar y avisar de que la nube está sin espacio. */
    SIN_ESPACIO,
    /** Cualquier otro 4xx: el servidor rechaza ESTA foto y la seguirá rechazando. */
    PERMANENTE
}

fun clasificarFallo(codigo: Int): ClaseFallo = when {
    codigo == 401 || codigo == 403 -> ClaseFallo.SESION
    codigo == 413 -> ClaseFallo.SIN_ESPACIO
    codigo == 408 || codigo == 429 -> ClaseFallo.REINTENTAR
    codigo in 400..499 -> ClaseFallo.PERMANENTE
    else -> ClaseFallo.REINTENTAR
}

/** El fichero del móvil no se puede leer (borrado, a medio escribir, sin permiso…). No es la red. */
class MedioIlegible(mensaje: String, causa: Throwable? = null) : Exception(mensaje, causa)

/** Lo mínimo que la copia necesita saber de una foto o vídeo del carrete. «origen» es la carpeta
 *  del carrete de donde salió (Camera, WhatsApp Images, Screenshots…); el servidor la normaliza
 *  a un nombre bonito para organizar la biblioteca por procedencia. */
data class Elemento(val id: Long, val fechaModMs: Long, val nombre: String, val tamano: Long, val origen: String = "")

/** Cómo está un elemento en el registro del móvil. */
enum class Situacion { PENDIENTE, COPIADA, FALLIDA }

/** Resultado (o progreso) de una pasada de copia. */
data class EstadoCopia(
    val copiadas: Int,
    val total: Int,
    val mensaje: String,
    /** Las que no se pudieron copiar y ya no se reintentan en cada pasada. */
    val fallidas: Int = 0,
    /** La pasada se paró antes de acabar por algo que tiene que arreglar la persona. */
    val detenida: Boolean = false
) {
    val pendientes: Int get() = (total - copiadas - fallidas).coerceAtLeast(0)
}

/** La parte de la API que usa la copia (la implementa ApiCliente; en las pruebas, un doble). */
interface NubeSubidas {
    fun tiene(hashes: List<String>): Set<String>
    fun subidaIniciar(hash: String, nombre: String, tamano: Long, tomadaMs: Long, origen: String): IniSubida
    fun subidaRecibido(id: String): Long
    fun subidaCompletar(id: String): String
}

/** El registro local de qué está copiado y qué no se pudo (lo implementa BaseLocal). */
interface RegistroCopia {
    fun situacion(e: Elemento): Situacion
    fun hashGuardado(e: Elemento): String?
    fun guardarHash(e: Elemento, hash: String)
    fun marcarCopiada(e: Elemento, hash: String)
    /** Apunta un fallo de este elemento. Devuelve true si con este queda como «no se pudo». */
    fun anotarFallo(e: Elemento, hash: String?, definitivo: Boolean): Boolean
}

/** Acceso al contenido de los ficheros del móvil. Lanza MedioIlegible si no se pueden leer. */
interface LectorMedios {
    fun sha256(e: Elemento): String
    /** Envía el fichero desde el byte «desde». true si llegó al final; false si hay que reabrir. */
    fun enviar(e: Elemento, subidaId: String, desde: Long): Boolean
}

/**
 * La lógica de una pasada de copia, sin nada de Android para poder probarla sola.
 *
 * Regla de oro: UNA foto que el servidor rechaza no puede parar a las demás. Antes, cualquier
 * rechazo cortaba la pasada y el móvil reintentaba para siempre tropezando en la misma foto, sin
 * decir nada. Ahora:
 *  - rechazo permanente de una foto (4xx que no sea 401/403/413/429) → se apunta como «no se
 *    pudo», no se reintenta en cada pasada y se SIGUE con las demás;
 *  - 401/403 → se para y se pide volver a entrar en la nube;
 *  - 413 → se para y se avisa de que la nube está sin espacio;
 *  - red caída, 429, 5xx → IOException, y WorkManager reintenta más tarde como siempre.
 */
class Copiador(
    private val api: NubeSubidas,
    private val registro: RegistroCopia,
    private val lector: LectorMedios
) {
    /** El servidor rechazó la subida; «alEmpezar» = ni siquiera la admitió (rechazo seguro). */
    private class Rechazo(val error: ApiError, val alEmpezar: Boolean) : Exception(error.message)

    /** Ejecuta una pasada. Lanza IOException si falla la red (para reintentar luego). */
    fun pasada(elementos: List<Elemento>, progreso: (EstadoCopia) -> Unit): EstadoCopia {
        val total = elementos.size
        var copiadas = 0
        var fallidas = 0
        val pendientes = ArrayList<Elemento>()
        for (e in elementos) {
            when (registro.situacion(e)) {
                Situacion.COPIADA -> copiadas++
                Situacion.FALLIDA -> fallidas++
                Situacion.PENDIENTE -> pendientes.add(e)
            }
        }

        fun estado(mensaje: String, detenida: Boolean = false) =
            EstadoCopia(copiadas, total, mensaje, fallidas, detenida)

        fun final(): EstadoCopia {
            val quedan = total - copiadas - fallidas
            return estado(
                when {
                    quedan <= 0 && fallidas == 0 -> "Todo guardado"
                    quedan <= 0 -> "Todo guardado menos $fallidas que no se " +
                        (if (fallidas == 1) "pudo" else "pudieron") + " copiar"
                    else -> "Copiadas $copiadas de $total"
                }
            )
        }

        fun fallo(e: Elemento, hash: String?, definitivo: Boolean) {
            if (registro.anotarFallo(e, hash, definitivo)) fallidas++
        }

        if (pendientes.isEmpty()) {
            // Latido: aunque no haya nada que copiar, se saluda a la nube. Así la nube sabe que
            // la copia de este móvil sigue viva (se ve cuándo pasó por última vez) y, si la ficha
            // del móvil ya no vale, se avisa ahora y no el día que haya una foto nueva.
            try {
                api.tiene(emptyList())
            } catch (x: ApiError) {
                if (clasificarFallo(x.codigo) == ClaseFallo.SESION) {
                    return estado(mensajeSesion(x), true).also(progreso)
                }
            } catch (x: IOException) {
                // sin red y sin nada que subir: no hay nada que reintentar
            }
        }

        progreso(if (pendientes.isEmpty()) final() else estado("Copiando…"))

        // Devuelve un estado si hay que PARAR la pasada; null si se puede seguir.
        fun vaciar(tanda: List<Pair<Elemento, String>>): EstadoCopia? {
            if (tanda.isEmpty()) return null
            val presentes: Set<String> = try {
                api.tiene(tanda.map { it.second })
            } catch (x: ApiError) {
                if (clasificarFallo(x.codigo) == ClaseFallo.SESION) return estado(mensajeSesion(x), true)
                emptySet() // sin la consulta en bloque se pregunta foto a foto al iniciar
            }
            for ((e, h) in tanda) {
                if (presentes.contains(h)) {
                    registro.marcarCopiada(e, h)
                    copiadas++
                    progreso(estado("Copiando…"))
                }
            }
            for ((e, h) in tanda) {
                if (presentes.contains(h)) continue
                try {
                    subirUno(e, h)
                    copiadas++
                    progreso(estado("Copiando “" + e.nombre + "”…"))
                } catch (x: Rechazo) {
                    when (clasificarFallo(x.error.codigo)) {
                        ClaseFallo.SESION -> return estado(mensajeSesion(x.error), true)
                        ClaseFallo.SIN_ESPACIO -> return estado(MENSAJE_SIN_ESPACIO, true)
                        ClaseFallo.PERMANENTE -> fallo(e, h, x.alEmpezar)
                        ClaseFallo.REINTENTAR -> throw IOException("respuesta " + x.error.codigo)
                    }
                } catch (x: MedioIlegible) {
                    fallo(e, h, false)
                }
            }
            return null
        }

        val tanda = ArrayList<Pair<Elemento, String>>()
        for (e in pendientes) {
            val h = try {
                registro.hashGuardado(e) ?: lector.sha256(e).also { registro.guardarHash(e, it) }
            } catch (x: MedioIlegible) {
                fallo(e, null, false)
                continue
            }
            tanda.add(Pair(e, h))
            if (tanda.size >= TANDA) {
                vaciar(tanda)?.let { progreso(it); return it }
                tanda.clear()
            }
        }
        vaciar(tanda)?.let { progreso(it); return it }

        val fin = final()
        progreso(fin)
        return fin
    }

    private fun subirUno(e: Elemento, hash: String) {
        val ini = try {
            api.subidaIniciar(hash, e.nombre, e.tamano, e.fechaModMs, e.origen)
        } catch (x: ApiError) {
            throw Rechazo(x, alEmpezar = true)
        }
        if (ini.estado == "duplicada") {
            registro.marcarCopiada(e, hash)
            return
        }
        val id = ini.subidaId
        try {
            var intentos = 0
            while (intentos < 6) {
                val desde = if (intentos == 0) ini.recibido else api.subidaRecibido(id)
                if (lector.enviar(e, id, desde)) break
                intentos++
            }
            api.subidaCompletar(id) // el servidor verifica hash y tamaño
        } catch (x: ApiError) {
            throw Rechazo(x, alEmpezar = false)
        }
        registro.marcarCopiada(e, hash)
    }

    companion object {
        const val TANDA = 100
        const val MENSAJE_SIN_ESPACIO =
            "Tu nube está sin espacio. Libera sitio o pide más espacio y la copia seguirá sola."
        const val MENSAJE_SESION = "Vuelve a entrar en tu nube desde Ajustes."

        fun mensajeSesion(x: ApiError): String {
            // Con 403 el servidor explica el motivo (cuenta deshabilitada, falta el segundo factor…).
            val motivo = x.message.orEmpty().trim()
            return if (x.codigo == 403 && motivo.isNotEmpty()) "$MENSAJE_SESION $motivo" else MENSAJE_SESION
        }

    }
}
