// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Paquete servidor: el servidor HTTP de Hispa Nube (rutas, páginas, API, middleware).
package servidor

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"hispanube/internal/ajustes"
	"hispanube/internal/avisos"
	"hispanube/internal/cola"
	"hispanube/internal/config"
	"hispanube/internal/emparejamiento"
	"hispanube/internal/entradaweb"
	"hispanube/internal/fotos"
	"hispanube/internal/ratelimit"
	"hispanube/internal/sesiones"
	"hispanube/internal/totp"
	"hispanube/internal/usuarios"
	"hispanube/web"
)

// Version del servidor. Fase 5a (pulido): papelera de fotos, buscar, favoritos, fotos «puede que
// repetidas» por huella perceptual, versiones de ficheros, recuerdos, 2FA opcional y avisos.
const Version = "0.8.3"

const (
	cookieSesion = "nube_sesion"
	cookieCSRF   = "nube_csrf"
	cookie2FA    = "nube_2fa" // login a medias: falta el segundo factor
)

type claveCtx string

const (
	ctxUsuario claveCtx = "usuario"
	ctxSesion  claveCtx = "sesion" // la sesión web de la petición (para saber si viene de la app)
	ctxCSRF    claveCtx = "csrf"
)

// Servidor agrupa las dependencias de la aplicación web.
type Servidor struct {
	cfg                  config.Config
	bd                   *sql.DB
	registro             *slog.Logger
	plantillas           *template.Template
	inicio               time.Time
	cola                 *cola.Cola
	ingesta              fotos.Ingesta
	frenoIP              *ratelimit.Freno
	frenoCuenta          *ratelimit.Freno
	frenoCuentaGlobal    *ratelimit.Freno // tope ALTO por cuenta (todas las IP) que solo RETRASA
	frenoAdmin           *ratelimit.Freno
	frenoClavePublica    *ratelimit.Freno // intentos de contraseña de enlaces públicos
	frenoPublico         *ratelimit.Freno // peticiones a medios públicos (suave, fail-open)
	frenoPublicoDescarga *ratelimit.Freno // descargas públicas (/d/): trabajo caro, tope por IP bajo (N-15)

	// semLimpieza limita a unas pocas limpiezas EXIF/vídeo CARAS a la vez en toda la nube, para que
	// un puñado de descargas públicas simultáneas no tumben la Pi (CPU + disco). Ver N-15.
	semLimpieza chan struct{}

	// Segundo factor (2FA). La clave de cifrado del secreto se carga una sola vez de un fichero de
	// la carpeta de datos (nunca del repositorio). Las entradas «pendientes» guardan, en memoria,
	// el paso intermedio del login (contraseña correcta, falta el código) durante unos minutos.
	clave2FA    []byte
	clave2FAUna sync.Once
	pend2FA     map[string]pendiente2FA
	pend2FAMu   sync.Mutex

	// Caché de autenticación DAV (fase 5b): evita rehashear en cada sincronización.
	davCache   map[string]entradaDAVCache
	davCacheMu sync.Mutex
}

// pendiente2FA es un login a medias: la contraseña ya era correcta y falta el segundo factor.
type pendiente2FA struct {
	usuarioID int64
	expira    time.Time
	desdeApp  bool // el primer paso fue un pase de la app (no la contraseña): la sesión será «de la app»
}

// funcionesPlantilla son ayudantes disponibles en las plantillas (formato de fechas en español).
var funcionesPlantilla = template.FuncMap{
	// fechahora pinta en español y en la hora de casa una fecha guardada como texto en la base
	// («2026-12-20T11:47:46Z» → «20 de diciembre de 2026, 12:47»). Si no la entiende, la deja igual.
	"fechahora": fechaHoraDeTexto,
	"fecha": func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		meses := []string{"", "enero", "febrero", "marzo", "abril", "mayo", "junio",
			"julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}
		return itoa(t.Day()) + " de " + meses[int(t.Month())] + " de " + itoa(t.Year())
	},
	"suma": func(a, b int) int { return a + b },
}

// Nuevo construye el servidor con sus plantillas, la cola de miniaturas y los frenos.
func Nuevo(cfg config.Config, bd *sql.DB, registro *slog.Logger) *Servidor {
	plantillas := template.Must(template.New("").Funcs(funcionesPlantilla).ParseFS(web.Plantillas, "plantillas/*.html"))
	return &Servidor{
		cfg:        cfg,
		bd:         bd,
		registro:   registro,
		plantillas: plantillas,
		inicio:     time.Now(),
		cola:       cola.Nueva(bd, cfg.RutaMiniaturas, cfg.TrabajadoresMiniaturas, registro),
		ingesta:    fotos.Ingesta{BD: bd, RutaOriginales: cfg.RutaOriginales},
		// Freno de fuerza bruta: 8 fallos en 15 min ⇒ 15 min de bloqueo. Fail-open.
		frenoIP:     ratelimit.Nuevo(12, 15*time.Minute, 15*time.Minute),
		frenoCuenta: ratelimit.Nuevo(8, 15*time.Minute, 15*time.Minute),
		// Tope ALTO por cuenta sumando TODAS las IP: no bloquea (nunca se mira Permitido), solo
		// cuenta; al pasarse, el login de esa cuenta se RETRASA un poco, para que una ráfaga
		// distribuida (muchas IP contra una cuenta) no salga gratis (menor a).
		frenoCuentaGlobal: ratelimit.Nuevo(topeGlobalCuenta, time.Hour, time.Hour),
		// Freno suave de las acciones del panel (ya autenticadas como admin): evita abusos.
		frenoAdmin: ratelimit.Nuevo(60, 5*time.Minute, 5*time.Minute),
		// Contraseña de los enlaces públicos: frena el probar contraseñas por IP.
		frenoClavePublica: ratelimit.Nuevo(10, 15*time.Minute, 15*time.Minute),
		// Medios públicos: tope generoso por IP (una galería carga muchas miniaturas de golpe).
		frenoPublico: ratelimit.Nuevo(600, time.Minute, time.Minute),
		// Descargas públicas (/d/): cada una puede lanzar ffmpeg/libvips → tope por IP MUCHO más
		// bajo (N-15). 30 por minuto por IP es de sobra para una persona bajando fotos.
		frenoPublicoDescarga: ratelimit.Nuevo(30, time.Minute, time.Minute),
		// Como mucho 3 limpiezas caras (ffmpeg/libvips) a la vez en toda la nube.
		semLimpieza: make(chan struct{}, 3),
		pend2FA:     map[string]pendiente2FA{},
		davCache:    map[string]entradaDAVCache{},
	}
}

