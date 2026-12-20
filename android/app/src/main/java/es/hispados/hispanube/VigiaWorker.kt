// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.content.Context
import androidx.work.Worker
import androidx.work.WorkerParameters

/**
 * El vigía del carrete (ver Programador.vigilar): Android lo despierta cuando entra una foto o un
 * vídeo nuevo en el móvil. No copia nada él: pide una copia ahora, y esa copia lo vuelve a armar.
 */
class VigiaWorker(ctx: Context, params: WorkerParameters) : Worker(ctx, params) {
    override fun doWork(): Result {
        try {
            if (Ajustes.copiaActiva && AlmacenSeguro.haySesion(applicationContext)) {
                Ajustes.marcarVida()
                Programador.copiarAhora(applicationContext)
            }
        } catch (t: Throwable) {
            // nunca tumbar el proceso por el vigía
        }
        return Result.success()
    }

    companion object {
        const val TRABAJO = "hispa_nube_vigia"
    }
}
