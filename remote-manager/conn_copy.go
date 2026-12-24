package main

import "database/sql"

// copyConnection duplicates a connection of userID together with its tunnels (none of them starts
// on its own), label, snippets and bookmarks. Either all of it is stored or nothing.
func copyConnection(id, userID int) (int, error) {
	nid, now := 0, nowRFC()
	err := inTx(func(tx *allOrNothing) {
		nid = tx.insert(`INSERT INTO connections (name,protocol,host,username,auth_method,password,private_key,key_path,folder_id,user_id,jump_conn_id,web_path,monitor,options,key_id,credential_id,tags,bmc,notes,proxy_id)
			SELECT name || ' (copy)',protocol,host,username,auth_method,password,private_key,key_path,folder_id,user_id,jump_conn_id,web_path,monitor,options,key_id,credential_id,tags,bmc,notes,proxy_id FROM connections WHERE id=? AND user_id=?`, id, userID)
		if nid == 0 && tx.err == nil {
			tx.err = sql.ErrNoRows
		}
		tx.Exec(`INSERT INTO connection_tunnels (conn_id, user_id, name, kind, bind_host, bind_port, target_host, target_port, open_scheme, open_path, start_mode, sort, created_at)
			SELECT CAST(? AS INTEGER), user_id, name, kind, bind_host, bind_port, target_host, target_port, open_scheme, open_path, 'manual', sort, CAST(? AS TEXT) FROM connection_tunnels WHERE conn_id=?`, nid, now, id)
		tx.Exec(`INSERT INTO visual_labels (kind, ref_id, user_id, color, icon)
			SELECT kind, CAST(? AS INTEGER), user_id, color, icon FROM visual_labels WHERE kind='connection' AND ref_id=?`, nid, id)
		tx.Exec(`INSERT INTO snippets (user_id, name, command, description, grp, scope, scope_id, auto_run, shared, sort, created_at, updated_at)
			SELECT user_id, name, command, description, grp, scope, CAST(? AS INTEGER), auto_run, 0, sort, CAST(? AS TEXT), CAST(? AS TEXT) FROM snippets WHERE user_id=? AND scope='connection' AND scope_id=?`, nid, now, now, userID, id)
		tx.Exec(`INSERT INTO bookmarks (user_id, name, path, scope, scope_id, tag, color, note, start_dir, shared, sort, created_at, updated_at)
			SELECT user_id, name, path, scope, CAST(? AS INTEGER), tag, color, note, start_dir, shared, sort, CAST(? AS TEXT), CAST(? AS TEXT) FROM bookmarks WHERE user_id=? AND scope='connection' AND scope_id=?`, nid, now, now, userID, id)
	})
	return nid, err
}
