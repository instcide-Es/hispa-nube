// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.content.Context
import android.net.Uri

/**
 * La parte con Android del SERVICIO DE SINCRONIZACIÓN DE BORRADOS: junta la papelera de la web (lo
 * que el usuario borró allí), el carrete del móvil y el registro local de «ya copiadas», y decide
 * qué fotos del teléfono se pueden limpiar. NO borra nada por su cuenta: solo calcula los
 * candidatos. El borrado de verdad lo hace la pantalla (MainActivity) con el diálogo del sistema
 * de Android (MediaStore.createDeleteRequest), que pide confirmación a la persona.
 *
 * La lógica de cotejo en sí (por hash y «confirmada en la nube») está en CotejadorBorrados, que se
 * prueba sin móvil.
 */
object SincronizadorBorrados {

    /** Una foto del teléfono que se puede quitar (ya borrada en la web y a salvo en la nube). */
    data class Candidato(val id: Long, val uri: Uri, val nombre: String)

    /**
     * Calcula los candidatos a limpiar del teléfono. Hace RED (pregunta a la nube qué se borró en
     * la web) y lee el carrete y el registro local. Lanza ApiError/IOException si la red o la
     * sesión fallan (el que llama lo captura y no molesta). Si la sincronización está DESACTIVADA,
     * no hay sesión o no hay nada que limpiar, devuelve lista vacía.
     */
    fun candidatos(ctx: Context): List<Candidato> {
        if (!Ajustes.sincronizarBorrados) return emptyList()
        val url = Ajustes.servidorEfectivo
        val token = AlmacenSeguro.leerToken(ctx) ?: return emptyList()
        if (url.isBlank()) return emptyList()

        val borradas = ApiCliente(url, token).borradasEnWeb()
        if (borradas.isEmpty()) return emptyList()

        // Solo las carpetas que se copian: lo de fuera no lo subió la app, así que no estaría
        // «confirmado en la nube» y no se tocaría igualmente; limitarnos a ellas es coherente.
        val medios = Medios.listar(ctx, Medios.seleccion(ctx))
        if (medios.isEmpty()) return emptyList()

        val base = BaseLocal(ctx)
        try {
            val reg = base.registroPorId()
            val pospuestas = base.pospuestasVigentes()
            val locales = medios.mapNotNull { m ->
                val f = reg[m.id] ?: return@mapNotNull null
                // Si el fichero del móvil cambió (otra fecha de modificación), su hash guardado ya
                // no vale: no se usa para borrar (se tratará como pendiente en la próxima copia).
                if (f.fechaMod != m.fechaModMs) return@mapNotNull null
                CotejadorBorrados.Local(m.id, f.hash, f.copiada)
            }
            val aQuitar = CotejadorBorrados.aQuitar(locales, borradas, pospuestas).toHashSet()
            if (aQuitar.isEmpty()) return emptyList()
            return medios.filter { aQuitar.contains(it.id) }
                .map { Candidato(it.id, it.uri, it.nombre) }
        } finally {
            base.close()
        }
    }
}
