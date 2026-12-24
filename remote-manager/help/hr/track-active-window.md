---
id: track-active-window
title: Praćenje aktivnog prozora
section: Personalise
order: 127
summary: Istakne vezu prozora u kojem radite; isticanje prati prozor na koji se prebacite.
keywords: aktivni prozor, praćenje, istaknite, fokus, popis veza, bočna traka, prebacite, prozori, kartice, rad, trenutna, aktivna veza
ui: #tree-wrap, #setting-track-active, #st-general
open: settings:st-general
---

**Postavke → Općenito → Prati aktivni prozor** (zadano: **Ne**) u WRM-u označava vezu na kojoj radite. Postavka bira način praćenja:

- **Ne** — bez praćenja; popis veza ostaje kakav jest.
- **Da** — veza prozora koji ste fokusirali dobiva istaknuti rub boje naglaska na svojem mjestu u popisu veza u bočnoj traci, a isticanje prelazi kad prebacite prozore ili kartice. Sažete mape ostaju zatvorene i stablo se ne pomiče.
- **Potpuno** — kao *Da*, ali kad je isticana veza u sažetoj mapi, WRM otvara mape da je pokaže i pomiče stablo do zapisa ako je izvan ekrana.
- **Samo Nedavno** — isticanje označava samo kopiju veze u odjeljku 🕘 Nedavno; stablo se ne pomiče.

- Radi za svaki prozor koji pripada vezi: SSH terminale, upravitelj datotekama, udaljenu radnu površinu, telnet i serijske konzole.
- Slijedi vas između prozora i kartica; kad se fokusirani prozor zatvori ili minimizira i nijedan drugi prozor ne preuzme fokus, isticanje se ukloni.
- Zeleno točkasto stanje veze (živo) zadržava svoje značenje: ta veza ima otvorenu sesiju. Istaknuti je odvojen od njega — pokazuje prozor u kojem *trenutno radite*.
- Postavka je samo vaša i ostaje u ovom pregledniku, kao i ostale postavke sučelja; ništa na serveru se ne mijenja.