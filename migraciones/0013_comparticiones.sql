-- Migración 0013: comparticiones con usuarios y grupos REGISTRADOS (fase 3).
--
-- Una compartición da acceso a UN recurso (álbum o foto; genérico para fase 4) a:
--   - un USUARIO concreto (destino_tipo = 'usuario', destino_id = usuarios.id), o
--   - un GRUPO entero (destino_tipo = 'grupo', destino_id = grupos.id; ya existían grupos).
-- Permiso: 'ver' (mirar y descargar el original) o 'editar' (además añadir/quitar fotos del
-- álbum). El que recibe la compartición la ve en «Compartido conmigo»; el aislamiento se respeta:
-- solo ve lo que le han compartido (se comprueba SIEMPRE en el servidor, en cada acción).
--
-- destino_id es «polimórfico» (apunta a usuarios o a grupos según destino_tipo), así que no lleva
-- clave foránea directa. Las comparticiones que crea un usuario desaparecen con él por la clave
-- foránea de propietario_id; las que apuntan a un destino borrado se limpian desde la aplicación
-- (al eliminar una cuenta o borrar un grupo) y, si quedara alguna huérfana, nunca resuelve a un
-- destinatario real (es inofensiva).
CREATE TABLE comparticiones (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    propietario_id INTEGER NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE, -- dueño del recurso
    tipo_recurso  TEXT    NOT NULL,                 -- 'album' | 'foto' (genérico para fase 4)
    recurso_id    INTEGER NOT NULL,                 -- id del álbum o de la foto
    destino_tipo  TEXT    NOT NULL,                 -- 'usuario' | 'grupo'
    destino_id    INTEGER NOT NULL,                 -- usuarios.id o grupos.id según destino_tipo
    permiso       TEXT    NOT NULL DEFAULT 'ver',   -- 'ver' | 'editar'
    creado        TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    UNIQUE(tipo_recurso, recurso_id, destino_tipo, destino_id)
);
CREATE INDEX idx_comparticiones_destino     ON comparticiones(destino_tipo, destino_id);
CREATE INDEX idx_comparticiones_propietario ON comparticiones(propietario_id);
CREATE INDEX idx_comparticiones_recurso     ON comparticiones(tipo_recurso, recurso_id);

-- Limpieza automática (triggers): si se borra un recurso o un destino, no quedan comparticiones
-- ni enlaces «colgando». Lo que crea el propio dueño (propietario_id) y sus enlaces (usuario_id)
-- ya caen por las claves foráneas en cascada; estos triggers cubren el otro lado.
CREATE TRIGGER trg_album_borrado_compartir
AFTER DELETE ON albumes
BEGIN
    UPDATE enlaces_publicos SET revocado = 1 WHERE tipo_recurso = 'album' AND recurso_id = OLD.id;
    DELETE FROM comparticiones WHERE tipo_recurso = 'album' AND recurso_id = OLD.id;
END;

CREATE TRIGGER trg_foto_borrada_compartir
AFTER DELETE ON fotos
BEGIN
    UPDATE enlaces_publicos SET revocado = 1 WHERE tipo_recurso = 'foto' AND recurso_id = OLD.id;
    DELETE FROM comparticiones WHERE tipo_recurso = 'foto' AND recurso_id = OLD.id;
END;

CREATE TRIGGER trg_usuario_borrado_compartir
AFTER DELETE ON usuarios
BEGIN
    DELETE FROM comparticiones WHERE destino_tipo = 'usuario' AND destino_id = OLD.id;
END;

CREATE TRIGGER trg_grupo_borrado_compartir
AFTER DELETE ON grupos
BEGIN
    DELETE FROM comparticiones WHERE destino_tipo = 'grupo' AND destino_id = OLD.id;
END;
