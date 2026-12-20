// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.os.Build
import androidx.core.app.NotificationCompat

/** Los avisos de la copia: los canales, el aviso fijo del servicio y el de «la copia se ha parado». */
object Avisos {
    /** Canal de los avisos que hay que leer (la copia se ha parado, falta espacio…). */
    const val CANAL = "copia"
    /** Canal del aviso FIJO y discreto del servicio de copia (sin sonido; se puede ocultar). */
    const val CANAL_FIJO = "copia_activa"
    /** Aviso «copiando…» del trabajo de WorkManager (respaldo). */
    const val NOTIF_ID = 4201
    const val NOTIF_PARADA_ID = 4202
    /** Aviso fijo del servicio de copia. */
    const val NOTIF_FIJO_ID = 4203

    fun crearCanales(ctx: Context) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
        val nm = ctx.getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(
            NotificationChannel(CANAL, ctx.getString(R.string.canal_copia_nombre), NotificationManager.IMPORTANCE_LOW)
                .apply { description = ctx.getString(R.string.canal_copia_desc) }
        )
        nm.createNotificationChannel(
            NotificationChannel(CANAL_FIJO, ctx.getString(R.string.canal_fijo_nombre), NotificationManager.IMPORTANCE_LOW)
                .apply {
                    description = ctx.getString(R.string.canal_fijo_desc)
                    setShowBadge(false)
                    setSound(null, null)
                    enableVibration(false)
                }
        )
    }

    private fun abrirApp(ctx: Context): PendingIntent = PendingIntent.getActivity(
        ctx, 0, Intent(ctx, MainActivity::class.java),
        PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
    )

    /** El aviso fijo del servicio: discreto, sin sonido, y al tocarlo abre la app. */
    fun fijo(ctx: Context, texto: String): Notification =
        NotificationCompat.Builder(ctx, CANAL_FIJO)
            .setContentTitle(ctx.getString(R.string.aviso_fijo_titulo))
            .setContentText(texto)
            .setSmallIcon(R.drawable.ic_nube)
            .setOngoing(true)
            .setSilent(true)
            .setOnlyAlertOnce(true)
            .setShowWhen(false)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .setCategory(NotificationCompat.CATEGORY_SERVICE)
            .setContentIntent(abrirApp(ctx))
            .build()

    fun ponerFijo(ctx: Context, texto: String) {
        try {
            val nm = ctx.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
            nm.notify(NOTIF_FIJO_ID, fijo(ctx, texto))
        } catch (t: Throwable) {
            // Un aviso que no se puede actualizar no debe parar la copia.
        }
    }

    fun quitarFijo(ctx: Context) {
        try {
            (ctx.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager).cancel(NOTIF_FIJO_ID)
        } catch (t: Throwable) {
            // es solo limpieza
        }
    }

    /**
     * Si la copia se ha parado por algo que solo puede arreglar la persona, se le dice con un
     * aviso normal (no se queda callada reintentando). Una vez por motivo, no en cada pasada.
     */
    fun avisarParada(ctx: Context, estado: EstadoCopia) {
        try {
            val nm = ctx.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
            if (!estado.detenida) {
                nm.cancel(NOTIF_PARADA_ID)
                Ajustes.ultimoAvisoParada = ""
                return
            }
            if (Ajustes.ultimoAvisoParada == estado.mensaje) return
            val notif = NotificationCompat.Builder(ctx, CANAL)
                .setContentTitle("Hispa Nube: la copia se ha parado")
                .setContentText(estado.mensaje)
                .setStyle(NotificationCompat.BigTextStyle().bigText(estado.mensaje))
                .setSmallIcon(R.drawable.ic_nube)
                .setContentIntent(abrirApp(ctx))
                .setAutoCancel(true)
                .build()
            nm.notify(NOTIF_PARADA_ID, notif)
            Ajustes.ultimoAvisoParada = estado.mensaje
        } catch (t: Throwable) {
            // El aviso es una ayuda: si no se puede poner, la pantalla de la app lo dice igual.
        }
    }
}
