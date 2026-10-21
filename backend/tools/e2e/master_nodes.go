package main

import (
	"cdn-go/pkg/agentproto"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"os"
	"path/filepath"
)

// M3-01 has no registration endpoint yet. Only the isolated browser fixture seeds an existing node.
func seedM301NodeInventory(ctx context.Context, dsn string) (err error) {
	connection, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, connection.Close(context.Background())) }()
	tx, err := connection.Begin(ctx)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			err = errors.Join(err, tx.Rollback(context.Background()))
		}
	}()
	const id = int64(9007199254741993)
	if _, err = tx.Exec(ctx, `INSERT INTO cdn_area(id,name,enabled,l2_probe_port,sort,revision,created_at,updated_at) VALUES($1,'TEST ONLY M3-01 area',true,80,0,1,now(),now())`, id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO cdn_node(id,name,area_id,main_ip,type,status,bandwidth_limit_bps,sort,remark,revision,created_at,updated_at) VALUES($1,'TEST ONLY M3-01 node',$1,'192.0.2.30','L1','PENDING_INIT',0,0,'TEST ONLY inert node; no Agent registration',1,now(),now())`, id); err != nil {
		return err
	}
	err = tx.Commit(ctx)
	committed = err == nil
	return err
}

// M3-03 fixture represents an already registered and initialized node. / 不声称已交付 M3-07 初始化。
func (f *fixture) seedM303Node(ctx context.Context, dsn string) (err error) {
	const id = uint64(9007199254742093)
	credential := make([]byte, 32)
	if _, err = rand.Read(credential); err != nil {
		return err
	}
	defer clear(credential)
	sealed, err := f.masterSecrets.Seal(fmt.Sprintf("master:node-agent:%d",id), credential)
	if err != nil {
		return err
	}
	signingPEM, err := os.ReadFile(filepath.Join(f.temp, "master-test-only-config-signing.pem"))
	if err != nil {
		return err
	}
	defer clear(signingPEM)
	block, _ := pem.Decode(signingPEM)
	if block == nil {
		return fmt.Errorf("TEST ONLY config signing material unavailable")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return err
	}
	private, ok := key.(ed25519.PrivateKey)
	if !ok {
		return fmt.Errorf("TEST ONLY signing key type")
	}
	defer clear(private)
	state, err := json.Marshal(map[string]any{"node_id": fmt.Sprint(id), "credential": base64.StdEncoding.EncodeToString(credential), "config_public_key": base64.StdEncoding.EncodeToString(private.Public().(ed25519.PublicKey))})
	if err != nil {
		return err
	}
	defer clear(state)
	if err = os.WriteFile(filepath.Join(f.temp, "test-only-m303-agent.json"), state, 0600); err != nil {
		return err
	}
	connection, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, connection.Close(context.Background())) }()
	tx, err := connection.Begin(ctx)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			err = errors.Join(err, tx.Rollback(context.Background()))
		}
	}()
	_, err = tx.Exec(ctx, `INSERT INTO cdn_node(id,name,area_id,main_ip,type,status,bandwidth_limit_bps,sort,remark,revision,created_at,updated_at) VALUES($1,'TEST ONLY M3-03 ready node',9007199254741993,'192.0.2.33','L1','ENABLED',0,0,'TEST ONLY publication fixture; no renderer process',1,now(),now())`, id)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO cdn_node_agent(node_id,installation_id,registration_request_id,credential_hash,credential_ciphertext,agent_version,openresty_version,supported_schema_versions,capabilities,reported_ips,os,arch,online,created_at,updated_at) VALUES($1,$2,$3,$4,$5,'0.0.0-test-only-m303','1.27.1.2','[1]','[]','[]','linux','amd64',false,now(),now())`, id, uuid.NewString(), uuid.NewString(), agentproto.CredentialHash(credential), sealed)
	if err != nil {
		return err
	}
	err = tx.Commit(ctx)
	committed = err == nil
	return err
}
