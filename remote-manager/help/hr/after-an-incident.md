---
id: after-an-incident
title: Nakon incidenta
section: Administracija
order: 172
summary: Što napraviti kad je možda kompromitiran račun ili cijeli WRM poslužitelj, popis za rotaciju svih spremljenih tajni i pričuvni poslužitelj.
keywords: incident, kompromitacija, kompromitiran, hakiran, provala, ukradena lozinka, ukraden laptop, napadač, preuzimanje, zaključavanje, popis za rotaciju, rotacija, zamjena tajni, curenje, oporavak od katastrofe, pričuvni poslužitelj, drugi poslužitelj, forenzika, hitno, lockdown, rotation list, warm standby, failover, runbook, breach
ui: #modal-admin
open: admin:security
admin: true
---
Ostani miran i idi redom. Cijeli vodič, s naredbama i pravilima, je docs/DISASTER-RECOVERY.md na GitHubu. Ispiši ga ili spremi izvan WRM-a **sada**, jer će ti trebati kad WRM ne radi.

## Dokle je došlo?
- **Jedan račun** (ukradena lozinka, laptop ili sesija): **Administracija → Korisnici → ⋯ → Zaustavi korisnika**. To završava sve što račun ima otvoreno, pauzira njegova dijeljenja (i poveznice za goste) i onemogućuje ga. Ako WRM javi da baza to nije spremila, zaustavi korisnika ponovno: odspojen je, ali se još može prijaviti. Zatim zamijeni lozinke i ključeve koje je taj račun mogao koristiti. Prije nego što ga ponovno omogućite, upotrijebite **Resetiraj dvofaktorsku**: ona uklanja i passkeyeve koje je možda dodao netko drugi. To je sve.
- **Sam WRM poslužitelj** (netko je na njemu bio administrator ili root, ili to ne možeš isključiti): smatraj da je **svaka tajna u WRM-u poznata** i prođi sve korake niže. To što su tajne u bazi šifrirane ne pomaže, jer je poslužitelj imao i ključ.

## 1. Zaustavi širenje
1. **Administracija → Sigurnost → Zaključaj WRM**, ili na poslužitelju `wrm -lockdown on -lockdown-reason "incident"`. Ostati mogu samo break-glass administratori. Onoga tko upravlja poslužiteljem to ne zaustavlja.
2. Blokiraj adresu WRM poslužitelja na vatrozidima, prije svega prema poslužiteljima kojima upravlja.
3. Napravi snimku stroja kao dokaz, pa zaustavi WRM. Stroj ne čisti i više ga ne koristi.
4. S drugog računala oduzmi mu pristup: prijavu u **spremište ključeva**, ključ pohrane za **backupove** i client secret kod **identity providera**. Ako koristiš **SSH CA**, makni njegov javni ključ s poslužitelja: tko ima CA ključ, može se prijaviti na sve njih.

## 2. Složi čist poslužitelj
1. Saznaj kad je počelo. Vjeruj kopiji audit loga u **SIEM-u** i logu spremišta ključeva, ne logu na starom poslužitelju.
2. Instaliraj WRM na svjež stroj, zaustavi ga i vrati najnoviji backup od **prije** tog trenutka (vidi *Zaštićeni backupovi i vraćanje*). Datum u putanji ne dokazuje ništa, jer je napadač mogao zapisati backup pod bilo kojim datumom: gledaj vrijeme kad je objekt zapisao **storage**, uzmi najstariju verziju putanje i usporedi `manifest_sha256` sa zapisom `backup.run` u SIEM-u.
3. Prije prvog pokretanja, ovim redom (za servis dodaj `-env-file /var/lib/wrm/wrm.env`):
```
wrm -lockdown on -lockdown-reason "rebuilt after an incident"
wrm -reset-password ADMIN -reset-2fa
wrm -rotate-encryption-key
wrm -rotation-list -format csv > rotation-list.csv
```
`ADMIN` je break-glass administrator. Bez njega zaključavanje drži vani i tebe; tada ga nemoj uključiti, nego poslužitelju dopusti pristup samo s tvoje adrese.
4. Pokreni WRM, prijavi se i provjeri **Administracija → Sigurnost**, korisnike i administratore.

## 3. Zamijeni svaku tajnu
**Popis za rotaciju** navodi svaku tajnu koju WRM čuva: što je, čija je, gdje vrijedi, koje je veze koriste i kako je zamijeniti. **Same vrijednosti nikad ne sadrži.** Nalazi se u **Administracija → Sigurnost → Zaključavanje** (CSV ili JSON), a na poslužitelju je to `wrm -rotation-list`, i dok je WRM zaustavljen. Čuvaj ga kao povjerljiv, jer je to karta tvojih sustava.

- Idi od vrha prema dnu: prve su tajne koje najdalje sežu.
- Tajnu promijeni **tamo gdje vrijedi** (poslužitelj, pružatelj usluge), pa onda u WRM-u. Promjena samo u WRM-u ne zaustavlja nikoga.
- `auto_rotate` = `true`: WRM može sam promijeniti lozinku na poslužiteljima (**Vjerodajnice → Rotiraj…**).
- SSH ključ je zamijenjen tek kad starog javnog ključa više nema ni u jednom `authorized_keys`.
- `other` broji šifrirane vrijednosti za koje popis nema ime.
- Na popisu nisu: tajne u bilješkama, snippetima, snimkama i na samim poslužiteljima, te one koje su ranije obrisane iz WRM-a.

Provjeri i poslužitelje: prijave s adrese WRM-a kojih nema u njegovu audit logu, nove račune, nove ključeve i zakazane zadatke.

## 4. Ponovno otvori
1. Daj backupovima novi ključ pohrane, napravi backup i isprobaj vraćanje.
2. **Administracija → Sigurnost → Završi zaključavanje.** Svi se ponovno prijavljuju i ponovno povezuju AI aplikacije.
3. **Provjeri integritet** starog audit loga nalazi promjene napravljene bez ključa za šifriranje. Tko je imao punu kontrolu nad poslužiteljem, imao je i taj ključ, pa usporedi sa SIEM-om i sa zadnjim hashem u zaključanim backupovima.

## Pričuvni poslužitelj
Drugi poslužitelj, na kojem je WRM instaliran ali **zaustavljen**, skraćuje prekid na minute: na njemu vrati najnoviji backup, pokreni WRM i preusmjeri DNS ime.
- **Nikad ne smiju raditi oba istovremeno.** Prvi ugasi prije nego pokreneš drugi.
- Backup ne sadrži datoteku okoline, TLS certifikat, snimke i datoteke addona. Kopiraj ih unaprijed ili snimke i addone drži u *Spremištu datoteka*, koje tada koristi i pričuvni poslužitelj. Dok ga samo isprobavaš, pokreni ga s `WRM_FILE_STORAGE=local`.
- Gubiš promjene od zadnjeg backupa, najviše jedan interval.
- Pričuvni ažuriraj prvi: starija verzija ne može vratiti noviji backup.
- Jednom isprobaj prebacivanje i zapiši koliko je trajalo.
