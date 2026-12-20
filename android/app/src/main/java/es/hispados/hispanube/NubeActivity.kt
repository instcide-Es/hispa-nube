// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.widget.Button
import android.widget.TextView
import androidx.appcompat.app.AppCompatActivity
import androidx.lifecycle.lifecycleScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * «Ver en la nube»: pantalla CLARAMENTE separada de la copia. Aquí no está el teléfono: esto es
 * lo que hay guardado en la nube. Para verlo de verdad, se abre la web en el navegador.
 */
class NubeActivity : AppCompatActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_nube)
        val tCuenta = findViewById<TextView>(R.id.cuenta_nube)

        val tAviso = findViewById<TextView>(R.id.aviso_web)
        val boton = findViewById<Button>(R.id.boton_abrir_web)

        boton.setOnClickListener {
            try {
                val url = Ajustes.servidorEfectivo.trim().trimEnd('/')
                if (url.isBlank()) {
                    tAviso.text = "Falta la dirección del servidor (configúrala en Ajustes)."
                } else if (!AlmacenSeguro.haySesion(this)) {
                    // Sin sesión en la app no hay pase que pedir: se abre la web tal cual.
                    abrirNavegador("$url/fotos", tAviso,
                        "Entra en tu nube desde Ajustes y la web se abrirá sin pedirte la contraseña.")
                } else {
                    abrirYaDentro(url, boton, tAviso)
                }
            } catch (t: Throwable) {
                // Pase lo que pase, pulsar el botón no puede cerrar la app.
                tAviso.text = "No se pudo abrir la nube. Vuelve a probar."
                boton.isEnabled = true
            }
        }

        if (AlmacenSeguro.haySesion(this) && Ajustes.servidorEfectivo.isNotBlank()) {
            lifecycleScope.launch {
                val n = withContext(Dispatchers.IO) {
                    try {
                        ApiCliente(Ajustes.servidorEfectivo, AlmacenSeguro.leerToken(applicationContext)).resumenEnNube()
                    } catch (e: Exception) { -1L }
                }
                tCuenta.text = if (n >= 0) "En tu nube hay $n fotos y vídeos guardados."
                else "No se pudo consultar la nube ahora mismo."
            }
        } else {
            tCuenta.text = "Entra en tu nube desde Ajustes para ver cuántas fotos tienes guardadas."
        }
    }

    /**
     * Abre la web YA DENTRO: pide al servidor un pase de un solo uso (con la ficha de la app) y
     * abre el navegador con ese pase, que la web canjea por su sesión. Así no vuelve a pedir el
     * usuario y la contraseña a quien ya está dentro en la app. Si el pase no se consigue (sin
     * red, sesión de la app caducada…), se abre la web como siempre y se avisa: nadie se queda tirado.
     */
    private fun abrirYaDentro(url: String, boton: Button, tAviso: TextView) {
        boton.isEnabled = false
        tAviso.text = "Abriendo tu nube…"
        lifecycleScope.launch {
            try {
                val codigo: String? = withContext(Dispatchers.IO) {
                    try {
                        ApiCliente(url, AlmacenSeguro.leerToken(applicationContext)).webEntrada()
                    } catch (t: Throwable) { null }
                }
                if (!codigo.isNullOrBlank()) {
                    abrirNavegador("$url/entrar-movil?codigo=" + Uri.encode(codigo), tAviso, "")
                } else {
                    abrirNavegador("$url/fotos", tAviso,
                        "No se pudo entrar automáticamente (sin conexión o sesión de la app caducada). " +
                            "Se ha abierto la web: puede que te pida tu usuario y contraseña.")
                }
            } catch (t: Throwable) {
                try { tAviso.text = "No se pudo abrir la nube. Vuelve a probar." } catch (t2: Throwable) { }
            } finally {
                try { boton.isEnabled = true } catch (t: Throwable) { }
            }
        }
    }

    /** Abre una dirección en el navegador del móvil y deja «aviso» en pantalla (o el de «sin navegador»). */
    private fun abrirNavegador(direccion: String, tAviso: TextView, aviso: String) {
        try {
            startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(direccion)))
            tAviso.text = aviso
        } catch (t: Throwable) {
            // Por si el móvil no tuviera ningún navegador: avisar en vez de no hacer nada.
            tAviso.text = "No encuentro un navegador para abrir la nube. Instala uno (por ejemplo Chrome)."
        }
    }
}
