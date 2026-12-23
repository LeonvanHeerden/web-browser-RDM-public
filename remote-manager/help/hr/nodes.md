---
id: nodes
title: Više WRM poslužitelja
section: Administracija
order: 175
summary: WRM na dva ili više poslužitelja (čvorova) iza load balancera, da ljudi mogu nastaviti raditi kad jedan od njih stane, i što pokazuje kartica Čvorovi.
keywords: čvorovi, čvor, klaster, više poslužitelja, drugi poslužitelj, visoka dostupnost, ha, failover, load balancer, haproxy, nginx, sticky session, voditelj, javljanje, matični čvor, wrm_node, wrm_node_listen, wrm_node_address, redundancija, održavanje, postgresql, nodes, cluster, high availability, instalacija na čvoru, opencode, guacd
ui: #modal-admin
open: admin:nodes
admin: true
---
**Administracija → Čvorovi**.

WRM je jedan program na jednom poslužitelju i za većinu instalacija to je dovoljno. Uz bazu PostgreSQL dva ili više poslužitelja, **čvorova**, mogu raditi zajedno iza load balancera. Kad jedan od njih stane, ljudi ostaju prijavljeni i nastavljaju na drugom, obično unutar pola minute.

Ono što se izvodilo na čvoru koji je stao **završava**: terminali, radne površine, AI sesije, prijenosi i tuneli. Terminali se sami ponovno spajaju.

## Kako radi
- **Svaki korisnik ima svoj matični čvor.** Sve što radi izvodi se ondje. Preglednik smije doći na bilo koji čvor, a on zahtjev proslijedi dalje.
- **Jedan čvor je voditelj.** Obrađuje prijave i radi ono što ne pripada nikome posebno, na primjer backupove, poštu i slanje u SIEM. Kad on stane, preuzima drugi.
- **Što mora završiti, završava svugdje:** lockdown, onemogućen račun, opozvano dijeljenje.

## Što trebaš
- **PostgreSQL**, vidi *WRM na bazi PostgreSQL*. SQLite datoteka ne može se dijeliti.
- **Isti ključ za šifriranje** na svakom čvoru: spremište ključeva ili kopija iste datoteke `ENCRYPTION_KEY_FILE`.
- **Istu verziju WRM-a i iste varijable okruženja** na svakom čvoru.
- **Spremište datoteka** (S3) za snimke. Bez njega se snimka može pogledati samo dok radi čvor koji ju je napravio.
- **Load balancer** s HTTPS-om i njegovu adresu u `WRM_TRUSTED_PROXIES` na svakom čvoru.
- **Port između čvorova** do kojeg nitko drugi ne može doći. Čvorovi sami šifriraju promet između sebe.

## Uključivanje
1. Zaustavi WRM na prvom poslužitelju i u njegovu datoteku okruženja dodaj:
   - `WRM_NODE=node-1`, ime koje je za svaki čvor drugačije,
   - `WRM_NODE_LISTEN=10.0.0.11:8444`, adresu na kojoj ga drugi čvorovi nalaze,
   - `ENCRYPTION_KEY_FILE`, datoteku sa zajedničkim ključem, ako nemaš spremište ključeva.
2. Pokreni ga. Kartica **Čvorovi** pokazuje jedan čvor, voditelja.
3. Kopiraj ključ na drugi poslužitelj, ondje instaliraj istu verziju WRM-a i koristi isto okruženje, s imenom `node-2` i njegovom adresom. Pokreni ga.
4. Kroz load balancer usmjeri svoju adresu na oba. Provjera ispravnosti je `/healthz`.

Svi koraci, isprobane postavke za HAProxy i nginx i primjer za Docker Compose nalaze se u *docs/NODES.md* u projektu.

## Što kartica pokazuje
Za svaki čvor: koliko korisnika ondje ima svoj matični čvor, što se na njemu izvodi, koju verziju ima i kad se zadnji put javio. **Pregled** pokazuje otvorene terminale i radne površine sa svih čvorova i može ih završiti na bilo kojem.
- **voditelj** i **poslužuje te:** čvor koji vodi i čvor na kojem se izvodi ono što ti radiš.
- **ne odgovara:** javlja se bazi, ali ovaj čvor ne može doći do njega. Provjeri vatrozid između njih i `WRM_NODE_ADDRESS`.
- **nestao:** ubijen je, poslužitelj ne radi ili ne može doći do baze. Njegovi su korisnici na drugim čvorovima. Ako se neće vratiti, pritisni **Ukloni**.
- **nepouzdan:** zapis nije napravljen ključem za šifriranje ove instalacije. Tako izgleda stari zapis nakon promjene ključa. Ako ga ne možeš objasniti, saznaj tko može pisati u bazu.
- **Nije postavljeno kao na voditelju:** navedene varijable se razlikuju. Postavi ih jednako na svim čvorovima.

## Instalacija na jednom čvoru
OpenCode, `guacd`, Docker za Medium i program Bitwarden pripadaju jednom računalu. Njihovi gumbi djeluju na čvor koji te poslužuje, a stranica ga imenuje. Za drugi čvor:
- **OpenCode:** instaliraj ga ondje i postavi `WRM_AI_OPENCODE_PATH` u okruženju tog čvora.
- **guacd:** paket sustava ili `wrm -setup-guacd` na Windowsima i macOS-u.
- **Docker za Medium:** `sudo wrm -setup-docker` na Linuxu, Docker Desktop na Windowsima i macOS-u.
- **Bitwarden:** program `bw` u varijabli `PATH` WRM-a ili `WRM_BITWARDEN_CLI`.
- **Bilo što od toga i dodaci koje nudi program na „ovom računalu”:** pritisni gumb dok te poslužuje taj čvor, na primjer dok su ostali zaustavljeni zbog održavanja.

I neke stvari korisnika su na jednom čvoru: datoteke za **Medium** i prijava u **Bitwarden** trezor. Njihove stranice i poruke imenuju čvor.

## Ažuriranje
Čvorovi s različitim verzijama ne rade zajedno. **Zaustavi sve čvorove**, instaliraj novu verziju na svaki poslužitelj, pokreni jedan pa ostale. Ažuriranje jednim klikom ne radi dok je pokrenuto više od jednog čvora.

## Kad nešto ne radi
- **„The WRM node for this request does not answer”:** čvor je upravo stao. Drugi preuzima za manje od minute, a stranica sama pokušava ponovno.
- **Nitko se ne može prijaviti:** trenutačno nema voditelja. Ako to traje dulje od minute, pogledaj log čvorova.
- **Čvor se ne pokreće:** razlog piše u njegovu logu, na primjer drugi ključ za šifriranje, druga verzija, ime koje je već zauzeto ili WRM bez `WRM_NODE` na istoj bazi.
- **Svi čvorovi odgovaraju s 503:** baza nije dostupna. Otvoreni terminali rade dalje, a čvorovi se sami ponovno spajaju. Bazi treba vlastita replika.
