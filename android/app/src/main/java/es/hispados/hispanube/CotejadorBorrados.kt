// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

/**
 * La lógica de SINCRONIZAR BORRADOS, sin nada de Android, para poder probarla sola.
 *
 * Decide qué fotos del teléfono se pueden limpiar: las que el usuario BORRÓ en la web (su hash
 * está en la papelera de la nube) Y que están CONFIRMADAS como guardadas en la nube (copiadas en
 * el registro local) Y que no se han pospuesto (el usuario dijo «ahora no» hace poco). Nunca borra
 * del teléfono nada que no esté a salvo arriba, y nunca toca lo que el usuario NO haya borrado.
 *
 * Doble salvaguarda sobre «a salvo en la nube»:
 *  - que el hash esté en «borradas» ya implica que la nube SIGUE teniendo la foto (en la papelera;
 *    lo purgado de verdad no viene en esa lista), y
 *  - además se exige que el registro local la tenga como COPIADA (la app confirmó la subida).
 */
object CotejadorBorrados {

    /** Una foto del carrete vista por el cotejo: su id de MediaStore, su hash (si se ha calculado)
     *  y si está confirmada como copiada en la nube. */
    data class Local(val id: Long, val hash: String?, val copiada: Boolean)

    /**
     * De las fotos locales, cuáles se pueden quitar del teléfono: copiadas, con hash conocido que
     * esté en «borradasEnWeb», y que no estén en «pospuestas». Devuelve sus ids de MediaStore.
     */
    fun aQuitar(locales: List<Local>, borradasEnWeb: Set<String>, pospuestas: Set<Long>): List<Long> {
        if (borradasEnWeb.isEmpty()) return emptyList()
        return locales
            .filter { it.copiada && it.hash != null && borradasEnWeb.contains(it.hash) && !pospuestas.contains(it.id) }
            .map { it.id }
    }
}
