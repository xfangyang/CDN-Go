package migrations

import (
	"bufio"
	"bytes"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"cdn-go/pkg/agentupgrade"

	"github.com/stretchr/testify/require"
)

type release struct {
	version string
	count   int
}

func releases(t *testing.T) []release {
	t.Helper()
	raw, err := os.ReadFile("releases.txt")
	require.NoError(t, err)
	var out []release
	for scanner := bufio.NewScanner(bytes.NewReader(raw)); scanner.Scan(); {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		require.Len(t, fields, 2, line)
		count, err := strconv.Atoi(fields[1])
		require.NoError(t, err, line)
		out = append(out, release{version: fields[0], count: count})
	}
	return out
}

func files(t *testing.T) []string {
	t.Helper()
	names, err := fs.Glob(Files, "*.sql")
	require.NoError(t, err)
	slices.Sort(names)
	return names
}

// M9-02 / §15.4: the release record grows in version order and never exceeds the migrations.
func TestM902ReleaseRecord(t *testing.T) {
	records, total := releases(t), len(files(t))
	require.NotEmpty(t, records)
	for i, r := range records {
		require.Positive(t, r.count)
		require.LessOrEqual(t, r.count, total)
		if i > 0 {
			order, err := agentupgrade.Compare(records[i-1].version, r.version)
			require.NoError(t, err)
			require.Negative(t, order)
			require.LessOrEqual(t, records[i-1].count, r.count)
		}
	}
}
