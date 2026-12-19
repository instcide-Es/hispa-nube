-- Migración 0020: SEGUNDO FACTOR (2FA / TOTP) opcional por cuenta. Fase 5a.
--
-- Igual que en ClicGest: un código TOTP de 6 cifras que cambia cada 30 s (apps tipo Authenticator).
-- El usuario lo activa cuando quiere; el administrador puede EXIGIRLO a todos (ajuste exigir_2fa).
--   totp_secreto     : el secreto base32 del usuario, CIFRADO (AES-GCM con una clave local que vive
--                      en un fichero de la carpeta de datos, NUNCA en el repositorio ni en claro).
--   totp_activo      : 1 cuando el usuario ha confirmado y activado el segundo factor.
--   totp_ultimo_paso : último «paso» de 30 s aceptado, para IMPEDIR REUSAR el mismo código (replay).
ALTER TABLE usuarios ADD COLUMN totp_secreto     TEXT    NOT NULL DEFAULT '';
ALTER TABLE usuarios ADD COLUMN totp_activo       INTEGER NOT NULL DEFAULT 0;
ALTER TABLE usuarios ADD COLUMN totp_ultimo_paso  INTEGER NOT NULL DEFAULT 0;

-- Códigos de recuperación de un solo uso (por si se pierde el móvil). Se guarda solo su hash.
CREATE TABLE codigos_recuperacion (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    usuario_id INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    hash       TEXT    NOT NULL,                 -- hash argon2id del código (nunca en claro)
    usado      INTEGER NOT NULL DEFAULT 0,
    creado     TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_recuperacion_usuario ON codigos_recuperacion(usuario_id, usado);
