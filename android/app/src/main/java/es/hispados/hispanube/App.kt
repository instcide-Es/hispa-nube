// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.app.Application
import android.app.NotificationChannel
import android.app.NotificationManager
import android.os.Build

class App : Application() {
    override fun onCreate() {
        super.onCreate()
        Ajustes.ctxGlobal = applicationContext

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val nm = getSystemService(NotificationManager::class.java)
            val canal = NotificationChannel(
                SyncWorker.CANAL, getString(R.string.canal_copia_nombre),
                NotificationManager.IMPORTANCE_LOW
            ).apply { description = getString(R.string.canal_copia_desc) }
            nm.createNotificationChannel(canal)
        }

        // Si la copia estaba activada y hay sesión, reprogramarla al arrancar la app.
        if (Ajustes.copiaActiva && AlmacenSeguro.haySesion(applicationContext)) {
            Programador.programar(applicationContext)
        }
    }
}
