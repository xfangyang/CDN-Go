package tronaddress

import "testing"

// R-FIN-02: The synthetic address encodes a public test payload.
func TestM505TRONAddress(t *testing.T) {
	const address = "TDYAmdyxXfCJ125Vta6U7ZurFcA7SfWXYg"
	for _, test := range []struct {
		name, input string
		valid       bool
	}{
		{name: "test vector", input: address, valid: true},
		{name: "altered checksum", input: address[:len(address)-1] + "h"},
		{name: "wrong prefix", input: "S" + address[1:]},
		{name: "non-base58 character", input: address[:len(address)-1] + "0"},
		{name: "trailing space", input: address + " "},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := Valid(test.input); got != test.valid {
				t.Errorf("Valid returned %t, want %t", got, test.valid)
			}
		})
	}
}
