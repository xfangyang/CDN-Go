package esfirewall

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// M9-01 / §11.1: the driver the installer ships (deploy/master/es_firewall.py) is
// run by Driver.Apply and its answer accepted, with a stand-in for nft. The root
// service it normally reaches over a socket is called directly.
func TestM901InstallerDriverContract(t *testing.T) {
	if _, e := exec.LookPath("python3"); e != nil {
		t.Skip("python3 is required")
	}
	deploy, e := filepath.Abs("../../../deploy/master")
	require.NoError(t, e)
	root, e := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, e)
	program := filepath.Join(root, "es-firewall")
	require.NoError(t, os.WriteFile(program, []byte(`#!/usr/bin/env python3
import json, pathlib, re, sys
sys.dont_write_bytecode = True
sys.path.insert(0, '`+deploy+`')
import es_firewall
held = {}
def nft(args, data=None):
    if args[0] == '-f':
        for name, body in re.findall(r'set (\w+) \{(.*?)\n\t\}', data.decode(), re.S):
            found = re.search(r'elements = \{ (.*) \}', body)
            held[name] = found.group(1).split(', ') if found else []
        return b''
    items = [{'set': {'name': n, 'elem': v}} for n, v in held.items()]
    items += [{'rule': {'expr': [{verdict: None}]}} for verdict in ('accept', 'accept', 'accept', 'drop')]
    return json.dumps({'nftables': items}).encode()
directory = pathlib.Path('`+root+`')
sys.stdout.write(es_firewall.serve(sys.stdin.buffer.read(), directory, nft))
`), 0o700))
	for _, addresses := range [][]string{nil, {"192.0.2.2", "2001:0db8::1", "::ffff:192.0.2.1"}} {
		desired, e := NewDesired(addresses)
		require.NoError(t, e)
		require.NoError(t, (Driver{Path: program}).Apply(t.Context(), desired))
		require.FileExists(t, filepath.Join(root, "desired.json"))
	}
}
