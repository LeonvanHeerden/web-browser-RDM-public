---
id: reports
title: Izvještaji za audit i incidente
section: Administracija
order: 166
summary: Tko može otvoriti koji poslužitelj, što je korisnik radio i što se događalo na odabranim poslužiteljima, za ispis ili CSV.
keywords: izvještaj, izvještaji, revizija, popis, usklađenost, incident, aktivnost, tko ima pristup, pregled pristupa, ispis, dokaz, auditor, report, reports, audit, inventory, compliance, activity, access review, csv, pdf, print, nis2, iso 27001
ui: #modal-admin
open: admin:reports
admin: true
---
**Admin → Izvještaji**, za administratore i sigurnosne auditore. Izvještaji nikad ne sadrže lozinke, ključeve ni sadržaj datoteka.

## Koji izvještaj
- **Popis pristupa:** svi računi s ulogom, stanjem, načinima prijave i timovima; tko je sada prijavljen i odakle; tko može otvoriti koji poslužitelj i preko kojeg dijeljenja ili tima; nazivi SSH ključeva, vjerodajnica i proxyja koje svatko može koristiti. Dobar je za redoviti pregled pristupa.
- **Aktivnost korisnika:** odaberite korisnika i razdoblje: vrijeme po poslužitelju, sesije, prijenosi, uređene datoteke, AI sesije i revizijski zapis.
- **Incident:** odaberite jedan ili više poslužitelja (do 200) i razdoblje: tko ih može otvoriti i sve što je o njima zabilježeno.

Odaberite izvještaj pa **Napravi izvještaj**. Bez datuma obuhvaća sve što je sačuvano. Datumi su cijeli dani po UTC-u. ▶ uz sesiju otvara njezinu snimku.

## Ispis i preuzimanje
- **Ispiši ili spremi kao PDF** otvara prozor preglednika za ispis s cijelim izvještajem.
- **CSV** uz tablicu preuzima tu tablicu. Stranica prikazuje najviše 5.000 redaka tablice, a datoteka do 100.000.

Svaki izvještaj i svako preuzimanje ostaju u revizijskom zapisu.

## Kako ga čitati
- Popis tko može otvoriti poslužitelj prikazuje **sadašnje stanje**, a ne odabrano razdoblje. Ranije promjene dijeljenja, timova i mapa potražite u *Admin → Revizijski zapis*.
- *Required* pod Odobrenje znači da osoba najprije treba odobrenje (*just-in-time pristup*).
- Redak sa **\*** vrijedi za sve koji imaju poveznicu dijeljenja.
- Stariji podaci brišu se nakon isteka vremena čuvanja: stranica piše koliko ih dana WRM čuva.
- Obrisani korisnici i poslužitelji mogu se odabrati dok je o njima nešto sačuvano.
