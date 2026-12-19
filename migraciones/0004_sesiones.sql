-- Migración 0004: sesiones de acceso (lado servidor).
-- La cookie del navegador solo guarda un identificador opaco; todo lo demás vive aquí.
CREATE TABLE sesiones (
    id         TEXT    PRIMARY KEY,                  -- identificador aleatorio y opaco
    usuario_id INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    creada     TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    vista      TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    expira     TEXT    NOT NULL
);
CREATE INDEX idx_sesiones_expira  ON sesiones(expira);
CREATE INDEX idx_sesiones_usuario ON sesiones(usuario_id);
