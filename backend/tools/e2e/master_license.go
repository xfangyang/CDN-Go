package main

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/pkg/licenseclient"
	"cdn-go/pkg/licenseproto"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

func (f *fixture) machineCode() (string, error) {
	return licenseproto.MachineCode(func(path string) ([]byte, error) {
		if runtime.GOOS != "linux" {
			path = filepath.Join(f.temp, "test-only-machine", path)
		}
		return os.ReadFile(path)
	})
}

// seedMasterLicense supplies a valid signed test grant, never a production bypass flag.
func (f *fixture) seedMasterLicense(ctx context.Context, dsn string) (err error) {
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close(context.Background())) }()
	var deployment string
	if err = db.QueryRow(ctx, "SELECT deployment_id FROM cdn_license_runtime WHERE id=1").Scan(&deployment); err != nil {
		return err
	}
	machine, err := f.machineCode()
	if err != nil {
		return err
	}
	hash, err := licenseproto.HashMachineCode(machine)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Truncate(time.Second)
	g := licenseproto.Grant{Schema: "v1", LicenseID: 999999, DeploymentID: deployment, CustomerName: "TEST ONLY M2-06 baseline", BoundIP: "127.0.0.1", MachineCodeHash: hash, NodeLimit: 100, Features: []string{}, ValidFrom: now.Add(-time.Hour).Format(time.RFC3339), ExpiresAt: now.Add(30 * 24 * time.Hour).Format(time.RFC3339), GraceDays: 7, OfflineLeaseUntil: now.Add(72 * time.Hour).Format(time.RFC3339), IssuedAt: now.Format(time.RFC3339), BindingGeneration: 1}
	signed, err := licenseproto.SignGrant(g, f.masterLicenseKey)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(signed)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, "UPDATE cdn_license_runtime SET signed_grant=$1,license_id=$2,binding_generation=1,last_trusted_at=$3,blocked_reason='' WHERE id=1", raw, g.LicenseID, now)
	return err
}

// activateMasterFixture uses the actual M1 TLS/HMAC service with independent license storage.
func (f *fixture) activateMasterFixture(ctx context.Context, masterDSN, licenseDSN string) (err error) {
	db, err := pgx.Connect(ctx, licenseDSN)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close(context.Background())) }()
	var customer, template, license uint64
	if err = db.QueryRow(ctx, "INSERT INTO lic_customers(name,notes,revision,created_at,updated_at) VALUES ('TEST ONLY M2-06 master','',1,now(),now()) RETURNING id").Scan(&customer); err != nil {
		return err
	}
	if err = db.QueryRow(ctx, "INSERT INTO lic_templates(name,duration_days,node_limit,grace_days,offline_lease_hours,features,enabled,revision,created_at,updated_at) VALUES ('TEST ONLY M2-06 master',30,100,7,72,'[]',true,1,now(),now()) RETURNING id").Scan(&template); err != nil {
		return err
	}
	if err = db.QueryRow(ctx, "INSERT INTO lic_licenses(status,duration_days,node_limit,grace_days,offline_lease_hours,features,binding_generation,customer_id,template_id,revision,created_at,updated_at) VALUES ('ACTIVE',30,100,7,72,'[]',0,$1,$2,1,now(),now()) RETURNING id", customer, template).Scan(&license); err != nil {
		return err
	}
	f.masterActivationCode = "TESTONLYTESTONLYTESTONLY" // Test-only local center; never a real activation code.
	h := sha256.Sum256([]byte(f.masterActivationCode))
	if _, err = db.Exec(ctx, "INSERT INTO lic_activation_codes(code_hash,purpose,generation,expires_at,license_id,created_at,updated_at) VALUES ($1,'INITIAL',1,now()+interval '24 hours',$2,now(),now())", hex.EncodeToString(h[:]), license); err != nil {
		return err
	}
	master, err := pgx.Connect(ctx, masterDSN)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, master.Close(context.Background())) }()
	var deployment, sealed string
	if err = master.QueryRow(ctx, "SELECT deployment_id,credential_ciphertext FROM cdn_license_runtime WHERE id=1").Scan(&deployment, &sealed); err != nil {
		return err
	}
	credential, err := f.masterSecrets.Open("master:license-instance:"+deployment, sealed)
	if err != nil {
		return err
	}
	defer clear(credential)
	machine, err := f.machineCode()
	if err != nil {
		return err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: f.licenseRoots, MinVersion: tls.VersionTLS12}
	defer transport.CloseIdleConnections()
	remote, err := licenseclient.New("https://127.0.0.1:7790", 5*time.Second, f.masterLicenseKey.Public().(ed25519.PublicKey), transport, false)
	if err != nil {
		return err
	}
	defer remote.Close()
	signed, err := remote.Activate(ctx, &pb.ActivateRequest{ActivationCode: f.masterActivationCode, DeploymentId: deployment, MachineCode: machine, MasterVersion: "1.0.0", InstanceCredential: base64.RawURLEncoding.EncodeToString(credential)})
	if err != nil {
		return fmt.Errorf("activate isolated master: %w", err)
	}
	g, err := licenseproto.VerifyGrant(signed, f.masterLicenseKey.Public().(ed25519.PublicKey))
	if err != nil {
		return err
	}
	raw, err := json.Marshal(signed)
	if err != nil {
		return err
	}
	_, err = master.Exec(ctx, "UPDATE cdn_license_runtime SET signed_grant=$1,license_id=$2,binding_generation=$3,last_trusted_at=$4,blocked_reason='',last_error='' WHERE id=1", raw, g.LicenseID, g.BindingGeneration, g.IssuedAt)
	return err
}
