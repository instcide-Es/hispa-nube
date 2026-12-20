// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.work.CoroutineWorker
import androidx.work.ForegroundInfo
import androidx.work.WorkerParameters
import androidx.work.workDataOf
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.IOException

/**
 * Worker que hace la copia en SEGUNDO PLANO de verdad: WorkManager lo arranca aunque el móvil
 * esté en reposo, y aquí lo convertimos en un «servicio en primer plano» con aviso persistente
 * (lo que mantiene viva la subida). Si se corta la red, devuelve «reintentar» y WorkManager lo
 * vuelve a lanzar más tarde.
 */
class SyncWorker(ctx: Context, params: WorkerParameters) : CoroutineWorker(ctx, params) {

    override suspend fun getForegroundInfo(): ForegroundInfo =
        crearForegroundInfo("Preparando la copia…")

    override suspend fun doWork(): Result {
        return try {
            // Servicio en primer plano con su aviso. Si Android no deja ponerlo ahora (p. ej. la
            // app está en segundo plano sin la exención de batería), se copia igualmente: es
            // mejor una copia sin aviso que ninguna copia.
            try {
                setForeground(getForegroundInfo())
            } catch (c: CancellationException) {
                throw c
            } catch (t: Throwable) {
                // sin primer plano; se sigue
            }
            val estado = withContext(Dispatchers.IO) {
                Sincronizador.sincronizar(applicationContext, parar = { isStopped }) { e ->
                    actualizarAviso(e.mensaje + "  (" + e.copiadas + "/" + e.total + ")")
                    setProgressAsync(
                        workDataOf(
                            "copiadas" to e.copiadas, "total" to e.total, "mensaje" to e.mensaje,
                            "fallidas" to e.fallidas
                        )
                    )
                }
            }
            Ajustes.guardarEstado(
                applicationContext, estado.copiadas, estado.pendientes, estado.mensaje,
                estado.fallidas, estado.detenida
            )
            avisarParada(estado)
            // Si se paró por algo que tiene que arreglar la persona (volver a entrar, sin espacio),
            // insistir enseguida no sirve: la copia periódica lo vuelve a intentar más tarde.
            Result.success()
        } catch (c: CancellationException) {
            throw c // Android o el usuario pararon el trabajo: no es un fallo
        } catch (e: IOException) {
            // Corte de red o del servidor: reintentar más tarde (WorkManager aplica su espera).
            Result.retry()
        } catch (t: Throwable) {
            // CUALQUIER otro fallo (parseo, servicio en primer plano, memoria…): no tumbar el
            // proceso nunca; se reintenta más tarde. La pantalla de la app sigue abriéndose igual.
            Result.retry()
        } finally {
            retirarAviso()
            // Volver a armar el vigía del carrete: la próxima foto nueva lanza otra copia.
            if (Ajustes.copiaActiva) Programador.vigilar(applicationContext)
        }
    }

    /**
     * Quita el aviso de «copiando» si se ha quedado huérfano. Mientras el servicio en primer plano
     * sigue en marcha Android ignora esta orden (el aviso es suyo), así que solo hace efecto cuando
     * el trabajo se paró y una actualización tardía del aviso lo dejó fijo sin nadie detrás.
     */
    private fun retirarAviso() {
        try {
            val nm = applicationContext.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
            nm.cancel(NOTIF_ID)
        } catch (t: Throwable) {
            // nada: es solo limpieza
        }
    }

    /**
     * Si la copia se ha parado por algo que solo puede arreglar la persona, se le dice con un
     * aviso normal (no se queda callada reintentando). Una vez por motivo, no en cada pasada.
     */
    private fun avisarParada(estado: EstadoCopia) {
        try {
            val nm = applicationContext.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
            if (!estado.detenida) {
                nm.cancel(NOTIF_PARADA_ID)
                Ajustes.ultimoAvisoParada = ""
                return
            }
            if (Ajustes.ultimoAvisoParada == estado.mensaje) return
            val abrir = PendingIntent.getActivity(
                applicationContext, 0,
                Intent(applicationContext, MainActivity::class.java),
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )
            val notif = NotificationCompat.Builder(applicationContext, CANAL)
                .setContentTitle("Hispa Nube: la copia se ha parado")
                .setContentText(estado.mensaje)
                .setStyle(NotificationCompat.BigTextStyle().bigText(estado.mensaje))
                .setSmallIcon(R.drawable.ic_nube)
                .setContentIntent(abrir)
                .setAutoCancel(true)
                .build()
            nm.notify(NOTIF_PARADA_ID, notif)
            Ajustes.ultimoAvisoParada = estado.mensaje
        } catch (t: Throwable) {
            // El aviso es una ayuda: si no se puede poner, la pantalla de la app lo dice igual.
        }
    }

    private fun crearForegroundInfo(texto: String): ForegroundInfo {
        val notif = construirNotif(texto)
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            ForegroundInfo(NOTIF_ID, notif, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
        } else {
            ForegroundInfo(NOTIF_ID, notif)
        }
    }

    private fun construirNotif(texto: String): Notification =
        NotificationCompat.Builder(applicationContext, CANAL)
            .setContentTitle("Hispa Nube")
            .setContentText(texto)
            .setSmallIcon(R.drawable.ic_nube)
            .setOngoing(true)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .build()

    private fun actualizarAviso(texto: String) {
        if (isStopped) return // el trabajo ya está parado: no dejar un aviso fijo sin nadie detrás
        try {
            val nm = applicationContext.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
            nm.notify(NOTIF_ID, construirNotif(texto))
        } catch (t: Throwable) {
            // Un aviso que no se puede actualizar no debe parar la copia.
        }
    }

    companion object {
        const val CANAL = "copia"
        const val NOTIF_ID = 4201
        const val NOTIF_PARADA_ID = 4202
        const val TRABAJO_PERIODICO = "hispa_nube_copia_periodica"
        const val TRABAJO_AHORA = "hispa_nube_copia_ahora"
    }
}
