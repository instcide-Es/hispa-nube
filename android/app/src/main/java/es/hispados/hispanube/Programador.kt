// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.content.Context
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

/** Programa (y cancela) la copia automática con WorkManager. */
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

    /** Lanza una copia AHORA (cuando el usuario pulsa «Copiar ahora» o al abrir la app). */
    fun copiarAhora(ctx: Context) {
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
