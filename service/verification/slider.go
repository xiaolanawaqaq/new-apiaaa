package verification

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strconv"
	"strings"
)

// Slider puzzle geometry: the track is as wide as the picture, and the notch is
// a square cut from a random x the user must find by dragging.
const (
	sliderWidth  = 300
	sliderHeight = 150
	// sliderPiece is the width of the notch, also the tolerance base.
	sliderPiece = 44
	// sliderTolerance is how many pixels off the answer may be, in each
	// direction, so a real drag on a phone still passes.
	sliderTolerance = 8
)

// issueSlider creates a picture with a notch cut out at a random x, and records
// that x as the answer.
func issueSlider() (*Challenge, error) {
	offset, err := randomInt(sliderWidth - sliderPiece*2) // keep the notch off the edges
	if err != nil {
		return nil, err
	}
	target := offset + sliderPiece

	picture, err := renderSlider(target)
	if err != nil {
		return nil, err
	}
	id, err := newId()
	if err != nil {
		return nil, err
	}
	challenges.put(id, &entry{
		mode:      ModeSlider,
		answer:    strconv.Itoa(target),
		expiresAt: now().Add(challengeTTL),
	})
	return &Challenge{
		Id:        id,
		Mode:      ModeSlider,
		Image:     picture,
		Width:     sliderWidth,
		Height:    sliderHeight,
		ExpiresIn: int(challengeTTL.Seconds()),
	}, nil
}

// renderSlider paints a gradient band and cuts a square notch at the answer x.
// The browser draws the piece it drags, so the picture only has to show where
// the hole is.
func renderSlider(holeX int) (string, error) {
	canvas := image.NewRGBA(image.Rect(0, 0, sliderWidth, sliderHeight))
	// A soft diagonal gradient gives the picture some texture so a script
	// cannot find the hole from a flat colour.
	for y := range sliderHeight {
		for x := range sliderWidth {
			shade := uint8((x*2 + y) % 90)
			canvas.Set(x, y, color.RGBA{R: 60 + shade, G: 110 + shade/2, B: 170 + shade/3, A: 255})
		}
	}
	// Speckle.
	for range 500 {
		x, err := randomInt(sliderWidth)
		if err != nil {
			return "", err
		}
		y, err := randomInt(sliderHeight)
		if err != nil {
			return "", err
		}
		canvas.Set(x, y, randColor(40, 200))
	}

	// Punch the hole.
	hole := image.Rect(holeX, sliderHeight/2-sliderPiece/2, holeX+sliderPiece, sliderHeight/2+sliderPiece/2)
	draw.Draw(canvas, hole, &image.Uniform{C: color.RGBA{R: 245, G: 245, B: 248, A: 255}}, image.Point{}, draw.Src)
	// Outline the hole so the user sees exactly where to land.
	for x := hole.Min.X; x < hole.Max.X; x++ {
		canvas.Set(x, hole.Min.Y, color.RGBA{R: 30, G: 30, B: 30, A: 255})
		canvas.Set(x, hole.Max.Y-1, color.RGBA{R: 30, G: 30, B: 30, A: 255})
	}
	for y := hole.Min.Y; y < hole.Max.Y; y++ {
		canvas.Set(hole.Min.X, y, color.RGBA{R: 30, G: 30, B: 30, A: 255})
		canvas.Set(hole.Max.X-1, y, color.RGBA{R: 30, G: 30, B: 30, A: 255})
	}

	var buffer bytes.Buffer
	if err := png.Encode(&buffer, canvas); err != nil {
		return "", err
	}
	return encodePNGDataUrl(buffer.Bytes()), nil
}

// slidersMatch accepts an answer within the tolerance of the stored x.
func slidersMatch(stored, submitted string) bool {
	target, err := strconv.Atoi(strings.TrimSpace(stored))
	if err != nil {
		return false
	}
	offset, err := strconv.Atoi(strings.TrimSpace(submitted))
	if err != nil {
		return false
	}
	difference := target - offset
	if difference < 0 {
		difference = -difference
	}
	return difference <= sliderTolerance
}
