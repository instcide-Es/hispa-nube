// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Pruebas de la lógica de SINCRONIZAR BORRADOS (CotejadorBorrados), sin móvil: solo se propone
 * quitar del teléfono lo que el usuario borró en la web Y está confirmado como copiado en la nube;
 * nunca lo que no se borró, ni lo no confirmado, ni lo pospuesto.
 */
class CotejadorBorradosTest {

    private fun l(id: Long, hash: String?, copiada: Boolean) = CotejadorBorrados.Local(id, hash, copiada)

    @Test fun soloLoBorradoEnWebYConfirmadoEnLaNube() {
        val locales = listOf(
            l(1, "h1", copiada = true),   // borrada en web + copiada  → se quita
            l(2, "h2", copiada = true),   // NO borrada en web          → se queda
            l(3, "h3", copiada = false),  // borrada en web pero NO confirmada en nube → se queda
            l(4, null, copiada = true)    // sin hash (no se puede cotejar) → se queda
        )
        val borradas = setOf("h1", "h3")
        val out = CotejadorBorrados.aQuitar(locales, borradas, emptySet())
        assertEquals(listOf(1L), out)
    }

    @Test fun lasPospuestasNoSeVuelvenAProponer() {
        val locales = listOf(l(1, "h1", true), l(2, "h2", true))
        val borradas = setOf("h1", "h2")
        val out = CotejadorBorrados.aQuitar(locales, borradas, pospuestas = setOf(1L))
        assertEquals(listOf(2L), out)
    }

    @Test fun sinBorradasEnWebNoSeQuitaNada() {
        val locales = listOf(l(1, "h1", true), l(2, "h2", true))
        assertTrue(CotejadorBorrados.aQuitar(locales, emptySet(), emptySet()).isEmpty())
    }

    @Test fun unaFotoQueSigueEnLaNubeNoBorradaNuncaSeToca() {
        // El caso de seguridad: aunque esté copiada y presente, si el usuario NO la borró en la
        // web (su hash no está en «borradas»), no se propone quitarla del teléfono.
        val locales = listOf(l(1, "h1", true))
        assertTrue(CotejadorBorrados.aQuitar(locales, setOf("otro"), emptySet()).isEmpty())
    }

    @Test fun variasAlaVezYSeConservaElOrden() {
        val locales = (1..5).map { l(it.toLong(), "h$it", copiada = it % 2 == 1) }
        val borradas = setOf("h1", "h2", "h3", "h5")
        // copiadas e impares: 1,3,5 ; de ellas borradas en web: 1,3,5
        assertEquals(listOf(1L, 3L, 5L), CotejadorBorrados.aQuitar(locales, borradas, emptySet()))
    }
}
