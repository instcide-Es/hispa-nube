-- Migración 0012: enlaces públicos para COMPARTIR con gente SIN cuenta (fase 3).
--
-- Un enlace público da acceso a UN recurso (de momento un álbum o una foto; el diseño es
-- genérico para extenderlo a carpetas y documentos en la fase 4) a cualquiera que tenga la URL,
-- SIN necesidad de cuenta. Características de cada enlace:
--   - token largo y aleatorio (>=160 bits), imposible de adivinar; es la URL para compartir,
--   - contraseña OPCIONAL (se guarda solo su hash argon2id, nunca en claro),
--   - caducidad OPCIONAL,
--   - permiso: 'ver' (solo mirar) o 'descargar' (mirar y bajar),
--   - revocable al instante (el enlace deja de valer),
--   - quién lo creó (usuario_id, el dueño).
--
-- El token se guarda EN CLARO a propósito: es una «capacidad» de URL reutilizable (como en
-- Nextcloud), para que el dueño pueda volver a copiar el enlace y compartirlo por WhatsApp más
-- tarde. El secreto que protege de verdad (si se pone contraseña) es la contraseña, y esa sí va
-- solo como hash. Lo público servido va SIEMPRE sin metadatos EXIF/GPS (se limpia al servir).
CREATE TABLE enlaces_publicos (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    usuario_id    INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE, -- dueño
    tipo_recurso  TEXT    NOT NULL,                 -- 'album' | 'foto' (genérico para fase 4)
    recurso_id    INTEGER NOT NULL,                 -- id del álbum o de la foto
    token         TEXT    NOT NULL UNIQUE,          -- token aleatorio (>=160 bits), la URL pública
    clave_hash    TEXT    NOT NULL DEFAULT '',      -- argon2id de la contraseña, o '' si no tiene
    clave_secreto TEXT    NOT NULL DEFAULT '',      -- verificador de cookie tras acertar la contraseña
    permiso       TEXT    NOT NULL DEFAULT 'ver',   -- 'ver' | 'descargar'
    caduca        TEXT    NOT NULL DEFAULT '',      -- fecha ISO 8601 de caducidad, o '' sin caducidad
    revocado      INTEGER NOT NULL DEFAULT 0,       -- 0 = activo, 1 = revocado
    titulo        TEXT    NOT NULL DEFAULT '',      -- nombre visible del recurso (p. ej. del álbum)
    creado        TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    visto         TEXT    NOT NULL DEFAULT ''       -- última vez que se abrió (informativo)
);
CREATE INDEX idx_enlaces_usuario ON enlaces_publicos(usuario_id);
CREATE INDEX idx_enlaces_recurso ON enlaces_publicos(tipo_recurso, recurso_id);
