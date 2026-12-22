---
id: addons
title: Dodaci
section: Prilagodba
order: 120
summary: Proširite WRM dodacima (paneli, teme, kod na serveru), instalirajte s popisa zajednice ili izradite svoj s AI-jem.
keywords: interna aplikacija, app proxy, dodatak, dodaci, plugin, proširenje, instaliraj, zip, zajednica, tema, panel, wasm, izradi dodatak, razvoj, dozvole, instanca, popis servera, provjere u pozadini, polja za dodatke, obavijesti, ai alati, addon, extension, install, community, theme, develop, permissions, instance, ovo računalo, lokalna ponuda, ponuda, instalirani program
ui: #st-addons, #addons-pane
open: addons
---
Dodatak je ZIP s `addon.json`: panel (prozor), teme boja i, za dodatke organizacije, WebAssembly kod na serveru. Pri instalaciji se ništa ne pokreće, a novi dodatak se instalira **isključen**.

## Instalacija
**Postavke → Dodaci**:
- **Zajednica** navodi objavljene dodatke s razinom povjerenja; preuzimanje se provjerava prema njegovom SHA-256.
- **Učitaj ZIP** instalira vaš. Administratori instaliraju za sve ili samo za sebe; ostali instaliraju **osobne** dodatke (pravilo `addon_personal`).
- **Uključi** pokazuje **list dozvola**: što dodatak smije (mrežna ishodišta, tajne, obavijesti, kod na serveru). Ažuriranje koje traži više ponovno čeka vaše odobrenje.

## Korištenje
*Otvori panel* ga otvara kao prozor na platnu (ili ga usidrite kao panel). **Instance** čuvaju zasebne postavke, npr. jedan *Server metrics* po klasteru.

## Interne web aplikacije
Dodatak s **app.proxy** prikazuje web aplikaciju koja radi na nekom vašem serveru na `127.0.0.1` (npr. konzolu za nadzor). Administrator dodaje instancu i bira server tipkom **⚙ Server**, određuje tko je *administrator* ili *operater aplikacije* (svi ostali samo čitaju) i po želji traži novu potvrdu za promjene. Aplikacija se otvara na vlastitom portu ili imenu (administratorske postavke *Portovi aplikacija* ili *Domena aplikacija*), samo s vašom WRM prijavom, a svaka promjena je u zapisniku.

*Portovi aplikacija* prihvaćaju jedan port (npr. `84`, isto kao `84-84`) ili raspon (`84-85`) od `1` do `65535`; raspon koji sadrži port na kojem radi sam WRM odbija se. Svaka otvorena instanca aplikacije koristi jedan port. Na Linuxu servis s portovima ispod 1024 treba `AmbientCapabilities=CAP_NET_BIND_SERVICE`; ako se port ne može otvoriti, instanca pokaže koji je port i zašto (nema ovlast za portove ispod 1024 ili je port zauzet), a WRM radi dalje. Preglednici blokiraju neke niske portove (npr. `87` i `95`), pa odaberite drugi. Lokalni dodaci i dalje nikad ne pristupaju ciljnim portovima ispod 1024.

## Aplikacije instalirane na ovom računalu
Program koji je administrator instalirao na računalo s WRM-om može **ponuditi svoj dodatak** (Windows: `HKLM\SOFTWARE\WRM PRO\AddonOffers\<id>`; Linux: `/etc/wrm/addon-offers.d/<id>.json`). Administratori ga vide na vrhu **Postavke → Dodaci** i u obavijesti na vrhu: **Dodaj u WRM** prikazuje popis dozvola, instalira i uključuje dodatak te stvara zajedničku instancu *Ovo računalo*, bez SSH veze. WRM odbija ponudu čiju mapu, datoteke ili program mogu mijenjati i drugi osim administratora, koja je izvan Program Files (Linux: `/opt`, `/usr`), čija se verzija ne slaže ili na čijem je putu poveznica. Prije nego išta pošalje na `127.0.0.1:<port>` provjerava da port drži samo ponuđeni program, pokrenut kao korisnik zapisan pri prvom spajanju (vidi se u **⚙ Server**, gdje ga administrator može poništiti). Ažuriranja s istim dozvolama na razini Kućna instaliraju se sama; nakon deinstalacije programa dodatak ostaje s tipkom *Ukloni dodatak*. Pravila: *Ponude dodataka iz instaliranih programa* (pitaj, automatski, isključeno) i *Aplikacije na ovom računalu*. WRM zapisuje i svoju adresu za lokalne instalacije (Windows: `Url` pod `SOFTWARE\WRM PRO`; Linux: `/etc/wrm/url` ili `~/.config/wrm/url`); `…/#addons` otvara ovu stranicu.

## Popisi servera i provjere u pozadini
Dodatak s **servers.read** vidi vaše veze s oznakama koje navodi; nikad ne vidi lozinke ni ključeve. Vezama dodajte vrijednosti za dodatke u izborniku veze → **Polja za dodatke…** (retci `ime=vrijednost` i imenovane tajne; tajne idu samo aplikaciji dodatka na serveru). Dodatak s **jobs** traži od WRM-a da provjerava njegovu aplikaciju u pozadini, i bez otvorenog prozora: čuva 24 sata povijesti i promjena stanja, a provjeru pauzira nakon 10 neuspjeha zaredom; nastavite je u **⚙ Server**.

## Obavijesti i AI alati
Administratori usmjeravaju poruke dodatka i promjene stanja njegovih provjera u kanale obavijesti: **Obavijesti** na instanci, odaberite kanale, najnižu razinu i šalju li se promjene provjera. Poruke iz panela smiju slati samo vlasnik instance, operateri i administratori; ograničene su po korisniku i instanci, u zapisniku su i nikad ne istiskuju prave alarme iz reda. Dodatak s internom aplikacijom može AI aplikacijama preko MCP-a ponuditi i **AI alate**; AI veza treba opseg *addon_tools*. Alati koji čitaju rade odmah, a alati koji nešto mijenjaju svaki put pitaju vas i slijede pravila preglednika i potvrde aplikacije. Ažuriranja koja mijenjaju putanje aplikacije, alate, polja servera ili provjere traže novo odobrenje; kolačići aplikacije izolirani su po instanci (prefiks `a<instanca>_`).

## Izradite svoj
- **S AI-jem:** zamolite AI asistenta (ili AI aplikaciju preko MCP-a) da izradi dodatak; piše **nacrt** koji pregledate kao diff u Postavke → Dodaci i sami instalirate.
- **Ručno:** krenite od predloška (*Novi dodatak*), koristite razvojni server i `addon lint`; format je u `docs/ADDONS.md` na GitHubu.
