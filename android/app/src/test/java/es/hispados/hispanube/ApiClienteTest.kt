// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test
import java.io.IOException
import java.net.InetAddress
import java.net.ServerSocket

/**
 * El ApiCliente DE VERDAD contra un servidor HTTP local que contesta con el código que se le
 * pida: comprueba que cada código acaba en la excepción que la copia espera (ApiError con su
 * código para los rechazos; IOException para lo pasajero) y la pasada entera contra ese servidor.
 */
class ApiClienteTest {
    private lateinit var srv: ServerSocket
    private lateinit var hilo: Thread
    private lateinit var api: ApiCliente
    /** nombre de fichero → código con el que falla «iniciar» */
    private val alIniciar = HashMap<String, Int>()
    private val guardadas = ArrayList<String>()
    private val nombres = HashMap<String, String>()
    private var seq = 0
    /** Último cuerpo JSON recibido en /api/v1/subida/iniciar (para comprobar que viaja el origen). */
    @Volatile private var ultimoCuerpoIniciar: String = ""

    /** Decide la respuesta (código y cuerpo) a una petición, como haría el servidor. */
    private fun responder(ruta: String, cuerpo: String): Pair<Int, String> = when {
        ruta == "/api/v1/tiene" -> Pair(200, """{"tiene":[]}""")
        ruta == "/api/v1/borradas" -> Pair(200,
            """{"borradas":[{"id":1,"hash":"aa","nombre":"a.jpg","borrado_en":"2026-01-01T00:00:00Z"},""" +
                """{"id":2,"hash":"bb","nombre":"b.jpg","borrado_en":"2026-01-02T00:00:00Z"}]}""")
        ruta == "/api/v1/subida/iniciar" -> {
            ultimoCuerpoIniciar = cuerpo
            val nombre = Regex("\"nombre\":\"([^\"]+)\"").find(cuerpo)!!.groupValues[1]
            val falla = alIniciar[nombre]
            if (falla != null) {
                // Un 502 de un proxy llega como HTML, no como JSON.
                Pair(falla, if (falla == 502) "<html>Bad Gateway</html>" else """{"error":"motivo $falla"}""")
            } else {
                val id = "s" + (++seq)
                nombres[id] = nombre
                Pair(200, """{"estado":"continuar","subida_id":"$id","recibido":0}""")
            }
        }
        ruta.endsWith("/completar") -> {
            guardadas.add(nombres[ruta.split("/")[4]]!!)
            Pair(200, """{"estado":"guardada"}""")
        }
        else -> Pair(200, "{}")
    }

    /** Servidor HTTP mínimo (una petición por conexión), suficiente para HttpURLConnection. */
    @Before fun arrancar() {
        srv = ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"))
        hilo = Thread {
            while (true) {
                val s = try { srv.accept() } catch (x: Exception) { break }
                s.use { atender(it) }
            }
        }.also { it.isDaemon = true; it.start() }
        api = ApiCliente("http://127.0.0.1:" + srv.localPort, "ficha")
    }

    private fun linea(ins: java.io.InputStream): String {
        val sb = StringBuilder()
        while (true) {
            val c = ins.read()
            if (c < 0 || c == '\n'.code) break
            if (c != '\r'.code) sb.append(c.toChar())
        }
        return sb.toString()
    }

    private fun atender(s: java.net.Socket) {
        val ins = s.getInputStream()
        val ruta = linea(ins).split(" ").getOrElse(1) { "/" }.substringBefore("?")
        var largo = 0
        while (true) {
            val l = linea(ins)
            if (l.isEmpty()) break
            if (l.startsWith("content-length:", ignoreCase = true)) largo = l.substringAfter(":").trim().toInt()
        }
        val datos = ByteArray(largo)
        var leidos = 0
        while (leidos < largo) {
            val n = ins.read(datos, leidos, largo - leidos)
            if (n < 0) break
            leidos += n
        }
        val (codigo, resp) = responder(ruta, String(datos, Charsets.UTF_8))
        val b = resp.toByteArray()
        val cab = "HTTP/1.1 $codigo X\r\nContent-Type: application/json\r\n" +
            "Content-Length: ${b.size}\r\nConnection: close\r\n\r\n"
        s.getOutputStream().apply { write(cab.toByteArray()); write(b); flush() }
    }

    @After fun parar() { srv.close() }

    private fun iniciar(nombre: String) = api.subidaIniciar("h", nombre, 10, 1, "Camera")

