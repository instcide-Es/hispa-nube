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

        findViewById<Button>(R.id.boton_abrir_web).setOnClickListener {
            val url = Ajustes.servidorEfectivo
            if (url.isBlank()) {
                tCuenta.text = "Falta la dirección del servidor (configúrala en Ajustes)."
            } else {
                try {
                    startActivity(Intent(Intent.ACTION_VIEW, Uri.parse("$url/fotos")))
                } catch (e: Exception) {
                    // Por si el móvil no tuviera ningún navegador: avisar en vez de no hacer nada.
                    tCuenta.text = "No encuentro un navegador para abrir la nube. Instala uno (por ejemplo Chrome)."
                }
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
}
