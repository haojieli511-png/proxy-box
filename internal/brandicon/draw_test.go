package brandicon

import "testing"

func TestDrawKeepsTheMarkReadableAt16(t *testing.T) {
	img := Draw(16)
	if img.Bounds().Dx() != 16 || img.Bounds().Dy() != 16 {
		t.Fatalf("size %v", img.Bounds())
	}
	corner := img.NRGBAAt(0, 0)
	if corner.A > 8 {
		t.Fatalf("corner alpha %d", corner.A)
	}
	center := img.NRGBAAt(8, 8)
	if center.A < 200 || center.R < 140 || center.G < 180 {
		t.Fatalf("center %+v", center)
	}
	edge := img.NRGBAAt(8, 1)
	if edge.A < 200 || edge.B < 200 || edge.R >= edge.B {
		t.Fatalf("edge %+v", edge)
	}
}
