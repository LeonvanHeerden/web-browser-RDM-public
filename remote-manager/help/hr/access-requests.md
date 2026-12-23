---
id: access-requests
title: Just-in-time pristup (zahtjevi i odobrenja)
section: Pristup
order: 52
summary: Zatraži vremenski ograničen pristup zaštićenim vezama, odobri, skrati ili odbij zahtjeve, prekini pristup drugih, break-glass upotreba.
keywords: jit, just-in-time, zahtjev za pristup, odobrenje, odobritelj, grant, istek, opoziv, break-glass, zaštićena veza, pravilo, mapa, oznaka, env:prod
---
**Just-in-time pristup** (JIT) omogućuje administratoru da traži odobren, vremenski ograničen zahtjev prije nego osoba smije koristiti određene veze. JIT je **isključen standardno** (`jit_enabled=0`), pa nadogradnja ne mijenja ponašanje dok ga administrator ne uključi.

## Kako se odlučuje o pristupu
Veza je zaštićena kad je pokriva **pravilo pristupa** izravno, preko podstabla mape ili preko oznake (npr. `env:prod`). Svako pravilo odabire:
- **Odobritelje:** operatere (`operators`, zadano), administratore (`admins`) ili timove (`teams:netops,secops`).
- **Najviše i zadano trajanje** u minutama.
- **Zahtijevaj razlog** i primjenjuje li se pravilo i na vlasnika veze (**Primijeni i na vlasnika veze**).

Bez pravila koje odgovara ništa se ne mijenja: vlasnik i članovi dijeljenja zadržavaju uobičajen pristup.

**Pravilo štiti server, a ne samo jedan redak popisa.** Zahtjev treba i za:
- drugu vezu na istu adresu i port, na primjer brzo spajanje, i kad je adresa drukčije napisana, te isti server pod drugim imenom kad WRM zna njegov SSH ključ hosta;
- vezu koja ide **kroz** zaštićenu vezu (jump host, ili SOCKS tunel veze koji služi kao proxy). Pristup treba onaj tko se spaja kroz tunel, a ne vlasnik tunela;
- **tunel** koji vodi do zaštićenog servera (lokalno ili udaljeno prosljeđivanje), i kad ide preko servera bez pravila. Za zahtjev za pristup spremi taj server kao vezu;
- vezu čiji je upravljački kontroler (BMC) zaštićeni server;
- samu spremljenu lozinku ili ključ: prikaz, dupliciranje veze, rotaciju vjerodajnice koju koriste zaštićene veze, korištenje te vjerodajnice za server kojeg nema na njezinu popisu hostova i izvoz s lozinkama (WRM te lozinke izostavi i navede veze);
- provjeru u lancu koja čita konfiguracijsku datoteku na serveru, kad je dodaješ ili testiraš. Spremljeni lanci rade dalje.

Oznake i mape koje postaviš na svoje veze ne zaključavaju isti server drugima. Ono što označi administrator, ili navede u pravilu, štiti server za sve.

**Kad odgovara više pravila, vrijede sva:** najkraće trajanje, razlog čim ga traži jedno pravilo i odobritelj kojeg prihvaća svako pravilo (prikazano kao `operators + admins`). Pristup dobiven za oznaku ili mapu vrijedi samo za pravilo s tom oznakom ili mapom. Ako server pokriva i drugo pravilo, zatraži pristup i preko te veze.

**Za promjenu zaštićene veze** (adresa, oznake, mapa) i njezino brisanje također treba aktivan pristup, jer bi veza time izašla iz pravila. Ime, bilješke i prijavu možeš mijenjati slobodno. Administratori uvijek smiju mijenjati veze; revizijski zapis čuva stare i nove oznake i mapu.

## Traženje pristupa
1. Na zaštićenim vezama u stablu pojavljuje se ikona lokota.
2. Otvori vezu i odaberi **Zatraži pristup**.
3. Upiši trajanje, zašto trebaš pristup i neobavezno ticket ili broj promjene.
4. Zahtjev se pojavljuje u sandučiću odobritelja. Kad ga jedan od njih odobri, grant je aktivan odabrano vrijeme i lokot se otvara (zelena ikona ključa s vremenom isteka).
5. Grant prestaje sam istekom. Odobritelj (ili ti) može ga opozvati ranije. U oba slučaja zatvaraju se terminali, radne površine, datotečne sesije, tuneli, AI sesije i addon aplikacije otvorene pod tim grantom; nepovezane sesije ostaju otvorene. Tunel s pokretanjem *Uvijek* čeka dok ne dobiješ pristup i sam se pokreće.
6. Grant vrijedi za adresu koju je veza imala kad je pristup zatražen. Nakon promjene adrese zatraži ga ponovno.
7. Tvoji zahtjevi na čekanju su u **izborniku računa** (tvoje ime u gornjoj traci): ✕ otkazuje zahtjev. Zahtjev o kojem nitko ne odluči istječe nakon 7 dana; ako ti pristup još treba, zatraži ga ponovno.

