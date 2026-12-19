-- Migración 0019: VERSIONES de ficheros (histórico). Fase 5a.
--
-- Al subir un fichero con el MISMO nombre en la MISMA carpeta y contenido DISTINTO, la versión
-- anterior no se pierde: su blob pasa a este histórico y el fichero «vivo» apunta al contenido
-- nuevo. Se puede ver y restaurar una versión anterior. Hay un límite (ajustes versiones_max y
-- versiones_dias) para no inflar el disco; las versiones cuentan en la cuota como cualquier blob.
CREATE TABLE versiones_archivo (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    archivo_id INTEGER NOT NULL REFERENCES archivos(id) ON DELETE CASCADE,
    usuario_id INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    hash       TEXT    NOT NULL,                 -- sha256 (hex) del contenido de esta versión
    ruta       TEXT    NOT NULL,                 -- ruta física del blob en disco
    tamano     INTEGER NOT NULL DEFAULT 0,
    mime       TEXT    NOT NULL DEFAULT '',
    nombre     TEXT    NOT NULL DEFAULT '',      -- nombre que tenía el fichero en esa versión
    creado     TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_versiones_archivo ON versiones_archivo(archivo_id, id DESC);
CREATE INDEX idx_versiones_usuario ON versiones_archivo(usuario_id, hash);
