---
id: getting-started
title: Prvi koraci
section: Osnove
order: 10
summary: Što je WRM PRO, kako je zaslon složen i prvih pet minuta.
keywords: start, početak, prvi koraci, pregled, raspored, gornja traka, bočna traka, uvod, first steps, overview, layout, tour
ui: #top-bar, #center
open: help:getting-started
---
WRM PRO je jedan program s web sučeljem. Radi na PC-u, serveru ili Raspberry Piju; otvorite ga u pregledniku i odatle upravljate serverima: SSH terminali, datoteke, udaljene radne površine, tuneli, nadzor, logovi, Git deployevi, spremišta i AI.

## Zaslon
- **Lijevo: Veze.** Vaši serveri u mapama, sa svjetlom koje uživo pokazuje radi li server. Pretraga, ⚡ Brzo spajanje i **+ Veza** su na vrhu.
- **Sredina: platno.** Svaka otvorena veza je prozor (terminal, upravitelj datoteka, radna površina) s karticom. Prozori se mogu slagati uz rubove, maksimizirati i spremiti kao sesija.
- **Desno: paneli.** Sesije, Međuspremnik, Snippeti i AI sesije. Panele možete premještati, slagati i usidriti bilo gdje (vidi *Prozori, paneli i Workboard*).
- **Gornja traka:** ✦ AI, **?** Pomoć, Tuneli, Alati, Nadzor, Git, Spremišta, Lanci, Dijeljenja, Ključevi, Postavke, Paneli, Workboard, Zaključaj i Odjava. Kad je traka uska, ostalo je pod **⋯**.

## Prvih pet minuta
1. Dodajte server: **+ Veza** u bočnoj traci (ili upišite `root@10.0.0.5` u ⚡ Brzo spajanje i pritisnite Enter).
2. Dvaput kliknite vezu: otvara se SSH terminal. **📂 Datoteke** u naslovnoj traci otvara upravitelj datoteka istog servera.
3. Već imate mRemoteNG, PuTTY ili `~/.ssh/config`? Uvezite ih u **Postavke → Podaci**.
4. Uključite prijavu u dva koraka: **Postavke → Sigurnost**.
5. Želite AI? Otvorite **✦ AI → 🧭 Postavi AI**: jedna stranica ga uključuje i dodaje AI servis.

Pri prvom pokretanju čarobnjak pita gdje WRM radi: **osobno** (glavno sučelje na localhostu, neobavezni HTTPS share listener) ili **poslužitelj**, a za poslužitelj kako mu se pristupa (**any**, **allowlist** ili **pristupni proxy**). Obje postavke mijenjate u **Administracija → Sigurnosna pravila → Model pristupa**.

## Pomoć
- **?** u gornjoj traci (ili **F1**) otvara ovu pomoć. Pretražite je ili pitajte AI pomoć svojim riječima.
- **Odaberite dio zaslona:** u Pomoći pritisnite **⌖ Odaberi** i kliknite bilo koji gumb, dijalog ili prozor. Pomoć pokazuje članke o tome, a AI to može objasniti ili napraviti za vas (uvijek tek nakon što pritisnete gumb koji ponudi).
- Poruke o greškama imaju **?**: otvara Pomoć s već upisanom greškom.

## Paleta naredbi
Pritisnite **Ctrl+K** (ili **Cmd+K** na macOS) ili kliknite ikonu pretrage u gornjoj traci. Upišite dio naziva otvorenog prozora (terminal, datoteke, radna površina ili addon), panela, veze, radnje (npr. Postavke ili Tuneli) ili članka pomoći; strelicama odaberite, **Enter** otvara, **Esc** zatvara. Odabir prozora ga stavlja u prvi plan, a odabir panela ga prikazuje (i kad je skriven). Nedavne stavke ostaju u ovom pregledniku za vaš račun. Radnje zadržavaju uobičajene dozvole i potvrde.
