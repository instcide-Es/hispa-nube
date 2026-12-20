// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package nucleo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// nubeFalsa imita al servidor (api_http.go + subidas.go) lo justo para probar el cliente.
type nubeFalsa struct {
	mu        sync.Mutex
	guardadas map[string][]byte // hash → contenido
	origenes  map[string]string // hash → origen
	abiertas  map[string]*subidaFalsa
	porHash   map[string]string
	n         int
	// trucos
	fallarTrozo  int // el trozo número N (1…) responde 500 una vez
	descuadrar   int // el trozo número N responde 409 una vez (como si el servidor fuera por otro sitio)
	trozos       int
	codigoFijo   int // si != 0, toda la API autenticada responde esto
	iniciadas    int
	consultasTie int
}

type subidaFalsa struct {
	hash, nombre, origen string
	tamano               int64
	datos                []byte
}

func (n *nubeFalsa) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	defer n.mu.Unlock()
	resp := func(c int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(c)
		_ = json.NewEncoder(w).Encode(v)
	}
	if r.URL.Path == "/api/v1/acceder" {
		var e map[string]string
		_ = json.NewDecoder(r.Body).Decode(&e)
		if e["usuario"] == "ana" && e["contrasena"] == "secreta" {
			resp(200, map[string]any{"token": "tok-1", "usuario": "ana", "nombre": "Ana"})
		} else {
			resp(401, map[string]string{"error": "Usuario o contraseña incorrectos."})
		}
		return
	}
	if r.Header.Get("Authorization") != "Bearer tok-1" {
		resp(401, map[string]string{"error": "token no válido o caducado"})
		return
	}
	if n.codigoFijo != 0 {
		resp(n.codigoFijo, map[string]string{"error": "motivo del servidor"})
		return
	}
	switch {
	case r.URL.Path == "/api/v1/tiene":
		n.consultasTie++
		var e struct{ Hashes []string }
		_ = json.NewDecoder(r.Body).Decode(&e)
		t := []string{}
		for _, h := range e.Hashes {
			if _, ok := n.guardadas[h]; ok {
				t = append(t, h)
			}
		}
		resp(200, map[string]any{"tiene": t})
	case r.URL.Path == "/api/v1/resumen":
		resp(200, map[string]any{"en_nube": len(n.guardadas), "bytes": 0})
	case r.URL.Path == "/api/v1/subida/iniciar":
		var e struct {
			Hash, Nombre, Origen string
			Tamano               int64
		}
		_ = json.NewDecoder(r.Body).Decode(&e)
		if !Admitido(e.Nombre) {
			resp(400, map[string]string{"error": "formato no admitido"})
			return
		}
		if _, ok := n.guardadas[e.Hash]; ok {
			resp(200, map[string]any{"estado": "duplicada", "id": 1})
			return
		}
		id, ok := n.porHash[e.Hash]
		if !ok {
			n.n++
			n.iniciadas++
			id = "s" + strconv.Itoa(n.n)
			n.abiertas[id] = &subidaFalsa{hash: e.Hash, nombre: e.Nombre, origen: e.Origen, tamano: e.Tamano}
			n.porHash[e.Hash] = id
		}
		resp(200, map[string]any{"estado": "continuar", "subida_id": id, "recibido": len(n.abiertas[id].datos), "tamano": e.Tamano})
	case strings.HasSuffix(r.URL.Path, "/completar"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/subida/"), "/completar")
		s := n.abiertas[id]
		if s == nil {
			resp(404, map[string]string{"error": "subida desconocida"})
			return
		}
		suma := sha256.Sum256(s.datos)
		if int64(len(s.datos)) != s.tamano || hex.EncodeToString(suma[:]) != s.hash {
			resp(400, map[string]any{"error": "la subida no está completa o no coincide", "recibido": len(s.datos)})
			return
		}
		n.guardadas[s.hash], n.origenes[s.hash] = s.datos, s.origen
		delete(n.abiertas, id)
		delete(n.porHash, s.hash)
		resp(200, map[string]any{"estado": "guardada", "id": 7})
	case strings.HasPrefix(r.URL.Path, "/api/v1/subida/"):
		s := n.abiertas[strings.TrimPrefix(r.URL.Path, "/api/v1/subida/")]
		if s == nil {
			resp(404, map[string]string{"error": "subida desconocida"})
			return
		}
		if r.Method == "GET" {
			resp(200, map[string]any{"recibido": len(s.datos), "tamano": s.tamano})
			return
		}
		n.trozos++
		cuerpo, _ := io.ReadAll(r.Body)
		if n.fallarTrozo == n.trozos {
			resp(500, map[string]string{"error": "error interno"})
			return
		}
		off, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
		if n.descuadrar == n.trozos {
			// El servidor va por otro sitio que el cliente (su temporal es más corto de lo que
			// el cliente cree): contesta 409 con lo que tiene de verdad.
			s.datos = s.datos[:len(s.datos)-1000]
			resp(409, map[string]any{"error": "offset incorrecto", "recibido": len(s.datos)})
			return
		}
		if off != int64(len(s.datos)) {
			resp(409, map[string]any{"error": "offset incorrecto", "recibido": len(s.datos)})
			return
		}
		s.datos = append(s.datos, cuerpo...)
		resp(200, map[string]any{"recibido": len(s.datos), "tamano": s.tamano})
	default:
		resp(404, map[string]string{"error": "no"})
	}
}

