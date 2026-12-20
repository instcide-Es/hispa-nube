-- Migración 0026: de dónde viene cada sesión web (W-1).
-- Una sesión abierta con un PASE de la app («Abrir la nube en el navegador») no ha pasado por la
-- contraseña ni por el segundo factor: quien tenga el móvil (o su ficha) entra en la web sin más.
-- Por eso esas sesiones se MARCAN (origen = 'app'), duran poco (12 horas, sin renovarse) y no
-- pueden entrar en Administración ni cambiar nada de Seguridad sin volver a escribir la contraseña.
-- Las sesiones de siempre (usuario y contraseña en la web) quedan como origen = 'web'.
ALTER TABLE sesiones ADD COLUMN origen TEXT NOT NULL DEFAULT 'web';   -- 'web' | 'app'
-- saludo = 1: la próxima vez que se pinte «Mis fotos» se enseña UNA vez «Has entrado como … desde
-- la app» (W-2) y se pone a 0.
ALTER TABLE sesiones ADD COLUMN saludo INTEGER NOT NULL DEFAULT 0;
