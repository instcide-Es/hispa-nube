// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

import android.app.Activity
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings

/**
 * Abre las pantallas de ajustes que hacen falta para que el móvil no pare la copia (la parte con
 * Android de Fabricante). Nunca fuerza nada: abre la pantalla y la persona decide. Si una
 * pantalla no existe en ese modelo, se prueba la siguiente y, al final, la ficha de la app en
 * los Ajustes de Android, que existe siempre.
 */
object GuiaAjustes {

    /** Solo en compilaciones de depuración: marca fingida para probar la guía en un emulador. */
    @Volatile var marcaFingida: Marca? = null

    fun marca(): Marca = marcaFingida ?: Fabricante.detectar(Build.MANUFACTURER, Build.BRAND)

    /** ¿Está la app libre del ahorro de batería de Android? (esto sí lo dice el sistema) */
    fun bateriaExenta(ctx: Context): Boolean = try {
        (ctx.getSystemService(Context.POWER_SERVICE) as PowerManager).isIgnoringBatteryOptimizations(ctx.packageName)
    } catch (t: Throwable) {
        false
    }

    private fun lanzar(act: Activity, i: Intent): Boolean = try {
        act.startActivity(i)
        true
    } catch (t: Throwable) {
        false // no existe en este móvil o no se deja abrir desde fuera
    }

    /** La ficha de la app en los Ajustes de Android (el repliegue que existe siempre). */
    fun fichaApp(act: Activity): Boolean =
        lanzar(act, Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:" + act.packageName)))

    /**
     * Pide a Android que saque a la app del ahorro de batería: sale su diálogo «¿Permitir que la
     * app se ejecute siempre en segundo plano?». Si ese diálogo no existe, la lista de
     * aplicaciones sin optimizar; y si tampoco, la ficha de la app.
     */
    fun pedirExencionBateria(act: Activity): Boolean =
        lanzar(act, Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:" + act.packageName))) ||
            lanzar(act, Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS)) ||
            fichaApp(act)

    /**
     * Abre la pantalla del fabricante para ese paso. Devuelve true si se abrió la pantalla
     * directa; false si hubo que replegarse a la ficha de la app (entonces hay que explicar a la
     * persona qué buscar allí).
     */
    fun abrirPaso(act: Activity, paso: PasoGuia): Boolean {
        for (p in paso.pantallas) {
            val i = Intent().setComponent(ComponentName(p.paquete, p.actividad))
                // La pantalla de ahorro de batería de MIUI necesita saber de qué app se trata.
                .putExtra("package_name", act.packageName)
                .putExtra("package_label", act.getString(R.string.app_nombre))
            if (lanzar(act, i)) return true
        }
        fichaApp(act)
        return false
    }

    /**
     * Solo MIUI: ¿tiene la app el «Inicio automático» activado? MIUI no lo publica; se le pregunta
     * por una puerta interna que puede no estar. true/false si se sabe; null si no se puede saber
     * (entonces vale lo que diga la persona).
     */
    fun autoinicioMiui(ctx: Context): Boolean? = try {
        val clase = Class.forName("android.miui.AppOpsUtils")
        val metodo = clase.getMethod("getApplicationAutoStart", Context::class.java, String::class.java)
        when (metodo.invoke(null, ctx, ctx.packageName) as? Int) {
            0 -> true
            1 -> false
            else -> null
        }
    } catch (t: Throwable) {
        null
    }
}
