package monitorinstaller

import _ "embed"

// Script is generated from deploy/monitor sources.
//
//go:embed install.sh
var Script []byte
