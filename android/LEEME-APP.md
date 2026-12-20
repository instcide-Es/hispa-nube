# Hispa Nube — app Android (copia automática de fotos)

App en **Kotlin** que copia automáticamente al servidor de Hispa Nube las fotos y vídeos nuevos
del carrete, en segundo plano y de forma fiable. Parte de la familia **Hispa** (software libre,
GPL-2.0 o posterior).

## Qué hace

- **Entrar** en tu nube con usuario y contraseña; el token se guarda **cifrado** en el móvil
  (almacén de claves de Android).
- **Copia automática** en segundo plano con WorkManager + servicio en primer plano y aviso
  persistente; pide la **exención del ahorro de batería** para que Android no la duerma.
- **Subida reanudable** por trozos con **dedupe por sha256**: no vuelve a subir lo que la nube ya
  tiene (ni aunque se reinstale la app) y, si se corta la red, continúa donde iba.
- **Pantalla de estado** clara: copiadas / pendientes. La app **solo copia**; para **ver** las
  fotos abre la web (no mezcla «el teléfono» con «la nube»).
- **Abrir la web ya dentro**: «Abrir la nube en el navegador» pide al servidor un pase de un solo
  uso (dura un minuto) y el navegador entra con él, sin volver a pedir usuario y contraseña. La
  ficha de la app nunca viaja en la dirección. Si no hay red, se abre la web como siempre. Esa
  sesión web es limitada: dura 12 horas y, para Administración o Seguridad, la web pide la contraseña.
- **Una foto que no entra no frena a las demás**: si la nube rechaza una foto (formato que no
  admite, por ejemplo), se apunta como «no se pudo», no se reintenta en cada pasada y se sigue con
  el resto. Si la nube está sin espacio o hay que volver a entrar, la copia se para y lo dice (en
  pantalla y con un aviso); si es la red, se reintenta sola más tarde.
- **Cambio de cuenta seguro**: lo «ya copiado» se apunta por cuenta y nube. Si en el móvil se
  entra con otra persona (o en otra nube), la app vuelve a comprobar todas las fotos con la cuenta
  nueva; los hash ya calculados se aprovechan y solo se sube lo que a esa cuenta le falte.
- **Todas las carpetas, de fábrica**: sin tocar nada se copian todas las carpetas de fotos y
  vídeos del móvil (Cámara, WhatsApp, Capturas, Descargas…), también las que aparezcan después;
  la nube las ordena por procedencia. En Ajustes se pueden quitar las que no se quieran. No se
  copian miniaturas ni carpetas ocultas. **Solo Wi-Fi** opcional.
- **Copia al momento**: en cuanto entra una foto nueva en el móvil (hecha, recibida o capturada)
  se lanza una copia, sin esperar al turno de los 15 minutos; y al **actualizar la app** o
  encender el móvil la copia sigue sola, sin tener que abrirla.
- **Sincronizar borrados** (opcional, DESACTIVADO de fábrica): si lo activas en Ajustes, cuando
  borres una foto en la **web**, la app te propone quitarla también de **este teléfono** para
  liberar espacio. La foto **se conserva en tu nube** (queda en la papelera): solo se quita la
  copia local del móvil. Solo se propone quitar lo que **ya está a salvo en la nube** (cotejado por
  su hash sha256 con la papelera de la web) y nunca lo que no hayas borrado. Para quitar fotos que
  no hizo la app, Android **pide confirmación** con su propio diálogo (Android 11+); si dices que
  no, no pasa nada y no se insiste. La nube es el hogar de la foto; el teléfono, el aparato de
  captura.

## Compilar

Con el Android SDK (plataforma 36, build-tools) y JDK 17:

```sh
cd android
./gradlew :app:assembleDebug
# APK de depuración en app/build/outputs/apk/debug/app-debug.apk
```

Las pruebas de la lógica de copia corren en la JVM, sin móvil ni emulador:

```sh
./gradlew :app:testDebugUnitTest
```

El `local.properties` (con `sdk.dir`) y las carpetas `build/` y `.gradle/` **no** se versionan.

## Instalar el APK de depuración (para probar)

1. Pasa `app-debug.apk` al móvil (cable, WhatsApp a ti mismo, descarga…).
2. Ábrelo; Android pedirá permitir «instalar apps de esta fuente»: acéptalo.
3. Abre **Hispa Nube**.

## Entrar (dos maneras)

- **Por QR (lo más fácil):** en la web, con tu sesión abierta, entra en el menú **«Conectar
  móvil»**: sale un **QR**. En la app pulsa **«Escanear QR para entrar»**, apunta al código y el
  móvil queda configurado solo (sin escribir dirección ni contraseña). El QR caduca pronto y
  sirve una sola vez.
- **A mano:** escribe la dirección del servidor y tu usuario y contraseña, y pulsa **Entrar**.

## Activar la copia automática (paso a paso)

1. **Ajustes** → escribe la **dirección de tu nube** (te la da el administrador) y pulsa
   **Entrar** con tu usuario y contraseña. Si quieres, quita **carpetas** (vienen
   todas) y, si quieres, **solo Wi-Fi**. Pulsa **Guardar**.
2. En la pantalla principal pulsa **Activar la copia automática** y concede el permiso para ver
   las fotos (y los avisos).
3. **MUY IMPORTANTE**: pulsa **«Dejar que la copia funcione siempre»** y elige **Permitir**. Sin
   esto, Android duerme la app y la copia se para (es lo que fallaba en otras nubes).
4. Listo: verás «Copiadas X, Pendientes Y». Para ver las fotos, **«Ver mis fotos en la nube»**.

## Licencia

Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.
