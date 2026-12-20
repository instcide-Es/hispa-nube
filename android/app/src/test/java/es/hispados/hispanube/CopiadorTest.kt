// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.io.IOException

/**
 * Pruebas de la lógica de la pasada de copia (Copiador) con una nube y un registro de mentira:
 * una foto rechazada para siempre no frena a las demás; 401/403 y 413 paran con su mensaje;
 * lo pasajero se reintenta sin marcar nada.
 */
class CopiadorTest {

    /** Registro en memoria con las mismas reglas que BaseLocal (3 fallos → «no se pudo»). */
    private class RegistroFalso : RegistroCopia {
        val estado = HashMap<Long, String>()
        val hashes = HashMap<Long, String>()
        val fallos = HashMap<Long, Int>()
        override fun situacion(e: Elemento) = when (estado[e.id]) {
            "copiada" -> Situacion.COPIADA
            "fallida" -> Situacion.FALLIDA
            else -> Situacion.PENDIENTE
        }
        override fun hashGuardado(e: Elemento) = hashes[e.id]
        override fun guardarHash(e: Elemento, hash: String) { hashes[e.id] = hash }
        override fun marcarCopiada(e: Elemento, hash: String) { estado[e.id] = "copiada" }
        override fun anotarFallo(e: Elemento, hash: String?, definitivo: Boolean): Boolean {
            val n = (fallos[e.id] ?: 0) + 1
            fallos[e.id] = n
            val fallida = definitivo || n >= 3
            if (fallida) estado[e.id] = "fallida"
            return fallida
        }
    }

    /** Nube de mentira: por nombre de fichero se le dice con qué código falla y en qué paso. */
    private class NubeFalsa : NubeSubidas {
        val alIniciar = HashMap<String, Int>()     // nombre → código HTTP al iniciar
        val alCompletar = HashMap<String, Int>()   // nombre → código HTTP al completar
        var alPreguntar = 0                        // código HTTP de /tiene (0 = va bien)
        val yaEnNube = HashSet<String>()
        val iniciadas = ArrayList<String>()
        val guardadas = ArrayList<String>()
        private val nombres = HashMap<String, String>()

        private fun error(codigo: Int): Exception =
            if (clasificarFallo(codigo) == ClaseFallo.REINTENTAR) IOException("respuesta $codigo")
            else ApiError("rechazo $codigo", codigo)

        override fun tiene(hashes: List<String>): Set<String> {
            if (alPreguntar != 0) throw error(alPreguntar)
            return hashes.filter { it in yaEnNube }.toSet()
        }
        override fun subidaIniciar(hash: String, nombre: String, tamano: Long, tomadaMs: Long, origen: String): IniSubida {
            iniciadas.add(nombre)
            alIniciar[nombre]?.let { throw error(it) }
            nombres["s-$hash"] = nombre
            return IniSubida("continuar", "s-$hash", 0)
        }
        override fun subidaRecibido(id: String) = 0L
        override fun subidaCompletar(id: String): String {
            val nombre = nombres[id]!!
            alCompletar[nombre]?.let { throw error(it) }
            guardadas.add(nombre)
            return "guardada"
        }
    }

    private class LectorFalso : LectorMedios {
        val ilegibles = HashSet<String>()
        override fun sha256(e: Elemento): String {
            if (e.nombre in ilegibles) throw MedioIlegible("no se lee")
            return "h" + e.id
        }
        override fun enviar(e: Elemento, subidaId: String, desde: Long) = true
    }

    private val nube = NubeFalsa()
    private val reg = RegistroFalso()
    private val lector = LectorFalso()
    private fun fotos(n: Int) = (1..n).map { Elemento(it.toLong(), 1000L, "foto$it.jpg", 10L) }
    private fun pasada(l: List<Elemento>) = Copiador(nube, reg, lector).pasada(l) {}

    @Test fun todoVaBien() {
        val e = pasada(fotos(3))
        assertEquals(3, e.copiadas); assertEquals(0, e.pendientes); assertEquals(0, e.fallidas)
        assertFalse(e.detenida)
        assertEquals("Todo guardado", e.mensaje)
    }

