---
id: file-storage
title: Spremište datoteka za snimke i addone
section: Administracija
order: 173
summary: Kako snimke sesija i datoteke addona držati šifrirane u S3 storageu umjesto na WRM poslužitelju, premjestiti ih onamo i natrag te što napraviti kad nešto ne radi.
keywords: spremište datoteka, zajedničko spremište, s3, storage, snimke, snimanje sesija, datoteke addona, pun disk, prostor na disku, šifriranje, bucket, premještanje datoteka, migracija, više poslužitelja, klaster, čvor, visoka dostupnost, oštećena datoteka, zadržavanje, file storage, recordings, shared storage
ui: #modal-admin
open: admin:filestorage
admin: true
---
**Administracija → Spremište datoteka**.

WRM snimke sesija i datoteke addona drži na disku svog poslužitelja. To je zadano i ne treba ništa postavljati. Možeš mu reći i da ih drži u S3 storageu:
- disk poslužitelja ne puni se snimkama,
- snimke preživljavaju i kad taj poslužitelj nestane (uz backup baze, vidi niže),
- više WRM poslužitelja može raditi zajedno jer svi dolaze do istih datoteka, vidi *Više WRM poslužitelja*.

## Što ide onamo
- **Snimke sesija**, terminalske i desktop.
- **Addoni**, organizacijski i osobni. Radna kopija ostaje na poslužitelju jer WRM addone pokreće s diska. Prije nego se addon koristi, WRM usporedi kopiju s onim što je instalirano i, ako se razlikuje, dohvati je ponovno.
- **Nacrti addona** AI asistenta.

Sve ostalo namjerno ostaje na poslužitelju: baza, ključ za šifriranje, TLS certifikati, Bitwarden i Medium profili, alati koje je WRM preuzeo, logovi i privremene datoteke. Pripadaju baš tom poslužitelju ili nikad ne smiju biti na istom mjestu kao podaci.

## Kako je zaštićeno
- Svaka se datoteka **šifrira prije nego napusti WRM**, svaka svojim ključem. Ključevi su u bazi, šifrirani kao i sve druge tajne. Pružatelj storagea vidi samo nasumična imena, veličine i vremena.
- Kad se datoteka vrati promijenjena, skraćena ili zamijenjena drugom, WRM je **odbije**, zapiše to u audit log i upozori administratore.
- Kad se snimka obriše ili joj istekne rok, njezin se ključ briše odmah. Od tada kopiju u spremištu ne može otvoriti nitko, a WRM je ukloni čim storage to dopusti.

**Bez baze i ključa za šifriranje te datoteke ne može otvoriti nitko, pa ni WRM.** Zato prvo postavi *Zaštićene backupove* i sačuvaj kopiju ključa. Snimka nastala nakon zadnjeg backupa ne može se otvoriti nakon vraćanja baze.

## Postavljanje
1. Napravi bucket za to ili koristi mapu u postojećem. **Nemoj** uključiti *Object Lock* i nemoj dodavati lifecycle pravilo koje briše ili arhivira objekte: WRM mora moći obrisati ono čemu je istekao rok i pročitati sve ostalo.
2. Napravi ključ koji ondje smije pisati, čitati, izlistati i brisati (`s3:PutObject`, `s3:GetObject`, `s3:ListBucket`, `s3:DeleteObject`, a ako bucket čuva verzije i `s3:DeleteObjectVersion`). Ne koristi ključ backupova koji smije samo pisati.
3. U WRM-u dodaj bucket pod **Storages** kao administrator.
4. Otvori **Administracija → Spremište datoteka**, odaberi **U S3 storageu, šifrirano**, odaberi storage i klikni **Spremi**. WRM traži da potvrdiš da si to ti, zatim zapiše malu datoteku, pročita je i obriše. Ako to ne uspije, ništa se ne mijenja.

Od tada onamo ide svaka nova snimka. Snimka se uvijek prvo zapisuje na poslužitelj, a šalje se kad sesija završi. WRM pročita poslanu kopiju, usporedi je i tek onda briše lokalnu datoteku.

## Premještanje postojećih datoteka
- **Premjesti u spremište** šalje starije snimke, a datoteke iz prijašnjeg storagea donosi u sadašnji.
- Za povratak odaberi **Na ovom poslužitelju**, spremi i klikni **Vrati na ovaj poslužitelj**. Napravi to **prije instalacije starije verzije WRM-a**: ona ne zna čitati spremište.

Dok se datoteke premještaju, možeš normalno raditi. Nakon ponovnog pokretanja WRM-a, ili kad storage neko vrijeme ne odgovara, premještanje nastavlja gdje je stalo. Datoteka se na starom mjestu briše tek kad je nova kopija provjerena.

## Kad nešto ne radi
- **Storage ne radi:** sesije, prijava i pokretanje WRM-a ne ovise o njemu. Nove snimke čekaju na poslužitelju i šalju se kasnije; stranica pokazuje koliko ih je i otkad čekaju. Dotad se ne mogu reproducirati samo snimke koje su već u spremištu. Nakon pola sata administratori dobiju obavijest.
- **Adresa je promijenjena:** netko je uredio storage nakon što je ovdje potvrđen. WRM ga ne koristi dok administrator ne potvrdi novu adresu. Ako ne znaš tko ju je promijenio, prvo to saznaj.
- **Otišao je administrator čiji je storage:** kao drugi administrator dodaj isti storage (ista adresa, bucket i prefiks), odaberi ga ovdje i spremi. WRM opet nađe svoje datoteke.
- **Oštećene datoteke:** nešto je u bucketu promijenjeno ili obrisano. Ako bucket čuva verzije, ondje vrati objekt.
- **Ključ ne smije brisati:** obrisane snimke odmah su nečitljive, ali objekti ostaju i zauzimaju prostor. Daj ključu pravo brisanja.
- **Nepoznati objekti:** nakon vraćanja starijeg backupa u bucketu mogu biti objekti koje baza ne poznaje. **Potraži ih** pokaže koliko ih je i možeš ih obrisati. Nemoj to raditi s probne kopije WRM-a.

Ista je provjera, *Spremište datoteka*, i na stranici Sigurnost. Dok se sesije snimaju, spremište koje ne radi ili kasni ozbiljan je nalaz na razinama Business i Enterprise.

## Probna kopija ili pričuvni poslužitelj
Drugi WRM pokrenut s kopijom baze slao bi i brisao datoteke u istom storageu kao i prvi. Postavi mu `WRM_FILE_STORAGE=local` u okolini: tada može reproducirati ono što je u spremištu, ali ondje ništa ne mijenja. Makni to kad drugi poslužitelj trajno preuzme posao.

## Dobro je znati
- Zamjena WRM-ova ključa za šifriranje (`wrm -rotate-encryption-key`) ne dira spremljene datoteke: ponovno se šifriraju samo njihovi ključevi u bazi. Ako misliš da netko zna same ključeve, vrati datoteke na poslužitelj pa ih opet premjesti u spremište; svaka dobije novi ključ.
- Jedna datoteka može imati najviše 5 GB. Veća snimka ostaje na poslužitelju i navedena je na stranici.
- Za slanje i provjeru treba nešto slobodnog mjesta u podatkovnoj mapi, otprilike koliko ima najveća snimka.
