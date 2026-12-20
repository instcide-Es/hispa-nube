// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete nucleo: todo lo del cliente de escritorio que NO depende de Windows (la API, la pasada
// de copia, el registro local y el recorrido de carpetas). Así se compila y se prueba en Linux
// contra el servidor de verdad; lo propio de Windows (bandeja, DPAPI, arranque) va aparte.
//
// La API es la MISMA de la app Android (ApiCliente.kt), calcada petición a petición:
//
//	POST /api/v1/acceder               → usuario+contraseña (y código 2FA si lo hay) → token
//	POST /api/v1/tiene                 → ¿qué hashes tiene ya la nube? (no subir duplicados)
//	POST /api/v1/subida/iniciar        → abre (o recupera) una subida reanudable por hash
//	PUT  /api/v1/subida/{id}?offset=N  → manda un trozo; con 409 el servidor dice por dónde va
//	GET  /api/v1/subida/{id}           → cuántos bytes tiene ya el servidor
//	POST /api/v1/subida/{id}/completar → verifica hash+tamaño e ingiere
//	GET  /api/v1/resumen               → totales de la nube
//	POST /api/v1/web-entrada           → pase de un solo uso para abrir la web ya dentro
//	POST /api/v1/salir                 → revoca el token de este equipo
package nucleo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrorAPI: el servidor RECHAZA la petición (p. ej. contraseña incorrecta, formato no admitido).
// No es un corte de red. Codigo es el código HTTP de la respuesta.
type ErrorAPI struct {
	Codigo  int
	Mensaje string
}

func (e *ErrorAPI) Error() string { return e.Mensaje }

// ErrorRed: algo pasajero (sin conexión, 5xx, 408, 429, respuesta ilegible). Se reintenta luego.
type ErrorRed struct {
	Motivo string
	Causa  error
}

func (e *ErrorRed) Error() string {
	if e.Causa != nil {
		return e.Motivo + ": " + e.Causa.Error()
	}
	return e.Motivo
}
func (e *ErrorRed) Unwrap() error { return e.Causa }

// ClaseFallo: qué hacer cuando el servidor contesta con un error, según su código HTTP.
type ClaseFallo int

const (
	// Reintentar: pasajero (red, servidor ocupado, 5xx, 408, 429). Se reintenta más tarde.
	Reintentar ClaseFallo = iota
	// Sesion: 401/403. El token de este equipo ya no vale: parar y pedir que vuelva a entrar.
	Sesion
	// SinEspacio: 413. No cabe en la cuenta: parar y avisar.
	SinEspacio
	// Permanente: cualquier otro 4xx. El servidor rechaza ESTE fichero y lo seguirá rechazando.
	Permanente
)

// ClasificarFallo es la misma tabla que usa la app Android (Copiador.kt).
func ClasificarFallo(codigo int) ClaseFallo {
	switch {
	case codigo == 401 || codigo == 403:
		return Sesion
	case codigo == 413:
		return SinEspacio
	case codigo == 408 || codigo == 429:
		return Reintentar
	case codigo >= 400 && codigo <= 499:
		return Permanente
	}
	return Reintentar
}

// Acceso: datos de la sesión tras entrar.
type Acceso struct {
	Token   string
	Usuario string
	Nombre  string
}

// IniSubida: respuesta de /subida/iniciar.
type IniSubida struct {
	Estado   string // "continuar" | "duplicada"
	SubidaID string
	Recibido int64
}

// Resumen: totales de la nube del usuario.
type Resumen struct {
	EnNube int64 `json:"en_nube"`
	Bytes  int64 `json:"bytes"`
}

// Cliente habla HTTP/JSON con el servidor. La URL base NO está en el código: llega de fuera
// (se graba en el binario al compilar; ver compilar.sh).
type Cliente struct {
	base   string
	token  string
	agente string
	http   *http.Client
}

// NuevoCliente crea un cliente. «token» puede ir vacío (solo para Acceder).
func NuevoCliente(baseURL, token, agente string) *Cliente {
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   20 * time.Second,
		ResponseHeaderTimeout: 120 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConns:          4,
	}
	return &Cliente{
		base:   strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:  token,
		agente: agente,
		http:   &http.Client{Transport: tr},
	}
}

// Base devuelve la URL del servidor (sin barra final).
func (c *Cliente) Base() string { return c.base }

