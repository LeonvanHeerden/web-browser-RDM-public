---
id: passkeys
title: Passkeys (fingerprint, face, security key)
section: Personalise
order: 128
summary: Sign in, unlock the screen and confirm actions with Windows Hello, Touch ID, Face ID, a phone or a security key.
keywords: passkey, passkeys, webauthn, fido2, biometrics, fingerprint, face id, touch id, windows hello, yubikey, security key, passwordless, sign in, login, 2fa, second factor, phone, pin
ui: #my-passkeys, #auth-passkey, #lock-passkey, #su-passkey
open: settings:st-security
---
A passkey signs you in with the fingerprint, face or PIN of **your device**, a phone next to the computer (the browser shows a QR code), a password manager or a security key. WRM gets only a public key, never your fingerprint, face or PIN.

## Add one
**Settings → Security → Passkeys → Add a passkey.** WRM asks for a confirmation first. Add a second one on another device, so that a lost device does not lock you out.

## What it does
- **Sign in** without a user name and password: *Sign in with a passkey* on the sign-in page. It also counts as 2FA, because you have the device and the device checked you.
- **Second step** after your password, next to the authenticator app.
- **Unlock** a locked WRM and **confirm** sensitive actions.

A PIN alone never signs anybody in: it only unlocks the passkey on the device that holds it. The device must check the person, so a security key needs a PIN or a fingerprint of its own.

## It needs a name and HTTPS
Browsers allow passkeys only on a **host name with HTTPS** (or on `localhost`), not on an IP address. A passkey works only on the exact address where you added it. That protects you from fake pages, and it means that you add a new one when the address of WRM changes. Behind an HTTPS proxy WRM must know the proxy: `WRM_TRUSTED_PROXIES`.

## For administrators
**Admin → Policies → Passkeys:**
- **Allow passkeys** at all.
- **Passkeys at sign-in:** *without a password*, *second step only* (WRM then always asks for it after the password), or *not for sign-in*.
- **Allow synced passkeys:** off accepts only new passkeys that stay on one device. The browser reports this, so it guides users but does not stop somebody who changes their browser.

Directory accounts (LDAP) are checked in the directory at every sign-in with a passkey. Accounts that sign in only through OIDC use passkeys for unlocking and confirming.

## Lost device
Sign in another way and remove the passkey in Settings. If you cannot sign in, an administrator uses **Admin → Users → ⋯ → Reset two-factor**, which removes the authenticator app and all passkeys. Resetting only the password keeps them. On the server: `wrm -reset-password NAME -reset-2fa`.
