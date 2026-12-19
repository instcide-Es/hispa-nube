-- Migración 0007: subidas reanudables por trozos (fase 2, API de la app).
-- Una fila por fichero que la app está subiendo. El móvil sube por trozos; si se corta la
-- red (o se cierra la app), al volver pregunta cuántos bytes hay recibidos y sigue desde ahí
-- en vez de empezar de cero. La clave (usuario_id, hash) hace que reintentar la MISMA foto
-- reaproveche la subida a medias (y, con el dedupe de la tabla fotos, que nunca se duplique).
CREATE TABLE subidas (
    id          TEXT    PRIMARY KEY,                -- identificador opaco de la subida
    usuario_id  INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    hash        TEXT    NOT NULL,                   -- sha256 (hex) esperado del fichero completo
    nombre      TEXT    NOT NULL DEFAULT '',        -- nombre original del fichero
    tamano      INTEGER NOT NULL DEFAULT 0,         -- tamaño total esperado (bytes)
    recibido    INTEGER NOT NULL DEFAULT 0,         -- bytes ya recibidos y escritos en el temporal
    ruta_tmp    TEXT    NOT NULL,                   -- fichero temporal en el NVMe
    tomada_ms   INTEGER NOT NULL DEFAULT 0,         -- fecha de respaldo (epoch ms) por si no hay EXIF
    creada      TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    actualizada TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    UNIQUE(usuario_id, hash)
);
CREATE INDEX idx_subidas_usuario ON subidas(usuario_id);
