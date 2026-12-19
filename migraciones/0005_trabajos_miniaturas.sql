-- Migración 0005: cola de trabajos de miniaturas.
-- Es el registro persistente del trabajo pendiente: si el servicio se reinicia a media
-- faena, al arrancar se retoma lo que quedó a medias (los 'haciendo' vuelven a 'pendiente').
CREATE TABLE trabajos_miniaturas (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    foto_id     INTEGER NOT NULL REFERENCES fotos(id) ON DELETE CASCADE,
    estado      TEXT    NOT NULL DEFAULT 'pendiente', -- 'pendiente' | 'haciendo' | 'hecho' | 'error'
    intentos    INTEGER NOT NULL DEFAULT 0,
    error       TEXT    NOT NULL DEFAULT '',
    creado      TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    actualizado TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    UNIQUE(foto_id)
);
CREATE INDEX idx_trabajos_estado ON trabajos_miniaturas(estado, id);
