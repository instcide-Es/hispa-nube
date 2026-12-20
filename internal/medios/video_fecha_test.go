// Hispa Nube — la nube propia de la familia Hispa (software libre).
// Copyright (C) 2026 Carlos Sanz y contribuidores. GPL-2.0 o posterior.

package medios

import (
	"testing"
	"time"
)

// La fecha de los vídeos: «creation_time» es UTC y se pasa a hora de casa (invierno +1, verano +2),
// salvo los de Apple (traen su hora local) y las cámaras que escriben hora local (lo dice el nombre).
func TestFechaVideo(t *testing.T) {
	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Skip("sin base de zonas horarias")
	}
	antes := time.Local
	time.Local = madrid
	t.Cleanup(func() { time.Local = antes })

	android := func(ct string) map[string]string {
		return map[string]string{"creation_time": ct, "com.android.version": "14"}
	}
	casos := []struct {
		caso      string
		etiquetas map[string]string
		nombre    string
		quiere    string // "" = sin fecha
	}{
		{"android verano", android("2026-07-14T20:30:09.000000Z"), "VID_20260714_223001.mp4", "2026-07-14T22:30:09Z"},
		{"android invierno", android("2026-12-20T10:43:05.000000Z"), "VID_20261220_114300.mp4", "2026-12-20T11:43:05Z"},
		{"android, pasa de día", android("2026-07-14T22:30:00.000000Z"), "VID-20260714-WA0007.mp4", "2026-07-15T00:30:00Z"},
		{"android, grabación larga: el nombre no manda", android("2026-12-20T11:00:00.000000Z"), "VID_20261220_110000.mp4", "2026-12-20T12:00:00Z"},
		{"cámara con hora local (lo dice el nombre)", map[string]string{"creation_time": "2026-07-14T22:30:04.000000Z"}, "CAM_20260714_223000.mp4", "2026-07-14T22:30:04Z"},
		{"sin Android pero en UTC (lo dice el nombre)", map[string]string{"creation_time": "2026-07-14T20:30:04.000000Z"}, "CAM_20260714_223000.mp4", "2026-07-14T22:30:04Z"},
		{"sin pistas: la norma, UTC", map[string]string{"creation_time": "2026-07-14T20:30:00.000000Z"}, "clip.mp4", "2026-07-14T22:30:00Z"},
		{"apple: su hora local tal cual", map[string]string{"creation_time": "2026-07-14T20:30:00.000000Z", "com.apple.quicktime.creationdate": "2026-07-14T22:30:00+0200"}, "IMG_0001.MOV", "2026-07-14T22:30:00Z"},
		{"apple grabado en otro huso: la hora de allí", map[string]string{"creation_time": "2026-07-14T20:30:00.000000Z", "com.apple.quicktime.creationdate": "2026-07-14T16:30:00-0400"}, "IMG_0002.MOV", "2026-07-14T16:30:00Z"},
		{"etiquetas en mayúsculas", map[string]string{"CREATION_TIME": "2026-12-20T10:43:05.000000Z", "COM.ANDROID.VERSION": "13"}, "x.mp4", "2026-12-20T11:43:05Z"},
		{"sin fecha", map[string]string{"encoder": "Lavf"}, "VID_20260714_223001.mp4", ""},
		{"fecha cero (1904)", map[string]string{"creation_time": "1904-01-01T00:00:00.000000Z"}, "x.mp4", ""},
		{"nombre con hora imposible: se ignora", map[string]string{"creation_time": "2026-07-14T20:30:00.000000Z"}, "X_20261340_256199.mp4", "2026-07-14T22:30:00Z"},
	}
	for _, c := range casos {
		got, ok := fechaVideo(c.etiquetas, c.nombre)
		if c.quiere == "" {
			if ok {
				t.Errorf("%s: no debía dar fecha y dio %s", c.caso, got.Format(time.RFC3339))
			}
			continue
		}
		if !ok || got.Format(time.RFC3339) != c.quiere {
			t.Errorf("%s: quiere %s, da %s (ok=%v)", c.caso, c.quiere, got.Format(time.RFC3339), ok)
		}
	}
}

func TestFechaDeNombre(t *testing.T) {
	casos := map[string]string{
		"VID_20260714_223001.mp4":     "2026-07-14T22:30:01Z",
		"VID_20241222_153657 (1).mp4": "2024-12-22T15:36:57Z",
		"20260714-223001.mov":         "2026-07-14T22:30:01Z",
		"VID-20260714-WA0007.mp4":     "",
		"1720260714_2230011.mp4":      "",
		"clip.mp4":                    "",
	}
	for nombre, quiere := range casos {
		got, ok := fechaDeNombre(nombre)
		if quiere == "" {
			if ok {
				t.Errorf("%q: no debía dar fecha", nombre)
			}
			continue
		}
		if !ok || got.Format(time.RFC3339) != quiere {
			t.Errorf("%q: quiere %s, da %s", nombre, quiere, got.Format(time.RFC3339))
		}
	}
}
