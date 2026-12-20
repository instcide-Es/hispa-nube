// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Herramienta de importación de Hispa Nube.
//
// Recorre la carpeta de un usuario de OTRA nube (p. ej. los «files» de una cuenta de Nextcloud),
// detecta las FOTOS y VÍDEOS por su CONTENIDO (no solo por la extensión) y los INGIERE en la
// cuenta de Hispa Nube indicada, reutilizando la ingesta del servidor: el original se COPIA
// (nunca se mueve) a la zona de originales, se deduplica por sha256, se conserva la fecha de la
// foto (EXIF si hay; si no, la fecha de modificación del fichero) y se encola su miniatura.
//
// Es IDEMPOTENTE y REANUDABLE: si se ejecuta dos veces, el dedupe evita duplicar; si se corta,
// se relanza y continúa. Doma el ritmo y afloja/para en las ventanas delicadas de la máquina.
//
// NO toca jamás los ficheros de origen: los trata como SOLO LECTURA.
//
// Uso (las rutas van SIEMPRE por parámetro; no hay ninguna ruta real en el código):
//
//	hispa-importar -config RUTA/config.conf -dry-run \
//	    -par /ORIGEN/UsuarioA/files=cuentaA -par /ORIGEN/UsuarioB/files=cuentaB
//	hispa-importar -config ... -muestra 20  -par /ORIGEN/UsuarioA/files=cuentaA ...
//	hispa-importar -config ... -completo    -par /ORIGEN/UsuarioA/files=cuentaA ...
//
// Hay que indicar EXACTAMENTE uno de: -dry-run, -muestra N o -completo (evita importes por error).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"hispanube/internal/basedatos"
	"hispanube/internal/config"
	"hispanube/internal/fotos"
	"hispanube/internal/medios"
	"hispanube/internal/usuarios"
)

// ventanasDelicadas: mismos tramos que la cola de miniaturas del servidor (copia diaria de
// ClicGest 04:20–05:40 y copia de fotos 06:00–06:15). En ellos el importador se queda quieto.
var ventanasDelicadas = [][4]int{
	{4, 20, 5, 40},
	{6, 0, 6, 15},
}

// par es un destino de importación: carpeta de origen → cuenta de Hispa Nube.
type par struct {
	origen string
	cuenta string
}

// pares recoge los -par repetibles de la línea de órdenes.
type pares []par

func (p *pares) String() string { return fmt.Sprintf("%v", []par(*p)) }
func (p *pares) Set(v string) error {
	origen, cuenta, ok := strings.Cut(v, "=")
	if !ok || strings.TrimSpace(origen) == "" || strings.TrimSpace(cuenta) == "" {
		return fmt.Errorf("formato esperado ORIGEN=cuenta, recibido %q", v)
	}
	*p = append(*p, par{origen: strings.TrimSpace(origen), cuenta: strings.TrimSpace(cuenta)})
	return nil
}

// cuenta reúne los contadores de un usuario para el informe final.
type resumen struct {
	cuenta                                   string
	vistasFoto, vistasVideo                  int
	guardadas, duplicadas, errores, noMedios int
	noRegulares                              int // enlaces simbólicos, tuberías… que se saltan
}

