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
	imageCaptchaWidth  = 160
	imageCaptchaHeight = 60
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

	// Background speckle.
	for range 220 {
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

	// Confusing lines.
	for range 4 {
		x1, _ := randomInt(imageCaptchaWidth)
		y1, _ := randomInt(imageCaptchaHeight)
		x2, _ := randomInt(imageCaptchaWidth)
		y2, _ := randomInt(imageCaptchaHeight)
		drawLine(canvas, x1, y1, x2, y2, randColor(150, 210))
	}

	face := basicfont.Face7x13
	slot := imageCaptchaWidth / (len(code) + 1)
	for index := range len(code) {
		x := slot/2 + index*slot
		offset, err := randomInt(10)
		if err != nil {
			return "", err
		}
		y := imageCaptchaHeight/2 + 8 + offset - 5
		ink := randColor(20, 90)
		drawer := &font.Drawer{
			Dst:  canvas,
			Src:  &image.Uniform{C: ink},
			Face: face,
			Dot:  fixed.P(x, y),
		}
		drawer.DrawString(string(code[index]))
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
