// sudo_prompts.go — the "needs root" catalogue for the terminal (v14.65.0).
//
// The terminal never answers a password prompt. The stored sudo password is
// used only by WRM's own flows, which pass it to sudo -S on standard input
// (sudoWrapScript), so a program on the server can never cause it to be typed
// anywhere. The terminal only scans its output for errors that say a command
// needs root, and shows the user a hint once.

package main

import (
	"bytes"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// sudoPromptRule is one catalogue entry. needle is text as bytes, prepared in
// init so the pump's scan allocates nothing per output chunk.
type sudoPromptRule struct {
	os     string // OS family the text belongs to ("" = any Unix family)
	text   string // the error text, for documentation
	needle []byte // text as bytes
}

// sudoPromptRules — the errors that say root is required on each OS family.
var sudoPromptRules = []sudoPromptRule{
	{os: "", text: "you cannot perform this operation unless you are root"},
	{os: "", text: "root access require"},
	{os: "", text: "need sudo"},
	{os: "", text: "must be root"},
	// sudo -n failing (a password is needed but none was given). The "sudo: "
	// prefix is the program name and is not translated.
	{os: "", text: "sudo: a password is required"},
}

// sudoPasswordRequiredLocalized is the message of "sudo -n" in each language
// that the sudo catalogue (sudoers.mo, msgid "a password is required") is
// translated into. The prefix "sudo: " is the program name and is not
// translated. Generated from the sudo 1.9.17p2 translations.
var sudoPasswordRequiredLocalized = []string{
	"sudo: ríquese una contraseña",                      // ast
	"sudo: es requereix una contrasenya",                // ca
	"sudo: je vyžadováno heslo",                         // cs
	"sudo: der kræves en adgangskode",                   // da
	"sudo: Ein Passwort ist notwendig",                  // de
	"sudo: απαιτείται κωδικός πρόσβασης",                // el
	"sudo: pasvorto estas bezonata",                     // eo
	"sudo: vaaditaan salasana",                          // fi
	"sudo: il est nécessaire de saisir un mot de passe", // fr
	"sudo: e covente une password",                      // fur
	"sudo: nužna je lozinka",                            // hr
	"sudo: jelszó szükséges",                            // hu
	"sudo: kata sandi diperlukan",                       // id
	"sudo: è necessaria una password",                   // it
	"sudo: パスワードが必要です",                                  // ja
	"sudo: 암호가 필요합니다",                                   // ko
	"sudo: du må oppgi et passord",                      // nb
	"sudo: een wachtwoord is verplicht",                 // nl
	"sudo: wymagane jest hasło",                         // pl
	"sudo: é necessária uma senha",                      // pt
	"sudo: uma senha é necessária",                      // pt_BR
	"sudo: o parolă este necesară",                      // ro
	"sudo: требуется указать пароль",                    // ru
	"sudo: zahtevano je geslo",                          // sl
	"sudo: потребна је лозинка",                         // sr
	"sudo: ett lösenord krävs",                          // sv
	"sudo: слід вказати пароль",                         // uk
	"sudo: bắt buộc phải có mật khẩu",                   // vi
	"sudo: 需要密码",                                        // zh_CN
	"sudo: 需要密碼",                                        // zh_TW
}

// init prepares the needles once; the localized messages join the rules first.
func init() {
	for _, text := range sudoPasswordRequiredLocalized {
		sudoPromptRules = append(sudoPromptRules, sudoPromptRule{os: "", text: text})
	}
	for i := range sudoPromptRules {
		sudoPromptRules[i].needle = []byte(sudoPromptRules[i].text)
	}
}

// sudoScanCarry is how many output bytes the terminal pump keeps between
// reads, so a message split across two reads is still recognised. Every needle
// must fit in it (TestSudoPromptScanCarryCoversNeedles).
const sudoScanCarry = 128

// sudoPromptScan reports whether output text contains a "needs root" error of
// the connection's OS family.
//
// The check is strict: an empty or "windows" OS family matches nothing, and a
// rule that names an OS family only matches that exact family.
func sudoPromptScan(osHint string, text []byte) bool {
	if osHint == "" || osHint == "windows" {
		return false
	}
	for i := range sudoPromptRules {
		r := &sudoPromptRules[i]
		if r.os != "" && r.os != osHint {
			continue // the text belongs to a different OS family than the connection declared
		}
		if bytes.Contains(text, r.needle) {
			return true
		}
	}
	return false
}

// sudoDetectCommand reads the OS family and the session language of a server.
// It is a fixed command with no input from the user, and it reads no secret
// and runs no sudo.
const sudoDetectCommand = `uname -s; printf 'LANG=%s LC_ALL=%s LC_MESSAGES=%s\n' "$LANG" "$LC_ALL" "$LC_MESSAGES"`

// sudoDetectTimeout bounds the probe, so a slow server never holds up the terminal.
const sudoDetectTimeout = 3 * time.Second

// detectSudoSystem runs sudoDetectCommand on the terminal's own SSH connection,
// on a new channel, and returns the OS family and the locale the server reports.
// It runs when the terminal connects and the connection's OS family is Auto.
func detectSudoSystem(cl *ssh.Client) (osFamily, locale string, err error) {
	if cl == nil {
		return "", "", errors.New("no SSH connection")
	}
	sess, err := cl.NewSession()
	if err != nil {
		return "", "", err
	}
	defer sess.Close()
	out := capBuffer{max: 4 << 10} // the answer is two short lines
	sess.Stdout = &out
	done := make(chan error, 1)
	go func() { done <- sess.Run(sudoDetectCommand) }()
	select {
	case err := <-done:
		if err != nil {
			return "", "", err
		}
	case <-time.After(sudoDetectTimeout):
		return "", "", errors.New("the server did not answer in time")
	}
	osFamily, locale = parseSudoDetect(out.String())
	return osFamily, locale, nil
}

// terminalSudoOS picks the OS family for the terminal hint: the one chosen on
// the connection or, with Auto (stored as ""), the one detect reads from the
// server.
func terminalSudoOS(chosen string, detect func() (string, string, error)) (osFamily, locale string, err error) {
	if chosen != "" {
		return chosen, "", nil
	}
	return detect()
}

// parseSudoDetect reads the answer of sudoDetectCommand: the OS family the
// prompt catalogue knows ("" when the system is not one of them, such as
// Windows) and the locale line.
func parseSudoDetect(out string) (osFamily, locale string) {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	switch strings.TrimSpace(lines[0]) {
	case "Linux":
		osFamily = "linux"
	case "Darwin":
		osFamily = "darwin"
	case "FreeBSD":
		osFamily = "freebsd"
	}
	if len(lines) > 1 {
		locale = strings.TrimSpace(lines[1])
	}
	return osFamily, locale
}