// pedir manda una petición y devuelve código y cuerpo. Todo fallo de transporte es ErrorRed.
func (c *Cliente) pedir(ctx context.Context, metodo, ruta, tipo string, cuerpo []byte, limite time.Duration) (int, []byte, error) {
	if c.base == "" {
		return 0, nil, &ErrorRed{Motivo: "este programa no tiene configurada la dirección de la nube"}
	}
	ctx, cancelar := context.WithTimeout(ctx, limite)
	defer cancelar()
	var lector io.Reader
	if cuerpo != nil {
		lector = bytes.NewReader(cuerpo)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, c.base+ruta, lector)
	if err != nil {
		return 0, nil, &ErrorRed{Motivo: "petición no válida", Causa: err}
	}
	if cuerpo != nil {
		req.ContentLength = int64(len(cuerpo))
		req.Header.Set("Content-Type", tipo)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.agente != "" {
		req.Header.Set("User-Agent", c.agente)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if e := ctx.Err(); e != nil && errors.Is(e, context.Canceled) {
			return 0, nil, context.Canceled
		}
		return 0, nil, &ErrorRed{Motivo: "sin conexión con la nube", Causa: err}
	}
	defer resp.Body.Close()
	txt, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return 0, nil, &ErrorRed{Motivo: "respuesta cortada", Causa: err}
	}
	return resp.StatusCode, txt, nil
}

func motivoDe(txt []byte) string {
	var j struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(txt, &j)
	return strings.TrimSpace(j.Error)
}

// pedirCopia es el «pedir» de ApiCliente.kt para las peticiones de la COPIA:
//   - código aceptado → decodifica el JSON en «salida»;
//   - el servidor RECHAZA (4xx salvo 408/429) → *ErrorAPI con su código;
//   - lo pasajero (red, 5xx, 408, 429, respuesta ilegible) → *ErrorRed.
func (c *Cliente) pedirCopia(ctx context.Context, metodo, ruta, tipo string, cuerpo []byte, limite time.Duration, aceptados []int, salida any) (int, error) {
	codigo, txt, err := c.pedir(ctx, metodo, ruta, tipo, cuerpo, limite)
	if err != nil {
		return 0, err
	}
	ok := false
	for _, a := range aceptados {
		if a == codigo {
			ok = true
		}
	}
	if !ok {
		if ClasificarFallo(codigo) == Reintentar {
			return codigo, &ErrorRed{Motivo: "respuesta " + strconv.Itoa(codigo)}
		}
		m := motivoDe(txt)
		if m == "" {
			m = "respuesta " + strconv.Itoa(codigo)
		}
		return codigo, &ErrorAPI{Codigo: codigo, Mensaje: m}
	}
	if salida != nil {
		if err := json.Unmarshal(txt, salida); err != nil {
			return codigo, &ErrorRed{Motivo: "respuesta ilegible", Causa: err}
		}
	}
	return codigo, nil
}

func aJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

const tJSON = "application/json"

// Acceder entra con usuario+contraseña y devuelve el token. «codigo» es el del segundo factor
// (vacío si la cuenta no lo tiene). Cualquier rechazo del servidor es *ErrorAPI con SU mensaje.
func (c *Cliente) Acceder(ctx context.Context, usuario, contrasena, dispositivo, codigo string) (Acceso, error) {
	ent := map[string]string{"usuario": usuario, "contrasena": contrasena, "dispositivo": dispositivo}
	if strings.TrimSpace(codigo) != "" {
		ent["codigo"] = strings.TrimSpace(codigo)
	}
	st, txt, err := c.pedir(ctx, "POST", "/api/v1/acceder", tJSON, aJSON(ent), 60*time.Second)
	if err != nil {
		return Acceso{}, err
	}
	if st != 200 {
		m := motivoDe(txt)
		if m == "" {
			if st >= 500 {
				return Acceso{}, &ErrorRed{Motivo: "la nube no responde bien ahora (respuesta " + strconv.Itoa(st) + ")"}
			}
			m = "No se pudo entrar."
		}
		return Acceso{}, &ErrorAPI{Codigo: st, Mensaje: m}
	}
	var j struct {
		Token   string `json:"token"`
		Usuario string `json:"usuario"`
		Nombre  string `json:"nombre"`
	}
	if err := json.Unmarshal(txt, &j); err != nil || strings.TrimSpace(j.Token) == "" {
		return Acceso{}, &ErrorAPI{Mensaje: "Respuesta inesperada del servidor."}
	}
	if j.Usuario == "" {
		j.Usuario = usuario
	}
	if j.Nombre == "" {
		j.Nombre = j.Usuario
	}
	return Acceso{Token: j.Token, Usuario: j.Usuario, Nombre: j.Nombre}, nil
}

// Tiene: de una lista de hashes, cuáles ya están en la nube. Con la lista vacía sirve de latido.
func (c *Cliente) Tiene(ctx context.Context, hashes []string) (map[string]bool, error) {
	if hashes == nil {
		hashes = []string{}
	}
	var j struct {
		Tiene []string `json:"tiene"`
	}
	if _, err := c.pedirCopia(ctx, "POST", "/api/v1/tiene", tJSON, aJSON(map[string]any{"hashes": hashes}),
		90*time.Second, []int{200}, &j); err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(j.Tiene))
	for _, h := range j.Tiene {
		out[h] = true
	}
	return out, nil
}

