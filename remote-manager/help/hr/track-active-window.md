---
id: track-active-window
title: Praćenje aktivnog prozora
section: Personalise
order: 127
summary: Istakne vezu prozora u kojem radiš; istaknuti slijedi kad prebaciš prozore.
keywords: aktivni prozor, praćenje, istakni, fokus, popis veza, bočna traka, prebaci, prozori, kartice, rad, trenutna, aktivna veza
ui: #tree-wrap, #setting-track-active, #st-general
open: settings:st-general
---

**Postavke → Općenito → Prati aktivni prozor** (premda: **Ne**) u WRM-u označava vezu na kojoj radiš. Postavka bira način praćenja:

- **Ne** — bez praćenja; popis veza ostaje kakav jest.
- **Da** — veza prozora koji si fokusirao dobiva istaknuti rub boje naglaska na svojem mjestu u popisu veza u bočnoj traci, a isticanje prelazi kad prebaciš prozore ili kartice. Sažete mape ostaju zatvorene i stablo se ne skrola.
- **Potpuno** — kao *Da*, ali kad je isticana veza u sažetoj mapi, WRM otvara mape da je pokaže i skrola stablo do zapisa ako je izvan ekrana.
- **Samo Nedavno** — isticanje označava samo kopiju veze u odjeljku 🕘 Nedavno; stablo se ne skrola.

- Radi za svaki prozor koji pripada vezi: SSH terminale, upravitelj datotekama, udaljenu radnu površinu, telnet i serijske konzole.
- Slijedi te između prozora i kartica; kad se fokusirani prozor zatvori ili minimizira i nijedan drugi prozor ne preuzme fokus, isticanje se ukloni.
- Zeleno točkasto stanje veze (živo) zadržava svoje značenje: ta veza ima otvorenu sesiju. Istaknuti je odvojen od njega — pokazuje prozor u kojem *trenutno radiš*.
- Postavka je samo tvoja i ostaje u ovom pregledniku, kao i ostale postavke sučelja; ništa na serveru se ne mijenja.