// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import org.junit.Assert.assertEquals
import org.junit.Assert.fail
import org.junit.Test
import java.io.IOException

/** La señal de vida de la copia: cuándo está «Activa», cuándo en rojo y cómo se dice «hace X». */
class VidaTest {
    private val min = 60_000L
    private val hora = 60 * min
    private val ahora = 1_800_000_000_000L

    @Test fun `con contacto reciente esta activa, haya red o no`() {
        assertEquals(Pulso.ACTIVA, Vida.pulso(ahora, ahora - 5 * min, hayRed = true))
        assertEquals(Pulso.ACTIVA, Vida.pulso(ahora, ahora - 59 * min, hayRed = false))
    }

    @Test fun `mas de una hora sin contacto y con red es rojo`() {
        assertEquals(Pulso.SIN_CONTACTO, Vida.pulso(ahora, ahora - 61 * min, hayRed = true))
        assertEquals(Pulso.SIN_CONTACTO, Vida.pulso(ahora, ahora - 3 * 24 * hora, hayRed = true))
    }

    @Test fun `sin red no se culpa a la copia, se espera`() {
        assertEquals(Pulso.ESPERANDO_RED, Vida.pulso(ahora, ahora - 8 * hora, hayRed = false))
        assertEquals(Pulso.ESPERANDO_RED, Vida.pulso(ahora, 0L, hayRed = false))
    }

    @Test fun `sin ningun contacto todavia no hay datos`() {
        assertEquals(Pulso.SIN_DATOS, Vida.pulso(ahora, 0L, hayRed = true))
    }

    @Test fun `parada - un hueco largo sin despertarse es que el movil la corto`() {
        // 3 horas sin dar señales con el móvil encendido desde hace días
        assertEquals(3 * hora, Vida.parada(ahora, ahora - 3 * hora, encendidoMs = 50 * hora))
    }

    @Test fun `parada - los turnos normales no cuentan`() {
        assertEquals(0L, Vida.parada(ahora, ahora - 16 * min, encendidoMs = 50 * hora))
        assertEquals(0L, Vida.parada(ahora, ahora - 60 * min, encendidoMs = 50 * hora))
    }

    @Test fun `parada - el rato con el movil apagado no cuenta`() {
        // 9 horas sin señales, pero el móvil se encendió hace 10 minutos: estaba apagado
        assertEquals(0L, Vida.parada(ahora, ahora - 9 * hora, encendidoMs = 10 * min))
        // encendido hace 2 horas: como mucho lleva 2 horas parada
        assertEquals(2 * hora, Vida.parada(ahora, ahora - 9 * hora, encendidoMs = 2 * hora))
    }

    @Test fun `parada - sin apuntes o con el reloj cambiado no se inventa nada`() {
        assertEquals(0L, Vida.parada(ahora, 0L, encendidoMs = 50 * hora))
        assertEquals(0L, Vida.parada(ahora, ahora + 5 * hora, encendidoMs = 50 * hora))
    }

    @Test fun `hace cuanto en español y con plurales de verdad`() {
        assertEquals("hace un momento", Vida.haceCuanto(ahora, ahora - 20_000))
        assertEquals("hace 1 minuto", Vida.haceCuanto(ahora, ahora - 90_000))
        assertEquals("hace 5 minutos", Vida.haceCuanto(ahora, ahora - 5 * min))
        assertEquals("hace 59 minutos", Vida.haceCuanto(ahora, ahora - 59 * min))
        assertEquals("hace 1 hora", Vida.haceCuanto(ahora, ahora - 90 * min))
        assertEquals("hace 2 horas", Vida.haceCuanto(ahora, ahora - 2 * hora))
        assertEquals("hace 47 horas", Vida.haceCuanto(ahora, ahora - 47 * hora))
        assertEquals("hace 2 días", Vida.haceCuanto(ahora, ahora - 48 * hora))
        assertEquals("hace 10 días", Vida.haceCuanto(ahora, ahora - 10 * 24 * hora))
        // reloj del móvil cambiado hacia atrás: no sale un número negativo
        assertEquals("hace un momento", Vida.haceCuanto(ahora, ahora + hora))
    }

    /** Nube de mentira: contesta bien o falla con lo que se le diga. */
    private class Nube(var fallo: Exception? = null) : NubeSubidas {
        private fun <T> r(v: T): T { fallo?.let { throw it }; return v }
        override fun tiene(hashes: List<String>) = r(emptySet<String>())
        override fun subidaIniciar(hash: String, nombre: String, tamano: Long, tomadaMs: Long, origen: String) =
            r(IniSubida("continuar", "s1", 0))
        override fun subidaRecibido(id: String) = r(0L)
        override fun subidaCompletar(id: String) = r("guardada")
    }

    @Test fun `latido - cada respuesta de la nube cuenta como contacto`() {
        var contactos = 0
        val n = NubeConLatido(Nube()) { contactos++ }
        n.tiene(emptyList())
        n.subidaIniciar("h", "a.jpg", 1, 0, "Camera")
        n.subidaRecibido("s1")
        n.subidaCompletar("s1")
        assertEquals(4, contactos)
    }

    @Test fun `latido - si la nube no contesta no hay contacto y el fallo sigue su camino`() {
        var contactos = 0
        val n = NubeConLatido(Nube(IOException("sin red"))) { contactos++ }
        try { n.tiene(emptyList()); fail("tenía que fallar") } catch (e: IOException) { }
        assertEquals(0, contactos)
    }

    @Test fun `latido - un rechazo de la nube tampoco es una copia que funcione`() {
        var contactos = 0
        val n = NubeConLatido(Nube(ApiError("vuelve a entrar", 401))) { contactos++ }
        try { n.tiene(emptyList()); fail("tenía que fallar") } catch (e: ApiError) { }
        assertEquals(0, contactos)
    }

    @Test fun `latido - apuntar el contacto nunca rompe la copia`() {
        val n = NubeConLatido(Nube()) { throw IllegalStateException("sin preferencias") }
        assertEquals("guardada", n.subidaCompletar("s1"))
    }
}
