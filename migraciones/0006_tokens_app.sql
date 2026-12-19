-- Migración 0006: tokens de la app Android (fase 2).
-- Cada vez que la app entra con usuario+contraseña se crea un token largo y aleatorio
-- (160 bits) que la app guarda de forma segura en el móvil. En la base SOLO se guarda su
-- hash sha256 (nunca el token en claro), igual que con las contraseñas. El token es
-- REVOCABLE: el usuario puede cerrar sesión desde la app o se puede revocar en la base.
CREATE TABLE tokens_app (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    usuario_id  INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    hash_token  TEXT    NOT NULL UNIQUE,            -- sha256 (hex) del token; el token no se guarda
    dispositivo TEXT    NOT NULL DEFAULT '',        -- nombre del móvil (informativo)
    creado      TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    visto       TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    revocado    INTEGER NOT NULL DEFAULT 0          -- 0 = válido, 1 = revocado
);
CREATE INDEX idx_tokens_app_usuario ON tokens_app(usuario_id);
