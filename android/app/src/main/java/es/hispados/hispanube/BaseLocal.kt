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
class BaseLocal(ctx: Context) : SQLiteOpenHelper(ctx, "hispa_local.db", null, 2), RegistroCopia {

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
    }

    override fun onUpgrade(db: SQLiteDatabase, oldV: Int, newV: Int) {
        if (oldV < 2) {
            db.execSQL("ALTER TABLE medios ADD COLUMN fallos INTEGER NOT NULL DEFAULT 0")
            db.execSQL("ALTER TABLE medios ADD COLUMN fallo_ms INTEGER NOT NULL DEFAULT 0")
        }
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
    }

    companion object {
        /** Fallos seguidos (no definitivos) de una misma foto antes de dejarla como «no se pudo». */
        const val MAX_FALLOS = 3
        /** Cada cuánto se vuelve a probar sola una que no se pudo. */
        const val REINTENTO_FALLIDA_MS = 7L * 24 * 60 * 60 * 1000
    }
}
