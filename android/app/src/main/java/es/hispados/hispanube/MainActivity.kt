// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.graphics.Color
import android.graphics.Typeface
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.provider.MediaStore
import android.provider.Settings
import android.view.View
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import android.widget.Toast
import androidx.activity.result.IntentSenderRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.annotation.RequiresApi
import androidx.appcompat.app.AlertDialog
import androidx.appcompat.app.AppCompatActivity
import androidx.lifecycle.lifecycleScope
import androidx.work.WorkInfo
import androidx.work.WorkManager
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/**
 * Pantalla principal: SOLO el ESTADO de la copia (copiadas / pendientes, y su señal de vida:
 * «Activa · Última copia: hace X»), los botones para activarla y la guía de ajustes del móvil
 * para que no la pare (batería y, según la marca, Inicio automático). No muestra fotos: para ver las fotos
 * está la web (botón «Ver mis fotos en la nube»). Así nunca se confunde el teléfono con la nube.
 */
class MainActivity : AppCompatActivity() {

    private lateinit var tSaludo: TextView
    private lateinit var tEstado: TextView
    private lateinit var tCopiadas: TextView
    private lateinit var tPendientes: TextView
    private lateinit var tMensaje: TextView
    private lateinit var bCopia: Button
    private lateinit var tVida: TextView
    private lateinit var tParada: TextView
    private lateinit var tAvisoRojo: TextView
    private lateinit var vGuia: LinearLayout
    private lateinit var tGuiaTexto: TextView
    private lateinit var lGuiaPasos: LinearLayout
    private lateinit var tGuiaConsejo: TextView
    private lateinit var bGuiaRepasar: Button

    /** Paso de la guía cuya pantalla de ajustes se acaba de abrir (al volver se pregunta). */
    private var pasoAbierto: PasoGuia? = null

    /** Con todo hecho la guía se recoge; «Repasar los pasos» la vuelve a desplegar. */
    private var guiaDesplegada = false

    /** Mientras la pantalla está a la vista, la señal de vida se repinta sola («hace X»). */
    private val mano = Handler(Looper.getMainLooper())
    private val repintarVida = object : Runnable {
        override fun run() {
            try { pintarVida() } catch (t: Throwable) { }
            mano.postDelayed(this, 30000L)
        }
    }

    /** Lo que se quería hacer cuando hubo que pararse a pedir un permiso. */
    private var trasPermisos: (() -> Unit)? = null

    /** Sincronizar borrados: hay una propuesta de borrado en marcha (no lanzar otra a la vez). */
    private var borradoEnCurso = false

    /** Ids del carrete que se han propuesto al diálogo del sistema (para saber qué pasó al volver). */
    private var idsPropuestos: List<Long> = emptyList()

    /**
     * Resultado del diálogo del SISTEMA de borrado (MediaStore.createDeleteRequest). Si la persona
     * acepta, Android ya ha quitado las fotos del teléfono: se olvidan del registro local y, si
     * había más de un lote, se sigue con el resto. Si dice que no, se posponen (no se insiste en
     * bucle). La nube conserva las fotos en todo caso (solo se limpia la copia local).
     */
    private val pedirBorrado =
        registerForActivityResult(ActivityResultContracts.StartIntentSenderForResult()) { res ->
            val ids = idsPropuestos
            idsPropuestos = emptyList()
            borradoEnCurso = false
            try {
                val base = BaseLocal(applicationContext)
                try {
                    if (res.resultCode == Activity.RESULT_OK) {
                        base.trasBorrarDelTelefono(ids)
                        // Un Toast, no el texto de estado: así la confirmación no la tapa el
                        // refrescar de onResume al volver del diálogo del sistema.
                        Toast.makeText(
                            this,
                            resources.getQuantityString(R.plurals.borrado_hechas, ids.size, ids.size),
                            Toast.LENGTH_LONG
                        ).show()
                        refrescar()
                        revisarBorradosWeb() // por si quedaban más de un lote
                    } else {
                        base.posponerBorrados(ids) // «ahora no»: respetarlo un tiempo
                    }
                } finally {
                    base.close()
                }
            } catch (t: Throwable) {
                // Nunca tumbar la app por la limpieza; la nube conserva las fotos igualmente.
            }
        }

