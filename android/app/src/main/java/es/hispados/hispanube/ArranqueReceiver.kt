// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent

/**
 * Lo que vuelve a levantar la copia sin que nadie abra la app:
 *  - al ACTUALIZAR la app o al ENCENDER el móvil (Android cierra la app en los dos casos);
 *  - cada 15 minutos, la ALARMA de la copia (ver Programador.programarAlarma), que además
 *    despierta al móvil si está en reposo.
 * En los tres casos se arranca el servicio fijo y se pide una pasada.
 */
class ArranqueReceiver : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent?) {
        val accion = intent?.action ?: return
        if (accion !in ACCIONES) return
        try {
            val app = ctx.applicationContext
            if (Ajustes.copiaActiva && AlmacenSeguro.haySesion(app)) {
                Ajustes.marcarVida()
                if (accion == ACCION_LATIDO) Programador.programarAlarma(app) else Programador.programar(app)
                Programador.copiarAhora(app)
            }
        } catch (t: Throwable) {
            // Nunca cerrar la app por esto: queda la copia periódica ya programada.
        }
    }

    companion object {
        /** La alarma de la copia. */
        const val ACCION_LATIDO = "es.hispados.hispanube.LATIDO"
        private val ACCIONES = setOf(
            Intent.ACTION_MY_PACKAGE_REPLACED, Intent.ACTION_BOOT_COMPLETED,
            "android.intent.action.QUICKBOOT_POWERON", ACCION_LATIDO
        )
    }
}