    @Test fun unaFotoRechazadaParaSiempreNoFrenaALasDemas() {
        nube.alIniciar["foto2.jpg"] = 400 // «formato no admitido», «hash no válido»…
        val e = pasada(fotos(4))
        assertEquals(listOf("foto1.jpg", "foto3.jpg", "foto4.jpg"), nube.guardadas)
        assertEquals(3, e.copiadas); assertEquals(1, e.fallidas); assertEquals(0, e.pendientes)
        assertFalse(e.detenida)
        assertEquals("Todo guardado menos 1 que no se pudo copiar", e.mensaje)
        assertEquals("fallida", reg.estado[2L])

        // Segunda pasada: la rechazada ya NO se reintenta (no se vuelve a llamar al servidor por ella).
        nube.iniciadas.clear()
        val e2 = pasada(fotos(4))
        assertTrue(nube.iniciadas.isEmpty())
        assertEquals(3, e2.copiadas); assertEquals(1, e2.fallidas); assertEquals(0, e2.pendientes)
    }

    @Test fun otros4xxTambienSonPermanentes() {
        for (codigo in listOf(404, 409, 415, 422)) {
            val n = NubeFalsa(); val r = RegistroFalso()
            n.alIniciar["foto1.jpg"] = codigo
            val e = Copiador(n, r, lector).pasada(fotos(2)) {}
            assertEquals("código $codigo", listOf("foto2.jpg"), n.guardadas)
            assertEquals("código $codigo", 1, e.fallidas)
        }
    }

    @Test fun sinEspacioParaYAvisa() {
        nube.alIniciar["foto2.jpg"] = 413
        val e = pasada(fotos(4))
        assertTrue(e.detenida)
        assertEquals(Copiador.MENSAJE_SIN_ESPACIO, e.mensaje)
        assertTrue(e.mensaje.contains("sin espacio"))
        assertEquals(listOf("foto1.jpg"), nube.guardadas)           // la 3 y la 4 ni se intentan
        assertEquals(listOf("foto1.jpg", "foto2.jpg"), nube.iniciadas)
        assertEquals(0, e.fallidas)                                  // no se da por perdida: cabrá luego
        assertEquals(3, e.pendientes)
        assertTrue(reg.fallos.isEmpty())
    }

    @Test fun sesionCaducadaParaYPideVolverAEntrar() {
        for (codigo in listOf(401, 403)) {
            val n = NubeFalsa(); val r = RegistroFalso()
            n.alIniciar["foto1.jpg"] = codigo
            val e = Copiador(n, r, lector).pasada(fotos(3)) {}
            assertTrue("código $codigo", e.detenida)
            assertTrue("código $codigo", e.mensaje.startsWith("Vuelve a entrar en tu nube"))
            assertTrue(n.guardadas.isEmpty())
            assertEquals(listOf("foto1.jpg"), n.iniciadas)
            assertTrue(r.fallos.isEmpty())
            assertEquals(3, e.pendientes)
        }
    }

    @Test fun sesionCaducadaYaAlPreguntarQueTieneLaNube() {
        nube.alPreguntar = 401
        val e = pasada(fotos(3))
        assertTrue(e.detenida)
        assertEquals(Copiador.MENSAJE_SESION, e.mensaje)
        assertTrue(nube.iniciadas.isEmpty())
    }

    @Test fun el403TraeElMotivoDelServidor() {
        val m = Copiador.mensajeSesion(ApiError("Esta cuenta está deshabilitada.", 403))
        assertEquals("Vuelve a entrar en tu nube desde Ajustes. Esta cuenta está deshabilitada.", m)
    }

    @Test fun demasiadasPeticionesSeReintentaSinMarcarNada() {
        nube.alIniciar["foto2.jpg"] = 429
        try {
            pasada(fotos(3)); fail("tenía que lanzar IOException para que WorkManager reintente")
        } catch (x: IOException) { /* correcto */ }
        assertEquals(listOf("foto1.jpg"), nube.guardadas)
        assertTrue(reg.fallos.isEmpty())
        assertEquals(null, reg.estado[2L])
        // Al reintentar, ya sin el freno, se copia todo.
        nube.alIniciar.clear()
        val e = pasada(fotos(3))
        assertEquals(3, e.copiadas); assertEquals(0, e.fallidas)
    }

