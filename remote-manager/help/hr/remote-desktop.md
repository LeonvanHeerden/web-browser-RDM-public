---
id: remote-desktop
title: Udaljena radna površina, konzole i BMC
section: Osnove
order: 40
summary: RDP, VNC i Telnet u pregledniku, upravljanje izvan pojasa (iDRAC, iLO, IPMI) i serijske konzole.
keywords: rdp, vnc, telnet, udaljena radna površina, remote desktop, windows, guacd, guacamole, međuspremnik, kopiraj, zalijepi, clipboard, prijenos datoteka, disk, ispis, bmc, idrac, ilo, ipmi, redfish, napajanje, uključi, isključi, serijski, konzola, kvm, power, serial, console
ui: .guac-wrap, #modal-bmc
open: new_connection
---
## RDP, VNC i Telnet
Napravite vezu s protokolom RDP, VNC ili Telnet i dvaput je kliknite. Zaslon se otvara u WRM prozoru pokraj terminala; tipkovnica, miš, međuspremnik i (za RDP) zvuk i datoteke prolaze, koliko dopuštaju prekidači opisani niže. I ovdje radi jump host.

Ovi protokoli trebaju **guacd** (Apache Guacamole proxy) uz WRM:
- Docker/compose: već je uključen.
- Linux: instalirajte paket `guacd` ili pokrenite njegov kontejner; Windows i macOS: `wrm -setup-guacd` ga pokreće u Docker Desktopu.
Ako se radna površina ne otvori, prozor kaže nedostaje li guacd ili je server odbio prijavu.

## Upravljanje izvan pojasa (BMC)
U vezi: **Uredi → ⚡ Upravljanje izvan pojasa**. Odaberite **Redfish** (iDRAC, iLO, XClarity, Supermicro, OpenBMC) ili **IPMI**, adresu BMC-a i prijavu (ili dijeljenu vjerodajnicu). Zatim desni klik na vezu → **Upravljanje**: uključivanje, isključivanje i ponovno pokretanje, stanje, inventar i **serijska konzola**, i kad operacijski sustav ne odgovara. WRM po potrebi dolazi do BMC-a kroz jump host veze.

## Serijski portovi
Administratori mogu dopustiti serijske portove WRM računala (pravilo `serial_ports`) za konzole switcheva i routera.

## Međuspremnik
Kopiranje i lijepljenje rade u oba smjera kad su uključena dva prekidača: pravilo administratora **Međuspremnik udaljene radne površine** (`desktop_clipboard`) i prekidač **Međuspremnik** same veze.
- Prekidač veze standardno je uključen. Mijenja se u prozoru veze pod **Opcije udaljene radne površine** ili prekidačem uz **📋 Međuspremnik** na alatnoj traci iznad zaslona (uzak prozor prikazuje samo točku; puna znači uključeno).
- Promjena **vrijedi od sljedećeg spajanja**. Na traci se tada pojavi **↻ Od sljedećeg spajanja**; klik odmah ponovno spaja.
- 🔒 i sivi prekidač znače da je međuspremnik isključio administrator; zadržite pokazivač na prekidaču i piše razlog. Kad ga administrator isključi, otvorene sesije odmah ostaju bez međuspremnika.
- Na dijeljenoj radnoj površini prekidače mijenja samo vlasnik veze. Ista ograničenja vrijede za sve u sesiji.

Na novoj instalaciji pravilo je isključeno. Instalacija koja je pri nadogradnji već imala veze zadržava međuspremnik, osim ako je administrator odlučio drukčije ili je razina sigurnosti Tvrtka ili Enterprise.

## Datoteke (RDP)
Za datoteke trebaju pravilo administratora **Prijenos datoteka s udaljenom radnom površinom** (`desktop_file_transfer`) i prekidač **Prijenos datoteka** same veze. Oboje je standardno isključeno.
- Udaljena radna površina tada ima disk **WRM**. **📤 Datoteka** na alatnoj traci stavlja datoteke na njega.
- Kopirajte datoteku u mapu **Download** na tom disku i preglednik je preuzima. Pisač **WRM PDF** šalje dokument u preglednik kao PDF.
- Mogu se slati datoteke do `max_upload_mb`. Svaki prijenos upisuje se u **Administracija → Prijenosi datoteka**, s veličinom i SHA-256.
- Svaka sesija dobiva svoj prazan disk, u `/tmp` na računalu na kojem radi guacd. WRM te mape ne briše; očistite ih ondje kad je sadržaj osjetljiv.
- VNC i Telnet nemaju prijenos datoteka. Za SSH poslužitelj koristite upravitelj datoteka.

## Zvuk
Zvuk (RDP) je isključen dok ga veza ne uključi.
