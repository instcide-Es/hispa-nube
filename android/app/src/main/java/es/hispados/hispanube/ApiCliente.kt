// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL

/** Error de lógica de la API (p. ej. contraseña incorrecta). No es un corte de red.
 *  «codigo» es el código HTTP con el que contestó el servidor (0 si no viene de una respuesta). */
class ApiError(mensaje: String, val codigo: Int = 0) : Exception(mensaje)

/** Resultado de iniciar una subida. */
data class IniSubida(val estado: String, val subidaId: String, val recibido: Long)

/** Datos de la sesión tras entrar o emparejar: el token, el usuario de acceso y el nombre real
 *  (el bonito, para saludar «Hola, {nombre}»). */
data class Acceso(val token: String, val usuario: String, val nombre: String)

/**
 * Cliente de la API de Hispa Nube para la app. Habla HTTP/JSON sobre HTTPS con la URL que el
 * usuario configura. Los cortes de red y lo pasajero lanzan IOException (para que WorkManager
 * reintente); cuando el servidor rechaza la petición, ApiError con su código HTTP.
 */
class ApiCliente(baseUrl: String, private val token: String?) : NubeSubidas {
    private val base = baseUrl.trim().trimEnd('/')

    private fun abrir(ruta: String, metodo: String): HttpURLConnection {
        val c = URL("$base$ruta").openConnection() as HttpURLConnection
        c.requestMethod = metodo
        c.connectTimeout = 20000
        c.readTimeout = 60000
        if (token != null) c.setRequestProperty("Authorization", "Bearer $token")
        return c
    }

    private fun leer(c: HttpURLConnection): String {
        val s = if (c.responseCode in 200..299) c.inputStream else (c.errorStream ?: c.inputStream)
        return s.bufferedReader().use { it.readText() }
    }

    /** Entra con usuario+contraseña y devuelve el acceso (token, usuario y nombre real). */
    fun acceder(usuario: String, contrasena: String, dispositivo: String): Acceso {
        val c = abrir("/api/v1/acceder", "POST")
        c.doOutput = true
        c.setRequestProperty("Content-Type", "application/json")
        val cuerpo = JSONObject()
            .put("usuario", usuario).put("contrasena", contrasena).put("dispositivo", dispositivo)
        try {
            c.outputStream.use { it.write(cuerpo.toString().toByteArray()) }
            val txt = leer(c)
            val j = JSONObject(txt)
            if (c.responseCode == 200) {
                val tok = j.optString("token", "")
                if (tok.isBlank()) throw ApiError("Respuesta inesperada del servidor.")
                val u = j.optString("usuario", usuario)
                return Acceso(tok, u, j.optString("nombre", u))
            }
            throw ApiError(j.optString("error", "No se pudo entrar."))
        } catch (e: ApiError) {
            throw e
        } catch (e: Exception) {
            throw IOException("No se pudo conectar con el servidor.", e)
        } finally {
            c.disconnect()
        }
    }

    /** Canjea el código de un QR de «Conectar un móvil» por el token de app. Devuelve el acceso. */
    fun emparejar(codigo: String, dispositivo: String): Acceso {
        val c = abrir("/api/v1/emparejar", "POST")
        c.doOutput = true
        c.setRequestProperty("Content-Type", "application/json")
        val cuerpo = JSONObject().put("codigo", codigo).put("dispositivo", dispositivo)
        try {
            c.outputStream.use { it.write(cuerpo.toString().toByteArray()) }
            val j = JSONObject(leer(c))
            if (c.responseCode == 200) {
                val tok = j.optString("token", "")
                if (tok.isBlank()) throw ApiError("Respuesta inesperada del servidor.")
                val u = j.optString("usuario", "")
                return Acceso(tok, u, j.optString("nombre", u))
            }
            throw ApiError(j.optString("error", "No se pudo emparejar."))
        } catch (e: ApiError) {
            throw e
        } catch (e: Exception) {
            throw IOException("No se pudo conectar con el servidor.", e)
        } finally {
            c.disconnect()
        }
    }

