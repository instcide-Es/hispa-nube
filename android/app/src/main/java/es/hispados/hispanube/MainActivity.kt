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

    private lateinit var tEstado: TextView
    private lateinit var tCopiadas: TextView
    private lateinit var tPendientes: TextView
    private lateinit var tMensaje: TextView
    private lateinit var bCopia: Button
    private lateinit var tBateria: TextView
    private lateinit var bBateria: Button

    private val pedirPermisos =
        registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
            // Tras responder a los permisos, intentamos activar de nuevo.
            if (tienePermisoFotos()) activarCopia()
            else tMensaje.text = getString(R.string.estado_sin_permiso)
        }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)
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
                Programador.copiarAhora(this)
                tMensaje.text = "Buscando fotos nuevas…"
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
        bCopia.text = when {
            !sesion -> "Entrar en mi nube"
            Ajustes.copiaActiva -> "Desactivar la copia automática"
            else -> "Activar la copia automática"
        }

        tEstado.text = when {
            !sesion -> getString(R.string.estado_sin_sesion)
            !tienePermisoFotos() -> getString(R.string.estado_sin_permiso)
            !Ajustes.copiaActiva -> getString(R.string.estado_pausa)
            Ajustes.ultPendientes(this) == 0 -> getString(R.string.estado_todo_guardado)
            else -> getString(R.string.estado_copiando)
        }
        tCopiadas.text = "Copiadas: " + Ajustes.ultCopiadas(this)
        tPendientes.text = "Pendientes: " + Ajustes.ultPendientes(this)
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
                    tPendientes.text = "Pendientes: " + (n - copiadas).coerceAtLeast(0)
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
                if (c >= 0 && t >= 0) {
                    tCopiadas.text = "Copiadas: $c"
                    tPendientes.text = "Pendientes: " + (t - c).coerceAtLeast(0)
                }
                if (!msg.isNullOrBlank()) tMensaje.text = msg
                if (wi.state == WorkInfo.State.RUNNING) tEstado.text = getString(R.string.estado_copiando)
            }
        }
        WorkManager.getInstance(this)
            .getWorkInfosForUniqueWorkLiveData(SyncWorker.TRABAJO_AHORA).observe(this) { obs(it) }
        WorkManager.getInstance(this)
            .getWorkInfosForUniqueWorkLiveData(SyncWorker.TRABAJO_PERIODICO).observe(this) { obs(it) }
    }

    private fun intentarActivar() {
        if (!AlmacenSeguro.haySesion(this) || Ajustes.servidorEfectivo.isBlank()) { irAjustes(); return }
        if (!tienePermisoFotos()) { pedirPermisos.launch(permisosNecesarios()); return }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) !=
            android.content.pm.PackageManager.PERMISSION_GRANTED
        ) {
            pedirPermisos.launch(arrayOf(Manifest.permission.POST_NOTIFICATIONS))
        }
        activarCopia()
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
