// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

/**
 * Pequeñas reglas sin Android dentro (se prueban en la JVM):
 *  - de qué CUENTA es el registro local de «fotos ya copiadas», y
 *  - cómo se enseña el nombre de una carpeta del móvil.
 */
object Cuenta {
    /**
     * Identifica una cuenta de una nube: «usuario|servidor». El registro local de lo ya copiado
     * solo vale para ESA cuenta: si en el móvil se entra con otra persona (o en otra nube), lo
     * copiado a la anterior NO está en la nueva y hay que volver a comprobarlo todo. Sin esto, al
     * cambiar de cuenta la app decía «Todo a salvo» y las fotos de antes nunca llegaban a la nueva.
     */
    fun clave(usuario: String, servidor: String): String =
        usuario.trim().lowercase() + "|" + servidor.trim().trimEnd('/').lowercase()

    /** Nombre en español para enseñar una carpeta del móvil (lo que se copia no cambia). */
    fun nombreCarpeta(bruto: String?, ruta: String? = null): String {
        val n = (bruto ?: "").trim()
        val l = n.lowercase()
        val whatsapp = ruta.orEmpty().lowercase().contains("whatsapp")
        return when {
            // WhatsApp guarda lo que envías en una subcarpeta «Sent» de cada tipo.
            whatsapp && l == "sent" -> "WhatsApp (enviados)"
            whatsapp && l.endsWith(" images") -> "WhatsApp (fotos)"
            whatsapp && l.endsWith(" video") -> "WhatsApp (vídeos)"
            n.isEmpty() || n.all { it.isDigit() || it == '-' } -> "Otras fotos"
            l == "camera" || l == "camara" || l == "cámara" || l == "dcim" -> "Cámara"
            l == "whatsapp images" -> "WhatsApp (fotos)"
            l == "whatsapp video" -> "WhatsApp (vídeos)"
            l.startsWith("screenshot") -> "Capturas de pantalla"
            l == "download" || l == "downloads" -> "Descargas"
            l == "pictures" -> "Imágenes"
            l == "movies" -> "Vídeos"
            else -> n
        }
    }
}
