// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// API de la app Android (fase 2): copia automática de fotos y vídeos.
//
// Todas las rutas cuelgan de /api/v1/ y se autentican con un token «Bearer» (no con cookies),
// por eso se saltan el CSRF (ver conCSRF en servidor.go). El flujo de la app es:
//
//	POST /api/v1/acceder            → entra con usuario+contraseña y recibe un token
//	POST /api/v1/tiene              → pregunta por una lista de hashes (no subir duplicados)
//	POST /api/v1/subida/iniciar     → abre (o recupera) una subida reanudable por hash
//	PUT  /api/v1/subida/{id}?offset → manda un trozo; reanuda desde «recibido» si se cortó
//	POST /api/v1/subida/{id}/completar → verifica hash y tamaño e ingiere el medio
//	GET  /api/v1/resumen            → totales de la nube (para la pantalla de estado)
//	POST /api/v1/web-entrada        → pase de un solo uso (60 s) para abrir la web ya dentro
//	POST /api/v1/salir              → revoca el token de este móvil
//
// El aislamiento por usuario y el dedupe por sha256 son los mismos que en la web (fase 1): la
// app no puede ver ni tocar lo de otro usuario, y una foto que el servidor ya tiene no se
// vuelve a subir (ni aunque se reinstale la app).
package servidor

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"hispanube/internal/ajustes"
	"hispanube/internal/fotos"
	"hispanube/internal/medios"
	"hispanube/internal/subidas"
	"hispanube/internal/tokensapp"
	"hispanube/internal/usuarios"
)

// Clave de contexto para el id del token de la app (para poder revocarlo en /salir).
const ctxTokenID claveCtx = "token_app_id"

// topeTrozo limita cuánto se acepta en un solo PUT (defensa; la app sube en trozos pequeños).
const topeTrozo = 64 << 20 // 64 MiB

// maxSubidasAbiertas es cuántas subidas a medias puede tener un usuario a la vez (N-20): evita que
// se abran muchas con hashes distintos para ocupar temporales/cuota sin terminar ninguna.
const maxSubidasAbiertas = 10

// esHashHex64 valida que un hash sea sha256 en hexadecimal (64 caracteres 0-9a-f). (N-21)
func esHashHex64(h string) bool {
	if len(h) != 64 {
		return false
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// permiteNuevaSubida comprueba, para una subida NUEVA, el tope de subidas abiertas y la cuota (que
// ya cuenta las subidas a medias). Si no cabe, ya ha respondido y devuelve false. (N-20)
func (s *Servidor) permiteNuevaSubida(w http.ResponseWriter, r *http.Request, u *usuarios.Usuario, tamano int64) bool {
	if n, _, _ := s.almacenSubidas().ResumenAbiertas(r.Context(), u.ID); n >= maxSubidasAbiertas {
		escribirJSON(w, http.StatusTooManyRequests, map[string]string{
			"error": "tienes demasiadas subidas a medias; termínalas o espera a que se cierren antes de empezar otra"})
		return false
	}
	if s.cuotaSupera(r.Context(), u, tamano) {
		escribirJSON(w, http.StatusRequestEntityTooLarge, map[string]string{
			"error": "se ha alcanzado el límite de espacio de tu cuenta"})
		return false
	}
	return true
}

// conAPIAuth exige un token «Bearer» válido. Sin él, responde 401 JSON. Pone el usuario y el id
// del token en el contexto.
func (s *Servidor) conAPIAuth(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := ""
		if cab := r.Header.Get("Authorization"); strings.HasPrefix(cab, "Bearer ") {
			token = strings.TrimSpace(cab[len("Bearer "):])
		}
		t, err := tokensapp.Resolver(r.Context(), s.bd, token)
		if err != nil {
			s.registro.Error("al resolver el token de la app", "error", err)
			escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "error interno"})
			return
		}
		if t == nil {
			escribirJSON(w, http.StatusUnauthorized, map[string]string{"error": "token no válido o caducado"})
			return
		}
		u, err := usuarios.ObtenerPorID(r.Context(), s.bd, t.UsuarioID)
		if err != nil || u == nil {
			escribirJSON(w, http.StatusUnauthorized, map[string]string{"error": "token no válido"})
			return
		}
		// Cuenta deshabilitada: la ficha ya no vale (N-1). La revocamos para cortar de raíz.
		if !u.Habilitado {
			_ = tokensapp.Revocar(r.Context(), s.bd, t.ID)
			escribirJSON(w, http.StatusForbidden, map[string]string{"error": "Esta cuenta está deshabilitada."})
			return
		}
		// El administrador EXIGE 2FA y esta cuenta aún no lo tiene: la ficha no basta, que active el
		// segundo factor desde la web (N-4). Coherente con la web (conAuth).
		if !u.TotpActivo && ajustes.Bool(r.Context(), s.bd, ajustes.Exigir2FA) {
			escribirJSON(w, http.StatusForbidden, map[string]string{
				"error": "Tu administrador exige el segundo factor: actívalo desde la web para seguir usando la app."})
			return
		}
		ctx := context.WithValue(r.Context(), ctxUsuario, u)
		ctx = context.WithValue(ctx, ctxTokenID, t.ID)
		h(w, r.WithContext(ctx))
	})
}

