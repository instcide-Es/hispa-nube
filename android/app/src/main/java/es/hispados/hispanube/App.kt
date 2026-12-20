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

        // Todo lo del arranque va blindado: pase lo que pase (canal, WorkManager…), la app NUNCA
        // debe cerrarse al abrir. Si algo falla, se ignora y la pantalla de inicio sale igual.
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                val nm = getSystemService(NotificationManager::class.java)
                val canal = NotificationChannel(
                    SyncWorker.CANAL, getString(R.string.canal_copia_nombre),
                    NotificationManager.IMPORTANCE_LOW
                ).apply { description = getString(R.string.canal_copia_desc) }
                nm.createNotificationChannel(canal)
            }
            // Al actualizar desde una versión que no apuntaba de qué cuenta es el registro de lo ya
            // copiado: es de la cuenta con la que se está dentro ahora mismo (no se olvida nada).
            if (Ajustes.cuentaRegistro.isBlank() && AlmacenSeguro.haySesion(applicationContext)) {
                Ajustes.cuentaRegistro =
                    Cuenta.clave(AlmacenSeguro.usuario(applicationContext), Ajustes.servidorEfectivo)
            }
            // Sin carpetas elegidas no hay nada que poner al día: vacío ya significa «todas».
            if (!Ajustes.carpetasAlDia && Ajustes.buckets.isEmpty()) Ajustes.carpetasAlDia = true
            // Si la copia estaba activada y hay sesión, reprogramarla al arrancar la app.
            if (Ajustes.copiaActiva && AlmacenSeguro.haySesion(applicationContext)) {
                Programador.programar(applicationContext)
            }
        } catch (t: Throwable) {
            // Nunca tumbar el arranque por esto.
        }
    }
}
