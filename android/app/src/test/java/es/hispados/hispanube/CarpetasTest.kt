// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class CarpetasTest {
    private val wa = "Android/media/com.whatsapp/WhatsApp/Media/WhatsApp Images/"

    @Test fun sinElegirNadaSeCopianTodasLasCarpetas() {
        val nada = emptySet<String>()
        assertTrue(Carpetas.seCopia("1", "Camera", "DCIM/Camera/", nada))
        assertTrue(Carpetas.seCopia("2", "WhatsApp Images", wa, nada))
        assertTrue(Carpetas.seCopia("3", "WhatsApp Video", "Android/media/com.whatsapp/WhatsApp/Media/WhatsApp Video/", nada))
        assertTrue(Carpetas.seCopia("4", "Screenshots", "Pictures/Screenshots/", nada))
        assertTrue(Carpetas.seCopia("5", "Download", "Download/", nada))
        assertTrue(Carpetas.seCopia("6", "Pictures", "Pictures/", nada))
        assertTrue(Carpetas.seCopia("7", "Sent", wa + "Sent/", nada))
        assertTrue(Carpetas.seCopia("8", "Viaje", null, nada))
    }

    @Test fun siSeEligieronCarpetasSoloSeCopianEsas() {
        val sel = setOf("2")
        assertFalse(Carpetas.seCopia("1", "Camera", "DCIM/Camera/", sel))
        assertTrue(Carpetas.seCopia("2", "WhatsApp Images", wa, sel))
        assertFalse(Carpetas.seCopia("4", "Screenshots", "Pictures/Screenshots/", sel))
    }

    @Test fun lasMiniaturasYLoOcultoNoSeCopianNunca() {
        assertFalse(Carpetas.seCopia("9", ".thumbnails", "DCIM/.thumbnails/", emptySet()))
        assertFalse(Carpetas.seCopia("9", ".thumbnails", "DCIM/.thumbnails/", setOf("9")))
        assertFalse(Carpetas.seCopia("10", ".Statuses", "Android/media/com.whatsapp/WhatsApp/Media/.Statuses/", emptySet()))
        assertFalse(Carpetas.seCopia("11", "cache", "Pictures/app/cache/", emptySet()))
        assertFalse(Carpetas.seCopia("12", "fotos", "Pictures/.oculta/fotos/", emptySet()))
        assertFalse(Carpetas.seCopia("13", ".trashed", null, emptySet()))
        // Un punto en medio del nombre no es una carpeta oculta.
        assertTrue(Carpetas.seCopia("14", "Boda 12.05", "Pictures/Boda 12.05/", emptySet()))
        assertTrue(Carpetas.seCopia("2", "WhatsApp Images", wa, emptySet()))
    }

    @Test fun laProcedenciaQueSeMandaEsLaRutaDeLaCarpeta() {
        assertEquals("DCIM/Camera", Carpetas.origen("Camera", "DCIM/Camera/"))
        assertEquals("Android/media/com.whatsapp/WhatsApp/Media/WhatsApp Images/Sent", Carpetas.origen("Sent", wa + "Sent/"))
        assertEquals("Pictures/Screenshots", Carpetas.origen("Screenshots", "Pictures/Screenshots/"))
        // Sin ruta (Android antiguo), el nombre de la carpeta.
        assertEquals("WhatsApp Images", Carpetas.origen("WhatsApp Images", null))
        assertEquals("Camera", Carpetas.origen("Camera", ""))
        // Un nombre que no dice nada no se manda (el servidor pone «Importadas»).
        assertEquals("", Carpetas.origen("0", "/"))
        assertEquals("", Carpetas.origen(null, null))
    }

    private val camara = Carpeta("1", "Camera", 40)
    private val whats = Carpeta("2", "WhatsApp Images", 30)
    private val capturas = Carpeta("4", "Screenshots", 5)
    private val todas = listOf(camara, whats, capturas)

    @Test fun alActualizarQuienNuncaEligioSigueEnTodas() {
        assertEquals(emptySet<String>(), Carpetas.seleccionAlActualizar(emptySet(), todas))
    }

    @Test fun alActualizarSoloLaCamaraDeFabricaPasaATodas() {
        assertEquals(emptySet<String>(), Carpetas.seleccionAlActualizar(setOf("1"), todas))
        // Dos cámaras (memoria del móvil y tarjeta) siguen siendo «solo la Cámara».
        val conTarjeta = todas + Carpeta("21", "Camera", 3)
        assertEquals(emptySet<String>(), Carpetas.seleccionAlActualizar(setOf("1", "21"), conTarjeta))
    }

    @Test fun alActualizarSiEstabanMarcadasTodasPasaATodas() {
        assertEquals(emptySet<String>(), Carpetas.seleccionAlActualizar(setOf("1", "2", "4"), todas))
    }

    @Test fun alActualizarUnaEleccionDeVerdadSeRespeta() {
        assertEquals(setOf("1", "2"), Carpetas.seleccionAlActualizar(setOf("1", "2"), todas))
        assertEquals(setOf("2"), Carpetas.seleccionAlActualizar(setOf("2"), todas))
        // Si no se ve el carrete (sin permiso) o las carpetas ya no existen, no se toca nada.
        assertEquals(setOf("1"), Carpetas.seleccionAlActualizar(setOf("1"), emptyList()))
        assertEquals(setOf("99"), Carpetas.seleccionAlActualizar(setOf("99"), todas))
    }

    @Test fun guardarTodasEsSeleccionVaciaYNingunaNoSeGuarda() {
        assertEquals(emptySet<String>(), Carpetas.seleccionAGuardar(true, setOf("1", "2")))
        assertEquals(setOf("2"), Carpetas.seleccionAGuardar(false, setOf("2")))
        assertNull(Carpetas.seleccionAGuardar(false, emptySet()))
    }
}
