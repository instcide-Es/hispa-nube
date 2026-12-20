// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.content.Context
import android.net.Uri
import android.os.Build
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
    val esVideo: Boolean,
    /** Carpeta del medio (ruta relativa en Android 10+, completa en los anteriores). */
    val ruta: String = ""
)

/** Lee el carrete usando MediaStore (fotos y vídeos). */
object Medios {

    /**
     * La selección de carpetas que vale (vacía = todas). La primera vez tras actualizar desde una
     * versión en la que «por defecto» era solo la Cámara, pone al día lo guardado (ver
     * Carpetas.seleccionAlActualizar). Necesita ver el carrete; si aún no hay permiso, no decide
     * nada y lo vuelve a mirar la próxima vez.
     */
    @Synchronized
    fun seleccion(ctx: Context): Set<String> {
        val sel = Ajustes.buckets
        if (Ajustes.carpetasAlDia) return sel
        if (sel.isEmpty()) { Ajustes.carpetasAlDia = true; return sel }
        val existentes = try { carpetas(ctx) } catch (e: Exception) { emptyList() }
        if (existentes.isEmpty()) return sel
        val nueva = Carpetas.seleccionAlActualizar(sel, existentes)
        if (nueva != sel) Ajustes.buckets = nueva
        Ajustes.carpetasAlDia = true
        return nueva
    }

    /** Lista los medios de las carpetas seleccionadas (vacío = todas las carpetas). */
    fun listar(ctx: Context, bucketsSel: Set<String>): List<Medio> {
        val out = ArrayList<Medio>()
        out += consultar(ctx, false, bucketsSel)   // imágenes
        out += consultar(ctx, true, bucketsSel)     // vídeos
        out.sortByDescending { it.fechaModMs }       // lo más nuevo primero
        return out
    }

    /** Columna con la carpeta del medio: relativa desde Android 10; antes, la ruta del fichero. */
    private val columnaRuta: String
        get() = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) MediaStore.MediaColumns.RELATIVE_PATH
        else MediaStore.MediaColumns.DATA

    /** La carpeta de un medio a partir de lo que trae columnaRuta. */
    private fun carpetaDe(valor: String?): String {
        val v = valor.orEmpty()
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) v else v.substringBeforeLast('/', "")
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
            MediaStore.MediaColumns.BUCKET_DISPLAY_NAME,
            columnaRuta
        )
        val out = ArrayList<Medio>()
        ctx.contentResolver.query(col, proj, null, null, null)?.use { c ->
            val iId = c.getColumnIndexOrThrow(MediaStore.MediaColumns._ID)
            val iN = c.getColumnIndexOrThrow(MediaStore.MediaColumns.DISPLAY_NAME)
            val iF = c.getColumnIndexOrThrow(MediaStore.MediaColumns.DATE_MODIFIED)
            val iS = c.getColumnIndexOrThrow(MediaStore.MediaColumns.SIZE)
            val iB = c.getColumnIndexOrThrow(MediaStore.MediaColumns.BUCKET_ID)
            val iBN = c.getColumnIndexOrThrow(MediaStore.MediaColumns.BUCKET_DISPLAY_NAME)
            val iR = c.getColumnIndex(columnaRuta)
            while (c.moveToNext()) {
                val bucketId = c.getString(iB) ?: continue
                val bucketNom = c.getString(iBN) ?: ""
                val ruta = if (iR >= 0) carpetaDe(c.getString(iR)) else ""
                // Filtro de carpetas: si hay selección, solo esas; si no, TODAS (menos miniaturas
                // y carpetas ocultas, que no son fotos de nadie).
                if (!Carpetas.seCopia(bucketId, bucketNom, ruta, bucketsSel)) continue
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
                        esVideo = video,
                        ruta = ruta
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
                MediaStore.MediaColumns.BUCKET_DISPLAY_NAME,
                columnaRuta
            )
            ctx.contentResolver.query(col, proj, null, null, null)?.use { c ->
                val iB = c.getColumnIndexOrThrow(MediaStore.MediaColumns.BUCKET_ID)
                val iBN = c.getColumnIndexOrThrow(MediaStore.MediaColumns.BUCKET_DISPLAY_NAME)
                val iR = c.getColumnIndex(columnaRuta)
                while (c.moveToNext()) {
                    val id = c.getString(iB) ?: continue
                    val nom = c.getString(iBN) ?: id
                    val ruta = if (iR >= 0) carpetaDe(c.getString(iR)) else ""
                    if (Carpetas.esBasura(nom, ruta)) continue
                    val prev = mapa[id]
                    mapa[id] = Carpeta(id, nom, (prev?.cuenta ?: 0) + 1, ruta)
                }
            }
        }
        return mapa.values.sortedByDescending { it.cuenta }
    }
}