    /**
     * Pide un pase de UN SOLO USO (dura un minuto) para abrir la web ya dentro, sin que el
     * navegador vuelva a pedir usuario y contraseña. Devuelve el código del pase. La ficha de la
     * app nunca sale de aquí: en la dirección que abre el navegador solo va ese pase.
     */
    fun webEntrada(): String {
        val c = abrir("/api/v1/web-entrada", "POST")
        // Es un toque de botón: si la red no responde pronto, mejor abrir la web sin esperar más.
        c.connectTimeout = 8000
        c.readTimeout = 8000
        c.doOutput = true
        c.setRequestProperty("Content-Type", "application/json")
        try {
            c.outputStream.use { it.write("{}".toByteArray()) }
            val j = JSONObject(leer(c))
            if (c.responseCode == 200) {
                val codigo = j.optString("codigo", "")
                if (codigo.isBlank()) throw ApiError("Respuesta inesperada del servidor.")
                return codigo
            }
            throw ApiError(j.optString("error", "No se pudo preparar la entrada."))
        } catch (e: ApiError) {
            throw e
        } catch (e: Exception) {
            throw IOException("No se pudo conectar con el servidor.", e)
        } finally {
            c.disconnect()
        }
    }

    /** Devuelve (usuario, nombre) de la cuenta de esta ficha. Sirve para saludar con el nombre
     *  real aunque la app se instalara antes de que se guardara. Es un dato propio, sin fuga. */
    fun yo(): Pair<String, String> {
        val c = abrir("/api/v1/yo", "GET")
        try {
            val j = JSONObject(leer(c))
            if (c.responseCode == 200) {
                val u = j.optString("usuario", "")
                return Pair(u, j.optString("nombre", u))
            }
            throw ApiError(j.optString("error", "error"), c.responseCode)
        } catch (e: ApiError) { throw e }
        catch (e: Exception) { throw IOException("sin conexión", e) }
        finally { c.disconnect() }
    }

    /** Cuántas fotos/vídeos hay en la nube de este usuario. */
    fun resumenEnNube(): Long {
        val c = abrir("/api/v1/resumen", "GET")
        try {
            val j = JSONObject(leer(c))
            if (c.responseCode == 200) return j.optLong("en_nube", 0)
            throw ApiError(j.optString("error", "error"))
        } catch (e: ApiError) { throw e }
        catch (e: Exception) { throw IOException("sin conexión", e) }
        finally { c.disconnect() }
    }

    /**
     * Petición de la COPIA (subidas): manda el cuerpo, lee la respuesta y la clasifica.
     *  - código aceptado → devuelve lo que saque «usar» del JSON;
     *  - el servidor RECHAZA (4xx salvo 408/429) → ApiError con su código, para que la copia
     *    decida (saltar la foto, pedir que vuelva a entrar, avisar de que no hay espacio…);
     *  - lo pasajero (red, 5xx, 408, 429, respuesta ilegible) → IOException: se reintenta luego.
     */
    private fun <T> pedir(
        c: HttpURLConnection, cuerpo: ByteArray?, largo: Int = cuerpo?.size ?: 0,
        aceptados: Set<Int> = setOf(200), usar: (Int, JSONObject) -> T
    ): T {
        try {
            if (cuerpo != null) c.outputStream.use { it.write(cuerpo, 0, largo) }
            val codigo = c.responseCode
            val txt = leer(c)
            if (codigo !in aceptados) {
                if (clasificarFallo(codigo) == ClaseFallo.REINTENTAR) throw IOException("respuesta $codigo")
                val motivo = try { JSONObject(txt).optString("error", "") } catch (e: Exception) { "" }
                throw ApiError(motivo.ifBlank { "respuesta $codigo" }, codigo)
            }
            return usar(codigo, JSONObject(txt))
        } catch (e: ApiError) { throw e }
        catch (e: IOException) { throw e }
        catch (e: Exception) { throw IOException("sin conexión", e) }
        finally { c.disconnect() }
    }

