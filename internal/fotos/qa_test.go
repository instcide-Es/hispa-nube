// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package fotos

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"hispanube/internal/basedatos"
)

func bdPrueba(t *testing.T) *sql.DB {
	t.Helper()
	bd, err := basedatos.Abrir(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bd.Close() })
	if err := basedatos.Migrar(context.Background(), bd, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"ana", "luis"} {
		if _, err := bd.Exec(`INSERT INTO usuarios (usuario, nombre, hash_contrasena) VALUES (?, ?, 'x')`, u, u); err != nil {
			t.Fatal(err)
		}
	}
	return bd
}

func meterFoto(t *testing.T, bd *sql.DB, usuario int64, hash, tomada, tomadaOrigen, origen string) int64 {
	t.Helper()
	res, err := bd.Exec(`INSERT INTO fotos (usuario_id, hash, nombre_original, ruta, tipo, mime, tamano,
		ancho, alto, orientacion, tomada, tomada_origen, duracion_s, origen, mini_estado)
		VALUES (?,?,?,?, 'foto','image/jpeg',1, 1,1,1, ?,?,0,?, 'hecha')`,
		usuario, hash, hash+".jpg", "/nada/"+hash, tomada, tomadaOrigen, origen)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

// La primera página dice el TOTAL de la vista (con y sin filtro de origen) y cada foto dice si es
// favorita; las páginas siguientes no recalculan el total.
func TestLineaTotalYFavorita(t *testing.T) {
	bd := bdPrueba(t)
	ctx := context.Background()
	var ids []int64
	for i := 0; i < 5; i++ {
		origen := "Cámara"
		if i >= 3 {
			origen = "WhatsApp"
		}
		ids = append(ids, meterFoto(t, bd, 1, string(rune('a'+i)), time.Date(2026, 1, 1+i, 10, 0, 0, 0, time.UTC).Format(time.RFC3339), "exif", origen))
	}
	meterFoto(t, bd, 2, "ajena", "2026-01-01T10:00:00Z", "exif", "Cámara")
	if _, err := AlternarFavorito(ctx, bd, ids[4], 1); err != nil {
		t.Fatal(err)
	}
	p, err := Linea(ctx, bd, 1, "", 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Total != 5 || len(p.Fotos) != 2 || !p.HayMas {
		t.Fatalf("primera página: total=%d fotos=%d hayMas=%v", p.Total, len(p.Fotos), p.HayMas)
	}
	if !p.Fotos[0].Favorita || p.Fotos[1].Favorita {
		t.Fatalf("favorita mal: %+v", p.Fotos)
	}
	p2, err := Linea(ctx, bd, 1, p.Cursor, 2, "")
	if err != nil || p2.Total != 0 || len(p2.Fotos) != 2 {
		t.Fatalf("segunda página: %+v %v", p2, err)
	}
	po, err := Linea(ctx, bd, 1, "", 10, "WhatsApp")
	if err != nil || po.Total != 2 || len(po.Fotos) != 2 {
		t.Fatalf("por origen: %+v %v", po, err)
	}
}

// Borrar en bloque: solo las del usuario, a la papelera (no se destruye nada) y recuperables.
func TestBorrarVarios(t *testing.T) {
	bd := bdPrueba(t)
	ctx := context.Background()
	var mias []int64
	for i := 0; i < 900; i++ { // más de dos tandas de 400
		mias = append(mias, meterFoto(t, bd, 1, "h"+itoaFotos(i), "2026-01-01T10:00:00Z", "exif", "Cámara"))
	}
	ajena := meterFoto(t, bd, 2, "ajena", "2026-01-01T10:00:00Z", "exif", "Cámara")
	n, err := BorrarVarios(ctx, bd, append(append([]int64{}, mias[:850]...), ajena, 999999), 1)
	if err != nil || n != 850 {
		t.Fatalf("borradas=%d err=%v", n, err)
	}
	if c, _ := Contar(ctx, bd, 1); c != 50 {
		t.Fatalf("quedan %d activas, esperaba 50", c)
	}
	if c, _ := Contar(ctx, bd, 2); c != 1 {
		t.Fatalf("la foto ajena no debía tocarse")
	}
	var filas int
	_ = bd.QueryRow(`SELECT COUNT(*) FROM fotos WHERE usuario_id = 1`).Scan(&filas)
	if filas != 900 {
		t.Fatalf("no se debe destruir ninguna fila: hay %d", filas)
	}
	if err := Restaurar(ctx, bd, mias[0], 1); err != nil {
		t.Fatalf("no se pudo restaurar: %v", err)
	}
	// Y la pareja del borrado en bloque: restaurarlas todas de una vez (solo las propias).
	if _, err := bd.Exec(`UPDATE fotos SET borrado = 1 WHERE id = ?`, ajena); err != nil {
		t.Fatal(err)
	}
	if n, err := RestaurarTodas(ctx, bd, 1); err != nil || n != 849 {
		t.Fatalf("restauradas=%d err=%v", n, err)
	}
	if c, _ := Contar(ctx, bd, 1); c != 900 {
		t.Fatalf("tras restaurar todas hay %d activas", c)
	}
	if c, _ := Contar(ctx, bd, 2); c != 0 {
		t.Fatalf("restaurar todas no debe tocar la papelera de otra persona")
	}
	if n, _ := BorrarVarios(ctx, bd, mias[:850], 1); n != 850 {
		t.Fatalf("volver a borrar: %d", n)
	}
	_ = Restaurar(ctx, bd, mias[0], 1)
	// Repetir no vuelve a contar las ya borradas.
	if n, _ := BorrarVarios(ctx, bd, mias[1:850], 1); n != 0 {
		t.Fatalf("segunda vez borradas=%d", n)
	}
}

// Sincronización del borrado hacia el móvil: FotosBorradasApp expone SOLO las fotos del usuario
// que están en la papelera (borrado = 1), con su hash e id, nunca las activas ni las de otro.
func TestFotosBorradasApp(t *testing.T) {
	bd := bdPrueba(t)
	ctx := context.Background()
	activa := meterFoto(t, bd, 1, "activa", "2026-01-01T10:00:00Z", "exif", "Cámara")
	borr1 := meterFoto(t, bd, 1, "borr1", "2026-01-02T10:00:00Z", "exif", "Cámara")
	borr2 := meterFoto(t, bd, 1, "borr2", "2026-01-03T10:00:00Z", "exif", "WhatsApp")
	ajenaBorrada := meterFoto(t, bd, 2, "ajena", "2026-01-01T10:00:00Z", "exif", "Cámara")

	if err := Borrar(ctx, bd, borr1, 1); err != nil {
		t.Fatal(err)
	}
	if err := Borrar(ctx, bd, borr2, 1); err != nil {
		t.Fatal(err)
	}
	if err := Borrar(ctx, bd, ajenaBorrada, 2); err != nil {
		t.Fatal(err)
	}

	lista, err := FotosBorradasApp(ctx, bd, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(lista) != 2 {
		t.Fatalf("esperaba 2 borradas del usuario 1, hay %d: %+v", len(lista), lista)
	}
	porHash := map[string]BorradaApp{}
	for _, b := range lista {
		porHash[b.Hash] = b
	}
	if _, ok := porHash["borr1"]; !ok {
		t.Fatalf("falta borr1: %+v", lista)
	}
	if b, ok := porHash["borr2"]; !ok || b.Nombre != "borr2.jpg" {
		t.Fatalf("borr2 mal: %+v", lista)
	}
	if _, ok := porHash["activa"]; ok {
		t.Fatalf("una foto ACTIVA no debe salir como borrada")
	}
	if _, ok := porHash["ajena"]; ok {
		t.Fatalf("la borrada de OTRO usuario no debe salir")
	}
	// El id es estable y > 0 (identidad junto al hash).
	for _, b := range lista {
		if b.ID <= 0 {
			t.Fatalf("id no válido: %+v", b)
		}
	}
	_ = activa

	// Al restaurar una, deja de aparecer (la nube ya no la tiene borrada).
	if err := Restaurar(ctx, bd, borr1, 1); err != nil {
		t.Fatal(err)
	}
	lista2, err := FotosBorradasApp(ctx, bd, 1)
	if err != nil || len(lista2) != 1 || lista2[0].Hash != "borr2" {
		t.Fatalf("tras restaurar: %+v err=%v", lista2, err)
	}
}

// El arreglo de la hora de pared: toca solo las de fecha «archivo», una sola vez, con el horario de
// verano e invierno de casa.
func TestCorregirHoraDePared(t *testing.T) {
	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Skip("sin base de zonas horarias")
	}
	antes := time.Local
	time.Local = madrid
	t.Cleanup(func() { time.Local = antes })

	bd := bdPrueba(t)
	ctx := context.Background()
	invierno := meterFoto(t, bd, 1, "inv", "2026-12-20T11:43:00Z", "archivo", "WhatsApp")
	verano := meterFoto(t, bd, 1, "ver", "2026-07-14T22:30:00Z", "archivo", "WhatsApp")
	exif := meterFoto(t, bd, 1, "exif", "2026-07-14T22:30:00Z", "exif", "Cámara")
	n, err := CorregirHoraDePared(ctx, bd)
	if err != nil || n != 2 {
		t.Fatalf("cambiadas=%d err=%v", n, err)
	}
	lee := func(id int64) string {
		var s string
		_ = bd.QueryRow(`SELECT tomada FROM fotos WHERE id = ?`, id).Scan(&s)
		return s
	}
	if got := lee(invierno); got != "2026-12-20T12:43:00Z" {
		t.Errorf("invierno: %s", got)
	}
	if got := lee(verano); got != "2026-07-15T00:30:00Z" { // pasa al día siguiente, que es el suyo
		t.Errorf("verano: %s", got)
	}
	if got := lee(exif); got != "2026-07-14T22:30:00Z" {
		t.Errorf("la EXIF no se toca: %s", got)
	}
	if n, err := CorregirHoraDePared(ctx, bd); err != nil || n != 0 {
		t.Fatalf("segunda vez: cambiadas=%d err=%v", n, err)
	}
	if got := lee(invierno); got != "2026-12-20T12:43:00Z" {
		t.Errorf("no debe aplicarse dos veces: %s", got)
	}
}

// El arreglo de la hora de los vídeos: solo los que tienen guardado lo que daba el criterio
// antiguo, una sola vez; los ilegibles y los ya correctos no se tocan.
func TestCorregirHoraVideos(t *testing.T) {
	bd := bdPrueba(t)
	ctx := context.Background()
	video := func(hash, tomada, origenFecha string) int64 {
		id := meterFoto(t, bd, 1, hash, tomada, origenFecha, "Cámara")
		if _, err := bd.Exec(`UPDATE fotos SET tipo = 'video' WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	utc := video("utc", "2026-07-14T22:30:00Z", "exif")       // guardado en UTC: se corrige
	local := video("local", "2026-07-14T22:30:00Z", "exif")   // cámara con hora local: igual con los dos criterios
	yaBien := video("yabien", "2026-12-20T11:43:05Z", "exif") // lo guardado NO es lo del criterio antiguo
	roto := video("roto", "2026-07-14T22:30:00Z", "exif")     // no se puede leer
	archivo := video("archivo", "2026-07-14T22:30:00Z", "archivo")
	foto := meterFoto(t, bd, 1, "foto", "2026-07-14T22:30:00Z", "exif", "Cámara")

	f := func(s string) time.Time { t, _ := time.Parse(time.RFC3339, s); return t }
	llamadas := 0
	leer := func(_ context.Context, ruta, _ string) (time.Time, time.Time, bool) {
		llamadas++
		switch ruta {
		case "/nada/utc":
			return f("2026-07-14T22:30:00Z"), f("2026-07-15T00:30:00Z"), true
		case "/nada/local":
			return f("2026-07-14T22:30:00Z"), f("2026-07-14T22:30:00Z"), true
		case "/nada/yabien":
			return f("2026-12-20T10:43:05Z"), f("2026-12-20T11:43:05Z"), true
		}
		return time.Time{}, time.Time{}, false
	}
	n, sinLeer, err := CorregirHoraVideos(ctx, bd, leer)
	if err != nil || n != 1 || sinLeer != 1 {
		t.Fatalf("cambiados=%d sinLeer=%d err=%v", n, sinLeer, err)
	}
	if llamadas != 4 {
		t.Errorf("solo debe leer los vídeos con fecha de metadatos: %d lecturas", llamadas)
	}
	lee := func(id int64) string {
		var s string
		_ = bd.QueryRow(`SELECT tomada FROM fotos WHERE id = ?`, id).Scan(&s)
		return s
	}
	if got := lee(utc); got != "2026-07-15T00:30:00Z" {
		t.Errorf("el de UTC: %s", got)
	}
	for nombre, id := range map[string]int64{"local": local, "roto": roto, "archivo": archivo, "foto": foto} {
		if got := lee(id); got != "2026-07-14T22:30:00Z" {
			t.Errorf("%s no se toca: %s", nombre, got)
		}
	}
	if got := lee(yaBien); got != "2026-12-20T11:43:05Z" {
		t.Errorf("el que ya estaba bien: %s", got)
	}
	// Segunda vez: ni lee ni cambia.
	llamadas = 0
	if n, sinLeer, err := CorregirHoraVideos(ctx, bd, leer); err != nil || n != 0 || sinLeer != 0 || llamadas != 0 {
		t.Fatalf("segunda vez: cambiados=%d sinLeer=%d lecturas=%d err=%v", n, sinLeer, llamadas, err)
	}
}
