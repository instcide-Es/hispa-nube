// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Handlers PÚBLICOS: las páginas de los enlaces compartidos, para gente SIN cuenta. Son las
// ÚNICAS páginas sin login (además de /acceder, /salud y /emparejar). Reglas de oro:
//   - Solo se ve/baja lo que está en el enlace; nada más del dueño (se comprueba en el servidor).
//   - Quien no tiene cuenta NUNCA sube nada ni gasta disco del dueño (aquí no hay subida).
//   - Todo lo servido va SIN metadatos EXIF/GPS (se limpia al vuelo; el original no se toca).
//   - Si el enlace tiene contraseña, se pide antes y los intentos están frenados.
//   - 404 uniforme: un token que no vale responde igual que uno que nunca existió (sin pistas).
//   - noindex: para que no lo indexe ningún buscador.
package servidor

import (
	"context"
	"crypto/subtle"
	"net/http"
	"os"
	"strconv"
	"time"

	"hispanube/internal/albumes"
	"hispanube/internal/cola"
	"hispanube/internal/compartir"
	"hispanube/internal/fotos"
	"hispanube/internal/limpia"
	"hispanube/internal/usuarios"
)

// cabeceras comunes de todo lo público (que no lo indexen ni lo cacheen intermediarios).
func (s *Servidor) cabecerasPublicas(w http.ResponseWriter) {
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

// cookieClavePublica es el nombre de la cookie que prueba que se acertó la contraseña del enlace.
func cookieClavePublica(id int64) string { return "hn_pub_" + strconv.FormatInt(id, 10) }

// claveResuelta indica si el visitante ya puede ver el enlace (sin contraseña, o con la cookie
// correcta tras haberla acertado).
func (s *Servidor) claveResuelta(r *http.Request, e *compartir.EnlacePublico) bool {
	if !e.TieneClave {
		return true
	}
	c, err := r.Cookie(cookieClavePublica(e.ID))
	if err != nil || c.Value == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(compartir.SecretoCookie(e))) == 1
}

// enlaceDeRuta resuelve el token de la ruta a un enlace ACTIVO, o responde 404 uniforme.
func (s *Servidor) enlaceDeRuta(w http.ResponseWriter, r *http.Request) *compartir.EnlacePublico {
	e, err := compartir.PorToken(r.Context(), s.bd, r.PathValue("token"))
	if err != nil {
		s.registro.Error("resolver enlace público", "error", err)
	}
	if e == nil {
		s.cabecerasPublicas(w)
		http.NotFound(w, r) // 404 uniforme: no revela si existió, caducó o fue revocado
		return nil
	}
	// N-17: en UN solo sitio para los CUATRO tipos de recurso (foto, álbum, carpeta, fichero): si
	// lo compartido está en la papelera (o su dueño está deshabilitado), el enlace muere en 404
	// mientras tanto. Antes una carpeta borrada seguía respondiendo 200 (nombre, zip vacío…).
	if !s.recursoCompartidoVivo(r.Context(), e) {
		s.cabecerasPublicas(w)
		http.NotFound(w, r)
		return nil
	}
	return e
}

// recursoCompartidoVivo indica si el recurso de un enlace público sigue «vivo»: su dueño está
// habilitado y el recurso no está en la papelera (ni borrado). Centraliza la comprobación de los
// cuatro tipos para que ningún handler público se olvide de mirarlo.
func (s *Servidor) recursoCompartidoVivo(ctx context.Context, e *compartir.EnlacePublico) bool {
	if u, _ := usuarios.ObtenerPorID(ctx, s.bd, e.UsuarioID); u == nil || !u.Habilitado {
		return false
	}
	switch e.TipoRecurso {
	case compartir.RecursoFoto:
		f, _ := fotos.ObtenerCualquiera(ctx, s.bd, e.RecursoID)
		return f != nil && !f.Borrado
	case compartir.RecursoAlbum:
		a, _ := albumes.Obtener(ctx, s.bd, e.RecursoID, e.UsuarioID)
		return a != nil
	case compartir.RecursoCarpeta:
		c, _ := s.almacenArchivos().ObtenerCarpetaCualquiera(ctx, e.RecursoID)
		return c != nil // ObtenerCarpetaCualquiera filtra borrado=0
	case compartir.RecursoFichero:
		f, _ := s.almacenArchivos().ObtenerCualquiera(ctx, e.RecursoID)
		return f != nil // ObtenerCualquiera filtra borrado=0
	}
	return false
}

// --- Página del enlace -----------------------------------------------------------------------