func (s *Servidor) almacenSubidas() subidas.Almacen {
	return subidas.Almacen{BD: s.bd, DirTmp: filepath.Join(s.cfg.RutaDatos, "tmp", "subidas")}
}

// --- Acceso de la app ------------------------------------------------------------------------

func (s *Servidor) apiAccederAppHandler(w http.ResponseWriter, r *http.Request) {
	var ent struct {
		Usuario     string `json:"usuario"`
		Contrasena  string `json:"contrasena"`
		Dispositivo string `json:"dispositivo"`
		Codigo      string `json:"codigo"` // código TOTP (o de recuperación) si la cuenta tiene 2FA
	}
	if !decodificarJSON(w, r, &ent, 8<<10) {
		return
	}
	usuario := strings.TrimSpace(ent.Usuario)
	ip := ipCliente(r)
	claveCuenta := claveCuentaIP(usuario, ip)

	// Tope global por cuenta (menor a): retrasa si la cuenta está «caliente». No bloquea.
	s.retrasaSiCuentaCaliente(r.Context(), usuario)

	// Mismo freno de fuerza bruta que la web (por IP y por cuenta+IP, fail-open).
	if ok, falta := s.frenoIP.Permitido(ip); !ok {
		escribirJSON(w, http.StatusTooManyRequests, map[string]string{
			"error": "Demasiados intentos. Prueba otra vez dentro de " + redondearMin(falta) + "."})
		return
	}
	if ok, falta := s.frenoCuenta.Permitido(claveCuenta); !ok {
		escribirJSON(w, http.StatusTooManyRequests, map[string]string{
			"error": "Demasiados intentos con ese usuario. Prueba otra vez dentro de " + redondearMin(falta) + "."})
		return
	}

	u, err := usuarios.ObtenerPorUsuario(r.Context(), s.bd, usuario)
	if err != nil {
		s.registro.Error("buscar usuario en el acceso de la app", "error", err)
	}
	// Verificar SIEMPRE contra un hash (el real o uno de relleno) para tardar lo mismo.
	hash := usuarios.HashRelleno()
	if u != nil {
		hash = u.Hash
	}
	valido, _ := usuarios.VerificarContrasena(hash, ent.Contrasena)

	if u == nil || !valido {
		s.frenoIP.Fallo(ip)
		s.frenoCuenta.Fallo(claveCuenta)
		s.frenoCuentaGlobal.Fallo(claveGlobal(usuario)) // tope global por cuenta (menor a)
		s.registro.Info("acceso de app fallido", "ip", ip, "usuario", usuarioParaRegistro(usuario, u != nil))
		escribirJSON(w, http.StatusUnauthorized, map[string]string{"error": "Usuario o contraseña incorrectos."})
		return
	}
	s.frenoIP.Acierto(ip)
	s.frenoCuenta.Exito(claveCuenta)
	s.frenoCuentaGlobal.Acierto(claveGlobal(usuario))

	// Cuenta deshabilitada por el administrador: no puede entrar desde la app.
	if !u.Habilitado {
		escribirJSON(w, http.StatusForbidden, map[string]string{"error": "Esta cuenta está deshabilitada."})
		return
	}

	// Segundo factor (N-4): si la cuenta tiene 2FA activo, usuario+contraseña NO basta para dar una
	// ficha. Si la app manda el código, lo comprobamos aquí; si no, la rechazamos y le decimos que
	// use el código o que empareje el móvil con el QR (que ya exige una sesión web con 2FA).
	if u.TotpActivo {
		if strings.TrimSpace(ent.Codigo) == "" || !s.comprobarSegundoFactor(r.Context(), u, strings.TrimSpace(ent.Codigo)) {
			if strings.TrimSpace(ent.Codigo) != "" {
				s.frenoIP.Fallo(ip)
				s.frenoCuenta.Fallo(claveCuenta)
			}
			escribirJSON(w, http.StatusUnauthorized, map[string]string{
				"error": "Esta cuenta tiene segundo factor. Escribe el código de la app de códigos, o empareja el móvil con el QR de «Conectar móvil» de la web."})
			return
		}
	} else if ajustes.Bool(r.Context(), s.bd, ajustes.Exigir2FA) {
		// El administrador exige 2FA y esta cuenta aún no lo tiene: que lo active primero por la web.
		escribirJSON(w, http.StatusForbidden, map[string]string{
			"error": "Tu administrador exige el segundo factor: actívalo desde la web antes de entrar con la app."})
		return
	}

	token, err := tokensapp.Crear(r.Context(), s.bd, u.ID, ent.Dispositivo)
	if err != nil {
		s.registro.Error("crear token de app", "error", err)
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo abrir sesión"})
		return
	}
	s.registro.Info("acceso de app correcto", "usuario", u.Usuario, "ip", ip, "dispositivo", ent.Dispositivo)
	escribirJSON(w, http.StatusOK, map[string]any{
		"token":    token,
		"usuario":  u.Usuario,
		"nombre":   nombreParaSaludo(u.Nombre), // con la inicial en mayúscula, para el «Hola, …» de la app
		"es_admin": u.EsAdmin,
	})
}

