-- Migración 0015: ARCHIVOS (ficheros de cualquier tipo) y limpieza de compartir (fase 4).
--
-- Cada fila es un fichero de UN usuario, dentro de una carpeta (carpeta_id = NULL es la raíz).
-- El CONTENIDO se guarda una sola vez por (usuario, hash) en disco (dedupe por hash por usuario);
-- varias filas pueden apuntar al mismo blob (p. ej. el mismo documento en dos carpetas). El
-- «nombre» es el nombre real visible; NUNCA se usa como ruta en disco (la ruta se construye con
-- el id del usuario y el hash, los dos seguros), así que no hay forma de escaparse con ../.
CREATE TABLE archivos (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    usuario_id  INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    carpeta_id  INTEGER REFERENCES carpetas(id) ON DELETE CASCADE,  -- NULL = raíz
    nombre      TEXT    NOT NULL,                         -- nombre real visible del fichero
    hash        TEXT    NOT NULL,                         -- sha256 (hex) del contenido
    ruta        TEXT    NOT NULL,                         -- ruta física del blob en disco
    tamano      INTEGER NOT NULL DEFAULT 0,               -- bytes
    mime        TEXT    NOT NULL DEFAULT 'application/octet-stream',
    borrado     INTEGER NOT NULL DEFAULT 0,               -- 0 = activo, 1 = en la papelera
    borrado_en  TEXT    NOT NULL DEFAULT '',
    creado      TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    actualizado TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_archivos_usuario_carpeta ON archivos(usuario_id, carpeta_id);
CREATE INDEX idx_archivos_usuario_hash    ON archivos(usuario_id, hash);
CREATE UNIQUE INDEX idx_archivo_unico
    ON archivos(usuario_id, IFNULL(carpeta_id, 0), nombre) WHERE borrado = 0;

-- Al borrar DEFINITIVAMENTE (DELETE real; no la papelera) una carpeta o un archivo, se revocan
-- sus enlaces públicos y se quitan sus comparticiones, igual que los triggers de la 0013 para
-- álbumes y fotos. El motor de compartir es genérico: tipo_recurso 'carpeta' | 'fichero'.
CREATE TRIGGER trg_carpeta_borrada_compartir
AFTER DELETE ON carpetas
BEGIN
    UPDATE enlaces_publicos SET revocado = 1 WHERE tipo_recurso = 'carpeta' AND recurso_id = OLD.id;
    DELETE FROM comparticiones WHERE tipo_recurso = 'carpeta' AND recurso_id = OLD.id;
END;
CREATE TRIGGER trg_archivo_borrado_compartir
AFTER DELETE ON archivos
BEGIN
    UPDATE enlaces_publicos SET revocado = 1 WHERE tipo_recurso = 'fichero' AND recurso_id = OLD.id;
    DELETE FROM comparticiones WHERE tipo_recurso = 'fichero' AND recurso_id = OLD.id;
END;
