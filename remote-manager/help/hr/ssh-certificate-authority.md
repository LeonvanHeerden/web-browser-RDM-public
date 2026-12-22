---
id: ssh-certificate-authority
title: SSH certifikacijsko tijelo (WRM CA)
section: Access
order: 52
summary: Potpisuj kratkotrajne SSH korisničke certifikate u memoriji, rotiraj CA ključ, daj pouzdane ključeve i KRL serverima te instaliraj CA pomoćnikom.
keywords: ssh ca, certifikacijsko tijelo, korisnički certifikat, kratkotrajno, rotacija, krl, trustedusercakeys, revokedkeys, principal, principalni, wrm ca, ssh certifikat, pomoćnik za instalaciju, sshd -t
ui: #modal-admin, #modal-conn
open: admin:sshca
admin: true
---

**Administracija → SSH CA** pretvara WRM u OpenSSH certifikacijsko tijelo za korisnike. Za svaku SSH prijavu veze s prijavom **WRM SSH certifikat (WRM CA)** WRM stvara novi ed25519 par ključeva u memoriji, potpisuje kratkotrajni korisnički certifikat aktivnim CA ključem i briše privatni ključ kad sesija završi. Na serveru ne ostaje ništa statično, a key ID na serveru imenuje WRM korisnika i sesiju (`wrm:<username>:<session>` za osobe, `wrm-ai:<username>:<session>` za AI asistenta i MCP).

## CA ključevi i rotacija
- **Izradi CA ključ** stvara ed25519 CA ključ na serveru. Privatni ključ šifriran je WRM-ovim ključem za šifriranje i nikad ne napušta server; nijedan API ga ne vraća i revizijski zapis ga nikad ne sadrži.
- **Rotiraj ključ** čini novi ključ aktivnim, a prethodni ključ ostaje **pouzdan** (preklapanje). Serveri koji još navode stari ključ i serveri koji već navode novi prihvaćaju prijave tijekom preklapanja.
- **Umirovi** uklanja pouzdani stari ključ s popisa pouzdanih. Certifikati koje je potpisao prestaju raditi na serverima koji ga više ne navode, a KRL opoziva njegove serijske brojeve.
- **Preuzmi pouzdane ključeve** vraća datoteku `TrustedUserCAKeys` s aktivnim i pouzdanim javnim ključevima. **Preuzmi KRL** vraća OpenSSH popis opozvanih ključeva za umirovljene CA ključeve i opozvane serijske brojeve (`RevokedKeys` u `sshd_config`).

## Postavke
- `ssh_ca_enabled` (zadano isključeno): uključuje WRM CA. Postojeće prijave lozinkom, ključem, vanjskim certifikatom i opkssh rade nepromijenjeno.
- `ssh_ca_ttl_seconds` (zadano 300, 60-3600): vrijeme valjanosti certifikata. Vrijedi od je sada minus 60 sekundi, vrijedi do je sada plus ova vrijednost. OpenSSH provjerava certifikat samo pri prijavi, pa otvorena sesija traje i nakon isteka.
- `ssh_ca_principals` (zadano `{conn_user}`): predlošci principalnih imena odvojeni zarezom. `{conn_user}` je korisnik veze, `{wrm_user}` WRM račun koji djeluje, `{team:<name>}` ime tima samo kad je taj WRM korisnik član tima. Radi i doslovni tekst, npr. `wrm-{wrm_user}`.
- `ssh_ca_source_address` (zadano prazno): adrese ili CIDR-ovi izlaza WRM-a odvojeni zarezom, zapisani kao obavezna opcija `source-address`. Ostavi prazno za bez ograničenja adrese.
- `ssh_ca_users` (zadano administratori): čije veze dobivaju certifikate.
- `ssh_ca_user_principals` (zadano prazno): računi na serverima na koje se smiju prijaviti veze korisnika koji nisu administratori.

## Tko se smije prijaviti kao tko
Svaki server koji vjeruje CA-u prihvaća korisničko ime zapisano u certifikatu, a to ime dolazi iz veze. Zato vlasnik veze odlučuje koji račun ona otvara. Iz tog razloga certifikate prema zadanim postavkama dobivaju samo veze administratora.

Da ih koriste i drugi, u **Čije veze smiju koristiti WRM certifikate** odaberi tko i navedi dopuštene račune, na primjer `deploy, app-*`. Sve ostalo se odbija, a uzorak nikad ne uključuje `root`. Ako u `ssh_ca_principals` imaš druge predloške, navedi i ta imena, na primjer `wrm-*`. Osobe s kojima je veza podijeljena koriste vezu vlasnika takvu kakva jest i ne trebaju nijednu od tih postavki; kad netko od njih promijeni korisničko ime, veza postaje veza s lozinkom. Odbijanja su u revizijskom zapisu kao `ssh_ca.refused`.

Certifikat uvijek ima `permit-pty`. `permit-port-forwarding` dodaje se samo kad su tuneli dopušteni za tog WRM korisnika. `permit-agent-forwarding`, `permit-X11-forwarding` i `permit-user-rc` nikad se ne dodaju.

## Instalacija na server
1. Otvori vezu u **Administracija → SSH CA → Veze** i klikni **Pomoćnik za instalaciju**. WRM prvo pokaže točne naredbe: zapisuje `/etc/ssh/wrm_user_ca.pub`, drop-in `/etc/ssh/sshd_config.d/50-wrm-ca.conf` sa `TrustedUserCAKeys /etc/ssh/wrm_user_ca.pub` (ili dodaje označeni blok u `/etc/ssh/sshd_config` kad nema `Include` za `sshd_config.d`), pokreće `sshd -t` i tek onda ponovno učitava sshd. Kod bilo kakve pogreške vraća prethodne datoteke. Koristi trenutačnu prijavu veze (na serveru je potreban root ili `sudo -n` bez lozinke).
2. Klikni **Testna prijava s WRM CA** da se jednom spoji s WRM CA certifikatom prije nego promijeniš prijavu veze. Za to mora biti uključen `ssh_ca_enabled`.
3. Uredi vezu i odaberi **Prijava: WRM SSH certifikat (WRM CA)**. Korisnik veze je zadani principal certifikata; server ga mora dopustiti na računu ili u `AuthorizedPrincipalsFile`.

Svako stvaranje, rotacija, umirovljenje, instalacija i izdani certifikat bilježe se u revizijski zapis (`ssh_ca.create`, `ssh_ca.rotate`, `ssh_ca.retire`, `ssh_ca.install`, `ssh_ca.issue` sa serijskim brojem, key ID-om, principalima, vezom i valjanosti). Na Business i Enterprise sigurnosno stanje prikazuje **SSH veze sa statičnim prijavama** i broji SSH veze koje se još prijavljuju spremljenom lozinkom ili ključem dok je CA uključen.