    @Test fun errorDelServidor5xxSeReintenta() {
        nube.alCompletar["foto1.jpg"] = 500
        try { pasada(fotos(2)); fail("tenía que lanzar IOException") } catch (x: IOException) {}
        assertTrue(reg.fallos.isEmpty())
    }

    @Test fun rechazoAlCompletarSeDaPorPerdidoAlTercerIntento() {
        nube.alCompletar["foto1.jpg"] = 400 // «la subida no está completa o no coincide»
        val e1 = pasada(fotos(2))
        assertEquals(listOf("foto2.jpg"), nube.guardadas)  // la otra se copia desde la primera pasada
        assertEquals(0, e1.fallidas); assertEquals(1, e1.pendientes)
        assertEquals("Copiadas 1 de 2", e1.mensaje)
        pasada(fotos(2))
        val e3 = pasada(fotos(2))
        assertEquals(1, e3.fallidas); assertEquals(0, e3.pendientes)
        assertEquals("fallida", reg.estado[1L])
    }

    @Test fun ficheroIlegibleDelMovilNoFrenaALasDemas() {
        lector.ilegibles.add("foto1.jpg")
        val e = pasada(fotos(3))
        assertEquals(listOf("foto2.jpg", "foto3.jpg"), nube.guardadas)
        assertEquals(2, e.copiadas); assertEquals(1, e.pendientes)
        pasada(fotos(3))
        val e3 = pasada(fotos(3))
        assertEquals(1, e3.fallidas); assertEquals(0, e3.pendientes)
    }

    @Test fun loQueYaTieneLaNubeNoSeSube() {
        nube.yaEnNube.add("h2")
        val e = pasada(fotos(3))
        assertEquals(listOf("foto1.jpg", "foto3.jpg"), nube.iniciadas)
        assertEquals(3, e.copiadas)
    }

    @Test fun siFallaLaConsultaEnBloqueSePreguntaFotoAFoto() {
        nube.alPreguntar = 400
        val e = pasada(fotos(2))
        assertEquals(2, e.copiadas)
    }

    @Test fun sinNadaQueCopiarTambienSeSaludaALaNube() {
        pasada(fotos(2))
        // Todo copiado. La ficha del móvil deja de valer: se avisa ya, no cuando haya foto nueva.
        nube.alPreguntar = 401
        val e = pasada(fotos(2))
        assertTrue(e.detenida)
        assertTrue(e.mensaje.startsWith("Vuelve a entrar en tu nube"))
        assertEquals(2, e.copiadas); assertEquals(0, e.pendientes)
        // Sin red (o con el servidor ocupado) y sin nada que subir, no es un fallo.
        nube.alPreguntar = 503
        val e2 = pasada(fotos(2))
        assertFalse(e2.detenida)
        assertEquals("Todo guardado", e2.mensaje)
    }

    @Test fun clasificacionDeCodigos() {
        assertEquals(ClaseFallo.SESION, clasificarFallo(401))
        assertEquals(ClaseFallo.SESION, clasificarFallo(403))
        assertEquals(ClaseFallo.SIN_ESPACIO, clasificarFallo(413))
        assertEquals(ClaseFallo.REINTENTAR, clasificarFallo(429))
        assertEquals(ClaseFallo.REINTENTAR, clasificarFallo(408))
        assertEquals(ClaseFallo.REINTENTAR, clasificarFallo(500))
        assertEquals(ClaseFallo.REINTENTAR, clasificarFallo(502))
        assertEquals(ClaseFallo.REINTENTAR, clasificarFallo(503))
        assertEquals(ClaseFallo.PERMANENTE, clasificarFallo(400))
        assertEquals(ClaseFallo.PERMANENTE, clasificarFallo(404))
        assertEquals(ClaseFallo.PERMANENTE, clasificarFallo(415))
    }
}
