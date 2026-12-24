---
id: ai-assistant
title: AI asistent na serverima
section: AI
order: 105
summary: Pitajte o serveru običnim jezikom; asistent čita kroz WRM-ove alate i pita prije svake promjene.
keywords: ai, asistent, chat, pitaj, server, terminal, samo čitanje, odobri, odobrenje, odbij, automatski, način, model, pružatelj, logovi, asistent za datoteke, opencode, sesije, transkript, prekidač, assistant, ask, read only, approve, deny, automatic, mode, provider, sessions, transcript, kill switch
ui: .ai-panel, #btn-ai, .ai-head
open: ai_setup
---
Kliknite **AI** u naslovnoj traci SSH terminala ili upravitelja datoteka (ili **✦ AI** u gornjoj traci za zadnje korišteni server). Odaberite servis, model i način i pitajte: *zašto nginx ne radi?*, *oslobodi malo mjesta na disku*.

## Kako radi
Model nikad ne dobiva ljusku. Može samo pozivati WRM-ove alate (podaci o sustavu, čitanje datoteke, popis direktorija, logovi, journal, servisi, paketi, procesi, disk, mreža, pokretanje naredbe, pisanje i uređivanje datoteke). **Mehanizam dozvola na serveru** odlučuje o svakom pozivu:
- **Samo čitanje:** samo čita.
- **Pitaj:** svaka promjena pokazuje točnu naredbu ili diff; vi **Odobravate**, **Uređujete** ili **Odbijate**.
- **Automatski u granicama:** popis dopuštenog s ograničenjem vremena i broja radnji koje sami uključite (nove instalacije drže AI veze na samo čitanje i pitaj dok administrator ne dopusti automatski način). Brisanje koje ovisi o trenutnoj mapi (`cd /srv/app && rm -rf dist`), naredbe koje gase mrežu i naredbe koje čitaju privatne ključeve, `.env` ili druge osjetljive datoteke (i preko `find`, `grep -r` ili `sh -c`) uvijek pitaju, i uz `*`; rekurzivno brisanje mape u `/srv`, `/opt`, `/home` ili sistemske mape punom putanjom odbija se. *Datoteke koje ne smije mijenjati* vrijede i za brisanje, premještanje i promjenu prava datoteke.
- **Potpuni pristup** nikad ne nadjačava osnovnu destruktivnu klasu: brisanje diskova ili zaštićenih podataka, gašenje audita ili SSH pristupa, brisanje sigurnosnih kopija i WRM-ov vlastiti oporavak ostaju odbijeni; ponovljeni blokirani destruktivni pokušaji isključuju AI tom korisniku i upozoravaju administratore, koji ga mogu ponovno uključiti u *Admin → AI asistent*.
Pokreće se ono što ste uredili, a WRM to provjerava po istim pravilima kao i verziju asistenta. Uređivati se mogu samo naredba, PowerShell skripta ili novi sadržaj datoteke; čitanja, prijenosi i pozivi addona odobravaju se kako su prikazani.
Naredba koju WRM ne može pouzdano pročitati (npr. navodnici `$'…'`, proširenje vitičastim zagradama kao `file{a,b}` ili ulaz preusmjeren iz osjetljive datoteke) nikad se ne smatra samo čitanjem i uvijek pita. Isto vrijedi za opciju koju WRM ne poznaje za tu naredbu i za rekurzivno pretraživanje (`grep -r`) mape u kojoj mogu biti ključevi ili lozinke; `/var/log` ili `--include='*.log'` je u redu. Upiti kao `dig` i `ping` pitaju kad je naveden DNS poslužitelj izvan vaše mreže ili neobično dugo ime, jer ime može iznijeti podatke. Naredbe koje se izvrše bez pitanja rade u `/bin/sh`; odobrena naredba radi u prijavnoj ljusci računa, točno kako je prikazana. Na poslužitelju bez `/bin/sh` (Windows preko SSH-a, neki mrežni uređaji) svaka naredba pita.
Destruktivne naredbe se odbijaju osim ako ih administrator ne dopusti, a tajne u ispisu se maskiraju. Destruktivne naredbe i promjene addona uvijek se odobravaju u samom WRM-u, uz dodatnu potvrdu kad je administrator propisuje.

## Način s planom
Označite **Prvo plan** u postavkama asistenta (uključeno po defaultu) da asistent predloži plan prije nego što upotrijebi bilo koji alat: sažetak i numerirane korake s ciljem i očekivanim učinkom, svaki označen kao `čitanje`, `promjena`, `razorno` ili `neprozirno`. Kartica plana čeka u chatu dok ne odaberete **Odobri plan**, **Odbij** ili **Uredi plan** (sažetak i korake). Nakon odobrenja asistent radi korak po korak kroz uobičajene alate; svaka promjena i dalje slijedi način sesije i može tražiti odobrenje, a destruktivna pravila i dodatna potvrda ostaju na snazi. Odbijen ili istekao plan ne izvršava ništa. Način s planom dostupan je u panelu asistenta (ne za AI aplikacije preko MCP-a ni OpenCode agente).

## Drugi asistenti
- **Asistent za logove** u pregledniku logova (samo čita), **asistent za datoteke** u uređivaču (predlaže diffove), **Lanci** (izrađuje nacrt lanca), **AI pomoć** (objašnjava WRM).
- **OpenCode agenti** mogu raditi na serveru u sandboxu, sa svakom radnjom kao WRM odobrenjem.

## AI aktivnost
Panel **📡 AI aktivnost** (izbornik Paneli ili kartice desnog panela) drži sve AI sesije na oku:
- **Sada** — aktivne sesije s poslužiteljem, oznakom načina, pružateljem/modelom, proteklim vremenom, tokenima/troškom, Zaustavi i Završi; povezane AI aplikacije.
- **Treba te** — sva odobrenja koja čekaju u svim sesijama, najnovija prva, kao kartice rizika: `čitanje`, `promjena`, `razorno` ili neprozirno; točna naredba ili diff u pomičnom monospace području, razlog modela, zašto WRM pita i rok. Odobri jednom, Odbij, Uredi gdje engine dopušta, Kopiraj naredbu i Transkript. Zahtjevi sačuvani za kasnije ostaju dok ne isteknu.
- **Povijest** — nedavne sesije; odaberi jednu za posljednje pozive alata, odluke i rezultate te otvori transkript.

Gumb **📡** u gornjoj traci pokazuje koliko odobrenja čeka i otvara inbox odobrenja za sve sesije (masovno Odbij je dopušteno; masovno odobravanje nije). Klase rizika su samo prikaz; mehanizam dozvola i dalje odlučuje. Panel je normalan panel: usidri ga, složi, prebaci u lebdeći prozor, sakrij ili zaključaj kao svaki drugi.

## Sesije i kontrola
**🧠 AI sesije** (izbornik Paneli) navodi vaše sesije: pretraga, otvaranje transkripta, nastavak, spremanje, izvoz. *Završi sve* ih zaustavlja. Administratori vide svaku sesiju, potrošnju i trošak u *Admin → AI asistent* i imaju **prekidač za isključivanje**.
