-- Migración 0025: pases de la app a la web («Abrir la nube en el navegador»).
-- La app, que ya está dentro con su ficha (token), pide un PASE: un código ALEATORIO (256 bits),
-- de UN SOLO USO y caducidad MUY corta (un minuto), ligado a su cuenta y a su ficha. Abre el
-- navegador con ese código y la web lo CANJEA por una sesión normal (cookie nueva), sin volver a
-- pedir usuario y contraseña. En la dirección NUNCA viaja la ficha de la app: solo este pase.
-- Aquí se guarda el sha256 del código, no el código en claro (como las sesiones y las fichas).
CREATE TABLE entradas_web (
    hash_codigo TEXT    PRIMARY KEY,                 -- sha256 (hex) del código; el código no se guarda
    usuario_id  INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    token_id    INTEGER NOT NULL REFERENCES tokens_app(id) ON DELETE CASCADE, -- ficha que lo pidió
    creado      TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    expira      TEXT    NOT NULL,                    -- caduca enseguida (60 s)
    usado       INTEGER NOT NULL DEFAULT 0           -- 0 = sin usar, 1 = ya canjeado
);
CREATE INDEX idx_entradas_web_usuario ON entradas_web(usuario_id);
