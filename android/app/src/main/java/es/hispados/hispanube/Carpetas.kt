// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

/** Una carpeta (álbum) del móvil. */
data class Carpeta(val id: String, val nombre: String, val cuenta: Int, val ruta: String = "")

/**
 * Qué carpetas del carrete se copian. Sin Android dentro, para probarlo en la JVM.
 *
 * La regla: si la persona NO ha elegido carpetas (selección vacía) se copian TODAS las carpetas de
 * fotos y vídeos del móvil (Cámara, WhatsApp, Capturas, Descargas…), también las que aparezcan
 * más adelante. Antes «vacío» quería decir «solo la Cámara», y las fotos recibidas por WhatsApp no
 * llegaban nunca a la nube salvo que alguien marcara la carpeta a mano. Si la persona SÍ ha
 * elegido, se copian solo las que eligió.
 */
object Carpetas {

    /**
     * Carpetas que no son fotos de nadie: las ocultas (empiezan por punto: .thumbnails,
     * .Statuses, .trashed…) y las de miniaturas o caché. No se copian ni se enseñan para elegir.
     * «ruta» es la carpeta del medio (relativa o completa); puede venir vacía.
     */
    fun esBasura(nombre: String?, ruta: String?): Boolean {
        val tramos = (ruta.orEmpty().replace('\\', '/').split('/') + nombre.orEmpty())
            .map { it.trim() }.filter { it.isNotEmpty() }
        return tramos.any {
            it.startsWith(".") || it.equals("thumbnails", true) || it.equals("cache", true)
        }
    }

    /** ¿Se copia un medio de esta carpeta? Selección vacía = todas las carpetas. */
    fun seCopia(bucketId: String, nombre: String?, ruta: String?, seleccion: Set<String>): Boolean =
        !esBasura(nombre, ruta) && (seleccion.isEmpty() || seleccion.contains(bucketId))

    /**
     * La procedencia que se manda a la nube con cada foto. Mejor la RUTA de la carpeta que solo su
     * nombre: «…/com.whatsapp/WhatsApp/Media/WhatsApp Images/Sent» se llama «Sent», y solo por la
     * ruta sabe el servidor que es de WhatsApp. Si no hay ruta, el nombre de la carpeta; y si el
     * nombre no dice nada (vacío o un número interno), se manda vacío.
     */
    fun origen(nombre: String?, ruta: String?): String {
        val r = ruta.orEmpty().replace('\\', '/').trim().trim('/').trim()
        if (r.isNotEmpty()) return r
        val n = nombre.orEmpty().trim()
        return if (n.all { it.isDigit() || it == '-' }) "" else n
    }

    fun esCamara(nombre: String?): Boolean {
        val l = nombre.orEmpty().trim().lowercase()
        return l == "camera" || l == "cámara" || l == "camara"
    }

    /**
     * Al actualizar desde una versión en la que «por defecto» era solo la Cámara. Aquella pantalla
     * traía la Cámara marcada y «Guardar ajustes» la dejaba apuntada aunque solo se hubiera
     * cambiado otra cosa: una selección de «solo la Cámara» de entonces es el valor de fábrica
     * viejo, no una elección, y pasa a «todas». También si lo guardado son todas las carpetas que
     * hay: eso es «todas» (así entran las que aparezcan después). Cualquier otra selección es una
     * elección de verdad y se respeta tal cual.
     */
    fun seleccionAlActualizar(guardada: Set<String>, existentes: List<Carpeta>): Set<String> {
        if (guardada.isEmpty() || existentes.isEmpty()) return guardada
        val elegidas = existentes.filter { guardada.contains(it.id) }
        if (elegidas.isEmpty()) return guardada
        val soloCamara = elegidas.all { esCamara(it.nombre) }
        val todas = elegidas.size == existentes.size
        return if (soloCamara || todas) emptySet() else guardada
    }

    /**
     * Lo que se guarda al pulsar «Guardar» en Ajustes. «Todas» se guarda como selección vacía.
     * Devuelve null si no hay nada marcado (no se puede guardar «ninguna»: para no copiar nada
     * está el botón de desactivar la copia).
     */
    fun seleccionAGuardar(todas: Boolean, marcadas: Set<String>): Set<String>? = when {
        todas -> emptySet()
        marcadas.isEmpty() -> null
        else -> marcadas
    }
}
