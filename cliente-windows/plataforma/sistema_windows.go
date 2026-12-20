// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package plataforma

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	nombreRun  = "HispaNube"
	claveRun   = `Software\Microsoft\Windows\CurrentVersion\Run`
	nombreExe  = "HispaNube.exe"
	argInicio  = "--inicio" // con él se arranca callado (sin ventanas) al iniciar sesión
	nombreMutx = `Local\HispaNube-cliente-escritorio`
)

// ArgInicio es el argumento con el que Windows lanza el programa al iniciar sesión.
const ArgInicio = argInicio

func conocida(id *windows.KNOWNFOLDERID) string {
	p, err := windows.KnownFolderPath(id, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return ""
	}
	return p
}

// DirDatos es %APPDATA%\HispaNube: configuración, registro de lo copiado y el token cifrado.
func DirDatos() string {
	base := conocida(windows.FOLDERID_RoamingAppData)
	if base == "" {
		base = os.Getenv("APPDATA")
	}
	return filepath.Join(base, "HispaNube")
}

// Personal es la carpeta personal del usuario (C:\Users\nombre).
func Personal() string {
	if p := conocida(windows.FOLDERID_Profile); p != "" {
		return p
	}
	p, _ := os.UserHomeDir()
	return p
}

// CarpetasPropuestas son las que se ofrecen la primera vez: Imágenes y Documentos del usuario
// (las de verdad, aunque estén movidas a OneDrive u otro disco).
func CarpetasPropuestas() []string {
	var l []string
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Pictures, windows.FOLDERID_Documents} {
		if p := conocida(id); p != "" {
			if info, err := os.Stat(p); err == nil && info.IsDir() {
				l = append(l, p)
			}
		}
	}
	return l
}

// Dispositivo es el nombre con el que este equipo sale en la web (lista de aparatos conectados).
func Dispositivo() string {
	n, _ := os.Hostname()
	n = strings.TrimSpace(n)
	if n == "" {
		return "Ordenador con Windows"
	}
	return "Windows · " + n
}

// UnicaInstancia devuelve false si el programa ya está en marcha en esta sesión.
func UnicaInstancia() bool {
	p, _ := windows.UTF16PtrFromString(nombreMutx)
	_, err := windows.CreateMutex(nil, false, p)
	return !errors.Is(err, windows.ERROR_ALREADY_EXISTS)
}

// DirInstalado es donde vive la copia del programa que arranca con la sesión
// (%LOCALAPPDATA%\HispaNube).
func DirInstalado() string {
	base := conocida(windows.FOLDERID_LocalAppData)
	if base == "" {
		base = os.Getenv("LOCALAPPDATA")
	}
	return filepath.Join(base, "HispaNube")
}

func copiarFichero(origen, destino string) error {
	in, err := os.Open(origen)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(destino), 0o755); err != nil {
		return err
	}
	tmp := destino + ".nuevo"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	_ = os.Remove(destino)
	if err := os.Rename(tmp, destino); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// Instalar deja una copia del programa en %LOCALAPPDATA%\HispaNube\HispaNube.exe (para que el
// arranque con la sesión no dependa de la carpeta Descargas ni de una unidad de red) y devuelve
// la ruta que debe arrancar con Windows. Si no se puede copiar, devuelve la del programa actual.
func Instalar() string {
	yo, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(yo); err == nil {
		yo = r
	}
	destino := filepath.Join(DirInstalado(), nombreExe)
	if strings.EqualFold(filepath.Clean(yo), filepath.Clean(destino)) {
		return destino
	}
	if err := copiarFichero(yo, destino); err != nil {
		// La copia instalada puede estar en uso o no haber permiso: se arranca desde aquí.
		if _, e := os.Stat(destino); e == nil {
			return destino
		}
		return yo
	}
	return destino
}

// ArrancaConWindows dice si está puesta la orden de arranque en HKCU\…\Run.
func ArrancaConWindows() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, claveRun, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(nombreRun)
	return err == nil && strings.TrimSpace(v) != ""
}

// PonerArranque pone (o quita) el arranque con el inicio de sesión del usuario, en
// HKCU\Software\Microsoft\Windows\CurrentVersion\Run. No necesita permisos de administrador.
func PonerArranque(si bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, claveRun, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !si {
		err := k.DeleteValue(nombreRun)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	exe := Instalar()
	if exe == "" {
		return errors.New("no se sabe dónde está el programa")
	}
	return k.SetStringValue(nombreRun, `"`+exe+`" `+argInicio)
}

// Abrir abre una dirección web (o una carpeta) con el programa predeterminado.
func Abrir(que string) error {
	v, _ := windows.UTF16PtrFromString("open")
	q, err := windows.UTF16PtrFromString(que)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, v, q, nil, nil, windows.SW_SHOWNORMAL)
}

// Vigia avisa cuando cambia algo dentro de las carpetas (con sus subcarpetas), usando
// ReadDirectoryChangesW. Es una AYUDA para copiar enseguida: si no se puede armar, el cliente
// mira las carpetas cada minuto igualmente.
type Vigia struct {
	mu      sync.Mutex
	manejos []windows.Handle
	avisar  func()
	reloj   *time.Timer
}

// NuevoVigia crea un vigía que llama a «avisar» unos segundos después del último cambio.
func NuevoVigia(avisar func()) *Vigia { return &Vigia{avisar: avisar} }

// Vigilar deja de vigilar lo anterior y vigila estas carpetas.
func (v *Vigia) Vigilar(carpetas []string) {
	v.mu.Lock()
	viejos := v.manejos
	v.manejos = nil
	v.mu.Unlock()
	for _, h := range viejos {
		_ = windows.CancelIoEx(h, nil)
		_ = windows.CloseHandle(h)
	}
	for _, c := range carpetas {
		p, err := windows.UTF16PtrFromString(c)
		if err != nil {
			continue
		}
		h, err := windows.CreateFile(p, windows.FILE_LIST_DIRECTORY,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err != nil {
			continue
		}
		v.mu.Lock()
		v.manejos = append(v.manejos, h)
		v.mu.Unlock()
		go v.escuchar(h)
	}
}

func (v *Vigia) escuchar(h windows.Handle) {
	buf := make([]byte, 64<<10)
	const mascara = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME |
		windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE
	for {
		var n uint32
		// Llamada bloqueante: vuelve cuando cambia algo (o cuando Vigilar cierra el manejo).
		err := windows.ReadDirectoryChanges(h, (*byte)(unsafe.Pointer(&buf[0])), uint32(len(buf)), true, mascara, &n, nil, 0)
		if err != nil {
			return
		}
		v.mu.Lock()
		// El aviso sale 7 s después del ÚLTIMO cambio: da tiempo a que el fichero acabe de
		// escribirse (los recién tocados se dejan para la siguiente mirada).
		if v.reloj == nil {
			v.reloj = time.AfterFunc(7*time.Second, v.avisar)
		} else {
			v.reloj.Reset(7 * time.Second)
		}
		v.mu.Unlock()
	}
}
