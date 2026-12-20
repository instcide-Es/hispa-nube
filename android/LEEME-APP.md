# Hispa Nube — app Android (copia automática de fotos)

App en **Kotlin** que copia automáticamente al servidor de Hispa Nube las fotos y vídeos nuevos
del carrete, en segundo plano y de forma fiable. Parte de la familia **Hispa** (software libre,
GPL-2.0 o posterior).

## Qué hace

- **Entrar** en tu nube con usuario y contraseña; el token se guarda **cifrado** en el móvil
  (almacén de claves de Android).
- **Copia automática** en segundo plano con un **servicio fijo** (en primer plano, con un aviso
  permanente, discreto y sin sonido: «Hispa Nube: copia de seguridad activa») que **sigue vivo
  aunque se cierre o se deslice la app**, como hacen Nextcloud o Syncthing. Ver más abajo
  «Cómo aguanta la copia en segundo plano».
- **Guía de ajustes del móvil**: en Xiaomi, Huawei, Oppo, Vivo, OnePlus y Samsung la pantalla
  principal enseña los pasos (Inicio automático, batería sin restricciones) con botones que abren
  la pantalla exacta; y un **aviso en rojo** si la app no está libre del ahorro de batería.
- **Señal de vida**: «● Activa · Última copia: hace X» en verde, o en rojo si la copia lleva más
  de una hora sin que la nube le conteste. Si el móvil la tuvo parada, lo dice al abrir la app.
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

## Cómo aguanta la copia en segundo plano

Quien copia es `CopiaService`, un servicio en primer plano (tipo `specialUse`; `dataSync` tiene
desde Android 15 un tope de 6 horas al día y no puede arrancar al encender el móvil). Mientras
vive, copia:

- cada 15 minutos (su turno y, por si el móvil duerme, una **alarma** que lo despierta);
- en cuanto entra una foto o un vídeo nuevo (vigila el carrete);
- en cuanto vuelve la red, y con reintentos al minuto, a los 2 y a los 4 si la nube no contesta.

Y si Android lo mata, lo vuelven a levantar: `START_STICKY`, la alarma, el **arranque del móvil**,
la **actualización de la app**, los trabajos de **WorkManager** (el periódico y el vigía del
carrete, que además saben copiar solos si el servicio no puede arrancar) y abrir la app.

**Lo que ningún código puede garantizar.** En Xiaomi/MIUI (y, en distinta medida, en Huawei, Oppo,
Vivo, OnePlus y Samsung) el fabricante cierra el proceso entero y además impide que alarmas,
trabajos o el arranque lo vuelvan a levantar, salvo que la persona active a mano el **Inicio
automático** y deje la batería de la app **sin restricciones**. Por eso la app lleva la guía: no
fuerza nada, abre la pantalla correcta y explica qué tocar. El estado de la batería de Android lo
dice el sistema; el del Inicio automático, no (en MIUI se intenta leer; si no se puede, vale lo que
confirme la persona).

Para probar la guía de otra marca en un emulador (solo compilaciones de depuración):
`adb shell am start -n es.hispados.hispanube/.MainActivity --es fabricante xiaomi`.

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
3. **MUY IMPORTANTE**: en la tarjeta **«Para que la copia no se pare»** pulsa **«1. Quitar la
   restricción de batería»** y elige **Permitir**. Mientras falte, la pantalla lo avisa en rojo.
   En un **Xiaomi** (y otras marcas que cierran las apps) salen dos pasos más: **«2. Activar el
   Inicio automático»** (enciende el interruptor de Hispa Nube) y **«3. Ahorro de batería: Sin
   restricciones»**. Sin esos pasos el móvil para la copia al cerrar la app, haga lo que haga la app.
4. Listo: verás «● Activa · Última copia: hace X», «Copiadas X, Pendientes Y» y, en la barra de
   avisos, el aviso fijo «Hispa Nube: copia de seguridad activa». Para ver las fotos, **«Ver mis
   fotos en la nube»**.

## Licencia

Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.
