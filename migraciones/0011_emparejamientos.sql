-- Migración 0011: códigos de emparejamiento para «Conectar un móvil» por QR.
-- El usuario, ya con sesión en la web, genera un código ALEATORIO, de UN SOLO USO y CORTA
-- caducidad (minutos) ligado a su cuenta. Va dentro de un QR. La app lo escanea y lo CANJEA por
-- su token de app (que se crea en ese momento en tokens_app). En el QR NUNCA viaja el token ni la
-- contraseña: solo este código de un solo uso.
CREATE TABLE emparejamientos (
    codigo      TEXT    PRIMARY KEY,                 -- código aleatorio (lo que lleva el QR)
    usuario_id  INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    creado      TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    expira      TEXT    NOT NULL,                    -- caduca pronto (p. ej. 5 min)
    usado       INTEGER NOT NULL DEFAULT 0           -- 0 = sin usar, 1 = ya canjeado
);
CREATE INDEX idx_emparejamientos_usuario ON emparejamientos(usuario_id);
