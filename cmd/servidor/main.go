// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

// Comando principal de Hispa Nube: arranca el servidor web.
//
// Uso:
//
//	hispa-nube -config /srv/hispa-nube/datos/config.conf
//	hispa-nube -config ... -crear-usuario ana [-admin]      (contraseña por stdin, no se muestra)
//	hispa-nube -config ... -importar ana -carpeta /ruta/fotos  (importa una carpeta para probar)
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"hispanube/internal/basedatos"
	"hispanube/internal/config"
	"hispanube/internal/contrasenas"
	"hispanube/internal/fotos"
	"hispanube/internal/medios"
	"hispanube/internal/servidor"
	"hispanube/internal/usuarios"
)

func main() {
	rutaConfig := flag.String("config", "/srv/hispa-nube/datos/config.conf", "ruta del fichero de configuración")
	crearUsuario := flag.String("crear-usuario", "", "crea un usuario con este nombre de acceso (contraseña por stdin) y sale")
	esAdmin := flag.Bool("admin", false, "al crear usuario, marcarlo como administrador")
	importar := flag.String("importar", "", "importa medios para este usuario (nombre de acceso) y sale")
	carpeta := flag.String("carpeta", "", "carpeta de la que importar (con -importar)")
	flag.Parse()

	registro := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(registro)

	cfg, err := config.Cargar(*rutaConfig)
	if err != nil {
		registro.Error("no se pudo cargar la configuración", "ruta", *rutaConfig, "error", err)
		os.Exit(1)
	}

	bd, err := basedatos.Abrir(cfg.RutaBD)
	if err != nil {
		registro.Error("no se pudo abrir la base de datos", "ruta", cfg.RutaBD, "error", err)
		os.Exit(1)
	}
	defer bd.Close()

	if err := basedatos.Migrar(context.Background(), bd, registro); err != nil {
		registro.Error("fallaron las migraciones de la base de datos", "error", err)
		os.Exit(1)
	}

	// Arreglo de una sola vez (0.8.1): las fotos sin fecha EXIF tenían la hora en UTC.
	if n, err := fotos.CorregirHoraDePared(context.Background(), bd); err != nil {
		registro.Error("no se pudo poner en hora las fotos sin fecha EXIF", "error", err)
		os.Exit(1)
	} else if n > 0 {
		registro.Info("fotos sin fecha EXIF puestas en hora de casa", "fotos", n)
	}
	// Arreglo de una sola vez (0.8.5): la fecha de los vídeos se guardaba en UTC.
	if n, sinLeer, err := fotos.CorregirHoraVideos(context.Background(), bd, medios.FechasVideo); err != nil {
		registro.Error("no se pudo poner en hora los vídeos", "error", err)
		os.Exit(1)
	} else if n > 0 || sinLeer > 0 {
		registro.Info("vídeos puestos en hora de casa", "videos", n, "sin_leer", sinLeer)
	}

	// Modo de un solo uso: crear un usuario y salir.
	if *crearUsuario != "" {
		if err := crearUsuarioInteractivo(bd, *crearUsuario, *esAdmin); err != nil {
			registro.Error("no se pudo crear el usuario", "error", err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "Usuario %q creado.\n", *crearUsuario)
		return
	}

	// Modo de un solo uso: importar una carpeta y salir.
	if *importar != "" {
		if err := importarCarpeta(bd, cfg, *importar, *carpeta, registro); err != nil {
			registro.Error("falló la importación", "error", err)
			os.Exit(1)
		}
		return
	}

	srv := servidor.Nuevo(cfg, bd, registro)

	ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer parar()

	srv.ArrancarTareas(ctx) // cola de miniaturas + mantenimiento

	httpSrv := &http.Server{
		Addr:              cfg.Direccion + ":" + cfg.Puerto,
		Handler:           srv.Manejador(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		registro.Info("Hispa Nube escuchando",
			"version", servidor.Version, "direccion", httpSrv.Addr, "base_datos", cfg.RutaBD,
			"originales", cfg.RutaOriginales, "miniaturas", cfg.RutaMiniaturas)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			registro.Error("el servidor HTTP se detuvo con error", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	registro.Info("apagando Hispa Nube…")
	ctxApagado, cancelar := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelar()
	if err := httpSrv.Shutdown(ctxApagado); err != nil {
		registro.Error("apagado forzado", "error", err)
	}
}

// crearUsuarioInteractivo lee la contraseña por la entrada estándar (sin mostrarla ni
// registrarla), le aplica la política (longitud, no común, no igual al usuario) y da de alta.
func crearUsuarioInteractivo(bd *basedatos.BD, nombreAcceso string, admin bool) error {
	ctx := context.Background()
	if existe, _ := usuarios.Existe(ctx, bd, nombreAcceso); existe {
		return fmt.Errorf("el usuario %q ya existe", nombreAcceso)
	}
	fmt.Fprint(os.Stderr, "Contraseña para "+nombreAcceso+": ")
	lector := bufio.NewReader(os.Stdin)
	linea, err := lector.ReadString('\n')
	if err != nil && linea == "" {
		return fmt.Errorf("no se leyó la contraseña: %w", err)
	}
	contrasena := strings.TrimRight(linea, "\r\n")
	if err := contrasenas.Validar(nombreAcceso, contrasena); err != nil {
		return err
	}
	return usuarios.Crear(ctx, bd, nombreAcceso, nombreAcceso, contrasena, admin)
}

// importarCarpeta recorre una carpeta e ingiere los medios admitidos para el usuario indicado.
// Es repetible: lo que ya está (por hash) no se duplica. Usa la fecha del fichero como respaldo.
func importarCarpeta(bd *basedatos.BD, cfg config.Config, nombreAcceso, carpeta string, registro *slog.Logger) error {
	ctx := context.Background()
	if carpeta == "" {
		return errors.New("falta -carpeta")
	}
	u, err := usuarios.ObtenerPorUsuario(ctx, bd, nombreAcceso)
	if err != nil {
		return err
	}
	if u == nil {
		return fmt.Errorf("el usuario %q no existe", nombreAcceso)
	}
	in := fotos.Ingesta{BD: bd, RutaOriginales: cfg.RutaOriginales}

	var guardadas, duplicadas, saltadas, errores int
	err = filepath.WalkDir(carpeta, func(ruta string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if _, _, ok := medios.Reconocer(d.Name()); !ok {
			saltadas++
			return nil
		}
		info, err := d.Info()
		var fecha time.Time
		if err == nil {
			fecha = info.ModTime()
		}
		res, err := in.Ingerir(ctx, u.ID, u.Usuario, ruta, d.Name(), fecha, "Importadas")
		if err != nil {
			errores++
			registro.Warn("no se pudo importar", "fichero", ruta, "error", err)
			return nil
		}
		switch res.Estado {
		case "guardada":
			guardadas++
		case "duplicada":
			duplicadas++
		}
		return nil
	})
	fmt.Fprintf(os.Stderr, "Importación de %q: %d guardadas, %d duplicadas, %d no admitidas, %d errores.\n",
		nombreAcceso, guardadas, duplicadas, saltadas, errores)
	return err
}
