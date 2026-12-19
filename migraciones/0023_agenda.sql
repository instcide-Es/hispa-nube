-- Migración 0023: AGENDA — libretas de contactos (CardDAV) y calendarios (CalDAV). Fase 5b.
--
-- Cada usuario tiene SUS libretas y SUS calendarios; el aislamiento es total (todas las consultas
-- filtran por usuario_id). Al entrar por primera vez por DAV se le crean una libreta y un
-- calendario «principal» por defecto (ver internal/agenda).
--
-- Los vCard (.vcf) y los iCalendar (.ics) se guardan TAL CUAL en la base (campo «datos»): así se
-- exportan de vuelta sin pérdida y la base entra entera en la copia diaria como un fichero más.
--
-- Sincronización (sync-collection de WebDAV): cada colección lleva un contador «sync_seq» que
-- sube con cada cambio; cada objeto guarda el sync_seq del último cambio y una «lápida» (borrado=1)
-- cuando se elimina, para que el cliente que sincroniza se entere de las bajas. El getctag de
-- CalendarServer es ese mismo contador (le dice al cliente «algo cambió» sin bajarlo todo).

CREATE TABLE libretas (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    usuario_id INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    slug       TEXT    NOT NULL,                      -- trozo de URL de la colección (p. ej. "principal")
    nombre     TEXT    NOT NULL,                      -- nombre visible ("Contactos")
    sync_seq   INTEGER NOT NULL DEFAULT 1,            -- sube con cada cambio en la libreta
    creado     TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    UNIQUE(usuario_id, slug)
);
CREATE INDEX idx_libretas_usuario ON libretas(usuario_id);

CREATE TABLE contactos (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    libreta_id     INTEGER NOT NULL REFERENCES libretas(id) ON DELETE CASCADE,
    usuario_id     INTEGER NOT NULL,                  -- denormalizado para el aislamiento
    uid            TEXT    NOT NULL,                  -- UID del vCard
    nombre_fichero TEXT    NOT NULL,                  -- recurso DAV (p. ej. "<uid>.vcf")
    etag           TEXT    NOT NULL,                  -- sha256 corto del contenido (control de cambios)
    datos          TEXT    NOT NULL,                  -- el vCard completo, tal cual
    nombre         TEXT    NOT NULL DEFAULT '',       -- FN, para la vista web
    telefono       TEXT    NOT NULL DEFAULT '',       -- primer TEL, para la vista web
    correo         TEXT    NOT NULL DEFAULT '',       -- primer EMAIL, para la vista web
    sync_seq       INTEGER NOT NULL DEFAULT 0,        -- sync_seq del último cambio de ESTE contacto
    borrado        INTEGER NOT NULL DEFAULT 0,        -- lápida para la sincronización
    creado         TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    modificado     TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    UNIQUE(libreta_id, nombre_fichero)
);
CREATE INDEX idx_contactos_libreta ON contactos(libreta_id, borrado);
CREATE INDEX idx_contactos_sync    ON contactos(libreta_id, sync_seq);

CREATE TABLE calendarios (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    usuario_id INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    slug       TEXT    NOT NULL,
    nombre     TEXT    NOT NULL,                      -- nombre visible ("Calendario")
    color      TEXT    NOT NULL DEFAULT '#1565c0',    -- color del calendario (CalDAV)
    sync_seq   INTEGER NOT NULL DEFAULT 1,
    creado     TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    UNIQUE(usuario_id, slug)
);
CREATE INDEX idx_calendarios_usuario ON calendarios(usuario_id);

CREATE TABLE eventos (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    calendario_id  INTEGER NOT NULL REFERENCES calendarios(id) ON DELETE CASCADE,
    usuario_id     INTEGER NOT NULL,
    uid            TEXT    NOT NULL,
    nombre_fichero TEXT    NOT NULL,                  -- recurso DAV (p. ej. "<uid>.ics")
    etag           TEXT    NOT NULL,
    datos          TEXT    NOT NULL,                  -- el VCALENDAR completo, tal cual
    resumen        TEXT    NOT NULL DEFAULT '',       -- SUMMARY, para la vista web
    inicio         TEXT    NOT NULL DEFAULT '',       -- DTSTART normalizado (YYYY-MM-DD o RFC3339), vista web
    fin            TEXT    NOT NULL DEFAULT '',       -- DTEND normalizado, vista web
    todo_el_dia    INTEGER NOT NULL DEFAULT 0,
    sync_seq       INTEGER NOT NULL DEFAULT 0,
    borrado        INTEGER NOT NULL DEFAULT 0,
    creado         TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    modificado     TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    UNIQUE(calendario_id, nombre_fichero)
);
CREATE INDEX idx_eventos_calendario ON eventos(calendario_id, borrado);
CREATE INDEX idx_eventos_sync       ON eventos(calendario_id, sync_seq);
