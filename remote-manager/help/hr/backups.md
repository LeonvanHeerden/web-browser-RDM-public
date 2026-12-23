---
id: backups
title: Zaštićeni backupovi i vraćanje
section: Administracija
order: 171
summary: Šifrirane kopije WRM baze koje preuzeti poslužitelj ne može ni pročitati ni obrisati, i kako ih vratiti.
keywords: datoteka za oporavak, lozinka, kopija prije nadogradnje, recovery file, backup, sigurnosna kopija, vraćanje, probno vraćanje, oporavak od katastrofe, ransomware, s3, object lock, nepromjenjivo, compliance, age, age-keygen, šifriranje, privatni ključ, zadržavanje, raspored, baza, restore, restore test, disaster recovery, immutable, retention, snapshot
ui: #modal-admin
open: admin:backups
admin: true
---
**Administracija → Backupovi**.

## Jednostavan način: datoteka za oporavak
**Spremi datoteku za oporavak…** preuzima jednu datoteku s cijelom bazom i ključem za šifriranje, zaključanu lozinkom.
1. Lozinku kopirajte u password manager. WRM je prikazuje samo jednom i ne čuva je: **bez nje datoteku ne može otvoriti nitko**.
2. Označite **Lozinka je spremljena** i pritisnite **Preuzmi datoteku**.
3. Datoteku čuvajte izvan ovog računala: na drugom računalu, USB sticku ili disku u oblaku.

Novu spremite kad dodate servere ili lozinke. Za vraćanje zaustavite WRM i pokrenite `wrm -restore DATOTEKA -data-dir DIR`; naredba traži lozinku. Datoteka se ne nudi kad je politika *Dopusti izvoz lozinki i ključeva* isključena ili je ključ u spremištu ključeva.

## Prije svake nadogradnje
WRM sam kopira bazu i ključ prije nego što nova verzija išta promijeni. Stranica pokazuje mapu, a zadnje tri kopije ostaju. Kopiju vraća `wrm -restore MAPA -data-dir DIR -force`. Te su kopije na istom računalu, pa ne zamjenjuju datoteku za oporavak. Ključa koji čuvate na drugom mjestu u njima nema.

## Zaštićeni backupovi u storageu

WRM može svakih nekoliko minuta kopirati svoju bazu u S3 storage. Kopije prežive i kad netko preuzme WRM poslužitelj:
- **šifrirane** su za ključ koji WRM nema, pa WRM može pisati backupove, ali ne može čitati stare,
- **zaključane** su kroz S3 Object Lock u načinu compliance, pa ih nitko ne može obrisati prije zadanog datuma.

Isključeno je dok to ne postavite.

