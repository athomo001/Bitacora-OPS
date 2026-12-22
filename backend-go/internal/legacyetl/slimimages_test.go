package legacyetl

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"strings"
	"testing"
)

func pngURI(t *testing.T, w, h int, noisy bool) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewSource(1))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := uint8(200)
			if noisy {
				c = uint8(r.Intn(256))
			}
			img.SetNRGBA(x, y, color.NRGBA{c, c / 2, 90, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestSlimReportImages(t *testing.T) {
	big, small := pngURI(t, 1600, 900, true), pngURI(t, 20, 20, false)
	html := `<p>Hola</p><img src="` + big + `"><img src="` + small + `"><img src="` + big + `">`
	cache := map[[32]byte]string{}
	out := slimReportImages(html, cache)

	if len(out) >= len(html)/2 {
		t.Fatalf("debía pesar mucho menos: %d → %d", len(html), len(out))
	}
	if !strings.HasPrefix(out, "<p>Hola</p>") || !strings.Contains(out, small) {
		t.Fatal("el texto y las imágenes chicas no se tocan")
	}
	if strings.Count(out, "data:image/jpeg;base64,") != 2 || strings.Contains(out, big) {
		t.Fatal("las dos copias de la imagen grande pasan a JPEG")
	}
	if len(cache) != 2 { // la grande (una vez, aunque aparezca dos) y la chica
		t.Fatalf("se transforma una vez por imagen distinta: %d entradas en el caché", len(cache))
	}
	// La imagen resultante se puede abrir y no pasa del ancho máximo.
	_, b64, _ := strings.Cut(strings.SplitN(strings.SplitN(out, `<img src="`, 3)[1], `"`, 2)[0], ",")
	raw, _ := base64.StdEncoding.DecodeString(b64)
	im, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil || format != "jpeg" || im.Bounds().Dx() != slimMaxWidth || im.Bounds().Dy() != 360 {
		t.Fatalf("resultado inesperado: %v %s %v", err, format, im.Bounds())
	}
}

func TestSlimReportImages_LoQueNoSeEntiendeQuedaIgual(t *testing.T) {
	html := `<img src="data:image/png;base64,AAAA"><img src="data:image/gif;base64,R0lGOD">`
	if out := slimReportImages(html, map[[32]byte]string{}); out != html {
		t.Fatalf("no debía cambiar: %q", out)
	}
}
