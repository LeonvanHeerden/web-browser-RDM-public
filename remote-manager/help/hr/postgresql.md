---
id: postgresql
title: WRM na bazi PostgreSQL
section: Administracija
order: 174
summary: Kako podatke WRM-a držati u bazi PostgreSQL umjesto u SQLite datoteci, premjestiti postojeću instalaciju onamo i natrag te što se mijenja kod backupa.
keywords: postgresql, postgres, baza, baza podataka, sqlite, upravljana baza, db_url, db_password_file, premještanje baze, migracija, izvoz, sslmode, verify-full, certifikat, tls, superuser, digitalocean, rds, azure database, oporavak na točku u vremenu, visoka dostupnost, managed database
ui: #modal-admin
open: admin:security
admin: true
---
WRM svoje podatke drži u jednoj SQLite datoteci. To je zadano, ne treba ništa postavljati i za većinu instalacija je pravi izbor. Ako tvoja firma već ima PostgreSQL ili želiš oporavak i replike upravljane baze, WRM može koristiti nju.

WRM time ne postaje brži. Ta baza je uvjet da više WRM poslužitelja radi zajedno, vidi *Više WRM poslužitelja*. Spremljene lozinke su u oba slučaja šifrirane WRM-ovim ključem, a taj ključ nikad nije u bazi.

## Prije početka
- PostgreSQL **14 ili noviji**, u istoj regiji kao WRM i dostupan samo s WRM poslužitelja (privatna mreža, vatrozid).
- Vlastiti račun za WRM koji posjeduje jednu praznu bazu i **nije** superuser.
- Backup WRM-a, vidi *Zaštićeni backupovi i vraćanje*.

## Premještanje postojeće instalacije
1. Ažuriraj WRM i pokreni ga jednom.
2. **Zaustavi WRM.**
3. Pokreni `wrm -migrate-to-postgres` s okruženjem servisa i još dvije varijable:
   - `DB_URL=postgres://wrm@db.example.com:5432/wrm`
   - `DB_PASSWORD_FILE=` datoteka s lozinkom.
4. WRM sve kopira u jednom koraku, uspoređuje svaku tablicu i audit pa ispiše što je napravio. Ako se nešto razlikuje, ništa se ne kopira. Stara datoteka se ne mijenja.
5. Upiši obje varijable u datoteku okruženja servisa, **`DB_PATH` ostavi kakav jest** i pokreni WRM.
6. Otvori **Administracija → Sigurnost** i pogledaj *Veza prema bazi PostgreSQL* i *Prava WRM-ova računa u bazi*.
7. Kad novoj bazi vjeruješ, obriši staru datoteku. U njoj su iste tajne.

Novoj instalaciji treba samo `DB_URL` prije prvog pokretanja.

## Veza mora biti šifrirana
WRM se spaja samo kad je certifikat baze valjan za njezino ime. Ako tvoj pružatelj koristi vlastiti CA, preuzmi njegov certifikat i dodaj ga: `…/wrm?sslrootcert=/etc/wrm/db-ca.pem`. `WRM_DB_INSECURE=1` isključuje tu provjeru; stranica Sigurnost tada pokazuje ozbiljan nalaz.

## Backupovi
Zadrži oporavak svog pružatelja **i** uključi *Zaštićene backupove*: oni prežive i nekoga tko preuzme račun kod pružatelja. WRM kopiju baze PostgreSQL zapiše u SQLite datoteku i šifrira je, pa probno vraćanje radi bez PostgreSQL-a. Za vraćanje u PostgreSQL prvo vrati datoteku, a zatim je premjesti naredbom `wrm -migrate-to-postgres -db DATOTEKA`.

`wrm -export-db DATOTEKA` takvu kopiju zapiše za tebe, na primjer za povratak na SQLite. Bazu samo čita.

## Kad nešto ne radi
- **„WRM ne može doći do svoje baze”:** nitko nije odjavljen i otvoreni terminali rade dalje. WRM sam pokušava ponovno. Razlog pokazuje `wrm doctor`.
- **„Another program uses this table”:** nova verzija treba novi stupac dok backup kao `pg_dump` čita tablicu. Pokreni WRM ponovno kad završi.
- **„too long for an index of PostgreSQL”:** poruka imenuje retke. Skrati ih ili obriši u staroj instalaciji i ponovi naredbu.
- **„connection pool in transaction mode”:** koristi izravni port baze ili pool u načinu *session*.
- **„names only a replica”:** u `DB_URL` upiši adresu primarnog poslužitelja.
- **„another WRM server uses this database”:** još radi stari WRM proces ili WRM na drugom poslužitelju. Zaustavi ga. Ako više poslužitelja treba raditi zajedno, svaki treba `WRM_NODE`, vidi *Više WRM poslužitelja*.
- **„would not be encrypted with a checked certificate”:** vidi gore.
- **„already holds data of WRM”:** baza u koju premještaš mora biti prazna.
- **Prije instalacije verzije starije od v14.56.0** vrati se na SQLite. Starija verzija ne poznaje `DB_URL` i pokrenula bi se na staroj datoteci.

Naredbe, prava računa i ograničenja su u *docs/POSTGRESQL.md* u projektu.
