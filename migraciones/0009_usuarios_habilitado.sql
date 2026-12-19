-- Migración 0009: poder DESHABILITAR una cuenta sin borrarla.
-- Una cuenta deshabilitada no puede entrar (ni por la web ni por la app), pero sus datos y
-- sus fotos siguen intactos. Por defecto todas las cuentas quedan habilitadas.
ALTER TABLE usuarios ADD COLUMN habilitado INTEGER NOT NULL DEFAULT 1;