    private val pedirPermisos =
        registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { res ->
            // Solo se sigue cuando la persona YA ha contestado. Si dijo que sí, se vuelve a
            // comprobar todo (puede faltar el siguiente permiso); si dijo que no, no se activa nada.
            val accion = trasPermisos
            trasPermisos = null
            when {
                res.isNotEmpty() && res.values.all { it } ->
                    if (accion != null) conPermisos(accion) else alVolver()
                !tienePermisoFotos() -> tMensaje.text = getString(R.string.estado_sin_permiso)
                !tienePermisoAvisos() -> {
                    tMensaje.text = getString(R.string.mensaje_sin_avisos)
                    // Si Android ya no enseña la pregunta (se negó dos veces), se abre el sitio
                    // donde se permite a mano.
                    if (res.containsKey(Manifest.permission.POST_NOTIFICATIONS) &&
                        !shouldShowRequestPermissionRationale(Manifest.permission.POST_NOTIFICATIONS) &&
                        avisosPreguntados
                    ) abrirAjustesDeAvisos()
                    avisosPreguntados = true
                }
            }
        }

    /** Cuenta para la que se pintó el último mensaje (ver refrescar). */
    private var cuentaVista = ""

    /** Ya se preguntó por los avisos en esta pantalla (para no saltar a Ajustes a la primera). */
    private var avisosPreguntados = false

