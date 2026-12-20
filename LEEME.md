# Hispa Nube — notas de funcionamiento

La nube propia de fotos y archivos, escrita en **Go**. Este documento son las notas de
funcionamiento; para la presentación y la licencia mira `README.md`.

> En este fichero las rutas y el dominio van como PLACEHOLDERS (`/RUTA/APP`, `TU-DOMINIO`…).
> Cámbialos por los de tu instalación. No hay datos de ninguna red concreta aquí.

## Dónde está cada cosa

| Cosa | Ruta (ajústala en tu config) |
|------|------|
| Código (Go) | `/RUTA/APP` |
| Binario compilado | `/RUTA/APP/bin/hispa-nube` |
| Base de datos (SQLite) | `/RUTA/APP/datos/hispa-nube.db` |
| Configuración (NO versionada) | `/RUTA/APP/datos/config.conf` (parte de `config.conf.ejemplo`) |
| Originales (intactos) | `ruta_originales` del config |
| Miniaturas (caché regenerable) | `ruta_miniaturas` del config |
| Archivos/documentos (fase 4) | `ruta_archivos` del config |
| Servicio systemd | `/etc/systemd/system/hispa-nube.service` (ver ejemplo en `despliegue/`) |
| Proxy HTTPS (nginx) | subruta `/nube` (ver ejemplo en `despliegue/`) |

El servicio corre como un **usuario de sistema dedicado** (sin login), endurecido con el sandbox
de systemd: solo puede escribir en `datos`, en las miniaturas y en la carpeta de originales.

## Acceso

- Detrás de nginx con HTTPS, en la subruta `/nube/` de tu dominio (`https://TU-DOMINIO/nube/`).
- El bloque de ejemplo deja el acceso restringido a tu red local y Tailscale hasta que decidas
  abrirlo a internet.
- `/nube/salud` devuelve el estado en JSON (incluye `miniaturas_pendientes`).

## Arrancar / parar / ver

```sh
sudo systemctl start|stop|restart|status hispa-nube
journalctl -u hispa-nube -f
```

## Crear el primer usuario (administrador)

```sh
sudo -u hispa-nube /RUTA/APP/bin/hispa-nube \
     -config /RUTA/APP/datos/config.conf -crear-usuario NOMBRE -admin
# La contraseña se teclea por stdin. Política: mínimo 10 caracteres, no común (lista local),
# no igual al nombre de acceso. No se muestra ni se guarda en claro (solo el hash argon2id).
```

El resto de cuentas se crean desde **Administración** en la web (el servicio es **privado**:
nadie se registra solo).

## Importar una carpeta (para pruebas)

```sh
sudo -u hispa-nube /RUTA/APP/bin/hispa-nube \
     -config /RUTA/APP/datos/config.conf -importar NOMBRE -carpeta /ruta/a/fotos
# COPIA (nunca mueve) los medios admitidos, lee EXIF y encola miniaturas. Es repetible.
```

## Recompilar tras tocar el código

```sh
cd /RUTA/APP
go build -o bin/hispa-nube ./cmd/servidor
sudo chown hispa-nube:hispa-nube bin/hispa-nube
sudo systemctl restart hispa-nube
```

## Esquema de la base de datos

- `migraciones` — control de migraciones (empotradas en el binario, se aplican en orden).
- `usuarios` — acceso, hash argon2id, admin, habilitado, cuota.
- `fotos` — un medio por fila (hash, ruta, fecha de toma, dimensiones, estado de miniatura…).
  Dedupe por `(usuario_id, hash)`.
