// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.content.Context
import java.io.InputStream
import java.security.MessageDigest
import java.util.concurrent.CancellationException
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.withLock

/**
 * El corazón de la copia automática: mira el carrete, calcula el sha256 de lo que falta, pregunta
 * al servidor si ya lo tiene (para no subir duplicados) y sube lo que falte por trozos, de forma
 * reanudable. Nunca confunde «el teléfono» con «la nube»: esto SOLO copia; ver las fotos es la web.
 *
 * Aquí está solo lo que toca Android (carrete y ficheros); las decisiones de la pasada (qué se
 * sube, qué se salta, cuándo se para) están en Copiador, que se prueba sin móvil.
 */
object Sincronizador {

    /** Solo una pasada a la vez: la copia periódica y «Copiar ahora» pueden coincidir, y dos
     *  pasadas subiendo la misma foto a la vez se estorban. La segunda espera a la primera (y al
     *  entrar encuentra el trabajo hecho). */
    private val cerrojo = ReentrantLock()

    /**
     * Ejecuta una pasada de copia. Lanza IOException si falla la red (para reintentar luego).
     * «parar» dice si Android ha parado el trabajo (se fue el Wi-Fi, se desactivó la copia…): si
     * es así se deja de subir enseguida, con CancellationException, en vez de seguir por detrás.
     */
    fun sincronizar(
        ctx: Context, parar: () -> Boolean = { false }, progreso: (EstadoCopia) -> Unit
    ): EstadoCopia = cerrojo.withLock {
        if (parar()) throw CancellationException("copia parada")
        pasada(ctx, parar, progreso)
    }

    private fun pasada(ctx: Context, parar: () -> Boolean, progreso: (EstadoCopia) -> Unit): EstadoCopia {
        val url = Ajustes.servidorEfectivo
        val token = AlmacenSeguro.leerToken(ctx)
        if (url.isBlank() || token == null) {
            return EstadoCopia(0, 0, "Entra en tu nube desde Ajustes")
        }
        val api = ApiCliente(url, token)
        val base = BaseLocal(ctx)
        try {
            val medios = Medios.listar(ctx, Medios.seleccion(ctx))
            val porId = medios.associateBy { it.id }
            // La carpeta del carrete viaja como «origen»: así el servidor organiza la biblioteca
            // por procedencia (Cámara, WhatsApp, Capturas…) sin que la app decida nada.
            val elementos = medios.map {
                Elemento(it.id, it.fechaModMs, it.nombre, it.tamano, Carpetas.origen(it.bucketNombre, it.ruta))
            }
            // Cada respuesta de la nube se apunta como «contacto» (la señal de vida de la pantalla).
            val conLatido = NubeConLatido(api) { Ajustes.marcarContacto() }
            return Copiador(conLatido, base, LectorCarrete(ctx, api, porId, parar)).pasada(elementos) { e ->
                if (parar()) throw CancellationException("copia parada")
                progreso(e)
            }
        } finally {
            base.close()
        }
    }

    /** Lee los ficheros del carrete. Todo fallo de LECTURA del móvil es MedioIlegible (no red). */
    private class LectorCarrete(
        private val ctx: Context,
        private val api: ApiCliente,
        private val porId: Map<Long, Medio>,
        private val parar: () -> Boolean
    ) : LectorMedios {

        private fun abrir(e: Elemento): InputStream {
            val m = porId[e.id] ?: throw MedioIlegible("medio desconocido")
            return try {
                ctx.contentResolver.openInputStream(m.uri)
            } catch (x: Exception) {
                throw MedioIlegible("no se pudo abrir el medio", x)
            } ?: throw MedioIlegible("no se pudo abrir el medio")
        }

        private fun leer(ins: InputStream, buf: ByteArray): Int =
            try { ins.read(buf) } catch (x: Exception) { throw MedioIlegible("no se pudo leer el medio", x) }

        override fun sha256(e: Elemento): String {
            val md = MessageDigest.getInstance("SHA-256")
            abrir(e).use {
                val buf = ByteArray(1 shl 20)
                while (true) {
                    val n = leer(it, buf)
                    if (n <= 0) break
                    md.update(buf, 0, n)
                }
            }
            return md.digest().joinToString("") { b -> "%02x".format(b) }
        }

        /** Envía el fichero desde el byte «desde». Devuelve true si llegó al final; false si hubo
         *  un descuadre de offset (hay que reabrir desde lo que diga el servidor). */
        override fun enviar(e: Elemento, subidaId: String, desde: Long): Boolean {
            var offset = desde
            abrir(e).use {
                var saltar = offset
                while (saltar > 0) {
                    val s = try { it.skip(saltar) } catch (x: Exception) {
                        throw MedioIlegible("no se pudo avanzar en el fichero", x)
                    }
                    if (s <= 0) throw MedioIlegible("no se pudo avanzar en el fichero")
                    saltar -= s
                }
                val buf = ByteArray(1 shl 20) // 1 MiB por trozo
                while (true) {
                    val n = leer(it, buf)
                    if (n <= 0) break
                    // Entre trozo y trozo: si el trabajo se ha parado, no se sube ni uno más (lo
                    // subido no se pierde: la próxima pasada sigue por donde iba).
                    if (parar()) throw CancellationException("copia parada")
                    val recibido = api.subidaTrozo(subidaId, offset, buf, n)
                    Ajustes.marcarContacto()
                    if (recibido != offset + n) return false // descuadre → reabrir
                    offset += n
                }
            }
            return true
        }
    }
}
