//go:build integration && m402_review

package data

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"

	"github.com/stretchr/testify/require"
)

type m510BrowserPackage struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	CNAME string `json:"cname"`
}

// R-PKG-13 and R-DNS-05/07. The browser invokes the real deletion endpoints;
// the existing isolated worker publishes and removes the fixture's CNAMEs.
func TestM510SeedBrowserPackageDelete(t *testing.T) {
	path := os.Getenv("CDN_M510_DELETE_FIXTURE_JSON")
	if path == "" {
		t.Skip("requires the current isolated deletion browser fixture")
	}

	const lineIP = "192.0.2.101"
	fixture := seedBrowserPackageCatalog(t, "M510", lineIP)
	ctx, client := fixture.ctx, fixture.client
	require.Zero(t, client.UserPackage.Query().Where(userpackage.NameHasPrefix("FAKE M510 ")).CountX(ctx))
	owner := client.User.Query().Where(user.UsernameEQ("m207-overview-a")).OnlyX(ctx)
	other := client.User.Query().Where(user.UsernameEQ("m207-overview-b")).OnlyX(ctx)
	var manifest struct {
		Empty   m510BrowserPackage `json:"empty"`
		Cascade m510BrowserPackage `json:"cascade"`
		Kept    m510BrowserPackage `json:"kept"`
		Line    struct {
			Name string `json:"name"`
			IP   string `json:"ip"`
		} `json:"line"`
	}
	manifest.Line.IP = lineIP
	require.NoError(t, fixture.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		for _, item := range []struct {
			owner uint32
			name  string
			row   *m510BrowserPackage
		}{
			{owner.ID, "FAKE M510 package only", &manifest.Empty},
			{owner.ID, "FAKE M510 cascade", &manifest.Cascade},
			{other.ID, "FAKE M510 sibling", &manifest.Kept},
		} {
			opened, err := fixture.dns.PackageDNS.OpenTx(ctx, tx, UserPackageOpening{
				UserID: item.owner, PlanID: fixture.plan.Id, Name: item.name, Duration: time.Hour,
			})
			if err != nil {
				return err
			}
			*item.row = m510BrowserPackage{
				ID: strconv.FormatUint(opened.ID, 10), Name: opened.Name, CNAME: opened.CnameFqdn,
			}
			manifest.Line.Name = opened.LineFqdn
		}
		return nil
	}))

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	require.NoError(t, err)
	writeErr := json.NewEncoder(file).Encode(manifest)
	require.NoError(t, errors.Join(writeErr, file.Close()))
}