Ako pravilo traži razlog, zahtjev bez njega se odbija. Najviše trajanje ograničavaju pravilo i administratorski maksimum na razini poslužitelja.

## Odobravanje, odbijanje i opoziv
Odobritelji vide zahtjeve koji čekaju uz brojčanu oznaku u gornjoj traci i sandučić **🔐 Odobrenja pristupa**, ili preko poveznice `/?access=<id>` (isti uzorak kao `/?approval=<id>` za AI odobrenja). Svaka kartica prikazuje podnositelja, razlog, referencu, traženi broj minuta, odobritelje pravila i nedavne zahtjeve podnositelja. Ispod zahtjeva je popis **aktivnog pristupa drugih osoba** koji smiješ prekinuti.

- **Odobri** stvara grant. Za kraće vrijeme prije toga promijeni **Minute**; napomenu podnositelj dobiva uz odluku.
- **Odbij** odbija zahtjev i obavještava podnositelja.
- **Opozovi** odmah prekida aktivan pristup i zatvara sesije otvorene pod njim. Gumb 🔐 ostaje u gornjoj traci dok postoji pristup koji smiješ opozvati.
- **Otkaži** omogućuje podnositelju povlačenje zahtjeva na čekanju.

**Nitko ne može odobriti vlastiti zahtjev**, ni kad je administrator. Odobravanje i opoziv koriste politiku step-up kad je `require_step_up` uključen (potvrda lozinkom i 2FA). Svaka promjena pravila, zahtjev, odluka, prvo korištenje, istek, opoziv i break-glass upotreba zapisuju se u revizijski zapis (`access.*`).

**Izbornik računa** prikazuje tvoj aktivan pristup s odbrojavanjem i gumbom kojim ga možeš vratiti ranije. Poveznica `/?access=<id>` otvara sandučić odobrenja; ako je o zahtjevu već odlučeno, WRM to kaže.

## Break-glass pristup
**Break-glass administrator** (`break_glass=1`) smije otvoriti zaštićenu vezu bez granta nakon što upiše razlog. Razlog je obavezan, upotreba se bilježi kao `access.break_glass`, podiže sigurnosnu uzbunu i obavještava administratore. Ako je politika isključena, administrator i dalje može otvoriti vezu na taj način, ali to se nikad ne događa tiho.

## Lockdown i pravila pristupa
Dok je WRM u **lockdownu**, novi zahtjevi za pristup i odobrenja se odbijaju. Postojeći grantovi vrijede do isteka, ali samo se break-glass administratori mogu prijaviti.

## Za administratore
Otvori **Administracija → Just-in-time pristup** za upravljanje pravilima pristupa. Vezu ili mapu odaberi po imenu (dug popis može se pretraživati) ili upiši oznaku; za oznaku pravilo možeš ograničiti na veze jednog vlasnika. Obrazac pokazuje koje veze pravilo pokriva i koje su druge zaštićene s njima jer vode do istih servera. U popisu pravila `2 + 1` pod *Obuhvaćene veze* znači dvije obuhvaćene veze i još jednu do istih servera. Grupa **Sigurnosna pravila → Just-in-time pristup (JIT)** sadrži postavke:

| Postavka | Zadano | Značenje |
|---|---|---|
| `jit_enabled` | `0` | Uključi just-in-time pristup. Isključeno ostavlja prethodno ponašanje nepromijenjeno. |
| `jit_max_minutes` | `480` | Najdulji grant koji pravilo ili zahtjev smije koristiti (15–1440). |
| `jit_default_minutes` | `60` | Predloženo trajanje novog zahtjeva (1–1440). |
| `jit_require_reason` | `1` | Zahtijevaj pisani razlog za svaki zahtjev. |

Svaka postavka može se nametnuti varijablama `WRM_JIT_ENABLED`, `WRM_JIT_MAX_MINUTES`, `WRM_JIT_DEFAULT_MINUTES` i `WRM_JIT_REQUIRE_REASON`.

Na razinama **Business** i **Enterprise** stranica sigurnosnog stanja provjerava jesu li veze s oznakom `env:prod` ili `env:production` pokrivene pravilom (**JIT pokrivenost produkcijskih veza**). Korisnici na vezi pokrivenoj pravilom vide lokot; pozadinski nadzor, provjere statusa, lanci i Git provjere nisu blokirani JIT-om.
