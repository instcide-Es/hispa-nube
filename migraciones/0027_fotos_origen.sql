-- Migración 0027: procedencia de cada medio (organización por origen).
--
-- Cada foto guarda de qué carpeta del móvil vino, normalizada a un nombre bonito y estable en
-- español: «Cámara», «WhatsApp», «Capturas», «Descargas», «Telegram»… La web agrupa la biblioteca
-- por este origen en COLECCIONES VIVAS (un GROUP BY origen en vivo), que se rellenan y se
-- actualizan solas según llegan fotos; no es una etiqueta fija y decorativa, es una forma de
-- organizar la información subida, que convive con el orden por fecha de siempre.
--
-- El origen NO es inmutable (se podrá editar a futuro), por eso es una columna normal.
ALTER TABLE fotos ADD COLUMN origen TEXT NOT NULL DEFAULT '';

-- La subida de la app trae el origen (la carpeta del carrete) en subida/iniciar; se guarda aquí,
-- junto a la subida a medias, hasta que se completa y se ingiere el medio.
ALTER TABLE subidas ADD COLUMN origen TEXT NOT NULL DEFAULT '';

-- Relleno (backfill): todo lo que YA existe no vino de la app con procedencia (son los originales
-- importados de Nextcloud o subidas anteriores por la web), así que queda como «Importadas». A
-- partir de ahora, cada subida nueva trae y guarda su propio origen.
UPDATE fotos SET origen = 'Importadas' WHERE origen = '';

-- Índice para las colecciones por origen: recuento y portada por origen, de lo más nuevo primero.
CREATE INDEX idx_fotos_usuario_origen ON fotos(usuario_id, origen, tomada DESC, id DESC);
