package legacyetl

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // decodificar las capturas PNG de los informes
	"regexp"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Los informes enviados del legacy guardan cada imagen incrustada en el HTML
// (data:image/…;base64). En el respaldo revisado, 816 informes pesaban 908 MB y
// el 96 % eran imágenes: una de 600 KB se repetía en 799 de ellos. Con
// slimReportImages cada imagen de más de slimMinBytes se baja a slimMaxWidth
// de ancho (lo que cabe en un correo) como JPEG, sobre fondo blanco. El
// respaldo original no se toca. Se transforma una sola vez por imagen distinta.
const (
	slimMinBytes = 40 * 1024
	slimMaxWidth = 640
	slimQuality  = 72
)

var dataImage = regexp.MustCompile(`data:image/(?:png|jpeg|jpg|webp);base64,[A-Za-z0-9+/=]+`)

// slimReportImages devuelve el HTML con sus imágenes grandes reducidas. cache
// guarda el resultado por imagen para no repetir el trabajo en cada informe.
func slimReportImages(html string, cache map[[32]byte]string) string {
	return dataImage.ReplaceAllStringFunc(html, func(uri string) string {
		key := sha256.Sum256([]byte(uri))
		if out, ok := cache[key]; ok {
			return out
		}
		out := slimOne(uri)
		cache[key] = out
		return out
	})
}

func slimOne(uri string) string {
	_, b64, _ := strings.Cut(uri, ",")
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) < slimMinBytes {
		return uri
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return uri
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w > slimMaxWidth {
		h, w = h*slimMaxWidth/w, slimMaxWidth
	}
	if w < 1 || h < 1 {
		return uri
	}
	// Fondo blanco: un PNG con transparencia no se ve negro al pasar a JPEG.
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: slimQuality}); err != nil || buf.Len() >= len(raw) {
		return uri
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}
