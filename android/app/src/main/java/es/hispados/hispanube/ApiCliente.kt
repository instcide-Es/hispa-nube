// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL

/** Error de lógica de la API (p. ej. contraseña incorrecta). No es un corte de red. */
class ApiError(mensaje: String) : Exception(mensaje)

/** Resultado de iniciar una subida. */
data class IniSubida(val estado: String, val subidaId: String, val recibido: Long)

/**
 * Cliente de la API de Hispa Nube para la app. Habla HTTP/JSON sobre HTTPS con la URL que el
 * usuario configura. Las operaciones que cambian red lanzan IOException (para que WorkManager
 * reintente); los errores de lógica lanzan ApiError.
 */
class ApiCliente(baseUrl: String, private val token: String?) {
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

    /** Entra con usuario+contraseña y devuelve (token, nombreUsuario). */
    fun acceder(usuario: String, contrasena: String, dispositivo: String): Pair<String, String> {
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
                return Pair(tok, j.optString("usuario", usuario))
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

    /** Canjea el código de un QR de «Conectar un móvil» por el token de app. Devuelve (token, nombre). */
    fun emparejar(codigo: String, dispositivo: String): Pair<String, String> {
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
                return Pair(tok, j.optString("usuario", ""))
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

    /** De una lista de hashes, cuáles ya están en la nube. */
    fun tiene(hashes: List<String>): Set<String> {
        val c = abrir("/api/v1/tiene", "POST")
        c.doOutput = true
        c.setRequestProperty("Content-Type", "application/json")
        try {
            val arr = JSONArray(); hashes.forEach { arr.put(it) }
            c.outputStream.use { it.write(JSONObject().put("hashes", arr).toString().toByteArray()) }
            val j = JSONObject(leer(c))
            if (c.responseCode != 200) throw IOException("respuesta " + c.responseCode)
            val out = HashSet<String>()
            val t = j.optJSONArray("tiene") ?: JSONArray()
            for (i in 0 until t.length()) out.add(t.getString(i))
            return out
        } catch (e: Exception) { throw IOException("sin conexión", e) }
        finally { c.disconnect() }
    }

    fun subidaIniciar(hash: String, nombre: String, tamano: Long, tomadaMs: Long): IniSubida {
        val c = abrir("/api/v1/subida/iniciar", "POST")
        c.doOutput = true
        c.setRequestProperty("Content-Type", "application/json")
        try {
            val cuerpo = JSONObject().put("hash", hash).put("nombre", nombre)
                .put("tamano", tamano).put("tomada_ms", tomadaMs)
            c.outputStream.use { it.write(cuerpo.toString().toByteArray()) }
            val j = JSONObject(leer(c))
            when (c.responseCode) {
                200 -> return IniSubida(j.optString("estado", "continuar"),
                    j.optString("subida_id", ""), j.optLong("recibido", 0))
                413 -> throw ApiError(j.optString("error", "sin espacio"))
                else -> throw IOException("respuesta " + c.responseCode)
            }
        } catch (e: ApiError) { throw e }
        catch (e: Exception) { throw IOException("sin conexión", e) }
        finally { c.disconnect() }
    }

    /** Sube un trozo en «offset». Devuelve los bytes recibidos por el servidor tras el envío.
     *  Si el servidor responde 409 (offset no coincide), devuelve su «recibido» para reanudar. */
    fun subidaTrozo(id: String, offset: Long, datos: ByteArray, largo: Int): Long {
        val c = abrir("/api/v1/subida/$id?offset=$offset", "PUT")
        c.doOutput = true
        c.setFixedLengthStreamingMode(largo)
        c.setRequestProperty("Content-Type", "application/octet-stream")
        try {
            c.outputStream.use { it.write(datos, 0, largo) }
            val j = JSONObject(leer(c))
            // Tanto 200 como 409 traen «recibido» para que el móvil sepa por dónde va.
            if (c.responseCode == 200 || c.responseCode == 409) return j.optLong("recibido", offset)
            throw IOException("respuesta " + c.responseCode)
        } catch (e: Exception) { throw IOException("sin conexión", e) }
        finally { c.disconnect() }
    }

    /** Pregunta cuántos bytes tiene ya el servidor de esta subida. */
    fun subidaRecibido(id: String): Long {
        val c = abrir("/api/v1/subida/$id", "GET")
        try {
            val j = JSONObject(leer(c))
            if (c.responseCode == 200) return j.optLong("recibido", 0)
            throw IOException("respuesta " + c.responseCode)
        } catch (e: Exception) { throw IOException("sin conexión", e) }
        finally { c.disconnect() }
    }

    /** Cierra la subida: verifica y guarda. Devuelve el estado ("guardada"/"duplicada"). */
    fun subidaCompletar(id: String): String {
        val c = abrir("/api/v1/subida/$id/completar", "POST")
        c.doOutput = true
        c.setRequestProperty("Content-Type", "application/json")
        try {
            c.outputStream.use { it.write("{}".toByteArray()) }
            val j = JSONObject(leer(c))
            if (c.responseCode == 200) return j.optString("estado", "guardada")
            throw IOException("respuesta " + c.responseCode)
        } catch (e: Exception) { throw IOException("sin conexión", e) }
        finally { c.disconnect() }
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
