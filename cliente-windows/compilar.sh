#!/bin/bash
# Hispa Nube — cliente de escritorio para Windows. Compila desde Linux (sin CGO, sin Windows).
#
#   HISPANUBE_URL=https://mi-nube.example ./compilar.sh
#
# La dirección de la nube NO está en el código: se graba en el programa aquí, al compilar (igual
# que en la app Android). Deja los .exe en salida/ (que no va al repositorio).
set -euo pipefail
cd "$(dirname "$0")"

URL="${HISPANUBE_URL:-}"
if [ -z "$URL" ]; then
  echo "Falta HISPANUBE_URL (la dirección https de la nube que se graba en el programa)." >&2
  exit 1
fi
VERSION="$(sed -n 's/^const Version = "\(.*\)"$/\1/p' nucleo/config.go)"
WINRES="github.com/tc-hib/go-winres@v0.3.3"

go vet ./...
GOOS=windows go vet ./...
go test ./...

# Icono, manifiesto (controles modernos, PPP por monitor) y datos de versión del .exe.
go run "$WINRES" make --in recursos/winres.json --out cmd/hispanube/rsrc --arch amd64,386

mkdir -p salida
for ARQ in amd64 386; do
  SAL="salida/hispa-nube-cliente-windows-$VERSION-$ARQ.exe"
  # -H=windowsgui: sin ventana de consola. -s -w: sin símbolos (más pequeño). -trimpath: sin rutas
  # de la máquina que compila dentro del programa.
  CGO_ENABLED=0 GOOS=windows GOARCH=$ARQ go build -trimpath \
    -ldflags "-H=windowsgui -s -w -X main.urlServidor=$URL" \
    -o "$SAL" ./cmd/hispanube
  echo "hecho: $SAL ($(stat -c %s "$SAL") bytes)"
done
sha256sum salida/*.exe
