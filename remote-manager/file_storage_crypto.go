package main

// Encryption of the files WRM keeps in an S3-compatible storage (file_storage.go).
//
// An object is an age file: a header protected by an HMAC, then the content in chunks of 64 KiB,
// each sealed with ChaCha20-Poly1305 under a counter nonce that also marks the last chunk. So a
// changed, missing, repeated or reordered chunk and a shortened file are all detected, and a
// recording of any size needs a small, constant amount of memory.
//
// age makes a new random key for every file. Instead of wrapping it for a recipient inside the
// file, WRM keeps it in the database (file_objects.file_key), encrypted with the installation's
// key like every other secret. That way
//
//   - rotating the encryption key of WRM re-encrypts one short database value per object and no
//     object has to be uploaded again;
//   - deleting that value makes every copy of the object unreadable at once, also one the
//     storage keeps in an old version or in its own backup;
//   - the bucket holds nothing that could open the object, not even in a wrapped form.
//
// The header names the random object id, so the content cannot be exchanged for another object.

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"

	"filippo.io/age"
)

const (
	fileStanzaType = "wrm-file"
	fileKeyBytes   = 16 // the size of an age file key
)

// fileKeyRecipient takes the key age made for one object; the file itself carries only the id.
type fileKeyRecipient struct {
	id  string
	key []byte
}

func (r *fileKeyRecipient) Wrap(fileKey []byte) ([]*age.Stanza, error) {
	r.key = append([]byte(nil), fileKey...)
	return []*age.Stanza{{Type: fileStanzaType, Args: []string{r.id}}}, nil
}

// fileKeyIdentity hands the stored key back. age then checks the header's HMAC with it, which
// fails for the header of any other object.
type fileKeyIdentity struct {
	id  string
	key []byte
}

func (i fileKeyIdentity) Unwrap(stanzas []*age.Stanza) ([]byte, error) {
	if len(stanzas) != 1 || stanzas[0].Type != fileStanzaType || len(stanzas[0].Args) != 1 || stanzas[0].Args[0] != i.id {
		return nil, errors.New("this is not the object WRM stored under this name")
	}
	return i.key, nil
}

// wrapFileKey encrypts an object's key for the database.
func wrapFileKey(key []byte) (string, error) {
	v := encryptValue(base64.RawStdEncoding.EncodeToString(key))
	if v == "" {
		return "", errors.New("the key of the object could not be encrypted")
	}
	return v, nil
}

var errFileKeyUnreadable = errors.New("the encryption key of this WRM does not open the key of the stored file; was the database restored without its encryption key?")

func unwrapFileKey(stored string) ([]byte, error) {
	key, err := base64.RawStdEncoding.DecodeString(decryptValue(stored))
	if err != nil || len(key) != fileKeyBytes {
		return nil, errFileKeyUnreadable
	}
	return key, nil
}

// sealedFile describes one encrypted object before it is uploaded.
type sealedFile struct {
	Key       []byte
	Size      int64 // of the content
	SHA256    string
	Stored    int64 // of the encrypted object
	StoredSHA []byte
}

// sealFile encrypts src to dst. Neither is held in memory.
func sealFile(dst io.Writer, src io.Reader, id string) (sealedFile, error) {
	var out sealedFile
	rc := &fileKeyRecipient{id: id}
	stored := newHashingWriter(dst)
	enc, err := age.Encrypt(stored, rc)
	if err != nil {
		return out, err
	}
	plain := newHashingWriter(enc)
	if _, err := io.Copy(plain, src); err != nil {
		return out, err
	}
	if err := enc.Close(); err != nil { // writes the last chunk
		return out, err
	}
	out = sealedFile{Key: rc.key, Size: plain.n, SHA256: plain.Sum(), Stored: stored.n, StoredSHA: stored.h.Sum(nil)}
	return out, nil
}

// fileDamagedError: the storage answered, but with something else than WRM wrote there.
type fileDamagedError struct{ reason string }

func (e *fileDamagedError) Error() string {
	return "the stored file is damaged and was refused: " + e.reason
}

// fileUnavailableError: the storage cannot be used at the moment. Nothing is known about the file.
type fileUnavailableError struct{ err error }

func (e *fileUnavailableError) Error() string {
	return "the file storage is not available: " + e.err.Error()
}
func (e *fileUnavailableError) Unwrap() error { return e.err }

// sourceErrors remembers a read error of the network, so that a broken connection is not taken
// for a damaged object.
type sourceErrors struct {
	r   io.Reader
	err error
}

func (s *sourceErrors) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if err != nil && err != io.EOF {
		s.err = err
	}
	return n, err
}

// openedFile is the content of an object while it is read. Every byte it returns was
// authenticated; io.EOF comes only after size and SHA-256 of the whole content matched.
type openedFile struct {
	src     *sourceErrors
	plain   io.Reader
	hash    hash.Hash
	size    int64
	n       int64
	sha     string
	err     error
	closing io.Closer
	done    func(error) // told once how the reading ended
}

// openSealed starts reading an encrypted object. size and sha describe the content as it was
// when it was stored.
func openSealed(body io.ReadCloser, id string, key []byte, size int64, sha string, done func(error)) (*openedFile, error) {
	f := &openedFile{src: &sourceErrors{r: body}, hash: sha256.New(), size: size, sha: sha, closing: body, done: done}
	plain, err := age.Decrypt(f.src, fileKeyIdentity{id: id, key: key})
	if err != nil {
		body.Close()
		return nil, f.fail(err)
	}
	f.plain = plain
	return f, nil
}

// fail turns the error of a layer below into one that says whose fault it is.
func (f *openedFile) fail(err error) error {
	var damaged *fileDamagedError
	switch {
	case errors.As(err, &damaged):
	case f.src.err != nil:
		err = &fileUnavailableError{f.src.err}
	default:
		err = &fileDamagedError{err.Error()}
	}
	f.finish(err)
	return err
}

func (f *openedFile) finish(err error) {
	f.err = err
	if f.done != nil {
		f.done(err)
		f.done = nil
	}
}

func (f *openedFile) Read(p []byte) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	n, err := f.plain.Read(p)
	f.hash.Write(p[:n])
	f.n += int64(n)
	if f.n > f.size {
		return 0, f.fail(&fileDamagedError{"it is longer than the stored file was"})
	}
	if err == nil {
		return n, nil
	}
	if err != io.EOF {
		return n, f.fail(err)
	}
	if f.n != f.size || (f.sha != "" && hex.EncodeToString(f.hash.Sum(nil)) != f.sha) {
		return 0, f.fail(&fileDamagedError{fmt.Sprintf("its checksum does not match (%d of %d bytes)", f.n, f.size)})
	}
	f.finish(io.EOF)
	return n, io.EOF
}

func (f *openedFile) Close() error { return f.closing.Close() }