func nuevaNube(t *testing.T) (*nubeFalsa, *httptest.Server) {
	n := &nubeFalsa{guardadas: map[string][]byte{}, origenes: map[string]string{}, abiertas: map[string]*subidaFalsa{}, porHash: map[string]string{}}
	s := httptest.NewServer(n)
	t.Cleanup(s.Close)
	return n, s
}

func escribir(t *testing.T, ruta string, tam int, semilla byte) string {
	t.Helper()
	b := make([]byte, tam)
	for i := range b {
		b[i] = byte(i*7) ^ semilla ^ byte(i>>11)
	}
	if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ruta, b, 0o644); err != nil {
		t.Fatal(err)
	}
	viejo := time.Now().Add(-time.Hour)
	_ = os.Chtimes(ruta, viejo, viejo)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func pasada(t *testing.T, url, token string, reg *Registro, carpetas []string, personal string) (EstadoCopia, error) {
	t.Helper()
	api := NuevoCliente(url, token, "prueba")
	rec := Listar(carpetas, personal, 0)
	cop := &Copiador{API: api, Registro: reg, Lector: &LectorFicheros{API: api}}
	return cop.Pasada(context.Background(), rec.Elementos, nil)
}

func TestAcceder(t *testing.T) {
	_, s := nuevaNube(t)
	api := NuevoCliente(s.URL+"/", "", "prueba")
	if _, err := api.Acceder(context.Background(), "ana", "mala", "pc", ""); err == nil {
		t.Fatal("debía rechazar la contraseña mala")
	} else {
		var a *ErrorAPI
		if !errors.As(err, &a) || a.Codigo != 401 || !strings.Contains(a.Mensaje, "incorrectos") {
			t.Fatalf("error inesperado: %#v", err)
		}
	}
	acc, err := api.Acceder(context.Background(), "ana", "secreta", "pc", "")
	if err != nil || acc.Token != "tok-1" || acc.Nombre != "Ana" {
		t.Fatalf("acceso: %+v %v", acc, err)
	}
}