// claveTOTP carga (y crea si falta) la clave de cifrado del secreto del 2FA, una sola vez.
func (s *Servidor) claveTOTP() []byte {
	s.clave2FAUna.Do(func() {
		ruta := filepath.Join(s.cfg.RutaDatos, "clave_totp.bin")
		clave, err := totp.CargarClave(ruta)
		if err != nil {
			s.registro.Error("no se pudo cargar la clave de cifrado del 2FA", "error", err)
			return
		}
		s.clave2FA = clave
	})
	return s.clave2FA
}

// ArrancarTareas pone en marcha la cola de miniaturas y la limpieza periódica.
func (s *Servidor) ArrancarTareas(ctx context.Context) {
	s.cola.Arrancar(ctx)
	go s.mantenimiento(ctx)
}

func (s *Servidor) mantenimiento(ctx context.Context) {
	s.tareasPeriodicas(ctx) // una pasada al arrancar
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_ = sesiones.LimpiarCaducadas(ctx, s.bd)
			_ = entradaweb.LimpiarCaducadas(ctx, s.bd)     // pases app→web caducados o usados
			_ = emparejamiento.LimpiarCaducados(ctx, s.bd) // códigos de QR caducados o usados
			s.frenoIP.Limpiar()
			s.frenoCuenta.Limpiar()
			s.frenoClavePublica.Limpiar()
			s.frenoPublico.Limpiar()
			s.frenoPublicoDescarga.Limpiar()
			s.limpiarPendientes2FA()
			s.purgarCachePublico()
			s.podarSubidasAbandonadas(ctx)
			s.tareasPeriodicas(ctx)
		}
	}
}

// podarSubidasAbandonadas borra las subidas a medias que llevan mucho sin tocarse (N-20): libera
// los temporales del disco y el hueco de cuota/número que ocupaban.
func (s *Servidor) podarSubidasAbandonadas(ctx context.Context) {
	n, err := s.almacenSubidas().PodarAntiguas(ctx, time.Now().Add(-48*time.Hour))
	if err != nil {
		s.registro.Error("podar subidas abandonadas", "error", err)
		return
	}
	if n > 0 {
		s.registro.Info("subidas abandonadas podadas", "cuantas", n)
	}
}

