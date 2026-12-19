-- Migración 0003: álbumes y la relación álbum–foto.
CREATE TABLE albumes (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    usuario_id INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    nombre     TEXT    NOT NULL,
    creado     TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_albumes_usuario ON albumes(usuario_id, nombre);

CREATE TABLE album_fotos (
    album_id INTEGER NOT NULL REFERENCES albumes(id) ON DELETE CASCADE,
    foto_id  INTEGER NOT NULL REFERENCES fotos(id)   ON DELETE CASCADE,
    anadida  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    PRIMARY KEY (album_id, foto_id)
);
CREATE INDEX idx_album_fotos_foto ON album_fotos(foto_id);
