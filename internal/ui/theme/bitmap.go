package theme

// RGBAToPremultipliedBGRA converts straight (non-premultiplied) 8-bit RGBA
// pixels into Viva's premultiplied 8-bit BGRA [gfx.Bitmap] pixel format.
// Trailing bytes past a multiple of 4 are ignored; inputs shorter than 4 bytes
// return nil.
func RGBAToPremultipliedBGRA(rgba []byte) []byte {
	n := len(rgba) &^ 3
	if n == 0 {
		return nil
	}
	out := make([]byte, n)
	for i := 0; i < n; i += 4 {
		r := uint32(rgba[i])
		g := uint32(rgba[i+1])
		b := uint32(rgba[i+2])
		a := uint32(rgba[i+3])
		out[i] = byte((b*a + 127) / 255)
		out[i+1] = byte((g*a + 127) / 255)
		out[i+2] = byte((r*a + 127) / 255)
		out[i+3] = byte(a)
	}
	return out
}