// Manejador devuelve el enrutador con todas las rutas y los middleware comunes.
func (s *Servidor) Manejador() http.Handler {
	mux := http.NewServeMux()

	// Públicas (dentro de la LAN; nginx ya cierra la puerta a internet en la fase 1).
	mux.HandleFunc("GET /salud", s.saludHandler)
	mux.HandleFunc("GET /{$}", s.raizHandler)
	mux.HandleFunc("GET /acceder", s.accederFormHandler)
	mux.HandleFunc("POST /acceder", s.accederHacerHandler)
	mux.HandleFunc("POST /acceder/2fa", s.acceder2FAHandler) // segundo paso del acceso (código TOTP)
	// Pase de la app a la web (un solo uso, 60 s): abre sesión sin volver a pedir la contraseña.
	mux.HandleFunc("GET /entrar-movil", s.entrarMovilHandler)
	mux.HandleFunc("POST /entrar-movil", s.entrarMovilHandler) // confirmar el cambio de cuenta
	// Volver a escribir la contraseña desde una sesión abierta con la app (W-1), para lo delicado.
	mux.Handle("GET /confirmar", s.conAuth(s.confirmarFormHandler))
	mux.Handle("POST /confirmar", s.conAuth(s.confirmarHacerHandler))

	// Enlaces públicos (compartir con gente SIN cuenta). Son las ÚNICAS páginas sin login además
	// de /acceder, /salud y /emparejar. No pasan por conAuth.
	mux.HandleFunc("GET /c/{token}", s.publicoPaginaHandler)
	mux.HandleFunc("POST /c/{token}/clave", s.publicoClaveHandler)
	mux.HandleFunc("GET /c/{token}/m/{id}", s.publicoMiniaturaHandler)
	mux.HandleFunc("GET /c/{token}/ver/{id}", s.publicoVerHandler)
	mux.HandleFunc("GET /c/{token}/d/{id}", s.publicoDescargarHandler)
	// Archivos y carpetas públicos (fase 4).
	mux.HandleFunc("GET /c/{token}/a/carpeta/{cid}", s.publicoCarpetaHandler)
	mux.HandleFunc("GET /c/{token}/a/carpeta/{cid}/zip", s.publicoCarpetaZipHandler)
	mux.HandleFunc("GET /c/{token}/a/zip", s.publicoCarpetaZipHandler)
	mux.HandleFunc("GET /c/{token}/a/ver/{id}", s.publicoArchivoVerHandler)
	mux.HandleFunc("GET /c/{token}/a/descargar/{id}", s.publicoArchivoDescargarHandler)

	sub, _ := fs.Sub(web.Estaticos, "estaticos")
	mux.Handle("GET /estaticos/", http.StripPrefix("/estaticos/", http.FileServer(http.FS(sub))))

	// Protegidas (requieren sesión).
	mux.Handle("POST /salir", s.conAuth(s.salirHandler))
	mux.Handle("GET /conectar-movil", s.conIdentidad(s.conectarMovilPaginaHandler))
	mux.Handle("GET /conectar-movil/qr", s.conIdentidad(s.conectarMovilQrHandler))
	mux.Handle("GET /fotos", s.conAuth(s.fotosPaginaHandler))
	mux.Handle("GET /api/fotos", s.conAuth(s.apiFotosHandler))
	mux.Handle("GET /api/fotos/ids", s.conAuth(s.apiFotosIDsHandler))        // ids para «Seleccionar todo»
	mux.Handle("POST /api/fotos/borrar", s.conAuth(s.apiFotosBorrarHandler)) // borrado en bloque a la papelera
	mux.Handle("GET /origenes", s.conAuth(s.origenesPaginaHandler))          // colecciones por procedencia
	mux.Handle("GET /api/origenes", s.conAuth(s.apiOrigenesHandler))
	mux.Handle("GET /origen", s.conAuth(s.origenPaginaHandler)) // una colección (?o=nombre)
	mux.Handle("GET /subir", s.conAuth(s.subirPaginaHandler))
	mux.Handle("POST /api/subir", s.conAuth(s.apiSubirHandler))
	mux.Handle("GET /miniatura/{id}", s.conAuth(s.miniaturaHandler))
	mux.Handle("GET /original/{id}", s.conAuth(s.originalHandler))
	mux.Handle("GET /descargar/{id}", s.conAuth(s.descargarHandler))
	mux.Handle("GET /foto/{id}", s.conAuth(s.fotoPaginaHandler))

	mux.Handle("GET /albumes", s.conAuth(s.albumesPaginaHandler))
	mux.Handle("GET /api/albumes", s.conAuth(s.apiListarAlbumesHandler))
	mux.Handle("POST /api/albumes", s.conAuth(s.apiCrearAlbumHandler))
	mux.Handle("GET /album/{id}", s.conAuth(s.albumPaginaHandler))
	mux.Handle("GET /api/albumes/{id}/fotos", s.conAuth(s.apiFotosDeAlbumHandler))
	mux.Handle("POST /api/albumes/{id}/fotos", s.conAuth(s.apiAnadirAlbumHandler))
	mux.Handle("POST /api/albumes/{id}/quitar", s.conAuth(s.apiQuitarAlbumHandler))
	mux.Handle("POST /api/albumes/{id}/borrar", s.conAuth(s.apiBorrarAlbumHandler))

	// --- Archivos, carpetas y documentos (fase 4) -------------------------------------------
	mux.Handle("GET /archivos", s.conAuth(s.archivosPaginaHandler))
	mux.Handle("GET /papelera", s.conAuth(s.papeleraPaginaHandler))
	mux.Handle("POST /archivos/subir", s.conAuth(s.archSubirMultipartHandler))
	mux.Handle("POST /papelera/vaciar", s.conAuth(s.papeleraVaciarHandler))
	// Carpetas.
	mux.Handle("POST /archivos/carpeta/crear", s.conAuth(s.archCrearCarpetaHandler))
	mux.Handle("POST /archivos/carpeta/{id}/renombrar", s.conAuth(s.archRenombrarCarpetaHandler))
	mux.Handle("POST /archivos/carpeta/{id}/mover", s.conAuth(s.archMoverCarpetaHandler))
	mux.Handle("POST /archivos/carpeta/{id}/borrar", s.conAuth(s.archBorrarCarpetaHandler))
	mux.Handle("POST /archivos/carpeta/{id}/restaurar", s.conAuth(s.archRestaurarCarpetaHandler))
	mux.Handle("POST /archivos/carpeta/{id}/purgar", s.conAuth(s.archPurgarCarpetaHandler))
	mux.Handle("GET /archivos/carpeta/{id}/zip", s.conAuth(s.archZipCarpetaHandler))
	// Ficheros.
	mux.Handle("POST /archivos/{id}/renombrar", s.conAuth(s.archRenombrarHandler))
	mux.Handle("POST /archivos/{id}/mover", s.conAuth(s.archMoverHandler))
	mux.Handle("POST /archivos/{id}/borrar", s.conAuth(s.archBorrarHandler))
	mux.Handle("POST /archivos/{id}/restaurar", s.conAuth(s.archRestaurarHandler))
	mux.Handle("POST /archivos/{id}/purgar", s.conAuth(s.archPurgarHandler))
	mux.Handle("GET /archivos/{id}/ver", s.conAuth(s.archVerHandler))
	mux.Handle("GET /archivos/{id}/descargar", s.conAuth(s.archDescargarHandler))
	// Subida reanudable por trozos (API; cookie + CSRF, como el resto de la web).
	mux.Handle("POST /api/archivos/subida/iniciar", s.conAuth(s.apiArchSubidaIniciarHandler))
	mux.Handle("PUT /api/archivos/subida/{id}", s.conAuth(s.apiArchSubidaTrozoHandler))
	mux.Handle("POST /api/archivos/subida/{id}/completar", s.conAuth(s.apiArchSubidaCompletarHandler))

	// --- Compartir (fase 3) -----------------------------------------------------------------
	mux.Handle("GET /compartido", s.conAuth(s.compartidoPaginaHandler))
	mux.Handle("GET /compartido-conmigo", s.conAuth(s.compartidoConmigoPaginaHandler))
	mux.Handle("GET /compartido/album/{id}", s.conAuth(s.compartidoAlbumPaginaHandler))
	mux.Handle("GET /api/compartido/album/{id}/fotos", s.conAuth(s.apiCompartidoAlbumFotosHandler))
	mux.Handle("POST /api/compartido/album/{id}/anadir", s.conAuth(s.apiCompartidoAnadirHandler))
	mux.Handle("POST /api/compartido/album/{id}/quitar", s.conAuth(s.apiCompartidoQuitarHandler))
	mux.Handle("GET /compartido/miniatura/{id}", s.conAuth(s.compartidoMiniaturaHandler))
	mux.Handle("GET /compartido/original/{id}", s.conAuth(s.compartidoOriginalHandler))
	mux.Handle("GET /compartido/descargar/{id}", s.conAuth(s.compartidoDescargarHandler))
	// Carpetas y ficheros compartidos conmigo (fase 4).
	mux.Handle("GET /compartido/carpeta/{id}", s.conAuth(s.compartidoCarpetaPaginaHandler))
	mux.Handle("GET /compartido/carpeta/{id}/zip", s.conAuth(s.compartidoCarpetaZipHandler))
	mux.Handle("POST /compartido/carpeta/{id}/subir", s.conAuth(s.compartidoCarpetaSubirHandler))
	mux.Handle("POST /compartido/carpeta/{id}/carpeta", s.conAuth(s.compartidoCarpetaNuevaHandler))
	mux.Handle("GET /compartido/archivo/{id}/ver", s.conAuth(s.compartidoArchivoVerHandler))
	mux.Handle("GET /compartido/archivo/{id}/descargar", s.conAuth(s.compartidoArchivoDescargarHandler))
	mux.Handle("GET /api/compartir/destinos", s.conAuth(s.apiDestinosHandler))
	mux.Handle("POST /api/compartir/enlace", s.conAuth(s.apiCrearEnlaceHandler))
	mux.Handle("POST /api/compartir/enlace/{id}/revocar", s.conAuth(s.apiRevocarEnlaceHandler))
	mux.Handle("POST /api/compartir/usuario", s.conAuth(s.apiCompartirHandler))
	mux.Handle("POST /api/compartir/{id}/revocar", s.conAuth(s.apiRevocarComparticionHandler))

	// --- API de la app Android (fase 2): copia automática -----------------------------------
	// Se autentica con token «Bearer» (no cookies), por eso se salta el CSRF (ver conCSRF).
	// Cada token es revocable y se guarda en la base solo como hash (nunca en claro).
	mux.HandleFunc("POST /api/v1/acceder", s.apiAccederAppHandler)  // login de la app → token
	mux.HandleFunc("POST /api/v1/emparejar", s.apiEmparejarHandler) // canjear el código del QR → token
	mux.Handle("GET /api/v1/yo", s.conAPIAuth(s.apiYoHandler))
	mux.Handle("POST /api/v1/salir", s.conAPIAuth(s.apiSalirAppHandler))         // revoca el token
	mux.Handle("POST /api/v1/web-entrada", s.conAPIAuth(s.apiWebEntradaHandler)) // pase para abrir la web
	mux.Handle("GET /api/v1/resumen", s.conAPIAuth(s.apiResumenHandler))         // totales de la nube
	mux.Handle("GET /api/v1/borradas", s.conAPIAuth(s.apiBorradasHandler))       // qué borró en la web (papelera)
	mux.Handle("POST /api/v1/tiene", s.conAPIAuth(s.apiTieneHandler))            // ¿tienes estos hashes?
	mux.Handle("POST /api/v1/subida/iniciar", s.conAPIAuth(s.apiSubidaIniciarHandler))
	mux.Handle("GET /api/v1/subida/{id}", s.conAPIAuth(s.apiSubidaEstadoHandler))
	mux.Handle("PUT /api/v1/subida/{id}", s.conAPIAuth(s.apiSubidaTrozoHandler))
	mux.Handle("POST /api/v1/subida/{id}/completar", s.conAPIAuth(s.apiSubidaCompletarHandler))

	// --- Panel de administración (SOLO administrador) ---------------------------------------
	// La condición de administrador se comprueba en el servidor en conAdmin (no basta con
	// ocultar el menú); un usuario normal recibe 403 si llama a estas rutas a mano. Todo con
	// CSRF (conCSRF) y un freno por IP en las acciones que cambian estado.
	mux.Handle("GET /admin", s.conAdmin(s.adminPaginaHandler))
	mux.Handle("POST /admin/usuarios/crear", s.conAdmin(s.adminCrearUsuarioHandler))
	mux.Handle("POST /admin/usuarios/{id}/admin", s.conAdmin(s.adminAdminUsuarioHandler))
	mux.Handle("POST /admin/usuarios/{id}/habilitar", s.conAdmin(s.adminHabilitarUsuarioHandler))
	mux.Handle("POST /admin/usuarios/{id}/reset", s.conAdmin(s.adminResetUsuarioHandler))
	mux.Handle("POST /admin/usuarios/{id}/nombre", s.conAdmin(s.adminNombreUsuarioHandler))
	mux.Handle("POST /admin/usuarios/{id}/cuota", s.conAdmin(s.adminCuotaUsuarioHandler))
	mux.Handle("POST /admin/usuarios/{id}/eliminar", s.conAdmin(s.adminEliminarUsuarioHandler))
	mux.Handle("POST /admin/grupos/crear", s.conAdmin(s.adminCrearGrupoHandler))
	mux.Handle("POST /admin/grupos/{id}/renombrar", s.conAdmin(s.adminRenombrarGrupoHandler))
	mux.Handle("POST /admin/grupos/{id}/borrar", s.conAdmin(s.adminBorrarGrupoHandler))
	mux.Handle("POST /admin/grupos/{id}/anadir", s.conAdmin(s.adminAnadirAGrupoHandler))
	mux.Handle("POST /admin/grupos/{id}/quitar", s.conAdmin(s.adminQuitarDeGrupoHandler))
	mux.Handle("GET /admin/compartido", s.conAdmin(s.adminCompartidoPaginaHandler))
	mux.Handle("POST /admin/compartido/enlace/{id}/revocar", s.conAdmin(s.adminRevocarEnlaceHandler))
	mux.Handle("POST /admin/compartido/comparticion/{id}/revocar", s.conAdmin(s.adminRevocarComparticionHandler))

	// --- Fase 5a: papelera de fotos, favoritos, buscar, recuerdos, repetidas, avisos ------------
	mux.Handle("POST /foto/{id}/borrar", s.conAuth(s.fotoBorrarHandler))
	mux.Handle("POST /foto/{id}/restaurar", s.conAuth(s.fotoRestaurarHandler))
	mux.Handle("POST /foto/{id}/purgar", s.conAuth(s.fotoPurgarHandler))
	mux.Handle("POST /foto/{id}/favorito", s.conAuth(s.fotoFavoritoHandler))
	mux.Handle("GET /papelera-fotos", s.conAuth(s.papeleraFotosPaginaHandler))
	mux.Handle("POST /papelera-fotos/vaciar", s.conAuth(s.papeleraFotosVaciarHandler))
	mux.Handle("POST /papelera-fotos/restaurar-todas", s.conAuth(s.papeleraFotosRestaurarTodasHandler))

	mux.Handle("GET /favoritos", s.conAuth(s.favoritosPaginaHandler))
	mux.Handle("POST /archivos/{id}/favorito", s.conAuth(s.archFavoritoHandler))

	mux.Handle("GET /buscar", s.conAuth(s.buscarPaginaHandler))
	mux.Handle("GET /recuerdos", s.conAuth(s.recuerdosPaginaHandler))
	mux.Handle("GET /repetidas", s.conAuth(s.repetidasPaginaHandler))
	mux.Handle("POST /repetidas/borrar", s.conAuth(s.repetidasBorrarHandler))

	mux.Handle("GET /avisos", s.conAuth(s.avisosPaginaHandler))

	// Versiones de ficheros (fase 5a).
	mux.Handle("GET /archivos/{id}/versiones", s.conAuth(s.archVersionesPaginaHandler))
	mux.Handle("GET /archivos/version/{id}/ver", s.conAuth(s.archVersionVerHandler))
	mux.Handle("GET /archivos/version/{id}/descargar", s.conAuth(s.archVersionDescargarHandler))
	mux.Handle("POST /archivos/version/{id}/restaurar", s.conAuth(s.archVersionRestaurarHandler))

	// Seguridad / segundo factor (2FA) del propio usuario (fase 5a). Ver la página vale con cualquier
	// sesión; CAMBIAR algo exige haber escrito la contraseña en este navegador (conIdentidad, W-1).
	mux.Handle("GET /seguridad", s.conAuth(s.seguridadPaginaHandler))
	mux.Handle("GET /seguridad/2fa/qr", s.conIdentidad(s.seguridad2FAQrHandler))
	mux.Handle("POST /seguridad/2fa/iniciar", s.conIdentidad(s.seguridad2FAIniciarHandler))
	mux.Handle("POST /seguridad/2fa/activar", s.conIdentidad(s.seguridad2FAActivarHandler))
	mux.Handle("POST /seguridad/2fa/desactivar", s.conIdentidad(s.seguridad2FADesactivarHandler))
	mux.Handle("POST /seguridad/2fa/recuperacion", s.conIdentidad(s.seguridad2FARecuperacionHandler))

	// Ajustes y 2FA desde el panel de administración (fase 5a).
	mux.Handle("POST /admin/ajustes", s.conAdmin(s.adminAjustesHandler))
	mux.Handle("POST /admin/usuarios/{id}/quitar-2fa", s.conAdmin(s.adminQuitar2FAHandler))

	// --- Descubrimiento y servidor CardDAV/CalDAV (fase 5b) ----------------------------------
	// Sin cookies: usan Basic Auth (o contraseña de aplicación) sobre HTTPS; se saltan el CSRF.
	mux.HandleFunc("/.well-known/carddav", s.bienConocidoHandler)
	mux.HandleFunc("/.well-known/caldav", s.bienConocidoHandler)
	mux.HandleFunc("/dav", s.davHandler)
	mux.HandleFunc("/dav/", s.davHandler)

	// --- Agenda en la web (fase 5b): ver/editar contactos y calendario, export/import ---------
	mux.Handle("GET /contactos", s.conAuth(s.contactosPaginaHandler))
	mux.Handle("GET /contactos/nuevo", s.conAuth(s.contactoNuevoFormHandler))
	mux.Handle("POST /contactos/nuevo", s.conAuth(s.contactoNuevoGuardarHandler))
	mux.Handle("GET /contactos/exportar.vcf", s.conAuth(s.contactosExportarHandler))
	mux.Handle("POST /contactos/importar", s.conAuth(s.contactosImportarHandler))
	mux.Handle("GET /contactos/{id}/editar", s.conAuth(s.contactoEditarFormHandler))
	mux.Handle("POST /contactos/{id}/editar", s.conAuth(s.contactoEditarGuardarHandler))
	mux.Handle("POST /contactos/{id}/borrar", s.conAuth(s.contactoBorrarHandler))

	mux.Handle("GET /calendario", s.conAuth(s.calendarioPaginaHandler))
	mux.Handle("GET /calendario/nuevo", s.conAuth(s.eventoNuevoFormHandler))
	mux.Handle("POST /calendario/nuevo", s.conAuth(s.eventoNuevoGuardarHandler))
	mux.Handle("GET /calendario/exportar.ics", s.conAuth(s.calendarioExportarHandler))
	mux.Handle("POST /calendario/importar", s.conAuth(s.calendarioImportarHandler))
	mux.Handle("GET /calendario/{id}/editar", s.conAuth(s.eventoEditarFormHandler))
	mux.Handle("POST /calendario/{id}/editar", s.conAuth(s.eventoEditarGuardarHandler))
	mux.Handle("POST /calendario/{id}/borrar", s.conAuth(s.eventoBorrarHandler))

	// Contraseñas de aplicación (gestión desde la página de Seguridad).
	mux.Handle("POST /seguridad/app/crear", s.conIdentidad(s.appPassCrearHandler))
	mux.Handle("POST /seguridad/app/{id}/revocar", s.conIdentidad(s.appPassRevocarHandler))

	// Cambiar MI propia contraseña (pidiendo la actual) y gestionar MIS dispositivos y sesiones.
	mux.Handle("POST /seguridad/contrasena", s.conIdentidad(s.miContrasenaHandler))                   // N-2
	mux.Handle("POST /seguridad/sesiones/cerrar-otras", s.conIdentidad(s.cerrarOtrasSesionesHandler)) // N-12
	mux.Handle("POST /seguridad/sesiones/cerrar-todas", s.conIdentidad(s.cerrarTodasSesionesHandler)) // N-2/N-12
	mux.Handle("POST /seguridad/sesiones/{id}/cerrar", s.conIdentidad(s.cerrarUnaSesionHandler))      // N-12
	mux.Handle("POST /seguridad/tokens/{id}/revocar", s.conIdentidad(s.revocarTokenAppHandler))       // N-12

	return s.conCabecerasSeguridad(s.conRegistro(s.conPaginaAmable(s.conCSRF(mux))))
}

