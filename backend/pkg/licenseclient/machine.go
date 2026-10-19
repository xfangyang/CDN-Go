package licenseclient

import "cdn-go/pkg/licenseproto"

func MachineCode() (string, error) { return licenseproto.MachineCode(machineReadFile) }
