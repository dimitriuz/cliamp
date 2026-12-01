//go:build linux && cgo

package player

/*
#cgo pkg-config: alsa
#include <alsa/asoundlib.h>
#include <stdlib.h>
*/
import "C"

import (
	"strconv"
	"strings"
	"unsafe"
)

// parseALSACardToken extracts the card portion of a hw: or plughw: device
// string: "2" from "hw:2,0", "K6" from "hw:K6,0" and "PCH" from
// "hw:CARD=PCH,DEV=0". Devices that are not hw: or plughw: have no card token.
func parseALSACardToken(device string) (token string, ok bool) {
	rest, found := strings.CutPrefix(device, "hw:")
	if !found {
		rest, found = strings.CutPrefix(device, "plughw:")
	}
	if !found {
		return "", false
	}
	field, _, _ := strings.Cut(rest, ",")
	field = strings.TrimPrefix(field, "CARD=")
	if field == "" {
		return "", false
	}
	return field, true
}

// alsaCardIndex resolves a device string's card portion to a numeric ALSA
// card index. A numeric token ("hw:2,0") is used directly; a name token
// ("hw:K6,0") is resolved through ALSA's own card enumeration.
func alsaCardIndex(device string) (idx int, ok bool) {
	token, found := parseALSACardToken(device)
	if !found {
		return 0, false
	}
	if n, err := strconv.Atoi(token); err == nil {
		return n, true
	}

	cToken := C.CString(token)
	defer C.free(unsafe.Pointer(cToken))
	n := C.snd_card_get_index(cToken)
	if n < 0 {
		return 0, false
	}
	return int(n), true
}
