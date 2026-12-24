---
id: reports
title: Reports for audits and incidents
section: Administration
order: 166
summary: Who can open which server, what a user did, and what happened on chosen servers, to print or download as CSV.
keywords: report, reports, audit, inventory, compliance, incident, activity, who can access, access review, csv, pdf, print, auditor, nis2, iso 27001, evidence
ui: #modal-admin
open: admin:reports
admin: true
---
**Admin → Reports**, for administrators and security auditors. Reports never contain passwords, keys or the contents of files.

## Which report
- **Inventory:** all accounts with role, status, sign-in methods and teams; who is signed in now and from where; who can open which server and through which share or team; names of the SSH keys, credentials and proxies each person can use. Good for a regular review of access.
- **User activity:** choose a user and a period: time per server, sessions, files, edited files, AI sessions and the audit log.
- **Incident:** choose one or more servers (up to 200) and a period: who can open them, and everything recorded about them.

Choose the report, then **Make the report**. Without dates it covers everything that is kept. Dates are whole days in UTC. ▶ next to a session opens its recording.

## Print and download
- **Print or save as PDF** opens the print window of the browser with the whole report.
- **CSV** next to a table downloads that table. The page shows at most 5,000 rows of a table, the file up to 100,000.

Every report and every download is in the audit log.

## Read it correctly
- The list of who can open a server shows **now**, not the chosen period. For earlier changes of shares, teams and folders look in *Admin → Audit log*.
- *Required* under Approval means that the person needs an approval first (*just-in-time access*).
- A row with **\*** stands for everybody who has the link of a share.
- Older data is removed after the retention time: the page says how many days WRM keeps it.
- Deleted users and servers can be chosen while something about them is kept.