    @Test fun lasBorradasLleganComoConjuntoDeHashes() {
        val hs = api.borradasEnWeb()
        assertEquals(setOf("aa", "bb"), hs)
    }

    @Test fun mandaElOrigenAlIniciar() {
        api.subidaIniciar("h", "foto.jpg", 10, 1, "WhatsApp Images")
        assertTrue("el cuerpo debe llevar el origen: $ultimoCuerpoIniciar",
            ultimoCuerpoIniciar.contains("\"origen\":\"WhatsApp Images\""))
    }

    @Test fun losRechazosLleganComoApiErrorConSuCodigo() {
        for (codigo in listOf(400, 401, 403, 404, 413)) {
            alIniciar["f.jpg"] = codigo
            try { iniciar("f.jpg"); fail("$codigo tenía que lanzar ApiError") }
            catch (x: ApiError) {
                assertEquals(codigo, x.codigo)
                assertEquals("motivo $codigo", x.message)
            }
        }
    }

    @Test fun loPasajeroLlegaComoIOException() {
        for (codigo in listOf(429, 500, 502, 503)) {
            alIniciar["f.jpg"] = codigo
            try { iniciar("f.jpg"); fail("$codigo tenía que lanzar IOException") }
            catch (x: IOException) { /* correcto: se reintenta */ }
        }
    }

    @Test fun servidorApagadoEsIOException() {
        srv.close()
        try { iniciar("f.jpg"); fail("tenía que lanzar IOException") } catch (x: IOException) {}
    }

    @Test fun pasadaEnteraContraElServidor() {
        // foto2 → 400 (rechazada para siempre): las demás se copian.
        alIniciar["foto2.jpg"] = 400
        val reg = RegistroMemoria()
        val fotos = (1..3).map { Elemento(it.toLong(), 1L, "foto$it.jpg", 10L) }
        val e = Copiador(api, reg, LectorNulo).pasada(fotos) {}
        assertEquals(listOf("foto1.jpg", "foto3.jpg"), guardadas)
        assertEquals(1, e.fallidas); assertEquals(0, e.pendientes)

        // foto5 → 413: se para y lo dice; la 6 no se intenta.
        alIniciar["foto5.jpg"] = 413
        val e2 = Copiador(api, reg, LectorNulo)
            .pasada((4..6).map { Elemento(it.toLong(), 1L, "foto$it.jpg", 10L) }) {}
        assertTrue(e2.detenida)
        assertEquals(Copiador.MENSAJE_SIN_ESPACIO, e2.mensaje)
        assertEquals(listOf("foto1.jpg", "foto3.jpg", "foto4.jpg"), guardadas)

        // foto7 → 401: se para y pide volver a entrar.
        alIniciar["foto7.jpg"] = 401
        val e3 = Copiador(api, reg, LectorNulo).pasada(listOf(Elemento(7, 1L, "foto7.jpg", 10L))) {}
        assertTrue(e3.detenida)
        assertEquals(Copiador.MENSAJE_SESION, e3.mensaje)

        // foto8 → 429: IOException (WorkManager reintenta), sin marcar nada.
        alIniciar["foto8.jpg"] = 429
        try {
            Copiador(api, reg, LectorNulo).pasada(listOf(Elemento(8, 1L, "foto8.jpg", 10L))) {}
            fail("429 tenía que lanzar IOException")
        } catch (x: IOException) {}
        assertEquals(Situacion.PENDIENTE, reg.situacion(Elemento(8, 1L, "foto8.jpg", 10L)))
    }

    private object LectorNulo : LectorMedios {
        override fun sha256(e: Elemento) = "h" + e.id
        override fun enviar(e: Elemento, subidaId: String, desde: Long) = true
    }

    private class RegistroMemoria : RegistroCopia {
        val estado = HashMap<Long, String>()
        override fun situacion(e: Elemento) = when (estado[e.id]) {
            "copiada" -> Situacion.COPIADA; "fallida" -> Situacion.FALLIDA; else -> Situacion.PENDIENTE
        }
        override fun hashGuardado(e: Elemento): String? = null
        override fun guardarHash(e: Elemento, hash: String) {}
        override fun marcarCopiada(e: Elemento, hash: String) { estado[e.id] = "copiada" }
        override fun anotarFallo(e: Elemento, hash: String?, definitivo: Boolean): Boolean {
            if (definitivo) estado[e.id] = "fallida"
            return definitivo
        }
    }
}
