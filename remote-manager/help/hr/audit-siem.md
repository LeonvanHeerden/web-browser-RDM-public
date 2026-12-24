---
id: audit-siem
title: Revizijski zapis, snimke, SIEM i lockdown
section: Administracija
order: 165
summary: Tko je što i kada napravio, snimke sesija, izmjene datoteka, izvoz u SIEM, sigurnosna upozorenja i hitni lockdown.
keywords: revizija, revizijski zapis, audit, log, povijest, tko, snimka, reprodukcija, sesija, izmjena datoteke, prijenos, siem, syslog, splunk, elastic, upozorenje, lockdown, zaustavi korisnika, prekidač, integritet, lanac hasheva, csv, recording, replay, file edit, alert, stop user, kill switch, integrity, hash chain
ui: #modal-admin, #modal-replay, #modal-siem
open: admin:audit
admin: true
---
## Revizijski zapis
**Admin → Revizijski zapis:** prijave, promjene računa i pravila, veze, dijeljenja, terminalske sesije, prijenosi i izmjene datoteka, AI radnje, pitanja AI pomoći. Filtrirajte po tekstu, događaju, korisniku i datumu; **CSV izvoz**; **Provjeri integritet** provjerava lanac hasheva (unosi se ne mogu mijenjati ni brisati prije isteka vremena čuvanja) i nedostaju li unosi na početku ili kraju. Praznina šalje upozorenje.

Dok baza ne prima unose, WRM ih drži u memoriji i sprema kasnije, istim redom i s njihovim vremenom. Odmah su i u programskom logu (retci s `AUDIT`). Upozorenje javlja ako se unosi nisu mogli spremiti.

## Sesije i snimke
**Admin → Sesije i snimke:** svaka terminalska sesija i sesija radne površine, s reprodukcijom. Korisnici vide svoje u *Postavke → Povijest sesija*. Sesija koju WRM ne može snimiti jer baza ne odgovara ne otvara se. Kad se datoteka snimke ne može zapisati (disk je pun, u mapu se ne može pisati), administratori dobiju sigurnosno upozorenje. Na razinama Business i Enterprise sesija se tada ne otvara, osim za break-glass administratora; na razini Home nastavlja se bez snimke. Kad snimanje zapne usred sesije, stiže upozorenje, a sesija traje dalje. **Admin → Izmjene datoteka** pokazuje svaku promijenjenu datoteku s diffom.

## Izvoz u SIEM i upozorenja
**Admin → Sigurnost → Izvoz u SIEM:** syslog, HTTP (Splunk HEC, Elastic i drugi) s *Testom*. Ako syslog poslužitelj traži klijentski certifikat, odredište prikazuje grešku dok ne uneseš pravi; dotad se nijedan zapis ne gubi. Zapis koji Elasticsearch trajno odbija WRM nakon pet pokušaja preskače, da ostali mogu dalje; navode ga audit log (`siem.entries_skipped`) i uzbuna, a u audit logu WRM-a ostaje. Syslog poslužitelj može prekinuti vezu na poruci koja mu je preduga (syslog-ng: `log-msg-size`, dobra je vrijednost barem 16 KB); WRM tada zapise šalje ponovno, po manje njih, pa neki mogu stići dvaput, a nedostaje samo onaj predugi.

**Sigurnosna upozorenja** obavještavaju administratore o valovima neuspjelih prijava, novim administratorima, lockdownu i slično.

## Kad nešto nije u redu
- **Zaustavi korisnika:** odjavljuje osobu svugdje, završava njezine terminale, prijenose, tunele i AI sesije, pauzira njezina dijeljenja i onemogućava račun.
- **Lockdown:** prijaviti se mogu samo break-glass administratori, AI staje, a dijeljenja se pauziraju (`wrm -lockdown on` radi i sa servera). Što napraviti nakon toga i popis svih spremljenih tajni: *Nakon incidenta*.
- **AI prekidač za isključivanje:** *Admin → AI asistent*.
