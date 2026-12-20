-- Migración 0024: las sesiones se guardan por el HASH (sha256) del valor de la cookie, no por el
-- valor en claro (R-1). Las sesiones existentes tienen el id EN CLARO en la columna `id`; como
-- SQLite no sabe calcular sha256, no se pueden convertir, así que se BORRAN todas: quien tuviera
-- sesión abierta tendrá que volver a entrar una vez (sus datos y su cuenta no se tocan). A partir
-- de aquí la columna `id` guarda el sha256 (hex) del valor de la cookie.
DELETE FROM sesiones;
