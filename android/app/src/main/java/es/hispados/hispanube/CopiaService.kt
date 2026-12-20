// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.database.ContentObserver
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import android.os.SystemClock
import android.provider.MediaStore
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import androidx.lifecycle.MutableLiveData
import java.io.IOException
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.concurrent.CancellationException
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

/** El avance de la pasada que está haciendo el servicio (null = no hay ninguna en marcha). */
object Avance {
    val vivo = MutableLiveData<EstadoCopia?>(null)
}

/** ¿Hay ahora mismo una red por la que se pueda copiar (respetando «solo con Wi-Fi»)? */
object Red {
    fun sirve(ctx: Context): Boolean = try {
        val cm = ctx.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
        val caps = cm.activeNetwork?.let { cm.getNetworkCapabilities(it) }
        caps != null && caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET) &&
            (!Ajustes.soloWifi || caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED))
    } catch (t: Throwable) {
        true // si no se puede saber, se intenta: lo peor es un fallo de red que se reintenta
    }
}

/**
 * EL SERVICIO DE COPIA: un servicio en primer plano de verdad, con un aviso fijo y discreto, que
 * se queda vivo aunque se cierre o se deslice la app (como hacen Nextcloud o Syncthing). Mientras
 * vive, el proceso de la app no se va, y él mismo hace la copia:
 *  - cada 15 minutos (su propio turno y, por si el móvil duerme, una alarma: ver Programador);
 *  - en cuanto entra una foto o un vídeo nuevo en el móvil;
 *  - en cuanto vuelve la red (el Wi-Fi de casa, por ejemplo).
 *
 * Si Android lo mata, START_STICKY pide que lo vuelva a levantar; y la alarma, el arranque del
 * móvil, la actualización de la app, WorkManager y abrir la app lo vuelven a arrancar.
 *
 * LO QUE NO PUEDE HACER NINGÚN CÓDIGO: en Xiaomi/MIUI (y en Huawei, Oppo, Vivo…), si la persona
 * no activa el «Inicio automático» y no quita la restricción de batería, el móvil mata el proceso
 * entero y además impide que nada lo vuelva a arrancar. Para eso está la guía de la pantalla
 * principal (GuiaAjustes).
 */
class CopiaService : Service() {

    private val hilo = Executors.newSingleThreadExecutor()
    private val mano = Handler(Looper.getMainLooper())
    private val enCola = AtomicBoolean(false)
    @Volatile private var repetir = false
    @Volatile private var parado = false
    @Volatile private var ultimaBuenaMs = 0L   // reloj del sistema (elapsedRealtime) de la última pasada sin fallos
    @Volatile private var reintentos = 0
    private var observador: ContentObserver? = null
    private var redCb: ConnectivityManager.NetworkCallback? = null
    @Volatile private var redServia = false

