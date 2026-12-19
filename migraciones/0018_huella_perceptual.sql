-- Migración 0018: HUELLA PERCEPTUAL de las fotos (dHash) para detectar PARECIDAS. Fase 5a.
--
-- Además del dedupe EXACTO por sha256 (que impide guardar dos veces el MISMO fichero), queremos
-- detectar fotos PARECIDAS: la misma foto reeditada, recortada o reenviada por WhatsApp (bytes
-- distintos, imagen casi igual). Para eso guardamos una huella perceptual de 64 bits (dHash),
-- barata de calcular, SIN nada de IA ni redes neuronales. Se calcula en la cola «domada» (con
-- nice/ionice) al generar las miniaturas, a partir de la miniatura grande ya hecha.
--
-- dhash        : 16 caracteres hex (64 bits) o '' si aún no se ha calculado / no aplica.
-- dhash_estado : 'pendiente' | 'hecha' | 'error' | 'nd' (no aplica, p. ej. vídeos).
ALTER TABLE fotos ADD COLUMN dhash        TEXT NOT NULL DEFAULT '';
ALTER TABLE fotos ADD COLUMN dhash_estado TEXT NOT NULL DEFAULT 'pendiente';

CREATE INDEX idx_fotos_dhash_estado ON fotos(usuario_id, dhash_estado);
-- Las fotos que ya existían (migración sobre una base con datos) se recalculan: quedan
-- 'pendiente' y la cola les pondrá la huella la próxima vez que pase (o al regenerar miniaturas).
