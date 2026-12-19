// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.content.Context
import android.net.Uri
import android.provider.MediaStore

/** Un medio del carrete. */
data class Medio(
    val uri: Uri,
    val id: Long,
    val nombre: String,
    val fechaModMs: Long,
    val tamano: Long,
    val bucketId: String,
    val bucketNombre: String,
    val esVideo: Boolean
)

/** Una carpeta (álbum) del móvil. */
data class Carpeta(val id: String, val nombre: String, val cuenta: Int)

/** Lee el carrete usando MediaStore (fotos y vídeos). */
object Medios {

    /** Lista los medios de las carpetas seleccionadas (vacío = solo las llamadas «Camera»). */
    fun listar(ctx: Context, bucketsSel: Set<String>): List<Medio> {
        val out = ArrayList<Medio>()
        out += consultar(ctx, false, bucketsSel)   // imágenes
        out += consultar(ctx, true, bucketsSel)     // vídeos
        out.sortByDescending { it.fechaModMs }       // lo más nuevo primero
        return out
    }

    private fun consultar(ctx: Context, video: Boolean, bucketsSel: Set<String>): List<Medio> {
        val col = if (video) MediaStore.Video.Media.EXTERNAL_CONTENT_URI
        else MediaStore.Images.Media.EXTERNAL_CONTENT_URI
        val proj = arrayOf(
            MediaStore.MediaColumns._ID,
            MediaStore.MediaColumns.DISPLAY_NAME,
            MediaStore.MediaColumns.DATE_MODIFIED,
            MediaStore.MediaColumns.SIZE,
            MediaStore.MediaColumns.BUCKET_ID,
            MediaStore.MediaColumns.BUCKET_DISPLAY_NAME
        )
        val out = ArrayList<Medio>()
        ctx.contentResolver.query(col, proj, null, null, null)?.use { c ->
            val iId = c.getColumnIndexOrThrow(MediaStore.MediaColumns._ID)
            val iN = c.getColumnIndexOrThrow(MediaStore.MediaColumns.DISPLAY_NAME)
            val iF = c.getColumnIndexOrThrow(MediaStore.MediaColumns.DATE_MODIFIED)
            val iS = c.getColumnIndexOrThrow(MediaStore.MediaColumns.SIZE)
            val iB = c.getColumnIndexOrThrow(MediaStore.MediaColumns.BUCKET_ID)
            val iBN = c.getColumnIndexOrThrow(MediaStore.MediaColumns.BUCKET_DISPLAY_NAME)
            while (c.moveToNext()) {
                val bucketId = c.getString(iB) ?: continue
                val bucketNom = c.getString(iBN) ?: ""
                // Filtro de carpetas: si hay selección, solo esas; si no, solo la Cámara.
                if (bucketsSel.isNotEmpty()) {
                    if (!bucketsSel.contains(bucketId)) continue
                } else {
                    if (!bucketNom.equals("Camera", true) && !bucketNom.equals("Cámara", true)) continue
                }
                val id = c.getLong(iId)
                out.add(
                    Medio(
                        uri = Uri.withAppendedPath(col, id.toString()),
                        id = id,
                        nombre = c.getString(iN) ?: "medio-$id",
                        fechaModMs = c.getLong(iF) * 1000L,
                        tamano = c.getLong(iS),
                        bucketId = bucketId,
                        bucketNombre = bucketNom,
                        esVideo = video
                    )
                )
            }
        }
        return out
    }

    /** Lista las carpetas disponibles del carrete (para que el usuario elija cuáles copiar). */
    fun carpetas(ctx: Context): List<Carpeta> {
        val mapa = LinkedHashMap<String, Carpeta>()
        for (video in listOf(false, true)) {
            val col = if (video) MediaStore.Video.Media.EXTERNAL_CONTENT_URI
            else MediaStore.Images.Media.EXTERNAL_CONTENT_URI
            val proj = arrayOf(
                MediaStore.MediaColumns.BUCKET_ID,
                MediaStore.MediaColumns.BUCKET_DISPLAY_NAME
            )
            ctx.contentResolver.query(col, proj, null, null, null)?.use { c ->
                val iB = c.getColumnIndexOrThrow(MediaStore.MediaColumns.BUCKET_ID)
                val iBN = c.getColumnIndexOrThrow(MediaStore.MediaColumns.BUCKET_DISPLAY_NAME)
                while (c.moveToNext()) {
                    val id = c.getString(iB) ?: continue
                    val nom = c.getString(iBN) ?: id
                    val prev = mapa[id]
                    mapa[id] = Carpeta(id, nom, (prev?.cuenta ?: 0) + 1)
                }
            }
        }
        return mapa.values.sortedByDescending { it.cuenta }
    }
}