func (s *Servidor) apiYoHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	resp := map[string]any{
		"usuario":  u.Usuario,
		"nombre":   nombreParaSaludo(u.Nombre), // con la inicial en mayúscula, para el «Hola, …» de la app
		"es_admin": u.EsAdmin,
	}
	// La versión se incluye para cualquier usuario AUTENTICADO: a quien ya tiene sesión no le
	// es una fuga, y mantiene compatible a la app ya instalada que la espera (N-18 revisado).
	resp["version"] = Version
	escribirJSON(w, http.StatusOK, resp)
}

func (s *Servidor) apiSalirAppHandler(w http.ResponseWriter, r *http.Request) {
	if id, ok := r.Context().Value(ctxTokenID).(int64); ok {
		if err := tokensapp.Revocar(r.Context(), s.bd, id); err != nil {
			s.registro.Error("revocar token de app", "error", err)
		}
	}
	escribirJSON(w, http.StatusOK, map[string]string{"estado": "sesión cerrada"})
}

// apiResumenHandler da los totales de la nube del usuario (para la pantalla de estado de la app).
func (s *Servidor) apiResumenHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	var n int64
	var bytes int64
	err := s.bd.QueryRowContext(r.Context(),
		`SELECT COUNT(*), COALESCE(SUM(tamano),0) FROM fotos WHERE usuario_id = ?`, u.ID).Scan(&n, &bytes)
	if err != nil {
		s.registro.Error("resumen de la nube", "error", err)
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo leer"})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"en_nube": n, "bytes": bytes})
}

