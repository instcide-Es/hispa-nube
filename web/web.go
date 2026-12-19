// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete web: empotra las plantillas HTML y los ficheros estáticos (CSS, etc.)
// dentro del binario, para que Hispa Nube sea un único ejecutable portable.
package web

import "embed"

//go:embed plantillas
var Plantillas embed.FS

//go:embed estaticos
var Estaticos embed.FS