func TestPasadaCompleta(t *testing.T) {
	n, s := nuevaNube(t)
	dir := t.TempDir()
	casa := filepath.Join(dir, "casa")
	fotos := filepath.Join(casa, "Pictures")
	h1 := escribir(t, filepath.Join(fotos, "a.jpg"), 1000, 1)
	h2 := escribir(t, filepath.Join(fotos, "Viaje", "b.MP4"), 3*TamTrozo+123, 2) // varios trozos
	escribir(t, filepath.Join(fotos, "Viaje", "copia de a.jpg"), 1000, 1)        // mismo contenido que a.jpg
	escribir(t, filepath.Join(fotos, "notas.txt"), 50, 3)                        // no admitido
	escribir(t, filepath.Join(fotos, ".thumbnails", "x.jpg"), 60, 4)             // carpeta basura
	reg := AbrirRegistro(filepath.Join(dir, "registro.json"))

	rec := Listar([]string{fotos, filepath.Join(fotos, "Viaje")}, casa, 0)
	if len(rec.Elementos) != 3 || rec.NoAdmitidos != 1 {
		t.Fatalf("recorrido: %d elementos, %d no admitidos", len(rec.Elementos), rec.NoAdmitidos)
	}

	est, err := pasada(t, s.URL, "tok-1", reg, []string{fotos}, casa)
	if err != nil || est.Copiadas != 3 || est.Total != 3 || est.Mensaje != "Todo guardado" {
		t.Fatalf("pasada: %+v %v", est, err)
	}
	if len(n.guardadas) != 2 || n.iniciadas != 2 {
		t.Fatalf("guardadas=%d iniciadas=%d (el duplicado no debía abrir otra subida)", len(n.guardadas), n.iniciadas)
	}
	if n.origenes[h1] != "Imágenes" && n.origenes[h1] != "Imágenes/Viaje" {
		t.Fatalf("origen de a.jpg: %q", n.origenes[h1])
	}
	if n.origenes[h2] != "Imágenes/Viaje" {
		t.Fatalf("origen de b.MP4: %q", n.origenes[h2])
	}
	if n.trozos != 5 { // 1 + 4
		t.Fatalf("trozos=%d", n.trozos)
	}

	// Segunda pasada: nada que subir; solo el latido.
	antes := n.consultasTie
	est, err = pasada(t, s.URL, "tok-1", reg, []string{fotos}, casa)
	if err != nil || est.Copiadas != 3 || n.trozos != 5 || n.consultasTie != antes+1 {
		t.Fatalf("segunda pasada: %+v %v trozos=%d", est, err, n.trozos)
	}

	// Registro perdido (reinstalación): /tiene evita volver a subir.
	_ = reg.Guardar()
	reg2 := AbrirRegistro(filepath.Join(dir, "otro.json"))
	est, err = pasada(t, s.URL, "tok-1", reg2, []string{fotos}, casa)
	if err != nil || est.Copiadas != 3 || n.trozos != 5 || n.iniciadas != 2 {
		t.Fatalf("tras perder el registro: %+v %v trozos=%d iniciadas=%d", est, err, n.trozos, n.iniciadas)
	}

	// El registro guardado se relee igual.
	reg3 := AbrirRegistro(filepath.Join(dir, "registro.json"))
	if reg3.Situacion(rec.Elementos[0]) != Copiada {
		t.Fatal("el registro releído no recuerda lo copiado")
	}
}

func TestReanudaTrasCorte(t *testing.T) {
	n, s := nuevaNube(t)
	dir := t.TempDir()
	h := escribir(t, filepath.Join(dir, "f", "v.mov"), 5*TamTrozo+10, 9)
	reg := AbrirRegistro(filepath.Join(dir, "r.json"))

	n.fallarTrozo = 3 // el tercer trozo da 500: la pasada se corta por «red»
	_, err := pasada(t, s.URL, "tok-1", reg, []string{filepath.Join(dir, "f")}, dir)
	var red *ErrorRed
	if !errors.As(err, &red) {
		t.Fatalf("debía dar error de red: %v", err)
	}
	if got := len(n.abiertas[n.porHash[h]].datos); got != 2*TamTrozo {
		t.Fatalf("el servidor debía tener 2 MiB, tiene %d", got)
	}

	// Vuelve la red: reanuda desde 2 MiB (no desde cero) y además sufre un 409 por el camino.
	n.descuadrar = n.trozos + 2
	est, err := pasada(t, s.URL, "tok-1", reg, []string{filepath.Join(dir, "f")}, dir)
	if err != nil || est.Copiadas != 1 {
		t.Fatalf("reanudación: %+v %v", est, err)
	}
	if _, ok := n.guardadas[h]; !ok {
		t.Fatal("el fichero no llegó entero")
	}
	// 3 de la primera pasada (el tercero falló) + 1 (2→3 MiB) + 1 rechazado con 409 + los 3 que
	// quedan tras reabrir desde lo que dijo el servidor (3 MiB − 1000 … 5 MiB + 10) = 8. Si
	// hubiera empezado de cero serían más, y sin reabrir bien el hash no cuadraría.
	if n.trozos != 8 {
		t.Fatalf("trozos=%d: no reanudó desde donde iba", n.trozos)
	}
}

