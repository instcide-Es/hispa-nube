-- Migración 0016: AJUSTES del servidor (clave/valor). Fase 5a.
-- Tabla sencilla de ajustes globales que el administrador puede cambiar sin tocar el config:
--   papelera_dias : días que algo aguanta en la papelera antes de vaciarse solo (0 = nunca).
--   exigir_2fa    : si es 1, todas las cuentas DEBEN tener el segundo factor activado.
--   versiones_max : cuántas versiones anteriores se guardan de cada fichero (0 = no guardar).
--   versiones_dias: además, se tiran las versiones más viejas que estos días (0 = sin tope de edad).
CREATE TABLE ajustes (
    clave TEXT PRIMARY KEY,
    valor TEXT NOT NULL DEFAULT ''
);
INSERT INTO ajustes (clave, valor) VALUES
    ('papelera_dias',  '30'),
    ('exigir_2fa',     '0'),
    ('versiones_max',  '10'),
    ('versiones_dias', '90');
