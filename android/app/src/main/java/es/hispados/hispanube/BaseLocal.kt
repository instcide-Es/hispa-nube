// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.content.ContentValues
import android.content.Context
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteOpenHelper

/**
 * Base de datos local del móvil: recuerda qué fotos ya se han copiado (por su id de MediaStore y
 * su fecha de modificación) y guarda el hash calculado para no recalcularlo cada vez. Así, aunque
 * se reinstale la app, lo ya subido no se vuelve a subir (y, si se reinstala y se pierde esta
 * base, el servidor igualmente rechaza los duplicados por su hash).
 *
 * También recuerda las que NO se pudieron copiar (estado «fallida»): no se reintentan en cada
 * pasada para que una sola foto rechazada no frene a las demás. Se vuelven a probar si el fichero
 * cambia, al cabo de una semana o cuando la persona pulsa «Copiar ahora».
 */
class BaseLocal(ctx: Context) : SQLiteOpenHelper(ctx, "hispa_local.db", null, 3), RegistroCopia {

    override fun onCreate(db: SQLiteDatabase) {
        db.execSQL(
            """CREATE TABLE medios(
                 media_id  INTEGER PRIMARY KEY,
                 fecha_mod INTEGER NOT NULL,
                 hash      TEXT,
                 estado    TEXT NOT NULL DEFAULT 'pendiente',
                 fallos    INTEGER NOT NULL DEFAULT 0,
                 fallo_ms  INTEGER NOT NULL DEFAULT 0
               )"""
        )
        crearPospuestos(db)
    }

    override fun onUpgrade(db: SQLiteDatabase, oldV: Int, newV: Int) {
        if (oldV < 2) {
            db.execSQL("ALTER TABLE medios ADD COLUMN fallos INTEGER NOT NULL DEFAULT 0")
            db.execSQL("ALTER TABLE medios ADD COLUMN fallo_ms INTEGER NOT NULL DEFAULT 0")
        }
        if (oldV < 3) {
            crearPospuestos(db)
        }
    }

    /** Fotos para las que el usuario dijo «ahora no» al diálogo de borrado del sistema: no se le
     *  vuelve a preguntar por ellas hasta que pase un tiempo (no insistir en bucle agresivo). */
    private fun crearPospuestos(db: SQLiteDatabase) {
        db.execSQL(
            """CREATE TABLE IF NOT EXISTS borrados_pospuestos(
                 media_id INTEGER PRIMARY KEY,
                 ts       INTEGER NOT NULL
               )"""
        )
    }

    override fun situacion(e: Elemento): Situacion {
        readableDatabase.rawQuery(
            "SELECT fecha_mod, estado, fallo_ms FROM medios WHERE media_id = ?", arrayOf(e.id.toString())
        ).use { c ->
            if (!c.moveToFirst()) return Situacion.PENDIENTE
            if (c.getLong(0) != e.fechaModMs) return Situacion.PENDIENTE // el fichero cambió
            return when (c.getString(1)) {
                "copiada" -> Situacion.COPIADA
                "fallida" ->
                    if (System.currentTimeMillis() - c.getLong(2) < REINTENTO_FALLIDA_MS) Situacion.FALLIDA
                    else Situacion.PENDIENTE // ha pasado una semana: se le da otra oportunidad
                else -> Situacion.PENDIENTE
            }
        }
    }

    /** Hash ya calculado para (id, fecha), o null si hay que calcularlo. */
    override fun hashGuardado(e: Elemento): String? {
        readableDatabase.rawQuery(
            "SELECT fecha_mod, hash FROM medios WHERE media_id = ?", arrayOf(e.id.toString())
        ).use { c ->
            if (!c.moveToFirst()) return null
            if (c.getLong(0) != e.fechaModMs) return null
            return c.getString(1)
        }
    }

    override fun guardarHash(e: Elemento, hash: String) {
        val v = ContentValues().apply {
            put("media_id", e.id); put("fecha_mod", e.fechaModMs); put("hash", hash); put("estado", "pendiente")
        }
        writableDatabase.insertWithOnConflict("medios", null, v, SQLiteDatabase.CONFLICT_REPLACE)
    }

    override fun marcarCopiada(e: Elemento, hash: String) {
        val v = ContentValues().apply {
            put("media_id", e.id); put("fecha_mod", e.fechaModMs); put("hash", hash); put("estado", "copiada")
        }
        writableDatabase.insertWithOnConflict("medios", null, v, SQLiteDatabase.CONFLICT_REPLACE)
    }