func TestRechazosNoParanALosDemas(t *testing.T) {
	n, s := nuevaNube(t)
	dir := t.TempDir()
	c := filepath.Join(dir, "f")
	escribir(t, filepath.Join(c, "buena.png"), 500, 1)
	reg := AbrirRegistro(filepath.Join(dir, "r.json"))
	// Un elemento que el servidor rechaza para siempre (formato) colado a mano.
	malo := filepath.Join(c, "malo.bin")
	escribir(t, malo, 300, 2)
	info, _ := os.Stat(malo)
	els := append(Listar([]string{c}, dir, 0).Elementos,
		Elemento{Ruta: malo, ModMS: info.ModTime().UnixMilli(), Nombre: "malo.bin", Tamano: 300})
	api := NuevoCliente(s.URL, "tok-1", "prueba")
	cop := &Copiador{API: api, Registro: reg, Lector: &LectorFicheros{API: api}}
	est, err := cop.Pasada(context.Background(), els, nil)
	if err != nil || est.Copiadas != 1 || est.Fallidas != 1 || !strings.Contains(est.Mensaje, "menos 1 que no se pudo") {
		t.Fatalf("pasada: %+v %v", est, err)
	}
	if len(n.guardadas) != 1 {
		t.Fatal("la buena no se guardó")
	}
	// La fallida no se reintenta en la siguiente pasada…
	ini := n.iniciadas
	if est, _ = cop.Pasada(context.Background(), els, nil); est.Fallidas != 1 || n.iniciadas != ini {
		t.Fatalf("la fallida se reintentó: %+v", est)
	}
	// …hasta «Copiar ahora».
	reg.OlvidarFallos()
	if reg.Situacion(els[1]) != Pendiente {
		t.Fatal("OlvidarFallos no la dejó pendiente")
	}
}

func TestSesionYEspacio(t *testing.T) {
	n, s := nuevaNube(t)
	dir := t.TempDir()
	escribir(t, filepath.Join(dir, "f", "a.jpg"), 500, 1)
	reg := AbrirRegistro(filepath.Join(dir, "r.json"))

	// Token malo: se para y pide volver a entrar, con algo pendiente…
	est, err := pasada(t, s.URL, "tok-viejo", reg, []string{filepath.Join(dir, "f")}, dir)
	if err != nil || !est.Detenida || !est.Sesion || est.Codigo != 401 {
		t.Fatalf("token malo: %+v %v", est, err)
	}
	// 413: sin espacio.
	n.codigoFijo = 413
	est, err = pasada(t, s.URL, "tok-1", reg, []string{filepath.Join(dir, "f")}, dir)
	if err != nil || !est.Detenida || est.Sesion || est.Mensaje != MensajeSinEspacio {
		t.Fatalf("sin espacio: %+v %v", est, err)
	}
	// 403 con motivo: se enseña el motivo del servidor.
	n.codigoFijo = 403
	est, _ = pasada(t, s.URL, "tok-1", reg, []string{filepath.Join(dir, "f")}, dir)
	if !est.Sesion || !strings.Contains(est.Mensaje, "motivo del servidor") {
		t.Fatalf("403: %+v", est)
	}
	n.codigoFijo = 0
	// …y sin nada pendiente (latido).
	if est, err = pasada(t, s.URL, "tok-1", reg, []string{filepath.Join(dir, "f")}, dir); err != nil || est.Copiadas != 1 {
		t.Fatalf("pasada buena: %+v %v", est, err)
	}
	est, err = pasada(t, s.URL, "tok-viejo", reg, []string{filepath.Join(dir, "f")}, dir)
	if err != nil || !est.Detenida || est.Codigo != 401 {
		t.Fatalf("latido con token malo: %+v %v", est, err)
	}
}