func main() {
	rutaConfig := flag.String("config", "/srv/hispa-nube/datos/config.conf", "ruta del fichero de configuración")
	var ps pares
	flag.Var(&ps, "par", "destino ORIGEN=cuenta (repetible): carpeta de origen y cuenta de Hispa Nube")
	muestra := flag.Int("muestra", 0, "importa como mucho N medios por usuario (para probar)")
	completo := flag.Bool("completo", false, "importa TODOS los medios (import completo)")
	dryRun := flag.Bool("dry-run", false, "no escribe nada: solo cuenta cuántas fotos/vídeos ve de cada usuario")
	pausaMs := flag.Int("pausa-ms", 10, "pausa en milisegundos entre medios ingeridos (doma el ritmo)")
	sinVentanas := flag.Bool("sin-ventanas", false, "no pausar en las ventanas delicadas (04:20–05:40 y 06:00–06:15)")
	flag.Parse()

	registro := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	// Exactamente un modo.
	modos := 0
	if *dryRun {
		modos++
	}
	if *muestra > 0 {
		modos++
	}
	if *completo {
		modos++
	}
	if modos != 1 {
		fmt.Fprintln(os.Stderr, "Indica EXACTAMENTE uno de: -dry-run, -muestra N o -completo.")
		os.Exit(2)
	}
	if len(ps) == 0 {
		fmt.Fprintln(os.Stderr, "Falta al menos un -par ORIGEN=cuenta.")
		os.Exit(2)
	}

	cfg, err := config.Cargar(*rutaConfig)
	if err != nil {
		registro.Error("no se pudo cargar la configuración", "ruta", *rutaConfig, "error", err)
		os.Exit(1)
	}

	ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer parar()

	// En dry-run NO se abre la base de datos (solo se cuenta leyendo el origen): así el modo de
	// prueba no toca la BD aunque se ejecute con otro usuario del sistema.
	var bd *basedatos.BD
	if !*dryRun {
		bd, err = basedatos.Abrir(cfg.RutaBD)
		if err != nil {
			registro.Error("no se pudo abrir la base de datos", "ruta", cfg.RutaBD, "error", err)
			os.Exit(1)
		}
		defer bd.Close()
		// El servidor en marcha ya aplica las migraciones; aquí NO las tocamos para no competir.
		// Desde la 0.8.1 las fechas sin EXIF van en hora de pared; el servidor pone al día las
		// antiguas al arrancar. Si aún no lo ha hecho, no se importa (se mezclarían dos convenios).
		if !fotos.HoraDeParedHecha(ctx, bd) {
			registro.Error("arranca antes el servidor de esta misma versión (pone en hora las fotos antiguas) y vuelve a lanzar el importador")
			os.Exit(1)
		}
	}

	in := fotos.Ingesta{BD: bd, RutaOriginales: cfg.RutaOriginales}

	limite := 0 // 0 = sin límite (dry-run y completo)
	if *muestra > 0 {
		limite = *muestra
	}

	modoTxt := "completo"
	if *dryRun {
		modoTxt = "dry-run (sin escribir)"
	} else if *muestra > 0 {
		modoTxt = fmt.Sprintf("muestra de %d por usuario", *muestra)
	}
	registro.Info("importador de Hispa Nube", "modo", modoTxt, "destinos", len(ps),
		"originales", cfg.RutaOriginales)

	var resumenes []resumen
	for _, d := range ps {
		r, err := importarUsuario(ctx, in, bd, d, limite, *dryRun, *pausaMs, *sinVentanas, registro)
		if err != nil {
			registro.Error("falló la importación de un usuario", "cuenta", d.cuenta, "error", err)
			os.Exit(1)
		}
		resumenes = append(resumenes, r)
		if ctx.Err() != nil {
			registro.Warn("interrumpido; se puede reanudar relanzando la misma orden")
			break
		}
	}

	// Informe final.
	fmt.Fprintln(os.Stderr, "\n===== Informe de importación =====")
	for _, r := range resumenes {
		if *dryRun {
			fmt.Fprintf(os.Stderr, "%s: %d medios vistos (%d fotos, %d vídeos); %d ficheros no-medios ignorados\n",
				r.cuenta, r.vistasFoto+r.vistasVideo, r.vistasFoto, r.vistasVideo, r.noMedios)
		} else {
			fmt.Fprintf(os.Stderr, "%s: %d importadas, %d duplicadas (ya estaban), %d errores "+
				"(de %d medios vistos: %d fotos, %d vídeos)\n",
				r.cuenta, r.guardadas, r.duplicadas, r.errores,
				r.vistasFoto+r.vistasVideo, r.vistasFoto, r.vistasVideo)
		}
		if r.noRegulares > 0 {
			fmt.Fprintf(os.Stderr, "%s: %d enlaces simbólicos u otros ficheros especiales saltados (no se siguen)\n",
				r.cuenta, r.noRegulares)
		}
	}
	fmt.Fprintln(os.Stderr, "==================================")
}

