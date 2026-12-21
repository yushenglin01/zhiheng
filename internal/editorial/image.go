package editorial

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"zhiheng/internal/core"
)

// Decode and re-encode one raster image. This strips EXIF and trailing data,
// never stores author HTML or executable content, and bounds decompression.
func Raster(data []byte) ([]byte, int, int, error) {
	bad := core.Bad("请使用 3 MiB 内的 PNG 或 JPEG，最长边 4096 像素，总像素不超过 600 万")
	if len(data) == 0 || len(data) > 3<<20 {
		return nil, 0, 0, bad
	}
	c, k, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil || k != "jpeg" && k != "png" || c.Width < 1 || c.Height < 1 || c.Width > 4096 || c.Height > 4096 || c.Width*c.Height > 6000000 {
		return nil, 0, 0, bad
	}
	im, _, e := image.Decode(bytes.NewReader(data))
	if e != nil || im.Bounds().Dx() != c.Width || im.Bounds().Dy() != c.Height {
		return nil, 0, 0, bad
	}
	canvas := image.NewRGBA(im.Bounds())
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(canvas, canvas.Bounds(), im, im.Bounds().Min, draw.Over)
	var dst bytes.Buffer
	if jpeg.Encode(&dst, canvas, &jpeg.Options{Quality: 86}) != nil || dst.Len() > 2<<20 {
		return nil, 0, 0, core.Bad("处理后的图像超过 2 MiB，请降低分辨率")
	}
	return dst.Bytes(), c.Width, c.Height, nil
}