// SubidaIniciar abre (o recupera) la subida reanudable de un fichero por su hash.
func (c *Cliente) SubidaIniciar(ctx context.Context, hash, nombre string, tamano, tomadaMS int64, origen string) (IniSubida, error) {
	var j struct {
		Estado   string `json:"estado"`
		SubidaID string `json:"subida_id"`
		Recibido int64  `json:"recibido"`
	}
	ent := map[string]any{"hash": hash, "nombre": nombre, "tamano": tamano, "tomada_ms": tomadaMS, "origen": origen}
	if _, err := c.pedirCopia(ctx, "POST", "/api/v1/subida/iniciar", tJSON, aJSON(ent), 90*time.Second, []int{200}, &j); err != nil {
		return IniSubida{}, err
	}
	if j.Estado == "" {
		j.Estado = "continuar"
	}
	return IniSubida{Estado: j.Estado, SubidaID: j.SubidaID, Recibido: j.Recibido}, nil
}

// SubidaTrozo sube un trozo en «offset» y devuelve los bytes que tiene el servidor tras el envío.
// Si el servidor responde 409 (el offset no coincide), devuelve SU «recibido» para reanudar.
func (c *Cliente) SubidaTrozo(ctx context.Context, id string, offset int64, datos []byte) (int64, error) {
	j := struct {
		Recibido *int64 `json:"recibido"`
	}{}
	ruta := "/api/v1/subida/" + url.PathEscape(id) + "?offset=" + strconv.FormatInt(offset, 10)
	if _, err := c.pedirCopia(ctx, "PUT", ruta, "application/octet-stream", datos, 10*time.Minute, []int{200, 409}, &j); err != nil {
		return 0, err
	}
	if j.Recibido == nil {
		return offset, nil
	}
	return *j.Recibido, nil
}

// SubidaRecibido pregunta cuántos bytes tiene ya el servidor de esta subida.
func (c *Cliente) SubidaRecibido(ctx context.Context, id string) (int64, error) {
	var j struct {
		Recibido int64 `json:"recibido"`
	}
	_, err := c.pedirCopia(ctx, "GET", "/api/v1/subida/"+url.PathEscape(id), "", nil, 60*time.Second, []int{200}, &j)
	return j.Recibido, err
}

// SubidaCompletar cierra la subida: el servidor verifica hash y tamaño y guarda. Devuelve el
// estado ("guardada" / "duplicada").
func (c *Cliente) SubidaCompletar(ctx context.Context, id string) (string, error) {
	var j struct {
		Estado string `json:"estado"`
	}
	// Con un vídeo grande el servidor tarda en verificar el hash y leer los metadatos.
	if _, err := c.pedirCopia(ctx, "POST", "/api/v1/subida/"+url.PathEscape(id)+"/completar", tJSON, []byte("{}"),
		10*time.Minute, []int{200}, &j); err != nil {
		return "", err
	}
	if j.Estado == "" {
		j.Estado = "guardada"
	}
	return j.Estado, nil
}

// Resumen devuelve los totales de la nube del usuario.
func (c *Cliente) Resumen(ctx context.Context) (Resumen, error) {
	var r Resumen
	_, err := c.pedirCopia(ctx, "GET", "/api/v1/resumen", "", nil, 60*time.Second, []int{200}, &r)
	return r, err
}

// Yo devuelve (usuario, nombre) de la cuenta de este token. Sirve para comprobar que sigue valiendo.
func (c *Cliente) Yo(ctx context.Context) (string, string, error) {
	var j struct {
		Usuario string `json:"usuario"`
		Nombre  string `json:"nombre"`
	}
	_, err := c.pedirCopia(ctx, "GET", "/api/v1/yo", "", nil, 60*time.Second, []int{200}, &j)
	if j.Nombre == "" {
		j.Nombre = j.Usuario
	}
	return j.Usuario, j.Nombre, err
}

// WebEntrada pide un pase de UN SOLO USO (dura un minuto) y devuelve la dirección para abrir la
// web ya dentro. El token nunca sale de aquí: en la dirección solo va ese pase.
func (c *Cliente) WebEntrada(ctx context.Context) (string, error) {
	var j struct {
		Codigo string `json:"codigo"`
	}
	if _, err := c.pedirCopia(ctx, "POST", "/api/v1/web-entrada", tJSON, []byte("{}"), 8*time.Second, []int{200}, &j); err != nil {
		return "", err
	}
	if strings.TrimSpace(j.Codigo) == "" {
		return "", &ErrorAPI{Mensaje: "Respuesta inesperada del servidor."}
	}
	return c.base + "/entrar-movil?codigo=" + url.QueryEscape(j.Codigo), nil
}

// Salir revoca el token de este equipo en el servidor (al cerrar sesión). Si falla, da igual:
// localmente se borra de todos modos.
func (c *Cliente) Salir(ctx context.Context) {
	_, _, _ = c.pedir(ctx, "POST", "/api/v1/salir", tJSON, []byte("{}"), 15*time.Second)
}

// EsCancelado dice si el error es una cancelación (pausa o salida), no un fallo.
func EsCancelado(err error) bool {
	return errors.Is(err, context.Canceled)
}

func (c *Cliente) String() string { return fmt.Sprintf("Cliente(%s)", c.base) }