// rutaPermitidaSin2FA son las rutas que una cuenta a la que se le exige el 2FA puede usar ANTES de
// tenerlo activado (lo justo para activarlo o salir).
func rutaPermitidaSin2FA(ruta string) bool {
	switch ruta {
	case "/salir", "/confirmar", "/seguridad", "/seguridad/2fa/qr", "/seguridad/2fa/iniciar",
		"/seguridad/2fa/activar", "/seguridad/2fa/desactivar", "/seguridad/2fa/recuperacion":
		return true
	}
	return false
}

// --- Middleware ------------------------------------------------------------------------------

// conCSRF garantiza una cookie CSRF y, en los métodos que cambian estado, exige que el formulario
// (o la cabecera X-CSRF-Token) traiga el mismo valor (patrón «doble envío»). Funciona antes y
// después de entrar, sin necesidad de guardar nada en la base.
func (s *Servidor) conCSRF(siguiente http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// La API de la app (/api/v1/) se autentica con un token «Bearer», no con cookies:
		// el CSRF (que protege a las peticiones autenticadas por cookie de sesión) no le
		// aplica, así que se salta esta comprobación para esas rutas.
		if strings.HasPrefix(r.URL.Path, "/api/v1/") ||
			strings.HasPrefix(r.URL.Path, "/dav/") || r.URL.Path == "/dav" ||
			strings.HasPrefix(r.URL.Path, "/.well-known/") {
			siguiente.ServeHTTP(w, r)
			return
		}
		token := ""
		if c, err := r.Cookie(cookieCSRF); err == nil && len(c.Value) >= 32 {
			token = c.Value
		}
		if token == "" {
			token = aleatorio(32)
			http.SetCookie(w, s.cookie(r, cookieCSRF, token, int(sesiones.Duracion.Seconds())))
		}

		if esMetodoInseguro(r.Method) {
			enviado := r.Header.Get("X-CSRF-Token")
			ct := r.Header.Get("Content-Type")
			if enviado == "" && strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
				// Un formulario normal es pequeño: lo acotamos (nadie debería mandar megas aquí).
				r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MiB de sobra para un formulario
				_ = r.ParseForm()
				enviado = r.PostForm.Get("_csrf")
			}
			if enviado == "" && strings.HasPrefix(ct, "multipart/form-data") {
				// NO analizamos el multipart antes de saber quién es: ParseMultipartForm vuelca los
				// ficheros a disco SIN tope total (nginx deja 2 GB) y, en una petición SIN sesión,
				// permitiría llenar /tmp (RAM con PrivateTmp) sin autenticarse (N-7). Solo lo
				// analizamos si ya hay una sesión válida detrás; si no, acotamos el cuerpo y a la
				// calle. Los formularios con ficheros de la web van todos tras iniciar sesión.
				if s.usuarioDeSesion(r) == nil {
					r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
					http.Error(w, "petición no válida (hace falta iniciar sesión).", http.StatusForbidden)
					return
				}
				_ = r.ParseMultipartForm(16 << 20)
				enviado = r.PostFormValue("_csrf")
			}
			if subtle.ConstantTimeCompare([]byte(enviado), []byte(token)) != 1 {
				http.Error(w, "petición no válida (falta la comprobación de seguridad). Recarga la página.", http.StatusForbidden)
				return
			}
		}

		ctx := context.WithValue(r.Context(), ctxCSRF, token)
		siguiente.ServeHTTP(w, r.WithContext(ctx))
	})
}

