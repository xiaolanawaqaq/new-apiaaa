package verification

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// imageCaptchaWidth and height size the rendered code.
const (
	imageCaptchaWidth  = 200
	imageCaptchaHeight = 72
	// imageCaptchaScale enlarges each glyph pixel into a square block. The
	// bitmap face is 7x13, which is unreadable once noise is drawn over it, so
	// every drawn pixel becomes a 4x4 block.
	imageCaptchaScale = 4
	// imageCaptchaLength is how many characters the user must type.
	imageCaptchaLength = 4
)

// imageCaptchaAlphabet avoids characters that look alike when drawn small.
const imageCaptchaAlphabet = "2345678ACDEFHJKLMNPQRTUVWXY"

// issueImage creates a text code rendered with noise, which a person reads and a
// script cannot easily segment.
func issueImage() (*Challenge, error) {
	code, err := randomCode(imageCaptchaLength)
	if err != nil {
		return nil, err
	}
	picture, err := renderCode(code)
	if err != nil {
		return nil, err
	}
	id, err := newId()
	if err != nil {
		return nil, err
	}
	challenges.put(id, &entry{
		mode:      ModeImage,
		answer:    code,
		expiresAt: now().Add(challengeTTL),
	})
	return &Challenge{
		Id:        id,
		Mode:      ModeImage,
		Image:     picture,
		Width:     imageCaptchaWidth,
		Height:    imageCaptchaHeight,
		ExpiresIn: int(challengeTTL.Seconds()),
	}, nil
}

func randomCode(length int) (string, error) {
	var builder strings.Builder
	for range length {
		index, err := randomInt(len(imageCaptchaAlphabet))
		if err != nil {
			return "", err
		}
		builder.WriteByte(imageCaptchaAlphabet[index])
	}
	return builder.String(), nil
}

// renderCode draws the code characters with per-character offsets, colours and
// noise lines, then returns it as a data URL.
func renderCode(code string) (string, error) {
	canvas := image.NewRGBA(image.Rect(0, 0, imageCaptchaWidth, imageCaptchaHeight))
	background := color.RGBA{R: 245, G: 245, B: 248, A: 255}
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: background}, image.Point{}, draw.Src)

	// Background speckle: light enough that the enlarged glyphs stay on top.
	for range 90 {
		x, err := randomInt(imageCaptchaWidth)
		if err != nil {
			return "", err
		}
		y, err := randomInt(imageCaptchaHeight)
		if err != nil {
			return "", err
		}
		canvas.Set(x, y, randColor(120, 200))
	}

	// A few thin lines cross the glyphs without hiding them.
	for range 2 {
		x1, _ := randomInt(imageCaptchaWidth)
		y1, _ := randomInt(imageCaptchaHeight)
		x2, _ := randomInt(imageCaptchaWidth)
		y2, _ := randomInt(imageCaptchaHeight)
		drawLine(canvas, x1, y1, x2, y2, randColor(150, 210))
	}

	face := basicfont.Face7x13
	// basicfont exposes the metrics as fields, not methods.
	glyphWidth := face.Width
	faceHeight := face.Height
	faceAscent := face.Ascent
	slot := imageCaptchaWidth / (len(code) + 1)
	for index := range len(code) {
		// Draw the glyph into a scratch layer first, then blit it enlarged so
		// the strokes are thick enough to read on a phone.
		layer := image.NewRGBA(image.Rect(0, 0, glyphWidth, faceHeight))
		draw.Draw(layer, layer.Bounds(), &image.Uniform{C: color.Transparent}, image.Point{}, draw.Src)
		ink := randColor(10, 70)
		drawer := &font.Drawer{
			Dst:  layer,
			Src:  &image.Uniform{C: ink},
			Face: face,
			Dot:  fixed.P(0, faceAscent),
		}
		drawer.DrawString(string(code[index]))

		offset, err := randomInt(8)
		if err != nil {
			return "", err
		}
		originX := slot/2 + index*slot
		originY := imageCaptchaHeight/2 - (faceHeight*imageCaptchaScale)/2 + offset - 4
		for py := range faceHeight {
			for px := range glyphWidth {
				if _, _, _, alpha := layer.At(px, py).RGBA(); alpha == 0 {
					continue
				}
				ink := layer.At(px, py)
				for dy := range imageCaptchaScale {
					for dx := range imageCaptchaScale {
						targetX := originX + px*imageCaptchaScale + dx
						targetY := originY + py*imageCaptchaScale + dy
						if image.Pt(targetX, targetY).In(canvas.Bounds()) {
							canvas.Set(targetX, targetY, ink)
						}
					}
				}
			}
		}
	}

	var buffer bytes.Buffer
	if err := png.Encode(&buffer, canvas); err != nil {
		return "", err
	}
	return encodePNGDataUrl(buffer.Bytes()), nil
}

// randColor returns a colour whose channels stay in the given range.
func randColor(low, high int) color.RGBA {
	span := high - low
	pick := func() uint8 {
		offset, err := randomInt(span + 1)
		if err != nil {
			return uint8(low)
		}
		return uint8(low + offset)
	}
	return color.RGBA{R: pick(), G: pick(), B: pick(), A: 255}
}

// drawLine is a small integer Bresenham so no extra dependency is needed.
func drawLine(img *image.RGBA, x1, y1, x2, y2 int, c color.Color) {
	dx := abs(x2 - x1)
	dy := abs(y2 - y1)
	sx, sy := 1, 1
	if x1 > x2 {
		sx = -1
	}
	if y1 > y2 {
		sy = -1
	}
	err := dx - dy
	for {
		if image.Pt(x1, y1).In(img.Bounds()) {
			img.Set(x1, y1, c)
		}
		if x1 == x2 && y1 == y2 {
			return
		}
		double := 2 * err
		if double > -dy {
			err -= dy
			x1 += sx
		}
		if double < dx {
			err += dx
			y1 += sy
		}
	}
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
