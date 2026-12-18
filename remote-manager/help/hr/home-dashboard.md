---
id: home-dashboard
title: Početna i kontrolna lista postavljanja
section: Osnove
order: 47
summary: Dnevni pregled: stanje poslužitelja, odobrenja na čekanju, poslovi u tijeku, sigurnosno stanje, pričvršćene veze, brze radnje i kontrolna lista postavljanja.
keywords: početna, nadzorna ploča, start, postavljanje, kontrolna lista, pregled, stanje, odobrenja, sigurnost, favoriti, pričvršćeno, brze radnje
ui: #pnl-home
---
## Početna
Panel **🏠 Početna** (prva kartica u desnom panelu, također u paleti naredbi pod Panels) daje kratak pregled bez otvaranja svakog radnog prostora:

- **Kartice:** spremljeni poslužitelji s brojem dostupnih i nedostupnih (kad su provjere stanja uključene), odobrenja na čekanju, poslovi u tijeku (AI sesije, povezane AI aplikacije i Git provjera u tijeku) i, za administratore, sigurnosno stanje s poveznicom na **Admin → Security**.
- **Pričvršćene veze:** veze koje si označio zvjezdicom u sidebaru. Klik otvara vezu na uobičajen način; dozvole i potvrde ostaju iste.
- **Brze radnje:** nova veza, brzo spajanje, nadzor, logovi, Git radni prostor (kad je dopušten na tvom računu) i Centar aktivnosti.
- **Osvježi** ponovno učitava pregled; osvježava se i svakih 30 sekundi dok je panel vidljiv.

## Kontrolna lista postavljanja
Administratori vide kontrolnu listu od šest koraka za novu instalaciju:

1. **Dodaj i testiraj poslužitelj** — otvara dijalog za novu vezu.
2. **Stavi WRM iza HTTPS-a ili reverse proxyja** — automatski označeno kad se stranica otvori preko HTTPS-a; inače označi nakon što podesiš proxy.
3. **Postavi sigurnosne kopije** — otvara pomoć za ažuriranja i sigurnosne kopije; označi nakon što imaš testiranu kopiju baze, mape podataka i ključa za šifriranje.
4. **Pozovi korisnika ili tim** — otvara **Admin → Users**; automatski označeno kad postoji više od jednog računa ili označi ručno.
5. **Postavi AI politiku** — otvara **Admin → AI**; odluči kome je AI dopušten i u kojem načinu.
6. **Poveži AI aplikaciju** — otvara **Admin → MCP**; automatski označeno dok je AI aplikacija povezana ili označi ručno.

Svaki korak objašnjava rizik u jednoj rečenici i otvara točan ekran ili pomoć. Automatske provjere čitaju postojeće podatke; ručne kvačice i odluka o skrivanju spremaju se samo u ovom pregledniku za prijavljenog korisnika (`localStorage` ključevi `wrm_onboarding_<user id>` i `wrm_onboarding_hidden_<user id>`), nikad se ne šalju na poslužitelj i ne sadrže tajne. Skrivanje liste ništa ne isključuje; **Kontrolna lista postavljanja** u panelu Početna je vraća.
