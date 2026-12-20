// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** La guía de ajustes por fabricante: a quién se reconoce y qué pasos se le enseñan. */
class FabricanteTest {

    @Test fun `reconoce las marcas que cierran las apps en segundo plano`() {
        assertEquals(Marca.XIAOMI, Fabricante.detectar("Xiaomi", "Redmi"))
        assertEquals(Marca.XIAOMI, Fabricante.detectar("Xiaomi", "POCO"))
        assertEquals(Marca.XIAOMI, Fabricante.detectar("xiaomi", ""))
        assertEquals(Marca.HUAWEI, Fabricante.detectar("HUAWEI", "HONOR"))
        assertEquals(Marca.HUAWEI, Fabricante.detectar("HONOR", "HONOR"))
        assertEquals(Marca.OPPO, Fabricante.detectar("OPPO", "OPPO"))
        assertEquals(Marca.OPPO, Fabricante.detectar("realme", "realme"))
        assertEquals(Marca.VIVO, Fabricante.detectar("vivo", "vivo"))
        assertEquals(Marca.ONEPLUS, Fabricante.detectar("OnePlus", "OnePlus"))
        assertEquals(Marca.SAMSUNG, Fabricante.detectar("samsung", "samsung"))
    }

    @Test fun `lo demas es un Android normal, solo con el paso de la bateria`() {
        assertEquals(Marca.OTRA, Fabricante.detectar("Google", "google"))
        assertEquals(Marca.OTRA, Fabricante.detectar("motorola", "motorola"))
        assertEquals(Marca.OTRA, Fabricante.detectar(null, null))
        assertTrue(Fabricante.pasos(Marca.OTRA).isEmpty())
        assertEquals("", Fabricante.consejo(Marca.OTRA))
    }

    @Test fun `Xiaomi - inicio automatico y ahorro de bateria, con sus pantallas de MIUI`() {
        val pasos = Fabricante.pasos(Marca.XIAOMI)
        assertEquals(listOf(Fabricante.PASO_AUTOINICIO, Fabricante.PASO_AHORRO), pasos.map { it.clave })
        assertEquals(
            Pantalla("com.miui.securitycenter", "com.miui.permcenter.autostart.AutoStartManagementActivity"),
            pasos[0].pantallas.first()
        )
        assertEquals("com.miui.powerkeeper", pasos[1].pantallas.first().paquete)
        assertTrue(Fabricante.consejo(Marca.XIAOMI).contains("candado"))
    }

    @Test fun `todas las marcas con guia tienen pasos completos y sin claves repetidas`() {
        for (m in Marca.values()) {
            if (m == Marca.OTRA) continue
            val pasos = Fabricante.pasos(m)
            assertTrue("$m sin pasos", pasos.isNotEmpty())
            assertEquals("$m repite claves", pasos.size, pasos.map { it.clave }.toSet().size)
            assertTrue("$m sin nombre", Fabricante.nombre(m).isNotBlank())
            for (p in pasos) {
                assertTrue(p.boton.isNotBlank() && p.explicacion.isNotBlank() && p.pregunta.isNotBlank())
                assertTrue(p.pregunta.startsWith("¿") && p.pregunta.endsWith("?"))
                for (x in p.pantallas) {
                    // la actividad va con su nombre completo, dentro (o cerca) de su paquete
                    assertTrue("$m: ${x.actividad}", x.actividad.contains('.') && !x.actividad.startsWith("."))
                    assertTrue(x.paquete.contains('.'))
                }
            }
        }
    }
}
