---
id: passkeys
title: Passkeyevi (otisak prsta, lice, sigurnosni ključ)
section: Prilagodba
order: 128
summary: Prijava, otključavanje zaslona i potvrda radnji uz Windows Hello, Touch ID, Face ID, mobitel ili sigurnosni ključ.
keywords: passkey, passkeyevi, biometrija, otisak prsta, lice, prijava bez lozinke, sigurnosni ključ, drugi faktor, mobitel, pin, prijava, webauthn, fido2, biometrics, fingerprint, face id, touch id, windows hello, yubikey, security key, passwordless, login, 2fa
ui: #my-passkeys, #auth-passkey, #lock-passkey, #su-passkey
open: settings:st-security
---
Passkey vas prijavljuje otiskom prsta, licem ili PIN-om **vašeg uređaja**, mobitelom pokraj računala (preglednik pokaže QR kod), upraviteljem lozinki ili sigurnosnim ključem. WRM dobiva samo javni ključ, nikad otisak, lice ni PIN.

## Dodavanje
**Postavke → Sigurnost → Passkeyevi → Dodaj passkey.** WRM prvo traži potvrdu. Dodajte i drugi na drugom uređaju, da vas gubitak uređaja ne zaključa.

## Čemu služi
- **Prijava** bez korisničkog imena i lozinke: *Prijava passkeyem* na stranici za prijavu. Računa se i kao 2FA, jer imate uređaj, a uređaj je provjerio vas.
- **Drugi korak** nakon lozinke, uz aplikaciju za autentifikaciju.
- **Otključavanje** zaključanog WRM-a i **potvrda** osjetljivih radnji.

Sam PIN nikoga ne prijavljuje: on samo otključava passkey na uređaju koji ga čuva. Uređaj mora provjeriti osobu, pa sigurnosni ključ treba vlastiti PIN ili otisak.

## Treba naziv i HTTPS
Preglednici dopuštaju passkeyeve samo na **nazivu poslužitelja s HTTPS-om** (ili na `localhost`), ne na IP adresi. Passkey radi samo na točno onoj adresi na kojoj ste ga dodali. To vas štiti od lažnih stranica, ali znači i da dodajete novi kad se adresa WRM-a promijeni. Iza HTTPS proxyja WRM mora znati za proxy: `WRM_TRUSTED_PROXIES`.

## Za administratore
**Administracija → Pravila → Passkeyevi:**
- **Dopusti passkeyeve** uopće.
- **Passkeyevi pri prijavi:** *bez lozinke*, *samo drugi korak* (WRM ga tada uvijek traži nakon lozinke) ili *ne za prijavu*.
- **Dopusti sinkronizirane passkeyeve:** isključeno prihvaća samo nove passkeyeve koji ostaju na jednom uređaju. To javlja preglednik, pa pravilo usmjerava korisnike, ali ne zaustavlja nekoga tko izmijeni svoj preglednik.

Računi iz imenika (LDAP) provjeravaju se u imeniku pri svakoj prijavi passkeyem. Računi koji se prijavljuju samo preko OIDC-a koriste passkey za otključavanje i potvrde.

## Izgubljen uređaj
Prijavite se na drugi način i uklonite passkey u Postavkama. Ako se ne možete prijaviti, administrator bira **Administracija → Korisnici → ⋯ → Resetiraj dvofaktorsku**, što uklanja aplikaciju za autentifikaciju i sve passkeyeve. Reset same lozinke ih zadržava. Na poslužitelju: `wrm -reset-password IME -reset-2fa`.
