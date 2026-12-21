---
id: addon-trust
title: Zdravlje, pouzdanost i dozvole dodataka
section: Personalise
order: 121
summary: Vidi odakle je dodatak instaliran, što njegove mogućnosti znače običnim jezikom, što smije raditi i jesu li njegove pozadinske provjere zdrave.
keywords: dodaci, zdravlje, pouzdanost, dozvole, mogucnosti, izvor, lokalno, zajednica, poslovi, greska, ažuriranje
ui: st-addons
---
## Zdravlje i pouzdanost dodataka
**Settings → Addons** prikazuje sažetak **Zdravlje i pouzdanost dodataka** iznad instaliranih dodataka za administratore:

- **Brojevi i problemi:** koliko je dodataka OK, isključeno, čeka odobrenje, u upozorenju ili u grešci. Dodaci koji trebaju pažnju navedeni su s kratkim razlogom: zadnja greška pozadinske provjere, broj pauziranih provjera ili ažuriranje koje traži više dozvola.
- **Kartica dodatka:** izvor instalacije (**Lokalna ponuda programa**, **Zajednica** ili **Uvezeni arhiv**), oznaka stanja (OK, Isključeno, Čeka odobrenje, Upozorenje, Greška), mogućnosti s objašnjenjem u tooltipu, popis **Dozvole** riječima i rezultat pozadinskih provjera (koliko prolazi, zadnje pokretanje i zadnja greška kad dodatak deklarira poslove).
- **Odakle podaci:** postojeći popis dodataka i vlastita točka dodatka `instances/{id}/jobs`, samo za čitanje i samo za administratore. Ne dodaje se nova točka ni dozvola i ne prikazuje se nijedna tajna.

## Što ostaje isto
Instalacija, uključivanje, isključivanje i uklanjanje dodataka zadržavaju postojeću potvrdu i popis dozvola; ažuriranje koje traži više dozvola i dalje ostaje isključeno dok ga ne odobri osoba koja smije uključiti dodatak. Zdravlje je samo pregled za čitanje: nikad ne pokreće, pauzira ni nastavlja provjeru ili posao. Za puni pregled razlika dozvola i povijest poslova otvori panel dodatka ili **Admin → Addons** kao i prije.
