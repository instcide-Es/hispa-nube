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
 */
class BaseLocal(ctx: Context) : SQLiteOpenHelper(ctx, "hispa_local.db", null, 1) {

    override fun onCreate(db: SQLiteDatabase) {
        db.execSQL(
            """CREATE TABLE medios(
                 media_id  INTEGER PRIMARY KEY,
                 fecha_mod INTEGER NOT NULL,
                 hash      TEXT,
                 estado    TEXT NOT NULL DEFAULT 'pendiente'
               )"""
        )
    }

    override fun onUpgrade(db: SQLiteDatabase, oldV: Int, newV: Int) {}

    /** ¿Hay que (re)subir este medio? Sí si no está o cambió su fecha o no está «copiada». */
    fun necesitaSubir(id: Long, fechaMod: Long): Boolean {
        readableDatabase.rawQuery(
            "SELECT fecha_mod, estado FROM medios WHERE media_id = ?", arrayOf(id.toString())
        ).use { c ->
            if (!c.moveToFirst()) return true
            val fm = c.getLong(0); val est = c.getString(1)
            return fm != fechaMod || est != "copiada"
        }
    }

    /** Hash ya calculado para (id, fecha), o null si hay que calcularlo. */
    fun hashGuardado(id: Long, fechaMod: Long): String? {
        readableDatabase.rawQuery(
            "SELECT fecha_mod, hash FROM medios WHERE media_id = ?", arrayOf(id.toString())
        ).use { c ->
            if (!c.moveToFirst()) return null
            if (c.getLong(0) != fechaMod) return null
            return c.getString(1)
        }
    }

    fun guardarHash(id: Long, fechaMod: Long, hash: String) {
        val v = ContentValues().apply {
            put("media_id", id); put("fecha_mod", fechaMod); put("hash", hash); put("estado", "pendiente")
        }
        writableDatabase.insertWithOnConflict("medios", null, v, SQLiteDatabase.CONFLICT_REPLACE)
    }

    fun marcarCopiada(id: Long, fechaMod: Long, hash: String) {
        val v = ContentValues().apply {
            put("media_id", id); put("fecha_mod", fechaMod); put("hash", hash); put("estado", "copiada")
        }
        writableDatabase.insertWithOnConflict("medios", null, v, SQLiteDatabase.CONFLICT_REPLACE)
    }
}
