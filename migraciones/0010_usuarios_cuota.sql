-- Migración 0010: cuota de espacio por usuario (para no llenar el disco).
-- cuota_mb = 0 significa «usar el valor por defecto del servidor» (clave cuota_mb_defecto del
-- config). Si tanto la cuota del usuario como la del servidor son 0, no hay límite.
ALTER TABLE usuarios ADD COLUMN cuota_mb INTEGER NOT NULL DEFAULT 0;
