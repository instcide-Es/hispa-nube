// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.app.AlarmManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.SystemClock
import android.provider.MediaStore
import androidx.work.Constraints
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.OutOfQuotaPolicy
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import java.util.concurrent.TimeUnit

/**
 * Programa (y cancela) la copia automática. Quien copia de verdad es el servicio fijo
 * (CopiaService); aquí se le arranca y se le ponen las redes de seguridad que lo vuelven a
 * levantar si el móvil lo corta: una alarma cada 15 minutos y los trabajos de WorkManager (el
 * periódico y el vigía del carrete), que además saben copiar solos si el servicio no puede arrancar.
 */
object Programador {

    private fun restricciones(): Constraints {
        val red = if (Ajustes.soloWifi) NetworkType.UNMETERED else NetworkType.CONNECTED
        return Constraints.Builder().setRequiredNetworkType(red).build()
    }

    /** Copia periódica (cada ~15 min, el mínimo que permite Android) mientras esté activa. */
    fun programar(ctx: Context) {
        val req = PeriodicWorkRequestBuilder<SyncWorker>(15, TimeUnit.MINUTES)
            .setConstraints(restricciones())
            .build()
        WorkManager.getInstance(ctx).enqueueUniquePeriodicWork(
            SyncWorker.TRABAJO_PERIODICO, ExistingPeriodicWorkPolicy.UPDATE, req
        )
        vigilar(ctx)
        programarAlarma(ctx)
        CopiaService.arrancar(ctx, pasada = false)
    }

    private fun alarma(ctx: Context): PendingIntent = PendingIntent.getBroadcast(
        ctx, 1, Intent(ctx, ArranqueReceiver::class.java).setAction(ArranqueReceiver.ACCION_LATIDO),
        PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
    )

    /**
     * La alarma que despierta la copia aunque el móvil esté en reposo: suena dentro de «enMs», y
     * quien la recibe (ArranqueReceiver) levanta el servicio, pide una pasada y pone la siguiente.
     * Exacta si Android deja (permiso de alarmas exactas, que viene dado en la mayoría de móviles
     * y siempre que la app está libre del ahorro de batería); si no, aproximada.
     */
    fun programarAlarma(ctx: Context, enMs: Long = Vida.TURNO_MS) {
        try {
            val am = ctx.getSystemService(Context.ALARM_SERVICE) as AlarmManager
            val cuando = SystemClock.elapsedRealtime() + enMs
            val pi = alarma(ctx)
            val exacta = Build.VERSION.SDK_INT < Build.VERSION_CODES.S || am.canScheduleExactAlarms()
            try {
                if (exacta) am.setExactAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, cuando, pi)
                else am.setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, cuando, pi)
            } catch (s: SecurityException) {
                am.setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, cuando, pi)
            }
        } catch (t: Throwable) {
            // sin alarma: quedan el servicio y WorkManager
        }
    }

    private fun cancelarAlarma(ctx: Context) {
        try {
            (ctx.getSystemService(Context.ALARM_SERVICE) as AlarmManager).cancel(alarma(ctx))
        } catch (t: Throwable) { }
    }

    /**
     * Vigía del carrete: Android avisa en cuanto entra una foto o un vídeo nuevo (una foto hecha,
     * una recibida por WhatsApp, una captura…) y entonces se lanza una copia, sin esperar al turno
     * de los 15 minutos. El vigía sirve para UN aviso; cada pasada de copia lo vuelve a armar.
     * Es una ayuda: si no se puede armar, la copia periódica sigue haciendo su trabajo.
     */
    fun vigilar(ctx: Context) {
        try {
            val cond = Constraints.Builder()
                .addContentUriTrigger(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, true)
                .addContentUriTrigger(MediaStore.Video.Media.EXTERNAL_CONTENT_URI, true)
                .setTriggerContentUpdateDelay(5, TimeUnit.SECONDS)
                .setTriggerContentMaxDelay(60, TimeUnit.SECONDS)
                .build()
            val req = OneTimeWorkRequestBuilder<VigiaWorker>().setConstraints(cond).build()
            WorkManager.getInstance(ctx).enqueueUniqueWork(
                VigiaWorker.TRABAJO, ExistingWorkPolicy.KEEP, req
            )
        } catch (t: Throwable) {
            // sin vigía: queda la copia periódica
        }
    }

    /**
     * Lanza una copia AHORA (cuando el usuario pulsa «Copiar ahora», al abrir la app, al sonar la
     * alarma, al encender el móvil…). La hace el servicio fijo; si Android no deja arrancarlo en
     * este momento, la hace un trabajo de WorkManager.
     */
    fun copiarAhora(ctx: Context) {
        if (CopiaService.arrancar(ctx, pasada = true)) return
        copiarConTrabajo(ctx)
    }

    /** La copia hecha por WorkManager (el respaldo de cuando el servicio no puede arrancar). */
    fun copiarConTrabajo(ctx: Context) {
        val req = OneTimeWorkRequestBuilder<SyncWorker>()
            .setConstraints(restricciones())
            .setExpedited(OutOfQuotaPolicy.RUN_AS_NON_EXPEDITED_WORK_REQUEST)
            .build()
        WorkManager.getInstance(ctx).enqueueUniqueWork(
            SyncWorker.TRABAJO_AHORA, ExistingWorkPolicy.KEEP, req
        )
    }

    fun cancelar(ctx: Context) {
        WorkManager.getInstance(ctx).cancelUniqueWork(SyncWorker.TRABAJO_PERIODICO)
        WorkManager.getInstance(ctx).cancelUniqueWork(SyncWorker.TRABAJO_AHORA)
        WorkManager.getInstance(ctx).cancelUniqueWork(VigiaWorker.TRABAJO)
        cancelarAlarma(ctx)
        CopiaService.parar(ctx)
    }

    /**
     * Ha cambiado «solo con Wi-Fi»: lo que estaba en cola se quedó con la condición de red de
     * antes (un «Copiar ahora» esperando un Wi-Fi que ya no se exige no arrancaría nunca, y con
     * él en cola los siguientes se ignoran). Se vuelve a programar todo con la condición nueva.
     */
    fun reprogramar(ctx: Context) {
        WorkManager.getInstance(ctx).cancelUniqueWork(SyncWorker.TRABAJO_AHORA)
        programar(ctx)
        copiarAhora(ctx)
    }
}