    /** Con la copia activa y sin permiso de avisos, se pide solo UNA vez al abrir la pantalla. */
    private var avisosPedidosAlAbrir = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)
        tSaludo = findViewById(R.id.saludo)
        tEstado = findViewById(R.id.estado)
        tCopiadas = findViewById(R.id.copiadas)
        tPendientes = findViewById(R.id.pendientes)
        tMensaje = findViewById(R.id.mensaje)
        bCopia = findViewById(R.id.boton_copia)
        tVida = findViewById(R.id.vida)
        tParada = findViewById(R.id.parada)
        tAvisoRojo = findViewById(R.id.aviso_rojo)
        vGuia = findViewById(R.id.guia)
        tGuiaTexto = findViewById(R.id.guia_texto)
        lGuiaPasos = findViewById(R.id.guia_pasos)
        tGuiaConsejo = findViewById(R.id.guia_consejo)
        bGuiaRepasar = findViewById(R.id.guia_repasar)

        // Solo en compilaciones de depuración: «--es fabricante xiaomi» al abrir la pantalla
        // enseña la guía de esa marca, para poder probarla en un emulador.
        if (BuildConfig.DEBUG) {
            intent?.getStringExtra("fabricante")?.let { GuiaAjustes.marcaFingida = Fabricante.detectar(it, "") }
        }

        bCopia.setOnClickListener {
            val sesion = AlmacenSeguro.haySesion(this) && Ajustes.servidorEfectivo.isNotBlank()
            when {
                !sesion -> irAjustes()            // primero hay que entrar en la nube
                Ajustes.copiaActiva -> desactivarCopia()
                else -> intentarActivar()
            }
        }
        findViewById<Button>(R.id.boton_ahora).setOnClickListener {
            if (AlmacenSeguro.haySesion(this) && Ajustes.servidorEfectivo.isNotBlank()) {
                conPermisos { copiarAhora() }
            } else irAjustes()
        }
        tAvisoRojo.setOnClickListener { GuiaAjustes.pedirExencionBateria(this) }
        bGuiaRepasar.setOnClickListener { guiaDesplegada = true; pintarGuia() }
        findViewById<Button>(R.id.boton_ajustes).setOnClickListener { irAjustes() }
        findViewById<Button>(R.id.boton_nube).setOnClickListener {
            startActivity(Intent(this, NubeActivity::class.java))
        }

        observarTrabajo()
    }

    override fun onResume() {
        super.onResume()
        alVolver()
        revisarBorradosWeb()
        mano.removeCallbacks(repintarVida)
        mano.postDelayed(repintarVida, 30000L)
    }

    override fun onPause() {
        mano.removeCallbacks(repintarVida)
        super.onPause()
    }

    /**
     * Cada vez que la pantalla vuelve a estar a la vista: se mira si la copia había estado parada
     * en segundo plano, se vuelve a levantar el servicio de copia (con una pasada), se pregunta
     * por el paso de la guía que se acababa de abrir y se repinta todo.
     */
    private fun alVolver() {
        try {
            val sesion = AlmacenSeguro.haySesion(this) && Ajustes.servidorEfectivo.isNotBlank()
            if (sesion && Ajustes.copiaActiva) {
                val ahora = System.currentTimeMillis()
                val parada = Vida.parada(ahora, Ajustes.ultimaVidaMs, SystemClock.elapsedRealtime())
                if (parada > 0L) Ajustes.apuntarParada(ahora, parada)
                Ajustes.marcarVida()
                if (tienePermisoFotos()) {
                    // El servicio en primer plano necesita poder enseñar su aviso (Android 13+).
                    if (!tienePermisoAvisos() && !avisosPedidosAlAbrir && trasPermisos == null) {
                        avisosPedidosAlAbrir = true
                        pedirPermisos.launch(arrayOf(Manifest.permission.POST_NOTIFICATIONS))
                    }
                    Programador.programarAlarma(applicationContext)
                    Programador.copiarAhora(applicationContext)
                }
            }
        } catch (t: Throwable) {
            // Nunca tumbar la pantalla por esto.
        }
        preguntarPasoAbierto()
        refrescar()
    }

    /**
     * SERVICIO DE SINCRONIZACIÓN DE BORRADOS (opt-in): si está activado, pregunta a la nube qué
     * fotos borró el usuario en la web, busca en el carrete las que correspondan (por hash) y estén
     * a salvo en la nube, y propone quitarlas del teléfono con el diálogo del sistema. Es Android
     * 11+ (el diálogo MediaStore.createDeleteRequest no existe antes). Todo en segundo plano y sin
     * molestar: si no hay nada, o falla la red/sesión, no dice nada.
     */
    private fun revisarBorradosWeb() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) return
        if (!Ajustes.sincronizarBorrados || borradoEnCurso) return
        val sesion = AlmacenSeguro.haySesion(this) && Ajustes.servidorEfectivo.isNotBlank()
        if (!sesion || !tienePermisoFotos()) return
        borradoEnCurso = true
        lifecycleScope.launch {
            val candidatos = withContext(Dispatchers.IO) {
                try { SincronizadorBorrados.candidatos(applicationContext) } catch (t: Throwable) { null }
            }
            if (candidatos.isNullOrEmpty()) {
                borradoEnCurso = false
                return@launch
            }
            proponerBorrado(candidatos.take(LOTE_BORRADO))
        }
    }

    /** Enseña, en español y claro, qué va a pasar y pide confirmación antes del diálogo del sistema. */
    private fun proponerBorrado(lote: List<SincronizadorBorrados.Candidato>) {
        val n = lote.size
        val posponer = {
            try {
                val b = BaseLocal(applicationContext)
                try { b.posponerBorrados(lote.map { it.id }) } finally { b.close() }
            } catch (t: Throwable) { }
            borradoEnCurso = false
        }
        AlertDialog.Builder(this)
            .setTitle("Quitar del teléfono")
            .setMessage(resources.getQuantityString(R.plurals.borrado_explicacion, n, n))
            .setNegativeButton("Ahora no") { _, _ -> posponer() }
            .setOnCancelListener { posponer() }
            .setPositiveButton("Quitar del teléfono") { _, _ -> lanzarBorrado(lote) }
            .show()
    }

    /** Lanza el diálogo del SISTEMA que pide confirmación para borrar media que no creó la app. */
    @RequiresApi(Build.VERSION_CODES.R)
    private fun lanzarBorrado(lote: List<SincronizadorBorrados.Candidato>) {
        try {
            idsPropuestos = lote.map { it.id }
            val pi = MediaStore.createDeleteRequest(contentResolver, lote.map { it.uri })
            pedirBorrado.launch(IntentSenderRequest.Builder(pi.intentSender).build())
        } catch (t: Throwable) {
            // Si no se pudo lanzar el diálogo, no se borra nada: la nube conserva las fotos.
            idsPropuestos = emptyList()
            borradoEnCurso = false
        }
    }

    private fun refrescar() {
        val sesion = AlmacenSeguro.haySesion(this) && Ajustes.servidorEfectivo.isNotBlank()

        // Saludo cálido con el nombre real. Si aún no lo tenemos, un saludo genérico cariñoso.
        val nombre = AlmacenSeguro.nombre(this)
        tSaludo.text = if (nombre.isNotBlank()) getString(R.string.saludo, nombre)
                       else getString(R.string.saludo_generico)
        // Y lo refrescamos desde el servidor por si la app se instaló antes de guardar el nombre.
        if (sesion) {
            lifecycleScope.launch {
                val n = withContext(Dispatchers.IO) {
                    try { ApiCliente(Ajustes.servidorEfectivo, AlmacenSeguro.leerToken(applicationContext)).yo().second }
                    catch (e: Exception) { "" }
                }
                if (n.isNotBlank() && n != nombre) {
                    AlmacenSeguro.guardarNombre(applicationContext, n)
                    tSaludo.text = getString(R.string.saludo, n)
                }
            }
        }

        bCopia.text = when {
            !sesion -> "Entrar en mi nube"
            Ajustes.copiaActiva -> "Desactivar la copia automática"
            else -> "Activar la copia automática"
        }

        tEstado.text = when {
            !sesion -> getString(R.string.estado_sin_sesion)
            !tienePermisoFotos() -> getString(R.string.estado_sin_permiso)
            !Ajustes.copiaActiva -> getString(R.string.estado_pausa)
            !tienePermisoAvisos() -> getString(R.string.estado_sin_avisos)
            Ajustes.ultDetenida(this) -> getString(R.string.estado_detenida)
            sinContacto() -> getString(R.string.estado_sin_contacto)
            Ajustes.ultPendientes(this) == 0 -> getString(R.string.estado_todo_guardado)
            else -> getString(R.string.estado_copiando)
        }
        tCopiadas.text = "Copiadas: " + Ajustes.ultCopiadas(this)
        tPendientes.text = "Pendientes: " + Ajustes.ultPendientes(this)
        // Si se ha entrado con otra cuenta, el mensaje que quedara en pantalla era de la anterior.
        if (Ajustes.cuentaRegistro != cuentaVista) {
            cuentaVista = Ajustes.cuentaRegistro
            tMensaje.text = ""
        }
        val m = Ajustes.ultMensaje(this)
        if (m.isNotBlank()) tMensaje.text = m

        pintarVida()
        pintarGuia()

        // Recuento rápido en segundo plano (sin subir nada) para enseñar pendientes al instante.
        if (sesion && tienePermisoFotos()) {
            lifecycleScope.launch {
                val n = withContext(Dispatchers.IO) {
                    try { Medios.listar(applicationContext, Medios.seleccion(applicationContext)).size } catch (e: Exception) { -1 }
                }
                if (n >= 0) {
                    val copiadas = Ajustes.ultCopiadas(applicationContext)
                    val fallidas = Ajustes.ultFallidas(applicationContext)
                    tPendientes.text = "Pendientes: " + (n - copiadas - fallidas).coerceAtLeast(0)
                }
            }
        }
    }

    // --- Señal de vida ----------------------------------------------------------------------

    /** Hay red, pero la copia lleva demasiado sin que la nube le conteste. */
    private fun sinContacto(): Boolean =
        Vida.pulso(System.currentTimeMillis(), Ajustes.ultimoContactoMs, Red.sirve(this)) == Pulso.SIN_CONTACTO

    /** «● Activa · Última copia: hace X» en verde, o en rojo si lleva demasiado sin contacto. */
    private fun pintarVida() {
        val sesion = AlmacenSeguro.haySesion(this) && Ajustes.servidorEfectivo.isNotBlank()
        if (!sesion || !Ajustes.copiaActiva) {
            tVida.visibility = View.GONE
            tParada.visibility = View.GONE
            return
        }
        val ahora = System.currentTimeMillis()
        val contacto = Ajustes.ultimoContactoMs
        val hace = if (contacto > 0L) Vida.haceCuanto(ahora, contacto) else ""
        val wifi = Ajustes.soloWifi
        val (texto, color) = when (Vida.pulso(ahora, contacto, Red.sirve(this))) {
            Pulso.ACTIVA -> getString(R.string.vida_activa, hace) to VERDE
            Pulso.SIN_DATOS -> getString(R.string.vida_sin_datos) to GRIS
            Pulso.SIN_CONTACTO -> getString(R.string.vida_sin_contacto, hace) to ROJO
            Pulso.ESPERANDO_RED -> when {
                contacto <= 0L -> getString(if (wifi) R.string.vida_esperando_wifi_nunca else R.string.vida_esperando_red_nunca)
                wifi -> getString(R.string.vida_esperando_wifi, hace)
                else -> getString(R.string.vida_esperando_red, hace)
            } to AMBAR
        }
        tVida.text = texto
        tVida.setTextColor(color)
        tVida.visibility = View.VISIBLE

        // Si al abrir la app se vio que la copia había estado parada, se dice durante un día.
        val cuando = Ajustes.paradaCuandoMs
        if (cuando > 0L && ahora - cuando in 0 until 24L * 60 * 60 * 1000) {
            tParada.text = getString(
                R.string.vida_parada, Vida.duracion(Ajustes.paradaDuracionMs),
                SimpleDateFormat("HH:mm", Locale.getDefault()).format(Date(cuando))
            )
            tParada.visibility = View.VISIBLE
        } else {
            tParada.visibility = View.GONE
        }
    }

    // --- Guía de ajustes del móvil ------------------------------------------------------------

    /**
     * La tarjeta «Para que la copia no se pare»: el paso de la batería de Android (para todos; el
     * sistema dice si está hecho) y los pasos propios de la marca del móvil (Inicio automático,
     * ahorro de batería…), que solo puede confirmar la persona. Con todo hecho, se recoge.
     */
    private fun pintarGuia() {
        val marca = GuiaAjustes.marca()
        val pasos = Fabricante.pasos(marca)
        val exenta = GuiaAjustes.bateriaExenta(this)
        tAvisoRojo.visibility = if (exenta) View.GONE else View.VISIBLE

        // En MIUI, si el sistema deja saber cómo está el Inicio automático, manda el sistema.
        val autoinicio = if (marca == Marca.XIAOMI) GuiaAjustes.autoinicioMiui(this) else null
        if (autoinicio != null) Ajustes.guiaMarcar(Fabricante.PASO_AUTOINICIO, autoinicio)
        val hechos = Ajustes.guiaHechos
        val todo = exenta && pasos.all { it.clave in hechos }

        vGuia.setBackgroundColor(Color.parseColor(if (todo) "#E6F4EA" else "#FFF3CD"))
        lGuiaPasos.removeAllViews()
        if (todo && !guiaDesplegada) {
            tGuiaTexto.text = getString(R.string.guia_todo_hecho)
            tGuiaConsejo.visibility = View.GONE
            bGuiaRepasar.visibility = View.VISIBLE
            return
        }
        bGuiaRepasar.visibility = View.GONE
        tGuiaTexto.text = when {
            marca == Marca.OTRA -> getString(R.string.guia_texto_generico)
            marca == Marca.SAMSUNG -> getString(R.string.guia_texto_samsung)
            else -> getString(R.string.guia_texto_marca, Fabricante.nombre(marca))
        }

        ponerPaso(
            1, getString(R.string.guia_bateria_boton), getString(R.string.guia_bateria_explicacion),
            getString(if (exenta) R.string.guia_bateria_hecho else R.string.guia_bateria_falta),
            if (exenta) VERDE else ROJO, "paso_bateria"
        ) { GuiaAjustes.pedirExencionBateria(this) }

        pasos.forEachIndexed { i, paso ->
            val hecho = paso.clave in hechos
            val sabido = paso.clave == Fabricante.PASO_AUTOINICIO && autoinicio != null
            val estado = when {
                hecho && sabido -> getString(R.string.guia_paso_hecho)
                hecho -> getString(R.string.guia_paso_hecho_tu)
                sabido -> getString(R.string.guia_paso_falta)
                else -> getString(R.string.guia_paso_pendiente)
            }
            val color = when { hecho -> VERDE; sabido -> ROJO; else -> AMBAR }
            ponerPaso(i + 2, paso.boton, paso.explicacion, estado, color, "paso_" + paso.clave) {
                pasoAbierto = paso
                if (!GuiaAjustes.abrirPaso(this, paso)) {
                    Toast.makeText(this, getString(R.string.guia_repliegue, paso.explicacion), Toast.LENGTH_LONG).show()
                }
            }
        }

        val consejo = Fabricante.consejo(marca)
        tGuiaConsejo.text = consejo
        tGuiaConsejo.visibility = if (consejo.isBlank()) View.GONE else View.VISIBLE
    }

    /** Un paso de la guía: botón numerado, qué hay que hacer y cómo está. */
    private fun ponerPaso(
        n: Int, boton: String, explicacion: String, estado: String, color: Int, marca: String,
        alPulsar: () -> Unit
    ) {
        val ancho = LinearLayout.LayoutParams.MATCH_PARENT
        val alto = LinearLayout.LayoutParams.WRAP_CONTENT
        val margen = (12 * resources.displayMetrics.density).toInt()
        val b = com.google.android.material.button.MaterialButton(this).apply {
            text = "$n. $boton"
            textSize = 18f
            isAllCaps = false
            tag = marca
            contentDescription = "$n. $boton"
            setOnClickListener { alPulsar() }
        }
        lGuiaPasos.addView(b, LinearLayout.LayoutParams(ancho, alto).apply { topMargin = margen })
        lGuiaPasos.addView(TextView(this).apply {
            text = explicacion
            textSize = 15f
            setTextColor(Color.parseColor("#3D3200"))
        }, LinearLayout.LayoutParams(ancho, alto))
        lGuiaPasos.addView(TextView(this).apply {
            text = estado
            textSize = 16f
            setTypeface(typeface, Typeface.BOLD)
            setTextColor(color)
        }, LinearLayout.LayoutParams(ancho, alto))
    }

    /**
     * Al volver de una pantalla de ajustes del fabricante se pregunta si ya quedó hecho, y se
     * guarda (el móvil no deja saberlo). En MIUI, si el sistema lo dice, no hace falta preguntar.
     */
    private fun preguntarPasoAbierto() {
        val paso = pasoAbierto ?: return
        pasoAbierto = null
        if (paso.clave == Fabricante.PASO_AUTOINICIO && GuiaAjustes.marca() == Marca.XIAOMI &&
            GuiaAjustes.autoinicioMiui(this) != null
        ) return
        try {
            AlertDialog.Builder(this)
                .setTitle(paso.boton)
                .setMessage(paso.pregunta)
                .setPositiveButton(R.string.guia_si) { _, _ -> Ajustes.guiaMarcar(paso.clave, true); pintarGuia() }
                .setNegativeButton(R.string.guia_no) { _, _ -> Ajustes.guiaMarcar(paso.clave, false); pintarGuia() }
                .show()
        } catch (t: Throwable) {
            // sin diálogo: el paso se queda como estaba
        }
    }

    private fun observarTrabajo() {
        val obs = { infos: List<WorkInfo> ->
            infos.firstOrNull()?.let { wi ->
                val c = wi.progress.getInt("copiadas", -1)
                val t = wi.progress.getInt("total", -1)
                val msg = wi.progress.getString("mensaje")
                val f = wi.progress.getInt("fallidas", 0)
                if (wi.state == WorkInfo.State.RUNNING) {
                    // El avance solo vale mientras la pasada está en marcha. (Una pasada ya
                    // terminada conserva su último avance: no hay que volver a pintarlo, y menos
                    // si después se ha entrado con otra cuenta.)
                    if (c >= 0 && t >= 0) {
                        tCopiadas.text = "Copiadas: $c"
                        tPendientes.text = "Pendientes: " + (t - c - f).coerceAtLeast(0)
                    }
                    if (!msg.isNullOrBlank()) tMensaje.text = msg
                    tEstado.text = getString(R.string.estado_copiando)
                } else {
                    // La pasada ha terminado (o espera red): se enseña cómo ha quedado de verdad
                    // —todo guardado, parada por falta de espacio, hay que volver a entrar…—, no
                    // el último «Copiando…» que hubiera en pantalla.
                    refrescar()
                }
            }
        }
        // La pasada que hace el servicio fijo (lo normal): su avance en vivo y, al acabar, cómo queda.
        Avance.vivo.observe(this) { e ->
            if (e != null) {
                tCopiadas.text = "Copiadas: " + e.copiadas
                tPendientes.text = "Pendientes: " + e.pendientes
                if (e.mensaje.isNotBlank()) tMensaje.text = e.mensaje
                if (e.pendientes > 0) tEstado.text = getString(R.string.estado_copiando)
            } else {
                refrescar()
            }
        }
        // La pasada que hace WorkManager (el respaldo).
        WorkManager.getInstance(this)
            .getWorkInfosForUniqueWorkLiveData(SyncWorker.TRABAJO_AHORA).observe(this) { obs(it) }
        WorkManager.getInstance(this)
            .getWorkInfosForUniqueWorkLiveData(SyncWorker.TRABAJO_PERIODICO).observe(this) { obs(it) }
    }

    private fun intentarActivar() {
        if (!AlmacenSeguro.haySesion(this) || Ajustes.servidorEfectivo.isBlank()) { irAjustes(); return }
        conPermisos { activarCopia() }
    }

    /**
     * Hace «accion» SOLO cuando están concedidos el permiso de fotos y el de avisos. Si falta
     * alguno, lo pide y SE PARA AQUÍ: la acción se hará (o no) cuando la persona conteste. Nunca
     * se activa la copia con la pregunta todavía en pantalla: en Android 13+ el servicio de copia
     * necesita poder enseñar su aviso.
     */
    private fun conPermisos(accion: () -> Unit) {
        if (!tienePermisoFotos()) {
            trasPermisos = accion
            pedirPermisos.launch(permisosNecesarios())
            return
        }
        if (!tienePermisoAvisos()) {
            trasPermisos = accion
            pedirPermisos.launch(arrayOf(Manifest.permission.POST_NOTIFICATIONS))
            return
        }
        accion()
    }

    private fun copiarAhora() {
        // Lo pide la persona: se da otra oportunidad a las que no se pudieron copiar.
        try {
            val base = BaseLocal(applicationContext)
            try { base.olvidarFallos() } finally { base.close() }
        } catch (t: Throwable) {
            // Si no se puede, se copia igual; las que fallaron se volverán a probar más adelante.
        }
        Programador.copiarAhora(this)
        tMensaje.text = "Buscando fotos nuevas…"
    }

    private fun activarCopia() {
        Ajustes.copiaActiva = true
        Ajustes.reiniciarVida() // los relojes de una copia anterior ya no valen
        Programador.programar(this)
        Programador.copiarAhora(this)
        tMensaje.text = "Copia activada. Buscando fotos…"
        refrescar()
    }

    private fun desactivarCopia() {
        Ajustes.copiaActiva = false
        Programador.cancelar(this)
        refrescar()
    }

    private fun irAjustes() = startActivity(Intent(this, AjustesActivity::class.java))

    // --- Permisos y batería ------------------------------------------------------------------

    private fun permisosNecesarios(): Array<String> =
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU)
            arrayOf(Manifest.permission.READ_MEDIA_IMAGES, Manifest.permission.READ_MEDIA_VIDEO)
        else arrayOf(Manifest.permission.READ_EXTERNAL_STORAGE)

    private fun tienePermisoFotos(): Boolean =
        permisosNecesarios().all {
            checkSelfPermission(it) == android.content.pm.PackageManager.PERMISSION_GRANTED
        }

    /** Antes de Android 13 los avisos no necesitan permiso. */
    private fun tienePermisoAvisos(): Boolean =
        Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU ||
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) ==
            android.content.pm.PackageManager.PERMISSION_GRANTED

    private fun abrirAjustesDeAvisos() {
        try {
            startActivity(
                Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                    .putExtra(Settings.EXTRA_APP_PACKAGE, packageName)
            )
        } catch (e: Exception) {
            // Si el móvil no tiene esa pantalla, queda el mensaje que explica qué falta.
        }
    }

    companion object {
        /** Cuántas fotos se proponen a la vez en un diálogo de borrado (el resto, en el siguiente). */
        const val LOTE_BORRADO = 300

        private val VERDE = Color.parseColor("#2E7D32")
        private val ROJO = Color.parseColor("#C62828")
        private val AMBAR = Color.parseColor("#8A5A00")
        private val GRIS = Color.parseColor("#51607A")
    }
}
