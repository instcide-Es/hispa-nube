// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package es.hispados.hispanube

/**
 * Los fabricantes que, además del ahorro de batería de Android, tienen el suyo propio y cierran
 * las aplicaciones en segundo plano si la persona no lo permite a mano en sus ajustes.
 */
enum class Marca { XIAOMI, HUAWEI, OPPO, VIVO, ONEPLUS, SAMSUNG, OTRA }

/** Una pantalla de ajustes del fabricante: «paquete/actividad» (se prueba en orden hasta que una abra). */
data class Pantalla(val paquete: String, val actividad: String)

/** Un paso de la guía: qué hay que hacer y qué pantallas del fabricante lo tienen. */
data class PasoGuia(
    /** Nombre corto con el que se guarda si la persona ya lo hizo. */
    val clave: String,
    /** Texto del botón. */
    val boton: String,
    /** Qué hay que hacer al llegar a la pantalla. */
    val explicacion: String,
    /** Lo que se pregunta al volver, para apuntar que ya está hecho. */
    val pregunta: String,
    val pantallas: List<Pantalla>
)

/**
 * Guía de ajustes por fabricante, sin Android dentro (se prueba en la JVM). Las pantallas son las
 * que se conocen de cada marca (el mismo enfoque que dontkillmyapp.com): no todas existen en todos
 * los modelos, así que quien las abre tiene que probarlas en orden y, si ninguna abre, caer a la
 * ficha de la aplicación en los Ajustes de Android. Aquí no se fuerza nada: solo se abre la
 * pantalla y se explica qué tocar.
 */
object Fabricante {

    const val PASO_AUTOINICIO = "autoinicio"
    const val PASO_AHORRO = "ahorro"

    fun detectar(fabricante: String?, marca: String?): Marca {
        val t = ((fabricante ?: "") + " " + (marca ?: "")).lowercase()
        return when {
            listOf("xiaomi", "redmi", "poco").any { it in t } -> Marca.XIAOMI
            listOf("huawei", "honor").any { it in t } -> Marca.HUAWEI
            listOf("oneplus").any { it in t } -> Marca.ONEPLUS
            listOf("oppo", "realme").any { it in t } -> Marca.OPPO
            listOf("vivo", "iqoo").any { it in t } -> Marca.VIVO
            "samsung" in t -> Marca.SAMSUNG
            else -> Marca.OTRA
        }
    }

    /** Cómo se llama el móvil al hablarle a la persona. */
    fun nombre(m: Marca): String = when (m) {
        Marca.XIAOMI -> "Xiaomi"
        Marca.HUAWEI -> "Huawei"
        Marca.OPPO -> "Oppo"
        Marca.VIVO -> "Vivo"
        Marca.ONEPLUS -> "OnePlus"
        Marca.SAMSUNG -> "Samsung"
        Marca.OTRA -> ""
    }

