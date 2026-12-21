---
id: git-confidence
title: Pouzdanost isporuke
section: Operations
order: 86
summary: Pregled na jednom ekranu što radi gdje, koja su okruženja ažurna, trebaju pregled ili su zaključana, i sažetak rizika prije svake isporuke.
keywords: git, isporuka, pouzdanost, pregled, matrica, okruženje, razlika, zaključavanje, povratak, rizik
ui: #git-ws
---
## Pouzdanost isporuke
U **Jednostavnom** načinu Git radnog prostora (ujedno i zadanom kad je globalno sučelje Jednostavno), na vrhu stranice iznad kartica okruženja prikazuje se kartica **Pouzdanost isporuke**:

- **Sažetak** broji okruženja po stanju: **Ažurno**, **Dostupno ažuriranje**, **Treba pregled** (razlika ili miješane datoteke), **Nije instalirano**, **Greška**, **Nepoznato** i **Zaključano**, uz broj servisa i vrijeme zadnje provjere.
- **Što radi gdje** je matrica s jednim retkom po okruženju servisa: oznaka stanja, isporučena verzija(e), ciljna verzija i commit, vlasnik zaključavanja (`Zaključao …`) i razlika (`Poslužitelji se razlikuju`). **Prikaži** skoči na karticu tog okruženja i označi je.
- Matrica i sažeci ažuriraju se dok se svako okruženje čita s poslužitelja; **Osvježi** ponovno čita sva.

## Sažetak rizika prije isporuke ili povratka
Pregled isporuke prikazuje **Sažetak rizika** na vrhu koji prati tvoje odluke uživo: datoteke novo, izmijenjeno i uklonjeno na odabranim odredištima, datoteke koje si isključio, upozorenja ili greške, treba li upisana potvrda i uključene opcije (naredba nakon isporuke, ponovno pokretanje servisa). Provjere na poslužitelju ostaju na snazi: usporedba, upisana potvrda za zaštićena okruženja, zaključavanje, sigurnosna kopija i provjere nakon isporuke. Povratak i dalje pokazuje što je trenutno i što će se vratiti; tajne se ne prikazuju.

Kartica pouzdanosti i sažetak rizika samo čitaju postojeće krajnje točke okruženja, plana i povijesti; ne dodaju dozvole i nikad sami ne pokreću isporuku, povratak ni provjeru.
