// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete sesiones: sesiones de acceso guardadas en la base de datos. La cookie del navegador
// lleva un identificador aleatorio y opaco; en la base NO se guarda ese valor en claro, solo su
// sha256 (como las fichas de la app): quien lea la base no obtiene sesiones vivas (R-1). Para la
// pantalla «Mis dispositivos y sesiones» cada sesión tiene un IDENTIFICADOR PÚBLICO (un prefijo del
// hash) con el que se lista y se cierra, de modo que el valor de la cookie nunca aparece en el
// HTML, ni en una URL, ni en el registro.
package sesiones

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Duracion es cuánto vale una sesión sin usarse (se renueva en cada visita).
const Duracion = 30 * 24 * time.Hour // un mes

// DuracionApp es cuánto vale una sesión abierta con un pase de la app (W-1). Es corta y NO se
// renueva con el uso: a las 12 horas caduca y hay que volver a entrar (desde la app o con la
// contraseña). Quien solo tiene el móvil no se queda con una sesión web de un mes.
const DuracionApp = 12 * time.Hour

// De dónde viene una sesión.
const (
	OrigenWeb = "web" // usuario y contraseña (y segundo factor, si lo hay) en la propia web
	OrigenApp = "app" // pase de la app: no se ha escrito la contraseña en este navegador
)

// largoPublico es cuántos caracteres hex del hash forman el identificador público de la sesión.
// 16 hex = 64 bits: único de sobra entre las pocas sesiones de una persona, y como es un trozo del
// HASH (no del valor de la cookie) no sirve para suplantar a nadie aunque se vea.
const largoPublico = 16

// Sesion es una sesión activa ya resuelta.
type Sesion struct {
	UsuarioID int64
	Origen    string // OrigenWeb u OrigenApp
}

// DesdeApp dice si la sesión se abrió con un pase de la app (sin escribir la contraseña).
func (s *Sesion) DesdeApp() bool { return s != nil && s.Origen == OrigenApp }

// Resumen es una sesión para listarla en «Mis dispositivos». Publico es el identificador con el
// que el usuario la cierra; NUNCA es el valor de la cookie.
type Resumen struct {
	Publico  string
	Creada   string
	Vista    string
	DesdeApp bool   // abierta con un pase de la app
	Expira   string // cuándo caduca (solo interesa en las de la app, que no se renuevan)
}

// hashID devuelve el sha256 (hex) del valor de la cookie. Es lo único que viaja a la base.
func hashID(valorCookie string) string {
	suma := sha256.Sum256([]byte(valorCookie))
	return hex.EncodeToString(suma[:])
}

// publicoDe recorta el hash a su identificador público.
func publicoDe(hash string) string {
	if len(hash) >= largoPublico {
		return hash[:largoPublico]
	}
	return hash
}

// PublicoDeCookie da el identificador público de la sesión de una cookie (para marcar «este
// dispositivo» y para saber si la que se cierra es la actual), sin exponer la cookie.
func PublicoDeCookie(valorCookie string) string {
	if valorCookie == "" {
		return ""
	}
	return publicoDe(hashID(valorCookie))
}