func TestFicheroQueCambia(t *testing.T) {
	_, s := nuevaNube(t)
	dir := t.TempDir()
	ruta := filepath.Join(dir, "f", "a.jpg")
	escribir(t, ruta, 500, 1)
	reg := AbrirRegistro(filepath.Join(dir, "r.json"))
	c := []string{filepath.Join(dir, "f")}
	if est, err := pasada(t, s.URL, "tok-1", reg, c, dir); err != nil || est.Copiadas != 1 {
		t.Fatalf("%+v %v", est, err)
	}
	escribir(t, ruta, 700, 5) // el fichero cambia: vuelve a estar pendiente y se sube lo nuevo
	if e := Listar(c, dir, 0).Elementos[0]; reg.Situacion(e) != Pendiente {
		t.Fatal("un fichero cambiado debía quedar pendiente")
	}
	if est, err := pasada(t, s.URL, "tok-1", reg, c, dir); err != nil || est.Copiadas != 1 {
		t.Fatalf("%+v %v", est, err)
	}
}

func TestMotorBucle(t *testing.T) {
	n, s := nuevaNube(t)
	dir := t.TempDir()
	escribir(t, filepath.Join(dir, "casa", "Pictures", "a.jpg"), 500, 1)
	alm := &almacenMemoria{}
	pedida := make(chan string, 1)
	m := NuevoMotor(Opciones{Dir: filepath.Join(dir, "datos"), URL: s.URL, Dispositivo: "pc", Personal: filepath.Join(dir, "casa"),
		Almacen: alm, AlPedirSesion: func(x string) { pedida <- x }})
	if err := m.Entrar(context.Background(), "ana", "mala", ""); err == nil || alm.t != "" {
		t.Fatal("no debía entrar con contraseña mala")
	}
	if err := m.Entrar(context.Background(), "ana", "secreta", ""); err != nil || alm.t != "tok-1" {
		t.Fatalf("entrar: %v", err)
	}
	m.PonerCarpetas([]string{filepath.Join(dir, "casa", "Pictures")})
	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	go m.Bucle(ctx)
	esperar := func(que string, f func() bool) {
		t.Helper()
		for i := 0; i < 200; i++ {
			if f() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("no llegó: %s (estado %+v)", que, m.Estado())
	}
	esperar("primera copia", func() bool { e := m.Estado(); return e.Fase == AlDia && e.EnNube == 1 && !e.UltimaCopia.IsZero() })
	if !strings.HasPrefix(m.Estado().Linea(time.Now()), "Última copia: hace un momento") {
		t.Fatalf("línea: %q", m.Estado().Linea(time.Now()))
	}

	// Fichero nuevo + aviso del vigía → se copia sin esperar al minuto.
	escribir(t, filepath.Join(dir, "casa", "Pictures", "b.jpg"), 600, 2)
	m.Despertar()
	esperar("segunda copia", func() bool { return m.Estado().EnNube == 2 })

	// Pausa: un fichero nuevo no se sube hasta reanudar.
	m.Pausar(true)
	escribir(t, filepath.Join(dir, "casa", "Pictures", "c.jpg"), 700, 3)
	m.Despertar()
	time.Sleep(200 * time.Millisecond)
	if len(n.guardadas) != 2 || m.Estado().Fase != EnPausa {
		t.Fatalf("en pausa subió o no lo dice: %d %+v", len(n.guardadas), m.Estado())
	}
	m.Pausar(false)
	esperar("tras reanudar", func() bool { return m.Estado().EnNube == 3 })

	// El token deja de valer (revocado en la web): se borra y se pide volver a entrar.
	alm.Guardar("tok-revocado")
	m.CopiarAhora()
	select {
	case <-pedida:
	case <-time.After(3 * time.Second):
		t.Fatal("no pidió volver a entrar")
	}
	if alm.t != "" || m.Estado().Fase != SinSesion {
		t.Fatalf("no borró el token caducado: %q %+v", alm.t, m.Estado())
	}
	// Vuelve a entrar y sigue.
	escribir(t, filepath.Join(dir, "casa", "Pictures", "d.jpg"), 800, 4)
	if err := m.Entrar(context.Background(), "ana", "secreta", ""); err != nil {
		t.Fatal(err)
	}
	esperar("tras volver a entrar", func() bool { return m.Estado().EnNube == 4 })

	// La configuración guardada no lleva ni contraseña ni token.
	b, _ := os.ReadFile(filepath.Join(dir, "datos", "config.json"))
	if strings.Contains(string(b), "secreta") || strings.Contains(string(b), "tok-1") || !strings.Contains(string(b), `"usuario": "ana"`) {
		t.Fatalf("config.json: %s", b)
	}
	cancelar()
	m.Esperar(2 * time.Second)
}

type almacenMemoria struct {
	mu sync.Mutex
	t  string
}

func (a *almacenMemoria) Leer() (string, error) { a.mu.Lock(); defer a.mu.Unlock(); return a.t, nil }
func (a *almacenMemoria) Guardar(t string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.t = t
	return nil
}
func (a *almacenMemoria) Borrar() error { return a.Guardar("") }

func TestOrigen(t *testing.T) {
	casos := []struct{ carpeta, personal, quiere string }{
		{`C:\Users\Ana\Pictures`, `C:\Users\Ana`, "Imágenes"},
		{`C:\Users\Ana\Pictures\Viaje a Roma\`, `C:\Users\Ana`, "Imágenes/Viaje a Roma"},
		{`C:\Users\Ana\Documents`, `C:\Users\Ana`, "Documentos"},
		{`C:\Users\Ana\OneDrive - Familia\Pictures\Screenshots`, `C:\Users\Ana`, "OneDrive - Familia/Imágenes/Screenshots"},
		{`C:\Users\Ana\Fotos\Pictures`, `C:\Users\Ana`, "Fotos/Pictures"},
		{`c:\users\ana\OneDrive\Imágenes\Capturas de pantalla`, `C:\Users\Ana`, "OneDrive/Imágenes/Capturas de pantalla"},
		{`D:\Fotos\2020`, `C:\Users\Ana`, "Fotos/2020"},
		{`D:\`, `C:\Users\Ana`, ""},
		{`C:\Users\Ana`, `C:\Users\Ana`, ""},
		{`C:\Users\Anabel\Pictures`, `C:\Users\Ana`, "Users/Anabel/Pictures"},
		{`\\nas\fotos\Boda`, `C:\Users\Ana`, "nas/fotos/Boda"},
		{"/home/ana/Imágenes/WhatsApp", "/home/ana", "Imágenes/WhatsApp"},
	}
	for _, c := range casos {
		if got := Origen(c.carpeta, c.personal); got != c.quiere {
			t.Errorf("Origen(%q) = %q, quiere %q", c.carpeta, got, c.quiere)
		}
	}
}

func TestClasificarYTextos(t *testing.T) {
	for cod, q := range map[int]ClaseFallo{401: Sesion, 403: Sesion, 413: SinEspacio, 408: Reintentar, 429: Reintentar, 400: Permanente, 404: Permanente, 500: Reintentar, 502: Reintentar} {
		if ClasificarFallo(cod) != q {
			t.Errorf("ClasificarFallo(%d)", cod)
		}
	}
	ahora := time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local)
	for d, q := range map[time.Duration]string{
		10 * time.Second: "hace un momento", 5 * time.Minute: "hace 5 minutos", 90 * time.Minute: "hace una hora",
		5 * time.Hour: "hace 5 horas", 30 * time.Hour: "ayer", 72 * time.Hour: "hace 3 días",
	} {
		if got := HaceCuanto(ahora.Add(-d), ahora); got != q {
			t.Errorf("HaceCuanto(%v) = %q", d, got)
		}
	}
	if HaceCuanto(time.Time{}, ahora) != "todavía no" {
		t.Error("HaceCuanto(cero)")
	}
	if !Admitido("FOTO.JPG") || !Admitido("v.m4v") || Admitido("carta.pdf") || Admitido("sin_extension") {
		t.Error("Admitido")
	}
}