    private val turno = object : Runnable {
        override fun run() {
            if (parado) return
            Ajustes.marcarVida()
            pedirPasada(forzar = false)
            mano.postDelayed(this, Vida.TURNO_MS)
        }
    }
    private val porMedioNuevo = Runnable { Ajustes.marcarVida(); pedirPasada(forzar = true) }
    private val porRed = Runnable { pedirPasada(forzar = true) }
    private val reintento = Runnable { pedirPasada(forzar = true) }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        viva = true
        try { Ajustes.ctxGlobal = applicationContext } catch (t: Throwable) { }
        vigilarCarrete()
        vigilarRed()
        mano.postDelayed(turno, Vida.TURNO_MS)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        // Lo primero, SIEMPRE, ponerse en primer plano: quien arranca el servicio se ha
        // comprometido con Android a que el aviso sale enseguida.
        val enPrimerPlano = try {
            val tipo = if (Build.VERSION.SDK_INT >= 34) ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE else 0
            ServiceCompat.startForeground(this, Avisos.NOTIF_FIJO_ID, Avisos.fijo(this, textoReposo()), tipo)
            true
        } catch (t: Throwable) {
            false // Android no deja ahora (app en segundo plano sin permiso): queda WorkManager
        }
        if (!enPrimerPlano || !debeVivir()) {
            apagar()
            return START_NOT_STICKY
        }
        try { Programador.programarAlarma(applicationContext) } catch (t: Throwable) { }
        // intent == null: Android lo ha vuelto a levantar tras matarlo (START_STICKY).
        if (intent == null) Ajustes.marcarVida()
        pedirPasada(forzar = intent == null || intent.action == ACCION_PASADA)
        return START_STICKY
    }

    /** Al deslizar la app de las recientes el servicio sigue; por si el móvil lo corta de todos
     *  modos, se deja una alarma cercana que lo vuelve a levantar. */
    override fun onTaskRemoved(rootIntent: Intent?) {
        try { if (debeVivir()) Programador.programarAlarma(applicationContext, 5000L) } catch (t: Throwable) { }
        super.onTaskRemoved(rootIntent)
    }

    override fun onDestroy() {
        viva = false
        parado = true
        mano.removeCallbacksAndMessages(null)
        try { observador?.let { contentResolver.unregisterContentObserver(it) } } catch (t: Throwable) { }
        try {
            redCb?.let { (getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager).unregisterNetworkCallback(it) }
        } catch (t: Throwable) { }
        hilo.shutdown()
        Avance.vivo.postValue(null)
        Avisos.quitarFijo(applicationContext)
        // Si lo ha parado el sistema y no la persona, que una alarma lo vuelva a levantar.
        try { if (debeVivir()) Programador.programarAlarma(applicationContext, 5000L) } catch (t: Throwable) { }
        super.onDestroy()
    }

    private fun debeVivir(): Boolean = try {
        Ajustes.copiaActiva && AlmacenSeguro.haySesion(applicationContext)
    } catch (t: Throwable) { false }

    private fun apagar() {
        parado = true
        try { ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE) } catch (t: Throwable) { }
        stopSelf()
    }

    // --- Disparadores propios (mientras el servicio vive) -------------------------------------

    private fun vigilarCarrete() {
        try {
            val o = object : ContentObserver(mano) {
                override fun onChange(selfChange: Boolean) {
                    // Varias fotos seguidas (una ráfaga, un álbum de WhatsApp) = una sola pasada.
                    mano.removeCallbacks(porMedioNuevo)
                    mano.postDelayed(porMedioNuevo, 6000L)
                }
            }
            contentResolver.registerContentObserver(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, true, o)
            contentResolver.registerContentObserver(MediaStore.Video.Media.EXTERNAL_CONTENT_URI, true, o)
            observador = o
        } catch (t: Throwable) {
            // sin vigía propio: quedan el turno, la alarma y el vigía de WorkManager
        }
    }

    private fun vigilarRed() {
        try {
            val cm = getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
            redServia = Red.sirve(this)
            val cb = object : ConnectivityManager.NetworkCallback() {
                private fun mirar() {
                    val sirve = Red.sirve(this@CopiaService)
                    if (sirve && !redServia) {
                        mano.removeCallbacks(porRed)
                        mano.postDelayed(porRed, 3000L)
                    }
                    redServia = sirve
                }
                override fun onAvailable(network: Network) = mirar()
                override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) = mirar()
                override fun onLost(network: Network) { redServia = false }
            }
            cm.registerDefaultNetworkCallback(cb)
            redCb = cb
        } catch (t: Throwable) {
            // sin aviso de red: quedan el turno y la alarma
        }
    }

    // --- La pasada ---------------------------------------------------------------------------

    /**
     * Pide una pasada de copia. Solo hay una a la vez: si ya hay una en marcha, se apunta que al
     * acabar hay que dar otra vuelta (puede haber entrado una foto mientras tanto). Sin «forzar»,
     * si hace muy poco que se pasó sin fallos no se repite (el turno y la alarma coinciden).
     */
    private fun pedirPasada(forzar: Boolean) {
        if (parado) return
        if (!forzar && ultimaBuenaMs > 0 && SystemClock.elapsedRealtime() - ultimaBuenaMs < 5 * 60 * 1000L) return
        if (!enCola.compareAndSet(false, true)) {
            repetir = true
            return
        }
        try {
            hilo.execute {
                try {
                    do {
                        repetir = false
                        pasada()
                    } while (repetir && !parado)
                } finally {
                    enCola.set(false)
                    if (repetir && !parado) mano.post { pedirPasada(forzar = true) }
                }
            }
        } catch (t: Throwable) {
            enCola.set(false)
        }
    }

    private fun pasada() {
        val app = applicationContext
        if (!debeVivir()) {
            mano.post { apagar() }
            return
        }
        if (!Red.sirve(app)) {
            Avisos.ponerFijo(app, getString(if (Ajustes.soloWifi) R.string.aviso_fijo_sin_wifi else R.string.aviso_fijo_sin_red))
            return
        }
        // Mientras copia, el móvil no se duerme a medias (con tope, y renovado con cada avance).
        val candado = try {
            (getSystemService(Context.POWER_SERVICE) as PowerManager)
                .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "hispanube:copia")
                .apply { setReferenceCounted(false); acquire(TOPE_DESPIERTO_MS) }
        } catch (t: Throwable) { null }
        var ultimoAviso = 0L
        val contactosAntes = Ajustes.contactos
        try {
            val estado = Sincronizador.sincronizar(app, parar = { parado || !Ajustes.copiaActiva }) { e ->
                Avance.vivo.postValue(e)
                val ahora = SystemClock.elapsedRealtime()
                if (ahora - ultimoAviso > 1000L) {
                    ultimoAviso = ahora
                    try { candado?.acquire(TOPE_DESPIERTO_MS) } catch (t: Throwable) { }
                    if (e.pendientes > 0) Avisos.ponerFijo(app, e.mensaje + "  (" + e.copiadas + "/" + e.total + ")")
                }
            }
            Ajustes.guardarEstado(app, estado.copiadas, estado.pendientes, estado.mensaje, estado.fallidas, estado.detenida)
            Avisos.avisarParada(app, estado)
            if (Ajustes.contactos != contactosAntes) {
                ultimaBuenaMs = SystemClock.elapsedRealtime()
                reintentos = 0
            } else {
                // Sin nada que subir, la pasada «acaba bien» aunque la nube no haya contestado
                // al saludo: no cuenta como hecha, se vuelve a intentar pronto.
                reintentarPronto()
            }
        } catch (c: CancellationException) {
            // se desactivó la copia o se paró el servicio: no es un fallo
        } catch (e: IOException) {
            // Corte de red o del servidor: se reintenta pronto; después, el turno.
            reintentarPronto()
        } catch (t: Throwable) {
            // CUALQUIER otro fallo: el servicio no se cae nunca por una pasada; vuelve en su turno.
        } finally {
            try { candado?.release() } catch (t: Throwable) { }
            Avance.vivo.postValue(null)
            if (!parado) Avisos.ponerFijo(app, textoReposo())
            // Si justo mientras tanto se ha parado el servicio, que no quede el aviso fijo huérfano.
            if (parado) Avisos.quitarFijo(app)
            // El vigía de WorkManager sirve para un aviso: se vuelve a armar tras cada pasada.
            try { if (Ajustes.copiaActiva) Programador.vigilar(app) } catch (t: Throwable) { }
        }
    }

    /** La nube no ha contestado: se reintenta a los 1, 2 y 4 minutos; después ya queda el turno
     *  de los 15 minutos (y el aviso de que vuelve la red). */
    private fun reintentarPronto() {
        if (reintentos >= 3 || parado) return
        val espera = (1L shl reintentos) * 60 * 1000L
        reintentos++
        mano.removeCallbacks(reintento)
        mano.postDelayed(reintento, espera)
    }

    /** Lo que dice el aviso fijo cuando no está copiando. */
    private fun textoReposo(): String = try {
        val contacto = Ajustes.ultimoContactoMs
        when {
            Ajustes.ultDetenida(this) && Ajustes.ultMensaje(this).isNotBlank() -> Ajustes.ultMensaje(this)
            contacto <= 0L -> getString(R.string.aviso_fijo_reposo)
            else -> getString(
                R.string.aviso_fijo_ultima,
                SimpleDateFormat("HH:mm", Locale.getDefault()).format(Date(contacto))
            )
        }
    } catch (t: Throwable) {
        "Copia de seguridad activa"
    }

    companion object {
        /** Arrancar (o mantener) el servicio sin pedir más que lo que toque por turno. */
        const val ACCION_VIGILAR = "es.hispados.hispanube.VIGILAR"
        /** Arrancar el servicio y copiar ya. */
        const val ACCION_PASADA = "es.hispados.hispanube.PASADA"
        /** Tope de tiempo con el móvil despierto sin que la copia avance. */
        private const val TOPE_DESPIERTO_MS = 30 * 60 * 1000L

        /** El servicio está en marcha en este proceso. */
        @Volatile var viva = false
            private set

        /**
         * Arranca el servicio (o le pide una pasada si ya está). Devuelve false si Android no deja
         * arrancarlo ahora (app en segundo plano sin exención de batería, por ejemplo): entonces
         * quien llama tiene que tirar de WorkManager.
         */
        fun arrancar(ctx: Context, pasada: Boolean): Boolean = try {
            val i = Intent(ctx, CopiaService::class.java)
                .setAction(if (pasada) ACCION_PASADA else ACCION_VIGILAR)
            ContextCompat.startForegroundService(ctx, i)
            true
        } catch (t: Throwable) {
            false
        }

        fun parar(ctx: Context) {
            try { ctx.stopService(Intent(ctx, CopiaService::class.java)) } catch (t: Throwable) { }
        }
    }
}