// apiBorradasHandler expone las fotos que el usuario ha BORRADO en la web (están en la papelera).
// Es la pieza de servidor del SERVICIO DE SINCRONIZACIÓN DE BORRADOS: la app, SOLO si el usuario
// activó «Sincronizar borrados», pregunta por aquí, coteja por hash con el carrete y limpia del
// teléfono la copia local de las fotos que el usuario borró en la web y que ya están a salvo en la
// nube. La nube NO borra nada: las fotos siguen en la papelera (recuperables), solo se libera la
// copia local del móvil. Como aquí solo salen las que siguen en la nube (borrado = 1), nunca se
// propone quitar del teléfono algo que ya no esté guardado arriba.
func (s *Servidor) apiBorradasHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	borradas, err := fotos.FotosBorradasApp(r.Context(), s.bd, u.ID)
	if err != nil {
		s.registro.Error("borradas de la nube para la app", "error", err)
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo leer"})
		return
	}
	lista := make([]map[string]any, 0, len(borradas))
	for _, b := range borradas {
		lista = append(lista, map[string]any{
			"id":         b.ID,
			"hash":       b.Hash,
			"nombre":     b.Nombre,
			"borrado_en": b.BorradoEn.UTC().Format(time.RFC3339),
		})
	}
	escribirJSON(w, http.StatusOK, map[string]any{"borradas": lista})
}

// --- Dedupe por hash -------------------------------------------------------------------------

// apiTieneHandler recibe una lista de hashes sha256 y devuelve cuáles YA tiene el usuario en la
// nube. Así la app marca esas fotos como «copiadas» sin subir ni un byte.
func (s *Servidor) apiTieneHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	var ent struct {
		Hashes []string `json:"hashes"`
	}
	if !decodificarJSON(w, r, &ent, 256<<10) {
		return
	}
	if len(ent.Hashes) == 0 {
		escribirJSON(w, http.StatusOK, map[string]any{"tiene": []string{}})
		return
	}
	if len(ent.Hashes) > 1000 {
		ent.Hashes = ent.Hashes[:1000] // tope por petición; la app pregunta por tandas
	}
	tiene := []string{}
	for _, h := range ent.Hashes {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		var existe int
		err := s.bd.QueryRowContext(r.Context(),
			`SELECT 1 FROM fotos WHERE usuario_id = ? AND hash = ? LIMIT 1`, u.ID, h).Scan(&existe)
		if err == nil {
			tiene = append(tiene, h)
		}
	}
	escribirJSON(w, http.StatusOK, map[string]any{"tiene": tiene})
}

// --- Subida reanudable por trozos ------------------------------------------------------------

func (s *Servidor) apiSubidaIniciarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	var ent struct {
		Hash     string `json:"hash"`
		Nombre   string `json:"nombre"`
		Tamano   int64  `json:"tamano"`
		TomadaMS int64  `json:"tomada_ms"`
		Origen   string `json:"origen"` // carpeta del carrete (Camera, WhatsApp Images, Screenshots…)
	}
	if !decodificarJSON(w, r, &ent, 8<<10) {
		return
	}
	ent.Hash = strings.TrimSpace(strings.ToLower(ent.Hash))
	ent.Nombre = filepath.Base(ent.Nombre)
	ent.Origen = strings.TrimSpace(ent.Origen)
	if !esHashHex64(ent.Hash) { // N-21: el hash debe ser sha256 en hex, no solo tener 64 de largo
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "hash no válido"})
		return
	}
	if _, _, ok := medios.Reconocer(ent.Nombre); !ok {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "formato no admitido"})
		return
	}
	if ent.Tamano <= 0 || ent.Tamano > tamanoMaxFichero {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "tamaño no válido o demasiado grande"})
		return
	}

	// ¿La nube ya tiene esta foto de este usuario? Entonces no hay nada que subir.
	var yaID int64
	if err := s.bd.QueryRowContext(r.Context(),
		`SELECT id FROM fotos WHERE usuario_id = ? AND hash = ?`, u.ID, ent.Hash).Scan(&yaID); err == nil {
		escribirJSON(w, http.StatusOK, map[string]any{"estado": "duplicada", "id": yaID})
		return
	}

	// Si es una subida NUEVA (no una que se reanuda), limitar cuántas abiertas a la vez y
	// comprobar la cuota (que ya cuenta las subidas a medias). Al reanudar, ni se limita ni se
	// vuelve a sumar su tamaño (N-20).
	if existe, _ := s.almacenSubidas().PorHash(r.Context(), u.ID, ent.Hash); existe == nil {
		if !s.permiteNuevaSubida(w, r, u, ent.Tamano) {
			return
		}
	}

	sub, err := s.almacenSubidas().Iniciar(r.Context(), u.ID, ent.Hash, ent.Nombre, ent.Tamano, ent.TomadaMS, ent.Origen)
	if err != nil {
		s.registro.Error("iniciar subida", "error", err)
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo iniciar la subida"})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{
		"estado":    "continuar",
		"subida_id": sub.ID,
		"recibido":  sub.Recibido,
		"tamano":    sub.Tamano,
	})
}

