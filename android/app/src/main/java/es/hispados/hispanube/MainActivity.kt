// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.Manifest
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.provider.Settings
import android.widget.Button
import android.widget.TextView
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.lifecycle.lifecycleScope
import androidx.work.WorkInfo
import androidx.work.WorkManager
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * Pantalla principal: SOLO el ESTADO de la copia (copiadas / pendientes) y los botones para
 * activarla y para quitarle a la app el ahorro de batería. No muestra fotos: para ver las fotos
 * está la web (botón «Ver mis fotos en la nube»). Así nunca se confunde el teléfono con la nube.
 */
class MainActivity : AppCompatActivity() {

    private lateinit var tSaludo: TextView
    private lateinit var tEstado: TextView
    private lateinit var tCopiadas: TextView
    private lateinit var tPendientes: TextView
    private lateinit var tMensaje: TextView
    private lateinit var bCopia: Button
    private lateinit var tBateria: TextView
    private lateinit var bBateria: Button

    /** Lo que se quería hacer cuando hubo que pararse a pedir un permiso. */
    private var trasPermisos: (() -> Unit)? = null

    private val pedirPermisos =
        registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { res ->
            // Solo se sigue cuando la persona YA ha contestado. Si dijo que sí, se vuelve a
            // comprobar todo (puede faltar el siguiente permiso); si dijo que no, no se activa nada.
            val accion = trasPermisos
            trasPermisos = null
            when {
                res.isNotEmpty() && res.values.all { it } -> if (accion != null) conPermisos(accion)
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

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)
        tSaludo = findViewById(R.id.saludo)
        tEstado = findViewById(R.id.estado)
        tCopiadas = findViewById(R.id.copiadas)
        tPendientes = findViewById(R.id.pendientes)
        tMensaje = findViewById(R.id.mensaje)
        bCopia = findViewById(R.id.boton_copia)
        tBateria = findViewById(R.id.bateria_texto)
        bBateria = findViewById(R.id.boton_bateria)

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
        bBateria.setOnClickListener { pedirExencionBateria() }
        findViewById<Button>(R.id.boton_ajustes).setOnClickListener { irAjustes() }
        findViewById<Button>(R.id.boton_nube).setOnClickListener {
            startActivity(Intent(this, NubeActivity::class.java))
        }

        observarTrabajo()
    }

    override fun onResume() {
        super.onResume()
        refrescar()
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

        // Tarjeta de batería
        if (bateriaExenta()) {
            tBateria.text = getString(R.string.bateria_ok)
            bBateria.visibility = Button.GONE
        } else {
            tBateria.text = getString(R.string.bateria_aviso) + "\n\n" + getString(R.string.bateria_texto)
            bBateria.visibility = Button.VISIBLE
        }

        // Recuento rápido en segundo plano (sin subir nada) para enseñar pendientes al instante.
        if (sesion && tienePermisoFotos()) {
            lifecycleScope.launch {
                val n = withContext(Dispatchers.IO) {
                    try { Medios.listar(applicationContext, Ajustes.buckets).size } catch (e: Exception) { -1 }
                }
                if (n >= 0) {
                    val copiadas = Ajustes.ultCopiadas(applicationContext)
                    val fallidas = Ajustes.ultFallidas(applicationContext)
                    tPendientes.text = "Pendientes: " + (n - copiadas - fallidas).coerceAtLeast(0)
                }
            }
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

    private fun bateriaExenta(): Boolean {
        val pm = getSystemService(Context.POWER_SERVICE) as PowerManager
        return pm.isIgnoringBatteryOptimizations(packageName)
    }

    private fun pedirExencionBateria() {
        try {
            val i = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
                Uri.parse("package:$packageName"))
            startActivity(i)
        } catch (e: Exception) {
            startActivity(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
        }
    }
}
