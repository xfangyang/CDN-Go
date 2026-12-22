package assets

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"io"
)

// The ip2region IPv4 database the node looks client regions up in; source and licence are in
// geo/README.md. / M8, R-CC-06
//
//go:embed geo/ip2region_v4.xdb.gz
var geoCompressed []byte

// GeoSHA256 is the digest of the database as published, before compression.
const GeoSHA256 = "b2a4513fb7f0a2fb4c7e17f47cb6628f5c7bf9a701678ebd49d09636ec861996"

const geoLimit = 64 << 20

// Geo returns the database after checking it is the published one.
func Geo() ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(geoCompressed))
	if err != nil {
		return nil, fmt.Errorf("GEO_DATABASE_INVALID: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(reader, geoLimit))
	if err != nil {
		return nil, fmt.Errorf("GEO_DATABASE_INVALID: %w", err)
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != GeoSHA256 {
		return nil, fmt.Errorf("GEO_DATABASE_INVALID")
	}
	return data, nil
}
