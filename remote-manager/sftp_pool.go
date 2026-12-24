package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// The file manager used to open a brand-new SSH + SFTP connection for every single
// request (list, download, rename…). The pool keeps one SFTP session per connection
// alive for a few minutes so browsing, searching and editing are fast.

type pooledSFTP struct {
	connID   int
	key      string
	ssh      *ssh.Client
	sftp     *sftp.Client
	users    int
	lastUsed time.Time
	broken   bool
	closed   bool
	grants   map[int]bool // grant ids (0 = no grant) that have used this pooled connection
}

func (p *pooledSFTP) close() {
	if p.closed {
		return
	}
	p.closed = true
	p.sftp.Close()
	p.ssh.Close()
}

var sftpPool = struct {
	sync.Mutex
	m map[int]*pooledSFTP
}{m: map[int]*pooledSFTP{}}

const sftpPoolIdle = 5 * time.Minute

func init() {
	go func() {
		for range time.Tick(time.Minute) {
			sftpPool.Lock()
			for id, p := range sftpPool.m {
				if p.users == 0 && (p.broken || time.Since(p.lastUsed) > sftpPoolIdle) {
					p.close()
					delete(sftpPool.m, id)
				}
			}
			sftpPool.Unlock()
		}
	}()
}

// fingerprintKey makes a fingerprint useless outside this process: nobody can try passwords on it.
var fingerprintKey = randomToken(32)

func connFingerprint(c Connection) string {
	h := hmac.New(sha256.New, []byte(fingerprintKey))
	fmt.Fprintf(h, "%q %q %q %q %q %q", c.Host, c.Username, c.AuthMethod, c.Password, c.PrivateKey, c.KeyPath)
	return hex.EncodeToString(h.Sum(nil)) + routeFingerprint(c)
}

// routeFingerprint changes with every jump host and proxy between WRM and c, so that file work
// does not go on over a route that is no longer the one of the connection.
func routeFingerprint(c Connection) string {
	if !needsRoute(c) {
		return ""
	}
	// A key in Bitwarden counts by its item: reading it runs the CLI, for every file operation.
	chain, err := jumpChainBy(c, func(id int) (Connection, error) {
		hop, err := loadConnectionRaw(id)
		if err == nil && hop.AuthMethod != "BITWARDEN" {
			resolveConnectionAuth(&hop)
		}
		return hop, err
	})
	if err != nil {
		return " " + randomToken(8) // the new connection says what is wrong with the route
	}
	h := hmac.New(sha256.New, []byte(fingerprintKey))
	for _, hop := range append(chain, c) {
		if hop.ID != c.ID {
			fmt.Fprintf(h, "%d %q %q %q %q %q %q %q\n", hop.ID, hop.Host, hop.Username, hop.AuthMethod, hop.Password, hop.PrivateKey, hop.KeyPath, hop.Options["bitwarden_item"])
		}
		if derefInt(hop.ProxyID) <= 0 {
			continue
		}
		p, err := loadProxy(*hop.ProxyID)
		if err != nil {
			return " " + randomToken(8)
		}
		fmt.Fprintf(h, "proxy %d %q %q %q %d %t %d\n", p.ID, p.URL, p.Username, p.password, derefInt(p.CredentialID), p.RemoteDNS, derefInt(p.TunnelID))
	}
	return " " + hex.EncodeToString(h.Sum(nil))
}

