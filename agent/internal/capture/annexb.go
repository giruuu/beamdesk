package capture

// findStartCode returns the index and byte length (3 or 4) of the next
// H.264 Annex-B start code in data at or after from, or (-1, 0) if none.
func findStartCode(data []byte, from int) (int, int) {
	n := len(data)
	for i := from; i <= n-3; i++ {
		if data[i] != 0 || data[i+1] != 0 {
			continue
		}
		if i+3 < n && data[i+2] == 0 && data[i+3] == 1 {
			return i, 4
		}
		if data[i+2] == 1 {
			return i, 3
		}
	}
	return -1, 0
}

// SplitNALUnits splits an H.264 Annex-B byte stream on 3-byte (0x00 0x00 0x01)
// and 4-byte (0x00 0x00 0x00 0x01) start codes, returning the NAL unit
// payloads without start codes.
func SplitNALUnits(data []byte) [][]byte {
	var units [][]byte

	pos, scLen := findStartCode(data, 0)
	for pos != -1 {
		payloadStart := pos + scLen
		nextPos, nextLen := findStartCode(data, payloadStart)
		if nextPos == -1 {
			if payloadStart < len(data) {
				units = append(units, data[payloadStart:])
			}
			break
		}
		if payloadStart < nextPos {
			units = append(units, data[payloadStart:nextPos])
		}
		pos, scLen = nextPos, nextLen
	}

	return units
}
