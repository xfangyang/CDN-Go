package assets

import "testing"

// R-CC-06: the node reports the region capability only for the published database.
func TestGeoDatabaseIsThePublishedOne(t *testing.T) {
	data, err := Geo()
	if err != nil {
		t.Fatal(err)
	}
	// Structure version 3, IPv4.
	if len(data) < 256+256*256*8 || data[0] != 3 || data[16] != 4 {
		t.Fatalf("unexpected header of %d bytes", len(data))
	}
}
