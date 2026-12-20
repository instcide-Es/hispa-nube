// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Test

class CuentaTest {
    @Test fun laMismaCuentaSeReconoceAunqueCambieLaFormaDeEscribirla() {
        assertEquals(Cuenta.clave("Ana", "https://nube.ejemplo/"), Cuenta.clave(" ana ", "https://NUBE.ejemplo"))
    }

    @Test fun otraPersonaUOtraNubeEsOtraCuenta() {
        val ana = Cuenta.clave("ana", "https://nube.ejemplo")
        assertNotEquals(ana, Cuenta.clave("luis", "https://nube.ejemplo"))
        assertNotEquals(ana, Cuenta.clave("ana", "https://otra.ejemplo"))
        assertNotEquals(ana, "") // registro sin apuntar: al entrar se vuelve a comprobar todo
    }

    @Test fun lasCarpetasSeEnsenanEnEspanol() {
        assertEquals("Cámara", Cuenta.nombreCarpeta("Camera"))
        assertEquals("Capturas de pantalla", Cuenta.nombreCarpeta("Screenshots"))
        assertEquals("Descargas", Cuenta.nombreCarpeta("Download"))
        assertEquals("WhatsApp (fotos)", Cuenta.nombreCarpeta("WhatsApp Images"))
        assertEquals("Otras fotos", Cuenta.nombreCarpeta("1389444597"))
        assertEquals("Otras fotos", Cuenta.nombreCarpeta(null))
        assertEquals("Viaje a Cambrils", Cuenta.nombreCarpeta("Viaje a Cambrils"))
        val wa = "Android/media/com.whatsapp/WhatsApp/Media/WhatsApp Images/"
        assertEquals("WhatsApp (enviados)", Cuenta.nombreCarpeta("Sent", wa + "Sent/"))
        assertEquals("WhatsApp (fotos)", Cuenta.nombreCarpeta("WhatsApp Business Images", "Android/media/com.whatsapp.w4b/WhatsApp Business/Media/WhatsApp Business Images/"))
        assertEquals("Sent", Cuenta.nombreCarpeta("Sent", "Pictures/Sent/"))
    }
}
