package main

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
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