func (s *Servidor) publicoPaginaHandler(w http.ResponseWriter, r *http.Request) {
	s.cabecerasPublicas(w)
	e := s.enlaceDeRuta(w, r)
	if e == nil {
		return
	}
	if !s.claveResuelta(r, e) {
		s.publicoPedirClave(w, r, e, "")
		return
	}
	compartir.MarcarVisto(r.Context(), s.bd, e.ID)

	// Archivos y carpetas (fase 4) tienen sus propias páginas públicas.
	switch e.TipoRecurso {
	case compartir.RecursoCarpeta:
		s.publicoCarpetaRaiz(w, r, e)
		return
	case compartir.RecursoFichero:
		s.publicoFicheroRaiz(w, r, e)
		return
	}

	base := s.prefijo(r) + "/c/" + e.Token
	if e.TipoRecurso == compartir.RecursoFoto {
		f, _ := fotos.ObtenerCualquiera(r.Context(), s.bd, e.RecursoID)
		if f == nil || f.Borrado { // N-14: foto del enlace ahora en la papelera → no existe
			http.NotFound(w, r)
			return
		}
		s.render(w, r, "publico_foto.html", map[string]any{
			"Titulo":         e.Titulo,
			"Base":           base,
			"FotoID":         f.ID,
			"EsVideo":        f.Tipo == "video",
			"PuedeDescargar": e.PuedeDescargar(),
			"Publico":        true,
		})
		return
	}

	lista, err := compartir.FotosDeAlbum(r.Context(), s.bd, e.RecursoID)
	if err != nil {
		s.registro.Error("fotos de álbum público", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "publico_album.html", map[string]any{
		"Titulo":         e.Titulo,
		"Base":           base,
		"Fotos":          lista,
		"NumFotos":       len(lista),
		"PuedeDescargar": e.PuedeDescargar(),
		"Publico":        true,
	})
}

// publicoPedirClave pinta la pantalla de contraseña del enlace.
func (s *Servidor) publicoPedirClave(w http.ResponseWriter, r *http.Request, e *compartir.EnlacePublico, errMsg string) {
	s.render(w, r, "publico_clave.html", map[string]any{
		"Titulo": "Protegido con contraseña",
		"Base":   s.prefijo(r) + "/c/" + e.Token,
		"Error":  errMsg,
	})
}

// publicoClaveHandler comprueba la contraseña del enlace (con freno de intentos) y, si acierta,
// deja una cookie que evita volver a pedirla en cada foto.
func (s *Servidor) publicoClaveHandler(w http.ResponseWriter, r *http.Request) {
	s.cabecerasPublicas(w)
	e := s.enlaceDeRuta(w, r)
	if e == nil {
		return
	}
	ip := ipCliente(r)
	// Freno por IP Y por ENLACE (N-16): así no se puede probar contraseñas sin fin ni cambiando de
	// IP (tope por enlace) ni contra muchos enlaces desde una IP (tope por IP).
	claveIP := "clavepub:ip:" + ip
	claveEnlace := "clavepub:enlace:" + strconv.FormatInt(e.ID, 10)
	if ok, falta := s.frenoClavePublica.Permitido(claveIP); !ok {
		s.publicoPedirClave(w, r, e, "Demasiados intentos. Prueba otra vez dentro de "+redondearMin(falta)+".")
		return
	}
	if ok, falta := s.frenoClavePublica.Permitido(claveEnlace); !ok {
		s.publicoPedirClave(w, r, e, "Demasiados intentos con este enlace. Prueba otra vez dentro de "+redondearMin(falta)+".")
		return
	}
	_ = r.ParseForm()
	if !compartir.ComprobarClave(e, r.PostForm.Get("clave")) {
		s.frenoClavePublica.Fallo(claveIP)
		s.frenoClavePublica.Fallo(claveEnlace)
		s.registro.Info("enlace público: contraseña incorrecta", "ip", ip, "enlace", e.ID)
		s.publicoPedirClave(w, r, e, "Contraseña incorrecta.")
		return
	}
	s.frenoClavePublica.Exito(claveIP)
	s.frenoClavePublica.Exito(claveEnlace)
	http.SetCookie(w, &http.Cookie{
		Name:     cookieClavePublica(e.ID),
		Value:    compartir.SecretoCookie(e),
		Path:     s.prefijo(r) + "/c/" + e.Token,
		HttpOnly: true,
		Secure:   esHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int((12 * time.Hour).Seconds()),
	})
	http.Redirect(w, r, s.prefijo(r)+"/c/"+e.Token, http.StatusSeeOther)
}

// --- Medios del enlace (miniatura y descarga), siempre SIN EXIF ------------------------------

// publicoAcceso resuelve el enlace, comprueba la contraseña (cookie) y que la foto pedida
// pertenece de verdad a lo compartido. Devuelve el enlace y la foto, o nil tras responder.
func (s *Servidor) publicoAcceso(w http.ResponseWriter, r *http.Request) (*compartir.EnlacePublico, *fotos.Foto) {
	s.cabecerasPublicas(w)
	if ok, _ := s.frenoPublico.Permitido("pub:" + ipCliente(r)); !ok {
		http.Error(w, "Demasiadas peticiones, prueba en un momento.", http.StatusTooManyRequests)
		return nil, nil
	}
	e := s.enlaceDeRuta(w, r)
	if e == nil {
		return nil, nil
	}
	if !s.claveResuelta(r, e) {
		http.NotFound(w, r) // sin contraseña resuelta, ni existe para esta persona
		return nil, nil
	}
	fotoID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	// La foto tiene que estar DENTRO de lo compartido (el álbum del enlace, o ser la foto del
	// enlace). Si no, 404 (no se puede «saltar» a otras fotos del dueño cambiando el id).
	permitida := false
	if e.TipoRecurso == compartir.RecursoFoto {
		permitida = fotoID == e.RecursoID
	} else {
		permitida = compartir.FotoEnAlbumPublico(r.Context(), s.bd, e.RecursoID, fotoID)
	}
	if !permitida {
		http.NotFound(w, r)
		return nil, nil
	}
	f, _ := fotos.ObtenerCualquiera(r.Context(), s.bd, fotoID)
	if f == nil || f.Borrado {
		// N-14: una foto en la PAPELERA no se sirve ni por la URL directa (/c/TOKEN/m|ver|d/ID),
		// aunque la lista de la página ya la oculte. 404 uniforme, como si no existiera.
		http.NotFound(w, r)
		return nil, nil
	}
	return e, f
}

// publicoMiniaturaHandler sirve una miniatura (siempre JPEG) LIMPIA de EXIF.
func (s *Servidor) publicoMiniaturaHandler(w http.ResponseWriter, r *http.Request) {
	_, f := s.publicoAcceso(w, r)
	if f == nil {
		return
	}
	tam := r.URL.Query().Get("t")
	if tam != cola.TamGrande {
		tam = cola.TamRejilla
	}
	ruta := cola.RutaMini(s.cfg.RutaMiniaturas, f.Hash, tam)
	datos, err := os.ReadFile(ruta)
	if err != nil || f.MiniEstado != "hecha" {
		s.miniaturaProvisional(w, f)
		return
	}
	limpio, ok := limpia.LimpiarBytesImagen(datos) // las miniaturas son JPEG → se limpia en Go
	if !ok {
		limpio = datos // si por lo que sea no se pudo, caemos al original de la miniatura
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(limpio)
}

// publicoDescargarHandler sirve el ORIGINAL (o vídeo) LIMPIO de EXIF, solo si el enlace permite
// descargar.
func (s *Servidor) publicoDescargarHandler(w http.ResponseWriter, r *http.Request) {
	e, f := s.publicoAcceso(w, r)
	if f == nil {
		return
	}
	if !e.PuedeDescargar() {
		http.Error(w, "este enlace solo permite ver, no descargar", http.StatusForbidden)
		return
	}
	// N-15: tope por IP MUCHO más bajo para las descargas (trabajo caro), y servido por caché +
	// semáforo para no tumbar la Pi con varias descargas a la vez.
	if !s.permisoDescargaPublica(w, r) {
		return
	}
	nombre := nombreSeguro(f.NombreOriginal)
	if nombre == "" {
		nombre = "medio-" + itoa(int(f.ID))
	}
	tipo := "img"
	if f.Tipo == "video" {
		tipo = "vid"
	}
	s.servirLimpioCacheado(w, r, tipo, f.Hash, f.Ruta, f.Mime, nombre, true)
}

// permisoDescargaPublica aplica el freno por IP de las descargas públicas (N-15). Devuelve false
// (y ya ha respondido 429) si se pasa del tope. Cuenta esta descarga para el tope.
func (s *Servidor) permisoDescargaPublica(w http.ResponseWriter, r *http.Request) bool {
	clave := "pubdesc:" + ipCliente(r)
	if ok, falta := s.frenoPublicoDescarga.Permitido(clave); !ok {
		http.Error(w, "Demasiadas descargas desde tu conexión. Prueba otra vez dentro de "+redondearMin(falta)+".",
			http.StatusTooManyRequests)
		return false
	}
	s.frenoPublicoDescarga.Fallo(clave) // cada descarga cuenta para el tope por minuto
	return true
}

// publicoVerHandler sirve la versión grande para mirar en línea (sin descargar), LIMPIA de EXIF.
// Es la miniatura «grande» (ya reducida); no entrega el original a quien solo tiene permiso de ver.
func (s *Servidor) publicoVerHandler(w http.ResponseWriter, r *http.Request) {
	// Reutiliza la miniatura grande, que ya va limpia. La query ?t=grande la fuerza.
	q := r.URL.Query()
	q.Set("t", cola.TamGrande)
	r.URL.RawQuery = q.Encode()
	s.publicoMiniaturaHandler(w, r)
}
