// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Servidor CardDAV (contactos) y CalDAV (calendario). Fase 5b.
//
// Implementa lo esencial del estándar para que el iPhone sincronice sin instalar nada y Android lo
// haga con DAVx5: descubrimiento (.well-known), PROPFIND, REPORT (sync-collection, multiget,
// query), OPTIONS, GET/PUT/DELETE de .vcf/.ics con ETag e If-Match/If-None-Match, y PROPPATCH
// (aceptado sin guardar). Cada usuario ve SOLO sus libretas y calendarios (aislamiento total).
//
// Autenticación: HTTP Basic SOLO sobre HTTPS, con las credenciales de la nube o —lo habitual con
// 2FA— una CONTRASEÑA DE APLICACIÓN (DAVx5 y el iPhone no saben hacer TOTP). Freno de fuerza bruta
// por IP y por cuenta (fail-open), y una pequeña caché en memoria para no rehashear en cada
// petición (los clientes sincronizan muy a menudo).
package servidor

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"time"

	"hispanube/internal/agenda"
	"hispanube/internal/ajustes"
	"hispanube/internal/contrasenasapp"
	"hispanube/internal/usuarios"
)

// Topes de la agenda (N-22): tamaño por objeto y número de objetos por usuario, para que nadie
// (ni con una contraseña de aplicación) hinche la base SQLite subiendo vCard/iCal sin fin.
const topeObjetoAgenda = 256 << 10 // 256 KiB por vCard/evento
const maxObjetosAgenda = 20000     // contactos + eventos por usuario

// --- Caché de autenticación DAV --------------------------------------------------------------

type entradaDAVCache struct {
	usuarioID int64
	expira    time.Time
}

func claveCacheDAV(usuario, contrasena string) string {
	suma := sha256.Sum256([]byte(usuario + "\x00" + contrasena))
	return hex.EncodeToString(suma[:])
}

func (s *Servidor) davCacheMirar(clave string) (int64, bool) {
	s.davCacheMu.Lock()
	defer s.davCacheMu.Unlock()
	e, ok := s.davCache[clave]
	if !ok || time.Now().After(e.expira) {
		if ok {
			delete(s.davCache, clave)
		}
		return 0, false
	}
	return e.usuarioID, true
}

func (s *Servidor) davCacheGuardar(clave string, usuarioID int64) {
	s.davCacheMu.Lock()
	defer s.davCacheMu.Unlock()
	if len(s.davCache) > 500 { // tope: no crecer sin límite
		s.davCache = map[string]entradaDAVCache{}
	}
	s.davCache[clave] = entradaDAVCache{usuarioID: usuarioID, expira: time.Now().Add(2 * time.Minute)}
}

// davCacheLimpiar vacía la caché de autenticación DAV. Se llama al revocar una contraseña de
// aplicación (o cambiar credenciales) para que el corte sea inmediato, sin esperar a que caduque.
func (s *Servidor) davCacheLimpiar() {
	s.davCacheMu.Lock()
	s.davCache = map[string]entradaDAVCache{}
	s.davCacheMu.Unlock()
}

// davCacheLimpiarUsuario quita de la caché DAV solo las entradas de un usuario (al deshabilitar su
// cuenta o cambiarle la contraseña): el corte es inmediato sin molestar a los demás usuarios.
func (s *Servidor) davCacheLimpiarUsuario(usuarioID int64) {
	s.davCacheMu.Lock()
	for k, e := range s.davCache {
		if e.usuarioID == usuarioID {
			delete(s.davCache, k)
		}
	}
	s.davCacheMu.Unlock()
}

// --- Autenticación ----------------------------------------------------------------------------