// conAuth exige sesión válida. Sin ella, redirige al acceso (páginas) o responde 401 (API/recursos).
func (s *Servidor) conAuth(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ses := s.sesionActual(r)
		if u == nil {
			if esPagina(r.URL.Path) || esNavegacion(r) {
				http.Redirect(w, r, s.prefijo(r)+"/acceder", http.StatusSeeOther)
				return
			}
			escribirJSON(w, http.StatusUnauthorized, map[string]string{"error": "no has iniciado sesión"})
			return
		}
		// Si el administrador EXIGE el segundo factor y esta cuenta aún no lo tiene, no puede usar
		// nada hasta activarlo: se la manda a «Seguridad» (salvo las rutas que necesita para eso).
		if !u.TotpActivo && !rutaPermitidaSin2FA(r.URL.Path) && ajustes.Bool(r.Context(), s.bd, ajustes.Exigir2FA) {
			if esPagina(r.URL.Path) || esNavegacion(r) {
				http.Redirect(w, r, s.prefijo(r)+"/seguridad?exigir=1", http.StatusSeeOther)
				return
			}
			escribirJSON(w, http.StatusForbidden, map[string]string{"error": "tu administrador exige activar el segundo factor"})
			return
		}
		ctx := context.WithValue(r.Context(), ctxUsuario, u)
		ctx = context.WithValue(ctx, ctxSesion, ses)
		h(w, r.WithContext(ctx))
	})
}

