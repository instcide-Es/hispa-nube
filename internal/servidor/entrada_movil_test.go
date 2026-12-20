// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package servidor

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hispanube/internal/basedatos"
	"hispanube/internal/config"
	"hispanube/internal/sesiones"
	"hispanube/internal/tokensapp"
	"hispanube/internal/totp"
	"hispanube/internal/usuarios"
)

const clavePrueba = "Clave-de-prueba-2026-xz"

// nubePrueba es un servidor entero (base nueva y migrada) para probar por HTTP, como tras nginx.
type nubePrueba struct {
	t   *testing.T
	bd  *sql.DB
	h   http.Handler
	dir string
}

func nuevaNubePrueba(t *testing.T) *nubePrueba {
	t.Helper()
	dir := t.TempDir()
	bd, err := basedatos.Abrir(filepath.Join(dir, "prueba.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bd.Close() })
	registro := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := basedatos.Migrar(context.Background(), bd, registro); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		RutaBD: filepath.Join(dir, "prueba.db"), RutaDatos: dir,
		RutaOriginales: filepath.Join(dir, "o"), RutaMiniaturas: filepath.Join(dir, "m"),
		RutaArchivos: filepath.Join(dir, "a"), TrabajadoresMiniaturas: 1,
	}
	return &nubePrueba{t: t, bd: bd, h: Nuevo(cfg, bd, registro).Manejador(), dir: dir}
}

// usuario crea una cuenta y una ficha de app (como un móvil ya emparejado).
func (n *nubePrueba) usuario(nombre string, admin bool) (id int64, ficha string) {
	n.t.Helper()
	ctx := context.Background()
	if err := usuarios.Crear(ctx, n.bd, nombre, "Persona "+nombre, clavePrueba, admin); err != nil {
		n.t.Fatal(err)
	}
	u, err := usuarios.ObtenerPorUsuario(ctx, n.bd, nombre)
	if err != nil || u == nil {
		n.t.Fatal("no se creó el usuario", err)
	}
	ficha, err = tokensapp.Crear(ctx, n.bd, u.ID, "Móvil de prueba")
	if err != nil {
		n.t.Fatal(err)
	}
	return u.ID, ficha
}

// navegador guarda las cookies entre peticiones, como un navegador de verdad.
type navegador struct {
	n       *nubePrueba
	cookies map[string]string
}

func (n *nubePrueba) navegador() *navegador {
	return &navegador{n: n, cookies: map[string]string{cookieCSRF: strings.Repeat("c", 43)}}
}

func (b *navegador) pedir(metodo, ruta string, form url.Values, cabeceras map[string]string) *http.Response {
	b.n.t.Helper()
	var cuerpo io.Reader
	if form != nil {
		form.Set("_csrf", b.cookies[cookieCSRF])
		cuerpo = strings.NewReader(form.Encode())
	}
	r := httptest.NewRequest(metodo, ruta, cuerpo)
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("X-Real-IP", "203.0.113.7")
	for k, v := range cabeceras {
		r.Header.Set(k, v)
	}
	for k, v := range b.cookies {
		r.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	w := httptest.NewRecorder()
	b.n.h.ServeHTTP(w, r)
	resp := w.Result()
	for _, c := range resp.Cookies() {
		if c.MaxAge < 0 || c.Value == "" {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c.Value
		}
	}
	return resp
}

func cuerpoDe(r *http.Response) string {
	b, _ := io.ReadAll(r.Body)
	return string(b)
}

// pase pide a la API (con la ficha de la app) un pase de un solo uso.
func (n *nubePrueba) pase(ficha string) string {
	n.t.Helper()
	resp := n.navegador().pedir("POST", "/api/v1/web-entrada", nil, map[string]string{"Authorization": "Bearer " + ficha})
	if resp.StatusCode != 200 {
		n.t.Fatalf("web-entrada: %d %s", resp.StatusCode, cuerpoDe(resp))
	}
	var j struct{ Codigo string }
	_ = json.NewDecoder(resp.Body).Decode(&j)
	if len(j.Codigo) < 40 {
		n.t.Fatal("pase corto")
	}
	return j.Codigo
}

func (n *nubePrueba) filaSesion(valorCookie string) (origen, expira string) {
	n.t.Helper()
	pub := sesiones.PublicoDeCookie(valorCookie)
	err := n.bd.QueryRow(`SELECT origen, expira FROM sesiones WHERE substr(id,1,16) = ?`, pub).Scan(&origen, &expira)
	if err != nil {
		n.t.Fatal("no está la sesión: ", err)
	}
	return
}

func esperaRedireccion(t *testing.T, resp *http.Response, destino string) {
	t.Helper()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != destino {
		t.Fatalf("se esperaba 303 a %s; llegó %d a %q", destino, resp.StatusCode, resp.Header.Get("Location"))
	}
}

// W-1 (a, b, d) y W-2: la sesión que sale de un pase de la app es corta, no se renueva, no entra
// en lo delicado sin la contraseña, deja aviso y saluda una vez.
func TestPaseDeLaAppDaUnaSesionLimitada(t *testing.T) {
	n := nuevaNubePrueba(t)
	id, ficha := n.usuario("jefa", true)
	b := n.navegador()

	resp := b.pedir("GET", "/entrar-movil?codigo="+n.pase(ficha), nil, nil)
	esperaRedireccion(t, resp, "/fotos")
	var cookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == cookieSesion {
			cookie = c
		}
	}
	if cookie == nil || cookie.MaxAge != 12*3600 || !cookie.HttpOnly || !cookie.Secure {
		t.Fatalf("cookie de sesión de la app incorrecta: %+v", cookie)
	}

	// (a) marcada «app», caduca a las 12 h y NO se renueva con el uso.
	origen, expira := n.filaSesion(cookie.Value)
	if origen != sesiones.OrigenApp {
		t.Fatalf("origen = %q; se esperaba app", origen)
	}
	cad, _ := time.Parse(time.RFC3339, expira)
	if falta := time.Until(cad); falta < 11*time.Hour+50*time.Minute || falta > 12*time.Hour+time.Minute {
		t.Fatalf("caduca en %v; se esperaban 12 h", falta)
	}
	// Se acerca la caducidad a mano para ver que usarla no la devuelve a 12 h.
	pronto := time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339)
	if _, err := n.bd.Exec(`UPDATE sesiones SET expira = ? WHERE origen = 'app'`, pronto); err != nil {
		t.Fatal(err)
	}

	// W-2: «Mis fotos» saluda UNA vez con el nombre de la cuenta.
	resp = b.pedir("GET", "/fotos", nil, nil)
	if txt := cuerpoDe(resp); resp.StatusCode != 200 || !strings.Contains(txt, "Has entrado como <strong>Persona jefa</strong> desde la app") {
		t.Fatalf("/fotos no saluda (estado %d)", resp.StatusCode)
	}
	if txt := cuerpoDe(b.pedir("GET", "/fotos", nil, nil)); strings.Contains(txt, "desde la app") {
		t.Fatal("el saludo sale más de una vez")
	}

	// Lo de todos los días sí funciona.
	for _, ruta := range []string{"/api/fotos", "/albumes", "/archivos", "/seguridad", "/avisos"} {
		if resp := b.pedir("GET", ruta, nil, nil); resp.StatusCode != 200 {
			t.Fatalf("GET %s con sesión de la app → %d", ruta, resp.StatusCode)
		}
	}
	if _, exp := n.filaSesion(cookie.Value); exp != pronto {
		t.Fatalf("la sesión de la app se ha renovado: %s → %s", pronto, exp)
	}

	// (b) Administración y los cambios de Seguridad piden la contraseña.
	esperaRedireccion(t, b.pedir("GET", "/admin", nil, nil), "/confirmar?volver=%2Fadmin")
	esperaRedireccion(t, b.pedir("GET", "/admin/compartido", nil, nil), "/confirmar?volver=%2Fadmin%2Fcompartido")
	esperaRedireccion(t, b.pedir("GET", "/conectar-movil", nil, nil), "/confirmar?volver=%2Fconectar-movil")
	if resp := b.pedir("GET", "/conectar-movil/qr", nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("QR de emparejar con sesión de la app → %d", resp.StatusCode)
	}
	if resp := b.pedir("GET", "/seguridad/2fa/qr", nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("QR del 2FA con sesión de la app → %d", resp.StatusCode)
	}
	delicadas := map[string]url.Values{
		"/admin/usuarios/crear":              {"usuario": {"intruso"}, "nombre": {"Intruso"}, "contrasena": {clavePrueba}},
		"/admin/usuarios/1/reset":            {"nueva": {clavePrueba + "-2"}},
		"/admin/usuarios/1/admin":            {"admin": {"1"}},
		"/admin/ajustes":                     {"exigir_2fa": {"1"}},
		"/seguridad/app/crear":               {"nombre": {"DAVx5"}},
		"/seguridad/2fa/iniciar":             {},
		"/seguridad/2fa/desactivar":          {"codigo": {"000000"}},
		"/seguridad/contrasena":              {"actual": {clavePrueba}, "nueva": {clavePrueba + "-3"}, "repetir": {clavePrueba + "-3"}},
		"/seguridad/sesiones/cerrar-todas":   {},
		"/seguridad/tokens/1/revocar":        {},
		"/admin/usuarios/1/quitar-2fa":       {},
		"/admin/usuarios/1/eliminar":         {},
		"/seguridad/sesiones/cerrar-otras":   {},
		"/seguridad/app/1/revocar":           {},
		"/admin/compartido/enlace/1/revocar": {},
	}
	for ruta, form := range delicadas {
		resp := b.pedir("POST", ruta, form, nil)
		if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(resp.Header.Get("Location"), "/confirmar?volver=") {
			t.Fatalf("POST %s con sesión de la app → %d %q (debía pedir la contraseña)", ruta, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
	var cuentas, appPass, fichasVivas int
	_ = n.bd.QueryRow(`SELECT COUNT(*) FROM usuarios`).Scan(&cuentas)
	_ = n.bd.QueryRow(`SELECT COUNT(*) FROM contrasenas_app`).Scan(&appPass)
	_ = n.bd.QueryRow(`SELECT COUNT(*) FROM tokens_app WHERE revocado = 0`).Scan(&fichasVivas)
	if cuentas != 1 || appPass != 0 || fichasVivas != 1 {
		t.Fatalf("una acción delicada se ejecutó: cuentas=%d contraseñas de app=%d fichas vivas=%d", cuentas, appPass, fichasVivas)
	}
	if u, _ := usuarios.ObtenerPorID(context.Background(), n.bd, id); u == nil {
		t.Fatal("la cuenta ha desaparecido")
	} else if ok, _ := usuarios.VerificarContrasena(u.Hash, clavePrueba); !ok {
		t.Fatal("la contraseña ha cambiado")
	}

	// (d) El canje queda en los Avisos.
	var aviso string
	_ = n.bd.QueryRow(`SELECT texto FROM avisos WHERE usuario_id = ? AND tipo = 'entrada_app'`, id).Scan(&aviso)
	if !strings.Contains(aviso, "Se ha entrado en la web desde la app (móvil «Móvil de prueba») el ") {
		t.Fatalf("aviso de entrada = %q", aviso)
	}

	// Con la contraseña mal no pasa; bien, la sesión pasa a ser normal y entra en Administración.
	if resp := b.pedir("GET", "/confirmar?volver=/admin", nil, nil); resp.StatusCode != 200 || !strings.Contains(cuerpoDe(resp), `name="contrasena"`) {
		t.Fatal("la pantalla de confirmar no pide la contraseña")
	}
	resp = b.pedir("POST", "/confirmar", url.Values{"contrasena": {"no-es-esta"}, "volver": {"/admin"}}, nil)
	if resp.StatusCode != 200 || !strings.Contains(cuerpoDe(resp), "La contraseña no es correcta") {
		t.Fatalf("contraseña mala → %d", resp.StatusCode)
	}
	esperaRedireccion(t, b.pedir("GET", "/admin", nil, nil), "/confirmar?volver=%2Fadmin")
	// «volver» de fuera no se obedece: siempre es una página nuestra.
	resp = b.pedir("POST", "/confirmar", url.Values{"contrasena": {clavePrueba}, "volver": {"https://malo.example/"}}, nil)
	esperaRedireccion(t, resp, "/seguridad")
	if b.cookies[cookieSesion] == cookie.Value {
		t.Fatal("tras confirmar, la sesión debe ser nueva")
	}
	if origen, _ := n.filaSesion(b.cookies[cookieSesion]); origen != sesiones.OrigenWeb {
		t.Fatalf("tras confirmar, origen = %q", origen)
	}
	var viejas int
	_ = n.bd.QueryRow(`SELECT COUNT(*) FROM sesiones WHERE origen = 'app'`).Scan(&viejas)
	if viejas != 0 {
		t.Fatal("la sesión de la app sigue viva tras confirmar")
	}
	if resp := b.pedir("GET", "/admin", nil, nil); resp.StatusCode != 200 {
		t.Fatalf("/admin tras confirmar → %d", resp.StatusCode)
	}
}

// Una sesión de la app caducada deja de valer aunque se esté usando.
func TestSesionDeLaAppCaduca(t *testing.T) {
	n := nuevaNubePrueba(t)
	_, ficha := n.usuario("ana", false)
	b := n.navegador()
	esperaRedireccion(t, b.pedir("GET", "/entrar-movil?codigo="+n.pase(ficha), nil, nil), "/fotos")
	if resp := b.pedir("GET", "/api/fotos", nil, nil); resp.StatusCode != 200 {
		t.Fatalf("recién entrada → %d", resp.StatusCode)
	}
	ayer := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
	if _, err := n.bd.Exec(`UPDATE sesiones SET expira = ?`, ayer); err != nil {
		t.Fatal(err)
	}
	if resp := b.pedir("GET", "/api/fotos", nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("caducada → %d; se esperaba 401", resp.StatusCode)
	}
	esperaRedireccion(t, b.pedir("GET", "/fotos", nil, nil), "/acceder")
}

// Una sesión normal (con contraseña) sigue como siempre: un mes, renovable y sin trabas.
func TestSesionNormalNoCambia(t *testing.T) {
	n := nuevaNubePrueba(t)
	n.usuario("jefa", true)
	b := n.navegador()
	resp := b.pedir("POST", "/acceder", url.Values{"usuario": {"jefa"}, "contrasena": {clavePrueba}}, nil)
	esperaRedireccion(t, resp, "/fotos")
	valor := b.cookies[cookieSesion]
	if origen, _ := n.filaSesion(valor); origen != sesiones.OrigenWeb {
		t.Fatalf("origen = %q", origen)
	}
	pronto := time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339)
	_, _ = n.bd.Exec(`UPDATE sesiones SET expira = ?`, pronto)
	if txt := cuerpoDe(b.pedir("GET", "/fotos", nil, nil)); strings.Contains(txt, "desde la app") {
		t.Fatal("una sesión normal no debe saludar como si viniera de la app")
	}
	if _, exp := n.filaSesion(valor); exp == pronto {
		t.Fatal("la sesión normal ya no se renueva")
	}
	if resp := b.pedir("GET", "/admin", nil, nil); resp.StatusCode != 200 {
		t.Fatalf("/admin con sesión normal → %d", resp.StatusCode)
	}
	// Y un pase canjeado en un navegador que ya tiene la sesión normal de esa cuenta no la rebaja.
	u, _ := usuarios.ObtenerPorUsuario(context.Background(), n.bd, "jefa")
	ficha, _ := tokensapp.Crear(context.Background(), n.bd, u.ID, "Otro móvil")
	esperaRedireccion(t, b.pedir("GET", "/entrar-movil?codigo="+n.pase(ficha), nil, nil), "/fotos")
	if b.cookies[cookieSesion] != valor {
		t.Fatal("se cambió la sesión normal por otra")
	}
	if resp := b.pedir("GET", "/admin", nil, nil); resp.StatusCode != 200 {
		t.Fatalf("/admin tras el pase → %d", resp.StatusCode)
	}
}

// W-1 (c): con segundo factor, el pase no entra directo; pide el código y la sesión sigue siendo
// «de la app». Para lo delicado hacen falta la contraseña Y el código.
func TestPaseConSegundoFactorPideElCodigo(t *testing.T) {
	n := nuevaNubePrueba(t)
	id, ficha := n.usuario("jefa", true)
	ctx := context.Background()
	clave, err := totp.CargarClave(filepath.Join(n.dir, "clave_totp.bin"))
	if err != nil {
		t.Fatal(err)
	}
	secreto, _ := totp.GenerarSecreto()
	cifrado, _ := totp.Cifrar(clave, secreto)
	if err := usuarios.GuardarSecreto2FA(ctx, n.bd, id, cifrado); err != nil {
		t.Fatal(err)
	}
	if err := usuarios.Activar2FA(ctx, n.bd, id); err != nil {
		t.Fatal(err)
	}
	// Cada código vale una vez (anti-reuso): cada paso usa el del periodo siguiente al anterior.
	paso := 0
	codigo := func() string {
		c, _ := totp.CodigoActual(secreto, time.Now().Add(time.Duration(paso)*30*time.Second))
		paso++
		return c
	}
	reloj := nowFunc
	t.Cleanup(func() { nowFunc = reloj })
	nowFunc = func() time.Time { return time.Now().Add(time.Duration(paso-1) * 30 * time.Second) }

	b := n.navegador()
	resp := b.pedir("GET", "/entrar-movil?codigo="+n.pase(ficha), nil, nil)
	if txt := cuerpoDe(resp); resp.StatusCode != 200 || !strings.Contains(txt, `action="/acceder/2fa"`) {
		t.Fatalf("con 2FA el pase debía pedir el código; estado %d", resp.StatusCode)
	}
	if _, hay := b.cookies[cookieSesion]; hay {
		t.Fatal("se abrió sesión sin el segundo factor")
	}
	var cuantas int
	_ = n.bd.QueryRow(`SELECT COUNT(*) FROM sesiones`).Scan(&cuantas)
	if cuantas != 0 {
		t.Fatal("hay una sesión en la base antes del código")
	}
	if resp := b.pedir("GET", "/api/fotos", nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("sin el código → %d", resp.StatusCode)
	}
	// Código malo: sigue sin entrar.
	resp = b.pedir("POST", "/acceder/2fa", url.Values{"codigo": {"000000"}}, nil)
	if _, hay := b.cookies[cookieSesion]; hay || resp.StatusCode != 200 {
		t.Fatal("un código malo abrió sesión")
	}
	// Código bueno: entra, con sesión «de la app».
	esperaRedireccion(t, b.pedir("POST", "/acceder/2fa", url.Values{"codigo": {codigo()}}, nil), "/fotos")
	if origen, _ := n.filaSesion(b.cookies[cookieSesion]); origen != sesiones.OrigenApp {
		t.Fatalf("origen tras el código = %q; se esperaba app", origen)
	}
	esperaRedireccion(t, b.pedir("GET", "/admin", nil, nil), "/confirmar?volver=%2Fadmin")
	// Confirmar: solo la contraseña no basta.
	resp = b.pedir("POST", "/confirmar", url.Values{"contrasena": {clavePrueba}, "codigo": {"000000"}, "volver": {"/admin"}}, nil)
	if resp.StatusCode != 200 || !strings.Contains(cuerpoDe(resp), "La contraseña o el código no son correctos") {
		t.Fatalf("contraseña sin código → %d", resp.StatusCode)
	}
	esperaRedireccion(t, b.pedir("POST", "/confirmar", url.Values{"contrasena": {clavePrueba}, "codigo": {codigo()}, "volver": {"/admin"}}, nil), "/admin")
	if resp := b.pedir("GET", "/admin", nil, nil); resp.StatusCode != 200 {
		t.Fatalf("/admin tras confirmar con 2FA → %d", resp.StatusCode)
	}
}
