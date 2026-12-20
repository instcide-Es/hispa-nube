// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent

/**
 * Al ACTUALIZAR la app o al encender el móvil, la copia sigue sola: se vuelve a programar y se
 * lanza una pasada, sin que nadie tenga que abrir la app. (Al actualizar, Android cierra la app;
 * sin esto la copia no volvía hasta su siguiente turno o, en algunos móviles, hasta abrirla.)
 */
class ArranqueReceiver : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent?) {
        val accion = intent?.action ?: return
        if (accion != Intent.ACTION_MY_PACKAGE_REPLACED && accion != Intent.ACTION_BOOT_COMPLETED) return
        try {
            val app = ctx.applicationContext
            if (Ajustes.copiaActiva && AlmacenSeguro.haySesion(app)) {
                Programador.programar(app)
                Programador.copiarAhora(app)
            }
        } catch (t: Throwable) {
            // Nunca cerrar la app por esto: queda la copia periódica ya programada.
        }
    }
}
