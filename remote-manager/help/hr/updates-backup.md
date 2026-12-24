---
id: updates-backup
title: Ažuriranja, sigurnosne kopije i instalacija
section: Administracija
order: 170
summary: Potpisana ažuriranja jednim klikom, što spremati u sigurnosnu kopiju, WRM kao servis, u Dockeru i iza reverse proxyja.
keywords: ažuriranje, nadogradnja, verzija, izdanje, samoažuriranje, potpis, sigurnosna kopija, vraćanje, baza, ključ, servis, systemd, windows servis, docker, reverse proxy, nginx, https, certifikat, port, instalacija, update, upgrade, release, signature, backup, restore, database, service, install
ui: #modal-update, .app-ver
open: updates
admin: true
---
## Ažuriranje
Kliknite verziju u gornjoj traci. WRM pokazuje što je novo; administratori pritisnu **Ažuriraj**: izdanje se preuzima, provjerava mu se **potpis** i WRM se ponovno pokreće s njim. Bez pouzdanog ključa izdanja (npr. vlastiti fork u *Repozitorij izdanja* bez *Ključeva za potpis izdanja*) ažuriranje se odbija, osim ako administrator ne uključi **Dopusti nepotpisana ažuriranja** (samo razina Home; svako takvo ažuriranje se bilježi u reviziji). Docker instalacija se ažurira povlačenjem nove slike. Prije nego što nova verzija išta promijeni, WRM sam kopira bazu i ključ.

## Windows: WRM u vlastitim mapama
Kad WRM radi iz mape koju drugi programi mogu mijenjati, na primjer *Preuzimanja*, administratori dobiju ponudu nakon nadogradnje, u prozoru za ažuriranje i u **Administracija → Backupovi**. WRM prvo navede mjesta i premješta se tek nakon potvrde:
- program: `C:\Program Files\WRM`,
- baza, ključ, addoni i snimke: `C:\ProgramData\WRM`, koju mogu otvoriti samo Windows i administratori.

Otvoreni terminali se zatvaraju, a adresa ostaje ista. WRM koji je pokrenut ručno postaje Windows servis; Windows traži dopuštenje na ekranu tog računala, pa WRM otvorite ondje. Kad nešto ne uspije, WRM nastavlja raditi na starom mjestu i pokaže razlog. Kad sve radi, pritisnite **Obriši stare kopije**.

## Sigurnosna kopija
WRM to može raditi umjesto vas: datoteka za oporavak jednim gumbom ili kopije šifrirane i zaključane u S3 storageu. Vidi **Zaštićeni backupovi i vraćanje**. Ručno:

Čuvajte kopije obje datoteke jednu uz drugu:
- `remote_manager.db` (sve: veze, korisnici, postavke, povijest),
- `remote_manager.db.key` za interaktivni rad ili korisnički servis, odnosno `<data dir>/keys/wrm.key` za sistemski servis (ključ koji dešifrira spremljene lozinke i ključeve). **Bez njega su spremljene tajne izgubljene.** Na Windowsu `ENCRYPTION_KEY_DPAPI=1` štiti generiranu datoteku ključa strojno-vezanim DPAPI-jem.
- Uz spremište ključeva: `encryption.key.wrapped` umjesto otvorenog ključa; koristan je samo uz to spremište (vidi *Spremište ključeva i ključ za šifriranje*). Nakon rotacije ključa napravite novi backup: stariji treba svoj stari ključ.
Kopirajte ih dok je WRM zaustavljen ili koristite SQLite sigurnosnu kopiju po izboru. Prethodna verzija i dalje se pokreće na novijoj bazi.

## Pokretanje
- **Kao servis:** `wrm -install-service` (systemd, launchd, rc.d ili Windows servis). Sistemski servis drži podatke u privatnoj mapi (`%ProgramData%\WRM` na Windowsu, `/var/lib/wrm` na Linuxu/BSDu, `/Library/Application Support/WRM` na macOS-u; `-data-dir DIR` je mijenja). Ponovno pokretanje `-install-service` kopira bazu kroz `VACUUM INTO`, premješta ključ u `keys/wrm.key` i `ENCRYPTION_KEY_FILE`, upisuje novu datoteku okruženja u novu mapu i ostavlja `MOVED-TO-<dir>.txt` u staroj mapi; prethodno zaustavite WRM. Ponovna instalacija zadržava postavke, ključ i bazu servisa: vrijedi ono što postavite u terminalu, a ranija datoteka ostaje kao `wrm.env.old` (`-service-new-settings` kreće s novim postavkama). Windows mapu štiti zaštićenim DACL-om (SYSTEM i Administratori), Unix koristi `0700`/`0600` vlasnika servisnog računa. Nesigurne ovlasti prikazuju se na stranici sigurnosnog stanja; Business i Enterprise odbijaju pokretanje dok se ne poprave.
- **Docker:** `docker compose up -d` s datotekom iz repozitorija (uključuje guacd).
- **Reverse proxy:** propustite WebSockete; postavite `WRM_TRUSTED_PROXIES` na adresu proxyja (npr. `127.0.0.1`) da WRM vidi stvarnu adresu klijenta i HTTPS; postavite `ai_mcp_public_url` kad se vanjska adresa razlikuje.
README na GitHubu ima svaku opciju (`PORT`, `DB_PATH`, TLS, varijable okruženja).

## Dijagnostika s wrm doctor
Pokrenite `wrm doctor` (ili `wrm -doctor`; dodajte `-doctor-json` za skripte) uz instalaciju ili servis. Radi samo za čitanje i siguran je dok WRM radi: provjerava direktorij podataka, SQLite datoteku i quick_check, izvor i dozvole ključa za šifriranje, `/healthz` web poslužitelja, HTTPS postavke i dostupnost guacd-a te za svaki problem daje jedan savjet. Nikad ne ispisuje vrijednosti ključa ni lozinki. Izlazni kod 1 znači barem jednu neuspjelu provjeru.

Administratori mogu iste provjere pokrenuti unutar WRM-a: **Admin panel → Dijagnostika** prikazuje verziju, mapu podataka, database quick_check, ključ za šifriranje, web poslužitelj, HTTPS i guacd sa statusom, detaljima i **Rješenjem** za svako upozorenje ili grešku, plus podatke o radu (vrijeme rada, veličina baze, verzija Go-a, gorutine). **Pokreni provjere ponovno** ih osvježava; **Kopiraj JSON** kopira izvještaj (nikad tajne). `/healthz` također javlja spremnost: `{"status":"ok","ready":true,"checks":{"database":"ok","encryption_key":"ok","data_dir":"ok"}}`; ključ koji nedostaje ili mapa podataka čine da odgovori 503 s `"ready":false`.
