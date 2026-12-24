---
id: monitoring
title: Nadzor i stanje servera
section: Rad
order: 70
summary: Stanje radi/ne radi uživo, prozor Nadzor (servisi, funkcionalnost, metrike) i upozorenja kad se nešto pokvari.
keywords: mapa, karta, dijagram, panel, jump host, interval, samo praćeni, nadzor, monitoring, stanje, radi, ne radi, ping, latencija, upozorenje, alarm, metrike, cpu, memorija, disk, servisi, funkcionalnost, zdravlje, zabbix, provjere, status, alert, metrics, health, checks, bez agenta, granice, događaji, povijest, skupno, log upozorenje
ui: #btn-monitoring, .mon-wrap, #mon-modal
open: monitoring
---
## Stanje uživo u bočnoj traci
WRM u pozadini provjerava svaku spremljenu vezu: 🟢 radi (zadržite miš za latenciju i SSH verziju), 🟡 sporo, 🔴 ne radi (zadržite miš za razlog: odbijeno, istek vremena, nepoznat host). Mapa pokazuje koliko ih ne radi; crvena traka pokazuje samo servere koji ne rade. Obavijesti na radnoj površini uključite u **Postavke → Općenito**.

## Prozor Nadzor
**📊 Nadzor** u gornjoj traci:
- **Poslužitelji:** jedna kartica po SSH poslužitelju sa stanjem (*Ispravno*, *Upozorenje*, *Neispravno*, *Nepotvrđeno*, *Ne prati se*) i **razlogom**: *Disk /var 91 % pun (granica 85 %)*, *Provjera ne prolazi: nginx*, *Log upozorenje: …*. Brojači na vrhu filtriraju kartice. Svaka kartica pokazuje CPU i memoriju zadnjih 30 očitanja, opterećenje, swap, najpunije diskove, provjere i najzaposlenije procese. *Provjeri sada* čita odmah.
- **Pronađite svoje poslužitelje:** odaberite **mapu** (računaju se i podmape), označite **Samo praćeni** ili odaberite poslužitelj s popisa, koji je složen po mapama. *✏️ Uredi vezu* otvara dijalog veze.
- **Karta:** mape i veze kao stablo. Veza iza jump hosta ili proxyja nacrtana je desno od njega. Karta ništa ne mijenja.
- **▣ Prikaži kao panel:** praćeni poslužitelji ostaju vidljivi uz vaše terminale. Klik na poslužitelj otvara njegovu karticu.
- **U dijalogu veze:** odjeljak **📊 Monitoring** uključuje praćenje te veze i određuje koliko je često WRM čita, od 30 sekundi do jednom dnevno. Isključeno je dok ga ne uključite. Upozorenja za CPU i opterećenje po zadanom traže dva očitanja zaredom, pa uz dugi interval stižu kasnije; po potrebi promijenite *Očitanja zaredom* u postavkama.
- **Praćenje bez agenta:** označite poslužitelje (ili *Označi prikazane*) i kliknite **Pokreni praćenje**. WRM ih tada svake minute čita preko SSH veze naredbama samo za čitanje (`/proc`, `df`, `systemctl`, `ps`); ništa se ne instalira. Zabbix agent (kroz SSH, mrežni put ili API Zabbix servera) i dalje je dostupan u postavkama. Izravne veze iz WRM-a prema agentu ili Zabbix API-ju prolaze kroz pravilo izlaznog prometa (adrese cloud metapodataka i link-local uvijek se odbijaju), a promijenjeni host API-ja traži ponovni unos API tokena.
- **Povijest:** 📈 na kartici prikazuje grafove od 1 sata do 90 dana (prosjek s pojasom minimuma i maksimuma), koliko je često poslužitelj bio dostupan i ispravan te zadnje događaje.
- **Postavke** na kartici: pristup, interval, **granice upozorenja** (upozorenje i problem za CPU, memoriju, swap, disk, inodove, opterećenje po jezgri; koliko očitanja zaredom CPU i opterećenje moraju biti visoki; dani do isteka certifikata; čekanje na ponovno pokretanje), **provjere** (systemd servis, Docker kontejner, HTTP adresa, TCP port, proces, TLS certifikat; *Predloži s poslužitelja* nabraja što ondje radi) i **log upozorenja** (file ili `journal:unit` i tekst koji se traži; broje se samo novi redovi). Provjere rade na samom poslužitelju preko SSH-a, pa se WRM nikad ne spaja na cilj.
- **Događaji:** promjene stanja i log upozorenja svih vaših poslužitelja, najnovije prvo; stižu i u vaše obavijesti.
- **Servisi i funkcionalnost:** Supervisor workeri, neuspjele systemd jedinice, disk i memorija po serveru te health URL-ovi ili TCP provjere servisa iz kataloga.
- **Logovi:** preglednik logova (vidi *Logovi*).

## Upozorenja izvan WRM-a
**Postavke → Obavijesti** bira što primate (server ne radi/radi, dospjela rotacija, nove verzije, stanje lanca…) i gdje: e-mail, Telegram, Slack/Mattermost, Teams, Discord, ntfy, Gotify, Pushover ili potpisani webhook. Administratori dodaju kanale u **Admin → Obavijesti**.

## Pitajte AI
U prozoru servera **AI** odgovara na pitanja kao *zašto je opterećenje visoko?* čitajući procese, servise i logove (samo čita, osim ako ne odobrite promjenu).
