package main

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
)

// ─── WHERE A CREDENTIAL IS USED ──────────────────────
//
// Connections log in with a credential, and so do the BMC of a connection and a proxy.

// sqlBMCCredential is the credential a connection's BMC logs in with.
const sqlBMCCredential = `CASE WHEN json_valid(c.bmc) THEN CAST(json_extract(c.bmc, '$.credential_id') AS INTEGER) END` // #nosec G101 -- a condition, no credential

type credentialUse struct {
	Kind        string `json:"kind"` // connection | bmc | proxy
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Host        string `json:"host"`
	Protocol    string `json:"protocol"`
	Owner       string `json:"owner"`
	Mine        bool   `json:"mine"`
	HostAllowed bool   `json:"host_allowed"`
	uid         int
}

func (u credentialUse) String() string {
	switch u.Kind {
	case "bmc":
		return "the BMC of " + u.Name
	case "proxy":
		return "the proxy " + u.Name
	}
	return u.Name
}

func credentialUses(cr credential, viewer int) ([]credentialUse, error) {
	out := []credentialUse{}
	err := eachRow(`SELECT * FROM (
		SELECT 'connection' AS kind, c.id, c.name, COALESCE(c.host,'') AS host, c.protocol, c.user_id AS uid, COALESCE(u.username,'') AS owner
			FROM connections c LEFT JOIN users u ON u.id=c.user_id WHERE c.auth_method='CREDENTIAL' AND c.credential_id=?1
		UNION ALL SELECT 'bmc', c.id, c.name, COALESCE(c.bmc,''), 'BMC', c.user_id, COALESCE(u.username,'')
			FROM connections c LEFT JOIN users u ON u.id=c.user_id WHERE `+sqlBMCCredential+`=?1
		UNION ALL SELECT 'proxy', p.id, p.name, p.host || ':' || p.port, UPPER(p.kind), p.owner_id, COALESCE(u.username,'')
			FROM proxies p LEFT JOIN users u ON u.id=p.owner_id WHERE p.credential_id=?1) uses
		ORDER BY owner, name COLLATE NOCASE, kind DESC`, func(sc rowScanner) error {
		var u credentialUse
		if err := sc.Scan(&u.Kind, &u.ID, &u.Name, &u.Host, &u.Protocol, &u.uid, &u.Owner); err != nil {
			return err
		}
		if u.Kind == "bmc" {
			var b bmcConfig
			if err := json.Unmarshal([]byte(u.Host), &b); err != nil {
				return fmt.Errorf("the BMC settings of %s: %v", u.Name, err)
			}
			u.Host = b.Host
		}
		if i := strings.LastIndexByte(u.Host, ':'); u.Kind == "proxy" && i >= 0 {
			u.Host = net.JoinHostPort(u.Host[:i], u.Host[i+1:]) // an IPv6 address gets its brackets
		}
		proto := u.Protocol
		if u.Kind == "bmc" {
			proto = "HTTPS" // as bmcVaultLogin
		}
		u.HostAllowed = hostAllowed(cr.Hosts, ensurePort(u.Host, proto))
		u.Mine = u.uid == viewer
		out = append(out, u)
		return nil
	}, cr.ID)
	return out, err
}

// credentialUseCounts counts the uses of every credential, all of them and those of one user.
func credentialUseCounts(userID int) (all, own map[int]int, err error) {
	all, own = map[int]int{}, map[int]int{}
	err = eachRow(`SELECT cid, uid, COUNT(*) FROM (
		SELECT credential_id AS cid, user_id AS uid FROM connections WHERE auth_method='CREDENTIAL' AND credential_id IS NOT NULL
		UNION ALL SELECT `+sqlBMCCredential+`, c.user_id FROM connections c WHERE COALESCE(c.bmc,'')<>''
		UNION ALL SELECT credential_id, owner_id FROM proxies WHERE credential_id IS NOT NULL) uses
		WHERE cid IS NOT NULL GROUP BY cid, uid`, func(sc rowScanner) error {
		var cid, uid, n int
		if err := sc.Scan(&cid, &uid, &n); err != nil {
			return err
		}
		all[cid] += n
		if uid == userID {
			own[cid] += n
		}
		return nil
	})
	return all, own, err
}

// credentialUseText names the first uses, for a message.
func credentialUseText(uses []credentialUse) string {
	const most = 5
	names := []string{}
	for _, u := range uses[:min(len(uses), most)] {
		n := u.String()
		if !u.Mine {
			n += " (" + u.Owner + ")"
		}
		names = append(names, n)
	}
	text := strings.Join(names, ", ")
	if len(uses) > most {
		text += fmt.Sprintf(" and %d more", len(uses)-most)
	}
	return text
}
