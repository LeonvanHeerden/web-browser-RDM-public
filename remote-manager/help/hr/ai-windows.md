---
id: ai-windows
title: AI i MCP na Windows serverima (WinRM)
section: AI
order: 107
summary: Neka AI asistent i tvoje AI veze rade na Windows serverima preko PowerShell remotinga, uz postojeće RDP veze.
keywords: windows, winrm, powershell, remoting, rdp, event log, dnevnik događaja, servisi, zakrpe, ažuriranja, ranjivosti, sigurnosna provjera, ntlm, 5985, 5986, c:\ir, logovi, mcp
ui: #m-desk-fields
open: new_connection
---
RDP vezu mogu koristiti i **AI asistent** i tvoje **AI veze (MCP)**. WRM tada sa serverom razgovara preko **PowerShell remotinga (WinRM)**, s istim hostom, korisnikom, lozinkom i domenom kao RDP veza. Ništa novo ne treba spremati.

## Uključivanje
1. Uredi RDP vezu. U opcijama udaljene radne površine postavi **PowerShell remoting za AI (WinRM)**:
   - **HTTP 5985 (NTLM, poruke šifrirane)**: zadani WinRM listener. WRM se prijavljuje NTLM-om i šifrira svaku poruku NTLM ključem sesije, kako Windows zadano traži. Prikladno i za servere koji nisu u domeni.
   - **HTTPS 5986 (TLS)**: za WinRM HTTPS listener. Označi **provjeri certifikat** ako ga je potpisao CA kojem WRM vjeruje.
   - **WinRM port**: samo ako listener radi na drugom portu.
2. Spremi. Na RDP prozoru sada je gumb **AI**, a vezu možeš dodati u AI veze (označena je s 🪟 Windows).

Na serveru WinRM mora biti uključen (`Enable-PSRemoting -Force` u administratorskom PowerShellu; Windows Server 2012 R2 i noviji ga imaju zadano uključenog), a račun mora biti lokalni administrator ili u grupi **Remote Management Users**. Za lokalni račun koji nije ugrađeni Administrator Windows treba i `LocalAccountTokenFilterPolicy = 1` da udaljena prijava dobije administratorska prava. Jump host radi; spremljeni proxy ne.

## Što AI tamo može
- **win_system_info**: verzija i build Windowsa, domena, uptime, memorija, zadnja ažuriranja.
- **win_event_log**: dnevnik događaja (System, Application, Security ili bilo koji kanal), po razini, satima, izvoru, ID-u događaja i tekstu.
- **win_services**, **win_processes**, **win_disks**, **win_network**: servisi (i "automatski, a zaustavljeni"), procesi, volumeni i stanje diskova, adrese, gatewayi, DNS i portovi koji slušaju.
- **win_files**: mape i log datoteke, npr. `C:\IR`: popis (najnovije prvo), zadnji redovi datoteke i pretraga teksta kroz sve tekstualne datoteke mape. Pretraga preskače datoteke koje mogu sadržavati tajne (web.config, datoteke odgovora, spremišta ključeva). Koristite stvarnu dugu putanju: alternativni tokovi podataka, kratka 8.3 imena (`C:\PROGRA~1`) i putanje kroz linkove ili junctione se odbijaju.
- **win_security_check**: pregled sigurnosti i zakrpa koji samo čita: build, instalirana ažuriranja, čeka li restart, lokalni administratori i računi, politika lozinki, vatrozid, portovi, SMBv1 i potpisivanje, RDP NLA, TLS/SSL protokoli, NTLM razina, WDigest, antivirus. S **updates** pita i Windows Update koja ažuriranja nedostaju (to može trajati minutama). Pitaj npr.: *provjeri ranjivosti i zakrpe na ovom serveru*.
- **run_powershell**: bilo koja PowerShell skripta.

## Odobrenja, ista kao na SSH-u
Način rada sesije, odobrenja i revizija potpuno su isti kao kod SSH asistenta:
- Gornji alati samo čitaju i rade odmah.
- **run_powershell** radi odmah samo kad je skripta običan niz cmdleta koji čitaju (Get-*, Test-*, Select-Object, Where-Object, Format-* …) bez varijabli, blokova skripte i drugih naredbi. Sve ostalo ti pokaže točnu skriptu i izvrši se tek kad je **odobriš** (ili, u automatskom načinu, kad odgovara tvom popisu dopuštenog). U načinu samo za čitanje se odbija.
- Destruktivne skripte uvijek se odbijaju: formatiranje ili brisanje diskova, brisanje dnevnika događaja, brisanje shadow kopija ili backupa, mijenjanje boot konfiguracije, brisanje korijena diska ili mape Windows, gašenje PowerShell remotinga. Restart i gašenje uvijek traže odobrenje.
- Datoteke koje mogu sadržavati tajne (registry hiveovi, AD baza, datoteke odgovora instalacije, spremišta ključeva i certifikata, web.config) traže tvoje odobrenje, a vrijednosti nalik tajnama se maskiraju.

Administrator može cijelu funkciju isključiti u **Administracija → AI → AI i MCP na Windows serverima** (`WRM_AI_WINDOWS=0`).

## Ako se ne spaja
- *cannot reach WinRM*: port je zatvoren; provjeri pravilo vatrozida "Windows Remote Management (HTTP-In)".
- *login refused*: kriv korisnik ili lozinka, ili račun nije administrator ni u Remote Management Users. Koristi `DOMENA\korisnik` ili postavi domenu na vezi.
- *TLS … failed*: HTTPS listener nudi samo stari TLS; uključi TLS 1.2 ili koristi HTTP 5985.