// conCabecerasSeguridad pone en TODAS las respuestas las cabeceras de seguridad del navegador
// (N-8): política de contenido (CSP) que impide cargar recursos de fuera y enmarcar la página
// (anti-clickjacking), nosniff, Referrer-Policy y —solo por HTTPS— HSTS. La CSP permite estilos y
// controladores en línea (onsubmit=…, que usan las páginas) pero NO scripts externos, y las fotos
// solo del propio servidor: así no rompe las galerías ni los visores (todo es del mismo origen).
func (s *Servidor) conCabecerasSeguridad(siguiente http.Handler) http.Handler {
	const csp = "default-src 'self'; " +
		"script-src 'self'; " + // N-19: sin 'unsafe-inline'; los scripts van en ficheros de /estaticos
		"style-src 'self' 'unsafe-inline'; " +
		"img-src 'self' data: blob:; " +
		"media-src 'self' blob:; " +
		"font-src 'self'; " +
		"connect-src 'self'; " +
		"object-src 'none'; " +
		"base-uri 'self'; " +
		"frame-ancestors 'none'; " +
		"form-action 'self'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		if esHTTPS(r) {
			h.Set("Strict-Transport-Security", "max-age=15552000; includeSubDomains")
		}
		siguiente.ServeHTTP(w, r)
	})
}

