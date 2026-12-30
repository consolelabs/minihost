package addmachine

import (
	_ "embed"
	"fmt"
	"regexp"
	"strings"
)

//go:embed look-mac.sh
var lookMac string

//go:embed look-linux.sh
var lookLinux string

//go:embed install.sh
var installText string

// Script is what is put on a machine of this kind, or "".
func Script(kind string) string {
	return map[string]string{"mac": lookMac, "linux": lookLinux}[kind]
}

// oldSums are the sums of scripts from an earlier Mini Host, with their kind. They still work. There is none before version 1.
var oldSums = map[string]string{}

// headRe is the first line of an answer: the version of the script and its sum.
var headRe = regexp.MustCompile(`^look\.sh [0-9]+ ([0-9]+ [0-9]+)$`)

// sum is what `cksum` prints for a file: the CRC of POSIX and the length.
func sum(text string) string {
	crc := uint32(0)
	add := func(b byte) {
		crc ^= uint32(b) << 24
		for range 8 {
			if crc&(1<<31) != 0 {
				crc = crc<<1 ^ 0x04C11DB7
			} else {
				crc <<= 1
			}
		}
	}
	for _, b := range []byte(text) {
		add(b)
	}
	for n := len(text); n > 0; n >>= 8 {
		add(byte(n))
	}
	return fmt.Sprintf("%d %d", ^crc, len(text))
}

// installer is the text that runs once on the other machine. The key is the public half, "ssh-ed25519 AAAA...".
func installer(key string) string {
	return strings.NewReplacer("@MAC@", strings.TrimSuffix(lookMac, "\n"), "@LINUX@", strings.TrimSuffix(lookLinux, "\n"), "@KEY@", key).Replace(installText)
}
