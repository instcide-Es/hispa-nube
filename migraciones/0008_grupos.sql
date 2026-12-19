-- Migración 0008: grupos de usuarios (base para «compartir con un grupo», fase posterior).
-- Un grupo reúne a varias personas. De momento el panel de administración solo crea/edita
-- grupos y asigna miembros; el «compartir con grupo» completo llegará más adelante, pero la
-- estructura queda lista.
CREATE TABLE grupos (
    id     INTEGER PRIMARY KEY AUTOINCREMENT,
    nombre TEXT    NOT NULL UNIQUE,
    creado TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);

-- Qué usuarios pertenecen a cada grupo (relación muchos-a-muchos).
CREATE TABLE grupo_usuarios (
    grupo_id   INTEGER NOT NULL REFERENCES grupos(id)   ON DELETE CASCADE,
    usuario_id INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    PRIMARY KEY (grupo_id, usuario_id)
);
CREATE INDEX idx_grupo_usuarios_usuario ON grupo_usuarios(usuario_id);