## Postavljanje
1. **Napravite par ključeva na drugom računalu** (ne na WRM poslužitelju) alatom [age](https://github.com/FiloSottile/age): `age-keygen -o identity.txt`. Ispisuje javni ključ, `age1…` (kod novijih verzija alata age dugačak je oko 2.000 znakova; kopirajte ga cijelog). Datoteku `identity.txt` čuvajte offline na dva mjesta. **Bez nje se nijedan backup više ne može otvoriti.** Za drugu osobu napravite drugi par; za vraćanje je dovoljan bilo koji od ključeva.
2. **Napravite bucket** s uključenim *verzioniranjem* i *Object Lockom*. Većina pružatelja Object Lock dopušta samo pri izradi bucketa. Dodajte lifecycle pravilo koje briše stare verzije nakon isteka zaključavanja, jer WRM nikad ne briše backup.
3. **Napravite ključ storagea koji smije samo pisati** u taj bucket: `s3:PutObject`, `s3:PutObjectRetention` i `s3:GetBucketObjectLockConfiguration`, bez ičega što briše. Ako pružatelj to podržava, odbijte i svaki upis bez zaglavlja `If-None-Match`; WRM ga uvijek šalje, a tada nitko ne može na putanju starog backupa staviti drugu verziju.
4. U WRM-u kao administrator dodajte bucket pod **Storages**.
5. Otvorite **Administracija → Backupovi**, odaberite storage, zalijepite javni ključ, uključite **Zaštićeni backupovi** i pritisnite **Spremi i provjeri storage**. WRM traži potvrdu da ste to vi, provjeri bucket i pokrene prvi backup.

Gotova pravila za bucket i ključ su u docs/DISASTER-RECOVERY.md na GitHubu.

## Što znače provjere
Iste su provjere i na stranici Sigurnost:
- **Backup WRM-a:** kad je spremljena zadnja kopija. Upozorava kad je starija od dva intervala.
- **Backupovi se odavde ne mogu obrisati:** WRM pri spremanju i jednom dnevno zapiše mali probni objekt i pokuša ga obrisati. Dobar odgovor je odbijanje. *Može sakriti backupove* znači da ključ može staviti oznaku brisanja preko backupa: zaključana verzija je i dalje ondje, ali izgleda obrisano.
- **Backupovi su nepromjenjivi:** bucket ima Object Lock.
- **Stari backup ne može dobiti noviju verziju:** Object Lock čuva staru verziju, ali je novija na istoj putanji sakrije. WRM nikad ne piše dvaput na istu putanju. Provjera je zelena kad storage to odbija svakome tko ima ključ; inače je to napomena, a ne upozorenje.
- **Probno vraćanje:** zadnja uspješna proba koja je ovdje prijavljena.

Kad dva backupa zaredom ne uspiju, administratori dobiju sigurnosno upozorenje.

## Ključ za šifriranje
Spremljene lozinke i ključevi u bazi šifrirani su WRM-ovim vlastitim ključem (`remote_manager.db.key`, `keys/wrm.key` ili `ENCRYPTION_KEY`). **Uključi ključ za šifriranje** određuje tko ih može pročitati nakon vraćanja:
- **Isključeno (zadano):** backup ga ne sadrži. Kopiju ključa čuvajte na drugom mjestu; za vraćanje trebaju oba.
- **Uključeno:** sam age privatni ključ vraća sve, pa onaj tko dođe do njega može pročitati svaku spremljenu lozinku.

Uz **spremište ključeva** (vidi *Spremište ključeva i ključ za šifriranje*) backup uvijek nosi *omotani* ključ. Kad je ova opcija isključena, za vraćanje trebaju age privatni ključ **i** spremište ključeva: ako se ključ u spremištu obriše, spremljene lozinke su izgubljene, i u svakom backupu. Uključite je, ili čuvajte kopiju otvorenog ključa izvan mreže, ako je to prevelik rizik.

## Isprobajte vraćanje
Na zasebnom računalu koje ima `identity.txt` i preuzeti backup:
`wrm -restore-test BACKUP.wrmbak.age -age-identity identity.txt > report.json`

Vraća u privremenu mapu, provjerava SHA-256, SQLite datoteku i revizijski zapis, briše kopiju i piše izvještaj. Za provjeru sadržaja novijih zapisa revizije treba i ključ za šifriranje (iz backupa ili `ENCRYPTION_KEY_FILE`). Bez njega izvještaj kaže da oni **nisu provjereni**.

Proba ne dokazuje **kad** je backup napravljen: to datoteka tvrdi sama o sebi. Izvještaj sadrži `manifest_sha256`; ista vrijednost u SIEM-u stoji u zapisu `backup.run` pravog backupa.

**Napravi token za izvještaje** tom računalu omogućuje slanje izvještaja u WRM. Token se prikazuje jednom i ne služi ni za što drugo.

## Vraćanje
1. Instalirajte istu ili noviju verziju WRM-a i **zaustavite ga**.
2. Preuzmite željeni backup. Za to koristite vlastiti račun, a ne WRM-ov ključ koji smije samo pisati.
3. `wrm -restore BACKUP.wrmbak.age -age-identity identity.txt -data-dir DIR`, gdje je `DIR` mapa s podacima WRM-a. Ako ondje već postoji baza, dodajte `-force`; stara ostaje sačuvana pokraj nove.
4. Ako ključ za šifriranje nije bio u backupu, stavite svoju kopiju onamo gdje naredba kaže, s vlasnikom kojeg navede. WRM se ne pokreće bez ključa ni s tuđim ključem. Uz spremište ključeva prije 3. koraka postavite varijable `WRM_KEYSTORE…`; spremište tada otvara omotani ključ iz backupa.
5. Pokrenite WRM, prijavite se i pogledajte stranicu Sigurnost.

Naredba odbija raditi dok je WRM pokrenut i ne mijenja ništa kad neka provjera ne prođe.

## Dobro je znati
- Svaka je kopija potpuna, pa je zauzeće otprilike: veličina × kopija dnevno × dana zaključavanja. Stranica pokazuje procjenu. Najviše pomaže duži interval.
- Snimke i datoteke addona nisu u backupu, samo baza. Kad su u *Spremištu datoteka*, backup sadrži ključeve koji ih otvaraju, pa se vraćaju zajedno s bazom.
- Nakon preuzimanja poslužitelja vjerujte samo kopijama od prije toga: napadač i dalje može pisati nove, i to **sa starim datumom u putanji**, ali stare ne može dirati. Birajte prema vremenu kad je objekt zapisao **storage** (*LastModified*), uzmite **najstariju verziju** putanje i usporedite `manifest_sha256` sa SIEM-om. Svi su koraci u članku *Nakon incidenta*.
