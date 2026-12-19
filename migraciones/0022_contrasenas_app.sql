-- Migración 0022: CONTRASEÑAS DE APLICACIÓN (para CardDAV/CalDAV y, en general, clientes que no
-- saben hacer el segundo factor). Fase 5b (Agenda).
--
-- Igual que hacen Nextcloud, Google o Fastmail: cuando tienes 2FA, el cliente de contactos o
-- calendario del móvil (iPhone nativo, DAVx5…) NO sabe pedirte el código TOTP. Para eso creas
-- una «contraseña de aplicación»: una contraseña LARGA y ALEATORIA (160 bits) que vale SOLO para
-- esos clientes y que puedes REVOCAR cuando quieras sin tocar tu contraseña de verdad.
--
-- Como la contraseña es aleatoria y de alta entropía, guardarla como sha256 es seguro (no se
-- puede adivinar por fuerza bruta) y permite comprobarla rápido en CADA petición DAV (los clientes
-- de contactos/calendario sincronizan a menudo; un argon2 por petición ahogaría la Pi).
CREATE TABLE contrasenas_app (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    usuario_id      INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    nombre          TEXT    NOT NULL,                 -- etiqueta que pone el usuario ("iPhone de Carlos")
    hash_contrasena TEXT    NOT NULL,                 -- sha256 (hex) de la contraseña generada; nunca en claro
    creado          TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    visto           TEXT    NOT NULL DEFAULT '',      -- última vez que se usó (informativo)
    revocada        INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_contrasenas_app_usuario ON contrasenas_app(usuario_id, revocada);
CREATE INDEX idx_contrasenas_app_hash    ON contrasenas_app(usuario_id, hash_contrasena);
