---
id: security
title: Razine sigurnosti i stanje
section: Administracija
order: 155
summary: Odaberite sigurnost Home, Business ili Enterprise, pogledajte odstupanja i jednim klikom popravite slabe postavke.
keywords: sigurnost, razina, home, business, enterprise, stanje, https, učvršćivanje, odstupanje, upozorenja, obavezni 2fa, pravila lozinki, ključevi hosta, csp, security, level, posture, hardening, deviation, warnings, 2fa required, password policy, host keys
ui: #modal-admin
open: admin:security
admin: true
---
**Administracija → Sigurnost**.

## Razina sigurnosti
- **Home:** razumne zadane postavke za jednu osobu ili laboratorij.
- **Business:** HTTPS za prijavu, 2FA za administratore, strože lozinke i sesije, snimke.
- **Enterprise:** 2FA za sve, kratke sesije, step-up, revizijski zapis u SIEM.
Odaberite je pri prvom pokretanju, s `wrm -security-level …` ili ovdje (WRM pokaže plan prije nego išta promijeni). `WRM_SECURITY_LEVEL` je nameće.

## Stanje
Stranica navodi svaku postavku slabiju od onoga što razina traži (**odstupanje**) s gumbom *Popravi*. Odstupanje koje namjerno zadržite traži bilješku, koja se bilježi u revizijski zapis. Kartica Pregled također pokazuje sigurnosna upozorenja (nema HTTPS-a, otvorena registracija, administratori bez 2FA…).

## HTTPS i obični HTTP
- Kad WRM sluša na ne-loopback adresi bez TLS-a, stranica stanja prikazuje **kritičnu** stavku s gumbom **Koristi samopotpisani certifikat**: upisuje `HTTPS_SELF_SIGNED=1` i `HTTPS_SELF_SIGNED_HOSTS` u datoteku okruženja servisa i traži ponovno pokretanje. Postavi `HTTPS_CERT_FILE` i `HTTPS_KEY_FILE` ili stavi WRM iza HTTPS reverse proxyja s `WRM_TRUSTED_PROXIES`.
- Uz uključen `require_https` (Tvrtka i Enterprise ga nameću), obični HTTP zahtjevi s drugih računala dobivaju stranicu preusmjeravanja na `https://`, a API, MCP, OAuth i WebSocket pozivi JSON 403; `/api/health` i `/healthz` ostaju dostupni za provjeru zdravlja, kao i localhost.
- Pri prvom pokretanju preko običnog HTTP-a na ne-loopback listeneru prvi ekran nudi samopotpisani HTTPS (nakon postavljanja jednom ponovno pokreni WRM). Instance aplikacija na vlastitom portu preko običnog HTTP-a prikazuju upozorenje u dijalogu aplikacije: uključi HTTPS ili koristi **Domena aplikacija** iza HTTPS reverse proxyja.


## Mapa podataka servisa
Sistemski servis drži bazu, ključ za šifriranje, datoteku okruženja i zapise u privatnoj mapi: `%ProgramData%\WRM` na Windowsu, `/var/lib/wrm` na Linuxu/BSDu i `/Library/Application Support/WRM` na macOS-u (`-data-dir DIR` je mijenja). Windows primjenjuje zaštićeni DACL samo za SYSTEM i Administratore; Unix koristi `0700`/`0600` vlasnika servisnog računa. Ako drugi računi mogu čitati ili mijenjati podatke, sigurnosno stanje prikazuje kritičnu stavku **Mapa podataka servisa**; Business i Enterprise odbijaju pokretanje. Ponovno pokreni `-install-service` uz zaustavljen WRM za premještanje starije instalacije; stara mapa dobiva bilješku `MOVED-TO-<dir>.txt`. Novi ključevi sistemskog servisa spremaju se u `keys/wrm.key`; Windows `ENCRYPTION_KEY_DPAPI=1` štiti datoteku ključa strojno-vezanim DPAPI-jem.

## Dobra praksa
- Pokrenite WRM iza HTTPS-a (ugrađeni certifikat ili reverse proxy).
- Radite sigurnosnu kopiju baze **i** `remote_manager.db.key` odvojeno.
- Ostavite provjeru ključeva hosta uključenom i koristite vjerodajnice s dopuštenim hostovima.
- Koristite uloge, timove i dijeljenja umjesto dijeljenja lozinki.
