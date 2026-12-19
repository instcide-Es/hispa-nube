-- Migración 0002: tabla de fotos (y vídeos cortos).
-- Cada fila es un medio de UN usuario. El dedupe es por (usuario_id, hash): una misma
-- imagen no se guarda dos veces para el mismo usuario, aunque dos usuarios
-- distintos pueden tener la misma (cada uno ve solo lo suyo).
CREATE TABLE fotos (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    usuario_id      INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    hash            TEXT    NOT NULL,                 -- sha256 (hex) del fichero original
    nombre_original TEXT    NOT NULL DEFAULT '',      -- nombre con el que se subió
    ruta            TEXT    NOT NULL,                 -- ruta del original en disco
    tipo            TEXT    NOT NULL DEFAULT 'foto',  -- 'foto' | 'video'
    mime            TEXT    NOT NULL DEFAULT '',
    tamano          INTEGER NOT NULL DEFAULT 0,       -- bytes
    ancho           INTEGER NOT NULL DEFAULT 0,
    alto            INTEGER NOT NULL DEFAULT 0,
    orientacion     INTEGER NOT NULL DEFAULT 1,       -- EXIF 1..8 (las miniaturas ya salen giradas)
    tomada          TEXT    NOT NULL,                 -- fecha de toma (ISO 8601) para la línea de tiempo
    tomada_origen   TEXT    NOT NULL DEFAULT 'archivo', -- 'exif' | 'archivo'
    duracion_s      INTEGER NOT NULL DEFAULT 0,       -- duración del vídeo en segundos
    mini_estado     TEXT    NOT NULL DEFAULT 'pendiente', -- 'pendiente' | 'hecha' | 'error'
    creada          TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    UNIQUE(usuario_id, hash)
);

-- Índice que manda en la línea de tiempo: lo de cada usuario, de lo más nuevo a lo más viejo.
CREATE INDEX idx_fotos_usuario_tomada ON fotos(usuario_id, tomada DESC, id DESC);
CREATE INDEX idx_fotos_mini           ON fotos(mini_estado);
