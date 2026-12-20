package wsl2

import "unicode/utf16"

// isUTF16LE reports whether b is wsl.exe's own UTF-16LE output. wsl.exe
// writes its own messages (list, status, errors) as UTF-16LE without a BOM,
// while the output of a command run inside a distribution is whatever that
// command wrote. UTF-16 text of a Latin or CJK string has a zero byte in
// every other position; anything else rarely does.
func isUTF16LE(b []byte) bool {
	if len(b) < 2 || len(b)%2 != 0 {
		return false
	}
	n := len(b)
	if n > 128 {
		n = 128
	}
	pairs := n / 2
	zeros := 0
	for i := 0; i < n; i += 2 {
		if b[i+1] == 0 && b[i] != 0 {
			zeros++
		}
	}
	return zeros*4 >= pairs*3
}

// decodeOutput turns wsl.exe's UTF-16LE output into UTF-8 and leaves any
// other output as it is.
func decodeOutput(b []byte) []byte {
	if !isUTF16LE(b) {
		return b
	}
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return []byte(string(utf16.Decode(units)))
}
