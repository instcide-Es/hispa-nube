// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.Manifest
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.provider.Settings
import android.widget.Button
import android.widget.CheckBox
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ProgressBar
import android.widget.TextView
import android.widget.Toast
import androidx.appcompat.app.AlertDialog
import androidx.appcompat.app.AppCompatActivity
import androidx.lifecycle.lifecycleScope
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONObject

/** Ajustes: dirección del servidor, entrar/salir, carpetas a copiar, solo wifi y batería. */
class AjustesActivity : AppCompatActivity() {

    private lateinit var eUrl: EditText
    private lateinit var eUsuario: EditText
    private lateinit var eClave: EditText
    private lateinit var tSesion: TextView
    private lateinit var bEntrar: Button
    private lateinit var bSalir: Button
    private lateinit var cWifi: CheckBox
    private lateinit var cSincBorrados: CheckBox
    private lateinit var cont: LinearLayout
    private lateinit var pBar: ProgressBar
    private lateinit var bQr: Button
    private val checksCarpetas = ArrayList<Pair<String, CheckBox>>()
    private var checkTodas: CheckBox? = null

    // Resultado del escaneo de QR (la cámara y el permiso los gestiona la pantalla de escaneo).
    private val escanearQr =
        registerForActivityResult(ScanContract()) { res ->
            if (res.contents.isNullOrBlank()) tSesion.text = "Escaneo cancelado."
            else procesarQr(res.contents)
        }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_ajustes)
        eUrl = findViewById(R.id.url)
        eUsuario = findViewById(R.id.usuario)
        eClave = findViewById(R.id.clave)
        tSesion = findViewById(R.id.sesion)
        bEntrar = findViewById(R.id.boton_entrar)
        bSalir = findViewById(R.id.boton_salir)
        cWifi = findViewById(R.id.solo_wifi)
        cSincBorrados = findViewById(R.id.sinc_borrados)
        cont = findViewById(R.id.carpetas)
        pBar = findViewById(R.id.progreso)
        bQr = findViewById(R.id.boton_qr)
        bQr.setOnClickListener { lanzarEscaneo() }

        // Prefijamos la dirección sugerida (si no hay una guardada) para que el usuario no tenga
        // que escribirla: así el botón «Entrar» ya funciona sin más pasos.
        eUrl.setText(Ajustes.servidorEfectivo)
        cWifi.isChecked = Ajustes.soloWifi
        cSincBorrados.isChecked = Ajustes.sincronizarBorrados
        // El diálogo de borrado del sistema (para quitar fotos) es Android 11+: en móviles más
        // viejos se avisa y no se puede activar.
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) {
            cSincBorrados.isEnabled = false
            cSincBorrados.isChecked = false
            val aviso = TextView(this)
            aviso.text = getString(R.string.sinc_borrados_solo_android11)
            aviso.textSize = 15f
            (cSincBorrados.parent as LinearLayout).addView(
                aviso, (cSincBorrados.parent as LinearLayout).indexOfChild(cSincBorrados) + 1
            )
        }

        bEntrar.setOnClickListener { entrar() }
        bSalir.setOnClickListener { salir() }
        findViewById<Button>(R.id.boton_bateria2).setOnClickListener { pedirExencionBateria() }
        findViewById<Button>(R.id.boton_guardar).setOnClickListener { guardar() }

        pintarSesion()
        pintarCarpetas()
    }

    private fun pintarSesion() {
        if (AlmacenSeguro.haySesion(this)) {
            tSesion.text = "Conectado como: " + AlmacenSeguro.usuario(this)
            bSalir.visibility = Button.VISIBLE
            bQr.visibility = Button.GONE
            eUsuario.visibility = EditText.GONE
            eClave.visibility = EditText.GONE
            bEntrar.visibility = Button.GONE
        } else {
            tSesion.text = "No has entrado todavía."
            bSalir.visibility = Button.GONE
            bQr.visibility = Button.VISIBLE
            eUsuario.visibility = EditText.VISIBLE
            eClave.visibility = EditText.VISIBLE
            bEntrar.visibility = Button.VISIBLE
        }
    }

    private fun pintarCarpetas() {
        cont.removeAllViews()
        checksCarpetas.clear()
        if (!tienePermisoFotos()) {
            val t = TextView(this)
            t.text = "Para elegir carpetas, primero activa la copia en la pantalla principal y da permiso para ver las fotos."
            t.textSize = 16f
            cont.addView(t)
            return
        }
        lifecycleScope.launch {
            val (carpetas, sel) = withContext(Dispatchers.IO) {
                try {
                    // Primero la selección: la pone al día si el móvil viene de una versión vieja.
                    val s = Medios.seleccion(applicationContext)
                    Pair(Medios.carpetas(applicationContext), s)
                } catch (e: Exception) { Pair(emptyList<Carpeta>(), emptySet<String>()) }
            }
            cont.removeAllViews()
            checksCarpetas.clear()
            checkTodas = null
            if (carpetas.isEmpty()) {
                val t = TextView(this@AjustesActivity)
                t.text = "No se han encontrado carpetas de fotos."
                cont.addView(t); return@launch
            }
            // «Todas» es lo que viene de fábrica: se copian todas las carpetas, también las que
            // aparezcan después (un WhatsApp recién instalado, por ejemplo).
            val todas = CheckBox(this@AjustesActivity)
            todas.text = "Todas mis carpetas (también las nuevas)"
            todas.textSize = 18f
            todas.setTypeface(todas.typeface, android.graphics.Typeface.BOLD)
            todas.isChecked = sel.isEmpty()
            cont.addView(todas)
            for (c in carpetas) {
                val cb = CheckBox(this@AjustesActivity)
                cb.text = Cuenta.nombreCarpeta(c.nombre, c.ruta) + "  (" + c.cuenta + ")"
                cb.textSize = 18f
                cb.isChecked = sel.isEmpty() || sel.contains(c.id)
                cb.isEnabled = sel.isNotEmpty()
                cont.addView(cb)
                checksCarpetas.add(Pair(c.id, cb))
            }
            todas.setOnCheckedChangeListener { _, marcada ->
                for ((_, cb) in checksCarpetas) {
                    if (marcada) cb.isChecked = true
                    cb.isEnabled = !marcada
                }
            }
            checkTodas = todas
        }
    }

    private fun lanzarEscaneo() {
        val opts = ScanOptions()
            .setDesiredBarcodeFormats(ScanOptions.QR_CODE)
            .setPrompt("Apunta la cámara al código QR de la web (menú «Conectar móvil»)")
            .setBeepEnabled(false)
            .setOrientationLocked(false)
        escanearQr.launch(opts)
    }

    private fun procesarQr(contenido: String) {
        val url: String
        val codigo: String
        try {
            val j = JSONObject(contenido)
            url = j.optString("url").trim().trimEnd('/')
            codigo = j.optString("codigo").trim()
        } catch (e: Exception) {
            tSesion.text = "⚠ Ese código QR no es de Hispa Nube."
            return
        }
        if (url.isBlank() || codigo.isBlank()) {
            tSesion.text = "⚠ Ese código QR no es de Hispa Nube."
            return
        }
        // SEGURIDAD (M-1/M-2): un QR ajeno podría apuntar la copia a OTRO servidor y subir ahí todo
        // el carrete. Por eso: exigir https, ENSEÑAR la dirección y pedir confirmación; y si cambia
        // respecto a la que ya había, avisar fuerte y pedir doble confirmación.
        if (!url.startsWith("https://")) {
            tSesion.text = "⚠ Ese QR apunta a una dirección NO segura (debe empezar por https://). Por seguridad no se usa."
            return
        }
        val actual = Ajustes.servidorEfectivo
        val distinta = actual.isNotBlank() && !actual.equals(url, ignoreCase = true)

        val mensaje = StringBuilder("Vas a conectar este móvil a:\n\n$url\n\n¿Es tu nube?")
        if (distinta) {
            mensaje.append("\n\n⚠ ATENCIÓN: esta dirección es DISTINTA de la que ya tenías:\n")
                .append(actual)
                .append("\n\nConéctate SOLO si de verdad es tu nube. Si no la reconoces, pulsa NO.")
        }
        val dlg = AlertDialog.Builder(this)
            .setTitle(if (distinta) "¿Seguro que es TU nube?" else "Conectar el móvil")
            .setMessage(mensaje.toString())
            .setNegativeButton("No", null)
        if (distinta) {
            dlg.setPositiveButton("Sí, es mi nube") { _, _ ->
                AlertDialog.Builder(this)
                    .setTitle("Confirmar de nuevo")
                    .setMessage("Vas a CAMBIAR la nube de este móvil a:\n\n$url\n\n¿Lo confirmas?")
                    .setNegativeButton("No", null)
                    .setPositiveButton("Sí, conectar") { _, _ -> conectarConQr(url, codigo) }
                    .show()
            }
        } else {
            dlg.setPositiveButton("Sí, conectar") { _, _ -> conectarConQr(url, codigo) }
        }
        dlg.show()
    }

    private fun conectarConQr(url: String, codigo: String) {
        Ajustes.servidorUrl = url
        eUrl.setText(url)
        pBar.visibility = ProgressBar.VISIBLE
        tSesion.text = "Conectando el móvil…"
        lifecycleScope.launch {
            try {
                val disp = Build.MANUFACTURER + " " + Build.MODEL
                val acc = withContext(Dispatchers.IO) {
                    ApiCliente(url, null).emparejar(codigo, disp)
                }
                AlmacenSeguro.guardarToken(applicationContext, acc.token, acc.usuario, acc.nombre)
                withContext(Dispatchers.IO) { alEntrarConCuenta(acc.usuario) }
                Toast.makeText(this@AjustesActivity, "¡Listo! Móvil conectado.", Toast.LENGTH_LONG).show()
                pintarSesion(); pintarCarpetas()
            } catch (e: ApiError) {
                tSesion.text = "⚠ " + (e.message ?: "No se pudo conectar el móvil.")
            } catch (e: Exception) {
                tSesion.text = "⚠ No puedo conectar con el servidor. Revisa tu conexión."
            } finally {
                pBar.visibility = ProgressBar.GONE
            }
        }
    }

    private fun entrar() {
        val url = eUrl.text.toString().trim().trimEnd('/')
        val usuario = eUsuario.text.toString().trim()
        val clave = eClave.text.toString()
        if (url.isBlank() || usuario.isBlank() || clave.isBlank()) {
            Toast.makeText(this, "Rellena dirección, usuario y contraseña.", Toast.LENGTH_LONG).show(); return
        }
        if (!url.startsWith("https://")) {   // M-2: exigir conexión segura
            tSesion.text = "⚠ La dirección debe empezar por https:// (conexión segura)."
            return
        }
        Ajustes.servidorUrl = url
        bEntrar.isEnabled = false
        pBar.visibility = ProgressBar.VISIBLE
        tSesion.text = "Entrando… espera unos segundos."
        lifecycleScope.launch {
            try {
                val disp = Build.MANUFACTURER + " " + Build.MODEL
                val acc = withContext(Dispatchers.IO) {
                    ApiCliente(url, null).acceder(usuario, clave, disp)
                }
                AlmacenSeguro.guardarToken(applicationContext, acc.token, acc.usuario, acc.nombre)
                withContext(Dispatchers.IO) { alEntrarConCuenta(acc.usuario) }
                Toast.makeText(this@AjustesActivity, "¡Listo! Ya has entrado.", Toast.LENGTH_LONG).show()
                pintarSesion(); pintarCarpetas()
            } catch (e: ApiError) {
                // Error de lógica (usuario/contraseña, o 2FA exigido): mensaje del servidor + pista
                // del QR (M-4: con 2FA la clave ya no basta; hay que entrar con el QR).
                tSesion.text = "⚠ " + (e.message ?: "Usuario o contraseña incorrectos.") +
                    "\n\nSi tu nube pide segundo factor (2FA), entra con el botón «Escanear QR»."
            } catch (e: Exception) {
                // No hubo respuesta del servidor: mensaje claro, nunca quedarse mudo.
                tSesion.text = "⚠ No puedo conectar con el servidor.\nRevisa la dirección y tu conexión a internet."
            } finally {
                pBar.visibility = ProgressBar.GONE
                bEntrar.isEnabled = true
            }
        }
    }

    /**
     * Tras entrar: si la cuenta (o la nube) no es la del registro local de «ya copiadas», ese
     * registro no vale para ella. Se olvida y se ponen a cero los contadores de la pantalla, para
     * que la copia vuelva a comprobar TODAS las fotos con la cuenta nueva y nunca diga «Todo a
     * salvo» de algo que estaba en la cuenta de otra persona.
     */
    private fun alEntrarConCuenta(usuario: String) {
        val nueva = Cuenta.clave(usuario, Ajustes.servidorEfectivo)
        if (Ajustes.cuentaRegistro == nueva) return
        try {
            val base = BaseLocal(applicationContext)
            try { base.olvidarCopiadas() } finally { base.close() }
        } catch (t: Throwable) {
            // Si no se puede, la nube sigue rechazando duplicados por su hash; no se rompe nada.
        }
        Ajustes.guardarEstado(applicationContext, 0, 0, "")
        Ajustes.ultimoAvisoParada = ""
        Ajustes.cuentaRegistro = nueva
        Ajustes.reiniciarVida() // la señal de vida de la cuenta anterior no vale para esta
        // Con la copia ya activada (cambio de cuenta por QR sin cerrar sesión), que empiece ya.
        try { if (Ajustes.copiaActiva) Programador.copiarAhora(applicationContext) } catch (t: Throwable) { }
    }

    private fun salir() {
        val url = Ajustes.servidorUrl
        val token = AlmacenSeguro.leerToken(this)
        lifecycleScope.launch {
            withContext(Dispatchers.IO) { try { ApiCliente(url, token).salir() } catch (e: Exception) {} }
            AlmacenSeguro.borrar(applicationContext)
            Ajustes.copiaActiva = false
            Programador.cancelar(applicationContext)
            pintarSesion()
            Toast.makeText(this@AjustesActivity, "Sesión cerrada.", Toast.LENGTH_SHORT).show()
        }
    }

    private fun guardar() {
        // Las carpetas primero: si no hay ninguna marcada no se guarda nada y se dice por qué.
        var carpetasNuevas: Set<String>? = null
        val todas = checkTodas
        if (todas != null && checksCarpetas.isNotEmpty()) {
            val marcadas = checksCarpetas.filter { it.second.isChecked }.map { it.first }.toSet()
            carpetasNuevas = Carpetas.seleccionAGuardar(todas.isChecked, marcadas)
            if (carpetasNuevas == null) {
                Toast.makeText(
                    this, "Marca al menos una carpeta para copiar, o «Todas mis carpetas».",
                    Toast.LENGTH_LONG
                ).show()
                return
            }
        }
        Ajustes.servidorUrl = eUrl.text.toString()
        val cambiaRed = Ajustes.soloWifi != cWifi.isChecked
        Ajustes.soloWifi = cWifi.isChecked
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            Ajustes.sincronizarBorrados = cSincBorrados.isChecked
        }
        var cambianCarpetas = false
        if (carpetasNuevas != null) {
            cambianCarpetas = Ajustes.buckets != carpetasNuevas
            Ajustes.buckets = carpetasNuevas
            Ajustes.carpetasAlDia = true // lo que se guarda aquí ya es una elección hecha con esta versión
        }
        if (Ajustes.copiaActiva) {
            if (cambiaRed) Programador.reprogramar(this) else Programador.programar(this)
            // Con otras carpetas hay fotos nuevas que copiar: se empieza ya, sin esperar al turno.
            if (cambianCarpetas) Programador.copiarAhora(this)
        }
        Toast.makeText(this, "Ajustes guardados.", Toast.LENGTH_SHORT).show()
        finish()
    }

    private fun tienePermisoFotos(): Boolean {
        val permisos = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU)
            arrayOf(Manifest.permission.READ_MEDIA_IMAGES, Manifest.permission.READ_MEDIA_VIDEO)
        else arrayOf(Manifest.permission.READ_EXTERNAL_STORAGE)
        return permisos.all { checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED }
    }

    private fun pedirExencionBateria() {
        try {
            startActivity(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
                Uri.parse("package:$packageName")))
        } catch (e: Exception) {
            startActivity(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
        }
    }
}
