-- Migración 0001: tabla de usuarios.
-- Las contraseñas NUNCA se guardan en claro: solo el hash argon2id (campo hash_contrasena).
CREATE TABLE usuarios (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    usuario         TEXT    NOT NULL UNIQUE,          -- nombre de acceso
    nombre          TEXT    NOT NULL DEFAULT '',      -- nombre visible
    hash_contrasena TEXT    NOT NULL,                 -- argon2id en formato PHC ($argon2id$...)
    es_admin        INTEGER NOT NULL DEFAULT 0,       -- 0 = normal, 1 = administrador
    creado          TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
