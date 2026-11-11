package tronaddress

import (
	"crypto/sha256"
	"math/big"
	"strings"
)

// Valid reports whether a public TRON address has a valid Base58Check
// encoding, network byte, and checksum.
func Valid(address string) bool {
	if len(address) != 34 || address[0] != 'T' {
		return false
	}
	const alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
	n := new(big.Int)
	for _, ch := range address {
		i := strings.IndexRune(alphabet, ch)
		if i < 0 {
			return false
		}
		n.Mul(n, big.NewInt(58))
		n.Add(n, big.NewInt(int64(i)))
	}
	b := n.Bytes()
	if len(b) != 25 || b[0] != 0x41 {
		return false
	}
	h := sha256.Sum256(b[:21])
	h = sha256.Sum256(h[:])
	return string(h[:4]) == string(b[21:])
}