- `albumes` / `album_fotos` — álbumes y su contenido.
- `sesiones` — sesiones de la web (la cookie solo lleva un id opaco).
- `trabajos_miniaturas` — cola persistente de miniaturas.
- `tokens_app` — tokens de la app Android (solo el hash; revocables).
- `entradas_web` — pases de un solo uso (60 s) con los que la app abre la web ya dentro (solo el hash).
- `subidas` — subidas reanudables por trozos en curso.
- `grupos` / `grupo_usuarios` — grupos de usuarios (base para compartir con grupo).
- `carpetas` — árbol de carpetas por usuario (con papelera).
- `archivos` — ficheros de cualquier tipo (hash, ruta del blob, tamaño, tipo; papelera). Dedupe por `(usuario_id, hash)`; nombre real solo en la base, nunca en la ruta del disco.

## Seguridad

- Contraseñas **argon2id**; política con **lista local** de filtradas (nada sale de la máquina).
- **Sesiones** con cookie `HttpOnly` + `Secure` + `SameSite=Lax`; id aleatorio de 256 bits.
- **CSRF** por doble envío en todo lo que cambia estado (web y panel).
- La **API de la app** (`/api/v1/`) se autentica con token **Bearer** revocable (en la base solo
  su hash); no usa cookies, por eso no necesita CSRF.
- **Freno de fuerza bruta** por IP y por cuenta, con tiempo de respuesta parejo.
- Cada usuario **solo** ve y sirve lo suyo (todas las consultas filtran por `usuario_id`).
- **Cuota** de espacio por usuario para no llenar el disco.
- El panel de **administración** comprueba `es_admin` en el servidor en cada acción.

## La app Android

En `android/` (copia automática del carrete en segundo plano, subida reanudable). Ver
`android/LEEME-APP.md`.

## Git

Repositorio con licencia **GPL-2.0 o posterior** (ver `LICENSE`). La configuración real, la base
de datos, los originales y las miniaturas **no** se versionan (ver `.gitignore`).

## Agenda: contactos (CardDAV) y calendario (CalDAV) — fase 5b

Cada usuario tiene su libreta y su calendario, aislados del resto. Se sincronizan con el móvil por
los **estándares**: el iPhone sin instalar nada y Android con **DAVx5**. En la web (menú
**Contactos** y **Calendario**) se pueden ver y editar, y **exportar/importar** `.vcf` / `.ics`
como red de seguridad.

- **Descubrimiento:** `/.well-known/carddav` y `/.well-known/caldav` redirigen a `/dav/`.
- **Rutas DAV:** principal `/dav/p/<usuario>/`, libreta `/dav/co/<usuario>/principal/`,
  calendario `/dav/ca/<usuario>/principal/`. Objetos `.vcf`/`.ics` dentro de cada colección.
- **Autenticación:** HTTP Basic **solo por HTTPS**. Con 2FA, el iPhone y DAVx5 no saben hacer
  TOTP: se usa una **contraseña de aplicación** (se crea y revoca en **Seguridad**; se enseña una
  sola vez). Sin 2FA vale también la contraseña normal de la cuenta. Freno de fuerza bruta por IP
  y cuenta; caché corta en memoria que se vacía al revocar (el corte es inmediato).
- **Sincronización:** PROPFIND, REPORT (`sync-collection`, `addressbook-multiget`,
  `calendar-multiget`, `*-query`), GET/PUT/DELETE con ETag e If-Match/If-None-Match. Cada colección
  lleva un contador (`sync_seq`/getctag); los borrados dejan lápida para que el móvil se entere.

### Cambiar de móvil / restaurar (el fallo típico de Nextcloud: tener el export a mano)

1. En el móvil nuevo, instala la **app de Hispa Nube** (fotos) y entra: las **fotos** vuelven solas.
2. Configura **CardDAV/CalDAV** (iPhone nativo, o DAVx5 en Android) apuntando al servidor con el
   usuario y una **contraseña de aplicación**: **contactos y calendario** vuelven solos.
3. Red de seguridad: desde la web, **exporta** todos los contactos (`.vcf`) y el calendario
   (`.ics`) de vez en cuando; si algo falla, se **importan** de vuelta desde la misma web.

Los pasos concretos para iPhone y Android están escritos, en español y en grande, dentro de la
propia web, en **Seguridad → Conectar tus contactos y tu calendario**.
