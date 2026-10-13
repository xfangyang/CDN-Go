package licenseproto

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

const (
	MachineIDPath   = "/etc/machine-id"
	ProductUUIDPath = "/sys/class/dmi/id/product_uuid"
)

// MachineCode 遵循 R-LIC-02，逐字节使用文件内容（包括换行），读取器由调用方注入。 / MachineCode hashes exact file bytes via an injected reader.
func MachineCode(readFile func(string) ([]byte, error)) (string, error) {
	if readFile == nil {
		return "", ErrMachineID
	}
	machine, err := readFile(MachineIDPath)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrMachineID, err)
	}
	if len(machine) == 0 {
		return "", ErrMachineID
	}
	h := sha256.New()
	h.Write(machine)
	product, err := readFile(ProductUUIDPath)
	if err == nil {
		h.Write([]byte("|"))
		h.Write(product)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// HashMachineCode 供中心保存机器码的哈希，不保存原文件或客户端机器码。 / HashMachineCode hashes the wire machine code for persistence.
func HashMachineCode(code string) (string, error) {
	if !hashPattern.MatchString(code) {
		return "", ErrInvalid
	}
	h := sha256.Sum256([]byte(code))
	return hex.EncodeToString(h[:]), nil
}
