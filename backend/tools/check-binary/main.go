// M0-08 / §15.1：核实交付目标及静态链接，避免把本机开发程序交付给客户。 / Verify the supported static delivery target, excluding native development builds.
package main

import (
	"debug/buildinfo"
	"debug/elf"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func verify(path string) (resultErr error) {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return err
	}
	expected := map[string]string{"cdn-master": "cdn-go/app/admin/service/cmd/server", "cdn-license": "cdn-go/app/license/service/cmd/server", "cdn-agent": "cdn-go/agent/cmd/cdn-agent", "cdn-monitor": "cdn-go/monitor/cmd/cdn-monitor"}[filepath.Base(path)]
	if expected == "" || info.Path != expected {
		return fmt.Errorf("delivery contains a non-service executable: %s", info.Path)
	}
	settings := map[string]string{}
	for _, setting := range info.Settings {
		settings[setting.Key] = setting.Value
	}
	for key, expected := range map[string]string{"GOOS": "linux", "GOARCH": "amd64", "CGO_ENABLED": "0"} {
		if settings[key] != expected {
			return fmt.Errorf("%s must be %s", key, expected)
		}
	}
	binary, err := elf.Open(path)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, binary.Close()) }()
	if binary.Class != elf.ELFCLASS64 || binary.Machine != elf.EM_X86_64 {
		return fmt.Errorf("delivery binary must be an x86_64 ELF executable")
	}
	for _, program := range binary.Progs {
		if program.Type == elf.PT_INTERP {
			return fmt.Errorf("delivery binary requires a dynamic interpreter")
		}
	}
	libraries, err := binary.ImportedLibraries()
	if err != nil {
		return err
	}
	if len(libraries) != 0 {
		return fmt.Errorf("delivery binary requires dynamic libraries")
	}
	return nil
}

func main() {
	if len(os.Args) != 5 {
		fmt.Fprintln(os.Stderr, "usage: check-binary <cdn-master> <cdn-license> <cdn-agent> <cdn-monitor>")
		os.Exit(2)
	}
	for _, path := range os.Args[1:] {
		if err := verify(path); err != nil {
			fmt.Fprintf(os.Stderr, "verify %s: %v\n", path, err)
			os.Exit(1)
		}
		fmt.Printf("%s: static Linux x86_64, CGO_ENABLED=0 verified.\n", path)
	}
}