func (s *Servidor) apiSubidaEstadoHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	sub, err := s.almacenSubidas().Obtener(r.Context(), r.PathValue("id"), u.ID)
	if err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "error interno"})
		return
	}
	if sub == nil {
		escribirJSON(w, http.StatusNotFound, map[string]string{"error": "subida desconocida"})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"recibido": sub.Recibido, "tamano": sub.Tamano})
}

func (s *Servidor) apiSubidaTrozoHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	alm := s.almacenSubidas()
	sub, err := alm.Obtener(r.Context(), r.PathValue("id"), u.ID)
	if err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "error interno"})
		return
	}
	if sub == nil {
		escribirJSON(w, http.StatusNotFound, map[string]string{"error": "subida desconocida"})
		return
	}
	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)

	r.Body = http.MaxBytesReader(w, r.Body, topeTrozo)
	recibido, err := alm.EscribirTrozo(r.Context(), sub, offset, r.Body, sub.Tamano)
	if errors.Is(err, subidas.ErrOffset) {
		// El cliente debe reanudar desde «recibido»: se lo decimos con 409.
		escribirJSON(w, http.StatusConflict, map[string]any{"error": "offset incorrecto", "recibido": recibido})
		return
	}
	if err != nil {
		s.registro.Error("escribir trozo", "error", err)
		escribirJSON(w, http.StatusBadRequest, map[string]any{"error": "no se pudo escribir el trozo", "recibido": recibido})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"recibido": recibido, "tamano": sub.Tamano})
}

func (s *Servidor) apiSubidaCompletarHandler(w http.ResponseWriter, r *http.Request) {
	u := usuarioActual(r)
	alm := s.almacenSubidas()
	sub, err := alm.Obtener(r.Context(), r.PathValue("id"), u.ID)
	if err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "error interno"})
		return
	}
	if sub == nil {
		escribirJSON(w, http.StatusNotFound, map[string]string{"error": "subida desconocida"})
		return
	}
	if err := alm.Verificar(sub); err != nil {
		s.registro.Info("verificación de subida fallida", "subida", sub.ID, "error", err)
		escribirJSON(w, http.StatusBadRequest, map[string]any{"error": "la subida no está completa o no coincide", "recibido": sub.Recibido})
		return
	}

	var fechaRespaldo time.Time
	if sub.TomadaMS > 0 {
		fechaRespaldo = time.UnixMilli(sub.TomadaMS)
	}
	res, err := s.ingesta.Ingerir(r.Context(), u.ID, u.Usuario, sub.RutaTmp, sub.Nombre, fechaRespaldo, sub.Origen)
	if err != nil {
		s.registro.Error("ingesta desde la app", "nombre", sub.Nombre, "error", err)
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo guardar"})
		return
	}
	alm.Cerrar(r.Context(), sub) // borra la fila y el temporal (el original ya se copió)
	s.cola.Despertar()           // que la cola genere la miniatura

	escribirJSON(w, http.StatusOK, map[string]any{"estado": res.Estado, "id": res.ID})
}

// --- Ayudante JSON ---------------------------------------------------------------------------

// decodificarJSON decodifica el cuerpo JSON en v, con tope de tamaño. Si falla, responde 400 y
// devuelve false (el handler debe salir).
func decodificarJSON(w http.ResponseWriter, r *http.Request, v any, maxBytes int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil && err != io.EOF {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "cuerpo no válido (se esperaba JSON)"})
		return false
	}
	return true
}