// importarUsuario recorre la carpeta de origen de un destino y, salvo en dry-run, ingiere los
// medios en su cuenta de Hispa Nube. Devuelve el resumen con los contadores.
func importarUsuario(ctx context.Context, in fotos.Ingesta, bd *basedatos.BD, d par,
	limite int, dryRun bool, pausaMs int, sinVentanas bool, registro *slog.Logger) (resumen, error) {

	r := resumen{cuenta: d.cuenta}

	var u *usuarios.Usuario
	if !dryRun {
		var err error
		u, err = usuarios.ObtenerPorUsuario(ctx, bd, d.cuenta)
		if err != nil {
			return r, fmt.Errorf("buscar cuenta %q: %w", d.cuenta, err)
		}
		if u == nil {
			return r, fmt.Errorf("la cuenta de Hispa Nube %q no existe (créala antes)", d.cuenta)
		}
	}
	info, err := os.Stat(d.origen)
	if err != nil || !info.IsDir() {
		return r, fmt.Errorf("origen %q no es una carpeta legible: %w", d.origen, err)
	}

	registro.Info("importando usuario", "cuenta", d.cuenta, "origen", d.origen)

	// Recorrido determinista (orden lexical de WalkDir) para que la muestra sea repetible y la
	// reanudación continúe por donde iba.
	procesados := 0
	errWalk := filepath.WalkDir(d.origen, func(ruta string, de fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil // una entrada ilegible no debe abortar el recorrido entero
		}
		if de.IsDir() {
			return nil
		}
		// Solo ficheros NORMALES. WalkDir no entra en carpetas enlazadas, pero un FICHERO que sea
		// enlace simbólico se abriría y se seguiría: alguien con acceso al origen podría hacer que
		// se importase a la nube un fichero de fuera de la carpeta. Tampoco se abren tuberías,
		// sockets ni dispositivos (abrir una tubería dejaría el importador colgado).
		if !de.Type().IsRegular() {
			r.noRegulares++
			return nil
		}
		tipo, _, ext, ok := medios.ReconocerContenido(ruta)
		if !ok {
			r.noMedios++
			return nil
		}
		// Respetar el límite de la muestra ANTES de contar, para que «medios vistos» cuadre con lo
		// realmente procesado (en dry-run no hay límite y se cuenta todo).
		if !dryRun && limite > 0 && procesados >= limite {
			return fs.SkipAll
		}
		if tipo == "foto" {
			r.vistasFoto++
		} else {
			r.vistasVideo++
		}
		if dryRun {
			return nil // solo contar
		}
		procesados++

		// Afloja/para en las ventanas delicadas.
		if !sinVentanas {
			esperarVentana(ctx, registro)
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}

		// Nombre para la ingesta: si el fichero ya tiene una extensión admitida acorde con su
		// contenido, se respeta; si no (sin extensión o equivocada), se le añade la canónica
		// para que la ingesta guarde el original con la extensión correcta.
		nombre := de.Name()
		if t2, _, okExt := medios.Reconocer(nombre); !(okExt && t2 == tipo) {
			nombre = nombre + ext
		}

		// Fecha de respaldo = fecha de modificación del fichero (la ingesta prefiere el EXIF).
		var fechaResp time.Time
		if fi, e := de.Info(); e == nil {
			fechaResp = fi.ModTime()
		}

		res, err := in.Ingerir(ctx, u.ID, u.Usuario, ruta, nombre, fechaResp, "Importadas")
		if err != nil {
			r.errores++
			registro.Warn("no se pudo importar un fichero", "fichero", ruta, "error", err)
		} else {
			switch res.Estado {
			case "guardada":
				r.guardadas++
			case "duplicada":
				r.duplicadas++
			}
		}
		if pausaMs > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(time.Duration(pausaMs) * time.Millisecond):
			}
		}
		return nil
	})
	if errWalk != nil && !errors.Is(errWalk, context.Canceled) {
		return r, errWalk
	}
	return r, nil
}

// esperarVentana bloquea mientras la hora actual caiga en una ventana delicada, revisando cada
// minuto. Fuera de las ventanas devuelve de inmediato.
func esperarVentana(ctx context.Context, registro *slog.Logger) {
	avisado := false
	for enVentanaDelicada(time.Now()) {
		if !avisado {
			registro.Info("en ventana delicada: pausando el importador hasta que pase")
			avisado = true
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

func enVentanaDelicada(t time.Time) bool {
	m := t.Hour()*60 + t.Minute()
	for _, v := range ventanasDelicadas {
		desde := v[0]*60 + v[1]
		hasta := v[2]*60 + v[3]
		if m >= desde && m < hasta {
			return true
		}
	}
	return false
}