    /** Los pasos PROPIOS del fabricante (el de la batería de Android va aparte y es para todos). */
    fun pasos(m: Marca): List<PasoGuia> = when (m) {
        Marca.XIAOMI -> listOf(
            PasoGuia(
                PASO_AUTOINICIO, "Activar el Inicio automático",
                "Busca «Hispa Nube» en la lista y enciende su interruptor.",
                "¿Has dejado encendido el Inicio automático de Hispa Nube?",
                listOf(
                    Pantalla("com.miui.securitycenter", "com.miui.permcenter.autostart.AutoStartManagementActivity")
                )
            ),
            PasoGuia(
                PASO_AHORRO, "Ahorro de batería: «Sin restricciones»",
                "En «Ahorro de batería» elige «Sin restricciones».",
                "¿Has dejado el ahorro de batería de Hispa Nube en «Sin restricciones»?",
                listOf(
                    Pantalla("com.miui.powerkeeper", "com.miui.powerkeeper.ui.HiddenAppsConfigActivity")
                )
            )
        )
        Marca.HUAWEI -> listOf(
            PasoGuia(
                PASO_AUTOINICIO, "Permitir el inicio de la aplicación",
                "Busca «Hispa Nube», apaga «Gestionar automáticamente» y deja encendidos «Inicio automático» y «Ejecutar en segundo plano».",
                "¿Has dejado que Hispa Nube se inicie sola y siga en segundo plano?",
                listOf(
                    Pantalla("com.huawei.systemmanager", "com.huawei.systemmanager.startupmgr.ui.StartupNormalAppListActivity"),
                    Pantalla("com.huawei.systemmanager", "com.huawei.systemmanager.appcontrol.activity.StartupAppControlActivity"),
                    Pantalla("com.huawei.systemmanager", "com.huawei.systemmanager.optimize.process.ProtectActivity"),
                    Pantalla("com.hihonor.systemmanager", "com.hihonor.systemmanager.startupmgr.ui.StartupNormalAppListActivity")
                )
            )
        )
        Marca.OPPO -> listOf(
            PasoGuia(
                PASO_AUTOINICIO, "Permitir el inicio automático",
                "Busca «Hispa Nube» en la lista y enciende su interruptor.",
                "¿Has dejado encendido el inicio automático de Hispa Nube?",
                listOf(
                    Pantalla("com.coloros.safecenter", "com.coloros.safecenter.permission.startup.StartupAppListActivity"),
                    Pantalla("com.coloros.safecenter", "com.coloros.safecenter.startupapp.StartupAppListActivity"),
                    Pantalla("com.oppo.safe", "com.oppo.safe.permission.startup.StartupAppListActivity"),
                    Pantalla("com.oplus.safecenter", "com.oplus.safecenter.startupapp.StartupAppListActivity")
                )
            )
        )
        Marca.VIVO -> listOf(
            PasoGuia(
                PASO_AUTOINICIO, "Permitir el inicio automático",
                "Busca «Hispa Nube» en la lista y enciende su interruptor.",
                "¿Has dejado encendido el inicio automático de Hispa Nube?",
                listOf(
                    Pantalla("com.vivo.permissionmanager", "com.vivo.permissionmanager.activity.BgStartUpManagerActivity"),
                    Pantalla("com.iqoo.secure", "com.iqoo.secure.ui.phoneoptimize.BgStartUpManager"),
                    Pantalla("com.iqoo.secure", "com.iqoo.secure.ui.phoneoptimize.AddWhiteListActivity")
                )
            )
        )
        Marca.ONEPLUS -> listOf(
            PasoGuia(
                PASO_AUTOINICIO, "Permitir el inicio automático",
                "Busca «Hispa Nube» en la lista y enciende su interruptor.",
                "¿Has dejado encendido el inicio automático de Hispa Nube?",
                listOf(
                    Pantalla("com.oneplus.security", "com.oneplus.security.chainlaunch.view.ChainLaunchAppListActivity"),
                    Pantalla("com.oplus.safecenter", "com.oplus.safecenter.startupapp.StartupAppListActivity")
                )
            )
        )
        Marca.SAMSUNG -> listOf(
            PasoGuia(
                PASO_AHORRO, "Que Samsung no duerma la aplicación",
                "En «Batería» elige «Sin restricciones» y comprueba que Hispa Nube no está en «Aplicaciones en suspensión».",
                "¿Has dejado la batería de Hispa Nube en «Sin restricciones»?",
                // En Samsung lo fiable es la ficha de la aplicación (Batería → Sin restricciones):
                // sin pantallas propias, se abre directamente esa ficha.
                emptyList()
            )
        )
        Marca.OTRA -> emptyList()
    }

    /** Consejo que no tiene pantalla que abrir (se enseña como texto). */
    fun consejo(m: Marca): String = when (m) {
        Marca.XIAOMI -> "Además: abre las aplicaciones recientes, mantén pulsada Hispa Nube y toca el candado, para que no se cierre al limpiar."
        Marca.HUAWEI, Marca.OPPO, Marca.VIVO, Marca.ONEPLUS ->
            "Además: en las aplicaciones recientes, bloquea Hispa Nube (candado) para que no se cierre al limpiar."
        else -> ""
    }
}
