---
id: logs
title: Logovi
section: Rad
order: 75
summary: Pronađite svaki log na serveru, pregledajte ga i pratite, pretražite više logova odjednom i pitajte AI asistenta za logove.
keywords: log, logovi, zapisi, dnevnik, journal, journalctl, syslog, tail, prati, pretraga, grep, greška, otkrivanje, docker logs, supervisor, asistent za logove, follow, search, error, discovery, uzorci, grupiranje, upozori na ovo
ui: .lv-wrap, .logviewer
open: monitoring:logs
---
**📊 Nadzor → Logovi**, pa odaberite server.

## Otkrivanje
WRM sam pronalazi logove preko SSH računa veze (bez sudo): systemd jedinice i njihov journal, Supervisor programe, Docker kontejnere i log datoteke ispod putanja za skeniranje. Datoteke s kodom i Python virtualna okruženja se preskaču. Popis se može sortirati i filtrirati po servisu, operateru, mapi i imenu.

## Pregled i praćenje
Kliknite datoteku (ili journal jedinicu) da je otvorite na kraju; **Prati** prikazuje nove retke uživo. Filtrirajte po razini (greške, upozorenja…), *Traži u ovom logu* (`/`, pa `n`/`N`), *Skoči na vrijeme*, *Učitaj starije retke*, kopirajte ili preuzmite prikazane retke ili *Otvori u terminalu*.

## Pretraga više logova odjednom
Označite datoteke (ili nijednu za sve) i tražite: WRM ih pretražuje na serveru (tekst ili regularni izraz, velika/mala slova, cijele riječi, retci konteksta, vremenski raspon) i prikazuje pogotke po datoteci s vremenskom crtom; kliknite stupac da zumirate, kliknite pogodak da otvorite to mjesto.

## Uzorci
Kartica **🧩 Uzorci** grupira zadnje retke (1.000 do 50.000 po logu) označenih logova, ili svih prikazanih, u uzorke: brojevi, adrese, ID-ovi i vremena postaju oznake, pa je poruka ponovljena tisuću puta jedan redak s brojem, razinom, prvim i zadnjim vremenom i malom vremenskom crtom. *novo* označava uzorak koji se javlja tek odnedavno, *raste* onaj kojeg je sve više. Po uzorku: 🔎 pretražuje sve logove za njegov tekst, **🔔 Upozori na ovo** dodaje log upozorenje u monitoring za taj file i tekst (tekst prije možete urediti), 🤖 pita AI što znači. *Pitaj AI o ovome* šalje 40 najčešćih uzoraka.

## AI asistent za logove
**✦ AI** u pregledniku logova otvara chat koji samo čita: *zašto je demo-api pao sinoć?* Pretražuje sve otkrivene logove, citira retke s datotekom i vremenom i predlaže što dalje provjeriti. Nikad ništa ne mijenja.

## Postavke logova
**Postavke** u pregledniku logova: putanje za skeniranje, datoteke koje se isključuju, koliko dugo otkrivanje vrijedi te za administratore ograničenja za sve.
