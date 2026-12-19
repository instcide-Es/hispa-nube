-- Migración 0017: PAPELERA de fotos y FAVORITOS (fotos y archivos). Fase 5a.
--
-- Hasta ahora una foto no se podía borrar. Ahora borrar una foto la manda a la PAPELERA
-- (borrado = 1), igual que ya hacían los archivos: se puede restaurar, purgar o vaciar, y un
-- barrido automático la quita a los N días (ajuste papelera_dias). El espacio de la papelera SÍ
-- cuenta en la cuota (no engañamos: lo borrado sigue ocupando disco hasta que se purga).
--
-- FAVORITOS: marcar fotos y archivos como favoritos, para la vista «Favoritos».
ALTER TABLE fotos ADD COLUMN borrado     INTEGER NOT NULL DEFAULT 0;
ALTER TABLE fotos ADD COLUMN borrado_en  TEXT    NOT NULL DEFAULT '';
ALTER TABLE fotos ADD COLUMN favorito    INTEGER NOT NULL DEFAULT 0;
ALTER TABLE fotos ADD COLUMN favorito_en TEXT    NOT NULL DEFAULT '';

ALTER TABLE archivos ADD COLUMN favorito    INTEGER NOT NULL DEFAULT 0;
ALTER TABLE archivos ADD COLUMN favorito_en TEXT    NOT NULL DEFAULT '';

CREATE INDEX idx_fotos_borrado  ON fotos(usuario_id, borrado, tomada DESC, id DESC);
CREATE INDEX idx_fotos_favorito ON fotos(usuario_id, favorito, tomada DESC, id DESC);
-- Para la búsqueda por nombre de fichero (rápida con el índice; sin IA).
CREATE INDEX idx_fotos_nombre   ON fotos(usuario_id, nombre_original COLLATE NOCASE);
CREATE INDEX idx_archivos_favorito ON archivos(usuario_id, favorito);
