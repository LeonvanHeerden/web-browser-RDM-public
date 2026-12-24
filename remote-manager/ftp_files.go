package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/jlaffaye/ftp"
)

// ─── WRITING FILES OVER FTP ──────────────────────────
//
// FTP has no way to replace a file as a whole: STOR empties it first, and a new file that takes
// its place by RNTO loses the permissions, which FTP cannot read. So an existing file is only
// touched once the whole upload is on this computer, and it gets the new content in place. When
// the connection breaks meanwhile, WRM writes it again over a new one; when the server does not
// take it, the content from before goes back.

// ftpRefused is the server's answer when it refused a command; the connection is still good then.
// 421 is no such answer: the server says it and hangs up.
func ftpRefused(err error) *textproto.Error {
	var refused *textproto.Error
	if errors.As(err, &refused) && refused.Code != ftp.StatusNotAvailable {
		return refused
	}
	return nil
}

// ftpBroken is the answer of a server that lost the data connection of a transfer, or cannot take
// the file just now; its command connection is still good.
func ftpBroken(err error) bool {
	refused := ftpRefused(err)
	return refused != nil && refused.Code >= 425 && refused.Code <= 451
}

func ftpNotThere(err error) bool {
	refused := ftpRefused(err)
	return refused != nil && refused.Code == ftp.StatusFileUnavailable
}

// ftpFileThere reports whether an upload to p meets a file. SIZE answers for one file whatever
// the size of its folder; the listing is for servers that do not have SIZE.
func ftpFileThere(fc *ftp.ServerConn, p string) (bool, error) {
	_, err := fc.FileSize(p)
	if err == nil || ftpNotThere(err) && !reFTPDenied.MatchString(err.Error()) {
		return err == nil, nil
	}
	return ftpListed(fc, p)
}

// reFTPDenied: vsftpd answers 550 to a command that its settings do not allow.
var reFTPDenied = regexp.MustCompile(`(?i)denied|permi|not allowed`)

// ftpExists reports whether anything has the name p, also a folder, which SIZE does not know.
func ftpExists(fc *ftp.ServerConn, p string) (bool, error) {
	if _, err := fc.FileSize(p); err == nil {
		return true, nil
	}
	return ftpListed(fc, p)
}

// ftpListed looks for the exact name in the folder of p.
func ftpListed(fc *ftp.ServerConn, p string) (bool, error) {
	dir, name := path.Split(strings.TrimRight(p, "/"))
	if dir == "" {
		dir = "."
	}
	entries, err := fc.List(dir)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if e.Name == name {
			return true, nil
		}
	}
	return false, nil
}

// ftpWriter writes one file. It goes on over a new connection when the first one is gone, and
// closes that one before: some servers allow an account one connection at a time.
type ftpWriter struct {
	c       Connection
	fc      *ftp.ServerConn // nil: gone
	dst     string
	touched bool // the server accepted STOR, which empties the file
}

func (w *ftpWriter) on(fn func(*ftp.ServerConn) error) error {
	if w.fc == nil {
		return withFTP(w.c, fn)
	}
	err := fn(w.fc)
	if err != nil && ftpRefused(err) == nil {
		w.fc.Quit()
		w.fc = nil
	}
	return err
}

func (w *ftpWriter) stor(fc *ftp.ServerConn, content io.Reader) error {
	return fc.Stor(w.dst, io.MultiReader(readerFunc(func([]byte) (int, error) {
		w.touched = true
		return 0, io.EOF
	}), content))
}

func (w *ftpWriter) put(content io.ReadSeeker) error {
	return w.on(func(fc *ftp.ServerConn) error {
		if _, err := content.Seek(0, io.SeekStart); err != nil {
			return err
		}
		return w.stor(fc, content)
	})
}

// storeFTPFile writes src to dst. exists: there is a file with content to protect.
func storeFTPFile(c Connection, fc *ftp.ServerConn, dst string, src *countingReader, exists bool) error {
	w := &ftpWriter{c: c, fc: fc, dst: dst}
	if !exists {
		err := w.stor(fc, src)
		if src.tooBig {
			err = errTooLarge
		}
		if err != nil && w.touched {
			fc.Delete(dst) // only a part of the new file; a refused one is somebody else's
		}
		return err
	}
	spool, err := os.CreateTemp("", "wrm-ftp-*")
	if err != nil {
		return fmt.Errorf("no temporary file for the upload: %w", err)
	}
	defer os.Remove(spool.Name())
	defer spool.Close()
	if _, err := io.Copy(spool, src); err != nil {
		if src.tooBig {
			return errTooLarge
		}
		return fmt.Errorf("the upload did not arrive completely, %s was not changed: %w", path.Base(dst), err)
	}
	// The connection said nothing while the upload arrived, and servers end a quiet one.
	w.on(func(fc *ftp.ServerConn) error { return fc.NoOp() })
	var before []byte
	haveBefore := false
	w.on(func(fc *ftp.ServerConn) (err error) {
		before, err = readFTPContent(fc, dst)
		haveBefore = err == nil
		return err
	})

	err = w.put(spool)
	for wait := 1; err != nil && (ftpRefused(err) == nil || ftpBroken(err)) && wait <= 2; wait++ {
		time.Sleep(time.Duration(wait) * time.Second)
		if again := w.put(spool); again == nil || ftpRefused(again) != nil {
			err = again // done, or the server answers and does not take the file
		}
	}
	switch {
	case err == nil || !w.touched:
		return err
	case haveBefore && w.put(bytes.NewReader(before)) == nil:
		return fmt.Errorf("%w (%s has its content from before)", err, path.Base(dst))
	}
	return fmt.Errorf("%w (%s may be incomplete now)", err, path.Base(dst))
}

// readFTPContent reads a file of at most keepFileMax bytes.
func readFTPContent(fc *ftp.ServerConn, p string) ([]byte, error) {
	if n, err := fc.FileSize(p); err != nil {
		return nil, err
	} else if n > keepFileMax {
		return nil, errTooLarge
	}
	resp, err := fc.Retr(p)
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(resp, keepFileMax+1))
	if cerr := resp.Close(); err == nil {
		err = cerr
	}
	if err == nil && len(b) > keepFileMax {
		err = errTooLarge
	}
	return b, err
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func renameFTPFile(fc *ftp.ServerConn, from, to string) error {
	// On a server that ignores case, a.txt is also found as A.txt; the listing has the exact name.
	exists := ftpExists
	if strings.EqualFold(from, to) {
		exists = ftpListed
	}
	there, err := exists(fc, to)
	if err != nil && !ftpNotThere(err) { // no such folder: the server says so itself
		return fmt.Errorf("WRM could not look whether %s already exists: %w", path.Base(to), err)
	}
	if there {
		return fmt.Errorf("%s already exists", path.Base(to))
	}
	return fc.Rename(from, to)
}
