# Turns this computer into the Windows server of remote-manager/real_winrm_test.go: PowerShell
# remoting over HTTP and HTTPS (self-signed certificate) and four local accounts with a new
# password. Only for a computer that is thrown away, such as a GitHub Actions runner, and only as
# an administrator. It appends the variables of the test to the file named by GITHUB_ENV.
$ErrorActionPreference = 'Stop'
Enable-PSRemoting -Force -SkipNetworkProfileCheck | Out-Null
Set-Item WSMan:\localhost\Service\AllowUnencrypted $false
Set-Item WSMan:\localhost\Service\Auth\Basic $false
Set-Item WSMan:\localhost\Service\Auth\CbtHardeningLevel Strict

# A runner of GitHub already has a listener for HTTPS.
Get-ChildItem WSMan:\localhost\Listener | Where-Object { $_.Keys -contains 'Transport=HTTPS' } | Remove-Item -Recurse -Force
$cert = New-SelfSignedCertificate -DnsName $env:COMPUTERNAME, localhost -CertStoreLocation Cert:\LocalMachine\My
New-Item -Path WSMan:\localhost\Listener -Transport HTTPS -Address * -CertificateThumbPrint $cert.Thumbprint -Force | Out-Null

$bytes = New-Object byte[] 24
[Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
$password = 'Aa1!' + [char]0x10D + [Convert]::ToBase64String($bytes)
$secure = ConvertTo-SecureString $password -AsPlainText -Force
foreach ($name in 'wrm-admin', 'wrm-allowed', 'wrm-remote', 'wrm-plain') { New-LocalUser -Name $name -Password $secure -PasswordNeverExpires | Out-Null }
# By SID: the names of the groups depend on the language of Windows.
Add-LocalGroupMember -SID S-1-5-32-544 -Member wrm-admin
Add-LocalGroupMember -SID S-1-5-32-580 -Member wrm-remote
# What "winrm configSDDL default" does for Read and Execute, without its window.
$sddl = (Get-Item WSMan:\localhost\Service\RootSDDL).Value
$allow = '(A;;GXGR;;;' + (Get-LocalUser wrm-allowed).SID.Value + ')'
$at = $sddl.IndexOf('S:', $sddl.IndexOf('D:')) # in front of the audit rules
if ($at -lt 0) { $at = $sddl.Length }
Set-Item WSMan:\localhost\Service\RootSDDL $sddl.Insert($at, $allow) -Force
Restart-Service WinRM

if ($env:GITHUB_ENV) {
  [Console]::OutputEncoding = [Text.Encoding]::UTF8 # so that the mask fits the password
  "::add-mask::$password"
  [IO.File]::AppendAllText($env:GITHUB_ENV, "WRM_REAL_WINRM=127.0.0.1`nWRM_REAL_WINRM_PASSWORD=$password`n")
}
Get-ChildItem WSMan:\localhost\Listener | Format-Table Name, Keys
