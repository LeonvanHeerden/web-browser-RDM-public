---
id: ai-windows
title: AI i MCP na Windows serverima (WinRM)
section: AI
order: 107
summary: Neka AI asistent i tvoje AI veze rade na Windows serverima preko PowerShell remotinga, uz postojeće RDP veze.
keywords: windows, winrm, powershell, remoting, rdp, event log, dnevnik događaja, servisi, zakrpe, ažuriranja, ranjivosti, sigurnosna provjera, ntlm, 5985, 5986, https, certifikat, pin, otisak, c:\ir, logovi, mcp
ui: #m-desk-fields
open: new_connection
---
RDP vezu mogu koristiti i **AI asistent** i tvoje **AI veze (MCP)**. WRM tada sa serverom razgovara preko **PowerShell remotinga (WinRM)**, s istim hostom, korisnikom, lozinkom i domenom kao RDP veza. Ništa novo ne treba spremati.

## Uključivanje
1. Uredi RDP vezu. U opcijama udaljene radne površine postavi **PowerShell remoting za AI (WinRM)**:
   - **HTTPS 5986 (TLS, preporučeno)**: za WinRM HTTPS listener. Ili označi **provjeri certifikat** (certifikat mora biti od CA kojem WRM server vjeruje i glasiti na host), ili spremi vezu i pritisni **🔐 Dohvati certifikat**: WRM bez prijave pokaže certifikat listenera i njegov SHA-256 otisak; usporedi ga sa serverom, pritisni **Pinaj ovaj certifikat** i spremi. Od tada WRM razgovara samo sa serverom koji pokaže taj ključ (promjene se bilježe kao `winrm.pin_set`).
   - **HTTP 5985 (samo lab / lokalni račun)**: zadani WinRM listener. Poruke su šifrirane NTLM ključem sesije, ali sam server nije provjeren: lažni host u mreži dobio bi NTLM odgovor računa i mogao ga probiti offline ili proslijediti dalje. Za domenske račune dijalog pokazuje crveno upozorenje.
   - **WinRM port**: samo ako listener radi na drugom portu.
2. Spremi. Na RDP prozoru sada je gumb **AI**, a vezu možeš dodati u AI veze (označena je s 🪟 Windows).

Na serveru WinRM mora biti uključen (`Enable-PSRemoting -Force` u administratorskom PowerShellu; Windows Server 2012 R2 i noviji ga imaju zadano uključenog), a račun mora biti lokalni administrator. Drugi račun treba prava **Read** i **Execute** na WinRM-u: `winrm configSDDL default` na serveru otvara prozor za njih (grupa *Remote Management Users* nije dovoljna). Za lokalni račun koji nije ugrađeni Administrator Windows treba i `LocalAccountTokenFilterPolicy = 1` da udaljena prijava dobije administratorska prava. Jump host radi; spremljeni proxy ne.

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
- **run_powershell** radi odmah samo kad je skripta običan niz naredbi za čitanje koje WRM poznaje, s parametrima koje poznaje: na primjer Get-Service, Get-Process, Get-ChildItem, Get-Content nad logom, Get-WinEvent, Get-CimInstance, `ipconfig /all`, `netstat -ano`, `systeminfo`, `sc.exe query`. Varijable, blokovi skripte, nepoznati cmdleti ili parametri, tipografski navodnici i sve što imenuje drugo računalo (`-ComputerName`, `\\server\share`) ne računaju se kao čitanje. Sve ostalo ti pokaže točnu skriptu i izvrši se tek kad je **odobriš** (ili, u automatskom načinu, kad odgovara tvom popisu dopuštenog). U načinu samo za čitanje se odbija.
- Destruktivne skripte uvijek se odbijaju: formatiranje ili brisanje diskova, brisanje dnevnika događaja, brisanje shadow kopija ili backupa, mijenjanje boot konfiguracije, brisanje korijena diska ili mape Windows, gašenje PowerShell remotinga. Restart i gašenje uvijek traže odobrenje.
- Datoteke koje mogu sadržavati tajne (registry hiveovi, AD baza, datoteke odgovora instalacije, spremišta ključeva i certifikata, web.config, `.env`, povijest PowerShella i vlastiti uzorci administratora) traže tvoje odobrenje, i u `run_powershell`, a vrijednosti nalik tajnama se maskiraju.

## HTTPS na Windows serveru
U administratorskom PowerShellu na serveru (s certifikatom za ime servera u `Cert:\LocalMachine\My`, od tvog CA ili samopotpisanim):

```powershell
$cert = New-SelfSignedCertificate -DnsName $env:COMPUTERNAME -CertStoreLocation Cert:\LocalMachine\My   # samo bez certifikata od CA
New-Item -Path WSMan:\localhost\Listener -Transport HTTPS -Address * -CertificateThumbPrint $cert.Thumbprint -Force
New-NetFirewallRule -DisplayName "Windows Remote Management (HTTPS-In)" -Direction Inbound -Protocol TCP -LocalPort 5986 -Action Allow
```

Na Windows Serveru 2012 R2 gornja naredba za samopotpisani certifikat radi; certifikat od tvog CA radi svugdje. Kad se certifikat obnovi s novim ključem, ponovno ga dohvati i pinaj.

Administrator to može učiniti obaveznim: **Administracija → AI → WinRM samo preko provjerenog HTTPS-a** (`winrm_require_tls`, na razinama Business i Enterprise uvijek uključeno) odbija obični HTTP i HTTPS bez provjerenog ili pinanog certifikata. **Admin → Sigurnost** pokazuje koliko veza još koristi neprovjeren prijenos i koliko od njih domenski račun.

Administrator može cijelu funkciju isključiti u **Administracija → AI → AI i MCP na Windows serverima** (`WRM_AI_WINDOWS=0`).

## Ako se ne spaja
- *cannot reach WinRM*: port je zatvoren; provjeri pravilo vatrozida "Windows Remote Management (HTTP-In)".
- *login refused*: kriv korisnik ili lozinka, ili račun nije administrator i nema prava na WinRM-u (vidi gore). Koristi `DOMENA\korisnik` ili postavi domenu na vezi.
- *TLS … failed*: HTTPS listener nudi samo stari TLS; uključi TLS 1.2.
- *not trusted* / *does not match the pinned key*: certifikat nije od pouzdanog CA ili server sada pokazuje drugi ključ. Na serveru provjeri zašto, pa **Dohvati certifikat** i ponovno ga pinaj.
- *not allowed here (setting winrm_require_tls)*: prebaci vezu na HTTPS 5986 i provjeri ili pinaj certifikat.
