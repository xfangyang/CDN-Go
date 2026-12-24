package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

// M9-01 / §15.2: the activation code comes from standard input, never from the
// command line, and is not echoed.
func TestM901LicenseActivateReadsStandardInput(t *testing.T) {
	const code = "TEST ONLY fake code"
	var received []string
	activate := func(_ context.Context, path, got string) (*pb.MasterLicenseStatus, error) {
		received = append(received, path+"|"+got)
		return &pb.MasterLicenseStatus{Runtime: &pb.MasterLicenseMode{Mode: pb.LicenseRunMode_LICENSE_RUN_MODE_FULL, Writable: true}}, nil
	}
	run := func(input string, args ...string) (string, error) {
		root := &cobra.Command{Use: "cdn-master"}
		root.PersistentFlags().String("conf", "/fake-config", "")
		root.AddCommand(newLicenseCommand(activate))
		var out bytes.Buffer
		root.SetIn(strings.NewReader(input))
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs(args)
		err := root.Execute()
		return out.String(), err
	}
	out, err := run(code+"\n", "license", "activate")
	require.NoError(t, err)
	require.Equal(t, []string{"/fake-config|" + code}, received)
	require.Contains(t, out, `"writable":true`)
	require.NotContains(t, out, code)
	for name, input := range map[string]string{"empty": "", "blank": "  \n", "two lines": "a\nb\n", "too long": strings.Repeat("a", 129)} {
		_, err = run(input, "license", "activate")
		require.Error(t, err, name)
	}
	_, err = run("", "license", "activate", code)
	require.Error(t, err, "a code on the command line is refused")
	require.Len(t, received, 1)
}

func TestM901ESInitCommand(t *testing.T) {
	calls := 0
	command := newESCommand(func(context.Context) error {
		calls++
		if calls > 1 {
			return errors.New("TEST ONLY unreachable")
		}
		return nil
	})
	var out bytes.Buffer
	command.SetOut(&out)
	command.SetErr(&out)
	command.SetArgs([]string{"init"})
	require.NoError(t, command.Execute())
	require.Contains(t, out.String(), "ES_READY")
	require.ErrorContains(t, command.Execute(), "unreachable")
}
