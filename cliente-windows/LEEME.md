# Hispa Nube — cliente de escritorio para Windows

Un icono junto al reloj que, callado y en segundo plano, **sube a tu nube las fotos y los vídeos**
de las carpetas del ordenador que elijas. Solo copia, en un sentido (ordenador → nube): no borra
nada, ni en el ordenador ni en la nube. Ver, ordenar, compartir o borrar se hace en la web.

Versión 0.1. Windows 10 u 11 (64 bits; hay también compilación de 32 bits). Escrito en Go, sin CGO.

## Para quien lo usa

1. Abre `hispa-nube-cliente-windows-0.1-amd64.exe`. No está firmado, así que Windows puede avisar
   («Windows protegió su PC»): **Más información → Ejecutar de todas formas**.
2. Sale una ventanita: escribe tu **usuario y contraseña** de la nube (y el código, si usas segundo
   factor) y repasa las **carpetas** (propone Imágenes y Documentos; se pueden añadir y quitar).
3. Pulsa «Entrar y empezar a copiar». Ya está: puedes cerrar todo. El programa se queda junto al
   reloj (si no lo ves, está en la flechita `^` de iconos ocultos) y arranca solo cada vez que
   enciendes el ordenador.

Con el **botón derecho** en el icono: cuándo fue la última copia, «Copiar ahora», pausar o
reanudar, abrir la web de tu nube (entra ya identificado), cambiar cuenta y carpetas, que arranque
o no con Windows, y salir. Con el botón izquierdo se abre la ventanita.

Qué se copia: las fotos y los vídeos (`jpg`, `jpeg`, `png`, `webp`, `gif`, `heic`, `heif`, `avif`,
`mp4`, `mov`, `m4v`) de esas carpetas y de las que tienen dentro, hasta 2 GB por fichero. Los demás
ficheros (documentos, hojas de cálculo…) **todavía no**: el servidor solo admite fotos y vídeos por
esta vía. Los ficheros de OneDrive que están «solo en la nube» no se tocan (no los descarga).

Para **actualizar**: «Salir» en el icono y abrir el `.exe` nuevo. Para **quitarlo**:
«Salir» y ejecutar `HispaNube.exe --desinstalar` (está en `%LOCALAPPDATA%\HispaNube`).

## Dónde guarda cada cosa

| Qué | Dónde |
|---|---|
| El programa que arranca con Windows | `%LOCALAPPDATA%\HispaNube\HispaNube.exe` (se copia solo) |
| Orden de arranque | `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, valor `HispaNube` (`… --inicio`) |
| Permiso de acceso (token) | `%APPDATA%\HispaNube\acceso.dpapi`, cifrado con **DPAPI** (`CryptProtectData`): solo lo descifra tu cuenta de Windows en ese ordenador |
| Usuario, carpetas, pausa, última copia | `%APPDATA%\HispaNube\config.json` |
| Qué ficheros están ya copiados (y su sha256) | `%APPDATA%\HispaNube\registro.json` |
| Diario (para ver qué ha pasado) | `%APPDATA%\HispaNube\diario.log` |

**La contraseña no se guarda en ningún sitio.** Si el permiso deja de valer (se revoca desde la web
o caduca), el programa lo borra, avisa y vuelve a pedir usuario y contraseña.

## Cómo copia (el mismo protocolo que la app Android)

Calcado de `android/…/ApiCliente.kt`, `Copiador.kt` y `Sincronizador.kt`, contra
`internal/servidor/api_http.go` e `internal/subidas/subidas.go`:

1. `POST /api/v1/acceder` — usuario + contraseña (+ código) → token «Bearer».
2. Mira las carpetas y calcula el **sha256** de lo que no tiene apuntado como copiado.
3. `POST /api/v1/tiene` — pregunta por tandas de 100 hashes; lo que la nube ya tiene se da por
   copiado sin subir un byte (aunque se reinstale o se pierda el registro).
4. `POST /api/v1/subida/iniciar` — abre o **recupera** la subida de ese hash; el servidor dice
   cuántos bytes tiene ya («recibido»). Se manda la **ruta de la carpeta** como `origen`, para que
   la web organice por procedencia (`Imágenes/Vacaciones 2024` → «Vacaciones 2024»).
5. `PUT /api/v1/subida/{id}?offset=N` — trozos de 1 MiB desde «recibido». Con 409 el servidor dice
   por dónde va y se reabre desde ahí (`GET /api/v1/subida/{id}`).
6. `POST /api/v1/subida/{id}/completar` — el servidor verifica hash y tamaño y lo guarda.
7. `GET /api/v1/resumen` — cuántas fotos y vídeos hay en la nube (para el menú).

Si se corta la red, se apaga el ordenador o se pulsa «Pausar», lo subido no se pierde: la próxima
vez sigue desde donde se quedó. Los fallos se tratan como en la app: 401 → volver a
identificarse; 403 → se para y enseña el motivo del servidor; 413 → sin espacio; otro 4xx → ese
fichero se aparta (se reintenta a la semana o con «Copiar ahora») y se sigue con los demás; red
caída, 429 o 5xx → se reintenta solo (1, 2, 4… hasta 15 minutos).

Cuándo copia: al arrancar, en cuanto cambia algo en las carpetas (vigía con
`ReadDirectoryChangesW`), y si no, mirando las carpetas cada minuto. Cada 15 minutos saluda a la
nube aunque no haya nada nuevo.

## Estructura

- `nucleo/` — todo lo que no es de Windows: la API (`api.go`), la pasada de copia (`copiador.go`),
  la lectura y envío de ficheros (`lector.go`), el registro local (`registro.go`), el recorrido de
  carpetas (`carpetas.go`) y el bucle de fondo (`motor.go`). Con pruebas (`go test ./...`).
- `plataforma/` — lo de Windows: DPAPI, arranque con la sesión, copia instalada, carpetas
  conocidas, vigía, instancia única.
- `cmd/hispanube/` — el programa de bandeja (con `github.com/lxn/walk`).
- `cmd/hn-prueba/` — herramienta de consola para probar el núcleo contra un servidor de verdad
  (también en Linux) y, en Windows, las piezas de Windows (`hn-prueba.exe -dir X windows`).
- `recursos/` — icono y manifiesto del `.exe`.

## Compilar (desde Linux, sin Windows)

```
HISPANUBE_URL=https://la-direccion-de-la-nube ./compilar.sh
```

La dirección de la nube **no está en el código**: se graba en el programa al compilar
(`-ldflags -X main.urlServidor=…`), igual que en la app Android. Los `.exe` salen en `salida/`,
que no va al repositorio porque llevan esa dirección dentro.
