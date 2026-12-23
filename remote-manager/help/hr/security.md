---
id: security
title: Razine sigurnosti i stanje
section: Administracija
order: 155
summary: Odaberite sigurnost Home, Business ili Enterprise, pogledajte odstupanja i jednim klikom popravite slabe postavke.
keywords: sigurnost, razina, home, business, enterprise, stanje, https, učvršćivanje, odstupanje, upozorenja, obavezni 2fa, pravila lozinki, ključevi hosta, csp, security, level, posture, hardening, deviation, warnings, 2fa required, password policy, host keys, model pristupa, profil instalacije, osobno, poslužitelj, share listener, allowlist, pristupni proxy, cloudflare access, oidc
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
Stranica navodi svaku postavku slabiju od onoga što razina traži (**odstupanje**) s gumbom *Popravi*. Odstupanje koje namjerno zadržite traži bilješku, koja se bilježi u revizijski zapis. Broji i **RDP veze koje prihvaćaju svaki certifikat**: isključite tu opciju u svakoj, jednom se spojite i potvrdite certifikat. Kartica Pregled također pokazuje sigurnosna upozorenja (nema HTTPS-a, otvorena registracija, administratori bez 2FA…). Na Business i Enterprise razinama stranica uključuje i **JIT pokrivenost produkcijskih veza** (`jit_production`), koja broji veze s oznakom `env:prod` ili `env:production` koje ne pokriva nijedno pravilo just-in-time pristupa — vidi **Just-in-time pristup**.

## HTTPS i obični HTTP
- Kad WRM sluša na ne-loopback adresi bez TLS-a, stranica stanja prikazuje **kritičnu** stavku s gumbom **Koristi samopotpisani certifikat**: upisuje `HTTPS_SELF_SIGNED=1` i `HTTPS_SELF_SIGNED_HOSTS` u datoteku okruženja servisa i traži ponovno pokretanje. Postavi `HTTPS_CERT_FILE` i `HTTPS_KEY_FILE` ili stavi WRM iza HTTPS reverse proxyja s `WRM_TRUSTED_PROXIES`.
- Uz uključen `require_https` (Tvrtka i Enterprise ga nameću), obični HTTP zahtjevi s drugih računala dobivaju stranicu preusmjeravanja na `https://`, a API, MCP, OAuth i WebSocket pozivi JSON 403; `/api/health` i `/healthz` ostaju dostupni za provjeru zdravlja, kao i localhost.
- Pri prvom pokretanju preko običnog HTTP-a na ne-loopback listeneru prvi ekran nudi samopotpisani HTTPS (nakon postavljanja jednom ponovno pokreni WRM). Instance aplikacija na vlastitom portu preko običnog HTTP-a prikazuju upozorenje u dijalogu aplikacije: uključi HTTPS ili koristi **Domena aplikacija** iza HTTPS reverse proxyja.


## Profil instalacije i model pristupa
Prvi ekran pita gdje WRM radi: **osobno** (vlastito računalo) ili **poslužitelj** (više korisnika). Starije instalacije izvode profil iz `LISTEN_ADDR`: **poslužitelj** kad nije loopback, inače **osobno**. Profil se prikazuje u sigurnosnom stanju i mijenja u **Administracija → Sigurnosna pravila → Model pristupa**.

- **Osobno:** glavno sučelje ostaje na localhostu. Za dijeljenje veza s drugima postavi `share_listen_addr` (**share listener**). Uvijek radi preko HTTPS-a (tvoj certifikat ili samopotpisani) i poslužuje samo share rute: stranicu dijeljenja, prijavu gosta, share WebSockete, share rute za datoteke i statičke datoteke koje trebaju; svaka druga putanja, uključujući cijelo sučelje, API-je, postavke, MCP, OAuth i `/.well-known`, vraća 404. Čak i kolačić administratora ondje ne daje ništa osim samog dijeljenja. Dijalog dijeljenja pokazuje poveznice s adresom share listenera i nudi njegovo uključivanje kad je isključen (nakon spremanja ponovno pokreni WRM).
- **Načini pristupa poslužitelju** (`access_mode`):
  - **any:** kao dosad; HTTPS je jako preporučen (i obavezan na Business i Enterprise).
  - **allowlist** (`access_allow_cidrs`): veze s adresa izvan CIDR-ova/adresa odvojenih zarezom zatvaraju se u listeneru prije TLS-a/HTTP-a. Loopback je uvijek dopušten za oporavak. Promjena popisa traži step-up, a popis koji bi isključio trenutnu adresu administratora se odbija.
  - **proxy:** WRM prihvaća zahtjeve samo od `WRM_TRUSTED_PROXIES` (prazan popis, neispravan popis ili `WRM_TRUST_PROXY=1` trust-any način se odbijaju). Kad su `cf_access_team_domain` i `cf_access_aud` postavljeni, svaki zahtjev mora nositi i valjan `Cf-Access-Jwt-Assertion` JWT koji potpisuje Cloudflare Access (ključevi s `https://<team>/cdn-cgi/access/certs`, podudaranje `aud`, `iss`, `exp` i `nbf`). Lokalni loopback `/healthz` i `/api/health` ostaju dostupni za dijagnostiku i izuzeti su od assertion-a. Neobavezno, provjereni e-mail iz assertion-a može prijaviti korisnika, ali samo preko izričito provjerenog povezanog OIDC identiteta uključenog davatelja; neprovjereni e-mailovi se nikad ne poklapaju.
