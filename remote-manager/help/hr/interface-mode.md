---
id: interface-mode
title: Jednostavan i napredan način sučelja
section: Osnove
order: 48
summary: Jednostavno zadržava svakodnevni rad i skriva napredne kartice, rijetke postavke i sirove filtre revizije; Napredno prikazuje sve. Po korisniku, uz neobavezno zaključavanje od administratora.
keywords: jednostavno, napredno, sučelje, način, postavke, sakrij, kartice, revizija, filtri, zaključaj
ui: #ui-mode-row, #setting-ui-mode
---
## Jednostavan i napredan način sučelja
WRM ima dva načina sučelja za iste funkcionalnosti:

- **Jednostavno**: zadržava svakodnevni rad — terminale, datoteke, isporuku, logove, nadzor, Početnu i Aktivnost — i skriva napredne kartice Postavki (AI asistent, AI veze, Dodaci, Povijest sesija, Uvoz/izvoz podataka), napredne kartice Admina (Nodes, Policies, Voice, Hosts, Mail, Notifications, Transfers, File edits), sirove filtre revizije i prekidač Simple/Medium/Advanced u Git radnom prostoru (Git koristi vođene jednostavne kartice). Ako otvoriš skrivenu karticu postavki ili admina izravno iz Pomoći ili druge poveznice, WRM prebaci na prvu karticu i kaže da koristiš Napredno.
- **Napredno** (zadano dok ne odabereš): prikazuje sve kartice, postavke, filtre i prekidač načina Git radnog prostora.

## Prebacivanje
Otvori **Settings → General → Interface mode** (ili izbornik računa i paletu naredbi, *Switch to Advanced* / *Switch to Simple*). Odabir se sprema za tvog korisnika na poslužitelju (`/api/me/ui/prefs`, ključ `prefs`) i u ovom pregledniku (`localStorage` ključ `wrm_ui_mode_<user id>`) da stranica odmah krene u pravom načinu; tajne se ne spremaju. Ništa se ne briše ni isključuje u Jednostavnom načinu — skriveni ekrani su samo postupno otkriveni, a prebacivanje na Napredno odmah ih vraća.

## Zaključavanje od administratora
Administratori mogu označiti **Admin → Policies → Appearance → Lock Simple interface mode** (`ui_mode_lock`). Svi tada koriste jednostavan način, prekidač je onemogućen, a redak u Postavkama objašnjava da ga je zaključao administrator. Zaključavanje je kontrola korisničkog iskustva, ne sigurnosna granica: dozvole, odobrenja i provjere na poslužitelju jednaki su u oba načina.
