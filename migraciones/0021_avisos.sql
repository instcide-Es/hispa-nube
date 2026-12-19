-- Migración 0021: AVISOS dentro de la web. Fase 5a.
--
-- Avisos básicos que se ven en la propia web (campana en la barra): «se te acaba el espacio»,
-- «puede que tengas N fotos repetidas», etc. NADA de correo ni Telegram por ahora (no hay servidor
-- de correo); queda el sitio preparado para añadirlos más adelante. Hay como mucho UN aviso vigente
-- por tipo y usuario (se actualiza en vez de acumularse).
CREATE TABLE avisos (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    usuario_id INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    tipo       TEXT    NOT NULL,                 -- 'espacio' | 'repetidas' | 'papelera' | ...
    texto      TEXT    NOT NULL,
    url        TEXT    NOT NULL DEFAULT '',      -- a dónde lleva al tocarlo (ruta relativa)
    leido      INTEGER NOT NULL DEFAULT 0,
    creado     TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    UNIQUE(usuario_id, tipo)
);
CREATE INDEX idx_avisos_usuario ON avisos(usuario_id, leido);