    private fun json(c: HttpURLConnection) {
        c.doOutput = true
        c.setRequestProperty("Content-Type", "application/json")
    }

    /**
     * Hashes (sha256) de las fotos que el usuario ha BORRADO en la web (están en la papelera de la
     * nube). La app las coteja con el carrete para limpiar del teléfono la copia local de lo que ya
     * está a salvo en la nube. La nube CONSERVA la foto (sigue en la papelera). Solo salen las que
     * siguen en la nube: lo purgado de verdad no aparece, así que nunca se propone quitar del móvil
     * algo que ya no esté guardado arriba.
     */
    fun borradasEnWeb(): Set<String> {
        val c = abrir("/api/v1/borradas", "GET")
        return pedir(c, null) { _, j ->
            val out = HashSet<String>()
            val arr = j.optJSONArray("borradas") ?: JSONArray()
            for (i in 0 until arr.length()) {
                val h = arr.optJSONObject(i)?.optString("hash", "").orEmpty().trim()
                if (h.isNotBlank()) out.add(h)
            }
            out
        }
    }

    /** De una lista de hashes, cuáles ya están en la nube. */
    override fun tiene(hashes: List<String>): Set<String> {
        val c = abrir("/api/v1/tiene", "POST")
        json(c)
        val arr = JSONArray(); hashes.forEach { arr.put(it) }
        return pedir(c, JSONObject().put("hashes", arr).toString().toByteArray()) { _, j ->
            val out = HashSet<String>()
            val t = j.optJSONArray("tiene") ?: JSONArray()
            for (i in 0 until t.length()) out.add(t.getString(i))
            out
        }
    }

    override fun subidaIniciar(hash: String, nombre: String, tamano: Long, tomadaMs: Long, origen: String): IniSubida {
        val c = abrir("/api/v1/subida/iniciar", "POST")
        json(c)
        val cuerpo = JSONObject().put("hash", hash).put("nombre", nombre)
            .put("tamano", tamano).put("tomada_ms", tomadaMs).put("origen", origen)
        return pedir(c, cuerpo.toString().toByteArray()) { _, j ->
            IniSubida(j.optString("estado", "continuar"), j.optString("subida_id", ""), j.optLong("recibido", 0))
        }
    }

    /** Sube un trozo en «offset». Devuelve los bytes recibidos por el servidor tras el envío.
     *  Si el servidor responde 409 (offset no coincide), devuelve su «recibido» para reanudar. */
    fun subidaTrozo(id: String, offset: Long, datos: ByteArray, largo: Int): Long {
        val c = abrir("/api/v1/subida/$id?offset=$offset", "PUT")
        c.doOutput = true
        c.setFixedLengthStreamingMode(largo)
        c.setRequestProperty("Content-Type", "application/octet-stream")
        // Tanto 200 como 409 traen «recibido» para que el móvil sepa por dónde va.
        return pedir(c, datos, largo, setOf(200, 409)) { _, j -> j.optLong("recibido", offset) }
    }

    /** Pregunta cuántos bytes tiene ya el servidor de esta subida. */
    override fun subidaRecibido(id: String): Long {
        val c = abrir("/api/v1/subida/$id", "GET")
        return pedir(c, null) { _, j -> j.optLong("recibido", 0) }
    }

    /** Cierra la subida: verifica y guarda. Devuelve el estado ("guardada"/"duplicada"). */
    override fun subidaCompletar(id: String): String {
        val c = abrir("/api/v1/subida/$id/completar", "POST")
        json(c)
        return pedir(c, "{}".toByteArray()) { _, j -> j.optString("estado", "guardada") }
    }

    /** Revoca el token de este móvil en el servidor (al cerrar sesión). */
    fun salir() {
        val c = abrir("/api/v1/salir", "POST")
        c.doOutput = true
        try { c.outputStream.use { it.write("{}".toByteArray()) }; leer(c) }
        catch (e: Exception) { /* da igual: localmente ya se borra el token */ }
        finally { c.disconnect() }
    }
}
