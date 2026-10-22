package main

import (
	"bytes"
	"cdn-go/pkg/agentproto"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"os"
	"path/filepath"
)

// seedM308Node prepares only TEST ONLY UI data; no Agent process or actual installed release is claimed.
func (f *fixture) seedM308Node(ctx context.Context, dsn string) (err error) {
	c, e := pgx.Connect(ctx, dsn)
	if e != nil {
		return e
	}
	defer func() { err = errors.Join(err, c.Close(context.Background())) }()
	tx, e := c.Begin(ctx)
	if e != nil {
		return e
	}
	committed := false
	defer func() {
		if !committed {
			err = errors.Join(err, tx.Rollback(context.Background()))
		}
	}()
	meta := map[string]string{}
	for i, label := range []string{"upgrade", "old", "offline", "empty"} {
		id := uint64(9007199254742101 + i)
		name := "TEST ONLY M308 " + label
		_, e = tx.Exec(ctx, `INSERT INTO cdn_node(id,name,area_id,main_ip,type,status,bandwidth_limit_bps,sort,remark,revision,created_at,updated_at) VALUES($1,$2,9007199254741993,'192.0.2.188','L1','ENABLED',0,0,'TEST ONLY upgrade UI; no Agent process',1,now(),now())`, id, name)
		if e != nil {
			return e
		}
		credential := bytes.Repeat([]byte{0x54}, 32)
		sealed, e := f.masterSecrets.Seal(fmt.Sprintf("master:node-agent:%d", id), credential)
		if e != nil {
			return e
		}
		v := "1.9.0"
		if label == "old" {
			v = "1.8.0"
		}
		_, e = tx.Exec(ctx, `INSERT INTO cdn_node_agent(node_id,installation_id,registration_request_id,credential_hash,credential_ciphertext,agent_version,openresty_version,supported_schema_versions,capabilities,reported_ips,os,arch,online,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,'1.27.1.2','[1]','[]','[]','linux','amd64',false,now(),now())`, id, uuid.NewString(), uuid.NewString(), agentproto.CredentialHash(credential), sealed, v)
		if e != nil {
			return e
		}
		meta[label+"NodeId"] = fmt.Sprint(id)
		meta[label+"NodeName"] = name
	}
	if e = tx.Commit(ctx); e != nil {
		return e
	}
	committed = true
	raw, e := json.Marshal(meta)
	if e != nil {
		return e
	}
	return os.WriteFile(filepath.Join(f.temp, "test-only-m308-ui.json"), raw, 0600)
}