- **Business i Enterprise** traže `allowlist` ili `proxy`. Bez konfigurirane putanje razina bilježi odstupanje umjesto da zaključa administratore.
- Stanje prikazuje provjere **Profil instalacije**, **Share listener**, **Address allowlist**, **Izvori pristupnog proxyja** i **Cloudflare Access provjera** te označava manjkave ili nesigurne konfiguracije.

## Mapa podataka servisa
Sistemski servis drži bazu, ključ za šifriranje, datoteku okruženja i zapise u privatnoj mapi: `%ProgramData%\WRM` na Windowsu, `/var/lib/wrm` na Linuxu/BSDu i `/Library/Application Support/WRM` na macOS-u (`-data-dir DIR` je mijenja). Windows primjenjuje zaštićeni DACL samo za SYSTEM i Administratore; Unix koristi `0700`/`0600` vlasnika servisnog računa. Ako drugi računi mogu čitati ili mijenjati podatke, sigurnosno stanje prikazuje kritičnu stavku **Mapa podataka servisa**; Business i Enterprise odbijaju pokretanje. Ponovno pokreni `-install-service` uz zaustavljen WRM za premještanje starije instalacije; stara mapa dobiva bilješku `MOVED-TO-<dir>.txt`. Novi ključevi sistemskog servisa spremaju se u `keys/wrm.key`; Windows `ENCRYPTION_KEY_DPAPI=1` štiti datoteku ključa strojno-vezanim DPAPI-jem.

## SSH certifikacijsko tijelo
**Administracija → SSH CA** omogućuje WRM-u potpisivanje kratkotrajnih SSH korisničkih certifikata za prijave koje odaberu **WRM SSH certifikat (WRM CA)** (vidi članak pomoći *SSH certifikacijsko tijelo (WRM CA)*). Privatni CA ključ stvara se na serveru, šifrira se u bazi i nikad se ne šalje u preglednik ni u revizijski zapis. Rotacija drži stari ključ pouzdanim dok ga administrator ne umirovi: prijava prvo ponudi certifikat aktivnog ključa, a certifikat starog samo ako server odbije prvi. Nakon **Umirovi** starim se ključem više ništa ne potpisuje, a KRL ga opoziva. Pouzdani javni ključevi i OpenSSH KRL dostupni su administratorima. Pomoćnik za instalaciju zapisuje `TrustedUserCAKeys`, kod sshd-a provjerava vrijedi li postavka, nikad ne zamjenjuje drugi CA kojem server vjeruje i kod pogreške vraća prethodne datoteke. Svako stvaranje, rotacija, umirovljenje, instalacija i izdani certifikat bilježe se u revizijski zapis. Kad je `ssh_ca_enabled` uključen, provjera stanja **SSH veze sa statičnim prijavama** broji SSH veze koje se još prijavljuju spremljenom lozinkom ili ključem (nalaz na Business i Enterprise).

## Dobra praksa
- Pokrenite WRM iza HTTPS-a (ugrađeni certifikat ili reverse proxy).
- Radite sigurnosnu kopiju baze **i** `remote_manager.db.key` odvojeno ili držite ključ u spremištu ključeva: vidi *Spremište ključeva i ključ za šifriranje*.
- Ostavite provjeru ključeva hosta uključenom i koristite vjerodajnice s dopuštenim hostovima.
- Koristite uloge, timove i dijeljenja umjesto dijeljenja lozinki.