// conRegistro anota cada petición (sin tokens ni contraseñas).
func (s *Servidor) conRegistro(siguiente http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inicio := time.Now()
		capt := &capturaEstado{ResponseWriter: w, estado: http.StatusOK}
		siguiente.ServeHTTP(capt, r)
		s.registro.Info("peticion",
			"metodo", r.Method, "ruta", r.URL.Path,
			"estado", capt.estado, "ms", time.Since(inicio).Milliseconds(),
			"ip", ipCliente(r))
	})
}

// --- Helpers ---------------------------------------------------------------------------------

// prefijo es la subruta por la que nos sirve nginx (p. ej. «/nube»), o «» si se accede directo.
func (s *Servidor) prefijo(r *http.Request) string {
	p := strings.TrimRight(r.Header.Get("X-Forwarded-Prefix"), "/")
	return p
}

// cookie construye una cookie segura coherente con la subruta y el esquema (https tras nginx).
func (s *Servidor) cookie(r *http.Request, nombre, valor string, maxEdad int) *http.Cookie {
	ruta := s.prefijo(r) + "/"
	return &http.Cookie{
		Name:     nombre,
		Value:    valor,
		Path:     ruta,
		HttpOnly: true,
		Secure:   esHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxEdad,
	}
}

func (s *Servidor) usuarioDeSesion(r *http.Request) *usuarios.Usuario {
	u, _ := s.sesionActual(r)
	return u
}

// sesionActual devuelve el usuario de la cookie de sesión de este navegador y la propia sesión
// (de la que se saca si se abrió con la contraseña o con un pase de la app). (nil, nil) si no hay.
func (s *Servidor) sesionActual(r *http.Request) (*usuarios.Usuario, *sesiones.Sesion) {
	c, err := r.Cookie(cookieSesion)
	if err != nil || c.Value == "" {
		return nil, nil
	}
	ctx := r.Context()
	ses, err := sesiones.Obtener(ctx, s.bd, c.Value)
	if err != nil || ses == nil {
		return nil, nil
	}
	u, err := usuarios.ObtenerPorID(ctx, s.bd, ses.UsuarioID)
	if err != nil || u == nil {
		return nil, nil
	}
	// Cuenta deshabilitada por el administrador: la sesión ya no vale. La borramos y la tratamos
	// como si no hubiera sesión (N-1: deshabilitar una cuenta la echa también de la web, al
	// instante, aunque tuviera la sesión abierta).
	if !u.Habilitado {
		_ = sesiones.Borrar(ctx, s.bd, c.Value)
		return nil, nil
	}
	return u, ses
}

func usuarioActual(r *http.Request) *usuarios.Usuario {
	u, _ := r.Context().Value(ctxUsuario).(*usuarios.Usuario)
	return u
}

func csrfActual(r *http.Request) string {
	t, _ := r.Context().Value(ctxCSRF).(string)
	return t
}

// datosBase devuelve los datos comunes a todas las páginas (prefijo, usuario, CSRF).
func (s *Servidor) datosBase(r *http.Request) map[string]any {
	// La versión solo se enseña a quien está en local/LAN (como /salud). A un visitante de fuera
	// —sobre todo en las páginas públicas sin cuenta— no se le dice qué versión corre (N-18).
	version := ""
	if esLocalOLan(ipCliente(r)) {
		version = Version
	}
	d := map[string]any{
		"Version": version,
		"Prefijo": s.prefijo(r),
		"CSRF":    csrfActual(r),
	}
	if u := usuarioActual(r); u != nil {
		// En la barra, el nombre; si la cuenta no tiene nombre puesto, su nombre de acceso (nunca un
		// hueco). Para el «Hola, …» solo vale un nombre de verdad, con la inicial en mayúscula
		// («carlos» → «Carlos»); sin nombre, la página saluda de forma genérica.
		d["Usuario"] = u.Nombre
		if strings.TrimSpace(u.Nombre) == "" {
			d["Usuario"] = u.Usuario
		}
		d["NombreSaludo"] = nombreParaSaludo(u.Nombre)
		d["EsAdmin"] = u.EsAdmin
		d["Avisos"] = avisos.SinLeer(r.Context(), s.bd, u.ID)
	}
	return d
}

