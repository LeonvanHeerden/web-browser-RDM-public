---
id: sudo-access
title: Sudo pristup na poslužiteljima
section: Pristup
order: 54
summary: Dajte računu pravo koristiti spremljene sudo podatke na vlastitim vezama te po vezi odaberite što smije koristiti sudo i koja se lozinka koristi.
keywords: sudo, root, privilegirane operacije, superuser, lozinka, vjerodajnica, upit, chmod, dopuštenja datoteka, ponovno pokretanje servisa, instalacija, monitoring provjera, log, porodica OS, blokirano
ui: #m-sudo-box, #m-sudo-on, #m-sudo-mode, #m-sudo-pass, #m-sudo-facs, #m-sudo-os, #nu-sudo
---
Neki poslovi na poslužitelju zahtijevaju root: promjena dopuštenja datoteka, ponovno pokretanje servisa, čitanje zaštićenog loga. Uz **Sudo pristup** WRM te poslove na vezama koje posjedujete obavlja sa spremljenom sudo lozinkom, pa je ne upisujete svaki put.

## Tko to smije koristiti
Sudo pristup je pravo po računu. **Administrator** ga uvijek ima. Za ostale račune uključuje ga administrator u **Korisnicima** (radnja 🔑 *Dodijeli sudo pristup*, ili polje *Sudo pristup* na računu). Bez prava sudo polje se ne prikazuje, a poslužitelj odbija svaki sudo zahtjev.

Administrator može isključiti i cijelu mogućnost: **Postavke → Veze → Spremljene sudo lozinke**. Tada nijedan račun ne može spremiti sudo lozinku niti je WRM može koristiti.

WRM spremljenu lozinku koristi **samo za vlasnika veze**. Za osobu koja na vezi radi kroz dijeljenje, pa i administratora, nikad.

## Sudo polje na vezi
Otvorite **SSH** vezu koju posjedujete i proširite **Sudo pristup**.

- **Uključi sudo na ovoj vezi** uključuje postavke.
- **Sudo lozinka** bira odakle lozinka dolazi:
  - **Trenutna lozinka**: lozinka za prijavu na vezu.
  - **Postavi specifičnu lozinku**: posebna sudo lozinka, šifrirana na WRM poslužitelju i nikad poslana u preglednik. Ostavite polje praznim da se spremljena zadrži.
  - **Bez lozinke (sudo -n)**: poslužitelj ne traži lozinku (`NOPASSWD` pravilo).
  - **Upit**: ništa se ne sprema. Upravitelj datoteka pita kad mu lozinka zatreba i otkazuje zahtjev nakon 60 sekundi bez odgovora.
- **Sustavi koji smiju koristiti sudo** određuju što ga smije koristiti:
  - **Nalozi AI asistenta**: naredba koju je napisao AI, koja poziva `sudo` i koju je netko odobrio;
  - **Terminal**: terminal prikaže savjet kad naredbi treba root;
  - **Sigurnosne provjere**: postavljanje WRM SSH certifikatnog autoriteta;
  - **Instalacije softvera**: servisne jedinice pri instalaciji Git workspacea;
  - **Sistemske promjene**: ponovno pokretanje servisa nakon Git deploya;
  - **Monitoring provjere**: čitanje zaštićenih datoteka u monitoringu, logovima i lancima ovisnosti.

  Upravitelju datoteka ne treba nijedan od njih. Spremljenu lozinku može koristiti dok je sudo uključen.
- **Porodica operativnog sustava** govori WRM-u koje poruke o potrebi za rootom očekivati u terminalu. Uz **Auto** WRM pri spajanju terminala čita vrstu sustava (`uname -s`, bez `sudo`). Uz **Windows** sudo se nikad ne koristi.

## Što se pokreće kao root
- **AI naredbe:** samo dio naredbe iza `sudo`. Ostatak se izvodi kao vaš korisnik za prijavu. To piše na kartici za odobrenje prije nego što odobrite. Naredba koja se izvodi bez vašeg odobrenja ne dobiva spremljenu lozinku.
- **Monitoring, logovi i lanci:** samo čitanje koje vaš korisnik ne može obaviti, na primjer jedna zaštićena log datoteka ili journal. Konfiguracijska datoteka u lancu ovisnosti nikad se ne čita kao root. AI pretraga logova nikad ne koristi root.
- **Git deploy, instalacije i certifikatni autoritet:** WRM-ova skripta za taj posao izvodi se kao root.
- **Upravitelj datoteka:** ta jedna `chmod` naredba.

## Što se događa u terminalu
WRM nikad ne upisuje spremljenu lozinku u terminal, pa je program na poslužitelju tim putem ne može dobiti. Kad naredba kaže da treba root (na primjer *you must be root* ili *sudo: nužna je lozinka*, na jeziku poslužitelja), WRM jednom po sesiji prikaže savjet. Upišite `sudo` sami i odgovorite na upit.

## Kad WRM ukloni ili prestane koristiti lozinku
- **Veza vodi na drugo mjesto.** Ako promijenite host, port, prijavu, jump host ili proxy, WRM uklanja spremljenu lozinku. Upišite je ponovno.
- **sudo odbije lozinku.** WRM stane nakon jednog pokušaja, pa pogrešna lozinka ne zaključa račun. To se vidi u sudo polju. Ispravite lozinku i spremite, ili promijenite lozinku za prijavu na vezi.
- **Just-in-time pristup** vrijedi i ovdje: gdje pravilo pokriva vezu, najprije treba odobren zahtjev.

## U upravitelju datoteka
Lozinka koju sami upišete u upravitelju datoteka radi kao i prije i ne traži sudo pristup. To je vaša lozinka.

## Ograničenja
- Ako poslužitelj ne pamti sudo prijavu (`timestamp_timeout=0`), WRM prekida AI naredbu, korak instalacije ili deploya uz poruku i ništa ne pokreće.
- U AI naredbi `sudo` unutar petlje ili grupe koja pokreće novu ljusku (na primjer petlja čiji izlaz ide u pipe) može pasti uz *a password is required*. Pozovite `sudo` kao izravnu naredbu.

## Sigurnost
- Spremljena lozinka šifrirana je na WRM poslužitelju i nikad se ne šalje u preglednik.
- Prije uporabe `sudo` je provjeri zasebno. AI naredba ili WRM skripta koja se izvodi kao root ne dobiva je. Iznimka su WRM-ove skripte za monitoring i logove: izvode se kao vaš korisnik i drže lozinku u varijabli ljuske (koja se ne izvozi), kako bi je predale `sudo`-u za svako zaštićeno čitanje.
- Audit bilježi svaku promjenu (`connection.sudo_updated`), uporabu (`connection.sudo_used`), odbijanje (`connection.sudo_blocked`) i uklanjanje (`connection.sudo_dropped`). Lozinku nikad ne bilježi.
- Uz uključenu potvrdu opasnih radnji (step-up), promjena postavki najprije traži vašu lozinku.
- **Izvoz i uvoz:** postavke putuju s vezom. Specifična lozinka ide samo u izvoz s tajnama, i ne za vezu koja je tada zaključana. Bez lozinke uvoz postavku sprema isključenu.
