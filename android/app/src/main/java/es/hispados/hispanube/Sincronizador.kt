// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.content.Context
import android.net.Uri
import java.io.IOException
import java.security.MessageDigest

/**
 * El corazón de la copia automática: mira el carrete, calcula el sha256 de lo que falta, pregunta
 * al servidor si ya lo tiene (para no subir duplicados) y sube lo que falte por trozos, de forma
 * reanudable. Nunca confunde «el teléfono» con «la nube»: esto SOLO copia; ver las fotos es la web.
 */
object Sincronizador {

    data class EstadoCopia(val copiadas: Int, val total: Int, val mensaje: String) {
        val pendientes: Int get() = (total - copiadas).coerceAtLeast(0)
    }

    /** Ejecuta una pasada de copia. Lanza IOException si falla la red (para reintentar luego). */
    fun sincronizar(ctx: Context, progreso: (EstadoCopia) -> Unit): EstadoCopia {
        val url = Ajustes.servidorEfectivo
        val token = AlmacenSeguro.leerToken(ctx)
        if (url.isBlank() || token == null) {
            return EstadoCopia(0, 0, "Entra en tu nube desde Ajustes")
        }
        val api = ApiCliente(url, token)
        val base = BaseLocal(ctx)

        val medios = Medios.listar(ctx, Ajustes.buckets)
        val total = medios.size
        val pendientes = medios.filter { base.necesitaSubir(it.id, it.fechaModMs) }
        var copiadas = total - pendientes.size
        progreso(EstadoCopia(copiadas, total, if (pendientes.isEmpty()) "Todo guardado" else "Copiando…"))

        val tanda = ArrayList<Pair<Medio, String>>()

        fun vaciarTanda() {
            if (tanda.isEmpty()) return
            val presentes = api.tiene(tanda.map { it.second })
            for ((m, h) in tanda) {
                if (presentes.contains(h)) {
                    base.marcarCopiada(m.id, m.fechaModMs, h)
                    copiadas++
                    progreso(EstadoCopia(copiadas, total, "Copiando…"))
                }
            }
            for ((m, h) in tanda) {
                if (!presentes.contains(h)) {
                    subirUno(ctx, api, base, m, h)
                    copiadas++
                    progreso(EstadoCopia(copiadas, total, "Copiando “" + m.nombre + "”…"))
                }
            }
            tanda.clear()
        }

        for (m in pendientes) {
            val h = base.hashGuardado(m.id, m.fechaModMs) ?: run {
                val calc = sha256(ctx, m.uri)
                base.guardarHash(m.id, m.fechaModMs, calc)
                calc
            }
            tanda.add(Pair(m, h))
            if (tanda.size >= 100) vaciarTanda()
        }
        vaciarTanda()

        val msg = if (copiadas >= total) "Todo guardado" else "Copiadas $copiadas de $total"
        val estado = EstadoCopia(copiadas, total, msg)
        progreso(estado)
        return estado
    }

    private fun subirUno(ctx: Context, api: ApiCliente, base: BaseLocal, m: Medio, hash: String) {
        val ini = api.subidaIniciar(hash, m.nombre, m.tamano, m.fechaModMs)
        if (ini.estado == "duplicada") {
            base.marcarCopiada(m.id, m.fechaModMs, hash)
            return
        }
        val id = ini.subidaId
        var intentos = 0
        while (intentos < 6) {
            val desde = if (intentos == 0) ini.recibido else api.subidaRecibido(id)
            if (enviarArchivo(ctx, api, m, id, desde)) break
            intentos++
        }
        api.subidaCompletar(id) // verifica hash+tamaño en el servidor; si falta, lanza IOException
        base.marcarCopiada(m.id, m.fechaModMs, hash)
    }

    /** Envía el fichero desde el byte «inicio». Devuelve true si llegó al final; false si hubo un
     *  descuadre de offset (hay que reabrir desde lo que diga el servidor). */
    private fun enviarArchivo(ctx: Context, api: ApiCliente, m: Medio, id: String, inicio: Long): Boolean {
        var offset = inicio
        val ins = ctx.contentResolver.openInputStream(m.uri)
            ?: throw IOException("no se pudo abrir el medio")
        ins.use {
            var saltar = offset
            while (saltar > 0) {
                val s = it.skip(saltar)
                if (s <= 0) throw IOException("no se pudo avanzar en el fichero")
                saltar -= s
            }
            val buf = ByteArray(1 shl 20) // 1 MiB por trozo
            while (true) {
                val n = it.read(buf)
                if (n <= 0) break
                val recibido = api.subidaTrozo(id, offset, buf, n)
                if (recibido != offset + n) return false // descuadre → reabrir
                offset += n
            }
        }
        return true
    }

    private fun sha256(ctx: Context, uri: Uri): String {
        val md = MessageDigest.getInstance("SHA-256")
        val ins = ctx.contentResolver.openInputStream(uri)
            ?: throw IOException("no se pudo leer el medio")
        ins.use {
            val buf = ByteArray(1 shl 20)
            while (true) {
                val n = it.read(buf)
                if (n <= 0) break
                md.update(buf, 0, n)
            }
        }
        return md.digest().joinToString("") { b -> "%02x".format(b) }
    }
}