func (s *Servidor) render(w http.ResponseWriter, r *http.Request, plantilla string, datos map[string]any) {
	base := s.datosBase(r)
	for k, v := range datos {
		base[k] = v
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.plantillas.ExecuteTemplate(w, plantilla, base); err != nil {
		s.registro.Error("al pintar plantilla", "plantilla", plantilla, "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
	}
}

// raizHandler manda al usuario a sus fotos o a la pantalla de acceso.
func (s *Servidor) raizHandler(w http.ResponseWriter, r *http.Request) {
	destino := "/acceder"
	if s.usuarioDeSesion(r) != nil {
		destino = "/fotos"
	}
	http.Redirect(w, r, s.prefijo(r)+destino, http.StatusSeeOther)
}

// saludHandler indica versión y estado. 200 si la base responde, 503 si no.
func (s *Servidor) saludHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancelar := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancelar()
	estadoBD := "ok"
	codigo := http.StatusOK
	if err := s.bd.PingContext(ctx); err != nil {
		estadoBD = "error"
		codigo = http.StatusServiceUnavailable
	}
	estado := map[bool]string{true: "ok", false: "degradado"}[codigo == http.StatusOK]

	// Desde fuera de la LAN (internet) damos SOLO el estado, sin versión ni hora ni más detalles:
	// eso no tiene por qué saberlo cualquiera de fuera (N-10). Dentro (local/LAN/Tailscale) sí.
	if !esLocalOLan(ipCliente(r)) {
		escribirJSON(w, codigo, map[string]any{"estado": estado})
		return
	}
	escribirJSON(w, codigo, map[string]any{
		"aplicacion":            "Hispa Nube",
		"version":               Version,
		"estado":                estado,
		"base_datos":            estadoBD,
		"miniaturas_pendientes": s.cola.Pendientes(ctx),
		"en_marcha_desde":       s.inicio.UTC().Format(time.RFC3339),
		"hora":                  time.Now().UTC().Format(time.RFC3339),
	})
}

// --- Utilidades pequeñas ---------------------------------------------------------------------

func escribirJSON(w http.ResponseWriter, codigo int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(codigo)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func aleatorio(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func esMetodoInseguro(m string) bool {
	switch m {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

func esPagina(ruta string) bool {
	switch ruta {
	case "/fotos", "/subir", "/albumes", "/admin", "/conectar-movil", "/confirmar",
		"/compartido", "/compartido-conmigo", "/admin/compartido",
		"/archivos", "/papelera", "/papelera-fotos", "/favoritos", "/buscar",
		"/recuerdos", "/repetidas", "/avisos", "/seguridad",
		"/contactos", "/calendario", "/origenes", "/origen":
		return true
	}
	return strings.HasPrefix(ruta, "/album/") || strings.HasPrefix(ruta, "/foto/") ||
		strings.HasPrefix(ruta, "/compartido/album/") || strings.HasPrefix(ruta, "/compartido/carpeta/") ||
		strings.HasPrefix(ruta, "/archivos/") ||
		strings.HasPrefix(ruta, "/contactos/") || strings.HasPrefix(ruta, "/calendario/")
}

// nombreParaSaludo deja el nombre listo para el «Hola, …»: recortado y con la inicial en mayúscula.
// Devuelve "" si no hay nombre (entonces se saluda sin nombre).
func nombreParaSaludo(nombre string) string {
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		return ""
	}
	r, tam := utf8.DecodeRuneInString(nombre)
	return string(unicode.ToUpper(r)) + nombre[tam:]
}

// esNavegacion dice si la petición es alguien ABRIENDO una página en el navegador (GET que acepta
// HTML), y no una llamada de la interfaz (fetch), una imagen o la app. Sirve para contestar con
// una página (o mandar a «Entrar») en vez de con un JSON o un texto seco.
func esNavegacion(r *http.Request) bool {
	return r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html")
}

// fechaHoraDeTexto: ver la función de plantilla «fechahora».
func fechaHoraDeTexto(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for _, formato := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(formato, s); err == nil {
			return fechaBonita(t.Local())
		}
	}
	return s
}

// conPaginaAmable cambia el «404 page not found» / «Method Not Allowed» en inglés y a secas que
// pone Go por una página en español con un botón para volver. Solo actúa cuando alguien está
// abriendo una página (esNavegacion) y la respuesta es un 404/405 de texto plano; la API, las
// imágenes, CardDAV/CalDAV y las páginas públicas (que ya traen la suya) no se tocan.
func (s *Servidor) conPaginaAmable(siguiente http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !esNavegacion(r) || strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/dav/") {
			siguiente.ServeHTTP(w, r)
			return
		}
		siguiente.ServeHTTP(&respuestaAmable{ResponseWriter: w, s: s, r: r}, r)
	})
}

type respuestaAmable struct {
	http.ResponseWriter
	s            *Servidor
	r            *http.Request
	cabecera     bool
	interceptada bool
}

func (a *respuestaAmable) Unwrap() http.ResponseWriter { return a.ResponseWriter }

func (a *respuestaAmable) WriteHeader(codigo int) {
	if a.cabecera {
		return
	}
	a.cabecera = true
	h := a.Header()
	if (codigo == http.StatusNotFound || codigo == http.StatusMethodNotAllowed) &&
		strings.HasPrefix(h.Get("Content-Type"), "text/plain") {
		a.interceptada = true
		h.Del("Content-Length")
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		a.ResponseWriter.WriteHeader(codigo)
		_ = a.s.plantillas.ExecuteTemplate(a.ResponseWriter, "no_encontrada.html", map[string]any{
			"Titulo": "Página no encontrada", "Prefijo": a.s.prefijo(a.r), "CSRF": "",
			"EnlacePublico": strings.HasPrefix(a.r.URL.Path, "/c/"),
		})
		return
	}
	a.ResponseWriter.WriteHeader(codigo)
}

func (a *respuestaAmable) Write(b []byte) (int, error) {
	if !a.cabecera {
		a.WriteHeader(http.StatusOK)
	}
	if a.interceptada {
		return len(b), nil // el texto seco original se descarta: ya va la página amable
	}
	return a.ResponseWriter.Write(b)
}

func esHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// ipCliente devuelve la IP del cliente fiándose SOLO del salto del proxy (nginx), nunca de
// cabeceras que pueda poner el cliente. nginx (en los dos vhosts) pone SIEMPRE X-Real-IP con el
// $remote_addr real y la sobreescribe; por eso esa es la fuente buena. NO usamos X-Forwarded-For
// (el cliente puede anteponer lo que quiera y colaría una IP falsa para saltarse el freno o para
// aparecer como «de la LAN»). El servicio escucha solo en 127.0.0.1, así que todo llega por nginx;
// si por lo que sea llegara directo (sin X-Real-IP), caemos a la IP real de la conexión. (N-13)
func ipCliente(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" {
		return v
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// esLocalOLan indica si una IP es de la propia máquina, de la LAN de casa o de Tailscale (rangos
// privados). Sirve para dar en /salud los detalles solo «dentro» y «ok» a secas desde fuera (N-10).
func esLocalOLan(ipTexto string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipTexto))
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	// Tailscale/CGNAT (100.64.0.0/10) y ULA IPv6 (fc00::/7) no los cubre IsPrivate en IPv4 CGNAT.
	if v4 := ip.To4(); v4 != nil {
		return v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127
	}
	return len(ip) == net.IPv6len && (ip[0]&0xfe) == 0xfc
}

type capturaEstado struct {
	http.ResponseWriter
	estado int
}

func (c *capturaEstado) WriteHeader(codigo int) {
	c.estado = codigo
	c.ResponseWriter.WriteHeader(codigo)
}
