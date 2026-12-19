# Hispa Nube

**Hispa Nube** es una nube propia de fotos y archivos, pensada para funcionar en casa (p. ej. en
una Raspberry Pi o cualquier servidor con Linux) y hecha para que la use gente mayor sin
complicaciones. Forma parte de la familia **Hispa** de software libre.

Hace dos cosas:

- **Fotos** tipo «línea de tiempo»: subir desde el navegador, verlas por fecha, organizarlas en
  álbumes y, con la **app Android**, **copia automática** del carrete en segundo plano, fiable y
  reanudable.
- **Cuentas y grupos** gestionados por un administrador desde la web (servicio **privado**: nadie
  se registra solo; las cuentas las crea el administrador).

## En qué está hecho

- Un único servicio en **Go** (un solo binario, poca memoria), con base de datos **SQLite**
  (modo WAL), pensado para convivir con otras cosas en la misma máquina sin ahogarla.
- Detrás de un **nginx** con HTTPS como proxy inverso.
- Seguridad: contraseñas con **argon2id**, política de contraseñas débiles con lista **local**
  (nada sale de la máquina), sesiones con cookie opaca, **CSRF** por doble envío, freno de fuerza
  bruta por IP y por cuenta, aislamiento por usuario y cuota de espacio por usuario.
- App Android (Kotlin) con servicio en primer plano, exención de batería guiada y subida
  reanudable por trozos con dedupe por hash.

## Instalación (general)

1. Compila el servidor: `go build -o bin/hispa-nube ./cmd/servidor` (Go reciente, ARM64 o x86-64).
2. Copia `despliegue/config.conf.ejemplo` a una ruta no versionada (p. ej. `datos/config.conf`) y
   ajusta las rutas y opciones a tu máquina. **No pongas secretos en el código ni en el repo.**
3. Crea el primer administrador:
   `bin/hispa-nube -config datos/config.conf -crear-usuario NOMBRE -admin` (contraseña por stdin).
4. Instala el servicio con `despliegue/hispa-nube.service.ejemplo` (systemd) y el bloque de
   `despliegue/nginx-nube.conf.ejemplo` en tu nginx, cambiando los PLACEHOLDERS (dominio, rutas,
   redes permitidas) por los de tu instalación.
5. Entra por el navegador y, desde **Administración**, crea el resto de cuentas.

La app Android está en `android/` (ver `android/LEEME-APP.md`).

## Licencia

Copyright (C) 2026 Carlos Sanz y contribuidores.

Este programa es software libre: puedes redistribuirlo y/o modificarlo bajo los términos de la
**Licencia Pública General de GNU (GPL) versión 2 o posterior**, publicada por la Free Software
Foundation. Se distribuye con la esperanza de que sea útil, pero SIN NINGUNA GARANTÍA. Consulta el
fichero [LICENSE](LICENSE) para el texto completo.
