package branding

import (
	"bytes"
	"errors"
	"image"
)

// maxPixels: una imagen de pocos KB puede declarar dimensiones que ocupan
// gigas al abrirla. 40 megapíxeles cubre una foto de teléfono.
const maxPixels = 40_000_000

// decodeImage mira las dimensiones antes de decodificar.
func decodeImage(data []byte) (image.Image, string, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, "", errors.New("branding: imagen demasiado grande")
	}
	return image.Decode(bytes.NewReader(data))
}
