-- Migración 0014: CARPETAS (fase 4 — archivos, carpetas y documentos).
--
-- Un árbol de carpetas por usuario. padre_id = NULL es la raíz («Mis archivos»). Cada carpeta es
-- de UN usuario (aislamiento: cada uno ve solo lo suyo; se comprueba SIEMPRE en el servidor).
-- Borrar manda a la PAPELERA (borrado = 1); la purga definitiva es un DELETE real (que, por las
-- claves foráneas en cascada, arrastra subcarpetas y archivos).
CREATE TABLE carpetas (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    usuario_id  INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    padre_id    INTEGER REFERENCES carpetas(id) ON DELETE CASCADE,  -- NULL = raíz
    nombre      TEXT    NOT NULL,
    borrado     INTEGER NOT NULL DEFAULT 0,   -- 0 = activa, 1 = en la papelera
    borrado_en  TEXT    NOT NULL DEFAULT '',
    creado      TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    actualizado TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_carpetas_usuario_padre ON carpetas(usuario_id, padre_id);

-- No puede haber dos carpetas con el mismo nombre en el mismo sitio (solo entre las ACTIVAS: en
-- la papelera sí pueden coincidir). IFNULL(padre_id,0) trata la raíz como un «padre» más.
CREATE UNIQUE INDEX idx_carpeta_unica
    ON carpetas(usuario_id, IFNULL(padre_id, 0), nombre) WHERE borrado = 0;
