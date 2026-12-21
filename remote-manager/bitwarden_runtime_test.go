package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBitwardenNodeAssets(t *testing.T) {
	for _, tc := range []struct{ os, arch string }{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "arm64"}, {"windows", "amd64"}} {
		a, ok := bitwardenNodeAssetFor(tc.os, tc.arch)
		if !ok || a.name == "" || len(a.sha256) != 64 || a.prefix == "" || a.exeRel == "" || a.npmRel == "" || a.npmPref == "" {
			t.Fatalf("asset %s/%s: %+v ok=%v", tc.os, tc.arch, a, ok)
		}
		if !strings.HasPrefix(a.name, "node-v"+bitwardenNodeVersion+"-") {
			t.Fatalf("asset name %q does not match Node %s", a.name, bitwardenNodeVersion)
		}
	}
	if _, ok := bitwardenNodeAssetFor("plan9", "386"); ok {
		t.Fatal("unsupported platform should have no managed runtime")
	}
}

func TestBitwardenWantedRelRejectsTraversal(t *testing.T) {
	a, _ := bitwardenNodeAssetFor("linux", "amd64")
	for _, raw := range []string{a.prefix + "bin/hidden", a.prefix + "lib/node_modules/npm/../../evil", a.prefix + "lib/node_modules/npm/../x", "other/" + a.prefix + "bin/node", a.prefix + "share/doc"} {
		if _, ok := bitwardenWantedRel(a, raw); ok {
			t.Fatalf("unexpected accepted path %q", raw)
		}
	}
	if rel, ok := bitwardenWantedRel(a, a.prefix+"bin/node"); !ok || rel != filepath.FromSlash("bin/node") {
		t.Fatalf("bin/node: rel=%q ok=%v", rel, ok)
	}
	if rel, ok := bitwardenWantedRel(a, a.prefix+"lib/node_modules/npm/bin/npm-cli.js"); !ok || rel != filepath.FromSlash("lib/node_modules/npm/bin/npm-cli.js") {
		t.Fatalf("npm-cli: rel=%q ok=%v", rel, ok)
	}
}

func TestBitwardenExtractTarGz(t *testing.T) {
	dir := t.TempDir()
	a, _ := bitwardenNodeAssetFor("linux", "amd64")
	arc := filepath.Join(dir, a.name)
	f, err := os.Create(arc)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	write := func(name, body string, mode int64, typ byte) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(body)), Typeflag: typ}); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			if _, err := tw.Write([]byte(body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(a.prefix+"bin/node", "node-bin", 0o755, tar.TypeReg)
	write(a.prefix+"lib/node_modules/npm/bin/npm-cli.js", "npm-cli", 0o644, tar.TypeReg)
	write(a.prefix+"lib/node_modules/npm/bin/npx", "../node", 0o777, tar.TypeSymlink)
	write(a.prefix+"share/doc/readme", "skip", 0o644, tar.TypeReg)
	write(a.prefix+"lib/node_modules/npm/../../evil", "evil", 0o644, tar.TypeReg)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "out")
	if err := bitwardenExtractNode(arc, a, dst); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "bin", "node")); err != nil || string(b) != "node-bin" {
		t.Fatalf("node: %q %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "lib", "node_modules", "npm", "bin", "npm-cli.js")); err != nil || string(b) != "npm-cli" {
		t.Fatalf("npm-cli: %q %v", b, err)
	}
	for _, p := range []string{"share", "lib/node_modules/npm/bin/npx", "evil", "lib/node_modules/npm/../evil"} {
		if _, err := os.Stat(filepath.Join(dst, filepath.FromSlash(p))); err == nil {
			t.Fatalf("unexpected extracted path %s", p)
		}
	}
}

func TestBitwardenExtractZip(t *testing.T) {
	dir := t.TempDir()
	a, _ := bitwardenNodeAssetFor("windows", "amd64")
	arc := filepath.Join(dir, a.name)
	f, err := os.Create(arc)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	add := func(name, body string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	add(a.prefix+"node.exe", "win-node")
	add(a.prefix+"node_modules/npm/bin/npm-cli.js", "win-npm")
	add(a.prefix+"node_modules/npm/../../evil", "evil")
	add(a.prefix+"README.md", "skip")
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "out")
	if err := bitwardenExtractNode(arc, a, dst); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "node.exe")); err != nil || string(b) != "win-node" {
		t.Fatalf("node.exe: %q %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "node_modules", "npm", "bin", "npm-cli.js")); err != nil || string(b) != "win-npm" {
		t.Fatalf("npm-cli: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "README.md")); err == nil {
		t.Fatal("README.md should not be extracted")
	}
}

func TestBitwardenCommandOverrideWins(t *testing.T) {
	t.Setenv("WRM_BITWARDEN_CLI", "/custom/bw")
	exe, args, src, err := bitwardenCommand([]string{"status"})
	if err != nil || exe != "/custom/bw" || src != "env" || len(args) != 1 || args[0] != "status" {
		t.Fatalf("override: exe=%q args=%v src=%q err=%v", exe, args, src, err)
	}
}
