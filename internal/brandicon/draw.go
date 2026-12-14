// Package brandicon draws the Proxy Box mark for the desktop and web UI.
package brandicon

import (
	"image"
	"image/color"
	"math"
)

// Draw samples the same geometry at every size, avoiding a resampling step
// for the small Windows caption and notification area icons.
func Draw(size int) *image.NRGBA {
	size = max(size, 1)
	ss := 4
	if size <= 48 {
		ss = 8
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	step := 100 / float64(size*ss)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var sum rgb
			var count int
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					fx := (float64(x*ss+sx)+.5)*step - 50
					fy := (float64(y*ss+sy)+.5)*step - 50
					if c, ok := sample(fx, fy, size <= 24); ok {
						sum.r += c.r
						sum.g += c.g
						sum.b += c.b
						count++
					}
				}
			}
			if count > 0 {
				// NRGBA stores straight color, even on partially covered edges.
				n := float64(count)
				img.SetNRGBA(x, y, color.NRGBA{
					R: uint8(sum.r/n + .5), G: uint8(sum.g/n + .5), B: uint8(sum.b/n + .5),
					A: uint8(255*n/float64(ss*ss) + .5),
				})
			}
		}
	}
	return img
}

type rgb struct{ r, g, b float64 }

func (c rgb) mix(other rgb, amount float64) rgb {
	t := min(1., max(0., amount))
	return rgb{c.r + (other.r-c.r)*t, c.g + (other.g-c.g)*t, c.b + (other.b-c.b)*t}
}

func square(x float64) float64 { return x * x }

// diamond measures a rounded square viewed from above at a shallow angle.
func diamond(x, y, half, radius float64) float64 {
	u, v := math.Abs(x+y/.54), math.Abs(x-y/.54)
	a, b := max(0., u-half+radius), max(0., v-half+radius)
	return math.Sqrt(a*a+b*b) - radius
}

// fold measures distance to a chevron with rounded tips and a soft crease.
func fold(x, y float64) float64 {
	x = math.Abs(x)
	t := min(30., max(0., (x-.54*y)/(1+.54*.54)))
	return math.Sqrt(square(x-t) + square(y+.54*t))
}

func sample(x, y float64, small bool) (rgb, bool) {
	// Fourth-order superellipse. The top-left highlight and lower violet
	// reflection keep the mark visible on both light and dark desktops.
	edge := square(square(x/50)) + square(square(y/50))
	if edge >= 1 {
		return rgb{}, false
	}
	bg := rgb{36, 184, 255}.mix(rgb{12, 100, 249}, (y+50+x*.45)/60)
	bg = bg.mix(rgb{80, 44, 233}, (y+5+x*.35)/52)
	bg = bg.mix(rgb{153, 100, 255}, .85*math.Exp(-(square(x-43)+square(y-29))/950))
	bg = bg.mix(rgb{155, 244, 255}, .74*math.Exp(-(square(x+27)+square(y+44))/750))
	if !small {
		bg = bg.mix(rgb{255, 255, 255}, (edge-.92)*5*(.65-y/100))
	}

	// Open lid above two parallel paths. Widen the aperture for 16px.
	outer := diamond(x, y+14, 37, 9)
	hole := diamond(x, y+14, 15, 4)
	if small {
		hole = diamond(x, y+14, 17, 4)
	}
	d1, d2 := fold(x, y-15), fold(x, y-31)
	if outer <= 0 && hole >= 0 {
		return rgb{255, 255, 255}.mix(rgb{196, 229, 255}, (y+24+x*.27)/33), true
	}
	if d1 <= 5.1 || d2 <= 5.1 {
		left, right := rgb{97, 232, 255}, rgb{241, 245, 255}
		if d1 > 5.1 {
			left, right = rgb{96, 197, 255}, rgb{207, 189, 255}
		}
		c := left.mix(right, (x+2)/4)
		c = c.mix(rgb{255, 255, 255}, .32*math.Abs(x)/30)
		return c, true
	}
	if !small {
		shadow := min(math.Abs(outer), math.Abs(hole), d1-5.1, d2-5.1)
		bg = bg.mix(rgb{6, 29, 165}, .33*math.Exp(-shadow/5))
	}
	return bg, true
}