func acquireSFTP(c Connection) (*pooledSFTP, error) {
	if !needsRoute(c) {
		if err := guardLoopbackTunnel(c); err != nil {
			return nil, err
		}
	}
	key := connFingerprint(c)
	sftpPool.Lock()
	if p, ok := sftpPool.m[c.ID]; ok && p.key == key && !p.broken {
		p.users++
		if p.grants == nil {
			p.grants = map[int]bool{}
		}
		p.grants[c.grantID] = true
		idle := time.Since(p.lastUsed)
		p.lastUsed = time.Now()
		sftpPool.Unlock()
		// A connection that sat idle may have been silently dropped by a NAT/firewall;
		// probe it quickly instead of letting the next request hang on a dead TCP socket.
		if idle < 30*time.Second || sshAlive(p.ssh, 5*time.Second) {
			return p, nil
		}
		releaseSFTP(p, sftp.ErrSSHFxConnectionLost)
	} else {
		sftpPool.Unlock()
	}

	client, err := getSSHClient(c)
	if err != nil {
		return nil, err
	}
	sc, err := newSFTPClient(client)
	if err != nil {
		client.Close()
		return nil, err
	}
	p := &pooledSFTP{connID: c.ID, key: key, ssh: client, sftp: sc, users: 1, lastUsed: time.Now(), grants: map[int]bool{c.grantID: true}}
	// Mark the entry broken as soon as the underlying SSH connection dies.
	go func() {
		client.Wait()
		sftpPool.Lock()
		p.broken = true
		if p.users == 0 {
			p.close()
			if sftpPool.m[p.connID] == p {
				delete(sftpPool.m, p.connID)
			}
		}
		sftpPool.Unlock()
	}()

	sftpPool.Lock()
	if old, ok := sftpPool.m[c.ID]; ok && old != p {
		old.broken = true
		if old.users == 0 {
			old.close()
		}
	}
	sftpPool.m[c.ID] = p
	sftpPool.Unlock()
	return p, nil
}

func releaseSFTP(p *pooledSFTP, err error) {
	sftpPool.Lock()
	defer sftpPool.Unlock()
	p.users--
	p.lastUsed = time.Now()
	if isConnLostErr(err) {
		p.broken = true
	}
	if p.broken && p.users <= 0 {
		p.close()
		if sftpPool.m[p.connID] == p {
			delete(sftpPool.m, p.connID)
		}
	}
}

// sftpPoolDropGrant closes pooled SFTP/SSH sessions that were opened only under grantID.
// A pooled connection also used by another grant (or outside JIT) is left alone so an
// expiry or revocation never closes unrelated sessions of the same connection.
func sftpPoolDropGrant(grantID int) int {
	if grantID <= 0 {
		return 0
	}
	var drop []*pooledSFTP
	sftpPool.Lock()
	for id, p := range sftpPool.m {
		if p.grants == nil || !p.grants[grantID] {
			continue
		}
		exclusive := true
		for g := range p.grants {
			if g != grantID {
				exclusive = false
				break
			}
		}
		if !exclusive {
			continue
		}
		p.broken = true
		if p.users == 0 {
			drop = append(drop, p)
			delete(sftpPool.m, id)
		}
		// active requests keep the client until releaseSFTP closes it because p.broken is set
	}
	sftpPool.Unlock()
	for _, p := range drop {
		p.close()
	}
	return len(drop)
}

// withSFTP runs fn with a pooled SFTP client. When retry is true and fn fails because the
// pooled connection was dead, it is retried once on a fresh connection. Only pass
// retry=true for operations that have not written anything to the client yet.
func withSFTP(c Connection, retry bool, fn func(*sftp.Client) error) error {
	attempts := 1
	if retry {
		attempts = 2
	}
	var err error
	for i := 0; i < attempts; i++ {
		var p *pooledSFTP
		p, err = acquireSFTP(c)
		if err != nil {
			return err
		}
		if err = c.withdrawn(); err == nil {
			err = fn(p.sftp)
		}
		releaseSFTP(p, err)
		if err == nil || !isConnLostErr(err) {
			return err
		}
		log.Printf("SFTP pool: connection %d lost (%v), reconnecting", c.ID, err)
	}
	return err
}

// withSSHClient runs fn with the pooled SSH client (e.g. to open an exec session).
func withSSHClient(c Connection, fn func(*ssh.Client) error) error {
	p, err := acquireSFTP(c)
	if err != nil {
		return err
	}
	if err = c.withdrawn(); err == nil {
		err = fn(p.ssh)
	}
	releaseSFTP(p, err)
	return err
}

// sshAlive sends an OpenSSH keepalive request and waits up to timeout for any reply.
func sshAlive(c *ssh.Client, timeout time.Duration) bool {
	ch := make(chan error, 1)
	go func() {
		_, _, err := c.SendRequest("keepalive@openssh.com", true, nil)
		ch <- err
	}()
	select {
	case err := <-ch:
		return err == nil
	case <-time.After(timeout):
		return false
	}
}
