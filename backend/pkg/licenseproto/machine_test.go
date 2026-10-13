package licenseproto

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestRLIC02MachineCodeFixedVector(t *testing.T) {
	v := loadVectors(t)
	calls := []string{}
	read := func(path string) ([]byte, error) {
		calls = append(calls, path)
		switch path {
		case MachineIDPath:
			return []byte(v.Machine.MachineID), nil
		case ProductUUIDPath:
			return []byte(v.Machine.ProductUUID), nil
		default:
			t.Fatal("unexpected file read")
			return nil, os.ErrNotExist
		}
	}
	code, err := MachineCode(read)
	if err != nil || code != v.Machine.Code {
		t.Fatalf("machine vector: %v", err)
	}
	if strings.Join(calls, ",") != MachineIDPath+","+ProductUUIDPath {
		t.Fatal(calls)
	}
	hash, err := HashMachineCode(code)
	if err != nil || hash != v.Machine.StoredHash {
		t.Fatalf("stored hash vector: %v", err)
	}
	// File content is exact bytes: no TrimSpace, case change or newline normalization.
	trimmed := sha256.Sum256([]byte(strings.TrimSpace(v.Machine.MachineID) + "|" + strings.TrimSpace(v.Machine.ProductUUID)))
	if code == hex.EncodeToString(trimmed[:]) {
		t.Fatal("file bytes were normalized")
	}
}

func TestRLIC02UnreadableProductFallbackAndMachineFailure(t *testing.T) {
	v := loadVectors(t)
	for _, cause := range []error{os.ErrNotExist, os.ErrPermission, errors.New("fake IO error")} {
		code, err := MachineCode(func(path string) ([]byte, error) {
			if path == MachineIDPath {
				return []byte(v.Machine.MachineID), nil
			}
			return nil, cause
		})
		if err != nil || code != v.Machine.FallbackCode {
			t.Fatal("fallback vector", err)
		}
	}
	code, err := MachineCode(func(path string) ([]byte, error) {
		if path == MachineIDPath {
			return []byte(v.Machine.MachineID), nil
		}
		return []byte{}, nil
	})
	want := sha256.Sum256([]byte(v.Machine.MachineID + "|"))
	if err != nil || code != hex.EncodeToString(want[:]) {
		t.Fatal("readable empty product includes separator", err)
	}
	calls := 0
	cause := errors.New("fake machine read failure")
	_, err = MachineCode(func(string) ([]byte, error) { calls++; return nil, cause })
	if !errors.Is(err, ErrMachineID) || !errors.Is(err, cause) || calls != 1 {
		t.Fatal(err)
	}
	if _, err = MachineCode(nil); !errors.Is(err, ErrMachineID) {
		t.Fatal(err)
	}
	if _, err = MachineCode(func(string) ([]byte, error) { return nil, nil }); !errors.Is(err, ErrMachineID) {
		t.Fatal(err)
	}
	for _, code := range []string{"", strings.Repeat("A", 64), strings.Repeat("a", 63), strings.Repeat("x", 64)} {
		if _, err := HashMachineCode(code); !errors.Is(err, ErrInvalid) {
			t.Fatal(err)
		}
	}
}