    override fun anotarFallo(e: Elemento, hash: String?, definitivo: Boolean): Boolean {
        val db = writableDatabase
        var fallos = 0
        db.rawQuery(
            "SELECT fecha_mod, fallos FROM medios WHERE media_id = ?", arrayOf(e.id.toString())
        ).use { c ->
            if (c.moveToFirst() && c.getLong(0) == e.fechaModMs) fallos = c.getInt(1)
        }
        fallos++
        val fallida = definitivo || fallos >= MAX_FALLOS
        val v = ContentValues().apply {
            put("media_id", e.id); put("fecha_mod", e.fechaModMs); put("hash", hash)
            put("estado", if (fallida) "fallida" else "pendiente")
            put("fallos", fallos); put("fallo_ms", System.currentTimeMillis())
        }
        db.insertWithOnConflict("medios", null, v, SQLiteDatabase.CONFLICT_REPLACE)
        return fallida
    }

    /** «Copiar ahora»: la persona lo pide, así que se vuelven a probar las que no se pudieron. */
    fun olvidarFallos() {
        writableDatabase.execSQL(
            "UPDATE medios SET estado = 'pendiente', fallos = 0, fallo_ms = 0 WHERE estado = 'fallida' OR fallos > 0"
        )
    }

    /**
     * Se ha entrado con OTRA cuenta (u otra nube): lo «ya copiado» era de la anterior, así que
     * todo vuelve a estar por comprobar. Los hash calculados se conservan (son del fichero, no de
     * la cuenta), de modo que la nube nueva contesta enseguida cuáles tiene ya y solo se sube lo
     * que le falte.
     */
    fun olvidarCopiadas() {
        writableDatabase.execSQL("UPDATE medios SET estado = 'pendiente', fallos = 0, fallo_ms = 0")
        // Lo pospuesto era del registro anterior: con otra cuenta/nube no vale.
        writableDatabase.execSQL("DELETE FROM borrados_pospuestos")
    }

    // --- Sincronizar borrados -----------------------------------------------------------------

    /** Una fila del registro local, para el cotejo de borrados. */
    data class FilaRegistro(val fechaMod: Long, val hash: String?, val copiada: Boolean)

    /**
     * El registro local por id de MediaStore: fecha de modificación, hash calculado y si está
     * COPIADA (confirmada en la nube). Lo usa el cotejo de borrados para casar el carrete con la
     * papelera de la web. Se lee entero de una vez (una consulta), como el resto de la app. La
     * fecha permite descartar un registro OBSOLETO (si el fichero del móvil cambió, su hash viejo
     * ya no corresponde a lo que hay ahora y no debe usarse para borrar).
     */
    fun registroPorId(): Map<Long, FilaRegistro> {
        val out = HashMap<Long, FilaRegistro>()
        readableDatabase.rawQuery("SELECT media_id, fecha_mod, hash, estado FROM medios", null).use { c ->
            while (c.moveToNext()) {
                out[c.getLong(0)] = FilaRegistro(c.getLong(1), c.getString(2), c.getString(3) == "copiada")
            }
        }
        return out
    }

    /** Ids cuya pregunta de borrado se pospuso hace MENOS de POSPONER_MS (no volver a preguntar). */
    fun pospuestasVigentes(): Set<Long> {
        val limite = System.currentTimeMillis() - POSPONER_MS
        val out = HashSet<Long>()
        readableDatabase.rawQuery(
            "SELECT media_id FROM borrados_pospuestos WHERE ts >= ?", arrayOf(limite.toString())
        ).use { c -> while (c.moveToNext()) out.add(c.getLong(0)) }
        return out
    }

    /** El usuario dijo «ahora no» al diálogo del sistema: se posponen estas fotos un tiempo. */
    fun posponerBorrados(ids: Collection<Long>) {
        if (ids.isEmpty()) return
        val db = writableDatabase
        val ahora = System.currentTimeMillis()
        db.beginTransaction()
        try {
            for (id in ids) {
                val v = ContentValues().apply { put("media_id", id); put("ts", ahora) }
                db.insertWithOnConflict("borrados_pospuestos", null, v, SQLiteDatabase.CONFLICT_REPLACE)
            }
            db.setTransactionSuccessful()
        } finally {
            db.endTransaction()
        }
    }

    /** Se han quitado del teléfono: se olvida su registro local (y cualquier posposición suya). */
    fun trasBorrarDelTelefono(ids: Collection<Long>) {
        if (ids.isEmpty()) return
        val db = writableDatabase
        db.beginTransaction()
        try {
            for (id in ids) {
                db.delete("medios", "media_id = ?", arrayOf(id.toString()))
                db.delete("borrados_pospuestos", "media_id = ?", arrayOf(id.toString()))
            }
            db.setTransactionSuccessful()
        } finally {
            db.endTransaction()
        }
    }

    companion object {
        /** Fallos seguidos (no definitivos) de una misma foto antes de dejarla como «no se pudo». */
        const val MAX_FALLOS = 3
        /** Cada cuánto se vuelve a probar sola una que no se pudo. */
        const val REINTENTO_FALLIDA_MS = 7L * 24 * 60 * 60 * 1000
        /** Cuánto se respeta un «ahora no» antes de volver a proponer ese borrado. */
        const val POSPONER_MS = 7L * 24 * 60 * 60 * 1000
    }
}
