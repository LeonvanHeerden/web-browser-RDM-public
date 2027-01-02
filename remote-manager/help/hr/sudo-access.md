---
id: sudo-access
title: Sudo pristup na poslužiteljima
section: Pristup
order: 54
summary: Dajte računu pravo koristiti spremljene sudo podatke na svojim vezama te po vezi odaberite koji sustavi smiju koristiti sudo i koja se lozinka koristi.
keywords: sudo, root, privilegirane operacije, superuser, lozinka, vjerodajnica, terminalski upit, chmod, dopuštenja datoteka, ponovno pokretanje servisa, instalacija, monitoring provjera, porodica OS
ui: #m-sudo-box, #m-sudo-on, #m-sudo-mode, #m-sudo-pass, #m-sudo-facs, #m-sudo-os, #nu-sudo
---
Neki poslovi na poslužitelju zahtijevaju root: promjena dopuštenja datoteka, ponovno pokretanje servisa, instalacija softvera. **Sudo pristup** omogućuje WRM-u da te poslove obavi na vezama koje posjedujete — sa spremljenom sudo lozinkom umjesto da je upisujete svaki put.

## Tko to smije koristiti
Sudo pristup je pravo po računu. **Administrator** ga uvijek ima; za sve ostale ga uključuje administrator u **Korisnicima** (radnja 🔑 *Sudo pristup*, ili polje *Sudo pristup* pri stvaranju i uređivanju računa). Bez prava sudo polje se nikad ne pojavi na vezi, a poslužitelj odbija svaki sudo zahtjev — i onaj poslan izravno, bez prethodnog zahtjeva. Pravo ne određuje *na kojem* će se poslužitelju koristiti: to se odlučuje po svakoj vezi.

## Sudo polje na vezi
Otvorite **SSH** vezu koju posjedujete i proširite **Sudo pristup**. Polje je skriveno za privremene vezi, za dijeljenja koja dopuštaju samo pregled i dok sudo pravo nemate.

- **Uključi sudo na ovoj vezi** uključuje postavke za vezu.
- **Sudo lozinka** bira odakle sudo lozinka dolazi:
  - **Trenutna lozinka** — lozinka za prijavu na vezu (veza s prijavom lozinkom). WRM je ne sprema drugi put.
  - **Postavi specifičnu lozinku** — posebna sudo lozinka, spremljena šifrirano na WRM poslužitelju i nikad se ne šalje u preglednik. Ostavite polje praznim da se spremljena zadrži.
  - **Bez lozinke (sudo -n)** — sudo na poslužitelju ne traži lozinku (na primjer `NOPASSWD` pravilo); WRM pokreće privilegiranu naredbu kakva jest.
- **Sustavi koji smiju koristiti sudo** određuju što se na vezi smije koristiti sudo:
  - **Nalozi AI asistenta** — naredba koju je AI napisao, a sama poziva `sudo`;
  - **Terminal (savjet za root)** — terminal prikaže savjet kad naredba kaže da treba root (vidi dolje);
  - **Sigurnosne provjere** — postavljanje pomoćnika za WRM certifikatni autoritet (CA);
  - **Instalacije softvera** — stvaranje i uključivanje systemd jedinica pri instalaciji Git workspacea;
  - **Sistemske promjene** — ponovno pokretanje servisa nakon Git deploya;
  - **Monitoring provjere** — monitoring provjere koje čitaju privilegirano stanje.
  Upravitelj datoteka koristi spremljene podatke za privilegirane operacije nad datotekama (poput `chmod` na datoteku koju ne posjedujete) dok je sudo uključen, ako pravo imate.
- **Porodica operativnog sustava** govori WRM-u koje poruke o potrebi za rootom očekivati u terminalu. Uz **Auto (detekcija)** WRM pri spajanju terminala čita vrstu sustava s poslužitelja (`uname -s`, bez `sudo`). Možete odabrati i Linux, macOS, FreeBSD ili Windows. Uz **Windows** sudo se nikad ne koristi.

## Što se događa u terminalu
WRM nikad ne upisuje spremljenu lozinku u terminal. Program na poslužitelju ne može to natjerati, jer terminal ne odgovara ni na jedan upit za lozinku. Kad naredba kaže da treba root (na primjer *you cannot perform this operation unless you are root* ili *sudo: nužna je lozinka*, na jeziku poslužitelja), WRM jednom po sesiji prikaže savjet. Za naredbu kao root u terminalu upišite `sudo` sami i odgovorite na upit vlastitom lozinkom.

Spremljenu lozinku koriste samo WRM-ovi tokovi (AI naredbe, dopuštenja u upravitelju datoteka, skripte i ostale mogućnosti iznad). Šalje se samo `sudo`-u i to samo kad ga on traži. Skripta je nikad ne dobije.

## Sigurnost
- Specifična lozinka šifrirana je na poslužitelju (isto spremište kao i sve ostale tajne) i nikad se ne vraća u preglednik; sučelje zna samo je li spremljena.
- Svaka promjena piše audit zapis; svaka uporaba (AI, postavljanje CA-a, stvaranje jedinice, ponovno pokretanje servisa, monitoring provjera) također se auditira, bez lozinke u detaljima.
- Ako je uključena *Potvrda opasnih radnji (step-up)*, promjena postavki najprije traži vašu lozinku, kao i druge osjetljive promjene.
- Poslužitelj provjerava pravo ponovno na svaki zahtjev: spremljena postavka koristi se samo za račun koji ima sudo pristup i posjeduje vezu.
- **Izvoz i uvoz:** sudo postavke putuju s vezom. Specifična lozinka ide samo u izvoz koji nosi tajne i čija veza tada nije zaključana; uvoz vraća postavke samo računu koji ima sudo pristup, a nevaljane postavke se preskaču.