func (s *Servidor) pedirAuthDAV(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="Hispa Nube"`)
	http.Error(w, "Necesitas usuario y contraseña (o una contraseña de aplicación).", http.StatusUnauthorized)
}

// autenticarDAV comprueba el Basic Auth. Devuelve el usuario y true si vale; si no, YA ha escrito
// la respuesta (401/403/429) y devuelve false.
func (s *Servidor) autenticarDAV(w http.ResponseWriter, r *http.Request) (*usuarios.Usuario, bool) {
	// CardDAV/CalDAV SOLO sobre HTTPS (nunca mandar credenciales en claro).
	if !esHTTPS(r) {
		http.Error(w, "CardDAV/CalDAV solo está disponible por HTTPS.", http.StatusForbidden)
		return nil, false
	}
	usuario, contrasena, ok := r.BasicAuth()
	if !ok || usuario == "" {
		s.pedirAuthDAV(w)
		return nil, false
	}
	ctx := r.Context()
	ip := ipCliente(r)
	clave := claveCacheDAV(usuario, contrasena)

	// Camino rápido: ya verificada hace poco (evita rehashear en cada sincronización).
	if uid, hay := s.davCacheMirar(clave); hay {
		if u, _ := usuarios.ObtenerPorID(ctx, s.bd, uid); u != nil && u.Habilitado {
			return u, true
		}
	}

	// Freno de fuerza bruta (igual que el login web).
	if okf, _ := s.frenoIP.Permitido(ip); !okf {
		http.Error(w, "Demasiados intentos. Prueba más tarde.", http.StatusTooManyRequests)
		return nil, false
	}
	if okf, _ := s.frenoCuenta.Permitido("dav:" + strings.ToLower(usuario) + "|" + ip); !okf {
		http.Error(w, "Demasiados intentos. Prueba más tarde.", http.StatusTooManyRequests)
		return nil, false
	}

	u, err := usuarios.ObtenerPorUsuario(ctx, s.bd, usuario)
	if err != nil {
		s.registro.Error("DAV: buscar usuario", "error", err)
	}

	valido := false
	switch {
	case u == nil:
		// Verificación de relleno para tardar lo mismo exista o no el usuario.
		_, _ = usuarios.VerificarContrasena(usuarios.HashRelleno(), contrasena)
	case contrasenasapp.Verificar(ctx, s.bd, u.ID, contrasena):
		// Contraseña de aplicación: siempre válida para DAV (es justo para esto).
		valido = true
	case !u.TotpActivo && !ajustes.Bool(ctx, s.bd, ajustes.Exigir2FA):
		// Sin 2FA: también vale la contraseña normal de la cuenta.
		v, _ := usuarios.VerificarContrasena(u.Hash, contrasena)
		valido = v
	default:
		// Con 2FA activo: la contraseña normal NO entra por DAV; hay que usar una de aplicación.
		_, _ = usuarios.VerificarContrasena(u.Hash, contrasena)
	}

	if u == nil || !valido {
		s.frenoIP.Fallo(ip)
		s.frenoCuenta.Fallo("dav:" + strings.ToLower(usuario) + "|" + ip)
		s.registro.Info("DAV acceso fallido", "ip", ip, "usuario", usuarioParaRegistro(usuario, u != nil))
		s.pedirAuthDAV(w)
		return nil, false
	}
	if !u.Habilitado {
		http.Error(w, "Esta cuenta está deshabilitada.", http.StatusForbidden)
		return nil, false
	}
	s.frenoIP.Acierto(ip)
	s.frenoCuenta.Exito("dav:" + strings.ToLower(usuario) + "|" + ip)
	s.davCacheGuardar(clave, u.ID)
	return u, true
}

// --- Descubrimiento ---------------------------------------------------------------------------

// bienConocidoHandler responde a /.well-known/carddav y /.well-known/caldav con una redirección a
// la raíz DAV (RFC 6764): así el iPhone encuentra todo solo con el nombre del servidor.
func (s *Servidor) bienConocidoHandler(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, s.prefijo(r)+"/dav/", http.StatusMovedPermanently)
}

// --- Enrutado DAV -----------------------------------------------------------------------------

type rutaDAV struct {
	tipo    string // raiz, principal, home-co, home-ca, libreta, calendario, contacto, evento, desconocido
	usuario string
	slug    string
	fichero string
}

func parsearRutaDAV(path string) rutaDAV {
	resto := strings.TrimPrefix(path, "/dav")
	resto = strings.TrimPrefix(resto, "/")
	var seg []string
	for _, p := range strings.Split(resto, "/") {
		if p != "" {
			seg = append(seg, p)
		}
	}
	switch {
	case len(seg) == 0:
		return rutaDAV{tipo: "raiz"}
	case seg[0] == "p" && len(seg) == 2:
		return rutaDAV{tipo: "principal", usuario: seg[1]}
	case seg[0] == "co" && len(seg) == 2:
		return rutaDAV{tipo: "home-co", usuario: seg[1]}
	case seg[0] == "co" && len(seg) == 3:
		return rutaDAV{tipo: "libreta", usuario: seg[1], slug: seg[2]}
	case seg[0] == "co" && len(seg) == 4:
		return rutaDAV{tipo: "contacto", usuario: seg[1], slug: seg[2], fichero: seg[3]}
	case seg[0] == "ca" && len(seg) == 2:
		return rutaDAV{tipo: "home-ca", usuario: seg[1]}
	case seg[0] == "ca" && len(seg) == 3:
		return rutaDAV{tipo: "calendario", usuario: seg[1], slug: seg[2]}
	case seg[0] == "ca" && len(seg) == 4:
		return rutaDAV{tipo: "evento", usuario: seg[1], slug: seg[2], fichero: seg[3]}
	}
	return rutaDAV{tipo: "desconocido"}
}

// davHandler es el punto de entrada de /dav/... Enruta por método y por tipo de recurso.
func (s *Servidor) davHandler(w http.ResponseWriter, r *http.Request) {
	// OPTIONS se puede responder sin autenticar (solo anuncia capacidades); algunos clientes lo
	// mandan antes de dar credenciales.
	if r.Method == "OPTIONS" {
		s.davOpciones(w)
		return
	}
	u, ok := s.autenticarDAV(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if err := agenda.AsegurarColecciones(ctx, s.bd, u.ID); err != nil {
		s.registro.Error("DAV: asegurar colecciones", "error", err)
	}

	rd := parsearRutaDAV(r.URL.Path)
	// Aislamiento: el usuario de la ruta debe ser el autenticado (si la ruta lleva usuario).
	if rd.usuario != "" && !strings.EqualFold(rd.usuario, u.Usuario) {
		http.Error(w, "no encontrado", http.StatusNotFound)
		return
	}
	base := s.prefijo(r) + "/dav"

	switch r.Method {
	case "PROPFIND":
		s.davPropfind(w, r, u, rd, base)
	case "REPORT":
		s.davReport(w, r, u, rd, base)
	case "GET", "HEAD":
		s.davGet(w, r, u, rd)
	case "PUT":
		s.davPut(w, r, u, rd)
	case "DELETE":
		s.davDelete(w, r, u, rd)
	case "PROPPATCH":
		s.davProppatch(w, r, rd, base)
	case "MKCOL", "MKCALENDAR":
		// Las colecciones por defecto ya existen; no dejamos crear más por ahora.
		http.Error(w, "no permitido", http.StatusMethodNotAllowed)
	default:
		http.Error(w, "método no soportado", http.StatusMethodNotAllowed)
	}
}

func (s *Servidor) davOpciones(w http.ResponseWriter) {
	w.Header().Set("DAV", "1, 2, 3, addressbook, calendar-access")
	w.Header().Set("Allow", "OPTIONS, GET, HEAD, PUT, DELETE, PROPFIND, PROPPATCH, REPORT")
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(http.StatusOK)
}

// escribir207 manda un cuerpo multistatus con el código 207.
func escribir207(w http.ResponseWriter, cuerpo string) {
	w.Header().Set("Content-Type", `application/xml; charset="utf-8"`)
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = io.WriteString(w, cuerpo)
}