// idAleatorio genera el valor OPACO de la cookie (256 bits, base64 url-safe).
func idAleatorio() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Crear abre una sesión nueva para el usuario y devuelve el VALOR DE LA COOKIE (en claro, para
// ponerla en el navegador). En la base solo se guarda su sha256.
func Crear(ctx context.Context, bd *sql.DB, usuarioID int64) (string, error) {
	return crear(ctx, bd, usuarioID, OrigenWeb, Duracion, false)
}

// CrearDesdeApp abre una sesión para quien llega con un pase de la app (W-1): queda marcada como
// «desde la app», dura DuracionApp y no se renueva. Lleva pendiente el saludo de «Mis fotos» (W-2).
func CrearDesdeApp(ctx context.Context, bd *sql.DB, usuarioID int64) (string, error) {
	return crear(ctx, bd, usuarioID, OrigenApp, DuracionApp, true)
}

func crear(ctx context.Context, bd *sql.DB, usuarioID int64, origen string, dura time.Duration, saludo bool) (string, error) {
	valor, err := idAleatorio()
	if err != nil {
		return "", fmt.Errorf("generar id de sesión: %w", err)
	}
	expira := time.Now().UTC().Add(dura).Format(time.RFC3339)
	pendiente := 0
	if saludo {
		pendiente = 1
	}
	_, err = bd.ExecContext(ctx,
		`INSERT INTO sesiones (id, usuario_id, expira, origen, saludo) VALUES (?, ?, ?, ?, ?)`,
		hashID(valor), usuarioID, expira, origen, pendiente)
	if err != nil {
		return "", fmt.Errorf("guardar sesión: %w", err)
	}
	return valor, nil
}

// Obtener devuelve la sesión (buscando por el HASH de la cookie) si existe y no ha caducado. Las
// sesiones normales renuevan su caducidad en cada visita (sesión deslizante); las abiertas desde
// la app NO: caducan a su hora, se usen o no (W-1). Devuelve (nil, nil) si no vale.
func Obtener(ctx context.Context, bd *sql.DB, valorCookie string) (*Sesion, error) {
	if valorCookie == "" {
		return nil, nil
	}
	h := hashID(valorCookie)
	var s Sesion
	var expira string
	err := bd.QueryRowContext(ctx,
		`SELECT usuario_id, expira, origen FROM sesiones WHERE id = ?`, h).
		Scan(&s.UsuarioID, &expira, &s.Origen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t, err := time.Parse(time.RFC3339, expira)
	if err == nil && time.Now().After(t) {
		_, _ = bd.ExecContext(ctx, `DELETE FROM sesiones WHERE id = ?`, h) // caducada: fuera
		return nil, nil
	}
	if s.Origen == OrigenApp {
		// Desde la app: solo se apunta la última visita; la caducidad NO se toca. Y si la fecha no
		// se pudiera leer, la sesión no vale (nunca una sesión de la app sin caducidad).
		if err != nil {
			_, _ = bd.ExecContext(ctx, `DELETE FROM sesiones WHERE id = ?`, h)
			return nil, nil
		}
		_, _ = bd.ExecContext(ctx,
			`UPDATE sesiones SET vista = strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE id = ?`, h)
		return &s, nil
	}
	// Renovar (sesión deslizante). Si falla, no es grave: la sesión sigue valiendo.
	nueva := time.Now().UTC().Add(Duracion).Format(time.RFC3339)
	_, _ = bd.ExecContext(ctx,
		`UPDATE sesiones SET vista = strftime('%Y-%m-%dT%H:%M:%SZ','now'), expira = ? WHERE id = ?`,
		nueva, h)
	return &s, nil
}

// TomarSaludo dice si esta sesión tiene pendiente el saludo «Has entrado como … desde la app» y lo
// da por enseñado: devuelve true UNA sola vez por cada entrada desde la app (W-2).
func TomarSaludo(ctx context.Context, bd *sql.DB, valorCookie string) bool {
	if valorCookie == "" {
		return false
	}
	res, err := bd.ExecContext(ctx,
		`UPDATE sesiones SET saludo = 0 WHERE id = ? AND saludo = 1`, hashID(valorCookie))
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

// PonerSaludo deja pendiente el saludo en una sesión que ya existía (se ha vuelto a entrar desde
// la app en un navegador que ya tenía abierta esa misma cuenta).
func PonerSaludo(ctx context.Context, bd *sql.DB, valorCookie string) {
	if valorCookie == "" {
		return
	}
	_, _ = bd.ExecContext(ctx, `UPDATE sesiones SET saludo = 1 WHERE id = ?`, hashID(valorCookie))
}

// Borrar cierra (elimina) una sesión por el valor de su cookie.
func Borrar(ctx context.Context, bd *sql.DB, valorCookie string) error {
	if valorCookie == "" {
		return nil
	}
	_, err := bd.ExecContext(ctx, `DELETE FROM sesiones WHERE id = ?`, hashID(valorCookie))
	return err
}

// ListarDeUsuario devuelve las sesiones vigentes del usuario (la más reciente primero), con su
// identificador PÚBLICO (nunca el valor de la cookie), para la página «Mis dispositivos / sesiones».
func ListarDeUsuario(ctx context.Context, bd *sql.DB, usuarioID int64) ([]Resumen, error) {
	filas, err := bd.QueryContext(ctx,
		`SELECT substr(id,1,?), creada, vista, origen, expira FROM sesiones WHERE usuario_id = ? ORDER BY vista DESC`,
		largoPublico, usuarioID)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var out []Resumen
	for filas.Next() {
		var r Resumen
		var origen string
		if err := filas.Scan(&r.Publico, &r.Creada, &r.Vista, &origen, &r.Expira); err != nil {
			return nil, err
		}
		r.DesdeApp = origen == OrigenApp
		out = append(out, r)
	}
	return out, filas.Err()
}

// BorrarDeUsuario cierra TODAS las sesiones de un usuario (al deshabilitar la cuenta, al cambiar
// la contraseña o al pulsar «cerrar todas las sesiones»).
func BorrarDeUsuario(ctx context.Context, bd *sql.DB, usuarioID int64) error {
	_, err := bd.ExecContext(ctx, `DELETE FROM sesiones WHERE usuario_id = ?`, usuarioID)
	return err
}

// BorrarDeUsuarioExceptoActual cierra todas las sesiones del usuario MENOS la de este navegador
// (se pasa el valor de su cookie; solo se usa su hash): «cerrar las demás sesiones».
func BorrarDeUsuarioExceptoActual(ctx context.Context, bd *sql.DB, usuarioID int64, valorCookieActual string) error {
	_, err := bd.ExecContext(ctx,
		`DELETE FROM sesiones WHERE usuario_id = ? AND id <> ?`, usuarioID, hashID(valorCookieActual))
	return err
}

// BorrarUnaPublica cierra una sesión del usuario por su identificador PÚBLICO (el que se enseña en
// la web). Comprueba que sea del propio usuario. El público es hex; se ignora cualquier otra cosa.
func BorrarUnaPublica(ctx context.Context, bd *sql.DB, usuarioID int64, publico string) error {
	publico = strings.ToLower(strings.TrimSpace(publico))
	if !esHex(publico) || len(publico) == 0 || len(publico) > largoPublico {
		return nil
	}
	_, err := bd.ExecContext(ctx,
		`DELETE FROM sesiones WHERE usuario_id = ? AND substr(id,1,?) = ?`, usuarioID, len(publico), publico)
	return err
}

func esHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// LimpiarCaducadas borra las sesiones que ya caducaron (mantenimiento periódico).
func LimpiarCaducadas(ctx context.Context, bd *sql.DB) error {
	_, err := bd.ExecContext(ctx,
		`DELETE FROM sesiones WHERE expira < ?`, time.Now().UTC().Format(time.RFC3339))
	return err
}
